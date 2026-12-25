"""
The scheduler from outside: whole days of it, on a clock that is led from one hour that matters to the next; the close of
the day when the web server, RabbitMQ or the database fail, by the machine's own clock; how it starts and stops.
"""

import contextlib
import csv
import dataclasses
import json
import math
import os
import re
import time
from datetime import date, datetime, timedelta, timezone
from zoneinfo import ZoneInfo

import pytest

from conformance import calendars
from conformance.conftest import needed
from conformance.fakes.clock import Clock
from conformance.fakes.scripted import CUT, Answer, Scripted
from conformance.harness import Place, Service, until
from conformance.queues import DURABLE, Queues

ROLE = "scheduler"
TOKEN = "made-up-token-of-the-tests-0123456789abcdefghi"
PARIS, NEW_YORK = ZoneInfo("Europe/Paris"), ZoneInfo("America/New_York")
TAKEN = {"status": "success"}
TIMED_OUT = Answer(200, TAKEN, after=2.6)  # later than the 2 s a web server has
FAILED = "The scheduler could not send close-position to the web server: {}. The position monitor sells what is still held once the day's close is past."


@pytest.fixture(scope="module")
def queues():
    return Queues(needed("WATA_TEST_RABBITMQ"))


@pytest.fixture(scope="module")
def server(place):
    place.tables()
    place.seal("internal.token", {"token": TOKEN})
    return place


@pytest.fixture
def running():
    """What a test starts, stopped when it ends."""
    with contextlib.ExitStack() as started:
        yield started


def start(running: contextlib.ExitStack, place: Place, *answers, changes: dict | None = None, **how) -> tuple[Service, Scripted]:
    """A scheduler with a log of its own, and its web server, which gives these answers, then takes everything."""
    web = running.enter_context(Scripted(lambda request: Answer(200, TAKEN)))
    web.answers("signal", *answers)
    service = place.start(ROLE, changes={
        "logging.persistant.log_path": os.path.join(place.folder, "var", "log", str(len(place.services))),
        "trade.config.signal_polling.service_url": f"{web.address}/", **(changes or {})}, **how)
    running.callback(service.stop)
    return service, web


# ── whole days ──


def at(day: date, hour: str, zone: ZoneInfo) -> datetime:
    return datetime.fromisoformat(f"{day} {hour}").replace(tzinfo=zone)


def minute(moment: datetime) -> str:
    """As the signals, the messages and the log say it: by UTC."""
    return f"{moment.astimezone(timezone.utc):%Y-%m-%dT%H:%M}"


# The folder that each language names for the next days of the calendars. Both read the Go's here (conformance/calendars.py).
CALENDARS = {"python": "src/trade/data", "go": "internal/market/data"}


def days(calendar: str, **row) -> list[date]:
    """The days that a calendar of the repository holds, of the rows that have these values."""
    with open(calendars.path(calendar), encoding="utf-8") as file:
        rows = csv.DictReader(line for line in file if not line.startswith("#"))
        return [date.fromisoformat(one["date"]) for one in rows if row.items() <= one.items()]


def last(calendar: str, **row) -> date:
    return max(days(calendar, **row))


def night_of_an_early_close(moment: float) -> bool:
    """
    New York is still in a day that closes early, the clocks here in the next: a close of the day at this hour, which no
    WATA has, is sent for the early close too, by the Python as by the Go.
    """
    eve = datetime.fromtimestamp(moment, NEW_YORK).date()
    return eve != datetime.fromtimestamp(moment, timezone.utc).date() and eve in days("us_market_calendar", kind="early_close")


@pytest.fixture
def living(led, server, queues, running, tmp_path):
    """Starts a scheduler in ``tmp_path`` at a moment that is chosen, and gives its clock with it."""
    for queue in DURABLE:
        queues.taken(queue)

    def begin(moment: datetime, changes: dict | None = None) -> tuple[Clock, Service, Scripted]:
        clock = Clock(str(tmp_path), moment)
        service, web = start(running, server, changes=changes, runtime=led, within=str(tmp_path), environment=clock.environment)
        service.says("WATA scheduler is running")
        return clock, service, web

    return begin


