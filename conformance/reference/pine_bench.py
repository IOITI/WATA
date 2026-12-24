"""
What the runs of a rule cost in the Pine runner (src/ta_engine/bench.py): how a profile of V8 is read, two scripts' signals
set side by side, and the command, on the stand-in of pine_runs.py. What a run took, and what the runner held, is put aside.
"""

import contextlib
import io
import json
import os
import re
import sys
import tempfile
from datetime import date
from pathlib import Path
from unittest import mock

from conformance.reference import answers
from conformance.reference.pine_replay import (
    DAY, HOUR, MONDAY, REPLAY, a_folder, a_reply, an_asking, day_files, digest, lines, often, walk,
)
from conformance.reference.pine_runs import HELLO, STAND_IN

RUNNER = "file:///app/src/ta_engine/runner/runner.mjs"
FRAMES = (("", ""), ("", RUNNER), ("a", RUNNER), ("plotValuesAt", RUNNER), ("é", RUNNER), ("_r", ""), ("_r", "file:///app/else.mjs"), ("emit", "node:events"),
          ("(root)", ""), ("(program)", ""), ("(idle)", ""), ("(garbage collector)", ""), ("(garbage collector)", RUNNER))


@answers(REPLAY, "profiles", count=25)
def profiles(draw, count):
    from src.ta_engine.bench import profile_said

    for place in range(count):
        frames = [{"functionName": name, "scriptId": "1", "url": url, "lineNumber": draw.randrange(-1, 6), "columnNumber": draw.randrange(-1, 160)}
                  for name, url in (draw.choice(FRAMES) for _ in range(draw.choice((0, 2, 8, 30))))]
        nodes = [{"id": number + 1, "callFrame": frame, "hitCount": 1} for number, frame in enumerate(frames)]
        if nodes and draw.random() < 0.2:
            del draw.choice(nodes)["callFrame"]
        samples = [draw.randrange(1, len(nodes) + 3) if draw.random() < 0.1 or not nodes else draw.choice(nodes)["id"] for _ in range(draw.choice((0, 5, 60)))]
        deltas = [draw.choice((0, 1, -40, 125, 500, 999, 1000, draw.randrange(30_000))) for _ in range(max(0, len(samples) + draw.choice((-2, 0, 0, 0, 3))))]
        profile = {"nodes": nodes, "startTime": 1, "endTime": 2, "samples": samples, "timeDeltas": deltas}
        if place == 1:
            profile = {}
        bundle = "\n".join("".join(draw.choice("abc(){}é\U0001f600 ") for _ in range(draw.choice((0, 30, 200)))) for _ in range(draw.choice((0, 4))))
        try:
            yield {"profile": json.dumps(profile), "program": bundle, "want": json.dumps(profile_said(profile, bundle))}
        except ZeroDivisionError:  # what was sampled took no time at all, but for some waiting
            continue


@answers(REPLAY, "comparisons", count=30)
def comparisons(draw, count):
    from src.ta_engine.bench import signals_compared

    for _ in range(count):
        titled = draw.random() < 0.8
        every = [(f"2026-10-13T0{draw.randrange(3)}:{draw.randrange(2)}0:00Z", draw.choice(("Up", "Down", "é")) if titled else None,
                  draw.choice(("long", "short", "close-position")), draw.choice((None, 0.5, 1.0)) if titled else None) for _ in range(draw.choice((0, 3, 40)))]
        first, second = ([one for one in every if draw.random() < share] for share in draw.choice(((1, 1), (0.9, 0.5), (0.5, 0.5), (1, 0))))
        try:
            yield {"first": json.dumps(first), "second": json.dumps(second), "want": json.dumps(signals_compared(first, second))}
        except TypeError:  # two signals that differ by a confidence only one of them has are in no order
            continue


@answers(REPLAY, "spreads", count=40)
def spreads(draw, count):
    from src.ta_engine.bench import _spread

    for _ in range(count):
        whole, many = draw.random() < 0.5, draw.choice((1, 2, 3, 19, 20, 21, 40))
        values = [draw.randrange(50) if whole else round(draw.random() / 3, 4) for _ in range(many)]
        yield {"milliseconds" if whole else "seconds": values, "want": json.dumps(_spread(values))}


def timeless(text: str) -> str:
    """What a command says but for what its runs took and held."""
    text = re.sub(r'"seconds": \{[^}]*\}', '"seconds": {}', text)
    return re.sub(r'"(seconds|memory_mb|memory_at_start_mb|held_mb)": (null|[-0-9.e]+)', r'"\1": 0', text)


def a_measure(draw) -> dict:
    """The command's arguments, by their names."""
    asked = an_asking(draw)
    day = asked.pop("from")
    del asked["to"]
    return {**asked, "day": day, "memory-mb": draw.choice((None, 256)), "repeat": draw.choice((None, 1, 1, 2, 0)), "appends": often(draw, (1, 2, 3, 4, 7), (None, 0, -2)),
            "full": draw.random() < 0.3, "profile": draw.random() < 0.3, "against": often(draw, (None, None, "a" * 12, "c" * 12), ("9" * 12, "b" * 12), 0.1)}


