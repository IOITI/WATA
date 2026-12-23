"""
The TA engine (src/ta_engine): its bars against the admin's charts', the rules
it reads, what an alert becomes, the runner's protocol, and the engine's guards:
a shadow rule never sends, history never sends, a stale bar or feed never sends.
"""

import asyncio
import hashlib
import json
import os
import random
import shutil
import sys
import textwrap
import types
from datetime import datetime, timedelta, timezone

import pytest

asyncpg_stub = types.ModuleType("asyncpg")
asyncpg_stub.Pool = object
asyncpg_stub.Record = dict
asyncpg_stub.create_pool = None
sys.modules.setdefault("asyncpg", asyncpg_stub)

from src.admin.data import aggregate  # noqa: E402
from src.admin.prices import range_bars, range_rows, range_volumes  # noqa: E402
from src.admin.ta_rules import RuleStore  # noqa: E402
from src.admin.ta_scripts import ScriptStore  # noqa: E402
from src.ta_engine.bars import RangeBars, TimeBars, bucket_end  # noqa: E402
from src.ta_engine.engine import CHECK_SECONDS, NOT_SOURCE, Engine  # noqa: E402
from src.ta_engine.monitoring import Monitoring  # noqa: E402
from src.ta_engine.rules import read_rules  # noqa: E402
from src.price_history.process import exit_said  # noqa: E402
from src.ta_engine.runner import NodeRunner, RunnerDown, RunnerFailed, find_node, runner_command  # noqa: E402
from src.ta_engine.sender import Sent  # noqa: E402
from src.ta_engine.settings import TaEngineSettings  # noqa: E402
from src.ta_engine.signals import CLOSE_WITH_ENTRY, Candidate, interpret, iso_seconds, payload, settled  # noqa: E402
from src.ta_engine.tickers import Ticker, parse_ticker  # noqa: E402

# Thursday 15 Oct 2026, 08:00:00 UTC.
T0 = 1792051200
SCRIPT = """//@version=6
indicator("Cross")
fast = input.int(5, "Fast")
plot(ta.ema(close, fast), "Fast")
plot(close / 10000, "Confidence")
alertcondition(ta.crossover(ta.ema(close, fast), ta.ema(close, 13)), title = "Up", message = '{"action": "long", "indice": "us100"}')
alertcondition(ta.crossunder(ta.ema(close, fast), ta.ema(close, 13)), title = "Down", message = '{"action": "short"}')
"""


def ten_second_rows(start: int, count: int, seed: int = 7, *, with_ask: bool = True) -> list[tuple]:
    rng = random.Random(seed)
    price = 25_000.0
    rows = []
    for index in range(count):
        opened = price
        closed = round(opened + rng.uniform(-6, 6), 1)
        high = round(max(opened, closed) + rng.uniform(0, 2), 1)
        low = round(min(opened, closed) - rng.uniform(0, 2), 1)
        price = closed
        ask = (round(opened + 1.2, 1), round(high + 1.2, 1), round(low + 1.2, 1), round(closed + 1.2, 1))
        if not with_ask or index % 17 == 5:
            ask = (None, None, None, None)
        rows.append((start + 10 * index, opened, high, low, closed, *ask, rng.randint(1, 30)))
    return rows


# ── tickers ──


@pytest.mark.parametrize("text, expected", [
    ("CAPITAL_US100", Ticker("capital", "US100")),
    ("CAPITAL:capital_us100.ask", Ticker("capital", "US100", "ask")),
    ("DUKASCOPY_US100.R60.ASK", Ticker("dukascopy", "us100", "ask", 60)),
    ("SAXO_12.R5", Ticker("saxo", "12", "bid", 5)),
    ("CAPITAL_US100.R0", None),
    ("SKILLING:US100", None),
    ("SAXO_0", None),
])
def test_tickers_are_read_as_the_pages_read_them(text, expected):
    assert parse_ticker(text) == expected
    if expected is not None:
        assert parse_ticker(expected.text()) == expected


# ── bars, as the admin's charts make them ──


@pytest.mark.parametrize("seconds", [20, 30, 45, 60, 90, 300, 900, 3600])
@pytest.mark.parametrize("side", ["bid", "ask"])
def test_bars_of_minutes_are_the_charts_bars(seconds, side):
    rows = ten_second_rows(T0 - 37 * 60, 2000)
    covered = rows[-1][0] + 10

    built = []
    builder = TimeBars(seconds, side)
    for start in range(0, len(rows), 37):
        built += builder.add(rows[start:start + 37], rows[min(start + 37, len(rows)) - 1][0] + 10)

    expected = []
    for bucket in aggregate(rows, seconds, 100_000):
        prices = bucket[1:5] if side == "bid" else bucket[5:9]
        if None in prices or bucket_end(bucket[0], seconds) > covered:
            continue
        expected.append([bucket[0] * 1000, *prices, bucket[9], bucket_end(bucket[0], seconds) * 1000])
    assert built == expected and len(built) > 1


def test_a_bar_of_45_seconds_is_final_and_ends_with_its_last_ten_seconds():
    rows = ten_second_rows(T0, 9)
    builder = TimeBars(45, "bid")

    # The ten seconds from 40 to 50 begin in the bar of T0: it waits for them.
    assert builder.add(rows[:5], T0 + 40) == []
    (first,) = builder.add([], T0 + 50)
    assert (first[0], first[6]) == (T0 * 1000, (T0 + 50) * 1000)
    assert first[1] == rows[0][1] and first[4] == rows[4][4]
    # The next holds the ten seconds from 50 to 80, and ends at its own end.
    (second,) = builder.add(rows[5:], T0 + 90)
    assert (second[0], second[6]) == ((T0 + 45) * 1000, (T0 + 90) * 1000)
    assert second[1] == rows[5][1] and second[4] == rows[8][4]
    assert [bucket_end(start, 45) for start in (0, 45, 90, 135)] == [50, 90, 140, 180]


def test_a_bucket_is_final_once_all_its_ten_seconds_are_recorded():
    rows = ten_second_rows(T0, 9)
    builder = TimeBars(60, "bid")

    assert builder.add(rows[:6], T0 + 50) == []
    assert [bar[0] for bar in builder.add([], T0 + 60)] == [T0 * 1000]
    # The next minute is not over before the feed says so.
    assert builder.add(rows[6:], T0 + 90) == []


@pytest.mark.parametrize("side", ["bid", "ask"])
@pytest.mark.parametrize("ticks", [20, 60, 150])
def test_range_bars_are_the_charts_range_bars(side, ticks):
    rows = ten_second_rows(T0, 3000, seed=11)
    # A pause in the data: the bar in progress ends there.
    rows = rows[:1500] + [(row[0] + 3600, *row[1:]) for row in rows[1500:]]

    builder = RangeBars(ticks, 1, side)
    built = []
    for start in range(0, len(rows), 50):
        built += builder.add(rows[start:start + 50])

    present = [row for row in rows if side == "bid" or row[5] is not None]
    columns = slice(1, 5) if side == "bid" else slice(5, 9)
    times = [row[0] for row in present]
    charts = range_bars(
        times, *zip(*[row[columns] for row in present]), ticks=ticks, decimals=1, limit=100_000,
    )
    volumes = range_volumes(charts, times, [row[9] for row in present])
    ended = [row for row, bar in zip(range_rows(charts, 1, volumes=volumes), charts) if bar is not charts[-1] or bar.complete]
    expected = [[row[0] * 1000, row[1], row[2], row[3], row[4], row[10], row[6] * 1000] for row in ended]
    # The chart's last bar is still growing: the engine waits for it to end.
    assert built == expected[:len(built)] and len(expected) - len(built) <= 1 and len(built) > 10
    assert any(not bar.complete for bar in charts[:-1])


# ── settings ──


def test_the_engine_is_off_unless_switched_on():
    class Config:
        def __init__(self, values):
            self.values = values

        def get_config_value(self, key, default=None):
            return self.values.get(key, default)

    assert TaEngineSettings.from_config(Config({})) == TaEngineSettings()
    assert TaEngineSettings().enabled is False and TaEngineSettings().history_days == 1
    settings = TaEngineSettings.from_config(Config({
        "trade.config.ta_engine": {"enabled": True, "history_days": 3, "restart_time": "22:05"},
        "trade.config.signal_polling": {"service_url": "http://web_server1:80/"},
    }))
    assert (settings.enabled, settings.history_days, settings.restart_minute) == (True, 3, 22 * 60 + 5)
    assert settings.service_url == "http://web_server1:80"
    for wrong in ({"enabled": "yes"}, {"history_days": 31}, {"restart_time": "9:15"}, {"max_signal_age_seconds": 1},
                  {"shadow_runner_memory_mb": 64}, {"shadow_seconds_per_tick": 9}, {"shadow_seconds_per_tick": 0},
                  {"monitoring_days": 0}, {"monitoring_days": 31}, {"monitoring_days": True}):
        with pytest.raises(ValueError, match="trade.config.ta_engine"):
            TaEngineSettings.from_config(Config({"trade.config.ta_engine": wrong}))
    shadow = TaEngineSettings.from_config(Config({"trade.config.ta_engine": {"shadow_runner_memory_mb": 384, "shadow_seconds_per_tick": 3}}))
    assert (shadow.shadow_runner_memory_mb, shadow.shadow_seconds_per_tick) == (384, 3)
    assert (TaEngineSettings().shadow_runner_memory_mb, TaEngineSettings().shadow_seconds_per_tick) == (256, 5)
    # What the engine measures of itself is kept a week, or as long as the configuration says, a month at most.
    assert TaEngineSettings().monitoring_days == 7
    assert TaEngineSettings.from_config(Config({"trade.config.ta_engine": {"monitoring_days": 30}})).monitoring_days == 30


# ── the rules, as the engine reads them ──


@pytest.fixture
def scripts(tmp_path):
    return ScriptStore(str(tmp_path / "ta"))


def make_rule(scripts, *, mode="shadow", name="Cross on US100", made_by=None, **changes):
    script = next((meta for meta in scripts.scripts() if meta["name"] == "Cross"), None) or scripts.create("Cross", SCRIPT)
    rules = RuleStore(scripts)
    fields = {
        "name": name,
        "asset": {"provider": "capital", "key": "US100"},
        "side": "bid",
        "bars": {"type": "time", "timeframe": "1"},
        "script": {"id": script["id"], "version": script["version"]},
        "inputs": [{"id": "in_0", "value": 8}],
        "alerts": [{"title": "Up", "action": "long"}, {"title": "Down", "action": "message"}],
        "alert_calls": "ignore",
        "confidence_plot": None,
        "indice": "us100",
        **changes,
    }
    created = rules.create(fields, rules.load()["revision"], made_by=made_by)["rule"]
    if mode != "shadow":
        rules.set_mode(created["id"], mode, rules.load()["revision"])
    return rules.rule(created["id"])


def test_the_engine_reads_each_rule_with_its_pinned_sources(scripts):
    rule = make_rule(scripts)

    snapshot = read_rules(scripts.root)

    assert [engine_rule.id for engine_rule in snapshot.rules] == [rule["id"]]
    engine_rule = snapshot.rules[0]
    assert engine_rule.source == SCRIPT and engine_rule.inputs() == {"in_0": 8}
    assert engine_rule.ticker().text() == "CAPITAL_US100" and engine_rule.timeframe() == "1"
    assert snapshot.errors == {} and snapshot.contested == frozenset()


def test_a_source_changed_on_disk_is_not_run(scripts):
    rule = make_rule(scripts)
    with open(os.path.join(scripts.root, "scripts", rule["script"]["id"], "v0001.pine"), "a") as source:
        source.write("// edited\n")

    snapshot = read_rules(scripts.root)

    assert snapshot.rules == () and "changed on disk" in snapshot.errors[rule["id"]]


def test_a_rule_edited_by_hand_into_something_wrong_is_not_run(scripts):
    rule = make_rule(scripts)
    path = os.path.join(scripts.root, "rules.json")
    stored = json.load(open(path))
    stored["rules"][0]["bars"] = {"type": "time", "timeframe": "5S"}
    json.dump(stored, open(path, "w"))

    snapshot = read_rules(scripts.root)

    assert snapshot.rules == () and "10 seconds to a day" in snapshot.errors[rule["id"]]


def test_two_live_rules_on_one_indice_contest_it(scripts):
    make_rule(scripts, mode="live")
    second = make_rule(scripts, name="Second", indice="de40")
    path = os.path.join(scripts.root, "rules.json")
    stored = json.load(open(path))
    for entry in stored["rules"]:
        entry["mode"], entry["indice"] = "live", "us100"
    json.dump(stored, open(path, "w"))

    assert read_rules(scripts.root).contested == frozenset({"us100"})
    assert second["id"]


