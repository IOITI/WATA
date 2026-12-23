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


@dataclasses.dataclass(frozen=True)
class Trouble:
    """How often each thing goes wrong: at each ten seconds, but for the silences of a day and the turbos that end."""

    jumps: float = 0.003
    frozen: float = 0.004
    holes: float = 0.006
    silences: tuple = (0, 0, 1, 2)
    ends: float = 0.25
    away: float = 0.02  # the index itself is not quoted
    gaps: tuple = (1, 1, 1, 2, 5, 40)  # for so many times ten seconds
    calm: tuple = (2, 6, 12)  # how far the index goes in a few seconds as the day begins, then later
    steps: tuple = (1, 4, 10, 25)
    cut: float = 0.0  # the recorder stops for the rest of the day
    stays: float = 0.8  # a turbo is still quoted on the next one
    levels: tuple = (60, 150, 400, 600, 700, 800, 1000, 1500)  # how far from the index the turbos' are


USUAL = Trouble()
HOLES = Trouble(holes=0.05, frozen=0.0)
FROZEN = Trouble(holes=0.0, frozen=0.05, jumps=0.01, away=0.05, steps=(0.1, 1, 10, 25))
KNOCKS = Trouble(jumps=0.02, ends=0.8)
SILENT = Trouble(silences=(4, 9))
FALLS = Trouble(jumps=0.0, ends=0.0, silences=(0,), calm=(12, 20), steps=(12, 25), levels=(60, 100, 150))  # to a knock-out level step by step
LOST = Trouble(cut=0.8, jumps=0.02, stays=0.4, levels=(60, 150, 400))
AWAY = Trouble(away=0.03, gaps=(5, 40, 90), frozen=0.05, holes=0.02)
STILL = Trouble(silences=(4, 9), frozen=0.08, stays=0.4)  # the same quote on both sides of a silence
LEAPS = Trouble(jumps=0.15, levels=(300, 400, 600), ends=0.0)
TROUBLES = (HOLES, FROZEN, KNOCKS, SILENT, FALLS, FALLS, LOST, AWAY, STILL)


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
    moments: list[int] = dataclasses.field(default_factory=list)  # the ten seconds of its session


def day_bounds(day: date, zone: str) -> tuple[int, int]:
    place = pytz.timezone(zone)
    midnight = lambda one: int(place.localize(datetime(one.year, one.month, one.day)).timestamp())  # noqa: E731
    return midnight(day), midnight(day + timedelta(days=1))


def a_walk(draw, start: int, bars: int, level: float, trouble: Trouble = USUAL, cut: int | None = None) -> tuple[list[tuple], list[tuple]]:
    """
    The index, ten seconds at a time: calm, then not, a jump now and then. Where it went, and what its feed says of it:
    some seconds without a quote. It goes far once the recorder has stopped.
    """
    rows, seen, step, away = [], [], draw.choice(trouble.calm), 0
    for place in range(bars):
        if draw.random() < 0.01:
            step = draw.choice(trouble.steps)
        if cut is not None and start + place * STEP >= cut:
            step = 40
        if draw.random() < trouble.jumps:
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
        away = max(0, away - 1) or (draw.choice(trouble.gaps) if draw.random() < trouble.away else 0)
        rows.append((start + place * STEP, *bid, *ask, quotes))
        if not away:
            seen.append(rows[-1])
    return rows, seen


def a_turbo(draw, number: int, direction: str, level: float) -> Turbo:
    return Turbo(number, direction, level, draw.choice((None, f"T{number}:xpar")), draw.choice((None, "Issuer A", "Issuer B")), [])


def quoted(draw, turbo: Turbo, index: list[tuple], silent: set[int], trouble: Trouble = USUAL) -> Turbo:
    """The turbo over that walk: its quote renewed now and then, standing between, missing at times."""
    sign, spread = (1, -1)[turbo.direction == "short"], draw.choice((0.01, 0.01, 0.02, 0.05, 0.12))
    digits, euros = draw.choice((2, 2, 2, 3)), EUROS_A_POINT * draw.uniform(0.96, 1.04)
    worth = lambda price: max(0.0, round((price - turbo.level) * sign * euros, digits))  # noqa: E731
    bars, standing, frozen, hole = [], None, 0, 0
    first = draw.randrange(0, max(1, len(index) // 3)) if draw.random() < 0.3 else 0
    ends = draw.randrange(len(index) // 2, len(index)) if index and draw.random() < trouble.ends else len(index)
    late = 15 if draw.random() < 0.06 else 0
    for place, row in enumerate(index):
        ts, _, high, low, close = row[:5]
        if place < first or ts in silent:
            continue
        if place >= ends or (low <= turbo.level if sign > 0 else high >= turbo.level):
            break
        frozen, hole = max(0, frozen - 1), max(0, hole - 1)
        if draw.random() < trouble.frozen:
            frozen = draw.randint(8, 60)
        if draw.random() < trouble.holes:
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
    return dataclasses.replace(turbo, bars=bars)


def a_day(draw, day: date, zone: str, *, hour: int, minutes: int, level: float, turbos: int, trouble: Trouble = USUAL,
          before: "Day | None" = None) -> Day:
    """
    A day traded from ``hour``, local time, for so many minutes. ``before``: the day before it, whose index goes on where it
    was and whose turbos are quoted again, most of them.
    """
    start, end = day_bounds(day, zone)
    opens = int(pytz.timezone(zone).localize(datetime(day.year, day.month, day.day, hour)).timestamp())
    if before is not None and before.index:
        level = before.index[-1][4]
    moments = [opens + place * STEP for place in range(minutes * 60 // STEP)]
    cut = draw.choice(moments[len(moments) // 2:]) if moments and draw.random() < trouble.cut else None
    walk, index = a_walk(draw, opens, len(moments), level, trouble, cut)
    silent: set[int] = set()
    for _ in range(draw.choice(trouble.silences)):
        if moments:
            begins = draw.choice(moments)
            silent |= set(range(begins, begins + STEP * draw.choice((1, 3, 12, 60)), STEP))
    if cut is not None:
        silent |= set(range(cut, end, STEP))
    if before is None:
        known = []
        for number in range(turbos):
            direction = draw.choice(("long", "short"))
            away = draw.choice(trouble.levels)
            known.append(a_turbo(draw, number + 1, direction, round(level - away if direction == "long" else level + away, draw.choice((0, 1)))))
    else:
        known = [one for one in before.turbos if draw.random() < trouble.stays]
    found = [quoted(draw, one, walk, silent, trouble) for one in known]
    listened = {moment for moment in moments if moment not in silent} if draw.random() < 0.8 else None
    return Day(day, start, end, index, [one for one in found if one.bars], listened, moments)


def some_days(draw, first: date, zone: str, count: int, *, hour: int, minutes: int, level: float, turbos: int,
              troubles: tuple = (USUAL,)) -> list[Day]:
    """Days that follow one another, their turbos the same ones."""
    days: list[Day] = []
    for later in range(count):
        days.append(a_day(draw, first + timedelta(days=later), zone, hour=hour, minutes=minutes, level=level, turbos=turbos,
                          trouble=draw.choice(troubles), before=days[-1] if days and days[-1].turbos else None))
    return days
