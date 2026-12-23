"""What ``internal/logging`` must answer: a line cleaned of its secrets, and the files a log is kept in."""

import glob
import logging
import os
import string
import tempfile
from logging.handlers import RotatingFileHandler

from conformance.reference import answers

PACKAGE = "internal/logging"
TOKEN = string.ascii_letters + string.digits + "-_"
AROUND = (" ", "", "&", '"', "'", ">", ", ", "\n", " and then ", "é", "\u00a0", ".", "=", "://", "@", ":")


def a_token(draw, least: int = 1, most: int = 44, letters: str = TOKEN) -> str:
    return "".join(draw.choice(letters) for _ in range(draw.randint(least, most)))


def a_shape(draw) -> str:
    token, short = a_token(draw), a_token(draw, 1, 12)
    return draw.choice((
        f"?authorization=BEARER%20{token}&x=1", f"authorization=bearer+{token}", f"token={token}", f"access_token={token}", f"REFRESH_TOKEN={token}",
        f"tokens={token}", f"Authorization: Bearer {token}", f"bearer {token}==", f"https://api.telegram.org/bot{draw.randint(1, 10 ** 10)}:{token}/sendMessage",
        f"AccountKey={token}==", f'"ClientKey": "{token}"', f"AccountKey : {token}", f"accountkey={token}", f"Account: {a_token(draw, 14, 24)}==, Client: {a_token(draw, 14, 24)}=",
        f"Account: {short}", f"amqp://{short}:{token}@rabbitmq1:5672/", f"postgresql://{short}:{token}/@host", f"https://host:{draw.randint(1, 99999)}/a@b",
        f"x-api-key: {token}", f"X-API-Key='{token}'", f"sk-ant-{token}", f"task-ant-{token}", f"user:{token}@host", "Bearer", "token=", "Nothing to hide",
    ))


@answers(PACKAGE, "redacted", count=500)
def redacted(draw, count):
    from src.logging_helper.redaction import forget_secrets, redact, register_secret

    for _ in range(count):
        values = {}
        for name in ("one", "two", "three")[:draw.choice((0, 0, 1, 2, 3))]:
            value = draw.choice((a_token(draw, 6, 24), a_token(draw, 5, 18, string.ascii_lowercase), "password", "1234567", "motdepassé"))
            values[name] = value + draw.choice(("", "", next(iter(values.values()), "")))
        text = ""
        for _ in range(draw.randint(1, 5)):
            # Python takes no secret glued to a letter with an accent for one (its \\b counts é as a letter), and Go masks it:
            # the one difference, on the safe side, not asked here.
            text += " " if text[-1:].isalnum() and not text.isascii() else ""
            text += draw.choice((a_shape(draw), draw.choice(list(values.values())) if values else "x")) + draw.choice(AROUND)
        forget_secrets()
        for name, value in values.items():
            register_secret(name, value)
        yield {"values": values, "text": text, "want": redact(text)}
    forget_secrets()


@answers(PACKAGE, "files", count=30)
def files(draw, count):
    """The lines each file holds, by its number, after a handler was given lines of so many characters."""
    for _ in range(count):
        largest, kept = draw.choice((60, 100, 200)), draw.randint(1, 4)
        lines = [f"{i:03d}" + "x€"[draw.randrange(2)] * draw.choice((0, 5, 20, 40, 80, 250)) for i in range(draw.randint(1, 25))]
        with tempfile.TemporaryDirectory() as folder:
            path = os.path.join(folder, "a.log")
            handler = RotatingFileHandler(path, maxBytes=largest, backupCount=kept, encoding="utf-8")
            for line in lines:
                handler.emit(logging.LogRecord("a", logging.INFO, "", 0, line, (), None))
            handler.close()
            held = {}
            for name in sorted(glob.glob(f"{path}*")):
                with open(name, encoding="utf-8") as kept_file:
                    held[name.removeprefix(path)] = [line[:3] for line in kept_file.read().splitlines()]
        yield {"largest": largest, "kept": kept, "lines": lines, "held": held}
