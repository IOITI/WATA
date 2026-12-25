"""
A stand-in for Capital.com as WATA's feed uses it: a session, the markets, their past prices, and the stream of quotes.

A program is led to it by ``WATA_CAPITAL_API`` (``environment``): the Python by conformance/run_python.py, and the Go when it
is built with the tag ``conformance``. A Go program as it is shipped does not read it. Where the stream is, the login says,
as Capital.com's does.
"""

import collections
import contextlib
import datetime
import itertools
import json
import socket
import threading
import urllib.parse

from websockets.exceptions import ConnectionClosed
from websockets.sync.server import serve

from conformance.fakes.scripted import Answer, Asked, Scripted

DAYS = ("mon", "tue", "wed", "thu", "fri", "sat", "sun")
ALWAYS = {**{day: ["00:00 - 00:00"] for day in DAYS}, "zone": "UTC"}
NEVER = {**{day: [] for day in DAYS}, "zone": "UTC"}


def market(epic: str, name: str, *, status: str = "TRADEABLE", hours: dict = ALWAYS) -> dict:
    """An instrument as Capital.com describes it."""
    return {
        "instrument": {
            "epic": epic, "expiry": "-", "name": name, "lotSize": 1, "type": "INDICES", "currency": "USD",
            "streamingPricesAvailable": True, "openingHours": hours,
        },
        "dealingRules": {"minDealSize": {"unit": "POINTS", "value": 0.001}},
        "snapshot": {
            "marketStatus": status, "updateTime": "2026-12-23T10:00:00", "delayTime": 0, "bid": 21000.5, "offer": 21001.3,
            "decimalPlacesFactor": 1, "scalingFactor": 1,
        },
    }


def refused(status: int, code: str) -> Answer:
    """A refusal, in Capital.com's words."""
    return Answer(status, {"errorCode": code})


