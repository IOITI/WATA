"""
What kind of day each session was (src/admin/market_day_features.py): each figure on a series made up for it, the
windows in the market's own time, what the sessions before add, and the type.
"""

import json
import math
import random
from datetime import date, datetime, timezone

import pytest

from src.admin.market_day_features import (
    BadSettings,
    DEFAULT_THRESHOLDS,
    NEW_YORK,
    REVERSAL_LADDER,
    VECTOR_KEYS,
    Window,
    average_line,
    bounds,
    checked_thresholds,
    checked_windows,
    classify,
    complete,
    default_windows,
    frequencies,
    mid_bars,
    reference_close,
    reversals,
    session_entry,
    session_of,
    suggested_thresholds,
    typed,
    us_close,
    us_open,
    vector,
    window_features,
    windows_digest,
    with_context,
    zigzag,
)

# A Wednesday of the winter: New York is five hours behind UTC.
SESSION = date(2026, 11, 4)
WINDOWS = default_windows(("America/New_York", 2, 16))
DAY, BEFORE_US, US = WINDOWS


def at(clock_time: str, day: date = SESSION) -> float:
    return datetime.fromisoformat(f"{day.isoformat()}T{clock_time}:00+00:00").timestamp()


START, END = at("07:00"), at("21:00")
MINUTES = 840


def path(points: list[float], start: float = START, updates: int = 10) -> list[tuple]:
    """A minute bar per price after the first: it opens on the one before and closes on it."""
    bars = []
    for place in range(1, len(points)):
        opened, closed = points[place - 1], points[place]
        bars.append((int(start) + (place - 1) * 60, opened, max(opened, closed), min(opened, closed), closed, updates))
    return bars


def line(first: float, last: float, minutes: int) -> list[float]:
    return [first + (last - first) * step / minutes for step in range(minutes + 1)]


def joined(*legs: list[float]) -> list[float]:
    """Legs put end to end, each starting where the one before ended."""
    points = list(legs[0])
    for leg in legs[1:]:
        points.extend(leg[1:])
    return points


def sawtooth(centre: float, size: float, swings: int, minutes: int = MINUTES) -> list[float]:
    """Up and down by ``size`` around ``centre``, ``swings`` times, ending where it began."""
    each = minutes // (2 * swings)
    legs = []
    for _ in range(swings):
        legs.append(line(centre, centre + size, each))
        legs.append(line(centre + size, centre, each))
    return joined(*legs)


def features_of(points: list[float], previous_close: float | None = None, **more) -> dict:
    return window_features(path(points), START, START + (len(points) - 1) * 60, previous_close, **more)


# ── windows ──


def test_the_windows_are_read_in_the_markets_own_time_never_in_paris():
    assert [window.name for window in WINDOWS] == ["day", "before_us", "us"]
    assert bounds(DAY, SESSION) == (at("07:00"), at("21:00"))
    assert bounds(BEFORE_US, SESSION) == (at("07:00"), at("14:30"))
    assert bounds(US, SESSION) == (at("14:30"), at("21:00"))
    assert us_open(SESSION) == at("14:30") and us_close(SESSION) == at("21:00")
    # New York has changed its clocks (8 March 2026) and Paris not yet (29 March): the window keeps New York's hours.
    spring = date(2026, 3, 10)
    assert bounds(DAY, spring) == (at("06:00", spring), at("20:00", spring))
    # Hours written in Paris with the US open as their end: each end in its own city.
    paris = default_windows(("Europe/Paris", 8, 22))
    assert bounds(paris[0], spring) == (at("07:00", spring), at("21:00", spring))
    assert bounds(paris[1], spring) == (at("07:00", spring), at("13:30", spring))
    assert bounds(paris[2], spring) == (at("13:30", spring), at("20:00", spring))
    assert session_of(at("03:00"), NEW_YORK) == date(2026, 11, 3) and session_of(at("06:00"), NEW_YORK) == SESSION


