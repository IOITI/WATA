"""
The trader (src/trader/__init__.py) at work: signals come, and all that it asks, writes down, says and logs is kept, each at
its moment, on a clock that goes straight to the next thing to do.

The Saxo it trades on is made up, and lives: its cash, its positions and its closed positions follow the orders it takes.
What it answers depends on the moment and on what was ordered before, so each answer is kept with its question. Go is given
the same one when it asks the same at the same moment, and none otherwise.
"""

import asyncio
import copy
import json
import logging
import os
import random
import re
import tempfile
import types
from datetime import datetime, timedelta, timezone
from fractions import Fraction
from unittest import mock

from conformance.reference import answers
from conformance.reference.broker import KINDS, OF_THE_CLIENT, REFUSALS, SILENCES, UNREAD, Stage, after_its_end, text
from conformance.reference.saxo import Hurried

TRADER = "internal/trader"
CONFIG = "tests/test_config.json"
ASKED = {**KINDS, "GetSessionCapabilities": "session", "PatchSessionCapabilities": "full", "InstrumentDetails": "details"}
LOGGERS = {"src.trade.async_services", "src.trade.order_tracker", "root", "src.trade.signal_journal", "src.trade.trader_watch",
           "src.trade.ops_queue", "src.trade.watchlist_client"}
EFFORT = re.compile(r"processor \d+ ms, \d+ page")  # what the machine did, which is never the same
# What takes time takes whole hundredths of a second, and signals come between two: a signal and what the trader does between
# signals never fall on one moment, whose order would be chance. A poll that is not held takes 4 ms, and its pace the rest of
# whole hundredths.
EACH = 10  # milliseconds
FUNDS = (400, "Bad Request", {"ErrorInfo": {"ErrorCode": "InsufficientFunds", "Message": "The account does not have sufficient funds."}})
DETAILS = (
    {"SupportedOrderTypes": ["Market", "StopIfTraded"], "TickSizeScheme": {"DefaultTickSize": 0.01, "Elements": [{"HighPrice": 5, "TickSize": 0.005}]}},
    {"SupportedOrderTypes": ["Market", "StopIfTraded"], "TickSizeStopOrder": 0.05, "TickSize": 0.01},
    {"SupportedOrderTypes": ["Market", "StopIfTraded"]}, {"SupportedOrderTypes": ["Market"]})
NOT_OWNED = (400, "Bad Request", {"ErrorInfo": {"ErrorCode": "NotOwned", "Message": "Instrument is not owned."}})


class Refused(Exception):
    """What Saxo does not take: its status, its reason and its body."""


