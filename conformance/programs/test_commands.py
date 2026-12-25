"""
The commands the operator types on the server, each by the Python (``python -m src.…``) and by the Go (``watactl``), whatever
--runtime says: a server made up, the same folder and the same database made for each in turn. Compared: the words, the exit
code, the files with their modes, and the rows, each opened with its reader's private key. The moments and what is drawn at
random (tokens, states, hashes) are told apart by their places.

Python's names of the command in its usage differ between versions, and the database's own errors are each driver's: neither is
compared here, nor the traceback a command ends with where the Go says one line.
"""

import asyncio
import base64
import json
import os
import re
import select
import shutil
import signal
import stat
import subprocess
import sys
import termios
import time
import uuid

import pytest

from conformance.harness import ROOT
from conformance.here import held_here
from conformance.words import of_the_image

DSN = os.environ.get("WATA_TEST_POSTGRES_DSN", "")
pytestmark = pytest.mark.skipif(not DSN, reason="WATA_TEST_POSTGRES_DSN names no database that can be thrown away")

PYTHON = {"web-token": "src.web_server.cli", "saxo-login": "src.saxo_authen.cli", "admin": "src.admin.cli", "vault": "src.vault"}
# What the Python calls itself in what it says, for what the Go does: until its 3.14, by the name of its file.
NAMED = [("cli.py", "watactl admin"), *((f"python -m {module}", f"watactl {name}") for name, module in PYTHON.items())]

APP_KEY, APP_SECRET = "appkey0123456789abcdef", "appsecret0123456789abcdef"
CHAT, BOT = "-100200300400", "123456789:" + "b" * 35
OLD_WEBHOOK = "old-webhook-token-0123456789abcdef"


@pytest.fixture(scope="module")
def watactl(tmp_path_factory) -> str:
    folder = tmp_path_factory.mktemp("watactl")
    subprocess.run(["go", "build", "-buildvcs=false", "-tags", "conformance", "-o", f"{folder}/", "./cmd/watactl"], cwd=ROOT, check=True)
    return str(folder / "watactl")


def sql(statement: str, *values, schema: str = "public") -> list:
    import asyncpg

    async def ask():
        connection = await asyncpg.connect(DSN, server_settings={"search_path": schema})
        try:
            return await connection.fetch(statement, *values)
        finally:
            await connection.close()

    return asyncio.run(ask())