def test_an_early_close_cuts_the_windows_and_one_with_nothing_left_is_not_there():
    black_friday = date(2026, 11, 27)
    early = at("18:00", black_friday)   # 13:00 in New York
    assert bounds(US, black_friday, early) == (at("14:30", black_friday), early)
    assert bounds(DAY, black_friday, early) == (at("07:00", black_friday), early)
    assert us_close(black_friday, early) == early
    assert bounds(US, black_friday, at("14:35", black_friday)) is None


def test_windows_of_a_settings_file_are_checked_and_their_digest_says_what_they_are():
    written = [window.to_dict() for window in WINDOWS]
    assert checked_windows(written) == WINDOWS
    assert windows_digest(WINDOWS) == windows_digest(checked_windows(written))
    assert windows_digest(WINDOWS) != windows_digest(default_windows(("America/New_York", 3, 16)))
    for wrong in (
        [], "day", [{**written[0], "start": "25:00"}], [{**written[0], "timezone": "Mars/Olympus"}],
        [{**written[0], "name": "Day"}], [written[0], written[0]], [{**written[0], "label": ""}],
        [{**written[0], "start": "16:00", "end": "02:00"}],
    ):
        with pytest.raises(BadSettings):
            checked_windows(wrong)
    assert bounds(Window("late", "Evening", "18:00", "24:00", NEW_YORK), SESSION) == (at("23:00"), at("05:00", date(2026, 11, 5)))


# ── bars ──


def test_minute_rows_become_the_middle_of_bid_and_ask_and_the_bid_alone_without_an_ask():
    rows = [
        [600, 100.0, 102.0, 99.0, 101.0, 100.4, 102.4, 99.4, 101.4, 7],
        [660, 101.0, 101.5, 100.5, 101.2, None, None, None, None, 3],
        [720, None, None, None, None, None, None, None, None, 0],
    ]
    assert mid_bars(rows) == [
        (600, 100.2, 102.2, 99.2, 101.2, 7),
        (660, 101.0, 101.5, 100.5, 101.2, 3),
    ]


# ── each figure ──


def test_the_gap_is_measured_against_the_close_before_and_filled_once_price_comes_back_to_it():
    falling = joined(line(101.0, 100.0, 37), line(100.0, 100.4, 23))
    found = features_of(falling, previous_close=100.0)
    assert found["gap_percent"] == 1.0
    # Price reached the close before in its 37th minute (minutes are counted from 0).
    assert found["gap_touched_minute"] == 36
    away = features_of(line(101.0, 102.0, 60), previous_close=100.0)
    assert away["gap_percent"] == 1.0 and away["gap_touched_minute"] is None
    unknown = features_of(line(101.0, 102.0, 60))
    assert unknown["gap_percent"] is None and unknown["gap_touched_minute"] is None
    down = features_of(line(99.0, 99.5, 60), previous_close=100.0)
    assert down["gap_percent"] == -1.0 and down["gap_touched_minute"] is None


def test_the_range_is_the_high_less_the_low_in_percent_of_the_open():
    found = features_of(joined(line(100.0, 102.0, 30), line(102.0, 99.0, 40), line(99.0, 100.5, 20)))
    assert (found["open"], found["high"], found["low"], found["close"]) == (100.0, 102.0, 99.0, 100.5)
    assert found["range_percent"] == 3.0
    assert found["change_percent"] == 0.5


def test_the_realised_volatility_is_the_root_of_the_sum_of_the_squared_five_minute_returns():
    # An hour whose price moves once every five minutes, up and down by a tenth of a percent.
    points, price = [100.0], 100.0
    for step in range(12):
        price *= 1.001 if step % 2 == 0 else 1 / 1.001
        points.extend([points[-1]] * 4 + [price])
    found = features_of(points)
    assert found["steps"] == 12
    assert found["volatility_percent"] == pytest.approx(math.sqrt(12) * math.log(1.001) * 100, abs=1e-4)


