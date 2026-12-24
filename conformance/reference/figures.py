"""
What ``internal/trades``, ``internal/backtest/robustness`` and ``internal/backtest/figures`` must answer: what trades and days
add up to, and how far that can be trusted.

An answer is held as the text a run writes in its files: the order of the keys, the kind of a number and all its digits.
"""

import json
from datetime import date, timedelta

from conformance.reference import a_gauss, answers, heard

TRADES = "internal/trades"
ROBUSTNESS = "internal/backtest/robustness"
FIGURES = "internal/backtest/figures"

ROBUSTNESS_TESTS = "tests/test_backtest_robustness.py"
RUN_TESTS = "tests/test_backtest_run.py"
GAP_TESTS = "tests/test_backtest_gaps.py"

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


@answers(TRADES, "bands", count=30)
def bands(draw, count):
    """What a trade's confidence and its turbo's price are said to be, at each band's edges and between them."""
    from src.admin.backtests import _confidence_group, _price_group

    edges = (None, 0.0, 0.25, 0.5, 0.75, 1.0, 1.25, 1.5, 2.0, 5.0, 6.0, 7.0, 8.5, 10.0, 12.0, 15.0, 20.0)
    for value in (*edges, *(round(draw.uniform(0, 18), 2) for _ in range(count - len(edges)))):
        yield {"value": value, "confidence": _confidence_group(value), "price": _price_group(value)}


@answers(TRADES, "holding", count=60)
def holding(draw, count):
    from src.admin.analysis import HOLDING_LABELS, holding_bucket

    for number in range(count):
        seconds = [None, -0.0, -1e-9, 300.0, 899.9999, 900.0, 3600.0, 14_400.0, float("inf")][number] if number < 9 else draw.uniform(-100, 20_000)
        yield {"seconds": seconds, "labels": list(HOLDING_LABELS), "want": holding_bucket(seconds)}


# ── whether a result holds ──


@heard(ROBUSTNESS, "risk", "src.backtest.robustness:risk_figures", ROBUSTNESS_TESTS)
def risk_asked(day_percents, trades):
    from src.backtest.robustness import daily_sharpe, risk_figures

    return {"days": written(day_percents), "trades": written(trades), "sharpe": daily_sharpe(day_percents), "want": written(risk_figures(day_percents, trades))}


@answers(ROBUSTNESS, "risk", count=110)
def risk(draw, count):
    for _ in range(count):
        trades = []
        for _ in range(draw.choice((0, 1, 2, 8, 25))):
            result = a_result(draw)
            trade = {"performance_percent": result, "max_performance_percent": draw.choice((max(result, 0.0), round(abs(result) + draw.uniform(0, 5), 2), 0.0, None)),
                     "holding_seconds": draw.choice((None, 0, 45, draw.randint(1, 30_000)))}
            for name in ("max_performance_percent", "holding_seconds"):
                if draw.random() < 0.05:
                    del trade[name]
            trades.append(trade)
        days = some_results(draw, 140)
        if draw.random() < 0.03 and days:
            days[draw.randrange(len(days))] = -100.0
        yield risk_asked(days, trades)
    # Results too far apart for a ratio.
    yield risk_asked([1.0], [{"performance_percent": 1e200, "max_performance_percent": 1e-200}, {"performance_percent": -1e-200}])


def some_curves(draw, least: int, most: int) -> list[dict]:
    """What the combinations of a sweep made each day: some of them the same, or nearly, some days missing from some."""
    days = some_days(draw.choice((0, 1, 3, 7, 8, 9, 11, 16, 20, 29)))
    curves = []
    for _ in range(draw.randint(least, most)):
        if curves and draw.random() < 0.25:
            before = draw.choice(curves)
            curves.append(dict(before) if draw.random() < 0.5 else {day: percent + draw.choice((0.0, 0.0, 0.01)) for day, percent in before.items()})
            continue
        steady = draw.choice((None, None, None, 0.0, 0.5, -1.0))
        curves.append({day: a_result(draw) if steady is None else steady for day in days if draw.random() < 0.97})
    return curves


