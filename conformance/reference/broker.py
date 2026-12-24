"""
The orders and the sales of the trader and of the position monitor (src/trade/async_services.py), asked of a Saxo that
answers what is written for it, on a clock that goes straight to the next thing to do: what is asked, written down, said
and logged, each at its moment.
"""

import asyncio
import contextlib
import json
import logging
import types
from datetime import datetime, timedelta, timezone
from unittest import mock

from conformance.reference import answers
from conformance.reference.saxo import Hurried

BROKER = "internal/broker"
BEGUN = datetime(2000, 1, 1, tzinfo=timezone.utc)  # as testing/synctest does
KINDS = {"Order": "place", "CancelOrders": "cancel", "PositionsMe": "positions", "ClosedPositionsMe": "closed",
         "GetOpenOrdersMe": "orders", "AccountBalances": "balance"}
LOGGERS = ("src.trade.async_services", "src.trade.order_tracker", "root")
OF_THE_CLIENT = ("Saxo API Error (async): ", "Unexpected error in async Saxo request: ")  # which its own questions hold


EACH_LASTS = 700  # milliseconds, of what Saxo shows


def text(value) -> str:
    return json.dumps(value, ensure_ascii=False)


class Stage:
    """The services on a made-up Saxo and made-up tables, and all that they did."""

    def __init__(self, play: dict, loop):
        self.play, self.loop, self.events = play, loop, []
        self.answers = {kind: list(some) for kind, some in play["saxo"].items()}
        self.open = [dict(one) for one in play["managed"]]

    def note(self, *what) -> None:
        self.events.append([round((self.loop.time() - Hurried.BEGUN) * 1000), *what])

    def moment(self, at) -> int | None:
        return None if at is None else round((at - BEGUN).total_seconds() * 1000)

    # Saxo
    async def request(self, endpoint):
        import httpx

        from src.saxo_openapi.exceptions import OpenAPIError

        kind = KINDS[type(endpoint).__name__]
        if kind == "place":
            self.note("asked", kind, json.loads(text(endpoint.data)))
        elif kind == "cancel":
            self.note("asked", kind, str(endpoint).rsplit("/", 1)[1])
        else:
            self.note("asked", kind, endpoint.params.get("$top"))
        some = self.answers[kind]
        if kind in ("place", "cancel"):  # one after the other
            answer = some.pop(0) if len(some) > 1 else some[0]
        else:  # what Saxo shows at that moment, however many ask
            answer = some[min(len(some) - 1, round((self.loop.time() - Hurried.BEGUN) * 1000) // EACH_LASTS)]
        await asyncio.sleep(answer["after"])
        if answer.get("silent"):
            raise getattr(httpx, answer["silent"])(answer["words"])
        if answer["status"] >= 400:
            raise OpenAPIError(answer["status"], answer["reason"], answer["body"])
        return json.loads(answer["body"]) if answer["body"] else None

    # The tables
    def failing(self, name: str) -> None:
        if name in self.play["fails"]:
            raise Exception(f"no {name}")

    async def get_open_positions_ids_actions(self):
        self.failing("rows")
        return [dict(one) for one in self.open]

    async def update_turbo_position_data(self, position_id, update):
        from src.database.postgres import _DATETIME_FIELDS, _normalize_temporal_fields

        update = _normalize_temporal_fields(update, datetime_fields=_DATETIME_FIELDS)
        self.failing("closure")
        at = update["execution_time_close"]
        figures = [update[f"position_{name}"] for name in ("close_price", "total_close_price", "profit_loss", "total_performance_percent")]
        self.note("closure", str(position_id), [None if one is None else float(one) for one in figures],
                  update["position_close_reason"], None if at is None else at.isoformat())
        self.open = [one for one in self.open if one["position_id"] != position_id]

    async def get_max_position_percent(self, position_id):
        self.failing("best")
        return float(self.play["best"])

    async def get_percent_of_the_day(self):
        return float(self.play["today"])

    async def record_loss_timestamp(self, at):
        self.failing("loss")
        self.note("loss", self.moment(at))

    # The records
    async def insert_turbo_order_data(self, row):
        price = row["instrument_price"]
        row = {**row, "order_submit_time": self.moment(row["order_submit_time"]), "instrument_price": None if price is None else float(price)}
        self.note("order", row)

    def recorded(self, what: str):
        async def record(entry):
            row = {key: self.moment(value) if key.endswith("_at") else float(value) if key in ("amount", "price_seen") and value is not None else value
                   for key, value in entry.items() if key != "request_id"}
            self.note(what, row)

        return types.SimpleNamespace(record=record)

    # What is said
    async def say(self, message: str):
        self.failing("queue")
        self.note("said", message)

    async def report(self):
        self.note("report")
        self.failing("report")


def played(play: dict) -> dict:
    from src.trade import async_services, order_tracker, rules

    loop = Hurried()
    stage = Stage(play, loop)

    class Now(datetime):
        @classmethod
        def now(cls, tz=None):
            return (BEGUN + timedelta(seconds=round(loop.time() - Hurried.BEGUN, 6))).astimezone(tz)

    class Heard(logging.Handler):
        def emit(self, record):
            if record.levelno >= logging.INFO and record.name in LOGGERS and not record.getMessage().startswith(OF_THE_CLIENT):
                stage.note("log", record.name, record.levelname, record.getMessage())

    config = types.SimpleNamespace(
        get_config_value=lambda path, default=None: play["config"].get(path, default), get_logging_config=lambda: {})
    client = async_services.AsyncSaxoApiClient(config, None)
    client.ensure_ready = mock.AsyncMock()
    client._api = stage
    tracker = order_tracker.OrderTracker(stage.recorded("execution"), stage, "trader", stage.recorded("request"))
    orders = async_services.AsyncOrderService(client, "KEY-A", "KEY-C", tracker)
    rule = types.SimpleNamespace(
        db_risk_state_manager=stage, cooldown_after_loss_minutes=play["cooldown"], get_rule_config=lambda name: {},
        dont_enter_trade_if_day_profit_is_more_than=play["enough"])
    rule.record_loss = lambda: rules.TradingRule.record_loss(rule)

    async def all_of_it():
        positions = async_services.AsyncPositionService(client, orders, config, "KEY-A", "KEY-C")
        monitor = async_services.AsyncPerformanceMonitor(
            positions, orders, config, stage, rule, stage.say, stage.report if play["reports"] else None, tracker)
        results = []
        for step in play["steps"]:
            results.append(await one_step(step, orders, positions, monitor, tracker))
            await asyncio.sleep(step["then"])
        await monitor.wait_for_background_tasks(60)
        await tracker.wait_for_pending()
        results.append(sorted(monitor._closing_position_ids))
        worth = positions.last_total_value
        results.append(None if worth is None else float(worth[0]))
        return results

    handler, watched = Heard(), [logging.getLogger(None if name == "root" else name) for name in LOGGERS]
    before = [(logger, logger.level, logger.disabled) for logger in watched]
    for logger in watched:
        logger.setLevel(logging.INFO)
        logger.disabled = False
    logging.getLogger().addHandler(handler)
    asyncio.set_event_loop(loop)
    disabled, logging.root.manager.disable = logging.root.manager.disable, 0
    try:
        with mock.patch.object(async_services, "datetime", Now), mock.patch.object(order_tracker, "datetime", Now), \
                mock.patch.object(rules, "datetime", Now), mock.patch.object(async_services.time, "monotonic", loop.time):
            try:
                results = loop.run_until_complete(all_of_it())
            except Exception as error:  # what the services do not start on
                results = f"{error}"
    finally:
        logging.root.manager.disable = disabled
        logging.getLogger().removeHandler(handler)
        for logger, level, was in before:
            logger.setLevel(level)
            logger.disabled = was
        asyncio.set_event_loop(None)
        loop.close()
    return {"results": results, "events": sorted(stage.events, key=lambda one: (one[0], text(one[1:])))}


async def one_step(step: dict, orders, positions, monitor, tracker):
    from src.trade.exceptions import refused_for_funds
    from src.trade.order_tracker import OrderContext, OrderTrace

    kind = step["do"]
    try:
        if kind == "order":
            context = OrderContext(**step["why"])
            return (await orders.place_market_order(step["uic"], step["type"], step["amount"], step["side"], context))["OrderId"]
        if kind == "protect":
            context = OrderContext(**step["why"])
            return await orders.place_related_stop_order(
                step["position"], step["uic"], step["type"], step["amount"], step["price"], step["order_type"], context)
        if kind == "cancel":
            cancelled, why = await orders.cancel_order_with_reason(step["ids"], OrderContext(**step["why"]))
            return cancelled or why
        if kind == "find":
            trace = OrderTrace("open")
            trace.sent()
            trace.accepted(step["id"])
            try:
                return (await positions.find_position_by_order_id_with_retry(step["id"], trace))["PositionId"]
            finally:
                tracker.record(trace)
        if kind == "close":
            closed = await monitor.close_managed_positions_by_criteria(step["direction"], step["but"], step["later"])
            return [closed["closed_position_ids"], closed["errors_count"],
                    sorted([one["position_id"], one["action"], one["reason"], one["why"]] for one in closed["not_closed"]), closed["not_listed"]]
        if kind == "wait":
            return await monitor.wait_for_positions_closed(step["ids"])
        if kind == "power":
            return float(await positions.get_spending_power())
        return float(await positions.get_current_account_balance())
    except Exception as error:
        return {"error": f"{type(error).__name__}: {error}", "funds": refused_for_funds(error)}


# What Saxo answers.

REFUSALS = (
    (400, "Bad Request", {"ErrorInfo": {"ErrorCode": "InsufficientFunds", "Message": "The account does not have sufficient funds."}}),
    (400, "Bad Request", {"ErrorCode": "InsufficientFunds", "Message": "Not enough"}),
    (400, "Bad Request", {"ErrorInfo": {"ErrorCode": "NotOwned", "Message": "Instrument is not owned."}}),
    (400, "Bad Request", {"Message": "The request is invalid.", "ModelState": {"$.Amount": ["Must be over 0", ""], "Uic": "Required"}}),
    (409, "Conflict", {"ErrorCode": "RepeatTradeOnAutoQuote"}),
    (401, "Unauthorized", ""),
    (403, "Forbidden", "no é"),
    (500, "Internal Server Error", ["a"]),
    (503, "Service Unavailable", {}),
    (502, "", ""),
    (429, "Too Many Requests", {"ErrorInfo": {}}),
    (400, "Bad Request", "\"quoted\""),
)
SILENCES = (("ReadTimeout", ""), ("ConnectError", "All connection attempts failed"), ("RemoteProtocolError", "Server disconnected without sending a response."))


def answer(draw, body, wrong: float = 0.12) -> dict:
    after = draw.randrange(1, 900) / 1000
    if draw.random() < wrong:
        if draw.random() < 0.3:
            silent, words = draw.choice(SILENCES)
            return {"after": after, "silent": silent, "words": words}
        status, reason, said = draw.choice(REFUSALS)
        return {"after": after, "status": status, "reason": reason, "body": said if isinstance(said, str) else json.dumps(said)}
    return {"after": after, "status": 200, "reason": "OK", "body": "" if body is None else json.dumps(body)}


def a_position(draw, position_id: str, order_id: str) -> dict:
    base = {"Amount": draw.choice((3, 20, 1, 250, 12.0, 2.5, -4)), "AssetType": "WarrantKnockOut", "CanBeClosed": draw.random() < 0.85,
            "OpenPrice": round(draw.uniform(3, 12), 2), "SourceOrderId": order_id, "Status": draw.choice(("Open",) * 8 + ("Closed", "Closing")),
            "Uic": draw.choice((41511, 52001, 90)), "ExecutionTimeOpen": "2026-10-19T08:12:13.456789Z"}
    if draw.random() < 0.3:
        base["RelatedOpenOrders"] = draw.choice(([], [{"OrderId": "801"}], [{"OrderId": "801"}, {"OrderId": "802"}, {"OpenOrderType": "x"}], None))
    if draw.random() < 0.04:
        del base[draw.choice(("Amount", "Uic", "AssetType"))]
    one = {"PositionId": position_id, "PositionBase": base}
    if draw.random() < 0.95:
        one["PositionView"] = {"Bid": draw.choice((round(draw.uniform(3, 12), 2), 5, None)), "Ask": 6.1}
    if draw.random() < 0.95:
        one["DisplayAndFormat"] = {"Description": "US Tech 100 Long 24100 é", "Symbol": "T1:xmil", "Currency": "EUR"}
    return one


def a_closed_one(draw, position_id: str) -> dict:
    opened = round(draw.uniform(3, 12), 2)
    closed = {"OpeningPositionId": position_id, "Amount": draw.choice((3, 20, 12.0)), "OpenPrice": draw.choice((opened, opened, 5, None, 0)),
              "ClosingPrice": draw.choice((round(opened * draw.uniform(0.8, 1.3), 2), opened, 6, None)),
              "ProfitLossOnTrade": draw.choice((round(draw.uniform(-40, 40), 2), 3, None)),
              "ExecutionTimeClose": draw.choice(("2026-10-19T09:00:01.250000Z",) * 6 + ("2026-10-19T09:00:01+02:00", None, "", "soon"))}
    one = {"ClosedPosition": closed}
    if draw.random() < 0.9:
        one["DisplayAndFormat"] = draw.choice(({"Description": "US Tech 100 Short 25900"}, {"Description": "US Tech 100 Short 25900"}, {}, {"Description": None}))
    return one


def why(draw, purpose: str) -> dict:
    given = {"purpose": purpose, "position_id": draw.choice((None, "5001")), "signal_uuid": draw.choice((None, "8a7e2c9e-0000-4000-8000-000000000001")),
             "action": draw.choice((None, "long", "short")), "reason": "x" * 2100 if draw.random() < 0.04 else draw.choice((None, "Stoploss (-7%) hit at -7.4%", "é, à")),
             "instrument_name": draw.choice((None, "US Tech 100")), "instrument_symbol": draw.choice((None, "T1")),
             "instrument_currency": draw.choice((None, "EUR")), "price_seen": draw.choice((None, 5.25, 7.0))}
    return {key: value for key, value in given.items() if value is not None}


def a_step(draw, held: list[str], order_ids: list[str]) -> dict:
    kind = draw.choice(("order", "protect", "cancel", "find", "find", "close", "close", "close", "close", "wait", "power", "worth"))
    step = {"do": kind, "then": draw.choice((0.0, 0.05, 1.0, 9.0))}
    if kind in ("order", "protect"):
        step |= {"uic": draw.choice((41511, 90)), "type": "WarrantKnockOut", "amount": draw.choice((3, 21, 1, 4.0, 2.5, -7)),
                 "why": why(draw, "open" if kind == "order" else "stop")}
        step |= {"side": draw.choice(("Buy", "Sell"))} if kind == "order" else {
            "position": "5001", "price": draw.choice((3.21, 4.0, 0.05)), "order_type": draw.choice(("StopIfTraded", "Stop"))}
    elif kind == "cancel":
        step |= {"ids": draw.choice(("801", "801,802")), "why": why(draw, "stop")}
    elif kind == "find":
        step |= {"id": draw.choice(order_ids + ["999"])}
    elif kind == "close":
        step |= {"direction": draw.choice((None, None, "long", "short")), "but": draw.choice((None, None, *held)), "later": draw.random() < 0.6}
    elif kind == "wait":
        step |= {"ids": draw.sample(held, draw.randrange(len(held) + 1))}
    return step


# A close that cannot see what Saxo holds is lost in Python, and handed over in Go: its own test holds that.
UNREAD = "Failed to get API positions for closure"


def after_its_end(events: list) -> bool:
    """Whether a position is still one to look at or to sell, once Saxo was seen to list it among the closed ones: Go does not (its own tests)."""
    ended = {}
    for at, kind, *what in events:
        if kind == "execution" and what[0]["purpose"] == "close" and what[0]["confirmed_at"] is not None:
            ended.setdefault(str(what[0]["position_id"]), at)

    def of(one: str, since: int, kind: str, what: list) -> bool:
        return (kind == "figures" and any(intent["position_id"] == one for intent in what[0]["close_intents"])
                or kind == "log" and what[2].startswith(f"Pos {one}:") or kind == "said" and what[0].startswith(f"Position {one} is no longer open")
                or kind == "request" and what[0]["purpose"] == "close" and str(what[0]["position_id"]) == one and what[0]["requested_at"] > since)

    return any(at > since and of(one, since, kind, what) for at, kind, *what in events for one, since in ended.items())


@answers(BROKER, "plays", count=34)
def plays(draw, count):
    for number in range(count):
        ids = [str(5000 + n) for n in range(1, draw.choice((2, 3, 3, 4, 4, 6)))]
        order_ids = [str(700 + n) for n in range(1, len(ids) + 1)]
        directions = {one: draw.choice(("long", "short", "long", None)) for one in ids}
        wrong = draw.choice((0.0, 0.0, 0.12, 0.3))
        steps = [a_step(draw, ids, order_ids) for _ in range(draw.choice((1, 1, 2, 2, 3, 4)))]
        lists = []
        left = list(zip(ids, order_ids, strict=True))
        for _ in range(draw.randint(1, 4)):
            body = {"Data": [a_position(draw, *one) for one in left]}
            if draw.random() < 0.5:
                body = {"__count": len(left), **body}
            lists.append(answer(draw, draw.choice((body, body, body, body, body, None)) if draw.random() < 0.2 else body, wrong))
            if draw.random() < 0.5 and left:
                left.pop(draw.randrange(len(left)))
        closed = []
        done: list[str] = []
        for _ in range(draw.randint(1, 3)):
            done += draw.sample(ids, draw.randrange(len(ids)))
            closed.append(answer(draw, {"Data": [a_closed_one(draw, one) for one in dict.fromkeys(done)]}, wrong))
        placed = [answer(draw, draw.choice((
            {"OrderId": str(7100 + n)}, {"OrderId": str(7100 + n)}, {"OrderId": str(7100 + n), "Orders": []}, {"Orders": [{}, {"OrderId": "66"}]}, {}, None,
        )) if draw.random() < 0.3 else {"OrderId": str(7100 + n)}, wrong) for n in range(sum(min(len(ids), 4) if step["do"] == "close" else 1 for step in steps))]
        cancelled = [answer(draw, draw.choice(({"Orders": [{"OrderId": "801"}]}, None)), wrong) for _ in placed]
        for one, after in zip(placed + cancelled, draw.sample(range(1, 900), 2 * len(placed)), strict=True):
            one["after"] = after / 1000  # two never come at the same moment
        config = {}
        if draw.random() < 0.6:
            config["trade.config.general.retry_config"] = draw.choice((
                {"max_retries": 2, "retry_sleep_seconds": 2}, {"max_retries": 5, "retry_sleep_seconds": 1}, {"max_retries": 0, "retry_sleep_seconds": 2},
                {"max_retries": 12, "retry_sleep_seconds": 2}, {"max_retries": -3, "retry_sleep_seconds": 2}, {"max_retries": 3}))
        play = {
            "config": config,
            "saxo": {
                "positions": lists, "closed": closed, "place": placed,
                "cancel": cancelled,
                "orders": [answer(draw, {"Data": []}, wrong)],
                "balance": [answer(draw, draw.choice(({"SpendingPower": 812.5, "TotalValue": 1003.27}, {"SpendingPower": 800, "TotalValue": 1003},
                                                      {"SpendingPower": 800.0}, {"TotalValue": 1003.5}, {}, None)), wrong)
                            for _ in range(3)],
            },
            "managed": [{"position_id": one, "action": directions[one]} for one in ids if draw.random() < 0.9],
            "fails": draw.sample(("rows", "closure", "best", "loss", "queue", "report"), draw.choice((0, 0, 0, 1))),
            "best": draw.choice((0.0, 12.34)), "today": draw.choice((-3.2, 0.0, 5.5, 8.0)), "enough": draw.choice((5.0, 5.5, 60, None)),
            "cooldown": draw.choice((0, 15, 2.5)), "reports": draw.random() < 0.7,
            "steps": steps,
        }
        if any(step["do"] == "close" for step in play["steps"]) and "queue" in play["fails"]:
            play["fails"] = []  # a sale that failed is then lost in Python, and handed over in Go: its own test holds that
        done = played(play)
        if UNREAD not in text(done) and not after_its_end(done["events"]):
            yield {"in": text(play), "want": text(done)}


@answers(BROKER, "looks", count=30)
def looks(draw, count):
    """The waits, in nanoseconds, before each look for an order's position, by the tries that are configured."""
    from src.trade import async_services

    for tries in [None, *range(-9, 10), *(draw.randint(10, 10**6) for _ in range(count - 20))]:
        waited = []
        position = object.__new__(async_services.AsyncPositionService)
        position.max_retries = 5 if tries is None else tries
        position.get_open_positions = mock.AsyncMock(side_effect=lambda: waited.append(None) or {"Data": []})
        position.order_service = mock.Mock(cancel_order_with_reason=mock.AsyncMock(return_value=(True, None)))
        with mock.patch.object(async_services.asyncio, "sleep", mock.AsyncMock(side_effect=waited.append)), \
                mock.patch.object(async_services, "logger"), contextlib.suppress(async_services.PositionNotFoundException):
            asyncio.run(position.find_position_by_order_id_with_retry("made-up"))
        waits, last = [], 0.0
        for one in waited:  # a wait, then a look; the first look waits for nothing
            if one is None:
                waits.append(round(last * 1e9))
                last = 0.0
            else:
                last = one
        yield {"tries": tries, "waits": waits}
