"""What ``internal/saxo`` must answer: what is asked of Saxo Bank, how its answers are read, and its stream's frames."""

import asyncio
import contextlib
import json
import logging

from conformance.reference import answers, raised

TEXT = "internal/pytext"
SAXO = "internal/saxo"

# Whole characters of one to four bytes, and bytes that begin, go on or break off one.
PIECES = tuple(text.encode() for text in ("a", "%", " ", "é", "€", "\ufeff", "\uffff", "😀", "\U0010ffff")) + (
    b"\x80", b"\xbf", b"\xc0", b"\xc1", b"\xc2", b"\xdf", b"\xe0", b"\xe0\x80", b"\xe0\xa0", b"\xe2", b"\xe2\x82", b"\xed", b"\xed\xa0",
    b"\xed\xa0\x80", b"\xf0", b"\xf0\x80", b"\xf0\x9f", b"\xf0\x9f\x98", b"\xf4\x8f", b"\xf4\x90", b"\xf4\x90\x80\x80", b"\xf5", b"\xff",
)


@answers(TEXT, "strict", count=300)
def strict(draw, count):
    """Bytes read as UTF-8 and nothing else: the text, or why not."""
    def read(data):
        return data.decode("utf-8")

    for _ in range(count):
        whole = [draw.choice(PIECES[:9]) for _ in range(draw.randint(0, 5))]
        data = b"".join(whole + [draw.choice(PIECES) for _ in range(draw.randint(0, 3))])
        yield {"hex": data.hex(), "want": "", **raised(read, data)}


# ── Saxo's refusals ───────────────────────────────────────────────

WORDS = ("Insufficient funds for this order", "Order rejected: the market is closed", "Invalid price « 5,07 »", "", " ", "No.", "ünïcode 😀\n", 'a "quote"')
CODES = ("InsufficientFunds", "OrderNotPlaced", "SellOrdersAlreadyExistForOwnedContracts", "TooLateToCancelOrder", "InvalidModelState", "", "insufficientfunds")
ODD = (None, 0, 17, 1.5, True, False, [], ["a", None], {}, {"a": 1})


def a_word(draw, words=WORDS):
    return draw.choice(words) if draw.random() < 0.9 else draw.choice(ODD)


def a_refusal(draw):
    """The body of a refusal: the shapes Saxo documents, those it does not, and those a gateway in front of it sends."""
    kind = draw.randrange(12)
    if kind == 0:
        return draw.choice(("", " \n", "Bad Gateway", "<html>\n<body>502</body></html>", "0", "null", "[]", '["a", 1]', '"a text"', "17", "true", "{", '{"a": }', "\ufeff{}"))
    body = {}
    if kind < 6:
        body["ErrorInfo"] = {key: a_word(draw, words) for key, words in (("ErrorCode", CODES), ("Message", WORDS)) if draw.random() < 0.85}
        if draw.random() < 0.2:
            body["ErrorInfo"] = draw.choice(ODD)
        if draw.random() < 0.3:
            body["OrderId"] = "123"
    if kind > 4:
        body.update({key: a_word(draw, words) for key, words in (("Message", WORDS), ("ErrorCode", CODES)) if draw.random() < 0.85})
    if draw.random() < 0.3:
        problems = (["The field is required."], ["One.", "", "Two."], [], "Not a list.", None, 0, 7, [None, 3, {"a": "b"}])
        body["ModelState"] = {field: draw.choice(problems) for field in draw.sample(("Amount", "order.Uic", "ManualOrder", ""), draw.randint(0, 3))}
        if draw.random() < 0.1:
            body["ModelState"] = draw.choice(ODD)
    if draw.random() < 0.2:
        body["Other"] = draw.choice(ODD)
    return json.dumps(body, ensure_ascii=draw.random() < 0.5)


STATUSES = (400, 400, 400, 401, 401, 403, 404, 409, 429, 500, 502, 503)
REASONS = ("Bad Request", "Unauthorized", "", "Too Many Requests", "Service Unavailable")


