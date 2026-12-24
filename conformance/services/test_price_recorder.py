"""
The price recorder from outside: the quotes that a made-up Saxo tells become bars, whatever breaks meanwhile.

They are told in the first seconds of ten, so that there is no doubt which ten seconds they belong to, and the bars that
they should make are made again by the code that the Python records with. Each recorder has a server of its own and they
live at once: a life is mostly a wait for the next ten seconds.
"""

import collections
import contextlib
import errno
import os
import re
import signal
import time
import urllib.parse
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime, timedelta, timezone

import pytest

from conformance.conftest import needed
from conformance.fakes.clock import Clock
from conformance.fakes.saxo import ACCOUNT, CLIENT, KEY, SECRET, Saxo, Turbo, limited, refused
from conformance.fakes.scripted import Answer
from conformance.fakes.telegram import Telegram
from conformance.harness import Place, free_port, until
from conformance.services.test_saxo import Login

ROLE = "price_recorder"
INDEX, KNOCK_OUT = 1909050, "WarrantOpenEndKnockOut"
TOKEN, CHAT = "123456789:made-up-for-the-tests-0123456789ab", 4242
WEDNESDAY = datetime(2026, 11, 18, 14, 0, tzinfo=timezone.utc)  # in the hours of the market
SEARCH, ACCOUNTS = "GET /openapi/ref/v1/instruments/?", "GET /openapi/port/v1/accounts/me"
FOLLOW, LEAVE = "POST /openapi/trade/v1/infoprices/subscriptions", "DELETE /openapi/trade/v1/infoprices/subscriptions"
FOLLOWED = ("pr-CfdOnIndex-0", "pr-MiniFuture-0", f"pr-{KNOCK_OUT}-0")
UNREACHABLE = f"[Errno {errno.ECONNREFUSED}] Connection refused"
DIRECTLY = "WARNING src.mq_telegram.async_tools: RabbitMQ did not take a Telegram message (AMQPConnectionError): sent to Telegram directly."


class Market(Saxo):
    """The index, two turbos to buy when it rises, one when it falls. It may refuse to tell the volume."""

    def __init__(self):
        super().__init__([Turbo(INDEX, "Index", 0, 24000.5, 24002.0, "CfdOnIndex", 0), Turbo(211, "Long", 23000, 5.00, 5.02, underlying=INDEX),
                          Turbo(213, "Long", 22900, 6.10, 6.13, underlying=INDEX), Turbo(212, "Short", 24000, 4.50, 4.52, KNOCK_OUT, INDEX)])
        self.tells_the_volume = True

    def _subscribe(self, what: str, asked: dict) -> Answer:
        if not self.tells_the_volume and "PriceInfoDetails" in asked["Arguments"]["FieldGroups"]:
            return refused("InvalidRequest", "Not for this account")
        return super()._subscribe(what, asked)