class Floor(Stage):
    """The trader's outside: a Saxo that follows its orders, the watchlist, the search, and WATA's rows."""

    def __init__(self, play: dict, loop, begun: datetime):
        self.play, self.loop, self.begun, self.events = play, loop, begun, []
        self.answers: list[dict] = []
        self.open = [dict(one) for one in play["managed"]]
        self.cash = float(play["cash"])
        self.held = [[one, 0, None] for one in play["at_saxo"]]  # a position, since when, until when
        self.gone: list = []  # a closed position, since when it is listed
        self.asks: dict[int, float] = {}
        self.ordered = 0
        self.levels = list(play["levels"])
        self.risk = {key: None if at is None else begun + timedelta(milliseconds=at) for key, at in play["risk"].items()}

    @property
    def at(self) -> int:
        return round((self.loop.time() - Hurried.BEGUN) * 1000)

    def now(self) -> datetime:
        return self.begun + timedelta(seconds=round(self.loop.time() - Hurried.BEGUN, 6))

    def moment(self, at) -> int | None:
        return None if at is None else round((at - self.begun).total_seconds() * 1000)

    # What is asked outside

    async def answered(self, kind: str, about, make, within=(2, 42)):
        draw = random.Random(f"{self.play['seed']} {self.at} {kind} {text(about)}")
        answer = {"after": draw.randrange(*within) * EACH / 1000}
        if draw.random() < self.play["wrong"] and kind not in ("watchlist", "turbos"):
            if draw.random() < 0.35:
                answer["silent"], answer["words"] = draw.choice(SILENCES)
                if draw.random() < 0.5:  # it was done all the same
                    self.made(make, draw, answer["after"])
            else:
                answer |= self.said(Refused(*draw.choice(REFUSALS)))
        else:
            answer |= self.made(make, draw, answer["after"])
        if answer not in self.answers:
            self.answers.append(answer)
        self.note("asked", kind, about, self.answers.index(answer))
        await asyncio.sleep(answer["after"])
        return answer

    def made(self, make, draw, after) -> dict:
        try:
            body = make(draw, self.at + round(after * 1000))
        except Refused as refusal:
            return self.said(refusal)
        except Exception as error:
            return {"raises": [type(error).__name__, str(error)], "with": getattr(error, "search_context", None)}
        return {"body": body}

    def said(self, refusal: Refused) -> dict:
        status, reason, body = refusal.args
        return {"status": status, "reason": reason, "body": body if isinstance(body, str) else json.dumps(body)}

    async def request(self, endpoint):
        import httpx

        from src.saxo_openapi.exceptions import OpenAPIError

        kind = ASKED[type(endpoint).__name__]
        about = None
        if kind == "place":
            about, make = json.loads(text(endpoint.data)), lambda draw, then: self.placed(endpoint.data, draw, then)
        elif kind == "cancel":
            about = str(endpoint).rsplit("/", 1)[1]
            make = lambda draw, then: {"Orders": [{"OrderId": one} for one in about.split(",")]}  # noqa: E731
        elif kind == "details":
            uic, asset_type = str(endpoint).rsplit("/", 2)[1:]
            about, make = [int(uic), asset_type], lambda draw, then: draw.choice(DETAILS)
        elif kind in ("session", "full"):
            make = self.level if kind == "session" else self.levelled
        else:
            about, make = endpoint.params.get("$top"), lambda draw, then: getattr(self, f"its_{kind}")(draw)
        answer = await self.answered(kind, about, make)
        if answer.get("silent"):
            raise getattr(httpx, answer["silent"])(answer["words"])
        if "status" in answer:
            raise OpenAPIError(answer["status"], answer["reason"], answer["body"])
        return copy.deepcopy(answer["body"])

    def placed(self, order: dict, draw, then: int):
        """An order is taken: its position is there a while later, or gone."""
        self.ordered += 1
        order_id = str(7100 + self.ordered)
        if "Orders" in order:  # a stop, beside a position
            return draw.choice(({"Orders": [{"OrderId": order_id}]}, {"OrderId": order_id}))
        uic, units = order["Uic"], order["Amount"]
        if order["BuySell"] == "Buy":
            price = round(self.asks.get(uic, 5.0) * self.play["dearer"], 3)
            if units * price > self.cash:
                raise Refused(*FUNDS)
            self.cash = round(self.cash - units * price, 6)
            seen = draw.choice((0, 0, 10, 20, 350, 900, 2500) if draw.random() > self.play["lost"] else (None,))
            if seen is not None:
                base = {"Amount": units, "AssetType": order["AssetType"], "CanBeClosed": True, "OpenPrice": price, "SourceOrderId": order_id,
                        "Status": "Open", "Uic": uic, "ExecutionTimeOpen": f"{self.now():%Y-%m-%dT%H:%M:%S.%f}Z"}
                if draw.random() < 0.7:
                    base["RelatedOpenOrders"] = []
                shown = {"Description": "US Tech 100 Long 24100 é", "Symbol": "T1:xmil", "Currency": "EUR"}
                one = {"PositionId": str(6000 + self.ordered), "PositionBase": base, "PositionView": {"Bid": round(price * 0.99, 2), "Ask": price}}
                if draw.random() < 0.95:
                    one["DisplayAndFormat"] = shown
                self.held.append([one, then + seen, None])
            return {"OrderId": order_id} if draw.random() < 0.97 else {"OrderId": order_id, "Orders": []}
        held = next((one for one in self.held if one[2] is None and one[1] <= self.at and one[0]["PositionBase"]["Uic"] == uic), None)
        if held is None:
            raise Refused(*NOT_OWNED)
        base, view = held[0]["PositionBase"], held[0].get("PositionView") or {}
        paid, bid = base["OpenPrice"], view.get("Bid") or base["OpenPrice"]
        held[2] = then + draw.choice((0, 10, 180, 700, 2600))
        self.cash = round(self.cash + base["Amount"] * bid, 6)
        closed = {"OpeningPositionId": held[0]["PositionId"], "Amount": base["Amount"], "OpenPrice": paid, "ClosingPrice": bid,
                  "ProfitLossOnTrade": round((bid - paid) * base["Amount"], 2), "ExecutionTimeClose": f"{self.now():%Y-%m-%dT%H:%M:%S.%f}Z"}
        self.gone.append([{"ClosedPosition": closed, "DisplayAndFormat": {"Description": "US Tech 100 Short 25900"}}, held[2] + draw.choice((0, 0, 400, 3000))])
        return {"OrderId": order_id}

    def shown(self) -> list:
        return [one for one, since, until in self.held if since <= self.at and (until is None or self.at < until)]

    def its_positions(self, draw):
        return {"__count": len(self.shown()), "Data": self.shown()}

    def its_closed(self, draw):
        return {"Data": [one for one, since in self.gone if since <= self.at]}

    def its_orders(self, draw):
        return {"Data": []}

    def its_balance(self, draw):
        worth = sum(one["PositionBase"]["Amount"] * ((one.get("PositionView") or {}).get("Bid") or 0) for one in self.shown())
        body = {"SpendingPower": round(self.cash, 2), "TotalValue": round(self.cash + worth, 2)}
        if draw.random() < 0.03:
            del body[draw.choice(("SpendingPower", "TotalValue"))]
        return body

    def level(self, draw, then):
        level = [one for since, one in self.levels if since <= self.at][-1]
        return {"TradeLevel": level, "DataLevel": "Premium" if level == "FullTradingAndChat" else "Standard"} if level else {}

    def levelled(self, draw, then):
        """The full level is given a little later, unless another app holds on to it."""
        if draw.random() < 0.6:
            self.levels.append([then + 3000, "FullTradingAndChat"])

    # The turbos

    def a_turbo(self, draw, direction: str) -> dict:
        ask = draw.choice(self.play["prices"])
        uic = draw.choice((52001, 52002, 52003))
        one = {"uic": uic, "asset_type": "WarrantKnockOut", "description": f"US Tech 100 {direction.title()} 24100 é", "symbol": "T1:xmil",
               "currency": "EUR", "decimals": draw.choice((2, 3)), "quote": {"Ask": ask, "Bid": 5, "AskTime": "14:31:07Z"},
               "commissions": draw.choice(({"CostBuy": 2.5, "CostSell": 3}, {"CostBuy": 0.0}, {})), "latest_ask": ask, "latest_bid": 5}
        self.asks[uic] = ask or 5.0
        return {"selected_instrument": one}

    async def get_best_turbo(self, *, direction, indice=None, underlying_uic=None):
        def make(draw, then):
            if draw.random() >= self.play["watched"]:
                return {}
            return {**self.a_turbo(draw, direction), "watchlist": {"stale": False}}

        return self.found(await self.answered("watchlist", [underlying_uic, direction], make, (0, 5))) or None

    async def find_turbos(self, exchange_id, underlying_uics, keywords, *args):
        from src.trade import exceptions

        def make(draw, then):
            if draw.random() >= self.play["none"]:
                return self.a_turbo(draw, keywords)
            raise draw.choice((
                exceptions.NoTurbosAvailableException("No turbos found within price range (4-15).", {"keywords": keywords}),
                exceptions.NoMarketAvailableException("No markets available for long in CATS_SAXO."),
                exceptions.TokenAuthenticationException("Saxo's login lapsed"), ValueError("not é")))

        return self.found(await self.answered("turbos", [exchange_id, underlying_uics, keywords], make, (15, 90)))

    def found(self, answer: dict):
        from src.trade import exceptions

        if answer.get("raises"):
            kind, words = answer["raises"]
            error, context = getattr(exceptions, kind, ValueError), answer["with"]
            raise error(words.split(" (Search Context")[0], context) if context else error(words)
        return copy.deepcopy(answer["body"])

    # The rows

    def failing(self, name: str) -> None:
        if name in self.play["fails"]:
            raise Exception(f"no {name}")

    async def insert_turbo_order_data(self, row):
        from src.database.postgres import _DATETIME_FIELDS, _normalize_temporal_fields

        self.failing("order")
        cost = row["order_cost"]
        await super().insert_turbo_order_data(
            {**_normalize_temporal_fields(row, datetime_fields=_DATETIME_FIELDS), "order_cost": None if cost is None else float(cost)})

    async def insert_turbo_open_position_data(self, row):
        from src.database.postgres import _DATETIME_FIELDS, _normalize_temporal_fields

        row = _normalize_temporal_fields(row, datetime_fields=_DATETIME_FIELDS)
        self.failing("position")
        opened, prices = row["execution_time_open"], ("position_open_price", "position_total_open_price")
        self.note("position", {**row, "execution_time_open": None if opened is None else opened.isoformat(),
                                    **{key: None if row[key] is None else float(row[key]) for key in prices}})
        self.open.append({"position_id": row["position_id"], "action": row["action"]})

    async def update_turbo_position_data(self, position_id, update):
        if "related_order_id" in update:
            self.failing("stop")
            self.note("stop", position_id, update["related_order_id"])
            return
        await super().update_turbo_position_data(position_id, update)

    async def get_today_trade_count(self):
        self.failing("trades")
        return self.play["trades"]

    async def get_today_closed_results(self):
        self.failing("results")
        return [float(one) for one in self.play["results"]]

    async def get_percent_of_the_day(self):
        self.failing("today")
        return float(self.play["today"])

    async def record_loss_timestamp(self, at):
        await super().record_loss_timestamp(at)
        self.risk["last_loss"] = at

    def of_the_risk(name):
        async def get(self):
            self.failing("risk")
            return self.risk[name]
        return get

    get_last_loss_timestamp, get_entries_paused_since = of_the_risk("last_loss"), of_the_risk("paused")
    get_entries_paused_by_guard, get_entries_paused_by_edge_guard = of_the_risk("by_guard"), of_the_risk("by_edge")
    get_entries_resumed_at = of_the_risk("resumed")

    async def pause_entries_by_guard(self, at):
        self.failing("pause")
        self.note("paused", self.moment(at))
        self.risk["paused"] = self.risk["by_guard"] = at

    async def highest_since(self, resumed):
        self.failing("highest")
        highest = self.play["highest"]
        return None if highest is None else float(highest)

    async def record_decision(self, entry):
        from src.database.postgres import _normalize_temporal_fields

        moments = ("signal_timestamp", "received_timestamp", "decided_at", "alert_timestamp")
        row = _normalize_temporal_fields(entry, datetime_fields=frozenset(moments))
        self.failing("journal")
        confidence = row["confidence"]
        self.note("journal", {**row, **{key: self.moment(row[key]) for key in moments}, "confidence": None if confidence is None else float(confidence)})

    # The queue of the position monitor's

    async def publish(self, message, routing_key):
        import aio_pika

        if "monitor" in self.play["fails"]:
            raise aio_pika.exceptions.AMQPConnectionError("no monitor")
        self.note("handed", routing_key, message.body.decode())