def test_the_efficiency_is_one_for_a_straight_line_nothing_for_a_return_and_about_one_times_chance_for_a_walk():
    straight = features_of(line(100.0, 102.0, MINUTES))
    assert straight["efficiency"] == 1.0 and straight["steps"] == 168
    assert straight["efficiency_walk"] == pytest.approx(math.sqrt(168), abs=1e-3)
    back = features_of(sawtooth(100.0, 0.5, 6))
    assert back["efficiency"] == 0.0 and back["efficiency_walk"] == 0.0
    # A price that moves at random: the ratio alone is about 1/√steps, so the ratio times √steps is about 1.
    walks = []
    for seed in range(300):
        draws = random.Random(seed)
        points = [100.0]
        for _ in range(MINUTES):
            points.append(points[-1] + draws.gauss(0, 0.02))
        walks.append(features_of(points)["efficiency_walk"])
    assert sum(walks) / len(walks) == pytest.approx(1.0, abs=0.15)
    # Far under what a trend is asked for, most of the time.
    assert sum(walk >= DEFAULT_THRESHOLDS["trend_walk"] for walk in walks) / len(walks) < 0.2


def test_the_turns_are_counted_at_each_size_of_the_ladder_and_a_day_that_went_one_way_has_none():
    # Six swings of 0.45 %: eleven turns at any size under it, none above.
    found = features_of(sawtooth(100.0, 0.45, 6))
    assert set(found["reversals"]) == {f"{size:g}" for size in REVERSAL_LADDER}
    assert [found["reversals"][f"{size:g}"] for size in (0.1, 0.15, 0.2, 0.3, 0.4)] == [11, 11, 11, 11, 11]
    assert [found["reversals"][f"{size:g}"] for size in (0.5, 0.75, 1.0)] == [0, 0, 0]
    assert set(features_of(line(100.0, 102.0, MINUTES))["reversals"].values()) == {0}
    # A V turns once.
    assert features_of(joined(line(100.0, 99.0, 200), line(99.0, 101.0, 640)))["reversals"]["0.5"] == 1
    assert reversals([100.0, 100.0, 100.0], 0.5) == 0
    # By half of its own range: a V turns once, a chop of the same range a dozen times, a straight day never.
    assert features_of(joined(line(100.0, 98.8, 200), line(98.8, 100.9, 640)))["major_turns"] == 1
    assert found["major_turns"] == 11
    assert features_of(line(100.0, 102.0, MINUTES))["major_turns"] == 0


def test_the_turns_are_those_a_days_picture_counts():
    from src.research import day_view

    draws = random.Random(7)
    closes = [100.0]
    for _ in range(900):
        closes.append(closes[-1] + draws.gauss(0, 0.05))
    for threshold in (0.1, 0.25, 0.6):
        assert zigzag(closes, threshold) == day_view._zigzag(closes, threshold)


def test_where_it_closed_in_its_range_and_how_much_of_the_range_its_body_took():
    found = features_of(joined(line(100.0, 104.0, 30), line(104.0, 99.0, 30), line(99.0, 103.0, 30)))
    # Low 99, high 104, close 103, open 100.
    assert found["close_location"] == 0.8
    assert found["body_share"] == 0.6
    flat = features_of([100.0] * 31)
    assert flat["close_location"] == 0.5 and flat["body_share"] == 0.0 and flat["range_percent"] == 0.0


def test_the_first_hour_says_its_range_and_its_share_of_the_windows():
    found = features_of(joined(line(100.0, 101.0, 60), line(101.0, 104.0, 120)))
    assert found["first_hour"] == {"range_percent": 1.0, "share": 0.25, "change_percent": 1.0}
    # A window that has not had its hour yet says nothing of it.
    assert features_of(line(100.0, 101.0, 45))["first_hour"] is None


def test_the_minutes_of_the_high_and_of_the_low_are_counted_from_the_windows_start():
    found = features_of(joined(line(100.0, 99.0, 50), line(99.0, 103.0, 100), line(103.0, 102.0, 30)))
    # The low is first reached by the 50th bar (minute 49), the high by the 150th.
    assert (found["low_minute"], found["high_minute"]) == (49, 149)
    # The first minute that reached it, when several did.
    plateau = features_of(joined(line(100.0, 101.0, 20), [101.0] * 20, line(101.0, 100.5, 20)))
    assert plateau["high_minute"] == 19


