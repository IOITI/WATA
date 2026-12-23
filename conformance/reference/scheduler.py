"""
What the scheduler must do (``internal/scheduler``): when each of its jobs is due, as Python's ``schedule`` library
finds it, and what each does. Days of the service are lived here in a moment, on a clock led from one job to the next.
"""

import contextlib
import datetime
import importlib
import json
import logging
import os
import re
import signal
import socket
import sys
import tempfile
import threading
import time
import types
from unittest import mock

from conformance.reference import ROOT, answers
from conformance.reference.asking import FAULTS, _play
from conformance.reference.disk import GB
from conformance.reference.notifier import Lines

SCHEDULER = "internal/scheduler"
UTC = datetime.timezone.utc


class Clock:
    """The clock of a container, in UTC, which goes when it is told to."""

    def __init__(self, now: datetime.datetime):
        self.now = now
        clock = self

        class Datetime(datetime.datetime):
            @classmethod
            def now(cls, tz=None):
                return clock.now.astimezone(tz) if tz else clock.now.replace(tzinfo=None)

        self.datetime = Datetime

    def sleep(self, seconds: float) -> None:
        self.now += datetime.timedelta(seconds=seconds)

    def time(self) -> float:
        return self.now.timestamp()


@contextlib.contextmanager
def told_by(clock: Clock):
    """The schedule library on this clock, in a container's timezone."""
    import schedule

    before = os.environ.get("TZ")
    os.environ["TZ"] = "UTC"
    time.tzset()
    try:
        with mock.patch.object(schedule, "datetime", types.SimpleNamespace(datetime=clock.datetime, timedelta=datetime.timedelta, time=datetime.time)):
            yield
    finally:
        os.environ.pop("TZ")
        if before is not None:
            os.environ["TZ"] = before
        time.tzset()


# ── the hours ──

# None whose clocks changed between the time-zone databases of the two (Morocco's, in 2026).
ZONES = ("Europe/Paris",) * 5 + ("America/New_York",) * 4 + ("UTC", "Australia/Lord_Howe", "America/Los_Angeles", "Asia/Kathmandu", "Asia/Kolkata")
HOURS = ("22:00", "09:00", "21:55", "15:55", "17:30", "00:00", "02:00", "02:30", "03:00", "23:59")
# The days on which the clocks of the two zones change, and those of Lord Howe Island, by half an hour.
CHANGES = tuple(datetime.date(*day) for day in (
    (2026, 10, 25), (2026, 11, 1), (2027, 3, 14), (2027, 3, 28), (2027, 10, 31), (2027, 11, 7), (2026, 10, 4), (2027, 4, 4)))


@answers(SCHEDULER, "turns", count=320)
def turns(draw, count):
    """The moments a job of every day was due, for a service that starts then: some over a year, most around a change of the clocks."""
    import schedule

    asked = 0
    while asked < count:
        zone, at = draw.choice(ZONES), draw.choice(HOURS)
        day = draw.choice(CHANGES) if draw.random() < 0.7 else datetime.date(2026, 10, 1) + datetime.timedelta(days=draw.randrange(420))
        start = datetime.datetime(day.year, day.month, day.day, tzinfo=UTC) + datetime.timedelta(
            days=draw.randrange(-5, 2), seconds=draw.randrange(86_400), microseconds=draw.choice((0, 0, 250_000)))
        days = 370 if asked < 4 else 8
        if asked < 2:
            zone, at = ("Europe/Paris", "22:00") if asked == 0 else ("America/New_York", "15:55")
        until, late, takes = start + datetime.timedelta(days=days), draw.choice((0.0, 0.4, 0.99)), draw.choice((0.0, 0.25, 12.0))
        asleep = None
        if draw.random() < 0.15:  # a machine that is stopped for a while, and goes on
            stopped = start + datetime.timedelta(hours=draw.randrange(1, 80))
            asleep = [stopped, stopped + datetime.timedelta(hours=draw.randrange(1, 60), seconds=draw.randrange(3600))]
        clock, due = Clock(start), []

        def do():
            due.append(job.next_run)
            clock.sleep(takes)

        with told_by(clock):
            scheduler = schedule.Scheduler()
            job = scheduler.every().day.at(at, tz=zone).do(do)
            while job.next_run <= until.replace(tzinfo=None) and len(due) < 400:
                clock.now = max(clock.now, job.next_run.replace(tzinfo=UTC) + datetime.timedelta(seconds=late))
                if asleep and asleep[0] <= clock.now < asleep[1]:
                    clock.now = asleep[1]
                scheduler.run_pending()
        if len(due) == 400:
            continue  # done each second for an hour: an hour whose day is the one before in UTC
        asked += 1
        yield {
            "zone": zone, "at": at, "start": start.isoformat(), "until": until.isoformat(), "late": late, "takes": takes,
            "asleep": [moment.isoformat() for moment in asleep] if asleep else None, "due": [f"{moment:%Y-%m-%dT%H:%M}" for moment in due],
        }