@contextlib.contextmanager
def lines_of(*names):
    """What these loggers say, whatever their level, as "LEVEL name message"."""
    said = []

    class Handler(logging.Handler):
        def emit(self, record):
            said.append(f"{record.levelname} {record.name} {record.getMessage()}")

    handler, before = Handler(), logging.root.manager.disable
    logging.disable(logging.NOTSET)
    levels = {name: logging.getLogger(name).level for name in names}
    for name in names:
        logging.getLogger(name).setLevel(logging.DEBUG)
        logging.getLogger(name).addHandler(handler)
    try:
        yield said
    finally:
        for name, level in levels.items():
            logging.getLogger(name).setLevel(level)
            logging.getLogger(name).removeHandler(handler)
        logging.disable(before)


FACADE = "src.trade.async_services"
WIRE = "src.saxo_openapi.async_client"
# What the facade says itself, among what the services built on it say under the same name.
OF_THE_FACADE = tuple(f" {FACADE} {text}" for text in ("AsyncSaxoApiClient: ", "Saxo API Error (async): ", "Unexpected error in async Saxo request: "))


def failure(error) -> str:
    return f"{type(error).__name__}: {error}"


class Settings:
    """A configuration that says nothing but the environment."""

    def __init__(self, environment="live"):
        self.environment = environment

    def get_config_value(self, path, default=None):
        return self.environment if path == "saxo_auth.env" else default


@answers(SAXO, "refusals", count=250)
def refusals(draw, count):
    """Saxo's answer to a request it did not carry out: the exception made of it, what it says, what the log says."""
    from src.saxo_openapi.exceptions import OpenAPIError
    from src.trade.async_services import AsyncOrderService, AsyncSaxoApiClient
    from src.trade.exceptions import refused_for_funds, saxo_error_parts

    class Refusing:
        async def request(self, _):
            raise OpenAPIError(status, reason, body)

    async def order(client):
        await AsyncOrderService(client, "an account", "a client").place_market_order(uic, "WarrantKnockOut", amount, side)

    async def plain(client):
        await client.request(None)

    async def refused(ask):
        client = AsyncSaxoApiClient(Settings(), None)
        client._api, client.ensure_ready = Refusing(), lambda: asyncio.sleep(0)
        try:
            await ask(client)
        except Exception as error:
            return error

    for _ in range(count):
        status, reason, body = draw.choice(STATUSES), draw.choice(REASONS), a_refusal(draw)
        uic, amount, side = draw.randint(1, 99999), draw.choice((1, 25, 250.0)), draw.choice(("Buy", "Sell"))
        with lines_of(FACADE) as said:
            error = asyncio.run(refused(plain))
            first = list(said)
            placed = asyncio.run(refused(order))
        code, message = saxo_error_parts(error.saxo_error_details)
        yield {
            "status": status, "reason": reason, "body": body, "uic": uic, "amount": str(amount), "side": side,
            "error": failure(error), "said": first, "code": code or "", "message": message or "", "funds": refused_for_funds(error),
            "order": failure(placed), "order_funds": refused_for_funds(placed),
        }


@answers(SAXO, "unnamed", count=60)
def unnamed(draw, count):
    """An answer to an order that Saxo carried out: its id, or the error made of an answer that names none."""
    from src.trade.async_services import AsyncOrderService
    from src.trade.exceptions import OrderPlacementError, refused_for_funds

    class Answering:
        async def request(self, _):
            return json.loads(body)

    ids = ("5001", "5002", "", None, 0, 77)
    service = AsyncOrderService(Answering(), "an account", "a client")
    for _ in range(count):
        answer = {}
        if draw.random() < 0.6:
            answer["OrderId"] = draw.choice(ids)
        if draw.random() < 0.6:
            answer["Orders"] = draw.choice((None, [], [{}], [{"OrderId": draw.choice(ids)}, {"OrderId": draw.choice(ids)}]))
        if draw.random() < 0.3:
            answer["ErrorInfo"] = {"ErrorCode": draw.choice(CODES), "Message": draw.choice(WORDS)}
        body = json.dumps(answer) if draw.random() < 0.95 else "null"
        case = {"answer": body, "market": "", "stop": "", "market_error": "", "stop_error": "", "funds": False}
        try:
            case["market"] = str(asyncio.run(service.place_market_order(211, "MiniFuture", 3, "Buy"))["OrderId"])
        except OrderPlacementError as error:
            case["market_error"], case["funds"] = failure(error), refused_for_funds(error)
        try:
            case["stop"] = str(asyncio.run(service.place_related_stop_order("7", 211, "MiniFuture", 3, 4.5, "StopIfTraded")))
        except OrderPlacementError as error:
            case["stop_error"] = failure(error)
        yield case


