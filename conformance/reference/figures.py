"""
What ``internal/trades``, ``internal/backtest/robustness`` and ``internal/backtest/figures`` must answer: what trades and days
add up to, and how far that can be trusted.

An answer is held as the text a run writes in its files: the order of the keys, the kind of a number and all its digits.
"""

import json
from datetime import date, timedelta

from conformance.reference import answers, heard

TRADES = "internal/trades"

REASONS = (
    "Performance (Stoploss (-15%) hit at -16.2%)", "Performance (Takeprofit (60%) hit at 61%)", "Performance (Trailing Stop: peak 9.1%, now 0.8%)",
    "Performance (Daily profit target (1.7%) potentially met (1.9%))", "Flat before CPI (14:30)", "Explicit Close (All)", "Explicit Close (long)",
    "Explicit Close (position 5001)", "SaxoAPI", "something new", "", None,
)


def written(answer) -> str:
    """An answer as a run writes it in a file."""
    return json.dumps(answer, separators=(",", ":"))


def a_result(draw) -> float:
    """What a trade or a day made, in percent: to the cent, as WATA keeps it, some of them equal, some nothing, of either sign."""
    kind = draw.random()
    if kind < 0.1:
        return draw.choice((0.0, -0.0))
    if kind < 0.25:
        return draw.choice((-7.0, -7.5, 2.5, 8.0, 0.01, -0.01))
    if kind < 0.3:
        return draw.uniform(-3, 3)
    return round(draw.uniform(-9, 9), 2)


def some_results(draw, most: int) -> list[float]:
    count = draw.choice((0, 1, 2, 3, 5, 7, 8, 9, 19, 20, 21, 30, 60, most))
    kind = draw.random()
    if kind < 0.05:
        return [draw.choice((0.0, -0.0)) for _ in range(count)]
    if kind < 0.1:
        return [a_result(draw)] * count
    if kind < 0.15:
        return [abs(a_result(draw)) for _ in range(count)]
    if kind < 0.2:
        return [-abs(a_result(draw)) for _ in range(count)]
    return [a_result(draw) for _ in range(count)]


def some_days(count: int, first: date = date(2026, 10, 12)) -> list[str]:
    """Weekdays in a row, as a run names them."""
    days, day = [], first
    while len(days) < count:
        if day.weekday() < 5:
            days.append(day.isoformat())
        day += timedelta(days=1)
    return days


# ── the trades ──


def a_closed_trade(draw) -> dict:
    best = draw.choice((None, 0.0, -0.0, round(draw.uniform(0, 12), 2), round(draw.uniform(0, 12), 2), round(draw.uniform(0, 12), 2)))
    held = draw.choice((None, -5.0, 0.0, 299.999, 300.0, 900.0, 3600.0, 14400.0, draw.uniform(0, 20_000), draw.uniform(0, 20_000)))
    opened = draw.random() < 0.9
    return {
        "close_reason": draw.choice(REASONS), "performance_percent": draw.choice((a_result(draw), a_result(draw), a_result(draw), None)),
        "max_performance_percent": best, "profit_loss": draw.choice((a_result(draw) * 3, round(draw.uniform(-50, 50), 2), 0.0, None)),
        "holding_seconds": held, "open_hour": draw.randint(8, 21) if opened else None, "open_weekday": draw.randint(1, 5) if opened else None,
    }


def some_closed_trades(draw) -> list[dict]:
    count = draw.choice((0, 1, 2, 5, 12, 30))
    trades = [a_closed_trade(draw) for _ in range(count)]
    if draw.random() < 0.15:  # nothing made at all, or nothing known of it
        trades = [{**trade, "performance_percent": draw.choice((0.0, -0.0, None)), "profit_loss": draw.choice((0.0, None))} for trade in trades]
    return trades


@heard(TRADES, "exits", "src.admin.analysis:summarise_exits", "tests/test_admin_analysis.py")
def exits_asked(trades):
    from src.admin.analysis import summarise_exits
    from src.admin.weekday_hour import opened_weekday_hour, stats_by_weekday_hour

    return {"trades": written(trades), "want": written(summarise_exits(trades)),
            "week": written(stats_by_weekday_hour(trades, opened_weekday_hour))}


@answers(TRADES, "exits", count=30)
def exits(draw, count):
    for _ in range(count):
        yield exits_asked(some_closed_trades(draw))


@answers(TRADES, "groups", count=40)
def groups(draw, count):
    """The trades by what a page asks for: in the groups' own order, or in an order that has some of them."""
    from src.admin.analysis import stats_by

    for _ in range(count):
        trades = some_closed_trades(draw)
        kinds = draw.sample(("Under 5", "5 to 7", "7 to 10", "10 to 15", "15 and above", "é", "\U0001f600", "Z", "a", ""), draw.randint(1, 6))
        of = [draw.choice((*kinds, None)) for _ in trades]
        order = None if draw.random() < 0.5 else draw.sample(kinds, draw.randint(0, len(kinds))) + ["Not given"]
        places = iter(range(len(trades)))
        yield {"trades": written(trades), "of": of, "order": order, "want": written(stats_by(trades, lambda _: of[next(places)], order, name="price"))}


@answers(TRADES, "holding", count=60)
def holding(draw, count):
    from src.admin.analysis import HOLDING_LABELS, holding_bucket

    for number in range(count):
        seconds = [None, -0.0, -1e-9, 300.0, 899.9999, 900.0, 3600.0, 14_400.0, float("inf")][number] if number < 9 else draw.uniform(-100, 20_000)
        yield {"seconds": seconds, "labels": list(HOLDING_LABELS), "want": holding_bucket(seconds)}