# ── what an alert becomes ──

BAR = [(T0 - 60) * 1000, 25_000.0, 25_010.5, 24_990.0, 25_004.2, 42, T0 * 1000]
RULE = {
    "id": "0123456789ab", "indice": "us100", "alert_calls": "ignore", "confidence_plot": None,
    "alerts": [{"title": "Up", "action": "long"}, {"title": "Down", "action": "message"}, {"title": "Quiet", "action": "ignore"}],
}


def alert(title, message="", kind="alertcondition", **more):
    return {"type": kind, "id": f"{kind}_0", "title": title, "message": message, "time": BAR[0], **more}


def test_an_alert_is_mapped_by_its_title_or_ignored():
    long = interpret(RULE, alert("Up"), bar=BAR, ticker="CAPITAL_US100", timeframe="1", plots={}, now=T0 + 2)

    assert (long.action, long.key, long.confidence, long.detail) == ("long", "alertcondition:Up", None, None)
    assert interpret(RULE, alert("Quiet"), bar=BAR, ticker="X", timeframe="1", plots={}, now=T0) is None
    assert interpret(RULE, alert("Unknown"), bar=BAR, ticker="X", timeframe="1", plots={}, now=T0) is None
    assert interpret(RULE, alert(None, "x", kind="alert"), bar=BAR, ticker="X", timeframe="1", plots={}, now=T0) is None


def test_a_message_is_read_as_webhook_json_with_tradingviews_placeholders():
    message = '{"action": "short", "indice": "us100", "confidence": {{plot("Conf")}}, "at": "{{time}}", "close": {{close}}}'
    plots = {"Fast": {str(BAR[0]): 1.0}, "Conf": {str(BAR[0]): 0.75}}

    candidate = interpret(RULE, alert("Down", message), bar=BAR, ticker="CAPITAL_US100", timeframe="1", plots=plots, now=T0 + 2)

    assert (candidate.action, candidate.confidence, candidate.detail) == ("short", 0.75, None)
    assert json.loads(candidate.message)["at"] == iso_seconds(T0 - 60)
    assert json.loads(candidate.message)["close"] == 25_004.2


def test_a_placeholder_is_read_as_before_and_a_message_made_to_backtrack_costs_nothing():
    import re
    import time

    from src.ta_engine.signals import fill_placeholders

    plots = {"Fast": {str(BAR[0]): 1.5}, "Conf": {str(BAR[0]): 0.75}}

    def fill(message):
        return fill_placeholders(message, bar=BAR, ticker="CAPITAL_US100", timeframe="1", plots=plots, now=T0)

    # The pattern of before (cubic in a run of spaces after "{{"), as the reference on short messages.
    before = re.compile(r"\{\{\s*([^{}]+?)\s*\}\}")

    def fill_before(message):
        # Each name as the old pattern captured it, filled alone; one that fills nothing is left as it was.
        def old(match):
            alone = "{{" + match.group(1) + "}}"
            filled = fill(alone)
            return match.group(0) if filled == alone else filled
        return before.sub(old, message)

    assert fill('{{ close }} {{plot("Conf")}} {{ plot_0 }} {{time}} {{  }} {{}} {{ nope }}') == (
        f'25004.2 0.75 1.5 {iso_seconds(T0 - 60)} {{{{  }}}} {{{{}}}} {{{{ nope }}}}')
    pieces = ["{{", "}}", "{", "}", " ", "\t", "close", "plot_0", 'plot("Fast")', "x", " "]
    draw = random.Random(7)
    for _ in range(3000):
        message = "".join(draw.choice(pieces) for _ in range(draw.randint(0, 12)))
        assert fill(message) == fill_before(message), message
    # A script chose this message: the old pattern would still be at it.
    started = time.monotonic()
    assert fill("{{" + " " * 200_000) == "{{" + " " * 200_000
    assert fill(("{{" + " " * 1_000 + "x") * 200).startswith("{{")
    assert time.monotonic() - started < 2


@pytest.mark.parametrize("message, detail", [
    ("not json", "not JSON"),
    ('["long"]', "not a JSON object"),
    ('{"action": "close-long"}', "'close-long' is not one WATA sends"),
    ('{"action": "long", "indice": "de40"}', "for 'de40', the rule for 'us100'"),
])
def test_a_message_that_is_not_a_signal_says_why(message, detail):
    candidate = interpret(RULE, alert("Down", message), bar=BAR, ticker="X", timeframe="1", plots={}, now=T0)

    assert candidate.action is None and detail in candidate.detail


def test_a_confidence_out_of_range_is_left_out_and_said():
    rule = {**RULE, "confidence_plot": "Conf"}
    plots = {"Conf": {str(BAR[0]): 7.5}}

    candidate = interpret(rule, alert("Up"), bar=BAR, ticker="X", timeframe="1", plots=plots, now=T0)

    assert candidate.action == "long" and candidate.confidence is None and "outside 0 to 2" in candidate.detail


def test_wata_stamps_its_signals_with_the_bars_close_in_whole_seconds():
    candidate = interpret(RULE, alert("Up"), bar=BAR, ticker="X", timeframe="1", plots={}, now=T0 + 2.7)

    body = payload(RULE, candidate, bar_closed_at=BAR[6] / 1000, now=T0 + 2.7)

    assert body == {
        "action": "long", "indice": "us100",
        "signal_timestamp": iso_seconds(T0), "alert_timestamp": iso_seconds(T0 + 2),
    }


# ── the runner's protocol, with a stand-in for Node ──

FAKE_RUNNER = textwrap.dedent("""
    import json, os, signal, sys, time
    for line in sys.stdin:
        message = json.loads(line)
        if "answer" in message:
            continue
        op = message.get("op")
        if op == "hello":
            print(json.dumps({"id": message["id"], "ok": True, "op": "hello", "pinets": "x", "node": "y"}), flush=True)
        elif op == "load":
            print(json.dumps({"ask": 1, "ticker": "CAPITAL_DE40", "timeframe": "1", "from": None, "to": None, "limit": None}), flush=True)
            answer = json.loads(sys.stdin.readline())
            print(json.dumps({"id": message["id"], "ok": True, "op": "load", "bars": len(answer.get("bars", [])),
                              "milliseconds": 1, "alerts": [], "plots": {}, "error_seen": answer.get("error")}), flush=True)
        elif op == "fail":
            print(json.dumps({"id": message["id"], "ok": False, "error": {"message": "Bad", "file": "script", "line": 3, "column": 1}}), flush=True)
        elif op == "slow":
            time.sleep(5)
        elif op == "die":
            sys.exit(3)
        elif op == "killed":
            # As the kernel stops a process it runs short of memory for. Never a signal that dumps core (os.abort(),
            # SIGSEGV...): on a Mac, each is a crash report, and a dialog asking the user about it.
            sys.stderr.write("Warning: a script's warning\\nThe last thing it wrote\\n")
            sys.stderr.flush()
            os.kill(os.getpid(), signal.SIGKILL)
""")


@pytest.fixture
def fake_runner(tmp_path):
    path = tmp_path / "fake_runner.py"
    path.write_text(FAKE_RUNNER)
    return [sys.executable, str(path)]


def test_the_runner_client_answers_the_series_a_script_asks_for(fake_runner):
    asked = []

    async def answer(ask):
        asked.append(ask["ticker"])
        return [[1, 2, 3, 1, 2, 4, 5]]

    async def scenario():
        runner = NodeRunner(fake_runner, answer, timeout_seconds=2)
        versions = await runner.start()
        loaded = await runner.request({"op": "load"})
        await runner.stop()
        return versions, loaded

    versions, loaded = asyncio.run(scenario())

    assert versions == {"pinets": "x", "node": "y"}
    assert loaded["bars"] == 1 and asked == ["CAPITAL_DE40"]


def test_a_refusal_a_timeout_and_an_end_are_told_apart(fake_runner):
    async def answer(ask):
        raise ValueError("WATA has no live bars of it")

    async def scenario():
        runner = NodeRunner(fake_runner, answer, timeout_seconds=0.5)
        await runner.start()
        loaded = await runner.request({"op": "load"})
        with pytest.raises(RunnerFailed, match=r"Bad \(script, line 3\)"):
            await runner.request({"op": "fail"})
        with pytest.raises(RunnerDown, match="longer than 0.5 s"):
            await runner.request({"op": "slow"})
        stopped_after_timeout = not runner.running
        await runner.start()
        with pytest.raises(RunnerDown, match="ended"):
            await runner.request({"op": "die"})
        with pytest.raises(RunnerDown, match="not running"):
            await runner.request({"op": "hello"})
        return loaded, stopped_after_timeout, runner.starts

    loaded, stopped_after_timeout, starts = asyncio.run(scenario())

    assert loaded["error_seen"] == "WATA has no live bars of it"
    assert stopped_after_timeout and starts == 2


def test_a_runner_that_dies_says_how_and_its_last_words(fake_runner):
    async def answer(ask):
        return []

    async def scenario():
        runner = NodeRunner(fake_runner, answer, timeout_seconds=5)
        await runner.start()
        try:
            await runner.request({"op": "killed"})
        except RunnerDown as e:
            return str(e)

    said = asyncio.run(scenario())

    assert said.startswith(f"The Pine runner ended (exit code -9): {exit_said(-9)}.")
    assert said.endswith("It said: Warning: a script's warning | The last thing it wrote")


def test_a_childs_end_is_said_by_the_signal_that_stopped_it_or_its_code():
    assert exit_said(-6) == "aborted (SIGABRT): Node does so when its heap is full"
    assert exit_said(-9).startswith("stopped by the kernel (SIGKILL), most likely for memory")
    assert exit_said(-15).startswith("stopped (SIGTERM)")
    assert [exit_said(-11), exit_said(3), exit_said(None)] == ["stopped by signal 11", "ended with code 3", "it had not ended"]


def test_the_shadow_rules_runner_is_the_first_the_kernel_stops(fake_runner, monkeypatch):
    import src.ta_engine.runner as runner_module

    written = []
    monkeypatch.setattr(runner_module, "give_up_memory_first", written.append)

    async def scenario(memory_first):
        runner = NodeRunner(fake_runner, None, timeout_seconds=2, memory_first=memory_first)
        await runner.start()
        pid = runner._process.pid
        await runner.stop()
        return pid

    shadow_pid = asyncio.run(scenario(True))
    asyncio.run(scenario(False))

    assert written == [f"/proc/{shadow_pid}/oom_score_adj"]


def test_the_runner_is_started_confined():
    command = runner_command("/usr/bin/node", "/app/src/ta_engine/runner/runner.mjs", 512)

    assert command == [
        "/usr/bin/node", "--max-old-space-size=512", "--permission",
        "--allow-fs-read=/app/src/ta_engine/runner", "/app/src/ta_engine/runner/runner.mjs",
    ]


# ── the engine, with stand-ins for the database, the runner and the web server ──


class Clock:
    def __init__(self, at):
        self.at = float(at)

    def __call__(self):
        return self.at


class Source:
    def __init__(self, rows, covered):
        self.rows_by_time = list(rows)
        self.covered = covered
        self.reads = []

    async def instrument(self, epic):
        return {"id": 1, "decimals": 1} if epic == "US100" else None

    async def rows(self, instrument_id, start, end):
        self.reads.append((start, end))
        return [row for row in self.rows_by_time if start <= row[0] < end]

    async def covered_until(self):
        return self.covered