# ── Its limits ────────────────────────────────────────────────────

NUMBERS = ("0", "1", "2", "9", "10", "11", "55", "119", "-1", " 3 ", "+4", "0060", "many", "", "1.5", "2 s")


def limits_said(draw, often=0.5) -> dict:
    """Some of the headers Saxo's gateway says its limits in."""
    return {
        f"X-RateLimit-{limit}-{what}": draw.choice(NUMBERS if draw.random() < 0.15 else NUMBERS[:8])
        for limit in ("SessionOrders", "Session", "AppDay") for what in ("Remaining", "Reset", "Limit") if draw.random() < often
    }


@answers(SAXO, "waits", count=400)
def waits(draw, count):
    """How long a request refused for a limit is waited for, if it is worth it."""
    import httpx
    from src.saxo_openapi.async_client import wait_after_refusal

    for _ in range(count):
        headers, ordering = limits_said(draw), draw.random() < 0.5
        yield {"headers": headers, "ordering": ordering, "want": wait_after_refusal(httpx.Headers(headers), ordering)}


@answers(SAXO, "ordering", count=150)
def ordering(draw, count):
    """Which requests Saxo counts against its order a second."""
    from src.saxo_openapi.async_client import is_order_request

    ends = ("", "/", "/precheck", "/precheck/", "/5001", "/5001,5002", "/5001/", "/5001/6", "/prechecks", "/multileg")
    for _ in range(count):
        method = draw.choice(("GET", "POST", "PATCH", "DELETE", "PUT"))
        path = draw.choice(("openapi/trade/", "openapi/port/", "x/openapi/trade/")) + draw.choice(("v1", "v2", "v3")) + "/orders" + draw.choice(ends)
        yield {"method": method, "path": path, "want": is_order_request(method, path)}


@answers(SAXO, "phrases", count=1)
def phrases(draw, count):
    """What HTTP's statuses are called where the answer does not say it, as HTTP/2's do not."""
    import httpx

    yield {"want": {str(code): httpx.codes.get_reason_phrase(code) for code in range(100, 600)}}


A_KEY = ("AbC|dE==", "a+b/c==", "x1Y2", "clé", "")


@answers(SAXO, "queries", count=300)
def queries(draw, count):
    """A query as httpx writes it: the names and values of the question, in order."""
    import httpx

    values = (*A_KEY, "PositionBase,PositionView", "Nasdaq 100", "a&b=c#d?e%20", "~-._!*'()", "é€😀", 50, 0, -3, 2.0, 0.5, True, False, None)
    for _ in range(count):
        params = {name: draw.choice(values) for name in draw.sample(("$top", "$skip", "AccountKey", "Field Groups", "Uics", "é"), draw.randint(0, 6))}
        yield {"params": json.dumps(params), "want": httpx.Request("GET", "https://a.example/p", params=params).url.query.decode()}


# ── Its orders ────────────────────────────────────────────────────


