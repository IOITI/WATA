"""
The Capital.com feed from outside: a market made up, streamed to it, and all that it leaves of it. Nothing here reaches
Capital.com.

Only the service knows when it received a quote, and the files of the quotes say it: the bars are reckoned from them
(``conformance/bars.py``), and what the service wrote must be the same.
"""

import collections
import contextlib
import errno
import gzip
import itertools
import json
import os
import re
import shutil
import signal
import subprocess
import threading
import time
import urllib.parse
from datetime import datetime, timedelta, timezone

import pika
import pytest

from conformance.bars import reckoned
from conformance.conftest import needed
from conformance.fakes.capital import Capital, market, refused
from conformance.fakes.scripted import Answer
from conformance.fakes.telegram import Telegram
from conformance.harness import ROOT, free_port, until
from conformance.here import held_here
from conformance.queues import Queues

ROLE = "capital_feed"
REFUSED = f"[Errno {errno.ECONNREFUSED}] Connection refused"
LOGIN = {"api_key": "made-up-key-0123456789", "identifier": "someone@demo.example", "password": "made-up-password"}
TOKEN, CHAT = "123456789:made-up-for-the-tests-0123456789ab", 4242
SECTION = "trade.config.capital_feed"
SECRETS = [*LOGIN.values(), "of-the-session", TOKEN]


@pytest.fixture(scope="module", autouse=True)
def built_for_the_tests(programs):
    """A program built without the tag conformance knows of no stand-in: it would ask the real Capital.com."""
    with open(programs.of(ROLE), "rb") as program:
        assert b"-tags=conformance" in program.read(), "wata-capital-feed was not built with the tag conformance"


@pytest.fixture(scope="module")
def server(place):
    place.seal("capital.login", LOGIN)
    place.seal("telegram.bot", {"token": TOKEN, "chat_id": str(CHAT)})
    return place


@pytest.fixture
def capital():
    with Capital(LOGIN, {"US100": market("US100", "US Tech 100"), "DE40": market("DE40", "Germany 40", status="CLOSED")}) as api:
        yield api


@pytest.fixture
def telegram():
    with Telegram(TOKEN, CHAT) as api:
        yield api


class Prices:
    """What a chart is sent: the messages of ``wata.prices`` as they come, since one that waits ten seconds is gone."""

    def __init__(self, address: str):
        login, _, host = address.rpartition("@")
        name, _, port = host.partition(":")
        self._settings = pika.ConnectionParameters(host=name, port=int(port or 5672), credentials=pika.PlainCredentials(*login.split(":", 1)))
        self.taken: list[tuple[str, dict, object]] = []
        self._over, self._listens = threading.Event(), threading.Event()

    def __enter__(self):
        self._thread = threading.Thread(target=self._listen, daemon=True)
        self._thread.start()
        assert self._listens.wait(10)
        return self

    def __exit__(self, *_):
        self._over.set()
        self._thread.join()

    def _listen(self):
        with contextlib.closing(pika.BlockingConnection(self._settings)) as connection:
            channel = connection.channel()
            channel.exchange_declare("wata.prices", "topic", durable=False)
            queue = channel.queue_declare("", exclusive=True).method.queue
            channel.queue_bind(queue, "wata.prices", "capital.#")
            channel.basic_consume(queue, lambda _, got, properties, body: self.taken.append((got.routing_key, json.loads(body), properties)), auto_ack=True)
            self._listens.set()
            while not self._over.is_set():
                connection.process_data_events(0.05)

    def of(self, key: str) -> list[dict]:
        return [message for routed, message, _ in self.taken if routed == key]