class Server:
    """The web server's signals, as SignalPollingClient gives them."""

    def __init__(self, floor: Floor):
        polls = floor.play["polls"]
        self.floor, self.left, self.kept = floor, [list(one) for one in floor.play["signals"]], {}
        self.interval_ms, self.long_poll_wait_ms, self.startup_replay_max_age_seconds = polls["every"], polls["held"], polls["replays"]
        self.down = polls["down"]

    async def until(self, at: int) -> None:
        await asyncio.sleep((at - self.floor.at) / 1000)

    async def reached(self) -> None:
        import httpx

        if any(since <= self.floor.at < until for since, until in self.down):
            await asyncio.sleep(0.004)
            raise httpx.ConnectError("All connection attempts failed")

    async def get_new_signals(self) -> list[dict]:
        end = self.floor.at + self.long_poll_wait_ms
        while True:
            await self.reached()
            fresh = []
            while self.left and self.left[0][0] <= self.floor.at:
                fresh.append(self.left.pop(0)[1])
            if fresh or self.floor.at >= end:
                return fresh
            await self.until(min([end, *(one[0] for one in self.left[:1]), *(since for since, _ in self.down if since > self.floor.at)]))

    async def get_latest_signals(self) -> list[dict]:
        await self.reached()
        while self.left and self.left[0][0] <= self.floor.at:
            signal = self.left.pop(0)[1]
            self.kept[signal.get("indice")] = signal
        found = list(self.kept.values())
        await asyncio.sleep(0.004)
        return found


class Login:
    """Whether Saxo renews WATA's login, by the moment."""

    def __init__(self, floor: Floor):
        self.floor = floor

    def _now(self):
        return [one for one in self.floor.play["login"] if one[0] <= self.floor.at][-1]

    @property
    def last_refresh_error(self):
        return self._now()[1]

    def get_token_status(self):
        self.floor.failing("login")
        lapses = self._now()[2]
        return {"refresh_token_expires_at": None if lapses is None else (self.floor.begun + timedelta(milliseconds=lapses)).isoformat()}