@answers(SAXO, "orders", count=120)
def orders(draw, count):
    """The body of each order WATA sends: at the market, the sale of a position, the stop that rests on one."""
    from src.trade.async_services import AsyncOrderService, AsyncPerformanceMonitor

    left = []

    class Answering:
        async def request(self, endpoint):
            left.append((endpoint.method, str(endpoint), json.dumps(endpoint.data)))
            return {"OrderId": "1"}

    for _ in range(count):
        left.clear()
        key, uic = draw.choice(A_KEY), draw.randint(1, 60_000_000)
        kind = draw.choice(("WarrantKnockOut", "WarrantOpenEndKnockOut", "MiniFuture"))
        amount = draw.choice((1, 3, 250, -4, 0, 12.0, -7.5, 1_000_000))
        side, stop = draw.choice(("Buy", "Sell")), draw.choice((5.07, 4.0, 0.001, 12.345, 100.0))
        stop_type = draw.choice(("StopIfTraded", "Stop", "StopIfBid"))
        service = AsyncOrderService(Answering(), key, "a client")
        asyncio.run(service.place_market_order(uic, kind, amount, side))
        base = {"Uic": uic, "AssetType": kind, "Amount": amount}
        for field in draw.sample(sorted(base), draw.choice((0, 0, 0, 0, 1))):
            del base[field]
        monitor = AsyncPerformanceMonitor.__new__(AsyncPerformanceMonitor)
        monitor.order_service, monitor.order_tracker = service, None
        try:
            asyncio.run(monitor._send_close_order({"PositionBase": base}))
            refused = ""
        except Exception as error:
            refused = failure(error)
            left.append(("", "", ""))
        asyncio.run(service.place_related_stop_order("p-7", uic, kind, amount, stop, stop_type))
        (method, path, market), (_, _, sale), (_, _, resting) = left
        yield {
            "key": key, "uic": uic, "kind": kind, "amount": str(amount), "side": side, "stop": stop, "stop_type": stop_type, "position": json.dumps({"PositionBase": base}),
            "method": method, "path": path, "market": market, "sale": sale, "refused": refused, "resting": resting,
        }


# ── What the account holds ────────────────────────────────────────

ODD_ROWS = (None, "a", 3, [], ["a"], {})


def a_figure(draw, values=(1, 25, 5.07, 0, -3, 12.0)):
    return draw.choice(values) if draw.random() < 0.9 else draw.choice((None, 0.0))


def a_position(draw, name="7"):
    """A position as Saxo lists it, most of the time whole."""
    def some(fields, share=0.95):
        return {key: value for key, value in fields.items() if draw.random() < share}

    base = some({
        "Amount": a_figure(draw), "OpenPrice": a_figure(draw), "ExecutionTimeOpen": "2026-11-03T14:31:07.120000Z",
        "SourceOrderId": draw.choice(("5001", "5002", "", None)), "Status": draw.choice(("Open", "Open", "Closing", "Closed", "PartiallyClosed")),
        "CanBeClosed": draw.choice((True, True, False, None, 1)), "Uic": draw.randint(1, 60_000_000), "AssetType": "WarrantKnockOut",
        "RelatedOpenOrders": draw.choice((None, [], [{"OrderId": "61"}], [{"OrderId": "61"}, {"OrderId": ""}, {}, {"OrderId": "62"}])),
    })
    position = some({"PositionBase": base, "PositionView": some({"Bid": a_figure(draw), "Ask": a_figure(draw)}),
                     "DisplayAndFormat": some({"Description": "A turbo 24000", "Symbol": draw.choice(("ABC:xpar", "")), "Currency": "EUR"})}, 0.97)
    return {"PositionId": name, **position}


@answers(SAXO, "positions", count=250)
def positions(draw, count):
    """A position as the services read it."""
    from src.trade.async_services import CLOSED_POSITION_STATUSES, lost_position_row

    for _ in range(count):
        raw = a_position(draw, draw.choice(("7", "8001", "")))
        base, view = raw.get("PositionBase", {}), raw.get("PositionView", {})
        row = lost_position_row(raw, "long")
        yield {
            "raw": json.dumps(raw), "id": raw["PositionId"], "order": row["order_id"] or "", "opened": row["execution_time_open"] or "",
            "amount": str(base.get("Amount")), "price": str(base.get("OpenPrice")), "bid": str(view.get("Bid")), "ask": str(view.get("Ask")),
            "sold": base.get("Status") in CLOSED_POSITION_STATUSES, "can_be_closed": bool(base.get("CanBeClosed", False)), "resting": row["related_order_id"],
            "name": row["instrument_name"], "symbol": row["instrument_symbol"], "currency": row["instrument_currency"], "uic": row["instrument_uic"],
        }


