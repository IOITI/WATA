"""
What the telegram service must answer: what becomes of each message of the queue (``internal/notifier``), and what the
bot says to its commands, to whom and how often (``internal/notifier/bot``).
"""

import datetime
import json
import logging
import types

from conformance.reference import a_gauss, answers
from conformance.reference.telegram import TEXTS, Answer, a_value

NOTIFIER, BOT = "internal/notifier", "internal/notifier/bot"

UTC = datetime.timezone.utc
CHAT = 4242


class Lines(logging.Handler):
    """What is logged while a question is asked."""

    def __init__(self, name: str, said):
        super().__init__(logging.DEBUG)
        self._logger, self._said = logging.getLogger(name), said

    def emit(self, record):
        self._said(record.levelname, record.getMessage())

    def __enter__(self):
        self._before = (self._logger.level, self._logger.propagate)
        self._logger.setLevel(logging.DEBUG)
        self._logger.propagate = False
        self._logger.addHandler(self)

    def __exit__(self, *_):
        self._logger.removeHandler(self)
        self._logger.level, self._logger.propagate = self._before


# ── the messages of the queue ──

NO_MESSAGE = (
    b"", b" ", b"not json", b"{", b'{"message": }', b'{"message": "cut', b'{"message": "one"} {"message": "two"}', b"{'message': 'quoted so'}",
    b'{"message": "\xe9"}', b"\xc3", b"[]", b'["message"]', b'"message"', b"5", b"5.5", b"null", b"true", b"{}", b'{"Message": "a capital"}', b'{"text": "x"}',
)
# Telegram's own words when it refuses, and some it never says.
REFUSED = (
    "Bad Request: message text is empty", "Bad Request: message is too long", "Bad Request: chat not found", "BAD REQUEST: CHAT NOT FOUND", "Unauthorized",
    "Forbidden: bot was blocked by the user", "Too Many Requests: retry after 7", "Not Found", "Bad Gateway", "", None, 5, "é" * 201,
    "Bad Request: can't parse entities: Unsupported start tag \"b1\" at byte offset 0", "Bad Request: group chat was upgraded to a supergroup chat",
)


@answers(NOTIFIER, "handled", count=300)
def handled(draw, count):
    """What becomes of a message of the queue: sent, dropped, or kept for later; what is said of it, and noted."""
    import requests

    from src.mq_telegram import callback, send_telegram_message

    unreachable = ("ConnectionError", "ConnectTimeout", "ReadTimeout", "SSLError", "ChunkedEncodingError", "ProxyError", "InvalidURL")
    for n in range(count):
        if n < len(NO_MESSAGE):
            item = NO_MESSAGE[n]
        else:
            while '"\\ud83d"' in json.dumps(value := a_value(draw)):
                pass  # half a character, which no log can hold
            item = json.dumps({**({"other": 1} if draw.random() < 0.1 else {}), "message": value}, ensure_ascii=draw.random() < 0.7).encode()
        asked = {"item": item.decode("latin-1")}  # a character a byte
        kind, posted, lines, noted, became, waited = draw.random(), [], [], [], [], []
        if kind < 0.15:
            asked["failure"] = draw.choice(unreachable)
        else:
            asked["status"] = draw.choice((200,) * 4 + (201, 299)) if kind < 0.5 else draw.choice((400, 400, 400, 401, 403, 404, 409, 413, 429, 499, 500, 502, 503, 599))
            body = {"ok": asked["status"] < 300}
            if asked["status"] >= 400:
                body = {"ok": False, "error_code": asked["status"], "description": draw.choice(REFUSED)}
            asked["answer"] = draw.choice((json.dumps(body),) * 6 + ("<html>502 Bad Gateway</html>", "", "[]"))

        def post(url, data, headers, timeout):
            posted.append(data)
            if "failure" in asked:
                raise getattr(requests.exceptions, asked["failure"])(f"Max retries exceeded with url: {url}")
            return Answer(asked["status"], asked["answer"])

        channel = types.SimpleNamespace(basic_ack=lambda delivery_tag: became.append("gone"), basic_nack=lambda delivery_tag, requeue: became.append("kept" if requeue else "lost"))
        with Lines("root", lambda level, line: lines.append([level, line])):
            callback(channel, types.SimpleNamespace(delivery_tag=1), None, item, lambda message: send_telegram_message("made:up", CHAT, message, post=post),
                     lambda seconds: waited.append(float(seconds)), lambda ok, detail: noted.append([ok, detail]))
        assert len(became) == 1 and len(noted) < 2 and len(waited) < 2, (became, noted, waited)
        yield {**asked, "posted": posted, "lines": lines, "noted": noted, "waited": waited, "kept": became == ["kept"]}