def test_the_average_price_is_weighted_by_quote_activity_and_stands_in_for_a_vwap():
    bars = [
        (int(START), 100.0, 100.0, 100.0, 100.0, 1),
        (int(START) + 60, 110.0, 110.0, 110.0, 110.0, 3),
    ]
    assert average_line(bars, START, START + 120) == [(int(START), 100.0), (int(START) + 60, 107.5)]
    # No quote change counted at all: each minute weighs the same, and the answer says so.
    silent = [(t, o, h, low, c, 0) for t, o, h, low, c, _ in bars]
    assert average_line(silent, START, START + 120)[-1] == (int(START) + 60, 105.0)
    quiet = window_features(path(line(100.0, 101.0, 30), updates=0), START, START + 1800)
    assert quiet["average_weighted"] is False and quiet["updates"] == 0
    busy = features_of(line(100.0, 101.0, 30))
    assert busy["average_weighted"] is True and busy["updates"] == 300
    assert 100.0 < busy["average_price"] < 101.0


def test_crossings_of_the_average_price_need_a_real_move_past_it_and_the_share_above_is_counted():
    # Above it for the first half, well below it after: one crossing.
    found = features_of(joined(line(100.0, 102.0, 60), line(102.0, 98.0, 60), [98.0] * 61))
    assert found["average_crosses"] == 1
    assert 0.4 < found["above_average_share"] < 0.7
    # A price that wobbles by a few thousandths of a percent around a flat average never crosses it.
    wobble = [100.0 + (0.001 if step % 2 else -0.001) for step in range(121)]
    assert features_of(wobble)["average_crosses"] == 0
    rising = features_of(line(100.0, 102.0, 120))
    assert rising["average_crosses"] == 0 and rising["above_average_share"] == 1.0


def test_a_window_with_holes_says_its_coverage_and_its_longest_hole():
    bars = path(line(100.0, 101.0, 120))
    holed = bars[:30] + bars[50:]
    found = window_features(holed, START, START + 7200)
    assert found["bars"] == 100 and found["minutes"] == 120 and found["coverage"] == pytest.approx(0.8333, abs=1e-4)
    assert found["longest_hole"] == 20
    assert not complete(found)
    whole = window_features(bars, START, START + 7200)
    assert whole["coverage"] == 1.0 and whole["longest_hole"] == 0 and complete(whole)
    # Too few bars: where it is and what it has, no figure.
    thin = window_features(bars[:5], START, START + 7200)
    assert thin["bars"] == 5 and "range_percent" not in thin and not complete(thin)
    assert window_features([], START, START + 7200)["bars"] == 0


def test_a_session_under_way_is_read_as_the_window_that_would_end_there():
    bars = path(joined(line(100.0, 101.5, 200), line(101.5, 100.2, 300), line(100.2, 101.0, 340)))
    now = START + 3 * 3600 + 20   # twenty seconds into its 181st minute
    partial = window_features(bars, START, END, 99.5, upto=now)
    cut = window_features(bars[:180], START, START + 3 * 3600, 99.5)
    assert partial["partial"] is True and partial["minutes"] == 180 and partial["bars"] == 180
    same = {key: value for key, value in partial.items() if key not in ("partial", "end")}
    assert same == {key: value for key, value in cut.items() if key != "end"}
    # What it looked like after 30 and 60 minutes is the same read, kept for every session.
    whole = window_features(bars, START, END, 99.5)
    assert set(whole["early"]) == {"30", "60"} and "partial" not in whole
    after_30 = window_features(bars, START, END, 99.5, upto=START + 1800)
    assert whole["early"]["30"] == {key: after_30[key] for key in whole["early"]["30"]}
    assert window_features(bars, START, END, 99.5, upto=START + 1200)["early"] == {}
    # Each holds everything a window that ended there has: the type's own rules read it as they read a whole one.
    for minutes in (30, 60):
        ended_there = window_features(bars[:minutes], START, START + minutes * 60, 99.5)
        snapshot = whole["early"][str(minutes)]
        assert snapshot == {key: value for key, value in ended_there.items() if key not in ("start", "end", "early")}
        assert snapshot["minutes"] == minutes and snapshot["coverage"] == 1.0 and complete(snapshot)
        assert {"open", "high", "low", "close", "high_minute", "low_minute", "major_turns", "reversals", "longest_hole"} <= set(snapshot)
    assert whole["early"]["60"]["first_hour"] is not None and whole["early"]["30"]["first_hour"] is None
    # Nothing of it yet.
    assert window_features(bars, START, END, upto=START - 600)["bars"] == 0


