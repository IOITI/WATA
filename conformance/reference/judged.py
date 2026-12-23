"""
How a run is judged: the bar, a sweep's plateau, what the experiment journal adds to a run, the journal itself, a run's
trade autopsy, the day's caps and their tail, the challenger board and the track record. Each question is what WATA's
own Python is given, as JSON text (whole and not whole numbers stay two things), with what it answers, as JSON text.
"""

import asyncio
import copy
import json
import os
import shutil
import tempfile
from datetime import date, datetime, timedelta, timezone
from unittest import mock

from conformance.reference import answers
from src.admin import autopsy as admin_autopsy
from src.admin import challengers, day_tail, run_research, run_verdict, sweep_plateau, track_record, trade_autopsy
from src.admin.errors import NotPossible
from src.backtest.settings import BacktestSettings
from src.research import experiments

BAR = "internal/admin/verdict"
WHY = "internal/admin/autopsy"
HELD = "internal/admin/record"
JOURNAL = "internal/research/experiments"


def text(value) -> str:
    return json.dumps(value)


def case(fn: str, given, answer) -> dict:
    """A question: ``answer(copy of given)``, or the words it raises."""
    asked = {"fn": fn, "in": text(given)}
    try:
        asked["want"] = text(answer(json.loads(asked["in"])))
    except (ValueError, NotPossible) as e:
        asked["error"] = str(e)
    return asked


def pick(draw, *values):
    return copy.deepcopy(draw.choice(values))


def num(draw, *edges, low=-20.0, high=20.0, digits=2):
    if edges and draw.random() < 0.6:
        return draw.choice(edges)
    return round(draw.uniform(low, high), digits)


def day_name(n: int) -> str:
    return (date(2026, 10, 1) + timedelta(days=n)).isoformat()


# ── the bar ──

def an_axis(draw, values=None):
    values = values or pick(draw, [0, 2, 5, 15], [20, 22], [5, -5, 0], [1.5, 0.5, 2.5], ["a", "b"], [True, False], [], [7],
                            [2, 2, 1], [1, "b"])
    return {"kind": "setting", "name": pick(draw, "a", "b"), "values": values}


def a_part(draw):
    return pick(draw, None, {}, {"total_percent": None},
                {"total_percent": num(draw, 0.0, -0.0, 4.0, 2.0, 1.99, -3.0, low=-50, high=120), "days": 25})


def a_grid(draw, curves=False, axes=None):
    if axes is None:
        axes = [an_axis(draw) for _ in range(draw.choice([0, 1, 2, 2, 2, 3]))]
    size = 1
    for axis in axes:
        size *= len(axis["values"])
    size = size if axes else draw.choice([0, 1, 3])
    cells = []
    for n in range(size):
        cell = {"values": [n, pick(draw, "x", 1.5)], "tuning": a_part(draw), "held_out": a_part(draw), "whole": a_part(draw)}
        if draw.random() < 0.05:
            cell = None
        elif curves:
            cell["curve"] = [[day_name(d), pick(draw, 0.0, 1.0, -1.0, round(draw.uniform(-8, 8), 2), True, None, "x"), 1]
                             for d in range(draw.choice([0, 3, 8, 8, 14])) if draw.random() < 0.9]
            if draw.random() < 0.05:
                cell["curve"] = [["2026-10-01"], "no"]
        cells.append(cell)
    return {"held_out": None, "held_out_from": pick(draw, None, "", day_name(3)), "axes": axes, "cells": cells}


def stress_grid(draw):
    if draw.random() < 0.3:
        return pick(draw, None, a_grid(draw), {"axes": []}, {})
    axes = [an_axis(draw, [0, 2, 5]), an_axis(draw, [0, 0.01])]
    grid = a_grid(draw, axes=axes)
    if draw.random() < 0.2:
        grid["cells"] = grid["cells"][:pick(draw, 0, 1, 3)]
    return grid


def an_edge(draw):
    rows = [{"minutes": pick(draw, 1, 5, 15, 60), "signals": pick(draw, None, 0, 9, 10, 145),
             "t": pick(draw, None, 0, 2.59, 2.6, 2.65, -1.25, 3.0), "beaten": pick(draw, None, 0, 94.9, 95, 97.5, 100)}
            for _ in range(draw.choice([0, 1, 3, 5]))]
    return pick(draw, {"horizons": rows}, {"horizons": rows, "unpriced": 0}, {"horizons": rows}, {}, {"horizons": None})


def a_headline(draw, sweep):
    headline = {
        "total_percent": pick(draw, None, 12.0, -1.5, 0), "trades": pick(draw, None, 0, 1, 29, 30, 40, 145),
        "win_rate": pick(draw, None, 55.5), "worst_drawdown": pick(draw, None, -8.25),
        "days": pick(draw, None, 1, 19, 20, 25, 25.0), "days_tested": pick(draw, None, 0, 1, 19, 20, 60),
        "beaten": pick(draw, None, 0, 94, 94.999, 95, 95.0, 99.5, 100), "repetitions": pick(draw, None, 0, 100),
        "sample": pick(draw, None, "few"),
        "edge": pick(draw, None, an_edge(draw), an_edge(draw), an_edge(draw)),
        "pbo": pick(draw, None, {}, {"probability": pick(draw, None, 0.0, 0.5, 0.505, 0.51, 1, True, "x")}),
        "deflated_sharpe": pick(draw, None, {}, {"probability": pick(draw, None, 0.949, 0.95, 0.125, 0.975, 1),
                                                 "trials": pick(draw, None, 0, 1, 1.0, 12)}),
        "rests_on": pick(draw, None, {}, {"share_percent": pick(draw, None, 0.0, 10, 10.0, 10.01, 33.333333, 1e-7)}),
        "grid": a_grid(draw) if sweep else None,
    }
    for key in list(headline):
        if draw.random() < 0.05:
            del headline[key]
    return pick(draw, headline, headline, headline, headline, headline, headline, headline, headline, None, {})


def a_research(draw):
    family = pick(draw, None, {}, {"probability": pick(draw, None, 0.31, 0.949, 0.95, 0.995, 0.125),
                                   "trials": pick(draw, None, 0, 1, 61), "name": pick(draw, None, "", "kernel")})
    motivated = pick(draw, None, {}, {
        "in_run": pick(draw, None, 0, 1, 2), "days": pick(draw, None, [], [day_name(1)], [day_name(1), day_name(2)]),
        "without_percent": pick(draw, None, 4.03, 0.0, -0.0, -0.001, 0.001, -12.5)})
    return pick(draw, None, None, {}, {"family": family, "motivated": motivated}, {"family": family, "motivated": motivated})