class Runner:
    """
    The runner as the engine sees it: an alert "Up" on each bar a test names, and "Down" after it on others. A rule
    asked continued runs runs whole for ``whole_because`` (each new bar a whole run, as before them), or, a test
    having set it to None, continues them; a check agrees unless ``differs`` says what differed.
    """

    def __init__(self):
        self.running = False
        self.requests = []
        self.alerting = set()
        self.closing = set()
        self.failing = None
        self.versions = {"pinets": "0.11.1", "node": "v24"}
        self.starts = 0
        self.whole_because = "this runner runs every rule whole"
        self.differs = None
        # The rules asked continued runs, and why each runs whole (None: it continues).
        self.modes = {}
        # The rules whose run their next check lets go, and why: the runner's heap, as runnerCore.ts says it.
        self.lets_go = {}

    async def start(self):
        self.running, self.starts = True, self.starts + 1
        self.modes = {}
        return self.versions

    async def stop(self):
        self.running = False

    def _mode(self, rule):
        whole = self.modes[rule]
        # As the runner answers it: a run let go for its heap says so.
        heap = {"heap": True} if whole is not None and whole.startswith("the runner's heap") else {}
        return {"continued": whole is None, "whole": whole, **heap}

    async def request(self, message):
        self.requests.append(message)
        if self.failing is not None and message["op"] == self.failing[0]:
            raise self.failing[1]
        if message["op"] == "unload":
            return {"ok": True}
        if message["op"] == "check":
            rule = message["rule"]
            if rule in self.lets_go and self.modes.get(rule) is None:
                self.modes[rule] = self.lets_go.pop(rule)
            if self.differs is not None and self.modes.get(rule) is None:
                self.modes[rule] = f"a whole run differed from its continued run: {self.differs}"
                return {"ok": True, "op": "check", "bars": 120, "compared": 3, "from": 0, "same": False,
                        "differences": [self.differs], "milliseconds": 40, **self._mode(rule)}
            return {"ok": True, "op": "check", "bars": 120, "compared": 3, "from": 0, "same": True, "differences": [],
                    "milliseconds": 40, **self._mode(rule)}
        bars = message["bars"]
        alerts = []
        for bar in bars:
            if bar[0] in self.alerting:
                alerts.append({"type": "alertcondition", "id": "alertcondition_0", "title": "Up", "message": "", "time": bar[0]})
            if bar[0] in self.closing:
                alerts.append({"type": "alertcondition", "id": "alertcondition_1", "title": "Down", "message": "", "time": bar[0]})
        answer = {"ok": True, "bars": len(bars), "milliseconds": 3, "alerts": alerts, "plots": {}, "warnings": []}
        rule = message["rule"]
        if message["op"] == "load":
            self.modes.pop(rule, None)
            if message.get("continued"):
                self.modes[rule] = self.whole_because
        if rule in self.modes:
            answer.update(self._mode(rule))
        return answer


class Journal:
    def __init__(self):
        self.signals = []
        self.completed = []
        self.states = []
        self.rule_states = []
        self.ticks = []
        self.runs = []
        self.purged = []
        self._keys = set()

    async def journal_signal(self, signal):
        key = (signal["rule_id"], signal["bar_time"], signal["alert_key"])
        if key in self._keys:
            return None
        self._keys.add(key)
        self.signals.append(signal)
        return len(self.signals)

    async def complete_signal(self, signal_id, outcome, **details):
        self.completed.append((signal_id, outcome, details))

    async def write_state(self, state):
        self.states.append(state)

    async def write_rule_states(self, states):
        self.rule_states.append(states)

    async def write_monitoring(self, ticks, runs):
        self.ticks += ticks
        self.runs += runs

    async def purge_monitoring(self, before):
        self.purged.append(before)
        return 0


class Sender:
    def __init__(self):
        self.sent = []
        # The key each signal went under, and how long it could be tried again.
        self.keys = []
        self.patience = []
        self.prepared = 0
        self.trouble = None
        self.answer = Sent(True, 200, "5e1f2a3b-0000-4000-8000-000000000001")

    async def prepare(self):
        self.prepared += 1
        return self.trouble

    async def send(self, body, key=None, patience=None):
        self.sent.append(body)
        self.keys.append(key)
        self.patience.append(patience)
        return self.answer


class Telegram:
    def __init__(self):
        self.messages = []

    async def __call__(self, message):
        self.messages.append(message)


def engine_with(scripts, *, mode="shadow", now=T0 + 1.5, settings=None, **rule_changes):
    rule = make_rule(scripts, mode=mode, **rule_changes)
    clock = Clock(now)
    # From the restart before (14 Oct, 21:15 UTC) to now.
    rows = ten_second_rows(T0 - 11 * 3600, 11 * 360 + 30)
    source = Source(rows, covered=T0)
    runner, journal, sender, telegram = Runner(), Journal(), Sender(), Telegram()
    engine = Engine(
        settings=settings or TaEngineSettings(enabled=True, history_days=0),
        rules=lambda: read_rules(scripts.root), source=source, runner=runner, journal=journal, sender=sender,
        notify=telegram, clock=clock, version="test",
        signal_sources={"us100": "engine"},
    )
    return engine, rule, clock, source, runner, journal, sender, telegram


def run(coroutine):
    return asyncio.run(coroutine)


async def ticked(engine):
    """A tick, and what it measured written: the writer runs in the background."""
    await engine.tick()
    await engine.monitoring.flush(1)


def moment(seconds):
    return datetime.fromtimestamp(seconds, timezone.utc)


def test_a_rule_is_loaded_on_its_history_whose_alerts_are_never_signals(scripts):
    engine, rule, clock, source, runner, journal, sender, _ = engine_with(scripts, mode="live")
    runner.alerting = {(T0 - 120) * 1000}

    run(engine.tick())

    load = runner.requests[0]
    assert load["op"] == "load" and load["rule"] == rule["id"] and load["ticker"] == "CAPITAL_US100"
    # History: from the restart before (21:15 UTC, history_days 0) to the last final minute.
    assert load["bars"][0][0] == (T0 - 10 * 3600 - 45 * 60) * 1000
    assert load["bars"][-1][6] == T0 * 1000
    assert journal.signals == [] and sender.sent == []
    assert journal.rule_states[-1][0]["state"] == "running"


def test_each_rule_starts_at_its_own_history_and_rows_are_read_back_for_the_longest(scripts):
    # The engine's history_days is 0; a rule made later wants a day of bars before the restart.
    engine, rule, clock, source, runner, journal, sender, _ = engine_with(scripts)
    source.rows_by_time = ten_second_rows(T0 - 36 * 3600, 36 * 360)
    restart = T0 - 10 * 3600 - 45 * 60
    run(engine.tick())
    longer = make_rule(scripts, name="Longer", history_days=1)

    run(engine.tick())

    first, second = [request for request in runner.requests if request["op"] == "load"]
    assert (first["rule"], first["bars"][0][0]) == (rule["id"], restart * 1000)
    assert (second["rule"], second["bars"][0][0], second["bars"][-1][6]) == (longer["id"], (restart - 86_400) * 1000, T0 * 1000)
    # The day before was read once, and the first rule kept its place among the rows: a new minute is one bar to each.
    assert source.reads[-1] == (restart - 86_400, restart)
    source.rows_by_time += ten_second_rows(T0, 6, seed=3)
    source.covered, clock.at = T0 + 60, T0 + 61.5
    run(engine.tick())
    appended = {request["rule"]: request["bars"] for request in runner.requests if request["op"] == "append"}
    assert {rule_id: [bar[0] for bar in bars] for rule_id, bars in appended.items()} == {
        rule["id"]: [T0 * 1000], longer["id"]: [T0 * 1000],
    }


def test_a_rule_whose_history_changed_is_loaded_again_from_its_new_start(scripts):
    engine, rule, clock, source, runner, journal, sender, _ = engine_with(scripts, history_days=2)
    source.rows_by_time = ten_second_rows(T0 - 60 * 3600, 60 * 360)
    restart = T0 - 10 * 3600 - 45 * 60
    run(engine.tick())
    store = RuleStore(scripts)
    store.update(rule["id"], {**rule, "history_days": None}, store.load()["revision"])

    run(engine.tick())

    loads = [request for request in runner.requests if request["op"] in ("load", "unload")]
    assert [request["op"] for request in loads] == ["load", "unload", "load"]
    # Two days of its own, then the engine's: none.
    assert (loads[0]["bars"][0][0], loads[2]["bars"][0][0]) == ((restart - 2 * 86_400) * 1000, restart * 1000)


def test_a_shadow_rules_signals_are_journaled_and_never_sent(scripts):
    engine, rule, clock, source, runner, journal, sender, _ = engine_with(scripts)
    run(engine.tick())
    runner.alerting = {T0 * 1000}
    source.rows_by_time += ten_second_rows(T0, 6, seed=3)
    source.covered, clock.at = T0 + 60, T0 + 61.5

    run(engine.tick())

    assert runner.requests[-1]["op"] == "append" and len(runner.requests[-1]["bars"]) == 1
    [signal] = journal.signals
    assert (signal["mode"], signal["outcome"], signal["action"], signal["alert_title"]) == ("shadow", "shadow", "long", "Up")
    assert signal["bar_time"] == datetime.fromtimestamp(T0, timezone.utc)
    assert signal["bar_closed_at"] == datetime.fromtimestamp(T0 + 60, timezone.utc)
    assert (signal["asset"], signal["bars"], signal["script_version"]) == ("capital/US100", "1", 1)
    assert sender.sent == [] and journal.completed == []


def test_a_live_rules_signal_is_sent_stamped_with_its_bars_close(scripts):
    engine, rule, clock, source, runner, journal, sender, _ = engine_with(scripts, mode="live")
    run(engine.tick())
    runner.alerting = {T0 * 1000}
    source.rows_by_time += ten_second_rows(T0, 6, seed=3)
    source.covered, clock.at = T0 + 60, T0 + 61.5

    run(engine.tick())

    assert sender.sent == [{
        "action": "long", "indice": "us100",
        "signal_timestamp": iso_seconds(T0 + 60), "alert_timestamp": iso_seconds(T0 + 61),
    }]
    [(signal_id, outcome, details)] = journal.completed
    assert (outcome, details["http_status"], details["signal_uuid"]) == ("sent", 200, "5e1f2a3b-0000-4000-8000-000000000001")
    assert journal.signals[0]["outcome"] == "sending"


def test_a_live_rule_sends_nothing_for_an_index_that_takes_tradingviews_signals(scripts):
    engine, rule, clock, source, runner, journal, sender, _ = engine_with(scripts, mode="live")
    # As the service builds it from a configuration without the index set to the engine.
    engine._signal_sources = {}
    run(engine.tick())
    runner.alerting = {T0 * 1000}
    source.rows_by_time += ten_second_rows(T0, 6, seed=3)
    source.covered, clock.at = T0 + 60, T0 + 61.5

    run(engine.tick())

    assert sender.sent == []
    [(signal_id, outcome, details)] = journal.completed
    assert outcome == "refused"
    assert details["detail"] == NOT_SOURCE.format(indice="us100")


def test_a_live_rule_on_ten_second_bars_sends_at_the_tick_after_its_bar_and_never_late(scripts):
    engine, rule, clock, source, runner, journal, sender, _ = engine_with(
        scripts, mode="live", bars={"type": "time", "timeframe": "10S"},
    )
    run(engine.tick())
    load = runner.requests[0]
    # From the restart before (21:15 UTC), every row a bar.
    assert load["timeframe"] == "10S" and len(load["bars"]) == (10 * 3600 + 45 * 60) // 10
    runner.alerting = {T0 * 1000}
    source.rows_by_time += ten_second_rows(T0, 2, seed=3)
    source.covered, clock.at = T0 + 10, T0 + 11.5

    run(engine.tick())

    assert runner.requests[-1]["op"] == "append" and len(runner.requests[-1]["bars"]) == 1
    assert sender.sent == [{
        "action": "long", "indice": "us100", "signal_timestamp": iso_seconds(T0 + 10), "alert_timestamp": iso_seconds(T0 + 11),
    }]
    # A run that comes too late sends nothing, whatever the length of its bars.
    runner.alerting = {(T0 + 10) * 1000}
    source.covered, clock.at = T0 + 20, T0 + 20 + 75
    run(engine.tick())
    assert len(sender.sent) == 1 and "The bar closed 75 s ago" in journal.completed[-1][2]["detail"]


def test_a_bar_that_raises_an_entry_and_a_close_sends_the_entry_alone(scripts):
    engine, rule, clock, source, runner, journal, sender, _ = engine_with(
        scripts, mode="live", alerts=[{"title": "Up", "action": "long"}, {"title": "Down", "action": "close-position"}],
    )
    run(engine.tick())
    runner.alerting, runner.closing = {T0 * 1000}, {T0 * 1000, (T0 + 60) * 1000}
    source.rows_by_time += ten_second_rows(T0, 12, seed=3)

    for minute in (1, 2):
        source.covered, clock.at = T0 + 60 * minute, T0 + 60 * minute + 1.5
        run(engine.tick())

    # The entry is sent; the close of its bar is journaled as not sent, the next bar's close is sent.
    assert [body["action"] for body in sender.sent] == ["long", "close-position"]
    first, second, third = journal.signals
    assert (first["action"], first["outcome"]) == ("long", "sending")
    assert (second["action"], second["outcome"], second["alert_title"]) == (None, "refused", "Down")
    assert "same bar raised an entry" in second["detail"]
    assert (third["action"], third["bar_time"]) == ("close-position", datetime.fromtimestamp(T0 + 60, timezone.utc))


