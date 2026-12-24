"""
What ``internal/saxo/login`` must do: whole lives of a service's login to Saxo, its renewals, its code, its spool.

WATA's own ``SaxoAuth`` and ``DbTokenStore`` live them, on a clock that jumps, over a database that holds their rows in
memory (its SQL is ``internal/postgres``'s to hold) and that is lost now and then, with a token endpoint whose answers are
drawn. Nothing leaves the machine; the keys are made for the run.
"""

import contextlib
import datetime
import json
import os
import socket
import struct
import tempfile
import threading
import time
import types
import urllib.parse
from unittest import mock

from conformance.reference import answers
from conformance.reference.saxo import certified, failure, lines_of, replaced

LOGIN = "internal/saxo/login"
BEGUN = datetime.datetime(2000, 1, 1)  # when Go's own made-up time begins
NAMES = ("src.saxo_authen", "src.saxo_authen.token_store")
APP = {"AppKey": "made/up+key", "AppSecret": "made up secret&="}
REDIRECT = "https://admin.example.com/api/saxo/callback"


# ── The token endpoint ─────────────────────────────────────────────────────


def answered(status: int, headers: dict, body: bytes):
    """An answer as requests gives it."""
    import requests

    response = requests.Response()
    response.status_code, response._content = status, body
    response.headers.update(headers)
    response.encoding = requests.utils.get_encoding_from_headers(response.headers)
    return response


def some_tokens(draw, name: str) -> dict:
    """What Saxo gives: mostly tokens, whole."""
    given = {
        "access_token": f"access-{name}", "expires_in": draw.choice((1200, 1200, 1200, 1200, 60, 1500.5)), "token_type": "Bearer", "refresh_token": f"refresh-{name}",
        "refresh_token_expires_in": draw.choice((2400, 3600, 3600, 0)), "base_uri": None,
    }
    if draw.random() < 0.08:
        del given[draw.choice(("access_token", "expires_in", "refresh_token", "refresh_token_expires_in"))]
    return given


def an_answer(draw, name: str, token: str = "") -> dict:
    """One of the endpoint's, as {status, type, body}: a status of 0 is a connection closed without a word."""
    like = draw.random()
    if like < 0.5:
        return {"status": 201, "type": "application/json; charset=utf-8", "body": json.dumps(some_tokens(draw, name))}
    if like < 0.56:
        kind, body = draw.choice(("application/json", "")), draw.choice(("", "{}", "null", "[]", "<html>", '{"access_token": "x"', "\ufeff{}"))
        return {"status": 201, "type": kind if body.isascii() else "application/json", "body": body}
    if like < 0.64:
        return {"status": 0, "type": "", "body": ""}
    said = draw.choice((
        {"error": "invalid_grant"}, {"error": "invalid_grant", "error_description": f"{token} is not valid"}, {"error": None, "error_description": "é" * 230},
        {"error": 7, "error_description": ["a", None]}, {"Message": "An error has occurred.", "ModelState": {"a": [1.0, True]}}, {}, [], "text", None, 12,
        {"error": "", "error_description": "  spaced  "}, {"error": "x" * 195, "error_description": token},
    ))
    body = json.dumps(said, ensure_ascii=draw.random() < 0.5)
    kind = draw.choice(("application/json", "application/json; charset=utf-8", "", "text/plain; charset=UTF-8", "text/json"))
    if draw.random() < 0.3:
        body = draw.choice((f"<html><body>Service Unavailable {token}</body></html>", "", " \r\n ", "é€ not JSON", "x" * 250))
        kind = draw.choice(("text/html", "text/html; charset=utf-8", "text/html; charset=ISO-8859-1", "", "application/octet-stream"))
    if not kind and not body.isascii():
        kind = "application/json"  # a text that says nothing of its encoding is guessed at: no two libraries agree
    return {"status": draw.choice((400, 400, 401, 403, 200, 404, 429, 500, 502, 503, 503, 504)), "type": kind, "body": body}


class Endpoint:
    """The token endpoint in the place of requests, its answers given one after the other, the last one for good."""

    def __init__(self, given: list, at=None):
        self.given, self.asked, self.at = list(given), [], at
        self.unread = False  # it renewed the login in an answer that cannot be read: Python says nothing of it, Go does (its own test)

    def post(self, url, data, timeout):
        import requests

        body = requests.Request("POST", url, data=data).prepare().body
        self.asked.append([round(self.at() * 1000), body] if self.at else body)
        answer = self.given[min(len(self.asked), len(self.given)) - 1]
        if answer["status"] == 201 and data["grant_type"] == "refresh_token":
            try:
                json.loads(answer["body"])
            except ValueError:
                self.unread = True
        if not answer["status"]:
            raise requests.exceptions.ConnectionError("lost")
        return answered(answer["status"], {"Content-Type": answer["type"]} if answer["type"] else {}, answer["body"].encode())


