"""WATA's trading as the console shows it: the overview, the positions, the orders, the signals, the figures."""

import datetime
import json
import os

import pytest

from conformance.admin.trades import Trades
from conformance.admin.world import NOW, TODAY
from conformance.harness import ROOT

ON = {
    "trade.rules.market_closed_dates.market_closed_dates": ["25/12/2026", f"{TODAY:%d/%m/%Y}", "31/02/2026"],
    "trade.rules.risk_management.max_consecutive_losses": 3,
    "trade.rules.risk_management.max_drawdown_from_day_best_percent": 4.5,
    "trade.rules.risk_management.pause_below_balance_eur": 10,
    "trade.rules.risk_management.cooldown_after_loss_minutes": 30,
    "trade.config.capital_feed": {"enabled": True},
}
# Of two indices, the position monitor follows neither between quotes.
SETTINGS = {**ON, "trade.rules.allowed_indices.indice_ids": {"us100": "1909050"}, "trade.config.signal_sources": {"us100": "engine"}}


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


def test_where_each_open_position_is_sold(bench):
    """By the example's settings, with what the day made, and how far the index is from the turbo's knock-out."""
    place, now = bench.place, datetime.datetime.now(datetime.timezone.utc)
    place.sql("UPDATE turbo_data_position SET instrument_name = 'NASDAQ 100 TurboXL Short 24000.5 Citigroup' WHERE position_status = 'Open' AND action = 'short'")
    place.sql("CREATE TABLE IF NOT EXISTS capital_bar_10s_all PARTITION OF capital_bar_10s DEFAULT")
    [index] = place.sql("""INSERT INTO capital_instrument (epic, label, name, instrument_type, currency, decimals, opening_hours, first_seen_at, last_seen_at)
                           VALUES ('US100', 'us100', 'US Tech 100', 'INDICES', 'USD', 1, NULL, $1, $1) RETURNING id""", now)
    place.sql("""INSERT INTO capital_bar_10s (ts, instrument_id, bid_open, bid_high, bid_low, bid_close, ask_open, ask_high, ask_low, ask_close, updates)
                 VALUES ($1, $2, 23800, 23800, 23800, 23800, 23802, 23802, 23802, 23802, 3)""", now - datetime.timedelta(seconds=12), index["id"])
    overview = bench.get("/api/overview").json()
    day, held = overview["day"], bench.get("/api/positions?status=open").json()["items"]
    assert [one["position_id"] for one in held] == [one["position_id"] for one in overview["open_positions"]] and len(held) == 3
    with open(os.path.join(ROOT, "etc", "config_example.json"), encoding="utf-8") as file:
        trade = json.load(file)["trade"]
    thresholds = trade["config"]["position_management"]["performance_thresholds"]
    target = next(rule["rule_config"] for rule in trade["rules"] if rule["rule_type"] == "day_trading")["percent_profit_wanted_per_days"]
    for one in held:
        exits, paid = one["exits"], one["position_open_price"]
        assert exits["stop_loss"]["percent"] == thresholds["stoploss_percent"] and exits["take_profit"]["percent"] == thresholds["max_profit_percent"], exits
        assert exits["falls_to"]["price"] == pytest.approx(paid * (1 + exits["falls_to"]["percent"] / 100), abs=1e-3), exits
        reached = exits["day_target"]["sells_at"]["percent"]
        assert round(((1 + day["performance_percent"] / 100) * (1 + reached / 100) - 1) * 100, 2) == pytest.approx(target, abs=0.011), (day, exits)
        assert exits["rises_to"]["percent"] == min(reached, exits["take_profit"]["percent"]) and exits["by_clock"]["why"] == "end_of_day", exits
        if one["action"] == "short":  # 199.5 points under the level it is knocked out at
            assert (exits["knock_out"]["level"], exits["knock_out"]["index"], exits["knock_out"]["points"]) == (24000.5, 23801, 199.5), exits
        else:
            assert exits["knock_out"] is None, exits  # a name that says no level as Saxo writes it
        assert exits["saved_since"] is False and exits["stop_at_saxo"] is None, exits  # nothing was saved since the console started
    everywhere = {one["position_id"]: one.get("exits") for one in bench.get("/api/positions?limit=2000").json()["items"] if one["position_status"] == "Open"}
    assert everywhere == {one["position_id"]: one["exits"] for one in held}, "among the closed ones too"
    place.sql("""INSERT INTO order_request (request_id, requested_at, recorded_by, operation, purpose, position_id, order_id, price_seen, outcome)
                 VALUES ('9b0c6f5e-0000-4000-8000-000000000001', $1, 'trader', 'place', 'stop', $2, '77001', $3, 'accepted')""",
              now, held[0]["position_id"], held[0]["position_open_price"] * 0.7)
    stop = bench.get("/api/overview").json()["open_positions"][0]["exits"]["stop_at_saxo"]
    assert stop == {"percent": -30, "price": pytest.approx(held[0]["position_open_price"] * 0.7)}, stop
    place.sql("DELETE FROM order_request WHERE order_id = '77001'")
    place.sql("DELETE FROM capital_bar_10s")
    unknown = next(one for one in bench.get("/api/overview").json()["open_positions"] if one["action"] == "short")["exits"]["knock_out"]
    assert unknown["level"] == 24000.5 and unknown["points"] is None, unknown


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
