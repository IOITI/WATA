"""
The position monitor from outside: the positions held are followed on Saxo's stream and sold, by their price, with the
time or because it is asked; what it does when Saxo refuses, sells one itself, says nothing or is lost, when the database
is, and when it is stopped in the middle of a sale.
"""

import contextlib
import json
import re
import signal
import threading
import time
from datetime import datetime, timedelta, timezone

import pytest

from conformance.conftest import needed
from conformance.fakes.clock import Clock
from conformance.fakes.leads import Leads
from conformance.fakes.saxo import ACCOUNT, CLIENT, CONNECT, KEY, SECRET, Saxo, Turbo, refused
from conformance.fakes.scripted import CUT, Answer, Scripted
from conformance.harness import until
from conformance.queues import DURABLE, Queues
from conformance.services.test_saxo import Login

ROLE = "position_monitor"
NOW = datetime(2026, 11, 18, 14, 10, tzinfo=timezone.utc)  # a Wednesday, in the hours of the market
ORDER, ORDERS, POSITIONS = "POST /openapi/trade/v2/orders", "GET /openapi/port/v1/orders", "GET /openapi/port/v1/positions"
CLOSED = "GET /openapi/port/v1/closedpositions"
ON_THE_INDEX = {"trade.config.position_management.index_between_quotes": True, "trade.config.capital_feed.enabled": True}
QUICK = {"trade.config.general.streaming.reconcile_interval_seconds": 1, "trade.config.general.streaming.live_value_interval_seconds": 0.3,
         "trade.config.general.streaming.reconnect_delay_seconds": 0.2}


class Monitoring:
    """A position monitor with the Saxo it watches."""

    def __init__(self, place, saxo, queues, running, folder: str):
        self.place, self.saxo, self.queues, self.folder = place, saxo, queues, folder
        self.service = self.clock = None
        self._running, self._moment = running, NOW

    def holds(self, uic: int = 211, direction: str | None = "long", ago: float = 600, row: bool = True) -> str:
        """A position bought ``ago`` seconds ago at the price asked now, which WATA has a row of or not; its number."""
        turbo, opened, number = self.saxo.turbos[uic], self._moment - timedelta(seconds=ago), str(9000 + uic + len(self.saxo.positions))
        base = {"AccountId": "1/2EUR", "Amount": 20, "AssetType": turbo.kind, "CanBeClosed": True, "ClientId": "12", "Status": "Open", "Uic": uic,
                "ExecutionTimeOpen": f"{opened:%Y-%m-%dT%H:%M:%S.%f}Z", "OpenPrice": turbo.ask, "SourceOrderId": f"7{number}"}
        self.saxo.positions[number] = {
            "DisplayAndFormat": turbo.shown, "NetPositionId": f"{uic}__Share", "PositionId": number, "PositionBase": base,
            "PositionView": {"Ask": turbo.ask, "Bid": turbo.bid, "CurrentPrice": turbo.bid, "MarketState": "Open"}}
        if row:
            self.place.sql(
                "INSERT INTO turbo_data_position (action, position_id, position_amount, position_open_price, position_total_open_price, position_status, position_kind, "
                "execution_time_open, order_id, instrument_name, instrument_uic) VALUES ($1, $2, 20, $3, $4, 'Open', 'main', $5, $6, $7, $8)",
                direction, number, turbo.ask, 20 * turbo.ask, opened, f"7{number}", turbo.shown["Description"], uic)
        return number

    def start(self, runtime, changes: dict | None = None, at: datetime = NOW, environment: dict | None = None):
        self.clock, self._moment = Clock(self.folder, at), at
        login = Login(self.place)
        login.forget()
        login.put(self.saxo.login(), ago=(datetime.now(timezone.utc) - at).total_seconds())
        self.service = self.place.start(ROLE, runtime=runtime, environment={**self.clock.environment, **self.saxo.environment, **(environment or {})}, changes={
            "logging.persistant.log_path": self.folder, "trade.config.general.retry_config": {"max_retries": 3, "retry_sleep_seconds": 0.2}, **QUICK, **(changes or {})})
        self._running.callback(self._ended)
        return self.service

    def _ended(self) -> None:
        if self.service.process.poll() is None:
            self.service.process.kill()
            self.service.process.wait()

    def ready(self, runtime, *settings, **named):
        """Started, and following the positions."""
        self.start(runtime, *settings, **named).says("Position Monitor startup complete")
        until(lambda: self.saxo.connected() and self.saxo.references("positions"))
        return self

    def moves(self, bid: float, uic: int = 211) -> None:
        self.saxo.quotes(uic, bid, round(bid + 0.02, 2))

    def row(self, number: str) -> dict:
        [row] = self.place.sql("SELECT * FROM turbo_data_position WHERE position_id = $1", number)
        return row

    def ends(self, number: str, seconds: float = 20) -> dict:
        """The row of a position, once it says that it is closed."""
        return until(lambda: (row := self.row(number))["position_status"] == "Closed" and row, seconds)

    def told(self) -> list[str]:
        """What the operator is told, since the last time."""
        return [json.loads(body)["message"] for body, _ in self.queues.taken("telegram_channel")]

    def asks(self, **message) -> None:
        self.queues.put("trading-ops", json.dumps(message).encode())

    def moment(self, ago: float = 0) -> str:
        return f"{datetime.fromtimestamp(self.clock.now() - ago, timezone.utc):%Y-%m-%dT%H:%M:%SZ}"

    def index(self, price: float) -> None:
        """The index's price, as the Capital.com feed sends it."""
        quote = {"type": "quote", "ref": "capital/US100", "bid": price - 0.5, "ask": price + 0.5, "rx": self.clock.now() * 1000}
        self.queues.tell("wata.prices", "capital.US100.quote", json.dumps(quote).encode())