def test_the_price_at_the_us_close_is_the_last_one_of_the_half_hour_before_it():
    bars = path(line(100.0, 108.4, MINUTES))
    assert reference_close(bars, END) == pytest.approx(108.4)
    assert reference_close(bars[:-45], END) is None
    assert reference_close(bars[:-10], END) == pytest.approx(bars[-11][4])


# ── a session's entry ──


def test_a_sessions_entry_holds_each_window_and_the_same_bars_give_the_same_entry():
    bars = path(joined(line(100.0, 101.0, 450), line(101.0, 100.4, 390)))
    previous = {"close": 99.8, "session": "2026-11-03"}
    entry = session_entry(SESSION, WINDOWS, bars, previous)
    assert set(entry["windows"]) == {"day", "before_us", "us"}
    assert entry["us"] == "open" and entry["previous"] == previous
    assert entry["close"] == {"price": 100.4, "at": "2026-11-04T21:00:00Z"}
    assert entry["windows"]["day"]["minutes"] == 840 and entry["windows"]["us"]["minutes"] == 390
    # The US session opens where the morning ended, and its gap is against the same close before.
    assert entry["windows"]["us"]["open"] == pytest.approx(101.0)
    assert entry["windows"]["us"]["gap_percent"] == pytest.approx((101.0 - 99.8) / 99.8 * 100, abs=1e-4)
    again = session_entry(SESSION, WINDOWS, list(bars), dict(previous))
    assert json.dumps(entry, sort_keys=True) == json.dumps(again, sort_keys=True)
    # An early close: the windows end with it, and so does the price the next gap is measured against.
    early = at("18:00")
    short = session_entry(SESSION, WINDOWS, bars, previous, us="early_close", early_close=early)
    assert short["windows"]["us"]["minutes"] == 210 and short["close"]["at"] == "2026-11-04T18:00:00Z"
    # Still under way: no price at the close yet.
    assert session_entry(SESSION, WINDOWS, bars, previous, upto=at("15:00"))["close"] is None


# ── what the sessions before add ──


def earlier_sessions(count: int, range_percent: float = 0.8, activity: float | None = 10.0) -> list[dict]:
    return [{"range_percent": range_percent, "activity": activity} for _ in range(count)]


def test_the_range_is_set_against_the_median_of_the_ten_sessions_before():
    features = features_of(line(100.0, 101.2, MINUTES), previous_close=99.9)
    earlier = [{"range_percent": value, "activity": 10.0} for value in (9.0, 9.0, 0.6, 0.6, 0.6, 0.6, 0.8, 0.8, 0.8, 1.0, 1.0, 1.0)]
    context = with_context(features, earlier, DEFAULT_THRESHOLDS)
    # The ten before: 0.6 four times, 0.8 three times, 1.0 three times; the two oldest are not read.
    assert context["median_range_percent"] == 0.8 and context["sessions_before"] == 10
    assert context["relative_range"] == 1.5
    # Too few sessions before it: nothing to be set against.
    few = with_context(features, earlier_sessions(4), DEFAULT_THRESHOLDS)
    assert few["relative_range"] is None and few["reversals"] is None and few["gap"] is None


def test_the_activity_is_set_against_the_twenty_sessions_before_of_the_same_provider():
    features = features_of(line(100.0, 101.0, MINUTES))   # ten quote changes a minute
    assert with_context(features, earlier_sessions(20, activity=5.0), DEFAULT_THRESHOLDS)["relative_activity"] == 2.0
    assert with_context(features, earlier_sessions(19, activity=5.0), DEFAULT_THRESHOLDS)["relative_activity"] is None
    # Another provider's sessions lend their ranges, never their activity.
    borrowed = [{"range_percent": 0.8, "activity": None, "borrowed": True} for _ in range(20)]
    context = with_context(features, borrowed, DEFAULT_THRESHOLDS)
    assert context["relative_activity"] is None and context["borrowed"] is True and context["relative_range"] == 1.25


