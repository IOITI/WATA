"""
What ``internal/feed`` must do: the feed left to record for minutes or for hours, on a clock that goes straight to the
next thing to do. Capital.com, the database, RabbitMQ and Telegram are made up, each of them slow or failing at times; the
files are real ones. What the feed asks of each of them is noted with its moment, and so is every line of its log.
"""

import asyncio
import base64
import fcntl
import gzip
import hashlib
import json
import logging
import os
import shutil
import tempfile
import zlib
from datetime import datetime, timedelta, timezone

from conformance.reference import answers
from conformance.reference.hurried import Inline, hurried

FEED = "internal/feed"
BASE = 946_684_800  # 2000-01-01T00:00:00Z: when the clock of a Go test begins
DAY = 86_400

# How long each thing takes when nothing is wrong with it, in seconds: no two of them end at one moment.
TAKES = {
    "partitions": 0.00311, "drops": 0.00373, "instrument": 0.00617, "bars": 0.00131, "minutes": 0.00733, "state": 0.00239, "first bar": 0.00431,
    "day": 0.00593, "market": 0.05317, "markets": 0.04733, "prices": 0.06173, "sends": 0.00071, "tells": 0.01117,
}
HUSHED = "hush-0123"  # the login's, which nothing written may hold


def wrong(kind: str, text: str) -> Exception:
    from aio_pika.exceptions import AMQPConnectionError

    from src.capital_feed.client import CapitalError, LoginRefused, RateLimited

    return {
        "away": lambda: AMQPConnectionError("[Errno 13] Permission denied"),
        "disk": lambda: OSError(5, "Input/output error"), "denied": lambda: PermissionError(13, "Permission denied"), "time": lambda: TimeoutError(),
        "other": lambda: RuntimeError(text), "capital": lambda: CapitalError(text), "refused": lambda: LoginRefused(text, status=401, code="error.x"),
        "slow": lambda: RateLimited(text, status=429, code=None), "slow, said": lambda: RateLimited(text, status=429, code="error.too-many.requests"),
    }[kind]()


