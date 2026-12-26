"""
The trader from outside: a signal becomes an order at Saxo, a position, its rows and what the operator is told of it; a
close, a sale that Saxo refuses, a stop in the middle of a purchase; what it does when the web server, the watchlist, Saxo
or the database fail it.
"""

import contextlib
import json
import re
import signal
import threading
import time
import urllib.parse
from datetime import datetime, timedelta, timezone

import pytest

from conformance.conftest import needed
from conformance.fakes.clock import Clock
from conformance.fakes.leads import Leads
from conformance.fakes.saxo import ACCOUNT, CLIENT, KEY, SECRET, Saxo, Turbo, refused
from conformance.fakes.scripted import Answer, Scripted
from conformance.harness import until
from conformance.queues import DURABLE, Queues
from conformance.services.test_saxo import Login

ROLE = "trader"
INDEX = 1909050
TOKEN = "made-up-token-of-the-tests-0123456789abcdefghi"
NOW = datetime(2026, 11, 18, 14, 10, tzinfo=timezone.utc)  # a Wednesday, in the hours of the market
ORDER, ORDERS, BALANCE = "POST /openapi/trade/v2/orders", "GET /openapi/port/v1/orders", "GET /openapi/port/v1/balances"
ID = "8a7e2c9e-0000-4000-8000-{:012}"


class WebServer(Scripted):
    """The web server: it holds each poll until a signal comes, as the real one does."""

    def __init__(self):
        super().__init__(self._held)
        self.stored: list[dict] = []
        self._came = threading.Condition()

    def gives(self, action: str, age: float = 0, **more) -> str:
        """A signal, stored now; the id it has."""
        with self._came:
            number = len(self.stored) + 1
            then = f"{NOW - timedelta(seconds=age):%Y-%m-%dT%H:%M:%SZ}"
            self.stored.append({"action": action, "indice": "us100", "signal_timestamp": then, "alert_timestamp": then, "confidence": 1.0,
                                "signal_uuid": ID.format(number), "received_timestamp": f"{NOW - timedelta(seconds=age):%Y-%m-%dT%H:%M:%S.000000Z}", "seq": number, **more})
            self._came.notify_all()
        return ID.format(number)

    def _held(self, request) -> Answer:
        if request.headers.get("authorization") != f"Bearer {TOKEN}":
            return Answer(401, {"detail": "Invalid token"})
        asked = dict(urllib.parse.parse_qsl(urllib.parse.urlsplit(request.path).query))
        fresh = lambda: [one for one in self.stored if one["seq"] > int(asked["after"])]
        with self._came:
            self._came.wait_for(fresh, float(asked["wait_ms"]) / 1000)
            return Answer(200, fresh())


class Trading:
    """A trader with its Saxo, its web server and its watchlist manager."""

    def __init__(self, place, saxo, queues, running, folder: str):
        self.place, self.saxo, self.queues, self.folder = place, saxo, queues, folder
        self.web = running.enter_context(WebServer())
        self.watchlist = running.enter_context(Scripted(self._best))
        self.service = None
        self._running = running

    def _best(self, request) -> Answer:
        asked = dict(urllib.parse.parse_qsl(urllib.parse.urlsplit(request.path).query))
        found = [one for one in self.saxo.turbos.values() if one.side.lower() == asked["direction"] and one.ask >= 4]
        if not found:
            return Answer(404, {"detail": "No cached turbo available for the requested key"})
        turbo = min(found, key=lambda one: one.ask)
        return Answer(200, {"watchlist": {"stale": False}, "selected_instrument": {
            "uic": turbo.uic, "asset_type": turbo.kind, "description": turbo.shown["Description"], "symbol": turbo.shown["Symbol"], "currency": "EUR", "decimals": 2,
            "quote": turbo.quote, "latest_ask": turbo.ask, "latest_bid": turbo.bid, "commissions": {"CostBuy": 0.0, "CostSell": 0.0}}})

    def start(self, runtime, changes: dict | None = None, environment: dict | None = None, **how):
        clock = Clock(self.folder, NOW)
        self.service = self.place.start(ROLE, runtime=runtime, environment={**clock.environment, **self.saxo.environment, **(environment or {})}, changes={
            "logging.persistant.log_path": self.folder, "trade.config.signal_polling.service_url": self.web.address,
            "trade.config.signal_polling.long_poll_wait_ms": 300, "trade.config.watchlist_manager.service_url": self.watchlist.address,
            "trade.config.general.retry_config": {"max_retries": 2, "retry_sleep_seconds": 0.2}, **(changes or {})}, **how)
        self._running.callback(self._ended)
        return self.service

    def _ended(self) -> None:
        if self.service.process.poll() is None:
            self.service.process.kill()
            self.service.process.wait()

    def ready(self, runtime, changes: dict | None = None, environment: dict | None = None):
        self.start(runtime, changes, environment).says("Trader startup complete")
        return self

    def row(self, statement: str, *arguments) -> dict | None:
        found = self.place.sql(statement, *arguments)
        return found[0] if found else None

    def decided(self, uuid: str, seconds: float = 20) -> dict:
        """What the journal says of a signal, once it is there."""
        return until(lambda: self.row("SELECT * FROM signal_journal WHERE signal_uuid = $1", uuid), seconds)

    def told(self) -> list[str]:
        """What the operator is told, since the last time."""
        return [body.decode() for body, _ in self.queues.taken("telegram_channel")]


