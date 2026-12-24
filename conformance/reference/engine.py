"""
What ``internal/engine`` must do: whole stories of the TA engine, told by the engine itself (src/ta_engine/engine.py) with what
it measures (monitoring.py) and what sends its signals (sender.py), on a clock of our own.

All that it reaches is played here: the rules' file, the feed's tables, the two runners, the journal, the web server,
Telegram. Whatever it asks of one of them is a line of the story: when, what, with what, how long the answer took, and the
answer. The Go engine is given the same answers. It must ask the same things, in the same order, at the same moments, to the
microsecond: a story is told right when none of its lines is left and none is missing.

A long text is kept by its beginning and its digest. With WATA_WHOLE=1 it is kept whole, to look for what differs.
"""

import asyncio
import hashlib
import json
import logging
import math
import os
import random
from datetime import datetime, timezone
from types import SimpleNamespace

from conformance.reference import answers

ENGINE = "internal/engine"
KEPT_CHARACTERS = 10**9 if os.environ.get("WATA_WHOLE") else 40
OF_THE_MACHINE = ("engine_rss_mb", "memory_used_mb", "memory_limit_mb", "oom_kills")


def plainly(value):
    if isinstance(value, datetime):
        return value.isoformat()
    raise TypeError(type(value).__name__)


def brief(given) -> str:
    text = json.dumps(given, ensure_ascii=False, default=plainly)
    if len(text) <= KEPT_CHARACTERS + 14:
        return text
    return f"{text[:KEPT_CHARACTERS]}… {hashlib.sha256(text.encode()).hexdigest()[:12]}"


def in_short(bars: list) -> list:
    """Bars by their number, the first, the last and the digest of all."""
    return [len(bars), bars[0] if bars else None, bars[-1] if bars else None, hashlib.sha256(json.dumps(bars).encode()).hexdigest()[:12]]


class Hurried(asyncio.SelectorEventLoop):
    """A loop whose clock, which is the engine's too, goes straight to the next thing to do."""

    def __init__(self, begins: float):
        super().__init__()
        self.now = begins
        self._clock_resolution = 6e-7

    def time(self) -> float:
        return self.now

    def _run_once(self) -> None:
        waited_for = [timer.when() for timer in self._scheduled if not timer.cancelled()]
        if waited_for and not self._ready:
            self.now = max(self.now, round(min(waited_for), 6))
        super()._run_once()


# ── what the feed recorded ──

INSTRUMENTS = {"US100": {"id": 1, "decimals": 1}, "DE40": {"id": 2, "decimals": None}}


def recorded(instrument: int, start: int, end: int) -> list[tuple]:
    """The ten seconds of an instrument, by a rule that Go knows too: prices in tenths that wander, some ten seconds and some asks missing."""
    rows = []
    for place in range(math.ceil(start / 10), math.ceil(end / 10)):
        if place % 89 == 17 or place % 211 in range(100, 108):
            continue
        price = lambda at: 230_000 + 9_000 * instrument + 4 * abs(at % 260 - 130) + at * 7919 % 97  # noqa: E731
        opened, closed = price(place), price(place + 1)
        prices = (opened, max(opened, closed) + place * 31 % 13, min(opened, closed) - place * 17 % 11, closed)
        asks = (None,) * 4 if place % 17 == 5 else tuple((tenths + 12) / 10 for tenths in prices)
        rows.append((place * 10, *(tenths / 10 for tenths in prices), *asks, place * 13 % 40))
    return rows


class Epic(str):
    """
    An epic whose place in a set is the one it came at. The engine reads the epics of a tick from a set, whose order is
    nobody's; the Go engine reads them as its rules come.
    """

    places: dict = {}

    def __hash__(self) -> int:
        return self.places.setdefault(str(self), len(self.places))


