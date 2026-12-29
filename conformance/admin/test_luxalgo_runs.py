"""LuxAlgo beside the backtests: the runs of a script taken from its Library, and a run set against funded challenges."""

import datetime
import json
import os

from conformance.admin import runs
from conformance.admin.runs import CROSS, OTHER_RULE, RULE, RUNS
from conformance.admin.test_luxalgo import environment  # noqa: F401 (the stand-in for LuxAlgo)
from conformance.admin.world import NOW

SETTINGS = {"admin.luxalgo_enabled": True, "webserver.app_secret": "one of the bench's own"}
SLUG, OTHER = "trend-ribbon-made-up", "momentum-pulse-made-up"  # two of the stand-in's


def made(place) -> None:
    runs.files(place)
    origin = {"provider": "luxalgo", "slug": SLUG, "name": "Trend Ribbon (made up)", "url": f"https://www.luxalgo.com/library/indicator/{SLUG}/",
              "chart_url": None, "licence": "CC BY-NC-SA 4.0", "owner": "LuxAlgo", "taken_at": "2026-10-12T09:00:00Z", "by": "operator"}
    with open(os.path.join(place.folder, "var", "lib", "admin", "ta", "origins.json"), "w", encoding="utf-8") as file:
        json.dump({"cccccccccccc": origin, runs.told()["crosses"]: {**origin, "slug": OTHER}}, file)
    # A day on paper is kept sixty days: that of the runs told was made too long ago.
    with open(os.path.join(place.folder, "var", "lib", "backtests", "paper", "index.json"), "w", encoding="utf-8") as file:
        json.dump({RULE: {(NOW.date() - datetime.timedelta(days=3)).isoformat(): runs.told()["on paper"]}}, file)


def test_an_indicator_says_what_its_scripts_made(bench):
    said = {one["slug"]: one for one in bench.get("/api/luxalgo/known").json()["items"]}
    assert set(said) == {SLUG, OTHER} and [one["id"] for one in said[OTHER]["scripts"]] == [runs.told()["crosses"]] and said[OTHER]["runs"] == 0, said
    assert said[SLUG]["runs"] > 10 and [rule["id"] for rule in said[SLUG]["rules"]] == [RULE, OTHER_RULE], said
    whole = bench.get(f"/api/luxalgo/indicators/{SLUG}").json()["known"]
    assert len(whole["runs"]) + whole["more_runs"] == said[SLUG]["runs"], whole
    ids = [run["id"] for run in whole["runs"]]
    assert ids == sorted(ids, reverse=True) and {run["script_id"] for run in whole["runs"]} == {CROSS} and any(run["headline"] for run in whole["runs"]), whole
    paper = {rule["id"]: rule["paper"] for rule in whole["rules"]}
    assert (paper[RULE]["days"], paper[OTHER_RULE]["days"]) == (1, 0), paper
    assert bench.get(f"/api/luxalgo/indicators/{OTHER}").json()["known"]["runs"] == []


def test_a_run_is_set_against_funded_challenges(bench):
    """Ten trades at least: each run says whether it has them, and the ones without results nothing."""
    told = runs.told()
    for name, status, why in (
        ("idea", 422, "takes 10 trades at least: this run made 6"), ("chosen", 422, "takes 10 trades at least"), ("sweep", 422, "takes 10 trades at least"),
        ("killed", 409, "has no results yet"), ("cancelled", 409, "has no results yet"), ("damaged", 409, "has no results yet"), ("replaced", 404, "No such backtest"),
    ):
        path = f"{RUNS}/{told[name]}/propfirms"
        said = bench.post(path, {}, status=status).json()["detail"]
        assert why in said, (name, said)
        page = bench.get(path, status=200 if status == 422 else status).json()
        assert why in (page["refused"] if status == 422 else page["detail"]), (name, page)
    assert not [name for name, _ in bench.luxalgo.called if name.startswith("propfirms")]
    run = told["noise"]
    path = f"{RUNS}/{run}/propfirms"
    series = bench.get(path).json()["figures"]["r_series"]
    trades = bench.get(f"{RUNS}/{run}/trades").json()["items"]
    # Each trade's result over the stop of the run, 15 %.
    assert len(series) == 10 and sorted(round(one["performance_percent"] / 15, 4) for one in trades) == sorted(series), (series, trades)
    for body, status in (
        ({}, 200), ({"risk_percent": 1.25, "product_type": "cfd"}, 200), ({"account_min": 25000, "account_max": 100000}, 200), ({"risk_percent": 0}, 422),
        ({"risk_percent": 9}, 422), ({"product_type": "stocks"}, 422), ({"account_min": 1}, 422),
    ):
        bench.post(path, body, status=status)
    bench.ask("POST", path, status=422)
    asked = [said for name, said in bench.luxalgo.called if name == "propfirms_validate_strategy"]
    assert [(one["riskValue"], one["productType"], one.get("accountSizeMin")) for one in asked] == [(0.5, "futures", None), (1.25, "cfd", None), (0.5, "futures", 25000)], asked
    # Those figures alone leave: no id, no name, nothing of the account.
    assert {key for one in asked for key in one} == {"rSeries", "tradesPerDay", "riskMode", "riskValue", "productType", "minPassPerAttempt", "accountSizeMin", "accountSizeMax", "context"}
    assert all(one["rSeries"] == series for one in asked)
    kept = runs.folder(bench, f"runs/{run}")["propfirms.json"]
    assert kept == bench.get(path).json()["kept"] and kept["asked"]["accountSizeMax"] == 100000 and "r_series" not in json.dumps(kept), kept
