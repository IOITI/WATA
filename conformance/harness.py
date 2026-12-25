"""
A made-up WATA server for one group of tests: its configuration, its keys, its folders and its tables, on which any
service is run as a process, in Python or in Go, and looked at from outside.
"""

import asyncio
import contextlib
import copy
import dataclasses
import json
import os
import re
import signal
import socket
import subprocess
import sys
import time
import urllib.parse
import uuid

import httpx

from conformance.fakes.relay import Relay
from conformance.here import held_here

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
# The entry of each role in each language: what src/start_python_script.sh starts.
PYTHON = {
    "web_server": "src/web_server/__init__.py",
    "telegram": "src/mq_telegram/__init__.py",
    "scheduler": "src/scheduler/__init__.py",
    "watchlist_manager": "src/watchlist_manager/__init__.py",
    "service_control": "src/service_control/__init__.py",
    "price_recorder": "src/price_recorder/__init__.py",
    "capital_feed": "src/capital_feed/__init__.py",
    "ta_engine": "src/ta_engine/__init__.py",
    "trader": "src/trader/__init__.py",
    "position_monitor": "src/position_monitor/__init__.py",
    "admin": "src/admin/__init__.py",
    # No service, but what the services ask of Saxo, one thing at a time.
    "saxo": "conformance/drivers/saxo.py",
}


# The name of a role's log, where it is not that of its Go program.
LOGS = {"web_server": "wata-api", "trader": "wata-trader-async"}
# Those who write in a Python service's log beside it: its clients of RabbitMQ.
BESIDE = ("pika", "aio_pika", "aiormq")


def go_program(role: str) -> str:
    return "wata-" + role.replace("_", "-")


@dataclasses.dataclass(frozen=True)
class Runtime:
    """The language the services are run in, and where the Go programs were built."""

    name: str
    programs: str = ""

    def has(self, role: str) -> bool:
        return self.name == "python" or os.path.exists(os.path.join(self.programs, go_program(role)))

    def command(self, role: str, port: int) -> list[str]:
        if self.name == "python":
            return [sys.executable, "-u", "-m", "conformance.run_python", os.path.join(ROOT, PYTHON[role]), str(port)]
        if self.name == "front":  # the Go console in front of the Python one, which it starts (WATA_TEST_ADMIN_PYTHON)
            return [os.path.join(self.programs, go_program(role)), "-both", "-listen", f"127.0.0.1:{port}"]
        return [os.path.join(self.programs, go_program(role)), "-listen", f"127.0.0.1:{port}"]


def free_port() -> int:
    with socket.socket() as found:
        found.bind(("127.0.0.1", 0))
        return found.getsockname()[1]


# What a wait may look shorter by to the one that is asked: the request before it was some time on its way.
HAIR = 0.02
# A connection for each request. Python's server closes the one it answered an error of its own on, and a client that asks on
# with it is cut off, by a hair.
ONE_EACH = httpx.Limits(max_keepalive_connections=0)


def until(true, seconds: float = 30.0, every: float = 0.02):
    """What ``true()`` gives once it is something; an AssertionError when it never is: long after, on a machine at work."""
    end = time.monotonic() + seconds
    while True:
        found = true()
        if found:
            return found
        assert time.monotonic() < end, f"still not so after {seconds} s"
        time.sleep(every)


