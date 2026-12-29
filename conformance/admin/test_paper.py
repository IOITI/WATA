"""
What the console trades on paper by itself once the market is closed: the last days of the signals WATA received and of each
signal rule in shadow or live, then their reports, each run made by WATA's own programs on made-up prices; and what it does of
them as it starts again.
"""

import collections
import datetime
import json
import os
import shutil

import pytest

from conformance.admin import runs
from conformance.admin.runs import FOURTH_RULE, OTHER_RULE, PAGES, RULE, RUNS, THIRD_RULE, a_rule
from conformance.admin.world import TODAY
from conformance.harness import until

SETTINGS = {
    "trade.config.capital_feed": {"enabled": True, "instruments": [{"epic": "US100", "label": "us100"}]},
    "webserver.app_secret": "one of the bench's own", "admin.backtests_max_queued": 100, **runs.CLOSED,
}
FIRST = TODAY - datetime.timedelta(days=5)


def ago(days: int) -> str:
    """Noon, some days ago: one day whichever the zone."""
    return f"{TODAY - datetime.timedelta(days=days)}T12:00:00Z"


RULES = (
    a_rule(RULE, "Cross on R60", "shadow", ago(12), ago(12)),
    a_rule(OTHER_RULE, "Été d'hiver", "live", ago(20), ago(8)),
    a_rule(THIRD_RULE, "Off", "off", ago(20)),
    a_rule(FOURTH_RULE, "Of another index", "shadow", ago(20), indice="ger40"),
)


def made(place) -> None:
    runs.scripts(place)
    runs.nothing_due(place)
    runs.recorded(place, FIRST, hour=runs.OPENS)


def _all_due(place) -> None:
    shutil.rmtree(os.path.join(place.folder, "var", "lib", "backtests", "paper"))
    runs.scripts(place, *RULES)


def weekdays(back: int) -> list[str]:
    """Those from some days ago to yesterday."""
    days = (TODAY - datetime.timedelta(days=ago) for ago in range(back, 0, -1))
    return [day.isoformat() for day in days if day.weekday() < 5]


def _over(bench, reports: set[str]) -> bool:
    """Every report asked, the last of what a look asks for, and nothing left to make."""
    kept = runs.folder(bench, "paper").get("reports.json", {})
    there = {owner for owner, one in kept.items() if one.get("runs") or one.get("nothing_to")}
    return reports <= there and runs.nothing_under_way(bench)


def named(bench, reports=("live", RULE, OTHER_RULE), seconds: float = 180) -> list[str]:
    """Once all is made: each run by the name of its owner and its day, or its report."""
    until(lambda: _over(bench, set(reports)), seconds, every=0.2)
    bench.own.clear()
    paper = runs.folder(bench, "paper")
    for owner, days in paper["index.json"].items():
        bench.own.update({f"{owner} {day}": run for day, run in days.items() if run})
    for owner, one in paper["reports.json"].items():
        bench.own.update({f"{owner} report {number}": run for number, run in enumerate(one.get("runs") or [])})
    return sorted(bench.own)


@pytest.fixture(scope="module")
def looked(bench) -> list[str]:
    """The console starts as the market is closed, with the days of all to trade: its first look."""
    runs.kinds_known(bench)
    runs.started_again(bench, SETTINGS, _all_due)
    return named(bench)


def test_what_a_look_asked_for(bench, looked):
    """The days due of each, a live rule's since it went live, and a report each: none of the rule that is off."""
    index = runs.folder(bench, "paper")["index.json"]
    assert {owner: sorted(days) for owner, days in index.items()} == {"live": weekdays(5), RULE: weekdays(5), OTHER_RULE: weekdays(8)}, index
    assert sorted(name.split()[0] for name in looked if "report" in name) == sorted(["live", RULE, OTHER_RULE]), looked
    balances = bench.place.sql("SELECT date_day::date AS day, total_value AS value FROM account_balance_history ORDER BY date_day")
    states, traded = collections.Counter(), 0
    for name in looked:
        left, (owner, day, *_) = runs.left(bench, name), name.split()
        asked, capital = left["request.json"], left["settings.json"]["settings"]["capital"]
        states[left["status.json"]["state"]] += 1
        traded += len(left.get("trades.json") or [])
        assert asked["source"]["kind"] == ("journal" if owner == "live" else "ta_signals") and asked["baseline"]["repetitions"] == 0, asked
        if day == "report":
            begun = {"live": weekdays(5)[0], RULE: ago(12)[:10], OTHER_RULE: ago(20)[:10]}[owner]
            assert (asked["from"], asked["to"], asked["paper"], capital) == (begun, weekdays(5)[-1], {"rule": owner, "report": True}, 1000), (asked, capital)
            continue
        # A live rule's days are traded from what the account held that morning, as far as it is known.
        held = [float(row["value"]) for row in balances if str(row["day"]) < day] or [float(balances[-1]["value"])]
        assert (asked["from"], asked["to"], asked["paper"], capital) == (day, day, {"rule": owner, "day": day}, held[-1] if owner == OTHER_RULE else 1000), (asked, capital, held)
    # How many is the calendar's: some six for each of the five days that the US market was open on, none where it was closed, and
    # where it closed early, what the hour the tests begin leaves of them. One of the five at least was open.
    assert states["done"] == len(looked) and traded, (states, traded)


