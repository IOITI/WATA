"""
What WATA's services do with Saxo, from outside: the login they share, their requests and their orders, the stream they
follow. Two small programs do it on demand, one in each language (conformance/drivers), against a stand-in for Saxo.

In Go, the services of a test that has several are in both languages, as they will be on the server while WATA moves.
"""

import concurrent.futures
import datetime
import json
import os
import re
import signal
import threading
import time
import urllib.request

import pytest

from conformance.conftest import needed
from conformance.fakes.saxo import ACCOUNT, CLIENT, KEY, SECRET, Saxo, Turbo, limited, refused
from conformance.fakes.scripted import CUT, Answer
from conformance.harness import HAIR, Runtime, until
from conformance.queues import Queues

ROLE = "saxo"
TELEGRAM = "telegram_channel"
ORDERS = "POST /openapi/trade/v2/orders"
# What the services say of their orders is theirs, not the client's.
THEIRS = re.compile(r"Placing |Order placed|Stop order placed|Cancelling |Order \d+ cancelled|Failed to cancel |Current account balance")


class Login:
    """The row of the tokens, the code handed over and the spool, which the services share."""

    def __init__(self, place):
        self._place = place
        self.folder = os.path.dirname(place.config["authentication"]["persistant"]["token_path"])
        self.spool = os.path.join(self.folder, "token_spool.json")

    def _sealed(self, name: str, value: dict) -> str:
        from src.vault import credentials, keys, sealed

        publics = keys.public_keys(self._keys("trader"))
        return json.dumps(sealed.seal(name, value, {role: publics[role] for role in credentials.SAXO_READERS}))

    def _keys(self, role: str) -> str:
        """The keys as a container has them."""
        folder = os.path.join(self._place.folder, f"keys-of-{role}")
        if not os.path.isdir(folder):
            os.makedirs(folder)
            os.symlink(os.path.join(self._place.keys, role), os.path.join(folder, "own"))
            os.symlink(os.path.join(self._place.keys, "public"), os.path.join(folder, "public"))
        return folder

    def forget(self) -> None:
        self._place.sql("DELETE FROM saxo_token")
        self._place.sql("DELETE FROM saxo_auth_code")
        if os.path.exists(self.spool):
            os.remove(self.spool)

    def put(self, tokens: dict, ago: float = 0) -> dict:
        """Tokens obtained ``ago`` seconds ago."""
        then = datetime.datetime.now(datetime.timezone.utc) - datetime.timedelta(seconds=ago)
        ends = [then + datetime.timedelta(seconds=tokens[name]) for name in ("expires_in", "refresh_token_expires_in")]
        self._place.sql("DELETE FROM saxo_token")
        self._place.sql(
            "INSERT INTO saxo_token (environment, sealed, generation, saved_at, access_expires_at, refresh_expires_at) VALUES ('live', $1::jsonb, 7, $2, $3, $4)",
            self._sealed("saxo.live.tokens", {**tokens, "date_saved": then.replace(tzinfo=None).isoformat()}), then, *ends)
        return tokens

    def hands_over(self, code: str) -> None:
        """What the admin does with the code of a login."""
        self._place.sql(
            "INSERT INTO saxo_auth_code (environment, sealed, submitted_at, submitted_by) VALUES ('live', $1::jsonb, $2, 'the tests')",
            self._sealed("saxo.live.code", {"code": code}), datetime.datetime.now(datetime.timezone.utc))

    @property
    def row(self) -> dict:
        """The row, its tokens opened as the price recorder opens them."""
        from src.vault import keys, sealed

        (row,) = self._place.sql("SELECT * FROM saxo_token")
        opened = row["sealed"] and sealed.open_sealed("saxo.live.tokens", json.loads(row["sealed"]), "price_recorder", keys.private_key(self._keys("price_recorder")))
        return {**row, "sealed": opened}


