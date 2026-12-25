"""
What ``internal/capital`` must do: what the feed asks Capital.com and what it makes of its answers, the stream of the
quotes, the opening hours, the settings.
"""

import asyncio
import contextlib
import hashlib
import json
import logging
import math
import types
from datetime import datetime, timedelta, timezone

from conformance.reference import answers
from conformance.reference.hurried import Line, hurried
from conformance.reference.telegram import FAILURES, Wire, reset, saying

CAPITAL = "internal/capital"
CLIENT = "src.capital_feed.client"

KEY, EMAIL, PASSWORD = "made-up-key-7Qz", "nobody@example.com", 'a made-up "pass-word" é'
EPICS = ("US100", "DE40", "OIL_CRUDE", "BRK.B")
# What an answer may hold in the place of what it should.
ODD = (None, 0, 7, -1, 11, 1.5, True, False, "", "a text", [], [1, "x"], {}, {"a": 1})


@contextlib.contextmanager
def lines_of(name: str, now=lambda: 0):
    """What this logger is given meanwhile, each line with its moment and its level."""
    found, logger = [], logging.getLogger(name)

    class Noted(logging.Handler):
        def emit(self, record):
            found.append([now(), record.levelname, record.getMessage()])

    handler, level, up = Noted(), logger.level, logger.propagate
    logger.addHandler(handler)
    logger.setLevel(logging.DEBUG)
    logger.propagate = False
    try:
        yield found
    finally:
        logger.removeHandler(handler)
        logger.setLevel(level)
        logger.propagate = up


# ── what may be asked ──