class Feed:
    """The service, and what it leaves."""

    def __init__(self, place, service):
        self.place, self.service = place, service
        self.prices = os.path.join(place.folder, "var/lib/price_history/capital")

    @property
    def log(self) -> str:
        try:
            return self.place.log("wata-capital-feed").rpartition("Started wata-capital-feed application")[2]
        except FileNotFoundError:
            return ""

    def lines(self) -> list[str]:
        """Those of its log, without their moment."""
        found = re.findall(r"^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d,\d{3} - (\w+) - ([\w.]+) - (.*)$", self.log, re.MULTILINE)
        return [" ".join(line) for line in found]

    def rows(self, table: str, order: str) -> list[tuple]:
        return [tuple(row.values()) for row in self.place.sql(f"SELECT * FROM {table} ORDER BY {order}")]

    def state(self) -> dict:
        found = self.place.sql("SELECT * FROM capital_feed_state")
        return {**found[0], "figures": json.loads(found[0]["figures"])} if found else {}

    def quotes(self, label: str = "us100") -> list[tuple]:
        """An instrument's in the files of days that are not over: when each was received, Capital.com's moment, the bid, the ask."""
        folder, found = os.path.join(self.prices, "quotes", label), []
        for name in sorted(os.listdir(folder)):
            if name.endswith(".part"):
                with gzip.open(os.path.join(folder, name), "rt") as file:
                    header, *lines = file.read().splitlines()
                assert header == "rx_ms,t_ms,bid,ask"
                for line in lines:
                    received, moment, bid, ask = line.split(",")
                    found.append((int(received), int(moment) if moment else None, float(bid) if bid else None, float(ask) if ask else None))
        return found


@pytest.fixture
def start(server, capital, telegram):
    """Starts the feed on tables and files of its own, led to the stand-ins."""
    shutil.rmtree(os.path.join(server.folder, "var/lib/price_history"), ignore_errors=True)
    server.sql("DROP TABLE IF EXISTS capital_bar_10s, capital_coverage, capital_minute, capital_feed_state, capital_instrument CASCADE")
    services = []

    def starting(section: dict | None = None, **changes) -> Feed:
        settings = {SECTION: {"enabled": True, **(section or {})}, "admin.persistant.price_history_path": f"{server.folder}/var/lib/price_history", **changes}
        services.append(server.start(ROLE, changes=settings, environment={**capital.environment, **telegram.environment}))
        return Feed(server, services[-1])

    yield starting
    for service in services:
        service.stop()


def in_the_next_ten_seconds(after: float = 1.0) -> None:
    time.sleep(10 - time.time() % 10 + after)


def told_by(quotes: dict[int, list[tuple]]) -> list[tuple]:
    """The quotes that the files hold, by the number of their instrument, as the bars are reckoned from them."""
    return [(received / 1000, instrument, None if bid is None else (bid, ask, 0)) for instrument, some in quotes.items() for received, _, bid, ask in some]


def bars_of(quotes: dict[int, list[tuple]], ends: float) -> tuple[list[tuple], list[tuple]]:
    told = told_by(quotes)
    return reckoned(told, min(at for at, *_ in told), ends)