class Service:
    """A program that does with Saxo what it is asked."""

    def __init__(self, service, log):
        self.service, self._log = service, log

    def do(self, do: str, **arguments):
        """What it gave, or the text ``raised its kind: its words``."""
        request = urllib.request.Request(f"{self.service.url}/do", json.dumps({"do": do, **arguments}).encode(), {"Content-Type": "application/json"})
        with urllib.request.urlopen(request, timeout=60) as answer:
            answered = json.loads(answer.read())
        return f"raised {answered['raised']}" if "raised" in answered else answered["gave"]

    @property
    def told(self) -> dict:
        with urllib.request.urlopen(f"{self.service.url}/told", timeout=10) as answer:
            return json.loads(answer.read())

    def tells(self, true, seconds: float = 10) -> dict:
        """What the stream told, once ``true`` of it."""
        last = {}

        def so():
            last.update(self.told)
            return true(last) and last

        try:
            return until(so, seconds)
        except AssertionError as e:
            raise AssertionError(f"{e}\n{last}\n{self.lines()}") from None

    @property
    def log(self) -> str:
        return self._log()

    def lines(self) -> list[str]:
        """What its log says of Saxo, without the moments nor what follows a line's first one."""
        found = re.findall(r"^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d,\d{3} - (\w+) - (src\.(?:saxo|trade)[\w.]+) - (.*)$", self.log, re.MULTILINE)
        return [f"{level} {name}: {line}" for level, name, line in found if level != "DEBUG" and not THEIRS.match(line)]


@pytest.fixture(scope="module")
def server(place):
    place.tables()
    place.seal("saxo.live.app", {"app_key": KEY, "app_secret": SECRET})
    return place


@pytest.fixture(scope="module")
def queues(server):
    return Queues(needed("WATA_TEST_RABBITMQ"))


def a_saxo() -> Saxo:
    return Saxo([Turbo(211, "Long", 23000, 5.00, 5.02), Turbo(212, "Short", 24000, 3.00, 3.01), Turbo(213, "Long", 22900, 6.10, 6.13)])


@pytest.fixture
def saxo():
    with a_saxo() as api:
        yield api


@pytest.fixture
def login(server):
    found = Login(server)
    found.forget()
    return found


@pytest.fixture
def start(server, saxo, login):
    """Starts a service of a role; ``other`` in the other language, when the tests are the Go's."""
    services = []

    def starting(role: str = "trader", other: bool = False, changes: dict | None = None) -> Service:
        services.append(server.start(role, program="saxo", changes=changes, environment={**saxo.environment, "SAXO_REDIRECT_URL": "https://wata.test/api/saxo/callback"},
                                     runtime=Runtime("python") if other else None).listening())
        before = len(_log(server))
        return Service(services[-1], lambda: _log(server)[before:])

    yield starting
    for service in services:
        if service.process.poll() is None:
            service.process.kill()


def _log(server) -> str:
    try:
        return server.log("wata-saxo")
    except FileNotFoundError:
        return ""


@pytest.fixture
def service(start, saxo, login) -> Service:
    """One that is logged in, and knows its account."""
    login.put(saxo.login())
    one = start()
    assert one.do("account") == [ACCOUNT, CLIENT]
    saxo.asked.clear()
    return one


def at_once(*asked) -> list:
    """What each gives, asked together."""
    with concurrent.futures.ThreadPoolExecutor(len(asked)) as threads:
        return [one.result() for one in [threads.submit(ask) for ask in asked]]


# ── the login ─────────────────────────────────────────────────────


def test_the_token_of_the_row_is_given_as_it_is(start, saxo, login):
    tokens = login.put(saxo.login())
    one = start()
    assert one.do("token") == one.do("token") == tokens["access_token"]
    assert saxo.asked == []
    given = one.do("login")
    assert given["refused"] is None and login.row["generation"] == 7


def test_services_that_find_a_token_at_its_end_renew_it_once(start, saxo, login):
    """A refresh token is good for one use: the first service renews it, and the others take what it wrote."""
    old = login.put(saxo.login(), ago=1081)  # it is renewed two minutes before its end
    services = [start("trader"), start("position_monitor", other=True), start("watchlist_manager")]
    saxo.answers("POST /token", Answer(201, new := saxo.login(), after=1.5))

    assert at_once(*[lambda one=one: one.do("token") for one in services]) == [new["access_token"]] * 3
    (asked,) = saxo.asked
    assert (asked.method, asked.path) == ("POST", "/token")
    assert asked.body.decode() == f"grant_type=refresh_token&refresh_token={old['refresh_token']}&client_id=made-up-app-key&client_secret=made-up%2Fapp%2Bsecret"
    row = login.row
    assert (row["generation"], row["needs_authorization_since"], row["last_refusal"]) == (8, None, None)
    assert {name: row["sealed"][name] for name in new} == new
    assert row["saved_by"] in ("trader", "position_monitor", "watchlist_manager")
    ends = [(row[name] - row["saved_at"]).total_seconds() for name in ("access_expires_at", "refresh_expires_at")]
    assert ends == pytest.approx([1200, 2400], abs=1)


