"""
What ``internal/backtest/edge`` and ``internal/backtest/regimes`` must answer: how an asset moved after a run's entries, and
what kind of day each day was.

An asset is made up as a walk, a character for each ten seconds: how many tenths it went from the bar before, from "a" for 12
down to "y" for 12 up, or "." when it was not quoted.
"""

import json
from array import array
from datetime import date, timedelta

from conformance.reference import answers, heard

EDGE = "internal/backtest/edge"
REGIMES = "internal/backtest/regimes"

ZONES = ("Europe/Paris", "America/New_York", "Asia/Kolkata")
# Days among others: those the clocks change on, in Europe and in New York, and some with a release or two.
DAYS = ("2026-10-14", "2026-10-15", "2026-10-25", "2026-11-01", "2026-03-08", "2026-03-29", "2026-12-04", "2026-01-28", "2025-12-18", "2026-11-13")


def written(answer) -> str:
    """An answer as a run writes it in a file."""
    return json.dumps(answer, separators=(",", ":"))


def an_asset(draw, start: int, bars: int) -> dict:
    """A walk from ``start``, with stretches where nothing was quoted: seconds, two minutes, or half an hour."""
    calm = draw.choice((0, 1, 3, 12))
    steps = "".join(chr(ord("m") + draw.randint(-calm, calm)) for _ in range(bars))
    for _ in range(draw.choice((0, 0, 1, 3))):
        first, count = draw.randrange(max(bars, 1)), draw.choice((1, 5, 11, 12, 13, 180))
        steps = steps[:first] + "." * len(steps[first:first + count]) + steps[first + count:]
    return {"start": start, "tenths": draw.choice((250_000, 206_543, 9)), "steps": steps}


def series_of(asset: dict | None):
    from src.backtest.data import AssetSeries

    if asset is None:
        return None
    found, tenths = AssetSeries(ts=array("q"), close=array("d")), asset["tenths"]
    for place, step in enumerate(asset["steps"]):
        if step == ".":
            continue
        tenths = max(1, tenths + ord(step) - ord("m"))
        found.ts.append(asset["start"] + place * 10)
        found.close.append(tenths / 10)
    return found


def a_moment(draw, asset: dict) -> float:
    """A moment of the asset's bars, or around them: on a bar's edge, or a hair from it, or anywhere."""
    stops = [place for place in range(1, len(asset["steps"])) if asset["steps"][place] == "." != asset["steps"][place - 1]]
    if stops and draw.random() < 0.3:  # two minutes after a last quote, or as long before as a move is read at
        return asset["start"] + draw.choice(stops) * 10 + draw.choice((119.999, 120, 120.001, 130)) - draw.choice((0, 0, 60, 300, 900))
    at = asset["start"] + draw.randint(-20, len(asset["steps"]) + 20) * 10
    return at + draw.choice((0, 0.0, 1.0, 4.999999, 9.999999, 0.000001, draw.random() * 10))


# ── the moves after a signal ──


@answers(EDGE, "moves", count=40)
def moves(draw, count):
    from src.backtest.edge import move_at, moves_after

    for _ in range(count):
        asset = an_asset(draw, 1_760_428_800, draw.choice((0, 1, 40, 900)))
        series, asked = series_of(asset), []
        for _ in range(12):
            moment, direction = a_moment(draw, asset), draw.choice(("long", "short"))
            found = moves_after(series, moment, direction)
            assert found is None or all(found[minutes][0] == move_at(series, moment, direction, minutes) for minutes in found)
            asked.append({"at": float(moment), "direction": direction, "want": None if found is None else [
                {"minutes": minutes, "end": end, "best": best, "worst": worst} for minutes, (end, best, worst) in found.items()]})
        yield {"asset": asset, "asked": asked}