def test_a_market_becomes_bars_live_prices_and_files(server, capital, start):
    two_days_ago = datetime.now(timezone.utc).date() - timedelta(days=2)
    left = os.path.join(server.folder, "var/lib/price_history/capital/quotes/us100", f"{two_days_ago}.csv.gz")
    lines = b"rx_ms,t_ms,bid,ask\n1,,1.0,2.0\n"
    os.makedirs(os.path.dirname(left))
    with open(left + ".part", "wb") as cut:  # by a feed that was killed as it wrote
        cut.write(gzip.compress(lines, mtime=0) + gzip.compress(b"2,,1.0,2.0\n", mtime=0)[:17])

    with Prices(needed("WATA_TEST_RABBITMQ")) as prices:
        feed = start({"minute_volume": False, "instruments": [{"epic": "US100", "label": "us100"}, {"epic": "DE40", "label": "de40"}]})
        until(lambda: capital.listeners("US100"), 30)
        in_the_next_ten_seconds()
        sent = []
        for number, bid in enumerate((21000.5, 21001.5, 21001.5, 20998.1, 21000.4, 21000.4, 21003.25)):
            sent.append((None if number == 4 else int(time.time() * 1000) - 40, bid, bid + 0.8))
            capital.quotes("US100", bid, bid + 0.8, sent[-1][0])
            if number == 2:
                capital.quotes("DE40", 24000.5, 24002.0)
            time.sleep(0.05)
        in_the_next_ten_seconds()
        sent.append((int(time.time() * 1000) + 5, 21010.0, 21010.8))  # a clock ahead of this one
        capital.quotes("US100", *sent[-1][1:], sent[-1][0])
        in_the_next_ten_seconds()
        in_the_next_ten_seconds()
        state = feed.state()
        ended = time.time()
        assert (feed.service.stop()[0], time.time() - ended < 2) == (0, True)

    # The files of the quotes: what was sent, in order, when it was received.
    kept, of_the_other = feed.quotes(), feed.quotes("de40")
    assert [quote[1:] for quote in kept] == sent
    assert [quote[1:] for quote in of_the_other] == [(None, None, None), (None, 24000.5, 24002.0)]  # its market closed first
    with gzip.open(left) as finished:
        assert finished.read() == lines and not os.path.exists(left + ".part")

    # The bars, the last ten seconds with them that were in progress at the stop.
    bars, coverage = bars_of({1: kept, 2: of_the_other}, ended + 10)
    assert len(coverage) >= 4 and feed.rows("capital_bar_10s", "ts, instrument_id") == bars
    assert feed.rows("capital_coverage", "ts") == coverage

    # What a chart was sent: each quote with the bar it is part of, and each bar once it is closed.
    quotes = []
    for number, (rx, quoted, bid, ask) in enumerate(kept):
        [(begins, _, *forming)], _ = reckoned(told_by({1: kept[:number + 1]}), rx / 1000, rx / 1000 + 10)
        quotes.append({"type": "quote", "ref": "capital/US100", "t": quoted, "rx": rx, "bid": bid, "ask": ask, "bar": [int(begins.timestamp()), *forming[:-1]]})
    assert prices.of("capital.US100.quote") == quotes
    closed = [[int(begins.timestamp()), *row[:-1]] for begins, instrument, *row in bars if instrument == 1]
    assert prices.of("capital.US100.bar") == [{"type": "bar", "ref": "capital/US100", "bar": bar} for bar in closed[:-1]]
    assert prices.of("capital.US100.state") == [{"type": "state", "ref": "capital/US100", "market": "open", "status": "TRADEABLE"}]
    assert prices.of("capital.DE40.state") == [{"type": "state", "ref": "capital/DE40", "market": "closed", "status": "CLOSED"}]
    assert {(properties.expiration, properties.delivery_mode, properties.content_type) for _, _, properties in prices.taken} == {("10000", 1, "application/json")}

    # The instruments, and what the feed says of itself: at the end of the ten seconds before.
    hours = json.dumps(capital.markets["US100"]["instrument"]["openingHours"], sort_keys=True)
    for row, epic, label, name in zip(feed.rows("capital_instrument", "id"), ("US100", "DE40"), ("us100", "de40"), ("US Tech 100", "Germany 40")):
        assert row[1:7] == (epic, label, name, "INDICES", "USD", 1) and json.dumps(json.loads(row[7]), sort_keys=True) == hours
    version = feed.log.partition("Capital.com Feed v")[2].split(" ")[0]
    assert (state["state"], state["detail"], state["version"], state["environment"]) == ("streaming", "Streaming US100, DE40", version, "demo")
    figures = state["figures"]
    assert figures["quotes_per_minute"] == 9 and figures["delay_ms"]["count"] == 7 and figures["pending_buckets"] == 0
    assert figures["live"] == {"sent": len(prices.taken), "dropped": 0, "failing": False, "last_error": None}
    assert figures["quote_files"]["last_finished"] == str(two_days_ago)
    assert figures["last_bar_at"] == f"{bars[-1][0]:%Y-%m-%dT%H:%M:%SZ}"
    assert [(one["epic"], one["market"], one["subscription"]) for one in figures["instruments"]] == [("US100", "open", "PROCESSED"), ("DE40", "closed", "PROCESSED")]

    # What was asked of Capital.com, and what was said of it all.
    asked = collections.Counter(f"{request.method} {request.path}" for request in capital.asked)
    assert asked.pop("GET /api/v1/markets?epics=US100%2CDE40") >= 1
    assert asked == {"POST /api/v1/session": 1, "GET /api/v1/markets/US100": 1, "GET /api/v1/markets/DE40": 1, "DELETE /api/v1/session": 1}
    assert [told["destination"] for told in capital.told] == ["marketData.subscribe"]
    said = feed.lines()
    assert (said[0], said[-1]) == (f"INFO __main__ --- Starting WATA Capital.com Feed v{version} ---", "INFO __main__ --- Shutting down WATA Capital.com Feed ---")
    assert sorted(said[1:-1]) == [
        "INFO __main__ Capital.com Feed startup complete: demo account, US100 as us100, DE40 as de40.",
        "INFO src.capital_feed.client Capital.com stream open, asking for US100, DE40.",
        f"INFO src.capital_feed.quote_files Quotes of us100 on {two_days_ago}: day finished.",
        "INFO src.capital_feed.recorder Capital.com market of DE40: CLOSED.",
        "INFO src.capital_feed.recorder Capital.com market of US100: TRADEABLE.",
        "INFO src.vault.loader Credentials of the capital_feed service: telegram.bot from the database, capital.login from the database",
        "WARNING src.capital_feed.quote_files Quote files: 17 byte(s) of a write cut off were removed.",
    ]
    assert not [secret for secret in SECRETS if secret in feed.log + feed.service.output() + json.dumps(figures)]


