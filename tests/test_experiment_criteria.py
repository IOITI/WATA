"""
The figures an experiment's criteria bound (``figure_of`` of src/admin/run_verdict.py), read from what the backtest's
own command writes: 22 recorded days, a run, a sweep, and a run made from each of its combinations.

A summary made up in a test says where the test thinks a figure is: one held the Sharpe ratio beside the figures and
not among them, and until v0.114.1 a criterion on it, or on the days held out, was never measured on any run.
"""

import asyncio
import json
from datetime import date, datetime, timedelta, timezone

import pytest

from src.admin.mcp_server.facade import ConfigFacts, ReadQueries, ResearchServices
from src.admin.mcp_server.limits import McpLimits
from src.admin.processes import DONE
from src.admin.run_verdict import CHOICE_FIGURES, CRITERIA_FIGURES, chosen_cell, figure_of
from src.admin.ta_rules import RuleStore
from src.admin.ta_scripts import ScriptStore
from src.backtest import run as backtest_run
from tests.test_admin_backtests import NOW, folder_of, service
from tests.test_mcp_tools_read import Calls, FakeQueries, answer
from tests.test_ta_replay import index_rows, write_rows

# 22 weekdays from Tuesday 13 October 2026: enough for a Sharpe ratio (20), and for a sweep's best to be deflated on
# the 20 left once two are held out.
DAYS = [day for day in (date(2026, 10, 13) + timedelta(days=number) for number in range(30)) if day.weekday() < 5]
STOPS = [-20, -2]


def level_of(number: int, share: float) -> float:
    """
    The index ``share`` of the way through a day's hour. Up on most days and sharply down on one in four, where the
    tighter stop is worth having; the last two, held out, dip before they rise, which only the wide one sits through.
    """
    if number >= len(DAYS) - 2:
        return 25_000 + (-200 * share if share < 0.15 else -30 + 110 * (share - 0.15))
    return 25_000 + (-90 if number % 4 == 0 else 20 + number) * share


def recorded_day(day: date, number: int) -> list[dict]:
    """An hour of the index and of one turbo on it, long."""
    rows = []
    index = index_rows(day, 7, 8)
    for place, row in enumerate(index):
        level = level_of(number, place / len(index))
        price = round((level - 24_500) / 100, 2)
        rows.append({**row, "bid_open": level, "bid_high": level + 1, "bid_low": level - 1, "bid_close": level})
        rows.append({
            **row, "uic": 40_000_011, "asset_type": "WarrantOpenEndKnockOut", "symbol": "T11", "role": "turbo",
            "description": "Turbo long 24500", "direction": "long", "barrier": 24_500, "issuer": "SG", "instrument_id": 11,
            **{f"bid_{part}": price for part in ("open", "high", "low", "close")},
            **{f"ask_{part}": price + 0.01 for part in ("open", "high", "low", "close")},
        })
    return rows


def signals_of(day: date) -> list[dict]:
    """Two longs, each closed before the next, as the journal keeps them."""
    def said(minute: int, late: int) -> str:
        moment = datetime(day.year, day.month, day.day, 7, minute, late, tzinfo=timezone.utc)
        return moment.strftime("%Y-%m-%dT%H:%M:%SZ")

    return [{"signal_uuid": f"{day}-{minute}", "action": action, "indice": "us100", "confidence": 0.9,
             "signal_timestamp": said(minute, 0), "received_timestamp": said(minute, 1), "decided_at": said(minute, 2),
             "outcome": "executed", "reason": None}
            for minute, action in ((2, "long"), (25, "close-position"), (30, "long"), (55, "close-position"))]


class Made:
    """The admin's backtest service over runs the backtest's command really made, all of one experiment."""

    def __init__(self, folder):
        self.folder = folder
        write_rows(str(folder / "recorded" / "saxo" / "recorded.csv.gz"),
                   [row for number, day in enumerate(DAYS) for row in recorded_day(day, number)])
        self.config = folder / "config.json"
        with open("etc/config_example.json", encoding="utf-8") as example:
            self.config.write_text(example.read())
        self.scripts = ScriptStore(str(folder / "ta"))
        self.service = service(folder, self.scripts, str(self.config))
        self.journal = self.service.journal
        self.experiment = self.journal.new("Stops", "A tighter stop holds", "stops", made_by="claude")["experiment"]
        self.run = self.asked({"baseline": {"repetitions": 5, "seed": 1}}, trials=1)
        self.sweep = self.asked({"sweep": {
            "axes": [{"kind": "setting", "name": "stoploss_percent", "values": STOPS}], "held_out": 0.1,
            "walk_forward": {"train_days": 8, "test_days": 4}}}, trials=2)
        self.cells = [self.made(lambda cell=cell: self.service.run_cell(
            self.sweep, cell, made_by="claude", experiment=self.experiment), trials=0) for cell in range(len(STOPS))]

    def asked(self, extra: dict, trials: int) -> str:
        body = {
            "from": DAYS[0].isoformat(), "to": DAYS[-1].isoformat(), "indice": "us100", "source": {"kind": "journal"},
            "chart": {"asset": {"provider": "saxo", "key": "1"}, "side": "bid", "bars": {"type": "time", "timeframe": "1"}},
            # Nothing of the day stops its two trades, whatever the first one made.
            "changes": {"day_profit_target": 50, "no_entry_above_day_profit": 50, "cooldown_after_loss_minutes": 0,
                        "trailing_enabled": False, "time_scaling_enabled": False, "confidence_enabled": False,
                        "funds_percent": 95, "capital": 10_000, "stoploss_percent": STOPS[1]},
            **extra,
        }
        journal = [signal for day in DAYS for signal in signals_of(day)]
        return self.made(lambda: self.service.create(body, journal=journal, made_by="claude", experiment=self.experiment),
                         trials=trials)

    def made(self, ask, trials: int) -> str:
        """A run asked of the service, then made by the command the service launches."""
        async def asking():
            return ask()

        run = asyncio.run(asking())
        self.journal.record_run(self.experiment, run["id"], kind=run["kind"], trials=trials)
        folder = folder_of(self.folder, run["id"])
        request = json.loads((folder / "request.json").read_text())
        if request.get("from_sweep"):
            # Its hundred runs at random entries are not what is read here.
            (folder / "request.json").write_text(json.dumps({**request, "baseline": {"repetitions": 0, "seed": 1}}))
        assert backtest_run.main(["--run", str(folder), "--data", f"files:{self.folder / 'recorded'}",
                                  "--prices", str(self.folder / "prices")]) == 0
        (folder / "status.json").write_text(json.dumps({"state": DONE}))
        return run["id"]

    def whole(self, run_id: str) -> dict:
        """A run as a conclusion reads its criteria on it (``exp_conclude``)."""
        return {**self.service.get(run_id), "research": self.service.research(run_id),
                "chosen_in": self.service.chosen_in(run_id)}

    def figures(self, run_id: str) -> dict:
        whole = self.whole(run_id)
        found = {figure: figure_of(figure, whole) for figure in CRITERIA_FIGURES}
        return {figure: value for figure, value in found.items() if value is not None}