def configured(play: dict, folder: str) -> dict:
    """The tests' configuration with a play's own rules and settings. internal/trader's tests do the same."""
    with open(CONFIG) as file:
        data = json.load(file)
    kept = {one["rule_type"]: one["rule_config"] for one in data["trade"]["rules"]}
    for name, settings in play["rules"].items():
        if name not in kept:
            kept[name] = {}
            data["trade"]["rules"].append({"rule_type": name, "rule_name": name, "rule_config": kept[name]})
        kept[name].update(settings)
    for path, value in play["set"].items():
        *into, last = path.split(".")
        section = data
        for one in into:
            section = section.setdefault(one, {})
        section[last] = value
    data["logging"]["persistant"]["log_path"] = folder
    return data


def played(play: dict) -> dict:
    from src.trade import async_services, order_tracker, ops_queue, rehearsal, rules, signal_journal
    import src.trader as trader

    loop = Hurried()
    begun = datetime.fromisoformat(play["begins"]).replace(tzinfo=timezone.utc)
    floor = Floor(play, loop, begun)

    class Now(datetime):
        @classmethod
        def now(cls, tz=None):
            return floor.now().astimezone(tz)

    class Heard(logging.Handler):
        def emit(self, record):
            name = "__main__" if record.name == "src.trader" else record.name
            if record.levelno >= logging.INFO and name in LOGGERS | {"__main__"} and not record.getMessage().startswith(OF_THE_CLIENT):
                floor.note("log", name, record.levelname, EFFORT.sub("processor ? ms, ? page", record.getMessage()))

    async def inline(call, *arguments):
        return call(*arguments)

    clock = types.SimpleNamespace(
        time=lambda: floor.now().timestamp(), monotonic=lambda: Fraction(floor.at, 1000), perf_counter=lambda: Fraction(floor.at, 1000), process_time=lambda: 0.0)
    trader._processed_signal_uuids.clear()
    trader._processed_daily_stats_uuids.clear()
    handler, watched = Heard(), [logging.getLogger(None if name == "root" else name) for name in (*LOGGERS, "src.trader")]
    before = [(logger, logger.level, logger.disabled) for logger in watched]
    for logger in watched:
        logger.setLevel(logging.INFO)
        logger.disabled = False
    logging.getLogger().addHandler(handler)
    asyncio.set_event_loop(loop)
    disabled, logging.root.manager.disable = logging.root.manager.disable, 0
    try:
        with tempfile.TemporaryDirectory() as folder, mock.patch.object(async_services, "datetime", Now), \
                mock.patch.object(async_services, "time", clock), mock.patch.object(order_tracker, "datetime", Now), \
                mock.patch.object(rules, "datetime", Now), mock.patch.object(signal_journal, "datetime", Now), \
                mock.patch.object(ops_queue, "datetime", Now), mock.patch.object(trader, "datetime", Now), \
                mock.patch.object(rehearsal, "time", clock), mock.patch.object(asyncio, "to_thread", inline), \
                mock.patch.object(trader, "handle_daily_stats", lambda *given, **more: floor.report()):
            results = loop.run_until_complete(at_work(play, floor, clock, folder))
    finally:
        logging.root.manager.disable = disabled
        logging.getLogger().removeHandler(handler)
        for logger, level, was in before:
            logger.setLevel(level)
            logger.disabled = was
        asyncio.set_event_loop(None)
        loop.close()
    return {"results": results, "answers": floor.answers, "events": sorted(floor.events, key=lambda one: (one[0], text(one[1:])))}


async def at_work(play: dict, floor: Floor, clock, folder: str) -> dict:
    """The trader put together as its main() does, from its start to its stop."""
    from src.configuration import ConfigurationManager
    from src.trade import async_services as services
    from src.trade.flat_balance import FlatBalance
    from src.trade.ops_queue import AsyncOpsPublisher
    from src.trade.order_tracker import OrderTracker
    from src.trade.refused_entry import close_on_refused_entry
    from src.trade.rules import TradingRule
    from src.trade.signal_journal import SignalJournal
    from src.trade.trader_watch import TraderWatch
    import src.trader as trader

    path = os.path.join(folder, "config.json")
    with open(path, "w") as file:
        json.dump(configured(play, folder), file)
    config = ConfigurationManager(path)
    os.remove(path)

    client = services.AsyncSaxoApiClient(config, None)
    client.ensure_ready = mock.AsyncMock()
    client._api = floor
    journal = SignalJournal(floor)
    tracker = OrderTracker(floor.recorded("execution"), floor, "trader", floor.recorded("request"))
    rule = TradingRule(config, floor, floor, floor)
    orders = services.AsyncOrderService(client, "KEY-A", "KEY-C", tracker)
    positions = services.AsyncPositionService(client, orders, config, "KEY-A", "KEY-C")
    details = services.AsyncInstrumentService(client, config, "KEY-A").get_instrument_details
    turbos = types.SimpleNamespace(find_turbos=floor.find_turbos, get_instrument_details=details)
    orchestrator = services.AsyncTradingOrchestrator(turbos, orders, positions, config, floor, floor, watchlist_client=floor, order_tracker=tracker)
    monitor = services.AsyncPerformanceMonitor(
        positions, orders, config, floor, rule, floor.say, trigger_daily_stats_fn=floor.report, order_tracker=tracker)
    watch = TraderWatch(
        floor.say, saxo_auth=Login(floor), timezone_name=rule.timezone, in_trading_hours=rule.in_trading_hours, now=clock.time,
        signal_silence_minutes=config.get_config_value("reporting.signal_silence_minutes"),
        full_trading_level=config.get_config_value("trade.config.saxo_session.full_trading_level") is True)
    balance, in_hand = FlatBalance(), trader.SignalInHand()
    publisher = AsyncOpsPublisher(config)
    publisher._channel = types.SimpleNamespace(is_closed=False, default_exchange=floor)
    every = config.get_config_value("trade.config.general.keep_warm_interval_seconds", 30)
    warm = asyncio.create_task(trader.keep_saxo_session_warm(
        orchestrator, every, watch, client, trading_rule=rule, notify=floor.say, flat_balance=balance, db_position_manager=floor,
        rehearsal=lambda power: trader.rehearsal_steps(rule, floor, orchestrator, floor, power), busy=in_hand)) if every > 0 else None

    async def dispatch(signal):
        with in_hand:
            await trader.dispatch_message(
                signal, trading_orchestrator=orchestrator, performance_monitor=monitor, trading_rule=rule, db_position_manager=floor,
                db_perf_manager=floor, trade_turbo_exchange_id=config.get_config_value("trade.config.turbo_preference.exchange_id"),
                telegram=types.SimpleNamespace(send=floor.say), position_service=positions, milestones_eur=[], journal=journal,
                db_balance_manager=floor, hand_over=publisher.hand_over, watch=watch, flat_balance=balance,
                close_on_refused=close_on_refused_entry(config.get_config_value("trade.config.position_management", {})))

    stopping = asyncio.Event()
    asyncio.get_running_loop().call_later(play["lasts"] / 1000, stopping.set)
    await trader.poll_and_dispatch_signals(Server(floor), dispatch, journal=journal, watch=watch, stopping=stopping)
    if warm is not None:
        warm.cancel()
    await monitor.wait_for_background_tasks()
    await journal.wait_for_pending()
    await tracker.wait_for_pending()
    timings = {}
    for name in sorted(os.listdir(folder)):
        with open(os.path.join(folder, name)) as file:
            timings[name] = file.read()
    return {"watch": watch.figures(), "selling": sorted(monitor._closing_position_ids), "timings": timings,
            "open": sorted(str(one["position_id"]) for one in floor.open)}


