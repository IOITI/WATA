"""How the admin's operator signs in, and the record of what they did."""

import asyncio
import hashlib
import json
import logging
import os
import tempfile
from types import SimpleNamespace

from conformance.reference import answers

OPERATOR = "internal/admin/operator"
CLIENTS = ("10.0.0.7", "2001:db8::1", "192.168.1.4")


@answers(OPERATOR, "keys", count=10)
def keys(draw, count):
    """A password's scrypt hash."""
    for _ in range(count):
        n, r, p = draw.choice(((2, 1, 1), (16, 8, 1), (64, 4, 2), (1024, 8, 1), (16384, 8, 1)))
        password, salt = draw.choice(("", "a password of the tests", "pässwörd ✓", "x" * 100)), draw.randbytes(draw.choice((1, 16, 40)))
        yield {"password": password, "salt": salt.hex(), "n": n, "r": r, "p": p, "key": hashlib.scrypt(password.encode(), salt=salt, n=n, r=r, p=p, dklen=32).hex()}


@answers(OPERATOR, "codes", count=60)
def codes(draw, count):
    """A one-time code against a secret at a moment: the period it is of, None when it is none's."""
    import base64

    from src.admin.auth import matching_totp_counter, totp_code, totp_uri

    for _ in range(count):
        secret = base64.b32encode(draw.randbytes(draw.choice((20, 20, 10, 16)))).decode().rstrip("=")
        now = draw.choice((0, 59, 1_111_111_109, 1_790_000_000)) + draw.randrange(100_000_000)
        code = totp_code(secret, now // 30 + draw.choice((0, 0, 1, -1, 2, -2)))
        code = draw.choice((code, code, f"{code[:3]} {code[3:]}", f" {code}\n", code[:5], code + "1", "abcdef", "", code.replace("1", "I")))
        yield {"secret": draw.choice((secret, secret.lower())), "now": now, "code": code, "period": matching_totp_counter(secret, code, float(now)), "address": totp_uri(secret)}


class _Clock:
    def __init__(self):
        self.ms = 0

    def __call__(self) -> float:
        return self.ms / 1000


@answers(OPERATOR, "throttles", count=60)
def throttles(draw, count):
    """A series of attempts to sign in: what each step answers. The moments are milliseconds that a float holds exactly."""
    from src.admin.auth import LoginThrottle

    for _ in range(count):
        clock, steps, said = _Clock(), [], []
        throttle = LoginThrottle(clock=clock)
        for _ in range(draw.choice((8, 25, 60))):
            clock.ms += draw.choice((0, 0, 0, 125, 500, 1000, 60_000, 450_000, 899_875, 900_000))
            what, client = draw.choice(("admit",) * 3 + ("release",) + ("failure",) * 3 + ("success",) * (draw.random() < 0.2)), draw.choice(CLIENTS[:draw.choice((1, 2, 3))])
            steps.append({"at": clock.ms, "what": what, "client": client})
            said.append({"admit": throttle.admit, "release": throttle.release, "failure": throttle.record_failure, "success": throttle.record_success}[what](client))
        yield {"steps": steps, "said": [int(one or 0) for one in said]}


@answers(OPERATOR, "sessions", count=60)
def sessions(draw, count):
    """A series of uses of sessions, with the version of the password: whether each is alive."""
    from src.admin.auth import SessionStore

    for _ in range(count):
        idle, most = draw.choice(((60, 720), (5, 30), (30, 30)))
        clock = _Clock()
        store, tokens, steps, said, password = SessionStore(idle * 60, most * 60, clock=clock), [], [], [], 1
        for _ in range(draw.choice((6, 20, 50))):
            clock.ms += draw.choice((0, 1000, 60_000, 299_875, 300_000, 1_500_000, 3_599_875, 3_600_000))
            password += draw.random() < 0.05
            what = draw.choice(("open", "use", "use", "use", "alive", "alive", "close")) if tokens else "open"
            which = draw.randrange(len(tokens)) if tokens else 0
            if what == "open":
                which = len(tokens)
                tokens.append(store.create(password))
                said.append(True)
            elif what == "close":
                store.revoke(tokens[which])
                said.append(True)
            else:
                said.append((store.touch if what == "use" else store.is_alive)(tokens[which], password))
            steps.append({"at": clock.ms, "what": what, "which": which, "password": password})
        yield {"idle": idle, "most": most, "steps": steps, "said": said}


@answers(OPERATOR, "addresses", count=60)
def addresses(draw, count):
    """Where a request comes from, by what the configuration says of the proxies and what the request says."""
    from src.admin.auth import TrustedProxies, client_ip

    for _ in range(count):
        hosts = draw.sample(("traefik", "10.0.0.0/8", "172.18.0.5", "10.1.2.3/16", "::1", "2001:db8::/32", " 127.0.0.1 ", "", "fd00::5"), draw.randrange(4))
        found = draw.choice(([], ["172.18.0.9"], ["172.18.0.9", "::ffff:172.18.0.10"]))
        proxies = TrustedProxies(hosts, resolve=lambda name: _found(found))
        asyncio.run(proxies.refresh())
        peer = draw.choice(("172.18.0.9", "172.18.0.10", "10.200.0.1", "10.1.9.9", "172.18.0.5", "::1", "2001:db8::7", "127.0.0.1", "8.8.8.8", "::ffff:10.0.0.1"))
        said = draw.choice((None, "1.2.3.4", "6.6.6.6, 1.2.3.4", "1.2.3.4,", " , 9.9.9.9 ", "2001:db8::5"))
        request = SimpleNamespace(client=SimpleNamespace(host=peer), headers={} if said is None else {"x-forwarded-for": said})
        yield {"hosts": hosts, "found": found, "peer": peer, "said": said, "address": client_ip(request, proxies)}


async def _found(addresses: list[str]) -> list[str]:
    return addresses


@answers(OPERATOR, "origins", count=40)
def origins(draw, count):
    """Whether a request that changes something comes from the admin's own page."""
    from fastapi import HTTPException

    from src.admin.auth import TrustedProxies, check_same_origin

    logging.disable(logging.CRITICAL)
    app = SimpleNamespace(state=SimpleNamespace(ctx=SimpleNamespace(trusted_proxies=TrustedProxies())))
    try:
        for _ in range(count):
            host = draw.choice(("admin.example.com", "admin.example.com:8443", "127.0.0.1:8082", ""))
            origin = draw.choice(("https://admin.example.com", "https://admin.example.com:8443", "http://127.0.0.1:8082", "null", None, "", "https://evil.example.com", "https://admin.example.com/", "https://admin.example.com?x", "admin.example.com",
                                  "https://a@admin.example.com", "//admin.example.com"))
            headers = {key: value for key, value in (("origin", origin), ("host", host)) if value is not None}
            request = SimpleNamespace(headers=headers, method="POST", url=SimpleNamespace(path="/api/x"), client=None, app=app)
            try:
                check_same_origin(request)
                taken = True
            except HTTPException:
                taken = False
            yield {"origin": origin or "", "host": host, "taken": taken}
    finally:
        logging.disable(logging.NOTSET)


@answers(OPERATOR, "records", count=30)
def records(draw, count):
    """What the operator did, as the log and Telegram say it."""
    from src.admin.context import AdminContext

    logger = logging.getLogger("src.admin.context")
    for _ in range(count):
        action = draw.choice(("login", "new entries paused", "configuration saved", "signal rule changed"))
        detail = draw.choice(("", "indice=us100 signal_uuid=1f3a", "é" * 20, "a long one " * draw.choice((10, 318, 320, 500)), "two\nlines ", "ends with blanks  \n"))
        told, lines = [], []

        async def tell(text):
            told.append(text)

        async def act():
            context = AdminContext(*[None] * 9, notifier=tell)
            context.audit(SimpleNamespace(client=SimpleNamespace(host="10.0.0.7"), headers={}), action, detail)
            await asyncio.gather(*context._background_tasks)

        handler = logging.Handler()
        handler.emit = lambda record: lines.append(record.getMessage())
        logger.addHandler(handler)
        logger.setLevel(logging.INFO)
        logger.propagate = False
        try:
            asyncio.run(act())
        finally:
            logger.removeHandler(handler)
            logger.propagate = True
        yield {"action": action, "detail": detail, "told": told[0], "line": lines[0]}


@answers(OPERATOR, "trails", count=30)
def trails(draw, count):
    """The last entries of a trail's file, whatever is in it."""
    from src.admin.audit import AuditLog

    with tempfile.TemporaryDirectory() as folder:
        path = os.path.join(folder, "audit.jsonl")
        for _ in range(count):
            lines = [draw.choice((json.dumps({"at": f"2026-10-{day:02}", "ip": "10.0.0.7", "action": "login", "detail": draw.choice(("", "é", "x"))}), "", "[1]", '"text"', '{"at": ', "{}", '{"a": 1}'))
                     for day in range(1, draw.choice((1, 5, 30)))]
            content = draw.choice(("\n", "\r\n")).join(lines) + draw.choice(("", "\n"))
            with open(path, "w", encoding="utf-8", newline="") as trail:
                trail.write(content)
            limit = draw.choice((-1, 0, 1, 3, 200, 5000))
            yield {"content": content, "limit": limit, "entries": json.dumps(AuditLog(path).read(limit), ensure_ascii=False)}
