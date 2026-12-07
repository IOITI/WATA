"""
What kind of day each session of an index was, for the Market days page: its figures window by window, what was
known of it at its open, and its type. Pure: the caller reads the bars and keeps what this makes
(src/admin/market_days_service.py).

**Windows.** A session is a weekday of the market's own timezone, read through windows written in that timezone:
the rules' trading hours (``day``), from their start to the US open (``before_us``) and the US cash session
(``us``, 9:30 to 16:00 in New York). Nothing here is read on the trading timezone's clock: the weeks Europe and the
US change clocks apart, a window keeps its New York hours.

**What is stored** (``window_features``) says nothing of other days but the close before it: open, high, low,
close, range, realised volatility, how straight the price went, where it closed, its first hour, when its high and
low came, its average price weighted by quote activity, and its turns counted at fixed sizes. Prices are the middle
of bid and ask, a minute at a time. The index has no traded volume: ``updates`` counts quote changes, so the average
price is weighted by quote activity (it stands in for a VWAP, and is named so), and the activity of a session is
compared with its own provider's sessions only.

**What is worked out when read** (``typed``) needs the sessions before: the range against the median of the ten
before it, the activity against the twenty before, the turns counted at a quarter of that median range (a size known
before the open, where a share of the day's own range would make every day turn as often), the gap against it, and
the type. So a session computed again changes nothing of the others, and a threshold changed rewrites nothing.

**The type** is a shape (trend up, trend down, reversal, range, mixed) and a size (quiet, normal, expansion). Both
are known only once the session is over: they explain a day, they cannot choose a strategy for it. What was known at
the open is kept beside them (the gap, the session before, the weekday, the releases scheduled). A reversal is one
turn: an early extreme far from the open, then a close across the range, and no more than one turn of half the
window's own range on the way (a chop that happens to open and close at its low is a range, not a reversal).

**How straight the price went** is Kaufman's efficiency ratio on five-minute closes: the move from first to last
over the sum of the moves on the way. A price that moves at random gives about one over the square root of the number
of steps, so the ratio alone says more of a window's length than of the day: ``efficiency_walk`` is the ratio times
that square root, about 1 for a random walk whatever the window, 2 and more for a day that went one way.
"""

import math
from bisect import bisect_left
from dataclasses import asdict, dataclass
from datetime import date, datetime, time, timedelta, timezone
from statistics import median
from zoneinfo import ZoneInfo

FEATURES_VERSION = 2

NEW_YORK = "America/New_York"
US_OPEN, US_CLOSE = "09:30", "16:00"
MINUTE = 60
# Five-minute closes make the realised volatility and the efficiency, as the runs' own "kind of day" does.
STEP_SECONDS = 300
# A close older than this at a five-minute boundary is no price there.
STALE_SECONDS = 300
# Fewer whole minutes than this: no figures for the window.
LEAST_BARS = 10
FIRST_HOUR_MINUTES = 60
# What a session looked like this many minutes in, kept for every past session: what days like it became.
EARLY_MINUTES = (30, 60)
# The sizes turns are counted at, in percent of the window's open; the one read is chosen when read.
REVERSAL_LADDER = (0.1, 0.15, 0.2, 0.3, 0.4, 0.5, 0.75, 1.0)
# A crossing of the average price counts once the close is this far past it, in percent: not noise on the line.
CROSS_BAND_PERCENT = 0.02
# The close a gap is measured against comes from the session before, at most this many days back.
PREVIOUS_CLOSE_DAYS = 7
# The price at the US close is the last one of the half hour before it.
REFERENCE_MINUTES = 30

# The sessions before a figure is set against.
RANGE_SESSIONS, ACTIVITY_SESSIONS = 10, 20
# Fewer complete sessions before it than this: its range has nothing to be set against, so no type.
LEAST_CONTEXT = 5
# A window without this share of its minutes, or with a hole this long, is not typed nor counted in a median.
MIN_COVERAGE = 0.9
LONGEST_HOLE_MINUTES = 15

SHAPES = ("trend_up", "trend_down", "reversal", "range", "mixed")
SIZES = ("quiet", "normal", "expansion")
GAPS = ("gap_down", "flat", "gap_up")
WEEKDAYS = ("Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday")

