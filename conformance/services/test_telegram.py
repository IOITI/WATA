"""
The telegram service from outside: the messages of its queue sent to the bot's chat, one at a time, and the bot's
commands answered from the database.

The queue has one name for everybody, so each test starts the service on an empty one and stops it before the next.
"""

import json
import re
import signal
import time
from datetime import datetime, timedelta, timezone
from zoneinfo import ZoneInfo

import pytest

from conformance.conftest import needed
from conformance.fakes.scripted import CUT, Answer
from conformance.fakes.telegram import Telegram, refused
from conformance.harness import until
from conformance.queues import Queues

ROLE, QUEUE = "telegram", "telegram_channel"
TOKEN, CHAT = "123456789:made-up-for-the-tests-0123456789ab", 4242


@pytest.fixture(scope="module")
def queues():
    return Queues(needed("WATA_TEST_RABBITMQ"))


@pytest.fixture(scope="module")
def server(place):
    place.tables()
    place.seal("telegram.bot", {"token": TOKEN, "chat_id": str(CHAT)})
    return place


@pytest.fixture
def telegram():
    with Telegram(TOKEN, CHAT) as api:
        yield api


class Started:
    """The service, and what its log says since it was started."""

    def __init__(self, place, service):
        self._place, self.service = place, service

    @property
    def log(self) -> str:
        try:
            log = self._place.log("wata-telegram")
        except FileNotFoundError:
            return ""
        return log.rpartition("Started wata-telegram application")[2]

    def says(self, line: str, seconds: float = 20) -> None:
        def said():
            assert self.service.process.poll() is None, f"it ended:\n{self.service.output()[-4000:]}"
            return line in self.log

        until(said, seconds)

    def lines(self, *levels: str) -> list[str]:
        """Its lines of these levels, without their moment nor what follows a line's first one."""
        found = re.findall(r"^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d,\d{3} - (\w+) - ([\w.]+) - (.*)$", self.log, re.MULTILINE)
        return [f"{name}: {line}" for level, name, line in found if level in levels]


@pytest.fixture
def start(server, queues, telegram):
    """Starts the service on an empty queue, led to the stand-in."""
    queues.taken(QUEUE)
    services = []

    def starting(changes: dict | None = None) -> Started:
        services.append(server.start(ROLE, changes=changes, environment=telegram.environment))
        return Started(server, services[-1])

    yield starting
    for service in services:
        service.stop()


def message(text) -> bytes:
    return json.dumps({"message": text}).encode()


def check(place) -> tuple:
    """What the service wrote of the bot for the admin's Credentials."""
    found = place.sql("SELECT ok, detail FROM credential_check WHERE name = 'telegram.bot' AND role = 'telegram'")
    return tuple(found[0].values()) if found else ()


# ── the messages of the queue ──


def test_a_message_is_sent_to_the_bots_chat(server, queues, telegram, start):
    service = start()
    service.says("WATA telegram sender is running")
    until(lambda: queues.readers(QUEUE) == 1)  # what the admin's health looks at
    said = "🛑 WATA: Été, 1 234,50 €\n\tand \"quotes\" </b>"
    queues.put(QUEUE, message(said))
    until(lambda: telegram.sent == [said])
    [asked] = telegram.of("sendMessage")
    assert (asked.method, asked.path) == ("POST", f"/bot{TOKEN}/sendMessage")
    assert asked.headers["content-type"] == "application/json"
    assert asked.body == json.dumps({"chat_id": str(CHAT), "text": said}).encode()
    service.says("Sent to Telegram: 🛑 WATA: Été, 1 234,50 €")
    until(lambda: check(server) == (True, "Messages taken"))
    assert service.lines("WARNING", "ERROR", "CRITICAL") == [] and telegram.of("getUpdates") == []


