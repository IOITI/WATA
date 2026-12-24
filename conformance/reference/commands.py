"""
What the commands the operator types decide from text alone: how a line of arguments is read or refused, which lines of
``.env`` count, what a pasted address says, which file of MCP tokens is taken, and what the purge takes out.
"""

import argparse
import contextlib
import copy
import io
import os
import sys
import tempfile

from conformance.reference import answers
from conformance.words import of_the_image


def _parsed(parser: argparse.ArgumentParser, line: list[str]) -> dict:
    wrong, out = io.StringIO(), io.StringIO()
    try:
        with contextlib.redirect_stderr(wrong), contextlib.redirect_stdout(out):
            found = parser.parse_args(line)
    except SystemExit as end:
        said = wrong.getvalue()
        return {"code": end.code, "said": of_the_image(said.split(": error: ", 1)[1].rstrip("\n")) if ": error: " in said else ""}
    return {"code": -1, "said": "", "values": {name: value for name, value in vars(found).items() if value is not None and value is not False}}


def _admin() -> argparse.ArgumentParser:
    """The console's parser as src/admin/cli.py builds it."""
    from src.admin import cli

    built = []

    was = argparse.ArgumentParser.parse_args
    argparse.ArgumentParser.parse_args = lambda parser, *arguments, **settings: built.append(parser)
    try:
        cli.parse_arguments()
    finally:
        argparse.ArgumentParser.parse_args = was
    built[0].prog = "python -m src.admin.cli"
    return built[0]


WORDS = ["--set-password", "--enable-totp", "--disable-totp", "--mcp-token", "--days", "--days=30", "--days=", "--days=x", "create", "list",
         "revoke", "claude-mac", "30", " 7 ", "+4", "1_000", "1__0", "_1", "x", "", "-1", "-1.5", "-x", "--x", "--x=1", "--set", "--set-p", "--s",
         "--d", "--da", "--di", "--mcp", "--mcp=list", "--set-password=1", "-h", "-hx", "-h=1", "--help", "--he", "--help=1", "a b", "-a b",
         "--a b", "-", "é"]


@answers("internal/admin/console", "line", count=1500)
def console(draw, count):
    parser = _admin()
    for _ in range(count):
        line = [draw.choice(WORDS[:12] if draw.random() < 0.5 else WORDS) for _ in range(draw.randrange(0, 5))]
        yield {"line": line, **_parsed(parser, line)}


@answers("internal/vault/migrate", "line", count=600)
def choice(draw, count):
    parser = argparse.ArgumentParser(prog="python -m src.vault")
    parser.add_argument("command", choices=["keygen"])
    parser.add_argument("--root", default=None)
    words = ["keygen", "keygen", "migrate", "--root", "/keys", "--root=/k", "--ro", "--r=1", "--what", "-h", "-x", "", "a'b", "other", "-3", "é"]
    for _ in range(count):
        line = [draw.choice(words) for _ in range(draw.randrange(0, 5))]
        yield {"line": line, **_parsed(parser, line)}


PIECES = ["A", "B_2", "=", " = ", "export ", "export", "#", "'", '"', " ", "\t", "\n", "\r\n", "\x0c", "\u2028", "value", "$(run)", "é", "==", "\xa0"]


@answers("internal/vault/migrate", "env", count=800)
def env(draw, count):
    from src.vault.migrate import read_env

    with tempfile.TemporaryDirectory() as folder:
        path = os.path.join(folder, "env")
        for _ in range(count):
            text = "".join(draw.choice(PIECES) for _ in range(draw.randrange(0, 24)))
            with open(path, "w", encoding="utf-8", newline="") as written:
                written.write(text)
            yield {"text": text, "values": read_env(path)}


def _tree(draw, path: tuple[str, ...]):
    """A configuration that holds some of what the purge takes out, and other things in its way."""
    if draw.random() < 0.08:
        return draw.choice([None, "text", [1], 3, {}])
    made = {}
    heads = {"telegram": ("bot_token", "chat_id"), "webserver": ("app_secret",), "authentication": ("saxo",),
             "saxo": ("app_config_object",), "app_config_object": ("AppKey", "AppSecret")}
    for key in heads.get(path[-1], ()) if path else ("telegram", "webserver", "authentication"):
        if draw.random() < 0.8:
            made[key] = _tree(draw, (*path, key)) if key in heads else draw.choice(["a made-up value", None, "", 5])
    if draw.random() < 0.3:
        made["kept"] = "é"
    return made