def test_a_lapsed_login_waits_for_a_code_and_says_it_once(start, saxo, login, queues):
    login.put(saxo.login(), ago=2341)
    services = [start("trader"), start("position_monitor", other=True)]
    queues.taken(TELEGRAM)
    waiting = concurrent.futures.ThreadPoolExecutor(2)
    given = [waiting.submit(one.do, "token") for one in services]
    until(lambda: login.row["needs_authorization_since"], 10)
    until(lambda: queues.waiting(TELEGRAM), 10)
    time.sleep(1)
    (lapsed, _), = queues.taken(TELEGRAM)
    assert json.loads(lapsed) == {"message": "🔐 Saxo's login has lapsed (live account): nothing can be bought or sold until someone logs in again. "
                                             "Authorise from the admin (System, Saxo), or run watasaxoauth on the server."}
    assert saxo.asked == []

    login.hands_over(code := saxo.code())
    tokens = [one.result(20) for one in given]
    (asked,) = saxo.of("POST /token")
    assert asked.body.decode() == (f"grant_type=authorization_code&code={code}&redirect_uri=https%3A%2F%2Fwata.test%2Fapi%2Fsaxo%2Fcallback"
                                   "&client_id=made-up-app-key&client_secret=made-up%2Fapp%2Bsecret")
    row = login.row
    assert tokens == [row["sealed"]["access_token"]] * 2
    assert (row["generation"], row["needs_authorization_since"]) == (8, None)
    until(lambda: queues.waiting(TELEGRAM), 10)
    assert [json.loads(said) for said, _ in queues.taken(TELEGRAM)] == [{"message": "✅ Saxo's login renewed (live account): trading can go on."}]


def test_a_login_saxo_refuses_to_renew_is_said_without_its_token(start, saxo, login):
    old = login.put(saxo.login(), ago=1100)
    one = start()
    saxo.answers("POST /token", Answer(503), Answer(400, {"error": "invalid_grant", "error_description": f"{old['refresh_token']} was used"}))
    assert one.do("token") == "raised Exception: Failed to renew token"
    first, second = saxo.asked  # a server that is not well is asked again, a refusal is one
    assert first.body == second.body and second.at - first.at >= 1 - HAIR
    refused = one.do("login")["refused"]
    assert refused == login.row["last_refusal"] and "invalid_grant" in refused and old["refresh_token"] not in refused
    assert "invalid_grant" in one.log and old["refresh_token"] not in one.log
    assert login.row["generation"] == 7 and login.row["sealed"]["refresh_token"] == old["refresh_token"]


def test_a_renewal_the_database_does_not_take_is_kept_beside(server, start, saxo, login):
    """The refresh token before is spent: these are the only tokens left, whichever service reads them."""
    login.put(saxo.login(), ago=1100)
    with server.a_way_to_the_database() as (way, address):
        one = start(changes={"postgresql.dsn": address})
        saxo.answers("POST /token", Answer(201, new := saxo.login(), after=1.5))
        with concurrent.futures.ThreadPoolExecutor(1) as asking:
            given = asking.submit(one.do, "token")
            until(lambda: saxo.asked, 10)
            way.close()
            assert given.result(40) == new["access_token"]
        assert login.row["generation"] == 7
        assert os.stat(login.spool).st_mode & 0o777 == 0o600
        spooled = open(login.spool, encoding="utf-8").read()
        assert json.loads(spooled)["generation"] == 8 and new["refresh_token"] not in spooled

        others = [start("position_monitor", other=True), start("watchlist_manager")]
        assert [other.do("token") for other in others] == [new["access_token"]] * 2
        assert len(saxo.asked) == 1

    # Near the end of these, whoever renews them writes them in the row first, then those they are renewed into.
    _older(login, new, 1100)
    renewed = start("price_recorder", other=True).do("token")
    assert saxo.asked[-1].body.decode().split("&")[1] == f"refresh_token={new['refresh_token']}"
    row = login.row
    assert (row["generation"], row["sealed"]["access_token"]) == (9, renewed) and renewed != new["access_token"]
    assert not os.path.exists(login.spool)


def _older(login: Login, tokens: dict, ago: float) -> None:
    """The spool's tokens, as if they were obtained ``ago`` seconds ago."""
    then = datetime.datetime.now(datetime.timezone.utc) - datetime.timedelta(seconds=ago)
    envelope = login._sealed("saxo.live.tokens", {**tokens, "date_saved": then.replace(tzinfo=None).isoformat()})
    with open(login.spool, "w", encoding="utf-8") as spool:
        json.dump({"environment": "live", "generation": 8, "sealed": json.loads(envelope)}, spool)


