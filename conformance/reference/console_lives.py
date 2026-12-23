"""
Lives of the console's backtests: what is asked by the operator, by an agent and by the tasks of the evening, how the
programs that make the runs end, and the admin that stops and starts again. Some are told, for what chance would hardly
bring together; the others are made up as they go. The player is console_runs.py's.
"""

import json
from datetime import date, datetime, timedelta
from pathlib import Path

from conformance.reference import answers
from conformance.reference.console_runs import (
    CROSS_ID, NOW, OTHER_RULE, RULE, RUNS, Life, a_body, a_by, a_period, a_told, a_world, calibration_file, given_rows, orders_of, pick,
    played, raised_rows, received,
)

EXPERIMENT = "a1b2c3"
JOURNAL_FILE = "backtests/_research/experiments.jsonl"
CLAUDE = {"made_by": "claude", "made_via": "mac", "experiment": EXPERIMENT, "lockbox": None}
AGENT = {"made_by": "claude", "made_via": "agent:20261019-200000-abcdef"}
CGROUP = {"memory.max": "3221225472\n", "memory.current": "3021225472\n", "memory.stat": "anon 5\ninactive_file 1048576\n"}

# ── what a run finds ──

REASONS = ("Performance (Takeprofit (60%) hit at 60.1%)", "Performance (Stoploss (-15%) hit at -16.2%)", "Explicit Close (All)", "Explicit Close (long)",
           "SaxoAPI", "Performance (Daily target (3%) reached at 3.2%)")
LABELS = {
    "typed": {"shape": ("trend_up", "range", "mixed", None), "size": ("quiet", "expansion"), "gap": ("flat", "gap_up"), "us_open": ("Open rose", None),
              "news": ("No news", "CPI")},
    "former": {"volatility": ("Calm", "Agitated"), "day_type": ("Trend up", "Mixed"), "gap": ("No gap", None), "us_open": ("Open fell",), "news": ("FOMC", "No news")},
}


def found_by(draw, request: dict, code: str, days: int = 9) -> dict[str, str]:
    """The files of a finished run."""
    # A request that cannot be read any more says no day.
    first, last = (date.fromisoformat(request.get(key, "2026-10-13")) for key in ("from", "to"))
    names = [(first + timedelta(days=n)).isoformat() for n in range(min(days, (last - first).days + 1))]
    labels = LABELS[draw.choice(sorted(LABELS))]
    rows, trades = [], []
    for day in names:
        tested = draw.random() < 0.8
        row = {"day": day, "status": "tested" if tested else "no_recorded_turbos"}
        if tested:
            row["regime"] = pick(draw, {"labels": {kind: draw.choice(values) for kind, values in labels.items()}}, None, {})
            row["day_percent"], row["trades"] = pick(draw, 0.0, round(draw.uniform(-8, 6), 2)), 0
        rows.append(row)
        for number in range(draw.randrange(0, 4)):
            result = pick(draw, round(draw.uniform(-12, 12), 2), round(draw.uniform(-2, 2), 2), 0.0, -0.0, None)
            opened = datetime.fromisoformat(f"{day}T00:00:00+00:00") + timedelta(minutes=draw.randrange(420, 1200))
            row["trades"] = row.get("trades", 0) + 1
            trades.append({
                "id": len(trades) + 1, "day": day, "direction": draw.choice(["long", "short"]), "confidence": pick(draw, None, 0.4, 0.5, 1.0, 1.5, 2),
                "turbo": {"issuer": pick(draw, "SG", "BNP", None)}, "session_part": pick(draw, None, "Before the US open"),
                "entry": {"filled_at": opened.strftime("%Y-%m-%dT%H:%M:%SZ"), "decided_at": opened.strftime("%Y-%m-%dT%H:%M:%SZ"), "price": pick(draw, None, 4.99, 5, 9.5, 15.0)},
                "exit": {"reason": draw.choice(REASONS), "kind": draw.choice(["take_profit", "day_target", "signal"]),
                         "filled_at": pick(draw, None, "at noon", (opened + timedelta(minutes=draw.randrange(1, 90))).strftime("%Y-%m-%dT%H:%M:%SZ"))},
                "performance_percent": result, "max_performance_percent": pick(draw, None, 0.0, round(draw.uniform(0, 14), 2)),
                "min_performance_percent": pick(draw, None, round(draw.uniform(-14, 0), 2)), "profit_loss": None if result is None else round(result * 3, 2),
                "holding_seconds": pick(draw, None, 30, 60, 600.5, 20000),
            })
    results = [trade["performance_percent"] for trade in trades if trade["performance_percent"] is not None]
    summary = {
        "made_with": {"code": code, "version": pick(draw, "0.114.2", "0.33.0")},
        "figures": {"total_percent": round(sum(results), 2), "trades": len(trades), "win_rate": pick(draw, None, 55.5), "worst_drawdown": pick(draw, 0.0, -4.2),
                    "sample": draw.choice(["too_few", "few", "fair"]), "days": len(names)},
        "against_random": pick(draw, None, {"beaten": pick(draw, 40.0, 96.0, 100), "repetitions": 100, "seed": 1}),
        "days": {"tested": sum(1 for row in rows if row["status"] == "tested")}, "money": {"profit_loss": pick(draw, 0.0, 12.5)},
        "edge": pick(draw, None, {"horizons": [{"minutes": 5, "t": 2.7, "mean": 1.5}], "best": {"minutes": 5, "t": 2.7}}),
        "rests_on": {"knocked_out": 0, "partial_days": []},
    }
    if draw.random() < 0.3:
        summary["made_with"]["day_kinds"] = pick(draw, {"thresholds": "digest-1", "counted": 3}, {"thresholds": "digest-0"}, {"thresholds": None}, "none")
    files = {"days.json": rows, "trades.json": trades, "signals.json": [
        {"id": n + 1, "day": draw.choice(names), "fate": draw.choice(["executed", "refused", "failed"])} for n in range(draw.randrange(0, 4))]}
    if draw.random() < 0.6:
        files["baseline.json"] = {"totals": [round(draw.uniform(-10, 10), 2) for _ in range(draw.randrange(0, 6))]}
    if draw.random() < 0.5:
        files["edge.json"] = {"horizons": [{"minutes": 1}], "signals": [{"id": 1}]}
    if draw.random() < 0.2:
        files["reconciliation.json"] = {"pairs": []}
    if request.get("model_check_of"):
        summary["model_check"] = {"paired": len(trades), "correlation": 0.8, "recorded_trades": 3}
        files["model_check.json"] = {"paired": len(trades)}
    if sweep := request.get("sweep"):
        cells = [[]]
        for axis in sweep["axes"]:
            cells = [[*cell, value] for cell in cells for value in axis["values"]]

        def figures():
            return pick(draw, None, {"total_percent": round(draw.uniform(-9, 9), 2), "days": 4, "trades": 6})

        files["sweep.json"] = {"axes": sweep["axes"], "held_out": sweep["held_out"], "held_out_from": pick(draw, None, names[-1]), "cells": [
            {"values": values, "tuning": figures(), "held_out": figures(), "whole": figures(), "curve": []} for values in cells]}
        summary.update(cells=len(cells), pbo=pick(draw, None, {"probability": 0.2, "splits": 8}), deflated_sharpe=pick(draw, None, {"probability": 0.9, "trials": 4, "sharpe": 1}))
    files["summary.json"] = summary
    return {name: json.dumps(content) for name, content in files.items()}


