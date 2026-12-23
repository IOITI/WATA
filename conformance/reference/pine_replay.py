"""
A rule, or a script, run over recorded days as the TA engine runs it (src/ta_engine/replay.py). The runner is the stand-in
of pine_runs.py, whose part is written on the bars it will be given. The prices are a walk made from a seed, which the Go
tests make too: a question holds the seed alone.
"""

import asyncio
import contextlib
import dataclasses
import hashlib
import io
import json
import os
import random
import sys
import tempfile
from pathlib import Path

from conformance.reference import answers
from conformance.reference.pine_runs import HELLO, STAND_IN, a_number_or_a_text
from conformance.reference.pine_signals import RULE, SCRIPTS, an_alert, pin

REPLAY = "internal/pine/replay"
# 12 Oct 2026, 00:00:00 UTC, a Monday.
MONDAY = 1_791_763_200
HOUR, DAY = 3600, 86_400


def digest(text: str) -> str:
    return hashlib.sha256(text.encode()).hexdigest()


def short(text: str) -> str:
    """A text as a question keeps it: whole, or what tells it from any other."""
    return text if len(text) <= 400 else f"sha256 {digest(text)}"


def walk(seed, start, count, scale, move, holes) -> list[tuple]:
    """Ten-second bars that go up and down, so many in a hundred after a hole of up to fifty minutes, now and then without an ask."""
    draw = random.Random(seed)
    price, rows = draw.randrange(20_000 * scale, 30_000 * scale), []
    for _ in range(count):
        if draw.random() < holes / 100:
            start += 10 + 10 * draw.randrange(299)
        opened = price + draw.randrange(2 * move + 1) - move
        price = opened + draw.randrange(2 * move + 1) - move
        bid = (opened, max(opened, price) + draw.randrange(move + 1), min(opened, price) - draw.randrange(move + 1), price)
        spread = 1 + draw.randrange(2 * scale)
        ask = [(value + spread) / scale for value in bid] if draw.random() < 0.9 else [None] * 4
        rows.append((start, *(value / scale for value in bid), *ask, draw.randrange(90)))
        start += 10
    return rows


class Walked:
    """The bars of a few assets, in the place of what WATA recorded."""

    def __init__(self, prices):
        self._prices = {asset: (walk(*made["walk"]), made["decimals"]) for asset, made in prices.items()}

    async def rows(self, provider, key, start, end):
        if f"{provider}/{key}" not in self._prices:
            raise ValueError(f"Nothing was recorded of {provider}/{key}")
        rows, decimals = self._prices[f"{provider}/{key}"]
        return [row for row in rows if start <= row[0] < end], decimals


# ── the engine's days, and the bars of one ──


@answers(REPLAY, "days", count=60)
def days(draw, count):
    from src.ta_engine.replay import engine_windows

    for _ in range(count):
        start = MONDAY + draw.choice((0, 0, 21 * HOUR + 900, draw.randrange(-9 * DAY, 9 * DAY), -MONDAY, -MONDAY - 5))
        end = start + draw.choice((0, 1, -5, DAY, DAY - 1, DAY + 1, 3 * DAY, draw.randrange(5 * DAY)))
        restart = draw.choice((0, 1275, 1439, 5, draw.randrange(1440)))
        yield {"start": start, "end": end, "restart": restart, "want": engine_windows(start, end, restart)}


CHARTS = ({"type": "time", "timeframe": "1"}, {"type": "time", "timeframe": "5"}, {"type": "time", "timeframe": "45S"}, {"type": "time", "timeframe": "10S"},
          {"type": "time", "timeframe": "90S"}, {"type": "time", "timeframe": "1440"}, {"type": "range", "ticks": 60}, {"type": "range", "ticks": 7},
          {"type": "range", "ticks": 600})


@answers(REPLAY, "refusals", count=80)
def refusals(draw, count):
    from src.ta_engine.replay import too_large

    asked = [({"type": "range", "ticks": ticks}, decimals) for ticks, decimals in ((60, 0), (100, 0), (1, 0), (10, 1), (60, 1), (100, 2), (60, 3), (6000, 3), (1000, 3), (1, 5))]
    asked += [(chart, 2) for chart in CHARTS]
    asked += [({"type": "range", "ticks": draw.choice((1, 10, 100, draw.randint(1, 100_000)))}, draw.randint(0, 5)) for _ in range(count - len(asked))]
    for chart, decimals in asked:
        yield {"chart": chart, "decimals": decimals, "want": str(too_large("capital/US100", chart, decimals))}


