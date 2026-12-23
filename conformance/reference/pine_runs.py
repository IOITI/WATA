"""
How the program that runs a Pine script is spoken to (src/ta_engine/runner.py). The runner here is a stand-in that plays a
part: for each line it is told, what it says, what it complains of, how it ends. The same part is played to the Go code,
by a stand-in of its own. Everything is made up.
"""

import asyncio
import json
import logging
import math
import sys
import tempfile
from pathlib import Path
from types import SimpleNamespace

from conformance.reference import answers
from conformance.reference.pine import ODD, TEXTS, a_value
from conformance.reference.pine_signals import RULE, SCRIPTS, pin

RUNNER = "internal/pine/runner"

# What it is told is kept beside its part. @id is that of the request it was told last.
STAND_IN = """
import json, os, signal, sys
part, number = json.load(open(sys.argv[1])), ""
with open(sys.argv[1] + ".heard", "a") as heard:
    for steps, line in zip(part, sys.stdin):
        heard.write(line)
        heard.flush()
        number = str(json.loads(line).get("id", number))
        for kind, what in steps:
            if kind == "say":
                sys.stdout.buffer.write(what.replace("@id", number).encode() + b"\\n")
            elif kind == "say bytes":
                sys.stdout.buffer.write(what.replace("@id", number).encode("latin-1"))
            elif kind == "complain":
                sys.stderr.buffer.write(what.encode("latin-1"))
            sys.stdout.flush()
            sys.stderr.flush()
            if kind == "exit":
                os._exit(what)
            elif kind == "be killed":
                os.kill(os.getpid(), signal.SIGKILL)
    sys.stdin.read()
"""


class Logged(logging.Handler):
    def __init__(self):
        super().__init__()
        self.lines = []

    def emit(self, record):
        self.lines.append([record.levelname, record.getMessage()])


def conversation(part, requests, series, *, timeout=20.0) -> dict:
    """The requests made one after the other of a runner that plays its part, and what came of each."""
    from src.ta_engine import runner as runners

    asked, outcomes, logged, left = [], [], Logged(), iter(series)

    async def answer(ask):
        asked.append([ask.get("ticker"), ask.get("timeframe"), *(None if ask.get(name) is None else float(ask[name]) for name in ("from", "to"))])
        given = next(left)
        if isinstance(given, str):
            raise ValueError(given)
        return given

    async def held(folder):
        Path(folder, "stand_in.py").write_text(STAND_IN)
        Path(folder, "part").write_text(json.dumps(part))
        runner = runners.NodeRunner([sys.executable, "-I", "-S", f"{folder}/stand_in.py", f"{folder}/part"], answer, timeout_seconds=timeout)

        async def outcome(asking):
            try:
                return ["want", json.dumps(await asking)]
            except runners.RunnerFailed as e:
                return ["failed", str(e), json.dumps(e.error)]
            except runners.RunnerDown as e:
                return ["down", str(e)]

        outcomes.append(await outcome(runner.start()))
        for request in requests:
            outcomes.append(await outcome(runner.request(request)))
        await runner.stop()
        return Path(folder, "part.heard").read_text().splitlines()

    log, level = logging.getLogger("src.ta_engine.runner"), logging.getLogger("src.ta_engine.runner").level
    log.addHandler(logged)
    log.setLevel(logging.INFO)
    try:
        with tempfile.TemporaryDirectory() as folder:
            told = asyncio.run(held(folder))
    finally:
        log.removeHandler(logged)
        log.setLevel(level)
    return {"part": json.dumps(part), "requests": [json.dumps(request) for request in requests], "series": [json.dumps(given) for given in series], "timeout": timeout,
            "heard": told, "asked": json.dumps(asked), "outcomes": outcomes, "logged": logged.lines}


HELLO = [["say", '{"id": @id, "ok": true, "op": "hello", "pinets": "0.13.1+zone-format", "node": "v24.1.0"}']]
COMPLAINTS = ("Warning: a script's warning\n", "\n", "   \n", "<--- Last few GCs --->\n\n", "x" * 700 + "\n", "\t indented and trailing \t \n", "\xff\xfe not UTF-8\n",
              "\xc3\xa9t\xc3\xa9\n", "FATAL ERROR: Reached heap limit\n", " " * 510 + "far\n", "one\ntwo\nthree\nfour\n", "\x1c between \x1f\n")