@pytest.fixture(scope="module")
def queues():
    return Queues(needed("WATA_TEST_RABBITMQ"))


@pytest.fixture(scope="module")
def server(place):
    place.tables()
    place.seal("saxo.live.app", {"app_key": KEY, "app_secret": SECRET})
    return place


@pytest.fixture
def monitoring(server, queues, tmp_path):
    for queue in DURABLE:
        queues.taken(queue)
    for table in ("turbo_data_order", "turbo_data_position", "order_execution", "order_request", "trade_risk_state", "service_heartbeat", "position_live_value",
                  "position_worst", "account_balance_history", "trade_performance"):
        server.sql(f"DELETE FROM {table}")
    server.sql("DROP TABLE IF EXISTS position_to_sell")  # which the Go makes, and the Python does not know
    turbos = [Turbo(211, "Long", 23500, 5.00, 5.02), Turbo(212, "Short", 24000, 4.50, 4.52)]
    with contextlib.ExitStack() as running, Saxo(turbos) as saxo:
        yield Monitoring(server, saxo, queues, running, str(tmp_path))


def test_a_position_under_its_stop_is_sold(monitoring, led):
    held = monitoring.holds()
    monitoring.ready(led)
    until(lambda: monitoring.place.sql("SELECT * FROM position_live_value"))
    monitoring.moves(5.05)
    monitoring.service.says("Bid=5.0500")
    monitoring.moves(4.1)
    row = monitoring.ends(held)
    assert (row["position_close_price"], row["position_close_reason"], row["position_profit_loss"], row["position_total_performance_percent"]) == (
        4.1, "Performance (Stoploss (-15%) hit at -18.33%)", -18.4, -18.33)
    monitoring.service.says("Loss recorded at")
    until(lambda: not monitoring.place.sql("SELECT * FROM position_live_value"))
    assert monitoring.service.stop()[0] == 0

    [sold] = monitoring.saxo.of(ORDER)
    assert sold.json == {"Uic": 211, "AssetType": "MiniFuture", "Amount": 20, "BuySell": "Sell", "ManualOrder": False, "OrderType": "Market", "AmountType": "Quantity",
                         "OrderDuration": {"DurationType": "DayOrder"}, "AccountKey": ACCOUNT}
    [request] = monitoring.place.sql("SELECT * FROM order_request")
    assert (request["request_id"], request["purpose"], request["position_id"], request["action"], request["reason"], request["price_seen"], request["outcome"], request["recorded_by"]) == (
        sold.headers["x-request-id"], "close", held, "long", row["position_close_reason"], 4.1, "accepted", "position_monitor")
    assert not any(key in request["request_body"] for key in ("AccountKey", ACCOUNT, CLIENT))
    [order] = monitoring.place.sql("SELECT * FROM turbo_data_order")
    assert (order["order_id"], order["buy_sell"], order["order_kind"], order["instrument_price"]) == (request["order_id"], "Sell", "close", 4.1)
    [became] = monitoring.place.sql("SELECT * FROM order_execution")
    assert (became["purpose"], became["outcome"], became["position_id"]) == ("close", "confirmed", held)
    assert row["position_max_performance_percent"] == 0.6
    [worst] = monitoring.place.sql("SELECT * FROM position_worst")
    assert (worst["position_id"], worst["worst_percent"]) == (held, -18.33)

    with open(f"{monitoring.folder}/performance_2026-11-18.jsonl", encoding="utf-8") as file:
        results = [json.loads(line) for line in file]
    assert [(one["performance"], one["bid"]) for one in results][-2:] == [(0.6, 5.05), (-18.33, 4.1)]
    assert {**results[-1], "time": "", "current_minute": 0} == {"position_id": held, "performance": -18.33, "open_price": 5.02, "bid": 4.1, "time": "", "current_hour": 15, "current_minute": 0}
    assert results[-1]["time"].startswith("2026-11-18 15:1")

    running, closed = monitoring.told()
    version = re.search(r"Monitor v([\d.]+) is", running)[1]
    assert running == f"WATA Position Monitor v{version} is running (WebSocket streaming + trading-ops queue)."
    assert closed == ("--- CLOSED POSITION ---\nInstrument: NASDAQ100 MINI Long 23500 SG\nOpen: 5.02 \u2192 Close: 4.1\nAmount: 20 | P/L: -18.4\n"
                      "Perf: -18.33% | Max during trade: 0.6%\nReason: Performance (Stoploss (-15%) hit at -18.33%)\nToday realized: 0.0%")
    lost = "root: Loss recorded then Cooldown of 10 minutes activated."  # noted beside the sale: as it is decided, then once its end is known
    lines = [re.sub(r"(ctx|pos)-[0-9a-f]{12}", r"\1", re.sub(r"at 2026-11-18 14:1\d:\S+", "then", line)) for line in monitoring.service.lines("INFO")]
    assert lines.count(lost) == 2
    graceful = "src.saxo_streaming.client: WebSocket closed gracefully."  # which Python, ended by that very close, has no time to say
    kept = [line for line in lines if line not in (lost, graceful) and not line.startswith(("src.database.", "src.vault."))]
    gone = f"src.saxo_streaming.client: Position {held} removed from the stream: Saxo deleted it."  # as Saxo answers the order, before or after
    followed = f"src.trade.async_services: Pos {held}: Open=5.0200, Bid=5.0000, Perf=-0.40%"
    assert [line for i, line in enumerate(kept) if line != followed or line not in kept[:i]] == [
        "root: -------------------------------- Started wata-position-monitor application", f"__main__: --- Starting WATA Position Monitor v{version} ---",
        "src.mq_telegram.async_tools: AsyncTelegramSender connected to RabbitMQ.", "src.trade.async_services: AsyncSaxoApiClient: initializing AsyncAPI for env 'live'",
        "root: Trading rules using timezone: Europe/Paris", "root: Cooldown after loss: 10 minutes", "root: Max trades per day: 8",
        "__main__: Position Monitor startup complete. Streaming to live, also consuming trading-ops queue.",
        "src.saxo_streaming.client: Connecting to Saxo WebSocket (contextId=ctx) \u2026", "src.saxo_streaming.client: WebSocket connected.",
        "src.saxo_streaming.client: Position subscription created (refId=pos). Snapshot: 1 positions.", followed,
        f"src.trade.async_services: Pos {held}: Open=5.0200, Bid=5.0500, Perf=0.60%", f"src.trade.async_services: Pos {held}: Open=5.0200, Bid=4.1000, Perf=-18.33%",
        "src.trade.async_services: Placing Market Order: Sell 20 of 211 (MiniFuture)",
        *sorted((f"src.trade.async_services: Order placed \u2014 OrderId: {request['order_id']}", gone), key=kept.index),
        "__main__: Stopping: no new sale from now on", "src.saxo_streaming.client: Position subscriptions for context ctx removed.", "__main__: --- Shutting down WATA Position Monitor ---",
        "src.mq_telegram.async_tools: AsyncTelegramSender connection closed."]