@pytest.fixture(scope="module")
def queues():
    return Queues(needed("WATA_TEST_RABBITMQ"))


@pytest.fixture(scope="module")
def server(place):
    place.tables()
    place.seal("saxo.live.app", {"app_key": KEY, "app_secret": SECRET})
    place.seal("internal.token", {"token": TOKEN})
    return place


@pytest.fixture
def trading(server, queues, tmp_path):
    for queue in DURABLE:
        queues.taken(queue)
    for table in ("turbo_data_order", "turbo_data_position", "order_execution", "order_request", "signal_journal", "trade_risk_state", "service_heartbeat"):
        server.sql(f"DELETE FROM {table}")
    turbos = [Turbo(211, "Long", 23000, 5.00, 5.02, underlying=INDEX), Turbo(212, "Short", 24000, 4.50, 4.52, underlying=INDEX)]
    with contextlib.ExitStack() as running, Saxo(turbos) as saxo:
        login = Login(server)
        login.forget()
        login.put(saxo.login(), ago=(datetime.now(timezone.utc) - NOW).total_seconds())
        yield Trading(server, saxo, queues, running, str(tmp_path))


def without_moments(text: str) -> str:
    """A message without what is never the same twice."""
    text = re.sub(r"\n\n\n--- EXECUTION TIMING ---\n```json\n.*?\n```", " (timings)", text, flags=re.DOTALL)
    return re.sub(r"(Time|Signal to Exec Time): \d.*", r"\1: then", text)


def said(trading) -> list[str]:
    return [without_moments(json.loads(one)["message"]) for one in trading.told()]