def a_number_or_a_text(draw):
    """What an input may hold: a request holds no NaN and nothing infinite."""
    while isinstance(value := a_value(draw), float) and not math.isfinite(value):
        pass
    return value


def bars_of(draw, most=4) -> list:
    return [[place * 60_000 + draw.choice((0, 1_791_808_200_000)), *(draw.choice((23_000.0, 0.1, 1e16, 1e-7, -0.0, draw.uniform(1, 30_000))) for _ in range(4)),
             draw.randrange(200), place * 60_000 + 60_000] for place in range(draw.randint(0, most))]


# What no runner answers.
ODDITIES = (
    [["say", "not JSON"]], [["say", ""]], [["say", "[1]"]], [["say", "null"]], [["say", '"text"']], [["say", '{"id": null, "ok": true}']], [["say", '{"id": "@id", "ok": true}']],
    [["say", '{"ok": true}']], [["say", '{"id": 99, "ok": true}']], [["say", '{"id": @id, "ok": true} more']], [["say bytes", '{"id": @id, "\xff": 1}\n']],
    [["say bytes", '{"id": @id, "ok": tr'], ["exit", 0]], [["say bytes", "{"], ["exit", 3]],
)


def a_reply(draw) -> tuple[list, bool]:
    """How a request is answered, and whether the runner goes on after."""
    kind = draw.choice(("ok",) * 9 + ("refused",) * 5 + ("odd", "odd", "ended", "ended"))
    more = {draw.choice(("bars", "alerts", "é", "whole", "id ")): draw.choice((a_value(draw), [1.0, None], {"a": {"b": 1e22}}, "\ud800")) for _ in range(draw.randint(0, 3))}
    if kind == "ok":
        return [["say", '{"id": ' + draw.choice(("@id", "@id", "@id.0")) + ', "ok": ' + draw.choice(("true", "true", "1", '"no"')) + "".join(
            f", {json.dumps(key, ensure_ascii=draw.random() < 0.5 or value == chr(0xd800))}: {json.dumps(value)}" for key, value in more.items()) + "}"]], True
    if kind == "refused":
        said = {name: draw.choice(values) for name, values in {
            "message": (*TEXTS[:4], "", None, 12, ["a", 1.0]), "file": ("script", "Lib", None, "", 3), "line": (3, 12, 0, None, "7", 2.5), "column": (1, None)}.items() if draw.random() < 0.8}
        error = said if draw.random() < 0.75 else draw.choice((None, "Not a rule", "", 7, 1.5, [], [1, "é", None], True, {}))
        gone = draw.random() < 0.1
        return [["say", '{"id": @id' + draw.choice(("", ', "ok": false', ', "ok": false', ', "ok": 0', ', "ok": null')) + ("" if gone else f', "error": {json.dumps(error)}') + "}"]], True
    if kind == "odd":
        return draw.choice(ODDITIES), False
    steps = [["complain", draw.choice(COMPLAINTS)] for _ in range(draw.choice((0, 1, 2, 3, 5)))]
    if steps and draw.random() < 0.3:
        steps[-1][1] = steps[-1][1].rstrip("\n")
    return [*steps, draw.choice((["be killed", 0], ["exit", 0], ["exit", 1], ["exit", 3], ["exit", 134]))], False


