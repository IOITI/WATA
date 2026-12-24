"""What ``internal/vault`` must answer: credentials sealed by Python opened by Go, and checked in the same words."""

import base64
import contextlib
import json
import os
from unittest import mock

from conformance.reference import answers, raised

PACKAGE = "internal/vault"


def drawn(draw, size: int) -> bytes:
    return bytes(draw.getrandbits(8) for _ in range(size))


def a_key(draw):
    from cryptography.hazmat.primitives.asymmetric.x25519 import X25519PrivateKey

    return X25519PrivateKey.from_private_bytes(drawn(draw, 32))


def pem(key) -> str:
    from cryptography.hazmat.primitives import serialization

    return key.private_bytes(serialization.Encoding.PEM, serialization.PrivateFormat.PKCS8, serialization.NoEncryption()).decode()


def body(key) -> str:
    """The key's file without its first and last lines: a made-up key, which no scanner of secrets needs to find."""
    return "\n".join(pem(key).splitlines()[1:-1])


@contextlib.contextmanager
def drawn_keys(draw):
    """Every key and nonce drawn from the seed: never a real one, and the same answers each time."""
    from cryptography.hazmat.primitives.asymmetric.x25519 import X25519PrivateKey
    from cryptography.hazmat.primitives.ciphers.aead import AESGCM

    with (mock.patch.object(os, "urandom", lambda size: drawn(draw, size)), mock.patch.object(X25519PrivateKey, "generate", lambda: a_key(draw)),
          mock.patch.object(AESGCM, "generate_key", staticmethod(lambda bit_length: drawn(draw, bit_length // 8)))):
        yield


@answers(PACKAGE, "sealed", count=60)
def sealed(draw, count):
    from src.vault import keys
    from src.vault.sealed import SealError, open_sealed, seal

    for _ in range(count):
        name, role = draw.choice(("telegram.bot", "webhook.token", "saxo.live.app")), draw.choice(keys.ROLES)
        private, others = a_key(draw), {other: a_key(draw) for other in draw.sample(keys.ROLES, 2)}
        value = draw.choice(({"token": "123456:made-up", "chat_id": "42"}, {"token": "é€" * 5, "n": 1.5, "a": [1, None]}, "text", None))
        with drawn_keys(draw):
            envelope = seal(name, value, {**{other: key.public_key() for other, key in others.items()}, role: private.public_key()})
        asked, spoilt = name, draw.randrange(12)
        if spoilt == 0:
            raw = bytearray(base64.b64decode(envelope["data"]))
            raw[-1] ^= 1
            envelope["data"] = base64.b64encode(bytes(raw)).decode()
        elif spoilt == 1:
            envelope["readers"][role]["key"] = "not base64 !"
        elif spoilt == 2:
            del envelope["readers"][role]
        elif spoilt == 3:
            envelope["format"] = 2
        elif spoilt == 4:
            asked = "internal.token"
        elif spoilt == 5:
            envelope["readers"][role]["nonce"] = 5
        case = {"name": asked, "role": role, "private": body(private), "envelope": json.dumps(envelope)}
        try:
            yield {**case, "value": json.dumps(open_sealed(asked, envelope, role, private), sort_keys=True)}
        except SealError as e:
            yield {**case, "error": str(e)}


@answers(PACKAGE, "encoded", count=80)
def encoded(draw, count):
    """The base64 of an envelope's fields, as it is or spoilt: the bytes read, or none when it is refused."""
    for _ in range(count):
        text = base64.b64encode(drawn(draw, draw.randint(0, 9))).decode()
        at = draw.randint(0, len(text))
        text = draw.choice((
            text, text, f"{text[:at]}{draw.choice((chr(10), chr(13), ' ', '-', '=', 'é'))}{text[at:]}", text.rstrip("="), text[:-1],
            # Its last bits, which no byte takes: written as 0, and read whatever they are.
            f"{text[:-3]}{draw.choice('BCDfgh')}==" if text.endswith("==") else text,
        ))
        try:
            yield {"text": text, "hex": base64.b64decode(text, validate=True).hex()}
        except ValueError:
            yield {"text": text, "hex": None}


@answers(PACKAGE, "checked", count=400)
def checked(draw, count):
    from src.vault import credentials

    good = {
        "token": ["123456789:" + "aB3-_" * 7, "A" * 43, "a-_1" * 6], "chat_id": ["42", "-100123", "@a_channel", 42], "api_key": ["key12345"],
        "identifier": ["someone"], "password": ["a pass", " spaced "], "url": ["https://watch.example/abc?x=1", "http://watch.example/a", "https:///x"],
        "key": ["sk-ant-" + "x" * 20], "client_id": ["wata.client"], "redirect_uri": ["https://admin.example/api/luxalgo/callback"],
        "access_token": ["a" * 20], "refresh_token": ["b" * 20], "expires_at": ["1800000000", 1800000000], "account": ["someone's"],
        "app_key": ["a1" * 16], "app_secret": ["b2" * 16],
    }
    for _ in range(count):
        credential = draw.choice(credentials.CREDENTIALS)
        given = {part.key: draw.choice(good[part.key]) for part in credential.parts}
        for _ in range(draw.choice((0, 0, 1, 1, 2))):
            key = draw.choice([*given, "other"])
            given[key] = draw.choice(("", " ", None, 5, True, "short", "with space inside", "x" * 5000, "é" * 30, " " + str(given.get(key, "")) + "\n", 1.5))
        if draw.random() < 0.1:
            given.pop(draw.choice(sorted(given)))
        name = credential.name if draw.random() < 0.97 else "no.such"
        given = given if draw.random() < 0.97 else draw.choice((None, [], "text"))
        answer = raised(credentials.checked, name, given)
        case = {"name": name, "given": json.dumps(given)}
        if "error" in answer:
            yield {**case, "error": answer["error"].removeprefix("ValueError: ")}
            continue
        value = answer["want"]
        if any(str(part).endswith("\n") for part in value.values()):
            continue  # Python takes a line break after a password, and the Go does not (its own test)
        yield {**case, "value": json.dumps(value), "fingerprint": credentials.fingerprint(name, value), "public": json.dumps(credentials.public_of(name, value))}


@answers(PACKAGE, "accepted", count=80)
def accepted(draw, count):
    from datetime import datetime, timedelta, timezone
    from src.vault.tokens import accepted as tokens

    now = datetime(2026, 12, 1, 12, tzinfo=timezone.utc)
    for _ in range(count):
        value = draw.choice((None, {}, {"token": "new"}, {"token": "new", "previous": "old"}, {"token": "new", "previous": "old", "rotated_at": draw.choice((
            (now - timedelta(seconds=draw.choice((-1, 0, 1, 899, 900, 901, 3599, 3600)))).isoformat(), "2026-12-01T12:00:00", "yesterday", 5))}))
        name = draw.choice(("webhook.token", "internal.token", "telegram.bot"))
        yield {"name": name, "value": json.dumps(value), "now": now, "want": list(tokens(name, value, now))}


@answers(PACKAGE, "catalog", count=1)
def catalog(draw, count):
    """Every credential there is, so that the two lists stay one."""
    from src.vault import credentials, keys, tokens

    yield {"roles": list(keys.ROLES), "grace": tokens.GRACE_SECONDS, "credentials": [
        {
            "name": c.name, "label": c.label, "readers": list(c.readers), "overlay": c.overlay, "fingerprint": c.fingerprint or "", "generated": c.generated,
            "signed_in": c.signed_in, "old_place": c.old_place,
            "parts": [{"key": p.key, "label": p.label, "secret": p.secret, "expected": p.expected, "most": p.max_length} for p in c.parts],
        } for c in credentials.CREDENTIALS
    ]}


class _Rows:
    """The credential table's rows, as asyncpg hands them."""

    def __init__(self, rows: dict):
        self.rows = rows

    async def fetch(self, query, names):
        return [
            {"name": name, "public": "{}", "sealed": self.rows[name], "readers": [], "fingerprint": None, "set_at": None, "set_by": None}
            for name in names if name in self.rows
        ]


@answers(PACKAGE, "loaded", count=60)
def loaded(draw, count):
    """A service's start: what it read of its credentials, where, what it said, and what its configuration holds since."""
    import asyncio
    import logging
    import tempfile

    from cryptography.fernet import Fernet
    from cryptography.hazmat.primitives import hashes
    from cryptography.hazmat.primitives.kdf.pbkdf2 import PBKDF2HMAC
    from src.configuration import ConfigurationManager
    from src.logging_helper.redaction import forget_secrets
    from src.vault import credentials, keys, loader
    from src.vault.sealed import seal

    from conformance.reference.settings import BASES
    from conformance.reference import ROOT

    values = {
        "telegram.bot": {"token": "123456789:" + "aB3-_" * 7, "chat_id": "42"}, "webhook.token": {"token": "w" * 43, "previous": "v" * 43},
        "internal.token": {"token": "i" * 43}, "capital.login": {"api_key": "a-key-1234", "identifier": "someone", "password": "a pass"},
        "heartbeat.url": {"url": "https://watch.example/abc"}, "anthropic.api": {"key": "sk-ant-" + "x" * 20}, "luxalgo.oauth": {"client_id": "wata"},
        "saxo.live.app": {"app_key": "a1" * 16, "app_secret": "b2" * 16}, "saxo.simulation.app": {"app_key": "c3" * 16, "app_secret": "d4" * 16},
    }
    said = []

    class Handler(logging.Handler):
        def emit(self, record):
            said.append(f"{record.levelname} {record.name} {record.getMessage()}")

    handler, root, before = Handler(), logging.getLogger("src"), logging.root.manager.disable
    logging.disable(logging.NOTSET)
    root.addHandler(handler)
    level, root.level = root.level, logging.INFO
    try:
        for _ in range(count):
            role = draw.choice(keys.ROLES)
            private = a_key(draw)
            changes, environment, files, rows = {}, {}, {}, {}
            for credential in credentials.of_role(role):
                if draw.random() < 0.5:
                    with drawn_keys(draw):
                        envelope = seal(credential.name, values[credential.name], {role: private.public_key()})
                    if draw.random() < 0.2:
                        envelope["readers"][role]["key"] = envelope["readers"][role]["nonce"]
                    rows[credential.name] = json.dumps(envelope)
            if draw.random() < 0.6:
                changes["telegram.bot_token"], changes["telegram.chat_id"] = draw.choice(("", "file-token-1")), draw.choice((None, "", 42, "-100"))
            if draw.random() < 0.7:
                changes["authentication.saxo.app_config_object"] = {"AppKey": "file-app-key-1", "AppSecret": "file-app-secret-1"}
                changes["saxo_auth"] = draw.choice(({}, {"env": "live"}, {"env": "simulation"}))
            for variable in ("CAPITAL_API_KEY", "CAPITAL_IDENTIFIER", "CAPITAL_PASSWORD", "WATA_HEARTBEAT_URL"):
                if draw.random() < 0.8:
                    environment[variable] = draw.choice((" from the environment\n", "from-the-environment", " "))
            token = draw.randrange(6)
            if token:
                salt = drawn(draw, 16)
                key = base64.urlsafe_b64encode(PBKDF2HMAC(algorithm=hashes.SHA256(), length=32, salt=salt, iterations=100000).derive(b"an app secret"))
                changes["webserver.app_secret"] = "an app secret" if token != 2 else "another app secret"
                text = {3: '"' + "f" * 43 + '"', 4: "12345"}.get(token, "f" * 43)
                files["token"] = Fernet(key)._encrypt_from_parts(text.encode(), 1_800_000_000, drawn(draw, 16)).decode()
                if token != 1:
                    files["salt"] = base64.b64encode(salt).decode()
            said.clear()
            forget_secrets()
            loader.forget()
            with tempfile.TemporaryDirectory() as folder:
                with open(os.path.join(ROOT, BASES[0]), encoding="utf-8") as source:
                    config = json.load(source)
                path = os.path.join(folder, "config.json")
                with open(path, "w", encoding="utf-8") as out:
                    json.dump(config, out)
                manager = ConfigurationManager(path)
                manager.apply_credentials({**changes, "webserver.persistant.token_path": os.path.join(folder, "token")})
                os.mkdir(os.path.join(folder, "own"))
                with open(os.path.join(folder, "own", "private.key"), "w", encoding="utf-8") as out:
                    out.write(pem(private))
                for name, content in (("token", files.get("token")), (".webserver_key_salt", files.get("salt") and base64.b64decode(files["salt"]))):
                    if content is not None:
                        with open(os.path.join(folder, name), "wb") as out:
                            out.write(content if isinstance(content, bytes) else content.encode())
                said.clear()
                asyncio.run(loader.load(manager, role, db=_Rows(rows), keys_dir=folder, environ=environment))
                names = [credential.name for credential in credentials.of_role(role)]
                yield {
                    "role": role, "private": body(private), "rows": rows, "changes": json.dumps(changes), "environment": environment, "files": files,
                    "said": list(said),
                    "values": {name: json.dumps(loader.credential(name), sort_keys=True) for name in names}, "sources": {name: loader.source(name) for name in names},
                    "telegram": json.dumps([manager.get_config_value("telegram.bot_token"), manager.get_config_value("telegram.chat_id")]),
                }
    finally:
        root.removeHandler(handler)
        root.level = level
        logging.disable(before)
        forget_secrets()
        loader.forget()