class Teller:
    """What there is to tell of a life, from what its folder holds."""

    def __init__(self, draw, life: Life):
        self.draw, self.life, self.journal = draw, life, []

    def read(self, run, name):
        try:
            found = json.loads(Path(self.life.root, "backtests", "runs", run, name).read_text())
        except (OSError, ValueError):
            return {}
        return found if isinstance(found, dict) else {}

    def request(self, run):
        return self.read(run, "request.json")

    def state(self, run):
        return self.read(run, "status.json").get("state")

    def newest(self):
        return self.life.runs()[-1]

    def busy(self):
        return sorted(self.life.programs)

    def writes(self, *events):
        """The experiment journal with more events, or as it is made: an experiment, and what was tried elsewhere."""
        opened = {"event": "opened", "experiment": EXPERIMENT, "title": "Crosses", "hypothesis": "It holds", "family": "crosses", "motivated_by": ["2026-10-13"]}
        for event in events or (opened, {"event": "trials", "experiment": EXPERIMENT, "trials": 3, "note": "by eye"}):
            self.journal.append({"at": f"2026-10-19T19:{len(self.journal):02d}:00Z", **event})
        return "file", {"path": JOURNAL_FILE, "text": "".join(json.dumps(event) + "\n" for event in self.journal)}

    def tried(self, run, trials=1):
        return self.writes({"event": "run", "experiment": EXPERIMENT, "run": run, "kind": "run", "trials": trials, "lockbox": False, "note": ""})

    def asks(self, kind="pine", by=None, days=3, **more):
        """A run asked for."""
        draw = self.draw
        first, last = a_period(draw, days)
        owner = "live" if kind in ("paper_live", "report_live", "journal") else RULE
        body = a_body(draw, {"paper_live": "journal", "report_live": "journal", "paper": "raised", "report": "raised"}.get(kind, kind), first, last)
        if kind.startswith("paper"):
            body.update(to=body["from"], paper={"rule": owner, "day": body["from"]})
        elif kind.startswith("report"):
            body["paper"] = {"rule": owner, "report": True}
        given = {"body": {**body, **more}, "by": by}
        if given["body"]["source"]["kind"] == "journal":
            rows = received(draw, first, last)
            rows[0]["action"] = "long"
            given.update(signals=given_rows(rows), positions=pick(draw, None, [{"position_id": "1", "action": "long"}]))
        elif given["body"]["source"]["kind"] == "ta_signals":
            given["signals"] = given_rows(raised_rows(draw, first))
        return "create", given

    def ends(self, run, code=None):
        """A run's program ends well, made with some code: today's unless another is given."""
        return "end", {"run": run, "code": 0, "files": found_by(self.draw, self.request(run), code or self.life.code)}

    def made(self, kind="pine", code=None, by=None, **more):
        """A run asked for, then made: its id."""
        yield self.asks(kind, by, **more)
        run = self.newest()
        yield self.ends(run, code)
        return run

    def calibration(self, indice="us100"):
        return calibration_file(self.draw, indice).replace('"days": []', '"days": ["2026-10-13"]')

    def measured(self):
        yield "measure", {"from": "2026-10-13", "to": "2026-10-16"}
        yield "end", {"run": "measure", "code": 0, "files": {"calibration.json": self.calibration()}}

    def loses(self, run, name, text=None):
        """A file of a run damaged by another hand, or taken away."""
        return "file", {"path": f"backtests/runs/{run}/{name}", "text": text}

    def all(self):
        """What a life ends with: all of it, read once more."""
        yield "list", {"offset": 0, "limit": 200}
        yield "paper", {"reports": True}
        yield "remaking", {}


# ── told ──

STORIES = []


def story(**told):
    def keep(tell):
        STORIES.append((tell, told))
        return tell
    return keep