def service(environ=None, store=None, folder="/nowhere", environment="live"):
    """A service's login, on its store."""
    from src.saxo_authen import SaxoAuth

    values = {"authentication.saxo.app_config_object": APP, "authentication.persistant.token_path": os.path.join(folder, "persist_token.json"), "saxo_auth.env": environment}
    rabbit = {"hostname": "nowhere", "authentication": {"username": "u", "password": "p"}}
    config = types.SimpleNamespace(get_config_value=lambda path, default=None: values.get(path, default), get_rabbitmq_config=lambda: rabbit)
    with mock.patch("os.makedirs"):
        return SaxoAuth(config, token_store=store or types.SimpleNamespace(kind="database"), environ=environ or {})


@answers(LOGIN, "renewals", count=150)
def renewals(draw, count):
    """A refresh token given to the endpoint: what comes of it, how it is said, how long is waited between two tries."""
    import src.saxo_authen as authen

    made = 0
    while made < count:
        i = made
        token = draw.choice(("refresh-old", "a b&c=d/é", "x"))
        given, slept = [an_answer(draw, str(i), token) for _ in range(3)], []
        endpoint, auth = Endpoint(given), service()
        with replaced((authen, "requests", types.SimpleNamespace(post=endpoint.post, exceptions=authen.requests.exceptions)),
                      (authen, "time", types.SimpleNamespace(sleep=slept.append))), lines_of(*NAMES) as said:
            try:
                got = [json.dumps(auth.refresh_token(token)), ""]
            except Exception as error:
                got = ["", failure(error)]
        if endpoint.unread:
            continue
        made += 1
        yield {"token": token, "given": given, "asked": endpoint.asked, "slept": slept, "got": got[0], "error": got[1], "refused": auth.last_refresh_error or "", "said": said}


# What the endpoint may do to a connection: what it sends once it has heard the request (before it, for "deaf"), and what it does then.
JSON = "HTTP/1.1 201 Created\r\nContent-Type: application/json\r\n"
GONE = "HTTP/1.1 302 Found\r\nLocation: /elsewhere\r\nContent-Length: 0\r\n\r\n"
WHOLE = JSON + 'Content-Length: 8\r\n\r\n{"a": 1}'
ENDINGS = {
    "whole": [(WHOLE, "closes")],
    "closed": [("", "closes")],
    "reset": [("", "resets")],
    "silent": [("", "waits")],
    "half a head": [(JSON, "closes")],
    "half a head, then silent": [(JSON, "waits")],
    "no HTTP": [("hello\r\n\r\n", "closes")],
    "a body cut": [(JSON + 'Content-Length: 80\r\n\r\n{"a"', "closes")],
    "a body reset": [(JSON + 'Content-Length: 80\r\n\r\n{"a"', "resets")],
    "a body that stops": [(JSON + 'Content-Length: 80\r\n\r\n{"a"', "waits")],
    "chunks cut": [(JSON + "Transfer-Encoding: chunked\r\n\r\n5\r\n{\"a\":\r\n", "closes")],
    "until it closes": [(JSON + '\r\n{"a": 1}', "closes")],
    "no gzip": [(JSON + 'Content-Encoding: gzip\r\nContent-Length: 8\r\n\r\n{"a": 1}', "closes")],
    "sent elsewhere": [(GONE, "closes"), (WHOLE, "closes")],
    "sent elsewhere with its form": [(GONE.replace("302 Found", "307 Temporary Redirect"), "closes"), (WHOLE, "closes")],
    # Said to be the last answer of its connection: a client that would use it again may see its end, or not, by a hair.
    "sent elsewhere for ever": [(GONE.replace("Content-Length", "Connection: close\r\nContent-Length"), "closes")] * 32,
}


