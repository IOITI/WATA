"""
How each backtest did on each session, for the Market days page: a run's trades put in the windows they were bought
in, a day's ranking, and the strategies set against the kinds of day. Pure: it reads what a run wrote (its days and
its trades) and never changes it.

**A trade belongs to the window its purchase was filled in** (its ``entry.filled_at`` against the window's moments),
never to the day its row names: a run's days are days of the trading timezone, a session a day of the market's.
Windows overlap (the trading hours hold the US session), so a trade counts in each window that holds its fill. A
session's result is its trades' turbo results compounded in the order they closed, each as the whole stake, as a
run's own day is. A session a run tested and bought nothing in is a result of 0, and counts: the strategy stood
aside. A session it could not test (no turbo recorded, no bar, a closed day) is no result.

**What the matrix says, and what it does not.** Each cell is a strategy's sessions of one kind: how many, their mean,
their median, how many ended up. The count is in every cell, and a cell under ``minimum`` sessions is given without a
verdict. Whether a cell differs from the strategy's other sessions is tested by shuffling the kinds among its
sessions (``permutations`` times, seeded): how often chance alone sets them as far apart. Every cell tested is
tested with the others (Benjamini–Hochberg at ``q``), since among twenty cells one looks special by luck. A cell
that stands out is a thing to test on later days, not a rule. Under a day target, a session's result is cut at the
target: a cell's mean then says little more than how often the first trade won. Sessions are taken as independent,
which a market's days are not quite.
"""

import math
import random
from datetime import datetime, timezone
from statistics import fmean, median

from src.admin import day_risk
from src.admin.trade_autopsy import FDR_Q
from src.backtest.rules import compounded

TESTED = "tested"
DEFAULT_MINIMUM = 5
PERMUTATIONS = 2000
# Two results of a day this close, in points of percent, are a tie: near-copies of one strategy are not ranked.
TIE_POINTS = 0.05
# A run's trades made off the recorded quotes are said beside its result.
CARRIED = "carried"
# The window of the trading hours (market_day_features.default_windows): the one a day's loss cap is set against.
CAP_WINDOW = "day"


def moment_of(text) -> float | None:
    """A moment as a run's files write it ("2026-11-05T14:31:07Z"), in epoch seconds."""
    try:
        moment = datetime.fromisoformat(str(text).replace("Z", "+00:00"))
    except (TypeError, ValueError):
        return None
    if moment.tzinfo is None:
        moment = moment.replace(tzinfo=timezone.utc)
    return moment.timestamp()


def _later(ordered: list[dict], start: float, minutes: int) -> dict:
    """The result of the trades of a window bought from its ``minutes``-th minute on, in the order they closed."""
    late = [trade for trade in ordered if (moment_of((trade.get("entry") or {}).get("filled_at")) or 0) >= start + minutes * 60]
    results = [float(trade["performance_percent"]) for trade in late]
    return {"percent": compounded(results), "trades": len(late), "wins": sum(result > 0 for result in results)}