def from_a_rule(name="Cross on R60") -> dict:
    return {
        "kind": "pine", "script": {"id": CROSS_ID, "version": 1}, "asset": {"provider": "dukascopy", "key": "us100"}, "side": "bid",
        "bars": {"type": "range", "ticks": 60}, "inputs": [], "alerts": [{"title": "Enter Long", "action": "long"}], "from_rule": {"id": RULE, "name": name},
    }


@story()
def ended_badly(tell):
    """How a run that died is told of: where it was, its runner's day and memory, what the kernel stopped."""
    engine = {"engine_day": "2026-10-13T03:00:00Z", "bars": 23160, "runner_peak_mb": 1640.5}
    for number, (code, progress, said, kernel) in enumerate((
            (-9, {"phase": "signals", "day": "2026-10-13", "done": 1, "total": 3, **engine}, "", {**CGROUP, "memory.events": "oom 1\noom_kill 1\n"}),
            (-6, {"phase": "signals", **engine, "bars": None}, "a line\n", {"memory.events": "oom 3\noom_kill 3\n"}),
            (-9, {"phase": "days", "total": 4, "done": 0}, "", {"memory.max": "max\n"}), (3, {"phase": "report", "engine_day": "2026-10-13"}, "\n \n", None),
            (-15, {"phase": "resting", "day": "2026-10-13"}, "one\ntwo\n", {"memory.max": "0\n", "memory.events": "low 0\n"}), (1, None, "x\n" * 9, None),
            (0, {"phase": "days", "total": 2, "day": "2026-10-14"}, "", None), (0, {}, "no summary", {"memory.events": "oom_kill 1\n"}),
            (-11, {"phase": "signals", "engine_day": "2026-10-13", "runner_peak_mb": 0.5}, "", None))):
        yield tell.asks(kind=("pine", "journal")[number % 2], by=(None, AGENT)[number % 2])
        run = tell.newest()
        if number == 2:
            yield tell.loses(run, "progress.json", json.dumps({"phase": "days", "done": 1}))
            yield "get", {"run": run}
            yield "state", {"run": run}
        yield "end", {"run": run, "code": code, "files": {} if progress is None else {"progress.json": json.dumps(progress)}, "said": said, "kernel": kernel}
        yield "get", {"run": run}
    yield "cannot_start", {"why": "no such program"}
    yield tell.asks()
    yield "get", {"run": tell.newest()}


@story(queued=50, kinds={"digest": "digest-1"})
def cut_and_started_again(tell):
    """The admin stops while a run is made, others wait and the turbos are measured; then runs made again, cut twice."""
    olds = []
    for kind in ("pine", "journal", "raised", "pine"):
        olds.append((yield from tell.made(kind, code="older")))
    yield tell.asks("pine")
    yield tell.asks("pine", AGENT)
    yield tell.asks("journal")
    yield "line", {}
    yield "measure", {"from": "2026-10-13", "to": "2026-10-16"}
    yield "measure", {"from": "2026-10-13", "to": "2026-10-16"}
    yield "turbo_model", {}
    yield tell.loses("20261019-190000-aaaaaa", "settings.json", "{}")  # never a run: it has no request
    yield "stop", {}
    yield "turbo_model", {}
    yield "list", {"offset": 0, "limit": 200}
    yield "start", {"code": "today"}
    yield "turbo_model", {}
    yield "remake_preview", {}
    yield "remake", {"runs": [*olds, olds[0]]}
    yield "remaking", {}
    yield tell.asks("pine")  # it is made before those to be made again
    yield "stop", {}
    yield "start", {"code": "today"}
    yield "remaking", {}
    yield tell.ends(tell.newest())
    again = tell.newest()
    # One that ended as the admin stopped: its status says so, and nobody settled it.
    yield "stop", {}
    yield tell.loses(again, "status.json", json.dumps({"state": "done", "created_at": "2026-10-19T20:30:00Z"}))
    yield "start", {"code": "today"}
    yield "remaking", {}
    yield "newest_of", {"run": olds[1]}
    yield "stop", {}
    yield tell.loses(tell.newest(), "status.json", json.dumps({"state": "failed", "error": "one\ntwo"}))
    yield "start", {"code": "tomorrow"}
    yield "stop_remaking", {}
    yield from tell.all()


@story(queued=50)
def judged_again_in_turn(tell):
    """A stress and a model check of a run made again wait for it; and what becomes of them once it failed."""
    yield from tell.measured()
    base = yield from tell.made("pine", code="older", turbos="recorded", source=from_a_rule(), changes={})
    yield "set_reference", {"run": base}
    made = []
    for what, more in (("stress", {"kind": "fills"}), ("stress", {"kind": "noise", "by": CLAUDE}), ("model_check", {})):
        yield what, {"run": base, **more}
        made.append(tell.newest())
        yield tell.ends(made[-1], "older")
    for run in (base, *made):
        yield "judged", {"run": run}
    yield "remake", {"stale": True}  # the newest first: the check, before the run it checks
    yield "remaking", {}
    yield tell.ends(tell.newest())
    yield "reference", {"run": base}
    yield "newest_of", {"run": base}
    yield "end", {"run": tell.newest(), "code": 1, "files": {}, "said": "it broke\nthere\n"}
    yield "remaking", {}
    yield "cancel", {"run": tell.newest()}
    yield "remaking", {}
    if tell.busy():
        yield tell.ends(tell.newest())
    yield "remaking", {}
    yield "remake", {"runs": [base]}
    # On another day the code has changed again: the run that made the base again is made again, and fails.
    yield "stop", {}
    yield "start", {"code": "tomorrow"}
    yield "remake_preview", {}
    yield "remake", {"stale": True}
    yield "end", {"run": tell.busy()[-1], "code": -9, "files": {}, "said": ""}
    yield "remaking", {}
    for _ in range(4):
        if tell.busy():
            yield tell.ends(tell.busy()[-1])
    yield "remaking", {}
    yield "newest_of", {"run": base}
    yield from tell.all()