class Recorder:
    """A recorder with its server, its Saxo and its Telegram; what it was told, and what it leaves."""

    def __init__(self, place, runtime, saxo, telegram):
        self.place, self.saxo, self.telegram = place, saxo, telegram
        self.first = {(turbo.uic, turbo.kind): turbo.quote for turbo in saxo.turbos.values()}
        self.told: list[tuple] = []  # when, which instrument, its quote then or nothing
        self.service = None
        self._runtime, self._quotes = runtime, {uic: quote for (uic, _), quote in self.first.items()}
        # Its tens of seconds are this machine's, some weeks before.
        now = int(time.time())
        self._behind = now - int(WEDNESDAY.timestamp()) - now % 10
        self._clock = Clock(place.folder, WEDNESDAY + timedelta(seconds=now % 10))

    def now(self) -> float:
        return time.time() - self._behind

    def jumps(self, seconds: int) -> None:
        self._behind -= seconds
        self._clock.shows(datetime.fromtimestamp(int(self.now()), timezone.utc))

    def starts(self, section: dict | None = None, **changes) -> "Recorder":
        section = {"enabled": True, **(section or {})}
        self.service = self.place.start(ROLE, runtime=self._runtime, changes={
            **{f"trade.config.price_recorder.{name}": value for name, value in section.items()}, "rabbitmq.hostname": f"127.0.0.1:{free_port()}", **changes,
        }, environment={**self._clock.environment, **self.saxo.environment, **self.telegram.environment})
        return self

    def follows(self) -> "Recorder":
        """Once Saxo tells it of all there is."""
        until(lambda: self.saxo.connected() and sorted(self.saxo.references("infoprices")) == sorted(FOLLOWED), 40)
        return self

    def in_the_next_ten_seconds(self) -> float:
        """A second into them; when they began."""
        time.sleep(10 - time.time() % 10 + 1)
        return self.now() // 10 * 10

    def tells(self, uic: int, volume: float | None = None, **quote) -> None:
        """What changed of an instrument: its quote, or what was traded today."""
        from src.price_recorder.bars import read_quote

        turbo = self.saxo.turbos[uic]
        change = {"Quote": quote} if volume is None else {"PriceInfoDetails": {"Volume": volume}}
        turbo.bid, turbo.ask = quote.get("Bid", turbo.bid), quote.get("Ask", turbo.ask)
        self._quotes[uic] = {**self._quotes[uic], **quote}
        self.told.append((self.now(), (uic, turbo.kind), read_quote({"Quote": self._quotes[uic]})))
        self.saxo.tells((f"pr-{turbo.kind}-0", {"Data": [{"Uic": uic, **change}]}))

    def should_have_kept(self, since: float, ends: float) -> tuple[list[tuple], list[tuple]]:
        """The bars of the ten seconds that began from ``since`` on, and what is said of each of those."""
        from src.price_recorder.bars import BarBuilder, read_quote

        builder = BarBuilder()
        for instrument, quote in self.first.items():
            builder.update(instrument, read_quote({"Quote": quote}), since - 5)
        for at, instrument, quote in self.told:
            builder.update(instrument, quote, at)
        bars, coverage = [], []
        for bucket in builder.close_until(ends):
            if bucket.start >= since:
                begins = datetime.fromtimestamp(bucket.start, timezone.utc)
                bars += [(begins, bar.key[0], bar.bid_open, bar.bid_high, bar.bid_low, bar.bid_close, bar.ask_open, bar.ask_high, bar.ask_low, bar.ask_close,
                          bar.updates, bar.delayed_minutes) for bar in sorted(bucket.bars, key=lambda bar: bar.key)]
                coverage.append((begins, bucket.feed_ok, bucket.instruments, len(bucket.bars)))
        return bars, coverage

    def kept(self, since: float = 0) -> tuple[list[tuple], list[tuple]]:
        since = datetime.fromtimestamp(since, timezone.utc)
        rows = lambda statement: [tuple(row.values()) for row in self.place.sql(statement, since)]  # noqa: E731
        return (rows("SELECT ts, uic, bid_open, bid_high, bid_low, bid_close, ask_open, ask_high, ask_low, ask_close, updates, delayed_minutes "
                     "FROM price_bar_10s JOIN price_instrument ON id = instrument_id WHERE ts >= $1 ORDER BY ts, uic"),
                rows("SELECT * FROM price_recorder_coverage WHERE ts >= $1 ORDER BY ts"))

    def said(self) -> list[str]:
        """
        Its log's lines, the stream's name in them hidden, and none twice: a search is made again each time. asyncpg says
        of its pool what nothing says in Go.
        """
        assert not [secret for secret in (ACCOUNT, CLIENT, SECRET, TOKEN) if secret in self.service.log + self.service.output()]
        return list(dict.fromkeys(f"{level} {re.sub('ctx-[0-9a-f]{12}', 'ctx-1', line)}" for _, level, line in self.service.written() if "asyncpg connection pool" not in line))

    def asked(self) -> list[str]:
        """What Saxo was asked for, the stream's name in it hidden."""
        return [re.sub("ctx-[0-9a-f]{12}", "ctx-1", f"{one.method} {one.path.partition('?')[0]}") for one in self.saxo.asked]


# ── their lives ──


def a_market(recorder):
    recorder.starts({"record_volume": True}).follows()
    since = recorder.in_the_next_ten_seconds()
    recorder.tells(211, Bid=5.1, Ask=5.12)
    recorder.tells(211, Bid=5.05, Ask=5.07)
    recorder.tells(212, Bid=4.4, Ask=4.42)
    recorder.tells(INDEX, Bid=24010.25, Ask=24011.75)
    recorder.tells(211, volume=900)
    recorder.in_the_next_ten_seconds()
    recorder.tells(213, MarketState="Closed")
    recorder.tells(212, DelayedByMinutes=15)
    recorder.tells(211, volume=950.5)
    recorder.in_the_next_ten_seconds()  # nothing is told in these
    recorder.in_the_next_ten_seconds()
    recorder.tells(213, MarketState="Open")
    recorder.tells(211, Bid=5.2, Ask=5.22)
    recorder.in_the_next_ten_seconds()
    recorder.tells(211, Bid=5.3, Ask=5.32)
    time.sleep(0.5)
    ended, until_when = recorder.service.stop(), recorder.now() + 10
    lived = {"since": since, "ends": until_when, "ended": ended, "asked": recorder.asked(), "followed": [one.json for one in recorder.saxo.of(FOLLOW)], "said": recorder.said()}
    # It is started again, and Saxo finds no turbo any more: those it records are the ones of today.
    recorder.saxo.answers(SEARCH, *[Answer(200, {"Data": []})] * 2)
    recorder.starts().follows()
    recorder.service.stop()
    return lived


