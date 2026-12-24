"""
The position monitor (src/position_monitor/__init__.py and AsyncPerformanceMonitor) at work: positions are bought, move and
are sold, and all that it asks, writes down, says and logs is kept, each at its moment, on a clock that goes straight to the
next thing to do.

The Saxo it watches is made up, and lives: its positions follow an index and the orders that sell them, or are sold behind
the monitor's back. What it lists depends on the moment and on what was sold before, so each answer is kept with its
question. Go is given the same one when it asks the same at the same moment, and none otherwise.
"""

import asyncio
import hashlib
import json
import logging
import os
import random
import tempfile
import types
from datetime import datetime, timedelta, timezone
from fractions import Fraction
from unittest import mock

from conformance.reference import answers
from conformance.reference import trader as traders
from conformance.reference.broker import OF_THE_CLIENT, REFUSALS, SILENCES, text
from conformance.reference.saxo import Hurried

MONITOR = "internal/monitor"
LOGGERS = {"src.trade.async_services", "src.trade.order_tracker", "root", "src.position_monitor"}
# Many things go on at once, and two that fall on one moment have no order. So all that takes time takes whole tenths of a
# second, and each thing that comes from outside, or begins a loop, comes at a millisecond of a tenth that is its own: what
# follows from it keeps it.
EACH = 100  # milliseconds
START = 24000.0  # of the index
EURO = 0.0086  # what a point of the index is worth to a turbo
NOT_OWNED = (400, "Bad Request", {"ErrorInfo": {"ErrorCode": "NotOwned", "Message": "Instrument is not owned."}})
AT_WORK = (400, "Bad Request", {"ErrorInfo": {"ErrorCode": "SellOrdersAlreadyExistForOwnedContracts", "Message": "Sell orders already exist."}})


def made(play: dict, row: list) -> dict:
    """A position as Saxo lists it: what never changes of it, with its quote and its state. The Go tests make the same."""
    number, bid, ask, closable, status = row
    one = play["positions"][number]["one"]
    listed = {**one, "PositionBase": {**one["PositionBase"], "CanBeClosed": closable, "Status": status}}
    if bid is not None or number % 2:
        listed["PositionView"] = {"Bid": bid, "Ask": ask}
    return listed


