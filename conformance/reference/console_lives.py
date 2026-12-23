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