class ByName(dict):
    """What the engine keeps by epic, wherever the epic stood in a set."""

    def get(self, epic, default=None):
        return super().get(str(epic), default)

    def __contains__(self, epic):
        return super().__contains__(str(epic))

    def __getitem__(self, epic):
        return super().__getitem__(str(epic))

    def __setitem__(self, epic, value):
        super().__setitem__(str(epic), value)


# ── the rules ──

SOURCES = (
    '//@version=6\nindicator("Cross")\nalertcondition(close > open, "Up", "up")\n',
    '//@version=6\nindicator("Says its plot")\nalertcondition(close > open, "Up", "at {{plot_0}}")\n',
    '//@version=6\nindicator("Calls")\nif close > open\n    alert("up")\n',
)
LIBRARY = '//@version=6\nlibrary("Lib")\nexport f() => 1\n'
TITLES = ("Up", "Down", "Exit", "Note")
ACTIONS = ("long", "short", "close-position", "message", "ignore")
NAMES = ("Cross on US100", "It's a \"cross\"", "Claude · cross", "Kernel é", "R60", "New")
CHARTS = (*({"type": "time", "timeframe": name} for name in ("10S", "10S", "10S", "20S", "30S", "1", "5")), *({"type": "range", "ticks": ticks} for ticks in (25, 40, 60)))


def pin(name: str, source: str, version: int) -> dict:
    digest = hashlib.sha256(source.encode()).hexdigest()
    return {"id": digest[:12], "name": name, "version": version, "sha256": digest}


def mapped(draw) -> list[dict]:
    """What the alerts of a rule become: one at least a signal."""
    titles = draw.sample(TITLES, draw.randint(1, 4))
    return [{"title": title, "action": draw.choice(ACTIONS[:4] if place == 0 else ACTIONS)} for place, title in enumerate(titles)]


def a_rule(draw, number: int, mode: str, epics) -> dict:
    source = draw.choice(SOURCES[:1] * 3 + SOURCES)
    rule = {
        "id": hashlib.sha256(f"rule {number}".encode()).hexdigest()[:12], "name": draw.choice(NAMES), "mode": mode,
        "asset": {"provider": "capital", "key": draw.choice(epics)}, "side": draw.choice(("bid", "bid", "ask")), "bars": draw.choice(CHARTS),
        "script": pin("Script", source, draw.randint(1, 9)), "libraries": [pin("Lib", LIBRARY, 2)] if draw.random() < 0.15 else [],
        "inputs": [{"id": f"in_{place}", "value": draw.choice((8, 2.5, True, "text"))} for place in range(draw.randint(0, 2))],
        "alerts": mapped(draw), "alert_calls": draw.choice(("ignore", "ignore", "message")), "confidence_plot": draw.choice((None, None, "Confidence")),
        "indice": draw.choice(("us100", "us100", "us100", "dax")), "made_by": draw.choice((None, None, "claude")),
    }
    if draw.random() < 0.3:
        rule["history_days"] = draw.choice((None, 0, 0, 1))
    return rule


# ── the story ──