def test_one_bar_makes_one_trade_an_entry_winning_over_a_close():
    long = Candidate("alertcondition:Up", "Up", "", "long", None)
    close = Candidate("alertcondition:Exit", "Exit", "", "close-position", None)
    note = Candidate("alertcondition:Note", "Note", "x", None, None, "not JSON")

    assert settled([long, close]) == [long, Candidate("alertcondition:Exit", "Exit", "", None, None, CLOSE_WITH_ENTRY)]
    assert [candidate.action for candidate in settled([close, long])] == [None, "long"]
    # A close alone, or beside an alert that is no signal, is sent as it was.
    assert settled([close]) == [close] and settled([note, close]) == [note, close]


def test_a_bar_evaluated_again_is_sent_once(scripts):
    engine, rule, clock, source, runner, journal, sender, _ = engine_with(scripts, mode="live")
    bar = [T0 * 1000, 1, 2, 0.5, 1.5, 3, (T0 + 60) * 1000]
    answer = {"alerts": [{"type": "alertcondition", "id": "alertcondition_0", "title": "Up", "message": "", "time": T0 * 1000}], "plots": {}}
    run(engine.tick())
    clock.at = T0 + 61.5
    engine._covered = T0 + 60
    run_ = next(iter(engine._runs.values()))

    run(engine._signals(run_, answer, [bar], clock.at))
    run(engine._signals(run_, answer, [bar], clock.at))

    assert len(sender.sent) == 1 and len(journal.signals) == 1


@pytest.mark.parametrize("late, covered_lag, refusal", [
    (75, 0, "The bar closed 75 s ago"),
    (2, 300, "feed is stale"),
])
def test_a_late_bar_or_a_stale_feed_sends_nothing(scripts, late, covered_lag, refusal):
    engine, rule, clock, source, runner, journal, sender, telegram = engine_with(scripts, mode="live")
    run(engine.tick())
    runner.alerting = {T0 * 1000}
    source.rows_by_time += ten_second_rows(T0, 6, seed=3)
    source.covered = T0 + 60
    clock.at = T0 + 60 + late + covered_lag
    if covered_lag:
        engine._settings = TaEngineSettings(enabled=True, history_days=0, max_signal_age_seconds=3600)

    run(engine.tick())

    assert sender.sent == []
    [(signal_id, outcome, details)] = journal.completed
    assert outcome == "refused" and refusal in details["detail"]
    assert any("not sent" in message for message in telegram.messages)


def test_an_action_wata_does_not_send_is_journaled_as_refused(scripts):
    engine, rule, clock, source, runner, journal, sender, _ = engine_with(scripts, mode="live")
    answer = {
        "alerts": [{"type": "alertcondition", "id": "alertcondition_1", "title": "Down", "message": '{"action": "close-long"}', "time": T0 * 1000}],
        "plots": {},
    }
    run(engine.tick())
    run_ = next(iter(engine._runs.values()))

    run(engine._signals(run_, answer, [[T0 * 1000, 1, 2, 0.5, 1.5, 3, (T0 + 60) * 1000]], T0 + 61))

    assert sender.sent == [] and journal.signals[0]["outcome"] == "refused" and journal.signals[0]["action"] is None


def test_a_signal_the_web_server_did_not_take_is_said_on_telegram(scripts):
    engine, rule, clock, source, runner, journal, sender, telegram = engine_with(scripts, mode="live")
    sender.answer = Sent(False, 503, None, "unavailable")
    run(engine.tick())
    runner.alerting = {T0 * 1000}
    source.rows_by_time += ten_second_rows(T0, 6, seed=3)
    source.covered, clock.at = T0 + 60, T0 + 61.5

    run(engine.tick())

    assert journal.completed[0][1] == "failed" and journal.completed[0][2]["http_status"] == 503
    assert any("could not be sent (unavailable)" in message for message in telegram.messages)


def test_a_signal_goes_under_its_key_and_may_be_sent_again_while_it_is_not_too_old(scripts):
    engine, rule, clock, source, runner, journal, sender, _ = engine_with(scripts, mode="live")
    run(engine.tick())
    runner.alerting = {T0 * 1000}
    source.rows_by_time += ten_second_rows(T0, 6, seed=3)
    source.covered, clock.at = T0 + 60, T0 + 60.2

    run(engine.tick())

    # Its rule and its row of the journal: the web server stores a key once, however often it is sent.
    [(signal_id, outcome, details)] = journal.completed
    assert sender.keys == [f"{rule['id']}:{signal_id}"] and outcome == "sent" and details.get("detail") is None
    # For as long as the bar is not older than a signal may be (60 s by default), 0.2 s after its close here.
    assert sender.patience == [pytest.approx(engine._settings.max_signal_age_seconds - 0.2)]


def test_a_signal_the_web_server_took_at_a_later_attempt_says_so_and_one_given_up_too(scripts):
    engine, rule, clock, source, runner, journal, sender, telegram = engine_with(scripts, mode="live")
    run(engine.tick())
    sender.answer = Sent(True, 200, "5e1f2a3b-0000-4000-8000-000000000001", attempts=3)
    runner.alerting = {T0 * 1000, (T0 + 60) * 1000}
    source.rows_by_time += ten_second_rows(T0, 6, seed=3)
    source.covered, clock.at = T0 + 60, T0 + 60.2

    run(engine.tick())

    assert journal.completed[0][1] == "sent"
    assert journal.completed[0][2]["detail"] == "Sent at attempt 3: the web server had not taken it before"
    assert telegram.messages == []

    sender.answer = Sent(False, None, None, "ConnectError: All connection attempts failed", attempts=5)
    source.rows_by_time += ten_second_rows(T0 + 60, 6, seed=4)
    source.covered, clock.at = T0 + 120, T0 + 120.2
    run(engine.tick())

    assert journal.completed[1][1] == "failed"
    assert any("could not be sent in 5 attempts (ConnectError: All connection attempts failed)" in message
               for message in telegram.messages)


def test_the_token_is_read_before_a_live_rule_raises_anything_and_a_shadow_rule_needs_none(scripts):
    engine, rule, clock, source, runner, journal, sender, telegram = engine_with(scripts)
    run(engine.tick())
    assert sender.prepared == 0

    rules = RuleStore(scripts)
    rules.set_mode(rule["id"], "live", rules.load()["revision"])
    run(engine.tick())
    assert sender.prepared == 1 and telegram.messages == []

    # One that cannot be read is said, once in ten minutes, and read again at each tick and at the signal itself.
    sender.trouble = "The web server's token could not be read: PostgresError"
    clock.at += 10
    run(engine.tick())
    clock.at += 10
    run(engine.tick())
    assert sender.prepared == 3
    assert telegram.messages == [
        "⚠️ WATA TA engine: The web server's token could not be read: PostgresError. A live rule's signal may not be sent.",
    ]


def _waiting(scripts, monkeypatch, *, covered_lag=0.0):
    """An engine on the real clock, its waits a tenth of what they are: 20 ms, every 20 ms, 300 ms at the latest."""
    import time

    import src.ta_engine.engine as engine_module

    monkeypatch.setattr(engine_module, "EARLIEST_SECONDS", 0.02)
    monkeypatch.setattr(engine_module, "ASK_EVERY_SECONDS", 0.02)
    monkeypatch.setattr(engine_module, "SETTLE_SECONDS", 0.3)
    engine, rule, clock, source, runner, journal, sender, _ = engine_with(scripts)
    engine._clock = time.time
    boundary = time.time() + 0.05
    # What the last tick read: the ten seconds before this boundary's were written (a feed that is writing).
    engine._covered = boundary - 10 - covered_lag
    source.covered = engine._covered
    asked = []
    read = source.covered_until

    async def covered_until():
        asked.append(time.time() - boundary)
        return await read()

    source.covered_until = covered_until
    return engine, source, boundary, asked


def test_a_tick_begins_as_soon_as_the_feed_has_written_its_ten_seconds(scripts, monkeypatch):
    import time

    engine, source, boundary, asked = _waiting(scripts, monkeypatch)

    async def wait():
        async def feed():
            # The feed writes its bars, then their coverage row, shortly after the boundary.
            await asyncio.sleep(boundary + 0.06 - time.time())
            source.covered = boundary

        writing = asyncio.ensure_future(feed())
        await engine._wait_for_rows(boundary)
        await writing
        return time.time() - boundary

    waited = run(wait())

    # Once the row is there, not at the wait every tick had before (0.3 s here): asked from 20 ms after the boundary.
    assert 0.06 <= waited < 0.2
    assert asked and asked[0] >= 0.02 and len(asked) >= 2


def test_a_feed_that_does_not_write_is_waited_for_as_before(scripts, monkeypatch):
    import time

    engine, source, boundary, asked = _waiting(scripts, monkeypatch)

    run(engine._wait_for_rows(boundary))

    # Never written: the tick begins at the latest moment, and says what it finds.
    assert 0.3 <= time.time() - boundary < 0.6 and len(asked) >= 5


def test_a_feed_that_was_not_writing_at_the_last_tick_is_not_asked(scripts, monkeypatch):
    import time

    # Thirty seconds behind when the engine last looked.
    engine, source, boundary, asked = _waiting(scripts, monkeypatch, covered_lag=30)

    run(engine._wait_for_rows(boundary))

    assert 0.3 <= time.time() - boundary < 0.6 and asked == []


def test_waiting_for_the_feed_never_raises(scripts, monkeypatch):
    import time

    engine, source, boundary, asked = _waiting(scripts, monkeypatch)

    async def refused():
        raise RuntimeError("the database is away")

    source.covered_until = refused

    run(engine._wait_for_rows(boundary))

    assert 0.3 <= time.time() - boundary < 0.6


def test_waiting_for_the_feed_ends_at_once_on_a_stop(scripts, monkeypatch):
    import time

    engine, source, boundary, asked = _waiting(scripts, monkeypatch)

    async def stopped():
        engine.stop()
        await engine._wait_for_rows(boundary + 30)

    started = time.time()
    run(stopped())

    assert time.time() - started < 0.2 and asked == []


def test_a_rule_switched_to_live_keeps_running_and_one_whose_inputs_changed_is_loaded_again(scripts):
    engine, rule, clock, source, runner, journal, sender, _ = engine_with(scripts)
    run(engine.tick())
    rules = RuleStore(scripts)
    rules.set_mode(rule["id"], "live", rules.load()["revision"])
    run(engine.tick())
    assert [request["op"] for request in runner.requests] == ["load"]

    changed = {key: rule[key] for key in ("name", "asset", "side", "bars", "alerts", "alert_calls", "confidence_plot", "indice")}
    rules.update(rule["id"], {**changed, "script": {"id": rule["script"]["id"], "version": 1}, "inputs": [{"id": "in_0", "value": 9}]},
                 rules.load()["revision"])
    run(engine.tick())

    assert [request["op"] for request in runner.requests] == ["load", "unload", "load"]
    assert runner.requests[-1]["inputs"] == {"in_0": 9}


def remapped(scripts, rule, **changes):
    """The rule as the page saves it with other alerts, all else as it was."""
    kept = {key: rule[key] for key in ("name", "asset", "side", "bars", "alerts", "alert_calls", "confidence_plot", "indice", "inputs")}
    rules = RuleStore(scripts)
    return rules.update(rule["id"], {**kept, "script": {"id": rule["script"]["id"], "version": 1}, **changes}, rules.load()["revision"])


def test_an_alert_mapped_on_a_running_rule_is_read_at_once(scripts):
    """Its runner keeps the alerts its load named and no other: until v0.115.0 the alert raised nothing before the next load."""
    engine, rule, clock, source, runner, journal, sender, _ = engine_with(scripts)
    run(engine.tick())
    titles = {entry["title"] for entry in rule["alerts"]}
    assert set(runner.requests[0]["reads"]["alerts"]) == titles and titles

    remapped(scripts, rule, alerts=[*rule["alerts"], {"title": "Mapped since", "action": "close-position"}])
    run(engine.tick())
    assert [request["op"] for request in runner.requests] == ["load", "unload", "load"]
    assert set(runner.requests[-1]["reads"]["alerts"]) == titles | {"Mapped since"}

    remapped(scripts, rule, alerts=[*rule["alerts"], {"title": "Mapped since", "action": "close-position"}], alert_calls="message")
    run(engine.tick())
    assert [request["op"] for request in runner.requests] == ["load", "unload", "load", "unload", "load"]
    assert runner.requests[-1]["reads"]["alert_calls"] is True