def test_the_turns_are_read_at_a_quarter_of_the_median_range_and_the_gap_set_against_it():
    features = features_of(sawtooth(100.0, 0.5, 6), previous_close=99.7)
    context = with_context(features, earlier_sessions(10, 0.8), DEFAULT_THRESHOLDS)
    assert context["reversal_size_percent"] == 0.2 and context["reversals"] == 11
    # Sessions twice as wide: the same day is read at a larger size.
    assert with_context(features, earlier_sessions(10, 3.0), DEFAULT_THRESHOLDS)["reversal_size_percent"] == 0.75
    assert with_context(features, earlier_sessions(10, 3.0), DEFAULT_THRESHOLDS)["reversals"] == 0
    # A gap of 0.3 %: one against sessions of 0.8 % (a quarter of them is 0.2), none against sessions of 3 %.
    assert context["gap"] == "gap_up"
    assert with_context(features, earlier_sessions(10, 3.0), DEFAULT_THRESHOLDS)["gap"] == "flat"
    assert with_context(features_of(sawtooth(100.0, 0.5, 6), previous_close=100.4), earlier_sessions(10, 0.8),
                        DEFAULT_THRESHOLDS)["gap"] == "gap_down"


# ── the type ──

SHAPED = {
    "trend_up": line(100.0, 101.6, MINUTES),
    "trend_down": line(100.0, 98.4, MINUTES),
    # Down a percent in the first quarter, then up to close at its high.
    "reversal_up": joined(line(100.0, 99.0, 200), line(99.0, 100.8, 640)),
    "reversal_down": joined(line(100.0, 101.0, 200), line(101.0, 99.2, 640)),
    "range": sawtooth(100.0, 0.4, 7),
    # Up nine tenths by midday, half of it given back.
    "mixed": joined(line(100.0, 100.9, 420), line(100.9, 100.45, 420)),
}


def typed_alone(points: list[float], thresholds: dict = DEFAULT_THRESHOLDS) -> dict:
    features = features_of(points)
    context = with_context(features, earlier_sessions(10, 0.8), thresholds)
    return classify(features, context, thresholds)


@pytest.mark.parametrize("wanted, shape, direction, size", [
    ("trend_up", "trend_up", "up", "expansion"),
    ("trend_down", "trend_down", "down", "expansion"),
    ("reversal_up", "reversal", "up", "expansion"),
    ("reversal_down", "reversal", "down", "expansion"),
    ("range", "range", None, "quiet"),
    ("mixed", "mixed", "up", "normal"),
])
def test_each_shape_is_named_by_its_rule_and_each_size_by_the_range(wanted, shape, direction, size):
    found = typed_alone(SHAPED[wanted])
    assert (found["shape"], found["direction"], found["size"]) == (shape, direction, size)
    decided = [rule for rule in found["rules"] if all(check["met"] for check in rule["checks"])]
    # The rule that decided says what it compared; a mixed day says what each rule missed.
    assert bool(decided) == (shape != "mixed")
    if decided:
        assert decided[0]["shape"] == shape
    else:
        assert all(any(not check["met"] for check in rule["checks"]) for rule in found["rules"])
    for rule in found["rules"]:
        for check in rule["checks"]:
            assert set(check) == {"name", "value", "bound", "limit", "met"}