# ── the service ──

def _configured(changes: dict) -> dict:
    """The tests' configuration with other values, each at its dotted path."""
    with open(os.path.join(ROOT, "tests", "test_config.json"), encoding="utf-8") as file:
        config = json.load(file)
    for path, value in changes.items():
        *way, last = path.split(".")
        section = config
        for key in way:
            section = section.setdefault(key, {})
        section[last] = value
    return config


@contextlib.contextmanager
def started(changes: dict, clock: Clock, say, waits=None):
    """
    The service's own module on this configuration, its loop ended as it began: its jobs are planned, and wait. What it
    logs is told to ``say``, after the opening of its log. ``waits`` are the pauses between its attempts, its own if None.
    """
    import schedule

    import src.delivery
    import src.logging_helper
    import src.vault.loader

    opened = []  # nothing is written before

    def open_log(manager, application):
        logging.getLogger("httpx").setLevel(logging.WARNING)  # as the real one does
        opened.append(application)
        say("LOG", application)

    def at_once():
        sys.modules["src.scheduler"].stopping = True

    heard = signal.getsignal(signal.SIGTERM)
    with tempfile.TemporaryDirectory() as folder:
        path = os.path.join(folder, "config.json")
        with open(path, "w", encoding="utf-8") as file:
            json.dump(_configured(changes), file)
        schedule.clear()
        sys.modules.pop("src.scheduler", None)
        with (
            told_by(clock), mock.patch.dict(os.environ, {"WATA_CONFIG_PATH": path}), contextlib.redirect_stdout(None),
            Lines("root", lambda level, line: opened and level != "DEBUG" and say(level, line)),
            mock.patch.object(src.logging_helper, "setup_logging", open_log),
            mock.patch.object(src.vault.loader, "load_blocking", lambda *_, **__: None),
            mock.patch.object(src.delivery.deliver, "__defaults__", (src.delivery.RETRY_WAITS_SECONDS if waits is None else waits, clock.sleep)),
        ):
            try:
                with mock.patch.object(schedule, "run_pending", at_once), mock.patch.object(time, "sleep", lambda seconds: None):
                    service = importlib.import_module("src.scheduler")
                service.datetime, service.time = clock.datetime, clock
                service.DISK_LATEST = os.path.join(folder, "latest.json")
                yield service
            finally:
                signal.signal(signal.SIGTERM, heard)
                sys.modules.pop("src.scheduler", None)
                schedule.clear()


def _rule(kind: str, **settings) -> dict:
    return {"rule_type": kind, "rule_name": kind, "rule_config": settings}


def _rules(*others: dict, close="21:55", **hours) -> list[dict]:
    """The rules a service cannot do without, and others."""
    return [
        _rule("allowed_indices", indice_ids={"us100": 1}), _rule("market_closed_dates", market_closed_dates=[]), _rule("signal_validation", max_signal_age_seconds=8),
        _rule("market_hours", **{"trading_start_hour": 8, "trading_end_hour": 22, "risky_trading_start_hour": 21, "risky_trading_start_minute": 54, **hours}),
        _rule("day_trading", percent_profit_wanted_per_days=1.7, max_day_loss_percent=-25.0, dont_enter_trade_if_day_profit_is_more_than=1.25,
              close_position_time=close), *others,
    ]