def test_a_rule_that_reads_no_more_than_before_keeps_its_run(scripts):
    engine, rule, clock, source, runner, journal, sender, _ = engine_with(scripts)
    run(engine.tick())
    # Another action for an alert it reads already, then one it reads no more.
    other = {"long": "short", "short": "long"}
    remapped(scripts, rule, alerts=[{**entry, "action": other.get(entry["action"], entry["action"])} for entry in rule["alerts"]])
    run(engine.tick())
    remapped(scripts, rule, alerts=[{**entry, "action": "ignore" if index == 0 else entry["action"]}
                                    for index, entry in enumerate(rule["alerts"])])
    run(engine.tick())
    assert [request["op"] for request in runner.requests] == ["load"]


def test_a_rule_switched_off_is_unloaded_and_said_off(scripts):
    engine, rule, clock, source, runner, journal, sender, _ = engine_with(scripts)
    run(engine.tick())
    rules = RuleStore(scripts)
    rules.set_mode(rule["id"], "off", rules.load()["revision"])

    run(engine.tick())

    assert runner.requests[-1] == {"op": "unload", "rule": rule["id"]}
    assert journal.rule_states[-1][0]["state"] == "off"
    assert journal.states[-1]["state"] == "idle"


def test_a_script_that_does_not_run_is_said_and_tried_again_later(scripts):
    engine, rule, clock, source, runner, journal, sender, telegram = engine_with(scripts)
    runner.failing = ("load", RunnerFailed({"message": "Undeclared identifier", "file": "script", "line": 4}))

    run(engine.tick())
    states = journal.rule_states[-1]
    runner.failing = None
    clock.at += 60
    run(engine.tick())
    still_waiting = [request["op"] for request in runner.requests]
    clock.at += 300
    run(engine.tick())

    assert states[0]["state"] == "error" and "Undeclared identifier (script, line 4)" in states[0]["detail"]
    assert any("does not run" in message for message in telegram.messages)
    assert still_waiting == ["load"] and [request["op"] for request in runner.requests] == ["load", "load"]


def test_a_runner_that_ended_is_started_again_and_every_rule_loaded_again(scripts):
    engine, rule, clock, source, runner, journal, sender, telegram = engine_with(scripts)
    run(engine.tick())
    runner.failing = ("append", RunnerDown("The Pine runner ended (exit code 9)"))
    source.rows_by_time += ten_second_rows(T0, 6, seed=3)
    source.covered, clock.at = T0 + 60, T0 + 61.5

    run(engine.tick())
    runner.failing, runner.running = None, False
    clock.at += 400
    run(engine.tick())

    assert runner.starts == 2 and runner.requests[-1]["op"] == "load"
    assert any("ended" in message for message in telegram.messages)


def test_a_runner_gone_between_two_ticks_loads_its_rules_again_and_says_nothing_failed(scripts):
    engine, rule, clock, source, runner, journal, sender, telegram = engine_with(scripts, mode="live")
    run(engine.tick())
    # Gone while the engine waited (killed for memory, say): the process started again holds no
    # rule, and answers a bar of one as the runner does (runnerCore.ts).
    runner.running = False
    runner.failing = ("append", RunnerFailed({"message": f"No rule {rule['id']} is loaded"}))
    source.rows_by_time += ten_second_rows(T0, 6, seed=3)
    source.covered, clock.at = T0 + 60, T0 + 61.5

    run(engine.tick())

    assert runner.starts == 2 and [request["op"] for request in runner.requests] == ["load", "load"]
    assert runner.requests[-1]["bars"][-1][6] == (T0 + 60) * 1000
    assert telegram.messages == [] and journal.rule_states[-1][0]["state"] == "running"


def test_each_day_at_restart_time_every_rule_starts_again_from_fewer_bars(scripts):
    engine, rule, clock, source, runner, journal, sender, _ = engine_with(scripts, settings=TaEngineSettings(enabled=True, history_days=0))
    run(engine.tick())
    first = runner.requests[-1]["bars"][0][0]
    # 15 Oct, 21:15 UTC: past the next restart.
    restart = T0 + 13 * 3600 + 15 * 60
    source.rows_by_time += ten_second_rows(T0, 13 * 360 + 120, seed=5)
    source.covered, clock.at = restart + 600, restart + 601.5

    run(engine.tick())

    assert runner.requests[-1]["op"] == "load" and runner.requests[-1]["bars"][0][0] == restart * 1000 > first
    assert runner.starts == 2


def test_the_engine_says_what_it_does(scripts):
    engine, rule, clock, source, runner, journal, sender, _ = engine_with(scripts, mode="live")

    run(engine.tick())
    source.covered, clock.at = T0, T0 + 600

    run(engine.tick())

    assert journal.states[0]["state"] == "running" and journal.states[0]["figures"]["live"] == 1
    assert journal.states[0]["figures"]["runner"] == {"pinets": "0.11.1", "node": "v24"}
    assert journal.states[-1]["state"] == "stale_feed"


def test_a_series_a_script_asks_for_is_made_of_the_same_feed(scripts):
    engine, rule, clock, source, runner, journal, sender, _ = engine_with(scripts)
    run(engine.tick())

    minutes = run(engine.answer_series({"ticker": "CAPITAL_US100", "timeframe": "5", "from": (T0 - 3600) * 1000, "to": None}))
    ranged = run(engine.answer_series({"ticker": "CAPITAL_US100.ASK.R40", "timeframe": "1", "from": None, "to": None}))
    seconds = run(engine.answer_series({"ticker": "CAPITAL_US100", "timeframe": "10S", "from": (T0 - 600) * 1000, "to": None}))

    assert minutes[0][0] == (T0 - 3600) * 1000 and minutes[-1][6] == T0 * 1000
    assert all(bar[6] - bar[0] == 300_000 for bar in minutes) and len(ranged) > 5
    assert len(seconds) == 60 and all(bar[6] - bar[0] == 10_000 for bar in seconds)
    with pytest.raises(ValueError, match="No bars of '5S'"):
        run(engine.answer_series({"ticker": "CAPITAL_US100", "timeframe": "5S"}))
    for wrong, refusal in (("DUKASCOPY_US100", "only Capital.com's"), ("CAPITAL_DE40", "has not recorded DE40")):
        with pytest.raises(ValueError, match=refusal):
            run(engine.answer_series({"ticker": wrong, "timeframe": "1"}))


def test_a_series_a_script_asks_for_begins_where_its_own_rules_bars_do(scripts):
    # The engine's history_days is 0; another rule on the same epic wants a day before.
    engine, rule, clock, source, runner, journal, sender, _ = engine_with(scripts)
    longer = make_rule(scripts, name="Longer", history_days=1)
    source.rows_by_time = ten_second_rows(T0 - 36 * 3600, 36 * 360)
    asked, answer = [], runner.request

    async def request(message):
        # As the runner asks for a series a script reads (request.security) while it loads a rule.
        if message["op"] == "load":
            series = await engine.answer_series({"ticker": "CAPITAL_US100", "timeframe": "1", "from": None, "to": None})
            asked.append((message["rule"], series[0][0]))
        return await answer(message)

    runner.request = request
    run(engine.tick())

    # As a replay builds it for each rule: from its own anchor, whatever the others keep.
    restart = T0 - 10 * 3600 - 45 * 60
    assert dict(asked) == {rule["id"]: restart * 1000, longer["id"]: (restart - 86_400) * 1000}


# ── the real runner, when it is built and Node is here ──

RUNNER = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "src", "ta_engine", "runner", "runner.mjs")


def _node_major() -> int:
    """The major version of the Node on the PATH, 0 without one: --permission is Node 22's."""
    import subprocess

    node = find_node("node")
    if node is None:
        return 0
    version = subprocess.run([node, "--version"], capture_output=True, text=True, check=False).stdout.strip()
    return int(version.lstrip("v").split(".")[0]) if version.startswith("v") else 0


@pytest.mark.skipif(not os.path.isfile(RUNNER) or _node_major() < 22, reason="the runner is not built, or no Node 22+ is here")
def test_the_built_runner_runs_a_rule_in_its_confinement():
    rows = ten_second_rows(T0 - 6 * 3600, 6 * 360)
    bars = TimeBars(60, "bid").add(rows, T0)
    sha = hashlib.sha256(SCRIPT.encode()).hexdigest()

    async def answer(ask):
        return []

    async def scenario():
        runner = NodeRunner(runner_command(find_node("node"), RUNNER, 256), answer, timeout_seconds=30)
        await runner.start()
        try:
            loaded = await runner.request({
                "op": "load", "rule": "0123456789ab", "script": {"source": SCRIPT, "sha256": sha}, "libraries": [],
                "inputs": {"in_0": 8}, "ticker": "CAPITAL_US100", "timeframe": "1", "bars": bars[:-5],
            })
            appended = await runner.request({"op": "append", "rule": "0123456789ab", "bars": bars[-5:]})
            with pytest.raises(RunnerFailed, match="not the version the rule pinned"):
                await runner.request({
                    "op": "load", "rule": "0123456789ac", "script": {"source": SCRIPT, "sha256": "0" * 64}, "libraries": [],
                    "inputs": {}, "ticker": "CAPITAL_US100", "timeframe": "1", "bars": bars,
                })
            return loaded, appended
        finally:
            await runner.stop()

    loaded, appended = run(scenario())

    assert loaded["kind"] == "indicator" and loaded["bars"] == len(bars) - 5
    assert [entry["id"] for entry in loaded["inputs"]] == ["in_0"]
    assert appended["bars"] == len(bars)
    assert all(alert["time"] >= bars[-5][0] for alert in appended["alerts"])
    assert set(appended["plots"]["Fast"]) == {str(bar[0]) for bar in bars[-5:]}


@pytest.mark.skipif(not os.path.isfile(RUNNER) or _node_major() < 22, reason="the runner is not built, or no Node 22+ is here")
def test_the_built_runner_continues_a_rule_as_a_whole_run_would_and_checks_it():
    bars = TimeBars(60, "bid").add(ten_second_rows(T0 - 6 * 3600, 6 * 360), T0)
    sha = hashlib.sha256(SCRIPT.encode()).hexdigest()
    load = {
        "op": "load", "rule": "0123456789ab", "script": {"source": SCRIPT, "sha256": sha}, "libraries": [],
        "inputs": {"in_0": 8}, "ticker": "CAPITAL_US100", "timeframe": "1", "bars": bars[:-40],
    }

    async def answer(ask):
        return []

    async def scenario():
        continuing = NodeRunner(runner_command(find_node("node"), RUNNER, 256), answer, timeout_seconds=30)
        whole = NodeRunner(runner_command(find_node("node"), RUNNER, 256), answer, timeout_seconds=30)
        await continuing.start()
        await whole.start()
        try:
            loaded = await continuing.request({**load, "continued": True})
            await whole.request(load)
            pairs = []
            for bar in bars[-40:]:
                message = {"op": "append", "rule": "0123456789ab", "bars": [bar]}
                pairs.append((await continuing.request(message), await whole.request(message)))
            return loaded, pairs, await continuing.request({"op": "check", "rule": "0123456789ab"})
        finally:
            await continuing.stop()
            await whole.stop()

    loaded, pairs, checked = run(scenario())

    assert (loaded["continued"], loaded["whole"]) == (True, None)
    for continued, expected in pairs:
        assert continued["continued"] is True and "continued" not in expected
        assert (continued["bars"], continued["alerts"], continued["plots"]) == (expected["bars"], expected["alerts"], expected["plots"])
    assert sum(len(continued["alerts"]) for continued, _ in pairs) > 0
    assert (checked["same"], checked["compared"], checked["differences"], checked["continued"]) == (True, 40, [], True)


ZONE_SCRIPT = """//@version=6
indicator("Paris time")
plot(hour(time, "Europe/Paris"), "Hour")
plot(minute(time, "Europe/Paris"), "Minute")
plot(timestamp("Europe/Paris", year, month, dayofmonth, 8, 0, 0), "Eight")
"""