def candle(minute: datetime) -> dict:
    """One of Capital.com's, as GET /prices gives it: its volume is its minute."""
    prices = {name: {"bid": bid, "ask": bid + 0.8} for name, bid in (("openPrice", 21000.5), ("highPrice", 21009.0), ("lowPrice", 20990.5), ("closePrice", 21001.5))}
    return {"snapshotTime": f"{minute + timedelta(hours=1):%Y-%m-%dT%H:%M:%S}", "snapshotTimeUTC": f"{minute:%Y-%m-%dT%H:%M:%S}", **prices, "lastTradedVolume": minute.minute}


@contextlib.contextmanager
def moving(capital):
    """The market moves twice a second, whoever listens."""
    over = threading.Event()

    def moves():
        for number in itertools.count():
            capital.quotes("US100", 21000.5 + number % 7, 21001.3 + number % 7)
            if over.wait(0.5):
                return

    market_moves = threading.Thread(target=moves, daemon=True)
    market_moves.start()
    try:
        yield
    finally:
        over.set()
        market_moves.join()


def test_what_breaks_for_a_while_loses_no_bar_and_is_said(server, capital, telegram, start):
    now = datetime.now(timezone.utc).replace(second=0, microsecond=0)
    minutes = [now + timedelta(minutes=number) for number in range(-20, 10)]
    capital.prices["US100"] = [candle(minute) for minute in minutes]
    with server.a_way_to_the_database() as (way, address):
        nobody = f"127.0.0.1:{free_port()}"
        feed = start({"alert_after_seconds": 30}, **{"postgresql.dsn": address, "rabbitmq.hostname": nobody})
        until(lambda: capital.listeners("US100"), 30)
        with moving(capital):
            until(lambda: feed.rows("capital_minute", "ts"), 80)
            in_the_next_ten_seconds()
            way.close()
            capital.refuses(403)
            capital.cut()
            until(lambda: telegram.sent, 60)
            way.open()
            until(lambda: len(telegram.sent) == 2, 30)
        ended = time.time()
        assert (feed.service.stop()[0], time.time() - ended < 2) == (0, True)

    bars, coverage = bars_of({1: feed.quotes()}, ended + 10)
    assert feed.rows("capital_bar_10s", "ts") == bars and feed.rows("capital_coverage", "ts") == coverage
    kept = feed.rows("capital_minute", "ts")
    assert kept and kept == [
        (1, minute, 21000.5, 21009.0, 20990.5, 21001.5, 21001.3, 21009.8, 20991.3, 21002.3, float(minute.minute)) for minute in minutes if kept[0][1] <= minute <= kept[-1][1]]
    assert len(kept) in (10, 11) and kept[-1][1] < datetime.now(timezone.utc) - timedelta(minutes=1)

    alert, again = telegram.sent
    refusal = f"ConnectionRefusedError: {REFUSED}"
    waiting = re.search(r"(\d) bucket", alert)[1]
    assert alert == (f"WATA Capital.com feed: nothing recorded for 0 min while the market is open, the database does not take the bars ({refusal});"
                     f" {waiting} bucket(s) are waiting. These prices cannot be fetched later.")
    assert again == "WATA Capital.com feed: recording again."
    said = [line for line in feed.lines() if not line.startswith("INFO aio_pika.")]
    aside = f"WARNING src.capital_feed.live Live prices cannot be sent to RabbitMQ (AMQPConnectionError: {REFUSED}): the chart is not live meanwhile."
    assert said.count(aside) == 1
    one, other, *then = [line for line in said if line != aside][3:-1]
    assert {one, other} == {  # asked at once: the first to answer is said first
        "INFO src.capital_feed.client Capital.com stream open, asking for US100.", "INFO src.capital_feed.recorder Capital.com market of US100: TRADEABLE."}
    assert then == [
        "WARNING src.capital_feed.client Capital.com stream interrupted: no close frame received or sent",
        "WARNING src.capital_feed.client Capital.com stream interrupted: server rejected WebSocket connection: HTTP 403",
        "INFO src.capital_feed.client Capital.com stream open, asking for US100.",
        f"WARNING src.capital_feed.recorder Bars could not be written, they are kept for later: {refusal}",
        f"WARNING src.capital_feed.recorder {alert}",
        "WARNING src.mq_telegram.async_tools RabbitMQ did not take a Telegram message (AMQPConnectionError): sent to Telegram directly.",
        "INFO src.capital_feed.recorder The database answers again: the bars kept meanwhile are being written.",
        f"WARNING src.capital_feed.recorder {again}",
        "WARNING src.mq_telegram.async_tools RabbitMQ did not take a Telegram message (AMQPConnectionError): sent to Telegram directly.",
    ]