def test_messages_are_sent_in_their_order_one_at_a_time(queues, telegram, start):
    telegram.answers("sendMessage", *(Answer(200, {"ok": True}, after=0.3) for _ in range(3)))
    texts = ["the first", "the second", "the third"]
    queues.put(QUEUE, *map(message, texts))
    start()
    until(lambda: len(telegram.of("sendMessage")) == 3, 20)
    asked = telegram.of("sendMessage")
    assert [request.json["text"] for request in asked] == texts
    assert all(later.at - earlier.at >= 0.3 for earlier, later in zip(asked, asked[1:]))


def test_what_is_no_message_is_dropped_and_the_next_one_sent(queues, telegram, start):
    queues.put(QUEUE, b"no json", b'{"text": "no message"}', b'["message"]', b'{"message": "\xe9"}', message("a message"))
    service = start()
    until(lambda: telegram.sent == ["a message"], 20)
    assert service.lines("WARNING", "ERROR") == [
        f"root: A queued item that is no message was dropped: {why}" for why in ("JSONDecodeError", "KeyError", "TypeError", "UnicodeDecodeError")]


def test_a_message_telegram_refuses_for_what_it_is_is_dropped(server, queues, telegram, start):
    why = "Bad Request: can't parse entities: Unsupported start tag \"b1\" at byte offset 0"
    telegram.answers("sendMessage", refused(400, why))
    queues.put(QUEUE, message("<b1>refused"))
    service = start()
    until(lambda: check(server) == (False, f"Refused a message: 400 {why}"), 20)
    queues.put(QUEUE, message("the next one"))
    until(lambda: telegram.sent == ["the next one"])
    assert service.lines("WARNING", "ERROR") == [
        f"root: Telegram refused a message (400): {why}", "root: Dropped a message Telegram refused: <b1>refused"]
    assert len(telegram.of("sendMessage")) == 2
    until(lambda: check(server) == (True, "Messages taken"))


def test_a_message_telegram_cannot_take_for_now_is_tried_again(server, queues, telegram, start):
    telegram.answers("sendMessage", refused(429, "Too Many Requests: retry after 3", retry_after=3), Answer(502, "<html>502 Bad Gateway</html>"), CUT)
    queues.put(QUEUE, message("in the end"))
    service = start()
    until(lambda: check(server) == (False, "Could not take a message for now: 429 Too Many Requests: retry after 3"), 20)
    until(lambda: telegram.sent == ["in the end"], 25)
    asked = telegram.of("sendMessage")
    assert [request.json["text"] for request in asked] == ["in the end"] * 4
    assert all(5 <= later.at - earlier.at < 7 for earlier, later in zip(asked, asked[1:]))
    assert service.lines("WARNING", "ERROR") == [
        "root: Telegram refused a message (429): Too Many Requests: retry after 3", "root: Telegram refused a message (502): ",
        "root: Telegram could not be reached: ConnectionError"]
    until(lambda: check(server) == (True, "Messages taken"))


@pytest.mark.parametrize("wrong", [refused(401, "Unauthorized"), refused(400, "Bad Request: chat not found")])
def test_nothing_is_dropped_while_the_bot_or_its_chat_is_wrong(queues, telegram, start, wrong):
    telegram.answers("sendMessage", *[wrong] * 5)
    queues.put(QUEUE, message("kept"), message("behind it"))
    service = start()
    until(lambda: len(telegram.of("sendMessage")) >= 2, 25)
    service.service.stop()
    assert sorted(item for item, _ in until(lambda: queues.waiting(QUEUE) == 2 and queues.taken(QUEUE))) == sorted([message("kept"), message("behind it")])
    assert set(service.lines("WARNING", "ERROR")) == {f"root: Telegram refused a message ({wrong.status}): {wrong.body['description']}"}