US_OPEN_DAY, US_EARLY_CLOSE, US_CLOSED = "open", "early_close", "closed"
# Why a window has no type.
TYPED, IN_PROGRESS, NO_BARS, THIN, NO_CONTEXT, CLOSED = "typed", "in_progress", "no_bars", "thin", "no_context", "closed"

# Each threshold: its default, its bounds, and what it is. Changed from the page, kept in its settings file.
THRESHOLDS = {
    "trend_walk": (2.0, 0.5, 10.0, "A trend went at least this straight (efficiency × √steps; 1 is a random walk)"),
    "trend_body": (0.6, 0.1, 1.0, "A trend's move from open to close took at least this share of its range"),
    "trend_close": (0.7, 0.5, 1.0, "A trend up closed at least this high in its range (a trend down, as low)"),
    "range_walk": (0.6, 0.05, 5.0, "A range went at most this straight"),
    "range_body": (0.3, 0.0, 1.0, "A range's move from open to close took at most this share of its range"),
    "range_reversals": (3, 0, 50, "A range turned at least this many times"),
    "reversal_excursion": (0.35, 0.05, 1.0, "A reversal first went this share of the range away from its open"),
    "reversal_early": (0.5, 0.05, 1.0, "That first extreme came in this first share of the window"),
    "reversal_close": (0.65, 0.5, 1.0, "It then closed at least this far across the range from that extreme"),
    "reversal_retrace": (0.6, 0.1, 5.0, "And took back at least this share of its first move"),
    "reversal_turns": (1, 0, 10, "And turned at most this many times by half of its own range: one turn, not a chop"),
    "quiet_below": (0.7, 0.1, 1.0, "A quiet session's range is under this share of the median of the ten before"),
    "expansion_above": (1.4, 1.0, 5.0, "An expansion's range is over this share of it"),
    "gap_share": (0.25, 0.0, 2.0, "A gap is an open this share of that median range away from the close before"),
    "reversal_size": (0.25, 0.05, 1.0, "Turns are counted at this share of that median range"),
}
WHOLE_THRESHOLDS = ("range_reversals", "reversal_turns")
DEFAULT_THRESHOLDS = {name: entry[0] for name, entry in THRESHOLDS.items()}

# One vector per session and window, in this order, for the days that look alike (not built yet): each is a number
# of the window alone or of what came before it.
VECTOR_KEYS = (
    "gap_percent", "range_percent", "relative_range", "volatility_percent", "efficiency_walk", "close_location",
    "body_share", "change_percent", "first_hour_share", "high_fraction", "low_fraction", "above_average_share",
    "average_crosses", "reversals", "relative_activity",
)


class BadSettings(ValueError):
    """A window or a threshold that cannot be: said to whoever wrote it."""


@dataclass(frozen=True)
class Window:
    """A stretch of a session, written in the market's own time; its end may be another city's (the US open)."""

    name: str
    label: str
    start: str
    end: str
    timezone: str
    end_timezone: str | None = None

    def to_dict(self) -> dict:
        return asdict(self)


def _clock(text: str) -> tuple[int, int]:
    try:
        hour, minute = (int(part) for part in str(text).split(":"))
    except ValueError:
        raise BadSettings(f"A time is HH:MM, not {text!r}") from None
    if not (0 <= minute < 60 and (0 <= hour < 24 or (hour, minute) == (24, 0))):
        raise BadSettings(f"A time is 00:00 to 24:00, not {text!r}")
    return hour, minute


def _zone(name: str) -> ZoneInfo:
    try:
        return ZoneInfo(name)
    except (KeyError, ValueError):
        raise BadSettings(f"No timezone named {name!r}") from None


def _moment(day: date, text: str, zone_name: str) -> float:
    hour, minute = _clock(text)
    if hour == 24:
        day, hour = day + timedelta(days=1), 0
    return datetime.combine(day, time(hour, minute), _zone(zone_name)).timestamp()


def default_windows(hours: tuple[str, int, int]) -> list[Window]:
    """The three windows of a session, from the rules' trading hours ``(timezone, start hour, end hour)``."""
    zone, start_hour, end_hour = hours
    start, end = f"{start_hour:02d}:00", f"{min(end_hour, 24):02d}:00"
    return [
        Window("day", "Trading hours", start, end, zone),
        Window("before_us", "Before the US open", start, US_OPEN, zone, NEW_YORK),
        Window("us", "US session", US_OPEN, US_CLOSE, NEW_YORK),
    ]


