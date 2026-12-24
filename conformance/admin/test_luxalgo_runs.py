"""LuxAlgo beside the backtests: the runs of a script taken from its Library, and a run set against funded challenges."""

import collections
import datetime
import json
import os

import pytest

from conformance.admin import compare, runs
from conformance.admin.runs import RUNS
from conformance.admin.test_luxalgo import FAKES, closed, environment  # noqa: F401 (the stand-in for LuxAlgo, and its end)
from conformance.admin.world import NOW
from conformance.reference.console_runs import RULE

SETTINGS = {"admin.luxalgo_enabled": True, "webserver.app_secret": "one of the bench's own"}
SLUG, OTHER = "trend-ribbon-made-up", "momentum-pulse-made-up"  # two of the stand-in's
SENT = (
    {}, {"risk_percent": 1.25, "product_type": "cfd"}, {"account_min": 25000, "account_max": 100000}, {"risk_percent": 0},
    {"risk_percent": 9}, {"product_type": "stocks"}, {"account_min": 1}, {"account_min": 100000, "account_max": 25000}, None,
)


def made(place) -> None:
    runs.files(place)
    origin = {"provider": "luxalgo", "slug": SLUG, "name": "Trend Ribbon (made up)", "url": f"https://www.luxalgo.com/library/indicator/{SLUG}/",
              "chart_url": None, "licence": "CC BY-NC-SA 4.0", "owner": "LuxAlgo", "taken_at": "2026-10-12T09:00:00Z", "by": "operator"}
    with open(os.path.join(place.folder, "var", "lib", "admin", "ta", "origins.json"), "w", encoding="utf-8") as file:
        json.dump({"cccccccccccc": origin, runs.told()[1]["crosses"]: {**origin, "slug": OTHER}}, file)
    # A day on paper is kept sixty days: that of the runs told was made too long ago.
    with open(os.path.join(place.folder, "var", "lib", "backtests", "paper", "index.json"), "w", encoding="utf-8") as file:
        json.dump({RULE: {(NOW.date() - datetime.timedelta(days=3)).isoformat(): runs.told()[1]["on paper"]}}, file)


@pytest.fixture(scope="module")
def ids() -> list[str]:
    folder = os.path.join(runs.told()[0], "backtests", "runs")
    return sorted(one for one in os.listdir(folder) if not one.startswith("."))


def test_an_indicator_says_what_its_scripts_made(bench):
    said = {one["slug"]: one for one in bench.get("/api/luxalgo/known", own=runs.OWN).json()["items"]}
    assert said[SLUG]["runs"] > 10 and said[SLUG]["rules"] and said[OTHER]["scripts"] and not said[OTHER]["runs"], said
    answers = {side: compare.read(side.ask("GET", f"/api/luxalgo/indicators/{SLUG}").text) for side in bench.sides}
    whole = answers[bench.python]["known"]
    assert whole["more_runs"] and any(run["headline"] for run in whole["runs"]) and any(rule["paper"]["days"] != "0" for rule in whole["rules"]), whole
    # None of its days on paper says whether it is outside its range: Python says that none is, the Go nothing (docs/go-port/README.md).
    for side, answer in answers.items():
        outside = {rule["paper"].pop("outside") for rule in answer["known"]["rules"] if rule["paper"]["days"] != "0"}
        assert outside == {"0" if side.name == "python" or side.front else None}, side.name
    assert not compare.differences(*answers.values(), own=runs.OWN)
    bench.get(f"/api/luxalgo/indicators/{OTHER}", own=runs.OWN)


def test_a_run_is_set_against_funded_challenges(bench, ids):
    answers = collections.defaultdict(list)

    def ask(id: str, body) -> None:
        answers[bench.ask("POST", f"{RUNS}/{id}/propfirms", own=("asked_at",), **({} if body is None else {"json": body})).status_code].append(id)
        bench.get(f"{RUNS}/{id}/propfirms", status=None, own=("asked_at",))

    for id in (*ids, "20260101-000000-abcdef"):  # the last is no run
        ask(id, {})
    checked = answers[200][:]
    for body in SENT:
        ask(checked[0], body)
    assert set(answers) == {200, 404, 409, 422} and len(answers[200]) > len(checked), answers
    for id in checked:
        kept = runs.same_folder(bench, f"runs/{id}")["propfirms.json"]
        assert kept["asked"] and "r_series" not in json.dumps(kept["figures"])
    python, go = ([asked for name, asked in FAKES[side].called if name.startswith("propfirms")] for side in ("python", "go"))
    assert python == go and python[0]["rSeries"], (python, go)