def test_a_signal_becomes_a_position_and_a_close_sells_it(trading, led):
    trading.ready(led)
    first = trading.decided(trading.web.gives("long"))
    order, position = first["order_id"], first["position_id"]
    assert (first["outcome"], first["reason"], first["confidence"]) == ("executed", None, 1.0)
    bought = trading.row("SELECT * FROM turbo_data_position WHERE position_id = $1", position)
    assert (bought["action"], bought["position_amount"], bought["position_open_price"], bought["position_status"], bought["order_id"]) == ("long", 98, 5.02, "Open", order)
    [asked] = trading.saxo.of(ORDER)
    assert asked.json == {"Uic": 211, "AssetType": "MiniFuture", "Amount": 98, "BuySell": "Buy", "ManualOrder": False, "OrderType": "Market", "AmountType": "Quantity",
                          "OrderDuration": {"DurationType": "DayOrder"}, "AccountKey": ACCOUNT}

    closing = trading.decided(trading.web.gives("close-long"))
    assert (closing["outcome"], closing["reason"], closing["position_id"]) == ("closed", "Closed 1 position(s). Errors: 0", None)
    sold = trading.row("SELECT * FROM turbo_data_position WHERE position_id = $1", position)
    assert (sold["position_status"], sold["position_close_price"], sold["position_close_reason"], sold["position_profit_loss"]) == ("Closed", 5.0, "Explicit Close (long)", -1.96)
    assert trading.service.stop()[0] == 0

    placed, taken = trading.saxo.of(ORDER)
    assert taken.json == {**asked.json, "BuySell": "Sell"}
    assert taken.at - placed.at > 1  # one a second is what Saxo takes
    rows = trading.place.sql("SELECT * FROM order_request ORDER BY requested_at")
    assert [(row["request_id"], row["purpose"], row["signal_uuid"], row["position_id"], row["price_seen"], row["outcome"], row["recorded_by"]) for row in rows] == [
        (placed.headers["x-request-id"], "open", first["signal_uuid"], None, 5.02, "accepted", "trader"),
        (taken.headers["x-request-id"], "close", None, position, 5.0, "accepted", "trader")]
    assert not any(key in row["request_body"] for row in rows for key in ("AccountKey", ACCOUNT, CLIENT))
    assert [(row["purpose"], row["outcome"], row["lookups"]) for row in trading.place.sql("SELECT * FROM order_execution ORDER BY sent_at")] == [
        ("open", "confirmed", 1), ("close", "confirmed", 1)]
    assert [(row["buy_sell"], row["order_kind"], row["instrument_price"]) for row in trading.place.sql("SELECT * FROM turbo_data_order ORDER BY order_time")] == [
        ("Buy", "main", 5.02), ("Sell", "close", 5.0)]

    running, trade, closed, done = said(trading)
    version = re.search(r"Trader v([\d.]+) is", running)[1]
    assert running == f"WATA Async Trader v{version} is running (long-polling, 300ms wait on {trading.web.address}/latest-signals)."
    assert trade == (
        f'--- SIGNAL ---\nSignal kind: "long"\nSignal ID: "{first["signal_uuid"]}"\nSignal timestamp: "2026-11-18 15:10:00 CET"\n\n\n'
        "--- PRE-TRADE CLOSURE ---\nClosed existing positions. Initiated: 0, Errors: 0\n\n"
        "--- TURBO SEARCH ---\n\nFound: NASDAQ100 MINI Long 23000 SG\nSymbol: T211:xpar\nPrice (Ask): 5.02 EUR\nPrice Timestamp: N/A\nSignal to Ask Time: N/A\n"
        "Est. Cost BUY/SELL: 0.0/0.0\n\n\n--- POSITION ---\n\n\u2705 Position Opened Successfully\nInstrument: NASDAQ100 MINI Long 23000 SG\nOpen Price: 5.02 EUR\n"
        f"Amount: 98\nTotal price: 491.96\nOrder Cost: 0.0 EUR\nTime: then\nTotal Signal to Exec Time: then\nPosition ID: {position}\nOrder ID: {order}\n"
        f"Signal ID: {first['signal_uuid']} (timings)" + trade.partition(" (timings)")[2])
    assert closed == ("--- CLOSED POSITION ---\nInstrument: NASDAQ100 MINI Long 23000 SG\nOpen: 5.02 \u2192 Close: 5.0\nAmount: 98 | P/L: -1.96\n"
                      "Perf: -0.4% | Max during trade: 0.0%\nReason: Explicit Close (long)\nToday realized: 0.0%")
    assert done == "CLOSE-LONG: Closed 1 position(s). Errors: 0"

    timed = lambda line: re.sub(r"\d+ms'", "ms'", re.sub(r"at 2026-11-18 14:10:\S+", "then", line))
    lines = [timed(line) for line in trading.service.lines("INFO") if not line.startswith(("src.database.", "src.vault."))]
    assert lines == [
        "root: -------------------------------- Started wata-trader-async application", f"__main__: --- Starting WATA Async Trader v{version} ---",
        "src.mq_telegram.async_tools: AsyncTelegramSender connected to RabbitMQ.", *(["__main__: Connecting to PostgreSQL..."]),
        "root: Trading rules using timezone: Europe/Paris", "root: Cooldown after loss: 10 minutes", "root: Max trades per day: 8",
        "__main__: Initialising Saxo API client...", "src.trade.async_services: AsyncSaxoApiClient: initializing AsyncAPI for env 'live'",
        "__main__: Saxo account read (its keys are kept out of the logs)", "__main__: Trader startup complete. Waiting for signals (long-polling, 300ms wait)...",
        f"__main__: Dispatching action=long signal_uuid={first['signal_uuid']}",
        "src.trade.async_services: --- Closing positions (filter=None, exclude=None, only=None) ---",
        "src.trade.async_services: --- Executing trade signal: long on 1909050 (conf=1.0) ---",
        "src.trade.async_services: Position scale: tod=0.50 \u00d7 conf=1.00 = 0.50",
        "src.trade.async_services: Using watchlist-managed turbo for underlying=1909050 direction=long",
        "src.trade.async_services: Calculated bid amount: 98 (available=500.00, ask=5.0200, scale=0.50)",
        "src.trade.async_services: Placing Market Order: Buy 98 of 211 (MiniFuture)", f"src.trade.async_services: Order placed \u2014 OrderId: {order}",
        f"src.trade.async_services: Position found for order {order} after 1 attempt(s).",
        "src.trade.async_services: Trade execution complete. Timing: {'Scale Calc': 'ms', 'Find Turbo': 'ms', 'Get Balance': 'ms', 'Calc Amount': 'ms', "
        "'Place Order': 'ms', 'Confirm Pos': 'ms', 'DB Persist': 'ms', 'TOTAL': 'ms'}",
        f"__main__: Trade long executed \u2014 Order {order}, Position {position}", f"__main__: Dispatching action=close-long signal_uuid={closing['signal_uuid']}",
        "src.trade.async_services: --- Closing positions (filter=long, exclude=None, only=None) ---",
        "src.trade.async_services: Placing Market Order: Sell 98 of 211 (MiniFuture)", f"src.trade.async_services: Order placed \u2014 OrderId: {rows[1]['order_id']}",
        "root: Loss recorded then Cooldown of 10 minutes activated.", "src.trade.async_services: Closure done. Initiated=1, Errors=0, Not closed=0, Not listed=0",
        "__main__: Close action 'close-long': closed=1, errors=0, not sold=0, not listed=0", "__main__: --- Shutting down WATA Async Trader ---",
        "src.mq_telegram.async_tools: AsyncTelegramSender connection closed."]