def test_a_service_killed_as_saxo_renews_leaves_the_lock_free(start, saxo, login):
    old = login.put(saxo.login(), ago=1100)
    killed, other = start("trader"), start("position_monitor", other=True)
    saxo.answers("POST /token", Answer(201, saxo.login(), after=30))
    threading.Thread(target=lambda: _quietly(killed.do, "token"), daemon=True).start()
    until(lambda: saxo.asked, 10)
    killed.service.process.send_signal(signal.SIGKILL)
    killed.service.process.wait(10)
    asked = time.monotonic()
    token = other.do("token")
    assert time.monotonic() - asked < 5
    assert login.row["sealed"]["access_token"] == token != old["access_token"] and login.row["generation"] == 8


def test_a_service_stopped_as_saxo_renews_writes_it_first(start, saxo, login):
    login.put(saxo.login(), ago=1100)
    one = start()
    saxo.answers("POST /token", Answer(201, new := saxo.login(), after=2))
    threading.Thread(target=lambda: _quietly(one.do, "token"), daemon=True).start()
    until(lambda: saxo.asked, 10)
    one.service.stop()
    row = login.row
    assert (row["generation"], row["sealed"]["access_token"]) == (8, new["access_token"])


def _quietly(do, *asked) -> None:
    try:
        do(*asked)
    except (OSError, ValueError):  # it is killed meanwhile
        pass


# ── the requests ──────────────────────────────────────────────────


def test_an_order_and_what_becomes_of_it(service, saxo):
    number = service.do("order", side="Buy", uic=211, amount=12)
    (order,) = saxo.asked
    assert (order.method, order.path) == ("POST", "/openapi/trade/v2/orders")
    assert order.body == (b'{"Uic": 211, "AssetType": "MiniFuture", "Amount": 12, "BuySell": "Buy", "ManualOrder": false, "OrderType": "Market", '
                          b'"AmountType": "Quantity", "OrderDuration": {"DurationType": "DayOrder"}, "AccountKey": "AbC|dE=="}')
    assert order.headers["content-type"] == "application/json"
    assert re.fullmatch(r"[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}", order.headers["x-request-id"])

    (held,) = service.do("positions")
    assert held == saxo.positions[held["PositionId"]] and held["PositionBase"]["SourceOrderId"] == number
    assert [service.do("spending"), service.do("worth")] == pytest.approx([1000 - 12 * 5.02, 1000 - 12 * 0.02])
    sold = service.do("order", side="Sell", uic=211, amount=12)
    assert service.do("positions") == [] and int(sold) > int(number)
    assert service.do("closed", top=5, skip=0) == [[held["PositionId"], 12, 5.02, 5.0, -0.24]]
    assert service.do("closed", top=5, skip=1) == []


def test_orders_leave_a_second_apart_each_under_its_own_name(service, saxo):
    numbers = at_once(*[lambda uic=uic: service.do("order", side="Buy", uic=uic, amount=2) for uic in (211, 211, 212)], lambda: service.do("positions"))[:3]
    orders = saxo.of(ORDERS)
    assert len(set(numbers)) == len({one.headers["x-request-id"] for one in orders}) == len(orders) == 3
    assert all(later.at - sooner.at > 1 for sooner, later in zip(orders, orders[1:]))
    assert len(saxo.positions) == 3
    assert saxo.of("GET /openapi/port/v1/positions/me")[0].at < orders[1].at  # what is no order does not wait


def test_a_limit_that_ran_out_is_waited_and_the_same_request_sent_again(service, saxo):
    saxo.answers(ORDERS, limited("SessionOrders", 2))
    number = service.do("order", side="Buy", uic=211, amount=3)
    first, second = saxo.of(ORDERS)
    assert number.isdigit() and second.at - first.at >= 2 - HAIR
    assert (first.body, first.headers["x-request-id"]) == (second.body, second.headers["x-request-id"])

    saxo.answers("GET /openapi/port/v1/balances", limited("Session", 1))
    assert service.do("spending") == pytest.approx(1000 - 3 * 5.02)
    first, second = saxo.of("GET /openapi/port/v1/balances")
    assert 1 - HAIR <= second.at - first.at < 5

    saxo.answers("GET /openapi/port/v1/positions/me", limited("AppDay", 3000))
    assert service.do("positions").startswith("raised SaxoApiError: ")
    assert len(saxo.of("GET /openapi/port/v1/positions/me")) == 1  # the day's is not waited for

    saxo.answers(ORDERS, limited("SessionOrders", 1), limited("SessionOrders", 1))
    assert service.do("order", side="Buy", uic=211, amount=3).startswith("raised OrderPlacementError: ")
    assert len(saxo.of(ORDERS)) == 4  # once more, and no more