USUAL = dict(
    rules=(1, 3), live=0.45, epics=("US100", "US100", "US100", "DE40"), edits=0.04, alert=0.25, continued=0.85, let_go=0.03, heap=0.5, differs=0.05,
    refuses=0.02, dies=0.01, gone=0.01, slow=0.02, asks=0.08, no_start=0.02, database=0.004, web=0.03, telegram=0.05, late=0.03, unwritten=0.03,
    sources=("engine", "engine", "engine", "tradingview", None), restarts=False, lasts=(35, 80), never_written=0.0, behind=(0,),
)
STORIES = (
    dict(rules=(2, 2), live=0.5),
    dict(let_go=0.4, heap=0.8, epics=("US100",)),
    dict(differs=0.6, let_go=0.1, heap=0.3, restarts=True, lasts=(60, 95)),
    dict(dies=0.18, gone=0.06, rules=(2, 4), lasts=(45, 95)),
    dict(refuses=0.25, edits=0.2),
    dict(database=0.09),
    dict(web=0.6, live=0.9, alert=0.6, rules=(1, 2), sources=("engine",), epics=("US100",)),
    dict(web=0.8, live=1.0, alert=0.4, rules=(1, 1), sources=("engine",), epics=("US100",)),
    dict(edits=0.6, rules=(2, 4)),
    dict(slow=0.45, rules=(3, 5), live=0.25, lasts=(50, 100)),
    dict(restarts=True, history=True, lasts=(60, 95)),
    dict(late=0.6, alert=0.5, live=0.8),
    dict(behind=(21, 25, 32, 45), alert=0.6, live=0.9, sources=("engine",)),
    dict(no_start=0.6, telegram=0.5, lasts=(60, 100)),
    dict(live=1.0, rules=(2, 3), sources=("engine", "tradingview")),
    dict(asks=0.7, epics=("US100", "DE40", "GOLD")),
    dict(unwritten=0.5, gone=0.05),
    dict(never_written=0.6, epics=("US100", "GOLD"), edits=0.1),
    dict(edits=0.15, let_go=0.1, differs=0.15, refuses=0.05, dies=0.05, gone=0.03, slow=0.1, asks=0.2, no_start=0.1, database=0.03, web=0.3, telegram=0.2, late=0.15, unwritten=0.1),
)
HEAP = "the runner's heap would be 72 % full at its next check, past the 60 % it may be at holding runs"
DIFFERS = 'alertcondition "Up" at 2026-10-15T08:00:00Z only in the whole run'
AWAY = ["ConnectionResetError", "the connection is closed"]


class Spoken(logging.Handler):
    """The engine's log lines, which are lines of the story."""

    def __init__(self, story):
        super().__init__(logging.DEBUG)
        self.story = story

    def emit(self, record):
        lines = self.story.beside if record.name.endswith(".monitoring") else self.story.lines
        lines.append([self.story.at(), "log", brief([record.levelname, record.name, record.getMessage()]), 0, "{}"])