class Capital(Scripted):
    """
    The account ``login`` opens (api_key, identifier, password), and what it is shown: ``markets`` by epic (``market``),
    ``prices`` by epic, the candles of GET /prices, asked until a moment to come only where ``foresees``. Unless the test says otherwise (``answers``, by the end of the path:
    session, ping, markets, or an epic), each request is answered as Capital.com does.
    """

    def __init__(self, login: dict, markets: dict[str, dict]):
        super().__init__(self._as_capital_does)
        self.login, self.markets, self.prices, self.foresees = login, markets, {}, False
        self.told: list[dict] = []  # what the stream was told, in order
        self.openings = 0  # of the stream, those refused included
        self._refusals: collections.deque[int] = collections.deque()
        self._numbers, self._tokens = itertools.count(1), ("", "")
        self._lock, self._listening = threading.Lock(), {}

    def __enter__(self):
        self._stream = serve(self._talk, "127.0.0.1", 0, process_request=self._opens, ping_interval=None)
        threading.Thread(target=self._stream.serve_forever, daemon=True).start()
        return super().__enter__()

    def __exit__(self, *error):
        self.cut()
        self._stream.shutdown()
        super().__exit__(*error)

    @property
    def environment(self) -> dict[str, str]:
        return {"WATA_CAPITAL_API": self.address}

    # ── REST ──

    def _as_capital_does(self, request: Asked) -> Answer:
        path = request.path.partition("?")[0]
        asked = dict(urllib.parse.parse_qsl(request.path.partition("?")[2]))
        if (request.method, path) == ("POST", "/api/v1/session"):
            return self._logs_in(request)
        if (request.headers.get("cst"), request.headers.get("x-security-token")) != self._tokens:
            return refused(401, "error.invalid.session.token")
        if (request.method, path) == ("DELETE", "/api/v1/session"):
            self._tokens = ("", "")
            return Answer(200, {"status": "SUCCESS"})
        if request.method == "GET":
            if path == "/api/v1/ping":
                return Answer(200, {"status": "OK"})
            if path == "/api/v1/markets":
                return Answer(200, self._listed(asked))
            if path.startswith("/api/v1/markets/") and request.name in self.markets:
                return Answer(200, self.markets[request.name])
            if path.startswith("/api/v1/prices/") and request.name in self.markets:
                if asked["to"] > f"{datetime.datetime.now(datetime.timezone.utc):%Y-%m-%dT%H:%M:%S}" and not self.foresees:
                    return refused(400, "error.invalid.daterange")
                within = [candle for candle in self.prices.get(request.name, []) if asked["from"] <= candle["snapshotTimeUTC"] <= asked["to"]]
                return Answer(200, {"prices": within[-int(asked["max"]):], "instrumentType": "INDICES"})
        return refused(404, "error.not-found.epic")

    def _logs_in(self, request: Asked) -> Answer:
        said = {"api_key": request.headers.get("x-cap-api-key"), "identifier": request.json.get("identifier"), "password": request.json.get("password")}
        if said != self.login:
            return refused(401, "error.invalid.details")
        number = next(self._numbers)
        self._tokens = (f"cst-of-the-session-{number}", f"token-of-the-session-{number}")
        port = self._stream.socket.getsockname()[1]
        account = {"accountType": "CFD", "currentAccountId": "1", "streamingHost": f"ws://127.0.0.1:{port}/", "currencyIsoCode": "EUR"}
        return Answer(200, account, headers=dict(zip(("CST", "X-SECURITY-TOKEN"), self._tokens)))

    def _listed(self, asked: dict) -> dict:
        if "epics" in asked:
            return {"marketDetails": [self.markets[epic] for epic in asked["epics"].split(",") if epic in self.markets]}
        return {"markets": [
            {"epic": epic, "instrumentName": one["instrument"]["name"], "instrumentType": "INDICES", "marketStatus": one["snapshot"]["marketStatus"]}
            for epic, one in self.markets.items() if asked.get("searchTerm", "").lower() in one["instrument"]["name"].lower()
        ]}

    # ── the stream ──

    def refuses(self, *statuses: int) -> None:
        """The next openings of the stream are answered with these, 403 for instance."""
        self._refusals.extend(statuses)

    def _opens(self, connection, request):
        self.openings += 1
        return connection.respond(self._refusals.popleft(), "no\n") if self._refusals else None

    def _talk(self, connection) -> None:
        try:
            for text in connection:
                message = json.loads(text)
                self.told.append(message)
                answer = {"status": "OK", "destination": message["destination"], "correlationId": message["correlationId"]}
                if (message["cst"], message["securityToken"]) != self._tokens:
                    answer |= {"status": "error.invalid.session.token", "payload": {"errorCode": "error.invalid.session.token"}}
                elif message["destination"] == "marketData.subscribe":
                    epics = message["payload"]["epics"]
                    answer["payload"] = {"subscriptions": {epic: "PROCESSED" if epic in self.markets else "error.invalid.epic" for epic in epics}}
                    with self._lock:
                        self._listening[connection] = set(epics)
                connection.send(json.dumps(answer))
        except ConnectionClosed:
            pass  # cut, by the test or by the program
        finally:
            with self._lock:
                self._listening.pop(connection, None)

    def listeners(self, epic: str) -> int:
        """How many connections are streamed an instrument."""
        with self._lock:
            return sum(epic in epics for epics in self._listening.values())

    def quotes(self, epic: str, bid: float, ofr: float, timestamp: int | None = None) -> None:
        """A quote, to every connection that asked for its instrument."""
        payload = {"epic": epic, "product": "CFD", "bid": bid, "bidQty": 500.0, "ofr": ofr, "ofrQty": 500.0}
        if timestamp is not None:
            payload["timestamp"] = timestamp
        message = json.dumps({"status": "OK", "destination": "quote", "payload": payload})
        with self._lock:
            listening = [connection for connection, epics in self._listening.items() if epic in epics]
        for connection in listening:
            with contextlib.suppress(ConnectionClosed, OSError):  # one that left just now
                connection.send(message)

    def cut(self) -> None:
        """Every connection of the stream lost, without a word."""
        with self._lock:
            listening = list(self._listening)
            self._listening.clear()
        for connection in listening:
            try:
                connection.socket.shutdown(socket.SHUT_RDWR)
            except OSError:
                pass  # it was already