def test_a_close_that_is_asked_for(monitoring, led):
    held, other = monitoring.holds(), monitoring.holds(212, "short")
    monitoring.ready(led)
    monitoring.queues.put("trading-ops", b"no JSON", b'{"action": "dance"}', b'{"action": "close_position"}')
    monitoring.asks(action="close_position", position_id=held, requested_at=monitoring.moment(ago=90))
    monitoring.asks(action="close_position", position_id="1234", requested_at=monitoring.moment())
    monitoring.asks(action="close_position", position_id=held, requested_at=monitoring.moment())
    monitoring.asks(action="close_position", position_id=other, requested_at=monitoring.moment(), reason="Explicit Close (All)")
    assert monitoring.ends(held)["position_close_reason"] == f"Explicit Close (position {held})"
    assert monitoring.ends(other)["position_close_reason"] == "Explicit Close (All)"
    assert not monitoring.queues.waiting("trading-ops") and monitoring.service.stop()[0] == 0
    looked, sold = monitoring.saxo.of(ORDERS), monitoring.saxo.of(ORDER)
    assert len(looked) == 2 and [one.json["Uic"] for one in sold] == [211, 212] and sold[1].at - sold[0].at > 0.9
    said = monitoring.service.lines("INFO", "WARNING", "ERROR")
    done = "{{'closed_initiated_count': {}, 'errors_count': 0, 'closed_position_ids': {}, 'pending': False}}".format
    assert [line for line in said if line.startswith("__main__: ") and not line.endswith(" ---")] == [
        "__main__: Position Monitor startup complete. Streaming to live, also consuming trading-ops queue.",
        "__main__: Cannot decode message: Expecting value: line 1 column 1 (char 0)", "__main__: Unknown ops action: dance",
        "__main__: Close request without a position_id: {'action': 'close_position'}",
        *[line for line in said if line.startswith(f"__main__: Ignoring a close request for {held} that is not fresh: 2026-11-18T14:0")],
        f"__main__: Close of position 1234 requested by the admin: {done(0, [])}", f"__main__: Close of position {held} requested by the admin: {done(1, [held])}",
        f"__main__: Close of position {other} requested by the trader: {done(1, [other])}", "__main__: Stopping: no new sale from now on"]
    told = monitoring.told()
    assert re.fullmatch(f"Close of position {held} requested from the admin was IGNORED: the request was not fresh \\(sent 2026-11-18T14:0\\d:\\d\\dZ\\).", told[1])
    assert told[2] == "Close of position 1234 requested by the admin: nothing done, it is not open."
    assert [one.partition("\n")[0] for one in told[3:]] == ["--- CLOSED POSITION ---"] * 2