def built(chart, side, made, decimals, end) -> dict:
    from src.ta_engine import replay

    rows, said = walk(*made), decimals
    if chart["type"] == "range":
        decimals = replay._decimals(rows, decimals)
    asked = {"chart": chart, "side": side, "walk": made, "decimals": said, "end": end}
    try:
        bars = replay.built_bars(replay._builder(chart, side, rows, decimals), rows, end, replay.too_large("dukascopy/us100", chart, decimals))
    except replay.DayTooLarge as e:
        return {**asked, "error": str(e)}
    return {**asked, "count": len(bars), "bars": digest(json.dumps(bars))}


@answers(REPLAY, "builds", count=60)
def builds(draw, count):
    # As many bars as the runner is given, then one more: made by the last ten seconds, by the end, and not at all.
    made = [5, MONDAY, 40_400, 10, 20, 2]
    rows = walk(*made)
    for over in (0, 1):
        for more in (0, 10):
            kept = [*made[:2], 40_000 + over, *made[3:]]
            yield built(CHARTS[3], "bid", kept, None, rows[kept[2] - 1][0] + more)
    yield built({"type": "range", "ticks": 1}, "bid", [6, MONDAY, 100, 1000, 700, 2], None, MONDAY + DAY)
    for _ in range(count - 5):
        start = MONDAY + draw.choice((0, 0, 8 * HOUR, 10 * draw.randrange(8640)))
        made = [draw.randrange(10 ** 6), start, draw.choice((0, 1, 63, 64, 65, 128, 129, draw.randrange(400))), draw.choice((10, 10, 100, 1000)), draw.choice((3, 20, 60)), 2]
        rows = walk(*made)
        until = rows[-1][0] if rows else start
        yield built(draw.choice(CHARTS), draw.choice(("bid", "ask")), made, draw.choice((None, None, 1, 2, 3)), draw.choice((until, until + 10, until + 60, until + DAY, start)))


# ── what answers ──


@answers(REPLAY, "runners", count=12)
def runners(draw, count):
    from src.ta_engine import replay

    here, path = os.getcwd(), replay.RUNNER_PATH
    try:
        replay.RUNNER_PATH = "runner.mjs"
        for place in range(count):
            heap, node = draw.choice((384, 1024)), draw.choice(("/usr/local/bin/node", "node", "/opt/é/node"))
            command = [node, f"--max-old-space-size={heap}", "--permission", "--allow-fs-read=/app/src", "runner.mjs"]
            content = "" if place == 0 else "".join(draw.choice("abc\né/*") for _ in range(draw.randrange(60)))
            with tempfile.TemporaryDirectory() as folder:
                os.chdir(folder)
                Path("runner.mjs").write_text(content)
                yield {"command": command, "program": content, "want": replay._runner_digest(command)}
                os.chdir(here)
    finally:
        os.chdir(here)
        replay.RUNNER_PATH = path


# ── a session ──

TITLES = ("Up", "Down", "Both", "é", "", "None")


def a_program(draw, assets) -> tuple[dict, str, list[str]]:
    provider, _, key = draw.choice(assets).partition("/")
    letters = draw.choice(("", "", "", "b", "bc"))
    rule = {
        **RULE, "id": "0" * 12, "name": "Trend", "asset": {"provider": provider, "key": key}, "side": draw.choice(("bid", "bid", "ask")), "bars": draw.choice(CHARTS[:8]),
        "script": pin("a"), "libraries": [pin(letter, name=letter.upper()) for letter in letters],
        "inputs": [{"id": f"in_{place}", "value": a_number_or_a_text(draw)} for place in range(draw.randint(0, 3))],
        "alerts": [{"title": title, "action": draw.choice(("ignore", "long", "long", "short", "short", "close-position", "close-position", "message", "message"))}
                   for title in draw.sample(TITLES, draw.choice((0, 3, 4, 5, 6)))],
        "alert_calls": draw.choice(("ignore", "message")), "confidence_plot": draw.choice((None, None, "Conf")), "mode": "shadow",
    }
    source = SCRIPTS["a" * 12] + draw.choice(("", "", "// {{plot_0}}\n"))
    return rule, source, [SCRIPTS[letter * 12] for letter in letters]