def a_status(draw):
    return pick(draw, None, {"state": "done"}, {"state": "done"}, {"state": "done"}, {"state": "queued"},
                {"state": "running"}, {"state": "failed"}, {})


def a_run(draw):
    sweep = draw.random() < 0.35
    run = {"id": pick(draw, "r1", "r1", "r1", None), "kind": "sweep" if sweep else "run",
           "turbos": pick(draw, "recorded", "modelled", None), "stale": draw.random() < 0.2,
           "remade_by": pick(draw, None, None, "r9"), "status": a_status(draw),
           "headline": a_headline(draw, sweep), "research": a_research(draw)}
    for key in ("stress_of", "noise_of", "model_check_of", "forward_of", "calibrated_of"):
        run[key] = "r0" if draw.random() < 0.03 else None
    return run


def listed(draw):
    runs = []
    for _ in range(draw.choice([0, 1, 1, 2, 3])):
        if draw.random() < 0.65:
            runs.append({"id": "s", "stress_of": pick(draw, "r1", "r1", "r2"), "status": a_status(draw),
                         "headline": pick(draw, None, {"grid": stress_grid(draw)}, {"grid": stress_grid(draw)})})
        else:
            runs.append({"id": "m", "model_check_of": pick(draw, "r1", "r7"), "status": a_status(draw), "headline": {}})
    return runs


def bar_answer(given):
    judged = run_verdict.judged(given["run"], given["runs"])
    return judged


def each_way():
    """A run that passes every check, then one thing changed at a time: each sentence of the bar."""
    done = {"state": "done"}
    grid = {"axes": [{"values": [0, 2, 5]}, {"values": [0, 0.01]}],
            "cells": [{"values": [n], "tuning": {"total_percent": 9 - n}, "held_out": {"total_percent": 9 - n},
                       "whole": {"total_percent": 5}} for n in range(6)]}
    stress = {"id": "s", "stress_of": "r1", "status": done, "headline": {"grid": grid}}
    edge = {"horizons": [{"minutes": 5, "signals": 40, "t": 3.0, "beaten": 99}]}
    good = {"id": "r1", "kind": "run", "turbos": "recorded", "status": done,
            "headline": {"trades": 40, "days": 25, "beaten": 99, "repetitions": 100, "edge": edge,
                         "rests_on": {"share_percent": 1}},
            "research": {"family": {"probability": 0.99, "trials": 3}, "motivated": {"in_run": 0, "days": []}}}
    sweep = {"id": "r1", "kind": "sweep", "status": done,
             "headline": {"days_tested": 25, "grid": grid, "pbo": {"probability": 0.1},
                          "deflated_sharpe": {"probability": 0.99, "trials": 6}}}

    def changed(run, path, value):
        run = copy.deepcopy(run)
        at = run
        for key in path[:-1]:
            at = at[key]
        at[path[-1]] = value
        return run

    yield good, [stress]
    yield sweep, []
    yield good, []
    for state in ("queued", "running", "failed"):
        yield good, [{**stress, "status": {"state": state}}]
    for total in (-1, None):
        worse = changed(stress, ["headline", "grid", "cells", 3, "whole", "total_percent"], total)
        yield good, [worse]
    for path, value in ((["stale"], True), (["turbos"], "modelled"), (["headline", "rests_on", "share_percent"], 25),
                        (["headline", "beaten"], None), (["headline", "edge"], None),
                        (["headline", "edge", "horizons"], []), (["research", "family", "probability"], 0.5),
                        (["research", "family", "probability"], None), (["research", "motivated", "in_run"], 2),
                        (["research", "motivated"], {"in_run": 1, "days": ["2026-10-02"], "without_percent": 3.5}),
                        (["research", "motivated"], {"in_run": 1, "days": ["2026-10-02"], "without_percent": -3.5})):
        yield changed(good, path, value), [stress]
    check = {"id": "m", "model_check_of": "r7", "status": done, "headline": {}}
    yield changed(good, ["turbos"], "modelled"), [stress, check]
    yield changed({**good, "remade_by": "r9"}, ["stale"], True), [stress]
    for path, value in ((["headline", "grid"], None), (["headline", "pbo"], None),
                        (["headline", "deflated_sharpe"], None), (["headline", "pbo", "probability"], 0.9),
                        (["headline", "deflated_sharpe", "probability"], 0.5),
                        (["headline", "grid", "cells", 0, "held_out", "total_percent"], -50)):
        yield changed(sweep, path, value), []
    for tuning in (-1, 100):
        yield changed(sweep, ["headline", "grid", "cells", 0, "tuning", "total_percent"], tuning), []
    lone = copy.deepcopy(sweep)
    lone["headline"]["grid"] = {"axes": [{"values": [1]}], "cells": [grid["cells"][0]]}
    yield lone, []