def test_an_entry_the_other_way_sells_before_it_buys(trading, led):
    trading.ready(led, {"trade.rules.risk_management.cooldown_after_loss_minutes": 0})
    held = trading.decided(trading.web.gives("long"))["position_id"]
    turned = trading.decided(trading.web.gives("short"))
    assert turned["outcome"] == "executed"
    sold, bought = (trading.row("SELECT * FROM turbo_data_position WHERE position_id = $1", one) for one in (held, turned["position_id"]))
    assert (sold["position_status"], bought["action"], bought["position_status"], bought["instrument_uic"]) == ("Closed", "short", "Open", 212)
    assert [(one.json["BuySell"], one.json["Uic"]) for one in trading.saxo.of(ORDER)] == [("Buy", 211), ("Sell", 211), ("Buy", 212)]
    refusal = trading.decided(trading.web.gives("short"))
    assert (refusal["outcome"], refusal["reason"]) == ("refused", "Duplicate signal: short position already open")


def test_what_saxo_does_not_sell_is_handed_to_the_position_monitor(trading, led):
    trading.ready(led)
    held = trading.decided(trading.web.gives("long"))["position_id"]
    trading.saxo.answers(ORDER, refused("OrderRejected", "The market is closed."))
    closing = trading.decided(trading.web.gives("close-position"))
    assert closing["outcome"] == "failed" and held in closing["reason"], closing
    [(message, kept)] = trading.queues.taken("trading-ops")
    message = json.loads(message)
    assert re.fullmatch(r"2026-11-18T14:10:\d\dZ", message.pop("requested_at"))
    assert message == {"action": "close_position", "position_id": held, "reason": "Explicit Close (All)"}
    assert kept != 2  # not past a restart of RabbitMQ: a close asked long ago is refused anyway
    assert trading.row("SELECT * FROM turbo_data_position WHERE position_id = $1", held)["position_status"] == "Open"
    assert any(f"Not sold: {held}" in one for one in said(trading))