def _limits(draw) -> dict:
    """Settings of the risk_management rule: numbers of both kinds, and what is none."""
    given = {
        "cooldown_after_loss_minutes": (0, 5, 30, 12.5, 30.0, -1, True, False, None, "10", [10]),
        "max_trades_per_day": (0, 8, 8.0, 1, -2, True, None, "8", {}),
        "pause_below_balance_eur": (0, 500, 800.5, 1234567, 1234567.8, 0.00001, None), "pause_after_drawdown_percent": (0, 20, 12.5, 33.3333333, None),
        "max_consecutive_losses": (0, 3, 12, None), "max_drawdown_from_day_best_percent": (0, 5, 2.25, 0.1 + 0.2, None),
    }
    wrong = draw.random() < 0.15
    return {key: draw.choice([value for value in values if wrong or key[0] == "p" or key[4] in "cd" or type(value) in (int, float)])
            for key, values in given.items() if draw.random() < 0.6}


@answers("internal/rules", "lines", count=200)
def lines(draw, count):
    """What a service says of the rules it goes by, as it starts; or why it does not start."""
    from src.trade.rules import TradingRule

    class Configuration:
        def __init__(self, zone, rules):
            self._values = {"trade.config.general.timezone": zone, "trade.rules": rules}

        def get_config_value(self, path, default=None):
            return self._values.get(path, default)

    for _ in range(count):
        zone, limits, said, refused = draw.choice(ZONES), _limits(draw), [], None
        rules = _rules(*([_rule("risk_management", **limits)] if limits else []))
        with Lines("root", lambda level, line: said.append(line)):
            try:
                TradingRule(Configuration(zone, rules), None)
            except TypeError as e:
                refused = str(e)
        yield {"zone": zone, "limits": json.dumps(limits) if limits else None, "lines": said, "refused": refused}


@answers(SCHEDULER, "starts", count=60)
def starts(draw, count):
    """What a service says as it starts, and when each of its jobs is first due; or why it does not start."""
    import pytz
    import schedule

    for _ in range(count):
        others = [_rule("risk_management", max_trades_per_day=8)] if draw.random() < 0.3 else []
        if draw.random() < 0.3:
            others.append(_rule("macro_news", minutes_before=draw.choice((5, 0)), minutes_after=15, events=["FOMC", "CPI"]))
        hours = {"timezone": draw.choice((None, "", "America/New_York", "Europe/Paris", "UTC", "Asia/Kolkata"))} if draw.random() < 0.6 else {}
        rules = _rules(*others, close=draw.choice(("21:55", "15:55", "17:30", "09:05", "9:55", "0:30", "00:00", "23:59")), **hours)
        changes = {"trade.rules": rules, "trade.config.general.timezone": "" if draw.random() < 0.07 else draw.choice(ZONES)}
        if draw.random() < 0.1:  # not asked for but where the trading mode says day_trading
            changes["trade.config.trading_mode"] = "swing"
            rules[:] = [rule for rule in rules if rule["rule_type"] != "day_trading"]
        start = datetime.datetime(2026, 10, 1, tzinfo=UTC) + datetime.timedelta(days=draw.randrange(420), seconds=draw.randrange(86_400), microseconds=draw.choice((0, 731)))
        said, refused, due = [], None, []
        try:
            with started(changes, Clock(start), lambda level, line: said.append([level, line])):
                due = [job.next_run.replace(tzinfo=UTC).isoformat() for job in schedule.jobs]
        except Exception as e:
            if not said:
                raise  # what the configuration refuses is asked elsewhere (conformance/reference/settings.py)
            refused = "unknown timezone" if isinstance(e, pytz.UnknownTimeZoneError) else str(e)  # which says the name alone
        said = [line for line in said[1:] if line[1] not in ("WATA scheduler is running", "WATA scheduler stopped")]
        yield {"changes": json.dumps(changes), "start": start.isoformat(), "lines": said, "refused": refused, "due": due}


