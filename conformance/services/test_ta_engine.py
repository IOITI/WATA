"""
The TA engine from outside, with the real Pine runner: two minutes of it, on a clock led to a daily restart of the rules.

Its feed writes the ten seconds of three epics as they end. The web server takes a signal, cuts the next one off twice,
refuses two others. A script never ends, a runner is killed. The engine is stopped with a signal on its way, and started
again. Then the feed falls behind.

What it sent, kept and said is compared, line by line, with ta_engine.txt: what the Python engine did. WATA_KEEP=1, with
``--runtime python``, writes it again. What the machine's pace decides is left out, by name.
"""

import asyncio
import contextlib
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
from conformance.fakes.scripted import CUT, Answer, Scripted
from conformance.fakes.telegram import Telegram
from conformance.harness import ROOT, Place, Service, until

ROLE = "ta_engine"
KEPT = os.path.join(os.path.dirname(__file__), "ta_engine.txt")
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
minute = request.security(syminfo.tickerid, "1", close)
plot(minute, "Minute")
alertcondition(close > open, "Up")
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
    """The engine's two minutes: what it did is read from it once they are over."""

    def __init__(self, place: Place, runtime, web: Scripted, telegram: Telegram):
        self.place, self.runtime, self.web, self.telegram = place, runtime, web, telegram
        self.clock = Clock(place.folder, moment("21:14:21"))
        self.rules = some_rules(os.path.join(place.folder, "ta"))
        self.states: list[tuple[str, list[dict], list[dict]]] = []  # what the engine said of itself, at some moments
        self.stops: list[tuple[int, float]] = []
        self.lines: list[tuple[str, str, str]] = []

    def waits(self, until: str) -> None:
        time.sleep(max(0.0, moment(until).timestamp() - self.clock.now()))

    def starts(self, **settings) -> Service:
        service = self.place.start(ROLE, runtime=self.runtime, environment={
            **self.clock.environment, **self.telegram.environment, "WATA_TA_DIR": self.rules.folder,
        }, changes={
            "trade.config.ta_engine": {
                "enabled": True, "history_days": 0, "restart_time": "21:15", "run_timeout_seconds": 5, "monitoring_days": 7,
                "runner_memory_mb": LIVE_HEAP, "shadow_runner_memory_mb": SHADOW_HEAP, "shadow_seconds_per_tick": 5, **settings,
            },
            "trade.rules.allowed_indices.indice_ids": {"us100": "1", "dax": "2", "sp500": "3"},
            "trade.config.signal_sources": {"us100": "engine", "dax": "engine"}, "trade.config.signal_polling.service_url": self.web.address,
            # Without RabbitMQ, a message goes to Telegram at once.
            "rabbitmq.hostname": "127.0.0.1:9", "telegram.bot_token": "", "telegram.chat_id": "",
        })
        service.says("TA Engine startup complete")
        return service

    def looks(self) -> None:
        """What the engine says of itself now, for the admin."""
        self.states.append((
            f"{datetime.fromtimestamp(self.clock.now(), timezone.utc):%H:%M:%S}",
            self.place.sql("SELECT * FROM ta_engine_state"), self.place.sql("SELECT * FROM ta_rule_state"),
        ))

    def signals(self) -> list:
        return self.web.of("signal")

    def stopped(self, service: Service) -> None:
        self.stops.append(service.stop())
        self.lines += service.written()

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
        self.waits("21:14:35")
        self.looks()
        self.rules.add("Endless", self.rules.script("Endless", ENDLESS))
        self.waits("21:14:57")
        self.looks()
        self.rules.change("Endless", mode="off")
        # 21:15:00: the rules start again. The token of the web server is another one from now on.
        self.waits("21:15:05")
        self.place.seal("internal.token", {"token": ROTATED})
        self.waits("21:15:24")
        self.looks()
        os.kill(runner_of(service, LIVE_HEAP), signal.SIGKILL)
        self.rules.change("Live", name="Live, renamed")
        until(lambda: len(self.signals()) == 8, 30)
        self.stopped(service)
        self.looks()

    def _a_second_time(self) -> None:
        """Nothing is sent again. The feed falls behind: the clock jumps while the web server holds a signal."""
        self.web.answers("signal", Answer(200, taken(5), after=0.6), Answer(200, taken(6)), Answer(200, taken(7), after=0.6))
        service = self.starts(max_signal_age_seconds=30, stale_feed_seconds=20)
        until(lambda: len(self.signals()) == 9, 30)
        self.feed.rests()
        self.clock.shows(moment("21:16:10"))
        self.waits("21:16:14")
        self.looks()  # a feed that is silent
        self.feed.writes("21:16:00")
        self.waits("21:16:24")
        self.feed.writes("21:16:30")
        until(lambda: len(self.signals()) == 11, 30)
        self.clock.shows(moment("21:17:12"))
        self.feed.writes("21:16:40")
        self.waits("21:17:24")
        self.looks()
        self.stopped(service)


def taken(number: int) -> dict:
    return {"status": "success", "signal_uuid": f"00000000-0000-4000-8000-{number:012}"}


def runner_of(service: Service, heap: int) -> int:
    """The process of the runner that has this heap."""
    listed = subprocess.run(["ps", "-axo", "pid=,ppid=,command="], capture_output=True, text=True, check=True).stdout
    found = [line.split(None, 2) for line in listed.splitlines() if f"--max-old-space-size={heap} " in line]
    (pid,) = [int(pid) for pid, parent, _ in found if int(parent) == service.process.pid]
    return pid


@pytest.fixture(scope="module")
def story(place, led):
    if shutil.which("node") is None or not os.path.exists(os.path.join(ROOT, "src", "ta_engine", "runner", "runner.mjs")):
        (pytest.fail if os.environ.get("WATA_TEST_REQUIRE_LIVE") else pytest.skip)("no Node, or no Pine runner (npm run build:runner in admin_ui)")
    with Scripted(lambda request: Answer(200, {"status": "success"})) as web, Telegram(BOT, CHAT) as telegram:
        told = Story(place, led, web, telegram)
        told.happens()
        yield told


def test_it_happens(story):
    print(story.stops)
    for line in story.lines:
        print(line)
    for request in story.web.asked:
        print(request.path, request.headers.get("x-wata-signal-key"), request.body)
    for text in story.telegram.sent:
        print(text)
    for table in ("ta_signal", "ta_engine_tick", "ta_rule_run"):
        for row in story.place.sql(f"SELECT * FROM {table}"):
            print(table, row)
    for state in story.states:
        print(state)