class Runner:
    """A runner as the engine knows it. It answers what is drawn, and holds what it was given to hold."""

    def __init__(self, story, name):
        self.story, self.name = story, name
        self.running, self.starts, self.versions, self.asked = False, 0, {}, 0
        self.held = {}  # the rules whose runs it was asked to continue, and why each runs whole (None: it continues)

    def memory_mb(self):
        return (200 + self.asked / 2, 210.5 + self.asked / 2) if self.running else (None, None)

    async def start(self):
        self.starts += 1
        self.held = {}
        if self.story.happens("no_start"):
            await self.story.call("start", self.name, {"raises": ["RunnerDown", self.story.draw.choice(("The Pine runner did not say what it is within 15 s", "[Errno 2] No such file"))]}, 0.4)
        self.versions = {"pinets": "0.13.1+zone-format", "node": "v24.1.0"}
        await self.story.call("start", self.name, {"gives": self.versions}, self.story.a_moment())
        self.running = True
        return self.versions

    async def stop(self):
        self.running = False
        await self.story.call("stop", self.name, {}, self.story.a_moment())

    def _mode(self, rule) -> dict:
        whole = self.held[rule]
        return {"continued": whole is None, "whole": whole, **({"heap": True} if whole == HEAP else {})}

    def _lets_go(self) -> str:
        return HEAP if self.story.happens("heap") else "the runner's reason"

    async def request(self, message: dict) -> dict:
        story, draw, rule, op = self.story, self.story.draw, message["rule"], message["op"]
        self.asked += 1
        given = {**message, "bars": in_short(message["bars"])} if "bars" in message else message
        takes = draw.choice((0, 0.0004, 0.003, 0.012345, 0.25)) * (1 + draw.random())
        if op != "unload" and story.happens("slow"):
            takes = draw.choice((0.7, 1.2, 2.5, 4, 7, 11, 13)) * (1 + draw.random() / 5)
        reply = {}
        if draw.random() < 0.5 * story.of["gone"]:
            reply["gone"] = True
        if story.happens("dies"):
            reply = {"raises": ["RunnerDown", draw.choice(("The Pine runner ended (exit code 9)", "The Pine runner took longer than 30 s"))], "gone": True}
        elif op != "check" and story.happens("refuses"):
            reply |= {"raises": ["RunnerFailed", draw.choice(({"message": "Undeclared identifier", "file": "script", "line": 4}, {"message": f"No rule {rule} is loaded"}, {"message": "x" * 1200}))]}
        elif op == "check" and draw.random() < 0.2 * story.of["differs"]:
            self.held[rule] = "a whole run of it failed"
            reply |= {"raises": ["RunnerFailed", {"message": "Undeclared identifier", "line": 4}]}
        elif op == "unload":
            reply |= {"gives": {"ok": True}}
        elif op == "check":
            reply |= {"gives": self._checked(rule)}
        else:
            reply |= {"gives": self._ran(message)}
            if story.happens("asks"):
                reply["asks"] = [story.an_ask(message) for _ in range(draw.randint(1, 3))]
        if reply.get("gone"):
            self.running = False
        answer = await story.call("request", [self.name, given], reply, takes)
        for ask in reply.get("asks", ()):
            try:
                said = in_short(await story.engine.answer_series(ask))
            except Exception as e:
                said = str(e)
            await story.call("series", said, {})
        return answer

    def _checked(self, rule) -> dict:
        story, draw = self.story, self.story.draw
        same, differences = draw.choice((True, True, True, True, None)), []
        if story.happens("differs"):
            same, differences = False, draw.choice(([DIFFERS], [DIFFERS, "x" * 1100, "3", "4"], []))
            self.held[rule] = draw.choice((None, f"a whole run differed from its continued run: {DIFFERS}"))
        elif story.happens("let_go"):
            self.held[rule] = self._lets_go()
        answer = {"ok": True, "op": "check", "bars": draw.randint(1, 9000), "compared": 0 if same is None else draw.randint(1, 60), "from": None if same is None else 0,
                  "same": same, "differences": differences, "milliseconds": draw.randint(0, 4000), **self._mode(rule)}
        if same is False:
            answer |= {"continued": False}
        return answer

    def _ran(self, message: dict) -> dict:
        story, draw, rule, bars = self.story, self.story.draw, message["rule"], message["bars"]
        if message["op"] == "load":
            self.held.pop(rule, None)
            if message["continued"]:
                self.held[rule] = None if story.happens("continued") else draw.choice((HEAP, "its script reads barstate.islast"))
        elif self.held.get(rule, "") is None and story.happens("let_go"):
            self.held[rule] = self._lets_go()
        alerts, plots = [], {}
        for bar in bars[-5:]:
            for _ in range(2):
                if story.happens("alert"):
                    alerts.append(story.an_alert(bar[0]))
            if draw.random() < 0.6:
                plots.setdefault("Confidence", {})[str(bar[0])] = draw.choice((1.25, 0.0, 2, 7.5, None))
        if draw.random() < 0.1:
            alerts.append(story.an_alert(bars[0][0] - 10_000))
        warnings = draw.choice(([], [], ["One.", "Two."]))
        return {"ok": True, "op": message["op"], "bars": len(bars) + draw.randint(0, 5000), "milliseconds": draw.randint(0, 3000), "alerts": alerts, "plots": plots,
                "warnings": warnings, **(self._mode(rule) if rule in self.held else {})}