# ── what the jobs do ──

NO_TOKEN = "neither PostgreSQL nor the token file holds one"
REFUSALS = ("[Errno 111] Connection refused", "timed out", "Server disconnected without sending a response.", "Server error '503 Service Unavailable' for url 'http://web_server1/x'\nFor more")
EARLY = tuple(datetime.date(*day) for day in ((2026, 11, 27), (2026, 12, 24), (2027, 11, 26), (2028, 7, 3), (2028, 11, 24)))


def _sample(draw, at: datetime.datetime) -> str | None:
    """The newest sample of the disk around those days: fine, low, old, or none that can be read."""
    total = 96 * GB
    free = draw.choice((60, 60, 12, 3)) * GB
    sample = {"v": 1, "at": (at + datetime.timedelta(hours=draw.randrange(-30, 30))).isoformat(), "trend": {"available_per_day": -0.2 * GB, "days": 14},
              "filesystems": [{"mount": "/", "total": total, "available": free, "wata": True}]}
    return draw.choice((json.dumps(sample),) * 7 + (None, "", "[]", "{", json.dumps({**sample, "at": None})))


class Queues:
    """RabbitMQ: it takes the messages, or is not there."""

    def __init__(self, say, failures: list):
        self._say, self._failures = say, failures
        self.is_open = True

    def connect(self):
        import pika

        if self._failures and (failure := self._failures.pop(0)):
            raise pika.exceptions.AMQPConnectionError(failure)
        return self

    def channel(self):
        return types.SimpleNamespace(queue_declare=lambda queue, durable=False: None, basic_publish=lambda exchange, routing_key, body: self._say(routing_key, body))

    def close(self):
        pass