def test_a_purchase_under_way_is_finished_at_a_stop(trading, led):
    trading.ready(led, {"trade.config.general.retry_config": {"max_retries": 10, "retry_sleep_seconds": 0.3}})
    trading.saxo.filling = False
    uuid = trading.web.gives("long")
    until(lambda: trading.saxo.resting)
    trading.service.process.send_signal(signal.SIGTERM)
    time.sleep(0.7)
    assert trading.service.process.poll() is None
    trading.saxo.fills(next(iter(trading.saxo.resting)))
    assert trading.service.stop()[0] == 0
    decided = trading.decided(uuid, 0.1)
    held = trading.row("SELECT * FROM turbo_data_position WHERE position_id = $1", decided["position_id"])
    assert (decided["outcome"], held["position_status"], held["position_amount"]) == ("executed", "Open", 98)
    assert trading.row("SELECT * FROM order_execution")["outcome"] == "confirmed"
    polls = len(trading.web.asked)
    assert trading.service.lines("INFO")[-2:] == ["__main__: --- Shutting down WATA Async Trader ---", "src.mq_telegram.async_tools: AsyncTelegramSender connection closed."] or \
        trading.service.lines("INFO")[-3:-1] == ["__main__: --- Shutting down WATA Async Trader ---", "src.database.postgres: asyncpg connection pool closed."]
    assert len(trading.web.asked) == polls


def test_a_signal_of_before_the_start_is_not_replayed(trading, led):
    old, new = trading.web.gives("close-long", age=60), trading.web.gives("close-short")
    trading.ready(led)
    assert {key: trading.decided(old)[key] for key in ("outcome", "reason")} == {"outcome": "ignored", "reason": "Stored before the trader started: not replayed"}
    assert trading.decided(new)["reason"] == "No open position to close"
    trading.service.says(f"Not replaying signal stored before startup: action=close-long indice=us100 signal_uuid={old}")
    assert trading.service.process.poll() is None and not trading.saxo.of(ORDER)


def test_an_order_dearer_than_the_account_is_sent_again_smaller(trading, led):
    trading.ready(led, {"trade.config.position_sizing.time_of_day_scaling.enabled": False})
    seen = trading.saxo.turbos[211]
    trading.watchlist._usual = lambda request, best=trading._best, then=Turbo(211, "Long", 23000, 5.00, 5.02, underlying=INDEX): (
        trading.saxo.turbos.__setitem__(211, then), best(request), trading.saxo.turbos.__setitem__(211, seen))[1]
    seen.ask = 5.2  # it moved since the watchlist read it
    decided = trading.decided(trading.web.gives("long"))
    assert decided["outcome"] == "executed", decided
    assert [one.json["Amount"] for one in trading.saxo.of(ORDER)] == [198, 190]
    assert [(row["outcome"], row["error_code"], row["reason"]) for row in trading.place.sql("SELECT * FROM order_request ORDER BY requested_at")][0] == (
        "refused", "InsufficientFunds", None)


def test_a_web_server_that_fails_is_asked_again(trading, led):
    trading.web.answers("latest-signals", Answer(500), Answer(200, "<html>"))
    trading.ready(led)
    uuid = trading.web.gives("close-long")
    trading.decided(uuid)
    failures = trading.service.lines("ERROR")
    assert failures[:2] == [
        f"__main__: Error polling for latest signals: Server error '500 Internal Server Error' for url '{trading.web.address}/latest-signals?after=0&wait_ms=300'",
        "__main__: Error polling for latest signals: Expecting value: line 1 column 1 (char 0)"]


def test_between_signals_it_keeps_what_an_order_needs_ready(trading, led):
    trading.ready(led, {"trade.config.general.keep_warm_interval_seconds": 0.4})
    until(lambda: len(trading.saxo.of(BALANCE)) >= 3)
    looked = {urllib.parse.parse_qs(urllib.parse.urlsplit(one.path).query)["direction"][0] for one in trading.watchlist.asked}
    assert looked == {"long", "short"}
    assert trading.service.stop()[0] == 0
    assert not trading.saxo.of(ORDER) and not trading.place.sql("SELECT * FROM signal_journal")
    assert not trading.service.lines("WARNING", "ERROR", "CRITICAL")[1:]  # the credential still in config.json


def test_a_saxo_that_does_not_answer_stops_the_start(trading, led):
    trading.saxo.answers("GET /openapi/port/v1/accounts/me", Answer(503, "Service Unavailable"))
    trading.start(led)
    assert trading.service.process.wait(20) == 1
    [critical] = trading.service.lines("CRITICAL")
    assert critical.startswith("__main__: Unhandled startup error: ")
    assert said(trading) == ["CRITICAL STARTUP FAILURE: " + critical.partition("error: ")[2]]
    assert trading.service.lines("INFO")[-1] == "src.mq_telegram.async_tools: AsyncTelegramSender connection closed."


