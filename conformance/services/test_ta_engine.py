"""
The TA engine from outside, with the real Pine runner: two minutes of it, on a clock led to the daily restart of the rules.

Its feed writes the ten seconds of three epics as they end. The web server takes a signal, cuts the next one off twice,
refuses two others. A script never ends, a runner is killed. The engine is stopped with a signal on its way, and started
again. Then the feed falls behind.

What it sent, kept and said is compared, line by line, with ta_engine.txt: what the Python engine did. WATA_KEEP=1, with
``--runtime python``, writes it again. What the machine's pace decides is left out, by name.

The Go is held to ta_engine_go.txt, the same but for one fault that it does not have (docs/go-port/README.md): a script that
ends its runner is left alone for five minutes, where Python runs it again at the next tick, before the rules that wait for
the runner.
"""

import asyncio
import difflib
import json
import os
import re
import shutil
import signal
import subprocess
import threading
import time
from datetime import datetime, timedelta, timezone

import pytest

from conformance.fakes.clock import Clock
from conformance.fakes.scripted import CUT, Answer, Asked, Scripted
from conformance.fakes.telegram import Telegram
from conformance.harness import ROOT, Place, Service, until

ROLE = "ta_engine"
KEPT = {language: os.path.join(os.path.dirname(__file__), name) for language, name in (("python", "ta_engine.txt"), ("go", "ta_engine_go.txt"))}
# What the two have of different: that script, the tick that runs the rules of its runner instead, and when a runner starts.
APART = re.compile(r"Endless|(?:tick|updated)_at=21:14:5\.|Pine runner started|sent to Telegram directly")
TOKEN, ROTATED = "made-up-token-of-the-tests-0123456789abcdefghi", "made-up-token-once-rotated-0123456789abcdefgh"
BOT, CHAT = "123456:made-up-bot-of-the-tests", 4242
DAY = "2026-10-15"
# The heaps of the two runners, by which they are told apart.
LIVE_HEAP, SHADOW_HEAP = 256, 192

# ── the rules ──

# What a script reads in the last digit of a close: 1 raises Up, 2 Down, 3 Exit, 4 both Up and Exit, 5 calls alert().
DIGITS = """//@version=6
indicator("Digits")
said = math.round(close * 10) % 10
plot(said / 4, "Said")
alertcondition(said == 1 or said == 4, "Up", "up at {{close}}")
alertcondition(said == 2, "Down")
alertcondition(said == 3 or said == 4, "Exit")
if said == 5
    alert('{"action": "close-position", "indice": "us100"}')
"""
OTHER_BARS = """//@version=6
indicator("Other bars")
own = request.security(syminfo.tickerid, "30S", close)
other = request.security("CAPITAL_DE40", "1", close)
plot(own, "Own")
plot(other, "Other")
alertcondition(close > open, "Up", "{{close}} beside {{plot_0}} and {{plot_1}}")
"""
BROKEN = """//@version=6
indicator("Broken")
alertcondition(unknown > open, "Up")
"""
ENDLESS = """//@version=6
indicator("Endless")
n = 0
for i = 1 to 400000
    for j = 1 to 400000
        n += 1
alertcondition(n > 0, "Up")
"""