def test_a_reversal_is_looked_for_before_a_trend_and_thresholds_move_the_lines():
    # Down 0.6 first, then up 1.6: it went straight enough for a trend, but it turned first.
    dipped = joined(line(100.0, 99.4, 120), line(99.4, 101.0, 720))
    assert typed_alone(dipped)["shape"] == "reversal"
    # Asked for a deeper first move, the same day is a trend up.
    stricter = {**DEFAULT_THRESHOLDS, "reversal_excursion": 0.5}
    assert typed_alone(dipped, stricter)["shape"] == "trend_up"
    # A chop that opens and closes at its low has the place of its high and of its close of a reversal, not its one turn.
    chop = typed_alone(SHAPED["range"])
    turned = next(rule for rule in chop["rules"] if rule["shape"] == "reversal" and rule["direction"] == "down")
    assert [check["name"] for check in turned["checks"] if not check["met"]] == ["major_turns"]
    # A size is the range against the sessions before, whatever the shape.
    assert typed_alone(line(100.0, 100.4, MINUTES))["size"] == "quiet"
    assert typed_alone(line(100.0, 100.8, MINUTES))["size"] == "normal"
    assert typed_alone(line(100.0, 101.2, MINUTES))["size"] == "expansion"
    wide = {**DEFAULT_THRESHOLDS, "expansion_above": 2.5}
    assert typed_alone(line(100.0, 101.2, MINUTES), wide)["size"] == "normal"


def test_thresholds_are_checked_against_their_bounds_and_against_each_other():
    assert checked_thresholds(None) == {}
    assert checked_thresholds({"trend_walk": 3, "range_reversals": 4}) == {"trend_walk": 3.0, "range_reversals": 4}
    for wrong in ({"nope": 1}, {"trend_walk": 99}, {"trend_walk": "2"}, {"range_reversals": 2.5}, {"trend_walk": True},
                  {"range_walk": 2.5}, {"quiet_below": 1.0, "expansion_above": 1.0}, ["trend_walk"]):
        with pytest.raises(BadSettings):
            checked_thresholds(wrong)


# ── the sessions in order ──


def session_on(day: date, points: list[float], *, us: str = "open", previous: dict | None = None,
               cut: slice | None = None) -> tuple[date, dict]:
    start = bounds(DAY, day)[0]
    bars = path(points, start)
    return day, session_entry(day, WINDOWS, bars[cut] if cut else bars, previous, us=us)


def weekdays(first: date, count: int) -> list[date]:
    days, day = [], first
    while len(days) < count:
        if day.weekday() < 5:
            days.append(day)
        day = date.fromordinal(day.toordinal() + 1)
    return days


def test_sessions_are_typed_in_order_each_against_the_ones_before_it():
    days = weekdays(date(2026, 11, 2), 9)
    plain = line(100.0, 100.8, MINUTES)
    sessions = [session_on(day, plain) for day in days[:5]]
    sessions.append(session_on(days[5], SHAPED["range"]))
    sessions.append(session_on(days[6], SHAPED["trend_up"], us="closed"))        # a US holiday
    sessions.append(session_on(days[7], plain, cut=slice(0, 600)))               # the feed stopped
    sessions.append(session_on(days[8], SHAPED["reversal_up"]))
    rows = typed(sessions, "day", DEFAULT_THRESHOLDS)
    assert [row["status"] for row in rows] == ["no_context"] * 5 + ["typed", "closed", "thin", "typed"]
    assert rows[5]["type"]["shape"] == "range" and rows[5]["type"]["size"] == "quiet"
    assert rows[5]["context"]["sessions_before"] == 5 and rows[5]["weekday"] == "Monday"
    # A holiday and a thin window are not typed, and neither is part of the next median.
    assert rows[6]["type"] is None and rows[7]["type"] is None
    assert rows[8]["context"]["sessions_before"] == 6
    # What was known at its open: the session typed before it.
    assert rows[8]["before"] == {"day": days[5].isoformat(), "shape": "range", "size": "quiet"}
    assert rows[5]["before"] is None
    # Another window of the same sessions is typed on its own figures.
    assert [row["status"] for row in typed(sessions, "us", DEFAULT_THRESHOLDS)][:6] == ["no_context"] * 5 + ["typed"]


def test_an_early_close_is_typed_and_left_out_of_the_medians_and_borrowed_ranges_are_said():
    days = weekdays(date(2026, 11, 2), 3)
    plain = line(100.0, 100.8, MINUTES)
    sessions = [session_on(days[0], plain), session_on(days[1], plain, us="early_close"), session_on(days[2], plain)]
    rows = typed(sessions, "day", DEFAULT_THRESHOLDS, seed=[0.8] * 6)
    # A feed's first days are set against another provider's ranges, and say so.
    assert [row["status"] for row in rows] == ["typed", "typed", "typed"]
    assert rows[0]["context"]["borrowed"] is True and rows[0]["context"]["relative_activity"] is None
    assert [row["context"]["sessions_before"] for row in rows] == [6, 7, 7]
    assert typed(sessions, "day", DEFAULT_THRESHOLDS)[2]["status"] == "no_context"