@story(queued=50, workers=2)
def made_again_badly(tell):
    """Runs to be made again that cannot be any more: removed, damaged, forgotten."""
    olds = []
    for kind in ("pine", "journal", "raised", "pine", "sweep", "pine"):
        olds.append((yield from tell.made(kind, code="older")))
    yield "stress", {"run": olds[5], "kind": "fills"}
    stress = tell.newest()
    yield tell.ends(stress, "older")
    yield tell.asks("pine")
    yield tell.asks("journal")
    yield "remake", {"runs": [*olds, stress]}  # none of them starts: two runs are made
    yield "remake", {"runs": [olds[0]]}
    yield "delete", {"run": olds[0]}
    yield tell.loses(olds[1], "settings.json", "{")
    yield tell.loses(olds[2], "request.json", "[1]")
    yield tell.loses(olds[5], "request.json", "{")
    busy = tell.busy()
    yield tell.ends(busy[0])
    yield "remaking", {}
    yield tell.asks("pine", AGENT)
    yield tell.asks("pine")
    yield "line", {}
    yield tell.ends(busy[1])
    yield "remaking", {}
    yield "stop_remaking", {}
    yield "remaking", {}
    while tell.busy():
        yield tell.ends(tell.busy()[0])
    yield "remaking", {}
    yield "stop_remaking", {}
    yield "remake", {"runs": [olds[3], olds[3]]}
    yield "delete", {"run": olds[3]}  # removed before the one that makes it again ends
    if tell.busy():
        yield tell.ends(tell.busy()[0])
    yield "remake", {"runs": [olds[4]]}
    yield "file", {"path": "backtests/remakes.json", "text": None}  # forgotten while its run is made
    if tell.busy():
        yield tell.ends(tell.busy()[0])
    yield "file", {"path": "backtests/remakes.json", "text": "[]"}
    yield from tell.all()


@story(queued=50, longest=30)
def on_turbos_made_up(tell):
    """The turbos measured, and what rests on the measure once it is gone, or is of another index."""
    days = {"from": "2026-10-13", "to": "2026-10-16"}
    yield "turbo_model", {}
    yield "cannot_start", {"why": "no such program"}
    yield "measure", days
    yield "cannot_start", {"why": None}
    yield "turbo_model", {}
    for code, files, said in ((1, {}, "no day\nto measure\n"), (-9, {}, ""), (0, {}, ""), (0, {"calibration.json": tell.calibration()}, "")):
        yield "measure", days
        yield "turbo_model", {}
        yield "end", {"run": "measure", "code": code, "files": files, "said": said}
        yield "turbo_model", {}
    yield "offered", {"balance": None}
    long = {"from": "2026-04-13", "to": "2026-10-12"}
    yield tell.asks("pine", **long)
    yield tell.asks("pine", turbos="modelled", changes={"stoploss_percent": -9}, baseline={"repetitions": 7, "seed": 3}, **long)
    modelled = tell.newest()
    yield tell.ends(modelled)
    recorded = yield from tell.made("journal")
    yield "model_check", {"run": modelled}
    yield "model_check", {"run": recorded, "by": CLAUDE}
    check = tell.newest()
    yield "get", {"run": check}
    yield tell.ends(check)
    yield "results", {"run": check, "day": None, "fate": None}
    yield "judged", {"run": modelled}
    yield "judged", {"run": recorded}
    evening = {"from": "2026-10-13", "to": "2026-10-14", "name": ""}
    for what, given in (("stress", {"kind": "fills"}), ("without_caps", {}), ("extend", {**evening, "nightly": {"configuration": "0a1b2c3d4e5f"}}),
                        ("calibrate", {"name": "Calibrated: it", "changes": {"capital": 50}, "calibrated": {"rule": RULE, "values": {}}})):
        yield what, {"run": modelled, **given}
        yield "cancel", {"run": tell.newest()}
    yield tell.loses(modelled, "turbo_model.json")
    yield "extend", {"run": modelled, **evening, "forward": {"check": "f0123456"}}
    yield "calibrate", {"run": modelled, "name": "x", "changes": {}, "calibrated": {}}
    for text in (tell.calibration("ger40"), "[1"):
        yield "file", {"path": "backtests/_turbo_model/calibration.json", "text": text}
        yield "model_check", {"run": recorded}
        yield "turbo_model", {}
    yield from tell.all()