class Rules:
    """The signal rules, as the admin writes them; but it would refuse a second live one on an index."""

    def __init__(self, folder: str):
        from src.admin.ta_rules import RuleStore
        from src.admin.ta_scripts import ScriptStore

        self.folder, self._scripts = folder, ScriptStore(folder)
        self._rules, self._file = RuleStore(self._scripts), os.path.join(folder, "rules.json")
        self.names: dict[str, str] = {}  # of the rules and of the scripts, by their id

    def _read(self) -> list[dict]:
        if not os.path.exists(self._file):
            return []
        with open(self._file, encoding="utf-8") as file:
            return json.load(file)["rules"]

    def _write(self, rules: list[dict]) -> None:
        with open(f"{self._file}.part", "w", encoding="utf-8") as file:
            json.dump({"rules": rules, "saved_at": f"{DAY}T00:00:00+00:00"}, file, indent=2)
        os.replace(f"{self._file}.part", self._file)

    def script(self, name: str, source: str) -> dict:
        script = self._scripts.create(name, source)
        self.names[script["id"]] = name
        return {"id": script["id"], "version": 1}

    def add(self, name: str, script: dict, mode: str = "shadow", **fields) -> None:
        epic, indice = fields.pop("epic", "US100"), fields.pop("indice", "us100")
        rule = self._rules.create({
            "name": name, "asset": {"provider": "capital", "key": epic}, "side": "bid", "bars": {"type": "time", "timeframe": "10S"}, "script": script, "inputs": [],
            "alerts": [{"title": "Up", "action": "long"}, {"title": "Down", "action": "short"}, {"title": "Exit", "action": "close-position"}],
            "alert_calls": "ignore", "confidence_plot": None, "indice": indice, **fields,
        }, self._rules.load()["revision"])["rule"]
        self.names[rule["id"]] = name
        self.change(name, mode=mode)

    def change(self, named: str, **fields) -> None:
        self._write([{**rule, **fields} if rule["name"] == named else rule for rule in self._read()])

    def order(self, line: str) -> int:
        """The place of the rule that a line is about, among them."""
        return next(place for place, id in enumerate(self.names) if f"rule_id={id} " in line)

    def spoil(self, script: dict) -> None:
        """The script's file, changed on disk since a rule pinned it."""
        with open(os.path.join(self.folder, "scripts", script["id"], "v0001.pine"), "a", encoding="utf-8") as file:
            file.write("// changed\n")


def some_rules(folder: str) -> Rules:
    rules = Rules(folder)
    digits, other, broken, spoilt = (rules.script(*one) for one in (("Digits", DIGITS), ("Other bars", OTHER_BARS), ("Broken", BROKEN), ("Spoilt", DIGITS + "// 2\n")))
    rules.add("Live", digits, "live")
    rules.add("One of two", digits, "live", epic="DE40", indice="dax")
    rules.add("Two of two", digits, "live", epic="DE40", indice="dax", side="ask")
    rules.add("TradingView's", digits, "live", epic="US500", indice="sp500")
    rules.add("Range bars", other, bars={"type": "range", "ticks": 10}, alerts=[{"title": "Up", "action": "long"}])
    rules.add("It reads messages", digits, bars={"type": "time", "timeframe": "20S"}, alerts=[{"title": "Up", "action": "message"}], alert_calls="message", confidence_plot="Said")
    rules.add("Broken", broken)
    rules.add("Off", digits, "off")
    rules.add("Spoilt", spoilt)
    rules.spoil(spoilt)
    return rules


# ── the feed ──

EPICS = {"US100": (24_000, 1), "DE40": (19_000, None), "US500": (6_000, 1)}
# The last digit of the closes, by the end of their ten seconds; 0 for the others.
SAID = {
    "US100": {
        "21:14:10": 1, "21:14:30": 1, "21:14:40": 2, "21:14:50": 4, "21:15:00": 1, "21:15:10": 1, "21:15:20": 3, "21:15:30": 5, "21:15:40": 2,
        "21:15:50": 1, "21:16:00": 2, "21:16:10": 1, "21:16:20": 5, "21:16:30": 4, "21:16:40": 3,
    },
    "DE40": {"21:14:30": 1}, "US500": {"21:14:30": 2},
}


def moment(at: str) -> datetime:
    return datetime.fromisoformat(f"{DAY} {at}+00:00")