# What is played

USUAL = ("2026-10-19T08:12:13.456", "2026-10-21T11:40:00.250", "2026-11-12T15:05:41.007", "2026-12-23T09:30:12.900", "2027-03-16T13:45:07.120")
SPECIAL = (
    "2026-10-28T17:35:00.500",  # an hour before the Fed speaks, Europe's clocks changed and America's not yet
    "2026-11-10T13:20:30.250", "2026-10-14T12:10:00.750",  # around a CPI
    "2026-11-26T10:00:00.100", "2026-11-27T17:52:10.300",  # Thanksgiving, and the early close after it
    "2026-10-24T10:00:00.400", "2026-10-19T19:53:30.600", "2026-10-19T05:59:40.200",  # a Saturday, the last minutes, before the opening
    "2026-10-20T13:29:20.700",
)
DAY = {"percent_profit_wanted_per_days": 1.7, "max_day_loss_percent": -25.0, "dont_enter_trade_if_day_profit_is_more_than": 1.25, "close_position_time": "21:55"}


def a_signal(draw, begun: datetime, at: int, number: int, calm: bool) -> dict:
    action = draw.choice(("long",) * 7 + ("short",) * 6 + ("close-position", "close-long", "close-short", "daily_stats", "check_positions_on_saxo_api"))
    received = begun + timedelta(milliseconds=at)
    age = draw.choice((0.4, 1.2, 2.6)) if calm or draw.random() < 0.85 else draw.choice((7.9, 9.0, 40.0, 7200.0))
    raised = received - timedelta(seconds=age)
    signal = {
        "action": action, "indice": draw.choice(("us100", "n/a")) if action.startswith("close") else "us100" if calm else draw.choice(("us100",) * 7 + ("dax", "cac40")),
        "signal_timestamp": f"{raised - timedelta(seconds=draw.choice((0, 10, 60))):%Y-%m-%dT%H:%M:%SZ}", "alert_timestamp": f"{raised:%Y-%m-%dT%H:%M:%SZ}",
        "received_timestamp": f"{received:%Y-%m-%dT%H:%M:%S}.{received.microsecond // 1000:03d}Z", "seq": number,
        "signal_uuid": f"8a7e2c9e-0000-4000-8000-{draw.randrange(1, 4) if draw.random() < 0.1 else 100 + number:012d}",
    }
    if draw.random() < 0.5:
        signal["confidence"] = draw.choice((0.2, 0.5, 0.79, 1, 1.0, 1.9, 0.35))
    if not calm and draw.random() < 0.1:
        if draw.random() < 0.5:
            del signal[draw.choice(("indice", "alert_timestamp", "signal_uuid"))]
        else:
            signal["action"] = draw.choice(("buy", None))
    return signal


def at_saxo(position_id: str, uic: int, draw) -> dict:
    price = draw.choice((5.0, 6.13, 4.02))
    base = {"Amount": draw.choice((3, 20)), "AssetType": "WarrantKnockOut", "CanBeClosed": draw.random() < 0.9, "OpenPrice": price,
            "SourceOrderId": "700", "Status": "Open", "Uic": uic, "ExecutionTimeOpen": "2026-10-19T07:12:13.456789Z"}
    return {"PositionId": position_id, "PositionBase": base, "PositionView": {"Bid": draw.choice((round(price * 1.04, 2), round(price * 0.9, 2))), "Ask": 6.1},
            "DisplayAndFormat": {"Description": "US Tech 100 Long 24100", "Symbol": "T1:xmil", "Currency": "EUR"}}