def test_a_sale_that_saxo_refuses_is_made_again(monitoring, led):
    held = monitoring.holds()
    monitoring.saxo.answers(ORDER, refused("OrderRejected", "The market is closed."), CUT)
    monitoring.ready(led)
    monitoring.moves(4.1)
    monitoring.service.says("Order placed", 30)
    row = monitoring.ends(held)
    assert row["position_close_reason"] == "Performance (Stoploss (-15%) hit at -18.33%)"
    asked = monitoring.saxo.of(ORDER)
    assert len(asked) == 3 and len({one.headers["x-request-id"] for one in asked}) == 3
    assert asked[1].at - asked[0].at > 0.9 and asked[2].at - asked[1].at > 1.8  # a second later, then two
    assert len(monitoring.saxo.of(ORDERS)) == 2  # is one at work already? But at the first, which waits for nothing
    assert [(one["outcome"], one["error_code"]) for one in monitoring.place.sql("SELECT * FROM order_request ORDER BY requested_at")] == [
        ("refused", "OrderRejected"), ("no_answer", None), ("accepted", None)]
    until(lambda: monitoring.queues.waiting("telegram_channel") >= 4)
    first, why = monitoring.told()[1:3], "Performance (Stoploss (-15%) hit at -18.33%)"
    assert first[0].startswith(f"Could not sell position {held} ({why}): OrderPlacementError: ") and "The market is closed." in first[0]
    assert f"Position {held} is no longer open at Saxo, after 2 failed attempt(s) to sell it ({why})." in first[1] or "CLOSED POSITION" in first[1]