@story(queued=50, data="files:<root>/recorded", kinds={"digest": "digest-2"})
def stressed_and_swept(tell):
    """What a run's stresses, a sweep's combinations and the experiment journal say of it."""
    yield tell.writes()
    yield from tell.measured()
    week = {"from": "2026-10-12", "to": "2026-10-16"}
    idea = yield from tell.made("pine", by=CLAUDE, changes={}, baseline={}, turbos="modelled", **week)
    yield tell.tried(idea)
    yield "judged", {"run": idea}
    yield "kept", {"run": idea, "name": "research.json"}
    yield "list", {"offset": 0, "limit": 5, "experiment": EXPERIMENT}
    slow = yield from tell.made("journal", changes={"order_seconds": 600, "slippage": 1000})
    yield "stress", {"run": slow, "kind": "fills"}
    fixed = yield from tell.made("pine", changes={"order_seconds": 2.5, "slippage": 0.02, "fill_noise_percent": 1})
    yield "stress", {"run": fixed, "kind": "fills", "by": CLAUDE}
    stress = tell.newest()
    yield tell.ends(stress)
    yield "stress", {"run": stress, "kind": "noise"}
    yield "stress", {"run": fixed, "kind": "noise"}
    noise = tell.newest()
    yield "get", {"run": noise}
    yield tell.ends(noise)
    for cell in (0, 1, 5):
        yield "cell", {"run": stress, "cell": cell, "by": CLAUDE}
    yield "cell", {"run": noise, "cell": 2}
    yield "chosen_in", {"run": tell.newest()}
    while tell.busy():
        yield tell.ends(tell.busy()[0])
    axes = [{"kind": "input", "name": "in_0", "values": [9, 12]}, {"kind": "setting", "name": "order_seconds", "values": [1, 3]}]
    sweep = yield from tell.made("sweep", by=CLAUDE, sweep={"axes": axes})
    yield "sweep", {"run": sweep}
    yield "judged", {"run": sweep}
    yield "cell", {"run": sweep, "cell": 3, "by": CLAUDE}
    chosen = tell.newest()
    yield tell.tried(chosen)
    yield tell.ends(chosen)
    yield "chosen_in", {"run": chosen}
    yield "judged", {"run": chosen}
    yield "without_caps", {"run": chosen}
    yield "chosen_in", {"run": tell.newest()}
    found = tell.read(sweep, "sweep.json")
    found["cells"][1]["values"][1] = 7000
    yield tell.loses(sweep, "sweep.json", json.dumps(found))
    yield "list", {"offset": 0, "limit": 200}
    yield "cell", {"run": sweep, "cell": 1}
    yield tell.loses(sweep, "sweep.json", "[]")
    yield "list", {"offset": 0, "limit": 200}
    yield "delete", {"run": sweep}
    yield "chosen_in", {"run": chosen}
    yield from tell.all()


@story(queued=50)
def without_the_days_caps(tell):
    """A run beside its twin without the day's caps, and the tail they hide."""
    caps = {"day_profit_target": 2.5, "max_day_loss": -4, "max_trades_per_day": 2, "cooldown_after_loss_minutes": 30, "max_consecutive_losses": 2,
            "max_drawdown_from_day_best_percent": 5, "no_entry_above_day_profit": 1}
    run = yield from tell.made("pine", changes=caps, days=6)
    yield "twins", {"run": run}
    yield "decomposition", {"run": run}
    yield "without_caps", {"run": run, "by": AGENT}
    twin = tell.newest()
    yield "twins", {"run": run}
    yield "get", {"run": twin}
    yield "without_caps", {"run": twin}
    yield tell.ends(twin)
    yield "twins", {"run": run}
    yield "decomposition", {"run": run}
    yield "decomposition", {"run": run}
    yield "kept", {"run": run, "name": "decomposition.json"}
    yield "risks", {"run": run, "short": False}
    yield "risks", {"run": twin, "short": True}
    yield "without_caps", {"run": run}
    yield tell.ends(tell.newest())
    yield "decomposition", {"run": run}
    yield tell.loses(run, "settings.json", "{")
    yield "without_caps", {"run": run}
    yield "to_live", {"run": run}
    yield "breakdowns", {"run": run}
    yield "risks", {"run": run, "short": False}
    yield from tell.all()


@story(queued=50)
def each_evening(tell):
    """Runs of a configuration's evening, of a forward check and of the live check: which are made again, and as what."""
    base = yield from tell.made("journal", code="older")
    yield "identity", {"run": base}
    configuration = tell.life.service.configuration_of(base)
    rows = received(tell.draw, date(2026, 10, 13), date(2026, 10, 14))
    rows[0]["action"] = "long"
    days = {"from": "2026-10-13", "to": "2026-10-14", "name": "Its evening", "signals": given_rows(rows)}
    yield "extend", {"run": base, **days, "nightly": {"configuration": configuration}, "positions": [{"position_id": "9"}]}
    nightly = tell.newest()
    yield tell.ends(nightly, "older")
    yield "extend", {"run": base, **days, "forward": {"check": "f0123456"}}
    forward = tell.newest()
    yield tell.ends(forward, "older")
    yield "judged", {"run": forward}
    yield "extend", {"run": forward, **days, "nightly": {"configuration": configuration}}
    pine = yield from tell.made("pine", code="older")
    yield "calibrate", {"run": base, "name": "Calibrated: it", "changes": {"capital": 50}, "calibrated": {"rule": RULE, "values": {}}}
    yield "calibrate", {"run": pine, "name": "Calibrated: it", "changes": {"capital": 50, "execution": "measured"}, "orders": orders_of(tell.draw),
                        "calibrated": {"rule": RULE, "values": {"capital": 50}}}
    calibrated = tell.newest()
    yield tell.ends(calibrated, "older")
    yield "extend", {"run": calibrated, **days, "nightly": {"configuration": configuration}}
    for on in (True, False):
        yield "file", {"path": "backtests/configurations/index.json", "text": json.dumps({configuration: {"nightly": {"on": on, "from": "2026-10-13"}, "name": "Mine"}})}
        yield "list", {"offset": 0, "limit": 200}
        for run in (nightly, forward, calibrated):
            yield "remake", {"runs": [run]}
    if tell.busy():
        yield tell.ends(tell.newest())
    yield "get", {"run": tell.newest()}
    yield "stress", {"run": nightly, "kind": "fills"}
    yield "get", {"run": tell.newest()}
    yield from tell.all()