def a_play(draw, number: int) -> dict:
    """What happens, and the settings it happens under. A calm day lets a signal through to its order, most of the time."""
    calm = draw.random() < 0.55
    begins = draw.choice(USUAL if calm or draw.random() < 0.5 else SPECIAL)
    begun = datetime.fromisoformat(begins).replace(tzinfo=timezone.utc)

    def rarely(usual, *odd):
        return usual if calm or draw.random() < 0.5 else draw.choice(odd)

    signals, at = [], 0
    for n in range(draw.choice((1, 1, 2, 2, 3))):
        at += (draw.choice((317, 1203, 2911, 6007, 9013, 31003)) + draw.randrange(90)) // EACH * EACH + 1
        signals.append([at, a_signal(draw, begun, at, n + 1, calm)])
    rules = {
        "allowed_indices": {"indice_ids": draw.choice(({"us100": "1909050"}, {"us100": "1909050", "dax": 4910}))}, "day_trading": dict(DAY),
        "signal_validation": {"max_signal_age_seconds": rarely(8, 8, 60, 3600)},
        "market_hours": draw.choice((
            {"trading_start_hour": 8, "trading_end_hour": 22, "risky_trading_start_hour": 21, "risky_trading_start_minute": 54},
            {"trading_start_hour": 8, "trading_end_hour": 22, "risky_trading_start_hour": 21, "risky_trading_start_minute": 54},
            {"trading_start_hour": 3, "trading_end_hour": 16, "risky_trading_start_hour": 15, "risky_trading_start_minute": 54, "timezone": "America/New_York"})),
    }
    if draw.random() < 0.5:
        rules["risk_management"] = rarely(
            {"cooldown_after_loss_minutes": 10, "max_trades_per_day": 8, "max_consecutive_losses": 4, "pause_below_balance_eur": 5},
            {"cooldown_after_loss_minutes": 2.5, "max_consecutive_losses": 2}, {"pause_below_balance_eur": 900, "pause_after_drawdown_percent": 20},
            {"pause_after_drawdown_percent": 5, "max_drawdown_from_day_best_percent": 3}, {"max_trades_per_day": 3, "max_consecutive_losses": 3})
    if draw.random() < 0.35:
        rules["macro_news"] = draw.choice((
            {"minutes_before": 30, "minutes_after": 15, "minutes_after_fomc": 60}, {"minutes_before": 5, "minutes_after": 5, "events": ["CPI"]},
            {"minutes_before": 60, "minutes_after": 30, "flatten_minutes_before": 10}))
    if not calm and draw.random() < 0.1:
        rules["market_closed_dates"] = {"market_closed_dates": [f"{begun:%d/%m/%Y}"]}
    margins = {"bid_calculation": 1}
    settings = {
        "trade.config.buying_power": draw.choice((
            {"max_account_funds_to_use_percentage": 100, "safety_margins": margins},
            {"max_account_funds_to_use_percentage": 100, "safety_margins": margins, "balance_cache_max_age_seconds": 40},
            {"max_account_funds_to_use_percentage": 95, "safety_margins": margins, "reserve_cash_percent": 10,
             "balance_cache_max_age_seconds": draw.choice((0, 40))},
            {"max_account_funds_to_use_percentage": 50.5, "safety_margins": {"bid_calculation": 0, "funds_retry_percent": 0}},
            {"max_account_funds_to_use_percentage": 100, "safety_margins": {"bid_calculation": 0.5, "funds_retry_percent": 2.5, "funds_retries": 1},
             "reserve_cash_percent": 60})),
        "trade.config.general.keep_warm_interval_seconds": draw.choice((30, 30, 30, 3, 7.5, 0)),
        "trade.config.general.retry_config": draw.choice(({"max_retries": 3, "retry_sleep_seconds": 1}, {"max_retries": 10, "retry_sleep_seconds": 1})),
    }
    if draw.random() < 0.4:
        settings["trade.config.position_sizing"] = {
            "time_of_day_scaling": {"enabled": True, "periods": [
                {"start_hour": 8, "start_minute": 0, "end_hour": 14, "end_minute": 30, "scale_percent": 100, "label": "a"},
                {"start_hour": 14, "start_minute": 30, "end_hour": 16, "end_minute": 0, "scale_percent": 50, "label": "b"}]},
            "confidence_scaling": {"enabled": True, "default_confidence": 1.0, "min_confidence_threshold": rarely(0.1, 0.3, 0.6), "scaling_rules": [
                {"min_confidence": 0.0, "max_confidence": 0.5, "scale_percent": 50, "label": "a"},
                {"min_confidence": 0.5, "max_confidence": 0.8, "scale_percent": 75, "label": "b"}]}}
    if draw.random() < 0.4:
        settings["trade.config.position_management.protective_stop"] = {"enabled": True, "percent": draw.choice((-30, -50, -35.5)), "order_type": "StopIfTraded"}
    if draw.random() < 0.3:
        settings["trade.config.position_management.close_on_refused_entry"] = draw.choice((False, True))
    if draw.random() < 0.3:
        settings["reporting"] = {"signal_silence_minutes": draw.choice((0.2, 1, 45))}
    if draw.random() < 0.3:
        settings["trade.config.saxo_session"] = {"full_trading_level": True}
    held = [[str(5001 + n), draw.choice(("long", "short")), 41511 + n] for n in range(draw.choice((0, 0, 0, 1, 1, 2)))]
    down = [[at + 3000, at + 3000 + draw.choice((900, 64000, 130000))]] if draw.random() < 0.12 else []
    risk = dict.fromkeys(("last_loss", "paused", "by_guard", "by_edge", "resumed"))
    if not calm:
        if draw.random() < 0.3:
            risk["last_loss"] = -draw.choice((60000, 149000, 601000))
        if draw.random() < 0.15:
            risk["paused"] = -draw.choice((60000, 90000000))
            if draw.random() < 0.5:
                risk[draw.choice(("by_guard", "by_edge"))] = risk["paused"]
    if draw.random() < 0.3:
        risk["resumed"] = -draw.choice((60000, 90000000))
    refused = "invalid_grant é"
    fails = draw.sample(("rows", "closure", "best", "loss", "queue", "report", "order", "position", "stop", "journal", "monitor", "risk", "today",
                         "trades", "results", "highest", "pause", "login"), draw.choice((0,) * 6 + (1, 1, 1, 2)))
    if "queue" in fails:  # a sale that failed and cannot be said is not handed over by Python, and is by Go: on purpose
        held = []
    return {
        "seed": number, "begins": begins, "rules": rules, "set": settings, "signals": signals,
        "polls": {"held": draw.choice((1000, 1000, 1000, 0)), "every": 8996 if down else draw.choice((496, 1696)), "replays": 10, "down": down},
        "lasts": (at + draw.choice((1511, 5209, 9043, 31017)) + sum(until - since for since, until in down)) // EACH * EACH + 9,
        "managed": [{"position_id": one, "action": direction} for one, direction, _ in held],
        "at_saxo": [at_saxo(one, uic, draw) for one, _, uic in held if draw.random() < 0.9],
        "cash": rarely(1003.27, 812.5, 100, 21.82, 6), "dearer": draw.choice((1, 1, 1.004, 1.03, 1.07, 1.12)),
        "prices": rarely((5.07, 7, 4.01), (5.07, 12.5), (14.99, 5), (5.02,), (0, 5.07), (None, 4.4)),
        "watched": draw.choice((1, 1, 0.6, 0)), "none": rarely(0, 0, 0.5), "lost": draw.choice((0, 0, 0, 0.5)),
        "wrong": 0 if "queue" in fails else rarely(0, 0, 0.03, 0.12), "risk": risk, "highest": rarely(None, 1100, 1500.5, 700), "today": rarely(0.0, -3.2, 1.3, -26.0),
        "trades": rarely(1, 0, 2, 3, 8), "results": rarely([5.5, -1, -2.5], [], [1.2, -3.1], [-2.0, -4.4]),
        "levels": draw.choice(([[0, "FullTradingAndChat"]], [[0, "OrdersOnly"]], [[0, "FullTradingAndChat"], [20000, "OrdersOnly"]], [[0, None]])),
        "login": rarely([[0, None, 2400000]], [[0, None, None]], [[0, None, 2400000], [4000, refused, 1100000], [40000, None, 9000000]],
                        [[0, refused, 3000000]], [[0, refused, None]]),
        "best": draw.choice((0.0, 12.34)), "cooldown": 0, "fails": fails,
    }