def test_a_refused_login_is_said_once_and_the_account_left_alone(capital, telegram, start):
    queue = Queues(needed("WATA_TEST_RABBITMQ"))
    queue.taken("telegram_channel")
    capital.login = {**LOGIN, "password": "changed since"}
    feed = start()
    told = until(lambda: queue.taken("telegram_channel"), 30)
    where = "the one in Configuration, Credentials"
    message = f"WATA Capital.com feed: Capital.com refused the login (error.invalid.details). Check {where}, then restart the feed."
    assert [json.loads(body) for body, _ in told] == [{"message": message}]
    in_the_next_ten_seconds()
    state = feed.state()
    assert (state["state"], state["detail"]) == ("refused", f"Capital.com refused the login (error.invalid.details): check {where}")
    feed.service.stop()
    assert {f"{request.method} {request.path}" for request in capital.asked} == {"POST /api/v1/session"}
    assert len(capital.asked) <= 2 and queue.taken("telegram_channel") == [] and telegram.sent == []
    refusal = "Capital.com refused the login (error.invalid.details)"
    first, second, *then = [re.sub(r"in \d+ s$", "in a while", line) for line in feed.lines()[3:]]
    assert {first, second} == {f"WARNING src.capital_feed.client {refusal}", f"INFO src.capital_feed.recorder markets: {refusal}; next try in a while"}
    assert then == [
        f"WARNING src.capital_feed.recorder {message}", "INFO src.mq_telegram.async_tools AsyncTelegramSender connected to RabbitMQ.",
        "INFO __main__ --- Shutting down WATA Capital.com Feed ---", "INFO src.mq_telegram.async_tools AsyncTelegramSender connection closed."]