def session_results(days: list[dict], trades: list[dict], sessions: dict[str, dict], after: tuple[int, ...] = (),
                    cap: float | None = None) -> dict:
    """
    A run's result in each window of each session. ``sessions`` gives, by session day, ``{"run_day": the run's day
    the session is tested by, "windows": {name: (start, end)}}``. The answer, by session day, is
    ``{"status", "partial", "windows": {name: {...}}}`` for the sessions whose run day the run has, and
    ``outside``: the trades bought in no window of any session. ``after``: minutes into each window from which
    the trades are counted again alone (``after`` of each result, by minute): what a look at the window's first
    minutes could have been used for, the trades bought before it left out. A window with trades also says what they
    risked on their way (src/admin/day_risk.py); the trading hours' window, how far its lowest stood from the run's
    day's loss cap ``cap``.
    """
    by_day = {str(day.get("day")): day for day in days}
    found: dict[str, dict] = {}
    placed: dict[tuple[str, str], list[dict]] = {}
    starts: dict[tuple[str, str], float] = {}
    spans = []
    for session, described in sessions.items():
        run_day = by_day.get(described["run_day"])
        if run_day is None:
            continue
        found[session] = {"status": run_day.get("status"), "partial": bool(run_day.get("partial")), "windows": {}}
        for name, (start, end) in described["windows"].items():
            spans.append((start, end, session, name))
            placed[(session, name)] = []
            starts[(session, name)] = start
    outside = 0
    for trade in trades:
        filled = moment_of((trade.get("entry") or {}).get("filled_at"))
        result = trade.get("performance_percent")
        if filled is None or result is None:
            continue
        held = [(session, name) for start, end, session, name in spans if start <= filled < end]
        outside += not held
        for key in held:
            placed[key].append(trade)
    for (session, name), bought in placed.items():
        entry = found[session]
        if entry["status"] != TESTED:
            continue
        ordered = sorted(bought, key=lambda trade: str((trade.get("exit") or {}).get("filled_at") or ""))
        results = [float(trade["performance_percent"]) for trade in ordered]
        worst = [trade["min_performance_percent"] for trade in ordered if trade.get("min_performance_percent") is not None]
        entry["windows"][name] = {
            "percent": compounded(results),
            "profit_loss": round(sum(float(trade.get("profit_loss") or 0) for trade in ordered), 2),
            "trades": len(ordered),
            "wins": sum(result > 0 for result in results),
            # Its trades' below, when it has any (day_risk.figures).
            "drawdown": 0.0,
            "worst_within": round(min(worst), 2) if worst else None,
            "carried": any(CARRIED in (trade.get("flags") or []) for trade in ordered),
            "trade_ids": [trade.get("id") for trade in ordered],
            **day_risk.figures(results, [trade.get("min_performance_percent") for trade in ordered],
                               cap if name == CAP_WINDOW else None),
        }
        if after:
            entry["windows"][name]["after"] = {str(minutes): _later(ordered, starts[(session, name)], minutes) for minutes in after}
    return {"sessions": found, "outside": outside}


def ranking(results: list[dict], tie: float = TIE_POINTS) -> list[dict]:
    """
    A day's results, best first, each ``{"configuration", "percent", ...}``. Results within ``tie`` of the one
    before share its rank; ``best`` and ``worst`` are said only where one stands apart from the next.
    """
    ordered = sorted(results, key=lambda entry: (-entry["percent"], str(entry.get("name") or entry["configuration"])))
    ranked, rank = [], 0
    for place, entry in enumerate(ordered):
        if place == 0 or ordered[place - 1]["percent"] - entry["percent"] > tie:
            rank = place + 1
        ranked.append({**entry, "rank": rank, "tied": False, "best": False, "worst": False})
    for entry in ranked:
        entry["tied"] = sum(other["rank"] == entry["rank"] for other in ranked) > 1
    if len(ranked) > 1 and ranked[0]["percent"] - ranked[-1]["percent"] > tie:
        ranked[0]["best"] = not ranked[0]["tied"]
        ranked[-1]["worst"] = not ranked[-1]["tied"]
    return ranked


def best_of(results: list[dict], tie: float = TIE_POINTS) -> dict | None:
    """Who did best on a day: ``{"configuration", "tied"}``; None with fewer than two results, or all the same."""
    ranked = ranking(results, tie)
    if len(ranked) < 2 or ranked[0]["percent"] - ranked[-1]["percent"] <= tie:
        return None
    return {"configuration": None if ranked[0]["tied"] else ranked[0]["configuration"], "tied": ranked[0]["tied"]}


def fdr(tested: list[dict]) -> None:
    """Benjamini–Hochberg q-values over the cells tested, in place (as a trade autopsy's, which a test holds it to)."""
    ordered = sorted((entry for entry in tested if entry.get("p") is not None), key=lambda entry: entry["p"])
    count = len(ordered)
    running = 1.0
    for rank in range(count, 0, -1):
        entry = ordered[rank - 1]
        running = min(running, entry["p"] * count / rank)
        entry["q"] = round(running, 4)


def _cell(column: str, values: list[tuple[str, float]], minimum: int) -> dict:
    results = [value for _, value in values]
    count = len(results)
    return {
        "column": column, "n": count,
        "mean": round(fmean(results), 3) if results else None,
        "median": round(median(results), 3) if results else None,
        "up": sum(value > 0 for value in results), "down": sum(value < 0 for value in results),
        "days": [day for day, _ in values],
        "few": count < minimum,
        "p": None, "q": None, "marked": False,
    }