METHODS = ("GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "get", "")
PATHS = (
    "/api/v1/session", "/api/v1/ping", "/api/v1/markets", "/api/v1/markets/US100", "/api/v1/prices/US100", "/api/v1/markets/OIL_CRUDE",
    "/api/v1/prices/BRK.B", "/api/v1/positions", "/api/v1/positions/otc", "/api/v1/workingorders", "/api/v1/accounts", "/api/v1/accounts/preferences",
    "/api/v1/confirms/abc", "/api/v1/history/activity", "/api/v1/watchlists", "/api/v1/marketnavigation", "/api/v1/clientsentiment", "/api/v1/time",
    "/api/v1/session/encryptionKey", "/api/v1/markets/us100", "/api/v1/markets/US100/x", "/api/v1/markets/", "/api/v1/prices", "/api/v1/prices/",
    "/api/v2/markets", "", "/", "/api/v1/markets/US100?x=1", "/api/v1/markets/" + "A" * 64, "/api/v1/markets/" + "A" * 65, "/api/v1/markets/_US100",
    "/api/v1/session\n\n", "\n/api/v1/session", "//api/v1/session", "/api/v1/markets/../positions",
    "/api/v1/markets/É", "/API/V1/SESSION", "/api/v1/sessions", "x/api/v1/ping",
)


@answers(CAPITAL, "allowed", count=1)
def allowed(draw, count):
    from src.capital_feed.client import NotAllowed, check_allowed

    for method in METHODS:
        for path in PATHS:
            try:
                check_allowed(method, path)
                refused = ""
            except NotAllowed as e:
                refused = str(e)
            yield {"method": method, "path": path, "refused": refused}


# ── the login ──


@answers(CAPITAL, "logins", count=60)
def logins(draw, count):
    """The login three values make, what is printed of it, and what is left of a text that holds it."""
    from src.capital_feed.recorder import CapitalRecorder
    from src.capital_feed.settings import CREDENTIAL_VARIABLES, Credentials

    parts = {"key": (KEY, KEY, "k", " k \n", "", "  "), "identifier": (EMAIL, EMAIL, "it's", 'a "b"', "\u2003", ""), "password": (PASSWORD, PASSWORD, "k", "pass\\", "")}
    for _ in range(count):
        key, identifier, password = (draw.choice(values) for values in parts.values())
        login = Credentials.from_value({"api_key": key, "identifier": identifier, "password": password})
        around = dict(zip(CREDENTIAL_VARIABLES, (key, identifier, password)))
        assert login == Credentials.from_environment(around)
        text = f"{key} and {password}: {identifier} asks, kkk"
        yield {
            "key": key, "identifier": identifier, "password": password, "missing": Credentials.missing(around), "text": text,
            "printed": repr(login).removeprefix("Credentials") if login else None,
            "scrubbed": CapitalRecorder._scrub(types.SimpleNamespace(_secrets=login.secrets()), text) if login else None,
        }


STREAMS = (
    "wss://api-streaming-capital.backend-capital.com/", "wss://api-streaming-capital.backend-capital.com", "wss://another.backend-capital.com:8443/a//",
    "WSS://Upper.Backend-Capital.com/", "ws://127.0.0.1:4000/", "ws://localhost:4000", "ws://LOCALHOST/", "ws://[::1]:4000/", "ws://127.0.0.2:4000/",
    "ws://api-streaming-capital.backend-capital.com/", "ws://127.0.0.1.example/", "ws://user:word@127.0.0.1/", "https://api-streaming-capital.backend-capital.com/",
    "http://127.0.0.1/", "api-streaming-capital.backend-capital.com", "//api-streaming-capital.backend-capital.com/", "", "  ", "ws", None, 7,
    True, [], {}, ["wss://a.example/"],
)  # Python takes any host but in the clear, and the Go those of Capital.com alone (internal/capital/corrected_test.go)


@answers(CAPITAL, "hosts", count=1)
def hosts(draw, count):
    """Where the stream is, by the host a session names."""
    from src.capital_feed.client import _streaming_url

    for host in STREAMS:
        yield {"host": json.dumps(host), "stream": _streaming_url(host)}


# ── what is asked, and what is made of the answers ──


def spoiled(draw, said: dict, share: float) -> dict:
    """The same, now and then with one of its values missing or of another kind."""
    if draw.random() < share:
        name = draw.choice(sorted(said))
        if draw.random() < 0.3:
            del said[name]
        else:
            said[name] = draw.choice(ODD)
    return said


A_WEEK = {
    "mon": ["00:00 - 21:59", "23:05 - 00:00"], "tue": ["00:00 - 21:59", "23:05 - 00:00"], "wed": ["00:00 - 21:59", "23:05 - 00:00"],
    "thu": ["00:00 - 21:59", "23:05 - 00:00"], "fri": ["00:00 - 21:59"], "sat": [], "sun": ["23:05 - 00:00"], "zone": "UTC",
}


def an_instrument(draw, epic: str, hours: tuple) -> dict:
    return spoiled(draw, {
        "epic": epic, "name": draw.choice(("US Tech 100", "Été", "")), "type": "INDICES", "currency": draw.choice(("USD", "EUR")),
        "streamingPricesAvailable": True, "openingHours": draw.choice(hours),
    }, 0.3)


def a_state(draw) -> str:
    return draw.choice(("TRADEABLE", "TRADEABLE", "CLOSED", "OFFLINE", "SUSPENDED"))


def a_description(draw, epic: str, hours: tuple = ({"zone": "UTC"},)) -> dict:
    """An instrument asked about by itself."""
    said = {
        "instrument": an_instrument(draw, epic, hours), "dealingRules": {"minDealSize": {"unit": "POINTS", "value": 0.001}},
        "snapshot": {"marketStatus": a_state(draw), "bid": 25000.4, "offer": 25001.2, "delayTime": 0, "decimalPlacesFactor": draw.choice((1, 0, 5, 10))},
    }
    if draw.random() < 0.2:
        return spoiled(draw, {**said, "instrument": {"epic": epic, "name": "US Tech 100"}}, 1)
    if draw.random() < 0.2:
        spoiled(draw, said["snapshot"], 1)
    return said


def an_entry(draw, epic: str) -> dict:
    """The same in a list: whole, or its state beside its epic."""
    if draw.random() < 0.5:
        return a_description(draw, epic)
    return {"epic": epic, "instrumentName": "US Tech 100", "instrumentType": "INDICES", "marketStatus": a_state(draw), "bid": 25000.4, "ofr": 25001.2}


def a_list(draw, epics) -> dict:
    entries = [an_entry(draw, epic) for epic in epics]
    if draw.random() < 0.15 and entries:  # one that is not as it should be, and one only: which fault is said first is not asked
        entries = [json.loads(json.dumps(entry)) for entry in entries]
        entries[draw.randrange(len(entries))] = draw.choice((None, 7, "US100", [], {}, {"epic": 7}, {"epic": "", "instrument": {"epic": "DE40"}}, {"instrument": [1]},
                                                             {"epic": "DE40", "snapshot": "x"}, {"epic": "DE40", "marketStatus": 7}))
    where = draw.choice(("marketDetails", "marketDetails", "markets"))
    said = {where: entries}
    if draw.random() < 0.1:
        said["markets" if where == "marketDetails" else "marketDetails"] = draw.choice((None, [], "text", 0, 7, 1.5, True, {"epic": "US100"}, [{"epic": "GOLD"}]))
    return said


STAMPS = (
    "2026-12-01T14:30:00", "2026-12-01T14:29:00", "2026-12-01T14:28:00Z", "2026-12-01 14:27:00", "2026-12-01T14:26:00.123456", "2026-12-01", "2026-12-01T14:25:00+02:00",
    "2026-10-25T00:30:00", "", "Z", "yesterday", None, 7, "2026-13-01T00:00:00",
)


def a_candle(draw) -> dict:
    def price():
        bid = round(25000 + draw.uniform(-50, 50), 1)
        return draw.choice(({"bid": bid, "ask": round(bid + 0.8, 1)}, {"bid": bid, "ask": round(bid + 0.8, 1)}, {"bid": int(bid)}, {"bid": None, "ask": "7"}, {}, None, bid,
                            {"bid": math.inf, "ask": -math.inf}, {"bid": math.nan, "ask": True}))

    return spoiled(draw, {
        "snapshotTime": "2026-12-01T15:30:00", "snapshotTimeUTC": draw.choice(STAMPS), "openPrice": price(), "closePrice": price(), "highPrice": price(),
        "lowPrice": price(), "lastTradedVolume": draw.choice((412, 0, 7.5, None, True, "9", -math.inf)),
    }, 0.1)


def an_answer(draw, asked: str, arguments: list) -> tuple[int, str]:
    """What Capital.com says to a request: most often what was asked for."""
    refusal = draw.random()
    if refusal < 0.18:
        return draw.choice((401, 401, 429, 400, 403, 404, 500, 503, 302, 399)), draw.choice(
            ('{"errorCode": "error.not-found.epic"}', '{"errorCode": "error.invalid.session.token"}', '{"errorCode": 7}', '{"errorCode": ""}', "[]", "", "<html>", "null"))
    if refusal < 0.26:
        return 200, draw.choice(("", "[]", "null", "7", '"text"', "{", "<html>", "\ufeff{}", '{"a": 1} x', "NaN"))
    if asked == "market":
        said = a_description(draw, arguments[0])
    elif asked == "prices":
        said = {"prices": [a_candle(draw) for _ in range(draw.randint(0, 5))], "instrumentType": "INDICES"}
        if draw.random() < 0.15:
            said["prices"] = draw.choice(ODD)
    elif asked == "ping":
        said = {"status": "OK"}
    else:
        said = a_list(draw, draw.sample(EPICS, draw.randint(0, 3)) * draw.choice((1, 1, 2)))
    return 200, json.dumps(said, ensure_ascii=draw.random() < 0.5)


def a_login(draw, number: int) -> tuple[int, dict, str]:
    """What it says to a login."""
    tokens = {"CST": f"cst-{number}", "X-SECURITY-TOKEN": f"token-{number}"}
    kind = draw.random()
    if kind < 0.75:
        account = {"currentAccountId": "0", "accountType": "CFD", "streamingHost": draw.choice(STREAMS[:4])}
        return 200, tokens, json.dumps(draw.choice((account, account, account, {}, [], None))) if kind < 0.7 else draw.choice(("", "<html>"))
    if kind < 0.8:
        return draw.choice((200, 201)), {draw.choice(sorted(tokens)): "alone"}, "{}"
    if kind < 0.85:
        return 429, {}, draw.choice(('{"errorCode": "error.too-many.requests"}', ""))
    return draw.choice((401, 400, 403, 500)), {}, draw.choice(('{"errorCode": "error.invalid.details"}', '{"errorCode": "error.invalid.api.key"}', "", '{"errorCode": 7}', "[]"))


TERMS = ("US Tech 100", "Été", "a+b & c=d", "~*'(),/", "", " ")  # no "%", which httpx leaves as it is


def a_call(draw) -> list:
    """Something the feed or the probe asks, with its arguments."""
    name = draw.choice(("session", "market", "market", "markets", "markets", "search", "prices", "prices", "ping", "close"))
    epic = draw.choice((*EPICS, *EPICS, "us100", "US100/../../positions"))
    if name in ("session", "ping", "close"):
        return [name]
    if name == "market":
        return [name, epic]
    if name == "markets":
        return [name, *draw.sample(EPICS, draw.randint(1, 3))]
    if name == "search":
        return [name, draw.choice(TERMS)]
    end = datetime(2026, 12, 1, 14, 30, 5, 250000, tzinfo=draw.choice((timezone.utc, timezone(timedelta(hours=-5)))))
    return [name, epic, (end - timedelta(minutes=draw.choice((10, 1, 3000)))).isoformat(), end.isoformat(), draw.choice((12, 1000, 5000, 0))]


def shortened(said) -> str:
    """What was said, in a few characters which only the very same gives."""
    return hashlib.sha256(json.dumps(said).encode()).hexdigest()[:12]


def refusal_of(error: Exception) -> dict:
    """An error as whoever asks tells them apart: its class when it is one of the client's, its text, Capital.com's word."""
    from src.capital_feed.client import CapitalError

    ours = isinstance(error, CapitalError)
    return {"kind": type(error).__name__ if ours else "", "refuses": str(error), "code": str(error.code) if ours else ""}


@answers(CAPITAL, "conversations", count=40)
def conversations(draw, count):
    """
    What the feed asks, one thing after another, and at times twice the same at once: each request as Capital.com hears it,
    with what it answers, and what is made of each.
    """
    import httpx

    from src.capital_feed.client import CapitalRest, market_epic, market_status
    from src.capital_feed.settings import Credentials

    def entry_of(entry: dict) -> dict:
        return {"epic": market_epic(entry), "status": market_status(entry), "said": shortened(entry)}

    async def asked(rest, call: list):
        name, *arguments = call
        if name == "session":
            return (await rest.ensure_session()).streaming_url
        if name == "market":
            said = await rest.market(*arguments)
            for part in ("instrument", "snapshot"):  # whoever asks reads both, whatever is in their place
                (said.get(part) or {}).get("name")
            return shortened(said)
        if name == "markets":
            known = await rest.markets(arguments)
            return {epic: entry_of(known[epic]) for epic in arguments if epic in known}
        if name == "search":
            return [entry_of(entry) for entry in await rest.search(*arguments)]
        if name == "prices":
            epic, start, end, most = arguments
            candles = await rest.prices(epic, datetime.fromisoformat(start), datetime.fromisoformat(end), maximum=most)
            return [{"at": c.ts, "bid": [c.bid_open, c.bid_high, c.bid_low, c.bid_close], "ask": [c.ask_open, c.ask_high, c.ask_low, c.ask_close],
                     "volume": c.volume} for c in candles]
        return await getattr(rest, name)()

    while count:
        # In milliseconds, which never add up to what a refusal is waited after: at that very moment Python's floats decide.
        steps = [{"after": draw.choice((0, 0, 250, 900, 1500, 30_011, 61_000, 300_017, 2_000_000)), "times": draw.choice((1, 1, 1, 2)), "call": a_call(draw)}
                 for _ in range(draw.randint(2, 9))]
        heard, number, again = [], 0, False

        async def conversation(loop):
            async def answer(request):
                nonlocal number
                name = request.url.path.split("/")[3]
                number += 1
                fails, headers = "", {}
                if name == "session" and request.method == "POST":
                    status, headers, body = a_login(draw, number)
                elif name == "session":
                    status, body = draw.choice(((200, '{"status": "SUCCESS"}'), (204, ""), (401, ""), (500, "<html>")))
                else:
                    on_one = request.url.path.count("/") > 3
                    called = {"markets": "market" if on_one else "markets"}.get(name, name)
                    status, body = an_answer(draw, called, [request.url.path.rsplit("/", 1)[1]])
                if draw.random() < 0.06:
                    fails, status, headers, body = draw.choice(("ConnectError", "ReadTimeout")), 0, {}, ""
                if status and draw.random() < 0.2:
                    headers["Set-Cookie"] = f"AWSALB=made-up-{number}; Path=/"
                # In microseconds: two things never happen at one moment. The client waits ten seconds for an answer.
                takes = 10_000_000 if fails == "ReadTimeout" else draw.randrange(5_000, 400_000)
                heard.append({
                    "at": round(loop.time() * 1e6), "asks": f"{request.method} {request.url.raw_path.decode()}", "body": request.content.decode(),
                    "with": {name: request.headers[name] for name in ("x-cap-api-key", "cst", "x-security-token", "content-type", "accept", "user-agent", "cookie")
                             if name in request.headers},
                    "takes": takes, "fails": fails, "status": status, "headers": headers, "answer": body,
                })
                await asyncio.sleep(takes / 1e6)
                if fails:
                    raise getattr(httpx, fails)(f"{fails} for {request.headers.get('cst')}")
                return httpx.Response(status, headers=headers, content=body.encode())

            async def one(call):
                try:
                    return {"gives": await asked(rest, call), "kind": "", "refuses": "", "code": ""}
                except Exception as e:
                    return {"gives": None, **refusal_of(e)}

            class Turn(asyncio.Lock):
                async def acquire(self):
                    nonlocal again
                    await super().acquire()
                    again = again or rest._session is not None
                    return True

            client = httpx.AsyncClient(base_url="https://demo.example/", transport=httpx.MockTransport(answer))
            rest = CapitalRest("https://demo.example/", Credentials(KEY, EMAIL, PASSWORD), client=client, clock=loop.time)
            rest._login_lock = Turn()
            for step in steps:
                await asyncio.sleep(step["after"] / 1000)
                step["results"] = await asyncio.gather(*(one(step["call"]) for _ in range(step["times"])))
                step["done"], step["refusal"], step["retry_in"] = round(loop.time() * 1e6), rest.last_refusal, round(rest.retry_in() * 1e6)

        with lines_of(CLIENT) as said:
            hurried(conversation)
        if again:
            continue  # Python logs in once more for who waited while another did, and the Go does not (its corrected_test.go)
        count -= 1
        yield {"steps": steps, "heard": heard, "said": [f"{level}: {text}" for _, level, text in said]}


@answers(CAPITAL, "descriptions", count=150)
def descriptions(draw, count):
    """What the feed writes down of an instrument, from Capital.com's description of it."""
    from src.capital_feed.recorder import CapitalRecorder
    from src.capital_feed.settings import CapitalSettings

    for _ in range(count):
        said, kept = a_description(draw, "US100", (A_WEEK, A_WEEK, {"zone": "nowhere"}, {})), {}
        if draw.random() < 0.3:
            said["snapshot"] = {"marketStatus": "TRADEABLE", "decimalPlacesFactor": draw.choice((True, 11, -1, 2.0, "3", None, 0, 10))}
        body = json.dumps(said)

        class Known:
            async def market(self, epic):
                return json.loads(body)

            async def upsert_instrument(self, record, at):
                kept.update(record)

        recorder = CapitalRecorder(settings=CapitalSettings(), store=Known(), rest=Known(), publisher=types.SimpleNamespace(state=lambda *_, **__: None))
        try:
            asyncio.run(recorder._describe("US100"))
            fault = ""
        except AttributeError as e:
            fault, kept = str(e), {}
        hours = kept.get("opening_hours")
        yield {
            "said": body, "fault": fault, "name": kept.get("name"), "type": kept.get("instrument_type"), "currency": kept.get("currency"),
            "decimals": kept.get("decimals"), "hours": None if hours is None else json.dumps(hours), "status": recorder._status.get("US100", (None,))[0] if kept else None,
        }


@answers(CAPITAL, "failures", count=1)
def failures(draw, count):
    """How a request without an answer is said, whatever became of its connection."""
    from src.capital_feed import client
    from src.capital_feed.settings import Credentials

    unzipped = b"HTTP/1.1 200 OK\r\nContent-Encoding: gzip\r\nContent-Length: 15\r\n\r\nno gzip, at all"
    cases = {name: server for name, server in FAILURES.items() if name != "no such name"}  # which would be asked of the network
    before, client.REQUEST_TIMEOUT_SECONDS = client.REQUEST_TIMEOUT_SECONDS, 0.5
    try:
        for name, server in {**cases, "an answer that is not zipped as it says": ("http", saying(unzipped))}.items():
            wire = Wire(server[1]) if server else None
            address = wire.address.replace("http", server[0]) if wire else "http://127.0.0.1:1"
            rest = client.CapitalRest(address, Credentials(KEY, EMAIL, PASSWORD))
            try:
                asyncio.run(rest.login())
                raise AssertionError(f"{name}: it had an answer")
            except client.CapitalError as e:
                yield {"case": name, "said": str(e)}
            if wire:
                wire.close()
    finally:
        client.REQUEST_TIMEOUT_SECONDS = before


# ── the stream ──


def a_message(draw) -> str:
    """Something Capital.com may send on its stream."""
    kind = draw.random()
    if kind < 0.6:
        bid = round(25000 + draw.uniform(-50, 50), draw.choice((1, 1, 2)))
        payload = spoiled(draw, {
            "epic": draw.choice(EPICS), "product": "CFD", "bid": bid, "bidQty": 3000.0, "ofr": round(bid + 0.8, 1), "ofrQty": 3000.0,
            "timestamp": 1_796_135_000_000 + draw.randrange(10**7),
        }, 0.2)
        if draw.random() < 0.05:
            payload[draw.choice(("bid", "ofr"))] = draw.choice((math.inf, -math.inf, math.nan, int(bid)))
        if draw.random() < 0.05:
            payload["timestamp"] = draw.choice((1_796_135_000_123.7, -5, True, "1796135000000"))
        said = {"status": "OK", "destination": "quote", "payload": draw.choice((None, [], payload)) if draw.random() < 0.05 else payload}
        if draw.random() < 0.05:
            del said["status"]
    elif kind < 0.75:
        states = {epic: draw.choice(("PROCESSED", "PROCESSED", "PROCESSED", "REJECTED", None, 7)) for epic in draw.sample(EPICS, 2)}
        said = {"status": "OK", "destination": "marketData.subscribe", "correlationId": "1", "payload": {"subscriptions": states}}
        if draw.random() < 0.2:
            said["payload"] = draw.choice((None, {}, {"subscriptions": None}, {"subscriptions": [1]}, {"subscriptions": {}}, "text", [1]))
    elif kind < 0.95:
        said = {
            "status": draw.choice(("ERROR", "FAILED", 0, False, "session")), "destination": draw.choice(("ping", "marketData.subscribe", None, 7)),
            "payload": draw.choice(({"errorCode": "error.invalid.epic"}, {"errorCode": "error.too-many.instruments"}, {"errorCode": 7}, {"errorCode": ""}, {}, None, [1])),
        }
        if draw.random() < 0.15:
            said["payload"] = {"errorCode": draw.choice(("error.invalid.session.token", "error.null.client.token"))}
    else:
        return draw.choice(("", "no JSON", "[]", "7", "null", '{"destination": "quote", "payload": {"epic": "US100", "bid": 1, "ofr": 2, "timestamp": NaN}}',
                            '{"destination": "quote", "payload": {"epic": "US100", "bid": 1, "ofr": 2, "timestamp": -Infinity}}', "{}"))
    return json.dumps(said, ensure_ascii=draw.random() < 0.5)


ELSEWHERE = ("302 wss://demo.backend-capital.com/again", "301 /again", "308 ws://demo.backend-capital.com/again")  # the last of which is not followed: it is not secure


def a_connection(draw) -> dict:
    """How the other end of the stream takes one: what it says, and when, in milliseconds from its opening."""
    opens = draw.choice(("yes", "yes", "yes", "yes", "yes", "yes", "refused", "hung up", "silent", "403", "500", draw.choice(ELSEWHERE)))
    says, at = [], 0
    if opens == "yes":
        for _ in range(draw.choice((0, 1, 3, 8))):
            at += draw.choice((draw.randrange(20, 900), draw.randrange(1000, 40_000), draw.randrange(1000, 85_000)))
            says.append([at, "says", a_message(draw)])
            if draw.random() < 0.3:
                says.append([at + 10, "is looked at", ""])
        end = draw.random()
        if end < 0.35:
            code = draw.choice((1000, 1001, 1005, 1006 + 5, 1002, 1003, 1007, 1008, 1009, 1010, 1012, 1013, 1014, 3000, 4000, 4999))
            says.append([at + draw.randrange(20, 70_000), "closes", f"{code} {'' if code == 1005 else draw.choice(('', 'bye', 'Été'))}"])
        elif end < 0.55:
            says.append([at + draw.randrange(20, 70_000), "is gone", ""])
        elif end < 0.65:
            says.append([at + draw.randrange(20, 70_000), "falls silent", ""])
        elif end < 0.75:
            says.append([at + draw.randrange(20, 70_000), "answers no ping", ""])
    return {"opens": opens, "answers": draw.random() < 0.8, "says": says}


@answers(CAPITAL, "streams", count=18)
def streams(draw, count):
    """
    The stream, from its start to its stop, minutes of it: what the other end hears and when, in microseconds, the quotes,
    the lines of the log, and how it stands now and then.
    """
    import httpx
    from websockets.frames import Opcode
    from websockets.server import ServerProtocol

    from src.capital_feed.client import CapitalRest, CapitalStream
    from src.capital_feed.settings import Credentials

    def one() -> dict | None:
        """One of them; None when what happens in it depends on which of two things came first."""
        logins, connections, heard, quotes, looks = [], [], [], [], []
        shut = [[at, at + draw.randrange(100_000, 900_000)] for at in [draw.randrange(0, 600_000)] if draw.random() < 0.5]
        stops = draw.choice((draw.randrange(1000, 30_000), draw.randrange(30_000, 1_200_000), draw.randrange(600_000, 1_200_000)))
        lost = draw.random() < 0.08  # sent elsewhere, always

        async def followed(loop):
            def now() -> int:
                return round(loop.time() * 1e6)

            async def logs_in(request):
                status, headers, body = a_login(draw, len(logins) + 1)
                if status < 400 and len(headers) == 2:
                    body = json.dumps({"streamingHost": "wss://demo.backend-capital.com/"})
                logins.append({"at": now(), "takes": draw.randrange(5, 400), "status": status, "headers": headers, "answer": body})
                await asyncio.sleep(logins[-1]["takes"] / 1000)
                return httpx.Response(status, headers=headers, content=body.encode())

            def connects(factory):
                script = {"opens": ELSEWHERE[0], "answers": False, "says": []} if lost else a_connection(draw)
                connections.append({"at": now(), **script})
                if script["opens"] == "refused":  # by this machine itself, in words that are the same on every system
                    raise PermissionError(1, "Operation not permitted")
                protocol, server, silent, answers_none = factory(), ServerProtocol(), False, False

                def hears(data):
                    if data is None:
                        if script["opens"] == "yes":
                            heard.append([now(), "is left", ""])
                        return
                    if script["opens"] == "hung up":
                        line.gives(b"")
                    if script["opens"] in ("hung up", "silent"):
                        return
                    server.receive_data(data)
                    for event in server.events_received():
                        if not hasattr(event, "opcode"):
                            status, _, elsewhere = script["opens"].partition(" ")
                            answer = server.accept(event) if status == "yes" else server.reject(int(status), "no")
                            if elsewhere:
                                answer.headers["Location"] = elsewhere
                            server.send_response(answer)
                            for at, what, text in script["says"]:
                                loop.call_later(at / 1000, does, what, text)
                        elif event.opcode is Opcode.TEXT:
                            heard.append([now(), "hears", event.data.decode()])
                            if b'"ping"' in event.data and script["answers"]:
                                loop.call_later(0.02, does, "says", '{"status": "OK", "destination": "ping", "correlationId": "2", "payload": {}}')
                        elif event.opcode is Opcode.PING:
                            heard.append([now(), "is asked", ""])
                            if answers_none:
                                server.data_to_send()  # whose answer goes nowhere
                        elif event.opcode is Opcode.CLOSE:
                            heard.append([now(), "is told", f"{int.from_bytes(event.data[:2])} {event.data[2:].decode()}" if event.data else "1005 "])
                    sends()

                def sends():
                    for data in server.data_to_send():
                        if not silent:
                            line.gives(data)

                def does(what, text):
                    nonlocal silent, answers_none
                    if what == "is looked at":
                        look()
                    elif line.is_closing():
                        return
                    elif what == "falls silent":
                        silent = True
                    elif what == "answers no ping":
                        answers_none = True
                    elif what == "is gone":
                        line.gives(b"")
                    elif server.state.name == "OPEN" and what == "says":
                        server.send_text(text.encode())
                    elif server.state.name == "OPEN" and what == "closes":
                        code, reason = text.split(" ", 1)
                        server.send_close(*(() if code == "1005" else (int(code), reason)))
                    sends()

                line = Line(loop, protocol, hears)
                return line, protocol

            def look():
                since = stream.connected_since
                looks.append({"at": now(), "since": None if since is None else round(since * 1e6), "connections": stream.connections,
                              "last_break": stream.last_error or "", "answers": stream.subscribed})

            loop.connects = connects
            client = httpx.AsyncClient(base_url="https://demo.example/", transport=httpx.MockTransport(logs_in))
            rest = CapitalRest("https://demo.example/", Credentials(KEY, EMAIL, PASSWORD), client=client, clock=loop.time)
            stream = CapitalStream(
                rest, ["US100", "DE40"], lambda epic, bid, ask, stamp, _: quotes.append({"at": now(), "epic": epic, "bid": bid, "ask": ask, "quoted": stamp}),
                clock=loop.time, expects_quotes=lambda: not any(begins <= now() / 1000 < ends for begins, ends in shut),
            )
            with lines_of(CLIENT, now) as said:
                running = asyncio.ensure_future(stream.run())
                await asyncio.sleep(stops / 1000)
                stream.stop()
                await running
                look()
            return said, now()

        said, over = hurried(followed, late=1e-6)
        # Stopped as it logs in or opens a connection, it goes on until it has: what Go does not wait for.
        if any(entry["at"] + entry["takes"] * 1000 > stops * 1000 for entry in logins) or any(
                entry["at"] + (10_000_000 if entry["opens"] == "silent" else 0) > stops * 1000 for entry in connections):
            return None
        # What the Go does otherwise (internal/capital/corrected_test.go): a silence that began while the markets were closed ends
        # the Python's stream at their opening, and the Go's 90 s after it; a moment that is no number ends the Python's alone.
        cut = [entry[0] / 1000 for entry in said if "nothing received for" in entry[2]]
        if any(ends <= at < ends + 90_000 for at in cut for _, ends in shut) or any("cannot convert float" in entry[2] for entry in said):
            return None
        moments = [entry[0] for entry in heard + said] + [entry["at"] for entry in logins + connections + quotes + looks[:-1]]
        told = [entry[0] for entry in heard if '"ping"' in entry[2]]
        left = [entry[0] for entry in heard if entry[1] == "is told"]
        if any(0 <= stops * 1000 - at < 500_000 for at in moments) or any(0 < ping - at < 100_000 for ping in told for at in moments) or \
                any(abs(ping - at) < 1000 for ping in told for at in left):
            return None
        return {"shut": shut, "stops": stops, "over": over, "logins": logins, "connections": connections, "heard": heard, "quotes": quotes, "looks": looks, "said": said}

    while count:
        if scenario := one():
            count -= 1
            yield scenario


# ── the opening hours ──

ZONES = ("UTC", "UTC", "utc", "Europe/London", "America/New_York", "Asia/Tokyo", None, "")
STRETCHES = (
    "00:00 - 21:59", "23:05 - 00:00", "00:00 - 00:00", "08:00 - 16:29", "01:00 - 01:59", "02:00 - 02:00", "00:30-00:29", "22:00 - 23:59", "12:00 - 11:59", " 9:05 - 9:10 ",
)
NO_STRETCHES = ("", " ", None, 7, "08:00", "08:00 - 16:29 - 17:00", "24:00 - 00:00", "08:60 - 09:00", "x - y", "08 - 09", "08:00:00 - 09:00:00", "-1:00 - 02:00", "- 02:00")


@answers(CAPITAL, "hours", count=150)
def hours(draw, count):
    """A week as Capital.com may give it, and whether the market is open at some moments, and when it opens next."""
    from src.capital_feed.hours import DAYS, parse_opening_hours

    for number in range(count):
        said = dict(A_WEEK) if draw.random() < 0.2 else {day: draw.sample(STRETCHES, draw.choice((0, 1, 1, 2))) for day in DAYS}
        if draw.random() < 0.1:
            said = dict.fromkeys(DAYS, [])
        said["zone"] = draw.choice(ZONES)
        fault = draw.random()
        if number < len(NO_STRETCHES):
            said["wed"], said["zone"] = [NO_STRETCHES[number], "08:00 - 16:29"], "UTC"
        elif fault < 0.15:
            said[draw.choice(DAYS)] = draw.choice((None, [], {}, {"a": 1}, "00:00 - 21:59", 0, 7, [draw.choice(NO_STRETCHES)], [draw.choice(NO_STRETCHES), "08:00 - 16:29"]))
        elif fault < 0.2:
            said["zone"] = draw.choice((7, ["UTC"], "nowhere", "Mars/Phobos", 0, False))
        elif fault < 0.25:
            del said[draw.choice(sorted(said))]
        elif fault < 0.27:
            said = draw.choice((None, [], "UTC", {}))
        try:
            read = parse_opening_hours(json.loads(json.dumps(said)))
        except AttributeError as e:
            yield {"said": json.dumps(said), "fault": str(e), "known": False, "moments": []}
            continue
        moments = []
        for _ in range(6 if read else 0):
            day = draw.choice((datetime(2026, 10, 24), datetime(2026, 10, 31), datetime(2027, 3, 13), datetime(2027, 3, 27), datetime(2026, 12, 21)))
            at = day.replace(tzinfo=timezone.utc) + timedelta(minutes=draw.randrange(0, 8 * 1440, 5), seconds=draw.choice((0, 0, 59, 59.999999, 30)))
            moments.append([at, read.is_open(at), read.next_opening(at)])
        yield {"said": json.dumps(said), "fault": "", "known": read is not None, "moments": moments}


# ── the settings ──

SETTING = {
    "enabled": (True, True, False, 1, "true", None), "environment": ("live", "demo", "Live", "", None, 7, True, [], {"a": 1}),
    "minute_volume": (True, False, 0), "day_files": (True, False, "no"), "quote_files": (True, False, None),
    "retention_months": (0, 1, 24, 100_000, -1, 1.0, True, "3"), "day_files_retention_days": (0, 30, 3650, 3651, -1, 2.5),
    "quote_files_retention_days": (0, 7, 3650, 3651, False), "alert_after_seconds": (30, 300, 29, 0, 86400, "300", 60.0),
}
LISTED = (
    {"epic": "US100", "label": "us100"}, {"epic": "DE40", "label": "de40"}, {"epic": "OIL_CRUDE", "label": "oil-crude_1"}, {"epic": "BRK.B", "label": "9"},
    {"epic": "A" * 64, "label": "b" * 32}, {"epic": "US100", "label": "again"}, {"epic": "GOLD", "label": "us100"}, {"epic": "us100", "label": "us100"},
    {"epic": "US 100", "label": "us100"}, {"epic": "A" * 65, "label": "a"}, {"epic": "FR40", "label": "FR40"}, {"epic": "FR40", "label": "f" * 33}, {"epic": "FR40"},
    {"label": "us100"}, {"epic": 7, "label": "x"}, {"epic": "FR40", "label": None}, "US100", None, {},
)
TWICE = ([LISTED[0], LISTED[1], LISTED[5]], [LISTED[0], LISTED[6]])  # an epic, then a label


@answers(CAPITAL, "settings", count=250)
def settings(draw, count):
    """The settings read in a configuration, or what is wrong with them."""
    from src.capital_feed.settings import CapitalSettings
    from src.configuration import ConfigurationManager

    for number in range(count):
        section, admin = {}, draw.choice((None, {}, {"persistant": None}, {"persistant": {}}, {"persistant": {"price_history_path": "/elsewhere/prices"}},
                                          {"persistant": {"price_history_path": ""}}, {"persistant": {"price_history_path": 7}}, {"persistant": []}))
        for name in draw.sample(sorted(SETTING), draw.choice((0, 1, 1, 2, 9))):
            values = SETTING[name]
            section[name] = draw.choice(values[:2] if draw.random() < 0.8 else values)
        if draw.random() < 0.5:
            section["instruments"] = draw.sample(LISTED[:5] if draw.random() < 0.5 else LISTED, draw.randint(1, 4))
        elif draw.random() < 0.1:
            section["instruments"] = draw.choice(([], {}, "US100", None, [{"epic": f"E{n}", "label": f"e{n}"} for n in range(40)], [{"epic": f"E{n}", "label": f"e{n}"} for n in range(41)]))
        if draw.random() < 0.08:
            section = draw.choice((None, [], [1], "on", 7, False, 0, ""))
        if draw.random() < 0.03:
            admin = {"persistant": draw.choice(("/elsewhere", 7, [1], True))}
        if number < len(TWICE):
            section = {"instruments": TWICE[number]}
        manager = ConfigurationManager.__new__(ConfigurationManager)
        manager.config_data = {"trade": {"config": {"capital_feed": section}}, **({} if admin is None else {"admin": admin})}
        asked = {"section": json.dumps(section), "admin": json.dumps(admin)}
        try:
            read = CapitalSettings.from_config(manager)
        except ValueError as e:
            yield {**asked, "mistake": str(e), "fault": ""}
        except (AttributeError, TypeError) as e:  # 3.14 has other words for the second
            yield {**asked, "mistake": "", "fault": str(e) if isinstance(e, AttributeError) else "TypeError"}
        else:
            yield {
                **asked, "mistake": "", "fault": "", "enabled": read.enabled, "environment": read.environment, "address": read.rest_url,
                "instruments": [[one.epic, one.label] for one in read.instruments], "epics": list(read.epics), "minutes": read.minute_volume,
                "day_files": read.day_files, "quote_files": read.quote_files, "months": read.retention_months, "days": read.day_files_retention_days,
                "quote_days": read.quote_files_retention_days, "alert_after": read.alert_after_seconds, "folder": read.prices_root,
            }