@answers(RUNNER, "conversations", count=80)
def conversations(draw, count):
    ask = '{"ask": 1, "ticker": "CAPITAL_DE40", "timeframe": "1", "from": null, "to": null, "limit": null}'
    # Two that take too long, one of them in the middle of a line, and one whose first words are no greeting.
    yield conversation([HELLO, []], [{"op": "slow"}, {"op": "next"}], [], timeout=0.5)
    yield conversation([HELLO, [["say", ask]], [["say bytes", '{"id": 2']]], [{"op": "slow"}], [[]], timeout=1.25)
    yield conversation([[["say", '{"id": @id, "ok": false, "error": {"message": "No"}}']]], [], [])
    yield conversation([HELLO, [["say", '{"id": @id, "ok": true}']]], [{"op": "a", "id": "its own", "b": float("inf")}, {"op": "next"}], [])
    # Bars it cannot be given, and one that says all it has to without ending its line.
    yield conversation([HELLO, [["say", ask]]], [{"op": "load"}], [[[0, float("nan"), 1.0, 1.0, 1.0, 1, 60_000]]])
    yield conversation([HELLO, [["say bytes", '{"id": @id, "ok": true}'], ["exit", 0]]], [{"op": "load"}], [])
    for steps in ODDITIES:
        yield conversation([HELLO, steps], [{"op": "load"}, {"op": "next"}], [])
    for _ in range(count - 6 - len(ODDITIES)):
        part, requests, series = [HELLO], [], []
        for place in range(draw.randint(1, 4)):
            requests.append({"op": draw.choice(("load", "append", "é")), **{draw.choice(("rule", "inputs", "id")): draw.choice((a_value(draw), *ODD)) for _ in range(draw.randint(0, 2))}})
            for number in range(draw.choice((0, 0, 0, 1, 1, 2, 3))):
                window = {name: draw.choice((None, 1_791_808_200_000, 12.5)) for name in ("from", "to") if draw.random() < 0.9}
                part.append([["say", json.dumps({"ask": number, "ticker": draw.choice(("CAPITAL_DE40", "é", "")), "timeframe": draw.choice(("1", "45S", "")), **window})]])
                series.append(bars_of(draw) if draw.random() < 0.7 else draw.choice(("WATA has no live bars of 'é'", "No bars\nof it")))
            steps, goes_on = a_reply(draw)
            part.append(steps)
            if not goes_on:
                if draw.random() < 0.5:
                    requests.append({"op": "next"})
                break
        yield conversation(part, requests, series)


@answers(RUNNER, "loads", count=60)
def loads(draw, count):
    """What the TA engine and a replay ask with, of the same rule and the same bars."""
    from src.ta_engine.engine import Engine
    from src.ta_engine.replay import ReplaySession
    from src.ta_engine.rules import EngineRule

    def text(message):
        return json.dumps(message, separators=(",", ":"), allow_nan=False)

    for _ in range(count):
        provider, key = draw.choice((("capital", "US100"), ("dukascopy", "us100"), ("saxo", "123")))
        rule = {**RULE, "id": "0123456789ab", "name": "Trend", "asset": {"provider": provider, "key": key}, "side": draw.choice(("bid", "ask")),
                "bars": draw.choice(({"type": "time", "timeframe": draw.choice(("1", "45S", "240"))}, {"type": "range", "ticks": draw.choice((1, 60, 6000))})),
                "script": pin("a"), "libraries": [pin(letter, name=letter.upper()) for letter in draw.choice(("", "", "b", "bc", "cb"))],
                "inputs": [{"id": f"in_{draw.randrange(4)}", "value": a_number_or_a_text(draw)} for _ in range(draw.randint(0, 4))],
                "alerts": [{"title": title, "action": draw.choice(("ignore", "long", "message"))} for title in draw.sample(("Up", "Down", "é", "Out"), draw.randint(0, 4))],
                "alert_calls": draw.choice(("ignore", "message")), "confidence_plot": draw.choice((None, None, "Conf"))}
        source = SCRIPTS["a" * 12] + draw.choice(("", "", "// {{plot_0}}\n", 'x = "\u2028 é \U0001f600"\n'))
        ours = EngineRule(rule=rule, source=source, libraries=tuple({**library, "source": SCRIPTS[library["id"]]} for library in rule["libraries"]))
        lean, messages, detail, continued = (draw.random() < 0.5 for _ in range(4))
        bars = bars_of(draw)
        session = ReplaySession(rule, ours, None, command=["none"], lean=lean, messages=messages)
        replayed = session.load_request(bars, full=True if detail else None)
        yield {"rule": json.dumps(rule), "source": source, "sources": [library["source"] for library in ours.libraries], "bars": json.dumps(bars),
               "lean": lean, "messages": messages, "detail": detail, "continued": continued,
               "engine": text(Engine._load_request(None, SimpleNamespace(rule=ours), bars, continued=continued)),
               "replay": text({**replayed, "detail": True} if detail else replayed)}