@answers(LOGIN, "endings", count=1)
def endings(draw, count):
    """Connections to the endpoint that end in every way, on real ones: the name of what kept the answer from coming."""
    import src.saxo_authen as authen

    def play(listener, connections, context, handshake, heard, over):
        for sent, then in connections:
            try:
                line, _ = listener.accept()
            except TimeoutError:  # it was asked no more
                return
            line.settimeout(5)
            with contextlib.suppress(OSError):
                if context:
                    line = context.wrap_socket(line, server_side=True)
                if handshake:
                    line.recv(65536)
                else:
                    with line.makefile("rb") as asked:
                        head = list(iter(asked.readline, b"\r\n"))
                        size = next((int(field.split(b":")[1]) for field in head if field.lower().startswith(b"content-length:")), 0)
                        heard.append([head[0].split(b" HTTP/")[0].decode(), asked.read(size).decode()])
                line.sendall(sent.encode("latin-1"))
                if then == "waits":
                    over.wait()
                if then == "resets":
                    line.setsockopt(socket.SOL_SOCKET, socket.SO_LINGER, struct.pack("ii", 1, 0))
            line.close()

    def tried(connections, secure="", context=None, trusted=True):
        heard, over = [], threading.Event()
        with socket.create_server(("127.0.0.1", 0)) as listener:
            listener.settimeout(8)  # a machine at work is slow to come
            playing = threading.Thread(target=play, args=(listener, connections, context, secure == "handshake", heard, over))
            playing.start()
            auth = service()
            auth.app_data["TokenEndpoint"] = f"http{'s' if secure else ''}://127.0.0.1:{listener.getsockname()[1]}/token"
            trust = {"REQUESTS_CA_BUNDLE": os.environ["SSL_CERT_FILE"]} if trusted else {}
            with mock.patch.dict(os.environ, trust), replaced((authen, "TOKEN_REQUEST_TIMEOUT_SECONDS", 0.3), (authen, "REFRESH_RETRY_WAITS_SECONDS", ())), lines_of(*NAMES):
                try:
                    got = [json.dumps(auth.refresh_token("refresh-old")), ""]
                except Exception as error:
                    got = ["", failure(error)]
            over.set()
            playing.join()
        return {"secure": secure, "trusted": trusted, "connections": [{"sent": sent, "then": then} for sent, then in connections],
                "got": got[0], "error": got[1], "refused": auth.last_refresh_error or "", "heard": heard}

    with certified() as context:
        context.set_alpn_protocols(["http/1.1"])
        for name, connections in ENDINGS.items():
            yield {"name": name, **tried(connections)}
        yield {"name": "over TLS", **tried(ENDINGS["whole"], "yes", context)}
        yield {"name": "by nobody we trust", **tried(ENDINGS["whole"], "yes", context, trusted=False)}
        yield {"name": "without TLS", **tried([("HTTP/1.1 400 Bad Request\r\n\r\n", "closes")], "handshake")}
        yield {"name": "closed as TLS begins", **tried([("", "closes")], "handshake")}
        yield {"name": "silent as TLS begins", **tried([("", "waits")], "handshake")}


@answers(LOGIN, "redirects", count=1)
def redirects(draw, count):
    """Where Saxo sends the browser back to."""
    from src.saxo_authen import endpoints

    for variable in (None, "", "  ", f" {REDIRECT}\n"):
        for app in (None, {}, {"RedirectUrls": None}, {"RedirectUrls": []}, {"RedirectUrls": ["http://localhost/", "http://other/"]}, {"RedirectUrls": [""]}):
            config = types.SimpleNamespace(get_config_value=lambda path, app=app: app)
            environ = {} if variable is None else {"SAXO_REDIRECT_URL": variable}
            yield {"variable": variable or "", "app": app, "redirect": endpoints.redirect_url(config, environ) or ""}


# ── Whole lives ────────────────────────────────────────────────────────────


class Clock:
    """Seconds since BEGUN, which go by when somebody sleeps, for WATA's modules in the place of time and datetime."""

    def __init__(self):
        self.now = 0.0
        self.time = types.SimpleNamespace(time=lambda: self.now, sleep=self.sleep)

        class Moments(datetime.datetime):
            @classmethod
            def now(cls, tz=None, clock=self):
                moment = BEGUN + datetime.timedelta(seconds=clock.now)
                return moment.replace(tzinfo=tz) if tz else moment

        self.datetime = types.SimpleNamespace(datetime=Moments, timedelta=datetime.timedelta, timezone=datetime.timezone)

    def sleep(self, seconds):
        self.now += seconds