@answers(BAR, "checks", count=50)
def checks(draw, count):
    for run, runs in each_way():
        yield case("judged", {"run": run, "runs": runs}, bar_answer)
    for _ in range(count):
        yield case("judged", {"run": a_run(draw), "runs": listed(draw)}, bar_answer)
    for _ in range(count // 4):
        yield case("edge", an_edge(draw), run_verdict.headline_edge)
        yield case("stress", stress_grid(draw), run_verdict.stress_holds)
        yield case("held", a_grid(draw), lambda g: [run_verdict.chosen_cell(g), run_verdict.sweep_held(g)])


def a_chosen(draw):
    """A run as an experiment's criteria read it, with the sweep it was made from."""
    def described(sweep):
        curve = [{"day": day_name(d), "percent": pick(draw, 1.0, -0.5, 2, round(draw.uniform(-9, 9), 2), None, "x")}
                 for d in range(draw.choice([0, 1, 4, 8]))]
        if draw.random() < 0.05:
            curve.append({"day": 3, "percent": 1})
        return {"kind": "sweep" if sweep else "run", "headline": a_headline(draw, sweep),
                "summary": pick(draw, None, {"curve": curve}, {
                    "curve": curve,
                    "figures": {"total_percent": pick(draw, None, 3.5), "trades": pick(draw, None, 12),
                                "win_rate": pick(draw, None, 50.0), "worst_drawdown": pick(draw, None, -3.0),
                                "profit_factor": pick(draw, None, 1.8, True), "risk": pick(draw, None, {"sharpe": 2.1})},
                    "walk_forward": pick(draw, None, {"total_percent": pick(draw, None, 7.5)})}),
                "research": a_research(draw)}

    run = described(draw.random() < 0.4)
    if draw.random() < 0.5:
        chosen = described(True)
        chosen["cell"] = pick(draw, None, 0, 1, 2)
        if draw.random() < 0.1:
            chosen["stress_of"] = "r0"
        if draw.random() < 0.1:
            chosen["noise_of"] = "r0"
        run["chosen_in"] = pick(draw, chosen, chosen, chosen, {}, None)
    return run


@answers(BAR, "criteria", count=28)
def criteria(draw, count):
    for _ in range(count):
        wanted = [{"figure": pick(draw, *run_verdict.CRITERIA_FIGURES, "nothing"),
                   "bound": pick(draw, "at_least", "at_most"), "value": pick(draw, 0, 1.8, 2.1, 12, 0.5, 30, -3.0)}
                  for _ in range(6)]
        run = a_chosen(draw)
        yield case("criteria", {"criteria": wanted, "run": run}, lambda g: run_verdict.criteria_met(g["criteria"], g["run"]))
        yield case("figures", run, lambda r: [run_verdict.figure_of(f, r) for f in run_verdict.CRITERIA_FIGURES])


@answers(BAR, "plateau", count=130)
def plateaus(draw, count):
    for index in range(count):
        axes = None
        if index % 2:
            axes = [an_axis(draw, draw.sample([1, 2, 3, 4, 5, 6], draw.randint(1, 4))) for _ in range(draw.randint(1, 2))]
        grid = a_grid(draw, curves=index % 3 == 0, axes=axes)
        walk = pick(draw, None, {}, {"train_days": 3, "test_days": 2, "total_percent": 4.5},
                    {"train_days": pick(draw, 0, 1, 5, 13, 40, 2.5), "test_days": pick(draw, 0, 1, 3, -1)})
        if draw.random() < 0.02:
            grid = pick(draw, None, [])
        yield case("plateau", {"sweep": grid, "walk": walk},
                   lambda g: sweep_plateau.plateau_of(g["sweep"], g["walk"]))


# ── what the journal adds to a run ──

def a_moment(draw):
    return f"2026-10-21T{draw.randint(8, 12):02d}:00:00Z"


def a_journal(draw):
    found = []
    for n in range(draw.randint(1, 3)):
        runs = [{"run": f"r{n}{k}", "kind": pick(draw, "run", "sweep"), "trials": pick(draw, 0, 1, 1, 12, 80),
                 "at": a_moment(draw)} for k in range(draw.choice([0, 1, 4, 14]))]
        found.append({"id": f"e{n}", "family": pick(draw, "kernel", "kernel", "other"), "runs": runs,
                      "motivated_by": pick(draw, [], [day_name(1)], [day_name(2), day_name(1), day_name(2), day_name(40)],
                                           [day_name(d) for d in range(8)]),
                      "elsewhere": [{"trials": draw.randint(1, 40), "at": a_moment(draw)}
                                    for _ in range(draw.choice([0, 1]))]})
    return found


def a_percent(draw, steady):
    if steady:
        return pick(draw, 1.5, -0.5, 2.0, 0.8, -1.0, 1.2, 0.4, 2.5, -0.3, 1.1)
    return pick(draw, 0.0, 1.0, -1.0, 2, round(draw.uniform(-9, 9), 2))


def a_curve(draw, days, steady=True):
    return [{"day": day_name(d), "percent": a_percent(draw, steady)} for d in range(days)]


@answers(BAR, "research", count=60)
def research(draw, count):
    for index in range(count):
        journal = a_journal(draw)
        curves = {}
        narrow = index % 4 == 0
        for experiment in journal:
            for run in experiment["runs"]:
                cells = draw.randint(1, 3) if run["kind"] == "sweep" else 1
                curves[run["run"]] = [
                    [round(0.3 + (0.001 if narrow else 3) * draw.random() * (d % 3 - 1), 4) for d in
                     range(pick(draw, 1, 3, 3, 5))] for _ in range(cells)]
        ran = [run["run"] for experiment in journal for run in experiment["runs"]]
        summary = pick(draw, {}, None, {"curve": a_curve(draw, pick(draw, 1, 3, 19, 20, 22, 30))},
                       {"curve": a_curve(draw, 22) + [{"day": "x"}, "y"]}, {"curve": a_curve(draw, 25, False)})
        asked = pick(draw, "2026-10-21T10:00:00+00:00", "2026-10-21T10:00:00Z", "2026-10-21T12:00:00+02:00")
        request = {"experiment": pick(draw, "e0", "e0", "e1", "nothere"), "kind": pick(draw, "run", "run", "run", "sweep"),
                   "asked_at": asked}
        run_id = pick(draw, *ran, "made-again") if ran else "made-again"
        given = {"run": run_id, "request": request, "summary": summary, "journal": journal, "curves": curves}
        yield case("research", given, lambda g: run_research.research_of(
            g["run"], g["request"], g["summary"], g["journal"], lambda run, kind: g["curves"].get(run, [])))


class _Journal:
    def __init__(self, found):
        self.found = found

    def experiments(self):
        return self.found


def worked_out(given):
    root = tempfile.mkdtemp()
    try:
        for name, content in given["files"].items():
            path = os.path.join(root, name)
            os.makedirs(os.path.dirname(path), exist_ok=True)
            with open(path, "w", encoding="utf-8") as out:
                out.write(content)
        journal = experiments.ExperimentJournal(os.path.join(root, "journal.jsonl"), os.path.join(root, "box.json"))
        before = run_research.kept(root, given["run"])
        found = run_research.work_out(root, given["run"], journal)
        try:
            with open(os.path.join(root, given["run"], "research.json"), encoding="utf-8") as kept:
                written = kept.read()
        except FileNotFoundError:
            written = None
        return [before, found, written, run_research.kept(root, given["run"])]
    finally:
        shutil.rmtree(root)


@answers(BAR, "worked", count=25)
def worked(draw, count):
    for _ in range(count):
        events = [
            {"event": "opened", "experiment": "e0", "title": "t", "hypothesis": "h", "family": "kernel",
             "motivated_by": pick(draw, [], [day_name(2)]), "at": "2026-10-21T08:00:00Z"},
            {"event": "run", "experiment": "e0", "run": "a", "kind": "sweep", "trials": draw.randint(2, 30),
             "at": "2026-10-21T09:00:00Z"},
            {"event": "run", "experiment": "e0", "run": "b", "kind": "run", "trials": 1, "at": "2026-10-21T10:00:00Z"},
        ]
        files = {"journal.jsonl": "".join(text(e) + "\n" for e in events)}
        request = {"experiment": "e0", "kind": "run", "asked_at": "2026-10-21T10:00:00Z"}
        files["b/request.json"] = pick(draw, *[text(request)] * 6, text({"kind": "run"}), "{", "null")
        files["b/summary.json"] = pick(draw, *[text({"curve": a_curve(draw, 22)})] * 5, "null", "[", text({}))
        if draw.random() < 0.85:
            files["a/sweep.json"] = pick(draw, text({"cells": [
                {"curve": [[day_name(d), a_percent(draw, True), 1] for d in range(12)] + [["x"], "y"]}
                for _ in range(pick(draw, 2, 11, 14))] + [None]}), text({}), "nope")
        files["b/research.json"] = pick(draw, None, None, text({"version": 1, "n": 1}), text({"version": 2}), "[1]")
        given = {"run": "b", "files": {name: content for name, content in files.items() if content is not None}}
        yield case("worked", given, worked_out)


# ── the journal itself ──

class _Clock:
    def __init__(self):
        self.seconds = 0.0

    def __call__(self):
        return self.seconds


def journal_scenario(given):
    root = tempfile.mkdtemp()
    try:
        clock = _Clock()
        paths = os.path.join(root, "in", "experiments.jsonl"), os.path.join(root, "box", "lockbox.json")
        journal = experiments.ExperimentJournal(*paths, clock=clock)
        for name, content in given.get("files", {}).items():
            path = os.path.join(root, name)
            os.makedirs(os.path.dirname(path), exist_ok=True)
            with open(path, "w", encoding="utf-8", newline="") as out:
                out.write(content)
        ids = []
        said = []

        def read(path):
            try:
                with open(path, encoding="utf-8", newline="") as found:
                    return found.read()
            except FileNotFoundError:
                return None

        def which(n):
            return ids[n % len(ids)] if isinstance(n, int) and ids else str(n)

        def boxed():
            box = journal.lockbox()
            if box is None:
                return None
            return {**box, "from": box["from"].isoformat(), "to": box["to"].isoformat() if box["to"] else None}

        def one(op, args):
            if op == "new":
                with mock.patch.object(experiments.secrets, "token_hex", lambda _: f"{len(ids):06x}"):
                    event = journal.new(args["title"], args["hypothesis"], args["family"], **args["rest"])
                ids.append(event["experiment"])
                return event
            if op == "run":
                return journal.record_run(which(args[0]), args[1], kind=args[2], trials=args[3], lockbox=args[4], note=args[5])
            if op == "trials":
                return journal.record_trials(which(args[0]), args[1], args[2])
            if op == "conclude":
                return journal.conclude(which(args[0]), args[1], args[2], candidate=args[3], checks=args[4])
            if op == "forward":
                return journal.record_forward(which(args[0]), args[1], args[2], **args[3])
            if op == "review":
                return journal.record_review(which(args[0]), conversation=args[1], tone=args[2], line=args[3])
            if op == "get":
                return journal.get(which(args[0]))
            if op == "experiments":
                return journal.experiments()
            if op == "families":
                return [list(journal.families().items()), journal.family_trials(args[0])]
            if op == "until":
                return experiments.trials_until(journal.experiments(), args[0], args[1])
            if op == "lock":
                first, last = date.fromisoformat(args[0]), date.fromisoformat(args[1]) if args[1] else None
                box = journal.set_lockbox(first, last, set_by=args[2], only_wider=args[3])
                return [{**box, "from": box["from"].isoformat(), "to": box["to"].isoformat() if box["to"] else None},
                        read(paths[1])]
            if op == "box":
                return [boxed(), journal.in_lockbox(date.fromisoformat(args[0]), date.fromisoformat(args[1]))]
            if op == "clear":
                return journal.clear_lockbox()
            raise AssertionError(op)

        for at, op, args in given["ops"]:
            clock.seconds = at
            try:
                said.append({"want": one(op, args)})
            except experiments.UnknownExperiment as e:
                said.append({"unknown": str(e)})
            except experiments.JournalError as e:
                said.append({"refused": str(e)})
        return [said, read(paths[0])]
    finally:
        shutil.rmtree(root)


START = datetime(2026, 10, 21, 9, tzinfo=timezone.utc).timestamp()


def a_text(draw, limit):
    return pick(draw, "A plain one", "  spaced  ", "é" * limit, "é" * (limit + 1), "", "   ", None, "two\nlines",
                "trailing\n", "a\u2028b", "idea", "idea", "idea", "idea", "idea", "idea", "idea", "idea")


def an_op(draw, at):
    kind = pick(draw, "new", "new", "new", "run", "run", "trials", "conclude", "conclude", "forward", "review", "get",
                "families", "until", "lock", "lock", "box", "box", "clear")
    who = pick(draw, 0, 1, 2, 3, 0, 1, "nothere", "o'no")
    if kind == "new":
        rest = {}
        if draw.random() < 0.3:
            rest["plan"] = pick(draw, "", "  ", " do it ", "p" * 2001)
        if draw.random() < 0.3:
            rest["made_by"] = pick(draw, "", "claude", None)
        if draw.random() < 0.3:
            rest["made_via"] = pick(draw, "", "mac", "agent:abc", "v" * 130)
        if draw.random() < 0.3:
            rest["motivated_by"] = pick(
                draw, [], [day_name(20), day_name(3), day_name(20)], [day_name(21)], [day_name(22)], ["2026-13-01"],
                ["nope"], [20261003], ["20261003"], [None], [1.5], "2026-10-03", None,
                [day_name(d) for d in range(20)], [day_name(-d) for d in range(21)])
        if draw.random() < 0.3:
            good = {"figure": "sharpe", "bound": "at_least", "value": pick(draw, 1, 1.5, -0.0)}
            rest["criteria"] = pick(
                draw, [], [good], [good] * 6, [good] * 7, "x", ["x"], [{**good, "other": 1}], [{"figure": "a"}],
                [{**good, "figure": pick(draw, "Sharpe", "", "a" * 40, "a" * 41, 3, "a\n", None)}],
                [{**good, "bound": pick(draw, "above", None)}],
                [{**good, "value": pick(draw, True, "1", None, float("nan"), float("inf"), float("-inf"))}], None)
        if draw.random() < 0.3:
            rest["task"] = pick(draw, "", "abc", "t" * 50)
        plain = draw.random() < 0.7
        args = {"title": "An idea" if plain else a_text(draw, 200), "hypothesis": "It holds" if plain else a_text(draw, 2000),
                "family": pick(draw, "kernel", "kernel", "Ker-nel", "vwap") if plain else a_text(draw, 80), "rest": rest}
    elif kind == "run":
        args = [who, "r%d" % draw.randint(0, 9), pick(draw, "run", "sweep"), pick(draw, 0, 1, 12), draw.random() < 0.3,
                pick(draw, "", "note")]
    elif kind == "trials":
        args = [who, pick(draw, 0, 1, 35, 100_000, 100_001, -1), pick(draw, "", "  ", " on the Mac ", "n" * 2001, None)]
    elif kind == "conclude":
        args = [who, pick(draw, "kept", "rejected", "inconclusive", "maybe"),
                pick(draw, "", " because ", "n" * 2001, None), pick(draw, None, "", "r1"),
                pick(draw, None, {}, {"bar": "pass"}, {"bar": "fail"})]
    elif kind == "forward":
        args = [who, "c1", pick(draw, "started", "ended", "ended", "lost"),
                pick(draw, {}, {"verdict": "watch", "trades": 3, "at": "z"}, {"why": "horizon", "percent": 1.5})]
    elif kind == "review":
        args = [who, "conv", pick(draw, None, "positive", "mixed", "bad"),
                pick(draw, None, "", "  ", " a \n line\there ", "w " * 150, "é" * 250)]
    elif kind == "get":
        args = [who]
    elif kind == "families":
        args = [pick(draw, "kernel", "vwap", "none")]
    elif kind == "until":
        args = [pick(draw, "kernel", "vwap"), pick(draw, "2026-10-21T09:00:00Z", "2026-10-21T10:00:00Z", "2027-01-01T00:00:00Z")]
    elif kind == "lock":
        first = draw.randint(0, 8)
        args = [day_name(first), pick(draw, None, day_name(first - 1), day_name(first), day_name(first + 4), day_name(20)),
                pick(draw, None, "claude"), draw.random() < 0.6]
    elif kind == "box":
        first = draw.randint(-2, 24)
        args = [day_name(first), day_name(first + draw.randint(0, 3))]
    else:
        args = []
    return [at, kind, args]


@answers(JOURNAL, "journal", count=12)
def journal_scenarios(draw, count):
    for index in range(count):
        ops, at = [], START + pick(draw, 0, 0.9999999, 53999.5)
        for _ in range(draw.randint(4, 22)):
            at += pick(draw, 0, 1, 61.5, 3600, 90000)
            ops.append(an_op(draw, at))
        ops.append([at, "experiments", []])
        yield case("journal", {"ops": ops}, journal_scenario)
    # Each refusal of an opening, and what follows a conclusion.
    good = {"figure": "sharpe", "bound": "at_least", "value": 1}
    ops = []
    for rest in ({"motivated_by": [day_name(30)]}, {"motivated_by": [day_name(d) for d in range(21)]},
                 {"criteria": "x"}, {"criteria": [good] * 7}, {"criteria": [{**good, "other": 1}]},
                 {"criteria": [{**good, "figure": "No"}]}, {"criteria": [{**good, "bound": "above"}]},
                 {"criteria": [{**good, "value": True}]}, {"criteria": [good]}):
        ops.append([START, "new", {"title": "t", "hypothesis": "h", "family": "f", "rest": rest}])
    ops += [[START, "conclude", [0, "kept", "", "r1", {"bar": "pass"}]], [START, "trials", [0, 3, "on the Mac"]],
            [START, "new", {"title": "u", "hypothesis": "h", "family": "f", "rest": {}}],
            [START, "trials", [1, 3, "on the Mac"]], [START, "forward", [0, "c", "started", {}]],
            [START, "experiments", []], [START, "lock", [day_name(3), day_name(9), None, True]],
            [START, "lock", [day_name(3), day_name(5), None, True]],
            [START, "lock", [day_name(2), None, "claude", True]], [START, "lock", [day_name(2), day_name(8), None, True]]]
    yield case("journal", {"ops": ops}, journal_scenario)
    # The journal's limits, and lines another hand wrote.
    opened = {"event": "opened", "experiment": "x1", "title": "t", "hypothesis": "h", "family": "f", "at": "2026-10-21T01:00:00Z"}
    new = [START, "new", {"title": "t", "hypothesis": "h", "family": "f", "rest": {}}]
    for how_many, day, verdict in ((99, "2026-10-01", None), (100, "2026-10-01", None), (49, "2026-10-21", "kept"),
                                   (50, "2026-10-21", "kept")):
        lines = []
        for n in range(how_many):
            lines.append({**opened, "experiment": f"x{n}", "at": f"{day}T01:00:00Z"})
            if verdict:
                lines.append({"event": "concluded", "experiment": f"x{n}", "verdict": verdict, "notes": "", "at": opened["at"]})
        yield case("journal", {"files": {"in/experiments.jsonl": "".join(text(l) + "\n" for l in lines)}, "ops": [new]},
                   lambda g: [journal_scenario(g)[0]])
    other = [opened, {**opened, "title": "again"}, {"event": "newer", "experiment": "x1"}, {"event": "run", "experiment": "zz"},
             {"event": "forward", "experiment": "x1", "check": "c", "state": "ended", "at": "2026-10-22T00:00:00Z"}]
    body = "\n  \n" + "\r\n".join(text(l) for l in other) + "\n" + text(opened)[:20]
    yield case("journal", {"files": {"in/experiments.jsonl": body}, "ops": [[START, "experiments", []]]},
               lambda g: [journal_scenario(g)[0]])
    for box in ('{"from": "2026-10-03"}', '{"from": "2026-10-03", "to": "x"}', '{"from": 3}', '[]', '{}', 'no',
                '{"from": "2026-10-03", "to": "2026-10-04", "set_at": 1, "set_by": ["a"]}'):
        ops = [[START, "box", [day_name(2), day_name(3)]], [START, "clear", []], [START, "clear", []],
               [START, "box", [day_name(2), day_name(3)]]]
        yield case("journal", {"files": {"box/lockbox.json": box}, "ops": ops}, journal_scenario)


@answers(JOURNAL, "families", count=200)
def families(draw, count):
    words = ["kernel", "Kernel", "ker nel", "kernels", "kernel-vwap", "vwap", "--", "", "Ünï", "range bars", "rangebar",
             "a" * 230, "a" * 229 + "b", "macd", "macro", None]
    for _ in range(count):
        given = {"family": pick(draw, *words[:-1]), "families": [draw.choice(words) for _ in range(draw.randint(0, 5))]}
        yield case("close", given, lambda g: experiments.close_family(g["family"], g["families"]))


# ── why a run wins or loses ──

def stamp(day: int, seconds: float) -> str:
    return (datetime(2026, 10, 1, 13, 30, tzinfo=timezone.utc) + timedelta(days=day, seconds=seconds)).isoformat()


def a_trade(draw, day, n, plain=False):
    decided = 600 * n + draw.randint(0, 500) + 900
    direction = pick(draw, "long", "short", "long", "short", "SHORT", None)
    ask = pick(draw, round(draw.uniform(1, 6), 2), 2.5, 2.5, 0.0, None)
    result = round(draw.uniform(-6, 6), 2)
    trade = {
        "day": day_name(day), "signal_id": day * 100 + n, "direction": direction,
        "minutes_after_open": pick(draw, -30, -0.0, 0, 29.9, 30, decided / 60, decided / 60, None),
        "day_percent_before": pick(draw, 0.0, round(draw.uniform(-5, 5), 2), None),
        "performance_percent": result,
        "max_performance_percent": pick(draw, None, 0.0, 1.0, 2.0, 3.0, round(draw.uniform(0, 9), 2)),
        "min_performance_percent": pick(draw, None, 0.0, -3.0, -5.0, round(draw.uniform(-9, 0), 2)),
        "entry": {"decided_at": stamp(day, decided), "ask": ask, "bid": pick(draw, None, 0.0, 2.45, 2.48, ask)},
        "exit": {"filled_at": pick(draw, stamp(day, decided + 100), stamp(day, decided + 2000), None),
                 "kind": pick(draw, "stop", "day_target", "signal")},
        "turbo": pick(draw, None, {}, {"barrier": pick(draw, 0, 19000, 20500.5, None)}),
    }
    if not plain:
        if draw.random() < 0.03:
            trade["entry"] = pick(draw, None, {"decided_at": "nope"}, {"decided_at": "2026-10-02T14:00:00"})
        if draw.random() < 0.02:
            trade["exit"] = {"filled_at": "1970-01-01T00:00:00Z"}
        if draw.random() < 0.02:
            trade["performance_percent"] = None
        if draw.random() < 0.02:
            trade["day"] = day_name(90)
    return trade


def minute_bars(draw, day, how_many, gaps=False):
    start = int(datetime(2026, 10, 1, 13, 30, tzinfo=timezone.utc).timestamp()) + day * 86400
    price, found = 20000.0, []
    flat = draw.random() < 0.15
    for n in range(how_many):
        previous = price
        price = price if flat else round(price + draw.randint(-80, 80) / 10, 1)
        high, low = max(previous, price), min(previous, price)
        close = None if gaps and draw.random() < 0.05 else price
        if gaps and draw.random() < 0.02:
            close = 0.0
        found.append([start + 60 * n, previous, high, low, close])
    return found


@answers(WHY, "features", count=30)
def one_trade(draw, count):
    # On the edges: a minute that ends as the signal is raised, ten and eleven closes, a trade sold as the next is bought.
    start = datetime.fromisoformat(stamp(0, 0)).timestamp()
    for how_many, seconds in ((10, 600), (11, 660), (12, 660), (6, 360), (16, 959)):
        first, then = a_trade(draw, 0, 0, plain=True), a_trade(draw, 0, 1, plain=True)
        first["exit"] = {"filled_at": then["entry"]["decided_at"]}
        given = {"trade": then, "raised": start + seconds, "bars": minute_bars(draw, 0, how_many), "day": [first, then],
                 "regime": None}
        yield case("features", given, lambda g: dict(sorted(trade_autopsy.trade_features(
            g["trade"], g["raised"], g["bars"], g["day"], g["regime"]).items())))
    for _ in range(count):
        day = draw.randint(0, 20)
        trades = [a_trade(draw, day, n) for n in range(draw.randint(1, 5))]
        for trade in trades:
            trade["day"] = pick(draw, day_name(day), day_name(day), None, "")
        bars = minute_bars(draw, day, pick(draw, 0, 1, 5, 6, 10, 11, 15, 16, 31, 40, 61, 62), gaps=True)
        start = datetime.fromisoformat(stamp(day, 0)).timestamp()
        raised = pick(draw, None, start, start + 59.5, start + draw.randint(0, 4000), start + 3900)
        regime = {"gap_percent": pick(draw, None, 0.0, 0.4567, -1.2345, True),
                  "us_open_move_percent": pick(draw, None, 0.0, 0.3335, -0.75),
                  "news": pick(draw, None, "", "none", "no", [], ["CPI (14:30)"], "FOMC", 0, False)}
        given = {"trade": trades[-1], "raised": raised, "bars": bars, "day": trades,
                 "regime": pick(draw, None, {}, regime, regime, regime)}
        # A trade's features are looked up by name: their order says nothing.
        yield case("features", given, lambda g: dict(sorted(trade_autopsy.trade_features(
            g["trade"], g["raised"], g["bars"], g["day"], g["regime"]).items())))


def a_run_of_days(draw, days, per_day, leaning):
    run_days, trades, signals, bars = [], [], [], {}
    for day in range(days):
        status = "tested" if draw.random() < 0.92 else pick(draw, "skipped", None)
        run_days.append({"day": day_name(day), "status": status, "day_percent": pick(draw, None, 0.0, -1.5, 3.0),
                         "regime": pick(draw, None, {"gap_percent": round(draw.uniform(-1, 1), 3),
                                                     "us_open_move_percent": round(draw.uniform(-1, 1), 3),
                                                     "news": pick(draw, None, None, ["CPI"])})})
        for n in range(draw.choice(per_day)):
            trade = a_trade(draw, day, n)
            if leaning and trade["performance_percent"] is not None:
                size = abs(trade["performance_percent"])
                good = str(trade["direction"]).lower() == "long"
                if draw.random() < 0.08:
                    good = not good
                trade["performance_percent"] = size + 0.5 if good else -size - 0.5
            trades.append(trade)
            if draw.random() < 0.8:
                signals.append({"id": pick(draw, trade["signal_id"], float(trade["signal_id"])),
                                "arrived_at": pick(draw, trade["entry"] and trade["entry"].get("decided_at"), None)})
        bars[day_name(day)] = minute_bars(draw, day, pick(draw, 0, 24, 40))
    draw.shuffle(run_days)
    return {"trades": trades, "signals": signals, "days": run_days, "bars": bars,
            "delay": pick(draw, 0.0, 2.5, 90), "seed": draw.randint(0, 2 ** 32 - 1)}


def whole_autopsy(g):
    return trade_autopsy.autopsy(g["trades"], g["signals"], g["days"], lambda day: g["bars"].get(day, []),
                                 signal_delay=g["delay"], seed=g["seed"])


@answers(WHY, "autopsy", count=3)
def autopsies(draw, count):
    # Just enough to choose a cut: thirty trades over ten days.
    made = a_run_of_days(draw, 10, [3], leaning=True)
    for n, day in enumerate(made["days"]):
        day.update(day=day_name(n), status="tested")
    for trade in made["trades"]:
        trade["performance_percent"] = trade["performance_percent"] or 1.0
    made["trades"] = [dict(trade, day=day_name(n // 3)) for n, trade in enumerate(made["trades"])]
    yield case("autopsy", made, whole_autopsy)
    for index in range(count):
        days, per_day = pick(draw, (9, [3, 4, 5]), (10, [3, 4]), (12, [1]), (16, [2, 3, 4]), (18, [1, 2, 3]), (14, [3]))
        if index == 0:
            days, per_day = 16, [3, 4]
        made = a_run_of_days(draw, days, per_day, leaning=index % 3 != 2)
        if index == 1:
            # On the later days every trade is long: no cut of the direction can be tested there.
            for trade in made["trades"]:
                if trade["day"] >= day_name(days // 2):
                    trade["direction"] = "long"
        yield case("autopsy", made, whole_autopsy)


class _Runs:
    """What the admin's glue reads of the backtests, from a question."""

    def __init__(self, given):
        self.given, self.saved = given, None

    def kept(self, run_id, name):
        return self.given["kept"]

    def request_of(self, run_id):
        return self.given["request"]

    def state(self, run_id):
        return {"state": self.given["state"]}

    def settings_of(self, run_id):
        return self.given["settings"]

    def trades(self, run_id):
        return self.given["trades"]

    def days(self, run_id):
        return self.given["days"]

    def signals(self, run_id):
        if self.given["signals"] is None:
            raise NotPossible("No signals")
        return self.given["signals"]

    def keep(self, run_id, name, found):
        self.saved = [name, found]


class _Box:
    def __init__(self, held):
        self.held = held

    def in_lockbox(self, first, last):
        return self.held


def glued(given):
    runs = _Runs(given)

    async def bars(queries, history, zone, provider, key, first, last, interval, today):
        found = given["bars"].get(first.isoformat())
        if found is None:
            raise ValueError("unreadable")
        return {"bars": found}

    with mock.patch.object(admin_autopsy.asset_bars, "bars", bars):
        answer = asyncio.run(admin_autopsy.run_autopsy(
            runs, None, None, _Box(given["locked"]) if given["locked"] is not None else None, given["id"], "UTC", None))
    return [answer, runs.saved, admin_autopsy.seed_of(given["id"])]


@answers(WHY, "run", count=9)
def glue(draw, count):
    for index in range(count):
        made = a_run_of_days(draw, 10, [3, 4] if index % 3 == 0 else [0, 1], leaning=True)
        given = {
            "id": "2026%04d-abc" % index, "kept": pick(draw, None, None, None, {"version": 1, "a": 2}, {"version": 0}, {}),
            "request": {"kind": pick(draw, "run", "run", "run", "run", "sweep"), "from": day_name(0), "to": day_name(9),
                        "chart": pick(draw, None, {}, {"asset": None}, {"asset": {"provider": "capital", "key": "US100"}})},
            "state": pick(draw, "done", "done", "done", "done", "failed"), "locked": pick(draw, None, False, False, True),
            "settings": {"signal_delay_seconds": pick(draw, None, 0, 1.5)},
            "trades": made["trades"], "days": made["days"], "signals": pick(draw, made["signals"], None),
            "bars": {day: bars for day, bars in made["bars"].items() if draw.random() < 0.8},
        }
        if index == 0:
            given.update(kept=None, state="done", locked=True)
            given["request"]["kind"] = "run"
        yield case("run", given, glued)


def day_settings(draw):
    return {
        "max_consecutive_losses": pick(draw, 0, 0, 1, 2), "max_drawdown_from_day_best_percent": pick(draw, 0.0, 0.0, 2, 4.5),
        "day_profit_target": pick(draw, 0.01, 1.7, 3.0, 50.0), "no_entry_above_day_profit": pick(draw, 0.5, 1.25, 100.0),
        "max_day_loss": pick(draw, -1.0, -5.0, -100.0), "cooldown_after_loss_minutes": pick(draw, 0, 0, 5, 30),
        "max_trades_per_day": pick(draw, 0, 0, 1, 3),
    }


def twin_of(draw, days, per_day):
    made = a_run_of_days(draw, days, per_day, leaning=False)
    for trade in made["trades"]:
        # A time without a zone is read as the machine's own here (UTC on the server): every time has one.
        if trade["entry"] and trade["entry"].get("decided_at") == "2026-10-02T14:00:00":
            trade["entry"]["decided_at"] += "+00:00"
        if draw.random() < 0.1:
            trade["performance_percent"] = pick(draw, -30.0, -12.0, -5.0, 1.7, 3.0, 0.0)
    return made


def tailed(g):
    settings = BacktestSettings.from_dict(g["settings"])
    return day_tail.tail(g["run_days"], g["twin_days"], g["twin_trades"], settings, seed=g["seed"],
                         run_trades=g["run_trades"])


@answers(WHY, "tail", count=12)
def tails(draw, count):
    for index in range(count):
        twin = twin_of(draw, pick(draw, 1, 3, 8), [0, 1, 3, 5])
        run = twin_of(draw, pick(draw, 0, 1, 7, 21), [0, 1, 2])
        if index == 1:
            twin = {"days": [], "trades": []}
        given = {"run_days": run["days"], "twin_days": twin["days"], "twin_trades": twin["trades"],
                 "settings": day_settings(draw), "seed": draw.randint(0, 2 ** 32 - 1),
                 "run_trades": pick(draw, None, run["trades"], run["trades"], [])}
        yield case("tail", given, tailed)


@answers(WHY, "replay", count=300)
def replays(draw, count):
    # On the edges: the day at the level that stops entries, or at its floor; an entry as the cooldown ends.
    caps = {"day_profit_target": 50.0, "no_entry_above_day_profit": 1.25, "max_day_loss": -5.0,
            "cooldown_after_loss_minutes": 5}
    for first in (1.25, -5.0, -1.0):
        for opened in (399.0, 400.0, 401.0):
            day = [{"result": first, "best": 0.0, "opened": 0.0, "closed": 100.0},
                   {"result": 0.5, "best": 0.0, "opened": opened, "closed": 500.0}]
            yield case("replay", {"day": day, "settings": caps, "bound": "results"}, lambda g: day_tail.replay(
                g["day"], BacktestSettings.from_dict(g["settings"]), g["bound"]))
    for _ in range(count):
        day = [{"result": num(draw, 0.0, -1.0, 1.7, -5.0, low=-9, high=9), "best": num(draw, 0.0, 1.7, 3.0, low=0, high=9),
                "opened": pick(draw, None, 100.0 * n, 2000.0 * n), "closed": pick(draw, None, 100.0 * n + 50)}
               for n in range(draw.randint(0, 8))]
        given = {"day": day, "settings": day_settings(draw), "bound": pick(draw, "best_first", "results")}
        yield case("replay", given, lambda g: day_tail.replay(g["day"], BacktestSettings.from_dict(g["settings"]), g["bound"]))


@answers(WHY, "decomposition", count=60)
def decompositions(draw, count):
    def summary():
        return pick(draw, None, {}, {"figures": None}, {"figures": {
            "total_percent": pick(draw, None, 12.345, -0.005, 7, True, "x"), "trades": pick(draw, None, 0, 34)}})

    def baseline():
        totals = [pick(draw, round(draw.uniform(-30, 30), 3), 1.005, 2, -3, "x", None) for _ in range(draw.randint(0, 6))]
        return pick(draw, None, {}, {"totals": None}, {"totals": totals}, {"totals": totals})

    for _ in range(count):
        yield case("decomposition", [summary(), baseline(), summary(), baseline()], lambda g: day_tail.decomposition(*g))


# ── what held on later days ──

def later_days(draw, how_many, champion=False, lean=0.0):
    found = []
    for n in range(how_many):
        percent = pick(draw, None, 0.0, round(draw.uniform(-6, 6), 2), round(draw.uniform(-6, 6), 2), 1.0)
        if percent is not None and draw.random() < abs(lean):
            percent = 9.0 if lean > 0 else -9.0
        found.append([day_name(n), percent] if champion else [day_name(n), percent, draw.randint(0, 5)])
    return found


def a_check(draw, index):
    how_many = pick(draw, 0, 1, 4, 5, 6, 12, 25, 70)
    lean = pick(draw, 0.0, 0.0, 0.9, -0.9)
    check = {"id": pick(draw, "f%08x" % draw.getrandbits(32), "f1", "f%08x" % index, None), "experiment": "abc",
             "title": "t", "family": "f", "state": pick(draw, "active", "ended"),
             "days": later_days(draw, how_many, lean=lean)}
    if draw.random() < 0.5:
        check["champion"] = pick(draw, None, [], later_days(draw, how_many, champion=True))
    return check


@answers(HELD, "board", count=30)
def boards(draw, count):
    for _ in range(count):
        given = {"checks": [a_check(draw, n) for n in range(draw.randint(1, 3))],
                 "champion": pick(draw, None, later_days(draw, 20, champion=True), later_days(draw, 70, champion=True))}
        yield case("board", given, lambda g: challengers.board(g["checks"], g["champion"]))
    for wins, losses in ((0, 0), (1, 0), (3, 3), (5, 0), (20, 41), (600, 500), (1100, 10)):
        yield case("sign", [wins, losses], lambda g: challengers.sign_test(*g))


@answers(HELD, "record", count=40)
def records(draw, count):
    # Four judged forward checks give no share, five do.
    for judged in (4, 5):
        found = [{"id": "e%d" % n, "family": "f", "made_via": "mac", "trials": 1, "verdict": "kept", "checks": None}
                 for n in range(judged)]
        checks = {entry["id"]: {"verdict": "as_expected", "state": "ended"} for entry in found}
        yield case("record", {"experiments": found, "checks": checks, "family": "f"}, lambda g: [
            track_record.record(g["experiments"], g["checks"]),
            track_record.family_record(g["experiments"], g["checks"], g["family"])])
    for _ in range(count):
        found, checked = [], {}
        for n in range(draw.choice([0, 1, 3, 8, 20])):
            identity = "e%d" % n
            found.append({"id": identity, "family": pick(draw, "kernel", "vwap", "Zed", "é"),
                          "made_via": pick(draw, None, "", "mac", "agent:c1", "agent:c2", "phone"),
                          "trials": pick(draw, 0, 1, 12), "verdict": pick(draw, None, "kept", "kept", "rejected", "inconclusive"),
                          "checks": pick(draw, None, {}, {"bar": "pass"}, {"bar": "fail"}, {"bar": "open"})})
            if draw.random() < 0.7:
                checked[identity] = pick(draw, {}, {
                    "verdict": pick(draw, None, "too_early", "as_expected", "better_than_expected", "as_expected", "watch",
                                    "broken", "no_model", "no_edge_over_random"),
                    "state": pick(draw, "active", "ended")})
        given = {"experiments": found, "checks": pick(draw, checked, checked, None), "family": pick(draw, "kernel", "none")}
        yield case("record", given, lambda g: [
            track_record.record(g["experiments"], g["checks"]),
            track_record.family_record(g["experiments"], g["checks"], g["family"])])