# ── the commands' answers ──

# On Lord Howe Island, the US releases come out around midnight, and its clocks change by half an hour.
ZONES = ("Europe/Paris",) * 4 + ("Australia/Lord_Howe",) * 2 + ("America/New_York", "UTC", "Asia/Tokyo", "", None)
# How far a moment is from the question's: where a sentence changes, and either side of it.
AGES = tuple(limit + beside for limit in (0, 60, 70, 90, 120, 180, 7200, 172800) for beside in (-1, -1e-06, 0, 1e-06, 1))
# What the services write of a sale, of a refusal and of a turbo, ids and secrets' shapes among them.
WRITTEN = (
    "", " ", "Take profit reached at 0.6 %", "Stop loss hit at -1.20 %", "Explicit Close (long)", "Performance (End of the day)",
    "Breaking trading rule: no entry around CPI (14:30) from 14:25 to 14:45.", "Breaking trading rule: ", "breaking trading rule: 1",
    "OpenAPIError: order 5005123456 refused for AccountKey=Ab3dEfGh1jKlMn0pQ", "position 7829220002,7829220003 and x7829220004, 7829220005",
    "12345678", "1234567", "123456", "é1234567", "1234567é", "_1234567", "1234567_", "-1234567.7654321", "٠١٢٣٤٥٦٧", "½1234567", "日1234567",
    "https://api.telegram.org/bot123456789:made-up-for-the-tests/sendMessage", "Bearer made.up.token~1", "amqp://wata:made-up@rabbitmq",
    "two\nlines\r\nand 9999999\na third", "\u00a0 a space that is not one \u2003", "\x1c\x1ffrom a file\x1d", "Turbo Long NASDAQ 100 23500 BNP",
)
CUT = ("x" * 59 + " y", "x" * 58 + "  yz", "x" * 60, "x" * 61, "x" * 139 + " y", "a b " * 40, "1234567 " * 30, "é" * 141, "👩🏽‍💻" * 40)


def a_now(draw):
    """A moment of the years the calendars know, or past them; near a release, a day off or a change of clocks at times."""
    from src.trade.macro_calendar import read_calendar
    from src.trade.market_calendar import read_market_calendar

    kind = draw.random()
    if kind < 0.35:
        events = [event for day in read_calendar().by_day.values() for event in day]
        near = draw.choice(events).moment() + draw.choice((-5, 0, 0, 5, 15, 45, -90, -1440)) * 60 + draw.choice((-1, -1e-06, 0, 1e-06, 1))
        return datetime.datetime.fromtimestamp(near, UTC)
    if kind < 0.55:
        days = sorted(read_market_calendar().by_day.values(), key=lambda day: day.day)
        day = draw.choice([day for day in days if day.close_new_york] if draw.random() < 0.4 else days).day
    elif kind < 0.7:
        day = draw.choice((datetime.date(2026, 10, 25), datetime.date(2027, 3, 28), datetime.date(2026, 11, 1), datetime.date(2027, 3, 14)))
    else:
        day = datetime.date(2026, 10, 1) + datetime.timedelta(days=draw.randrange(900))
    start = datetime.datetime(day.year, day.month, day.day, tzinfo=UTC)
    return start + datetime.timedelta(seconds=draw.randrange(-3600, 28 * 3600), microseconds=draw.choice((0, 0, 1, 999999)))


def a_text(draw):
    return draw.choice(CUT[:6] if draw.random() < 0.05 else WRITTEN)


def a_result(draw):
    return draw.choice((None, 0.0, -0.0, 0.005, -0.004, 1.99, -100.0, 12345.678, round(draw.gauss(0, 3), 2), a_gauss(draw, 0, 3)))