@heard(ROBUSTNESS, "walk_forward", "src.backtest.robustness:walk_forward", ROBUSTNESS_TESTS)
def walk_forward_asked(curves, train_days, test_days, values=None):
    from src.backtest.robustness import walk_forward

    return {"curves": written(curves), "train": train_days, "test": test_days, "values": written(values),
            "want": written(walk_forward(curves, train_days, test_days, values=values))}


@answers(ROBUSTNESS, "walk_forward", count=50)
def walked_forward(draw, count):
    for _ in range(count):
        curves = some_curves(draw, 0 if draw.random() < 0.1 else 1, 6)
        values = draw.choice((None, [[place, round(place * 0.5, 1)] for place in range(len(curves))], [["é", None, True]] * len(curves)))
        yield walk_forward_asked(curves, draw.choice((0, 1, 2, 3, 5, 10)), draw.choice((0, 1, 2, 3, 5)), values)


@heard(ROBUSTNESS, "overfitting", "src.backtest.robustness:pbo", ROBUSTNESS_TESTS)
def overfitting_asked(curves, splits=8):
    from src.backtest.robustness import pbo

    return {"curves": written(curves), "want": written(pbo(curves, splits=splits))} if splits == 8 else None


@answers(ROBUSTNESS, "overfitting", count=50)
def overfitting(draw, count):
    for _ in range(count):
        yield overfitting_asked(some_curves(draw, 1, 7))


@heard(ROBUSTNESS, "deflated", "src.backtest.robustness:deflated_sharpe", ROBUSTNESS_TESTS)
def deflated_asked(day_percents, trials, trial_sharpes=None):
    from src.backtest.robustness import deflated_sharpe

    return {"days": written(day_percents), "trials": trials, "others": trial_sharpes, "want": written(deflated_sharpe(day_percents, trials, trial_sharpes=trial_sharpes))}


@answers(ROBUSTNESS, "deflated", count=150)
def deflated(draw, count):
    from src.backtest.robustness import deflated_sharpe

    for _ in range(count):
        days = some_results(draw, 70)
        if draw.random() < 0.4:  # a run that wins most of its days, so that its chance is not nothing
            days = [round(percent * 0.3 + draw.uniform(0, 1.2), 2) for percent in days]
        if draw.random() < 0.05:  # four days in twenty far above the others: a ratio whose own spread is nothing
            spread = draw.uniform(0.1, 3)
            mean = 4 / 3 * spread * (20 / 19) ** 0.5
            days = [mean + 2 * spread] * 4 + [mean - spread / 2] * 16
        trials = draw.choice((0, 1, 1, 2, 3, 20, 64, 500, 100_000, -4))
        if draw.random() < 0.05:  # a chance a hair under what is not taken for luck
            days, trials = [a_gauss(draw, 0, 1) for _ in range(40)], 1
            while (deflated_sharpe(days, trials) or {"probability": 0})["probability"] < 0.946:
                days = [percent + 0.01 for percent in days]
        others = draw.choice((None, [], [0.1], [None, 0.2], [0.3, 0.3, 0.3], [draw.choice((None, draw.uniform(-0.6, 0.6))) for _ in range(draw.randint(2, 20))]))
        yield deflated_asked(days, trials, others)


@answers(ROBUSTNESS, "chance", count=150, image=True)
def chance(draw, count):
    """
    The deflated ratio itself and the best of so many trials, before they are rounded: its own logarithms and powers are the C
    library's, whose last digit is not everywhere the same.
    """
    from src.backtest.robustness import deflated_sharpe_probability, expected_maximum_sharpe

    asked = [(2.5 / 250 ** 0.5, 1250, 100, 0.5 / 250, -3, 10)]  # Bailey and López de Prado's own example
    asked += [(draw.uniform(-1, 1), draw.choice((0, 1, 2, draw.randint(0, 500), draw.randint(0, 500))), draw.choice((-1, 1, 2, 3, 64, 5000)), draw.choice((-0.1, 0.0, draw.uniform(0, 0.2))),
               draw.uniform(-6, 6), draw.uniform(1, 40)) for _ in range(count - 1)]
    for sharpe, days, trials, variance, skew, kurtosis in asked:
        yield {"sharpe": float(sharpe), "days": days, "trials": trials, "variance": float(variance), "skew": float(skew), "kurtosis": float(kurtosis),
               "best": expected_maximum_sharpe(trials, variance), "want": deflated_sharpe_probability(sharpe, days, trials, variance, skew, kurtosis)}


