"""
A backtest with and without a rule of its own, from outside: exits in two parts, entries with a limit. The runs are really made, the page
and Claude say the same of them side by side, and a run with a rule WATA does not trade by is set beside none of its live trades.

The runs need Node 22 on the PATH and the runner built.
"""

import json

import pytest

from conformance.admin import runs
from conformance.admin.runs import RUNS
from conformance.admin.test_backtests import PERIOD, WEEK, crosses
from conformance.admin.test_endpoint import call, tokens  # noqa: F401 (the fixture)
from conformance.admin.test_sizes import ALIVE

SETTINGS = {"trade.config.capital_feed": {"enabled": True, "instruments": [{"epic": "US100", "label": "us100"}]}, "admin.mcp_enabled": True}

pytestmark = pytest.mark.skipif(not runs.runs_scripts(), reason="needs Node and the runner")


def made(place) -> None:
    runs.files(place)
    runs.recorded(place, WEEK)


@pytest.fixture(scope="module")
def told() -> dict[str, str]:
    return runs.told()


@pytest.fixture(scope="module")
def base(bench, told) -> str:
    named = call(bench, "exp_new", {"title": "Exits", "hypothesis": "A first part sold early gives less back.", "family": "exits", "motivated_by": [str(WEEK)]})["id"]
    asked = {**PERIOD, "source": crosses(told), "indice": "us100", "baseline": {"repetitions": 5, "seed": 3}, "changes": ALIVE, "name": "Crosses"}
    bench.own["exits"] = named
    bench.own["base"] = call(bench, "backtest_start", {"experiment_id": named, "request": asked})["id"]
    assert runs.ended(bench, "base") == ["done"]
    return bench.own["base"]


def twin(bench, name: str, body: dict, of: str = "<base>") -> dict:
    asked = bench.post(f"{RUNS}/{of}/twins", body, status=202).json()
    bench.own[name] = asked["id"]
    assert runs.ended(bench, name) == ["done"], name
    return bench.get(f"{RUNS}/<{name}>").json()


@pytest.fixture(scope="module")
def parted(bench, base) -> dict:
    return twin(bench, "parted", {"rule": "two_parts", "changes": {"first_target_percent": 0.3, "first_share_percent": 40}, "experiment": None})


@pytest.fixture(scope="module")
def limited(bench, base) -> dict:
    return twin(bench, "limited", {"rule": "limit", "changes": {"limit_percent": -0.2, "limit_wait_seconds": 20}, "experiment": None})


def test_what_is_refused(bench, told, base):
    for run, body, status, why in (
        ("<base>", {"rule": "two_parts", "changes": {}}, 422, "at which gain"), ("<base>", {"rule": "limit", "changes": {"limit_wait_seconds": 5}}, 422, "how far over"),
        ("<base>", {"rule": "both", "changes": {}}, 422, "two_parts or limit"), ("<base>", {"rule": "limit", "changes": {"capital": 5}}, 422, "capital is no setting"),
        ("<base>", {"rule": "two_parts", "changes": {"first_target_percent": 3, "first_share_percent": 0}}, 422, ""),
        (told["sweep"], {"rule": "limit", "changes": {"limit_percent": 0}}, 409, "Only a finished run"), (told["uncapped"], {"rule": "limit", "changes": {"limit_percent": 0}}, 409, ""),
        ("20200101-000000-abcdef", {"rule": "limit", "changes": {"limit_percent": 0}}, 404, "No such backtest"),
    ):
        said = bench.post(f"{RUNS}/{run}/twins", {"experiment": None, **body}, status=status).text
        assert why in said, (run, body, said)
    body = {**PERIOD, "source": crosses(told), "indice": "us100", "changes": {**ALIVE, "limit_reference": "ask"}}
    assert "how far over" in bench.post(RUNS, body, status=422).text
    around = bench.get(f"{RUNS}/<base>/twins").json()
    assert (around["of"], around["twins"], around["experiment"]["title"]) == (None, [], "Exits"), around
    assert [(one["rule"], one["on"], len(one["fields"])) for one in around["rules"]] == [("two_parts", False, 4), ("limit", False, 5)], around