ASKS = ("CAPITAL_US100", "CAPITAL_DE40", "CAPITAL_DE40.ASK.R7", "CAPITAL:CAPITAL_US100.ASK", "DUKASCOPY_US100.R600", "SAXO_12", "NASDAQ:NDX", "", "it's", "CAPITAL_GONE",
        "CAPITAL_DE40.R1")


def an_ask(draw, bars) -> dict:
    ask = {"ask": 0, "ticker": draw.choice(ASKS), "timeframe": draw.choice(("1", "5", "45S", "1440", "D", "5S", ""))}
    for name in ("from", "to"):
        if draw.random() < 0.6:
            ask[name] = draw.choice((None, draw.choice(bars)[0], draw.choice(bars)[0] + 0.5))
    return ask


def a_reply(draw, bars, span, detail) -> dict:
    """What a script says of its bars: alerts at some of them, most in the day asked, now and then at a bar that is not there."""
    inside = [bar for bar in bars if span[0] * 1000 < bar[6] <= span[1] * 1000] or bars
    chosen = sorted(draw.sample(inside, min(len(inside), draw.randint(0, 4))) + draw.sample(bars, min(len(bars), draw.randint(0, 1))))
    alerts = []
    for bar in chosen:
        for _ in range(draw.choice((1, 1, 1, 2, 3))):
            alert = {**an_alert(draw), "time": bar[0]}
            alert.setdefault("type", "alertcondition")
            alerts.append(alert)
    if draw.random() < 0.3:
        alerts.insert(draw.randint(0, len(alerts)), {**an_alert(draw), "type": "alert", "time": bars[-1][0] + 1})
    if draw.random() < 0.2:
        draw.shuffle(alerts)
    reply = {"ok": True, "op": "load", "bars": len(bars), "milliseconds": draw.randrange(4000), "warnings": draw.sample(("one", "two", "é"), draw.randint(0, 2)), "alerts": alerts,
             "plots": {title: {str(bar[0]): draw.choice((0.75, 1, None, 2.5)) for bar in chosen} for title in draw.sample(("Conf", "RSI"), draw.randint(0, 2))}}
    if detail and draw.random() < 0.9:
        times = [bar[0] for bar in bars[-3:]]
        reply.update(series={"times": times, "plots": {"Close": [bar[4] for bar in bars[-3:]], "RSI": [None, 1, 1e-7]}},
                     runtimeWarnings=draw.choice(([], [{"message": "Index out of bounds", "bar": 3, "count": 2}], None)))
    if draw.random() < 0.1:
        del reply[draw.choice(("warnings", "plots"))]
    return reply


def lines(steps) -> list:
    return [["say", '{"id": @id, ' + json.dumps(steps)[1:]]]


def the_part(draw, session, runs) -> list:
    """The part of the runner that these runs will speak to, written on the bars each will give it."""
    part, answered = [HELLO], set()
    for run in runs:
        if "spoil" in run:
            answered.clear()
            continue
        session.history_days = run["history_days"]
        try:
            bars, _ = asyncio.run(session.day_bars(*run["span"]))
        except ValueError:
            continue
        load = json.dumps(session.load_request(bars), default=str)
        if not bars or (session.cache and not run["detail"] and load in answered):
            continue
        reads_more = draw.random() < 0.25
        for _ in range(draw.randint(1, 2) if reads_more else 0):
            part.append([["say", json.dumps(an_ask(draw, bars))]])
        end = draw.random()
        if end < 0.06:
            part.append([["say", '{"id": @id, "error": {"message": "Undeclared", "line": 3}}']])
            continue
        if end < 0.1:
            part.append([["complain", "FATAL ERROR: heap\n"], ["exit", 134]])
            break
        part.append(lines(a_reply(draw, bars, run["span"], run["detail"])))
        if not run["detail"] and not reads_more:
            answered.add(load)
    return part


def said_of(window) -> str:
    """A window as a text: what it gives whoever asked."""
    return json.dumps([
        window.begin, window.end, window.history_from, window.bars, digest(json.dumps(window.strategy_bars)), window.milliseconds, window.warnings,
        [[digest(json.dumps(replayed.alert))[:12], replayed.bar[0], replayed.candidate and dataclasses.astuple(replayed.candidate)] for replayed in window.alerts],
        window.series, window.runtime_warnings,
    ])