def matrix(rows: list[dict], labels: dict[str, str | None], columns: list[str], *, minimum: int = DEFAULT_MINIMUM,
           seed: str = "market-days", permutations: int = PERMUTATIONS, q: float = FDR_Q) -> dict:
    """
    Each strategy's sessions by kind. ``rows`` are ``{"configuration", "name", "results": {session: percent}}``;
    ``labels`` the kind of each session (None for one without). A cell is tested when it and the strategy's other
    labelled sessions each hold ``minimum`` sessions at least.
    """
    table, tested = [], []
    for row in rows:
        known = sorted((day, float(value)) for day, value in row["results"].items() if labels.get(day) in columns)
        kinds = [labels[day] for day, _ in known]
        values = [value for _, value in known]
        cells = {column: _cell(column, [entry for entry, kind in zip(known, kinds) if kind == column], minimum)
                 for column in columns}
        candidates = [column for column in columns if minimum <= cells[column]["n"] <= len(known) - minimum]
        if candidates:
            whole, sizes = sum(values), {column: cells[column]["n"] for column in candidates}

            def apart(order: list[str]) -> dict:
                """Each candidate kind's mean less the mean of the others, in one pass over the sessions."""
                sums = dict.fromkeys(candidates, 0.0)
                for value, kind in zip(values, order):
                    if kind in sums:
                        sums[kind] += value
                return {column: sums[column] / sizes[column] - (whole - sums[column]) / (len(values) - sizes[column])
                        for column in candidates}

            seen = apart(kinds)
            draws = random.Random(f"{seed}:{row['configuration']}")
            beyond = {column: 0 for column in candidates}
            shuffled = list(kinds)
            for _ in range(permutations):
                draws.shuffle(shuffled)
                drawn = apart(shuffled)
                for column in candidates:
                    beyond[column] += abs(drawn[column]) >= abs(seen[column]) - 1e-12
            for column in candidates:
                cells[column]["apart"] = round(seen[column], 3)
                cells[column]["p"] = round((1 + beyond[column]) / (1 + permutations), 4)
                tested.append(cells[column])
        all_values = values
        table.append({
            "configuration": row["configuration"], "name": row.get("name"),
            "n": len(known), "mean": round(fmean(all_values), 3) if all_values else None,
            "cells": [cells[column] for column in columns],
        })
    fdr(tested)
    for cell in tested:
        cell["marked"] = cell["q"] is not None and cell["q"] <= q
    return {
        "columns": columns, "rows": table, "minimum": minimum, "permutations": permutations, "q": q,
        "tested": len(tested), "marked": sum(cell["marked"] for cell in tested),
    }


def finite(value) -> bool:
    return isinstance(value, (int, float)) and not isinstance(value, bool) and math.isfinite(value)


# ── a kind of day, every configuration on it ──

# The share of a kind's sessions, oldest first, its configurations are ranked on; the rest judges that ranking.
CHOOSE_SHARE = 0.6


def kind_figures(results: list[dict]) -> dict:
    """What a configuration's results on some sessions say: their count, mean, median, ups, extremes and risks."""
    percents = [float(result["percent"]) for result in results]
    if not percents:
        return {"n": 0}
    lowest = [result["lowest"] for result in results if finite(result.get("lowest"))]
    drawdowns = [result["drawdown"] for result in results if finite(result.get("drawdown"))]
    to_cap = [result["to_cap"] for result in results if finite(result.get("to_cap"))]
    return {
        "n": len(percents), "mean": round(fmean(percents), 3), "median": round(median(percents), 3),
        "up": sum(percent > 0 for percent in percents), "best": round(max(percents), 2), "worst": round(min(percents), 2),
        # How low a session went on its way, and its fall from its own highest, the deepest of each; how many reached
        # the day's loss cap; how many were up thanks to one trade alone.
        "lowest": round(min(lowest), 2) if lowest else None,
        "drawdown": round(min(drawdowns), 2) if drawdowns else None,
        "cap_reached": sum(value <= 0 for value in to_cap) if to_cap else None,
        "one_trade": sum(bool(result.get("one_trade")) for result in results),
    }