class Rows:
    """The database: the rows of saxo_token and saxo_auth_code of an environment, what is asked of them, when it is lost."""

    def __init__(self, clock, row, codes, renewed, lost, sealed):
        self.clock, self.row, self.codes, self.renewed, self.lost, self.sealed = clock, row, list(codes), list(renewed), lost, sealed
        self.code, self.done = None, []
        self.waited = False  # a code waited while a renewal was refused: Python lets it wait, Go takes it (its own test)

    def run(self, work, timeout=15):
        """DatabaseThread's: ``work`` given this as its connection."""
        import asyncio

        from src.saxo_authen.token_store import TokenStoreUnavailable

        while self.renewed and self.renewed[0]["at"] <= self.clock.now:
            by_another = self.renewed.pop(0)
            if self.row is not None:
                self.row = {"generation": self.row["generation"] + 1, "sealed": self.sealed("tokens", by_another["tokens"]), "since": None, "reminded": None, "refusal": None}
        while self.codes and self.codes[0]["at"] <= self.clock.now:
            self.code = self.codes.pop(0)
        lost = len(self.done) in self.lost
        before = json.dumps(self.row, default=str), self.code
        gave = asyncio.run(work(self))
        if lost:
            self.row, self.code = json.loads(before[0]), before[1]
            self.done[-1] = ["lost", *self.done[-1]]
            raise TokenStoreUnavailable("ConnectionRefusedError")
        return gave

    async def fetchrow(self, sql, *given):
        sql = " ".join(sql.split())
        if sql.startswith("SELECT sealed, generation FROM saxo_token"):
            self.done.append(["read"])
            return None if self.row is None else {"sealed": self.row["sealed"], "generation": self.row["generation"]}
        assert sql.startswith("UPDATE saxo_auth_code SET consumed_at"), sql
        self.done.append(["claim", given[2]])
        code, self.code = self.code, None
        return None if code is None or code["at"] < self.clock.now - 600 else {"sealed": self.sealed("code", {"code": code["code"]})}

    async def fetchval(self, sql, *given):
        sql = " ".join(sql.split())
        now = self.clock.now
        if sql.startswith("UPDATE saxo_token SET reminded_at"):
            self.done.append(["remind"])
            row = self.row
            if row is None or row["since"] is None or (row["since"] if row["reminded"] is None else row["reminded"]) > now - (given[1] - given[2]).total_seconds():
                return None
            row["reminded"] = now
            return True
        assert sql.startswith("INSERT INTO saxo_token (environment, generation, needs_authorization_since"), sql
        self.done.append(["lapsed", given[2] or ""])
        self.row = self.row or {"generation": 0, "sealed": None, "since": None, "reminded": None, "refusal": None}
        first = self.row["since"] is None
        self.row.update(since=now if first else self.row["since"], refusal=given[2] or self.row["refusal"])
        return first or self.row["since"] == now

    async def execute(self, sql, *given):
        sql = " ".join(sql.split())
        if sql.startswith("UPDATE saxo_token SET last_refusal"):
            self.done.append(["refusal", given[1]])
            self.waited |= self.code is not None
            if self.row is not None:
                self.row["refusal"] = given[1]
            return "UPDATE 1"
        assert sql.startswith("INSERT INTO saxo_token (environment, sealed, generation, saved_at"), sql
        environment, sealed, generation, _, access, refresh, by, over = given
        self.done.append(["renew", over, by, *(moment.isoformat() if moment else "" for moment in (access, refresh))])
        if self.row is not None and self.row["generation"] != over:
            return "INSERT 0 0"
        self.row = {"generation": generation, "sealed": sealed, "since": None, "reminded": None, "refusal": None}
        return "INSERT 0 1"


def tokens_of(draw, name: str, age: float) -> dict:
    """Tokens saved so many seconds before."""
    saved = (BEGUN - datetime.timedelta(seconds=age)).isoformat()
    return {**some_tokens(draw, name), **({"date_saved": saved} if draw.random() < 0.97 else {})}


@contextlib.contextmanager
def in_utc():
    """The containers' clock, which the moments of the row are read by."""
    try:
        with mock.patch.dict(os.environ, TZ="UTC"):
            time.tzset()
            yield
    finally:
        time.tzset()


def told_once(what: list, of=str) -> list:
    """A list without what repeats itself, one or two things at a time: a code looked for sixty times."""
    kept, names = [], []
    for one in what:
        kept.append(one)
        names.append(of(one))
        for size in (1, 2):
            if len(names) >= 2 * size and names[-size:] == names[-2 * size:-size]:
                del kept[-size:], names[-size:]
                break
    return kept