def test_the_pages(bench, looked):
    seen = collections.Counter()
    said = bench.get(f"{RUNS}/paper").json()
    assert set(said["rules"]) == {RULE, OTHER_RULE}, list(said["rules"])  # neither the one that is off, nor that of an index the trader does not take
    for owner, its in (*said["rules"].items(), ("live", said["live"])):
        assert [day["day"] for day in its["days"]] == sorted((name.split()[1] for name in looked if name.startswith(owner) and "report" not in name), reverse=True), (owner, its)
        for day in its["days"]:
            left = runs.left(bench, f"{owner} {day['day']}")
            [traded] = left["days.json"]
            assert (day["run_id"], day["trades"], day["day_percent"], day["stale"]) == (bench.own[f"{owner} {day['day']}"], len(left["trades.json"]), traded["day_percent"] if traded["status"] == "tested" else None, False), (day, traded)
        if its["days"]:
            assert its["report"]["run_id"] == bench.own[f"{owner} report 0"], its["report"]
    beside = {day["day"]: day["paper_run_id"] for day in bench.get(f"{RUNS}/paper/live").json()["days"] if day["paper_run_id"]}
    assert beside == {name.split()[1]: bench.own[name] for name in looked if name.startswith("live 2")}, beside
    assert bench.get(RUNS).json()["items"] == []  # the list leaves them out
    for name in (looked[0], f"{RULE} report 0"):  # and they are not made again by hand
        assert "is made again by paper trading" in bench.post(f"{RUNS}/remake", {"runs": [f"<{name}>"]}, status=409).text
    for name in looked:
        pages = PAGES if "report" in name else ("", "/trades", "/signals", "/projection", "/to-live")
        runs.pages_of(bench, f"<{name}>", FIRST.isoformat(), seen, pages)
    assert seen["/breakdowns", 200] == 3 and seen["/to-live", 409] == len(looked), seen


def test_a_report_made_now(bench, looked):
    for owner, status, why in (("0a0a0a0a0a0a", 404, "No rule"), (THIRD_RULE, 409, "is off: its days are not traded on paper"), (FOURTH_RULE, 422, "The indice is one the trader takes"), ("x", 422, "pattern")):
        assert why in bench.post(f"{RUNS}/paper/{owner}/report", status=status).text, owner
    before = dict(bench.own)
    for owner in ("live", RULE):
        bench.post(f"{RUNS}/paper/{owner}/report", status=202)
    named(bench)
    for owner in ("live", RULE):  # the one before stays beside it
        assert bench.own[f"{owner} report 1"] == before[f"{owner} report 0"] != bench.own[f"{owner} report 0"], bench.own
        assert runs.left(bench, f"{owner} report 0")["trades.json"] == runs.left(bench, f"{owner} report 1")["trades.json"], owner
    assert bench.own[f"{OTHER_RULE} report 0"] == before[f"{OTHER_RULE} report 0"] and f"{OTHER_RULE} report 1" not in bench.own, bench.own


def test_as_it_starts_again(bench, looked):
    """Days made with older code are made again, once nothing else waits; the older reports let go."""
    day = max(name.split()[1] for name in looked if name.startswith(RULE) and "report" not in name)
    older = [f"{owner} {day}" for owner in (RULE, OTHER_RULE, "live") if f"{owner} {day}" in looked]
    before = {name: bench.own[name] for name in older}
    top = os.path.join(bench.place.folder, "var", "lib", "backtests", "runs")
    for run in before.values():
        summary = runs.left(bench, run)["summary.json"]
        summary["made_with"].update(code="older", version="0.1.0")
        with open(os.path.join(top, run, "summary.json"), "w", encoding="utf-8") as file:
            json.dump(summary, file)

    def stale() -> dict[str, bool]:
        return {one["day"]: one["stale"] for one in bench.get(f"{RUNS}/paper").json()["rules"][RULE]["days"]}

    assert stale() == {one: one == day for one in weekdays(5)}
    runs.started_again(bench, SETTINGS)
    until(lambda: all(runs.folder(bench, "paper")["index.json"][name.split()[0]][day] != run for name, run in before.items()), 60, every=0.2)
    names = named(bench)
    there = os.listdir(top)
    assert not set(before.values()) & set(there) and sorted(there) == sorted(set(bench.own.values()))
    for name in names:
        assert runs.left(bench, name)["summary.json"]["made_with"]["code"] == runs.CODE, name
    assert not any(stale().values()) and not any("report 1" in name for name in names), names