class Floor(traders.Floor):
    """The monitor's outside: a Saxo whose positions move and end, what its stream tells of them, and WATA's rows."""

    def __init__(self, play: dict, loop, begun: datetime):
        self.play, self.loop, self.begun, self.events = play, loop, begun, []
        self.answers: list[dict] = []
        self.ordered, self.open = 0, []
        self.positions = play["positions"]
        self.sold = {number: one["until"] for number, one in enumerate(self.positions)}  # when Saxo holds each no more
        self.price: dict[int, float] = {}  # that WATA sold it at
        self.work: dict[int, str] = {}  # the order that sells it
        self.ended: set[str] = set()  # the rows closed
        self.adopted: list[dict] = []
        self.reasons: dict[str, str] = {}
        self.forgotten: set[str] = set()

    # Saxo

    def index(self, at: int) -> float:
        return next((price for since, price in reversed(self.play["index"]) if since <= at), START)

    def row(self, number: int, status: str = "Open") -> list:
        one, at = self.positions[number], self.at

        def during(what: str) -> bool:
            return one[what] is not None and one[what][0] <= at < one[what][1]

        if during("unquoted"):
            return [number, None, None, not during("shut"), status]
        quoted = at // one["every"] * one["every"]
        move = EURO * one["way"] * (self.index(quoted) - START) + one["start"] * one["drift"] * quoted / 100000
        bid = round(max(0.0, one["start"] + move), 2)
        return [number, bid, round(bid + 0.02, 2), not during("shut"), status]

    def holds(self, number: int) -> bool:
        return self.positions[number]["since"] <= self.at and (self.sold[number] is None or self.at < self.sold[number])

    def its_positions(self, draw):
        rows = []
        for number, one in enumerate(self.positions):
            if self.holds(number):
                rows.append(self.row(number))
            elif self.sold[number] is not None and self.sold[number] <= self.at < self.sold[number] + one["lingers"]:
                rows.append(self.row(number, draw.choice(("Closed", "Closing"))))
        return {"rows": rows}

    def its_closed(self, draw):
        closed = []
        for number, one in enumerate(self.positions):
            until, base = self.sold[number], one["one"]["PositionBase"]
            if until is None or one["closure"] is None or self.at < until + one["closure"]:
                continue
            price = self.price.get(number, one["sold_at"])
            closed.append({
                "ClosedPosition": {
                    "OpeningPositionId": one["one"]["PositionId"], "Amount": base["Amount"], "OpenPrice": base["OpenPrice"], "ClosingPrice": price,
                    "ProfitLossOnTrade": round((price - (base["OpenPrice"] or 0)) * base["Amount"], 2),
                    "ExecutionTimeClose": f"{self.begun + timedelta(milliseconds=until):%Y-%m-%dT%H:%M:%S.%f}Z"},
                "DisplayAndFormat": one["one"].get("DisplayAndFormat", {})})
        return {"Data": closed}

    def its_orders(self, draw):
        working = [{"OrderId": order, "Uic": self.positions[number]["one"]["PositionBase"]["Uic"], "BuySell": "Sell"}
                   for number, order in self.work.items() if self.holds(number)]
        return {"Data": working + draw.choice(([], [], [{"OrderId": "66", "Uic": 41511, "BuySell": "Buy"}, {"OrderId": None, "Uic": 41511, "BuySell": "Sell"}]))}

    def placed(self, order: dict, draw, then: int):
        """A sale is taken: its position goes a while later, or stays while the order waits for a quote."""
        self.ordered += 1
        number = next((number for number, one in enumerate(self.positions)
                       if one["one"]["PositionBase"]["Uic"] == order["Uic"] and self.holds(number)), None)
        if number is None:
            raise traders.Refused(*NOT_OWNED)
        if number in self.work:
            raise traders.Refused(*AT_WORK)
        self.work[number] = str(7100 + self.ordered)
        bid = self.row(number)[1]
        self.price[number] = bid or self.positions[number]["start"]
        gone = then + draw.choice(self.play["fills"])
        self.sold[number] = gone if self.sold[number] is None else min(self.sold[number], gone)
        return {"OrderId": self.work[number]}

    async def answered(self, kind: str, about, make, within=(1, 20)):
        draw = random.Random(f"{self.play['seed']} {self.at} {kind} {text(about)}")
        after = draw.choice((1, 1, 2, 3, draw.randrange(1, 4 if kind == "closed" else 18))) * EACH
        if self.at >= (self.play["late"] or self.at + 1):
            after += 3000
        if kind == "closed" and about == 50:
            # How a sale ended is looked for beside what sold it, and both go on by tenths of a second: a little later each
            # time, its closure is never written at the very moment at which a look reads the rows, whose order would be chance.
            after += 0.07
        answer = {"after": round(after / 1000, 6)}
        if draw.random() < self.play["wrong"]:
            if draw.random() < 0.35:
                answer["silent"], answer["words"] = draw.choice(SILENCES)
                if draw.random() < 0.5:  # it was done all the same
                    self.made(make, draw, answer["after"])
            else:
                answer |= self.said(traders.Refused(*draw.choice(REFUSALS)))
        else:
            answer |= self.made(make, draw, answer["after"])
        self.note("asked", kind, about, self.kept(answer))
        await asyncio.sleep(answer["after"])
        return answer

    def kept(self, answer: dict) -> int:
        if answer not in self.answers:
            self.answers.append(answer)
        return self.answers.index(answer)

    async def request(self, endpoint):
        answer = await super().request(endpoint)
        if isinstance(answer, dict) and "rows" in answer:
            return {"Data": [made(self.play, row) for row in answer["rows"]]}
        return answer

    # The rows

    async def table(self, name: str) -> None:
        for since, until, which, how in self.play["tables"]:
            if which == name and since <= self.at < until:
                if how is None:
                    raise Exception(f"no {name}")
                await asyncio.sleep(how / 1000)
                return

    def rows(self) -> list[dict]:
        bought = [{"position_id": one["one"]["PositionId"], "action": one["row"][1]}
                  for one in self.positions if one["row"][0] is not None and one["row"][0] <= self.at]
        return [one for one in bought + self.adopted if one["position_id"] not in self.ended]

    async def get_open_positions_ids_actions(self):
        await self.table("rows")
        return self.rows()

    async def get_open_positions_ids(self):
        return [one["position_id"] for one in await self.get_open_positions_ids_actions()]

    async def get_percent_of_the_day(self):
        await self.table("today")
        return float(self.play["today"])

    async def get_max_position_percent(self, position_id):
        await self.table("best")
        return float(next((one["best"] for one in self.positions if one["one"]["PositionId"] == position_id), 0))

    async def update_turbo_position_data(self, position_id, update):
        if "position_max_performance_percent" in update:
            await self.table("keep best")
            self.note("best", position_id, float(update["position_max_performance_percent"]))
            return
        await self.table("closure")
        await super().update_turbo_position_data(position_id, update)
        self.ended.add(str(position_id))

    async def lower_min_performance(self, position_id, percent):
        await self.table("keep worst")
        self.note("worst", position_id, float(percent))

    async def insert_turbo_open_position_data(self, row):
        from src.database.postgres import _DATETIME_FIELDS, _normalize_temporal_fields

        _normalize_temporal_fields(row, datetime_fields=_DATETIME_FIELDS)  # read before the database is asked, as the real one does
        await self.table("insert")
        await super().insert_turbo_open_position_data({**row, "position_amount": int(row["position_amount"])})
        self.adopted.append({"position_id": row["position_id"], "action": row["action"]})

    async def record_loss_timestamp(self, at):
        await self.table("loss")
        self.note("loss", self.moment(at))

    async def replace_live_values(self, values):
        await self.table("live")
        self.note("live", sorted([one, bid, percent, self.moment(at)] for one, (bid, percent, at) in values.items()))

    async def sale_reasons(self, position_ids):
        await self.table("reasons")
        return {one: self.reasons[one] for one in position_ids if one in self.reasons}

    async def purchases(self, order_ids):
        await self.table("purchases")
        return {one["one"]["PositionBase"]["SourceOrderId"]: {"action": one["row"][1], "signal_uuid": None, "requested_at": self.begun}
                for one in self.positions if one["row"][2] and one["one"]["PositionBase"].get("SourceOrderId") in order_ids}

    def requests(self):
        kept = self.recorded("request")

        async def record(entry):
            if entry["purpose"] == "close" and entry["outcome"] == "accepted" and entry["reason"]:
                self.reasons[entry["position_id"]] = entry["reason"]
            await kept.record(entry)

        return types.SimpleNamespace(record=record)

    # What is said

    async def say(self, message: str):
        self.note("said", message)
        if self.play["says"]:
            await asyncio.sleep(self.play["says"] / 1000)

    async def until(self, at: int) -> None:
        await asyncio.sleep(max(0.0, Hurried.BEGUN + at / 1000 - self.loop.time()))