@pytest.mark.parametrize("section, state, environment, why", [
    ({"enabled": False}, "disabled", "demo", "The Capital.com feed is switched off (trade.config.capital_feed.enabled)."),
    ({"environment": "paper"}, "invalid_config", None,
     "Invalid configuration of the Capital.com feed: Config field 'trade.config.capital_feed.environment' must be one of demo, live."),
    ({"environment": "live"}, "no_credentials", "live", "No Capital.com login: set it from the admin's Credentials."),
])
def test_a_feed_with_nothing_to_do_says_why_and_stays(server, capital, start, section, state, environment, why):
    server.sql("ALTER TABLE credential RENAME TO credential_aside")
    try:
        server.tables()
        feed = start(section)
        until(feed.state)
        time.sleep(0.5)
        code, took = feed.service.stop()
        assert code == 0 and took < 2
        found = feed.state()
        assert (found["state"], found["environment"], found["detail"], found["figures"]) == (state, environment, why, {})
        assert f"WARNING __main__ {why} The feed stays idle." in feed.lines() and capital.asked == []
    finally:
        server.sql("DROP TABLE credential")
        server.sql("ALTER TABLE credential_aside RENAME TO credential")


def test_without_a_database_it_ends_to_be_started_again(capital, start):
    feed = start(**{"postgresql.dsn": f"postgresql://wata:made-up@127.0.0.1:{free_port()}/wata"})
    assert feed.service.process.wait(20) == 1 and capital.asked == []
    starting, *then = feed.lines()
    assert starting.startswith("INFO __main__ --- Starting WATA Capital.com Feed v")
    assert then == [f"CRITICAL __main__ Unhandled startup error: {REFUSED}", "INFO __main__ --- Shutting down WATA Capital.com Feed ---"]


# ── the probe, run by hand ──


def probe(programs, capital, *arguments: str, login: dict = LOGIN, **around: str) -> subprocess.Popen:
    variables = {"CAPITAL_API_KEY": "api_key", "CAPITAL_IDENTIFIER": "identifier", "CAPITAL_PASSWORD": "password"}
    around = {"PATH": os.environ["PATH"], **capital.environment, **around}
    around |= {variable: login[name] for variable, name in variables.items() if name in login}
    # A program begun behind another (these tests with an & after them) is deaf to Ctrl-C unless it is told not to be.
    return subprocess.Popen(
        held_here([programs.of(ROLE), "probe", *arguments]), cwd=ROOT, env=around, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True,
        preexec_fn=lambda: signal.signal(signal.SIGINT, signal.SIG_DFL),
    )


def ended(ran: subprocess.Popen) -> tuple[int, str, str]:
    """Its exit code, what it said and what it said was wrong."""
    said, wrong = ran.communicate(timeout=60)
    assert not [secret for secret in SECRETS if secret in said + wrong]
    return ran.returncode, said, wrong