@story(queued=50, workers=3)
def days_on_paper(tell):
    """The signals of a rule and those WATA received traded on paper, day by day, and their reports."""
    days, runs = [f"2026-10-{day}" for day in ("12", "13", "14", "15")], []
    for day in days:
        for kind, owner in (("paper", RULE), ("paper_live", "live")):
            code = "today" if day == days[-1] else "older"
            runs.append((yield from tell.made(kind, code=code, **{"from": day, "to": day, "paper": {"rule": owner, "day": day}})))
    yield "no_entry", {"day": "2026-10-16"}
    yield "paper", {"reports": True}
    yield "stale_paper", {}
    for kind, owner in (("report", RULE), ("report_live", "live")):
        yield "keep_since", {"owner": owner, "day": "2026-10-12"}
        for _ in range(3):
            yield from tell.made(kind)
        yield tell.asks(kind)
        yield "end", {"run": tell.newest(), "code": 1, "files": {}, "said": "no turbo\n"}
        yield "newest_report", {"owner": owner}
        yield "report_since", {"owner": owner}
        yield "paper", {"reports": True}
    yield tell.asks("report")
    waiting = tell.newest()
    yield "paper", {"reports": True}
    yield "settle_reports", {}
    yield tell.ends(waiting)
    yield "settle_reports", {}
    yield "settle_reports", {}
    yield "nothing_to", {"owner": "live", "day": "2026-10-16"}
    yield tell.asks("journal")
    replay = tell.newest()
    yield "set_reference", {"run": replay}
    yield tell.ends(replay)
    yield "set_reference", {"run": replay}
    yield "set_reference", {"run": runs[1]}
    yield "reference", {"run": replay}
    rule = yield from tell.made("pine", source=from_a_rule())
    yield "set_reference", {"run": rule}
    yield "paper", {"reports": True}
    yield "delete", {"run": rule}
    yield "delete", {"run": runs[4]}
    yield "paper", {"reports": False}
    yield tell.loses(runs[2], "status.json", json.dumps({"state": "running"}))
    yield tell.loses(runs[0], "request.json", "{")
    yield tell.loses(runs[6], "summary.json", "{")
    yield "stale_paper", {}
    yield "paper", {"reports": True}
    yield tell.asks("paper", **{"from": "2026-10-12", "to": "2026-10-12", "paper": {"rule": RULE, "day": "2026-10-12"}})
    for most, kept in ((6, [RULE]), (6, []), (0, [])):
        yield "prune_paper", {"days": most, "today": "2026-10-19", "keep": kept}
    yield "file", {"path": "backtests/paper/index.json", "text": json.dumps({RULE: {"2026-10-12": "20261019-200000-ffffff", "2026-10-13": "../.."}, OTHER_RULE: {}})}
    yield "stale_paper", {}
    yield "prune_paper", {"days": 0, "today": "2026-10-19", "keep": []}
    for name in ("index", "reports", "references"):
        yield "file", {"path": f"backtests/paper/{name}.json", "text": "[]"}
    yield from tell.all()


@story(queued=50, kept=1500)
def what_the_disk_holds(tell):
    """The runner's answers pruned, those read lately last, and what the former backtester left."""
    def answers_kept(*sizes):
        for number, size in enumerate(sizes):
            path = f"backtests/_signal_cache/2026-10-1{number}/{'abcdef'[number]}.json"
            yield "file", {"path": path, "text": "x" * size, "used": int(NOW) - 100 * ((number * 3) % 5)}

    yield "storage", {}
    yield from answers_kept(400, 500, 600, 700, 800)
    yield "storage", {}
    run = yield from tell.made("pine")
    yield "storage", {}
    yield from answers_kept(900, 900, 900)
    yield from tell.made("journal")  # they were pruned a moment ago
    yield "storage", {}
    yield "prune_answers", {}
    yield from answers_kept(900, 900, 900)
    yield "wait", {"seconds": 700}
    yield tell.asks("pine")
    yield "clear_answers", {}
    yield tell.ends(tell.newest())
    yield "storage", {}
    yield "clear_answers", {}
    for left in ("20250101-120000-abcdef/summary.json", "_fetch/old.json", "_live/old.json", "_calibration.json"):
        yield "file", {"path": f"backtests/{left}", "text": "{}"}
    yield "storage", {}
    yield "delete_former", {}
    yield "storage", {}
    yield "delete_many", {"runs": [run, run, "nothing"]}
    yield from tell.all()


@story(queued=4, workers=3, deaf=True, kinds={"digest": "digest-1", "fails": "no such table"})
def several_at_once(tell):
    """Three runs made at once, the operator's before the agents', one stopped, one that waits stopped, and too many asked."""
    for by in (None, AGENT, None, AGENT, None):
        yield tell.asks("pine", by)
        yield "line", {}
    runs = tell.life.runs()
    yield "cancel", {"run": runs[1]}
    yield "cancel", {"run": runs[1]}
    yield "get", {"run": runs[1]}
    yield tell.asks("journal", AGENT)
    yield tell.asks("journal")
    yield "delete_many", {"runs": runs}
    yield "cancel", {"run": tell.newest()}
    yield "favourites", {"runs": runs, "favourite": True}
    yield tell.loses(runs[1], "request.json", "{")
    yield "favourites", {"runs": [*runs, "nothing"], "favourite": False}
    yield "update", {"run": runs[1], "changes": {"name": "x"}}
    yield "update", {"run": runs[0], "changes": {"name": "y", "tags": ["p", "p", " q"], "favourite": True}}
    yield "list", {"offset": 1, "limit": 2}
    while tell.busy():
        yield tell.ends(tell.busy()[-1])
    yield from tell.all()