def checked_windows(written) -> list[Window]:
    """Windows as a settings file writes them; refused in words."""
    if not isinstance(written, list) or not 1 <= len(written) <= 6:
        raise BadSettings("One to six windows")
    windows, names = [], set()
    for entry in written:
        if not isinstance(entry, dict):
            raise BadSettings("A window is an object")
        name, label = str(entry.get("name") or ""), str(entry.get("label") or "").strip()
        if not name.replace("_", "").isalnum() or not name.islower() or len(name) > 24 or name in names:
            raise BadSettings(f"A window's name is lower-case letters, digits and _, each once: {name!r}")
        if not label or len(label) > 40:
            raise BadSettings("A window has a label of 40 characters at most")
        names.add(name)
        window = Window(name, label, str(entry.get("start")), str(entry.get("end")), str(entry.get("timezone")),
                        entry.get("end_timezone") or None)
        _zone(window.timezone)
        if window.end_timezone:
            _zone(window.end_timezone)
        # Any Wednesday: a window that never opens is refused here, not found empty every day.
        start, end = _moment(date(2026, 1, 7), window.start, window.timezone), _moment(
            date(2026, 1, 7), window.end, window.end_timezone or window.timezone)
        if end - start < LEAST_BARS * MINUTE:
            raise BadSettings(f"The window {name!r} ends before it has {LEAST_BARS} minutes")
        windows.append(window)
    return windows


def windows_digest(windows: list[Window]) -> str:
    """What a session's stored figures were made with: other windows, and it is made again."""
    return "|".join(f"{w.name}={w.start}@{w.timezone}>{w.end}@{w.end_timezone or w.timezone}" for w in windows)


def bounds(window: Window, session: date, early_close: float | None = None) -> tuple[float, float] | None:
    """The window on ``session``, as moments; cut at an early close; None when nothing of it is left."""
    start = _moment(session, window.start, window.timezone)
    end = _moment(session, window.end, window.end_timezone or window.timezone)
    if early_close is not None:
        end = min(end, early_close)
    return (start, end) if end - start >= LEAST_BARS * MINUTE else None


def us_close(session: date, early_close: float | None = None) -> float:
    """The US cash close of ``session``: 16:00 in New York, or its early close."""
    return early_close if early_close is not None else _moment(session, US_CLOSE, NEW_YORK)


def us_open(session: date) -> float:
    return _moment(session, US_OPEN, NEW_YORK)


def session_of(moment: float, zone_name: str) -> date:
    """The day of the market's timezone a moment falls on."""
    return datetime.fromtimestamp(moment, _zone(zone_name)).date()


def is_session(day: date) -> bool:
    return day.weekday() < 5