def test_the_jobs_of_a_day(runtime, living, queues, tmp_path):
    """A day on which the US market closes early, at 13:00. Its hours are New York's here, the mornings and the evenings Paris's."""
    day = last("us_market_calendar", name="The day after Thanksgiving", close_new_york="13:00")
    os.makedirs(tmp_path / "var" / "lib" / "disk")
    (tmp_path / "var" / "lib" / "disk" / "latest.json").write_text(json.dumps({
        "at": f"{day}T07:30:04Z", "filesystems": [{"mount": "/", "total": 100_000_000_000, "available": 12_000_000_000, "wata": True}]}))
    clock, service, web = living(at(day, "08:00", PARIS), {
        "trade.rules.macro_news": {"events": ["FOMC"]}, "trade.rules.day_trading.close_position_time": "15:55",
        "trade.rules.market_hours.timezone": "America/New_York", "trade.rules.market_hours.trading_end_hour": 16,
        "trade.rules.market_hours.risky_trading_start_hour": 15})
    with open(service.config, encoding="utf-8") as file:
        config = json.load(file)
    config["reporting"]["disk_critical_free_percent"] = 20  # by the operator, since the service was started
    with open(service.config, "w", encoding="utf-8") as file:
        json.dump(config, file)

    clock.shows(at(day, "08:59:59", PARIS))
    service.says("WATA: Disk: ")
    clock.shows(at(day, "12:53:30", NEW_YORK))
    time.sleep(2)
    assert web.asked == []
    clock.shows(at(day, "12:55:00", NEW_YORK))  # as long before the early close as 15:55 is before 16:00
    until(lambda: len(web.asked) == 1 == service.log.count("Sent internal signal"))  # its line is of that minute too
    clock.shows(at(day, "12:56:30", NEW_YORK))  # it looks once more, and does not send it twice
    time.sleep(2)
    assert len(web.asked) == 1
    clock.shows(at(day, "15:54:59", NEW_YORK))
    until(lambda: len(web.asked) == 2 == service.log.count("Sent internal signal"))
    clock.shows(at(day, "21:59:59", PARIS))
    service.says("Send message to channel trading-ops")
    code, took = service.stop()
    assert code == 0 and took < 3

    morning, evening = minute(at(day, "09:00", PARIS)), minute(at(day, "22:00", PARIS))
    early, close = minute(at(day, "12:55", NEW_YORK)), minute(at(day, "15:55", NEW_YORK))
    signals = [request.json for request in web.asked]
    for signal, due in zip(signals, (early, close), strict=True):
        sent = signal["signal_timestamp"]
        assert sent.startswith(due) and signal == {"action": "close-position", "indice": "n/a", "signal_timestamp": sent, "alert_timestamp": sent}
    [(report, _)] = queues.taken("trading-ops")
    asked, never = json.loads(report)["mqsend_timestamp"], "2024-05-09T12:26:00Z"
    assert asked.startswith(evening) and report.decode() == json.dumps(
        {"action": "daily_stats", "indice": "n/a", "signal_timestamp": never, "alert_timestamp": never, "mqsend_timestamp": asked})
    warnings = [body.decode() for body, _ in queues.taken("telegram_channel")]
    assert warnings == [json.dumps({"message": text}) for text in (
        *said_of_the_releases(runtime, last("macro_calendar", event="FOMC"), day),
        "🛑 WATA: Disk: 12.0 GB free of 100.0 GB (12.0 %): under the critical level of 20 %.")]
    written = [(moment[:16].replace(" ", "T"), level, line) for moment, level, line in service.written()]
    assert written[written.index((minute(at(day, "08:00", PARIS)), "INFO", "root: WATA scheduler is running")) + 1:] == [
        *((morning, "INFO", f"root: Send message to channel telegram_channel, message {body}") for body in warnings),
        (early, "INFO", "root: Early close of the US market today: closing positions (The day after Thanksgiving)"),
        (early, "INFO", f"root: Sent internal signal to web_server: {signals[0]}"),
        (close, "INFO", f"root: Sent internal signal to web_server: {signals[1]}"),
        (evening, "INFO", f"root: Send message to channel trading-ops, message {report.decode()}"),
        (evening, "INFO", "root: WATA scheduler stopped")]


def said_of_the_releases(runtime, until: date, day: date) -> list[str]:
    """From 30 days before the last release that the calendar of the repository holds."""
    left = (until - day).days
    what = {"python": "update it (python -m lab calendar check)", "go": f"add the next ones to {CALENDARS['go']}/macro_calendar.csv"}[runtime.name]
    if left > 30:
        return []
    if left >= 0:
        return [f"⚠️ WATA: The calendar of US releases ends on {until}, in {left} day(s): {what}, then deploy."]
    return [f"⚠️ WATA: The calendar of US releases ended on {until}: no window is kept around them since. "
            f"{what[0].upper()}{what[1:]}, then deploy."]