class Feed:
    """The Capital.com feed: the bars of each ten seconds as they end, then the row that says they are written."""

    def __init__(self, place: Place, clock: Clock, began: str):
        import asyncpg

        self._clock, self._until = clock, moment(began)
        self.written: dict[datetime, float] = {}  # when the row of the ten seconds that end then was there, by time.monotonic()
        self._resting = threading.Event()
        self._loop = asyncio.new_event_loop()
        threading.Thread(target=self._loop.run_forever, daemon=True).start()
        self._database = self._run(asyncpg.connect(place.config["postgresql"]["dsn"]))
        self._run(self._makes_its_tables())

    def _run(self, work):
        return asyncio.run_coroutine_threadsafe(work, self._loop).result(30)

    async def _makes_its_tables(self) -> None:
        from src.database.postgres import ensure_month_partitions

        await ensure_month_partitions(self._database, "capital_bar_10s", self._until.date())
        await self._database.executemany(
            "INSERT INTO capital_instrument (epic, label, decimals, first_seen_at, last_seen_at) VALUES ($1, $2, $3, $4, $4)",
            [(epic, epic.lower(), decimals, self._until) for epic, (_, decimals) in EPICS.items()])

    async def _writes(self, until: datetime) -> None:
        while self._until < until:
            began, self._until = self._until, self._until + timedelta(seconds=10)
            place = int(began.timestamp()) // 10
            bars = []
            for number, (epic, (base, _)) in enumerate(EPICS.items(), 1):
                opened = base + place % 3
                bid = (opened + 0.5, opened + 1.5, opened - 1.0, opened + SAID[epic].get(f"{self._until:%H:%M:%S}", 0) / 10)
                bars.append((began, number, *bid, *((None,) * 4 if place % 7 == 3 else (price + 0.6 for price in bid)), 1 + place % 5))
            await self._database.executemany(f"INSERT INTO capital_bar_10s VALUES ({', '.join(f'${n}' for n in range(1, 12))})", bars)
            await self._database.execute("INSERT INTO capital_coverage VALUES ($1, true, $2, $3)", began, len(EPICS), len(EPICS))
            self.written[self._until] = time.monotonic()

    def writes(self, until: str) -> None:
        """All that it has not written yet, up to then."""
        self._run(self._writes(moment(until)))

    def follows(self) -> None:
        """It writes each ten seconds as they end, until it rests."""
        self._resting.clear()

        def write() -> None:
            while not self._resting.wait(max(0.0, self._until.timestamp() + 10.01 - self._clock.now())):
                self._run(self._writes(self._until + timedelta(seconds=10)))

        self._writer = threading.Thread(target=write, daemon=True)
        self._writer.start()

    def rests(self) -> None:
        self._resting.set()
        self._writer.join()

    def close(self) -> None:
        self._resting.set()
        self._run(self._database.close())
        self._loop.call_soon_threadsafe(self._loop.stop)


# ── the story ──