def a_stream_that_breaks(recorder):
    recorder.starts().follows()
    since = recorder.in_the_next_ten_seconds()
    recorder.tells(211, Bid=5.1, Ask=5.12)
    time.sleep(0.5)
    recorder.saxo.drops()
    recorder.tells(211, Bid=5.2, Ask=5.22)  # nobody hears it, until the recorder is back and says what it heard last
    until(recorder.saxo.connected)
    recorder.in_the_next_ten_seconds()
    recorder.saxo.tells(("_resetsubscriptions", {"TargetReferenceIds": ["pr-MiniFuture-0"]}))
    until(lambda: len(recorder.saxo.of(FOLLOW)) == 4)
    time.sleep(0.5)
    recorder.tells(213, Bid=6.2, Ask=6.23)
    recorder.in_the_next_ten_seconds()
    recorder.saxo.drops(1001, "going away")
    recorder.tells(212, Bid=4.6, Ask=4.62)
    until(recorder.saxo.connected)
    time.sleep(0.5)
    return {"since": since, "ended": recorder.service.stop(), "ends": recorder.now() + 10, "asked": recorder.asked(), "said": recorder.said()}


def a_database_that_goes(recorder):
    with recorder.place.a_way_to_the_database() as (way, address):
        recorder.starts({"alert_after_seconds": 30, "refresh_interval_seconds": 30}, **{"postgresql.dsn": address}).follows()
        since = recorder.in_the_next_ten_seconds()
        recorder.tells(211, Bid=5.1, Ask=5.12)
        recorder.in_the_next_ten_seconds()
        way.close()
        for number in range(5):
            if recorder.telegram.sent:
                break
            recorder.tells(211, Bid=5.2 + number, Ask=5.22 + number)
            recorder.in_the_next_ten_seconds()
        way.open()
        until(lambda: len(recorder.telegram.sent) == 2, 25)
        written = recorder.now() // 10 * 10
        way.close()
        ended = recorder.service.stop()
    return {"since": since, "ends": written, "ended": ended, "said": recorder.said()}


def a_volume_that_is_refused(recorder):
    recorder.saxo.tells_the_volume = False
    recorder.saxo.answers(SEARCH, limited("Session", 1))
    recorder.starts({"record_volume": True}).service.says("Refresh of the instruments failed")
    recorder.in_the_next_ten_seconds()
    recorder.jumps(120)
    recorder.follows()
    until(lambda: recorder.telegram.sent)
    return {"ended": recorder.service.stop(), "asked": recorder.asked(), "followed": [one.json for one in recorder.saxo.of(FOLLOW)], "said": recorder.said()}


def a_saxo_that_is_not_there(recorder):
    recorder.saxo.answers(ACCOUNTS, refused("Forbidden", "Not for this app", 403))
    code = recorder.starts().service.process.wait(40)
    return {"code": code, "asked": recorder.asked(), "said": recorder.said()}


LIVES = {life.__name__: life for life in (a_market, a_stream_that_breaks, a_database_that_goes, a_volume_that_is_refused, a_saxo_that_is_not_there)}


@pytest.fixture(scope="module", autouse=True)
def built_for_the_tests(led):
    """A Go program built without the tag conformance knows of no stand-in: it would ask the real Saxo."""
    if led.name == "go":
        with open(os.path.join(led.programs, "wata-price-recorder"), "rb") as program:
            assert b"-tags=conformance" in program.read(), "wata-price-recorder was not built with the tag conformance"


