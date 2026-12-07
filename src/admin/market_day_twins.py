"""
The sessions that look like one, for the Market days page. Pure: it reads typed sessions and measures how far apart
two of them are.

**Two ways to look alike.** *As a whole*: the figures of the finished window (``market_day_features.vector``), for
"which past sessions was this one like". *By how it started*: what was known an hour in (the opening gap, the size
of the session before, the figures of the first 60 minutes, or 30 while only 30 are over), for "what did the
sessions that began like this one go on to do".

**The distance counts each thing once.** A session's range, its range against the sessions before and its
volatility all say "how large": a plain distance over the figures would count size three times and the gap once.
Figures are put in groups (size, straightness, direction, choppiness, timing of the extremes, gap...), each figure
a robust z-score (its distance from the median of the sessions compared, in units of their spread, held to
±``CLIP`` so that one wild day does not decide everything); a group's difference is the root mean square of its
figures' differences, and the distance the root mean square of the groups'. A figure missing on either side is left
out of its group, a group with no figure left out of the distance; two sessions sharing fewer than
``LEAST_GROUPS`` groups are not compared.

**How close is close** is read from the sessions themselves: where a distance stands among the distances of all
pairs. The nearest of two hundred sessions is not close because it is nearest: when no session stands within the
closest half of all pairs, the page says there is no close twin.

A handful of sessions chosen for looking alike is an illustration, never a sample: nothing is tested on them.
"""

import math
from bisect import bisect_right
from statistics import fmean, median, pstdev

from src.admin import market_day_features as kinds

WHOLE, START = "whole", "start"
WAYS = (WHOLE, START)
# The figures of each group, a way at a time. A figure is in one group only.
GROUPS = {
    WHOLE: {
        "size": ("range_percent", "relative_range", "volatility_percent"),
        "straightness": ("efficiency_walk", "body_share"),
        "direction": ("change_percent", "close_location", "above_average_share"),
        "choppiness": ("reversals", "average_crosses"),
        "timing": ("high_fraction", "low_fraction", "first_hour_share"),
        "gap": ("gap_percent",),
        "activity": ("relative_activity",),
    },
    START: {
        "gap": ("gap_percent",),
        "before": ("before_relative_range",),
        "size": ("range_percent", "relative_range"),
        "straightness": ("efficiency_walk", "body_share"),
        "direction": ("change_percent", "close_location"),
        "choppiness": ("reversals", "average_crosses"),
        "timing": ("high_fraction", "low_fraction"),
    },
}
CLIP = 3.0
LEAST_GROUPS = 3
# Sessions compared, under which nothing is said to look like anything.
LEAST_SESSIONS = 10
TWINS = 5
# Where a distance stands among all pairs': the closest twentieth, fifth, half.
VERY_ALIKE, ALIKE, LOOSELY_ALIKE = "very_alike", "alike", "loosely_alike"
CLOSENESS = ((0.05, VERY_ALIKE), (0.2, ALIKE), (0.5, LOOSELY_ALIKE))
# A group's difference under which two sessions share it, and over which they differ by it (in spreads).
SHARED, DIFFERENT = 0.6, 1.5


def _number(value) -> float | None:
    if isinstance(value, bool) or not isinstance(value, (int, float)) or not math.isfinite(value):
        return None
    return float(value)


def whole_figures(row: dict) -> dict | None:
    """A typed window's figures by name (``vector``'s); None for a window without a type."""
    if not row.get("type") or not row.get("features"):
        return None
    figures = dict(zip(kinds.VECTOR_KEYS, kinds.vector(row)))
    if row.get("borrowed"):
        # Another feed's quote activity is another thing: never compared.
        figures["relative_activity"] = None
    return figures


def start_figures(rows: list[dict], pairs: list[dict], minutes: int) -> dict[str, dict]:
    """
    What was known of each session ``minutes`` in, by day: its gap, the size of the session before (its range
    against its own ten before), and its first minutes' figures. ``rows`` are a window's typed rows in order and
    ``pairs`` their looks at that cut (``market_day_early.looks``), which says whether the cut can be believed.
    """
    looked = {pair["day"]: pair["look"] for pair in pairs}
    found, before = {}, None
    for row in rows:
        cut = ((row.get("features") or {}).get("early") or {}).get(str(minutes))
        look = looked.get(row["day"])
        if cut and look:
            cut_minutes = max(1, cut.get("minutes") or minutes)
            found[row["day"]] = {
                "gap_percent": cut.get("gap_percent"), "before_relative_range": before,
                "range_percent": cut.get("range_percent"), "relative_range": look.get("relative_range"),
                "efficiency_walk": cut.get("efficiency_walk"), "body_share": cut.get("body_share"),
                "change_percent": cut.get("change_percent"), "close_location": cut.get("close_location"),
                "reversals": look.get("reversals"), "average_crosses": cut.get("average_crosses"),
                "high_fraction": None if cut.get("high_minute") is None else cut["high_minute"] / cut_minutes,
                "low_fraction": None if cut.get("low_minute") is None else cut["low_minute"] / cut_minutes,
            }
        if row.get("type"):
            before = (row.get("context") or {}).get("relative_range")
    return found