def misread(events: list, answers: list) -> bool:
    """
    Whether Saxo gave no answer to the cancellation of an order that an error had left alone. Python then writes that error
    down in the cancellation's row, as Saxo's answer to it: it finds it in the exception's context. Go writes that no answer
    came.
    """
    return any(event[1:3] == ["asked", "cancel"] and "silent" in answers[event[4]] for event in events) and any(
        event[1] == "log" and event[4].startswith("Cancelling orphan order") for event in events)


# The plays kept, by the seed of their draw: chosen, few, to go nearly every way that fifteen hundred of them went. The others
# need those drawn (--scale 50).
CHOSEN = (
    808, 1228, 413, 1358, 231, 187, 684, 110, 426, 138, 606, 973, 284, 1018, 558, 517, 178, 1178, 1488, 1428, 495, 56, 1213, 248, 917, 1469,
    490, 1139, 633, 1002,
)


@answers(TRADER, "plays", count=len(CHOSEN))
def plays(draw, count):
    made, chosen = 0, [random.Random(seed) for seed in CHOSEN]
    while made < count:
        one = chosen.pop(0) if chosen else draw
        play = a_play(one, one.randrange(10**9))
        done = played(play)
        if not misread(done["events"], done["answers"]) and UNREAD not in text(done) and not after_its_end(done["events"]):
            yield {"in": text(play), "want": text(done)}
            made += 1


# How it asks WATA's own servers


class Scripted:
    """WATA's web server or its watchlist manager: it answers what is written for it, once it took its time."""

    def __init__(self, loop, script: list[dict]):
        self.loop, self.left, self.heard, self.lines = loop, list(script), [], []

    @property
    def at(self) -> int:
        return round((self.loop.time() - Hurried.BEGUN) * 1000)

    async def answer(self, request):
        import httpx

        self.heard.append([self.at, request.method, str(request.url), request.headers.get("authorization")])
        one = self.left.pop(0)
        await asyncio.sleep(one.get("after", 0) / 1000)
        if "body" in one:
            return httpx.Response(one["status"], content=one["body"].encode(), request=request)
        if one["fault"] == "refused":
            raise httpx.ConnectError("All connection attempts failed", request=request)
        await asyncio.sleep(request.extensions["timeout"]["read"])
        raise httpx.ReadTimeout("", request=request)

    def beside(self, module):
        """What a client of this module's needs to ask here instead of over the network, its lines kept."""
        import httpx

        client = lambda **options: httpx.AsyncClient(transport=httpx.MockTransport(self.answer), **options)
        logger = types.SimpleNamespace(**{
            level: lambda words, *of, _as=name: self.lines.append([self.at, _as, words % of]) for level, name in
            (("info", "INFO"), ("warning", "WARNING"), ("error", "ERROR"))})
        return mock.patch.multiple(module, logger=logger, httpx=types.SimpleNamespace(
            AsyncClient=client, Limits=httpx.Limits, HTTPError=httpx.HTTPError))


def on_a_clock(work):
    """What a coroutine gives on a clock that goes straight to the next thing to do."""
    loop = Hurried()
    try:
        return loop.run_until_complete(work(loop))
    finally:
        loop.close()


def laid(settings: dict):
    """The tests' configuration, with settings of a section of trade.config."""
    from src.configuration import ConfigurationManager

    config = ConfigurationManager(CONFIG)
    for section, values in settings.items():
        config.config_data["trade"]["config"][section] = values
    return config


def some_of(draw, chances: dict) -> dict:
    """A section of the configuration, whose keys are not all there."""
    return {key: draw.choice(values) for key, values in chances.items() if draw.random() < 0.6}


def a_fault(draw) -> dict:
    return draw.choice((
        {"fault": "refused", "after": draw.randrange(30)}, {"fault": "silent"}, {"status": 401, "body": '{"detail": "Invalid token"}'},
        {"status": 500, "after": draw.randrange(90), "body": "Internal Server Error"}, {"status": 200, "body": "<html>"}, {"status": 200, "body": '[{"a": 1'},
        {"status": 502, "body": ""}, {"status": 307, "body": ""}))