def _ranks(values: list[float]) -> list[float]:
    """Each value's rank, 1 the lowest, ties sharing the mean of their ranks."""
    order = sorted(range(len(values)), key=lambda index: values[index])
    ranks = [0.0] * len(values)
    place = 0
    while place < len(order):
        end = place
        while end + 1 < len(order) and values[order[end + 1]] == values[order[place]]:
            end += 1
        for index in order[place:end + 1]:
            ranks[index] = (place + end) / 2 + 1
        place = end + 1
    return ranks


def rank_correlation(first: list[float], second: list[float]) -> float | None:
    """Spearman's rank correlation of two lists of one length (three at least); None when either is all the same."""
    if len(first) != len(second) or len(first) < 3:
        return None
    one, other = _ranks(first), _ranks(second)
    mean_one, mean_other = fmean(one), fmean(other)
    spread = math.sqrt(sum((value - mean_one) ** 2 for value in one) * sum((value - mean_other) ** 2 for value in other))
    if spread == 0:
        return None
    return round(sum((a - mean_one) * (b - mean_other) for a, b in zip(one, other)) / spread, 3)


def kind_table(rows: list[dict], days: list[str], minimum: int = DEFAULT_MINIMUM, share: float = CHOOSE_SHARE) -> dict:
    """
    Every configuration on the sessions of one kind (``rows``: ``{"configuration", "name", "results": {day: result}}``,
    ``days`` the kind's sessions), ranked by its mean, best first. Then whether choosing by that kind of day holds:
    the sessions cut in time at ``share``, the configurations with ``minimum`` results on each side ranked on the
    earlier ones and judged on the later ones: where the first of the earlier ranks later, how its later mean stands
    against the others', and the rank correlation of the two rankings. A choice by kind of day is a selection like
    any other: only the later sessions say whether it carries.
    """
    ordered = sorted(set(days))
    cut = min(max(1, math.ceil(len(ordered) * share)), max(len(ordered) - 1, 1)) if ordered else 0
    earlier, later = set(ordered[:cut]), set(ordered[cut:])
    table = []
    for row in rows:
        results = row["results"]
        table.append({
            "configuration": row["configuration"], "name": row.get("name"), "run": row.get("run"),
            "other_runs": row.get("other_runs") or [],
            "stale": bool(row.get("stale")), "modelled": bool(row.get("modelled")), "chart": row.get("chart"),
            "experiment": row.get("experiment"),
            **kind_figures(list(results.values())),
            "earlier": kind_figures([result for day, result in results.items() if day in earlier]),
            "later": kind_figures([result for day, result in results.items() if day in later]),
        })
    table.sort(key=lambda entry: (-(entry.get("mean") if entry.get("mean") is not None else -math.inf), str(entry.get("name"))))
    check = {
        "chosen_on": {"sessions": len(earlier), "from": ordered[0] if earlier else None, "to": ordered[cut - 1] if earlier else None},
        "judged_on": {"sessions": len(later), "from": ordered[cut] if later else None, "to": ordered[-1] if later else None},
        "minimum": minimum,
    }
    both = [entry for entry in table if entry["earlier"]["n"] >= minimum and entry["later"]["n"] >= minimum]
    check["compared"] = len(both)
    if len(both) < 2:
        check["said"] = "too_few"
    else:
        by_earlier = sorted(both, key=lambda entry: (-entry["earlier"]["mean"], str(entry.get("name"))))
        by_later = sorted(both, key=lambda entry: (-entry["later"]["mean"], str(entry.get("name"))))
        first = by_earlier[0]
        later_means = [entry["later"]["mean"] for entry in both]
        check.update({
            "first_earlier": first["configuration"], "its_later_rank": by_later.index(first) + 1,
            "its_later_mean": first["later"]["mean"], "later_median": round(median(later_means), 3),
            "rank_correlation": rank_correlation([entry["earlier"]["mean"] for entry in both], later_means),
        })
        check["said"] = "held" if check["its_later_rank"] <= max(1, len(both) // 3) and first["later"]["mean"] > check["later_median"] \
            else "did_not_hold"
    return {"rows": table, "sessions": len(ordered), "check": check}
