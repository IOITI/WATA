"""
The watchlist manager, from outside: the turbo it says to buy, what it asks of Saxo for it, and what it does when Saxo, its
stream or the database fail it.
"""

import json
import re
import signal
import urllib.error
import urllib.parse
import urllib.request

import pytest

from conformance.fakes.saxo import ACCOUNT, CLIENT, KEY, SECRET, Saxo, Turbo
from conformance.fakes.scripted import Answer
from conformance.harness import Runtime, until
from conformance.services.test_saxo import Login

ROLE = "watchlist_manager"
INDEX = 1909050
SEARCH, PRICES = "GET /openapi/ref/v1/instruments/?", "GET /openapi/trade/v1/infoprices/list"
FOLLOW, LEAVE = "POST /openapi/trade/v1/infoprices/subscriptions", "DELETE /openapi/trade/v1/infoprices/subscriptions"
KEPT = "trade.config.watchlist_manager."
STOPPED = (0, -signal.SIGTERM)  # uvicorn, once it has stopped, ends by the signal it was given


def a_market() -> Saxo:
    """Three turbos to buy when the index rises, one of them too cheap; two when it falls, of another kind."""
    return Saxo([
        Turbo(211, "Long", 23000, 5.00, 5.02, underlying=INDEX), Turbo(213, "Long", 22900, 6.10, 6.13, underlying=INDEX), Turbo(215, "Long", 23300, 3.00, 3.01, underlying=INDEX),
        Turbo(212, "Short", 24000, 4.50, 4.52, "WarrantOpenEndKnockOut", INDEX), Turbo(214, "Short", 24200, 6.50, 6.53, "WarrantOpenEndKnockOut", INDEX),
    ])


class Watchlist:
    """The service, as the trader and the admin see it."""

    def __init__(self, service):
        self.service = service

    def ask(self, path: str, **query) -> tuple[int, dict]:
        """The status of an answer, and its body, its moments left out."""
        try:
            with urllib.request.urlopen(f"{self.service.url}{path}?{urllib.parse.urlencode(query)}", timeout=10) as answer:
                status, body = answer.status, answer.read()
        except urllib.error.HTTPError as refusal:
            status, body = refusal.code, refusal.read()
        return status, json.loads(re.sub(rb'"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ"', b'"a moment"', body))

    def best(self, direction: str, **query) -> dict | None:
        status, best = self.ask("/watchlist/best", **(query or {"indice": "us100"}), direction=direction)
        assert status in (200, 404), (status, best)
        return best if status == 200 else None

    def buys(self, direction: str) -> tuple | None:
        """The turbo to buy now, its bid and its ask."""
        best = self.best(direction)
        turbo = best and best["selected_instrument"]
        return turbo and (turbo["uic"], turbo["latest_bid"], turbo["latest_ask"])

    def will_buy(self, direction: str, turbo: tuple | None) -> None:
        until(lambda: self.buys(direction) == turbo or None, 10)

    @property
    def health(self) -> dict:
        return self.ask("/healthz")[1]


@pytest.fixture(scope="module")
def server(place):
    place.tables()
    place.seal("saxo.live.app", {"app_key": KEY, "app_secret": SECRET})
    return place


@pytest.fixture
def saxo():
    with a_market() as api:
        yield api


@pytest.fixture
def starting(server, saxo):
    """Starts the service, logged in."""
    login, services = Login(server), []
    login.forget()
    login.put(saxo.login())

    def start(changes: dict | None = None, runtime: Runtime | None = None):
        services.append(server.start(ROLE, changes=changes, environment=saxo.environment, runtime=runtime))
        return services[-1]

    yield start
    for service in services:
        if service.process.poll() is None:
            service.process.kill()


@pytest.fixture
def watched(starting, saxo) -> Watchlist:
    """It is there, and follows the prices."""
    found = Watchlist(starting().listening())
    until(lambda: len(saxo.references("infoprices")) == 2)
    return found


