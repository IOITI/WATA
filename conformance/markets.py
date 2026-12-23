"""
Days of an index and its turbos, made up, with everything that goes wrong on the recorded ones: a turbo Saxo stops
quoting for a while or for good, a quote that stands still while the index moves, one knocked out, one without an ask,
the recorder's own silences.

Nothing here was recorded: the repository is public. The prices are a walk from a seed, a turbo's the index's distance to
its knock-out level at about 0.0086 € a point, quoted again every 30 seconds or so, as Saxo's are.
"""

import dataclasses
from datetime import date, datetime, timedelta

import pytz

STEP = 10
EUROS_A_POINT = 0.0086


@dataclasses.dataclass
class Turbo:
    id: int
    direction: str
    level: float
    symbol: str | None
    issuer: str | None
    # (ts, bid open, high, low, close, ask open, ask close, minutes of delay), an ask None when there is none.
    bars: list[tuple]


@dataclasses.dataclass
class Day:
    day: date
    start: int
    end: int
    # (ts, bid open, high, low, close, ask open, high, low, close, quotes received), as the Capital.com feed keeps them.
    index: list[tuple]
    turbos: list[Turbo]
    # The boundaries the recorder was listening at, None when it says nothing of the day.
    listened: set[int] | None


def day_bounds(day: date, zone: str) -> tuple[int, int]:
    place = pytz.timezone(zone)
    midnight = lambda one: int(place.localize(datetime(one.year, one.month, one.day)).timestamp())  # noqa: E731
    return midnight(day), midnight(day + timedelta(days=1))


def a_walk(draw, start: int, bars: int, level: float, trouble: float = 1) -> list[tuple]:
    """The index, ten seconds at a time: calm, then not, a jump now and then, some seconds without a quote."""
    rows, step, away = [], draw.choice((2, 6, 12)), 0
    for place in range(bars):
        if draw.random() < 0.01:
            step = draw.choice((1, 4, 10, 25))
        if draw.random() < 0.003 * trouble:
            level += draw.choice((-1, 1)) * draw.uniform(60, 250)
        opened = round(level, 1)
        points = [round(level + draw.gauss(0, step), 1) for _ in range(3)]
        level = points[-1]
        high, low = max(opened, *points), min(opened, *points)
        quotes = draw.choice((0, 1, 5, 9, 14)) if draw.random() < 0.1 else draw.randint(3, 40)
        bid = (opened, high, low, points[-1])
        ask = tuple(round(price + 1.4, 1) for price in bid)
        if draw.random() < 0.004:
            ask = (None, None, None, None)
        away = max(0, away - 1) or (draw.choice((1, 1, 1, 2, 5, 40)) if draw.random() < 0.02 else 0)
        if away:
            continue  # the feed was not there
        rows.append((start + place * STEP, *bid, *ask, quotes))
    return rows


def a_turbo(draw, number: int, direction: str, index: list[tuple], level: float, silent: set[int], trouble: float = 1) -> Turbo:
    """A turbo's bars over that walk: its quote renewed now and then, standing between, missing at times."""
    sign, spread = (1, -1)[direction == "short"], draw.choice((0.01, 0.01, 0.02, 0.05, 0.12))
    digits, euros = draw.choice((2, 2, 2, 3)), EUROS_A_POINT * draw.uniform(0.96, 1.04)
    worth = lambda price: max(0.0, round((price - level) * sign * euros, digits))  # noqa: E731
    bars, standing, frozen, hole = [], None, 0, 0
    first = draw.randrange(0, max(1, len(index) // 3)) if draw.random() < 0.4 else 0
    ends = draw.randrange(len(index) // 2, len(index)) if index and draw.random() < 0.25 else len(index)
    late = 15 if draw.random() < 0.06 else 0
    for place, row in enumerate(index):
        ts, _, high, low, close = row[:5]
        if place < first or ts in silent:
            continue
        knocked = low <= level if sign > 0 else high >= level
        if place >= ends or knocked:
            break
        frozen, hole = max(0, frozen - 1), max(0, hole - 1)
        if draw.random() < 0.004 * trouble:
            frozen = draw.randint(8, 60)
        if draw.random() < 0.006 * trouble:
            hole = draw.choice((1, 2, 6, 30, 70))
        if hole:
            continue
        opened = standing if standing is not None else worth(row[1])
        renewed = standing is None or not frozen and draw.random() < 0.35
        closed = worth(close) if renewed else opened
        between = [worth(price) for price in (high, low)] if renewed and draw.random() < 0.15 else []
        asks = [round(opened + spread, 3), round(closed + spread, 3)]
        if draw.random() < 0.01:
            asks[draw.randrange(2)] = None
        bars.append((ts, opened, max(opened, closed, *between), min(opened, closed, *between), closed, *asks,
                     late if draw.random() < 0.98 else 15 - late))
        standing = closed
        if draw.random() < 0.01:
            standing = None  # what comes next opens on a quote of its own
    return Turbo(number, direction, level, draw.choice((None, f"T{number}:xpar")), draw.choice((None, "Issuer A", "Issuer B")), bars)


def a_day(draw, day: date, zone: str, *, hour: int, minutes: int, level: float, turbos: int, trouble: float = 1) -> Day:
    """A day traded from ``hour``, local time, for so many minutes; ``trouble`` times as much goes wrong as on most."""
    start, end = day_bounds(day, zone)
    opens = int(pytz.timezone(zone).localize(datetime(day.year, day.month, day.day, hour)).timestamp())
    index = a_walk(draw, opens, minutes * 60 // STEP, level, trouble)
    moments = [opens + place * STEP for place in range(minutes * 60 // STEP)]
    silent: set[int] = set()
    for _ in range(draw.choice((0, 0, 1, 2)) if trouble <= 1 else 6):
        if moments:
            begins = draw.choice(moments)
            silent |= set(range(begins, begins + STEP * draw.choice((1, 3, 12, 60)), STEP))
    found = []
    for number in range(turbos):
        direction = draw.choice(("long", "short"))
        away = draw.choice((60, 150, 400, 600, 700, 800, 1000, 1500))
        knock = round(level - away if direction == "long" else level + away, draw.choice((0, 1)))
        found.append(a_turbo(draw, number + 1, direction, index, knock, silent, trouble))
    listened = {moment for moment in moments if moment not in silent} if draw.random() < 0.8 else None
    return Day(day, start, end, index, [one for one in found if one.bars], listened)