class Story:
    """The engine's two minutes: what it did is read once they are over."""

    def __init__(self, place: Place, runtime, web: Scripted, telegram: Telegram):
        self.place, self.runtime, self.web, self.telegram = place, runtime, web, telegram
        self.clock = Clock(place.folder, moment("21:14:21"))
        self.rules = some_rules(os.path.join(place.folder, "ta"))
        self.states: list[tuple[str, list[dict], list[dict]]] = []  # what the engine said of itself, at some moments
        self.stops: list[tuple[int, float]] = []
        self.log: list[tuple[str, str, str]] = []

    def starts(self, **settings) -> Service:
        service = engine(self.place, self.runtime, {
            "enabled": True, "history_days": 0, "restart_time": "21:15", "run_timeout_seconds": 5, "monitoring_days": 7,
            "runner_memory_mb": LIVE_HEAP, "shadow_runner_memory_mb": SHADOW_HEAP, "shadow_seconds_per_tick": 5, **settings,
        }, {**self.clock.environment, **self.telegram.environment, "WATA_TA_DIR": self.rules.folder}, {
            "trade.rules.allowed_indices.indice_ids": {"us100": "1", "dax": "2", "sp500": "3"},
            "trade.config.signal_sources": {"us100": "engine", "dax": "engine"}, "trade.config.signal_polling.service_url": self.web.address,
        })
        service.says("TA Engine startup complete")
        return service

    def waits(self, until: str) -> None:
        time.sleep(max(0.0, moment(until).timestamp() - self.clock.now()))

    def looks(self, at: str) -> None:
        """What the engine says of itself at that moment, for the admin."""
        self.waits(at)
        self.states.append((at, self.place.sql("SELECT * FROM ta_engine_state"), self.place.sql("SELECT * FROM ta_rule_state")))

    def signals(self) -> list[Asked]:
        return self.web.of("signal")

    def stops_it(self, service: Service) -> None:
        its = runners(service)
        self.stops.append(service.stop())
        self.log += service.written()
        assert len(its) == 2 and not any(alive(pid) for pid in its.values())

    def happens(self) -> None:
        self.place.tables()
        self.place.seal("internal.token", {"token": TOKEN})
        self.place.seal("telegram.bot", {"token": BOT, "chat_id": str(CHAT)})
        self.feed = Feed(self.place, self.clock, "21:11:00")
        try:
            self.feed.writes("21:14:20")
            self.feed.follows()
            self._a_first_time()
            self._a_second_time()
        finally:
            self.feed.close()

    def _a_first_time(self) -> None:
        # The signals of 21:14:30, 21:14:40, 21:14:50, 21:15:20 and 21:15:40, and how the web server takes them.
        self.web.answers("signal", Answer(200, taken(1)), CUT, CUT, Answer(200, taken(2)), Answer(503, "unavailable"),
                         Answer(401, ""), Answer(200, taken(3)), Answer(200, taken(4), after=1.0))
        service = self.starts(max_signal_age_seconds=60, stale_feed_seconds=90)
        self.looks("21:14:35")
        self.rules.add("Endless", self.rules.script("Endless", ENDLESS))
        self.looks("21:14:58")
        self.rules.change("Endless", mode="off")
        # 21:15:00: the rules start again. The token of the web server is another one from now on.
        self.waits("21:15:05")
        self.place.seal("internal.token", {"token": ROTATED})
        self.looks("21:15:24")
        os.kill(runners(service)[LIVE_HEAP], signal.SIGKILL)
        self.rules.change("Live", name="Live, renamed")
        until(lambda: len(self.signals()) == 8, 30)
        self.stops_it(service)

    def _a_second_time(self) -> None:
        """Nothing is sent again. The feed falls behind: twice, the clock jumps while the web server holds a signal."""
        self.web.answers("signal", Answer(200, taken(5), after=0.6), Answer(200, taken(6)), Answer(200, taken(7), after=0.6))
        service = self.starts(max_signal_age_seconds=30, stale_feed_seconds=20)
        until(lambda: len(self.signals()) == 9, 30)
        self.feed.rests()
        self.clock.shows(moment("21:16:10"))
        self.looks("21:16:15")
        self.feed.writes("21:16:00")
        self.waits("21:16:25")
        self.feed.writes("21:16:30")
        until(lambda: len(self.signals()) == 11, 30)
        self.clock.shows(moment("21:17:12"))
        self.feed.writes("21:16:40")
        self.looks("21:17:25")
        self.stops_it(service)


def taken(number: int) -> dict:
    return {"status": "success", "signal_uuid": f"00000000-0000-4000-8000-{number:012}"}


def engine(place: Place, runtime, settings: dict, environment: dict, changes: dict) -> Service:
    return place.start(ROLE, runtime=runtime, environment=environment, changes={
        "trade.config.ta_engine": settings,
        # Without RabbitMQ, a message goes to Telegram at once.
        "rabbitmq.hostname": "127.0.0.1:9", "telegram.bot_token": "", "telegram.chat_id": "", **changes,
    })