class Server:
    """A server made up in one folder, with a database of its own."""

    def __init__(self, folder: str, schema: str):
        self.folder, self.schema = folder, schema
        self.config_path = f"{folder}/etc/config.json"

    def make(self, *, keys: bool = True, saxo_file: bool = True, web_file: bool = True, changes: dict | None = None) -> None:
        from src.vault import keys as vault_keys

        shutil.rmtree(self.folder, ignore_errors=True)
        sql(f'DROP SCHEMA IF EXISTS "{self.schema}" CASCADE')
        sql(f'CREATE SCHEMA "{self.schema}"')
        for path in ("etc", "var/log", "var/lib/saxo_auth", "var/lib/web", "var/lib/admin", "keys"):
            os.makedirs(f"{self.folder}/{path}")
        if keys:
            vault_keys.generate(f"{self.folder}/keys")
        for role in vault_keys.ROLES:
            own = f"{self.folder}/as/{role}"
            os.makedirs(own)
            os.symlink(f"{self.folder}/keys/{role}", f"{own}/own")
            os.symlink(f"{self.folder}/keys/public", f"{own}/public")
        with open(os.path.join(ROOT, "etc", "config_example.json"), encoding="utf-8") as example:
            config = self._here(json.load(example))
        config["postgresql"]["dsn"] = f"{DSN}{'&' if '?' in DSN else '?'}search_path={self.schema}"
        config["authentication"]["persistant"]["token_path"] = f"{self.folder}/var/lib/saxo_auth/token.json"
        config["webserver"] = {"persistant": {"token_path": f"{self.folder}/var/lib/web/token.json"}, "app_secret": "a made-up secret of the web server"}
        config["telegram"] = {"bot_token": BOT, "chat_id": CHAT}
        app = config["authentication"]["saxo"]["app_config_object"]
        app["AppKey"], app["AppSecret"], app["RedirectUrls"] = APP_KEY, APP_SECRET, ["https://wata.example/api/saxo/callback"]
        config["admin"]["persistant"] = {name: f"{self.folder}/var/lib/admin/{file}" for name, file in (
            ("credentials_path", "credentials.json"), ("mcp_tokens_path", "mcp_tokens.json"))}
        for path, value in (changes or {}).items():
            *sections, key = path.split(".")
            section = config
            for name in sections:
                section = section.setdefault(name, {})
            section[key] = value
        self.write("etc/config.json", json.dumps(config, indent=2))
        self.write("wata.env", "# made up\nexport CAPITAL_API_KEY = 'capital-key-0123456789'\nCAPITAL_IDENTIFIER=someone@example.test\n"
                               "CAPITAL_PASSWORD=\"a made-up password\"\nWATA_HEARTBEAT_URL=https://beat.example/ping/0123456789\nnothing\n")
        if web_file:
            self.encrypted("var/lib/web/token.json", "var/lib/web/.webserver_key_salt", "a made-up secret of the web server", OLD_WEBHOOK)
        if saxo_file:
            self.encrypted("var/lib/saxo_auth/token.json", "var/lib/saxo_auth/.key_salt", APP_SECRET, json.dumps({
                "access_token": "made-up-access-0123456789", "refresh_token": "made-up-refresh-0123456789",
                "expires_in": 1200, "refresh_token_expires_in": 3600, "date_saved": "2026-12-01T10:00:00+00:00", "note": "é"}))

    def _here(self, value):
        if isinstance(value, dict):
            return {key: self._here(item) for key, item in value.items()}
        if isinstance(value, list):
            return [self._here(item) for item in value]
        return value.replace("/app/", f"{self.folder}/") if isinstance(value, str) and value.startswith("/app/") else value

    def write(self, path: str, text: str) -> None:
        with open(f"{self.folder}/{path}", "w", encoding="utf-8") as written:
            written.write(text)

    def cipher(self, salt_path: str, secret: str):
        from cryptography.fernet import Fernet
        from cryptography.hazmat.primitives import hashes
        from cryptography.hazmat.primitives.kdf.pbkdf2 import PBKDF2HMAC

        with open(f"{self.folder}/{salt_path}", "rb") as salt:
            key = PBKDF2HMAC(algorithm=hashes.SHA256(), length=32, salt=salt.read(), iterations=100000).derive(secret.encode())
        return Fernet(base64.urlsafe_b64encode(key))

    def encrypted(self, path: str, salt_path: str, secret: str, text: str) -> None:
        with open(f"{self.folder}/{salt_path}", "wb") as salt:
            salt.write(b"s" * 16)
        with open(f"{self.folder}/{path}", "wb") as written:
            written.write(self.cipher(salt_path, secret).encrypt(text.encode()))

    def environment(self, role: str) -> dict:
        around = {
            "PATH": os.environ["PATH"], "HOME": self.folder, "TZ": "UTC", "PYTHONPATH": f"{ROOT}:{ROOT}/src",
            "PYTHONDONTWRITEBYTECODE": "1", "PYTHONUNBUFFERED": "1", "COLUMNS": "80", "WATA_APP_ROLE": role,
            "WATA_CONFIG_PATH": self.config_path, "WATA_KEYS_DIR": f"{self.folder}/as/{role}", "WATA_ENV_FILE": f"{self.folder}/wata.env",
        }
        if "LD_LIBRARY_PATH" in os.environ:
            around["LD_LIBRARY_PATH"] = os.environ["LD_LIBRARY_PATH"]
        return around

    def files(self) -> dict:
        """Every file under etc and var/lib, and of the keys, with its mode."""
        found = {}
        for top in ("etc", "var/lib", "keys"):
            for folder, _, names in os.walk(f"{self.folder}/{top}"):
                for name in names:
                    path = os.path.join(folder, name)
                    with open(path, "rb") as file:
                        found[path.removeprefix(self.folder + "/")] = (stat.S_IMODE(os.stat(path).st_mode), file.read())
        return found

    def rows(self, table: str, order: str) -> list[dict]:
        if not sql("SELECT to_regclass($1) IS NOT NULL", table, schema=self.schema)[0][0]:
            return []
        return [dict(row) for row in sql(f"SELECT * FROM {table} ORDER BY {order}", schema=self.schema)]

    def opened(self, name: str, envelope: str) -> dict:
        """What a sealed envelope holds, as each of its readers opens it."""
        from src.vault import keys, sealed

        envelope, seen = json.loads(envelope), []
        for role in keys.ROLES:
            try:
                seen.append(sealed.open_sealed(name, envelope, role, keys.private_key(f"{self.folder}/as/{role}")))
            except sealed.SealError:
                pass
        assert seen and all(one == seen[0] for one in seen), name
        return seen[0]