@answers(TRADER, "polls", count=50)
def polls(draw, count):
    """The web server asked for its signals: what is sent, when, what is made of each answer, and when it is found to hold no poll."""
    from src.trade import signal_polling_client
    from src.web_server_token import NoWebServerToken

    def served(number: int, numbered: bool) -> dict:
        signal = {"action": "long", "indice": draw.choice(("us100", "de40", "n/a")), "signal_uuid": f"8a7e2c9e-{number}", "confidence": draw.choice((1, 0.5, None))}
        return {**signal, "seq": number} if numbered else signal

    async def at_work(loop, given: dict) -> dict:
        server = Scripted(loop, given["answers"])
        token = mock.Mock(return_value=given["token"]) if given["token"] else mock.Mock(side_effect=NoWebServerToken("No web server token é"))
        with server.beside(signal_polling_client), mock.patch.object(
                signal_polling_client, "WebServerToken", lambda config: types.SimpleNamespace(get_token=token)), mock.patch.object(
                signal_polling_client, "time", types.SimpleNamespace(monotonic=loop.time)):
            client, found = signal_polling_client.SignalPollingClient(laid({"signal_polling": json.loads(given["settings"])})), []
            for _ in given["answers"]:
                held = client.long_poll_wait_ms > 0
                try:
                    signals = await (client.get_new_signals() if held else client.get_latest_signals())
                except Exception as e:
                    signals = [type(e).__name__, str(e)]
                found.append([server.at, held, signals, client._cursor])
        return {"heard": server.heard, "lines": server.lines, "found": found}

    for _ in range(count):
        settings = some_of(draw, {
            "service_url": ("http://web_server1:80", "http://web_server1:80/", "http://127.0.0.1:8000//"), "interval_ms": (500, 250, 1700.0),
            "long_poll_wait_ms": (1000, 400, 2500.0, 0), "request_timeout_seconds": (2, 0.5)})
        holds, script, number, numbered = settings.get("long_poll_wait_ms", 1000), [], draw.randrange(4), draw.random() < 0.8
        for _ in range(draw.randint(2, 6)):
            if draw.random() < 0.3:
                script.append(a_fault(draw))
                continue
            signals = [served(number := draw.choice((number + 1, number + 1, number + 2, 1)), numbered) for _ in range(draw.choice((0, 1, 1, 2)))]
            draw.shuffle(signals)
            wait = draw.choice((3, holds * 0.45, holds * 0.55, holds)) if not signals else draw.randrange(1, 300)
            script.append({"status": 200, "after": round(wait), "body": json.dumps(signals)})
        given = {"settings": json.dumps(settings), "token": draw.choice(("a-token", "a-token", "a-token", None)), "answers": script}
        yield {**given, "answers": text(script), "want": text(on_a_clock(lambda loop: at_work(loop, given)))}


@answers(TRADER, "lookups", count=50)
def lookups(draw, count):
    """The watchlist manager asked for the best turbo: what is sent, and what is made of its answer."""
    from src.trade import watchlist_client

    async def at_work(loop, given: dict) -> dict:
        server = Scripted(loop, given["answers"])
        with server.beside(watchlist_client):
            client, found = watchlist_client.AsyncWatchlistClient(laid({"watchlist_manager": json.loads(given["settings"])})), []
            for underlying, direction in given["asked"]:
                try:
                    best = await client.get_best_turbo(direction=direction, underlying_uic=underlying)
                except Exception as e:
                    best = [type(e).__name__, str(e)]
                found.append([server.at, best])
        return {"heard": server.heard, "lines": server.lines, "found": found}

    for _ in range(count):
        settings = some_of(draw, {
            "enabled": (True, True, True, False, 0), "service_url": ("http://watchlist_manager1:8081", "http://watchlist_manager1:8081/", "http://127.0.0.1:80"),
            "request_timeout_seconds": (1, 0.25, 3), "accept_stale": (True, False, 1)})
        asked = [[draw.choice(("1909050", "1909050", 1909050, "19 é+/&", None, "")), draw.choice(("long", "short"))] for _ in range(draw.randint(1, 4))]
        script = [draw.choice((
            lambda: {"status": 404, "after": 7, "body": '{"detail": "No turbo é"}'}, lambda: a_fault(draw), lambda: {"status": 200, "body": '{"selected_instrument": {}}'},
            lambda: {"status": 200, "after": draw.randrange(200), "body": json.dumps({
                "selected_instrument": {"uic": 52001, "price": 5.0}, "watchlist": {"stale": draw.choice((True, False, None)), "age_seconds": 3}})}))() for _ in asked]
        given = {"settings": json.dumps(settings), "asked": asked, "answers": script}
        yield {"settings": given["settings"], "asked": text(asked), "answers": text(script), "want": text(on_a_clock(lambda loop: at_work(loop, given)))}


@answers(TRADER, "stops", count=200)
def stops(draw, count):
    """The price of a stop under a position: so far from what was paid, on a step that Saxo takes, or why there is none."""
    from src.trade.async_services import round_down_to_tick, stop_order_tick_size

    step = lambda: draw.choice((0.01, 0.001, 0.005, 0.05, 0.1, 0.0001, 0.25, 0.003, 1, 0, None))
    for _ in range(count):
        details = {key: value for key, value in (("TickSizeStopOrder", step()), ("TickSize", step())) if draw.random() < 0.5}
        if draw.random() < 0.7:
            details["TickSizeScheme"] = scheme = {}
            if draw.random() < 0.6:
                scheme["DefaultTickSize"] = step()
            if draw.random() < 0.7:
                scheme["Elements"] = [{"HighPrice": draw.choice((1, 2, 5, 5.0, 10, 0.5, 7.07)), "TickSize": step() or 0.02} for _ in range(draw.randint(0, 4))]
        price, decimals = draw.choice((round(draw.uniform(0.05, 25), draw.randint(1, 6)), draw.uniform(0, 12), 10.1 * 0.7, 5.0)), draw.choice((2, 2, 3, 0, 5))
        try:
            tick = stop_order_tick_size(details, price) or 10 ** -decimals
            want, why = round_down_to_tick(price, tick), ""
        except Exception as e:
            want, why = None, f"{type(e).__name__}: {e}"
        yield {"details": json.dumps(details), "price": float(price), "decimals": decimals, "want": want, "why": why}