@pytest.fixture(scope="module")
def lives(led, tmp_path_factory):
    """Each life, lived beside the others: the recorder that lived it, and what is to be known of it."""
    postgres, folders, over = needed("WATA_TEST_POSTGRES_DSN"), {name: str(tmp_path_factory.mktemp("app")) for name in LIVES}, contextlib.ExitStack()

    def live(name: str):
        place = Place(led, folders[name], postgres)
        over.callback(place.close)
        place.tables()
        place.seal("saxo.live.app", {"app_key": KEY, "app_secret": SECRET})
        place.seal("telegram.bot", {"token": TOKEN, "chat_id": str(CHAT)})
        with Market() as saxo, Telegram(TOKEN, CHAT) as telegram:
            Login(place).put(saxo.login())
            recorder = Recorder(place, led, saxo, telegram)
            return recorder, LIVES[name](recorder)

    with over, ThreadPoolExecutor() as pool:
        yield {life: pool.submit(live, name) for name, life in LIVES.items()}


# ── what is to be known of them ──

BEGUN = [
    "INFO root: -------------------------------- Started wata-price-recorder application", "INFO __main__: --- Starting WATA Price Recorder v{version} ---",
    "INFO src.vault.loader: Credentials of the price_recorder service: telegram.bot from the database, saxo.live.app from the database, saxo.simulation.app missing",
    "INFO src.trade.async_services: AsyncSaxoApiClient: initializing AsyncAPI for env 'live'",
]
SEARCHES = [f"INFO src.trade.async_services: Building watchlist candidates: Exchange=CATS_SAXO, Underlying={INDEX}, Keywords={way}" for way in ("long", "short")]
FOUND = [
    "INFO __main__: Price Recorder startup complete. Indices: us100. Underlyings recorded: 1.", "INFO src.saxo_streaming.client: Connecting to Saxo WebSocket (contextId=ctx-1) …",
    "INFO src.saxo_streaming.client: WebSocket connected.", *SEARCHES, "INFO src.price_recorder.recorder: Recording 3 more instrument(s), 4 in all.",
]
ENDED = ["INFO __main__: --- Shutting down WATA Price Recorder ---", "INFO src.saxo_streaming.client: InfoPrice subscriptions for context ctx-1 removed.",
         "INFO src.saxo_streaming.client: WebSocket closed gracefully."]
ASKED = [f"{ACCOUNTS}", "GET /openapi/ref/v1/instruments/details", "GET /oapi/streaming/ws/connect", "GET /openapi/ref/v1/instruments/", "GET /openapi/trade/v1/infoprices/list"]


def told_between(said: list[str], recorder) -> list[str]:
    """What a log says between the start of a recorder that found its turbos, and its end."""
    version = re.search(r"Recorder v(\S+)", said[1])[1]
    assert said[:4] == [line.format(version=version) for line in BEGUN]
    # The stream opens beside the search for the turbos.
    assert sorted(said[4:10]) == sorted(FOUND) and said[4] == FOUND[0] and said[-3:] == ENDED
    assert [line for line in said[4:10] if "WebSocket" in line] == FOUND[1:3] and [line for line in said[4:10] if "src.price" in line or "Building" in line] == FOUND[3:]
    return said[10:-3]


def test_quotes_become_bars(lives):
    recorder, lived = lives[a_market].result(120)
    assert lived["ended"][0] == 0 and lived["ended"][1] < 2
    bars, coverage = recorder.should_have_kept(lived["since"], lived["ends"])
    assert (len(bars), len(coverage)) == (19, 5)  # one is missing: its market was closed all along
    assert recorder.kept(lived["since"]) == (bars, coverage)

    volumes = recorder.place.sql("SELECT uic, ts, day_volume FROM price_volume JOIN price_instrument ON id = instrument_id ORDER BY ts")
    began = datetime.fromtimestamp(lived["since"], timezone.utc)
    assert [tuple(row.values()) for row in volumes] == [(211, began, 900.0), (211, began + timedelta(seconds=10), 950.5)]
    shown = lambda side, level: (f"NASDAQ100 MINI {side} {level} SG", "EUR", "turbo", "us100", INDEX, side.lower(), float(level), "SG")  # noqa: E731
    instruments = [tuple(row.values()) for row in recorder.place.sql(
        "SELECT uic, asset_type, symbol, description, currency, role, indice, underlying_uic, direction, barrier, issuer FROM price_instrument ORDER BY uic")]
    assert instruments == [
        (211, "MiniFuture", "T211:xpar", *shown("Long", 23000)), (212, KNOCK_OUT, "T212:xpar", *shown("Short", 24000)), (213, "MiniFuture", "T213:xpar", *shown("Long", 22900)),
        (INDEX, "CfdOnIndex", None, "NASDAQ100 MINI Index 0 SG", None, "underlying", "us100", INDEX, None, None, None)]