def utc_iso(moment: float) -> str:
    return datetime.fromtimestamp(moment, timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def _rounded(value, digits: int = 4):
    return None if value is None or not math.isfinite(value) else round(value, digits)


# ── bars ──


def mid_bars(rows) -> list[tuple]:
    """
    Minute rows as the admin reads them (``BAR_COLUMNS``: a time, the bid's four prices, the ask's, quote changes)
    as ``(time, open, high, low, close, updates)`` of the middle of bid and ask; the bid alone where no ask is.
    """
    bars = []
    for t, bid_open, bid_high, bid_low, bid_close, ask_open, ask_high, ask_low, ask_close, updates in rows:
        if bid_open is None or bid_close is None:
            continue
        if None in (ask_open, ask_high, ask_low, ask_close):
            bars.append((int(t), float(bid_open), float(bid_high), float(bid_low), float(bid_close), int(updates or 0)))
        else:
            bars.append((
                int(t), (float(bid_open) + float(ask_open)) / 2, (float(bid_high) + float(ask_high)) / 2,
                (float(bid_low) + float(ask_low)) / 2, (float(bid_close) + float(ask_close)) / 2, int(updates or 0),
            ))
    return bars


def _within(bars: list[tuple], start: float, end: float) -> list[tuple]:
    """The bars whose whole minute lies in [start, end)."""
    times = [bar[0] for bar in bars]
    return bars[bisect_left(times, start):bisect_left(times, end - MINUTE + 1)]


def reference_close(bars: list[tuple], moment: float) -> float | None:
    """The price at ``moment`` (the US close): the last close of the half hour before it."""
    found = _within(bars, moment - REFERENCE_MINUTES * MINUTE, moment)
    return found[-1][4] if found else None


def zigzag(closes, threshold: float) -> list[tuple[int, str]]:
    """
    The places of the turns of ``closes`` that price left by ``threshold`` at least, high or low: the first extreme,
    each turn, and the last extreme reached. As a day's picture counts its swings (src/research/day_view.py, which a
    test holds this to).
    """
    turns: list[tuple[int, str]] = []
    trend, extreme = None, 0
    lowest = highest = 0
    for place in range(1, len(closes)):
        value = closes[place]
        if trend is None:
            lowest = place if value < closes[lowest] else lowest
            highest = place if value > closes[highest] else highest
            if value - closes[lowest] >= threshold:
                turns.append((lowest, "low"))
                trend, extreme = "up", place
            elif closes[highest] - value >= threshold:
                turns.append((highest, "high"))
                trend, extreme = "down", place
            continue
        if trend == "up":
            if value >= closes[extreme]:
                extreme = place
            elif closes[extreme] - value >= threshold:
                turns.append((extreme, "high"))
                trend, extreme = "down", place
        else:
            if value <= closes[extreme]:
                extreme = place
            elif value - closes[extreme] >= threshold:
                turns.append((extreme, "low"))
                trend, extreme = "up", place
    if trend is not None:
        turns.append((extreme, "high" if trend == "up" else "low"))
    return turns


def reversals(closes, threshold: float) -> int:
    """How many times price turned by ``threshold``: a day that went one way has none, a V has one."""
    return max(0, len(zigzag(closes, threshold)) - 2)


def _step_closes(found: list[tuple], start: float, end: float) -> list[float | None]:
    """The price at each five-minute boundary of [start, end], the open first; None where it is too old."""
    times = [bar[0] for bar in found]
    closes: list[float | None] = [found[0][1]]
    boundary = start + STEP_SECONDS
    while boundary <= end + 1e-6:
        place = bisect_left(times, boundary - MINUTE + 1) - 1
        fresh = place >= 0 and boundary - (times[place] + MINUTE) <= STALE_SECONDS
        closes.append(found[place][4] if fresh else None)
        boundary += STEP_SECONDS
    return closes


def average_line(bars: list[tuple], start: float, end: float) -> list[tuple[int, float]]:
    """
    The average price so far, minute by minute, weighted by quote activity (each minute's typical price by its
    quote changes); by minutes alone where no quote change was counted. What stands in for a VWAP.
    """
    found = _within(bars, start, end)
    weighted = sum(bar[5] for bar in found) > 0
    line, total, weight = [], 0.0, 0.0
    for t, _, high, low, close, updates in found:
        share = updates if weighted else 1
        total += (high + low + close) / 3 * share
        weight += share
        if weight > 0:
            line.append((t, total / weight))
    return line


def _average(found: list[tuple], start: float, end: float) -> dict:
    line = dict(average_line(found, start, end))
    crosses, side, above, counted = 0, 0, 0, 0
    for t, _, _, _, close, _ in found:
        average = line.get(t)
        if average is None:
            continue
        counted += 1
        above += close > average
        band = average * CROSS_BAND_PERCENT / 100
        now = 1 if close > average + band else -1 if close < average - band else side
        if side and now and now != side:
            crosses += 1
        side = now
    return {
        "average_price": _rounded(line[found[-1][0]]) if found and found[-1][0] in line else None,
        "average_weighted": sum(bar[5] for bar in found) > 0,
        "average_crosses": crosses,
        "above_average_share": _rounded(above / counted) if counted else None,
    }


def _figures(found: list[tuple], start: float, limit: float, previous_close: float | None) -> dict:
    """The figures of the bars of [start, limit): what a whole window and its first minutes both say."""
    opened, closed = found[0][1], found[-1][4]
    high_place = max(range(len(found)), key=lambda place: (found[place][2], -place))
    low_place = min(range(len(found)), key=lambda place: (found[place][3], place))
    high, low = found[high_place][2], found[low_place][3]
    spread = high - low
    steps = [value for value in _step_closes(found, start, limit) if value]
    moves = [after - before for before, after in zip(steps, steps[1:])]
    path = sum(abs(move) for move in moves)
    efficiency = abs(steps[-1] - steps[0]) / path if path > 0 else 0.0
    returns = [math.log(after / before) for before, after in zip(steps, steps[1:])]
    figures = {
        "open": _rounded(opened), "high": _rounded(high), "low": _rounded(low), "close": _rounded(closed),
        "high_minute": int((found[high_place][0] - start) // MINUTE),
        "low_minute": int((found[low_place][0] - start) // MINUTE),
        "change_percent": _rounded((closed - opened) / opened * 100),
        "range_percent": _rounded(spread / opened * 100),
        "volatility_percent": _rounded(math.sqrt(sum(value * value for value in returns)) * 100) if returns else None,
        "steps": len(moves),
        "efficiency": _rounded(efficiency) if moves else None,
        "efficiency_walk": _rounded(efficiency * math.sqrt(len(moves))) if moves else None,
        "close_location": _rounded((closed - low) / spread) if spread > 0 else 0.5,
        "body_share": _rounded(abs(closed - opened) / spread) if spread > 0 else 0.0,
        "updates": sum(bar[5] for bar in found),
    }
    figures.update(_average(found, start, limit))
    if previous_close:
        touched = next((bar for bar in found if bar[3] <= previous_close <= bar[2]), None)
        figures["gap_percent"] = _rounded((opened - previous_close) / previous_close * 100)
        figures["gap_touched_minute"] = None if touched is None else int((touched[0] - start) // MINUTE)
    else:
        figures["gap_percent"] = figures["gap_touched_minute"] = None
    return figures


def _measured(found: list[tuple], start: float, limit: float, previous_close: float | None) -> dict:
    """
    What the bars of [start, limit) say as a window of their own: its hole, its figures, its first hour and its
    turns. The whole window's, and its first minutes' (``early``): the same rules type both.
    """
    edges = [start - MINUTE, *(bar[0] for bar in found), limit]
    measured = {"longest_hole": int(max(after - before for before, after in zip(edges, edges[1:])) // MINUTE) - 1}
    measured.update(_figures(found, start, limit, previous_close))
    opened, spread = found[0][1], measured["high"] - measured["low"]
    first = _within(found, start, start + FIRST_HOUR_MINUTES * MINUTE)
    if first and limit - start >= FIRST_HOUR_MINUTES * MINUTE:
        first_range = max(bar[2] for bar in first) - min(bar[3] for bar in first)
        measured["first_hour"] = {
            "range_percent": _rounded(first_range / opened * 100),
            "share": _rounded(first_range / spread) if spread > 0 else None,
            "change_percent": _rounded((first[-1][4] - opened) / opened * 100),
        }
    else:
        measured["first_hour"] = None
    closes = [bar[4] for bar in found]
    measured["reversals"] = {f"{size:g}": reversals(closes, opened * size / 100) for size in REVERSAL_LADDER}
    # The turns of half the window's own range: one for a V, a dozen for a chop of the same range.
    measured["major_turns"] = reversals(closes, spread / 2) if spread > 0 else 0
    return measured


def window_features(bars: list[tuple], start: float, end: float, previous_close: float | None = None,
                    upto: float | None = None) -> dict:
    """
    The figures of a window of minute ``bars`` (``mid_bars``). ``previous_close`` is the close its gap is measured
    against. ``upto`` reads a session still under way: only the minutes over by then count, and the answer is the
    one the window would give if it ended there (``partial``). ``early`` keeps the window as it stood 30 and 60
    minutes in, each the whole set of figures a window that ended there would have (since ``FEATURES_VERSION`` 2:
    the type's own rules read them, src/admin/market_day_early.py).
    """
    limit = end if upto is None else max(start, min(end, upto - (upto - start) % MINUTE))
    found = _within(bars, start, limit)
    minutes = int((limit - start) // MINUTE)
    features = {
        "start": utc_iso(start), "end": utc_iso(end), "minutes": minutes, "bars": len(found),
        "coverage": _rounded(len(found) / minutes) if minutes else 0.0,
    }
    if limit < end:
        features["partial"] = True
    if len(found) < LEAST_BARS:
        return features
    features.update(_measured(found, start, limit, previous_close))
    early = {}
    for minutes_in in EARLY_MINUTES:
        cut = start + minutes_in * MINUTE
        head = _within(found, start, cut)
        if cut <= limit and len(head) >= LEAST_BARS:
            early[str(minutes_in)] = {
                "minutes": minutes_in, "bars": len(head), "coverage": _rounded(len(head) / minutes_in),
                **_measured(head, start, cut, previous_close),
            }
    features["early"] = early
    return features


def session_entry(session: date, windows: list[Window], bars: list[tuple], previous: dict | None, *,
                  us: str = US_OPEN_DAY, early_close: float | None = None, upto: float | None = None) -> dict:
    """
    A session's stored entry: each window's figures, the price at the US close (what the next session's gap is
    measured against), and what the US market did that day. ``previous`` is ``{"close", "session"}`` of the session
    before, or None.
    """
    close_before = (previous or {}).get("close")
    entry = {"v": FEATURES_VERSION, "us": us, "previous": previous, "windows": {}}
    for window in windows:
        found = bounds(window, session, early_close)
        if found is not None:
            entry["windows"][window.name] = window_features(bars, found[0], found[1], close_before, upto)
    closing = us_close(session, early_close)
    price = None if upto is not None and upto < closing else reference_close(bars, closing)
    entry["close"] = None if price is None else {"price": _rounded(price), "at": utc_iso(closing)}
    return entry


# ── what the sessions before say ──


def checked_thresholds(written) -> dict:
    """The thresholds a settings file changes, each within its bounds; the others are the defaults."""
    if written is None:
        return {}
    if not isinstance(written, dict):
        raise BadSettings("The thresholds are an object")
    checked = {}
    for name, value in written.items():
        if name not in THRESHOLDS:
            raise BadSettings(f"No threshold named {name!r}")
        _, low, high, _ = THRESHOLDS[name]
        whole = name in WHOLE_THRESHOLDS
        if isinstance(value, bool) or not isinstance(value, int if whole else (int, float)) or not low <= value <= high:
            raise BadSettings(f"{name} is {'a whole number ' if whole else ''}from {low:g} to {high:g}")
        checked[name] = value if whole else float(value)
    merged = {**DEFAULT_THRESHOLDS, **checked}
    if merged["range_walk"] >= merged["trend_walk"]:
        raise BadSettings("A range goes less straight than a trend: range_walk is under trend_walk")
    if merged["quiet_below"] >= merged["expansion_above"]:
        raise BadSettings("quiet_below is under expansion_above")
    return checked


def thresholds_of(overrides: dict | None) -> dict:
    return {**DEFAULT_THRESHOLDS, **(overrides or {})}


def complete(features: dict | None, min_coverage: float = MIN_COVERAGE) -> bool:
    """A window whose figures can be believed: nearly all its minutes, and no long hole."""
    return bool(
        features and features.get("range_percent") is not None and not features.get("partial")
        and features["coverage"] >= min_coverage and features.get("longest_hole", 0) <= LONGEST_HOLE_MINUTES
    )


def _ladder_step(size_percent: float) -> float:
    return min(REVERSAL_LADDER, key=lambda step: abs(step - size_percent))


def with_context(features: dict, earlier: list[dict], thresholds: dict) -> dict:
    """
    What the sessions before add to a window's figures. ``earlier`` holds the same window of the complete sessions
    before it, oldest first, each ``{"range_percent", "activity"}`` (``activity`` None for another provider's,
    whose ranges are borrowed while this one has too few of its own).
    """
    ranges = [entry["range_percent"] for entry in earlier[-RANGE_SESSIONS:] if entry.get("range_percent")]
    context = {
        "median_range_percent": None, "relative_range": None, "relative_activity": None, "reversals": None,
        "reversal_size_percent": None, "gap": None, "borrowed": any(entry.get("borrowed") for entry in earlier[-RANGE_SESSIONS:]),
        "sessions_before": len(ranges),
    }
    if features.get("range_percent") is None or len(ranges) < LEAST_CONTEXT:
        return context
    typical = median(ranges)
    context["median_range_percent"] = _rounded(typical)
    context["relative_range"] = _rounded(features["range_percent"] / typical) if typical > 0 else None
    step = _ladder_step(typical * thresholds["reversal_size"])
    context["reversal_size_percent"] = step
    context["reversals"] = (features.get("reversals") or {}).get(f"{step:g}")
    gap = features.get("gap_percent")
    if gap is not None and typical > 0:
        limit = typical * thresholds["gap_share"]
        context["gap"] = GAPS[2] if gap > limit else GAPS[0] if gap < -limit else GAPS[1]
    rates = [entry["activity"] for entry in earlier[-ACTIVITY_SESSIONS:] if entry.get("activity")]
    own = activity_of(features)
    if own and len(rates) >= ACTIVITY_SESSIONS:
        context["relative_activity"] = _rounded(own / median(rates))
    return context


def activity_of(features: dict) -> float | None:
    """Quote changes a minute: a window cut short compares with a whole one."""
    return features["updates"] / features["bars"] if features.get("updates") and features.get("bars") else None


def _check(name: str, value, bound: str, limit) -> dict:
    met = value is not None and (value >= limit if bound == "at_least" else value <= limit)
    return {"name": name, "value": _rounded(value, 3), "bound": bound, "limit": limit, "met": met}


def classify(features: dict, context: dict, thresholds: dict) -> dict:
    """
    A window's shape and size, and why: each rule tried in order, with the figures it compared. The first rule
    whose checks all hold names the shape; none, and it is mixed.
    """
    spread = features["high"] - features["low"]
    minutes = max(1, features["minutes"])
    opened, closed, high, low = features["open"], features["close"], features["high"], features["low"]
    location, body, walk = features["close_location"], features["body_share"], features["efficiency_walk"]
    rules = []
    # A reversal: an early extreme far from the open, then a close across the range that took most of it back.
    down_first = (opened - low) / spread if spread > 0 else 0.0
    up_first = (high - opened) / spread if spread > 0 else 0.0
    for direction, excursion, fraction, across, retrace in (
        ("up", down_first, features["low_minute"] / minutes, location, (closed - low) / (opened - low) if opened > low else None),
        ("down", up_first, features["high_minute"] / minutes, 1 - location, (high - closed) / (high - opened) if high > opened else None),
    ):
        rules.append({"shape": "reversal", "direction": direction, "checks": [
            _check("first_move_share", excursion, "at_least", thresholds["reversal_excursion"]),
            _check("extreme_at", fraction, "at_most", thresholds["reversal_early"]),
            _check("close_across", across, "at_least", thresholds["reversal_close"]),
            _check("taken_back", retrace, "at_least", thresholds["reversal_retrace"]),
            _check("major_turns", features.get("major_turns"), "at_most", thresholds["reversal_turns"]),
        ]})
    for direction, toward in (("up", location), ("down", 1 - location)):
        rules.append({"shape": f"trend_{direction}", "direction": direction, "checks": [
            _check("efficiency_walk", walk, "at_least", thresholds["trend_walk"]),
            _check("body_share", body, "at_least", thresholds["trend_body"]),
            _check("close_toward", toward, "at_least", thresholds["trend_close"]),
            _check("change_percent", features["change_percent"] * (1 if direction == "up" else -1), "at_least", 0),
        ]})
    rules.append({"shape": "range", "direction": None, "checks": [
        _check("efficiency_walk", walk, "at_most", thresholds["range_walk"]),
        _check("body_share", body, "at_most", thresholds["range_body"]),
        _check("reversals", context.get("reversals"), "at_least", thresholds["range_reversals"]),
    ]})
    decided = next((rule for rule in rules if all(check["met"] for check in rule["checks"])), None)
    relative = context.get("relative_range")
    size = None if relative is None else SIZES[0] if relative < thresholds["quiet_below"] \
        else SIZES[2] if relative > thresholds["expansion_above"] else SIZES[1]
    return {
        "shape": decided["shape"] if decided else "mixed",
        "direction": decided["direction"] if decided else ("up" if closed > opened else "down" if closed < opened else None),
        "size": size,
        "rules": rules,
    }


def vector(row: dict) -> list:
    """A typed window as numbers in ``VECTOR_KEYS``' order; None where a figure is not known."""
    features, context = row["features"], row.get("context") or {}
    minutes = max(1, features.get("minutes") or 1)
    values = {
        **{key: features.get(key) for key in VECTOR_KEYS},
        "relative_range": context.get("relative_range"),
        "relative_activity": context.get("relative_activity"),
        "reversals": context.get("reversals"),
        "first_hour_share": (features.get("first_hour") or {}).get("share"),
        "high_fraction": None if features.get("high_minute") is None else features["high_minute"] / minutes,
        "low_fraction": None if features.get("low_minute") is None else features["low_minute"] / minutes,
    }
    return [_rounded(values[key]) if isinstance(values[key], (int, float)) else None for key in VECTOR_KEYS]


def typed(sessions: list[tuple[date, dict]], window: str, thresholds: dict, *, seed: list[dict] = (),
          min_coverage: float = MIN_COVERAGE) -> list[dict]:
    """
    Each session's ``window`` with what the sessions before add and its type, oldest first. ``sessions`` are
    ``(day, stored entry)`` in order; ``seed`` the ranges of another provider's sessions before the first (so that
    a feed's first days have something to be set against), said ``borrowed``. A US holiday, an early close and a
    thin window are never part of a median; a holiday and a thin window are not typed.
    """
    earlier = [{"range_percent": value, "activity": None, "borrowed": True} for value in seed]
    rows, before = [], None
    for day, entry in sessions:
        features = (entry.get("windows") or {}).get(window)
        us = entry.get("us") or US_OPEN_DAY
        row = {
            "day": day.isoformat(), "weekday": WEEKDAYS[day.weekday()], "us": us,
            "features": features, "context": None, "type": None, "before": before,
        }
        if us == US_CLOSED:
            row["status"] = CLOSED
        elif features is None or features.get("range_percent") is None:
            row["status"] = IN_PROGRESS if (features or {}).get("partial") else NO_BARS
        elif features.get("partial"):
            row["status"] = IN_PROGRESS
            row["context"] = with_context(features, earlier, thresholds)
        elif not complete(features, min_coverage):
            row["status"] = THIN
        else:
            row["context"] = with_context(features, earlier, thresholds)
            if row["context"]["relative_range"] is None:
                row["status"] = NO_CONTEXT
            else:
                row["status"] = TYPED
                row["type"] = classify(features, row["context"], thresholds)
                before = {"day": row["day"], "shape": row["type"]["shape"], "size": row["type"]["size"]}
            if us == US_OPEN_DAY:
                earlier.append({"range_percent": features["range_percent"], "activity": activity_of(features)})
        rows.append(row)
    return rows


# ── thresholds from the sessions there are ──


def _percentile(values: list[float], share: float) -> float | None:
    if not values:
        return None
    ordered = sorted(values)
    place = share * (len(ordered) - 1)
    low, high = math.floor(place), math.ceil(place)
    return ordered[low] + (ordered[high] - ordered[low]) * (place - low)


def frequencies(rows: list[dict]) -> dict:
    """How many typed sessions of each shape and size."""
    shapes = {shape: 0 for shape in SHAPES}
    sizes = {size: 0 for size in SIZES}
    for row in rows:
        if row.get("type"):
            shapes[row["type"]["shape"]] += 1
            if row["type"]["size"]:
                sizes[row["type"]["size"]] += 1
    return {"typed": sum(shapes.values()), "shapes": shapes, "sizes": sizes}


LEAST_CALIBRATION = 40


def suggested_thresholds(rows: list[dict]) -> dict | None:
    """
    Thresholds read from the typed sessions there are: a quarter of them quiet and a quarter expansions, the
    straightest three in ten candidates for a trend and the least straight three in ten for a range, a range
    turning as often as the median session. None under ``LEAST_CALIBRATION`` sessions. Only a suggestion: the
    operator adopts them, and they then stay as they are.
    """
    known = [row for row in rows if row.get("type")]
    if len(known) < LEAST_CALIBRATION:
        return None
    relative = [row["context"]["relative_range"] for row in known]
    walks = [row["features"]["efficiency_walk"] for row in known if row["features"].get("efficiency_walk") is not None]
    turns = [row["context"]["reversals"] for row in known if row["context"].get("reversals") is not None]
    suggested = {
        "quiet_below": round(min(0.95, _percentile(relative, 0.25)), 2),
        "expansion_above": round(max(1.05, _percentile(relative, 0.75)), 2),
        "trend_walk": round(_percentile(walks, 0.7), 2),
        "range_walk": round(_percentile(walks, 0.3), 2),
        "range_reversals": int(round(median(turns))) if turns else DEFAULT_THRESHOLDS["range_reversals"],
    }
    try:
        return checked_thresholds(suggested)
    except BadSettings:
        return None