@story(queued=50)
def never_read_again(tell):
    """Runs whose files were damaged by another hand while they waited, or since they ended."""
    run = yield from tell.made("pine", by=CLAUDE)
    yield tell.asks("pine")
    yield tell.asks("pine")
    unread = tell.newest()
    yield tell.asks("journal")
    gone = tell.newest()
    yield tell.asks("raised")
    yield tell.loses(unread, "request.json", "{")
    yield tell.loses(gone, "request.json")
    yield "get", {"run": unread}
    yield "get", {"run": gone}
    yield tell.ends(tell.busy()[0])
    yield "get", {"run": unread}
    yield "line", {}
    yield tell.ends(tell.newest())
    for what in ("get", "to_live", "breakdowns", "judged", "identity", "chosen_in", "decomposition"):
        yield what, {"run": unread}
    for name, text in (("settings.json", None), ("summary.json", "{"), ("days.json", "{"), ("trades.json", None), ("status.json", "")):
        yield tell.loses(run, name, text)
        for what in ("get", "to_live", "breakdowns", "judged"):
            yield what, {"run": run}
    yield tell.loses(run, "status.json", json.dumps({"state": "running", "started_at": "2026-10-19T20:00:00Z"}))
    for what in ("get", "state", "cancel", "stress"):
        yield what, {"run": run, "kind": "fills"}
    yield "remake_preview", {}
    yield from tell.all()


@answers(RUNS, "stories", count=len(STORIES))
def stories(draw, count):
    """Lives told on purpose, each once (or as many times as asked, with other days and results)."""
    world = a_world()
    for number in range(count):
        tell, told = STORIES[number % len(STORIES)]
        yield played(world, a_told(**told), lambda life, tell=tell: tell(Teller(draw, life)))


# ── made up as they go ──

