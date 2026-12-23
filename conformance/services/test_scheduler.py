"""
The scheduler from outside: the close of the day handed to the web server at its minute, what is said when nobody takes
it, and how the service starts and stops.

Several schedulers close the day at the same minute, the next one, each with a web server that answers otherwise: the
tests wait for that minute once. What is done at 22:00 and at 09:00 cannot be waited for: ``internal/scheduler`` holds
it to what the Python did, on a clock that is led there (``conformance/reference/scheduler.py``).
"""

import dataclasses
import json
import math
import os
import re
import time
from datetime import datetime, timezone
from zoneinfo import ZoneInfo

import pytest

from conformance.conftest import needed
from conformance.fakes.scripted import CUT, Answer, Scripted
from conformance.harness import Place, Service, until
from conformance.queues import Queues

ROLE = "scheduler"
TOKEN = "made-up-token-of-the-tests-0123456789abcdefghi"
TIMED_OUT = Answer(200, {"status": "success"}, after=2.6)  # later than the 2 s a web server has
FAILED = "The scheduler could not send close-position to the web server: {}. The position monitor sells what is still held once the day's close is past."


@pytest.fixture(scope="module")
def queues():
    return Queues(needed("WATA_TEST_RABBITMQ"))


@pytest.fixture(scope="module")
def server(place):
    place.tables()
    place.seal("internal.token", {"token": TOKEN})
    return place


@dataclasses.dataclass
class Started:
    """A scheduler, its web server, and where its log is."""

    service: Service
    web: Scripted | None
    logs: str

    @property
    def log(self) -> str:
        try:
            with open(os.path.join(self.logs, "wata-scheduler", "wata-scheduler.log"), encoding="utf-8") as log:
                return log.read()
        except FileNotFoundError:
            return ""

    def says(self, line: str, seconds: float = 20) -> None:
        def said():
            assert self.service.process.poll() is None, f"it ended:\n{self.service.output()[-4000:]}"
            return line in self.log

        until(said, seconds)

    def lines(self, *levels: str) -> list[str]:
        """Its own lines of these levels, without their moment nor what follows a line's first one. Those that Python's
        client of RabbitMQ writes beside them go by other names."""
        found = re.findall(r"^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d,\d{3} - (\w+) - root - (.*)$", self.log, re.MULTILINE)
        return [line for level, line in found if level in levels]


def start(place, name: str, *answers, changes: dict | None = None) -> Started:
    """A scheduler with a log of its own, and a web server that gives these answers, then takes everything."""
    web = Scripted(lambda request: Answer(200, {"status": "success"})).__enter__()
    web.answers("signal", *answers)
    logs = os.path.join(place.folder, "var", "log", name)
    os.makedirs(logs)
    settings = {"logging.persistant.log_path": logs, "trade.config.signal_polling.service_url": f"{web.address}/", **(changes or {})}
    return Started(place.start(ROLE, changes=settings), web, logs)


# ── the close of the day ──


@dataclasses.dataclass
class Closes:
    """The schedulers of the minute that was waited for."""

    due: float  # time.monotonic() of that minute
    moment: datetime
    by: dict[str, Started]
    stopped: tuple[int, float]  # the exit code of the one that was stopped meanwhile, and how long it took
    queues: Queues
    messages: list[bytes]

    def delays(self, name: str) -> list[float]:
        """When the web server was given the signal, in seconds after the minute."""
        return [asked.at - self.due for asked in self.by[name].web.of("signal")]

    def told(self, words: str) -> list[str]:
        """What the telegram service is given to say that holds these words."""
        for body, mode in self.queues.taken("telegram_channel"):
            assert mode in (None, 1)  # RabbitMQ keeps it in memory alone
            self.messages.append(body)
        said = [json.loads(body)["message"] for body in self.messages]
        assert self.messages == [json.dumps({"message": text}).encode() for text in said]
        return [text for text in said if words in text]