def _scale(values: list[float]) -> tuple[float, float] | None:
    """A figure's middle and spread over the sessions compared, robust to a wild day; None for a figure that never moves."""
    if len(values) < 2:
        return None
    middle = median(values)
    spread = 1.4826 * median(abs(value - middle) for value in values)
    if spread <= 0:
        ordered = sorted(values)
        quarter = len(ordered) // 4
        spread = (ordered[-1 - quarter] - ordered[quarter]) / 1.349
    if spread <= 0:
        spread = pstdev(values)
    return (middle, spread) if spread > 0 else None


def scored_of(scales: dict, figures: dict) -> dict:
    """A session's figures as z-scores on ``scales``, each held to ±``CLIP``; a figure without a scale is left out."""
    scores = {}
    for name, (middle, spread) in scales.items():
        value = _number(figures.get(name))
        if value is not None:
            scores[name] = max(-CLIP, min(CLIP, (value - middle) / spread))
    return scores


def prepared(sessions: list[dict], way: str = WHOLE, groups: dict | None = None) -> dict:
    """
    The sessions made comparable: ``sessions`` are ``{"day", "figures": {name: value}}``; the answer holds each
    one's z-scores and the sorted distances of all pairs, which say how close a distance is.
    """
    groups = groups or GROUPS[way]
    names = [name for keys in groups.values() for name in keys]
    known = [session for session in sessions if session.get("figures")]
    scales = {}
    for name in names:
        scale = _scale([value for session in known if (value := _number(session["figures"].get(name))) is not None])
        if scale is not None:
            scales[name] = scale
    scored = {session["day"]: scored_of(scales, session["figures"]) for session in known}
    days = list(scored)
    pairs = []
    for place, first in enumerate(days):
        for second in days[place + 1:]:
            found, _ = distance(scored[first], scored[second], groups)
            if found is not None:
                pairs.append(found)
    pairs.sort()
    return {"way": way, "groups": groups, "scales": scales, "scored": scored, "pairs": pairs, "sessions": len(days)}


def distance(first: dict, second: dict, groups: dict) -> tuple[float | None, dict[str, float]]:
    """How far apart two sessions' z-scores are, and by how much in each group they share."""
    apart = {}
    for group, names in groups.items():
        squares = [(first[name] - second[name]) ** 2 for name in names if name in first and name in second]
        if squares:
            apart[group] = math.sqrt(fmean(squares))
    if len(apart) < min(LEAST_GROUPS, len(groups)):
        return None, apart
    return math.sqrt(fmean(value * value for value in apart.values())), apart


def standing(ready: dict, found: float) -> float | None:
    """The share of all pairs at most this far apart: 0.03 is among the closest 3 %."""
    pairs = ready["pairs"]
    return bisect_right(pairs, found) / len(pairs) if pairs else None


def closeness(share: float | None) -> str | None:
    """A standing in words' key; None for a pair no closer than most."""
    if share is None:
        return None
    return next((name for limit, name in CLOSENESS if share <= limit), None)


def nearest(ready: dict, day: str, most: int = TWINS, figures: dict | None = None) -> dict:
    """
    The sessions closest to ``day``, nearest first, those that are close at all:
    ``{"twins": [{"day", "distance", "standing", "closeness", "shares", "differs"}], "compared", "nearest"}``.
    ``nearest`` is the closest session whatever its distance (None when nothing can be compared): with no twin, it
    says how far the nearest one stands. ``figures``: those of a session that is not among the prepared ones (one
    still under way), set on their scales.
    """
    scored, groups = ready["scored"], ready["groups"]
    own = scored_of(ready["scales"], figures) if figures is not None else scored.get(day)
    answer = {"way": ready["way"], "twins": [], "compared": 0, "nearest": None, "enough": ready["sessions"] >= LEAST_SESSIONS}
    if own is None or not answer["enough"]:
        return answer
    found = []
    for other, scores in scored.items():
        if other == day:
            continue
        apart, by_group = distance(own, scores, groups)
        if apart is None:
            continue
        share = standing(ready, apart)
        found.append({
            "day": other, "distance": round(apart, 3), "standing": None if share is None else round(share, 4),
            "closeness": closeness(share),
            "shares": [group for group, value in sorted(by_group.items(), key=lambda entry: entry[1]) if value <= SHARED],
            "differs": [group for group, value in sorted(by_group.items(), key=lambda entry: -entry[1]) if value >= DIFFERENT],
        })
    found.sort(key=lambda entry: (entry["distance"], entry["day"]))
    answer["compared"] = len(found)
    answer["nearest"] = found[0] if found else None
    answer["twins"] = [entry for entry in found if entry["closeness"]][:most]
    return answer