@answers(ROBUSTNESS, "redrawn", count=40)
def redrawn(draw, count):
    from src.backtest.robustness import monte_carlo_drawdown, without_best_days

    for _ in range(count):
        days = some_results(draw, 90)
        yield {"days": written(days), "drawdown": written(monte_carlo_drawdown(days)), "without_best": written(without_best_days(days))}


# ── what a run found ──

# What the figures read in a trade, a day and a signal, and what one that a test made up without them is taken to have. A
# question has them as rows, in this order.
TRADE = {"performance_percent": 0.0, "max_performance_percent": 0.0, "min_performance_percent": 0.0, "holding_seconds": 0, "group": ""}
PAID = {"cost": 0.0, "scale_percent": 0.0, "commission": 0.0, "flags": []}
DAY = {"day": "", "day_percent": 0.0, "profit_loss": 0.0, "equity": 0.0, "partial": False}
SIGNAL = {"fate": "", "source": "", "rule": None, "trade_id": None, "refused_for_funds": []}


def _read(rows: list[dict], names: dict) -> list[dict]:
    return [{name: missing if row.get(name) is None else row[name] for name, missing in names.items()} for row in rows]


def _table(rows: list[dict]) -> str:
    return written([list(row.values()) for row in rows])


@heard(FIGURES, "trades", "src.backtest.figures:trade_figures", RUN_TESTS, GAP_TESTS)
def trades_asked(trades, day_percents, days_with_an_entry, with_range=True):
    from src.backtest.figures import trade_figures

    told = _read([{**trade, "group": trade["exit"]["group"]} for trade in trades], TRADE)
    return {"trades": _table(told), "days": written(day_percents), "entered": days_with_an_entry, "range": with_range,
            "want": written(trade_figures([{**trade, "exit": {"group": trade["group"]}} for trade in told], day_percents, days_with_an_entry, with_range=with_range))}


def a_traded(draw) -> dict:
    result = a_result(draw)
    return {
        "day": "2026-10-14", "performance_percent": result, "max_performance_percent": max(result, 0.0, a_result(draw)), "min_performance_percent": min(result, 0.0, a_result(draw)),
        "holding_seconds": draw.randint(0, 30_000), "cost": round(draw.uniform(5, 1000), 2), "scale_percent": draw.choice((100.0, 50.0, 33.3, 76.5)),
        "commission": draw.choice((0.0, 2.0, 4.0, 3.99)), "exit": {"group": draw.choice(("Stop-loss", "Take-profit", "Trailing stop", "Explicit close", "Other é"))},
        "flags": draw.sample(("hole", "sold_after_hole", "frozen_quote", "index_priced", "knocked_out", "carried", "unresolved"), draw.choice((0, 0, 0, 1, 1, 2, 3))),
    }


def some_trades(draw) -> list[dict]:
    trades = [a_traded(draw) for _ in range(draw.choice((0, 1, 2, 3, 8, 29, 30, 99, 100)))]
    kind = draw.random()
    if kind < 0.1:  # none of them lost, or none won, or none made anything
        trades = [{**trade, "performance_percent": abs(trade["performance_percent"])} for trade in trades]
    elif kind < 0.2:
        trades = [{**trade, "performance_percent": -abs(trade["performance_percent"])} for trade in trades]
    elif kind < 0.25:
        trades = [{**trade, "performance_percent": draw.choice((0.0, -0.0))} for trade in trades]
    return trades


@answers(FIGURES, "trades", count=50)
def traded(draw, count):
    for _ in range(count):
        percents = some_results(draw, 59)
        yield trades_asked(some_trades(draw), percents, draw.randint(0, len(percents)), draw.random() < 0.7)


@heard(FIGURES, "account", "src.backtest.figures:money", RUN_TESTS, GAP_TESTS)
def account_asked(trades, days, capital, signals):
    from src.backtest.figures import curve, money, rests_on, signal_tallies

    trades, days, signals = _read(trades, PAID), _read(days, DAY), _read(signals, SIGNAL)
    return {"trades": _table(trades), "days": _table(days), "capital": written(capital), "signals": _table(signals),
            "money": written(money(trades, days, capital, signals)), "curve": written(curve(days)), "tallies": written(signal_tallies(signals)),
            "rests_on": written(rests_on(trades, signals, days))}