@pytest.fixture
def server(tmp_path) -> Server:
    made = Server(str(tmp_path / "server"), f"wata_commands_{uuid.uuid4().hex[:12]}")
    yield made
    sql(f'DROP SCHEMA IF EXISTS "{made.schema}" CASCADE')


def command(language: str, watactl: str, words: list[str]) -> list[str]:
    if language == "go":
        return held_here([watactl, *words])
    return held_here([sys.executable, "-m", PYTHON[words[0]], *words[1:]])


def said(text: str) -> str:
    """Words with what differs from one run to the next, or from one version of Python to another, told by its place."""
    lines = [line for line in text.split("\n") if not re.search(r"GetPassWarning|fallback_getpass|Password input may be echoed", line)]
    text = "\n".join(lines)
    for pythons, own in NAMED:
        text = text.replace(pythons, own)
    for pattern, place in (
        # A test's build asks a stand-in that is nowhere, in the place of Saxo's page.
        (r"https?://[^\s]*/authorize\?", "<saxo>/authorize?"),
        (r"\d{4}-\d\d-\d\d \d\d:\d\d:\d\d,\d{3}", "<now>"), (r"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ", "<instant>"),
        (r"wata_mcp_[0-9a-f]{8}_[A-Za-z0-9_-]{43}", "<token>"), (r"\b[0-9a-f]{8}\b", "<id>"), (r"state=[A-Za-z0-9_-]{32}", "state=<state>"),
        (r"(Token: |token: |Key:     |secret=)[A-Za-z0-9_-]+", r"\1<secret>"),
    ):
        text = re.sub(pattern, place, text)
    return text


def run(server: Server, language: str, watactl: str, role: str, words: list[str], typed: str = "") -> tuple:
    ran = subprocess.run(command(language, watactl, words), cwd=ROOT, env=server.environment(role), input=typed, capture_output=True,
                         text=True, timeout=60, start_new_session=True)  # no terminal: what is typed is the input
    return ran.returncode, of_the_image(said(ran.stdout)), of_the_image(said(ran.stderr)), ran.stdout


def both(server: Server, watactl: str, scenario, **made) -> None:
    """The scenario run in each language on the server made anew, what it gives compared."""
    seen = {}
    for language in ("python", "go"):
        server.make(**made)
        seen[language] = scenario(language)
    assert len(seen["python"]) == len(seen["go"])
    for place, (python, go) in enumerate(zip(seen["python"], seen["go"])):
        assert go == python, f"step {place}"


def test_keys(server, watactl):
    def scenario(language):
        root = f"{server.folder}/made"
        first = run(server, language, watactl, "admin", ["vault", "keygen", "--root", root])
        modes = sorted((path.removeprefix(root), stat.S_IMODE(os.stat(path).st_mode))
                       for folder, names, files in os.walk(root) for path in [folder, *(os.path.join(folder, name) for name in files)])
        again = run(server, language, watactl, "admin", ["vault", "keygen", f"--root={root}"])
        wrong = run(server, language, watactl, "admin", ["vault", "another"])
        nothing = run(server, language, watactl, "admin", ["vault"])
        return [first[:3], modes, again[:3], wrong[0], wrong[2].split("error: ")[1], nothing[2].split("error: ")[1]]

    both(server, watactl, scenario)