class Database:
    """The rows of each statement a command asks, and what it was asked with."""

    def __init__(self, draw, now):
        self._draw, self._now = draw, now
        self.rows, self.asked = {}, {}

    def ago(self, seconds=None):
        draw = self._draw
        if seconds is None:
            seconds = draw.choice((draw.choice(AGES), draw.uniform(-100, 400), draw.uniform(0, 400_000), draw.uniform(0, 5_000_000)))
        return self._now - datetime.timedelta(seconds=seconds)

    def alive(self):
        """The moment of a service that is most often there."""
        return self.ago(self._draw.choice((0, 3.25, 12, 59, self._draw.uniform(0, 60)))) if self._draw.random() < 0.8 else self.ago()

    def maybe(self, value, share=0.8):
        return value if self._draw.random() < share else None

    def written(self, moment):
        """A moment as the figures keep it."""
        if moment is None:
            return None
        return moment.replace(tzinfo=None).isoformat() if self._draw.random() < 0.05 else moment.isoformat()

    def trader(self):
        draw, trouble = self._draw, lambda: self.written(self.ago()) if self._draw.random() < 0.25 else None
        figures = {"poll_failing_since": trouble(), "last_signal_at": self.written(self.maybe(self.ago())), "signals_silent": draw.random() < 0.2}
        if draw.random() < 0.9:
            figures["saxo_login"] = self.maybe({"renewal_failing_since": trouble(), "error": None})
        if draw.random() < 0.8:
            figures["saxo_session"] = self.maybe({"trade_level": draw.choice((None, "FullTradingAndChat", "FullTradingAndChat", "OrdersOnly"))})
        return figures

    def monitor(self):
        draw = self._draw
        figures = {
            "stream_connected": draw.random() < 0.85, "positions_listed": draw.choice((0, 1, 1, 2, 5)),
            "rest_fallback_since": self.written(self.ago()) if draw.random() < 0.2 else None,
            "close_intents": [
                {"position_id": "7829220002", "since": self.written(self.ago()), "attempts": draw.choice((0, 1, 2, 30))}
                for _ in range(draw.choice((0, 0, 0, 0, 1, 1, 2, 4)))
            ],
        }
        return figures if draw.random() < 0.9 else {}

    def answer(self, name: str) -> list:
        """The rows of a statement, each its columns in their order."""
        draw, maybe = self._draw, self.maybe
        if name == "services":
            found = [[service, self.alive(), maybe("0.115.0"), maybe(json.dumps(figures()), 0.95)]
                     for service, figures in (("trader", self.trader), ("position_monitor", self.monitor), ("another", dict)) if draw.random() < 0.9]
            draw.shuffle(found)
            return found
        if name == "pause":
            keys = ("entries_paused_since", "entries_paused_by_account_guard", "entries_paused_by_edge_guard")
            return [[key, maybe(self.ago(), 0.95)] for key in keys if draw.random() < 0.4]
        if name == "login":
            return [[maybe(self.ago(-draw.choice((0, 1e-06, 60, 3600, 500_000)) if draw.random() < 0.8 else None)),
                     self.ago() if draw.random() < 0.2 else None]] if draw.random() < 0.9 else []
        if name in ("feed", "engine"):
            return [[self.alive(), draw.choice(("streaming", "running", "idle", ""))]] if draw.random() < 0.9 else []
        if name == "recorder":
            return [[self.alive(), draw.choice((0, 1, 2, 42))]] if draw.random() < 0.9 else []
        if name == "positions":
            return [[f"78292200{n:02}", maybe(draw.choice(("long", "short", "LONG", "")), 0.95), maybe(a_text(draw)), maybe(draw.choice((0, 1, 220))),
                     maybe(abs(a_gauss(draw, 5, 3))), maybe(self.ago(), 0.95), a_result(draw), maybe(abs(a_gauss(draw, 5, 3))), a_result(draw), maybe(self.alive(), 0.9)]
                    for n in range(draw.choice((0, 0, 1, 1, 2, 3)))]
        if name == "worst":
            return [[position, draw.choice((-0.8, 0.0, -0.0, -12.345))] for position in self.asked["worst"][0] if draw.random() < 0.8]
        if name == "closed":
            return [[maybe(draw.choice(("long", "short")), 0.95), maybe(self.ago(), 0.95), maybe(self.ago(), 0.95), a_result(draw), a_result(draw), maybe(a_text(draw))]
                    for _ in range(draw.choice((0, 0, 1, 2, 3, 8)))]
        if name == "opened":
            return [[draw.choice((0, 1, 7))]]
        return [[maybe(draw.choice(("long", "short", "close-position", "")), 0.95), maybe("us100", 0.95), maybe(draw.choice((0.0, 0.85, 1.0, 0.125, 99.995))),
                 maybe(self.ago()), maybe(self.ago(), 0.95), maybe(draw.choice(("executed", "refused", "failed")), 0.95), maybe(a_text(draw))]
                for _ in range(draw.choice((0, 1, 2, 5)))]


