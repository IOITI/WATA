"""
The sessions that look like one (src/admin/market_day_twins.py): the distance counts each thing once, a missing
figure leaves its group out, and how close is close is read from all the pairs.
"""

import math
import random

import pytest

from src.admin import market_day_twins as twins

GROUPS = {"size": ("range", "relative"), "direction": ("change",), "gap": ("gap",), "timing": ("high",)}


def made_up(count: int = 60, seed: int = 7) -> list[dict]:
    draws = random.Random(seed)
    sessions = []
    for place in range(count):
        size = draws.lognormvariate(0, 0.4)
        sessions.append({"day": f"d{place:03d}", "figures": {
            "range": size, "relative": size * draws.uniform(0.9, 1.1), "change": draws.gauss(0, 1),
            "gap": draws.gauss(0, 0.3), "high": draws.random(),
        }})
    return sessions


def test_a_session_is_its_own_nearest_and_never_its_own_twin():
    sessions = made_up()
    copy = {"day": "copy", "figures": dict(sessions[10]["figures"])}
    ready = twins.prepared([*sessions, copy], groups=GROUPS)

    found = twins.nearest(ready, "copy")

    assert found["twins"][0]["day"] == "d010" and found["twins"][0]["distance"] == 0
    assert found["twins"][0]["closeness"] == twins.VERY_ALIKE and found["twins"][0]["standing"] <= 0.05
    assert "copy" not in [twin["day"] for twin in found["twins"]]
    assert len(found["twins"]) == twins.TWINS and found["compared"] == 60
    # Nearest first, and what the two share is every group.
    distances = [twin["distance"] for twin in found["twins"]]
    assert distances == sorted(distances)
    assert set(found["twins"][0]["shares"]) == set(GROUPS) and found["twins"][0]["differs"] == []


def test_a_figure_copied_twice_does_not_weigh_twice():
    sessions = made_up()
    doubled = [{"day": session["day"], "figures": {**session["figures"], "range_again": session["figures"]["range"]}}
               for session in sessions]
    once = twins.prepared(sessions, groups={"size": ("range",), "direction": ("change",), "gap": ("gap",)})
    twice = twins.prepared(doubled, groups={"size": ("range", "range_again"), "direction": ("change",), "gap": ("gap",)})

    assert twice["pairs"] == pytest.approx(once["pairs"])
    assert [twin["day"] for twin in twins.nearest(twice, "d000")["twins"]] == [twin["day"] for twin in twins.nearest(once, "d000")["twins"]]
    # Counted as a group of its own, the same figure does weigh twice: the order of the pairs changes.
    apart = twins.prepared(doubled, groups={"size": ("range",), "again": ("range_again",), "direction": ("change",), "gap": ("gap",)})
    assert apart["pairs"] != pytest.approx(once["pairs"])


def test_a_missing_figure_leaves_its_group_out_and_too_few_groups_are_not_compared():
    sessions = made_up()
    sessions[0]["figures"]["gap"] = None
    sessions[1]["figures"].update(gap=None, change=None, high=float("nan"))
    ready = twins.prepared(sessions, groups=GROUPS)

    apart, by_group = twins.distance(ready["scored"]["d000"], ready["scored"]["d002"], GROUPS)
    assert "gap" not in by_group and set(by_group) == {"size", "direction", "timing"}
    assert apart == pytest.approx(math.sqrt(sum(value * value for value in by_group.values()) / 3))
    # One group left in common: nothing is said of how alike they are.
    alone, by_group = twins.distance(ready["scored"]["d001"], ready["scored"]["d002"], GROUPS)
    assert alone is None and set(by_group) == {"size"}
    assert "d001" not in [twin["day"] for twin in twins.nearest(ready, "d002", most=100)["twins"]]


def test_a_wild_day_is_held_and_a_figure_that_never_moves_is_left_out():
    sessions = made_up()
    sessions[5]["figures"]["change"] = 1e6
    for session in sessions:
        session["figures"]["flat"] = 1.0
    ready = twins.prepared(sessions, groups={**GROUPS, "flat": ("flat",)})

    assert ready["scored"]["d005"]["change"] == twins.CLIP
    assert all("flat" not in scores for scores in ready["scored"].values())
    assert all(abs(value) <= twins.CLIP for scores in ready["scored"].values() for value in scores.values())


def test_no_close_twin_is_said_when_the_nearest_stands_far():
    sessions = made_up()
    # A day unlike any other: everything at its extreme.
    sessions.append({"day": "odd", "figures": {"range": 50.0, "relative": 60.0, "change": -40.0, "gap": 30.0, "high": 9.0}})
    ready = twins.prepared(sessions, groups=GROUPS)

    found = twins.nearest(ready, "odd")

    assert found["twins"] == [] and found["nearest"]["closeness"] is None
    assert found["nearest"]["standing"] > 0.5 and found["nearest"]["differs"]


def test_closeness_is_where_a_distance_stands_among_all_pairs():
    assert [twins.closeness(share) for share in (0.0, 0.05, 0.051, 0.2, 0.5, 0.51, None)] == [
        twins.VERY_ALIKE, twins.VERY_ALIKE, twins.ALIKE, twins.ALIKE, twins.LOOSELY_ALIKE, None, None,
    ]
    ready = {"pairs": [1.0, 2.0, 3.0, 4.0]}
    assert [twins.standing(ready, value) for value in (0.5, 1.0, 2.5, 9.0)] == [0.0, 0.25, 0.5, 1.0]
    assert twins.standing({"pairs": []}, 1.0) is None


def test_too_few_sessions_say_nothing_and_a_day_without_figures_has_no_twin():
    few = twins.prepared(made_up(6), groups=GROUPS)
    assert twins.nearest(few, "d000") == {"way": twins.WHOLE, "twins": [], "compared": 0, "nearest": None, "enough": False}
    sessions = [*made_up(), {"day": "empty", "figures": None}]
    ready = twins.prepared(sessions, groups=GROUPS)
    assert twins.nearest(ready, "empty")["twins"] == [] and twins.nearest(ready, "unknown")["nearest"] is None


def test_each_figure_is_in_one_group_only_and_the_whole_way_reads_the_stored_vector():
    from src.admin import market_day_features as kinds

    for way in twins.WAYS:
        names = [name for keys in twins.GROUPS[way].values() for name in keys]
        assert len(names) == len(set(names))
    whole = {name for keys in twins.GROUPS[twins.WHOLE].values() for name in keys}
    assert whole == set(kinds.VECTOR_KEYS)