def test_the_purge_asks_for_the_login_of_the_lines_it_says_to_delete(server, watactl):
    """Python goes on without a row for Capital.com's login, which the lines of .env alone hold then (docs/go-port/README.md)."""
    def scenario(language):
        assert run(server, language, watactl, "admin", ["vault", "migrate"])[0] == 0
        sql("DELETE FROM credential WHERE name = 'capital.login'", schema=server.schema)
        code, told, refused, _ = run(server, language, watactl, "admin", ["vault", "migrate", "--purge-old"])
        if language == "go":
            assert code == 1 and told.startswith("Not purged: capital.login not in PostgreSQL yet."), (code, told, refused)
        else:
            assert code == 0 and "CAPITAL_API_KEY" in told, (code, told, refused)
        return []

    both(server, watactl, scenario)


def test_migrate_then_purge_then_export(server, watactl):
    def shown(files):
        kept = {path: entry for path, entry in files.items() if not path.startswith("keys/") and not path.endswith(".lock")}
        return {path: (mode, content.decode() if path.startswith("etc/") else "<bytes>") for path, (mode, content) in kept.items()}

    def rows():
        credentials = [(row["name"], sorted(row["readers"]), row["set_by"], row["fingerprint"] if row["name"] != "internal.token" else "",
                        json.loads(row["public"]), None if row["name"] == "internal.token" else server.opened(row["name"], row["sealed"]))
                       for row in server.rows("credential", "name")]
        tokens = [(row["environment"], row["generation"], row["saved_by"], row["access_expires_at"], row["refresh_expires_at"],
                   server.opened(f"saxo.{row['environment']}.tokens", row["sealed"])) for row in server.rows("saxo_token", "environment")]
        return credentials, tokens

    def scenario(language):
        vault = lambda role, *words: run(server, language, watactl, role, ["vault", *words])[:3]  # noqa: E731
        steps = [vault("admin", "migrate", "--purge-old")[:2], vault("admin", "migrate", "--dry-run"), shown(server.files()), rows(),
                 vault("admin", "migrate"), rows(), shown(server.files()), vault("admin", "migrate"), rows()]
        server.write("etc/config.json.bak-20261201", open(server.config_path, encoding="utf-8").read())
        server.write("etc/.config.candidate-abc", "{")
        os.chmod(server.config_path, 0o600)
        steps += [vault("admin", "migrate", "--purge-old"), shown(server.files()), vault("trader", "export-saxo")]
        data = server.cipher("var/lib/saxo_auth/.key_salt", APP_SECRET).decrypt(server.files()["var/lib/saxo_auth/token.json"][1])
        written, salt = shown(server.files()), "var/lib/saxo_auth/.key_salt"
        assert (written.pop(salt)[0] == 0o600) == (language == "go")  # Python's may be read by all
        steps += [data, written, vault("trader", "export-saxo")[:2]]  # config.json holds no app secret any more
        sql("DELETE FROM saxo_token", schema=server.schema)
        os.remove(f"{server.folder}/var/lib/saxo_auth/token.json")
        steps.append(vault("trader", "export-saxo"))
        return steps

    both(server, watactl, scenario)


def test_migrate_of_what_cannot_be_moved(server, watactl):
    def scenario(language):
        os.remove(f"{server.folder}/var/lib/saxo_auth/.key_salt")
        server.write("var/lib/web/token.json", "not a token file")
        first = run(server, language, watactl, "admin", ["vault", "migrate"])[:3]
        return [first, [row["name"] for row in server.rows("credential", "name")], sorted(server.files())]

    both(server, watactl, scenario, changes={"telegram.chat_id": "x"})


def test_migrate_without_keys(server, watactl):
    def scenario(language):
        return [run(server, language, watactl, "admin", ["vault", "migrate"])[:3], run(server, language, watactl, "admin", ["vault", "migrate", "--dry-run"])[:3]]

    both(server, watactl, scenario, keys=False)


