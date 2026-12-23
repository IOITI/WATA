"""
What ``internal/webserver`` must answer: whole conversations, held with the web server's application itself.

The alerts, the services' signals, the polls that wait for them and the rehearsals come at moments of a clock of our own, and
each answer has its moment: a poll that ends early is seen, and the half minute it may wait costs nothing.
"""

import asyncio
import contextlib
import functools
import io
import json
import logging
import os
import re
import tempfile
from datetime import datetime, timedelta, timezone
from typing import Iterator
from unittest import mock

from conformance.reference import ROOT, answers
from conformance.reference.web import as_it_comes

START = datetime(2000, 1, 1, tzinfo=timezone.utc)
A_UUID = re.compile(r"[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}")
WEBHOOK, INTERNAL = "webhook.token", "internal.token"
ALERTS, ALERTS_BEFORE, INSIDE, INSIDE_BEFORE, IN_THE_FILE = "of-alerts", "of-alerts-before", "of-services", "of-services-before", "in-the-file"
SAID_HEADERS = ("content-type", "allow", "www-authenticate", "location")


class OwnTime(asyncio.SelectorEventLoop):
    """A loop that goes to the next moment that something waits for, once nothing is left to do."""

    moment = 0.0

    def time(self) -> float:
        return self.moment

    def _run_once(self) -> None:
        waited_for = [timer.when() for timer in self._scheduled if not timer.cancelled()]
        if waited_for and not self._ready:
            self.moment = max(self.moment, min(waited_for))
        super()._run_once()


def dated_by(loop: OwnTime) -> type[datetime]:
    class Now(datetime):
        @classmethod
        def now(cls, tz=None):
            return (START + timedelta(seconds=loop.time())).astimezone(tz)

    return Now


class Lines(logging.Handler):
    """What the web server's log is given."""

    def __init__(self):
        super().__init__(logging.INFO)
        self.said = []

    def emit(self, record):
        self.said.append([record.levelname, record.name, record.getMessage()])


@functools.cache
def the_server():
    """The web server's module, loaded on a configuration whose log goes to a folder that is gone at once."""
    root = logging.getLogger()
    before = list(root.handlers), root.level
    with tempfile.TemporaryDirectory() as folder, open(os.path.join(ROOT, "tests", "test_config.json"), encoding="utf-8") as example:
        config = json.load(example)
        config["logging"]["persistant"]["log_path"] = config["webserver"]["persistant"]["token_path"] = os.path.join(folder, "none")
        path = os.path.join(folder, "config.json")
        with open(path, "w", encoding="utf-8") as written:
            json.dump(config, written)
        with mock.patch.dict(os.environ, {"WATA_CONFIG_PATH": path}):
            import src.web_server as server
        for handler in [handler for handler in root.handlers if handler not in before[0]]:
            root.removeHandler(handler)
            handler.close()
        root.setLevel(before[1])
    return server


# ── what is asked ──


def dated(seconds: float) -> str:
    return (START + timedelta(seconds=seconds)).strftime("%Y-%m-%dT%H:%M:%SZ")


def a_signal(draw, now: float) -> dict:
    signal = {
        "action": draw.choice(("long", "short", "close-position", "close-position", "close-long", "close-short", "daily_stats")),
        "indice": draw.choice(("us100", "us100", "us100", "dax", "\u00e9t\u00e9", "n/a")),
        "signal_timestamp": dated(int(now) + draw.choice((0, 0, 0, 0, 1, -1, -60, 299, 300, 301))),
        "alert_timestamp": dated(now),
    }
    if draw.random() < 0.3:
        signal["confidence"] = draw.choice((0, 1, 2, 0.5, 1.5, 2.0, 1e-7, -0.0))
    if draw.random() < 0.15:
        signal[draw.choice(("price", "signal_uuid", "\u00e9t\u00e9", "seq"))] = draw.choice((25000.5, "it's mine", None, [1, {"a": True}], 10**20, "\u65e5\u672c\n"))
    return signal


def otherwise(draw, signal: dict):
    """What is nearly a signal."""
    named = draw.choice(("action", "indice", "signal_timestamp", "signal_timestamp", "alert_timestamp", "confidence"))
    match draw.randrange(5):
        case 0:
            signal.pop(named, None)
            return signal
        case 1:
            return draw.choice(([signal], [], {}, "long", 5, None, True))
        case _:
            values = {
                "action": ("buy", "LONG", None, 5, ""), "indice": (5, None, ["us100"], ""), "confidence": (2.5, -0.1, True, "1", None, float("nan"), float("inf"), 10**400),
                "alert_timestamp": ("today", 5, "at 2026-12-23T10:00:00Z, sharp", "2026-12-23T10:00:00+00:00"),
            }
            moments = ("2026-02-30T10:00:00Z", "at 2000-01-01T00:00:00Z, sharp", "2000-01-01T00:00:60Z", "2000-01-01 00:00:00", "9999-12-31T23:59:59Z", "0001-01-01T00:00:00Z",
                       "2000-01-01T00:00:00Z ", "2000-01-01T24:00:00Z", None, 0)
            signal[named] = draw.choice(values.get(named, moments))
            return signal