def test_a_sale_at_work_at_saxo_is_waited_for(monitoring, led):
    held = monitoring.holds()
    monitoring.saxo.resting["8001"] = {"Uic": 211, "Amount": 20, "BuySell": "Sell", "OrderType": "Market"}
    monitoring.ready(led)
    monitoring.asks(action="close_position", position_id=held, requested_at=monitoring.moment())
    monitoring.service.says(f"Close of position {held} requested")
    assert not monitoring.saxo.of(ORDER)
    monitoring.saxo.fills("8001")
    assert monitoring.ends(held)["position_close_reason"] == "SaxoAPI"  # not one of WATA's, for all it knows
    until(lambda: monitoring.queues.waiting("telegram_channel") >= 4)
    told = monitoring.told()[1:]
    assert told[0] == (f"Could not sell position {held} (Explicit Close (position {held})): A sale is still working at Saxo (order 8001): waiting for it to be filled. "
                       "WATA keeps trying until Saxo no longer lists it.")
    assert sorted(told[1:]) == [f"Position {held} is no longer open at Saxo, after 1 failed attempt(s) to sell it (Explicit Close (position {held})).",
                                f"SYNC CLOSE: {held} (NASDAQ100 MINI Long 23500 SG)\nPerf: -0.4%"]


def test_a_position_that_saxo_sells(monitoring, led):
    held = monitoring.holds()
    monitoring.ready(led)
    until(lambda: monitoring.place.sql("SELECT * FROM position_live_value"))
    monitoring.saxo.turbos[211].bid = 1.0
    monitoring.saxo.sells(held)
    row = monitoring.ends(held)
    assert (row["position_close_reason"], row["position_close_price"], row["position_total_performance_percent"]) == ("SaxoAPI", 1.0, -80.08)
    monitoring.service.says(f"Reconciled position {held} as closed at Saxo.")
    assert monitoring.told()[1:] == [f"SYNC CLOSE: {held} (NASDAQ100 MINI Long 23500 SG)\nPerf: -80.08%"]
    assert monitoring.place.sql("SELECT * FROM trade_risk_state")  # no position is opened for a while
    assert not monitoring.saxo.of(ORDER)


def test_a_stream_that_is_cut_is_opened_again(monitoring, led):
    held = monitoring.holds()
    monitoring.ready(led)
    monitoring.moves(5.01)
    monitoring.service.says("Bid=5.0100")
    monitoring.saxo.answers(f"GET {CONNECT}", Answer(503), CUT)
    monitoring.saxo.drops()
    until(lambda: not monitoring.saxo.connected())
    monitoring.moves(4.1)  # nobody hears it now: Saxo says again what came after the last message heard
    row = monitoring.ends(held)
    assert row["position_close_reason"] == "Performance (Stoploss (-15%) hit at -18.33%)"
    assert len(monitoring.saxo.of(f"GET {CONNECT}")) == 4 and monitoring.service.process.poll() is None