def test_the_turbo_to_buy_is_ready_as_soon_as_it_answers(watched, saxo):
    status, health = watched.ask("/healthz")
    assert (status, health) == (200, {
        "service": "watchlist_manager", "ready": True, "configured_targets": 2, "warm_entries": 2, "stale_entries": 0, "active_stream_subscriptions": 2,
        "desired_stream_subscriptions": 2, "refresh_interval_seconds": 300, "stale_after_seconds": 330, "last_refresh_started_at": "a moment",
        "last_refresh_completed_at": "a moment", "last_refresh_errors": {}})
    best = watched.best("long")
    assert list(best) == ["input_criteria", "selected_instrument", "watchlist"]
    assert best["input_criteria"] == {"exchange_id": "CATS_SAXO", "underlying_uics": str(INDEX), "keywords": "long"}
    turbo = best["selected_instrument"]
    assert (turbo["uic"], turbo["asset_type"], turbo["latest_ask"], turbo["latest_bid"]) == (211, "MiniFuture", 5.02, 5.0)
    assert (turbo["description"], turbo["symbol"], turbo["currency"]) == ("NASDAQ100 MINI Long 23000 SG", "T211:xpar", "EUR")
    assert best["watchlist"] == {
        "source": "background-watchlist-manager", "indice": "us100", "underlying_uic": str(INDEX), "direction": "long", "cached_at": "a moment",
        "price_last_updated_at": "a moment", "search_refreshed_at": "a moment", "stale_after_seconds": 330, "stale": False, "last_refresh_completed_at": "a moment"}
    assert watched.best("long", underlying_uic=INDEX) == best
    assert watched.buys("short") == (212, 4.5, 4.52)

    asked = sorted(urllib.parse.parse_qs(urllib.parse.urlsplit(one.path).query)["Keywords"][0] for one in saxo.of(SEARCH))
    assert asked == ["long", "short"]
    follows = sorted((one.json for one in saxo.of(FOLLOW)), key=lambda one: one["ReferenceId"])
    assert [(one["ReferenceId"], one["RefreshRate"], one["Arguments"]) for one in follows] == [
        ("wl-us100-l-2485ab901f", 1000, {"AccountKey": ACCOUNT, "AssetType": "MiniFuture", "FieldGroups": ["Quote", "DisplayAndFormat", "InstrumentPriceDetails", "Commissions"], "Uics": "215,211,213"}),
        ("wl-us100-s-" + follows[1]["ReferenceId"][-10:], 1000,
         {"AccountKey": ACCOUNT, "AssetType": "WarrantOpenEndKnockOut", "FieldGroups": ["Quote", "DisplayAndFormat", "InstrumentPriceDetails", "Commissions"], "Uics": "212,214"})]


def test_the_turbo_to_buy_follows_the_quotes(watched, saxo):
    saxo.quotes(211, 5.40, 5.42)
    watched.will_buy("long", (211, 5.4, 5.42))
    saxo.quotes(215, 4.10, 4.11)  # not too cheap any more
    watched.will_buy("long", (215, 4.1, 4.11))
    best = watched.best("long")["selected_instrument"]
    assert best["subscription_reference_id"] == "wl-us100-l-2485ab901f" and best["subscription_context_id"].startswith("ctx-")
    assert best["commissions"] == {"CostBuy": 2.5, "CostSell": 2.5}
    for uic in (211, 213, 215):
        saxo.quotes(uic, 2.0, 2.01)
    watched.will_buy("long", None)
    assert watched.ask("/watchlist/best", indice="us100", direction="long") == (404, {"detail": "No cached turbo available for the requested key"})
    assert watched.health["warm_entries"] == 2  # searched and followed, though none can be bought
    assert watched.buys("short") == (212, 4.5, 4.52)
    saxo.quotes(213, 7.0, 7.02)
    watched.will_buy("long", (213, 7.0, 7.02))


def test_a_turbo_with_no_market_or_a_late_price_is_not_to_buy(watched, saxo):
    (one,) = [reference for reference in saxo.references("infoprices") if "-l-" in reference]
    saxo.tells((one, {"Data": [{"Uic": 211, "Quote": {"MarketState": "Closed"}}]}))
    watched.will_buy("long", (213, 6.1, 6.13))
    saxo.tells((one, {"Data": [{"Uic": 213, "Quote": {"DelayedByMinutes": 15}}]}))
    watched.will_buy("long", None)
    saxo.tells((one, {"Data": [{"Uic": 211, "Quote": {"MarketState": "Open"}}, {"Uic": 213, "Quote": {"DelayedByMinutes": 0}}]}))
    watched.will_buy("long", (211, 5.0, 5.02))


def test_the_widest_spread_is_the_configurations(starting, saxo):
    saxo.turbos[211].bid = 4.80  # 4.4 % under its ask
    watched = Watchlist(starting({"trade.config.turbo_preference.max_spread_percent": 1}).listening())
    assert watched.buys("long") == (213, 6.1, 6.13)
    until(lambda: len(saxo.references("infoprices")) == 2)
    saxo.quotes(213, 5.9, 6.13)
    watched.will_buy("long", None)
    saxo.quotes(211, 5.0, 5.02)
    watched.will_buy("long", (211, 5.0, 5.02))