@pytest.mark.skipif(not os.path.isfile(RUNNER) or _node_major() < 22, reason="the runner is not built, or no Node 22+ is here")
def test_the_built_runner_reads_times_in_a_time_zone_and_says_how_its_pinets_was_built():
    # Half-hour bars from noon on 24 October 2026 to noon the next day (UTC): Paris leaves summer time at 01:00 UTC.
    start = int(datetime(2026, 10, 24, 12, tzinfo=timezone.utc).timestamp())
    bars = TimeBars(1800, "bid").add(ten_second_rows(start, 24 * 360), start + 24 * 3600)
    sha = hashlib.sha256(ZONE_SCRIPT.encode()).hexdigest()

    async def answer(ask):
        return []

    async def scenario():
        runner = NodeRunner(runner_command(find_node("node"), RUNNER, 256), answer, timeout_seconds=30)
        versions = await runner.start()
        try:
            loaded = await runner.request({
                "op": "load", "rule": "0123456789ab", "script": {"source": ZONE_SCRIPT, "sha256": sha}, "libraries": [],
                "inputs": {}, "ticker": "CAPITAL_US100", "timeframe": "30", "bars": bars, "detail": True,
            })
            return versions, loaded
        finally:
            await runner.stop()

    versions, loaded = run(scenario())

    # PineTS keeps a formatter per time zone (admin_ui/vite/pinetsZoneFormat.ts): what a run's made_with records.
    assert versions["pinets"].endswith("+zone-format")
    plots = loaded["series"]["plots"]
    at = dict(zip(loaded["series"]["times"], zip(plots["Hour"], plots["Minute"], plots["Eight"])))

    def utc(day: int, hour: int, minute: int = 0) -> int:
        return int(datetime(2026, 10, day, hour, minute, tzinfo=timezone.utc).timestamp()) * 1000

    # 00:30 UTC is 02:30 in summer time, and 01:30 UTC is 02:30 again, in winter time.
    assert (at[utc(25, 0, 30)][:2], at[utc(25, 1, 30)][:2]) == ((2, 30), (2, 30))
    assert at[utc(24, 12)][:2] == (14, 0) and at[utc(25, 6)][:2] == (7, 0)
    # 08:00 in Paris: 06:00 UTC on the 24th, in summer time, and 07:00 UTC on the 25th.
    assert (at[utc(24, 12)][2], at[utc(25, 6)][2]) == (utc(24, 6), utc(25, 7))



# ── live rules and shadow rules, each on a runner of their own ──


class Sequence:
    """The order requests reach either runner in."""

    def __init__(self):
        self.seen = []


class NamedRunner(Runner):
    def __init__(self, name, sequence):
        super().__init__()
        self.name, self.sequence = name, sequence

    async def request(self, message):
        self.sequence.seen.append((self.name, message["op"], message.get("rule")))
        return await super().request(message)


def two_runner_engine(scripts, settings=None):
    live_rule = make_rule(scripts, mode="live", name="Live cross")
    shadow_rule = make_rule(scripts, mode="shadow", name="Claude · cross", made_by="claude")
    clock = Clock(T0 + 1.5)
    source = Source(ten_second_rows(T0 - 11 * 3600, 11 * 360 + 30), covered=T0)
    sequence = Sequence()
    live, shadow = NamedRunner("live", sequence), NamedRunner("shadow", sequence)
    journal, sender, telegram = Journal(), Sender(), Telegram()
    engine = Engine(
        settings=settings or TaEngineSettings(enabled=True, history_days=0),
        rules=lambda: read_rules(scripts.root), source=source, runner=live, shadow_runner=shadow, journal=journal,
        sender=sender, notify=telegram, clock=clock, version="test",
        signal_sources={"us100": "engine"},
    )
    return engine, live_rule, shadow_rule, clock, source, live, shadow, sequence, journal, sender, telegram


def new_bars(source, clock, count=6):
    source.rows_by_time += ten_second_rows(source.covered, count, seed=len(source.rows_by_time))
    source.covered += count * 10
    clock.at = source.covered + 1.5


def test_live_rules_run_on_their_runner_first_and_shadow_rules_on_theirs(scripts):
    engine, live_rule, shadow_rule, clock, source, live, shadow, sequence, *_ = two_runner_engine(scripts)

    run(engine.tick())

    assert [entry for entry in sequence.seen] == [("live", "load", live_rule["id"]), ("shadow", "load", shadow_rule["id"])]


@pytest.mark.parametrize("why", ["The Pine runner ended (exit code 9)", "The Pine runner took longer than 30 s"])
def test_a_shadow_runner_that_ends_never_reloads_a_live_rule_whose_signal_is_still_sent(scripts, why):
    engine, live_rule, shadow_rule, clock, source, live, shadow, sequence, journal, sender, telegram = two_runner_engine(scripts)
    run(engine.tick())
    new_bars(source, clock, 6)
    live.alerting = {(source.covered - 60) * 1000}
    shadow.failing = ("append", RunnerDown(why))

    run(engine.tick())
    states = {state["rule_id"]: state for state in journal.rule_states[-1]}

    assert [op for name, op, _ in sequence.seen if name == "live"] == ["load", "append"]
    assert len(sender.sent) == 1
    assert states[live_rule["id"]]["state"] == "running"
    assert states[shadow_rule["id"]]["state"] == "error" and states[shadow_rule["id"]]["detail"] == why
    assert journal.states[-1]["state"] == "running"


def test_a_live_runner_that_ends_does_not_reload_the_shadow_rules_either(scripts):
    engine, live_rule, shadow_rule, clock, source, live, shadow, sequence, journal, *_ = two_runner_engine(scripts)
    run(engine.tick())
    new_bars(source, clock, 6)
    live.failing = ("append", RunnerDown("The Pine runner took longer than 30 s"))

    run(engine.tick())

    assert [op for name, op, _ in sequence.seen if name == "shadow"] == ["load", "append"]


def test_shadow_rules_take_turns_in_their_share_of_a_tick_and_lose_no_bar_when_they_wait(scripts):
    settings = TaEngineSettings(enabled=True, history_days=0, shadow_seconds_per_tick=1)
    engine, live_rule, shadow_rule, clock, source, live, shadow, sequence, *_ = two_runner_engine(scripts, settings)
    second = make_rule(scripts, mode="shadow", name="Claude · second", made_by="claude")
    original = shadow.request

    async def slow(message):
        # Each request of a shadow rule takes the whole of their share of the tick.
        clock.at += 2
        return await original(message)

    shadow.request = slow
    given = []
    for _ in range(3):
        run(engine.tick())
        given.append([(op, rule) for name, op, rule in sequence.seen if name == "shadow"])
        sequence.seen.clear()
        new_bars(source, clock, 6)

    # One shadow rule a tick, the one given its bars longest ago first; the live rule every tick.
    assert given == [[("load", shadow_rule["id"])], [("load", second["id"])], [("append", shadow_rule["id"])]]
    assert [request["op"] for request in live.requests] == ["load", "append", "append"]
    # The rule that waited a tick is given both bars since: none was lost.
    waited = shadow.requests[-1]["bars"]
    assert [bar[0] for bar in waited] == [T0 * 1000, (T0 + 60) * 1000]
    # The rule that waited to be loaded starts from the same history as the other.
    assert shadow.requests[1]["bars"][0][0] == shadow.requests[0]["bars"][0][0]


def test_a_rule_moved_from_shadow_to_live_is_loaded_again_on_the_live_runner(scripts):
    engine, live_rule, shadow_rule, clock, source, live, shadow, sequence, *_ = two_runner_engine(scripts)
    run(engine.tick())
    store = RuleStore(scripts)
    store.set_mode(live_rule["id"], "off", store.load()["revision"])
    store.set_mode(shadow_rule["id"], "live", store.load()["revision"])
    new_bars(source, clock, 6)

    run(engine.tick())

    assert ("shadow", "unload", shadow_rule["id"]) in sequence.seen
    assert sequence.seen[-1] == ("live", "load", shadow_rule["id"])


def test_a_shadow_rule_an_agent_made_is_said_on_telegram_once_a_day(scripts):
    engine, live_rule, shadow_rule, clock, source, live, shadow, sequence, journal, sender, telegram = two_runner_engine(scripts)
    shadow.failing = ("load", RunnerFailed({"message": "Undeclared identifier", "file": "script", "line": 4}))

    run(engine.tick())
    clock.at += 3600
    run(engine.tick())

    assert sum("Claude · cross" in message for message in telegram.messages) == 1


def test_the_shadow_runner_stops_once_no_shadow_rule_is_on(scripts):
    engine, live_rule, shadow_rule, clock, source, live, shadow, sequence, *_ = two_runner_engine(scripts)
    run(engine.tick())
    store = RuleStore(scripts)
    store.set_mode(shadow_rule["id"], "off", store.load()["revision"])

    run(engine.tick())

    assert ("shadow", "unload", shadow_rule["id"]) in sequence.seen
    assert not shadow.running and live.running


def test_without_a_shadow_rule_no_second_runner_is_started(scripts):
    rule = make_rule(scripts, mode="live")
    clock = Clock(T0 + 1.5)
    sequence = Sequence()
    live, shadow = NamedRunner("live", sequence), NamedRunner("shadow", sequence)
    engine = Engine(
        settings=TaEngineSettings(enabled=True, history_days=0), rules=lambda: read_rules(scripts.root),
        source=Source(ten_second_rows(T0 - 3600, 360), covered=T0), runner=live, shadow_runner=shadow, journal=Journal(),
        sender=Sender(), notify=Telegram(), clock=clock, version="test",
        signal_sources={"us100": "engine"},
    )

    run(engine.tick())

    assert (live.starts, shadow.starts) == (1, 0)


# ── what the engine measures of itself, for the admin's Engine monitor (src/ta_engine/monitoring.py) ──


def test_each_run_is_measured_and_a_signal_finds_its_run_by_its_tick(scripts):
    engine, rule, clock, source, runner, journal, sender, _ = engine_with(scripts, mode="live")
    run(ticked(engine))
    runner.alerting = {T0 * 1000}
    source.rows_by_time += ten_second_rows(T0, 6, seed=3)
    source.covered, clock.at = T0 + 60, T0 + 61.5
    answer = runner.request

    async def slow(message):
        # The runner takes a quarter of a second over the new bar.
        clock.at += 0.25
        return await answer(message)

    runner.request = slow
    run(ticked(engine))

    load, append = journal.runs
    assert (load["kind"], load["mode"], load["runner"], load["outcome"], load["signals"]) == ("load", "live", "live", "ok", 0)
    assert load["bars_given"] == load["bars_held"] == len(runner.requests[0]["bars"]) and load["pinets_ms"] == 3
    assert (append["kind"], append["bars_given"], append["alerts"], append["signals"], append["outcome"]) == ("append", 1, 1, 1, "ok")
    # A signal's raised_at is its run's tick_at: how the Engine monitor joins the two.
    [signal] = journal.signals
    assert append["tick_at"] == signal["raised_at"] == moment(T0 + 61.5)
    assert (append["started_at"], append["ended_at"], append["milliseconds"]) == (moment(T0 + 61.5), moment(T0 + 61.75), 250)
    assert append["bar_closed_at"] == moment(T0 + 60) and append["done_at"] == moment(T0 + 61.75)
    first, second = journal.ticks
    assert (first["loads"], first["runs"], first["rules_on"], first["restarted"]) == (1, 1, 1, False)
    # The engine's first tick since it started is said: the feed may have stopped with it.
    assert first["figures"] == {"first": True} and second["figures"] == {}
    assert (second["tick_at"], second["runs"], second["loads"], second["failed"]) == (moment(T0 + 61.5), 1, 0, 0)
    assert second["rows_read"] == sum(1 for row in source.rows_by_time if T0 <= row[0] < T0 + 60)
    assert (second["covered_until"], second["milliseconds"], second["error"]) == (moment(T0 + 60), 250, None)


def test_a_run_the_script_refuses_and_one_that_ends_its_runner_are_told_apart(scripts):
    engine, rule, clock, source, runner, journal, sender, _ = engine_with(scripts)
    runner.failing = ("load", RunnerFailed({"message": "Undeclared identifier", "file": "script", "line": 4}))
    run(ticked(engine))
    runner.failing = None
    source.rows_by_time += ten_second_rows(T0, 30, seed=3)
    source.covered, clock.at = T0 + 300, T0 + 301.5
    run(ticked(engine))
    runner.failing = ("append", RunnerDown("The Pine runner ended (exit code 9)"))
    new_bars(source, clock, 6)

    run(ticked(engine))

    failed, loaded, ended = journal.runs
    assert (failed["kind"], failed["outcome"]) == ("load", "failed") and "Undeclared identifier (script, line 4)" in failed["detail"]
    assert (loaded["kind"], loaded["outcome"]) == ("load", "ok")
    assert (ended["kind"], ended["outcome"], ended["detail"]) == ("append", "ended", "The Pine runner ended (exit code 9)")
    assert [tick["failed"] for tick in journal.ticks] == [1, 0, 1]


