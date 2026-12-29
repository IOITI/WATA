"""
Analysis › Recurring failures, from outside: what the notes on a strategy's sessions add up to, the operator's own notes, and the
experiment opened on a cause. A run of a made-up script lost on most of five weeks; what somebody noted of it is written here.
"""

import json

from conformance.admin import runs
from conformance.admin.test_endpoint import call, tokens  # noqa: F401  the fixture
from conformance.admin.test_market_days import CAPITAL_DAYS, LOCKED, made as made_sessions, ready  # noqa: F401  the bench waits for ready

SETTINGS = {"trade.config.capital_feed": {"enabled": True}, "admin.backtests_enabled": True, "admin.mcp_enabled": True}

REFUSED = (400, 404, 409, 422)  # for what it says, for what it names, for what is there already, for its form
RUN = "20261130-090000-00ca5e"
ABOUT = f"script:{runs.CROSS}"
ROOT = "/api/market-days"
# Every third session wins, one has no trade, the others lose.
DAYS = CAPITAL_DAYS[1:]
RESULTS = {day: [] if place == 5 else [2.0] if place % 3 == 0 else [-1.0, -2.0] for place, day in enumerate(DAYS)}
LOST = [day for day in DAYS if len(RESULTS[day]) == 2 and day != LOCKED]
# One of each week: what is noted on them comes back over weeks.
WEEKLY = list({day.isocalendar()[:2]: day for day in reversed(LOST)}.values())[::-1]


def made(place) -> None:
    made_sessions(place)
    runs.scripts(place)
    runs.keep(f"{place.folder}/var/lib/backtests", RUN, runs.traded(RESULTS, "Lost by its stop"))


def causes(bench, more: str = "") -> dict:
    return bench.get(f"{ROOT}/causes?strategy={ABOUT}{more}").json()


def row(found: dict, cause: str) -> dict:
    return next(one for one in found["rows"] if one["cause"] == cause)


def note(bench, day, status: int = 201, **more):
    body = {"day": str(day), "causes": ["stop_tight"], "text": "Stopped within a point of the low.", "about": ABOUT, **more}
    return bench.ask("POST", f"{ROOT}/notes", json=body, status=status).json()


def test_before_any_note(bench):
    found = causes(bench)
    assert found["strategy"] == {"strategy": ABOUT, "kind": "script", "id": runs.CROSS, "name": "Cross"}
    assert ABOUT in [one["strategy"] for one in found["strategies"]]
    coverage = found["coverage"]
    assert (coverage["sessions"], coverage["losing"], coverage["noted"], coverage["untraded"]) == (len(DAYS) - 1, len(LOST), 0, 1), "but the lock box's"
    assert coverage["losing_without"] == [str(day) for day in reversed(LOST)]
    assert found["lockbox"] == 1
    assert all(one["sessions"] == 0 and not one["recurring"] for one in found["rows"])


def test_the_operator_notes_a_day(bench):
    first = note(bench, WEEKLY[0])
    assert first["by"] == "operator" and first["about"] == ABOUT and "answers" not in first
    for day in WEEKLY[1:3]:
        note(bench, day, causes=["stop_tight", "whipsaw"])
    early = row(causes(bench), "stop_tight")
    assert (early["sessions"], early["noted"], early["recurring"]) == (3, 3, False), "three sessions are not four"
    # Claude's, about the same strategy, is one more; the fourth, weeks after the first.
    call(bench, "day_map_note", {"day": str(WEEKLY[3]), "causes": ["stop_tight"], "text": "And again.", "about": ABOUT})
    late = row(causes(bench), "stop_tight")
    assert (late["sessions"], late["weeks"], late["recurring"]) == (4, 4, True)
    assert late["percent"] == round(100 * (0.99 * 0.98) ** 4 - 100, 2)

    # A note that answers another stands in its place, and both are read.
    note(bench, WEEKLY[0], causes=["gap"], text="It was the gap.", answers=first["id"])
    found = causes(bench)
    assert (row(found, "stop_tight")["sessions"], row(found, "gap")["sessions"], found["coverage"]["noted"]) == (3, 1, 4)
    kept = bench.get(f"{ROOT}/notes?from={WEEKLY[0]}&to={WEEKLY[0]}").json()
    assert [one["causes"] for one in kept["notes"]] == [["stop_tight"], ["gap"]]
    assert bench.get(ROOT).json()["noted"][str(WEEKLY[0])] == {"notes": 1, "causes": ["gap"]}
    [again] = bench.get(f"{ROOT}/notes?from={WEEKLY[3]}&to={WEEKLY[3]}").json()["notes"]
    assert (again["by"], again["about"]) == ("claude:claude-bench", ABOUT)