@pytest.mark.parametrize("query, status, said", [
    ({"direction": "long"}, 400, "Either 'indice' or 'underlying_uic' must be provided"),
    ({"direction": "short", "indice": "", "underlying_uic": ""}, 400, "Either 'indice' or 'underlying_uic' must be provided"),
    ({"direction": "long", "indice": "dax"}, 404, "No cached turbo available for the requested key"),
    ({"direction": "long", "underlying_uic": "77"}, 404, "No cached turbo available for the requested key"),
    ({"direction": "Long", "indice": "us100"}, 422, [{"type": "string_pattern_mismatch", "loc": ["query", "direction"], "msg": "String should match pattern '^(long|short)$'",
                                                      "input": "Long", "ctx": {"pattern": "^(long|short)$"}}]),
    ({"indice": "us100"}, 422, [{"type": "missing", "loc": ["query", "direction"], "msg": "Field required", "input": None}]),
])
def test_what_is_asked_amiss_is_refused(asked_amiss, query, status, said):
    assert asked_amiss.ask("/watchlist/best", **query) == (status, {"detail": said})


@pytest.fixture(scope="module")
def asked_amiss(server):
    """One that is only asked, for the tests that change nothing."""
    login = Login(server)
    login.forget()
    with a_market() as saxo:
        login.put(saxo.login())
        yield Watchlist(server.start(ROLE, environment=saxo.environment).listening())


def test_it_answers_once_it_has_searched(starting, saxo):
    saxo.answers(PRICES, *[Answer(503, "", after=1.5)] * 2)
    service = starting()
    until(lambda: len(saxo.of(PRICES)) == 2)
    with pytest.raises(OSError):
        Watchlist(service).ask("/healthz")
    assert Watchlist(service.listening()).buys("long") == (211, 5.0, 5.02)


def test_a_search_that_fails_keeps_what_the_one_before_found(starting, saxo):
    watched = Watchlist(starting({KEPT + "refresh_interval_seconds": 2, KEPT + "stale_after_seconds": 3}).listening())
    until(lambda: len(saxo.references("infoprices")) == 2)
    saxo.answers(SEARCH, *[Answer(500, {"Message": "no luck"})] * 2)
    errors = until(lambda: watched.health["last_refresh_errors"])
    assert errors == dict.fromkeys(["us100:long", "us100:short"], "SaxoApiError: Saxo API Error (500): no luck (Status: 500) (Saxo: no luck)")
    assert watched.health["warm_entries"] == 2
    saxo.quotes(211, 5.3, 5.32)
    watched.will_buy("long", (211, 5.3, 5.32))
    until(lambda: not watched.health["last_refresh_errors"])
    assert watched.buys("long") == (211, 5.3, 5.32)
    assert [line for line in watched.service.lines("WARNING") if "Watchlist refresh" in line] == [
        f"src.watchlist_manager.manager: Watchlist refresh failed for indice=us100 direction={way} underlying={INDEX}: Saxo API Error (500): no luck (Status: 500) (Saxo: no luck)"
        for way in ("long", "short")]


def test_a_new_search_follows_the_turbos_it_finds(starting, saxo):
    watched = Watchlist(starting({KEPT + "refresh_interval_seconds": 2}).listening())
    until(lambda: len(saxo.references("infoprices")) == 2)
    before = len(saxo.of(FOLLOW))
    saxo.turbos[217] = Turbo(217, "Long", 23100, 4.20, 4.21, underlying=INDEX)
    watched.will_buy("long", (217, 4.2, 4.21))
    until(lambda: len(saxo.of(FOLLOW)) > before)
    assert [one.json["Arguments"]["Uics"] for one in saxo.of(FOLLOW)[before:]] == ["217,211,213,215"] or \
        [sorted(one.json["Arguments"]["Uics"].split(",")) for one in saxo.of(FOLLOW)[before:]] == [["211", "213", "215", "217"]]
    until(lambda: len(saxo.references("infoprices")) == 2)
    saxo.quotes(217, 4.3, 4.31)
    watched.will_buy("long", (217, 4.3, 4.31))


def test_a_subscription_saxo_wants_made_again_holds_up_no_other(watched, saxo):
    (long,), (short,) = ([one for one in saxo.references("infoprices") if side in one] for side in ("-l-", "-s-"))
    saxo.answers(FOLLOW, Answer(429, "", after=1.0, headers={"X-RateLimit-Session-Reset": "1"}))
    saxo.tells(("_resetsubscriptions", {"TargetReferenceIds": [long]}))
    until(lambda: len(saxo.of(FOLLOW)) == 3)
    saxo.quotes(212, 4.7, 4.72)
    watched.will_buy("short", (212, 4.7, 4.72))
    assert long not in saxo.references("infoprices")
    until(lambda: long in saxo.references("infoprices"))
    saxo.quotes(211, 5.5, 5.52)
    watched.will_buy("long", (211, 5.5, 5.52))


