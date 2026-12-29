"""
A backtest on bars of other sizes, from outside: what each would cost before it is run, the runs really made, what the page and Claude
say of them side by side, and what is refused.

The runs need Node 22 on the PATH and the runner built.
"""

import datetime
import gzip
import json
import os

import pytest

from conformance.admin import runs
from conformance.admin.runs import RUNS
from conformance.admin.test_backtests import CHART, LAST, PERIOD, WEEK, crosses
from conformance.admin.test_endpoint import call, tokens  # noqa: F401 (the fixture)

SETTINGS = {
    "trade.config.capital_feed": {"enabled": True, "instruments": [{"epic": "US100", "label": "us100"}]},
    "admin.mcp_enabled": True,
}
ALIVE = {"capital": 1000, "trading_start_hour": 0, "trading_end_hour": 24, "max_signal_age_seconds": 3600, "turbo_min_price": 0.5, "min_confidence": 0, "max_trades_per_day": 0}

pytestmark = pytest.mark.skipif(not runs.runs_scripts(), reason="needs Node and the runner")


def made(place) -> None:
    runs.files(place)
    runs.recorded(place, WEEK)
    # Every quote of the days recorded: the highest price of ten seconds came 4 s after they began, the lowest 6 s after.
    folder = f"{place.folder}/var/lib/price_history/capital/quotes/us100"
    os.makedirs(folder, exist_ok=True)
    days: dict[str, list[str]] = {}
    for row in place.sql("""SELECT ts, bid_high, bid_low FROM capital_bar_10s JOIN capital_instrument ON id = instrument_id WHERE epic = 'US100' ORDER BY ts"""):
        for after, price in ((4, row["bid_high"]), (6, row["bid_low"])):
            at = int((row["ts"] + datetime.timedelta(seconds=after)).timestamp() * 1000)
            days.setdefault(str(row["ts"].astimezone(datetime.UTC).date()), []).append(f"{at},{at},{price},{price + 1}")
    for day in (WEEK + datetime.timedelta(days=n) for n in range(-1, 7)):
        with gzip.open(f"{folder}/{day}.csv.gz", "wt", encoding="utf-8") as file:
            file.write("\n".join(["rx_ms,t_ms,bid,ask", *days.get(str(day), [])]) + "\n")


@pytest.fixture(scope="module")
def told() -> dict[str, str]:
    return runs.told()


def ranged(told, ticks: int) -> dict:
    return crosses(told, bars={"type": "range", "ticks": ticks})


@pytest.fixture(scope="module")
def base(bench, told) -> str:
    """A run on range bars, of no experiment."""
    bars = {"type": "range", "ticks": 60}
    runs.asked(bench, "base", RUNS, {**PERIOD, "source": ranged(told, 60), "indice": "us100", "baseline": {"repetitions": 5, "seed": 3}, "changes": ALIVE, "name": "Crosses"})
    assert runs.ended(bench, "base") == ["done"]
    assert bench.get(f"{RUNS}/<base>").json()["request"]["chart"]["bars"] == bars
    return bench.own["base"]


def sizes_of(bench, run: str = "<base>") -> dict:
    return bench.get(f"{RUNS}/{run}/sizes").json()


def test_what_each_size_would_cost(bench, base):
    alone = sizes_of(bench)
    assert (alone["base"], [one["label"] for one in alone["sizes"]], alone["compared"]) == (base, ["R60"], None), alone
    offered = bench.get(f"{RUNS}/<base>/sizes/offer").json()
    assert [one["label"] for one in offered["sizes"]] == ["R60", "R30", "R45", "R90", "R120"] and offered["refused"] is None, offered
    counted = {one["label"]: one["counted"] for one in offered["sizes"]}
    a_day = [counted[f"R{ticks}"]["bars_a_day"] for ticks in (30, 45, 60, 90, 120)]
    assert a_day == sorted(a_day, reverse=True) and a_day[0] > 2 * a_day[2] > 0, "smaller ranges make more bars"
    assert all(4 <= one["wait_seconds"] <= 6 for one in counted.values()), f"the quotes were kept: {counted}"
    assert all(one["seconds"] is not None for one in offered["sizes"]), offered
    named = bench.get(f"{RUNS}/<base>/sizes/offer?sizes=R1,30S").json()["sizes"]
    assert [one["label"] for one in named] == ["R60", "R1", "30S"], named
    assert "more than 40,000 bars of R1" in named[1]["counted"]["refused"], named[1]
    assert named[2]["counted"]["wait_seconds"] is None, "a bar of time waits for nothing"