def test_a_twin_in_two_parts(bench, base, parted):
    assert (parted["switched_of"], parted["own_rules"], parted["assumed"]) == (base, ["two_parts"], []), parted
    assert parted["name"] == "In two parts: Crosses" and parted["experiment"] == bench.own["exits"], "a try of the run's own experiment"
    tried = call(bench, "exp_get", {"experiment_id": bench.own["exits"]})
    assert tried["trials"] == 2, tried
    first, other = runs.left(bench, "base"), runs.left(bench, "parted")
    whole = first["settings.json"]["settings"]
    assert {name: value for name, value in other["settings.json"]["settings"].items() if name not in whole} == {"first_target_percent": 0.3, "first_share_percent": 40, "rest_stop": "price_paid"}
    assert not any(name.startswith(("first_", "rest_", "limit_")) for name in whole), "a rule that is off is written nowhere"
    sold = [trade for trade in other["trades.json"] if "parts" in trade]
    assert sold and not any("parts" in trade for trade in first["trades.json"])
    for trade in sold:
        parts = trade["parts"]
        assert sum(part["units"] for part in parts) == trade["units"] and parts[0]["units"] == max(1, int(trade["units"] * 0.4)), trade
        weighted = sum(part["units"] * part["performance_percent"] for part in parts) / trade["units"]
        assert abs(weighted - trade["performance_percent"]) < 0.02, trade
    assert len({bench.get(f"{RUNS}/<{name}>").json()["configuration"] for name in ("base", "parted")}) == 2


def test_side_by_side(bench, base, parted):
    beside = bench.get(f"{RUNS}/<base>/twins/<parted>").json()
    assert (beside["base"], beside["twin"], beside["rule"], beside["as"]) == (base, parted["id"], "two_parts", "on"), beside
    first, other = runs.left(bench, "base"), runs.left(bench, "parted")
    for side, run in (("without", first), ("with", other)):
        assert beside[side]["trades"] == len(run["trades.json"]) and beside[side]["total_percent"] == run["summary.json"]["figures"]["total_percent"], side
    trades = beside["trades"]
    assert trades["helped"]["trades"] + trades["cost"]["trades"] <= trades["in_two_parts"]["trades"] <= trades["both"]["trades"], trades
    assert sum(one["with"] is not None for one in beside["rows"]) == len(other["trades.json"]), "every trade is there once"
    assert sum(one["without"] is not None for one in beside["rows"]) == len(first["trades.json"])
    assert beside["days"]["days"] == len(beside["list"]) and beside["days"]["parted"] == sum(one["parted_at"] is not None for one in beside["list"])
    apart = beside["without_motivating"]
    assert apart["left_out"] == [str(WEEK)] and apart["days"]["days"] == beside["days"]["days"] - 1, apart
    assert bench.get(f"{RUNS}/<parted>/twins").json()["of"]["id"] == base
    bench.get(f"{RUNS}/<base>/twins/{bench.own['base']}", status=409)


def test_a_limit_and_what_it_left_out(bench, base, limited):
    assert limited["own_rules"] == ["limit"] and [one["id"] for one in limited["assumed"]] == ["limit_fill"], limited
    signals = runs.left(bench, "limited")["signals.json"]
    missed = [one for one in signals if one["rule"] == "limit_not_reached"]
    assert missed and all(one["fate"] == "failed" and one["limit"]["filled"] is None and one["reason"].startswith("Limit not reached: ") for one in missed), missed[:1]
    bought = [trade for trade in runs.left(bench, "limited")["trades.json"]]
    assert bought and all(trade["entry"]["price"] <= trade["entry"]["limit"]["price"] for trade in bought)
    beside = bench.get(f"{RUNS}/<base>/twins/<limited>").json()
    kept = beside["edge"]["horizons"][0]
    moved = {one["id"] for one in runs.left(bench, "limited")["edge.json"]["signals"] if one["move_bp"].get("1") is not None}
    counted = [len(moved & ids) for ids in ({trade["signal_id"] for trade in bought}, {one["id"] for one in missed})]
    assert (kept["kept"]["signals"], kept["left_out"]["signals"]) == tuple(counted) and all(counted), (kept, "one near a day's end has no move")
    assert beside["trades"]["left_out"]["trades"] <= len(missed) and beside["assumed"][0]["id"] == "limit_fill"