@pytest.mark.parametrize("closed", [None, 1001])
def test_a_stream_that_is_cut_comes_back(watched, saxo, closed):
    saxo.drops(closed, "bye" if closed else "")
    until(lambda: len(saxo.of("GET /oapi/streaming")) == 2)
    until(saxo.connected)
    saxo.quotes(211, 5.6, 5.62)
    watched.will_buy("long", (211, 5.6, 5.62))


def test_it_waits_for_its_credentials(server, starting, saxo):
    with server.a_way_to_the_database() as (way, dsn):
        way.close()
        service = starting({"postgresql.dsn": dsn})
        service.says("PostgreSQL cannot be read for the credentials")
        assert not saxo.asked
        way.open()
        assert Watchlist(service.listening()).buys("long") == (211, 5.0, 5.02)
        way.close()  # nothing more is needed of it
        until(lambda: saxo.connected())
        saxo.quotes(211, 5.6, 5.62)
        Watchlist(service).will_buy("long", (211, 5.6, 5.62))


def test_an_account_saxo_does_not_give_ends_it(starting, saxo):
    saxo.answers("GET /openapi/port/v1/accounts/me", Answer(200, {"Data": []}))
    service = starting()
    until(lambda: service.process.poll() is not None, 20)
    assert service.process.poll() != 0
    assert "No Saxo accounts returned for watchlist manager startup" in service.output()


def test_it_stops_at_once_and_follows_nothing_more(watched, saxo):
    code, took = watched.service.stop()
    assert code in STOPPED and took < 5
    assert saxo.references("infoprices") == [] and not saxo.connected()
    said = [line for line in watched.service.lines("INFO") if line.startswith("__main__: ")]
    assert said == ["__main__: --- Starting WATA Watchlist Manager v" + said[0].rpartition("v")[2], "__main__: --- Shutting down WATA Watchlist Manager ---"]
    for hidden in (ACCOUNT, CLIENT, urllib.parse.quote(ACCOUNT, safe=""), "access-5", SECRET):
        assert hidden not in watched.service.log and hidden not in watched.service.output()


# ── both languages side by side ───────────────────────────────────


def a_day(service, saxo: Saxo) -> list:
    """One thing after the other, each settled before the next: all that was answered."""
    watched, answered = Watchlist(service.listening()), []

    def asked() -> None:
        answered.append([watched.ask("/healthz"), *(watched.ask("/watchlist/best", indice="us100", direction=way) for way in ("long", "short"))])

    until(lambda: len(saxo.references("infoprices")) == 2)
    asked()
    saxo.quotes(215, 4.1, 4.11)
    watched.will_buy("long", (215, 4.1, 4.11))
    asked()
    saxo.answers(PRICES + "?%24top=3", Answer(429, "", headers={"X-RateLimit-Session-Reset": "1"}))  # those of the long ones
    saxo.answers(SEARCH, Answer(200, {"Data": []}), Answer(200, {"Data": []}))  # the next search finds nothing
    until(lambda: watched.health["last_refresh_errors"], 15)
    asked()
    until(lambda: not watched.health["last_refresh_errors"], 15)
    asked()
    saxo.drops(1001, "bye")
    until(lambda: len(saxo.of("GET /oapi/streaming")) == 2)
    until(saxo.connected)
    saxo.quotes(214, 4.05, 4.06)
    watched.will_buy("short", (214, 4.05, 4.06))
    asked()
    return answered


def test_a_day_is_the_same_in_both_languages(server, runtime):
    """Every answer, every request but for the order of those sent at once, every line but for their order too."""
    if runtime.name == "python":
        pytest.skip("the other language is Go's")
    seen = []
    for language in (Runtime("python"), None):
        login = Login(server)
        login.forget()
        with a_market() as saxo:
            login.put(saxo.login())
            service = server.start(ROLE, changes={KEPT + "refresh_interval_seconds": 4}, environment=saxo.environment, runtime=language)
            answered = a_day(service, saxo)
            assert service.stop()[0] in STOPPED
            asked = sorted(_plain(f"{one.method} {one.path} {one.body.decode()}") for one in saxo.asked)
            seen.append([[_plain(json.dumps(one, indent=1)) for one in answered], asked, sorted({_plain(line) for line in service.lines("INFO", "WARNING", "ERROR", "CRITICAL")})])
    for name, python, go in zip(("answered", "asked", "said"), *seen):
        assert go == python, f"what is {name}"


def _plain(text: str) -> str:
    """A text without what is new each time."""
    text = re.sub(r"ctx-[0-9a-f]{12}", "ctx-<it>", text)
    text = re.sub(r"'AccountKey': '[^']*', ", "", text)  # which the Python says of a search that found nothing, and the Go does not
    return re.sub(r"\d+(\.\d+)? ?(s\b|seconds)", "<n> s", text)