@answers(SAXO, "lists", count=300)
def lists(draw, count):
    """
    The rows of an answer, or why it cannot be read: an odd one is never taken for an empty one. An odd Data comes with a
    count here: without one, get_open_positions says it has no len().
    """
    from src.trade.async_services import AsyncPositionService

    class Answering:
        async def request(self, _):
            return json.loads(body)

    async def positions_of(service):
        return [row.get("PositionId") for row in (await service.get_open_positions()).get("Data", [])]

    async def closed_of(service):
        return [row.get("PositionId") for row in (await service.get_closed_positions(top=50)).get("Data", [])]

    async def orders_of(service):
        return [row.get("PositionId") for row in await service.get_open_orders()]

    service = AsyncPositionService(Answering(), None, Settings(), "an account", "a client")
    for _ in range(count):
        rows = [{"PositionId": draw.choice(("7", "8", "9"))} if draw.random() < 0.93 else draw.choice(ODD_ROWS) for _ in range(draw.randint(0, 3))]
        body = draw.choice(({"Data": rows}, {"Data": rows}, {"Data": rows, "__count": len(rows)}, {}, None, [], "", 0, {"Data": draw.choice((*ODD_ROWS, 0, "")), "__count": 1}, {"__count": 0}, rows, "a text"))
        body = json.dumps(body)
        case = {"body": body}
        for name, ask in (("positions", positions_of), ("closed", closed_of), ("orders", orders_of)):
            try:
                case[name], case[f"{name}_error"] = [identifier or "" for identifier in asyncio.run(ask(service))], ""
            except Exception as error:
                case[name], case[f"{name}_error"] = None, failure(error)
        yield case


@answers(SAXO, "balances", count=80)
def balances(draw, count):
    """The spending power and the total value of a balance, or why there is none."""
    from src.trade.async_services import AsyncPositionService

    class Answering:
        async def request(self, _):
            return json.loads(body)

    service = AsyncPositionService(Answering(), None, Settings(), "an account", "a client")
    for _ in range(count):
        body = {key: draw.choice((1000, 21.82, 0, -3.5, 1e6)) for key in ("SpendingPower", "TotalValue", "Currency") if draw.random() < 0.8}
        body = json.dumps(draw.choice((body, body, body, None)))
        yield {"body": body, "power": 0.0, "value": 0.0, **{
            name: answer for field, ask in (("power", service.get_spending_power), ("value", service.get_current_account_balance))
            for name, answer in balance(field, ask).items()
        }}


def balance(name, ask):
    try:
        return {name: asyncio.run(ask()), f"{name}_error": ""}
    except Exception as error:
        return {name: 0.0, f"{name}_error": failure(error)}


@answers(SAXO, "quotes", count=250)
def quotes(draw, count):
    """What a row of quotes says a turbo costs, as the trader's own filters read it."""
    from src.trade.async_services import delayed_minutes, filter_items_with_valid_bid, filter_tradable_market_items, spread_percent

    for _ in range(count):
        quote = {key: draw.choice(values) for key, values in (
            ("Bid", (5.07, 4, 0, 0.0)), ("Ask", (5.09, 4, 0, 0.0)), ("PriceTypeAsk", ("Tradable", "Indicative", "NoMarket", None)),
            ("PriceTypeBid", ("Tradable", "Indicative", "OldIndicative", "NoMarket")), ("MarketState", ("Open", "Closed", "Unknown", None)),
            ("DelayedByMinutes", (0, 15, None, 0.5, 1.9, -3, True, "15")),
        ) if draw.random() < 0.8}
        row = {"Uic": 211, "Quote": draw.choice((quote, quote, quote, quote, {}, None))} if draw.random() < 0.95 else {"Uic": 211}
        quote = row.get("Quote") or {}
        yield {
            "row": json.dumps(row), "bid": bool(filter_items_with_valid_bid([row])), "open": bool(filter_tradable_market_items([{"Quote": quote}])),
            "delay": delayed_minutes(quote), "spread": spread_percent(quote),
        }


# ── A service's requests, one after the other ─────────────────────


class Hurried(asyncio.SelectorEventLoop):
    """An event loop whose clock goes straight to the next thing to do: an hour of waits takes no time."""

    BEGUN = 86400.0  # a machine is up for a while when a service starts

    def __init__(self):
        super().__init__()
        self.now = self.BEGUN

    def time(self):
        return self.now

    def _run_once(self):
        waiting = [timer for timer in self._scheduled if not timer.cancelled()]
        if waiting and not self._ready:
            self.now = max(self.now, min(timer.when() for timer in waiting))
        super()._run_once()