# What an order may come to, each with what is said of it.
ENDS = {
    "no funds": (refused("InsufficientFunds", "Insufficient funds"), "InsufficientFunds"),
    "not at the top level": (Answer(400, {"ErrorCode": "InsufficientFunds", "Message": "Insufficient funds"}), "Insufficient funds"),
    "the token refused": (Answer(401), "401"),
    "not found": (Answer(404, "no such thing"), "404"),
    "Saxo is not well": (Answer(503, "<html>later</html>"), "503"),
    "taken, but not as an order is": (Answer(202, {"OrderId": "77"}), "202"),
    "without its number": (Answer(200, {"Orders": []}), "OrderId"),
    "no word": (CUT, "ApiRequestException"),
    "half a word": (Answer(200, {"OrderId": "77"}, whole=False), "ApiRequestException"),
    "not JSON": (Answer(200, "<html>"), ""),
}


@pytest.mark.parametrize("end", ENDS)
def test_an_order_is_never_sent_twice_whatever_becomes_of_it(service, saxo, runtime, end):
    answer, said = ENDS[end]
    saxo.answers(ORDERS, answer)
    raised, sent = service.do("order", side="Buy", uic=211, amount=3), saxo.of(ORDERS)
    # Two faults that the Go does not have (docs/go-port/README.md).
    if runtime.name == "go" and end == "the token refused":  # which made nothing: it leaves once more, with the login's next one
        assert raised.isdigit() and len({one.headers["x-request-id"] for one in sent}) == 1
        assert len(sent) == len({one.headers["authorization"] for one in sent}) == 2
    elif runtime.name == "go" and end == "taken, but not as an order is":
        assert raised == "77" and len(sent) == 1
    else:
        assert raised.startswith("raised ") and said in raised
        assert ACCOUNT not in raised and CLIENT not in raised and "access-" not in raised
        assert len(sent) == 1
    time.sleep(1)
    assert service.do("order", side="Buy", uic=211, amount=3).isdigit()  # and the next goes as if nothing had been


def test_a_stop_rests_on_a_position_and_is_cancelled(service, saxo):
    service.do("order", side="Buy", uic=211, amount=4)
    (position,) = saxo.positions
    time.sleep(1)
    stop = service.do("stop", position=position, uic=211, amount=4, price=4.2)
    assert service.do("working") == [[stop, "Sell", 211]]
    assert service.do("order", side="Sell", uic=211, amount=4).startswith("raised OrderPlacementError: ")  # Saxo sells a thing once
    assert service.do("cancel", orders=stop) is None
    assert saxo.asked[-1].path == f"/openapi/trade/v2/orders/{stop}?AccountKey=AbC%7CdE%3D%3D"
    assert service.do("working") == []
    assert service.do("cancel", orders=stop).startswith("not cancelled: SaxoApiError: ")


def test_the_level_of_the_session_is_asked_for(service, saxo):
    assert service.do("level") == "OrdersOnly"
    assert service.do("full") is None
    assert service.do("level") == "FullTradingAndChat"
    assert saxo.of("PATCH ")[0].json == {"TradeLevel": "FullTradingAndChat"}


# ── the stream ────────────────────────────────────────────────────


@pytest.fixture
def followed(service, saxo) -> Service:
    """A service that follows a position it holds, and the prices of three turbos."""
    service.do("order", side="Buy", uic=211, amount=5)
    service.do("stream", positions=True, authorise=900)
    service.tells(lambda told: len(told["positions"]) == 1)
    service.do("follow", wanted={"longs": [211, 213], "shorts": [212]})
    service.tells(lambda told: set(told["prices"]) == {"longs", "shorts"})
    saxo.asked.clear()
    return service


def ids(told: dict) -> list[str]:
    return [one["PositionId"] for one in told["positions"]]


def bids(told: dict) -> dict:
    return {str(row["Uic"]): row["Quote"]["Bid"] for rows in told["prices"].values() for row in rows}


def test_what_is_held_and_quoted_is_followed(followed, saxo):
    saxo.quotes(211, 5.5, 5.52)
    told = followed.tells(lambda told: bids(told)["211"] == 5.5 and told["positions"][0]["PositionView"]["Bid"] == 5.5)
    assert told["positions"] == list(saxo.positions.values())  # what changed, in what was known
    assert [row["Quote"]["MarketState"] for row in told["prices"]["longs"]] == ["Open", "Open"]
    time.sleep(1)
    followed.do("order", side="Buy", uic=212, amount=5)
    told = followed.tells(lambda told: len(told["positions"]) == 2)
    assert ids(told) == list(saxo.positions)

    saxo.sells(ids(told)[0])  # Saxo says so by __meta_deleted, and says nothing more of it
    assert ids(followed.tells(lambda told: len(told["positions"]) == 1)) == list(saxo.positions)
    assert followed.do("forget", positions=[*saxo.positions, "1"]) == list(saxo.positions)
    assert followed.tells(lambda told: not told["positions"])["connected"]
    assert saxo.of("POST /openapi/port") == saxo.of("DELETE ") == []