class World:
    """All that the feed talks to, as a script says it is."""

    def __init__(self, loop, script: dict, folder: str):
        self.loop, self.script, self.folder = loop, script, folder
        self.notes: dict[str, list] = {name: [] for name in ("store", "rest", "live", "telegram", "log", "expects")}
        self.ids = {epic: number for number, (epic, _) in enumerate(script["instruments"], 1)}
        self.lock = None

    # ── the clock ──

    def clock(self) -> float:
        """time.time(): the nanoseconds of the clock, as seconds."""
        return (BASE * 10**9 + round(self.loop.time() * 1e9)) / 1e9

    def now(self) -> float:
        """Since the feed began, to the hundredth of a millisecond: what it waits is never less."""
        return round(self.loop.time() - self.script["starts"], 5)

    async def until(self, at: float) -> None:
        there = self.loop.create_future()
        self.loop.call_at(self.script["starts"] + at, there.set_result, None)
        await there

    # ── what is asked ──

    def note(self, whom: str, *what) -> None:
        self.notes[whom].append((self.now(), json.dumps(what).replace(self.folder, "PRICES")))

    async def asked(self, whom: str, what: str, *said) -> None:
        self.note(whom, what, *said)
        now = self.now()
        fault = next((fault for fault in self.script["faults"] if fault["whom"] == whom and fault["from"] <= now < fault["until"]), {})
        await asyncio.sleep(TAKES[what] + fault.get("takes", 0.0))
        if fault.get("kind"):
            raise wrong(fault["kind"], fault["text"])

    # ── the database ──

    async def ensure_partitions(self, today):
        await self.asked("store", "partitions", today.isoformat())

    async def drop_partitions_older_than(self, today, keep):
        await self.asked("store", "drops", today.isoformat(), keep)
        return self.script["dropped"]

    async def upsert_instrument(self, said, seen_at):
        hours = said.get("opening_hours")
        await self.asked("store", "instrument", said["epic"], said["label"], said.get("name"), said.get("instrument_type"), said.get("currency"),
                         said.get("decimals"), hours, since_the_base(seen_at))
        return self.ids[said["epic"]]

    async def insert_bars(self, rows):
        bucket = self.recorder._pending[0]
        self.written = (datetime.fromtimestamp(bucket.start, timezone.utc), bucket.feed_ok, bucket.instruments, len(rows))
        assert all(row[0] == self.written[0] for row in rows)
        await self.asked("store", "bars", bucket.start - BASE, bucket.feed_ok, bucket.instruments, [row[1:] for row in rows])

    async def record_coverage(self, *coverage):
        assert coverage == self.written

    async def upsert_minutes(self, rows):
        await self.asked("store", "minutes", [[row[0], int(row[1].timestamp()) - BASE, *row[2:]] for row in rows])

    async def write_state(self, state):
        await self.asked("store", "state", state["state"], state["detail"], state["version"], state["environment"], since_the_base(state["updated_at"]),
                         since_the_base(state["started_at"]), state["figures"])

    async def first_bar_at(self, instrument_id):
        await self.asked("store", "first bar", instrument_id)
        first = self.script["first_bars"][instrument_id - 1]
        return None if first is None else datetime.fromtimestamp(BASE + first, timezone.utc)

    async def bars_between(self, instrument_id, start, end):
        begins, ends = int(start.timestamp()) - BASE, int(end.timestamp()) - BASE
        await self.asked("store", "day", instrument_id, begins, ends)
        rows = []
        for number in range((int(start.timestamp()) // DAY * 7 + instrument_id) % 4 * 3):
            bid = 100 * instrument_id + number * 0.25
            ask = None if number % 5 == 4 else bid + 0.7
            rows.append((datetime.fromtimestamp(BASE + begins + number * 70, timezone.utc), bid, bid + 0.5, bid - 0.25, bid + 0.1 * (number % 3), ask, ask, ask, ask, number % 6))
        return rows

    # ── Capital.com ──

    @property
    def last_refusal(self):
        return next((refused["code"] for refused in self.script["refused"] if refused["from"] <= self.now() < refused["until"]), None)

    def status(self, epic: str):
        changes = [change.split(" ") for change in self.script["statuses"][epic]]
        return [None if status == "-" else status for begins, status in changes if float(begins) <= self.now()][-1]

    async def market(self, epic):
        await self.asked("rest", "market", epic)
        said = self.script["descriptions"][epic]
        return {
            "instrument": {"epic": epic, "name": said["name"], "type": said["type"], "currency": said["currency"], "openingHours": said["zone"] and {**A_WEEK, "zone": said["zone"]}},
            "snapshot": {"marketStatus": self.status(epic), "decimalPlacesFactor": said["decimals"]},
        }

    async def markets(self, epics):
        await self.asked("rest", "markets", list(epics))
        return {epic: {"epic": epic, "marketStatus": self.status(epic)} for epic in epics if self.status(epic) is not None}

    async def prices(self, epic, start, end, *, maximum):
        from src.capital_feed.client import MinuteCandle

        await self.asked("rest", "prices", epic, start.isoformat(), end.isoformat(), maximum)
        candles = []
        for number in range(int(start.timestamp()) // 60, int(self.clock()) // 60 + 1):  # the one in progress with the others
            bid = 20000 + (number * 7 % 13) / 4
            prices = (bid, bid + 1.25, bid - 0.5, bid + 0.25, bid + 0.75, None if number % 11 == 0 else bid + 2.0, bid + 0.25, bid + 1.0)
            candles.append(MinuteCandle(datetime.fromtimestamp(number * 60, timezone.utc), *prices, None if number % 5 == 0 else float(number % 17 * 10)))
        return candles

    # ── its stream ──

    def stream(self, what: str):
        return [change[what] for change in self.script["stream"] if change["from"] <= self.now()][-1]

    connected = property(lambda self: self.stream("since") is not None)
    connected_since = property(lambda self: None if self.stream("since") is None else BASE + self.script["starts"] + self.stream("since"))
    connections = property(lambda self: self.stream("connections"))
    last_error = property(lambda self: self.stream("last_break"))
    subscribed = property(lambda self: self.stream("answers"))

    # ── RabbitMQ and Telegram ──

    async def opened(self):
        return self

    async def publish(self, body, key):
        await self.asked("live", "sends", key, body.decode())

    async def tells(self, text):
        await self.asked("telegram", "tells", text)

    # ── the disk ──

    def acts(self, what: str, path: str, content: str) -> None:
        path = os.path.join(self.folder, path)
        if what == "a file":
            os.makedirs(os.path.dirname(path), exist_ok=True)
            with open(path, "wb") as file:
                file.write(base64.b64decode(content))
        elif what == "a folder":
            os.makedirs(path)
        elif what == "nothing":
            os.rmdir(path)
        elif what == "locked":
            os.makedirs(os.path.dirname(path), exist_ok=True)
            self.lock = open(path, "a")
            fcntl.flock(self.lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        elif what == "unlocked":
            self.lock.close()

    def files(self) -> list:
        """What is under the folder, each gzip file by what it holds."""
        found = []
        for at, folders, names in os.walk(self.folder):
            for name in names:
                path = os.path.join(at, name)
                with open(path, "rb") as file:
                    content = file.read()
                kind = "as it is"
                if ".csv.gz" in name and (whole := unzipped(content)) is not None:
                    kind, content = "unzipped", whole
                lines = content.split(b"\n")
                some = [line.decode() for line in lines[:2] + lines[-2:-1]] if kind == "unzipped" else []
                found.append([os.path.relpath(path, self.folder), kind, len(lines), some, digest(content)])
            found += [[os.path.relpath(os.path.join(at, name), self.folder), "folder", 0, [], ""] for name in folders if not os.listdir(os.path.join(at, name))]
        return sorted(found)


def since_the_base(moment: datetime) -> str:
    return f"{moment.timestamp() - BASE:.5f}"


def unzipped(content: bytes) -> bytes | None:
    """What the members of a gzip file hold, None when something else than whole ones is there."""
    held = b""
    while content:
        member = zlib.decompressobj(31)
        try:
            held += member.decompress(content)
        except zlib.error:
            return None
        if not member.eof:
            return None
        content = member.unused_data
    return held


def digest(content: bytes) -> str:
    return hashlib.sha256(content).hexdigest()[:16]


def told(notes: list, how: str) -> list:
    """The notes in the order of their moments: whole, each by its first word and a digest, or a digest of every fifty."""
    notes = sorted(notes)
    lines = [f"{at:.5f} {what}" for at, what in notes]
    if how == "by fifties":
        return [f"{at:.5f} {digest(chr(10).join(lines[i:i + 50]).encode())}" for i, (at, _) in enumerate(notes) if i % 50 == 0]
    if how == "briefly":
        return [f"{at:.5f} {json.loads(what)[0]} {digest(what.encode())}" for at, what in notes]
    return lines


def shortly(value):
    """``value`` with its numbers that are not whole as texts, which say as much as what they would be written as."""
    if isinstance(value, float):
        return repr(value)
    if isinstance(value, dict):
        return {key: shortly(item) for key, item in value.items()}
    return [shortly(item) for item in value] if isinstance(value, list) else value


def recorded(script: dict) -> dict | None:
    """What the feed did by a script; None when a moment that is written to the second fell on one."""
    from src.capital_feed.day_files import DayFiles
    from src.capital_feed.live import LivePublisher
    from src.capital_feed.quote_files import QuoteFiles
    from src.capital_feed.recorder import CapitalRecorder
    from src.capital_feed.settings import CapitalInstrument, CapitalSettings

    folder = tempfile.mkdtemp()

    async def followed(loop):
        await asyncio.sleep(script["starts"])
        world = World(loop, script, folder)
        for act in script["before"]:
            world.acts(**act)
        settings = CapitalSettings(
            enabled=True, environment=script["environment"], instruments=tuple(CapitalInstrument(*one) for one in script["instruments"]),
            minute_volume=script["minutes"], day_files=script["day_files"], quote_files=script["quote_files"], retention_months=script["months"],
            day_files_retention_days=script["days_kept"], quote_files_retention_days=script["quote_days_kept"], alert_after_seconds=script["alert_after"],
            prices_root=folder,
        )
        quotes = None
        if settings.quote_files:
            quotes = QuoteFiles(folder, retention_days=settings.quote_files_retention_days, clock=world.clock)
            quotes._executor = Inline()
        publisher = LivePublisher(world.opened, clock=world.clock)
        recorder = world.recorder = CapitalRecorder(
            settings=settings, store=world, rest=world, publisher=publisher, notify=world.tells, day_files=DayFiles(folder, world) if settings.day_files else None,
            quote_files=quotes, clock=world.clock, version="0.115.0", secrets=(HUSHED, ""),
        )
        recorder.stream = world
        learn = recorder._learn_ids

        async def learns(epics):  # a set, whose order is another in each process: in that of the bars, as Go does
            await learn([bar.key for bar in recorder._pending[0].bars if bar.key in epics])

        recorder._learn_ids = learns

        class Noted(logging.Handler):
            def emit(self, record):
                world.note("log", record.levelname, record.name, record.getMessage())

        async def streams():
            for quote in script["quotes"]:
                at, epic, bid, ask, late = quote.split(" ")
                await world.until(float(at))
                received = world.clock()
                recorder.on_quote(epic, float(bid), float(ask), None if late == "-" else int(received * 1000) - int(late), received)

        async def happens():
            for act in script["acts"]:
                await world.until(act["at"])
                world.acts(act["what"], act["path"], act["content"])

        async def looks():
            for at in script["looks"]:
                await world.until(at)
                world.note("expects", recorder.expects_quotes())

        logger, handler = logging.getLogger("src.capital_feed"), Noted()
        level, up = logger.level, logger.propagate
        logger.addHandler(handler)
        logger.setLevel(logging.DEBUG)
        logger.propagate = False
        beside = [asyncio.ensure_future(task) for task in (publisher.run(), streams(), happens(), looks())]
        try:
            running = asyncio.ensure_future(recorder.run())
            await world.until(script["lasts"])
            recorder.stop()
            await running
            if recorder._minutes_at is not None and abs(recorder._minutes_at - round(recorder._minutes_at)) < 1e-4:
                return None
            world.note("store", "ends", recorder.state()["figures"])
            # A line of the log is always told whole, but where there are many.
            said_whole = {whom for whom in ("log", "telegram", "expects") if script["how"] == "briefly" or len(world.notes[whom]) <= 50}
            return {
                "over": f"{world.now():.5f}", "files": world.files(),
                "notes": {whom: told(notes, "whole" if whom in said_whole else script["how"]) for whom, notes in world.notes.items()},
            }
        finally:
            for task in beside:
                task.cancel()
            await asyncio.gather(*beside, return_exceptions=True)
            logger.removeHandler(handler)
            logger.setLevel(level)
            logger.propagate = up
            if world.lock:
                world.lock.close()

    try:
        return hurried(followed)
    finally:
        shutil.rmtree(folder)


# ── what may happen ──

A_WEEK = {
    "mon": ["00:00 - 21:59", "23:05 - 00:00"], "tue": ["00:00 - 21:59", "23:05 - 00:00"], "wed": ["00:00 - 21:59", "23:05 - 00:00"],
    "thu": ["00:00 - 21:59", "23:05 - 00:00"], "fri": ["00:00 - 21:59"], "sat": [], "sun": ["23:05 - 00:00"], "zone": "UTC",
}
INSTRUMENTS = (["US100", "us100"], ["DE40", "de40"], ["OIL_CRUDE", "oil-crude"])


def member(text: str) -> bytes:
    return gzip.compress(text.encode(), compresslevel=6, mtime=0)


def a_file(path: str, content: bytes) -> dict:
    return {"what": "a file", "path": path, "content": base64.b64encode(content).decode()}


def left_behind(draw, label: str, today) -> list:
    """What a feed that was killed may have left in the files of the quotes, and days that were finished."""
    quotes = f"capital/quotes/{label}"
    lines = "".join(f"{number},{number - 40},{21000 + number % 7 / 4!r},{21001.5!r}\n" for number in range(5))
    first, second = member("rx_ms,t_ms,bid,ask\n" + lines), member(lines)
    unfinished = draw.choice((
        first, first + second, first + second[:draw.randrange(1, len(second))], first[:draw.randrange(1, len(first))], first + bytes(draw.choice((1, 40, 5000))), b"",
        first + second[:-4] + b"\0\0\0\0", first + b"no member at all",
    ))
    day = today - timedelta(days=draw.choice((0, 0, 1, 1, 3)))
    left = [a_file(f"{quotes}/{day}.csv.gz.part", unfinished)]
    if draw.random() < 0.3:
        left.append(a_file(f"{quotes}/{day}.csv.gz", first + second))  # finished, and stopped before it was removed
    if draw.random() < 0.3:
        left.append(a_file(f"{quotes}/{day}.csv.gz.final.part", first[:20]))
    for before in draw.sample((2, 4, 6, 30), draw.choice((0, 2))):
        left.append(a_file(f"{quotes}/{today - timedelta(days=before)}.csv.gz", first))
    if draw.random() < 0.3:
        left += [a_file(f"{quotes}/{name}", b"kept") for name in ("notes.txt", "2026-02-30.csv.gz", ".1999-01-01.csv.gz")]
    if draw.random() < 0.3:
        left += [a_file(f"capital/bars/{label}/{name}", first) for name in (f"{today - timedelta(days=9)}.csv.gz", "1999-13-01.csv.gz", "half.csv.gz.part")]
    return left


def quotes_of(draw, instruments: list, starts: float, lasts: float, apart: tuple) -> list:
    """Quotes as texts: the moment, the instrument, the bid, the ask, and how late it comes. At moments where nothing else happens."""
    quotes, at, last, prices = [], 0.0, 0.0, {epic: 21000.0 + 500 * number for number, (epic, _) in enumerate(instruments)}
    while (at := at + draw.uniform(*apart)) < lasts - 0.01:
        epic = draw.choice(instruments)[0]
        if draw.random() < 0.02:
            epic = "GOLD"  # which is not followed
        prices[epic] = prices.get(epic, 2000.0) + draw.choice((0, 0, 0.1, -0.1, 0.5, 2.5, -7.3, 1 / 3))
        moment = round(at, 2) + 0.00052
        if draw.random() < 0.15:  # around the end of ten seconds, and before their bars are closed
            moment = round((starts + at) / 10) * 10 - starts + draw.choice((-0.00048, 0.00052, 0.00952, 0.01052))
        moment = round(moment, 5)
        if not last < moment < lasts - 0.01:
            continue
        last = moment
        late = "-" if draw.random() < 0.05 else draw.choice((5, 41, 60, 380, -12, 1500))
        quotes.append(f"{moment} {epic} {prices[epic]!r} {prices[epic] + draw.choice((0.8, 0.8, 1.8))!r} {late}")
    return quotes


def a_script(draw, number: int) -> dict:
    """What happens around the feed: a minute or two of it, some hours, or an hour and more without a database."""
    kind = "without a database" if number % 13 == 12 else "hours" if number % 4 == 3 else "minutes"
    short = kind == "minutes"
    lasts = 38.0 if number == 0 else draw.uniform(20, 170) if short else draw.uniform(3700, 9000) if kind == "hours" else 4400.0
    if number % 16 == 7:
        lasts = 23000.0  # long enough for the instruments to be described again
    lasts = round(lasts, 2) + 0.00013
    # Some begin a little before a day ends, or before the files of the day before are finished.
    begins = draw.choice((draw.randrange(DAY), DAY - draw.randrange(5, 170), 600 - draw.randrange(5, 100), 21 * 3600 + 58 * 60, 22 * 3600))
    starts = draw.randrange(1, 12) * DAY + begins + draw.randrange(1, 1000) / 1000
    today = (datetime.fromtimestamp(BASE, timezone.utc) + timedelta(seconds=starts)).date()
    instruments = list(draw.sample(INSTRUMENTS, draw.choice((1, 1, 2, 3))))

    def a_while(most: float = 60.0) -> dict:
        """A stretch of time that begins and ends at moments where nothing happens."""
        begins = round(draw.uniform(-5, lasts), 2) + 0.00027
        return {"from": begins, "until": begins + round(draw.uniform(1, most), 2)}

    faults = []
    for whom, kinds in (("store", ("disk", "denied", "time", "hangs")), ("rest", ("capital", "refused", "slow", "slow, said", "other", "time", "hangs")),
                        ("live", ("away", "away", "time")), ("telegram", ("disk", "other", "hangs"))):
        for _ in range(draw.choice((0, 0, 1, 2)) if short else draw.choice((0, 1, 4))):
            what = draw.choice(kinds)
            text = draw.choice(("Capital.com answered 500 for GET /api/v1/markets", f"a text that holds {HUSHED}", "it failed"))
            faults.append({"whom": whom, **a_while(), "takes": 1000.0 if what == "hangs" else draw.choice((0.0, 0.4, 2.0)), "kind": "" if what == "hangs" else what, "text": text})
    if kind == "without a database":
        faults = [{"whom": "store", "from": 30.00027, "until": draw.choice((3900.00027, 4300.00027)), "takes": 0.0, "kind": draw.choice(("disk", "denied")), "text": ""}]
    if draw.random() < 0.15:  # a RabbitMQ that is slow, not failing
        faults.append({"whom": "live", **a_while(), "takes": draw.choice((0.7, 1.9, 4.5)), "kind": "", "text": ""})

    stream, since = [{"from": -1.0, "since": None, "connections": 0, "last_break": None, "answers": {}}], 0.42037
    for connections in range(1, draw.choice((1, 1, 2, 3)) + 1):
        answered = {epic: draw.choice(("PROCESSED", "PROCESSED", "ERROR")) for epic, _ in instruments}
        stream.append({**stream[-1], "from": since, "since": since, "connections": connections, "answers": answered if draw.random() < 0.9 else {}})
        since = round(since + draw.uniform(5, lasts), 2) + 0.00037
        why = draw.choice(("Capital.com's stream was silent for 30 s", "no close frame received or sent", f"said {HUSHED}"))
        stream.append({**stream[-1], "from": since, "since": None, "last_break": why})
        since += round(draw.uniform(1, 20), 2)
    if draw.random() < 0.5:
        stream = stream[:2]

    statuses = {}
    for epic, _ in instruments:
        changes = [f"-1 {draw.choice(('TRADEABLE', 'TRADEABLE', 'TRADEABLE', 'CLOSED', '-'))}"]
        for at in sorted(round(draw.uniform(1, lasts), 2) + 0.00027 for _ in range(draw.choice((0, 0, 1, 2)))):
            changes.append(f"{at} {draw.choice(('TRADEABLE', 'CLOSED', 'SUSPENDED', '-'))}")
        statuses[epic] = changes

    label = instruments[0][1]
    acts, before = [], left_behind(draw, label, today) if draw.random() < 0.5 else []
    fault = draw.random()
    if fault < 0.12:
        before.append({"what": "locked", "path": "capital/.quotes.lock", "content": ""})
        if draw.random() < 0.7:
            acts.append({"at": round(draw.uniform(1, lasts), 2) + 0.00027, "what": "unlocked", "path": "", "content": ""})
    elif fault < 0.3:  # a folder where the day of the quotes should be
        path, at = f"capital/quotes/{label}/{today}.csv.gz.part", round(draw.uniform(0.1, lasts), 2) + 0.00027
        before = [{"what": "a folder", "path": path, "content": ""}]
        if draw.random() < 0.6:
            acts.append({"at": at, "what": "nothing", "path": path, "content": ""})

    script = {
        "how": "whole" if number == 0 else "briefly" if short else "by fifties",
        "starts": starts, "lasts": lasts, "environment": draw.choice(("demo", "live")), "instruments": instruments,
        "minutes": draw.random() < 0.7, "day_files": draw.random() < 0.7, "quote_files": draw.random() < 0.8, "months": draw.choice((0, 0, 1, 6)),
        "days_kept": draw.choice((0, 0, 3, 30)), "quote_days_kept": draw.choice((0, 0, 3, 5)), "alert_after": draw.choice((31, 31, 44, 66, 305)),
        "dropped": draw.choice(([], [], ["capital_bar_10s_1999_05"], ["capital_bar_10s_1999_05", "capital_bar_10s_1999_06"])),
        "quotes": quotes_of(draw, instruments, starts, lasts, (0.4, 7) if short else (lasts / 80, lasts / 30)),
        "stream": stream, "refused": [{**a_while(300), "code": "error.invalid.details"} for _ in range(draw.choice((0, 0, 0, 1)))],
        "descriptions": {epic: {
            "name": draw.choice(("US Tech 100", "Été \"100\", x", "", None)), "type": draw.choice(("INDICES", None)), "currency": draw.choice(("USD", None)),
            "decimals": draw.choice((1, 0, None)), "zone": draw.choice(("UTC", "UTC", "Europe/London", None)),
        } for epic, _ in instruments},
        "statuses": statuses, "faults": faults,
        "first_bars": [draw.choice((None, int(starts) - draw.randrange(5 * DAY), int(starts))) for _ in instruments],
        "before": before, "acts": acts, "looks": sorted(round(draw.uniform(0, lasts), 2) + 0.00077 for _ in range(4)),
    }
    return script | for_certain(script, number % 24, today)


def for_certain(script: dict, number: int, today) -> dict:
    """What luck may leave out of the few scripts that are kept, one thing a script."""
    every, label = {"from": -5.00027, "until": 90_000.0, "takes": 0.0, "text": "it failed"}, script["instruments"][0][1]
    quotes, whole = f"capital/quotes/{label}", member("rx_ms,t_ms,bid,ask\n1,,1.0,2.0\n")
    longer, never = {"lasts": 99.12013, "alert_after": 31, "faults": []}, {"from": -1.0, "since": None, "connections": 0, "last_break": None, "answers": {}}
    return {
        1: lambda: {"quote_files": True, "before": [a_file(f"{quotes}/{day}", whole) for day in (f"{today}.csv.gz", f"{today}.csv.gz.part", f"{today}.csv.gz.final.part")], "acts": []},
        2: lambda: {**longer, "quotes": [], "refused": [{"from": every["from"], "until": every["until"], "code": "error.invalid.details"}]},
        4: lambda: {**longer, "quotes": script["quotes"][:2], "stream": [never], "refused": []},
        5: lambda: {**longer, "quotes": script["quotes"][:2], "stream": [never, {**never, "from": 20.00037, "last_break": f"said {HUSHED}"}], "refused": []},
        6: lambda: {"quote_files": True, "before": [{"what": "a folder", "path": f"{quotes}/{today - timedelta(days=3)}.csv.gz.part", "content": ""}], "acts": []},
        8: lambda: {**longer, "minutes": True, "instruments": [*script["instruments"][:1], ["GOLD", "gold"]], "faults": [{**every, "whom": "rest", "kind": "capital"}]},
        9: lambda: {"faults": [{**every, "whom": "rest", "kind": "refused"}]},
        10: lambda: {"lasts": 2.12013, "faults": [{**every, "whom": "rest", "takes": 5.0, "kind": ""}], "quotes": script["quotes"][:1], "acts": []},
        11: lambda: {"starts": script["starts"] // 10 * 10 + 5.25, "day_files": True, "days_kept": 3, "faults": [{**every, "from": 3500.00027, "until": 3700.00027, "whom": "store", "takes": 7.0, "kind": ""}]},
        13: lambda: {"day_files": True, "days_kept": 3, "faults": [], "acts": [], "before": [
            a_file(f"capital/bars/{name}/{day}.csv.gz", whole) for name in (label, "gone") for day in (today - timedelta(days=9), today - timedelta(days=3), "1999-13-01")]},
    }.get(number, dict)()


@answers(FEED, "recorded", count=24)
def recordings(draw, count):
    number = 0
    while number < count:
        script = a_script(draw, number)
        if did := recorded(script):
            number += 1
            yield {"script": shortly(script), "did": did}


# ── a piece of it at a time ──


@answers(FEED, "forming", count=60)
def bars_in_progress(draw, count):
    """The bar of the ten seconds in progress after each quote, on a clock that may be set back."""
    from src.capital_feed.live import LiveBar, bar_row
    from src.price_recorder.bars import Quote, bucket_start

    for _ in range(count):
        live, at, bid, taken = LiveBar("US100"), float(BASE), 100.0, []
        for _ in range(draw.randrange(1, 20)):
            at += draw.choice((0, 0.3, 2.5, 2.5, 9.9, 31.0, -4.2, -11.0))
            if draw.random() < 0.15:
                live.update(None, at)
                taken.append([bucket_start(at), None, None])
                continue
            bid += draw.choice((0, 0, 0.5, -0.5, 1 / 3))
            quote = Quote(bid=bid, ask=bid + draw.choice((1.0, 1.0, 1.5)))
            row = bar_row(live.update(quote, at))
            taken.append([bucket_start(at), [quote.bid, quote.ask], row[:1] + [float(price) for price in row[1:9]] + row[9:]])
        yield {"taken": shortly(taken)}


@answers(FEED, "members", count=160)
def whole_ones(draw, count):
    """How many bytes of a file are whole gzip members, whatever follows them."""
    from src.capital_feed.quote_files import whole_members

    with tempfile.TemporaryDirectory() as folder:
        path = os.path.join(folder, "some.gz")
        for _ in range(count):
            pieces = [draw.choice((
                lambda: member("".join(f"{draw.randrange(10**6)},,,\n" for _ in range(draw.choice((1, 3, 40))))), lambda: member(""), lambda: bytes(draw.choice((1, 9, 700))),
                lambda: member("a named one")[:3] + b"\x08" + member("a named one")[4:10] + b"its name\0" + member("a named one")[10:], lambda: b"\x1f\x8b", lambda: draw.randbytes(12),
            ), )() if draw.random() < 0.3 else member(f"{draw.random()}\n") for _ in range(draw.randrange(5))]
            content = b"".join(pieces)
            if content and draw.random() < 0.4:
                content = content[:draw.randrange(len(content))]
            if content and draw.random() < 0.2:
                spoilt = draw.randrange(len(content))
                if content[max(spoilt - 3, 0):spoilt] != b"\x1f\x8b\x08":  # the flags of a header, some of which only Python refuses
                    content = content[:spoilt] + bytes([content[spoilt] ^ 1 << draw.randrange(8)]) + content[spoilt + 1:]
            with open(path, "wb") as file:
                file.write(content)
            yield {"content": base64.b64encode(content).decode(), "whole": whole_members(path)}


NAMES = ("US Tech 100", "Été \"100\"", "", None, 0, 7.5, ["a list"])


def some_of(draw, what: dict) -> dict:
    """A description, without some of its parts at times."""
    return {name: value for name, value in what.items() if draw.random() < 0.85}


def a_description(draw) -> dict:
    hours = draw.choice((A_WEEK, A_WEEK, {**A_WEEK, "sun": ["closed all day"]}, {"zone": "Mars/Olympus", "mon": ["00:00 - 21:59"]}, {}, None, "", "always", [1]))
    instrument = some_of(draw, {
        "epic": draw.choice(("US100", "US100", "DE40")), "name": draw.choice(NAMES), "type": draw.choice(("INDICES", None, 3)), "currency": draw.choice(("USD", None)),
        "openingHours": hours, "streamingPricesAvailable": draw.choice((True, False, None)),
    })
    snapshot = some_of(draw, {
        "marketStatus": draw.choice(("TRADEABLE", "CLOSED", None, 5)), "decimalPlacesFactor": draw.choice((1, 0, 2.0, None)), "delayTime": draw.choice((0, 15, None)),
    })
    return some_of(draw, {"instrument": instrument, "snapshot": snapshot, **({"epic": "FR40", "marketStatus": "EDITS_ONLY"} if draw.random() < 0.2 else {})})


@answers(FEED, "reported", count=50)
def probed(draw, count):
    """What the probe says of an instrument it listened to."""
    from src.capital_feed.client import MinuteCandle, market_epic, market_status
    from src.capital_feed.probe import ProbeQuote, minutes_of, report

    for number in range(count):
        details = a_description(draw)
        began = 1_700_000_000 + draw.randrange(10**6)
        bid, at, quotes, moments = 21000.5, began * 10**9, [], []
        every = draw.choice((3, 20, 20, 45))
        for _ in range(draw.choice((0, 1, 2, 5, 12, 25))):
            at += int(draw.uniform(0, every) * 1e9)
            bid += draw.choice((0, 0, 0.25, -0.1, 1 / 3))
            received = at / 1e9
            moments.append(at)
            late = draw.choice((None, 40, 40, 61, -7, 1500, 70_000))
            quotes.append(ProbeQuote(received, None if late is None else int(received * 1000) - late, bid, bid + draw.choice((1.0, 1.8))))
        counted, candles = minutes_of(quotes), []
        says = draw.choice(("quotes", "changes", "neither", "some"))
        for minute in counted:
            if draw.random() < 0.15:
                continue
            volume = {"quotes": minute.messages, "changes": minute.changes, "neither": minute.messages * 3 + 1, "some": draw.choice((None, minute.messages, 1234567, 0.5))}[says]
            prices = [None if draw.random() < 0.05 else bid + number / 8 for number in range(8)]
            candles.append(MinuteCandle(minute.minute, *prices, None if volume is None else float(volume)))
        took = draw.choice((0.0, 0.4, 60.0, 180.3, float(every * max(len(quotes), 1))))
        yield {
            "epic": market_epic(details), "status": market_status(details), "details": json.dumps(details), "took": took,
            "quotes": [f"{at} {quote.quoted_ms or '-'} {quote.bid!r} {quote.ask!r}" for at, quote in zip(moments, quotes)],
            "candles": [" ".join([str(int(one.ts.timestamp()))] + [repr(value) for value in (
                one.bid_open, one.bid_high, one.bid_low, one.bid_close, one.ask_open, one.ask_high, one.ask_low, one.ask_close, one.volume)]) for one in candles],
            "report": report(details, "wss://api-streaming-capital.example/connect", quotes, took, candles),
        }


@answers(FEED, "found", count=40)
def searched(draw, count):
    """What the probe says of the markets a term finds."""
    from src.capital_feed.client import market_epic, market_status
    from src.capital_feed.probe import _search

    for _ in range(count):
        term = draw.choice(("US Tech 100", "it's", "é\n", ""))
        found = []
        for _ in range(draw.choice((0, 1, 1, 3))):
            entry = a_description(draw) | some_of(draw, {"instrumentName": draw.choice(NAMES), "instrumentType": draw.choice(("INDICES", "", None))})
            found.append({"epic": draw.choice(("US100", "A.VERY.LONG.EPIC.INDEED")), **entry})

        class Rest:
            async def search(self, said):
                assert said == term
                return found

        yield {
            "term": term, "found": [{"epic": market_epic(entry), "status": market_status(entry), "said": json.dumps(entry)} for entry in found],
            "says": asyncio.run(_search(Rest(), term)),
        }