def test_without_a_bot_the_messages_wait_in_the_queue(runtime, place, queues, telegram, start):
    place.sql("ALTER TABLE credential RENAME TO credential_aside")
    try:
        place.tables()
        queues.put(QUEUE, message("kept"))
        service = start({"telegram.bot_token": "", "telegram.chat_id": "", **ON})
        said = "No Telegram bot: set it from the admin's Credentials. The messages wait in the queue."
        service.says(said)
        time.sleep(0.5)
        code, took = service.service.stop()
        assert took < 3 and code == stopped(runtime)
        assert (telegram.asked, queues.taken(QUEUE)) == ([], [(message("kept"), None)])
        assert service.lines("WARNING", "ERROR") == [f"root: {said}"]  # said again in ten minutes
    finally:
        place.sql("DROP TABLE credential")
        place.sql("ALTER TABLE credential_aside RENAME TO credential")


def test_a_database_that_cannot_be_read_yet_is_waited_for(runtime, queues, telegram, start):
    queues.put(QUEUE, message("kept"))
    service = start({"postgresql.dsn": "postgresql://wata:made-up@127.0.0.1:9/wata"})
    service.says("trying again in 2 s")
    code, took = service.service.stop()
    assert took < 5 and code == stopped(runtime)
    assert (telegram.asked, queues.taken(QUEUE)) == ([], [(message("kept"), None)])
    assert "WATA telegram sender is running" not in service.log


def test_no_log_holds_the_bots_token(queues, telegram, start):
    telegram.answers("sendMessage", CUT, refused(401, "Unauthorized"))
    telegram.answers("getUpdates", CUT)
    queues.put(QUEUE, message(f"a message that names https://api.telegram.org/bot{TOKEN}/getMe"))
    service = start({"reporting.telegram_commands": True})
    until(lambda: len(telegram.sent) == 1, 25)
    service.says("Sent to Telegram: ")
    for written in (service.log, service.service.output()):
        assert TOKEN not in written and TOKEN.partition(":")[2] not in written


# ── its stop ──


def stopped(runtime) -> int:
    """The exit code of a stop. The Python listens to none and is killed by it, at once; the Go ends what it does."""
    return 0 if runtime.name == "go" else -signal.SIGTERM


def test_it_stops_at_once_when_nothing_is_in_hand(runtime, queues, start):
    service = start({"reporting.telegram_commands": True})
    until(lambda: queues.readers(QUEUE) == 1, 20)
    code, took = service.service.stop()
    assert code == stopped(runtime) and took < 3
    until(lambda: queues.readers(QUEUE) == 0)


def test_a_stop_loses_no_message(runtime, queues, telegram, start):
    telegram.answers("sendMessage", Answer(200, {"ok": True}, after=2))
    queues.put(QUEUE, message("in hand"), message("behind it"))
    service = start()
    until(lambda: telegram.of("sendMessage"), 20)
    code, took = service.service.stop()
    assert code == stopped(runtime) and took < 10  # Docker's patience
    start()
    until(lambda: "behind it" in telegram.sent, 20)
    asked = [request.json["text"] for request in telegram.of("sendMessage")]
    if runtime.name == "go":  # the Python, killed as it sent one, sends it again
        assert asked == ["in hand", "behind it"]
    assert set(asked) == {"in hand", "behind it"} and queues.taken(QUEUE) == []


# ── the bot's commands ──

ON = {"reporting.telegram_commands": True, "trade.config.price_recorder.enabled": True, "trade.config.capital_feed.enabled": True}
HELP = """WATA answers these commands, and only reads: nothing here pauses, resumes, closes, restarts or changes anything.
/status: services, pause, Saxo login, prices, positions, today, next US release
/positions: open positions and their live value
/day: today's trades
/signals: the last 5 signals and what became of them
/help: this list"""