def test_saxo_is_asked_for_the_prices_and_nothing_else(lives):
    recorder, lived = lives[a_market].result(120)
    assert told_between(lived["said"], recorder) == []
    assert lived["asked"][:2] == ASKED[:2] and lived["asked"][-1] == f"{LEAVE}/ctx-1"
    assert collections.Counter(lived["asked"][2:-1]) == {ASKED[2]: 1, ASKED[3]: 2, ASKED[4]: 4, FOLLOW: 3}
    details, *searches = [urllib.parse.parse_qs(urllib.parse.urlsplit(one.path).query) for one in recorder.saxo.asked if "/ref/v1/instruments" in one.path][:3]
    assert details == {"Uics": [str(INDEX)], "AccountKey": [ACCOUNT]}
    assert [one["Keywords"] for one in searches] == [["long"], ["short"]]
    asked = {"ContextId": lived["followed"][0]["ContextId"], "RefreshRate": 1000, "Format": "application/json"}
    assert sorted(lived["followed"], key=lambda one: one["ReferenceId"]) == [
        {**asked, "ReferenceId": f"pr-{kind}-0", "Arguments": {"AccountKey": ACCOUNT, "AssetType": kind, "FieldGroups": ["Quote", "PriceInfoDetails"], "Uics": uics}}
        for kind, uics in (("CfdOnIndex", str(INDEX)), ("MiniFuture", "211,213"), (KNOCK_OUT, "212"))]


def test_started_again_it_records_the_turbos_of_today(lives):
    recorder, _ = lives[a_market].result(120)
    said = recorder.said()
    assert "INFO src.price_recorder.recorder: Recording resumes with the 3 turbo(s) already recorded today." in said
    nothing = [line for line in said if line.startswith("INFO src.price_recorder.instruments: No turbo to record for us100 ")]
    assert [re.match(r".* us100 (\w+) right now: ", line)[1] for line in nothing] == ["long", "short"]
    assert not [line for line in said if "more instrument(s)" in line] and said[-3:] == ENDED


def test_a_stream_that_breaks_loses_no_quote(lives):
    recorder, lived = lives[a_stream_that_breaks].result(120)
    assert lived["ended"][0] == 0
    bars, coverage = recorder.should_have_kept(lived["since"], lived["ends"])
    assert (len(bars), len(coverage)) == (12, 3) and recorder.kept(lived["since"]) == (bars, coverage)
    assert told_between(lived["said"], recorder) == [
        "WARNING src.saxo_streaming.client: WebSocket closed: code=1006 reason=", "INFO src.saxo_streaming.client: Reconnecting in 1.0s …",
        "WARNING src.saxo_streaming.client: Resetting 1 info-price subscription(s)."]
    made_again = [f"{LEAVE}/ctx-1/pr-MiniFuture-0", FOLLOW]
    assert lived["asked"][-6:] == [FOLLOW, ASKED[2], *made_again, ASKED[2], f"{LEAVE}/ctx-1"]


def test_the_bars_wait_for_a_database_that_is_gone(lives):
    recorder, lived = lives[a_database_that_goes].result(120)
    assert lived["ended"][0] == 0
    bars, coverage = recorder.should_have_kept(lived["since"], lived["ends"])
    assert len(coverage) >= 5 and recorder.kept(lived["since"]) == (bars, coverage)
    lost = f"ConnectionRefusedError: {UNREACHABLE}"
    silent, again = recorder.telegram.sent
    waiting = re.search(r"(\d) bucket", silent)[1]
    assert int(waiting) in (3, 4) and again == "WATA price recorder: recording again."
    assert silent == (f"WATA price recorder: nothing recorded for 0 min, the database does not take the bars ({lost}); {waiting} bucket(s) are waiting. "
                      "These prices cannot be fetched later.")
    before, *then = [line for line in told_between(lived["said"], recorder) if "upkeep" not in line]
    assert before == f"WARNING src.price_recorder.recorder: Bars could not be written, they are kept for later: {lost}"
    assert then == [f"WARNING src.price_recorder.recorder: {silent}", DIRECTLY, "INFO src.price_recorder.recorder: The database answers again: the bars kept meanwhile are being written.",
                    f"WARNING src.price_recorder.recorder: {again}", f"WARNING src.price_recorder.recorder: The last bars could not be written: {UNREACHABLE}"]
    assert f"WARNING src.price_recorder.recorder: Price history upkeep failed: {UNREACHABLE}" in lived["said"]