def test_the_end_of_the_market_calendar_is_said_each_morning(runtime, living, queues):
    ends = last("us_market_calendar").replace(month=12, day=31)  # it holds whole years
    day = ends - timedelta(days=3)
    clock, service, _ = living(at(day, "08:00", PARIS))
    clock.shows(at(day, "08:59:59", PARIS))
    service.says("Send message to channel telegram_channel")
    [(body, _)] = queues.taken("telegram_channel")
    assert json.loads(body) == {"message": (
        f"⚠️ WATA: The calendar of US market days ends on {ends}, in 3 day(s): add the next year to {CALENDARS[runtime.name]}/us_market_calendar.csv, then deploy.")}


def test_a_daily_job_is_done_once_on_the_saturday_before_the_clocks_go_back(runtime, living, queues):
    """
    The one thing that the Go does otherwise, on purpose (docs/go-port/README.md): Python's library, whose day is 24 hours
    of UTC, does each of them again an hour later.
    """
    friday, saturday, sunday = (date(2027, 10, day) for day in (29, 30, 31))
    clock, service, web = living(at(friday, "14:00", PARIS))
    again = runtime.name == "python"
    reports = {at(friday, "22:00", PARIS): True, at(saturday, "22:00", PARIS): True, at(saturday, "23:00", PARIS): again, at(sunday, "22:00", PARIS): True}
    five = timedelta(minutes=5)  # the close is at 21:55
    for report, comes in reports.items():
        for moment, line in ((report - five, "Sent internal signal to web_server"), (report, "Send message to channel trading-ops")):
            before = service.log.count(line)
            clock.shows(moment - timedelta(seconds=1))
            if comes:
                until(lambda: service.log.count(line) > before)
                time.sleep(1)  # it reckons the job's next time once it is over: of the clock then, not of the one it is given next
            else:
                time.sleep(2.5)
    due = [report for report, comes in reports.items() if comes]
    assert [request.json["signal_timestamp"][:16] for request in web.asked] == [minute(report - five) for report in due]
    assert [json.loads(body)["mqsend_timestamp"][:16] for body, _ in queues.taken("trading-ops")] == [minute(report) for report in due]


# ── the close of the day ──


@dataclasses.dataclass
class Closes:
    """Several schedulers that close the day at the same minute, the next one: it is waited for once."""

    due: float  # time.monotonic() of that minute
    moment: datetime
    by: dict[str, tuple[Service, Scripted]]
    stopped: tuple[int, float]  # the exit code of the one that was stopped meanwhile, and how long it took
    queues: Queues
    messages: list[bytes]

    def delays(self, web: Scripted) -> list[float]:
        """When a web server was given the signal, in seconds after the minute."""
        return [asked.at - self.due for asked in web.asked]

    def told(self, words: str) -> list[str]:
        """What the telegram service is given to say that holds these words."""
        for body, mode in self.queues.taken("telegram_channel"):
            assert mode in (None, 1)  # RabbitMQ keeps it in memory alone
            self.messages.append(body)
        said = [json.loads(body)["message"] for body in self.messages]
        assert self.messages == [json.dumps({"message": text}).encode() for text in said]
        return [text for text in said if words in text]


