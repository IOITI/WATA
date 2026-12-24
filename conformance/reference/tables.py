"""
What the rows of the database rest on: the moments, the days' results and the months of the bars (``internal/postgres``),
the keys and the web server's tokens (``internal/vault``). The rows themselves are held by the tests that run both
languages on one database (``conformance/tables.py``).
"""

import base64
import json
import os
import tempfile
from datetime import date, datetime, timedelta, timezone

from conformance.reference import a_gauss, answers, raised
from conformance.reference.credentials import a_key, drawn, pem
from conformance.reference.moments import WRITTEN, a_day_said, a_moment, spoilt

POSTGRES, VAULT = "internal/postgres", "internal/vault"


@answers(POSTGRES, "moments", count=300)
def moments(draw, count):
    from src.database.postgres import _parse_datetime_value

    def read(text, field):
        at = _parse_datetime_value(text, field)
        # asyncpg takes a moment without an offset for one of UTC.
        return None if at is None else (at if at.tzinfo else at.replace(tzinfo=timezone.utc)).isoformat()

    asked = 0
    while asked < count:
        said = a_moment(draw).time().isoformat()
        said = draw.choice((said, said, said, said[:8], said[:5], said[:-1], said + "4", ""))
        text = f"{a_day_said(draw)}{draw.choice('TTT   ')}{said}{draw.choice(('', 'Z', 'Z', '+00:00', '+02:00', '-05:00', '+01:00Z', 'z'))}"
        text = draw.choice(("", " ", "\n", "\u3000")) + spoilt(draw, text) + draw.choice(("", " ", "\t", "Z"))
        given = raised(read, text, "execution_time_open")
        # CPython reads a few more, not the same ones from one version to the next: internal/pytime asks them of the image's.
        if given.get("want") and not WRITTEN.fullmatch(text.strip()):
            continue
        asked += 1
        yield {"text": text, **given}


@answers(POSTGRES, "stood", count=300)
def stood(draw, count):
    """A day's results: the highest they stood at, and where they ended."""
    from src.database.postgres import AsyncDbPositionManager as Positions

    drawn = [
        [
            draw.choice((round(draw.gauss(0, 6), 2), round(draw.gauss(0, 6), 2), a_gauss(draw, 0, 6), 0.0, None, -100.0, 0.5, 1e-9))
            for _ in range(draw.choice((0, 1, 1, 2, 3, 5, 9, 40)))
        ]
        for _ in range(count)
    ]
    none = float("nan")  # which a column may hold, though nothing writes one
    for results in drawn + [[none], [none, 5.0], [5.0, none], [-3.0, none, 7.0], [float("inf"), 1.0], [1.0, float("-inf")]]:
        rows = [(result,) for result in results]
        yield {"results": results, "highest": Positions._calculate_best_percentage(rows), "end": Positions._calculate_final_percentage(rows)}


@answers(POSTGRES, "months", count=200)
def months(draw, count):
    """The partition of the month so many months from a day's, and its bounds."""
    from src.database.postgres import _month_start, month_partition

    for _ in range(count):
        day = date(2026, 1, 1) + timedelta(days=draw.randrange(4000))
        day = draw.choice((day, day.replace(day=1), day.replace(month=12, day=31), day.replace(month=1)))
        later = draw.choice((0, 1, -1, -draw.randrange(40), draw.randrange(40)))
        name, first, following = month_partition("price_bar_10s", _month_start(day, later))
        yield {"day": day.isoformat(), "later": later, "name": name, "first": first.isoformat(), "next": following.isoformat()}


@answers(VAULT, "keyfiles", count=20)
def keyfiles(draw, count):
    """The two files of a key pair, written by Python; their first and last lines are left out, as no secret of anyone's."""
    from src.vault.keys import _public_pem

    for _ in range(count):
        key = a_key(draw)
        private, public = pem(key).splitlines(keepends=True), _public_pem(key.public_key()).decode().splitlines(keepends=True)
        yield {"raw": key.private_bytes_raw().hex(), "private": "".join(private[1:-1]), "public": "".join(public),
               "ends": [private[0].replace("PRIVATE KEY", "KIND"), private[-1].replace("PRIVATE KEY", "KIND")]}


@answers(VAULT, "fernets", count=60)
def fernets(draw, count):
    """What the token file of before holds, for a text, a key, a moment and a vector."""
    from cryptography.fernet import Fernet

    for _ in range(count):
        key, text = drawn(draw, 32), draw.choice(("", "a", "é€", "x" * 15, "x" * 16, "x" * 17, "f" * 43, '"quoted"'))
        at, vector = draw.randrange(1_700_000_000, 1_900_000_000), drawn(draw, 16)
        yield {"key": key.hex(), "text": text, "at": at, "vector": vector.hex(),
               "want": Fernet(base64.urlsafe_b64encode(key))._encrypt_from_parts(text.encode(), at, vector).decode()}


@answers(VAULT, "web_tokens", count=80)
def web_tokens(draw, count):
    """The web server's tokens as a service holds them: what it read at its start, or could not, and the file of before."""
    from cryptography.fernet import Fernet
    from cryptography.hazmat.primitives import hashes
    from cryptography.hazmat.primitives.kdf.pbkdf2 import PBKDF2HMAC
    from src.vault import loader
    from src.web_server_token import INTERNAL, WEBHOOK, WebServerToken

    from conformance.tables import Settings

    now, salt, secret = datetime(2026, 12, 1, 12, tzinfo=timezone.utc), drawn(draw, 16), "an app secret"
    key = base64.urlsafe_b64encode(PBKDF2HMAC(algorithm=hashes.SHA256(), length=32, salt=salt, iterations=100000).derive(secret.encode()))
    for _ in range(count):
        loader.forget()
        read, sources = {}, {}
        for name in (WEBHOOK, INTERNAL):
            source = draw.choice((loader.DATABASE, loader.DATABASE, loader.OLD_PLACE, loader.MISSING, loader.UNREADABLE, None))
            if source is not None:
                sources[name] = source
            if source in (loader.DATABASE, loader.OLD_PLACE):
                read[name] = draw.choice(({"token": "n" * 43}, {"token": "n" * 43, "previous": "p" * 43, "rotated_at": (
                    now - timedelta(seconds=draw.choice((60, 899, 900, 3599, 3600)))).isoformat()}))
        # A row that holds nothing leaves its service without the credential, and says where it was read.
        if draw.random() < 0.1:
            read.pop(WEBHOOK, None)
            sources[WEBHOOK] = loader.DATABASE
        loader._loaded.update(read)
        loader._sources.update(sources)
        file = draw.choice((None, None, "f" * 43, ""))
        with tempfile.TemporaryDirectory() as folder:
            path = os.path.join(folder, "token")
            if file is not None:
                with open(path, "wb") as out:
                    out.write(Fernet(key).encrypt(file.encode()))
                with open(os.path.join(folder, ".webserver_key_salt"), "wb") as out:
                    out.write(salt)
            tokens = WebServerToken(Settings({"webserver.persistant.token_path": path, "webserver.app_secret": secret}))
            yield {
                "read": json.dumps(read), "sources": sources, "file": file, "now": now,
                "accepted": {name: list(tokens.accepted(name, now)) for name in (WEBHOOK, INTERNAL)},
                "internal": raised(tokens.get_token), "webhook": raised(tokens.webhook_token),
            }
    loader.forget()
