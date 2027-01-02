"""
A stand-in for Saxo, as WATA uses it: its login server, the gateway of its REST API and its streaming connections, on one
port of this machine, under the paths they have at Saxo's. One account, the turbos a test gives it, what is ordered there,
what is held.

A program is led to it by ``WATA_TEST_SAXO`` (``environment``) when it is built with the tag ``conformance``: as it is shipped, it
does not read it.
"""

import base64
import dataclasses
import datetime
import hashlib
import itertools
import json
import socket
import struct
import threading
import time
import urllib.parse

from conformance.fakes.scripted import Answer, Asked, Scripted

KEY, SECRET = "made-up-app-key", "made-up/app+secret"
ACCOUNT, CLIENT = "AbC|dE==", "cL+k/=="  # an address has to escape them
CONNECT, AUTHORIZE = "/oapi/streaming/ws/connect", "/oapi/streaming/ws/authorize"


def refused(code: str, message: str, status: int = 400) -> Answer:
    """A refusal of the gateway's, as an order gets one."""
    return Answer(status, {"ErrorInfo": {"ErrorCode": code, "Message": message}})


def limited(limit: str, reset: float, **others) -> Answer:
    """One request too many for a limit: Session, SessionOrders, AppDay..."""
    return Answer(429, "", headers={f"X-RateLimit-{limit}-Limit": "1", f"X-RateLimit-{limit}-Remaining": "0", f"X-RateLimit-{limit}-Reset": str(reset), **others})


@dataclasses.dataclass
class Turbo:
    uic: int
    side: str  # Long or Short
    level: float
    bid: float
    ask: float
    kind: str = "MiniFuture"
    underlying: int = 4910
    volume: float | None = None  # its day's

    @property
    def shown(self) -> dict:
        return {"Currency": "EUR", "Decimals": 2, "Description": f"NASDAQ100 MINI {self.side} {self.level:g} SG", "Format": "Normal", "Symbol": f"T{self.uic}:xpar"}

    @property
    def quote(self) -> dict:
        return {"Ask": self.ask, "Bid": self.bid, "DelayedByMinutes": 0, "ErrorCode": "None", "MarketState": "Open", "Mid": round((self.ask + self.bid) / 2, 4),
                "PriceTypeAsk": "Indicative", "PriceTypeBid": "Indicative"}

    @property
    def priced(self) -> dict:
        return {"AssetType": self.kind, "DisplayAndFormat": self.shown, "LastUpdated": now(), "PriceSource": "SG", "Quote": self.quote, "Uic": self.uic}

    def told(self, groups) -> dict:
        """What is told of it when these are asked for (FieldGroups)."""
        more = {"Commissions": {"CostBuy": 2.5, "CostSell": 2.5}, "InstrumentPriceDetails": {"IsMarketOpen": True},
                "PriceInfoDetails": {} if self.volume is None else {"Volume": self.volume}}
        return self.priced | {name: more[name] for name in groups if name in more}

    @property
    def found(self) -> dict:
        return {"AssetType": self.kind, "CurrencyCode": "EUR", "Description": self.shown["Description"], "ExchangeId": "CATS_SAXO", "Identifier": self.uic,
                "SummaryType": "Instrument", "Symbol": self.shown["Symbol"], "TradableAs": [self.kind]}


def now() -> str:
    return datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%S.%fZ")


# ── The streaming connections ─────────────────────────────────────


def said(number: int, reference: str, payload: bytes) -> bytes:
    """A message of Saxo's, as a frame holds it, alone or with others after it."""
    name = reference.encode()
    return struct.pack("<Q", number) + b"\0\0" + bytes([len(name)]) + name + b"\0" + struct.pack("<i", len(payload)) + payload


def frame(kind: int, data: bytes, last: bool = True) -> bytes:
    """A frame of a WebSocket's server."""
    size = bytes([len(data)]) if len(data) < 126 else b"\x7e" + struct.pack(">H", len(data)) if len(data) < 65536 else b"\x7f" + struct.pack(">Q", len(data))
    return bytes([(0x80 if last else 0) | kind]) + size + data