def the_part(draw, args) -> list:
    """The part of the runners that this command speaks to: each begins it anew, for its whole runs or for the one it holds."""
    import asyncio

    from src.ta_engine import replay

    scripts = replay.ScriptStore(args.root)
    rule = replay.RuleStore(scripts).rule(args.rule) if args.rule else replay._script_rule(args, scripts)
    restart = replay.restart_minute_of("21:15" if args.restart_time is None else args.restart_time)
    noon = MONDAY + (args.day - date(2026, 10, 12)).days * DAY + 12 * HOUR
    span = replay.engine_windows(noon, noon + 1, restart)[0]
    session = replay.ReplaySession(rule, replay.engine_rule_of(rule, scripts), replay.AssetRows(args.prices), command=["node"],
                                   history_days=rule.get("history_days", 1) if args.history_days is None else args.history_days)
    bars, _ = asyncio.run(session.day_bars(*span))
    if args.appends <= 0 and len(bars) > 40:
        args.appends = 1
    if len(bars) <= max(args.appends, 0):
        raise ValueError("Too few bars")
    requests = 2 + (args.appends if args.appends > 0 else len(bars))
    part = [HELLO]
    for place in range(max(requests, args.repeat, 1)):
        if draw.random() < 0.02:
            part.append([["say", '{"id": @id, "error": {"message": "Undeclared", "line": 3}}']])
            continue
        reply = a_reply(draw, bars, span, False)
        reply.update(continued=draw.random() < 0.8, whole=draw.choice((None, None, "its plots")), compared=draw.randrange(9), same=draw.choice((True, True, False, None)))
        if place > 1:
            reply["alerts"], reply["plots"] = reply["alerts"][:1], {}
        part.append(lines(reply))
    return part


@answers(REPLAY, "benches", count=2)
def benches(draw, count):
    from src.admin.ta_rules import InvalidRule
    from src.admin.ta_scripts import ScriptNotFound
    from src.ta_engine import bench, replay

    files = a_folder()
    for _ in range(count):
        made = [draw.randrange(10 ** 6), MONDAY + 21 * HOUR, draw.randrange(200, 400), 1000, 4000, draw.choice((20, 30))]
        done = []
        with (tempfile.TemporaryDirectory() as folder, mock.patch.dict(os.environ), mock.patch.object(replay, "RUNNER_PATH", f"{folder}/part"),
              mock.patch.object(bench, "RUNNER_PATH", f"{folder}/part")):
            os.environ.pop("WATA_CONFIG_PATH", None)
            for name, text in files.items():
                path = Path(folder, "ta", name)
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_text(text)
            day_files(Path(folder, "prices"), walk(*made))
            Path(folder, "stand_in.py").write_text(STAND_IN)
            node = Path(folder, "node")
            node.write_text(f"#!/bin/sh\nfor program; do :; done\nexec '{sys.executable}' -I -S '{folder}/stand_in.py' \"$program\"\n")
            node.chmod(0o755)
            switches = ("messages", "full", "profile")

            def argv(asked):
                given = [f"--root={folder}/ta", f"--prices={folder}/prices", f"--node={node if asked['node'] == 'node' else asked['node']}"]
                for name, value in asked.items():
                    if name != "node" and name not in switches and value is not None:
                        given += [f"--{name}={one}" for one in (value if isinstance(value, list) else [value])]
                return given + [f"--{name}" for name in switches if asked[name]]

            def to_play():
                """What is asked, and the part of its runners. What is refused before they are spoken to is asked now and then."""
                while True:
                    asked = a_measure(draw)
                    try:
                        args = bench._parse(argv(asked))
                        part = the_part(draw, args)
                        return {**asked, "appends": args.appends}, part
                    except (InvalidRule, ScriptNotFound, ValueError):
                        if draw.random() < 0.05:
                            return asked, [HELLO]

            for _ in range(7):
                asked, part = to_play()
                Path(folder, "part").write_text(json.dumps(part))
                Path(folder, "part.heard").unlink(missing_ok=True)
                out, wrong = io.StringIO(), io.StringIO()
                with contextlib.redirect_stdout(out), contextlib.redirect_stderr(wrong):
                    code = bench.main(argv(asked))
                heard = Path(folder, "part.heard")
                told = [json.dumps(json.loads(line), sort_keys=True) for line in heard.read_text().splitlines()] if heard.exists() else []
                done.append({**{name: value for name, value in asked.items() if value is not None}, "part": part, "heard": digest("\n".join(told)) if told else "",
                             "out": timeless(out.getvalue()), "wrong": wrong.getvalue().replace(folder, "<folder>"), "code": code})
        yield {"files": files, "walk": made, "asked": done}