@pytest.fixture(scope="module")
def made(tmp_path_factory) -> Made:
    return Made(tmp_path_factory.mktemp("criteria"))


def test_a_run_has_every_figure_but_those_of_a_choice(made):
    figures = made.figures(made.run)

    assert set(figures) == set(CRITERIA_FIGURES) - set(CHOICE_FIGURES)
    summary = made.service.get(made.run)["summary"]
    # Among its risk figures, given from 20 days.
    assert figures["sharpe"] == summary["figures"]["risk"]["sharpe"] and figures["days"] == len(DAYS) == 22
    assert figures["trades"] == summary["figures"]["trades"] == 44


def test_a_sweep_has_those_of_the_choice_it_makes(made):
    figures = made.figures(made.sweep)

    assert set(figures) == set(CHOICE_FIGURES)
    grid = made.service.get(made.sweep)["headline"]["grid"]
    # The second stop is the best of the first 20 days: what it made on the two others, where the first did better.
    assert chosen_cell(grid) == 1 and grid["held_out_from"] == DAYS[-2].isoformat()
    assert figures["held_out_percent"] == grid["cells"][1]["held_out"]["total_percent"]
    assert figures["held_out_percent"] < grid["cells"][0]["held_out"]["total_percent"]
    assert figures["walk_forward_percent"] == made.service.get(made.sweep)["summary"]["walk_forward"]["total_percent"]


def test_a_run_made_from_a_combination_is_held_to_the_days_its_sweep_held_out(made):
    # What a kept conclusion names: a forward check takes a run of one combination, never a sweep.
    grid = made.service.get(made.sweep)["headline"]["grid"]
    sweep = made.figures(made.sweep)
    others, best = (made.figures(run_id) for run_id in made.cells)

    # Its own results on those days, which are the combination's in the sweep.
    assert [figures["held_out_percent"] for figures in (others, best)] == [
        cell["held_out"]["total_percent"] for cell in grid["cells"]]
    for name in ("walk_forward_percent", "pbo"):
        assert others[name] == best[name] == sweep[name], name
    # Measured on the sweep's best alone: another combination's is not known.
    assert best["deflated_sharpe"] == sweep["deflated_sharpe"] and "deflated_sharpe" not in others
    assert best["sharpe"] and others["sharpe"] and best["sharpe"] != others["sharpe"]


def test_a_conclusion_says_whether_each_criterion_was_met(made):
    research = ResearchServices(
        version="9.9.9", timezone="Europe/Paris", limits=McpLimits(), calls=Calls(), tokens=None,
        config=ConfigFacts(str(made.config)), journal=made.journal, backtests_path=str(made.folder / "backtests"),
        backtests=made.service, scripts=made.scripts, rules=RuleStore(made.scripts), queries=ReadQueries(FakeQueries()),
        clock=lambda: NOW,
    )
    opened = answer(research, "exp_new", {
        "title": "Stops, again", "hypothesis": "A tighter stop holds on days it was not chosen on", "family": "stops",
        "criteria": [{"figure": "sharpe", "bound": "at_least", "value": 1},
                     {"figure": "held_out_percent", "bound": "at_least", "value": 0},
                     # The other combination would meet this one: it made more on those days.
                     {"figure": "held_out_percent", "bound": "at_least", "value": 20},
                     {"figure": "pbo", "bound": "at_most", "value": 0.5}],
    })["id"]
    candidate = made.cells[1]
    made.journal.record_run(opened, candidate, kind="run", trials=0)

    concluded = answer(research, "exp_conclude", {"experiment_id": opened, "verdict": "kept", "notes": "On 22 days",
                                                  "candidate": candidate})

    figures = made.figures(candidate)
    said = [(criterion["figure"], criterion["met"]) for criterion in concluded["checks"]["criteria"]]
    assert said == [("sharpe", True), ("held_out_percent", True), ("held_out_percent", False), ("pbo", True)]
    assert [criterion["figure_value"] for criterion in concluded["checks"]["criteria"]] == [
        pytest.approx(figures[name], rel=1e-4) for name in ("sharpe", "held_out_percent", "held_out_percent", "pbo")]
    # Kept with the conclusion, as the journal gives it later.
    assert answer(research, "exp_get", {"experiment_id": opened})["checks"]["criteria"] == concluded["checks"]["criteria"]