def test_a_stream_that_says_nothing_is_done_without(monitoring, led):
    held = monitoring.holds()
    monitoring.ready(led)
    monitoring.service.says(f"Pos {held}")
    monitoring.saxo.feeds.clear()  # its connection stays, and brings nothing
    monitoring.clock.shows(NOW + timedelta(seconds=70))
    monitoring.service.says("checking the positions through REST")
    said = until(lambda: [one for one in monitoring.told() if one.startswith("The position stream")])
    assert re.fullmatch(r"The position stream \(connected\) has brought nothing for \d\d s while positions are open: WATA checks their exits through Saxo's REST API every 5 s.", said[0])
    monitoring.moves(4.1)
    assert monitoring.ends(held)["position_close_reason"] == "Performance (Stoploss (-15%) hit at -18.33%)"


def test_a_position_that_was_lost_is_watched_again(monitoring, led):
    mine, others = monitoring.holds(row=False), monitoring.holds(212, row=False)
    monitoring.place.sql("INSERT INTO order_request (request_id, purpose, outcome, order_id, action, requested_at) VALUES ('r', 'open', 'accepted', $1, 'long', $2)", f"7{mine}", NOW)
    monitoring.ready(led)
    until(lambda: len(monitoring.saxo.of(POSITIONS)) >= 2)
    monitoring.clock.shows(NOW + timedelta(seconds=75))
    row = until(lambda: next(iter(monitoring.place.sql("SELECT * FROM turbo_data_position")), None))
    assert (row["position_id"], row["action"], row["position_amount"], row["position_open_price"], row["position_total_open_price"], row["position_kind"], row["order_id"], row["instrument_uic"]) == (
        mine, "long", 20, 5.02, 100.39999999999999, "main", f"7{mine}", 211)
    told = until(lambda: monitoring.queues.waiting("telegram_channel") >= 3 and monitoring.told())
    assert sorted(told[1:]) == [
        f"Position {mine} (NASDAQ100 MINI Long 23500 SG), bought by WATA (order 7{mine}), had no record: WATA manages it again (stops, the day's close).",
        f"Position {others} (NASDAQ100 MINI Short 24000 SG) at Saxo was not bought by WATA: WATA leaves it alone."]
    monitoring.moves(4.1)
    assert monitoring.ends(mine)["position_close_reason"] == "Performance (Stoploss (-15%) hit at -18.33%)"
    assert others in monitoring.saxo.positions


def test_nothing_is_held_once_the_day_is_over(monitoring, led):
    held = monitoring.holds()
    monitoring.ready(led, at=datetime(2026, 11, 18, 20, 55, 57, tzinfo=timezone.utc))
    row = monitoring.ends(held)
    assert row["position_close_reason"] == "Explicit Close (End of day)"
    until(lambda: monitoring.queues.waiting("telegram_channel") >= 3)
    assert monitoring.told()[1] == f"Position {held} was still open after the day's close (21:55): WATA sells it."
    assert monitoring.service.written()[-1][0] >= "2026-11-18 20:56:00"


def slow_orders(saxo, seconds: float) -> threading.Event:
    """Saxo takes the orders at once and says so later; what is given is set as it takes one."""
    usual, taken = saxo._usual, threading.Event()

    def later(request):
        answer = usual(request)
        if request.method == "POST" and request.path.endswith("/orders"):
            taken.set()
            time.sleep(seconds)
        return answer

    saxo._usual = later
    return taken


def test_a_stop_in_the_middle_of_a_sale(monitoring, led):
    held, taken = monitoring.holds(), slow_orders(monitoring.saxo, 1.5)
    monitoring.ready(led)
    monitoring.moves(4.1)
    assert taken.wait(10)
    code, after = monitoring.service.stop()
    row = monitoring.row(held)
    assert (code, row["position_status"], row["position_close_price"]) == (0, "Closed", 4.1) and 1 < after < 6
    assert monitoring.place.sql("SELECT * FROM order_execution")[0]["outcome"] == "confirmed"
    assert len(monitoring.saxo.of(ORDER)) == 1
    assert "__main__: Stopping: no new sale from now on" in monitoring.service.lines("INFO")


