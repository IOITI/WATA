"""
What a session looked like after its first 30 and 60 minutes, and how the sessions that looked so ended, for the
Market days page. Pure: it reads typed sessions (``market_day_features.typed``) and counts.

**The look is the type's own rules on the first minutes.** A window's stored entry keeps its figures as they stood
30 and 60 minutes in, as a window that ended there (``early``); the same ``classify`` names a shape from them. Its
size is set against the median range of the same first minutes of the ten complete sessions before: large or small
*for this time of day*, since an hour's range is never a day's.

**What it is worth is counted, never assumed.** A look is followed by an ending, and the page says the counts: of
the sessions that looked quiet after an hour, how many ended quiet. Size, shape and direction are counted apart,
because they are not equally guessable, and on thirty minutes most looks are "mixed". ``skill`` measures it
honestly, walking forward: at each session, name the most common ending of the sessions *before it* that looked
the same, and compare with always naming the usual ending of the sessions before it. The two are compared guess by
guess (an exact sign test on the guesses where one was right and the other wrong); "no better than the usual" is
the answer more often than not, and under ``LEAST_GUESSES`` nothing is said at all.

**The direction is counted on the rest of the session** (``rest_of``: from the end of the first minutes to the
close), never on the session's whole move: the first minutes are part of that move, so their way agrees with it
more often than a coin toss by construction, and most of all where they are the session's busiest (the US open).
Measured on the real history of 7 December 2026 (197 US sessions, 162 of them Dukascopy's), the US session's whole
move went the way of its first half hour 132 times, where a walk without memory gives about 116 with even minutes
and more with a busy start: nothing that could have been traded. From there on it went the same way 93 times. What
the session does after the cut is all that was not known at it.

Sessions are taken as independent, which a market's days are not quite; a look decides nothing, no rule reads it.
"""

import math
from collections import Counter

from src.admin import market_day_features as kinds

MINUTES = kinds.EARLY_MINUTES
SIZE, SHAPE, DIRECTION = "size", "shape", "direction"
DIMENSIONS = (SIZE, SHAPE, DIRECTION)
UP, DOWN = "up", "down"
# The way a session went from the end of its first minutes to its close: what a look's direction is set against.
REST = "rest"
# What each dimension of a look is set against, of how the session ended.
ENDS = {SIZE: SIZE, SHAPE: SHAPE, DIRECTION: REST}
# Each dimension's endings, in the order they are listed and ties are broken.
ENDINGS = {SIZE: kinds.SIZES, SHAPE: kinds.SHAPES, DIRECTION: (UP, DOWN)}
# Sessions before a session, under which the walk forward makes no guess for it.
LEAST_BEFORE = 10
# Sessions before it that looked the same, under which the guess is the usual ending.
LEAST_ALIKE = 3
# Guesses under which nothing is said of a look's worth.
LEAST_GUESSES = 30
ALPHA = 0.05
BETTER, NO_BETTER, WORSE, TOO_FEW = "better", "no_better", "worse", "too_few"


def way_of(change) -> str | None:
    """Up or down by a move's sign; None for none."""
    if not isinstance(change, (int, float)) or change == 0:
        return None
    return UP if change > 0 else DOWN


def cut_of(features: dict | None, minutes: int) -> dict | None:
    """A window's figures at its first ``minutes``, as a window that ended there; None when not kept."""
    cut = ((features or {}).get("early") or {}).get(str(minutes))
    if not isinstance(cut, dict) or cut.get("range_percent") is None or "open" not in cut:
        return None
    return cut


def rest_of(features: dict | None, cut: dict | None) -> str | None:
    """The way a window went from the end of its first minutes to its close: all of its move not known at the cut."""
    close, at_cut = (features or {}).get("close"), (cut or {}).get("close")
    if isinstance(close, bool) or isinstance(at_cut, bool) or not isinstance(close, (int, float)) \
            or not isinstance(at_cut, (int, float)):
        return None
    return way_of(close - at_cut)


def ending_of(row: dict, cut: dict | None = None) -> dict | None:
    """
    How a typed session ended: its shape, its size, the way it went from open to close and, given its figures at a
    cut, the way it went from there on (``rest``).
    """
    kind = row.get("type")
    if not kind:
        return None
    features = row.get("features") or {}
    return {SHAPE: kind["shape"], SIZE: kind["size"], DIRECTION: way_of(features.get("change_percent")),
            REST: rest_of(features, cut)}


def looks(rows: list[dict], minutes: int, thresholds: dict, min_coverage: float = kinds.MIN_COVERAGE) -> list[dict]:
    """
    Each session's look after its first ``minutes`` and how it ended, oldest first: ``{"day", "look", "final"}``
    (``final`` with the way the session went from those minutes on, ``rest``).
    ``rows`` are one window's typed rows in order (an index's own, or its reference's: another index's sessions
    before its first). ``look`` is None without the figures at the cut, with too few of its minutes, or with fewer
    than ``LEAST_CONTEXT`` sessions before to set its range against; ``final`` None for a session without a type
    (one still under way among them).
    """
    earlier, found = [], []
    for row in rows:
        cut = cut_of(row.get("features"), minutes)
        usable = cut is not None and row.get("us") != kinds.US_CLOSED and kinds.complete(cut, min_coverage)
        look = None
        if usable:
            context = kinds.with_context(cut, earlier, thresholds)
            if context["relative_range"] is not None:
                kind = kinds.classify(cut, context, thresholds)
                look = {
                    SHAPE: kind["shape"], SIZE: kind["size"], DIRECTION: way_of(cut.get("change_percent")),
                    "range_percent": cut["range_percent"], "relative_range": context["relative_range"],
                    "median_range_percent": context["median_range_percent"], "change_percent": cut.get("change_percent"),
                    "reversals": context["reversals"], "sessions_before": context["sessions_before"],
                }
            if row.get("us") == kinds.US_OPEN_DAY:
                earlier.append({"range_percent": cut["range_percent"], "activity": None})
        found.append({"day": row["day"], "look": look, "final": ending_of(row, cut), "borrowed": bool(row.get("borrowed"))})
    return found