class Service:
    """A service, about to be started: ``config`` and ``log`` are the paths of its configuration and of its log."""

    process: subprocess.Popen

    def __init__(self, role: str, port: int, config: str, log: str, output: str):
        self.role, self.port, self.config, self._log, self._output = role, port, config, log, output
        self._before = os.path.getsize(log) if os.path.exists(log) else 0  # what others wrote there

    @property
    def url(self) -> str:
        return f"http://127.0.0.1:{self.port}"

    def output(self) -> str:
        """What it wrote on its standard output and error: what ``docker logs`` shows."""
        with open(self._output, encoding="utf-8", errors="replace") as output:
            return output.read()

    @property
    def log(self) -> str:
        """What it wrote in its log: what the admin's pages, the health and a deploy read."""
        if not os.path.exists(self._log):
            return ""
        with open(self._log, "rb") as log:
            log.seek(self._before)
            return log.read().decode(errors="replace")

    def written(self) -> list[tuple[str, str, str]]:
        """Each line of it: the second it was written at, its level, and ``logger: words``; the first line of what has several."""
        found = re.findall(r"^(\d{4}-\d\d-\d\d \d\d:\d\d:\d\d),\d{3} - (\w+) - ([\w.]+) - (.*)$", self.log, re.MULTILINE)
        return [(moment, level, f"{name}: {words}") for moment, level, name, words in found if name.partition(".")[0] not in BESIDE]

    def lines(self, *levels: str) -> list[str]:
        """Those of these levels."""
        return [line for _, level, line in self.written() if level in levels]

    def says(self, words: str, seconds: float = 20) -> None:
        """Once its log holds these words."""
        def said():
            ended = self.process.poll() is not None
            if words in self.log:
                return True
            assert not ended, f"{self.role} ended ({self.process.returncode}):\n{self.output()[-4000:]}"

        until(said, seconds)

    def listening(self) -> "Service":
        """Once it answers on its port."""
        def answers():
            assert self.process.poll() is None, f"{self.role} ended ({self.process.returncode}):\n{self.output()[-4000:]}"
            with socket.socket() as reached:
                reached.settimeout(1)
                return reached.connect_ex(("127.0.0.1", self.port)) == 0

        until(answers, 30)
        return self

    def stop(self, seconds: float = 30) -> tuple[int, float]:
        """Docker's stop: SIGTERM. Its exit code, and how long it took."""
        asked = time.monotonic()
        if self.process.poll() is None:
            self.process.send_signal(signal.SIGTERM)
        try:
            return self.process.wait(seconds), time.monotonic() - asked
        except subprocess.TimeoutExpired:
            self.process.kill()
            self.process.wait()
            raise AssertionError(f"{self.role} was still there {seconds} s after its stop:\n{self.output()[-2000:]}") from None