def quiet(moment: float, *zones: str) -> str:
    """The first of these zones where that moment is no hour of another job, and of the same day as in UTC."""
    for zone in (*zones, "UTC", "Asia/Kathmandu"):
        there = datetime.fromtimestamp(moment, ZoneInfo(zone))
        if there.date() == datetime.fromtimestamp(moment, timezone.utc).date() and not {(there.hour, there.minute // 5)} & {(8, 11), (9, 0), (21, 11), (22, 0)}:
            return zone
    raise AssertionError("no quiet zone")


@pytest.fixture(scope="module")
def closes(runtime, server, queues, tmp_path_factory):
    queues.taken("telegram_channel")
    minute = math.ceil((time.time() + 25) / 60) * 60  # the time to start them all
    due = time.monotonic() + minute - time.time()
    trading = quiet(minute, "Europe/Paris", "America/New_York")
    market = quiet(minute, *(zone for zone in ("America/New_York", "Asia/Tokyo", "Europe/Paris") if zone != trading))

    def at(zone: str) -> dict:
        close = f"{datetime.fromtimestamp(minute, ZoneInfo(zone)):%H:%M}"
        return {"trade.config.general.timezone": trading, "trade.rules.day_trading.close_position_time": close}

    bare = Place(runtime, str(tmp_path_factory.mktemp("bare")), needed("WATA_TEST_POSTGRES_DSN"), needed("WATA_TEST_RABBITMQ"))  # no credential there
    by = {}
    try:
        bare.tables()
        with server.a_way_to_the_database() as (way, address):
            by["taken"] = start(server, "taken", changes={**at(market), "trade.rules.market_hours.timezone": market})
            by["restarting"] = start(server, "restarting", TIMED_OUT, CUT, changes=at(trading))
            by["stopped"] = start(server, "stopped", Answer(503, ""), changes=at(trading))
            by["refused"] = start(server, "refused", *[Answer(401, "")] * 3, changes={**at(trading), "rabbitmq.hostname": "127.0.0.1:9"})
            by["without a token"] = start(bare, "without", changes=at(trading))
            by["alone"] = start(server, "alone", changes={**at(trading), "trade.config.signal_polling.service_url": "http://127.0.0.1:9"})
            for one in by.values():
                one.says("WATA scheduler is running")
            way.close()
            time.sleep(max(0.0, due - 7 - time.monotonic()))
            by["late"] = start(server, "late", changes={**at(trading), "postgresql.dsn": address})
            by["late"].says("trying again in 2 s")
            assert time.monotonic() < due, "the schedulers took too long to start"
            until(lambda: by["stopped"].web.of("signal"), 40)
            stopped = by["stopped"].service.stop()
            way.open()
            by["late"].says("WATA scheduler is running", 30)
            yield Closes(due, datetime.fromtimestamp(minute, timezone.utc), by, stopped, queues, [])
    finally:
        for one in by.values():
            one.service.stop()
            one.web.__exit__()
        bare.close()


def test_the_close_is_given_to_the_web_server_at_its_minute_by_the_clocks_of_the_market(closes):
    until(lambda: closes.delays("taken"))
    [asked], [delay] = closes.by["taken"].web.asked, closes.delays("taken")
    assert (asked.method, asked.path, asked.headers["authorization"]) == ("POST", "/internal/signal", f"Bearer {TOKEN}")
    assert asked.headers["content-type"] == "application/json"
    assert -0.1 < delay < 2.5  # it looks each second
    sent = asked.json
    at = datetime.strptime(sent["signal_timestamp"], "%Y-%m-%dT%H:%M:%SZ").replace(tzinfo=timezone.utc)
    assert 0 <= (at - closes.moment).total_seconds() < 3
    assert list(sent.items()) == [("action", "close-position"), ("indice", "n/a"), ("signal_timestamp", f"{at:%Y-%m-%dT%H:%M:%SZ}"), ("alert_timestamp", f"{at:%Y-%m-%dT%H:%M:%SZ}")]
    closes.by["taken"].says(f"Sent internal signal to web_server: {sent}")
    assert closes.by["taken"].lines("WARNING", "ERROR", "CRITICAL") == []


def test_a_web_server_that_starts_again_is_tried_again(closes):
    closes.by["restarting"].says("Sent internal signal to web_server: ", 20)
    first, second, third = closes.delays("restarting")
    assert 4.0 <= second - first < 5.0  # 2 s for an answer, and 2 s more
    assert 4.0 <= third - second < 4.8
    asked = closes.by["restarting"].web.asked
    assert asked[0].body == asked[1].body == asked[2].body  # of the moment of the close, not of the attempt
    assert closes.by["restarting"].lines("WARNING", "ERROR") == []


def test_a_close_that_nobody_takes_is_said_on_telegram(closes):
    closes.by["alone"].says("Send message to channel telegram_channel", 20)
    [error] = closes.by["alone"].lines("ERROR")
    why = error.removeprefix("Failed to send internal signal to web_server: ")
    assert re.fullmatch(r"\[Errno \d+\] Connection refused", why)
    [said] = closes.told("Connection refused")
    assert said == FAILED.format(why)
    assert closes.by["alone"].lines("INFO")[-1] == f"Send message to channel telegram_channel, message {json.dumps({'message': said})}"


def test_without_a_token_nothing_is_asked_and_it_is_said(closes):
    without = closes.by["without a token"]
    without.says("Send message to channel telegram_channel", 20)
    [error] = without.lines("ERROR")
    why = error.removeprefix("Not sent to the web server (close-position): ")
    assert why != error and without.web.asked == []
    assert closes.told(why) == [FAILED.format(why)]


def test_a_rabbitmq_that_is_down_loses_what_was_to_be_said_and_nothing_more(closes):
    refused = closes.by["refused"]
    refused.says("Failed to connect to RabbitMQ: ", 30)
    address = f"{refused.web.address}/internal/signal"
    assert refused.lines("ERROR")[0] == f"Failed to send internal signal to web_server: Client error '401 Unauthorized' for url '{address}'"
    assert "\nFor more information check: https://developer.mozilla.org/en-US/docs/Web/HTTP/Status/401\n" in refused.log
    assert len(refused.web.asked) == 3 and len(refused.lines("ERROR")) == 2
    code, took = refused.service.stop()
    assert code == 0 and took < 3


def test_a_close_in_hand_is_finished_when_docker_stops_the_service(closes):
    code, took = closes.stopped
    assert code == 0 and took < 5
    first, second = closes.delays("stopped")
    assert 2.0 <= second - first < 2.8
    *_, sent, last = closes.by["stopped"].lines("INFO")
    assert sent.startswith("Sent internal signal to web_server: ") and last == "WATA scheduler stopped"


def test_a_close_whose_minute_passed_while_the_credentials_were_waited_for_is_sent_late_and_once(closes):
    closes.by["late"].says("Sent internal signal to web_server: ")
    time.sleep(2.2)
    [delay] = closes.delays("late")
    assert 0 < delay < 30
    assert closes.by["late"].web.asked[0].headers["authorization"] == f"Bearer {TOKEN}"


def test_no_log_holds_the_web_servers_token(closes):
    closes.by["taken"].says("Sent internal signal to web_server: ")
    for one in closes.by.values():
        assert TOKEN not in one.log and TOKEN not in one.service.output()


# ── its start and its stop ──


def test_it_says_that_it_runs_by_which_rules_and_that_it_stopped(server):
    began = start(server, "rules", changes={"trade.rules.risk_management.pause_below_balance_eur": 750, "trade.rules.risk_management.max_consecutive_losses": 3})
    began.says("WATA scheduler is running")
    code, took = began.service.stop()
    assert code == 0 and took < 3
    assert "Started wata-scheduler application" in began.log
    assert [line for line in began.lines("INFO") if "Started" not in line] == [
        "Trading rules using timezone: Europe/Paris", "Cooldown after loss: 10 minutes", "Max trades per day: 8",
        "Account guard: pause below 750 € or 0 % under the highest (0: off)", "Day breakers: 3 losses in a row, 0 points under the day's best (0: off)",
        "WATA scheduler is running", "WATA scheduler stopped"]
    assert began.lines("WARNING", "ERROR", "CRITICAL") == [] and began.web.asked == []


def test_it_stops_at_once_and_cleanly_as_it_waits_for_its_credentials(server):
    waiting = start(server, "waiting", changes={"postgresql.dsn": "postgresql://wata:made-up@127.0.0.1:9/wata"})
    waiting.says("trying again in 2 s")
    code, took = waiting.service.stop()
    assert code == 0 and took < 5
    assert waiting.lines("INFO")[-2:] == ["WATA scheduler is running", "WATA scheduler stopped"]


@pytest.mark.parametrize("change, why", [
    ({"trade.rules.day_trading.close_position_time": "9:55"}, "Invalid time format for a daily job (valid format is HH:MM(:SS)?)"),
    ({"trade.rules.risk_management.max_trades_per_day": "8"}, "'>' not supported between instances of 'str' and 'int'"),
    ({"trade.rules": []}, "Missing required trading rules: allowed_indices, market_closed_dates, signal_validation, market_hours"),
])
def test_what_it_cannot_run_on_ends_it_at_its_start(server, change, why):
    ended = start(server, f"ended {len(server.services)}", changes=change)
    assert ended.service.process.wait(20) == 1
    assert why in ended.service.output() and "WATA scheduler is running" not in ended.log