def test_what_is_refused(bench, told, base):
    for run, sizes, status, why in (
        ("<base>", [], 422, "Name the sizes"), ("<base>", ["R0"], 422, "R0 is no bar size"), ("<base>", ["thirty"], 422, "thirty is no bar size"),
        ("<base>", ["R60"], 409, "R60 is there already"), ("<base>", ["R1"], 409, "R1: "), ("<base>", ["R10", "R20", "R30", "R40", "R50", "R70"], 422, ""),
        (told["journal"], ["R30"], 409, "Only a"), (told["sweep"], ["R30"], 409, "Only a finished run of one combination"), (told["stress"], ["R30"], 409, "Only a finished run"),
        (told["uncapped"], ["R30"], 409, ""), ("20200101-000000-abcdef", ["R30"], 404, "No such backtest"),
    ):
        said = bench.post(f"{RUNS}/{run}/sizes", {"sizes": sizes}, status=status).text
        assert why in said, (run, sizes, said)
    for run, status in (("20200101-000000-abcdef", 404), (told["journal"], 409)):
        bench.get(f"{RUNS}/{run}/sizes", status=status)
        bench.get(f"{RUNS}/{run}/sizes/offer", status=status)
    over = call(bench, "exp_new", {"title": "Over", "hypothesis": "It is over.", "family": "over"})["id"]
    call(bench, "exp_conclude", {"experiment_id": over, "verdict": "rejected", "notes": "It was."})
    for experiment, status, why in (("nothere", 404, "No experiment"), (over, 409, "is concluded")):
        assert why in bench.post(f"{RUNS}/<base>/sizes", {"sizes": ["R30"], "experiment": experiment}, status=status).text
    assert len(sizes_of(bench)["sizes"]) == 1, "nothing was made"


@pytest.fixture(scope="module")
def family(bench, base) -> dict:
    """The same run on four other sizes, once all are over: tries of the experiment that the operator named."""
    named = call(bench, "exp_new", {"title": "Bars", "hypothesis": "Another size loses less.", "family": "bars"})["id"]
    asked = bench.post(f"{RUNS}/<base>/sizes", {"sizes": ["R40", "R90", "1", "5"], "experiment": named}, status=202).json()["runs"]
    assert {run["experiment"] for run in asked} == {named}
    tried = next(one for one in bench.get("/api/research/experiments").json()["experiments"] if one["id"] == named)
    assert (tried["trials"], len(tried["runs"])) == (4, 4), tried
    for name, run in zip(("R40", "R90", "1", "5"), asked, strict=True):
        bench.own[name] = run["id"]
    assert set(runs.ended(bench, "R40", "R90", "1", "5")) == {"done"}
    return sizes_of(bench)


def test_the_same_run_on_other_bars(bench, base, family):
    first, other = runs.left(bench, "base"), runs.left(bench, "R40")
    for file in ("settings.json", *(name for name in first if name.startswith("sources/"))):
        assert first[file] == other[file], file
    assert other["request.json"]["baseline"] == first["request.json"]["baseline"]
    assert {**other["request.json"]["source"]["rule"], "bars": None} == {**first["request.json"]["source"]["rule"], "bars": None}
    its = {name: bench.get(f"{RUNS}/<{name}>").json() for name in ("base", "R40", "R90", "1")}
    assert len({run["configuration"] for run in its.values()}) == 4, "each is a configuration of its own"
    assert its["R40"]["sizes_of"] == base and "sizes_of" not in its["base"], its["R40"]