class Place:
    """The server: ``folder`` stands for /app, ``schema`` for its database."""

    def __init__(self, runtime: Runtime, folder: str, postgres: str, rabbitmq: str = ""):
        from src.vault import keys

        self.runtime, self.folder, self._postgres = runtime, str(folder), postgres
        self.schema = f"wata_conformance_{uuid.uuid4().hex[:12]}"
        self.services: list[Service] = []
        self.keys = os.path.join(self.folder, "keys")
        keys.generate(self.keys)
        for path in ("etc", "var/log", "var/lib"):
            os.makedirs(os.path.join(self.folder, path))
        with open(os.path.join(ROOT, "etc", "config_example.json"), encoding="utf-8") as example:
            self.config = self._here(json.load(example))
        # A statement asked a sixth time may be planned otherwise, and rows asked in no order then come in another.
        self.config["postgresql"]["dsn"] = f"{postgres}{'&' if '?' in postgres else '?'}search_path={self.schema}&plan_cache_mode=force_custom_plan"
        if rabbitmq:
            login, _, host = rabbitmq.rpartition("@")
            user, _, password = login.partition(":")
            self.config["rabbitmq"] = {"hostname": host, "authentication": {"username": user, "password": password}}
        self.sql(f'CREATE SCHEMA "{self.schema}"')

    def _here(self, value):
        """The example's paths, in this folder."""
        if isinstance(value, dict):
            return {key: self._here(item) for key, item in value.items()}
        if isinstance(value, list):
            return [self._here(item) for item in value]
        return value.replace("/app/", f"{self.folder}/") if isinstance(value, str) and value.startswith("/app/") else value

    def configured(self, changes: dict) -> dict:
        """
        The configuration with ``changes`` by dotted path, as a whole; a rule by its type, one that the example has not
        as well: ``trade.rules.market_hours.trading_start_hour``.
        """
        config = copy.deepcopy(self.config)
        rules = {rule["rule_type"]: rule["rule_config"] for rule in config["trade"]["rules"]}
        known = set(rules)
        for path, value in changes.items():
            *sections, key = path.split(".")
            section = config
            if sections[:2] == ["trade", "rules"]:
                section, sections = rules, sections[2:]
            for name in sections:
                section = section.setdefault(name, {})
            section[key] = value
        config["trade"]["rules"] += [{"rule_name": name, "rule_type": name, "rule_config": rule} for name, rule in rules.items() if name not in known]
        return config

    def start(self, role: str, *, changes: dict | None = None, environment: dict | None = None, program: str = "",
              runtime: Runtime | None = None, within: str = ROOT, port: int = 0) -> Service:
        """
        The service, started on the configuration with ``changes``. ``program`` runs another one in its place, with its role
        and its key; ``runtime`` in another language than the others; ``within`` a folder, where it finds what it looks for
        in its image's /app without a setting that names it; ``port`` what it listens on, a free one unless said.
        """
        number, config = len(self.services), self.configured(changes or {})
        config_path = os.path.join(self.folder, "etc", f"config-{number}.json")
        with open(config_path, "w", encoding="utf-8") as written:
            json.dump(config, written, indent=2)
        application = LOGS.get(role, go_program(role))
        log = os.path.join(config["logging"]["persistant"]["log_path"], application, f"{application}.log")
        port, output = port or free_port(), os.path.join(self.folder, f"{role}-{number}.out")
        service = Service(role, port, config_path, log, output)
        own = os.path.join(self.folder, f"keys-{role}-{number}")
        os.makedirs(own)
        os.symlink(os.path.join(self.keys, role), os.path.join(own, "own"))
        os.symlink(os.path.join(self.keys, "public"), os.path.join(own, "public"))
        if (runtime or self.runtime).name == "front" and role == "admin":  # what the front starts behind it
            environment = {"WATA_TEST_ADMIN_PYTHON": "\n".join(Runtime("python").command("admin", "{port}")), **(environment or {})}
        # Its container's environment, and nothing of this process's: no TZ (UTC there), no locale.
        around = {
            "PATH": os.environ["PATH"], "HOME": self.folder, "TZ": "UTC", "PYTHONPATH": ROOT, "PYTHONDONTWRITEBYTECODE": "1",
            "WATA_APP_ROLE": role, "WATA_CONFIG_PATH": config_path, "WATA_KEYS_DIR": own, **(environment or {}),
        }
        # Where CI's Python finds its own library, and where a Go built to be measured says what it ran (GOFLAGS=-cover) or what
        # two of its goroutines touch at once (GOFLAGS=-race).
        around |= {name: os.environ[name] for name in ("LD_LIBRARY_PATH", "GOCOVERDIR", "GORACE") if name in os.environ}
        with open(output, "wb") as written:
            service.process = subprocess.Popen(
                held_here((runtime or self.runtime).command(program or role, port)), cwd=within, env=around, stdin=subprocess.DEVNULL, stdout=written, stderr=subprocess.STDOUT,
            )
        self.services.append(service)
        return service

    def log(self, application: str) -> str:
        """The log file of an application (wata-api, wata-trader...): what the admin's pages read."""
        path = os.path.join(self.folder, "var", "log", application, f"{application}.log")
        with open(path, encoding="utf-8") as log:
            return log.read()

    def seal(self, name: str, value: dict) -> None:
        """A credential, sealed for the services that read it, as the admin writes one."""
        from src.vault import writer

        async def put(connection):
            await writer.put(connection, name, value, by="the tests", keys_dir=self.keys)

        self.on_a_connection(put)

    @contextlib.contextmanager
    def a_way_to_the_database(self):
        """A way that a test may cut, and the database's address by it: ``postgresql.dsn`` for a service that loses it."""
        at = urllib.parse.urlsplit(self._postgres)
        settings = dict(urllib.parse.parse_qsl(at.query))
        host, port = settings.pop("host", None) or at.hostname or "127.0.0.1", int(settings.pop("port", None) or at.port or 5432)
        query = urllib.parse.urlencode({**settings, "search_path": self.schema})
        with Relay(host, port) as way:
            yield way, f"postgresql://{at.netloc.rpartition('@')[0]}@127.0.0.1:{way.port}{at.path}?{query}"

    def tables(self) -> None:
        """Every table of WATA's, as the services make theirs when they start."""
        from src.database import postgres

        async def make(connection):
            for statements in (postgres.SCHEMA_SQL, postgres.PRICE_HISTORY_SCHEMA_SQL, postgres.CAPITAL_SCHEMA_SQL, postgres.TA_SCHEMA_SQL):
                await connection.execute(statements)

        self.on_a_connection(make)

    def sql(self, statement: str, *arguments) -> list[dict]:
        async def ask(connection):
            return [dict(row) for row in await connection.fetch(statement, *arguments)]

        return self.on_a_connection(ask)

    def on_a_connection(self, use):
        import asyncpg

        async def run():
            connection = await asyncpg.connect(self._postgres, server_settings={"search_path": self.schema})
            try:
                return await use(connection)
            finally:
                await connection.close()

        return asyncio.run(asyncio.wait_for(run(), 30))

    def close(self) -> None:
        for service in self.services:
            if service.process.poll() is None:
                if "GOCOVERDIR" in os.environ:  # what it ran is written as it ends by itself
                    with contextlib.suppress(AssertionError):
                        service.stop()
                service.process.kill()
                service.process.wait()
        self.sql(f'DROP SCHEMA "{self.schema}" CASCADE')