class Stream:
    """Saxo's stream: it tells the positions at the moments written for it, the newest alone once the one told is done with."""

    def __init__(self, floor: Floor):
        self.floor = floor

    @property
    def connected(self) -> bool:
        return not any(since <= self.floor.at < until for since, until in self.floor.play["cut"])

    @property
    def last_message_at(self) -> float | None:
        heard = [at for at in self.floor.play["told"] if at <= self.floor.at]
        return (self.floor.begun + timedelta(milliseconds=heard[-1])).timestamp() if heard else None

    def forget_positions(self, sold) -> None:
        self.floor.note("forgot", sorted(sold))
        self.floor.forgotten |= set(sold)

    async def run(self, handler) -> None:
        floor, moments = self.floor, self.floor.play["told"]
        at = 0
        while at < len(moments):
            await floor.until(moments[at])
            while at + 1 < len(moments) and moments[at + 1] <= floor.at:
                at += 1
            await floor.until(on_its_own(moments[at], floor.at))
            rows = [floor.row(number) for number, one in enumerate(floor.positions)
                    if (floor.holds(number) or one["ghost"] and one["since"] <= floor.at) and one["one"]["PositionId"] not in floor.forgotten]
            floor.note("told", floor.kept({"rows": rows}))
            await handler.on_positions_update({floor.positions[row[0]]["one"]["PositionId"]: made(floor.play, row) for row in rows})
            at += 1


def on_its_own(moment: int, now: int) -> int:
    """The first moment from now on that has the millisecond of its tenth of what came at ``moment``."""
    return max(moment, now + (moment - now) % EACH)


class Message:
    """A message of the queue: done with, whatever comes of it."""

    def __init__(self, body: str):
        self.body = body.encode()

    def process(self, requeue):
        return self

    async def __aenter__(self):
        return self

    async def __aexit__(self, *wrong):
        return False


def played(play: dict) -> dict:
    import src.position_monitor as service
    from src.trade import async_services, order_tracker, rules

    loop = Hurried()
    begun = datetime.fromisoformat(play["begins"]).replace(tzinfo=timezone.utc)
    floor = Floor(play, loop, begun)

    class Now(datetime):
        @classmethod
        def now(cls, tz=None):
            return floor.now().astimezone(tz)

    class Heard(logging.Handler):
        def emit(self, record):
            name = "__main__" if record.name == "src.position_monitor" else record.name
            if record.levelno >= logging.INFO and record.name in LOGGERS and not record.getMessage().startswith(OF_THE_CLIENT):
                floor.note("log", name, record.levelname, record.getMessage())

    clock = types.SimpleNamespace(time=lambda: floor.now().timestamp(), monotonic=lambda: Fraction(floor.at, 1000))
    handler, watched = Heard(), [logging.getLogger(None if name == "root" else name) for name in LOGGERS]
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
                mock.patch.object(async_services, "DB_RETRY_AFTER_FAILURE_SECONDS", Fraction(async_services.DB_RETRY_AFTER_FAILURE_SECONDS)), \
                mock.patch.object(rules, "datetime", Now), mock.patch.object(service, "datetime", Now), \
                mock.patch.object(service, "time", clock), \
                mock.patch.object(service, "handle_daily_stats", lambda *given, **more: floor.report()):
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


def configuration(play: dict, folder: str):
    from src.configuration import ConfigurationManager

    path, data = os.path.join(folder, "config.json"), traders.configured(play, folder)
    data["logging"]["format"] = "%(message)s"  # it prints that there is none otherwise
    with open(path, "w") as file:
        json.dump(data, file)
    config = ConfigurationManager(path)
    os.remove(path)
    return config


async def at_work(play: dict, floor: Floor, clock, folder: str) -> dict:
    """The monitor put together as its main() does, until some seconds after it is asked to stop."""
    import src.position_monitor as service
    from src.trade import async_services as services
    from src.trade.index_feed import IndexQuotes
    from src.trade.order_tracker import OrderTracker
    from src.trade.rules import TradingRule

    config = configuration(play, folder)
    client = services.AsyncSaxoApiClient(config, None)
    client.ensure_ready = mock.AsyncMock()
    client._api = floor
    tracker = OrderTracker(floor.recorded("execution"), floor, "position_monitor", floor.requests())
    orders = services.AsyncOrderService(client, "KEY-A", "KEY-C", order_tracker=tracker)
    positions = services.AsyncPositionService(client, orders, config, "KEY-A", "KEY-C")
    rule = TradingRule(config, floor, floor)
    monitor = service.StoppableMonitor(
        positions, orders, config, floor, rule, floor.say, trigger_daily_stats_fn=floor.report, order_tracker=tracker, order_requests=floor)
    if monitor.between_quotes.enabled and monitor.index_epic:
        monitor.index_quotes = IndexQuotes(monitor.index_epic, clock=clock.time)
    telegram = types.SimpleNamespace(send=floor.say)
    handler, stream = service.StreamPositionHandler(monitor, floor, telegram), Stream(floor)

    async def after(at: int, work):
        await floor.until(at)
        await work

    async def beats():
        while True:
            floor.note("figures", handler.figures(stream))
            await asyncio.sleep(15)

    async def asked():
        for at, body in play["asked"]:
            await floor.until(at)
            await floor.until(on_its_own(at, floor.at))
            await service.dispatch_ops_message(Message(body), monitor, floor, None, telegram, positions, [], db_balance_manager=None)

    async def indexed():
        for at, price in play["index"]:
            await floor.until(at)
            if monitor.index_quotes is not None:
                monitor.index_quotes.take(json.dumps(
                    {"type": "quote", "ref": "capital/US100", "bid": price - 0.5, "ask": price + 0.5, "rx": floor.now().timestamp() * 1000}))

    streaming = config.get_config_value("trade.config.general.streaming", {})
    loops = [asyncio.create_task(one) for one in (
        after(2, handler.reconcile_periodically(streaming.get("reconcile_interval_seconds", 30), stream)), after(3, handler.keep_flat_periodically()),
        after(4, handler.watch_stream_periodically(stream, rule.in_trading_hours)),
        after(5, service.publish_live_values_periodically(monitor, floor, streaming.get("live_value_interval_seconds", 5))),
        after(6, beats()), stream.run(handler), asked(), indexed())]
    await floor.until(play["lasts"])
    monitor.begin_shutdown()
    await floor.until(play["lasts"] + 8000)
    for one in loops:
        one.cancel()
    for ended in await asyncio.gather(*loops, return_exceptions=True):
        if isinstance(ended, Exception):  # a loop never ends by itself
            raise ended
    handler.stop()
    await monitor.wait_for_background_tasks(60)
    await tracker.wait_for_pending()
    written = {}
    for name in sorted(os.listdir(folder)):
        with open(os.path.join(folder, name)) as file:
            lines = file.read()
        written[name] = [lines.splitlines()[-1], hashlib.sha256(lines.encode()).hexdigest()]
    return {"figures": handler.figures(stream), "selling": sorted(monitor._closing_position_ids), "written": written,
            "open": sorted(one["position_id"] for one in floor.rows())}