@pytest.mark.parametrize("keys", [True, False])
def test_web_token(server, watactl, keys):
    def scenario(language):
        ask = lambda *words: run(server, language, watactl, "web_server", ["web-token", *words])  # noqa: E731
        steps = [ask()[:3], ask("--display")[:3]]
        made = ask("--new")
        token = re.search(r"Token: (\S+)", made[3])[1]
        steps += [made[:3], ask()[3].count(token)]
        if keys:
            row = server.rows("credential", "name")[0]
            held = server.opened(row["name"], row["sealed"])
            steps += [row["name"], row["set_by"], held["token"] == token, held["previous"], sorted(held), row["fingerprint"] == token[-4:]]
        else:
            mode, content = server.files()["var/lib/web/token.json"]
            steps += [mode, server.cipher("var/lib/web/.webserver_key_salt", "a made-up secret of the web server").decrypt(content).decode() == token]
        log = open(f"{server.folder}/var/log/wata-api/wata-api.log", encoding="utf-8").read()
        lines = [line.split(" - ", 1)[1] for line in log.split("\n") if " - " in line]
        running = [line for line in lines if line.endswith("WATA Web-server API is running")]
        assert bool(running) == (language == "python")  # which writes it of a command
        steps.append([line for line in lines if line not in running])
        steps.append(ask("--what")[0])
        return steps

    both(server, watactl, scenario, keys=keys)


def test_web_token_none_to_show(server, watactl):
    def scenario(language):
        return [run(server, language, watactl, "web_server", ["web-token"])[:3], sorted(server.files())]

    both(server, watactl, scenario, web_file=False, saxo_file=False)


def test_saxo_login_in_a_file(server, watactl):
    def scenario(language):
        ask = lambda typed: run(server, language, watactl, "trader", ["saxo-login"], typed)[:3]  # noqa: E731
        steps = [ask("a-made-up-code\n"), server.files()["var/lib/saxo_auth/saxo_auth_code.txt"], ask("\n"), ask("")]
        return steps

    both(server, watactl, scenario)


@pytest.mark.parametrize("answer", [
    "a-made-up-code", "https://wata.example/api/saxo/callback?code=a-made-up-code&state={state}",
    "  https://wata.example/api/saxo/callback?state={state}&code=a%2Dmade+up#x  ", "?code=c&state=unknown", "?state={state}",
    "two words", "",
])
def test_saxo_login_handed_over(server, watactl, answer):
    def scenario(language):
        process = subprocess.Popen(command(language, watactl, ["saxo-login"]), cwd=ROOT, env=server.environment("trader"), text=True,
                                   stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, start_new_session=True)
        try:
            opening = ""
            while "Then paste" not in opening:
                line = process.stdout.readline()
                assert line, opening + process.stderr.read()
                opening += line
            state = re.search(r"state=([A-Za-z0-9_-]+)", opening)[1]
            out, wrong = process.communicate(answer.format(state=state) + "\n", timeout=60)
        finally:
            process.kill()
        codes = [(row["environment"], row["submitted_by"], None if row["sealed"] is None else server.opened(f"saxo.{row['environment']}.code", row["sealed"]),
                  row["state_sha256"] is None) for row in server.rows("saxo_auth_code", "environment")]
        return [said(opening), process.returncode, said(out), said(wrong), codes]

    both(server, watactl, scenario, saxo_file=False)


def test_saxo_login_refused(server, watactl):
    def scenario(language):
        return [run(server, language, watactl, "trader", ["saxo-login"])[:3]]

    both(server, watactl, scenario, saxo_file=False, changes={"authentication.saxo.app_config_object": {}})
    both(server, watactl, scenario, saxo_file=False, keys=False)