def test_a_database_that_is_lost(monitoring, led):
    held, other = monitoring.holds(), monitoring.holds(212, "short")
    with monitoring.place.a_way_to_the_database() as (way, address):
        monitoring.ready(led, {"postgresql.dsn": address})
        monitoring.service.says(f"Pos {other}")
        way.close()
        monitoring.service.says("Could not publish the live position values: ")
        monitoring.moves(4.1)  # sold all the same
        until(lambda: held not in monitoring.saxo.positions)
        monitoring.service.says("Could not read open positions from DB")
        way.open()
        assert monitoring.ends(held, 30)["position_close_price"] == 4.1
        monitoring.moves(3.5, 212)
        assert monitoring.ends(other)["position_close_reason"] == "Performance (Stoploss (-15%) hit at -22.57%)"


def test_the_report_of_the_day(monitoring, led):
    monitoring.ready(led)
    monitoring.asks(action="daily_stats")
    monitoring.service.says("Daily stats sent.")
    [balance] = monitoring.place.sql("SELECT * FROM account_balance_history")
    assert (str(balance["date_day"]), balance["total_value"]) == ("2026-11-18", 1000.0)
    assert monitoring.place.sql("SELECT * FROM trade_performance")
    report = monitoring.told()[1]
    assert report.startswith("\U0001f4ca Trading Report | 2026/11/18\n") and "Current Account Balance: 1,000.00 \u20ac\n" in report


def test_a_position_is_judged_on_the_index_between_two_quotes(monitoring, led):
    held = monitoring.holds()
    monitoring.ready(led, ON_THE_INDEX)
    monitoring.service.says("Exits judged on US100 between Saxo's quotes.")
    monitoring.service.says(f"Pos {held}")
    monitoring.index(24000)
    time.sleep(0.3)
    monitoring.moves(5.01)
    monitoring.service.says("Bid=5.0100")
    until(lambda: monitoring.index(23890) or monitoring.saxo.of(ORDER), every=0.3)
    row = monitoring.ends(held)
    assert re.fullmatch(r"Performance \(Stoploss \(-15%\) hit at -19.04%; US100 between quotes: 4.064 from 5.01, \d+ s\)", row["position_close_reason"]), row


def test_another_login_that_saxo_asks_for_ends_it(monitoring, led):
    monitoring.holds()
    monitoring.ready(led)
    monitoring.saxo.tells(("_disconnect", [{"ReferenceId": "_disconnect"}]))
    monitoring.service.says("Received _disconnect from Saxo")
    monitoring.moves(5.01)  # it leaves at the next message
    assert monitoring.service.process.wait(20) == 0  # Docker starts it again
    assert "__main__: --- Shutting down WATA Position Monitor ---" in monitoring.service.lines("INFO")


def test_a_saxo_that_does_not_answer_stops_the_start(monitoring, led):
    monitoring.saxo.answers("GET /openapi/port/v1/accounts/me", Answer(503, "Service Unavailable"))
    monitoring.start(led)
    assert monitoring.service.process.wait(20) == 1
    [critical] = monitoring.service.lines("CRITICAL")
    assert critical.startswith("__main__: Unhandled startup error: ")
    assert monitoring.told() == ["Position Monitor CRITICAL FAILURE: " + critical.partition("error: ")[2]]
    assert monitoring.service.lines("INFO")[-1] == "src.mq_telegram.async_tools: AsyncTelegramSender connection closed."