@contextlib.contextmanager
def replaced(*what):
    """These attributes for a while: (object, name, value)."""
    before = [(owner, name, getattr(owner, name)) for owner, name, _ in what]
    for owner, name, value in what:
        setattr(owner, name, value)
    try:
        yield
    finally:
        for owner, name, value in before:
            setattr(owner, name, value)


ACCOUNT, CLIENT = "AbC|dE==", "cL+k/=="
SEARCH = {"$top": 200, "AccountKey": ACCOUNT, "ExchangeId": "CATS_SAXO", "Keywords": "long", "IncludeNonTradable": False, "UnderlyingUics": "4910",
          "AssetTypes": "WarrantKnockOut,WarrantOpenEndKnockOut,MiniFuture,WarrantDoubleKnockOut"}
PRICED = {"$top": 2, "AccountKey": ACCOUNT, "ExchangeId": "CATS_SAXO", "FieldGroups": "Quote", "Uics": "211,212", "AssetType": "MiniFuture"}
WATCHED = {"Arguments": {"AccountKey": ACCOUNT, "AssetType": "MiniFuture", "FieldGroups": ["Quote"], "Uics": "211,212"}, "ContextId": "ctx-1",
           "ReferenceId": "wl-us100-l-1", "RefreshRate": 1000, "Format": "application/json"}


def the_calls():
    """What the services ask of Saxo, by name: the status that says it was done, how it is asked, and what is made of its answer."""
    import src.saxo_openapi.endpoints.portfolio as pf
    import src.saxo_openapi.endpoints.referencedata as rd
    import src.saxo_openapi.endpoints.rootservices as rs
    import src.saxo_openapi.endpoints.trading as tr
    from src.trader import get_account_info_async

    written = json.dumps

    def raw(status, made, read=written):
        async def ask(services):
            return read(await services["client"].request(made()))
        return status, ask

    def of(status, service, name, *arguments, read=written):
        async def ask(services):
            return read(await getattr(services[service], name)(*arguments))
        return status, ask

    async def account(services):
        return written(list(await get_account_info_async(services["client"])))

    async def cancel(services):
        _, error = await services["orders"].cancel_order_with_reason("5001,5002")
        return error or ""

    def data(answer):
        return written((answer or {}).get("Data") or [])

    return {
        "account": (200, account),
        "positions": of(200, "positions", "get_open_positions", read=lambda answer: written(answer.get("Data", []))),
        "closed": of(200, "positions", "get_closed_positions", 55, 10, read=lambda answer: written(answer.get("Data", []))),
        "working": of(200, "positions", "get_open_orders", read=lambda rows: written([[row["OrderId"], row["BuySell"], row["Uic"]] for row in rows])),
        "power": of(200, "positions", "get_spending_power"),
        "value": of(200, "positions", "get_current_account_balance"),
        "session": raw(200, rs.sessions.GetSessionCapabilities, lambda answer: written([(answer or {}).get("TradeLevel") or "", (answer or {}).get("DataLevel") or ""])),
        "full": raw(202, lambda: rs.sessions.PatchSessionCapabilities({"TradeLevel": "FullTradingAndChat"})),
        "search": raw(200, lambda: rd.instruments.Instruments(params=SEARCH), data),
        "quotes": raw(200, lambda: tr.infoprices.InfoPrices(params=PRICED), data),
        "details": raw(200, lambda: rd.instruments.InstrumentDetails(Uic=211, AssetType="MiniFuture", params={"AccountKey": ACCOUNT})),
        "several": raw(200, lambda: rd.instruments.InstrumentsDetails(params={"Uics": "211,212", "AccountKey": ACCOUNT}), data),
        "market": of(200, "orders", "place_market_order", 211, "MiniFuture", 25, "Buy", read=lambda answer: str(answer["OrderId"])),
        "sale": of(200, "orders", "place_market_order", 211, "MiniFuture", -25, "Sell", read=lambda answer: str(answer["OrderId"])),
        "stop": of(200, "orders", "place_related_stop_order", "7", 211, "MiniFuture", 25, 4.07, "StopIfTraded", read=str),
        "cancel": (200, cancel),
        "watch positions": raw(201, lambda: pf.positions.PositionListSubscription(WATCHED)),
        "watch quotes": raw(201, lambda: tr.infoprices.CreateInfoPriceSubscription(WATCHED)),
        "watch prices": raw(201, lambda: tr.prices.CreatePriceSubscription(WATCHED)),
        "leave position": raw(202, lambda: pf.positions.PositionSubscriptionRemove(ContextId="ctx-1", ReferenceId="pos-1")),
        "leave positions": raw(202, lambda: pf.positions.PositionSubscriptionRemoveMultiple(ContextId="ctx-1")),
        "leave quote": raw(202, lambda: tr.infoprices.RemoveInfoPriceSubscriptionById(ContextId="ctx-1", ReferenceId="wl-us 100-é")),
        "leave quotes": raw(202, lambda: tr.infoprices.RemoveInfoPriceSubscriptionsByTag(ContextId="ctx-1")),
        "leave price": raw(202, lambda: tr.prices.PriceSubscriptionRemove(ContextId="ctx-1", ReferenceId="px-211")),
    }