class Story:
    """What happens around an engine, drawn as it asks."""

    def __init__(self, draw: random.Random, happens: dict):
        self.draw, self.of = draw, {**USUAL, **happens}
        self.lines, self.beside, self.snapshots = [], [], []
        minute = draw.randrange(24 * 60)
        restart = 1_792_000_000 - 1_792_000_000 % 86_400 + draw.randrange(200) * 86_400 + minute * 60
        self.begins = round(restart + (draw.uniform(-50, -15) if self.of["restarts"] else draw.uniform(60, 1500)), 6)
        self.recorded_from = max(restart - 900 - (86_400 if self.of["restarts"] else 0), int(self.begins) - 1800)
        self.lasts = round(draw.uniform(*self.of["lasts"]), 6)
        self.section = {
            "enabled": True, "history_days": draw.choice((0, 0, 0, 1)), "restart_time": f"{minute // 60:02d}:{minute % 60:02d}",
            "max_signal_age_seconds": draw.choice((5, 12, 60)), "stale_feed_seconds": draw.choice((20, 30, 90)), "shadow_seconds_per_tick": draw.choice((1, 1, 2, 5)),
            "request_timeout_seconds": draw.choice((1, 3)), "monitoring_days": draw.choice((1, 3, 7)), "runner_memory_mb": draw.choice((512, 1024)),
        }
        self.sources = {name: source for name in ("us100", "dax") if (source := draw.choice(self.of["sources"])) is not None}
        self.rules = [a_rule(draw, number, "live" if draw.random() < self.of["live"] else "shadow", self.of["epics"]) for number in range(draw.randint(*self.of["rules"]))]
        self.made, self.refused, self.unreadable = len(self.rules), {}, False
        self.written, self.journaled, self.tokens, self.behind = {}, set(), 0, draw.choice(self.of["behind"])
        self.again = []  # what the web server answers to the next signals, whatever is drawn
        self.live, self.shadow = Runner(self, "live"), Runner(self, "shadow")
        # What is written beside the ticks has a draw of its own: which of the two asks first is nobody's to say.
        self.luck = random.Random(draw.random())

    def at(self) -> int:
        return round((self.loop.time() - self.begins) * 1e6)

    def happens(self, what: str) -> bool:
        return self.draw.random() < self.of[what]

    def a_moment(self) -> float:
        return self.draw.choice((0, 0, 0.0007, 0.0031, 0.02))

    async def call(self, what: str, given, reply: dict, takes: float = 0.0, lines: list | None = None):
        takes = round(takes, 6)
        (self.lines if lines is None else lines).append([self.at(), what, brief(given), round(takes * 1e6), json.dumps(reply)])
        if takes:
            await asyncio.sleep(takes)
        if "raises" in reply:
            raise self.failure(*reply["raises"])
        return reply.get("gives")

    @staticmethod
    def failure(kind: str, words) -> Exception:
        import httpx

        from src.ta_engine.runner import RunnerDown, RunnerFailed

        known = {"RunnerDown": RunnerDown, "RunnerFailed": RunnerFailed, "ConnectionResetError": ConnectionResetError}
        failure = known.get(kind) or getattr(httpx, kind, None) or type(kind, (Exception,), {})
        return failure(words)

    async def of_the_database(self, what: str, given, gives, lines=None):
        if self.happens("database"):
            return await self.call(what, given, {"raises": AWAY}, 0.05)
        return await self.call(what, given, {"gives": gives}, self.a_moment())

    # the rules' file

    def snapshot(self):
        from src.ta_engine.rules import EngineRule, RulesSnapshot

        if self.snapshots and self.happens("edits"):
            for _ in range(self.draw.choice((1, 1, 2))):
                self.edit()
        # What is written there: the rules, why others cannot run, the indices on which more than one is live.
        live = [rule["indice"] for rule in self.rules if rule["mode"] == "live"]
        contested = sorted({indice for indice in live if live.count(indice) > 1})
        rules, refused = ([], {"*": "rules.json is not JSON"}) if self.unreadable else (self.rules, self.refused)
        written = json.dumps([rules, refused, contested])
        if written not in self.snapshots:
            self.snapshots.append(written)
        away = self.happens("database")
        self.lines.append([self.at(), "rules", "null", 0, json.dumps({"raises": AWAY} if away else {"gives": self.snapshots.index(written)})])
        if away:
            raise self.failure(*AWAY)
        sources = {pin("", source, 0)["sha256"]: source for source in (*SOURCES, LIBRARY)}
        rules, refused, contested = json.loads(written)
        Epic.places.clear()
        for rule in rules:
            rule["asset"]["key"] = Epic(rule["asset"]["key"])
        return RulesSnapshot(
            rules=tuple(EngineRule(rule, sources[rule["script"]["sha256"]], tuple({**entry, "source": sources[entry["sha256"]]} for entry in rule["libraries"])) for rule in rules),
            errors=refused, contested=frozenset(contested),
        )

    def edit(self) -> None:
        draw = self.draw
        what = draw.choice(("mode", "mode", "mode", "name", "inputs", "alerts", "alerts", "calls", "plot", "history", "delete", "add", "refuse", "again", "file", "bars"))
        rule = draw.choice(self.rules) if self.rules else None
        if what == "file":
            self.unreadable = not self.unreadable
        elif what == "again":
            self.refused, self.unreadable = {}, False
        elif what == "add" or rule is None:
            self.rules.append(a_rule(draw, self.made, draw.choice(("live", "shadow", "off")), self.of["epics"]))
            self.made += 1
        elif what in ("delete", "refuse"):
            self.rules.remove(rule)
            if what == "refuse":
                self.refused[rule["id"]] = draw.choice(("The script changed on disk", "No valid indice"))
        else:
            rule |= {
                "mode": {"mode": draw.choice(("off", "shadow", "live"))}, "name": {"name": draw.choice(NAMES)}, "alerts": {"alerts": mapped(draw)},
                "inputs": {"inputs": [{"id": "in_0", "value": draw.randint(1, 99)}]}, "calls": {"alert_calls": draw.choice(("ignore", "message"))},
                "plot": {"confidence_plot": draw.choice((None, "Confidence"))}, "history": {"history_days": draw.choice((None, 0, 1))}, "bars": {"bars": draw.choice(CHARTS)},
            }[what]

    # the feed's tables

    def _covered(self) -> int | None:
        if self.of["never_written"] and self.at() / 1e6 < self.of["never_written"] * self.lasts:
            return None
        now = self.loop.time()
        boundary = int(now - now % 10)
        while True:
            if boundary not in self.written:
                late = self.draw.choice((0.4, 0.9, 3, 12, 31, 60, 95)) if self.happens("late") else self.draw.uniform(0.012, 0.065)
                self.written[boundary] = round(boundary + self.behind + late, 6)
            if self.written[boundary] <= now:
                return boundary
            boundary -= 10

    async def covered_until(self):
        return await self.of_the_database("covered", None, self._covered())

    async def instrument(self, epic):
        return await self.of_the_database("instrument", epic, INSTRUMENTS.get(str(epic)))

    async def rows(self, instrument, start, end):
        found = recorded(instrument, max(start, self.recorded_from), end)
        await self.of_the_database("rows", [instrument, start, end], len(found))
        return found

    def an_ask(self, message) -> dict:
        draw, now = self.draw, int(self.loop.time() * 1000)
        return {
            "ticker": draw.choice(("CAPITAL_US100", "CAPITAL_US100", "CAPITAL_US100.ASK", "CAPITAL_DE40", "CAPITAL_US100.R40", "CAPITAL_DE40.ASK.R60", "CAPITAL_GOLD", "DUKASCOPY_US100", "it's")),
            "timeframe": draw.choice(("1", "5", "10S", "30S", "5S", "")), "from": draw.choice((None, None, now - 600_000)), "to": draw.choice((None, None, now - 120_000.0)),
        }

    def an_alert(self, time) -> dict:
        draw = self.draw
        said = draw.choice(('{"action": "long"}', '{"action": "close-position", "indice": "us100"}', '{"action": "close-long"}', "up at {{close}}", ""))
        if draw.random() < 0.02:
            said = "x" * 2100
        if draw.random() < 0.2:
            return {"type": "alert", "id": f"alert_{draw.randrange(2)}", "title": None, "message": said, "time": time}
        place = draw.randrange(len(TITLES))
        return {"type": "alertcondition", "id": f"alertcondition_{place}", "title": TITLES[place], "message": said, "time": time}

    # the journal

    async def journal_signal(self, signal):
        key, again = (signal["rule_id"], signal["bar_time"], signal["alert_key"]), self.draw.random() < 0.02
        identity = None if key in self.journaled or again else len(self.journaled) + 1
        self.journaled.add(key)
        return await self.of_the_database("journal", signal, identity)

    async def complete_signal(self, signal_id, outcome, *, sent_at=None, http_status=None, signal_uuid=None, detail=None):
        await self.of_the_database("complete", [signal_id, outcome, sent_at, http_status, signal_uuid, detail], None)

    async def write_state(self, state):
        if state["state"] == "error":
            # The tick that failed was handed over just before: whether its rows still wait is the luck of what writes them.
            state["figures"]["monitoring"]["waiting"] = None
        await self.of_the_database("state", state, None)

    async def write_rule_states(self, states):
        await self.of_the_database("rule states", states, None)

    # the web server and Telegram

    async def token(self):
        self.tokens += 1
        if self.happens("web") and self.draw.random() < 0.5:
            return await self.call("token", None, {"raises": [self.draw.choice(("CredentialsUnavailable", "NoWebServerToken")), "words that are not said"]}, self.a_moment())
        return await self.call("token", None, {"gives": f"token-{self.tokens}"}, self.a_moment())

    async def post(self, url, *, json, headers, timeout):  # noqa: A002
        import httpx

        draw, takes = self.draw, self.draw.choice((0.002, 0.0041, 0.03))
        reply = {"gives": [200, '{"status": "success", "signal_uuid": "5e1f2a3b-0000-4000-8000-%012x"}' % draw.randrange(1 << 40)]}
        if self.again:
            reply = self.again.pop()
        elif self.happens("web"):
            reply = draw.choice((
                {"raises": ["ConnectError", "All connection attempts failed"]}, {"raises": ["ConnectError", "All connection attempts failed"]}, {"raises": ["ReadError", ""]},
                {"raises": ["RemoteProtocolError", "Server disconnected without sending a response."]}, {"raises": ["ReadTimeout", ""]}, {"raises": ["ConnectTimeout", ""]},
                {"gives": [401, ""]}, {"gives": [401, "{}"]}, {"gives": [503, "unavailable é" * 40]}, {"gives": [400, ""]}, {"gives": [200, "not JSON"]}, {"gives": [200, '{"signal_uuid": 5}']},
            ))
            self.again = [reply] * draw.choice((0, 0, 1, 2, 5))
        if "raises" in reply or reply["gives"][0] != 200:
            takes = timeout if "Timeout" in str(reply) else draw.choice((0.0005, 0.02, 0.9))
        answer = await self.call("post", [url, json, dict(sorted(headers.items())), float(timeout)], reply, takes)
        return httpx.Response(answer[0], content=answer[1].encode())

    async def tell(self, message):
        if self.happens("telegram"):
            if self.draw.random() < 0.4:
                return await self.call("tell", message, {}, 30)
            return await self.call("tell", message, {"raises": ["Unreachable", "Telegram did not answer"]}, 0.2)
        await self.call("tell", message, {}, self.a_moment())

    # what is written beside the ticks

    async def write_monitoring(self, ticks, runs):
        given = [[{name: value for name, value in tick.items() if name not in OF_THE_MACHINE} for tick in ticks], runs]
        await self._beside("write", given, {})

    async def purge_monitoring(self, before):
        return await self._beside("purge", before, {"gives": self.luck.choice((0, 0, 12))})

    async def _beside(self, what, given, reply):
        takes = self.luck.randrange(100, 9000) / 1e6
        if self.luck.random() < self.of["unwritten"]:
            reply, takes = self.luck.choice((({"raises": AWAY}, takes), ({"raises": AWAY}, takes), ({}, 14.0 + takes), ({}, 4.0 + takes)))
        return await self.call(what, given, reply, takes, self.beside)

    # and the story itself

    async def told(self) -> None:
        from src.ta_engine.engine import Engine
        from src.ta_engine.monitoring import Monitoring, read_memory
        from src.ta_engine.sender import SignalSender
        from src.ta_engine.settings import TaEngineSettings

        polling = {"service_url": "http://web.test/"}
        settings = TaEngineSettings.from_config(SimpleNamespace(get_config_value=lambda path, default=None: {
            "trade.config.ta_engine": self.section, "trade.config.signal_polling": polling}.get(path, default)))
        self.engine = Engine(
            settings=settings, rules=self.snapshot, source=self, runner=self.live, shadow_runner=self.shadow, journal=self, notify=self.tell, clock=self.loop.time, version="0.1",
            sender=SignalSender(settings.service_url, self.token, SimpleNamespace(post=self.post), settings.request_timeout_seconds),
            monitoring=Monitoring(self, days=settings.monitoring_days, clock=self.loop.time, memory=lambda runners: read_memory(runners, "/nowhere", "/nowhere")),
            signal_sources=self.sources,
        )
        self.engine._epics = ByName()
        running = asyncio.ensure_future(self.engine.run())
        await asyncio.sleep(self.lasts)
        self.engine.stop()
        await running
        # As the service ends (src/ta_engine/__init__.py).
        await self.engine.monitoring.flush(2)
        if (writing := self.engine.monitoring._task) is not None and not writing.done():
            writing.cancel()
        await self.live.stop()
        await self.shadow.stop()

    def tell_it(self) -> dict:
        self.loop = Hurried(self.begins)
        logger, spoken = logging.getLogger("src.ta_engine"), Spoken(self)
        level, passed_on = logger.level, logger.propagate
        logger.addHandler(spoken)
        logger.setLevel(logging.DEBUG)
        logger.propagate = False
        try:
            self.loop.run_until_complete(self.told())
            self.loop.run_until_complete(asyncio.sleep(0))
        finally:
            logger.removeHandler(spoken)
            logger.setLevel(level)
            logger.propagate = passed_on
            self.loop.close()
        return {
            "begins": round(self.begins * 1e6), "lasts": round(self.lasts * 1e6), "recorded_from": self.recorded_from, "section": json.dumps(self.section), "sources": json.dumps(self.sources),
            "snapshots": self.snapshots, "lines": self.lines, "beside": self.beside,
        }


# The stories kept, by their kind and the seed of their draw: few, chosen to go nearly every way the code has. The others
# need a thousand drawn ones (--scale 50).
CHOSEN = (
    (7, 9), (7, 0), (18, 0), (2, 10), (0, 1), (15, 0), (5, 1), (7, 4), (13, 9), (18, 9), (4, 10), (2, 7), (16, 3), (9, 4), (17, 6), (5, 2), (1, 0), (18, 6),
)


@answers(ENGINE, "stories", count=max(1, len(CHOSEN)))
def stories(draw, count):
    """The engine through a minute or so of each kind of trouble."""
    for number in range(count):
        if number < len(CHOSEN):
            kind, seed = CHOSEN[number]
            yield Story(random.Random(seed), STORIES[kind]).tell_it()
        else:
            yield Story(draw, STORIES[number % len(STORIES)]).tell_it()


@answers(ENGINE, "sources", count=len(SOURCES) + 1)
def sources(draw, count):
    """The scripts of the stories, which their rules name by their digest."""
    for source in (*SOURCES, LIBRARY)[:count]:
        yield {"sha256": hashlib.sha256(source.encode()).hexdigest(), "source": source}