@answers(FIGURES, "account", count=50)
def an_account(draw, count):
    for _ in range(count):
        capital = draw.choice((1000, 1000.0, 100, 21.82, 0, 0.0, 333.335))
        days, equity = [], capital
        for day in some_days(draw.choice((0, 1, 2, 5, 12, 40))):
            equity = max(0.0, round(equity + draw.choice((0.0, a_result(draw) * capital / 50)), 2))
            days.append({"day": day, "day_percent": a_result(draw), "profit_loss": a_result(draw), "equity": equity, "partial": draw.random() < 0.2})
        signals = []
        for _ in range(draw.choice((0, 1, 6, 25))):
            fate = draw.choice(("executed", "refused", "failed", "unpriced", "closed", "ignored", "not_a_signal"))
            rule = {"executed": None, "closed": None, "not_a_signal": "not_a_signal"}.get(
                fate, draw.choice(("market_hours", "cooldown", "insufficient_funds", "funds_refused", "no_market", "superseded", None)))
            signals.append({"fate": fate, "source": draw.choice(("pine", "journal", "schedule", "é")), "rule": rule,
                            "trade_id": draw.choice((None, 3, 12)), "refused_for_funds": draw.choice((None, [], [{"units": 100, "price": 5.61, "cost": 561.0}]))})
        yield account_asked(some_trades(draw)[:40], days, capital, signals)


@heard(FIGURES, "noise", "src.backtest.figures:noise_spread", GAP_TESTS)
def noise_asked(cells):
    from src.backtest.figures import noise_spread

    return {"cells": written(cells), "want": written(noise_spread(cells))}


@answers(FIGURES, "noise", count=30)
def noise(draw, count):
    for _ in range(count):
        levels = draw.sample((0, 1, 1.0, 0.1, 0.25, 0.5, 2, 0.0), draw.randint(1, 5))
        cells = [{"values": [level, seed], "whole": draw.choice((None, {}, {"total_percent": None}, *[{"total_percent": a_result(draw)}] * 9))}
                 for level in levels for seed in range(1, draw.randint(1, 5))]
        draw.shuffle(cells)
        yield noise_asked(cells)


@answers(FIGURES, "random", count=60)
def at_random(draw, count):
    from src.backtest.figures import against_random, histogram
    from src.backtest.rules import compounded

    for _ in range(count):
        totals = [compounded(some_results(draw, 25)) for _ in range(draw.choice((0, 1, 2, 5, 20, 100)))]
        if draw.random() < 0.25:  # nothing made, but by some: 0.0 and -0.0 keep the order they came in
            totals = [draw.choice((1.5, -1.5, 0.0, -0.0)[draw.randrange(3):]) for _ in range(draw.choice((3, 30, 100)))]
        total, seed, entries = draw.choice((a_result(draw), 0.0, *totals[:3])), draw.choice((1, 7, 20261012)), draw.randint(0, 500)
        yield {"total": total, "totals": totals, "seed": seed, "entries": entries, "want": written(against_random(total, totals, seed=seed, entries=entries)),
               "histogram": written(histogram(totals))}


@answers(FIGURES, "alone", count=80)
def alone(draw, count):
    """What the admin asks for by itself (src/admin/edge_watch.py, src/admin/run_projection.py), a quantile to its last digit."""
    from src.backtest.figures import longest_losing_streak, quantile, sample_size, worst_drawdown

    for _ in range(count):
        values = some_results(draw, 40)
        share = draw.choice((0.0, 0.01, 0.1, 0.5, 0.9, 0.99, 1.0, draw.random()))
        trades, days = draw.choice((0, 29, 30, 99, 100, 250)), draw.choice((0, 19, 20, 59, 60, 200))
        yield {"values": values, "share": share, "quantile": quantile(values, share), "streak": longest_losing_streak(values),
               "drawdown": worst_drawdown(values), "trades": trades, "days": days, "sample": sample_size(trades, days)}