def _most(counts: Counter, order: tuple) -> str | None:
    """The most common of ``counts``, the first of ``order`` among those tied; None with nothing counted."""
    if not counts:
        return None
    top = max(counts.values())
    return next(label for label in order if counts.get(label) == top)


def endings(pairs: list[dict], look: dict | None, *, leave: str | None = None) -> dict:
    """
    How the other sessions that looked like ``look`` ended, a dimension at a time:
    ``{dimension: {"looked", "sessions", "ended": {ending: count}, "most", "most_count"}}``. ``leave`` is the
    session the look is of, never counted among them. A dimension the look does not name is left out. A look's
    direction is set against the way the session went from there on (``ENDS``), its size and shape against the
    session's own.
    """
    found = {}
    for dimension in DIMENSIONS:
        looked = (look or {}).get(dimension)
        if looked is None:
            continue
        alike = [pair["final"][ENDS[dimension]] for pair in pairs
                 if pair["day"] != leave and pair["look"] and pair["final"]
                 and pair["look"].get(dimension) == looked and pair["final"].get(ENDS[dimension]) is not None]
        counts = Counter(alike)
        most = _most(counts, ENDINGS[dimension])
        found[dimension] = {
            "looked": looked, "sessions": len(alike),
            "ended": {ending: counts.get(ending, 0) for ending in ENDINGS[dimension]},
            "most": most, "most_count": counts.get(most, 0) if most else 0,
        }
    return found


def sign_test(better: int, worse: int) -> float:
    """The exact two-sided chance of a split at least this uneven among ``better + worse`` fair tosses."""
    count = better + worse
    if count == 0:
        return 1.0
    least = min(better, worse)
    tail = sum(math.comb(count, place) for place in range(least + 1)) / 2 ** count
    return min(1.0, 2 * tail)


def skill(pairs: list[dict], dimension: str) -> dict:
    """
    What a look is worth for one dimension, walking forward: at each session with ``LEAST_BEFORE`` before it, the
    guess is the most common ending of the sessions before that looked the same (the usual ending, with fewer than
    ``LEAST_ALIKE`` of them), set against always naming the usual ending of the sessions before.
    ``{"guesses", "right", "usual_right", "better", "worse", "p", "verdict"}``.
    """
    order = ENDINGS[dimension]
    seen: list[tuple[str, str]] = []
    guesses = right = usual_right = better = worse = 0
    for pair in pairs:
        early = (pair.get("look") or {}).get(dimension)
        final = (pair.get("final") or {}).get(ENDS[dimension])
        if early is None or final is None:
            continue
        if len(seen) >= LEAST_BEFORE:
            usual = _most(Counter(ended for _, ended in seen), order)
            alike = Counter(ended for looked, ended in seen if looked == early)
            guess = _most(alike, order) if sum(alike.values()) >= LEAST_ALIKE else usual
            hit, usual_hit = guess == final, usual == final
            guesses += 1
            right += hit
            usual_right += usual_hit
            better += hit and not usual_hit
            worse += usual_hit and not hit
        seen.append((early, final))
    chance = sign_test(better, worse)
    if guesses < LEAST_GUESSES:
        verdict = TOO_FEW
    elif chance < ALPHA and better > worse:
        verdict = BETTER
    elif chance < ALPHA and worse > better:
        verdict = WORSE
    else:
        verdict = NO_BETTER
    return {
        "guesses": guesses, "right": right, "usual_right": usual_right, "better": better, "worse": worse,
        "p": round(chance, 4), "least": LEAST_GUESSES, "verdict": verdict,
    }


def skills(pairs: list[dict]) -> dict:
    """``skill`` for each dimension."""
    return {dimension: skill(pairs, dimension) for dimension in DIMENSIONS}


def early_of(pairs_by_minutes: dict[int, list[dict]], day: str, skills_by_minutes: dict[int, dict] | None = None) -> list[dict]:
    """
    A session's looks, one for each cut it has figures at, the earliest first: its look, how the other sessions
    that looked so ended, and what such a look has been worth. Empty for a session with no look at all.
    """
    found = []
    for minutes in sorted(pairs_by_minutes):
        pairs = pairs_by_minutes[minutes]
        own = next((pair for pair in pairs if pair["day"] == day), None)
        if own is None or own["look"] is None:
            continue
        found.append({
            "minutes": minutes, "look": own["look"], "final": own["final"],
            "sessions": sum(1 for pair in pairs if pair["day"] != day and pair["look"] and pair["final"]),
            "borrowed": sum(1 for pair in pairs if pair["day"] != day and pair["look"] and pair["final"] and pair["borrowed"]),
            "endings": endings(pairs, own["look"], leave=day),
            "skill": (skills_by_minutes or {}).get(minutes) or skills(pairs),
        })
    return found