# What it decides with


def monitoring(play: dict):
    """A monitor with a play's configuration, which has nothing to ask."""
    from src.trade import async_services
    from src.trade.rules import TradingRule

    with tempfile.TemporaryDirectory() as folder:
        config = configuration(play, folder)
    disabled, logging.root.manager.disable = logging.root.manager.disable, logging.CRITICAL
    logging.getLogger().addHandler(silent := logging.NullHandler())  # without one, its first line would set logging up
    try:
        rule = TradingRule(config, None, None)
        return rule, async_services.AsyncPerformanceMonitor(None, None, config, None, rule, None)
    finally:
        logging.getLogger().removeHandler(silent)
        logging.root.manager.disable = disabled


@answers(MONITOR, "days", count=60)
def days(draw, count):
    """Whether what is held is to be sold as a day is over, or into a US release, and whether the market is open."""
    for _ in range(count):
        rules = some_rules(draw, "usual", datetime(2026, 10, 19, tzinfo=timezone.utc))
        rules["day_trading"]["close_position_time"] = draw.choice(("21:55", "15:55", "17:30", "9:05", "00:00"))
        rules["market_closed_dates"] = {"market_closed_dates": draw.choice(([], ["19/10/2026", "24/12/2026", "20/10/2026"]))}
        rule, monitor = monitoring({"rules": rules, "set": {}})
        asked = []
        for _ in range(12):
            day = datetime(2026, 1, 1, tzinfo=timezone.utc) + timedelta(days=draw.randrange(1094))
            if draw.random() < 0.6:
                day = datetime.fromisoformat(draw.choice(EVENING + RELEASE)[:10]).replace(tzinfo=timezone.utc) + timedelta(days=draw.choice((0, 0, 1, -1)))
            near = draw.choice((0, 5, 6, 9, 12.5, 13.5, 14, 15.5, 17.9, 18, 19, 19.93, 20.93, 21, 22, 23.9, draw.uniform(0, 24)))
            at = (day + timedelta(hours=near, seconds=draw.choice((0, -60, 60, 59, 61, draw.uniform(-3000, 3000))))).timestamp()
            asked.append([at.hex(), monitor._day_sale_moment(at).hex(), monitor._after_the_close(at), monitor._flat_reason(at),
                          rule.in_trading_hours(datetime.fromtimestamp(at, timezone.utc))])
        yield {"rules": text(rules), "asked": asked}


@answers(MONITOR, "exits", count=60)
def exits(draw, count):
    """Which exit a result decides, by what the configuration says or leaves out of them."""
    for _ in range(count):
        levels = {"stoploss_percent": draw.choice((-7, -7.0, -2.5, -15.25)), "max_profit_percent": draw.choice((8, 8.0, 60, 1.5))}
        trailing = {"enabled": draw.choice((True, True, False, 1, None)), "activation_percent": draw.choice((5, 1, 2.5)), "drawdown_percent": draw.choice((8, 1, 2.5, 0.3))}
        if draw.random() < 0.8:
            levels["trailing_stop"] = {key: value for key, value in trailing.items() if draw.random() < 0.85}
        day = {**traders.DAY, "percent_profit_wanted_per_days": draw.choice((1.7, 5.0, 0.5))}
        play = {"rules": {"day_trading": day}, "set": {"trade.config.position_management": {"performance_thresholds": levels}}}
        _, monitor = monitoring(play)
        asked = []
        for _ in range(15):
            reached = draw.choice((round(draw.uniform(-20, 12), 2), round(draw.uniform(0, 3), 2), -7.0, 8.0, 0.0))
            best = draw.choice((None, 0.0, round(max(reached, 0.0) + draw.choice((0, 1.0, 2.5, draw.uniform(0, 9))), 2)))
            today = draw.choice((None, 0.0, round(draw.uniform(-6, 6), 2)))
            decided = monitor._price_exit(reached, best, today)
            asked.append([reached.hex(), best if best is None else best.hex(), today if today is None else today.hex(), list(decided) if decided else None])
        yield {"play": text(play), "asked": asked}