def test_a_volume_that_saxo_refuses_costs_the_quotes_no_more_than_two_minutes(lives, led):
    recorder, lived = lives[a_volume_that_is_refused].result(120)
    assert lived["ended"][0] == 0
    (message,) = recorder.telegram.sent
    assert message == ("WATA price recorder: Saxo did not take the subscriptions that ask for the volume for 2 min. The quotes are asked for alone, as before; "
                       "the volume is no longer asked for until the recorder restarts (trade.config.price_recorder.record_volume).")
    first, *then = [(one["ReferenceId"], one["Arguments"]["FieldGroups"]) for one in lived["followed"]]
    assert first == (FOLLOWED[0], ["Quote", "PriceInfoDetails"]) and sorted(then) == [(reference, ["Quote"]) for reference in FOLLOWED]
    assert collections.Counter(lived["asked"])[ASKED[3]] == 3  # the first search was one too many, and is asked again
    said = [re.sub(r"http://127\.0\.0\.1:\d+", "HERE", line) for line in lived["said"]]
    # Python makes its tables for the month at the next search, which the refusal put off (docs/go-port/README.md).
    unwritten = """WARNING src.price_recorder.recorder: The last bars could not be written: no partition of relation "price_bar_10s" found for row"""
    end = [
        "INFO src.price_recorder.recorder: Recording 3 more instrument(s), 4 in all.",
        """ERROR src.saxo_openapi.async_client: AsyncAPI: POST HERE/openapi/trade/v1/infoprices/subscriptions → 400 {"ErrorInfo": {"ErrorCode": "InvalidRequest", "Message": "Not for this account"}}""",
        "ERROR src.trade.async_services: Saxo API Error (async): Status=400, Code=InvalidRequest, Msg=Not for this account, Endpoint=CreateInfoPriceSubscription",
        "ERROR src.price_recorder.recorder: Refresh of the instruments failed: Saxo API Error (400): Not for this account (Status: 400) (Saxo: Not for this account [InvalidRequest])",
        f"WARNING src.price_recorder.recorder: {message}", DIRECTLY, *([unwritten] if led.name == "python" else []), *ENDED]
    assert said[-len(end):] == end
    assert "WARNING src.saxo_openapi.async_client: Rate limit exceeded (429). Waiting 1 seconds…" in said


def test_a_start_that_fails_is_told_and_ends_to_be_started_again(lives):
    recorder, lived = lives[a_saxo_that_is_not_there].result(120)
    why = "Saxo API Error (403): Not for this app (Status: 403) (Saxo: Not for this app [Forbidden])"
    assert (lived["code"], recorder.telegram.sent, lived["asked"]) == (1, [f"Price Recorder CRITICAL FAILURE: {why}"], ASKED[:1])
    assert lived["said"][-3:] == [f"CRITICAL __main__: Unhandled startup error: {why}", DIRECTLY, ENDED[0]]


# ── nothing to do ──


@pytest.mark.parametrize("section, why", [
    ({"enabled": False}, "The price recorder is switched off (trade.config.price_recorder.enabled)."),
    ({"enabled": True, "refresh_rate_ms": 5}, "Invalid price recorder configuration: Config field 'trade.config.price_recorder.refresh_rate_ms' must be a whole number of at least 100."),
])
def test_a_recorder_with_nothing_to_do_says_why_and_stays(runtime, place, section, why):
    with Market() as saxo:
        service = place.start(ROLE, changes={"trade.config.price_recorder": section}, environment=saxo.environment)
        service.says("The service stays idle.")
        time.sleep(0.3)
        code, took = service.stop()
        # The Python listens to no signal while it is idle: it ends of it.
        assert took < 2 and code == (0 if runtime.name == "go" else -signal.SIGTERM) and saxo.asked == []
    assert service.lines("WARNING", "ERROR", "CRITICAL") == [f"__main__: {why} The service stays idle."]


def test_without_a_database_it_ends_to_be_started_again(place):
    with Market() as saxo:
        service = place.start(ROLE, changes={"trade.config.price_recorder.enabled": True, "postgresql.dsn": f"postgresql://wata:made-up@127.0.0.1:{free_port()}/wata",
                                             "rabbitmq.hostname": f"127.0.0.1:{free_port()}"}, environment=saxo.environment)
        assert service.process.wait(20) == 1 and saxo.asked == []
    assert service.lines("CRITICAL") == [f"__main__: Unhandled startup error: {UNREACHABLE}"]