def quiet(moment: float, *zones: ZoneInfo) -> ZoneInfo:
    """The first of these zones where that moment is no hour of another job, and of the same day as in UTC."""
    for zone in (*zones, ZoneInfo("UTC"), ZoneInfo("Asia/Kathmandu")):
        there = datetime.fromtimestamp(moment, zone)
        if there.date() == datetime.fromtimestamp(moment, timezone.utc).date() and not {(there.hour, there.minute // 5)} & {(8, 11), (9, 0), (21, 11), (22, 0)}:
            return zone
    raise AssertionError("no quiet zone")


@pytest.fixture(scope="module")
def closes(runtime, server, queues, tmp_path_factory):
    queues.taken("telegram_channel")
    minute = math.ceil((time.time() + 25) / 60) * 60  # the time to start them all
    if night_of_an_early_close(minute):
        pytest.skip("the night of an early close in New York: the day's close at this hour is sent twice, in either language")
    due = time.monotonic() + minute - time.time()
    trading = quiet(minute, PARIS, NEW_YORK)
    market = quiet(minute, *(zone for zone in (NEW_YORK, ZoneInfo("Asia/Tokyo"), PARIS) if zone != trading))

    def closing(zone: ZoneInfo) -> dict:
        return {"trade.config.general.timezone": trading.key, "trade.rules.day_trading.close_position_time": f"{datetime.fromtimestamp(minute, zone):%H:%M}"}

    with contextlib.ExitStack() as running:
        bare = Place(runtime, str(tmp_path_factory.mktemp("bare")), needed("WATA_TEST_POSTGRES_DSN"), needed("WATA_TEST_RABBITMQ"))  # no credential there
        running.callback(bare.close)
        bare.tables()
        way, address = running.enter_context(server.a_way_to_the_database())
        by = {
            "taken": start(running, server, changes={**closing(market), "trade.rules.market_hours.timezone": market.key}),
            "restarting": start(running, server, TIMED_OUT, CUT, changes=closing(trading)),
            "stopped": start(running, server, Answer(503, ""), changes=closing(trading)),
            "refused": start(running, server, *[Answer(401, "")] * 3, changes={**closing(trading), "rabbitmq.hostname": "127.0.0.1:9"}),
            "without a token": start(running, bare, changes=closing(trading)),
            "alone": start(running, server, changes={**closing(trading), "trade.config.signal_polling.service_url": "http://127.0.0.1:9"}),
        }
        for service, _ in by.values():
            service.says("WATA scheduler is running")
        way.close()
        time.sleep(max(0.0, due - 7 - time.monotonic()))
        by["late"] = late, _ = start(running, server, changes={**closing(trading), "postgresql.dsn": address})
        late.says("trying again in 2 s")
        assert time.monotonic() < due, "the schedulers took too long to start"
        stopping, web = by["stopped"]
        until(lambda: web.asked, 40)
        stopped = stopping.stop()
        way.open()
        late.says("WATA scheduler is running", 30)
        yield Closes(due, datetime.fromtimestamp(minute, timezone.utc), by, stopped, queues, [])


def test_the_close_is_given_to_the_web_server_at_its_minute_by_the_clocks_of_the_market(closes):
    service, web = closes.by["taken"]
    until(lambda: web.asked)
    [asked], [delay] = web.asked, closes.delays(web)
    assert (asked.method, asked.path, asked.headers["authorization"]) == ("POST", "/internal/signal", f"Bearer {TOKEN}")
    assert asked.headers["content-type"] == "application/json"
    assert -0.1 < delay < 2.5  # it looks each second
    sent = asked.json
    moment = datetime.strptime(sent["signal_timestamp"], "%Y-%m-%dT%H:%M:%SZ").replace(tzinfo=timezone.utc)
    assert 0 <= (moment - closes.moment).total_seconds() < 3
    assert asked.body.decode() == json.dumps({
        "action": "close-position", "indice": "n/a", "signal_timestamp": f"{moment:%Y-%m-%dT%H:%M:%SZ}", "alert_timestamp": f"{moment:%Y-%m-%dT%H:%M:%SZ}"})
    service.says(f"Sent internal signal to web_server: {sent}")
    assert service.lines("WARNING", "ERROR", "CRITICAL") == []


def test_a_web_server_that_starts_again_is_tried_again(closes):
    service, web = closes.by["restarting"]
    service.says("Sent internal signal to web_server: ")
    first, second, third = closes.delays(web)
    assert 3.95 <= second - first < 5.0  # 2 s for an answer, and 2 s more, as two requests are heard here
    assert 3.95 <= third - second < 4.8
    assert web.asked[0].body == web.asked[1].body == web.asked[2].body  # of the moment of the close, not of the attempt
    assert service.lines("WARNING", "ERROR") == []


def test_a_close_that_nobody_takes_is_said_on_telegram(closes):
    service, _ = closes.by["alone"]
    service.says("Send message to channel telegram_channel")
    [error] = service.lines("ERROR")
    why = error.removeprefix("root: Failed to send internal signal to web_server: ")
    assert re.fullmatch(r"\[Errno \d+\] Connection refused", why)
    [said] = closes.told("Connection refused")
    assert said == FAILED.format(why)
    assert service.lines("INFO")[-1] == f"root: Send message to channel telegram_channel, message {json.dumps({'message': said})}"


def test_without_a_token_nothing_is_asked_and_it_is_said(closes):
    service, web = closes.by["without a token"]
    service.says("Send message to channel telegram_channel")
    [error] = service.lines("ERROR")
    why = error.removeprefix("root: Not sent to the web server (close-position): ")
    assert why != error and web.asked == []
    assert closes.told(why) == [FAILED.format(why)]


def test_a_rabbitmq_that_is_down_is_said_and_ends_nothing(closes):
    service, web = closes.by["refused"]
    service.says("Failed to connect to RabbitMQ: ", 30)
    refused, lost, *again = service.lines("ERROR")  # the Go tries it again each minute, the Python never
    assert all(line == lost for line in again)
    assert refused == f"root: Failed to send internal signal to web_server: Client error '401 Unauthorized' for url '{web.address}/internal/signal'"
    assert "\nFor more information check: https://developer.mozilla.org/en-US/docs/Web/HTTP/Status/401\n" in service.log
    assert lost.startswith("root: Failed to connect to RabbitMQ: ") and len(web.asked) == 3
    code, took = service.stop()
    assert code == 0 and took < 3


def test_a_close_in_hand_is_finished_when_docker_stops_the_service(closes):
    service, web = closes.by["stopped"]
    code, took = closes.stopped
    assert code == 0 and took < 5
    first, second = closes.delays(web)
    assert 2.0 <= second - first < 2.8
    *_, sent, last = service.lines("INFO")
    assert sent.startswith("root: Sent internal signal to web_server: ") and last == "root: WATA scheduler stopped"


def test_a_close_whose_minute_passed_while_the_credentials_were_waited_for_is_sent_late_and_once(closes):
    service, web = closes.by["late"]
    service.says("Sent internal signal to web_server: ")
    time.sleep(2.2)
    [delay] = closes.delays(web)
    assert 0 < delay < 30
    assert web.asked[0].headers["authorization"] == f"Bearer {TOKEN}"


def test_no_log_holds_the_web_servers_token(closes):
    closes.by["taken"][0].says("Sent internal signal to web_server: ")
    for service, _ in closes.by.values():
        assert TOKEN not in service.log and TOKEN not in service.output()


# ── its start and its stop ──


def test_it_says_that_it_runs_by_which_rules_and_that_it_stopped(server, running):
    service, web = start(running, server, changes={
        "trade.rules.risk_management.pause_below_balance_eur": 750, "trade.rules.risk_management.max_consecutive_losses": 3})
    service.says("WATA scheduler is running")
    code, took = service.stop()
    assert code == 0 and took < 3
    assert [(level, line) for _, level, line in service.written()] == [("INFO", line) for line in (
        f"root: {'-' * 32} Started wata-scheduler application",
        "root: Trading rules using timezone: Europe/Paris", "root: Cooldown after loss: 10 minutes", "root: Max trades per day: 8",
        "root: Account guard: pause below 750 € or 0 % under the highest (0: off)", "root: Day breakers: 3 losses in a row, 0 points under the day's best (0: off)",
        "src.vault.loader: Credentials of the scheduler service: internal.token from the database",
        "root: WATA scheduler is running", "root: WATA scheduler stopped")]
    assert web.asked == []


def test_it_stops_at_once_and_cleanly_as_it_waits_for_its_credentials(server, running):
    service, _ = start(running, server, changes={"postgresql.dsn": "postgresql://wata:made-up@127.0.0.1:9/wata"})
    service.says("trying again in 2 s")
    code, took = service.stop()
    assert code == 0 and took < 5
    assert service.lines("INFO")[-2:] == ["root: WATA scheduler is running", "root: WATA scheduler stopped"]


@pytest.mark.parametrize("change, why", [
    ({"trade.rules.day_trading.close_position_time": "9:55"}, "Invalid time format for a daily job (valid format is HH:MM(:SS)?)"),
    ({"trade.rules.risk_management.max_trades_per_day": "8"}, ("'>' not supported between instances of 'str' and 'int'", "risk_management.max_trades_per_day must be a number (0: off)")),
    ({"trade.rules": []}, "Missing required trading rules: allowed_indices, market_closed_dates, signal_validation, market_hours"),
])
def test_what_it_cannot_run_on_ends_it_at_its_start(server, running, change, why, runtime):
    service, _ = start(running, server, changes=change)
    if "9:55" in change.values() and runtime.name == "go":  # an hour that the configuration takes, and the Go too
        service.says("WATA scheduler is running")
        return
    why = why if isinstance(why, str) else why[runtime.name == "go"]
    assert service.process.wait(20) == 1
    assert why in service.output() and "WATA scheduler is running" not in service.log