@answers(MONITOR, "intents", count=16)
def intents(draw, count):
    """The positions to be sold, over hours: when each is tried again, and what is said of it."""
    from src.trade.close_intents import CloseIntents

    for _ in range(count):
        kept, now, does = CloseIntents(), draw.choice((1792396800.0, 1792396800.37)), []
        for _ in range(40):
            now += draw.choice((0, 0.2, 1, 3.5, 14.9, 15, 20, 290, 301, 1790, 1801, 3600))
            one, what = draw.choice(("5001", "5002", "5003")), draw.choice(("want", "want", "due", "due", "failed", "failed", "failed", "accepted", "quoted", "quoted", "gone"))
            given, listed = None, draw.sample(("5001", "5002", "5003"), draw.choice((2, 3, 3, 3)))
            if what == "want":
                given = [draw.choice(("a", "b")), draw.choice((None, "long")), draw.random() < 0.5]
                kept.want(one, given[0], now, action=given[1], urgent=given[2])
            elif what == "due":
                given = [each.position_id for each in kept.due(now, listed)]
            elif what == "failed":
                given = kept.failed(one, "no", now)
            elif what == "accepted":
                kept.accepted(one, now)
            elif what == "quoted":
                given = draw.choice((5.0, 5.01)).hex()
                kept.quoted(one, float.fromhex(given), now)
            else:
                given = [each.position_id for each in kept.gone(listed)]
            does.append([now.hex(), one, what, given, listed, [
                [each.position_id, each.reason, each.action, each.urgent, each.since.hex(), each.next_at.hex(), each.attempts, each.alerts] for each in kept.all()]])
        yield {"does": does}


@answers(MONITOR, "index", count=60)
def index(draw, count):
    """The index's quotes as the feed sends them, and other things."""
    from src.trade.index_feed import IndexQuotes

    for _ in range(count):
        now = [1792396800.0]
        quotes, sent = IndexQuotes("US100", clock=lambda: now[0]), []
        for _ in range(8):
            now[0] += draw.choice((0, 0.25, 3))
            price = draw.choice((24000.1, 23999, draw.uniform(23000, 25000)))
            quote = {"type": "quote", "ref": "capital/US100", "bid": price, "ask": price + draw.choice((1, 0.7)), "rx": draw.choice((now[0] * 1000, int(now[0] * 1000) - 40, now[0] * 1000 - 9000, now[0] * 1000 + 5000))}
            if draw.random() < 0.5:
                quote |= draw.choice(({"type": "bar"}, {"ref": "capital/DE40"}, {"bid": None}, {"ask": "24001"}, {"bid": 0}, {"ask": -3.5}, {"bid": True}, {"rx": None}, {"rx": "x"}, {"rx": True}))
            body = draw.choice((json.dumps(quote),) * 9 + ("[1]", "{", "7", ""))
            quotes.take(body.encode())
            mid, at = quotes.latest()
            sent.append([now[0].hex(), body, mid if mid is None else float(mid).hex(), at if at is None else float(at).hex(), quotes.received])
        yield {"sent": sent}


@answers(MONITOR, "adopted", count=80)
def adopted(draw, count):
    """The row given back to a position WATA bought and lost."""
    from src.database.postgres import _DATETIME_FIELDS, _normalize_temporal_fields
    from src.trade.async_services import lost_position_row

    for _ in range(count):
        held = {"PositionId": "5001", "PositionBase": {
            "Amount": draw.choice((20, 3, 7)), "OpenPrice": draw.choice((5.0, 4.13, 5, 0, None)), "Uic": 41511, "SourceOrderId": "701",
            "ExecutionTimeOpen": draw.choice(("2026-10-19T08:12:13.123456Z", "2026-10-19T08:12:13Z", "2026-10-19T10:12:13+02:00", None, "soon", ""))}}
        if draw.random() < 0.6:
            held["PositionBase"]["RelatedOpenOrders"] = draw.choice((None, [], [{"OrderId": "801"}, {"OrderId": 802}, {"OrderId": None}, {}]))
        shown = {"Description": draw.choice(("US Tech 100 Turbo Long 23400 SG", "US Tech 100 TURBO SHORT 24600 SG", "Shorts long", "Long", "Belongs to", "", None)), "Symbol": "T1:xmil", "Currency": "EUR"}
        if draw.random() < 0.9:
            held["DisplayAndFormat"] = {key: value for key, value in shown.items() if draw.random() < 0.9}
        action = draw.choice(("long", "short", None, None, "", "close-long"))
        try:
            row = _normalize_temporal_fields(lost_position_row(held, action), datetime_fields=_DATETIME_FIELDS)
        except ValueError as e:
            yield {"held": text(held), "action": action, "raises": str(e)}
            continue
        opened = row["execution_time_open"]
        yield {"held": text(held), "action": action, "row": text({
            **row, "execution_time_open": None if opened is None else opened.astimezone(timezone.utc).isoformat(),
            **{key: float(row[key]) for key in ("position_open_price", "position_total_open_price")}})}


@answers(MONITOR, "levels", count=120)
def levels(draw, count):
    """The level at which a turbo is knocked out, read in its name."""
    from src.trade.async_services import AsyncPerformanceMonitor

    for _ in range(count):
        name = " ".join(draw.choice(some) for some in (
            ("US Tech 100", "Nasdaq", "Été 40", ""), ("Turbo", "Mini", "é", "Turbo Open"), ("Long", "Short", "L-S"),
            ("23400", "23500.5", "23500.", ".5", "23 400", "1e4", "024000.10"), ("SG", "SG", "BNP", "S.G", "")))
        name = draw.choice((name, name, name, name + " ", name + "\n", None, "", "US100"))
        held = types.SimpleNamespace(_barriers={})
        level = AsyncPerformanceMonitor._barrier_of(held, "1", draw.choice(({"DisplayAndFormat": {"Description": name}},) * 5 + ({}, {"DisplayAndFormat": None})) if name is None
                                                    else {"DisplayAndFormat": {"Description": name}})
        yield {"name": name, "level": level if level is None else level.hex()}