def test_a_command_of_the_bots_chat_is_answered_once(telegram, start):
    telegram.writes("/help", ago=600)  # while the service was stopped
    telegram.writes("/help", chat=999)
    telegram.writes("hello")
    telegram.writes("/Help@wata_bot now")
    service = start(ON)
    until(lambda: telegram.sent, 20)
    telegram.writes("/close 7829220002")
    until(lambda: len(telegram.sent) == 2)
    assert telegram.sent == [HELP, f"Unknown command /close.\n\n{HELP}"]
    for asked in telegram.of("sendMessage"):
        assert asked.json["chat_id"] == str(CHAT)
    until(lambda: telegram.of("getUpdates")[-1].json.get("offset") == 700_000_006)
    first, *more = telegram.of("getUpdates")
    assert first.body == b'{"timeout": 50, "allowed_updates": ["message"]}'
    assert [asked.json for asked in more] == [{"timeout": 50, "allowed_updates": ["message"], "offset": offset} for offset in (700_000_005, 700_000_006)]
    assert service.lines("WARNING", "ERROR") == ["src.mq_telegram.updates: A message to the bot from another chat was passed over"]
    assert re.sub(r"\d+ s ago", "N s ago", "\n".join(line for line in service.lines("INFO") if "updates" in line)) == """\
src.mq_telegram.updates: Reading the bot's commands (reporting.telegram_commands)
src.mq_telegram.updates: A command of N s ago was not answered: /help
src.mq_telegram.updates: Answering the command /help
src.mq_telegram.updates: Answering the command /close"""


def test_the_queues_messages_are_sent_while_an_update_is_waited_for(queues, telegram, start):
    start(ON)
    until(lambda: telegram.of("getUpdates"), 20)
    queues.put(QUEUE, message("beside it"))
    until(lambda: telegram.sent == ["beside it"])
    assert len(telegram.of("getUpdates")) == 1


def test_six_commands_a_minute_are_answered(telegram, start):
    for _ in range(9):
        telegram.writes("/help")
    start(ON)
    until(lambda: len(telegram.sent) == 7, 20)
    until(lambda: telegram.of("getUpdates")[-1].json.get("offset") == 700_000_010)
    assert telegram.sent[:6] == [HELP] * 6
    assert re.fullmatch(r"Too many commands: the next ones are answered again in (59|60) s\.", telegram.sent[6])