ORDERS = ("market", "sale", "stop", "cancel")
GOOD = {
    "account": {"Data": [{"AccountId": "1/2EUR", "AccountKey": ACCOUNT, "ClientId": "12", "ClientKey": CLIENT}]},
    "working": {"Data": [{"OrderId": "61", "BuySell": "Sell", "Uic": 211}, {"OrderId": "62", "BuySell": "Buy", "Uic": 212}]},
    "power": {"SpendingPower": 1021.82, "TotalValue": 1500}, "value": {"SpendingPower": 21, "TotalValue": 1500.5},
    "session": {"TradeLevel": "OrdersOnly", "DataLevel": "Standard"}, "details": {"Uic": 211, "SupportedOrderTypes": ["Market", "StopIfTraded"], "TickSize": 0.01},
    "market": {"OrderId": "5001"}, "sale": {"OrderId": "5002"}, "stop": {"Orders": [{"OrderId": "5003"}]}, "cancel": {"Orders": [{"OrderId": "5001"}]},
    "watch positions": {"ContextId": "ctx-1", "ReferenceId": "pos-1", "Snapshot": {"Data": []}, "State": "Active"},
}
ROWS = {"Data": [{"PositionId": "7", "Uic": 211, "Bid": 5.07}, {"PositionId": "8", "Uic": 212, "Name": "é"}]}


def an_answer(draw, call, status, takes, refused=False):
    """What Saxo's gateway answers: a status, headers, a body and when, or how it does not."""
    luck = draw.random()
    headers = {f"X-RateLimit-Session-{what}": value for what, value in (("Remaining", draw.choice(NUMBERS[2:8])), ("Reset", draw.choice(NUMBERS[:7]))) if draw.random() < 0.8}
    if draw.random() < 0.01:
        headers["X-RateLimit-Session-Remaining"] = "many"
    if refused or luck < 0.12:
        body = a_refusal(draw) if draw.random() < 0.6 else ""
        return {"status": 429, "headers": limits_said(draw, 0.4), "body": body, "takes": takes}
    body = "" if status == 202 else json.dumps(GOOD.get(call, ROWS), ensure_ascii=draw.random() < 0.5)
    if luck < 0.22:
        return {"status": draw.choice((400, 401, 403, 404, 409, 500, 503)), "headers": headers, "body": a_refusal(draw), "takes": takes}
    if luck < 0.27:
        other = draw.choice((200, 201, 202, 204, 302))
        return {"status": other, "headers": headers, "body": "" if other == 204 else draw.choice((body, "", "hello", "{", "null", "\ufeff{}")), "takes": takes}
    if luck < 0.32:
        return {"status": 0, "headers": {}, "body": draw.choice(("closed", "silent")), "takes": takes}
    return {"status": status, "headers": headers, "body": body, "takes": takes}


TAKES = (13, 170, 410, 770, 2900)