AGES = (0, 300, 1079, 1080, 1080.5, 1200, 1500, 2339, 2340, 2341, 3539, 3600, 90000)


@answers(LOGIN, "logins", count=60)
def logins(draw, count):
    """
    A service that asks for its token now and then: what it is given, what it asks of the database and of Saxo and when,
    what it writes, what it tells the operator, what its log says.
    """
    import src.saxo_authen as authen
    from src.saxo_authen import token_store
    from src.vault import keys, sealed

    with tempfile.TemporaryDirectory() as root, in_utc():
        keys.generate(os.path.join(root, "keys"))
        view = os.path.join(root, "view")
        os.makedirs(view)
        os.symlink(os.path.join(root, "keys", "trader"), os.path.join(view, "own"))
        os.symlink(os.path.join(root, "keys", "public"), os.path.join(view, "public"))
        readers = {role: key for role, key in keys.public_keys(view).items() if role in ("trader", "position_monitor", "watchlist_manager", "price_recorder")}
        made, tried = 0, 0
        while made < count:
            tried += 1
            life = a_life(draw, made, os.path.join(root, str(tried)), view, readers, authen, token_store, keys, sealed)
            if life:
                made += 1
                yield life


def a_life(draw, i, folder, view, readers, authen, token_store, keys, sealed) -> dict:
    os.mkdir(folder)
    environment = draw.choice(("live", "live", "simulation"))

    def seal(kind, value):
        """An envelope, or what is there in the place of one."""
        if isinstance(value, dict) and value.get("broken"):
            return json.dumps(value)
        return json.dumps(sealed.seal(f"saxo.{environment}.{kind}", value, readers))

    row = draw.choice(({"generation": draw.randrange(1, 40), "tokens": tokens_of(draw, "row", draw.choice(AGES))},) * 8 + (None, {"generation": 0, "tokens": None}, {"generation": 3, "tokens": {"broken": True}}))
    generation = row["generation"] if row else 0
    spool = None
    if draw.random() < 0.3:
        spool = {"environment": environment, "generation": max(1, generation + draw.choice((-1, 0, 1, 1, 1, 2))), "tokens": tokens_of(draw, "spool", draw.choice(AGES))}
        if draw.random() < 0.25:
            spool.update(draw.choice(({"environment": "other"}, {"tokens": {"broken": True}}, {"text": "{half"})))
    lapsed = draw.random() < 0.45
    if lapsed and row and row["tokens"] and "date_saved" in row["tokens"]:
        row["tokens"].update(date_saved=(BEGUN - datetime.timedelta(seconds=4000)).isoformat())
    codes = [{"at": at, "code": f"code-{at}"} for at in sorted(draw.sample((0, 4, 5, 11, 150, 299, 300, 700, 1900), draw.choice((0, 1, 1, 2))))]
    renewed = [{"at": at, "tokens": {**some_tokens(draw, f"another-{at}"), "date_saved": (BEGUN + datetime.timedelta(seconds=at)).isoformat()}}
               for at in sorted(draw.sample((3, 20, 400, 1300), draw.choice((0, 0, 1))))]
    first_lost = draw.choice((0, 1, 1, 2, 2, 2, 3, 3, 3, 4, 6, 8, 11))  # the tokens Saxo gives are written at 2 or 3
    lost = list(range(first_lost, first_lost + draw.choice((1, 2, 3, 80)))) if draw.random() < 0.35 else []
    given = [an_answer(draw, str(n), "refresh-row") for n in range(draw.randrange(1, 9))]
    silent, redirect = draw.random() < 0.15, draw.random() < 0.9
    calls = sorted(draw.sample((0, 0, 1, 40, 700, 1090, 1300, 2500, 4300), draw.choice((1, 2, 3, 4))))

    # What seldom comes together, once in twenty lives each.
    old = {"refresh_token": "refresh-row", "expires_in": 1200, "refresh_token_expires_in": 3600, "date_saved": (BEGUN - datetime.timedelta(seconds=1200)).isoformat()}
    match i % 20:
        case 3:  # nothing but the spool to go on from, and it is at its end
            row, spool = None, {"environment": environment, "generation": 5, "tokens": {**some_tokens(draw, "spool"), **old}}
            lost = [1] if i % 40 == 3 else [0, 1, 2]
        case 6:  # a spool that cannot be read
            spool = {"environment": environment, "generation": 41, "tokens": {"broken": True}}
        case 9:  # a code, and nowhere to exchange it for
            row, spool, lost, codes, redirect = None, None, [], [{"at": 0, "code": "code-0"}], False
        case 15:  # tokens that do not say when they were given
            row, spool, lost = {"generation": 2, "tokens": some_tokens(draw, "row")}, None, []
        case 18:  # while Saxo is asked again, another service writes without the lock, or the database goes
            row, spool, calls = {"generation": 2, "tokens": {**some_tokens(draw, "row"), **old}}, None, [0, 40]
            given[:2] = [{"status": 503, "type": "", "body": ""}, {"status": 201, "type": "application/json", "body": json.dumps(some_tokens(draw, "0"))}]
            renewed, lost = ([{"at": 1, "tokens": {**some_tokens(draw, "another-1"), "date_saved": BEGUN.isoformat()}}], []) if i % 40 == 18 else ([], [2])

    clock, told, spool_path = Clock(), [], os.path.join(folder, "token_spool.json")
    rows = Rows(clock, row and {"generation": row["generation"], "sealed": row["tokens"] and seal("tokens", row["tokens"]), "since": None, "reminded": None, "refusal": None},
                codes, renewed, lost, seal)
    if spool:
        with open(spool_path, "w") as file:
            file.write(spool.get("text") or json.dumps({**spool, "tokens": None, "sealed": json.loads(seal("tokens", spool["tokens"]))}))
    store = token_store.DbTokenStore(rows, environment, "trader", folder, keys_dir=view)
    auth = service({"WATA_APP_ROLE": "trader", **({"SAXO_REDIRECT_URL": REDIRECT} if redirect else {})}, store, folder, environment)
    endpoint = Endpoint(given, lambda: clock.now)

    class Queue:
        is_open = True

        def __init__(self, _):
            if silent:
                raise OSError("RabbitMQ is away")

        def channel(self):
            return types.SimpleNamespace(queue_declare=lambda queue: None, basic_publish=lambda exchange, routing_key, body: told.append([round(clock.now * 1000), json.loads(body)["message"]]))

        def close(self):
            pass

    gave = []
    with replaced(
        (authen, "requests", types.SimpleNamespace(post=endpoint.post, exceptions=authen.requests.exceptions)), (authen, "time", clock.time),
        (authen, "datetime", clock.datetime), (token_store, "datetime", clock.datetime),
        (authen, "pika", types.SimpleNamespace(BlockingConnection=Queue, ConnectionParameters=lambda **_: None, PlainCredentials=lambda *_: None)),
    ), mock.patch.object(authen.datetime.datetime, "__module__", "datetime"), lines_of(*NAMES) as said:
        for at in calls:
            clock.now = max(clock.now, at)
            try:
                got = auth.get_token()
            except Exception as error:
                got = failure(error)
            gave.append([round(clock.now * 1000), got])
    if rows.waited or endpoint.unread:
        return {}
    kept = None
    with contextlib.suppress(FileNotFoundError), open(spool_path) as file:
        text = file.read()
        kept = json.loads(text) if text != "{half" else {"text": text}
        if "sealed" in kept:
            kept = {"environment": kept["environment"], "generation": kept["generation"], "tokens": opened(store, sealed, keys, view, kept["sealed"])}
    final = rows.row and {"generation": rows.row["generation"], "tokens": rows.row["sealed"] and opened(store, sealed, keys, view, json.loads(rows.row["sealed"])),
                          **{name: None if rows.row[name] is None else round(rows.row[name] * 1000) for name in ("since", "reminded")}, "refusal": rows.row["refusal"]}

    def as_text(holder):
        """Its tokens as a text, whose numbers stay as they are."""
        return holder and {**holder, "tokens": json.dumps(holder["tokens"])}

    return {
        "environment": environment, "row": as_text(row), "spool": as_text(spool), "codes": codes, "renewed": [as_text(one) for one in renewed],
        "lost": lost, "given": given, "silent": silent, "redirect": redirect, "calls": calls,
        "gave": gave, "done": told_once(rows.done), "asked": endpoint.asked, "told": told,
        "said": told_once(said, lambda line: line.split(", current time: ")[0]), "row_after": json.dumps(final), "spool_after": json.dumps(kept),
        "refused": auth.last_refresh_error or "",
    }


def opened(store, sealed, keys, view, envelope):
    """The tokens of an envelope, or what is in its place."""
    try:
        return sealed.open_sealed(store._token_name, envelope, "trader", keys.private_key(view))
    except sealed.SealError:
        return envelope