def test_a_message_comes_whole_however_it_is_cut(followed, saxo):
    longs, shorts = saxo.references("infoprices")
    saxo.tells((longs, {"Data": [{"Uic": 211, "Quote": {"Bid": 5.1}}]}), (shorts, [{"Uic": 212, "Quote": {"Bid": 3.1}}]), (longs, {"Uic": 213, "Quote": {"Bid": 6.2}}), pieces=5)
    told = followed.tells(lambda told: bids(told) == {"211": 5.1, "213": 6.2, "212": 3.1})
    assert [row["Quote"]["Ask"] for row in told["prices"]["longs"]] == [5.02, 6.13]
    saxo.tells(("nobody's", [{"Uic": 212}]), ("_heartbeat", {"Heartbeats": [{"Reason": "NoNewData", "OriginatingReferenceId": longs}]}))
    saxo.tells((longs, {"Data": [{"Uic": 211, "Quote": {"Ask": None, "Bid": 5.2}}]}))
    told = followed.tells(lambda told: bids(told)["211"] == 5.2)
    assert "Ask" not in told["prices"]["longs"][0]["Quote"]


@pytest.mark.parametrize("closed", [None, 1001])
def test_a_connection_lost_goes_on_from_the_last_message_read(followed, saxo, closed):
    saxo.quotes(211, 5.6, 5.62)
    followed.tells(lambda told: bids(told)["211"] == 5.6)
    read = max(len(feed.said) for feed in saxo.feeds.values())
    saxo.drops(closed, "going away" if closed else "")
    saxo.quotes(212, 3.3, 3.31)  # nobody hears it
    saxo.sells(next(iter(saxo.positions)))
    told = followed.tells(lambda told: bids(told)["212"] == 3.3 and not told["positions"])
    assert told["connected"] and told["subscriptions"] == [2, 2]
    (back,) = saxo.asked  # nothing is asked again but the connection
    context, = saxo.feeds
    assert re.fullmatch(rf"/oapi/streaming/ws/connect\?authorization=BEARER\+access-\d+&contextId={context}&messageid={read}", back.path)


def test_a_connection_that_does_not_open_is_tried_again(followed, saxo, runtime):
    saxo.answers("GET /oapi/streaming/ws/connect", CUT, Answer(503), Answer(401))
    saxo.drops()
    followed.tells(lambda told: told["connected"] and saxo.connected() == 1)
    tries = [one.at for one in saxo.of("GET /oapi/streaming/ws/connect")]
    assert len(tries) == 4 and tries[1] - tries[0] >= 0.2 and tries[2] - tries[1] >= 0.4 and tries[3] - tries[2] >= 0.8
    others = [one.method + " " + one.path.split("/")[-1].split("?")[0] for one in saxo.asked if one not in saxo.of("GET /oapi/streaming/ws/connect")]
    if runtime.name == "python":
        assert others == []
    else:  # another token for the one refused; and what is followed asked for anew, nothing having been read on the connection before
        until(lambda: len(saxo.asked) >= 11)
        others = [one.method for one in saxo.asked if one not in saxo.of("GET /oapi/streaming/ws/connect")]
        assert others[0] == "POST" and others.count("POST") == 4 and others.count("DELETE") == 3
    saxo.quotes(212, 3.4, 3.41)
    followed.tells(lambda told: bids(told)["212"] == 3.4)


def test_a_subscription_saxo_wants_made_again_is(followed, saxo):
    longs, shorts = saxo.references("infoprices")
    saxo.turbos[211].bid = 5.7  # what the new one begins with
    saxo.answers("DELETE /openapi/trade/v1/infoprices", Answer(202, after=1))
    saxo.tells(("_resetsubscriptions", {"TargetReferenceIds": [longs]}))
    until(lambda: saxo.of("DELETE "), 5)
    saxo.tells(("_resetsubscriptions", {"TargetReferenceIds": [longs]}))  # asked twice, it is made again once
    saxo.quotes(212, 3.5, 3.51)
    assert bids(followed.tells(lambda told: bids(told)["212"] == 3.5, 0.9))["211"] == 5.0  # the others are read meanwhile
    followed.tells(lambda told: bids(told)["211"] == 5.7)
    time.sleep(0.5)
    context, = saxo.feeds
    assert [f"{one.method} {one.path}" for one in saxo.asked] == [
        f"DELETE /openapi/trade/v1/infoprices/subscriptions/{context}/longs", "POST /openapi/trade/v1/infoprices/subscriptions"]
    assert saxo.asked[1].json["ReferenceId"] == "longs"