def test_a_note_that_names_no_strategy_is_shown_and_not_counted(bench):
    before = causes(bench)
    call(bench, "day_map_note", {"day": str(LOST[1]), "causes": ["spread"], "text": "Two setups, one day.", "runs": [RUN, "20261130-090000-00ffff"]})
    after = causes(bench)
    assert after["coverage"] == before["coverage"] and after["rows"] == before["rows"]
    assert after["unnamed"] == {"notes": 1, "days": [str(LOST[1])]}


def test_what_is_refused(bench):
    refused = note(bench, LOCKED, status=409)["detail"]
    assert "lock box" in refused, refused
    for more in ({"causes": []}, {"causes": ["none such"]}, {"text": " "}, {"about": "a strategy"}, {"answers": "n00000000"}, {"causes": ["gap"] * 6}):
        note(bench, LOST[5], status=REFUSED, **more)
    note(bench, "2020-01-06", status=REFUSED)
    bench.ask("GET", f"{ROOT}/causes?strategy=script:ffffffffffff", status=404)
    bench.ask("GET", f"{ROOT}/causes/none_such?strategy={ABOUT}", status=422)
    bench.ask("GET", f"{ROOT}/causes?from=yesterday", status=422)


def test_a_cause_and_the_experiment_opened_on_it(bench):
    whole = bench.get(f"{ROOT}/causes/whipsaw?strategy={ABOUT}").json()
    assert whole["row"] == row(causes(bench), "whipsaw")
    noted = [one for one in whole["sessions"] if one["noted"]]
    assert [one["day"] for one in noted] == [str(day) for day in reversed(WEEKLY[1:3])]
    assert noted[0]["run"] == whole["base"] == RUN and noted[0]["percent"] == round(100 * 0.99 * 0.98 - 100, 2)
    assert len(whole["calendar"]) == len(DAYS) - 1 and str(LOCKED) not in [one["day"] for one in whole["calendar"]]
    assert whole["experiments"] == []

    asked = {"title": "A wider stop", "hypothesis": "It loses less on wide days.", "family": "made-up-stop", "motivated_by": [one["day"] for one in noted],
             "cause": "whipsaw", "about": ABOUT}
    opened = bench.ask("POST", "/api/research/experiments", json=asked, status=201).json()
    [tried] = bench.get(f"{ROOT}/causes/whipsaw?strategy={ABOUT}").json()["experiments"]
    assert (tried["id"], tried["family"], tried["verdict"], tried["noted_since"]) == (opened["id"], "made-up-stop", None, None)
    assert bench.get(f"{ROOT}/causes/gap?strategy={ABOUT}").json()["experiments"] == []
    kept = next(one for one in bench.get("/api/research/experiments").json()["experiments"] if one["id"] == opened["id"])
    assert (kept["cause"], kept["about"], kept["motivated_by"]) == ("whipsaw", ABOUT, sorted(asked["motivated_by"]))

    # A family spelt anew would count its tries from nothing.
    near = {**asked, "title": "Again", "family": "made-up-stops"}
    assert "made-up-stop" in bench.ask("POST", "/api/research/experiments", json=near, status=409).json()["detail"]
    bench.ask("POST", "/api/research/experiments", json={**near, "new_family": True}, status=201)
    for more in ({"title": ""}, {"cause": "none_such"}, {"about": "nobody"}, {"motivated_by": [str(LOST[0])] * 21}):
        bench.ask("POST", "/api/research/experiments", json={**asked, "title": "Third", **more}, status=REFUSED)


def test_claude_reads_the_same_figures(bench):
    page, told = causes(bench), call(bench, "day_map", {"part": "causes", "about": ABOUT})
    assert told["coverage"]["losing"] == page["coverage"]["losing"] and told["coverage"]["losing_noted"] == page["coverage"]["losing_noted"]
    by_cause = {one["cause"]: one for one in told["rows"]}
    for one in page["rows"]:
        if one["sessions"]:
            assert (by_cause[one["cause"]]["sessions"], by_cause[one["cause"]]["percent"]) == (one["sessions"], one["percent"])
    assert len(json.dumps(told)) < 32_000
    assert call(bench, "day_map", {"part": "causes", "about": ABOUT, "cause": "whipsaw"})["sessions"]