def test_a_database_that_is_lost(trading, led):
    with trading.place.a_way_to_the_database() as (way, address):
        trading.ready(led, {"postgresql.dsn": address})
        way.close()
        lost = trading.web.gives("long")
        trading.service.says("Could not journal the outcome of signal")
        way.open()  # a signal that comes at once then is traded
        assert trading.decided(trading.web.gives("long"))["outcome"] == "executed"
    assert trading.row("SELECT * FROM signal_journal WHERE signal_uuid = $1", lost) is None
    refused_by = r"\[Errno (\d+)\] Connection refused"  # by the system's number for it
    assert re.fullmatch(f"ERROR processing long: ConnectionRefusedError: {refused_by}", said(trading)[1])
    [error] = trading.service.lines("ERROR")
    number = re.fullmatch(f"__main__: Error processing action long: {refused_by}", error)[1]
    assert trading.service.lines("WARNING")[-1] == (
        f"src.trade.signal_journal: Could not journal the outcome of signal {lost}: ConnectionRefusedError({number}, 'Connection refused')")


@pytest.fixture
def leads(led, tmp_path):
    """The trader's server is one of several, and leads."""
    if led.name == "python":
        pytest.skip("since v1.3.0, in the Go alone")
    leads = Leads(tmp_path)
    leads.here()
    return leads


def seen(saxo, name: str, then) -> None:
    """``then()`` is done as Saxo gets each request of this name, before it answers."""
    usual = saxo._usual

    def answer(request):
        if f"{request.method} {request.path}".startswith(name):
            then()
        return usual(request)

    saxo._usual = answer


def test_a_purchase_is_written_down_before_it_leaves_where_another_server_may_take_over(trading, led, leads):
    there = []
    seen(trading.saxo, ORDER, lambda: there.append(trading.place.sql("SELECT request_id, purpose, outcome, instrument_uic, amount FROM order_request")))
    trading.ready(led, environment=leads.environment)
    assert trading.decided(trading.web.gives("long"))["outcome"] == "executed"
    [order] = trading.saxo.of(ORDER)
    assert there == [[{"request_id": order.headers["x-request-id"], "purpose": "open", "outcome": "no_answer", "instrument_uic": 211, "amount": 98}]]
    assert trading.place.sql("SELECT outcome FROM order_request") == [{"outcome": "accepted"}]
    assert trading.service.stop()[0] == 0


def test_a_purchase_that_cannot_be_written_down_first_does_not_leave(trading, led, leads):
    """On one server it does, and its row follows when it can: another one that takes over would not know of the position."""
    with trading.place.a_way_to_the_database() as (way, address):
        seen(trading.saxo, BALANCE, lambda: len(trading.web.stored) == 1 and way.close())
        trading.ready(led, {"postgresql.dsn": address}, environment=leads.environment)
        trading.web.gives("long")
        trading.service.says("The order was not sent. The server that would take over could not be told of it first (")
        until(lambda: any("The order was not sent." in one for one in said(trading)))
        assert not trading.saxo.of(ORDER) and trading.service.process.poll() is None
        way.open()
        assert trading.decided(trading.web.gives("long"))["outcome"] == "executed"


def test_no_order_leaves_once_another_server_may_trade(trading, led, leads):
    # The lead is lost while the trader waits for what its order is sized on: it is told of it, and has two seconds to end in.
    seen(trading.saxo, BALANCE, lambda: trading.web.stored and leads.elsewhere())
    trading.ready(led, environment=leads.environment)
    decided = trading.decided(trading.web.gives("long"))
    assert trading.service.process.wait(5) == 1
    assert (decided["outcome"], decided["reason"]) == ("failed", "OrderNotSentException: The order was not sent. srv2 leads, not this server (srv1).")
    assert not trading.saxo.of(ORDER) and not trading.saxo.positions
    [row] = trading.place.sql("SELECT outcome, error_code, error_message FROM order_request")
    assert row == {"outcome": "error", "error_code": "NotSent", "error_message": "The order was not sent. srv2 leads, not this server (srv1)."}
    assert trading.service.output().rstrip().endswith("wata-trader-async ended: srv2 leads, not this server (srv1).")