# What is played

USUAL = ("2026-10-19T08:12:13", "2026-10-21T11:40:00", "2026-11-12T15:05:41", "2027-03-16T13:45:07")
EVENING = (
    "2026-10-19T19:55:20", "2026-10-19T20:10:00", "2026-10-19T05:59:20",  # as the day is over, once it is, before the next one
    "2026-10-28T20:55:35",  # Europe's clocks changed and America's not yet
    "2026-11-27T17:55:25", "2026-11-26T10:00:00", "2026-10-24T10:00:00",  # an early close, Thanksgiving, a Saturday
)
RELEASE = ("2026-11-10T13:19:25", "2026-10-14T12:29:50", "2026-10-28T17:48:30")  # a CPI, another, and the Fed
MOMENTS = {"usual": USUAL, "evening": EVENING, "release": RELEASE}
HOURS = (
    {"trading_start_hour": 8, "trading_end_hour": 22, "risky_trading_start_hour": 21, "risky_trading_start_minute": 54},
    {"trading_start_hour": 3, "trading_end_hour": 16, "risky_trading_start_hour": 15, "risky_trading_start_minute": 54, "timezone": "America/New_York"},
)
TABLES = ("rows", "today", "best", "keep best", "keep worst", "closure", "insert", "reasons", "purchases", "loss", "live")


def a_position(draw, number: int, begun: datetime, themes: set) -> dict:
    long, price = draw.random() < 0.6, draw.choice((5.0, 5, 6.13, 4.02, 7.5))
    fresh = "bought" in themes and (number == 0 or draw.random() < 0.4)
    since = draw.choice((0, 0, 9008, 15408)) if fresh else 0
    opened = begun + timedelta(milliseconds=since, seconds=-draw.choice((1, 4, 100)) if fresh else -draw.choice((900, 90000)))
    base = {"Amount": draw.choice((3, 20, 7)), "AssetType": "WarrantKnockOut", "OpenPrice": price, "SourceOrderId": str(701 + number),
            "Uic": 41511 + number, "ExecutionTimeOpen": f"{opened:%Y-%m-%dT%H:%M:%S.%f}Z"}
    if draw.random() < 0.3:
        base["RelatedOpenOrders"] = draw.choice(([], [{"OrderId": "801"}], [{"OrderId": "801"}, {"OrderId": "802"}, {"OpenOrderType": "x"}]))
    name = f"US Tech 100 Turbo {'Long' if long else 'Short'} {draw.choice((23400, 23500.5) if long else (24600, 24480.25))} SG"
    one = {"PositionId": str(5001 + number), "PositionBase": base,
           "DisplayAndFormat": {"Description": draw.choice((name, name, name, "US Tech 100 Long 24100 é", "Something else")), "Symbol": "T1:xmil", "Currency": "EUR"}}
    if draw.random() < 0.06:
        one.pop("DisplayAndFormat")
    if draw.random() < 0.06:
        base.pop("SourceOrderId")
    if draw.random() < 0.06:
        base["ExecutionTimeOpen"] = draw.choice((None, "soon"))
    if draw.random() < 0.04:
        base["OpenPrice"] = draw.choice((0, None))
    lost = "lost" in themes and number == 0
    elsewhere = "elsewhere" in themes and (number == 0 or draw.random() < 0.3)
    direction = "long" if long else "short"
    return {
        "one": one, "since": since, "way": 1 if long else -1,
        "until": draw.choice((12008, 12608, 13708, 21308, 33508)) if elsewhere else None, "sold_at": draw.choice((price, round(price * 0.9, 2), round(price * 1.05, 2))),
        "closure": draw.choice((0, 0, 400, 5000, None)), "lingers": draw.choice((0, 0, 3000)), "ghost": elsewhere and draw.random() < 0.6,
        "row": [None if lost else since + draw.choice((0, 300)) if fresh else 0, draw.choice((direction,) * (3 if lost else 9) + (None,)), draw.random() < 0.7],
        "every": draw.choice((1000, 4000, 9000, 30000)), "start": round(price * draw.choice((1, 0.98, 1.03, 1.06)), 2),
        "drift": draw.choice((0, -0.1, 0.05, 0.2, -0.25)) if "exits" in themes else draw.choice((0, 0, 0.02)),
        "best": draw.choice((0, 0, 2.5, 6.2, 9.75)),
        "unquoted": draw.choice(([3008, 14008], [9008, 52008])) if draw.random() < 0.12 else None,
        "shut": [0, 10**6] if "stuck" in themes else
        draw.choice(([0, 21008], [15008, 39008])) if draw.random() < (0.5 if "refused" in themes else 0.05) else None,
    }


def some_rules(draw, moment: str, begun: datetime) -> dict:
    american = draw.random() < 0.33
    rules = {
        "allowed_indices": {"indice_ids": draw.choice(({"us100": "1909050"},) * 5 + ({"us100": "1909050", "dax": 4910},))},
        "day_trading": {**traders.DAY, "percent_profit_wanted_per_days": draw.choice((1.7, 5.0, 12.5))},
        "market_hours": HOURS[american],
    }
    if american:
        rules["day_trading"]["close_position_time"] = "15:55"
    if draw.random() < 0.5:
        rules["risk_management"] = {"cooldown_after_loss_minutes": draw.choice((10, 2.5))}
    if moment == "release" or draw.random() < 0.2:
        rules["macro_news"] = {"minutes_before": 30, "minutes_after": 15, "flatten_minutes_before": draw.choice((10, 10, 40, 0))}
    if draw.random() < 0.15:
        rules["market_closed_dates"] = {"market_closed_dates": draw.choice(([], [f"{begun:%d/%m/%Y}"]))}
    return rules