def runners(service: Service) -> dict[int, int]:
    """The process of each of its runners, by its heap."""
    # -ww: each line whole, which Linux's own cuts at a terminal's width.
    listed = subprocess.run(["ps", "-axwwo", "pid=,ppid=,command="], capture_output=True, text=True, check=True).stdout
    found = re.findall(r"^ *(\d+) +(\d+) .*--max-old-space-size=(\d+) ", listed, re.MULTILINE)
    return {int(heap): int(pid) for pid, parent, heap in found if int(parent) == service.process.pid}


def alive(pid: int) -> bool:
    try:
        os.kill(pid, 0)
    except ProcessLookupError:
        return False
    return True


# ── what is compared ──

# What the pace of a machine decides, and where it runs.
ASIDE = {
    "started_at", "ended_at", "done_at", "sent_at", "purged_at", "written_at",
    "milliseconds", "ms", "pinets_ms", "read_ms", "write_ms", "asks_ms",
    "live_rss_mb", "live_peak_mb", "shadow_rss_mb", "shadow_peak_mb", "engine_rss_mb", "memory_used_mb", "memory_limit_mb", "oom_kills",
    "version", "node", "pinets",
}
# The moment of a tick: told to its ten seconds.
OF_A_TICK = {"tick_at", "raised_at", "updated_at", "last_alert_at"}


def shown(name: str, value) -> str:
    if isinstance(value, datetime):
        return f"{value:%H:%M:%S}"[:-1] + "." if name in OF_A_TICK else f"{value:%H:%M:%S}"
    return json.dumps(without_what_is_aside(json.loads(value))) if name == "figures" else str(value)


def without_what_is_aside(value):
    if isinstance(value, dict):
        return {name: without_what_is_aside(one) for name, one in value.items() if name not in ASIDE}
    return [without_what_is_aside(one) for one in value] if isinstance(value, list) else value


def line_of(row: dict) -> str:
    return " ".join(f"{name}={shown(name, value)}" for name, value in row.items() if name not in ASIDE and value is not None)


def asked_of(request: Asked) -> str:
    headers = (request.headers.get(name, "") for name in ("content-type", "authorization", "x-wata-signal-key"))
    return " ".join([request.method, request.path, *filter(None, headers), request.body.decode()])


def told(story: Story) -> list[str]:
    """What the engine did, in lines."""
    sql, asked = story.place.sql, story.web.asked
    lines = ["# What the web server was asked"]
    for request, before in zip(asked[1:], asked):
        if request.name == "signal":
            way = "on the connection of the request before" if request.by == before.by else "on another connection"
            lines.append(re.sub(r'\dZ"}$', '."}', asked_of(request)) + f", {way}")
    # Every 20 s, or 30 when the second tick comes a hair too early.
    lines += ["# How a signal's way is rehearsed", *dict.fromkeys(re.sub(r'"2026-[^"]*"', '"."', asked_of(request)) for request in story.web.of("warm"))]
    lines += ["# What the operator was told", *story.telegram.sent]
    lines += ["# The signals", *map(line_of, sql("SELECT * FROM ta_signal ORDER BY id"))]
    lines += ["# The ticks", *map(line_of, sql("SELECT * FROM ta_engine_tick ORDER BY tick_at"))]
    lines += ["# The runs", *map(line_of, sql("SELECT * FROM ta_rule_run ORDER BY started_at"))]
    for at, itself, rules in story.states:
        lines += [f"# What it said of itself at {at}", *map(line_of, itself), *sorted(map(line_of, rules), key=lambda line: story.rules.order(line))]
    # The lines of Python's own pool of connections have no like in Go.
    lines += ["# Its log", *(f"{level} {words}" for _, level, words in story.log if not words.startswith("src.database.postgres:"))]
    names = {**story.rules.names, story.rules.folder: "<folder>", TOKEN: "<token>", ROTATED: "<rotated>"}
    return [plain(line, names) for line in lines]


def plain(line: str, names: dict[str, str]) -> str:
    for known, name in names.items():
        line = line.replace(known, name)
    line = re.sub(r"\bin \d+ ms\b", "in . ms", re.sub(r"\bclosed \d+ s ago\b", "closed . s ago", line))
    return re.sub(r"(TA Engine v|PineTS |Node )[\w.+-]*\w", r"\1.", line)