@answers("internal/vault/migrate", "purged", count=600)
def purged(draw, count):
    from src.vault.migrate import _purged

    for _ in range(count):
        before = _tree(draw, ())
        after = copy.deepcopy(before)
        yield {"before": before, "found": _purged(after), "after": after}


@answers("internal/vault/migrate", "needed", count=8)
def needed(draw, count):
    from src.vault.migrate import _needed

    class Config:
        def __init__(self, environment):
            self.environment = environment

        def get_config_value(self, path, default=None):
            return self.environment if path == "saxo_auth.env" else default

    for place in range(count):
        environment = ["live", "simulation", "other", ""][place % 4]
        yield {"environment": environment, "names": _needed(Config(environment))}


@answers("internal/admin/saxologin", "typed", count=1500)
def typed(draw, count):
    from src.saxo_authen.cli import code_and_state

    pieces = ["http", "https://", "wata.example", "/api/saxo/callback", "?", "&", "=", "code", "state", "abc", "%2D", "%", "%zz", "%C3%A9",
              "+", "#", " ", "\t", "\n", ";", "é", ":", "//"]
    for _ in range(count):
        text = "".join(draw.choice(pieces) for _ in range(draw.randrange(0, 14)))
        if draw.random() < 0.5:
            text = draw.choice(["", " ", "https://wata.example/c", "http", "?"]) + draw.choice(["?", "&"]) + "&".join(
                draw.choice(["code", "state", "other"]) + draw.choice(["=", "", "=="]) + draw.choice(["", "v1", "v+2", "%20x", "é"])
                for _ in range(draw.randrange(1, 4)))
        try:
            code, state = code_and_state(text)
        except ValueError:
            continue  # an address urlsplit refuses: nothing a browser sends back
        yield {"typed": text, "code": code, "state": state}


@answers("internal/admin/console", "int", count=800)
def whole(draw, count):
    pieces = ["1", "2", "0", "_", "+", "-", " ", "\n", "\xa0", "x", ".", "e", "\x1c"]
    for _ in range(count):
        text = "".join(draw.choice(pieces) for _ in range(draw.randrange(0, 6)))
        try:
            yield {"text": text, "value": int(text)}
        except ValueError:
            yield {"text": text, "value": None}


def _entry(draw, ids):
    good = {"id": draw.choice(ids), "name": draw.choice(["claude", "a-1", "claude"]), "sha256": "a" * 64, "created_at": "2026-01-02T03:04:05Z",
            "expires_at": "2026-02-02T03:04:05Z", "revoked_at": draw.choice([None, "2026-01-03T00:00:00Z"])}
    bad = {"id": ["0123", "0123ABCD", 1, None], "name": ["", "A", "-a", "a" * 41, "a" * 40, 1, None, "a b"],
           "sha256": ["a" * 63, "A" * 64, None, 3], "created_at": ["", "2026-13-01T00:00:00Z", None, 5, "2026-01-02 03:04:05"],
           "expires_at": ["x", None], "revoked_at": ["x", 0, ""]}
    if draw.random() < 0.6:
        key = draw.choice(list(bad))
        if draw.random() < 0.15:
            del good[key]
        else:
            good[key] = draw.choice(bad[key])
    if draw.random() < 0.1:
        good["more"] = 1
    return good


@answers("internal/admin/mcptokens", "former", count=500)
def former(draw, count):
    from src.admin.mcp_server.tokens import _checked

    for _ in range(count):
        ids = ["0123abcd", "89abcdef", "00000000", "ffffffff"]
        record = {"format": draw.choice([1, 1, 1, 1, True, 2, "1", None]),
                  "tokens": [_entry(draw, ids) for _ in range(draw.randrange(0, 3))]}
        if draw.random() < 0.08:
            record = draw.choice([[], None, {"format": 1}, {"format": 1, "tokens": {}}, {"format": 1, "tokens": [1]}, {"tokens": []}])
        try:
            yield {"record": record, "taken": _checked(record), "refused": None}
        except ValueError as e:
            yield {"record": record, "taken": None, "refused": str(e)}