def test_the_commands_read_what_the_services_wrote(server, telegram, start):
    now = datetime.now(timezone.utc)
    zone = next(zone for zone in ("Europe/Paris", "America/New_York") if 1 <= now.astimezone(ZoneInfo(zone)).hour < 23)  # where the day goes on
    here = now.astimezone(ZoneInfo(zone))
    login = now + timedelta(days=9)
    for service, figures in (
        ("trader", {"poll_failing_since": None, "saxo_login": {"renewal_failing_since": None}, "saxo_session": {"trade_level": "FullTradingAndChat"}}),
        ("position_monitor", {"stream_connected": True, "positions_listed": 1, "rest_fallback_since": None, "close_intents": []}),
    ):
        server.sql("INSERT INTO service_heartbeat VALUES ($1, $2, $2, '0.115.0', $3::jsonb)", service, now, json.dumps(figures))
    for statement in (
        "INSERT INTO trade_risk_state VALUES ('entries_paused_since', $1), ('entries_paused_by_account_guard', $1)",
        "INSERT INTO capital_feed_state (id, updated_at, started_at, state) VALUES (1, $1, $1, 'streaming')",
        "INSERT INTO price_recorder_coverage VALUES ($1, true, 40, 38)",
        "INSERT INTO turbo_data_position (position_id, action, position_status, execution_time_open, position_amount, position_open_price, instrument_name,"
        " position_max_performance_percent) VALUES ('7829220002', 'long', 'Open', $1, 220, 4.52, 'Turbo Long NASDAQ 100 23500 BNP', 2.4)",
        "INSERT INTO position_live_value VALUES ('7829220002', 4.61, 1.99, $1)",
        "INSERT INTO turbo_data_position (position_id, action, position_status, execution_time_open, execution_time_close,"
        " position_total_performance_percent, position_profit_loss, position_close_reason)"
        " VALUES ('7829220001', 'short', 'Closed', $1, $1, -1.25, -12.5, 'Stop loss hit at -1.20 % on 7829220001')",
        "INSERT INTO signal_journal (signal_uuid, action, indice, confidence, received_timestamp, decided_at, outcome, reason)"
        " VALUES ('u1', 'long', 'us100', 0.85, $1, $1, 'refused', 'Breaking trading rule: entries are paused')",
    ):
        server.sql(statement, now)
    server.sql("INSERT INTO saxo_token (environment, refresh_expires_at) VALUES ('live', $1)", login)
    service = start({**ON, "trade.config.general.timezone": zone})
    said = {}
    for command in ("/status", "/positions", "/day", "/signals"):
        telegram.writes(command)
        until(lambda: len(telegram.sent) > len(said), 20)
        # When it was asked, and how long ago the rows were written then.
        said[command] = re.sub(r"\bat \d\d:\d\d \(", "at HH:MM (", re.sub(r"\d+ s ago", "N s ago", telegram.sent[-1]))
    at, day = f"{here:%H:%M}", f"{here:%a} {here.day} {here:%b}"
    status = said["/status"].splitlines()
    assert status[:9] == [
        f"WATA at HH:MM ({zone})", "Trader: running (v0.115.0)", "Position monitor: streaming, 1 position at Saxo",
        f"Entries: PAUSED by the account guard since {at}",
        "Saxo login: renewable until {0:%a} {0.day} {0:%b} {0:%H:%M}".format(login.astimezone(ZoneInfo(zone))),
        "Capital.com feed: streaming, N s ago", "Price recorder: recording 38 instruments, N s ago", "Positions: 1 open, live +1.99 %",
        "Today: 1 trade closed, −1.25 % compounded, −12.50 €"]
    assert status[-1].startswith("Next US release: ") and all(line.startswith("US market: ") for line in status[9:-1])
    assert said["/positions"] == f"""\
1 open position at HH:MM ({zone})

Long · Turbo Long NASDAQ 100 23500 BNP
Bought {at}: 220 at 4.52 €
Now 4.61 € (+1.99 %), N s ago
Best +2.40 %, worst not recorded"""
    assert said["/day"] == f"""\
Today, {day} ({zone})
Today: 1 trade closed, −1.25 % compounded, −12.50 €
{at} → {at}  Short  −1.25 %  Stop loss hit at -1.20 % on …
Open: Long since {at}, live +1.99 %
Positions opened today: 2 of 8 a day at most"""
    assert said["/signals"] == f"""\
Last 1 signal ({zone})
{here:%H:%M:%S} long us100, confidence 0.85: refused, entries are paused"""
    assert service.lines("WARNING", "ERROR") == []


def test_a_database_lost_since_is_said_in_the_chat(server, telegram, start):
    with server.a_way_to_the_database() as (way, address):
        start({**ON, "postgresql.dsn": address})
        until(lambda: telegram.of("getUpdates"), 20)
        way.close()
        telegram.writes("/signals")
        until(lambda: telegram.sent)
        way.open()
        telegram.writes("/signals")
        until(lambda: len(telegram.sent) == 2)
    lost, back = telegram.sent
    assert lost == "Could not read WATA's database (ConnectionRefusedError): nothing was answered."
    assert "signal" in back and "Could not" not in back


def test_a_getupdates_refused_is_said_once_and_costs_no_message(queues, telegram, start):
    telegram.answers("getUpdates", refused(409, "Conflict: terminated by other getUpdates request; make sure that only one bot instance is running"))
    service = start(ON)
    service.says("Another program reads this bot's updates, or it has a webhook")
    queues.put(QUEUE, message("sent all the same"))
    until(lambda: telegram.sent == ["sent all the same"])
    assert service.lines("WARNING", "ERROR") == [
        "src.mq_telegram.updates: The bot's commands are not read: Conflict: terminated by other getUpdates request; make sure that only one bot instance is "
        "running. Another program reads this bot's updates, or it has a webhook"]
    assert len(telegram.of("getUpdates")) == 1
    time.sleep(0.5)
    assert len(telegram.of("getUpdates")) == 1  # it waits a minute
