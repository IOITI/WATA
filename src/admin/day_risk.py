"""
What a day of trades risked on its way, beyond the result it ended at: a backtest's days (``backtest_days``) and each
configuration's result on a session of the Market days page (``session_results``). Pure, from the trades' results in
the order they closed:

    lowest         how low the day's compounded result went at its closes (0 when it never fell under)
    lowest_within  the same with each trade's worst point while it was held (its min_performance_percent)
    drawdown       its deepest fall from its own highest at its closes: losses after gains, which ``lowest`` hides
    losing_streak  the most trades lost one after the other (as a run's figures count them: 0 counts as lost)
    best_trade     its best trade's result
    without_best   what the day ended at without that trade
    one_trade      positive only thanks to it: two trades or more, the day above 0, the rest below
    to_cap         how many points ``lowest`` stood above the day's loss cap (max_day_loss): 0 or less, reached

A day is compounded as the trader's day rules compound it (``compounded``), in points of the turbo, as
``max_day_loss`` and ``day_profit_target`` count it. Outside the backtests' code digest: no run turns stale.
"""

from src.backtest.figures import longest_losing_streak, worst_drawdown
from src.backtest.rules import compounded
from src.backtest.settings import BacktestSettings


def cap_of(settings: dict | None) -> float | None:
    """The day's loss cap a run traded under (its settings' max_day_loss, the default when they name none)."""
    try:
        return float((settings or {}).get("max_day_loss", BacktestSettings.max_day_loss))
    except (TypeError, ValueError):
        return None


def figures(results: list[float], worst: list | None = None, cap: float | None = None) -> dict:
    """The figures of one day's trades, their results in the order they closed; nothing for a day without one."""
    if not results:
        return {}
    value = 1.0
    lowest = lowest_within = 0.0
    for index, result in enumerate(results):
        held_worst = worst[index] if worst is not None and index < len(worst) else None
        if held_worst is not None:
            lowest_within = min(lowest_within, (value * (1 + float(held_worst) / 100) - 1) * 100)
        value *= 1 + float(result) / 100
        lowest = min(lowest, (value - 1) * 100)
    best = max(results)
    rest = list(results)
    rest.remove(best)
    without_best = compounded(rest)
    said = {
        "lowest": round(lowest, 2),
        "lowest_within": round(min(lowest_within, lowest), 2),
        "drawdown": worst_drawdown([float(result) for result in results]),
        "losing_streak": longest_losing_streak([float(result) for result in results]),
        "best_trade": round(float(best), 2),
        "without_best": without_best,
        "one_trade": len(results) >= 2 and compounded(results) > 0 and without_best < 0,
    }
    if cap is not None:
        said["to_cap"] = round(lowest - float(cap), 2)
    return said


def short(found: dict, trades: int) -> dict:
    """
    The figures that say something, for an answer held small (``backtest_days``): ``lowest_within`` and ``drawdown``
    only below ``lowest``, a streak only of losses, the best trade and the day without it only for a day of two trades
    or more (one trade is the day itself), ``one_trade`` only when true.
    """
    said = {"lowest": found.get("lowest")}
    for name in ("lowest_within", "drawdown"):
        if found.get(name) is not None and found[name] < found["lowest"]:
            said[name] = found[name]
    if found.get("losing_streak"):
        said["losing_streak"] = found["losing_streak"]
    if trades >= 2:
        said["best_trade"], said["without_best"] = found.get("best_trade"), found.get("without_best")
    if found.get("one_trade"):
        said["one_trade"] = True
    if found.get("to_cap") is not None:
        said["to_cap"] = found["to_cap"]
    return said if found else {}


def closing_order(trades: list[dict]) -> list[dict]:
    """The trades with a result, in the order they closed."""
    return sorted((trade for trade in trades if trade.get("performance_percent") is not None),
                  key=lambda trade: str((trade.get("exit") or {}).get("filled_at") or ""))


def of_trades(trades: list[dict], cap: float | None = None, held_short: bool = False) -> dict:
    """The figures of a day's trades, as a run keeps them (trades.json); ``held_short``: only those that say something."""
    ordered = closing_order(trades)
    found = figures([float(trade["performance_percent"]) for trade in ordered],
                    [trade.get("min_performance_percent") for trade in ordered], cap)
    return short(found, len(ordered)) if held_short else found


def by_day(trades: list[dict], cap: float | None = None, held_short: bool = False) -> dict[str, dict]:
    """A run's trades, day by day (each trade's own ``day``, the day it was bought)."""
    days: dict[str, list[dict]] = {}
    for trade in trades:
        if trade.get("day"):
            days.setdefault(str(trade["day"]), []).append(trade)
    return {day: found for day, found in ((day, of_trades(group, cap, held_short)) for day, group in days.items()) if found}