def a_body(draw, now: float) -> bytes:
    signal = a_signal(draw, now)
    if draw.random() < 0.15:
        signal = otherwise(draw, signal)
    if draw.random() < 0.04:
        return draw.choice((b"long us100", b"", b"{", b'{"action": "long",}', b"{'action': 'long'}", b'{"action": "\xe9"}', b"\xef\xbb\xbf{}", b"{} {}"))
    return json.dumps(signal, ensure_ascii=draw.random() < 0.5, separators=draw.choice(((",", ":"), (", ", ": ")))).encode()


def a_bearer(draw) -> list:
    if draw.random() < 0.85:
        return [["authorization", f"Bearer {INSIDE}"]]
    value = draw.choice((
        f"bearer {INSIDE}", f"BEARER   {INSIDE} ", f"Bearer\t{INSIDE}", f"Bearer {INSIDE} more", f"Bearer {INSIDE}\u00a0", f"Bearer {INSIDE_BEFORE}", f"Bearer {ALERTS}", f"Bearer {IN_THE_FILE}",
        "Bearer", "Bearer ", "", f"Basic {INSIDE}", INSIDE, "Bearer \u00e9t\u00e9", f"B\u00e9arer {INSIDE}", None,
    ))
    return [] if value is None else [["authorization", value]]


def from_somewhere(draw) -> tuple[str, list]:
    """Who is connected, and what it says of where it comes from."""
    if draw.random() < 0.8:
        return "127.0.0.1", []
    forwarded = draw.choice(("52.89.214.238", "34.212.75.30, 203.0.113.9", " 127.0.0.1 ,203.0.113.9", "203.0.113.9", "203.0.113.9, 127.0.0.1", "", "\u00a0127.0.0.1", "\u00e9", ",127.0.0.1", "127.0.0.11"))
    return draw.choice(("172.18.0.5", "127.0.0.1", "192.168.65.1")), draw.choice(([], [["x-forwarded-for", forwarded]], [["x-forwarded-for", forwarded]]))


def a_request(draw, now: float, taken: int) -> dict:
    client, headers = from_somewhere(draw)
    kind = draw.choices(("alert", "signal", "poll", "warm", "state", "other"), (28, 30, 28, 6, 2, 6))[0]
    if kind == "alert":
        token = f"token={draw.choice((ALERTS_BEFORE, INSIDE, IN_THE_FILE, '', '%C3%A9', ALERTS.upper()))}" if draw.random() < 0.15 else f"token={ALERTS}"
        query = draw.choice(("", "token", f"token=x&token={ALERTS}", f"token={ALERTS}&token=x", f"Token={ALERTS}", f"a=b&token={ALERTS}+")) if draw.random() < 0.08 else token
        method, target, body = "POST", "/webhook" + (query and f"?{query}"), a_body(draw, now)
    elif kind == "poll":
        after, wait = draw.choice((taken, taken, taken, taken, taken - 1, taken + 1, 0, -3, 10**25)), draw.choice((0, 10, 200, 1000, 5000, 20000, 30000, 45000, -5, 10**25))
        query = draw.choice(("", "wait_ms=500", "after=x&wait_ms=1.5", "after=", f"after={taken}&after=0", "after=1&wait_ms=")) if draw.random() < 0.15 else f"after={after}" + (f"&wait_ms={wait}" if wait else "")
        method, target, body, headers = "GET", "/latest-signals" + (query and f"?{query}"), b"", headers + a_bearer(draw)
    elif kind == "state":
        method, target, body, headers = "GET", "/internal/webhook", b"", headers + a_bearer(draw)
    elif kind == "other":
        method, target = draw.choice((
            ("GET", "/"), ("GET", "/nowhere"), ("GET", "/webhook"), ("PUT", "/webhook?token=x"), ("POST", f"/webhook/?token={ALERTS}"), ("POST", "/latest-signals"), ("GET", "/internal/signal"),
            ("GET", "/latest-signals/"), ("POST", "//webhook"), ("HEAD", "/latest-signals"), ("GET", "/internal"), ("POST", "/%77ebhook"), ("GET", "/internal%2Fwebhook"),
        ))
        body, headers = b"", headers + a_bearer(draw)
    else:
        method, target, body = "POST", "/internal/signal" if kind == "signal" else "/internal/warm", a_body(draw, now)
        key = draw.choice((None, None, "rule:1", "rule:1", "rule:2", "rule:3", "rule:4", "rule:5", "", "k" * 200, "k" * 201, "\u00e9" * 200))
        headers = headers + a_bearer(draw) + ([] if key is None else [["x-wata-signal-key", key]])
    # A poll never comes, nor ends, at the moment of a signal: which of the two is first would be a matter of chance.
    at = round(now * 1_000_000) + (7000 if kind == "poll" else draw.choice((3000, 3000, 3499, 3500, 3999)))
    return {"at": at, "method": method, "target": target, "client": client, "headers": headers, "body": body}