@pytest.fixture(scope="module")
def story(place, led):
    if shutil.which("node") is None or not os.path.exists(os.path.join(ROOT, "src", "ta_engine", "runner", "runner.mjs")):
        (pytest.fail if os.environ.get("WATA_TEST_REQUIRE_LIVE") else pytest.skip)("no Node, or no Pine runner (npm run build:runner in admin_ui)")
    with Scripted(lambda request: Answer(200, {"status": "success"})) as web, Telegram(BOT, CHAT) as telegram:
        its = Story(place, led, web, telegram)
        its.happens()
        yield its


def test_it_does_what_the_python_engine_did(story, runtime):
    lines = told(story)
    if os.environ.get("WATA_KEEP"):
        with open(KEPT[runtime.name], "w", encoding="utf-8") as kept:
            kept.writelines(f"{line}\n" for line in lines)
    differs = parted(kept_of(runtime.name), lines)
    assert not differs, "\n".join(differs)


def kept_of(language: str) -> list[str]:
    with open(KEPT[language], encoding="utf-8") as kept:
        return kept.read().splitlines()


def parted(kept: list[str], now: list[str]) -> list[str]:
    return list(difflib.unified_diff(kept, now, "kept", "now", n=0, lineterm=""))[2:]


def test_the_go_parts_from_the_python_by_a_script_that_never_ends_alone():
    differs = [line for line in parted(kept_of("python"), kept_of("go")) if not line.startswith("@@")]
    assert any("Endless" in line for line in differs)
    assert not (more := [line for line in differs if not APART.search(line)]), "\n".join(more)


def test_a_signals_way_is_rehearsed_all_the_while(story):
    moments = [request.at for request in story.web.of("warm")]
    assert max(later - earlier for earlier, later in zip(moments, moments[1:])) < 40


def test_a_signal_leaves_once_its_bar_is_written(story):
    left = {}
    for request in story.signals():
        left.setdefault(datetime.fromisoformat(request.json["signal_timestamp"]), request.at)
    waited = [round(at - story.feed.written[bar], 4) for bar, at in left.items()]
    print(waited)
    assert max(waited[:6]) < 1  # the others are those the feed was late for


def test_it_stops_at_once_with_what_it_is_doing_done(story):
    assert [code for code, _ in story.stops] == [0, 0] and max(took for _, took in story.stops) < 5


# ── an engine that has nothing to run ──


TOO_LONG = "Invalid configuration of the TA engine: Config field 'trade.config.ta_engine.history_days' must be a whole number from 0 to 30."


@pytest.mark.parametrize("settings, state, why", [
    ({"enabled": False}, "disabled", "The TA engine is switched off (trade.config.ta_engine.enabled)."),
    ({"enabled": True, "history_days": 31}, "invalid_config", TOO_LONG),
], ids=["switched off", "refused settings"])
def test_it_stays_up_and_says_why(story, runtime, settings, state, why):
    service = engine(story.place, None, settings, {}, {})
    service.says("The TA engine stays idle.")
    (row,) = until(lambda: story.place.sql("SELECT * FROM ta_engine_state WHERE state = $1", state))
    assert (row["detail"], row["figures"]) == (why, "{}")
    assert service.lines("WARNING") == [f"__main__: {why} The TA engine stays idle."]
    code, took = service.stop()
    assert code == (0 if runtime.name == "go" else -signal.SIGTERM) and took < 2


def test_without_its_database_it_ends(story):
    service = engine(story.place, None, {"enabled": True}, {}, {"postgresql.dsn": "postgresql://nobody@127.0.0.1:9/wata"})
    assert service.process.wait(30) == 1
    (said,), end = service.lines("CRITICAL"), service.written()[-1]
    assert said.startswith("__main__: Unhandled startup error: ") and end[2] == "__main__: --- Shutting down WATA TA Engine ---"