@answers(SAXO, "exchanges", count=28)
def exchanges(draw, count):
    """
    What a service asks of Saxo over some minutes, alone or several times at once, with the answers it gets: what leaves
    and when, what becomes of each, what the log says, and when the login is asked for its token. Moments are in
    milliseconds.
    """
    import types

    import httpx
    from src.saxo_openapi import async_client
    from src.trade import async_services, order_tracker

    calls = the_calls()

    for _ in range(count):
        steps, at = [], 0.0
        for _ in range(draw.randint(1, 5)):
            call = draw.choice(sorted(calls)) if draw.random() < 0.6 else draw.choice(ORDERS)
            times = draw.choice((1, 1, 1, 2, 3, 4))
            steps.append({"after": draw.choice((0, 0, 300, 1200, 4400, 6000, 61000)), "call": call, "times": times, "answers": [
                an_answer(draw, call, calls[call][0], TAKES[i % len(TAKES)] + i, draw.random() < 0.1) for i in range(2 * times)]})
        tokens = [{"token": "first", "since": 0}]
        while draw.random() < 0.5:
            tokens.append({"token": draw.choice(("second", "third", "!Failed to renew token")), "since": tokens[-1]["since"] + draw.choice((1000, 5500, 20000))})
        environment = draw.choice(("live", "live", "simulation"))
        loop, heard, asked, script, ids = Hurried(), [], [], [], iter(f"id-{n}" for n in range(1, 100))

        def now():
            return round((loop.time() - Hurried.BEGUN) * 1000)

        async def answer(request):
            given = script.pop(0)
            heard.append({
                "at": now(), "request": f"{request.method} {request.url.raw_path.decode()} {request.headers['authorization']} {request.content.decode()}".strip(),
                "id": request.headers.get("x-request-id", ""),
            })
            if given["body"] == "silent" and not given["status"]:
                await asyncio.sleep(30)
                raise httpx.ReadTimeout("")
            await asyncio.sleep(given["takes"] / 1000)
            if not given["status"]:
                raise httpx.RemoteProtocolError("Server disconnected without sending a response.")
            return httpx.Response(given["status"], headers=given["headers"], content=given["body"].encode())

        def client_of(http2, **options):
            return httpx.AsyncClient(transport=httpx.MockTransport(answer), **options)

        def token():
            asked.append(now())
            given = [one["token"] for one in tokens if one["since"] <= now()][-1]
            if given.startswith("!"):
                raise Exception(given[1:])
            return given

        def paced(self, spacing=async_client.ORDER_SPACING_SECONDS, clock=None, made=async_client.OrderPacer.__init__):
            made(self, spacing, loop.time)

        async def at_once(function):
            return function()

        async def one(call):
            try:
                return "", await calls[call][1](services)
            except Exception as error:
                return failure(error), ""

        async def told():
            results = []
            for step in steps:
                await asyncio.sleep(step["after"] / 1000)
                script[:] = step["answers"]
                results.append(await asyncio.gather(*(one(step["call"]) for _ in range(step["times"]))))
            await services["client"].close()
            return results

        stand_in = types.SimpleNamespace(AsyncClient=client_of, Timeout=httpx.Timeout, Limits=httpx.Limits, RequestError=httpx.RequestError)
        client = async_services.AsyncSaxoApiClient(Settings(environment), types.SimpleNamespace(get_token=token))
        orders = async_services.AsyncOrderService(client, ACCOUNT, CLIENT)
        services = {"client": client, "orders": orders, "positions": async_services.AsyncPositionService(client, orders, Settings(), ACCOUNT, CLIENT)}
        with lines_of(FACADE, WIRE) as said, replaced(
            (async_client, "httpx", stand_in), (async_client.OrderPacer, "__init__", paced), (async_services, "time", types.SimpleNamespace(monotonic=loop.time)),
            (asyncio, "to_thread", at_once), (order_tracker, "uuid", types.SimpleNamespace(uuid4=lambda: next(ids))),
        ):
            try:
                results = loop.run_until_complete(told())
            finally:
                loop.close()
        yield {
            "environment": environment, "tokens": tokens, "steps": steps, "heard": heard, "asked": asked,
            "results": [[list(result) for result in step] for step in results],
            "said": [text for text in said if f" {WIRE} " in text or any(of in text for of in OF_THE_FACADE)],
        }