@answers(EDGE, "report", count=24)
def report(draw, count):
    from src.backtest.clock import TradingClock
    from src.backtest.edge import EdgeMeter, headline
    from src.backtest.simulator import SignalEvent

    for _ in range(count):
        clock = TradingClock(draw.choice(ZONES))
        meter, days, fates, kinds, number = EdgeMeter(clock), [], {}, {}, 0
        for day in sorted(draw.sample(DAYS, draw.choice((0, 1, 1, 2, 4)))):
            begins, ends = clock.day_bounds(date.fromisoformat(day))
            asset = None if draw.random() < 0.1 else an_asset(draw, draw.randrange(begins, ends - 14_400, 10), draw.choice((0, 300, 1100, 1100)))
            events = []
            for _ in range(draw.choice((0, 1, 3, 9))):
                number += 1
                moment = a_moment(draw, asset or {"start": begins, "steps": "." * 1000})
                if events and draw.random() < 0.3:  # as the window of the one before ends, or a hair sooner
                    moment = events[-1]["at"] + draw.choice((60, 300, 900)) - draw.choice((0, 0, 0.001))
                events.append({"id": number, "action": draw.choice(("long", "long", "short", "close-position", "close-long")), "at": float(moment)})
                if draw.random() < 0.8:
                    fates[number] = draw.choice(("executed", "refused", "failed"))
            meter.add_day(day, series_of(asset), [SignalEvent(id=event["id"], source="pine", action=event["action"], arrived_at=event["at"], alert_at=event["at"],
                                                             indice="us100") for event in events])
            days.append({"day": day, "asset": asset, "events": events})
            if draw.random() < 0.8:
                kinds[day] = {"shape": draw.choice((None, "trend_up", "range")), "us_open": draw.choice((None, "Open rose", "é")), "news": "No news"}
        found = meter.report(fates, kinds)
        yield {"zone": clock.name, "days": days, "fates": {str(number): fate for number, fate in fates.items()}, "kinds": kinds,
               "want": written(found), "headline": written(headline(found))}


# ── the kind of day ──


@heard(REGIMES, "labels", "src.backtest.regimes:label_days", "tests/test_backtest_regimes.py")
def labels_asked(features, kinds=None):
    from src.backtest.regimes import label_days

    asked = {day: {"us_open_move_percent": found["us_open_move_percent"], "news": found["news"]} for day, found in features.items()}
    handed = {day: written((kinds or {}).get(day)) for day in asked}
    label_days(asked, kinds)
    return {"days": [{"move": found["us_open_move_percent"], "news": found["news"], "handed": handed[day], "kind": written(found["kind"]),
                      "labels": written(found["labels"])} for day, found in asked.items()]}


@answers(REGIMES, "labels", count=20)
def labels(draw, count):
    for _ in range(count):
        features, kinds = {}, {}
        for place in range(12):
            day = (date(2026, 10, 1) + timedelta(days=place)).isoformat()
            features[day] = {"us_open_move_percent": draw.choice((None, 0.0, -0.0, 0.2, -0.2, 0.201, -0.201, round(draw.uniform(-1, 1), 3))),
                             "news": draw.choice(([], ["FOMC"], ["CPI", "PCE"], ["NFP"]))}
            handed = draw.choice((None, "trend_up", ["shape"], {}, {"session": day, "shape": draw.choice((None, "trend_up", 3, "")), "size": "quiet", "gap": None},
                                  {"gap": "gap_up", "why": {"minutes": 12.5}}))
            if draw.random() < 0.8:
                kinds[day] = handed
        yield labels_asked(features, draw.choice((kinds, kinds, None)))


@answers(REGIMES, "day", count=60)
def a_day(draw, count):
    from src.backtest import regimes
    from src.backtest.clock import TradingClock

    calendar = regimes.read_calendar()
    for number in range(count):
        day, clock = date.fromisoformat(draw.choice(DAYS)), TradingClock(draw.choice(ZONES))
        hours = draw.choice(((8, 22), (9, 22), (2, 16), (0, 24), (13, 25), (15, 17), (14, 15), (9, 9), (22, 8)))
        bounds = regimes.session(day, clock, *hours)
        around = draw.choice((bounds[0], bounds[1] - 3000, regimes.us_open(day) - 900))
        asset = None if draw.random() < 0.05 else an_asset(draw, int(around) + 10 * draw.randint(-60, 10), draw.choice((0, 29, 30, 45, 600, 1500)))
        series, previous = series_of(asset), draw.choice((None, 0.0, 24_900.0, round(draw.uniform(20_000, 26_000), 1)))
        found = regimes.day_features(series, previous, day, bounds, calendar.on(day))
        yield {"day": day.isoformat(), "zone": clock.name, "hours": hours, "asset": asset, "previous": previous, "start": int(bounds[0]), "end": int(bounds[1]),
               "close": regimes.session_close(series, bounds), "want": written(found)}


@answers(REGIMES, "session", count=12)
def a_session(draw, count):
    """A day's US open, and where moments stand against it."""
    from src.backtest import regimes

    for number in range(count):
        day = date.fromisoformat(DAYS[number]) if number < len(DAYS) else date(2024, 1, 1) + timedelta(days=draw.randrange(1400))
        opens, asked = regimes.us_open(day), []
        for minutes in (-61, -60, -1, 0, 59, 60, 239, 240, 389, 390, draw.randint(-900, 900)):
            moment = opens + minutes * 60 + draw.choice((0.0, 59.999, draw.uniform(0, 60)))
            after = regimes.minutes_after_open(moment, day)
            asked.append({"at": moment, "after": after, "part": regimes.session_part(after)})
        yield {"day": day.isoformat(), "open": opens, "asked": asked}