def test_both_rules_and_the_harsher_case(bench, base, limited):
    both = twin(bench, "both", {"rule": "two_parts", "changes": {"first_target_percent": 0.3}, "experiment": None}, of="<limited>")
    assert both["own_rules"] == ["two_parts", "limit"]
    assert bench.get(f"{RUNS}/<limited>/twins/<both>").json()["other_rule"] == "limit"
    harsher = twin(bench, "harsher", {"rule": "limit", "changes": {"limit_paid": "limit"}, "experiment": None}, of="<limited>")
    assert harsher["switched"]["as"] == "harsher"
    assert all(trade["entry"]["price"] == trade["entry"]["limit"]["price"] for trade in runs.left(bench, "harsher")["trades.json"])
    assert call(bench, "exp_get", {"experiment_id": bench.own["exits"]})["trials"] == 4, "paid at its limit, it chooses nothing"
    whole = twin(bench, "whole", {"rule": "limit", "changes": {}, "experiment": None}, of="<limited>")
    assert whole["switched"]["as"] == "off" and "own_rules" not in whole
    assert runs.left(bench, "whole")["trades.json"] == runs.left(bench, "base")["trades.json"], "without the rule it is the run it began with"
    assert whole["configuration"] == bench.get(f"{RUNS}/<base>").json()["configuration"]


def test_it_is_set_beside_none_of_the_live_trades(bench, base, parted):
    said = bench.post(f"{RUNS}/<parted>/reference", {}, status=409).json()["detail"]
    assert "WATA does not sell a position in two parts" in said, said
    projected = bench.get(f"{RUNS}/<parted>/projection").json()
    assert any("two parts" in note for note in projected.get("notes", [])) or not projected["usable"], projected


def test_claude_asks_for_them_and_reads_the_same(bench, base, parted, limited):
    shown = bench.get(f"{RUNS}/<base>/twins/<limited>").json()
    said = call(bench, "backtest_result", {"run_id": limited["id"], "part": "twin"})
    assert (said["base"], said["twin"], said["trades"], said["days"], said["edge"]) == (base, limited["id"], shown["trades"], shown["days"], shown["edge"]), said
    assert said["assumed"][0]["id"] == "limit_fill" and len(json.dumps(said)) < 32_000
    newest = call(bench, "backtest_result", {"run_id": base, "part": "twin"})
    assert newest["twin"] in {one["id"] for one in bench.get(f"{RUNS}/<base>/twins").json()["twins"]} and len(newest["twins"]) >= 2, newest
    asked = {"run_id": base, "kind": "two_parts", "experiment_id": bench.own["exits"]}
    assert "at which gain" in str(call(bench, "backtest_derive", asked, refused=True))
    made = call(bench, "backtest_derive", {**asked, "changes": {"first_target_percent": 0.5}})
    assert made["trials_recorded"] == 1, made
    bench.own["asked"] = made["id"]
    assert runs.ended(bench, "asked") == ["done"]
    trades = call(bench, "backtest_trades", {"run_id": parted["id"]})
    assert any("parts" in one for one in trades["items"]), trades
    assert any(one.get("limit") for one in call(bench, "backtest_signals", {"run_id": limited["id"], "fate": "failed"})["items"])
