"""
A session's look after its first minutes and how the sessions that looked so ended
(src/admin/market_day_early.py): counts, and what a look is worth walking forward.
"""

import random

from src.admin import market_day_early as early


def pair(day: int, look: dict | None, final: dict | None, borrowed: bool = False) -> dict:
    return {"day": f"2026-{1 + day // 28:02d}-{1 + day % 28:02d}", "look": look, "final": final, "borrowed": borrowed}


def history(count: int = 200, seed: int = 3) -> list[dict]:
    """Size persists (a quiet first hour is a quiet day nine times in ten); direction is a coin toss."""
    draws = random.Random(seed)
    pairs = []
    for day in range(count):
        size = draws.choice(early.ENDINGS[early.SIZE])
        ended = size if draws.random() < 0.9 else draws.choice(early.ENDINGS[early.SIZE])
        pairs.append(pair(day, {"size": size, "shape": "mixed", "direction": draws.choice(("up", "down"))},
                          {"size": ended, "shape": draws.choice(("mixed", "mixed", "range", "trend_up")),
                           "direction": draws.choice(("up", "down"))}))
    return pairs


def test_a_look_that_persists_beats_the_usual_ending_and_a_coin_toss_does_not():
    pairs = history()

    size = early.skill(pairs, early.SIZE)
    direction = early.skill(pairs, early.DIRECTION)
    shape = early.skill(pairs, early.SHAPE)

    assert size["guesses"] == 190 and size["verdict"] == early.BETTER
    assert size["right"] > 0.8 * size["guesses"] and size["usual_right"] < 0.5 * size["guesses"]
    assert size["better"] > size["worse"] and size["p"] < 0.001
    assert direction["verdict"] == early.NO_BETTER and direction["p"] > 0.05
    # Every look is "mixed": naming what such sessions did is naming the usual, guess for guess.
    assert (shape["better"], shape["worse"], shape["p"], shape["verdict"]) == (0, 0, 1.0, early.NO_BETTER)
    assert early.skills(pairs) == {early.SIZE: size, early.SHAPE: shape, early.DIRECTION: direction}


def test_only_the_sessions_before_are_read_for_a_guess():
    pairs = history(60)
    # What comes after a session changes nothing of the guesses made until it.
    longer = early.skill(pairs, early.SIZE)
    cut = early.skill(pairs[:40], early.SIZE)
    assert cut["guesses"] == 30 and longer["guesses"] == 50
    again = early.skill([*pairs[:40], *reversed(pairs[40:])], early.SIZE)
    first_thirty = early.skill(pairs[:40], early.SIZE)
    assert again["guesses"] == 50 and first_thirty == cut


def test_under_thirty_guesses_nothing_is_said_of_a_looks_worth():
    assert early.skill(history(39), early.SIZE)["verdict"] == early.TOO_FEW
    assert early.skill(history(40), early.SIZE)["verdict"] != early.TOO_FEW
    empty = early.skill([], early.SIZE)
    assert (empty["guesses"], empty["p"], empty["verdict"], empty["least"]) == (0, 1.0, early.TOO_FEW, 30)
    # A session without a look or without an ending is passed over, not guessed.
    holes = [pair(day, None, {"size": "quiet"}) for day in range(50)] + [pair(60, {"size": "quiet"}, None)]
    assert early.skill(holes, early.SIZE)["guesses"] == 0


def test_a_look_that_misleads_is_said_worse():
    # Sessions that end quiet as a rule. A "normal" first hour ended normal three times, then ends quiet whenever
    # the sessions before say normal, and normal whenever they say quiet: following it is wrong where the usual
    # ending is right, and never the other way round.
    pairs = [pair(day, {"size": "normal"}, {"size": "normal"}) for day in range(3)]
    pairs += [pair(day, {"size": "quiet"}, {"size": "quiet"}) for day in range(3, 10)]
    turns = ["quiet", "quiet", "quiet", *(["normal", "quiet"] * 30)]
    pairs += [pair(10 + place, {"size": "normal"}, {"size": ended}) for place, ended in enumerate(turns)]

    found = early.skill(pairs, early.SIZE)

    assert found["guesses"] == 63 and (found["better"], found["worse"]) == (0, 33)
    assert found["right"] < found["usual_right"] and found["p"] < 0.001 and found["verdict"] == early.WORSE