def a_play(draw, number: int) -> dict:
    themes = set(draw.sample(("exits", "exits", "refused", "elsewhere", "lost", "silent", "asked", "asked", "tables", "index", "bought"), draw.choice((1, 2, 2, 3, 4))))
    if "tables" in themes:
        themes.add(draw.choice(("lost", "elsewhere", "elsewhere", "silent", "exits")))
    if "asked" in themes and draw.random() < 0.6:  # a close that is asked for, and that does not go through at once
        themes.add("refused")
    if draw.random() < 0.03:
        themes = {"stuck", "exits"}
    moment = draw.choice(("usual", "usual", "usual", "evening", "release"))
    begins = draw.choice(MOMENTS[moment])
    begun = datetime.fromisoformat(begins).replace(tzinfo=timezone.utc)
    long = bool(themes & {"lost", "silent", "stuck"})
    lasts = (330 if "stuck" in themes else draw.choice((96, 128)) if long else draw.choice((24, 41, 63))) * 1000 + 9

    told, at = [], draw.choice((700, 1900, 6100))
    silent = draw.choice(([20000, 44000], [12000, 88000])) if "silent" in themes else [0, 0]
    while at < lasts + 8000:
        if not silent[0] <= at < silent[1]:
            told.append(at + 10 + len(told))
        at += draw.choice((800, 2000, 3000, 5000)) if not long else draw.choice((3000, 5000, 9000)) * (1 + 3 * ("stuck" in themes))
    price, at, index = START, 107, []
    while at < lasts + 8000:
        index.append([at, price])
        price += round(draw.gauss(0, 12) * 10) / 10
        at += draw.choice((1000, 1000, 2000, 5000 if draw.random() < 0.2 else 1000))
    positions = [a_position(draw, one, begun, themes) for one in range(draw.choice((1, 1, 2, 2, 3, 5)))]
    asked = []
    if "asked" in themes:
        for one, at in enumerate(draw.sample((400, 400, 2400, 2500, 7100, 9900, 13300, 14100), draw.choice((1, 2, 3, 4)))):
            asked.append([at + 80 + one, a_message(draw, positions, begun + timedelta(milliseconds=at))])
        asked.sort()
    held = {"performance_thresholds": draw.choice((
        {"stoploss_percent": -7, "max_profit_percent": 8, "trailing_stop": {"enabled": True, "activation_percent": 5, "drawdown_percent": 2.5}},
        {"stoploss_percent": -2.5, "max_profit_percent": 60, "trailing_stop": {"enabled": True, "activation_percent": 1, "drawdown_percent": 1}},
        {"stoploss_percent": -1.0, "max_profit_percent": 1.5}))}
    if draw.random() < 0.4:
        held["wait_for_fresh_quote"] = draw.random() < 0.4
    settings = {"trade.config.position_management": held, "trade.config.general.retry_config": draw.choice((
        {"max_retries": 3, "retry_sleep_seconds": 1}, {"max_retries": 10, "retry_sleep_seconds": 1}))}
    if "index" in themes:
        held["index_between_quotes"] = True
        if draw.random() < 0.9:
            settings["trade.config.capital_feed"] = {"enabled": True}
    if draw.random() < 0.3:
        settings["trade.config.general.streaming"] = draw.choice((
            {"reconcile_interval_seconds": 12, "live_value_interval_seconds": 2}, {"reconcile_interval_seconds": 20}, {"live_value_interval_seconds": 11}))
    rules = some_rules(draw, moment, begun)
    tables = []
    if "tables" in themes:
        likely = ("rows",) * 4 + ("purchases", "insert") * (7 * ("lost" in themes)) + ("reasons", "closure", "closure") * (4 * ("elsewhere" in themes))
        for _ in range(draw.choice((1, 2, 3, 6))):
            name, since = draw.choice(TABLES + likely), draw.choice((8, 4008, 11008, 22008))
            how = draw.choice((None, 1300) if name.startswith(("keep", "best")) else (None, None, 300, 1300))
            tables.append([since, since + draw.choice((2000, 9000, 26000, 90000, 90000)), name, how])
    late = lasts + 8000 - draw.choice((350, 950, 1750, 2650)) if draw.random() < 0.5 else None
    if late:  # what is asked from then on is still waited for at the end, which cuts it
        tables += [[late, lasts + 9000, name, 3000] for name in draw.sample(TABLES, 5)]
    return {
        "seed": number, "begins": begins, "rules": rules, "set": settings, "positions": positions, "index": index, "told": told, "asked": asked,
        "cut": [[silent[0] + 8, silent[1] + 8]] if silent[1] and draw.random() < 0.5 else [], "lasts": lasts,
        "wrong": draw.choice((0.1, 0.35)) if "refused" in themes else draw.choice((0, 0, 0, 0.03)),
        "fills": draw.choice(([0], [0, 100, 700], [2600, 4500, 26000], [26000, 0])), "tables": tables,
        "today": draw.choice((0.0, 0.0, -3.2, 1.3, 0.45)), "says": draw.choice((0, 0, 300)), "fails": [], "late": late,
    }