def test_a_shadow_rule_left_for_the_next_tick_is_counted_and_its_time_is_its_runners(scripts):
    settings = TaEngineSettings(enabled=True, history_days=0, shadow_seconds_per_tick=1)
    engine, live_rule, shadow_rule, clock, source, live, shadow, sequence, journal, *_ = two_runner_engine(scripts, settings)
    second = make_rule(scripts, mode="shadow", name="Claude · second", made_by="claude")
    answer = shadow.request

    async def slow(message):
        clock.at += 2
        return await answer(message)

    shadow.request = slow
    run(ticked(engine))

    [tick] = journal.ticks
    assert (tick["deferred_rules"], tick["rules_on"], tick["runs"]) == ([second["id"]], 3, 2)
    runs = {row["rule_id"]: row for row in journal.runs}
    assert (runs[live_rule["id"]]["runner"], runs[live_rule["id"]]["milliseconds"]) == ("live", 0)
    assert (runs[shadow_rule["id"]]["runner"], runs[shadow_rule["id"]]["mode"], runs[shadow_rule["id"]]["milliseconds"]) == ("shadow", "shadow", 2000)


def test_the_series_a_script_asks_for_count_in_the_run_that_asked(scripts):
    engine, rule, clock, source, runner, journal, sender, _ = engine_with(scripts)
    series, answer = engine._series, runner.request

    async def slow_series(ask):
        clock.at += 0.04
        return await series(ask)

    async def request(message):
        # As the runner asks for the series a script reads (request.security) while it loads a rule.
        if message["op"] == "load":
            for timeframe in ("5", "15"):
                await engine.answer_series({"ticker": "CAPITAL_US100", "timeframe": timeframe, "from": None, "to": None})
        return await answer(message)

    engine._series, runner.request = slow_series, request
    run(ticked(engine))

    [load] = journal.runs
    assert (load["asks"], load["asks_ms"], load["milliseconds"]) == (2, 80, 80)


def test_measures_older_than_the_days_kept_are_removed_at_start_and_at_each_restart(scripts):
    settings = TaEngineSettings(enabled=True, history_days=0, monitoring_days=3)
    engine, rule, clock, source, runner, journal, sender, _ = engine_with(scripts, settings=settings)
    run(ticked(engine))
    # 15 Oct, 21:15 UTC: past the next restart.
    restart = T0 + 13 * 3600 + 15 * 60
    source.rows_by_time += ten_second_rows(T0, 13 * 360 + 120, seed=5)
    source.covered, clock.at = restart + 600, restart + 601.5
    run(ticked(engine))
    new_bars(source, clock, 6)
    run(ticked(engine))

    assert journal.purged == [moment(T0 + 1.5 - 3 * 86_400), moment(restart + 601.5 - 3 * 86_400)]
    assert [tick["restarted"] for tick in journal.ticks] == [False, True, False]
    # The daily restart is not a start: the engine's process, and the feed, kept running.
    assert [tick["figures"] for tick in journal.ticks] == [{"first": True}, {}, {}]


def test_the_engine_says_how_long_it_keeps_its_measures_and_how_their_writing_goes(scripts):
    engine, rule, clock, source, runner, journal, sender, _ = engine_with(scripts)
    run(ticked(engine))
    run(ticked(engine))

    figures = journal.states[-1]["figures"]["monitoring"]
    assert (figures["days"], figures["waiting"], figures["dropped"], figures["error"]) == (7, 0, 0, None)
    assert (figures["written_at"], figures["purged_at"]) == (T0 + 1.5, T0 + 1.5)


@pytest.mark.parametrize("trouble", ["refuses", "hangs"])
def test_measures_the_database_cannot_take_cost_no_signal(scripts, trouble, monkeypatch):
    engine, rule, clock, source, runner, journal, sender, _ = engine_with(scripts, mode="live")
    monkeypatch.setattr("src.ta_engine.monitoring.WRITE_TIMEOUT_SECONDS", 0.05)

    async def write_monitoring(ticks, runs):
        if trouble == "refuses":
            raise ConnectionError("the database is gone")
        await asyncio.sleep(3600)

    journal.write_monitoring = write_monitoring
    run(ticked(engine))
    runner.alerting = {T0 * 1000}
    source.rows_by_time += ten_second_rows(T0, 6, seed=3)
    source.covered, clock.at = T0 + 60, T0 + 61.5

    run(ticked(engine))

    assert len(sender.sent) == 1 and journal.completed[-1][1] == "sent"
    assert engine.monitoring.dropped == 2 and journal.ticks == []
    assert engine.monitoring.error == ("ConnectionError: the database is gone" if trouble == "refuses" else "TimeoutError (no answer in time)")


def test_each_tick_reads_the_memory_of_both_runners_once_its_rules_ran(scripts):
    live_rule = make_rule(scripts, mode="live", name="Live cross")
    make_rule(scripts, mode="shadow", name="Claude · cross", made_by="claude")
    clock, sequence = Clock(T0 + 1.5), Sequence()
    live, shadow = NamedRunner("live", sequence), NamedRunner("shadow", sequence)
    journal, read = Journal(), []

    def memory(runners):
        read.append((dict(runners), len(sequence.seen)))
        return {"live_rss_mb": 210.5, "shadow_rss_mb": 150.0, "memory_used_mb": 520.0, "memory_limit_mb": 1024.0, "oom_kills": 0}

    engine = Engine(
        settings=TaEngineSettings(enabled=True, history_days=0), rules=lambda: read_rules(scripts.root),
        source=Source(ten_second_rows(T0 - 3600, 360), covered=T0), runner=live, shadow_runner=shadow, journal=journal,
        sender=Sender(), notify=Telegram(), clock=clock, version="test",
        monitoring=Monitoring(journal, days=7, clock=clock, memory=memory),
        signal_sources={"us100": "engine"},
    )

    run(ticked(engine))

    assert read == [({"live": live, "shadow": shadow}, 2)]
    [tick] = journal.ticks
    assert (tick["live_rss_mb"], tick["shadow_rss_mb"], tick["memory_used_mb"], tick["memory_limit_mb"]) == (210.5, 150.0, 520.0, 1024.0)
    assert (tick["engine_rss_mb"], tick["runner_starts"], tick["shadow_runner_starts"]) == (None, 1, 1)
    assert {row["rule_id"] for row in journal.runs} >= {live_rule["id"]}


# ── continued runs, checked against a whole run ──


def ops(runner):
    return [message["op"] for message in runner.requests]