@answers(SCHEDULER, "days", count=48)
def days(draw, count):
    """
    What the service did in a day or two, with the moment of each thing: the lines of its log, and what it sent.

    The Saturdays before the clocks go back are left out: Python does its daily jobs twice then (``turns``).
    """
    import schedule

    from src.trade.macro_calendar import read_calendar
    from src.trade.market_calendar import read_market_calendar
    from src.web_server_token import NoWebServerToken

    known = sorted({event.day for events in read_calendar().by_day.values() for event in events})[-1]
    whole = read_market_calendar().until
    asked = 0
    while asked < count:
        near = draw.random()
        if near < 0.55:
            day = draw.choice(EARLY)
        elif near < 0.75:  # the calendar of releases runs out, then that of the market
            day = known + datetime.timedelta(days=draw.randrange(-40, 10))
        elif near < 0.85:
            day = whole + datetime.timedelta(days=draw.randrange(-34, 8))
        else:
            day = datetime.date(2026, 10, 1) + datetime.timedelta(days=draw.randrange(420))
        start = datetime.datetime(day.year, day.month, day.day, tzinfo=UTC) + datetime.timedelta(
            seconds=draw.randrange(-40_000, 70_000), microseconds=draw.choice((0, 0, 250_000)))
        until = start + datetime.timedelta(hours=draw.choice((16, 24, 40)))
        if any(start.date() <= change - datetime.timedelta(days=1) <= until.date() for change in CHANGES if change.month > 9):
            continue
        asked += 1

        others = [_rule("macro_news", minutes_before=5, minutes_after=15, **draw.choice(({}, {"events": ["CPI"]}, {"events": ["PPI", "JOLTS"]})))] if draw.random() < 0.6 else []
        in_new_york = draw.random() < 0.4
        hours = {"timezone": "America/New_York", "trading_start_hour": 9, "trading_end_hour": 16, "risky_trading_start_hour": 15} if in_new_york else {}
        close = draw.choice(("15:55", "15:30", "15:59") if in_new_york else ("21:55", "21:30", "21:55", "17:30"))
        changes = {"trade.rules": _rules(*others, close=close, **hours), "trade.config.general.timezone": "UTC" if draw.random() < 0.1 else "Europe/Paris"}
        late, takes = draw.choice((0.0, 0.4, 0.99)), draw.choice((0.0, 0.03, 2.0))
        no_token = NO_TOKEN if draw.random() < 0.1 else None
        posts = [draw.choice((None, *REFUSALS)) for _ in range(6)] if draw.random() < 0.4 else []
        puts = [draw.choice((None, None, "RabbitMQ is down")) for _ in range(6)] if draw.random() < 0.25 else []
        sample = _sample(draw, start)
        settings = draw.choice((json.dumps({"reporting": {"disk_warning_free_percent": 70}}), "{", "[]", None, "{}"))

        clock, events, refusals = Clock(start), [], list(posts)

        def say(what, words):
            events.append([clock.now.isoformat(), what, words])

        def post(address, json, headers, timeout):
            clock.sleep(takes)
            say("signal", importlib.import_module("json").dumps(json))
            if refusals and (why := refusals.pop(0)):
                raise ConnectionError(why)
            return types.SimpleNamespace(raise_for_status=lambda: None)

        def get_token():
            if no_token:
                raise NoWebServerToken(no_token)
            return "made-up"

        with started(changes, clock, say) as service:
            events.clear()  # the start's lines are asked in starts
            service.httpx = types.SimpleNamespace(post=post)
            service.WebServerToken = lambda manager: types.SimpleNamespace(get_token=get_token)
            service.rabbit_connection = Queues(say, list(puts)).connect
            for path, text in ((service.config_path, settings), (service.DISK_LATEST, sample)):
                if text is not None:
                    with open(path, "w", encoding="utf-8") as file:
                        file.write(text)
                elif os.path.exists(path):
                    os.remove(path)
            while (due := min(job.next_run for job in schedule.jobs).replace(tzinfo=UTC)) <= until:
                clock.now = max(clock.now, due + datetime.timedelta(seconds=late))
                schedule.run_pending()
        yield {
            "changes": json.dumps(changes), "start": start.isoformat(), "until": until.isoformat(), "late": late, "takes": takes, "no_token": no_token,
            "posts": posts, "puts": puts, "sample": sample, "settings": settings, "events": events,
        }


@answers(SCHEDULER, "refusals", count=len(FAULTS) + 1)
def refusals(draw, count):
    """Why the web server did not take the signal, in the words of the log and of Telegram; "" when it took it."""
    def played(name: str) -> str:
        sent, then = FAULTS.get(name, (b"", "close"))
        said, over = [], threading.Event()
        with socket.create_server(("127.0.0.1", 0)) as listener:
            port = listener.getsockname()[1]
            if name == "nobody listens":
                listener.close()
            else:
                threading.Thread(target=_play, args=(listener, sent, then, over), daemon=True).start()
            changes = {"trade.rules": _rules(), "trade.config.signal_polling": {"service_url": f"http://127.0.0.1:{port}/", "request_timeout_seconds": 0.2}}
            with started(changes, Clock(datetime.datetime(2026, 11, 20, 20, 55, tzinfo=UTC)), lambda level, line: said.append((level, line)), waits=()) as service:
                said.clear()
                service.WebServerToken = lambda manager: types.SimpleNamespace(get_token=lambda: "made-up")
                service.rabbit_connection = Queues(lambda queue, body: None, []).connect
                service.job_close_position()
            over.set()
        level, line = said[0]
        if level == "INFO":
            return ""
        why = line.removeprefix("Failed to send internal signal to web_server: ")
        assert why != line and (why in json.loads(said[1][1].partition(", message ")[2])["message"]), said
        return re.sub(r"^\[Errno \d+\]", "[Errno N]", why.replace(str(port), "PORT"))

    for name in ("nobody listens", *FAULTS)[:count]:
        sent, then = FAULTS.get(name, (b"", "close"))
        yield {"name": name, "sent": sent.decode(), "then": then, "words": played(name)}