def a_plan(draw, life: Life, steps: int):
    """A life made up as it goes, from what is there: what is asked, by whom, and how what is made ends."""
    tell = Teller(draw, life)

    def some(*, done=False):
        runs = [run for run in life.runs() if not done or tell.state(run) == "done"]
        if not runs or draw.random() < 0.04:
            return draw.choice(["20261019-200000-ffffff", "../secret", "nothing"])
        return draw.choice(runs)

    def a_run():
        kind = draw.choice(["pine", "pine", "sweep", "journal", "raised", "paper_live", "paper_live", "paper", "paper", "report", "report_live"])
        more = {}
        if draw.random() < 0.15 and Path(life.root, "backtests", "_turbo_model", "calibration.json").exists():
            more["turbos"] = "modelled"
        return tell.asks(kind, a_by(draw), days=6, **more)

    def ends():
        if not life.programs:
            return a_run()
        run = draw.choice(sorted(life.programs))
        way = draw.random()
        if run == "measure":
            return "end", {"run": run, "code": 0 if way < 0.7 else 1, "files": {"calibration.json": calibration_file(draw)} if way < 0.7 else {},
                           "said": pick(draw, "", "no day to measure\n")}
        if way < 0.75:
            return tell.ends(run, pick(draw, life.code, life.code, "older", "yesterday"))
        progress = pick(draw, {}, {"phase": "signals", "engine_day": "2026-10-13", "bars": 23160, "runner_peak_mb": 640.5},
                        {"phase": "days", "day": "2026-10-14", "done": 1, "total": 4})
        return "end", {"run": run, "code": draw.choice([0, 1, 2, -9, -6, -15]), "files": {"progress.json": json.dumps(progress)},
                       "said": pick(draw, "", "Traceback\nValueError: no\n", "1\n2\n3\n4\n5\n6\r\n7", "\n\n"),
                       "kernel": pick(draw, None, {**CGROUP, "memory.events": f"oom 1\noom_kill {draw.randrange(1, 4)}\n"})}

    def derived():
        run = some(done=draw.random() < 0.9)
        what = draw.choice(["cell", "model_check", "stress", "stress", "without_caps", "extend", "extend", "calibrate"])
        given = {"run": run, "by": a_by(draw)}
        if what == "cell":
            sweeps = [one for one in life.runs() if (tell.request(one).get("sweep")) and tell.state(one) == "done"]
            given.update(run=draw.choice(sweeps) if sweeps else run, cell=draw.choice([0, 1, 2, 3, 99, -1]))
        elif what == "stress":
            given["kind"] = draw.choice(["fills", "fills", "noise", "other"])
        elif what == "extend":
            first, last = a_period(draw)
            given = {"run": run, "from": first.isoformat(), "to": pick(draw, last, last, last, date(2026, 10, 1), date(2027, 10, 18)).isoformat(),
                     "name": pick(draw, "", "Its days", "y" * 130), **pick(draw, {"nightly": {"configuration": "0a1b2c3d4e5f"}}, {"forward": {"check": "f0123456"}},
                                                                           {"nightly": {"configuration": "0a1b2c3d4e5f"}}, {}, {"nightly": {}, "forward": {}})}
            source = (tell.request(run).get("source") or {}).get("kind")
            if source == "journal":
                given.update(signals=given_rows(pick(draw, received(draw, first, last), received(draw, first, last), [])), positions=pick(draw, None, []))
            elif source == "ta_signals":
                given["signals"] = given_rows(raised_rows(draw, first))
        elif what == "calibrate":
            changes = pick(draw, {"signal_delay_seconds": 0.6}, {"signal_delay_seconds": 0.62, "execution": "measured", "capital": 105.2}, {}, {"unknown": 1})
            given = {"run": run, "name": pick(draw, "Calibrated: x", ""), "changes": changes, "orders": pick(draw, None, orders_of(draw), orders_of(draw, enough=False)),
                     "calibrated": {"rule": RULE, "values": {"capital": 105.2}}}
        return what, given

    def remakes():
        what = draw.choice(["remake", "remake", "remake", "remake_preview", "remaking", "stop_remaking", "newest_of"])
        if what == "remake":
            return what, pick(draw, {"stale": True}, {"runs": [some(done=True) for _ in range(draw.randrange(1, 4))]}, {"runs": []})
        return what, {"run": some()} if what == "newest_of" else {}

    def papers():
        what = draw.choice(["paper", "paper", "no_entry", "keep_since", "nothing_to", "report_since", "newest_report", "settle_reports", "settle_reports", "set_reference",
                            "set_reference", "reference", "stale_paper", "prune_paper"])
        owner = draw.choice(["live", RULE, OTHER_RULE])
        day = (date(2026, 10, 1) + timedelta(days=draw.randrange(0, 18))).isoformat()
        return what, {
            "paper": {"reports": draw.random() < 0.8}, "no_entry": {"day": day}, "keep_since": {"owner": owner, "day": day}, "nothing_to": {"owner": owner, "day": day},
            "report_since": {"owner": owner}, "newest_report": {"owner": owner}, "set_reference": {"run": some(done=True)}, "reference": {"run": some()},
            "prune_paper": {"days": draw.choice([0, 3, 5, 60]), "today": "2026-10-19", "keep": pick(draw, [], [RULE], ["live"])},
        }.get(what, {})

    def reads():
        what = draw.choice(["get", "get", "list", "list", "state", "line", "results", "sweep", "breakdowns", "breakdowns", "risks", "to_live", "judged", "judged", "chosen_in",
                            "identity", "twins", "decomposition", "decomposition", "offered", "kept", "storage", "turbo_model"])
        run = some(done=draw.random() < 0.8)
        return what, {
            "list": {"offset": draw.choice([0, 0, 1, 50]), "limit": draw.choice([200, 2]),
                     **pick(draw, {}, {}, {"made_by": "claude"}, {"experiment": EXPERIMENT}, {"script": CROSS_ID})},
            "line": {}, "offered": {"balance": pick(draw, None, 21.82)}, "storage": {}, "turbo_model": {},
            "results": {"run": run, "day": pick(draw, None, "2026-10-13"), "fate": pick(draw, None, "executed")},
            "risks": {"run": run, "short": draw.random() < 0.5}, "kept": {"run": run, "name": pick(draw, "research.json", "summary.json", "decomposition.json")},
        }.get(what, {"run": run})

    def changes():
        what = draw.choice(["update", "update", "favourites", "delete", "delete_many", "cancel", "cancel", "keep", "measure", "wait", "cannot_start", "file", "file",
                            "clear_answers", "prune_answers", "delete_former"])
        run = some()
        if what == "file":
            path, text = pick(
                draw, ("_signal_cache/2026-10-13/a.json", "x" * draw.randrange(1, 900)), ("_signal_cache/b.json", "x" * 300), ("_fetch/old.json", "{}"),
                ("20250101-120000-abcdef/summary.json", "{}"), (f"runs/{run}/request.json", pick(draw, None, "{")), (f"runs/{run}/settings.json", "{"),
                (f"runs/{run}/status.json", pick(draw, None, "[]")), (f"runs/{run}/output.log", "a\nb"))
            if path.startswith("runs/") and (run not in life.runs() or run in life.programs):
                return a_run()  # nobody takes a file away from a run while it is made
            return what, {"path": f"backtests/{path}", "text": text, "used": int(NOW) - draw.randrange(1000)}
        return what, {
            "update": {"run": run, "changes": pick(draw, {"name": " New "}, {"name": ""}, {"tags": ["x", "x"]}, {"favourite": True}, {"favourite": False}, {"name": "x" * 121}, {},
                                                   {"name": "Both", "tags": [], "favourite": True})},
            "favourites": {"runs": [some(), some()], "favourite": draw.random() < 0.7}, "delete_many": {"runs": [some(), some()]},
            "keep": {"run": run, "name": pick(draw, "propfirms.json", "autopsy.json", "days.json"), "content": {"version": 1, "x": 1.0}},
            "measure": pick(draw, {"from": "2026-10-13", "to": "2026-10-16"}, {"from": "2026-10-16", "to": "2026-10-13"}, {"from": "2026-07-13", "to": "2026-10-16"},
                            {"from": "2026-10-20", "to": "2026-10-21"}),
            "wait": {"seconds": draw.choice([1, 700])}, "cannot_start": {"why": pick(draw, None, "no such program")},
            "clear_answers": {}, "prune_answers": {}, "delete_former": {},
        }.get(what, {"run": run})

    yield tell.writes()
    yield a_run()
    for _ in range(steps):
        if draw.random() < 0.03:
            yield "stop", {}
            yield "start", {"code": pick(draw, life.code, "tomorrow")}
        yield draw.choices([a_run, ends, derived, remakes, papers, reads, changes], weights=[3, 8, 4, 3, 4, 5, 4])[0]()
    yield from tell.all()


@answers(RUNS, "lives", count=16)
def lives(draw, count):
    """Lives of the service made up as they go."""
    world = a_world()
    for _ in range(count):
        told = a_told(
            workers=draw.choice([1, 1, 1, 2, 3]), queued=draw.choice([3, 10, 50, 50]), kept=draw.choice([None, 1000, 0]), deaf=draw.random() < 0.1,
            data=draw.choice(["database", "files:<root>/recorded"]), kinds=pick(draw, None, {"digest": "digest-1"}, {"digest": "digest-2"}, {"digest": None},
                                                                               {"digest": "digest-1", "fails": "no such table"}))
        yield played(world, told, lambda life: a_plan(draw, life, 30))