def test_what_it_says_of_itself(monitoring, led):
    """It takes a minute, the time that the watcher outside waits for the first word."""
    held = monitoring.holds()
    monitoring.place.sql("DELETE FROM credential_check")
    with Scripted(lambda _: Answer(301, headers={"Location": "/elsewhere"})) as watcher:
        monitoring.ready(led, ON_THE_INDEX, environment={"WATA_HEARTBEAT_URL": f"{watcher.address}/ping/made-up-secret"})
        [shown] = until(lambda: monitoring.place.sql("SELECT * FROM position_live_value"))
        assert (shown["position_id"], shown["bid"], shown["performance_percent"]) == (held, 5.0, -0.4)
        monitoring.service.says("Exits judged on US100")
        monitoring.index(24000)

        def heard():
            """The heartbeat that holds the quote: often the second one, and a stream that said nothing until then would be done without."""
            monitoring.moves(5.0)
            return monitoring.place.sql("SELECT * FROM service_heartbeat WHERE service = $1 AND figures->>'positions_listed' = '1' "
                                        "AND figures->'index_between_quotes'->>'received' = '1'", ROLE)

        [beat] = until(heard, 30, every=1)
        figures = json.loads(beat["figures"])
        [ping] = until(lambda: watcher.asked, 70)
        [check] = until(lambda: monitoring.place.sql("SELECT * FROM credential_check WHERE name = 'heartbeat.url'"))
    assert (ping.method, ping.path, ping.body) == ("GET", "/ping/made-up-secret", b"")
    assert (check["role"], check["ok"], check["detail"]) == (ROLE, True, "Answered 301")
    assert "made-up-secret" not in monitoring.service.output() + "".join(monitoring.service.lines("INFO", "WARNING", "ERROR"))
    for moment in ("last_message_at", "last_update_at"):
        assert re.fullmatch(r"2026-11-18T14:1\d:\d\d\.\d+\+00:00", figures.pop(moment))
    index = figures.pop("index_between_quotes")
    assert re.fullmatch(r"2026-11-18T14:1\d:\d\d\.\d+\+00:00", index.pop("quote_at"))
    assert (figures, index) == ({"stream_connected": True, "positions_listed": 1, "rest_fallback_since": None, "close_intents": []},
                                {"epic": "US100", "in_trading_hours": True, "received": 1})


def in_go_alone(led) -> None:
    if led.name == "python":
        pytest.skip("since v1.3.0, in the Go alone")


def test_a_sale_that_one_did_not_live_to_make_is_made_by_the_next(monitoring, led):
    in_go_alone(led)
    held = monitoring.holds()
    monitoring.saxo.answers(ORDER, *[refused("OrderRejected", "The market is closed.")] * 2)
    monitoring.ready(led)
    monitoring.asks(action="close_position", position_id=held, requested_at=monitoring.moment())
    monitoring.service.says(f"Close of position {held} requested by the admin")
    [row] = until(lambda: monitoring.place.sql("SELECT * FROM position_to_sell"))
    assert (row["position_id"], row["direction"], row["reason"]) == (held, "long", f"Explicit Close (position {held})")
    monitoring.service.process.kill()  # no time to leave anything to anyone
    monitoring.service.process.wait()
    assert not monitoring.queues.taken("trading-ops")

    monitoring.ready(led)  # its price never moved: nothing else has it sold
    monitoring.service.says(f"Position {held} was still to be sold (Explicit Close (position {held})) as the position monitor before this one ended: taken up.")
    assert monitoring.ends(held)["position_close_reason"] == f"Explicit Close (position {held})"
    until(lambda: not monitoring.place.sql("SELECT * FROM position_to_sell"))


def test_a_server_that_takes_over_waits_for_the_sale_of_the_one_before(monitoring, led, tmp_path):
    in_go_alone(led)
    leads = Leads(tmp_path)
    leads.here()
    held = monitoring.holds()
    monitoring.saxo.resting["8001"] = {"Uic": 211, "Amount": 20, "BuySell": "Sell", "OrderType": "Market"}  # sent, and not written down
    monitoring.ready(led, environment=leads.environment)
    monitoring.moves(4.1)
    until(lambda: any("A sale is still working at Saxo (order 8001)" in one for one in monitoring.told()))
    assert not monitoring.saxo.of(ORDER)
    monitoring.saxo.fills("8001")
    monitoring.ends(held)
    assert not monitoring.saxo.of(ORDER)