@pytest.mark.parametrize("minutes, cut_short", [("0.05", False), ("5", True)])
def test_the_probe_says_what_an_instrument_gives(programs, capital, minutes, cut_short):
    minute = datetime.now(timezone.utc).replace(second=0, microsecond=0)
    capital.prices["US100"] = [candle(minute + timedelta(minutes=number)) for number in range(3)]
    quotes = 10
    ran = probe(programs, capital, "--epic", "US100", "--minutes", minutes)
    until(lambda: capital.listeners("US100"), 20)
    for number in range(quotes):
        capital.quotes("US100", 21000.5 + number // 2, 21001.3 + number // 2, int(time.time() * 1000) - 40)
        time.sleep(0.1)
    if cut_short:
        ran.send_signal(signal.SIGINT)
    code, said, wrong = ended(ran)
    assert (code, wrong) == (0, "")
    about, _, by_minute = said.partition("\nminute (UTC)  quotes  changes  Capital.com volume   bid O/H/L/C here  |  Capital.com\n")
    about = re.sub(r"\b(?:[4-9]\d|\d{3}) ms", "some ms", re.sub(r"127\.0\.0\.1:\d+", "HERE", about))
    # So many quotes in so many seconds are so many a second: how long a machine at work takes between two is its own.
    pace = re.search(r"in (\d+) s \((\d+\.\d) a second\)", about)
    assert pace and abs(quotes / float(pace[2]) - int(pace[1])) < 0.7 and (cut_short or int(pace[1]) >= 3), about
    about = about.replace(pace[0], "in 3 s (3.3 a second)")
    assert about == f"""Logged in to the demo account.
Listening to US100 for {minutes} min (Ctrl-C ends it sooner)...
US100: US Tech 100 (INDICES, USD)
  market: TRADEABLE, decimals: 1, delayed by: 0 min, streamed: True
  opening hours (UTC):
    mon: 00:00 - 00:00
    tue: 00:00 - 00:00
    wed: 00:00 - 00:00
    thu: 00:00 - 00:00
    fri: 00:00 - 00:00
    sat: 00:00 - 00:00
    sun: 00:00 - 00:00

Stream: ws://HERE/connect
  {quotes} quote(s) in 3 s (3.3 a second)
  delay, Capital.com to here: median some ms, 95% under some ms, worst some ms (includes the difference between the two clocks)
"""
    rows = by_minute.split("\n\n")[0].splitlines()
    assert sum(int(row.split()[1]) for row in rows) == quotes and sum(int(row.split()[2]) for row in rows) == quotes // 2
    for row in rows:
        found = re.fullmatch(r"\d\d:(\d\d) {9}([ \d]{6})  ([ \d]{7})  ([ \d]{18})   21[\d./]+  \|  21000\.50/21009\.00/20990\.50/21001\.50", row)
        assert found and int(found[4]) == int(found[1]), row
    assert by_minute.endswith("""

(the first and last minutes are only partly seen)
No whole minute to compare with Capital.com's volume (run it longer, while the market is open).
""")
    assert [f"{request.method} {request.name}" for request in capital.asked] == ["POST session", "GET US100", "GET US100", "DELETE session"]


def test_the_probe_tells_what_it_heard_without_its_minutes(programs, capital):
    capital.answers("US100", Answer(200, capital.markets["US100"]), refused(400, "error.invalid.daterange"))
    ran = probe(programs, capital, "--epic", "US100", "--minutes", "0.05")
    until(lambda: capital.listeners("US100"), 20)
    capital.quotes("US100", 21000.5, 21001.3, int(time.time() * 1000) - 40)
    code, said, wrong = ended(ran)
    refusal = "Capital.com answered 400 for GET /api/v1/prices/US100 (error.invalid.daterange)"
    assert code == 1 and wrong == f"{refusal}\n" and "  1 quote(s) in " in said
    assert re.search(r"\d\d:\d\d {14}1 {8}1 {19}-   21000\.50/21000\.50/21000\.50/21000\.50  \|  -\n", said), said


FOUND = """Logged in to the demo account.
1 market(s) for 'tech':
  US100            US Tech 100  (INDICES, TRADEABLE)
Name one with --epic to see its quotes, or in trade.config.capital_feed.instruments.
"""


@pytest.mark.parametrize("settings, asked_for, account", [({}, [], "demo"), ({"environment": "live"}, [], "live"), ({"environment": "live"}, ["--environment", "demo"], "demo")])
def test_in_its_container_the_probe_has_the_login_and_the_account_of_the_feed(programs, server, capital, start, settings, asked_for, account):
    start({"enabled": False, **settings})
    number = len(server.services) - 1
    given = {"WATA_CONFIG_PATH": f"{server.folder}/etc/config-{number}.json", "WATA_KEYS_DIR": f"{server.folder}/keys-{ROLE}-{number}"}
    assert ended(probe(programs, capital, "--search", "tech", *asked_for, login={}, **given))[:2] == (0, FOUND.replace("the demo", f"the {account}"))


def test_the_probe_finds_the_oldest_candle(programs, capital):
    # A Thursday that follows a Wednesday without any: found by the first of the questions that go through the days.
    today = datetime.now(timezone.utc).replace(hour=0, minute=0, second=0, microsecond=0)
    wednesday = today - timedelta(days=(today.weekday() - 2 + 6) % 7 + 1)
    begins = wednesday - timedelta(days=6) + timedelta(hours=7, minutes=30)
    capital.prices["US100"] = [candle(at) for at in (begins, begins + timedelta(hours=1), wednesday + timedelta(hours=9), wednesday + timedelta(hours=10))]
    code, said, wrong = ended(probe(programs, capital, "--history", "US100,XX"))
    assert (code, wrong) == (0, "") and said == f"""Logged in to the demo account.
How far back Capital.com's 1-minute candles go: a question a second, and under a minute for each instrument.

US100: US Tech 100 (INDICES, USD), market TRADEABLE
  1-minute candles since {begins:%Y-%m-%d %H:%M} UTC
  from 08:00 to 24:00 UTC: 2 on {wednesday:%Y-%m-%d}, each with a bid and an ask; 2 on {wednesday:%Y-%m-%d}

XX: Capital.com does not have it (error.not-found.epic). --search finds its names.
"""
    questions = [request for request in capital.asked if request.method == "GET"]
    assert [request.name for request in questions] == ["US100"] * 9 + ["XX"]
    first = dict(urllib.parse.parse_qsl(questions[1].path.partition("?")[2]))
    assert first == {"resolution": "MINUTE", "from": f"{wednesday:%Y-%m-%d}T08:00:00", "to": f"{wednesday:%Y-%m-%d}T23:59:00", "max": "960"}


def test_the_probe_ends_its_search_when_it_is_asked_to_slow_down(programs, capital):
    capital.answers("US100", Answer(200, capital.markets["US100"]), refused(429, "error.too-many.requests"))
    code, said, wrong = ended(probe(programs, capital, "--history", "US100,XX"))
    assert code == 1 and wrong == "Capital.com asked to slow down (429) for GET /api/v1/prices/US100\n"
    assert said.endswith("\n\nUS100: US Tech 100 (INDICES, USD), market TRADEABLE\n  nothing was learnt of its past\n")


def test_the_probe_searches_and_says_what_is_wrong(programs, capital):
    def probed(*arguments, **settings):
        return ended(probe(programs, capital, *arguments, **settings))

    assert probed("--search", "tech") == (0, FOUND, "")
    assert probed("--search", "it's not there") == (0, 'Logged in to the demo account.\nNothing found for "it\'s not there".\n', "")
    refusal = "Capital.com refused the login (error.invalid.details). Check the three variables and the account (live).\n"
    assert probed("--epic", "US100", "--environment", "live", login={**LOGIN, "password": "another"})[::2] == (1, refusal)
    capital.asked.clear()
    missing = "No login: set the Capital.com login in the admin's Credentials (read in the feed's container), or CAPITAL_IDENTIFIER, CAPITAL_PASSWORD in the environment.\n"
    assert probed("--epic", "US100", login={"api_key": LOGIN["api_key"]}) == (2, "", missing)
    assert (probed()[0], probed("--epic", "US100", "--search", "a")[0], capital.asked) == (2, 2, [])


def test_without_a_stand_in_the_real_one_is_not_asked(programs, capital):
    code, said, wrong = ended(probe(programs, capital, "--search", "tech", WATA_CAPITAL_API=""))
    assert (code, said, capital.asked) == (1, "", []) and "Capital.com did not answer (ConnectError)" in wrong