@answers(BOT, "commands", count=108)
def commands(draw, count):
    """Each command's answer, out of a made-up database and of the real calendars."""
    import asyncio

    from src.mq_telegram import commands as bot

    named = {
        bot.HEARTBEATS_SQL: ("services", "service beat_at version figures"), bot.RISK_STATE_SQL: ("pause", "key value_time"),
        bot.SAXO_LOGIN_SQL: ("login", "refresh_expires_at needs_authorization_since"), bot.CAPITAL_FEED_SQL: ("feed", "updated_at state"),
        bot.TA_ENGINE_SQL: ("engine", "updated_at state"), bot.RECORDER_SQL: ("recorder", "ts bars"),
        bot.OPEN_POSITIONS_SQL: ("positions", "position_id action instrument_name position_amount position_open_price execution_time_open "
                                              "position_max_performance_percent bid performance_percent observed_at"),
        bot.WORST_SQL: ("worst", "position_id worst_percent"), bot.OPENED_TODAY_SQL: ("opened", "opened"),
        bot.CLOSED_TODAY_SQL: ("closed", "action execution_time_open execution_time_close position_total_performance_percent "
                                         "position_profit_loss position_close_reason"),
        bot.SIGNALS_SQL: ("signals", "action indice confidence received_timestamp decided_at outcome reason"),
    }
    calendars = bot.Calendars.read()
    for n in range(count):
        now = a_now(draw)
        if n < 8:  # either side of where a window starts and ends
            edge = datetime.datetime(2026, 12, 10, 13, 30, tzinfo=UTC) + datetime.timedelta(minutes=(-5, 15)[n // 4])
            now = edge + datetime.timedelta(microseconds=(-1, 0, 1, 1_000_000)[n % 4])
        database = Database(draw, now)

        class Connection:
            async def fetch(self, sql, *arguments):
                name, columns = named[sql]
                if name != "pause":  # whose keys are the statement's own business
                    database.asked[name] = list(arguments)
                database.rows[name] = rows = database.answer(name)
                return [dict(zip(columns.split(), row, strict=True)) for row in rows]

            async def close(self):
                pass

        async def connect(dsn):
            await asyncio.sleep(0)
            return Connection()

        rules = []
        if draw.random() < 0.7:
            news = {}
            if draw.random() < 0.7:
                news["events"] = draw.sample(("FOMC", "CPI", "NFP", "PCE", "PPI", "RETAIL", "GDP", "JOLTS"), draw.choice((1, 2, 8, 8)))
            for minutes in ("minutes_before", "minutes_after", "minutes_after_fomc", "flatten_minutes_before"):
                if draw.random() < 0.3:
                    news[minutes] = draw.choice((None, 0, 5, 30, 120))
            rules.append({"rule_type": "macro_news", "rule_config": news})
        if n < 8:
            rules = [{"rule_type": "macro_news", "rule_config": {}}]
        if draw.random() < 0.7:
            rules.append({"rule_type": "risk_management", "rule_config": {"max_trades_per_day": draw.choice((None, 0, 1, 8, 8.5, True, -1, "8"))}})
        settings = {
            "trade.rules": rules, "trade.config.general.timezone": draw.choice(ZONES), "saxo_auth.env": draw.choice(("live", "live", "simulation", "", None)),
            **{f"trade.config.{one}.enabled": draw.choice((True, True, True, False, None, "yes", 1)) for one in ("capital_feed", "price_recorder", "ta_engine")},
        }
        configured = types.SimpleNamespace(get_config_value=lambda path, default=None: settings.get(path, default))
        command = ("/status", "/positions", "/status", "/day", "/status", "/signals")[n % 6 if n >= 8 else 0] if n % 60 != 59 else draw.choice(("/help", "/start", "/close", "/", "/" + "é" * 50, "/7829220002"))
        said = bot.Commands(bot.CommandSettings.from_config(configured), calendars, connect, lambda: now).answer(command)
        yield {"command": command, "now": now, "settings": settings, "rows": database.rows, "asked": database.asked, "said": said}


@answers(BOT, "limits", count=1)
def limits(draw, count):
    """How long a command waits for the database, in seconds."""
    from src.mq_telegram import commands as bot

    yield {"connects": bot.CONNECT_TIMEOUT_SECONDS, "reads": bot.STATEMENT_TIMEOUT_SECONDS}


@answers(BOT, "texts", count=1)
def texts(draw, count):
    """The command a message is, and what the services wrote as it is fit for the chat."""
    from src.mq_telegram import commands as bot

    for text in (
        "/status", "/Status@wata_bot extra", "  /day", "status", "", " ", "/", "//", "/@wata_bot", "@wata_bot /day", "\u00a0/DAY\u2003x", "\x1c/day", "/dÉ@a@b",
        "\n/signals\n", "/a\u200bb", "\u200b/day",
    ):
        yield {"text": text, "command": bot.command_of(text) or ""}
    for text in (*WRITTEN, *CUT, *TEXTS):
        for longest in (40, 60, 140, 1, 2):
            yield {"text": text, "longest": longest, "cleaned": bot.cleaned(text, longest)}


@answers(BOT, "clock", count=200)
def clock(draw, count):
    """Moments as the operator reads them."""
    from src.mq_telegram.commands import Clock

    ages = [age for age in AGES] + [None, -5, 86400, 86399.999999]
    for n in range(count):
        now, zone = a_now(draw), draw.choice([zone for zone in ZONES if zone])
        read = Clock(zone, now)
        age = ages[n] if n < len(ages) else draw.uniform(0, 600_000)
        moment = None if age is None else now - datetime.timedelta(seconds=age)
        released = now.timestamp() + draw.choice((0, 1800, -3600, 86400, 40000))
        start, end = read.day_bounds()
        yield {"zone": zone, "now": now, "moment": moment, "at": read.at(moment), "to_the_second": read.at(moment, seconds=True), "ago": read.ago(moment),
               "released": released, "from": released - 300, "beside": read.beside(released - 300, released), "start": start, "end": end}


# ── the updates ──


class Over(BaseException):
    """The end of a script, which nothing catches."""


def a_failure(draw):
    """What Telegram answers when it does not do what it is asked, or None when it cannot be reached."""
    if draw.random() < 0.25:
        return None
    status = draw.choice((400, 401, 403, 404, 409, 409, 429, 429, 429, 500, 502, 204, 201))
    body = {"ok": False, "description": draw.choice((None, "", "Bad Gateway", "Conflict: terminated by other getUpdates request", "x" * 201, 5))}
    if status == 429 and draw.random() < 0.9:
        body["parameters"] = draw.choice(({"retry_after": draw.choice((7, 1, 90, 0.5, 0, -3, "7", None, True))},) * 6 + (None, {}))
        return status, json.dumps(body)
    return status, draw.choice((json.dumps(body), json.dumps(body), json.dumps(body), "<html>502</html>", "[]", ""))


def a_command(number: int, now: float, text: str = "/status") -> dict:
    return {"update_id": number, "message": {"chat": {"id": CHAT}, "text": text, "date": now}}


def an_update(draw, number: int, now: float, busy: bool) -> object:
    if busy:
        return a_command(number, now, draw.choice(("/status", "/help", "/a", "hello")))
    if draw.random() < 0.06:
        return draw.choice((None, "an update", 5, [], {}, {"message": {}}, {"update_id": "7", "message": {}}, {"update_id": 7.0}))
    chat = draw.choice(({"id": CHAT},) * 12 + ({"id": 999}, {"id": "4242"}, {"id": 4242.0}, {"id": None}, {}, None))
    message = {"chat": chat, "text": draw.choice(("/status",) * 5 + ("/Day@wata_bot now", "/help", "hello", "", None, "/" + "x" * 90, " /a 1", 5.5)[:7]),
               "date": now - draw.choice((0, 0, 1, 119, 120, 120.5, 121, 3600, -30))}
    if draw.random() < 0.1:
        del message[draw.choice(("chat", "text", "date"))]
    update = {"update_id": number, "message": draw.choice((message,) * 15 + (None, [], "hello"))}
    if draw.random() < 0.03:
        del update["message"]
    return update


def refusal(status: int, **said) -> tuple[int, str]:
    return status, json.dumps({"ok": False, "error_code": status, **said})


# What comes at each getUpdates, after how long: a refusal, nothing (None: not reached), or so many commands.
SCENARIOS = (
    # Six are answered in any minute: a seventh is told when, once, and a minute after the first it is its turn.
    ((0, 6), (0.25, 2), (50, 1), (9, 1), (0.25, 1), (0.25, 1), (0.25, 1), (0, 6), (59.984375, 1), (0, 1)),
    ((0, 1), (30, 5), (30, 1), (29.984375, 1), (0.015625, 5), (0, 1)),
    ((0, refusal(401)), (0, refusal(401)), (0, refusal(403)), (0.25, refusal(404)), (1, 1)),
    ((0, refusal(409, description="Conflict")), (1, refusal(409, description="Conflict")), (0, 1)),
    tuple((0, refusal(429, description="Too Many Requests", parameters=given)) for given in (
        {"retry_after": 7}, {"retry_after": 0}, {"retry_after": -3}, {"retry_after": 0.5}, {"retry_after": "7"}, {"retry_after": True}, {"retry_after": None}, {}, None)),
    ((0, None), (0, None), (0, None), (0, None), (0, 1), (0, None), (0, refusal(500)), (0, refusal(400, description="Bad Request")), (0, None), (0, 0), (0, refusal(502))),
    ((0, refusal(500)), (5, refusal(500)), (15, refusal(500)), (60, refusal(500)), (300, refusal(500)), (50, refusal(500)), (50, refusal(500)), (0, refusal(500))),
)


@answers(BOT, "polled", count=34)
def polled(draw, count):
    """
    The poller at work on a script: each answer of Telegram's, how long it took, and at which moment what was asked and
    said. The moments are multiples of 1/64 s, which floats and Go's durations hold alike.
    """
    from src.mq_telegram import updates

    import requests

    logger = "src.mq_telegram.updates"
    for n in range(count):
        fixed = list(SCENARIOS[n]) if n < len(SCENARIOS) else None
        start = 1_800_000_000 + draw.randrange(10_000_000) + draw.randrange(64) / 64
        clock, script, events = [start], [], []
        polls, number = len(fixed) if fixed else draw.choice((3, 6, 12)), draw.randrange(1, 900_000_000)
        failing = 0.0 if fixed else draw.choice((0.0, 0.2, 0.7))
        busy = draw.random() < 0.25  # more commands than are answered

        def happened(*what):
            events.append([clock[0] - start, *what])

        def post(url, data=None, headers=None, timeout=None):
            nonlocal number, polls
            method, asked = url.rsplit("/", 1)[1], json.loads(data)
            if len(asked.get("text", "")) > 200:
                asked["text"] = f"{len(asked['text'])} characters: {asked['text'][0]} to {asked['text'][-1]}"
            happened(method, asked, float(timeout))
            if method == "getUpdates":
                if not polls:
                    raise Over
                polls -= 1
            after = draw.choice((0, 0.25, 1, 5, 20, 50)) if method == "getUpdates" else 0 if fixed else draw.choice((0, 0.25, 2))
            outcome = a_failure(draw) if draw.random() < failing else (200, json.dumps({"ok": True}))
            if fixed and method == "getUpdates":
                after, outcome = fixed.pop(0)
            clock[0] += after
            if isinstance(outcome, int):
                outcome, number = (200, json.dumps({"ok": True, "result": [a_command(number + n, clock[0]) for n in range(outcome)]})), number + outcome
            elif method == "getUpdates" and outcome and outcome[0] == 200:
                found = []
                for _ in range(draw.choice((3, 5, 8) if busy else (0, 0, 1, 1, 2, 9))):
                    number += draw.choice((1, 1, 3))
                    found.append(an_update(draw, number, clock[0], busy))
                outcome = 200, json.dumps({"ok": draw.choice((True,) * 20 + (False, None)), "result": draw.choice((found,) * 20 + (None,))})
            script.append([float(after), *(outcome or (0, ""))])
            if outcome is None:
                raise requests.ConnectionError(f"Max retries exceeded with url: {url}")
            return Answer(*outcome)

        def answer(command):
            if command == "/a":
                raise ValueError("a mistake")
            return "é" * 4000 if command == "/day" else "x" * 4001 if len(command) > 50 else f"answer to {command}"

        poller = updates.CommandPoller("made:up", CHAT, answer, post=post, now=lambda: clock[0], sleep=lambda seconds: clock.__setitem__(0, clock[0] + seconds))
        with Lines(logger, lambda level, text: happened(level, text)):
            try:
                poller.run_forever()
            except Over:
                pass
        yield {"start": start, "script": script, "events": [[float(at), *what] for at, *what in events]}