def test_the_sign_test_is_exact():
    assert early.sign_test(0, 0) == 1.0
    assert early.sign_test(5, 5) == 1.0
    assert early.sign_test(1, 0) == 1.0
    # Ten of ten one way: 2 / 2^10.
    assert early.sign_test(10, 0) == 2 / 1024
    assert early.sign_test(9, 1) == 2 * 11 / 1024


def test_the_sessions_that_looked_so_are_counted_by_how_they_ended():
    pairs = [
        pair(0, {"size": "quiet", "shape": "range", "direction": "up"}, {"size": "quiet", "shape": "range", "direction": "down"}),
        pair(1, {"size": "quiet", "shape": "mixed", "direction": "up"}, {"size": "normal", "shape": "mixed", "direction": "up"}),
        pair(2, {"size": "quiet", "shape": "range", "direction": "down"}, {"size": "quiet", "shape": "trend_down", "direction": "down"}),
        pair(3, {"size": "expansion", "shape": "range", "direction": "up"}, {"size": "expansion", "shape": "range", "direction": "up"}),
        # Under way: it has a look and no ending yet.
        pair(4, {"size": "quiet", "shape": "range", "direction": None}, None),
        # No look: too few of its first minutes had a price.
        pair(5, None, {"size": "quiet", "shape": "range", "direction": "up"}),
    ]
    today = pairs[4]

    found = early.endings(pairs, today["look"], leave=today["day"])

    assert found[early.SIZE] == {
        "looked": "quiet", "sessions": 3, "ended": {"quiet": 2, "normal": 1, "expansion": 0}, "most": "quiet", "most_count": 2,
    }
    assert found[early.SHAPE]["sessions"] == 3 and found[early.SHAPE]["ended"]["range"] == 2
    assert found[early.SHAPE]["ended"] == {"trend_up": 0, "trend_down": 1, "reversal": 0, "range": 2, "mixed": 0}
    # The look names no direction (the price stood where it opened): nothing is counted for it.
    assert early.DIRECTION not in found
    # A session is never among those that looked like itself.
    own = early.endings(pairs, pairs[0]["look"], leave=pairs[0]["day"])
    assert own[early.SIZE]["sessions"] == 2 and own[early.DIRECTION]["ended"] == {"up": 2, "down": 0}
    # A tie is broken by the order the endings are listed in, never by chance.
    tied = early.endings(pairs[:2], {"size": "quiet"})
    assert (tied[early.SIZE]["most"], tied[early.SIZE]["most_count"]) == ("quiet", 1)
    assert early.endings(pairs, None) == {} and early.endings([], {"size": "quiet"})[early.SIZE]["most"] is None


def test_a_sessions_looks_come_with_their_counts_and_their_worth():
    half, hour = history(60, seed=1), history(60, seed=2)
    day = half[30]["day"]
    hour[30]["look"] = None

    found = early.early_of({30: half, 60: hour}, day)

    assert [each["minutes"] for each in found] == [30]
    assert found[0]["look"] == half[30]["look"] and found[0]["final"] == half[30]["final"]
    assert found[0]["sessions"] == 59 and found[0]["borrowed"] == 0
    assert found[0]["endings"] == early.endings(half, half[30]["look"], leave=day)
    assert found[0]["skill"] == early.skills(half)
    given = early.early_of({30: half}, day, {30: {"size": "given"}})
    assert given[0]["skill"] == {"size": "given"}
    assert early.early_of({30: half, 60: hour}, "1999-01-01") == []


def test_up_and_down_are_read_from_a_moves_sign():
    assert [early.way_of(value) for value in (0.4, -0.01, 0, 0.0, None, "up")] == ["up", "down", None, None, None, None]