def test_a_rules_new_bars_continue_its_run_which_a_whole_run_checks_at_the_first_then_every_ten_minutes(scripts):
    engine, rule, clock, source, runner, journal, sender, telegram = engine_with(scripts, mode="live")
    runner.whole_because = None
    run(ticked(engine))
    for count in (6, 6, CHECK_SECONDS // 10):
        new_bars(source, clock, count)
        run(ticked(engine))

    assert ops(runner) == ["load", "append", "check", "append", "append", "check"]
    assert runner.requests[0]["continued"] is True
    assert [row["figures"] for row in journal.runs] == [{"continued": True}] * 4
    first, second, third, fourth = journal.ticks
    assert "checks" not in first["figures"] and "checks" not in third["figures"]
    [check] = second["figures"]["checks"]
    assert check == {
        "rule_id": rule["id"], "mode": "live", "runner": "live", "ms": 0, "pinets_ms": 40, "bars": 120, "compared": 3,
        "same": True, "differences": [], "outcome": "ok", "detail": None,
    }
    assert [entry["rule_id"] for entry in fourth["figures"]["checks"]] == [rule["id"]]
    [state] = journal.rule_states[-1]
    assert state["figures"] == {
        "milliseconds": 3, "continued": True, "whole": None, "checks": 2, "whole_since": None, "whole_for": None, "runner": "live",
    }
    assert telegram.messages == []


def test_a_check_waits_for_a_tick_that_leaves_it_time_unless_it_is_late(scripts):
    engine, rule, clock, source, runner, *_ = engine_with(scripts)
    runner.whole_because = None
    answer = runner.request

    async def slow(message):
        if message["op"] in ("load", "check"):
            # A whole run of 8 s: 10 s expected of the next, more than is left of a tick.
            clock.at += 8
        return await answer(message)

    runner.request = slow
    run(ticked(engine))
    new_bars(source, clock, 6)
    run(ticked(engine))
    new_bars(source, clock, CHECK_SECONDS // 10 - 6)
    run(ticked(engine))
    new_bars(source, clock, 6)
    run(ticked(engine))

    # Due at the first new bar, the check waited; CHECK_SECONDS late, it ran all the same.
    assert ops(runner) == ["load", "append", "append", "check", "append"]


def test_a_continued_run_a_whole_run_differs_from_runs_whole_from_then_on_and_is_said(scripts):
    engine, rule, clock, source, runner, journal, sender, telegram = engine_with(scripts, mode="live")
    differs = 'alertcondition "Up" at 2026-10-15T08:00:00Z only in the whole run'
    runner.whole_because, runner.differs = None, differs
    run(ticked(engine))
    new_bars(source, clock, 6)
    run(ticked(engine))
    new_bars(source, clock, 6)
    run(ticked(engine))
    # The next restart_time (15 Oct, 21:15 UTC): every rule starts again.
    restart = T0 + 13 * 3600 + 15 * 60
    count = (restart + 600 - source.covered) // 10
    new_bars(source, clock, count)
    run(ticked(engine))

    why = f"a whole run differed from its continued run: {differs}"
    assert ops(runner) == ["load", "append", "check", "append", "load"]
    assert [entry["same"] for entry in journal.ticks[1]["figures"]["checks"]] == [False]
    # The moment its run was let go, on the check's measure.
    [check] = journal.ticks[1]["figures"]["checks"]
    assert (check["left_continued"], check["cause"]) == (why, "differed")
    assert [row["figures"] for row in journal.runs[1:]] == [{"continued": True}, {}, {}]
    assert telegram.messages == [f"⚠️ WATA TA engine, rule 'Cross on US100': {why}. Each new bar runs its script whole from now on."]
    # Loaded again the next day, whole from the start: until the engine starts again.
    assert runner.requests[-1]["continued"] is False
    [state] = journal.rule_states[-1]
    assert state["figures"]["continued"] is False and state["figures"]["whole"] == f"{why}, until the engine starts again"


def test_a_runner_that_ended_holding_continued_runs_runs_its_rules_whole_until_the_next_restart_time(scripts):
    engine, rule, clock, source, runner, journal, *_ = engine_with(scripts)
    runner.whole_because = None
    run(ticked(engine))
    runner.failing = ("append", RunnerDown("The Pine runner ended (exit code -6): aborted (SIGABRT): Node does so when its heap is full."))
    new_bars(source, clock, 6)
    run(ticked(engine))
    runner.failing = None
    # Tried again after its pause, then the next day.
    new_bars(source, clock, 36)
    run(ticked(engine))
    restart = T0 + 13 * 3600 + 15 * 60
    new_bars(source, clock, (restart + 600 - source.covered) // 10)
    run(ticked(engine))

    loads = [message["continued"] for message in runner.requests if message["op"] == "load"]
    assert loads == [True, False, True]
    states = [state for states in journal.rule_states for state in states]
    assert "its runner ended while it held continued runs, until 2026-10-15T21:15:00+00:00" in {
        state["figures"]["whole"] for state in states
    }


def test_a_rule_whose_run_cannot_continue_runs_whole_says_why_and_is_never_checked(scripts):
    engine, rule, clock, source, runner, journal, *_ = engine_with(scripts)
    runner.whole_because = "its script reads barstate.islast"
    run(ticked(engine))
    new_bars(source, clock, 6)
    run(ticked(engine))

    assert ops(runner) == ["load", "append"]
    assert all(row["figures"] == {} for row in journal.runs)
    [state] = journal.rule_states[-1]
    assert (state["figures"]["continued"], state["figures"]["whole"]) == (False, "its script reads barstate.islast")


def test_a_rule_the_runner_puts_back_to_whole_runs_is_no_longer_checked(scripts):
    engine, rule, clock, source, runner, journal, *_ = engine_with(scripts)
    runner.whole_because = None
    run(ticked(engine))
    # The runner's heap past its share: the rule of the most bars runs whole.
    runner.modes[rule["id"]] = "the runner's heap was 61 % full, past the 50 % it may be at holding runs"
    for _ in range(2):
        new_bars(source, clock, CHECK_SECONDS // 10)
        run(ticked(engine))

    assert ops(runner) == ["load", "append", "append"]
    [state] = journal.rule_states[-1]
    assert state["figures"]["whole"] == "the runner's heap was 61 % full, past the 50 % it may be at holding runs"


HEAP_FULL = "the runner's heap would be 72 % full at its next check, past the 60 % it may be at holding runs"


def test_a_run_its_runner_lets_go_for_its_heap_is_said_once_and_its_moment_marked(scripts):
    engine, rule, clock, source, runner, journal, sender, telegram = engine_with(scripts)
    runner.whole_because = None
    run(ticked(engine))
    # Let go at another rule's load or check: its next new bar says so, and the one after says nothing more.
    runner.modes[rule["id"]] = HEAP_FULL
    for _ in range(2):
        new_bars(source, clock, 6)
        run(ticked(engine))

    left = [row for row in journal.runs if "left_continued" in row["figures"]]
    assert [(row["kind"], row["figures"]) for row in left] == [("append", {"left_continued": HEAP_FULL, "cause": "heap"})]
    [state] = journal.rule_states[-1]
    assert state["figures"]["whole"] == HEAP_FULL
    assert (state["figures"]["whole_for"], state["figures"]["runner"]) == ("heap", "live")
    assert state["figures"]["whole_since"] == left[0]["tick_at"].isoformat()
    [message] = telegram.messages
    assert message.startswith(f"⚠️ WATA TA engine, rule {rule['name']!r}: {HEAP_FULL}. Each new bar runs its script whole over its ")
    assert "until the daily restart at 21:15 UTC." in message
    assert message.endswith(
        "A larger heap for its runner holds it: trade.config.ta_engine.runner_memory_mb, 512 MB now, read at the engine's start."
    )


def test_a_check_after_which_its_runner_lets_the_run_go_names_the_shadow_runners_heap(scripts):
    engine, live_rule, shadow_rule, clock, source, live, shadow, sequence, journal, sender, telegram = two_runner_engine(scripts)
    live.whole_because = shadow.whole_because = None
    shadow.lets_go[shadow_rule["id"]] = HEAP_FULL
    run(ticked(engine))
    for _ in range(2):
        new_bars(source, clock, 6)
        run(ticked(engine))

    checks = [entry for tick in journal.ticks for entry in tick["figures"].get("checks", [])]
    assert [(entry["rule_id"], entry.get("left_continued"), entry.get("cause")) for entry in checks] == [
        (live_rule["id"], None, None), (shadow_rule["id"], HEAP_FULL, "heap"),
    ]
    states = {state["rule_id"]: state["figures"] for state in journal.rule_states[-1]}
    assert (states[shadow_rule["id"]]["whole_for"], states[shadow_rule["id"]]["runner"]) == ("heap", "shadow")
    assert states[live_rule["id"]]["whole_since"] is None and states[live_rule["id"]]["continued"] is True
    [message] = [message for message in telegram.messages if HEAP_FULL in message]
    assert "trade.config.ta_engine.shadow_runner_memory_mb, 256 MB now" in message


def test_a_rule_its_runner_cannot_hold_from_its_load_says_so(scripts):
    engine, rule, clock, source, runner, journal, sender, telegram = engine_with(scripts)
    runner.whole_because = HEAP_FULL
    run(ticked(engine))

    [load] = journal.runs
    assert load["figures"] == {"left_continued": HEAP_FULL, "cause": "heap"}
    [state] = journal.rule_states[-1]
    assert state["figures"]["whole_for"] == "heap" and state["figures"]["whole_since"] is not None
    assert len(telegram.messages) == 1 and HEAP_FULL in telegram.messages[0]


def test_a_rule_whose_script_never_continues_is_whole_from_its_load_without_a_word(scripts):
    engine, rule, clock, source, runner, journal, sender, telegram = engine_with(scripts)
    runner.whole_because = "its script reads barstate.islast"
    run(ticked(engine))

    [load] = journal.runs
    assert load["figures"] == {}
    [state] = journal.rule_states[-1]
    assert (state["figures"]["whole_for"], state["figures"]["whole_since"]) == (None, None)
    assert telegram.messages == []


def test_one_check_a_tick_the_live_rules_first(scripts):
    engine, live_rule, shadow_rule, clock, source, live, shadow, sequence, journal, *_ = two_runner_engine(scripts)
    live.whole_because = shadow.whole_because = None
    run(ticked(engine))
    new_bars(source, clock, 6)
    run(ticked(engine))
    new_bars(source, clock, 6)
    run(ticked(engine))

    checks = [(name, rule_id) for name, op, rule_id in sequence.seen if op == "check"]
    assert checks == [("live", live_rule["id"]), ("shadow", shadow_rule["id"])]
    assert [[entry["rule_id"] for entry in tick["figures"].get("checks", [])] for tick in journal.ticks] == [
        [], [live_rule["id"]], [shadow_rule["id"]],
    ]


# ── a signal's way rehearsed between signals ──

def _rehearsed(sender, order=None):
    """``sender`` given the real sender's ``warm``: what it was asked to post, in order with the signals sent."""
    sender.warmed = []

    async def warm(body):
        sender.warmed.append(body)
        if order is not None:
            order.append("rehearsal")
        return True

    sender.warm = warm
    return sender


def test_a_live_rule_s_way_is_rehearsed_every_twenty_seconds_and_a_shadow_rule_s_never(scripts):
    engine, rule, clock, source, runner, journal, sender, telegram = engine_with(scripts)
    _rehearsed(sender)
    run(engine.tick())
    clock.at += 30
    run(engine.tick())
    assert sender.warmed == []

    rules = RuleStore(scripts)
    rules.set_mode(rule["id"], "live", rules.load()["revision"])
    clock.at += 10
    run(engine.tick())
    [body] = sender.warmed
    # Made as a signal is made and of a kind the web server's form takes; which it is matters to nothing: the
    # web server stores no rehearsal.
    assert body == {
        "action": "daily_stats", "indice": "us100",
        "signal_timestamp": moment(clock.at - clock.at % 10).strftime("%Y-%m-%dT%H:%M:%SZ"),
        "alert_timestamp": moment(clock.at).strftime("%Y-%m-%dT%H:%M:%SZ"),
    }

    clock.at += 10
    run(engine.tick())
    assert len(sender.warmed) == 1
    clock.at += 10
    run(engine.tick())
    assert len(sender.warmed) == 2
    # Never a signal: nothing was sent, journaled or said.
    assert sender.sent == [] and journal.signals == [] and telegram.messages == []


def test_a_rehearsal_comes_after_the_signals_of_its_tick(scripts):
    engine, rule, clock, source, runner, journal, sender, _ = engine_with(scripts, mode="live")
    order = []
    _rehearsed(sender, order)
    send = sender.send

    async def sent(body, key=None, patience=None):
        order.append("signal")
        return await send(body, key=key, patience=patience)

    sender.send = sent
    run(engine.tick())
    assert order == ["rehearsal"]

    runner.alerting = {T0 * 1000}
    source.rows_by_time += ten_second_rows(T0, 6, seed=3)
    source.covered, clock.at = T0 + 60, T0 + 60.1
    run(engine.tick())

    assert order == ["rehearsal", "signal", "rehearsal"]


def test_a_rehearsal_that_fails_costs_the_tick_nothing(scripts):
    engine, rule, clock, source, runner, journal, sender, telegram = engine_with(scripts, mode="live")

    async def warm(body):
        raise RuntimeError("the web server is starting again")

    sender.warm = warm
    run(engine.tick())
    runner.alerting = {T0 * 1000}
    source.rows_by_time += ten_second_rows(T0, 6, seed=3)
    source.covered, clock.at = T0 + 60, T0 + 60.1
    run(engine.tick())

    assert len(sender.sent) == 1 and telegram.messages == []
    assert journal.rule_states[-1][0]["state"] == "running"


def test_the_coverage_row_is_asked_for_often_at_first_then_less(scripts, monkeypatch):
    import time

    import src.ta_engine.engine as engine_module

    # A tenth of the real pace: every 5 ms for 60 ms, then every 40 ms, 200 ms at the latest.
    monkeypatch.setattr(engine_module, "ASK_OFTEN_FOR_SECONDS", 0.06)
    monkeypatch.setattr(engine_module, "ASK_LATER_EVERY_SECONDS", 0.04)
    engine, source, boundary, asked = _waiting(scripts, monkeypatch)
    monkeypatch.setattr(engine_module, "EARLIEST_SECONDS", 0.005)
    monkeypatch.setattr(engine_module, "ASK_EVERY_SECONDS", 0.005)
    monkeypatch.setattr(engine_module, "SETTLE_SECONDS", 0.2)

    run(engine._wait_for_rows(boundary))

    waited = time.time() - boundary
    early = [at for at in asked if at < 0.06]
    late = [at for at in asked if at >= 0.07]
    assert 0.2 <= waited < 0.5
    # Several times in the first 60 ms, a handful afterwards: never the early pace to the end.
    assert len(early) >= 4 and 1 <= len(late) <= 5


def test_a_tick_begins_within_hundredths_of_a_second_of_the_feed_s_row():
    import src.ta_engine.engine as engine_module
    from src.capital_feed.recorder import CLOSE_AFTER_SECONDS

    # The feed writes its row this long after the boundary; the engine first asks a little later, then often.
    assert CLOSE_AFTER_SECONDS < engine_module.EARLIEST_SECONDS <= 0.05
    assert engine_module.ASK_EVERY_SECONDS <= 0.02 < engine_module.ASK_OFTEN_FOR_SECONDS
    assert engine_module.SETTLE_SECONDS == 1.5


# ── what the runner is asked to keep and answer ──

def test_the_engine_tells_the_runner_what_each_rule_reads_of_its_runs(scripts):
    engine, rule, clock, source, runner, journal, sender, _ = engine_with(scripts)
    reading = make_rule(scripts, name="Reads its confidence", confidence_plot="Confidence", alert_calls="message",
                        alerts=[{"title": "Up", "action": "long"}, {"title": "Down", "action": "ignore"}])

    run(engine.tick())

    reads = {request["rule"]: request["reads"] for request in runner.requests if request["op"] == "load"}
    # The alerts it maps to something (a message is read too), and no plot: it names none.
    assert reads[rule["id"]] == {"alerts": ["Down", "Up"], "alert_calls": False, "plots": False}
    assert reads[reading["id"]] == {"alerts": ["Up"], "alert_calls": True, "plots": True}


@pytest.mark.skipif(not os.path.isfile(RUNNER) or _node_major() < 22, reason="the runner is not built, or no Node 22+ is here")
def test_the_built_runner_raises_for_a_rule_that_says_what_it_reads_what_it_raises_for_one_that_reads_everything():
    rows = ten_second_rows(T0 - 8 * 3600, 8 * 360)
    bars = TimeBars(60, "bid").add(rows, T0)
    sha = hashlib.sha256(SCRIPT.encode()).hexdigest()
    reads = {"alerts": ["Up"], "alert_calls": False, "plots": False}

    async def answer(ask):
        return []

    def load(rule, **more):
        return {"op": "load", "rule": rule, "script": {"source": SCRIPT, "sha256": sha}, "libraries": [],
                "inputs": {"in_0": 8}, "ticker": "CAPITAL_US100", "timeframe": "1", "bars": bars[:-60], **more}

    async def scenario():
        runner = NodeRunner(runner_command(find_node("node"), RUNNER, 256), answer, timeout_seconds=30)
        await runner.start()
        try:
            everything = await runner.request(load("0123456789ab"))
            lean = await runner.request(load("0123456789ac", reads=reads))
            held = await runner.request(load("0123456789ad", reads=reads, continued=True))
            added = []
            for bar in bars[-60:]:
                full = await runner.request({"op": "append", "rule": "0123456789ab", "bars": [bar]})
                continued = await runner.request({"op": "append", "rule": "0123456789ad", "bars": [bar]})
                added.append((full, continued))
            return everything, lean, held, added, await runner.request({"op": "check", "rule": "0123456789ad"})
        finally:
            await runner.stop()

    everything, lean, held, added, checked = run(scenario())

    ups = [alert for alert in everything["alerts"] if alert["title"] == "Up"]
    assert ups and len(everything["alerts"]) > len(ups)
    # The alerts it reads, at the bars a run that keeps everything raises them at, and no plot: it reads none.
    assert lean["alerts"] == ups and lean["plots"] == {}
    assert everything["plots"]["Fast"] and held["continued"] is True
    for full, continued in added:
        assert continued["alerts"] == [alert for alert in full["alerts"] if alert["title"] == "Up"]
        assert continued["plots"] == {} and continued["continued"] is True
    # Its continued run, which keeps no plot, is compared with a whole run on the script's own variables.
    assert checked["same"] is True and checked["compared"] == 60 and checked["differences"] == []