def test_all_the_subscriptions_are_made_again(followed, saxo):
    (before,) = saxo.references("positions")
    (held,) = saxo.positions.values()
    held["PositionView"]["Bid"] = 4.9  # which the stream did not say
    saxo.tells(("_resetsubscriptions", {"TargetReferenceIds": []}))
    followed.tells(lambda told: told["positions"][0]["PositionView"]["Bid"] == 4.9)
    until(lambda: len(saxo.asked) >= 6, 10)
    (after,) = saxo.references("positions")
    assert after != before and sorted(saxo.references("infoprices")) == ["longs", "shorts"]
    assert [one.method for one in saxo.asked] == ["DELETE", "POST"] * 3
    assert followed.told["subscriptions"] == [2, 2]


def test_a_slow_reader_of_positions_holds_up_nothing(followed, saxo):
    """It is told of the positions as they are once it is ready, not of each change; and the prices do not wait for it."""
    before = followed.told["tells"]
    followed.do("slowly", seconds=1.5)
    for i in range(10):
        saxo.quotes(211, 5 + i / 10, 5.02 + i / 10)
        time.sleep(0.05)
    assert followed.tells(lambda told: bids(told)["211"] == 5.9, 0.7)["positions"][0]["PositionView"]["Bid"] == 5.0
    told = followed.tells(lambda told: told["positions"][0]["PositionView"]["Bid"] == 5.9)
    assert told["tells"] - before <= 3


def test_a_token_renewed_goes_to_the_stream_and_to_the_requests(start, saxo, login):
    first = login.put(saxo.login(), ago=1074)["access_token"]  # six seconds before it is renewed
    service = start()
    service.do("account")
    service.do("stream", positions=False, authorise=0.5)
    service.do("follow", wanted={"shorts": [212]})
    service.tells(lambda told: told["prices"])
    given = until(lambda: saxo.of("PUT "), 5)[0]
    context, = saxo.feeds
    assert (given.path, given.headers["authorization"]) == (f"/oapi/streaming/ws/authorize?contextid={context}", f"Bearer {first}")
    until(lambda: saxo.of("PUT ")[-1].headers["authorization"] != f"Bearer {first}", 10)
    renewed = f"Bearer {login.row['sealed']['access_token']}"
    assert saxo.of("PUT ")[-1].headers["authorization"] == renewed
    service.do("level")
    assert saxo.of("GET /openapi/root")[-1].headers["authorization"] == renewed
    assert len(saxo.of("POST /token")) == 1 and saxo.references("positions") == []


def test_the_prices_followed_are_those_asked_for_last(followed, saxo):
    followed.do("follow", wanted={"shorts": [212], "longs": [213]})
    assert [f"{one.method} {one.path.rsplit('/', 1)[1]}" for one in saxo.asked] == ["DELETE longs", "POST subscriptions"]
    assert saxo.asked[1].json["Arguments"]["Uics"] == "213"
    assert [row["Uic"] for row in followed.told["prices"]["longs"]] == [213]
    followed.do("follow", wanted={})
    assert saxo.references("infoprices") == [] and followed.told["subscriptions"] == [0, 0]


def test_a_stop_takes_everything_away(followed, saxo):
    followed.do("end")
    assert saxo.references("infoprices") == saxo.references("positions") == []
    until(lambda: saxo.connected() == 0, 5)
    told = followed.tells(lambda told: told["ended"])
    assert not told["connected"]
    followed.do("end")  # twice is as once


def test_a_login_made_elsewhere_ends_the_stream(followed, saxo):
    saxo.tells(("_disconnect", {}))
    saxo.quotes(212, 3.6, 3.61)
    followed.tells(lambda told: told["ended"])
    time.sleep(1.5)
    assert saxo.of("GET /oapi/streaming") == []
    followed.do("end")
    assert saxo.references("infoprices") == []


# ── both languages side by side ───────────────────────────────────