class Feed:
    """What is sent under a context: its subscriptions, by their references, and its connection while there is one."""

    def __init__(self):
        self.about: dict[str, tuple[str, dict]] = {}  # positions, infoprices or prices, and what was asked of them
        self.said: list[bytes] = []  # each message, kept for a connection that comes back
        self.line: socket.socket | None = None
        self.told = time.monotonic()

    def write(self, data: bytes) -> None:
        try:
            if self.line is not None:
                self.line.sendall(data)
        except OSError:  # it is gone, which its reader finds out
            pass

    def tell(self, *messages: tuple[str, object], pieces: int = 1) -> None:
        """Messages in one frame, each a reference and what is said of it; the frame cut in ``pieces``."""
        frames = b""
        for reference, payload in messages:
            self.said.append(said(len(self.said) + 1, reference, payload if isinstance(payload, bytes) else json.dumps(payload).encode()))
            frames += self.said[-1]
        size = -(-len(frames) // pieces)
        for i in range(pieces):
            self.write(frame(0 if i else 2, frames[i * size:(i + 1) * size], i == pieces - 1))
        self.told = time.monotonic()


class Saxo(Scripted):
    """
    ``with Saxo([Turbo(211, "Long", 23000, 5.00, 5.02)]) as saxo``. Unless a test says otherwise (``answers``), an order is
    filled at once at the quote, and what follows from it is told on the streams.
    """

    def __init__(self, turbos=(), cash: float = 1000.0, port: int = 0):
        super().__init__(self._as_saxo_does, port=port)
        self.turbos = {turbo.uic: turbo for turbo in turbos}
        self.cash, self.level = cash, "OrdersOnly"
        self.positions: dict[str, dict] = {}
        self.closed: list[dict] = []
        self.charts: dict[int, list[dict]] = {}  # the minutes of the past it has of a turbo, oldest first
        self.resting: dict[str, dict] = {}  # the orders that are not filled yet
        self.filling = True  # an order is filled at once; otherwise once ``fills`` says so
        self.lasts = 1200  # how long the token of the requests is good for, once given
        self.feeds: dict[str, Feed] = {}
        self._taken: list[tuple[float, str, dict]] = []  # the orders: when, under which name, what
        self._grants: set[str] = set()  # the codes and the refresh tokens not used yet
        self._access: dict[str, float] = {}
        self._numbers, self._lock = itertools.count(5001), threading.RLock()

    def __enter__(self):
        threading.Thread(target=self._beat, daemon=True).start()
        return super().__enter__()

    def __exit__(self, *_):
        self.drops()
        super().__exit__()

    @property
    def environment(self) -> dict[str, str]:
        return {"WATA_TEST_SAXO": self.address}

    # ── what a test does ──

    def answers(self, name: str, *answers) -> None:
        """What the next requests are answered that begin with ``name``: "POST /openapi/trade/v2/orders"."""
        super().answers(name, *answers)

    def of(self, name: str) -> list[Asked]:
        """The requests that begin with ``name``."""
        return [request for request in self.asked if _named(request).startswith(name)]

    def login(self, lasts: float | None = None) -> dict:
        """Tokens, as Saxo gives them: one for the requests, and one to have others with, good for one use."""
        with self._lock:
            number, lasts = next(self._numbers), self.lasts if lasts is None else lasts
            self._access[f"access-{number}"] = time.monotonic() + lasts
            self._grants.add(f"refresh-{number}")
        return {"access_token": f"access-{number}", "token_type": "Bearer", "expires_in": lasts, "refresh_token": f"refresh-{number}",
                "refresh_token_expires_in": 2 * lasts, "base_uri": None}

    def code(self) -> str:
        """The code of a login the operator just made."""
        code = f"code-{next(self._numbers)}"
        self._grants.add(code)
        return code

    def quotes(self, uic: int, bid: float, ask: float) -> None:
        """A turbo's new quote, told to whoever follows it or holds it."""
        with self._lock:
            turbo = self.turbos[uic]
            turbo.bid, turbo.ask = bid, ask
            for feed in self.feeds.values():
                for reference, (what, asked) in feed.about.items():
                    if what == "infoprices" and str(uic) in str(asked["Uics"]).split(","):
                        feed.tell((reference, {"Data": [{"LastUpdated": now(), "Quote": {"Ask": ask, "Bid": bid}, "Uic": uic}]}))
                    if what == "prices" and asked["Uic"] == uic:
                        feed.tell((reference, {"LastUpdated": now(), "Quote": {"Ask": ask, "Bid": bid}}))
            moved = [position for position in self.positions.values() if position["PositionBase"]["Uic"] == uic]
            for position in moved:
                position["PositionView"].update(self._view(turbo, position))
            self._tell_positions([{"PositionId": one["PositionId"], "PositionView": one["PositionView"]} for one in moved])

    def fills(self, order: str) -> None:
        """An order that rested is filled, at the quote."""
        with self._lock:
            self._fill(order, self.resting.pop(order))

    def sells(self, position: str) -> None:
        """Saxo sells a position by itself, as when its turbo is knocked out."""
        with self._lock:
            held = self.positions[position]
            self._sell(held, self.turbos[held["PositionBase"]["Uic"]].bid)

    def tells(self, *messages: tuple[str, object], pieces: int = 1) -> None:
        """Messages of a test's own in one frame, on the stream that has the first one's reference, or on all."""
        with self._lock:
            for feed in self.feeds.values():
                if messages[0][0] in feed.about or messages[0][0].startswith("_"):
                    feed.tell(*messages, pieces=pieces)

    def references(self, what: str) -> list[str]:
        """Those of the subscriptions to positions, infoprices or prices, in the order they were asked."""
        return [reference for feed in self.feeds.values() for reference, (kind, _) in feed.about.items() if kind == what]

    def connected(self) -> int:
        """How many streams have a connection."""
        return sum(feed.line is not None for feed in self.feeds.values())

    def drops(self, code: int | None = None, reason: str = "") -> None:
        """Every streaming connection is lost: without a word, or closed with a code."""
        with self._lock:
            for feed in self.feeds.values():
                line, feed.line = feed.line, None
                if line is not None:
                    try:
                        if code is not None:
                            line.sendall(frame(8, struct.pack(">H", code) + reason.encode()))
                        else:
                            line.shutdown(socket.SHUT_RDWR)
                    except OSError:
                        pass

    # ── what Saxo does ──

    def _answer(self, request: Asked):
        self.asked.append(request)
        for name, waiting in list(self._next.items()):
            if waiting and _named(request).startswith(name):
                return waiting.popleft()
        return self._usual(request)

    def _as_saxo_does(self, request: Asked) -> Answer | None:
        at = urllib.parse.urlsplit(_named(request).partition(" ")[2])
        query = dict(urllib.parse.parse_qsl(at.query))
        if at.path == "/token":
            return self._log_in(dict(urllib.parse.parse_qsl(request.body.decode())))
        token = query.get("authorization") if at.path == CONNECT else request.headers.get("authorization")
        if self._access.get((token or "").partition(" ")[2], 0) < time.monotonic():
            return Answer(401)
        if at.path == CONNECT:
            return None  # _carry's
        with self._lock:
            match request.method, *at.path.strip("/").split("/"):
                case "PUT", "oapi", "streaming", "ws", "authorize":
                    return Answer(202 if query.get("contextid") in self.feeds else 404)
                case "GET", "openapi", "root", "v1", "sessions", "capabilities":
                    return Answer(200, {"AuthenticationLevel": "Authenticated", "DataLevel": "Premium", "TradeLevel": self.level})
                case "PATCH", "openapi", "root", "v1", "sessions", "capabilities":
                    self.level = request.json["TradeLevel"]
                    return Answer(202)
                case "GET", "openapi", "port", "v1", "accounts", "me":
                    return _listed([{"AccountId": "1/2EUR", "AccountKey": ACCOUNT, "Active": True, "ClientId": "12", "ClientKey": CLIENT, "Currency": "EUR"}])
                case "GET", "openapi", "port", "v1", "balances":
                    held = sum(one["PositionBase"]["Amount"] * one["PositionView"]["Bid"] for one in self.positions.values())
                    return Answer(200, {"CashBalance": round(self.cash, 2), "Currency": "EUR", "SpendingPower": round(self.cash, 2), "TotalValue": round(self.cash + held, 2)})
                case "GET", "openapi", "port", "v1", "positions", "me":
                    return _listed(list(self.positions.values()))
                case "GET", "openapi", "port", "v1", "closedpositions", "me":
                    first = int(query.get("$skip", 0))
                    return _listed(self.closed[::-1][first:first + int(query.get("$top", 100))])
                case "GET", "openapi", "port", "v1", "orders", "me":
                    return _listed([{"Amount": order["Amount"], "BuySell": order["BuySell"], "OrderId": number, "Status": "Working", "Uic": order["Uic"]}
                                    for number, order in self.resting.items()])
                case "GET", "openapi", "ref", "v1", "instruments":
                    # By its side and what it follows; whatever they are when the search does not say.
                    found = [turbo.found for turbo in self.turbos.values() if turbo.side.lower() in query.get("Keywords", turbo.side).lower() and
                             str(turbo.underlying) in query.get("UnderlyingUics", str(turbo.underlying)).split(",") and turbo.kind in query.get("AssetTypes", turbo.kind).split(",")]
                    return _listed(found[int(query.get("$skip", 0)):])
                case "GET", "openapi", "ref", "v1", "instruments", "details":
                    return _listed([self._detailed(turbo) for turbo in self._those(query["Uics"])])
                case "GET", "openapi", "ref", "v1", "instruments", "details", uic, _:
                    return Answer(200, self._detailed(self.turbos[int(uic)])) if int(uic) in self.turbos else Answer(404)
                case "GET", "openapi", "trade", "v1", "infoprices", "list":
                    return _listed([turbo.told(query.get("FieldGroups", "").split(",")) for turbo in self._those(query["Uics"])])
                case "GET", "openapi", "chart", "v3", "charts":
                    return self._chart(query)
                case "POST", "openapi", "trade", "v2", "orders":
                    return self._order(request)
                case "DELETE", "openapi", "trade", "v2", "orders", numbers:
                    return self._cancel(numbers.split(","))
                case "POST", "openapi", _, "v1", ("positions" | "infoprices" | "prices") as what, "subscriptions":
                    return self._subscribe(what, request.json)
                case "DELETE", "openapi", _, "v1", ("positions" | "infoprices" | "prices") as what, "subscriptions", context, *reference:
                    about = self.feeds.get(context, Feed()).about
                    for one in [one for one, (kind, _) in about.items() if kind == what and reference in ([], [one])]:
                        del about[one]
                    return Answer(202)
        return Answer(404)

    def _log_in(self, form: dict) -> Answer:
        if (form.get("client_id"), form.get("client_secret")) != (KEY, SECRET):
            return Answer(401, {"error": "invalid_client"})
        given = form.get("refresh_token" if form.get("grant_type") == "refresh_token" else "code", "")
        with self._lock:
            if given not in self._grants:  # used once, and no more
                return Answer(400, {"error": "invalid_grant", "error_description": f"{given} is not valid"})
            self._grants.remove(given)
            return Answer(201, self.login())

    def _those(self, uics: str) -> list[Turbo]:
        return [self.turbos[int(uic)] for uic in uics.split(",") if int(uic) in self.turbos]

    def _detailed(self, turbo: Turbo) -> dict:
        return {"AssetType": turbo.kind, "Description": turbo.shown["Description"], "SupportedOrderTypes": ["Market", "Limit", "StopIfTraded"], "TickSize": 0.01, "Uic": turbo.uic}

    def _chart(self, query: dict) -> Answer:
        """So many minutes of a turbo's past: until a moment or from it, that one included."""
        samples, count = self.charts.get(int(query["Uic"]), []), int(query["Count"])
        if query["Mode"] == "From":
            data = [one for one in samples if one["Time"] >= query["Time"]][:count]
        else:
            data = [one for one in samples if one["Time"] <= query["Time"]][-count:]
        first = {"FirstSampleTime": samples[0]["Time"]} if samples else {}
        return Answer(200, {"ChartInfo": {"Horizon": int(query["Horizon"]), **first}, "Data": data, "DataVersion": 1})

    def _order(self, request: Asked) -> Answer:
        order, at, name = request.json, time.monotonic(), request.headers.get("x-request-id", "")
        if self._taken and at - self._taken[-1][0] < 0.9:  # one a second, to the clock of this machine
            return limited("SessionOrders", 1)
        if any(at - then < 15 and (name, order) == (known, before) for then, known, before in self._taken):
            return refused("DuplicateRequest", "The same request was sent less than 15 seconds ago", 409)
        self._taken.append((at, name, order))
        several = [{**one, "PositionId": order["PositionId"]} for one in order["Orders"]] if "Orders" in order else [order]
        for one in several:
            if refusal := self._refusal(one):
                return refusal
        numbers = [str(next(self._numbers)) for _ in several]
        for number, one in zip(numbers, several):
            self.resting[number] = one
            if one["OrderType"] == "Market" and self.filling:
                self.fills(number)
        return Answer(200, {"Orders": [{"OrderId": number} for number in numbers]} if "Orders" in order else {"OrderId": numbers[0]})

    def _refusal(self, order: dict) -> Answer | None:
        turbo = self.turbos.get(order["Uic"])
        if turbo is None:
            return refused("InvalidUic", "Instrument not found")
        if order["BuySell"] == "Buy":
            return refused("InsufficientFunds", "Insufficient funds") if order["Amount"] * turbo.ask > self.cash else None
        if any(one["BuySell"] == "Sell" and one["Uic"] == order["Uic"] for one in self.resting.values()):
            return refused("SellOrdersAlreadyExistForOwnedContracts", "Sell orders already exist for the owned contracts")
        return None if self._owned(order) else refused("NotOwned", "The instrument is not owned")

    def _owned(self, order: dict) -> dict | None:
        return next((one for one in self.positions.values()
                     if (one["PositionBase"]["Uic"], one["PositionBase"]["Amount"]) == (order["Uic"], order["Amount"])), None)

    def _cancel(self, numbers: list[str]) -> Answer:
        cancelled = [{"OrderId": number} for number in numbers if self.resting.pop(number, None)]
        return Answer(200, {"Orders": cancelled}) if cancelled else refused("OrderNotFound", "Order not found", 404)

    def _fill(self, number: str, order: dict) -> None:
        turbo = self.turbos[order["Uic"]]
        if order["BuySell"] == "Sell":
            self._sell(self._owned(order), turbo.bid)
            return
        self.cash -= order["Amount"] * turbo.ask
        position = {
            "DisplayAndFormat": turbo.shown, "NetPositionId": f"{turbo.uic}__Share", "PositionId": str(next(self._numbers)),
            "PositionBase": {"AccountId": "1/2EUR", "Amount": order["Amount"], "AssetType": turbo.kind, "CanBeClosed": True, "ClientId": "12",
                             "ExecutionTimeOpen": now(), "OpenPrice": turbo.ask, "SourceOrderId": number, "Status": "Open", "Uic": turbo.uic},
        }
        position["PositionView"] = self._view(turbo, position)
        self.positions[position["PositionId"]] = position
        self._tell_positions([position])

    def _view(self, turbo: Turbo, position: dict) -> dict:
        base = position["PositionBase"]
        return {"Ask": turbo.ask, "Bid": turbo.bid, "CurrentPrice": turbo.bid, "MarketState": "Open", "ProfitLossOnTrade": round((turbo.bid - base["OpenPrice"]) * base["Amount"], 2)}

    def _sell(self, position: dict, price: float) -> None:
        base = position["PositionBase"]
        self.cash += base["Amount"] * price
        del self.positions[position["PositionId"]]
        self.closed.append({
            "ClosedPosition": {
                "AccountId": "1/2EUR", "Amount": base["Amount"], "AssetType": base["AssetType"], "BuyOrSell": "Buy", "ClosingPrice": price, "ExecutionTimeClose": now(),
                "ExecutionTimeOpen": base["ExecutionTimeOpen"], "OpenPrice": base["OpenPrice"], "OpeningPositionId": position["PositionId"],
                "ProfitLossOnTrade": round((price - base["OpenPrice"]) * base["Amount"], 2), "Uic": base["Uic"],
            },
            "ClosedPositionUniqueId": f"{position['PositionId']}-{next(self._numbers)}", "DisplayAndFormat": position["DisplayAndFormat"],
        })
        self._tell_positions([{"PositionId": position["PositionId"], "__meta_deleted": True}])

    # ── its streams ──

    def _subscribe(self, what: str, asked: dict) -> Answer:
        about = asked["Arguments"]
        self.feeds.setdefault(asked["ContextId"], Feed()).about[asked["ReferenceId"]] = (what, about)
        rows = list(self.positions.values()) if what == "positions" else [
            turbo.told(about.get("FieldGroups", ())) for turbo in self._those(str(about.get("Uics", about.get("Uic"))))]
        return Answer(201, {
            "ContextId": asked["ContextId"], "Format": "application/json", "InactivityTimeout": 30, "ReferenceId": asked["ReferenceId"], "RefreshRate": asked["RefreshRate"],
            "Snapshot": rows[0] if what == "prices" else {"__count": len(rows), "Data": rows}, "State": "Active",
        })

    def _tell_positions(self, rows: list[dict]) -> None:
        for feed in self.feeds.values() if rows else ():
            for reference, (what, _) in feed.about.items():
                if what == "positions":
                    feed.tell((reference, {"Data": rows}))

    def _carry(self, request: Asked, connection: socket.socket, read) -> None:
        accept = base64.b64encode(hashlib.sha1(request.headers["sec-websocket-key"].encode() + b"258EAFA5-E914-47DA-95CA-C5AB0DC85B11").digest()).decode()
        query = dict(urllib.parse.parse_qsl(urllib.parse.urlsplit(request.path).query))
        connection.sendall(f"HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: {accept}\r\n\r\n".encode())
        with self._lock:
            feed = self.feeds.setdefault(query["contextId"], Feed())
            feed.line = connection
            for message in feed.said[int(query["messageid"]):] if "messageid" in query else ():
                feed.write(frame(2, message))
        try:
            while head := read.read(2):
                size = head[1] & 0x7F
                if size > 125:
                    size = int.from_bytes(read.read(2 if size == 126 else 8))
                mask, data = read.read(4), read.read(size)
                data = bytes(byte ^ mask[i % 4] for i, byte in enumerate(data))
                with self._lock:
                    if head[0] & 0x0F == 9:
                        connection.sendall(frame(10, data))
                    if head[0] & 0x0F == 8:
                        connection.sendall(frame(8, data))
                        break
        except OSError:
            pass
        with self._lock:
            if feed.line is connection:
                feed.line = None

    def _beat(self) -> None:
        """A stream that has nothing to say says so."""
        while not self.closing.wait(1):
            with self._lock:
                for feed in self.feeds.values():
                    if feed.line is not None and feed.about and time.monotonic() - feed.told >= 10:
                        feed.tell(("_heartbeat", [{"Heartbeats": [{"OriginatingReferenceId": one, "Reason": "NoNewData"} for one in feed.about], "ReferenceId": "_heartbeat"}]))


def _listed(rows: list[dict]) -> Answer:
    return Answer(200, {"__count": len(rows), "Data": rows})


def _named(request: Asked) -> str:
    """A request by its method and its address, the same for both environments."""
    return f"{request.method} {request.path.removeprefix('/sim')}"