def test_a_session_under_way_is_shown_with_its_figures_so_far_and_no_type():
    days = weekdays(date(2026, 11, 2), 7)
    plain = line(100.0, 100.8, MINUTES)
    sessions = [session_on(day, plain) for day in days[:6]]
    start = bounds(DAY, days[6])[0]
    under_way = session_entry(days[6], WINDOWS, path(plain, start), None, upto=start + 4 * 3600)
    row = typed([*sessions, (days[6], under_way)], "day", DEFAULT_THRESHOLDS)[-1]
    assert row["status"] == "in_progress" and row["type"] is None
    assert row["features"]["minutes"] == 240 and row["context"]["relative_range"] is not None
    # Its US session has not begun.
    assert typed([*sessions, (days[6], under_way)], "us", DEFAULT_THRESHOLDS)[-1]["status"] == "in_progress"


def test_one_vector_per_session_in_a_fixed_order():
    days = weekdays(date(2026, 11, 2), 7)
    sessions = [session_on(day, line(100.0, 100.8, MINUTES)) for day in days[:6]]
    sessions.append(session_on(days[6], SHAPED["reversal_up"], previous={"close": 99.9, "session": "2026-11-09"}))
    row = typed(sessions, "day", DEFAULT_THRESHOLDS)[-1]
    found = vector(row)
    assert len(found) == len(VECTOR_KEYS) == 15
    by_key = dict(zip(VECTOR_KEYS, found))
    assert by_key["gap_percent"] == pytest.approx(0.1001, abs=1e-4)
    assert by_key["relative_range"] == row["context"]["relative_range"]
    assert by_key["low_fraction"] == pytest.approx(199 / 840, abs=1e-4)
    assert by_key["reversals"] == row["context"]["reversals"]
    # Not known yet (twenty sessions of activity): its place is kept.
    assert by_key["relative_activity"] is None
    assert all(value is None or isinstance(value, (int, float)) for value in found)


# ── thresholds from the sessions there are ──


def test_thresholds_are_suggested_from_enough_sessions_and_the_types_counted():
    draws = random.Random(3)
    days = weekdays(date(2026, 6, 1), 70)
    sessions = []
    for day in days:
        points = [100.0]
        drift = draws.choice((-0.0015, 0.0, 0.0, 0.0015))
        step = draws.choice((0.01, 0.02, 0.03))
        for _ in range(MINUTES):
            points.append(points[-1] + drift + draws.gauss(0, step))
        sessions.append(session_on(day, points))
    rows = typed(sessions, "day", DEFAULT_THRESHOLDS)
    counted = frequencies(rows)
    assert counted["typed"] == 65 and sum(counted["shapes"].values()) == 65 and sum(counted["sizes"].values()) == 65
    suggested = suggested_thresholds(rows)
    assert set(suggested) == {"quiet_below", "expansion_above", "trend_walk", "range_walk", "range_reversals"}
    assert suggested["quiet_below"] < suggested["expansion_above"] and suggested["range_walk"] < suggested["trend_walk"]
    # About a quarter of the sessions quiet and a quarter expansions, once adopted.
    adopted = frequencies(typed(sessions, "day", {**DEFAULT_THRESHOLDS, **suggested}))
    assert 10 <= adopted["sizes"]["quiet"] <= 23 and 10 <= adopted["sizes"]["expansion"] <= 23
    # Too few sessions to read anything from.
    assert suggested_thresholds(rows[:30]) is None


def test_a_moment_is_said_in_utc():
    entry = session_entry(SESSION, WINDOWS, path(line(100.0, 101.0, MINUTES)), None)
    assert entry["windows"]["day"]["start"] == "2026-11-04T07:00:00Z"
    assert entry["windows"]["day"]["end"] == datetime.fromtimestamp(END, timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