def a_day(service: Service, saxo: Saxo, login: Login) -> list:
    """One thing after the other, each settled before the next: all that was given and told."""
    gave = []

    def do(*asked, **arguments):
        gave.append((*asked, service.do(*asked, **arguments)))

    def told(true):
        gave.append(service.tells(true))

    login.put(saxo.login())
    do("account")
    do("login")
    do("level")
    do("full")
    do("spending")
    do("worth")
    do("instruments", keywords="long")
    do("quotes", uics="211,212,213")
    do("order", side="Buy", uic=211, amount=5)
    do("positions")
    do("stream", positions=True, authorise=900)
    told(lambda one: len(one["positions"]) == 1)
    do("follow", wanted={"longs": [211, 213], "shorts": [212]})
    told(lambda one: len(one["prices"]) == 2)
    saxo.quotes(211, 5.25, 5.27)
    told(lambda one: bids(one)["211"] == 5.25 and one["positions"][0]["PositionView"]["Bid"] == 5.25)
    for uic, amount in ((212, 1.5), (999, 1), (211, 10000)):
        time.sleep(1.1)
        do("order", side="Buy", uic=uic, amount=amount)
    told(lambda one: len(one["positions"]) == 2)
    saxo.answers("GET /openapi/port/v1/balances", Answer(500, {"Message": "no luck"}), CUT, Answer(200, {"SpendingPower": 12.5}, whole=False), Answer(200, {}))
    for wanted in ("spending", "worth", "spending", "worth"):
        do(wanted)
    saxo.answers("GET /openapi/port/v1/positions/me", limited("Session", 1), limited("AppDay", 3000))
    do("positions")
    do("positions")
    first, second = saxo.positions
    time.sleep(1.1)
    do("stop", position=first, uic=211, amount=5, price=4.0)
    do("working")
    do("cancel", orders=",".join(saxo.resting))
    do("cancel", orders="1,2")
    saxo.tells(("_resetsubscriptions", {"TargetReferenceIds": ["shorts"]}))
    until(lambda: len(saxo.of("POST /openapi/trade/v1/infoprices/subscriptions")) == 3)
    saxo.quotes(212, 3.2, 3.21)
    told(lambda one: bids(one)["212"] == 3.2 and one["positions"][1]["PositionView"]["Bid"] == 3.2)
    saxo.drops(1001, "bye")
    told(lambda one: one["connected"] and saxo.connected() == 1)
    saxo.sells(first)
    told(lambda one: len(one["positions"]) == 1)
    time.sleep(1.1)
    saxo.answers(ORDERS, limited("SessionOrders", 1))
    do("order", side="Sell", uic=212, amount=1.5)
    told(lambda one: not one["positions"])
    do("closed", top=500, skip=0)
    do("follow", wanted={"longs": [211]})
    do("end")
    return gave


LEFT_OUT = {"host", "connection", "upgrade", "sec-websocket-key", "sec-websocket-version", "sec-websocket-extensions"}


def test_a_day_is_the_same_in_both_languages(server, start, login, runtime):
    """Every request with its headers, every answer read, every line said."""
    if runtime.name == "python":
        pytest.skip("the other language is Go's")
    seen = []
    for other in (True, False):
        login.forget()
        with a_saxo() as saxo:
            started = server.start("trader", program="saxo", environment=saxo.environment, runtime=Runtime("python") if other else None).listening()
            before = len(_log(server))
            service = Service(started, lambda: _log(server)[before:])
            gave = a_day(service, saxo, login)
            asked = [f"{one.method} {one.path}\n{json.dumps({name: value for name, value in sorted(one.headers.items()) if name not in LEFT_OUT}, indent=1)}\n{one.body.decode()}"
                     for one in saxo.asked]
            seen.append([_told_apart([json.dumps(one, indent=1) for one in gave]), _told_apart(asked), _told_apart(service.lines())])
            started.stop()
    for name, python, go in zip(("given", "asked", "said"), *seen):
        assert go == python, f"what is {name}"


def _told_apart(texts: list[str]) -> list[str]:
    """What is new each time by the order in which it came (names made up), or left out: moments, and which Python this is."""
    names: dict[str, str] = {}

    def told(text: str) -> str:
        text = re.sub(r"\d{4}-\d\d-\d\dT[\d:.]+(\+00:00|Z)", "<moment>", text)
        text = re.sub(r"(Python/3\.|127\.0\.0\.1:)\d+", r"\1<n>", text)
        return re.sub(r"\b(ctx|pos)-[0-9a-f]{12}\b|\b[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f-]{21}\b", lambda found: names.setdefault(found[0], f"<name {len(names) + 1}>"), text)

    return [told(text) for text in texts]