def a_message(draw, positions: list, now: datetime) -> str:
    """What the queue brings: mostly a position to sell."""
    asked = now - timedelta(seconds=draw.choice((0, 1, 2, 2, 5, 30, 59, 61, -3)))
    of = draw.choice([one["one"]["PositionId"] for one in positions] * 6 + ["5999", None, 5001])
    return draw.choice((
        *(json.dumps({"action": "close_position", "position_id": of, "requested_at": asked.isoformat(), **reason})
          for reason in ({},) * 7 + ({"reason": "Explicit Close (All)"},) * 3 + ({"reason": ""},)),
        json.dumps({"action": "close_position", "position_id": of, "requested_at": draw.choice((f"{asked:%Y-%m-%dT%H:%M:%S}Z", f"{asked:%Y-%m-%dT%H:%M:%S}", "é", None))}),
        json.dumps({"action": "daily_stats"}), *(json.dumps({"action": "check_positions_on_saxo_api"}),) * 3, json.dumps({"action": draw.choice(("dance", None))}),
        "{no"))


# The plays kept, by the seed of their draw: chosen, few, to go every way that fifteen hundred of them went but a few. The
# others need those drawn (--scale 50).
CHOSEN = (996, 453, 491, 361, 242, 720, 81, 307, 435, 756, 25, 1446, 682, 1184, 1190, 1114, 972)


def listed_otherwise(play: dict, done: dict) -> bool:
    """
    Whether, the stream silent, what it listed last is not what Saxo lists or WATA's records hold: other positions, in another
    state, or at another price for one that is sold then.
    """
    lists = [{row[0]: row for row in body["rows"]} if isinstance(body, dict) and "rows" in body else None
             for body in (answer.get("body", answer) for answer in done["answers"])]
    begins = {event[0] for event in done["events"] if event[1] == "log" and "checking the positions through REST" in event[4]}
    told, listed, silent = {}, None, False
    for at, kind, *what in done["events"]:
        silent = silent or at in begins
        if kind == "told":
            told, listed, silent = lists[what[0]], None, False
        elif silent and kind == "asked" and what[0] == "positions" and lists[what[2]] is not None:
            listed = lists[what[2]]
            if {number: row[3:] for number, row in listed.items()} != {number: row[3:] for number, row in told.items()}:
                return True
        elif silent and kind == "request" and listed and what[0]["price_seen"] not in (row[1] for row in listed.values()):
            return True
    tells = []
    for at, kind, *what in done["events"]:
        if kind == "told":
            tells.append((at, dict(lists[what[0]])))
        elif kind == "forgot" and tells:
            for number, one in enumerate(play["positions"]):
                if one["one"]["PositionId"] in what[0]:
                    tells[-1][1].pop(number, None)
    closed = {event[2]: event[0] for event in done["events"] if event[1] == "closure"}
    held = [(number, one["row"][0], min(closed.get(one["one"]["PositionId"], play["lasts"]), play["lasts"]))
            for number, one in enumerate(play["positions"]) if one["row"][0] is not None]
    for at in range(0, play["lasts"], 1000):
        since, last = max((tell for tell in tells if tell[0] <= at), key=lambda tell: tell[0], default=(None, {}))
        if since is None or at - since >= 15000:
            if any(bought <= at < until and number not in last for number, bought, until in held):
                return True
            if any(begun <= at < ends and which in ("rows", "today") for begun, ends, which, _ in play["tables"]):
                return True
    return False


def after_its_end(events: list) -> bool:
    """Whether a position is still one to look at or to sell, once Saxo was seen to list it among the closed ones."""
    ended = {}
    for at, kind, *what in events:
        if kind == "execution" and what[0]["confirmed_at"] is not None:
            ended.setdefault(str(what[0]["position_id"]), at)

    def of(one: str, since: int, kind: str, what: list) -> bool:
        return (kind == "figures" and any(intent["position_id"] == one for intent in what[0]["close_intents"])
                or kind == "log" and what[2].startswith(f"Pos {one}:") or kind == "said" and what[0].startswith(f"Position {one} is no longer open")
                or kind == "request" and str(what[0]["position_id"]) == one and what[0]["requested_at"] > since)

    return any(at > since and of(one, since, kind, what) for at, kind, *what in events for one, since in ended.items())


def corrected(play: dict, done: dict) -> bool:
    """
    Whether a play shows what the Go does right and the Python wrong (docs/go-port/README.md), which has its own tests in
    internal/monitor/corrected_test.go: a day's result that is late, whose lateness is taken for the positions'; a position
    that a silent stream did not list, which nobody judges; what Saxo lists meanwhile, which changes nothing of what is decided
    on the stream's last list; a position that is looked at, or sold again, once its end is known; an end whose row is refused,
    which is a loss at each reconciliation.
    """
    lines = [event[4] for event in done["events"] if event[1] == "log"]
    refused = [line.split(":")[1] for line in lines if line.startswith("SYNC ERROR")]
    return (any("today's realized percent from DB (TimeoutError())" in line or line == "Error in streaming position callback: " for line in lines)
            or len(set(refused)) < len(refused) or listed_otherwise(play, done)
            or after_its_end([*done["events"], [play["lasts"] + 8000, "figures", done["results"]["figures"]]]))


@answers(MONITOR, "plays", count=20)
def plays(draw, count):
    made, chosen = 0, [random.Random(seed) for seed in CHOSEN]
    while made < count:
        kept = bool(chosen)
        one = chosen.pop(0) if kept else draw
        play = a_play(one, one.randrange(10**9))
        done = played(play)
        if kept or not corrected(play, done):
            yield {"in": text(play), "want": text(done)}
            made += 1
