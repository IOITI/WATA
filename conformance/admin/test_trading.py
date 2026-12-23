"""WATA's trading as the console shows it: the overview, the positions, the orders, the signals, the figures."""

import datetime

import pytest

from conformance.admin.trades import Trades
from conformance.admin.world import NOW

ON = {
    "trade.rules.market_closed_dates.market_closed_dates": ["25/12/2026", f"{NOW:%d/%m/%Y}", "31/02/2026"],
    "trade.rules.risk_management.max_consecutive_losses": 3,
    "trade.rules.risk_management.max_drawdown_from_day_best_percent": 4.5,
    "trade.rules.risk_management.pause_below_balance_eur": 10,
    "trade.rules.risk_management.cooldown_after_loss_minutes": 30,
    "trade.config.capital_feed": {"enabled": True},
}
SETTINGS = ON


def made(place) -> None:
    Trades().put(place)


def day(back: int) -> str:
    return (NOW - datetime.timedelta(days=back)).date().isoformat()


# The days asked: all of them, a few, one, none that traded, the wrong way round.
PERIODS = ("", f"?from={day(20)}", f"?to={day(20)}", f"?from={day(40)}&to={day(10)}", f"?from={day(3)}&to={day(3)}", "?from=2020-01-01&to=2020-02-01", f"?from={day(1)}&to={day(9)}")


def test_the_overview(bench):
    # Read at two moments, a second apart at most: nothing in it is the moment itself.
    bench.get("/api/overview")


def test_the_days_nothing_is_traded_on(bench):
    bench.get("/api/market-calendar")


def test_the_positions(bench):
    for query in ("", "?status=open", "?status=closed", "?limit=7&offset=5", "?offset=5000", "?limit=0", "?limit=2001", "?status=neither", f"?from={day(20)}&to={day(5)}",
                  "?q=citi", "?q=SOCI%C3%89T%C3%89", "?q=%20%20", "?q=S103", "?q=50%25", "?action=long", "?action=long&action=short", "?action=neither", "?q=" + "x" * 101, "?action=" + "&action=".join("abcdefghi"),
                  "?from=2026-13-01", "?from=yesterday"):
        bench.get(f"/api/positions{query}", status=None)


@pytest.mark.parametrize("sort", (
    "instrument_name", "action", "position_amount", "position_open_price", "position_close_price", "position_close_reason", "position_profit_loss",
    "position_total_performance_percent", "position_max_performance_percent", "position_min_performance_percent", "position_status", "execution_time_open", "execution_time_close",
))
def test_the_positions_sorted(bench, sort):
    for direction in ("asc", "desc"):
        bench.get(f"/api/positions?sort={sort}&direction={direction}&limit=60")
    bench.get(f"/api/positions?sort={sort}x", status=422)


def test_each_position(bench):
    listed = bench.get("/api/positions").json()["items"]
    assert len(listed) > 40
    for position in listed:
        bench.get(f"/api/positions/{position['position_id']}")
        bench.get(f"/api/positions/{position['position_id']}/chart")
    for none in ("0", "x%20y", "5000001x"):
        bench.get(f"/api/positions/{none}", status=404)
        bench.get(f"/api/positions/{none}/chart", status=404)


def test_the_orders_and_what_saxo_refused(bench):
    for query in PERIODS + ("?limit=3", "?limit=0"):
        bench.get(f"/api/orders{query}", status=None)
    assert bench.get("/api/orders").json()["refusals"]


def test_each_signal(bench):
    journal = bench.get("/api/journal?limit=2000").json()
    assert journal["total"] == len(journal["items"]) > 100
    for signal in journal["items"]:
        bench.get(f"/api/signals/{signal['signal_uuid']}")
    fates = {bench.get(f"/api/signals/engine-{i}").json()["fate"]["key"] for i in range(1, 80)}
    assert len(fates) > 3, fates
    for none in ("engine-0", "engine-99999999", "engine-999999999999999999", "00000000-0000-4000-8000-000000000000", "nothing", "ENGINE-1"):
        bench.get(f"/api/signals/{none}", status=404)


def test_the_journal(bench):
    for query in PERIODS + ("?limit=5", "?limit=x"):
        bench.get(f"/api/journal{query}", status=None)


def test_what_execution_cost(bench):
    for query in PERIODS + ("?from=2024-01-01&to=2026-01-01",):
        bench.get(f"/api/execution{query}", status=None)
    assert bench.get("/api/execution").json()["trades"]


def test_how_trades_ended(bench):
    for query in PERIODS:
        bench.get(f"/api/exits{query}")


def test_what_trades_made(bench):
    for query in PERIODS:
        bench.get(f"/api/performance{query}")


def test_the_report_of_a_day(bench):
    for query in ("", *(f"?day={day(back)}" for back in (0, 1, 2, 5, 30, 400)), "?day=2030-01-01", "?day=x"):
        bench.get(f"/api/report{query}", status=None)