def test_password_and_second_factor(server, watactl):
    def scenario(language):
        from src.admin.auth import CredentialStore

        path = f"{server.folder}/var/lib/admin/credentials.json"
        ask = lambda *words, typed="": run(server, language, watactl, "admin", ["admin", *words], typed)[:3]  # noqa: E731
        steps = [ask(), ask("--enable-totp"), ask("--disable-totp"), ask("--set-password", typed="one made-up password\nanother made-up one\n"),
                 ask("--set-password", typed="short\nshort\n"), ask("--set-password", typed="one made-up password\none made-up password\n"),
                 CredentialStore(path).verify("one made-up password"), stat.S_IMODE(os.stat(path).st_mode), ask(), ask("--enable-totp"), ask(),
                 sorted(json.load(open(path))), ask("--disable-totp"), sorted(json.load(open(path))), ask("--days", "x"), ask("--mcp-token")]
        return [step if not isinstance(step, tuple) or step[0] != 2 else (2, step[2].split("error: ")[1]) for step in steps]

    both(server, watactl, scenario)


def test_mcp_tokens(server, watactl):
    def scenario(language):
        ask = lambda *words: run(server, language, watactl, "admin", ["admin", "--mcp-token", *words])[:3]  # noqa: E731
        former = {"format": 1, "tokens": [{"id": "0123abcd", "name": "former", "sha256": "a" * 64, "created_at": "2026-01-02T03:04:05Z",
                                           "expires_at": "2026-02-02T03:04:05Z", "revoked_at": None}]}
        server.write("var/lib/admin/mcp_tokens.json", json.dumps(former))
        steps = [ask("list"), sorted(path for path in server.files() if "mcp" in path), ask("create", "claude-mac"), ask("create", "claude-mac"),
                 ask("create", "Claude"), ask("create", "other", "--days", "366"), ask("create", "other", "--days=1_0"), ask("create"), ask("what"),
                 ask("list"), ask("revoke", "claude-mac"), ask("revoke", "claude-mac"), ask("list")]
        rows = [(row["name"], len(row["sha256"]), (row["expires_at"] - row["created_at"]).days, row["revoked_at"] is None)
                for row in server.rows("mcp_token", "created_at")]
        with open(f"{server.folder}/var/log/wata-admin/audit.jsonl", encoding="utf-8") as audit:
            steps.append([said(json.dumps({**json.loads(line), "at": ""})) for line in audit])
        return [*steps, rows]

    both(server, watactl, scenario, changes={"logging.persistant.log_path": f"{server.folder}/var/log"})


def on_a_terminal(server: Server, language: str, watactl: str, keys: list[bytes]) -> tuple:
    """The password asked on a terminal of its own, each of ``keys`` typed once it is asked for: the exit code, what the
    terminal showed, and whether what is typed is shown again afterwards."""
    main, other = os.openpty()

    def on_it() -> None:
        signal.signal(signal.SIGINT, signal.SIG_DFL)  # a shell turns it off for what it starts in the background, these tests say
        os.login_tty(0)

    process = subprocess.Popen(command(language, watactl, ["admin", "--set-password"]), cwd=ROOT, env=server.environment("admin"),
                               stdin=other, stdout=other, stderr=other, preexec_fn=on_it, close_fds=True)
    shown, asked = b"", 0

    def read(until: float) -> bytes:
        return os.read(main, 4096) if select.select([main], [], [], until)[0] else b""

    try:
        ends = time.monotonic() + 30
        while time.monotonic() < ends and process.poll() is None:
            shown += read(0.05)
            # Asked, and the echo off: what is typed before is thrown away.
            if asked < len(keys) and shown.count(b"will not be shown") + shown.count(b"Repeat the password") > asked \
                    and not termios.tcgetattr(main)[3] & termios.ECHO:
                os.write(main, keys[asked])
                asked += 1
        process.wait(timeout=60)
        while chunk := read(0.2):
            shown += chunk
        echoes = bool(termios.tcgetattr(main)[3] & termios.ECHO)
    finally:
        process.kill()
        os.close(main)
        os.close(other)
    return process.returncode, said(shown.decode().replace("\r\n", "\n")), echoes


@pytest.mark.parametrize("keys", [[b"one made-up password\n", b"one made-up password\n"], [b"one made-up password\n", b"\x03"], [b"\x04"]])
def test_password_typed_on_a_terminal(server, watactl, keys):
    def scenario(language):
        ran = on_a_terminal(server, language, watactl, keys)
        assert "made-up password" not in ran[1] and ran[2], ran
        return [ran, sorted(server.files())]

    both(server, watactl, scenario)
