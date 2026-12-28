"""
What the console trades on paper by itself once the market is closed: the last days of the signals WATA received and of each
signal rule in shadow or live, then their reports, each run made by its own language's programs on made-up prices; and what it
does of them as it starts again.
"""

import collections
import datetime
import json
import os
import shutil
import time

import pytest

from conformance.admin import runs
from conformance.admin.runs import OWN, PAGES, RUNS
from conformance.admin.world import NOW, TODAY
from conformance.reference.console_evenings import FOURTH_RULE, THIRD_RULE, a_rule
from conformance.reference.console_runs import OTHER_RULE, RULE

SETTINGS = {
    "trade.config.capital_feed": {"enabled": True, "instruments": [{"epic": "US100", "label": "us100"}]},
    "webserver.app_secret": "one of the bench's own", "admin.backtests_max_queued": 100, **runs.CLOSED,
}
FIRST = TODAY - datetime.timedelta(days=5)


def ago(days: int) -> str:
    return (NOW - datetime.timedelta(days=days)).strftime("%Y-%m-%dT%H:%M:%SZ")


RULES = (
    a_rule(RULE, "Cross on R60", "shadow", ago(12), ago(12)),
    a_rule(OTHER_RULE, "Été d'hiver", "live", ago(20), ago(8)),
    a_rule(THIRD_RULE, "Off", "off", ago(20)),
    a_rule(FOURTH_RULE, "Of another index", "shadow", ago(20), indice="ger40"),
)


@pytest.fixture(scope="module", autouse=True)
def their_programs(programs) -> None:
    runs.programs_beside(programs)


def made(place) -> None:
    runs.scripts(place)
    runs.nothing_due(place)
    runs.recorded(place, FIRST, hour=runs.OPENS)


def _all_due(place) -> None:
    shutil.rmtree(os.path.join(place.folder, "var", "lib", "backtests", "paper"))
    runs.scripts(place, *RULES)


def _json(side, name: str) -> dict:
    with open(os.path.join(side.place.folder, "var", "lib", "backtests", "paper", name), encoding="utf-8") as file:
        return json.load(file)


def _over(side, reports: set[str]) -> bool:
    """Every report asked, the last of what a look asks for, and nothing left to make."""
    try:
        kept = _json(side, "reports.json")
    except FileNotFoundError:
        return False
    there = {owner for owner, one in kept.items() if one.get("runs") or one.get("nothing_to")}
    return reports <= there and runs.nothing_under_way(side)


def named(bench, reports=("live", RULE, OTHER_RULE), seconds: float = 180) -> list[str]:
    """Once all is made on both sides: each run by the name of its owner and its day, or its report."""
    end = time.monotonic() + seconds
    for side in bench.sides:
        while not _over(side, set(reports)):
            assert time.monotonic() < end, f"{side.name}\n{side.service.output()[-3000:]}"
            time.sleep(0.2)
        side.own.clear()
        for owner, days in _json(side, "index.json").items():
            side.own.update({f"{owner} {day}": run for day, run in days.items() if run})
        for owner, one in _json(side, "reports.json").items():
            side.own.update({f"{owner} report {number}": run for number, run in enumerate(one.get("runs") or [])})
    assert set(bench.python.own) == set(bench.go.own), (sorted(bench.python.own), sorted(bench.go.own))
    return sorted(bench.python.own)


@pytest.fixture(scope="module")
def looked(bench) -> list[str]:
    """The consoles start as the market is closed, with the days of all to trade: their first look."""
    runs.kinds_known(bench)
    runs.started_again(bench, SETTINGS, _all_due)
    return named(bench)


def test_what_a_look_asked_for(bench, looked):
    """The days due of each, a live rule's since it went live, and a report each: none of the rule that is off."""
    owners = collections.Counter(name.split()[0] for name in looked)
    assert set(owners) == {"live", RULE, OTHER_RULE} and owners[OTHER_RULE] > owners[RULE] > 2, owners
    runs.same_folder(bench, "paper")
    states, traded = collections.Counter(), 0
    for name in looked:
        left = runs.same_run(bench, name)
        states[left["status.json"]["state"]] += 1
        traded += len(left.get("trades.json") or [])
    # How many is the calendar's: some six for each of the five days that the US market was open on, none where it was closed, and
    # where it closed early, what the hour the tests begin leaves of them. One of the five at least was open.
    assert states["done"] == len(looked) and traded, (states, traded)


def test_the_pages(bench, looked):
    seen = collections.Counter()
    assert set(bench.get(f"{RUNS}/paper", own=OWN).json()["rules"]) >= {RULE, OTHER_RULE}
    bench.get(f"{RUNS}/paper/live", own=OWN)
    assert bench.get(RUNS, own=OWN).json()["items"] == []  # the list leaves them out
    for name in looked:
        pages = PAGES if "report" in name else ("", "/trades", "/signals", "/projection", "/to-live")
        runs.pages_of(bench, f"<{name}>", FIRST.isoformat(), seen, pages)
    assert seen["/breakdowns", 200] == 3 and seen["/to-live", 409] == len(looked), seen


def test_a_report_made_now(bench, looked):
    for owner in ("0a0a0a0a0a0a", THIRD_RULE, FOURTH_RULE, "x"):
        bench.ask("POST", f"{RUNS}/paper/{owner}/report")
    for owner in ("live", RULE):
        # Asked, or being made already: one's maker is quicker than its answer.
        answers = [side.ask("POST", f"{RUNS}/paper/{owner}/report") for side in bench.sides]
        assert [answer.status_code for answer in answers] == [202, 202], [answer.text[:300] for answer in answers]
        assert list(answers[0].json()) == list(answers[1].json())
    names = named(bench)
    assert f"{RULE} report 1" in names, names
    for owner in ("live", RULE):
        runs.same_run(bench, f"{owner} report 0")
    runs.same_folder(bench, "paper")


def test_as_they_start_again(bench, looked):
    """Days made with older code are made again, once nothing else waits; the older reports let go."""
    day = max(name.split()[1] for name in looked if name.startswith(RULE) and "report" not in name)
    older = [f"{owner} {day}" for owner in (RULE, OTHER_RULE, "live") if f"{owner} {day}" in looked]
    before = {}
    for side in bench.sides:
        for name in older:
            before[side.name, name] = side.own[name]
            path = os.path.join(side.place.folder, "var", "lib", "backtests", "runs", side.own[name], "summary.json")
            with open(path, encoding="utf-8") as file:
                summary = json.load(file)
            summary["made_with"].update(code="older", version="0.1.0")
            with open(path, "w", encoding="utf-8") as file:
                json.dump(summary, file)
    bench.get(f"{RUNS}/paper", own=OWN)
    bench.get(f"{RUNS}/paper/live", own=OWN)
    runs.started_again(bench, SETTINGS)
    end = time.monotonic() + 60
    for side in bench.sides:
        while any(_json(side, "index.json")[name.split()[0]][day] == before[side.name, name] for name in older):
            assert time.monotonic() < end, side.name
            time.sleep(0.2)
    names = named(bench)
    for side in bench.sides:
        there = os.listdir(os.path.join(side.place.folder, "var", "lib", "backtests", "runs"))
        assert not set(before.values()) & set(there), side.name
        assert len(there) == len(set(side.own.values())), side.name
    for name in names:
        runs.same_run(bench, name)
    runs.same_folder(bench, "paper")
    bench.get(f"{RUNS}/paper", own=OWN)