def rotated(token: str, before: str, minutes: int) -> dict:
    """A token whose one before is taken for five seconds more."""
    return {"token": token, "previous": before, "rotated_at": (START - timedelta(minutes=minutes) + timedelta(seconds=5)).isoformat()}


# What the service read of its two tokens as it started.
TOKENS = {"rows": {WEBHOOK: rotated(ALERTS, ALERTS_BEFORE, 60), INTERNAL: rotated(INSIDE, INSIDE_BEFORE, 15)}, "unreadable": False, "file": None}


def told() -> Iterator[tuple[list[dict], dict, dict | None]]:
    """Conversations to hold whatever is drawn: what is asked, the tokens that the service had read, the sources of signals."""
    def ask(ms, method, target, body=b"", token=INSIDE, key=None):
        headers = [["authorization", f"Bearer {token}"]] + ([] if key is None else [["x-wata-signal-key", key]])
        return {"at": ms * 1000, "method": method, "target": target, "client": "127.0.0.1", "headers": headers, "body": body}

    def signal(ms, action="long", index="us100", path="/internal/signal", age=0, token=INSIDE, key=None, **more):
        moments = {"signal_timestamp": dated(ms // 1000 - age), "alert_timestamp": dated(ms // 1000)}
        return ask(ms, "POST", path, json.dumps({"action": action, "indice": index, **moments, **more}).encode(), token, key)

    def poll(ms, after, wait=0):
        return ask(ms, "GET", f"/latest-signals?after={after}&wait_ms={wait}")

    yield [  # rehearsals, a body that is no signal and a signal passed over end no poll; a signal ends every one
        signal(3), poll(7, 1, 5000), signal(1003, path="/internal/warm"), signal(2003, action="buy"), signal(3003, path="/internal/warm"), signal(3503, age=60),
        poll(5017, 1, 20000), poll(5027, 0, 20000), poll(5037, 1, 30000), signal(6003, path="/internal/warm"), signal(9003, "close-position"),
        poll(9017, 2, 45000), signal(38003, path="/internal/warm"), signal(39103, "short", "dax"), poll(39117, 1),
    ], TOKENS, None
    yield [  # a poll that goes on from before a restart of this program waits for its first signal, whatever its number
        poll(7, 50, 10000), signal(1003, path="/internal/warm"), signal(2003), poll(2017, 50, 10000), poll(2027, 1, 100), signal(2503), poll(2517, 1, 100),
    ], TOKENS, None
    yield [  # what is taken and cannot be answered: no poll is, for as long as it is kept
        signal(3, confidence=float("nan")), poll(7, 0), signal(1003), poll(1017, 0), signal(2003, index="\ud800"), poll(2017, 0),
    ], TOKENS, None
    yield [  # one moment, one trade: an entry replaces what is there, a close does not replace an entry
        signal(3, "close-position"), signal(13), signal(23, "close-position"), signal(33, "short"), signal(43, "close-position"), signal(53, "close-long"), signal(63, "close-position"), poll(67, 0),
    ], TOKENS, None
    never = {"signal_timestamp": "2000-02-30T00:00:00Z"}
    yield [  # a key is known until as many as are kept came after it; one whose signal could not be stored is not
        signal(3, key="1", **never), signal(13, key="1"), signal(23, key="1"), signal(33, key="2"), signal(43, key="3"), signal(53, key="1"), signal(63, key="4"),
        signal(73, key="1"), signal(83, key="2"), signal(93, key="4", **never), signal(103, path="/internal/warm", key="5", **never), signal(113, key="5"), signal(123, key="k" * 201), poll(127, 0),
    ], TOKENS, None
    alert = f"/webhook?token={ALERTS}"
    yield [  # an index of the engine's: its alerts are counted, one that says no moment at all among them
        ask(3, "GET", "/internal/webhook"), signal(13, path=alert), signal(1023, "short", path=alert, **never), signal(1033, path=alert, index="dax"), signal(1043, path=alert, index="cac"),
        signal(1053), ask(2003, "GET", "/internal/webhook"), poll(2007, 0), ask(2013, "POST", alert, b"long us100"), ask(2023, "POST", "/internal/warm", b"{"),
    ], TOKENS, {"dax": "tradingview", "us100": "engine", "cac": "engine"}
    for unreadable in (False, True):  # the token of the file of before opens while there is no row, and never beside one that cannot be opened
        yield [
            signal(3, path=f"/webhook?token={IN_THE_FILE}"), signal(13, token=IN_THE_FILE), signal(23),
        ], {"rows": {}, "unreadable": unreadable, "file": IN_THE_FILE}, None


def tokens_of(draw) -> dict:
    if draw.random() < 0.8:
        return TOKENS
    file = draw.choice((None, IN_THE_FILE))
    return {**TOKENS, "file": file, **draw.choice(({"rows": {}}, {"rows": {}, "unreadable": True}, {}, {"rows": {INTERNAL: TOKENS["rows"][INTERNAL]}}))}


def a_conversation(draw) -> tuple[list[dict], dict, dict | None]:
    asked, now = [], 0.0
    for _ in range(draw.randint(8, 20)):
        now = round(now + draw.choice((0.01, 0.01, 0.01, 0.02, 0.05, 0.1, 0.5, 2, 12)), 3)
        asked.append(a_request(draw, now, sum(one["method"] == "POST" for one in asked) * 2 // 3))
    return asked, tokens_of(draw), draw.choice((None, {"dax": "engine", "us100": "tradingview"}, {"us100": "engine"}, {"n/a": "tradingview", "\u00e9t\u00e9": "engine"}))


# ── the answers ──


async def held(server, asked: list[dict]) -> list[dict]:
    loop, answered = asyncio.get_running_loop(), [None] * len(asked)

    async def ask(number: int, one: dict) -> None:
        await asyncio.sleep(one["at"] / 1_000_000)
        headers = [(b"host", b"wata"), *((name.encode(), value.encode("latin-1").strip(b" \t")) for name, value in one["headers"])]
        status, said, text = await as_it_comes(server.app, one["method"], one["target"], headers=headers, body=one["body"], client=one["client"])
        answered[number] = {"at": round(loop.time() * 1_000_000), "status": status, "headers": {name: said[name] for name in SAID_HEADERS if name in said}, "text": text}

    await asyncio.gather(*(ask(number, one) for number, one in enumerate(asked)))
    return answered


@answers("internal/webserver", "conversations", count=20)
def conversations(draw, count):
    """What each request is answered and when, what is logged, and what is said on stdout, in the order it was."""
    server = the_server()

    from src.trade.signal_sources import sources_from
    from src.vault import loader, tokens
    from src.web_server import ignored, signal_store

    root = logging.getLogger()
    always = list(told())
    for number in range(count):
        asked, opening, sources = always[number] if number < len(always) else a_conversation(draw)
        loader.forget()
        loader._loaded.update(opening["rows"])
        loader._sources.update({name: loader.DATABASE for name in opening["rows"]} or {name: loader.UNREADABLE for name in (WEBHOOK, INTERNAL) if opening["unreadable"]})
        lines, said, level = Lines(), io.StringIO(), root.level
        root.addHandler(lines)
        root.setLevel(logging.INFO)
        try:
            with asyncio.Runner(loop_factory=OwnTime) as runner, contextlib.redirect_stdout(said):
                now = dated_by(runner.get_loop())
                with (mock.patch.multiple(server, SIGNAL_STORE=signal_store.SignalStore(), TAKEN_KEYS=signal_store.TakenKeys(most=3), WEBHOOKS_IGNORED=ignored.IgnoredWebhooks(),
                                          SIGNAL_SOURCES=sources_from(sources), datetime=now),
                      mock.patch.object(server.web_server_token, "stored_token", lambda: opening["file"]), mock.patch.object(tokens, "datetime", now)):
                    answered = runner.run(held(server, asked))
        finally:
            root.removeHandler(lines)
            root.setLevel(level)
            loader.forget()
        conversation = {
            "tokens": opening, "sources": sources, "asked": [{**one, "body": one["body"].decode("latin-1")} for one in asked],
            "answers": answered, "log": lines.said, "said": said.getvalue(),
        }
        yield in_order(conversation)


def in_order(conversation: dict) -> dict:
    """Each uuid by its place among them, those of the log first: the server draws them."""
    seen: dict[str, str] = {}

    def numbered(text: str) -> str:
        return A_UUID.sub(lambda found: seen.setdefault(found[0], f"uuid-{len(seen) + 1}"), text)

    for line in conversation["log"]:
        line[2] = numbered(line[2])
    for answer in conversation["answers"]:
        answer["text"] = numbered(answer["text"])
    return conversation