def test_side_by_side(bench, base, family):
    assert [one["label"] for one in family["sizes"]] == ["R40", "R60", "R90", "1", "5"] and family["held"] == 5, family
    assert family["experiment"]["title"] == "Bars", "tries of the experiment named, though the run they are made from has none"
    for one in family["sizes"]:
        run = bench.get(f"{RUNS}/{one['run']['id']}").json()
        figures = one["figures"]
        assert figures["total_percent"] == run["summary"]["figures"]["total_percent"], one["label"]
        assert figures["trades"] == len(runs.left(bench, run["id"])["trades.json"]), one["label"]
        assert one["counted"]["bars_a_day"] > 0 and one["judged"]["verdict"]["sentence"]
    compared = family["compared"]
    assert [one["label"] for one in compared["sizes"]] == ["R40", "R60", "R90", "1", "5"]
    assert compared["days"] == len(compared["by_day"]) and all(len(day["values"]) == 5 for day in compared["by_day"])
    assert compared["sizes"][1]["same_trades"] is None and compared["sizes"][0]["same_trades"]["within_seconds"] == 300
    assert compared["sizes"][4]["same_trades"]["within_seconds"] == 600, "two bars of five minutes"
    # Ranges by themselves, lengths of time by themselves.
    assert [(one["bars"], one["of"]) for one in compared["choices"]] in ([("range", 3), ("time", 2)], []), compared["choices"]
    assert [one["label"] for one in sizes_of(bench, "<R90>")["sizes"] if one["base"]] == ["R60"], "the same from any of them"
    bench.post(f"{RUNS}/<R90>/sizes", {"sizes": ["R40"]}, status=409)
    bench.post(f"{RUNS}/<R90>/sizes", {"sizes": ["R45", "R30"]}, status=409)


def test_claude_reads_and_asks_for_them(bench, base, family):
    said = call(bench, "backtest_result", {"run_id": base, "part": "sizes"})
    assert [one["bars"] for one in said["sizes"]] == ["R40", "R60", "R90", "1", "5"], said
    for one, shown in zip(said["sizes"], family["sizes"], strict=True):
        assert (one["run"], one["figures"]["total_percent"], one["figures"]["trades"]) == (shown["run"]["id"], shown["figures"]["total_percent"], shown["figures"]["trades"]), one
    assert "by_day" not in said["compared"] and len(json.dumps(said)) < 32_000
    opened = call(bench, "exp_new", {"title": "Smaller bars", "hypothesis": "They lose less.", "family": "bar sizes", "new_family": True})
    asked = {"run_id": base, "kind": "bar_sizes", "experiment_id": opened["id"]}
    assert "Name the sizes" in str(call(bench, "backtest_derive", asked, refused=True))
    assert "6 sizes at most" in str(call(bench, "backtest_derive", {**asked, "sizes": ["R30", "R45"]}, refused=True))
    made = call(bench, "backtest_derive", {**asked, "sizes": ["R120"]})
    assert (len(made["runs"]), made["trials_recorded"], made["family_trials"]) == (1, 1, 1), made
    bench.own["R120"] = made["runs"][0]["id"]
    assert runs.ended(bench, "R120") == ["done"]
    assert sizes_of(bench)["held"] == 6


def test_the_days_of_the_lock_box_choose_nothing(bench, told, base):
    call(bench, "lockbox_set", {"start_day": str(LAST)})
    bench.ask("DELETE", f"{RUNS}/<R40>", status=204)
    refused = bench.post(f"{RUNS}/<base>/sizes", {"sizes": ["R40"]}, status=409).json()["detail"]
    assert "lock box" in refused, refused
    assert "lock box" in bench.get(f"{RUNS}/<base>/sizes/offer").json()["refused"]
    assert CHART["bars"]["type"] == "time"