def session_asked(draw, program, prices, runs, *, lean, messages, kept) -> dict:
    from src.ta_engine import replay
    from src.ta_engine.rules import EngineRule
    from src.ta_engine.runner import RunnerDown, RunnerFailed

    rule, source, sources = program
    asked = json.dumps(rule)
    engine_rule = EngineRule(rule, source, tuple({**library, "source": text} for library, text in zip(rule["libraries"], sources)))
    told, outcomes = [], []
    with tempfile.TemporaryDirectory() as folder:
        stand_in, part, cache = Path(folder, "stand_in.py"), Path(folder, "part"), Path(folder, "kept")
        stand_in.write_text(STAND_IN)
        session = replay.ReplaySession(rule, engine_rule, Walked(prices), command=[sys.executable, "-I", "-S", str(stand_in), str(part)], lean=lean, messages=messages,
                                       cache=str(cache) if kept else None, on_window=lambda begin, bars, peak: told.append([begin, bars]))
        session._runner_digest = "the runner"  # its command is not the one of the Go tests
        played = the_part(draw, session, runs)
        part.write_text(json.dumps(played))
        rule["alerts"][:] = json.loads(asked)["alerts"]

        async def held():
            await session.start()
            for run in runs:
                if "spoil" in run:
                    for path in cache.rglob("*.json"):
                        path.write_text(run["spoil"])
                    continue
                session.history_days = run["history_days"]
                try:
                    window = await session.window(*run["span"], period=run["within"], detail=run["detail"])
                    outcomes.append(["day", said_of(window)])
                except (RunnerFailed, RunnerDown, ValueError) as e:
                    outcomes.append([type(e).__name__, str(e)])
            await session.stop()

        asyncio.run(held())
        files = {str(path.relative_to(cache)): short(path.read_text()) for path in sorted(cache.rglob("*")) if path.is_file()} if kept else {}
        heard = [short(line) for line in Path(folder, "part.heard").read_text().splitlines()]
    return {
        "rule": asked, "source": source, "sources": sources, "prices": prices, "runs": runs, "lean": lean, "messages": messages, "kept": kept, "part": played,
        "heard": heard, "told": json.dumps(told), "outcomes": outcomes, "counts": [session.run_windows, session.cached_windows], "files": files,
    }


@answers(REPLAY, "sessions", count=45)
def sessions(draw, count):
    for _ in range(count):
        first = MONDAY + 21 * HOUR + 900
        prices = {asset: {"walk": [draw.randrange(10 ** 6), first + draw.choice((-DAY, -20 * HOUR, -3 * HOUR, 0)), draw.randrange(100, 400), scale, 20, draw.choice((2, 20, 30))],
                          "decimals": decimals}
                  for asset, scale, decimals in (("capital/US100", 10, 1), ("capital/DE40", 10, None), ("saxo/12", 100, None), ("dukascopy/us100", 1000, None))}
        program = a_program(draw, ("capital/US100", "capital/US100", "capital/DE40", "saxo/12", "dukascopy/us100", "capital/GONE") if draw.random() < 0.3 else ("capital/US100",))
        runs = []
        for _ in range(draw.randint(1, 4)):
            begin = first + draw.choice((0, 0, 0, 0, 0, 0, DAY, DAY, 3 * DAY))
            end = begin + draw.choice((DAY, DAY, DAY, 2 * HOUR, HOUR + 60))
            within = draw.choice((None, [begin + HOUR, end - HOUR], [MONDAY, MONDAY + DAY], [MONDAY + DAY, MONDAY + 2 * DAY]))
            runs.append({"span": [begin, end], "within": within, "detail": draw.random() < 0.2, "history_days": draw.choice((0, 1, 1, 1, 2))})
        kept = draw.random() < 0.6
        if kept:
            again = [dict(run) for run in runs[:2]]
            runs += ([{"spoil": draw.choice(("", "{", "é"))}] if draw.random() < 0.3 else []) + again
        yield session_asked(draw, program, prices, runs, lean=draw.random() < 0.5, messages=draw.random() < 0.3, kept=kept)
