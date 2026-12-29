"""WATA's trading as the console shows it: the overview, the positions, the orders, the signals, the figures."""

import datetime

import pytest

from conformance.admin.trades import Trades
from conformance.admin.world import NOW, TODAY

ON = {
    "trade.rules.market_closed_dates.market_closed_dates": ["25/12/2026", f"{TODAY:%d/%m/%Y}", "31/02/2026"],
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


def rows(bench, table: str, where: str = "true") -> int:
    """How many the database holds: what a page says is set against it."""
    return bench.place.sql(f"SELECT count(*) AS n FROM {table} WHERE {where}")[0]["n"]


def test_the_overview(bench):
    said = bench.get("/api/overview").json()
    assert len(said["open_positions"]) == rows(bench, "turbo_data_position", "position_status = 'Open'") == 3
    assert said["market_closed_today"] is True and said["limits"]["max_consecutive_losses"] == 3 and said["limits"]["cooldown_after_loss_minutes"] == 30, said


def test_the_days_nothing_is_traded_on(bench):
    said = bench.get("/api/market-calendar").json()
    assert said["closed_dates"]["count"] == 3 and said["closed_dates"]["unreadable"] == ["31/02/2026"], said["closed_dates"]


@pytest.mark.parametrize("query, status", (
    ("", 200), ("?limit=7&offset=5", 200), ("?offset=5000", 200), (f"?from={day(20)}&to={day(5)}", 200), ("?limit=0", 422), ("?limit=2001", 422), ("?status=neither", 422),
    ("?q=" + "x" * 101, 422), ("?action=" + "&action=".join("abcdefghi"), 422), ("?from=2026-13-01", 422), ("?from=yesterday", 422),
))
def test_the_positions(bench, query, status):
    bench.get(f"/api/positions{query}", status=status)


@pytest.mark.parametrize("query, where", (
    ("", "true"), ("status=open", "position_status = 'Open'"), ("status=closed", "position_status = 'Closed'"), ("q=citi", "instrument_name ILIKE '%citi%'"),
    ("q=SOCI%C3%89T%C3%89", "instrument_name ILIKE '%société%'"), ("q=%20%20", "true"), ("q=S103", "instrument_symbol ILIKE '%S103%'"), ("q=50%25", "false"),
    ("action=long", "action = 'long'"), ("action=long&action=short", "action IN ('long', 'short')"), ("action=neither", "false"),
))
def test_the_positions_looked_for(bench, query, where):
    found = bench.get(f"/api/positions?{query}&limit=2000").json()
    assert found["total"] == len(found["items"]) == rows(bench, "turbo_data_position", where)


@pytest.mark.parametrize("sort", (
    "instrument_name", "action", "position_amount", "position_open_price", "position_close_price", "position_close_reason", "position_profit_loss",
    "position_total_performance_percent", "position_max_performance_percent", "position_min_performance_percent", "position_status", "execution_time_open", "execution_time_close",
))
def test_the_positions_sorted(bench, sort):
    for direction in ("asc", "desc"):
        found = [one[sort] for one in bench.get(f"/api/positions?sort={sort}&direction={direction}&limit=60").json()["items"] if one[sort] is not None]
        if found and (sort.startswith("execution") or not isinstance(found[0], str)):  # words go by the database's own order
            assert found == sorted(found, reverse=direction == "desc")
    bench.get(f"/api/positions?sort={sort}x", status=422)


def test_each_position(bench):
    listed = bench.get("/api/positions").json()["items"]
    assert len(listed) > 40
    for position in listed:
        whole = bench.get(f"/api/positions/{position['position_id']}").json()
        assert whole["position"]["position_id"] == position["position_id"] and whole["orders"], whole
        bench.get(f"/api/positions/{position['position_id']}/chart")
    for none in ("0", "x%20y", "5000001x"):
        bench.get(f"/api/positions/{none}", status=404)
        bench.get(f"/api/positions/{none}/chart", status=404)


def test_the_orders_and_what_saxo_refused(bench):
    for query in PERIODS + ("?limit=3",):
        bench.get(f"/api/orders{query}")
    bench.get("/api/orders?limit=0", status=422)
    said = bench.get("/api/orders?limit=2000").json()
    assert said["total"] == len(said["items"]) == rows(bench, "turbo_data_order")
    # Asked again and again for one thing, several requests are one refusal, which says each.
    refused = [answer for one in said["refusals"] for answer in one["answers"] if answer["outcome"] == "refused"]
    assert len(said["refusals"]) > 10 and sum(answer["count"] for answer in refused) == rows(bench, "order_request", "outcome = 'refused'")


def test_each_signal(bench):
    journal = bench.get("/api/journal?limit=2000").json()
    assert journal["total"] == len(journal["items"]) == rows(bench, "signal_journal") > 100
    for signal in journal["items"]:
        bench.get(f"/api/signals/{signal['signal_uuid']}")
    fates = {bench.get(f"/api/signals/engine-{i}").json()["fate"]["key"] for i in range(1, 80)}
    assert len(fates) > 3, fates
    for none in ("engine-0", "engine-99999999", "engine-999999999999999999", "00000000-0000-4000-8000-000000000000", "nothing", "ENGINE-1"):
        bench.get(f"/api/signals/{none}", status=404)


def test_the_journal(bench):
    for query in PERIODS + ("?limit=5",):
        bench.get(f"/api/journal{query}")
    bench.get("/api/journal?limit=x", status=422)


def test_what_execution_cost(bench):
    for query in PERIODS[:-1]:
        bench.get(f"/api/execution{query}")
    for query in (PERIODS[-1], "?from=2024-01-01&to=2026-01-01"):  # the wrong way round, and more than a year
        bench.get(f"/api/execution{query}", status=422)
    assert len(bench.get("/api/execution").json()["trades"]) == rows(bench, "turbo_data_position", "position_status = 'Closed'")


@pytest.mark.parametrize("page", ("exits", "performance"))
def test_what_trades_made_and_how_they_ended(bench, page):
    for query in PERIODS:
        bench.get(f"/api/{page}{query}")
    said = bench.get(f"/api/{page}").json()["summary"]
    [sold] = bench.place.sql("""SELECT count(*) AS n, count(*) FILTER (WHERE position_total_performance_percent > 0) AS won,
                                       count(*) FILTER (WHERE position_total_performance_percent < 0) AS lost, round(sum(position_profit_loss)::numeric, 2)::float8 AS made
                                FROM turbo_data_position WHERE position_status = 'Closed'""")
    assert (said["trade_count"], said["win_count"], said["loss_count"], said["profit_loss"]) == (sold["n"], sold["won"], sold["lost"], sold["made"]), (said, sold)


def test_the_report_of_a_day(bench):
    for query in ("", *(f"?day={day(back)}" for back in (0, 1, 2, 5, 30, 400))):
        bench.get(f"/api/report{query}")
    for query in ("?day=2030-01-01", "?day=x"):
        bench.get(f"/api/report{query}", status=422)
