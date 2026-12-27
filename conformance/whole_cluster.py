"""
Whole servers of WATA in one cluster, on the machine that this runs on, which is given away for it: GitHub's. Each is a server as
the operator rents one (its own systemd, Docker, firewall, address and disk), given the release by the operator's own playbook
over ssh. They share a made-up Saxo, which sees all of them, and vote in a made-up bucket or among themselves. Then what may
happen happens: the lead is given, the leader is killed, frozen and woken up, a link is cut, the vote is lost, a next release is
deployed, WATA is stopped by hand, the lead is taken by force, and one server goes on alone. After each story no order was placed
twice nor refused, no login of Saxo's was used twice, and every position is managed.

    python3 conformance/whole_cluster.py package wata_app_v1.3.0.zip
    sudo python3 conformance/whole_cluster.py take-this-machine bucket|servers <the operator's ansible-playbook>

WATA's own programs are built once more for it, on a clock that is led and with an address for Saxo that they may be told
(the tag ``conformance``): the market is open whatever the day. The agent, watadeploy and the install are those that are shipped.
"""

import asyncio
import collections
import contextlib
import dataclasses
import hashlib
import json
import os
import pathlib
import re
import socketserver
import ssl
import subprocess
import sys
import tempfile
import threading
import time
import traceback
from datetime import datetime, timedelta, timezone
from zoneinfo import ZoneInfo

ROOT = pathlib.Path(__file__).resolve().parent.parent
sys.path[:0] = [str(ROOT), str(ROOT / "src")]

from conformance.fakes import saxo as saxos  # noqa: E402
from conformance.fakes.clock import build  # noqa: E402
from conformance.fakes.saxo import KEY, SECRET, Saxo, Turbo  # noqa: E402
from conformance.fakes.scripted import Answer, Asked, Scripted  # noqa: E402
from conformance.whole_deploy import PASSWORDS, opened, packed, rewritten, until  # noqa: E402

BUILT = (ROOT / "VERSION").read_text().strip()
# No release before 1.3.0 is taken by a server of a cluster: until this is one, it is packaged as that one here.
FIRST = max(BUILT, "1.3.0", key=lambda version: [int(part) for part in version.split(".")])
NEXT = re.sub(r"\d+$", lambda patch: str(int(patch[0]) + 1), FIRST)
TRADE = ("web_server", "trader", "position_monitor", "watchlist_manager", "scheduler", "telegram", "admin")

NETWORK, HERE = "172.31.7.0/24", "172.31.7.1"  # this machine, as the servers see it
SAXO_PORT, BUCKET_PORT = 18080, 18443
BUCKET = "bucket.wata.test"
OUTSIDE = ("gateway.saxobank.com", "www.google.com", "one.one.one.one")  # what an agent looks at to know what it reaches: this machine here
TOKEN = "made-up-token-of-the-tests-0123456789abcdefghi"
LONG, SHORT = 211, 212
SERVER = """
FROM ubuntu:24.04
RUN apt-get update && apt-get install --yes --no-install-recommends systemd systemd-sysv dbus openssh-server docker.io docker-compose-v2 \
    docker-buildx ufw iptables iproute2 curl jq zip unzip openssl python3 cron kmod procps sudo ca-certificates && rm -rf /var/lib/apt/lists/*
STOPSIGNAL SIGRTMIN+3
CMD ["/sbin/init"]
"""


# ── The packages ──────────────────────────────────────────────────


def package(built: str) -> None:
    """The release with programs that a test may lead, and a next one, whose web server alone is another."""
    release, held = opened(ROOT / built)
    assert release == BUILT, release
    changed: dict = {"VERSION": FIRST}
    with tempfile.TemporaryDirectory() as aside:
        for role in TRADE:
            program = f"wata-{role.replace('_', '-')}"
            build(str(ROOT), program, aside)
            changed[f"bin/{program}"] = pathlib.Path(aside, program).read_bytes()
    compose = held[f"wata/{release}/deploy/docker-compose.yml"][1].decode()
    changed["deploy/docker-compose.yml"] = rewritten(compose, *(
        (f"      - WATA_APP_ROLE={role}\n",
         f"      - WATA_APP_ROLE={role}\n      - WATA_TEST_CLOCK=/app/var/log/clock\n      - WATA_TEST_SAXO=http://{HERE}:{SAXO_PORT}\n") for role in TRADE))
    made_of = json.loads(held[f"wata/{release}/bin/manifest.json"][1])
    assert "cmd/wata-web-server/main.go" in made_of["files"]
    made_of["files"]["cmd/wata-web-server/main.go"] = "of a rehearsal"
    (ROOT / built).unlink()
    packed(ROOT, FIRST, release, held, changed)
    packed(ROOT, NEXT, release, held, {**changed, "VERSION": NEXT, "bin/manifest.json": json.dumps(made_of)})


# ── What is outside of the servers ────────────────────────────────


def gone(*_) -> None:
    """Whoever asked is gone, which is what these servers do here."""


@dataclasses.dataclass
class Order:
    at: float
    by: str
    side: str
    uic: int
    amount: float


class OneSaxo(Saxo):
    """Saxo, which knows every server by its address."""

    def __init__(self):
        super().__init__([Turbo(LONG, "Long", 23000, 5.00, 5.02, underlying=1909050), Turbo(SHORT, "Short", 26000, 5.00, 5.02, underlying=1909050)], port=SAXO_PORT)
        self._server.handle_error = gone
        self.orders: list[Order] = []
        self.refused: list[tuple] = []  # by which address, the order, and why: a second sale of a position is one
        self.used_twice: list[str] = []

    def _fill(self, number, order):
        super()._fill(number, order)
        self.orders.append(Order(time.monotonic(), self._from, order["BuySell"], order["Uic"], order["Amount"]))

    def _order(self, request):
        self._from = request.by[0]  # under the lock of the whole answer
        answer = super()._order(request)
        if answer.status != 200:
            self.refused.append((self._from, request.json, answer.body or answer.status))
        return answer

    def _log_in(self, form):
        answer = super()._log_in(form)
        if answer.status == 400:
            self.used_twice.append(form.get("refresh_token") or form.get("code", ""))
        return answer


class OneBucket(Scripted):
    """A bucket that speaks as much of S3 as the vote asks: a file is replaced when it is still the one that was read."""

    def __init__(self, certificate: str, key: str):
        super().__init__(self._in_turn, port=BUCKET_PORT)
        self.files: dict[str, tuple[str, bytes]] = {}
        self._one = threading.Lock()
        self._server.handle_error = gone
        context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        context.load_cert_chain(certificate, key)
        self._server.socket = context.wrap_socket(self._server.socket, server_side=True, do_handshake_on_connect=False)

    def _in_turn(self, request: Asked) -> Answer:
        with self._one:  # what is read is what is replaced
            return self._kept(request)

    def _kept(self, request: Asked) -> Answer:
        assert "AWS4-HMAC-SHA256" in request.headers.get("authorization", "")
        name = request.path.partition("?")[0]
        there = self.files.get(name)
        if request.method == "GET":
            if there is None:
                return Answer(404, "<Error><Code>NoSuchKey</Code></Error>", headers={"Content-Type": "application/xml"})
            return Answer(200, there[1].decode(), headers={"ETag": there[0]})
        if request.method == "DELETE":
            self.files.pop(name, None)
            return Answer(204)
        if (request.headers.get("if-none-match") == "*" and there) or ("if-match" in request.headers and (there or ("",))[0] != request.headers["if-match"]):
            return Answer(412, "<Error><Code>PreconditionFailed</Code></Error>")
        mark = f'"{hashlib.md5(request.body).hexdigest()}"'
        self.files[name] = (mark, request.body)
        return Answer(200, "", headers={"ETag": mark})


class Outside(socketserver.ThreadingTCPServer):
    """What stands for the internet to the agents, which open a connection and close it."""

    allow_reuse_address = daemon_threads = True
    handle_error = gone

    def __init__(self):
        super().__init__((HERE, 443), socketserver.BaseRequestHandler)
        threading.Thread(target=self.serve_forever, daemon=True).start()


# ── The servers ───────────────────────────────────────────────────


def said(*words, code: int | None = 0, within: float = 900, reads: str = "", quiet: bool = True, folder=ROOT, **variables) -> str:
    done = subprocess.run([str(word) for word in words], cwd=folder, input=reads, capture_output=True, text=True, timeout=within, env={**os.environ, **variables})
    wrong = code is not None and done.returncode != code
    if wrong or not quiet:
        print("$", *words, flush=True)
        print("".join(f"    {line}\n" for line in (done.stdout + done.stderr).splitlines()[-120:]), end="", flush=True)
    assert not wrong, f"{' '.join(map(str, words))[:300]} ended with {done.returncode}: {(done.stderr or done.stdout)[-600:]}"
    return done.stdout


class Server:
    def __init__(self, name: str, address: str, memory: str = "6g"):
        self.name, self.address, self.memory = name, address, memory

    def made(self, public_key: str, authority: pathlib.Path) -> None:
        said("docker", "run", "-d", "--name", self.name, "--hostname", self.name, "--privileged", "--cgroupns=private", "--network", "cluster", "--ip", self.address,
             *(f"--add-host={name}:{HERE}" for name in (BUCKET, *OUTSIDE)), "--memory", self.memory, "--tmpfs", "/run", "--tmpfs", "/run/lock", "--tmpfs", "/tmp",
             "-v", f"{self.name}-docker:/var/lib/docker", "-v", f"{self.name}-containerd:/var/lib/containerd", "wata-server")
        until(lambda: self.run("systemctl", "is-system-running", code=None).strip() in ("running", "degraded"), 60)
        self.run("bash", "-c", "mkdir -p /root/.ssh && cat > /root/.ssh/authorized_keys && chmod 700 /root/.ssh && chmod 600 /root/.ssh/authorized_keys", reads=public_key)
        said("docker", "cp", authority, f"{self.name}:/usr/local/share/ca-certificates/rehearsal.crt")
        self.run("update-ca-certificates")
        self.run("systemctl", "enable", "--now", "ssh.service", "docker.service")

    def run(self, *words, **how) -> str:
        return said("docker", "exec", "-i", self.name, *words, **how)

    def sql(self, text: str, code: int | None = 0) -> str:
        return self.run("docker", "exec", "-i", "postgres", "psql", "-X", "-q", "-U", "wata", "-d", "wata", "-tA", "-v", "ON_ERROR_STOP=1", reads=text, code=code).strip()

    def state(self) -> dict:
        """What its agent says, to the console where there is one: a server that only votes has none."""
        socket = "/app/wata/cluster/agent.sock" if self.name == "vote" else "/run/wata-console/agent/agent.sock"
        told = self.run("curl", "-s", "--max-time", "4", "--unix-socket", socket, "-X", "POST", "http://wata/state", code=None)
        return json.loads(told) if told.startswith("{") else {}

    def leads(self) -> bool:
        return bool(self.state().get("leads"))

    def writes(self, path: str, text: str) -> None:
        self.run("bash", "-c", f"mkdir -p $(dirname {path}) && cat > {path}", reads=text)

    def web(self) -> str:
        """The web server's address on this server, "" while it has none."""
        return self.run("docker", "inspect", "-f", "{{range .NetworkSettings.Networks}}{{.IPAddress}} {{end}}", "web_server1", code=None).split(" ")[0].strip()

    def signals(self, action: str) -> str:
        """A signal given to this server's web server: what it answered."""
        at = f"{now():%Y-%m-%dT%H:%M:%SZ}"
        body = json.dumps({"action": action, "indice": "us100", "signal_timestamp": at, "alert_timestamp": at})
        return self.run("curl", "-s", "--max-time", "5", "-X", "POST", "-H", f"Authorization: Bearer {TOKEN}", "-H", "Content-Type: application/json", "-d", body,
                        f"http://{self.web()}/internal/signal", code=None)

    def cut(self, address: str, gone: bool = True, port: int | None = None) -> None:
        """Nothing passes any more between this server and an address, or again."""
        to = ["-p", "tcp", "--dport", str(port)] if port else []
        for chain, way, more in (("INPUT", "-s", []), ("OUTPUT", "-d", to)):
            if port is None or chain == "OUTPUT":
                self.run("iptables", "-I" if gone else "-D", chain, way, address, *more, "-j", "DROP")

    def log(self, container: str, words: str) -> bool:
        return words in self.run("bash", "-c", f"cat /app/wata/var/log/{container}/*.log", code=None)


def now() -> datetime:
    """What the programs' clocks show."""
    return datetime.now(timezone.utc) + timedelta(seconds=AHEAD)


def in_the_hours_of_the_market() -> datetime:
    """A moment to come, for long enough: watadeploy, on the machine's own clock, asks for a sign of life after a container's start."""
    kept = (ROOT / "internal/market/data/us_market_calendar.csv").read_text()
    then = datetime.now(timezone.utc).replace(hour=12, minute=10, second=0, microsecond=0) + timedelta(days=1)
    while then.weekday() > 4 or then.date().isoformat() in kept:
        then += timedelta(days=1)
    return then


AHEAD = int(in_the_hours_of_the_market().timestamp() - time.time())
PARIS = ZoneInfo("Europe/Paris")  # the configuration's


def closed_today() -> list[str]:
    """The machine's own day: watadeploy, which goes by its clock, would wait for the evening of a trading day. Never the programs'."""
    today, theirs = datetime.now(PARIS).date(), now().astimezone(PARIS).date()
    return [today.strftime("%d/%m/%Y")] if today != theirs else []


def no_job_is_near() -> bool:
    """Nor does it move the scheduler within two minutes of one of its jobs."""
    here = datetime.now(PARIS)
    return all(abs(here - here.replace(hour=hour, minute=minute, second=0)) > timedelta(minutes=4) for hour, minute in ((9, 0), (21, 55), (22, 0)))


class Psql:
    """A connection of the tests' writers of credentials: PostgreSQL is asked by its own program, on the server."""

    def __init__(self, server: Server):
        self._server = server

    async def execute(self, statement: str, *arguments):
        for i in range(len(arguments), 0, -1):
            value = arguments[i - 1]
            if isinstance(value, (list, tuple)):
                text = "ARRAY[" + ",".join(f"'{one}'" for one in value) + "]"
            elif value is None:
                text = "NULL"
            else:
                value = value.isoformat() if isinstance(value, datetime) else json.dumps(value) if isinstance(value, dict) else str(value)
                text = "'" + value.replace("'", "''") + "'"
            statement = re.sub(rf"\${i}\b", lambda _, text=text: text, statement)
        self._server.sql(statement)


# ── The stories, each going on from the one before ────────────────


class Stories:
    def __init__(self, vote: str, saxo: OneSaxo, bucket: OneBucket, folder: pathlib.Path):
        self.vote, self.saxo, self.bucket, self.folder = vote, saxo, bucket, folder
        self.one, self.two, self.third = Server("srv1", "172.31.7.11"), Server("srv2", "172.31.7.12"), Server("vote", "172.31.7.13", "1g")
        self.servers = [self.one, self.two] + ([self.third] if vote == "servers" else [])
        self.expected = 0  # orders
        self.turbos: dict[str, int] = {}  # that each position is of

    # What is done, and seen.

    def deploy(self, version: str, *options: str) -> None:
        (ROOT / "VERSION").write_text(version)
        said("bash", "deploy_app_to_your_server.sh", *options, folder=ROOT / "deploy/tools", within=1500, quiet=False, ANSIBLE_NOCOLOR="1",
             ANSIBLE_HOST_KEY_CHECKING="False", ANSIBLE_PRIVATE_KEY_FILE=str(self.folder / "key"))

    @property
    def leader(self) -> Server:
        [found] = [one for one in (self.one, self.two) if one.leads()]
        return found

    @property
    def other(self) -> Server:
        return self.two if self.leader is self.one else self.one

    def is_ready(self, seconds: float = 180) -> None:
        """The other server is ready to take over, and has the files of the one that leads: without them it is not given the lead."""
        def is_so() -> bool:
            state, other = self.leader.state(), self.other.name
            own = (state.get("reached", {}).get(other) or {}).get("own") or {}
            has = [name for name, one in (own.get("files") or {}).items() if one.get("at")]
            return state.get("ready") == other and {"settings", "history"} <= set(has)
        until(is_so, seconds)

    def goes_on(self, seconds: float, leads: Server | None = None) -> None:
        """For that long this server leads and the other one does not, or neither of them."""
        end = time.monotonic() + seconds
        while time.monotonic() < end:
            assert [one for one in (self.one, self.two) if one.leads()] == ([leads] if leads else [])
            time.sleep(1)

    def trades(self, server: Server, seconds: float = 90) -> None:
        """Its trader and its position monitor are at work."""
        since = now().isoformat()  # those of the server that led before are in the copy too

        def at_work():
            beats = server.sql(f"SELECT service FROM service_heartbeat WHERE beat_at > '{since}'", code=None)
            return {"trader", "position_monitor"} <= set(beats.split())
        until(at_work, seconds)

    def buys(self, server: Server, action: str = "long") -> str:
        """A signal gives one purchase, and its position is written down. Its number at Saxo."""
        before = set(self.saxo.positions)
        answer = server.signals(action)
        assert "success" in answer, answer
        position = until(lambda: next(iter(set(self.saxo.positions) - before), None), 60)
        until(lambda: server.sql(f"SELECT position_status FROM turbo_data_position WHERE position_id = '{position}'") == "Open", 30)
        self.expected += 1
        self.turbos[position] = self.saxo.positions[position]["PositionBase"]["Uic"]
        return position

    def falls(self, position: str, server: Server) -> None:
        """Its turbo falls under its stop: the server's position monitor sells it, once."""
        uic = self.turbos[position]
        ends = time.monotonic() + 90
        bid = 4.0
        while position in self.saxo.positions:
            assert time.monotonic() < ends, f"position {position} was not sold"
            bid = round(bid - 0.01, 2)  # each quote a new one
            self.saxo.quotes(uic, bid, round(bid + 0.02, 2))
            time.sleep(1)
        assert self.saxo.orders[-1].by == server.address, (self.saxo.orders[-1], server.name)
        until(lambda: server.sql(f"SELECT position_status FROM turbo_data_position WHERE position_id = '{position}'") == "Closed", 60)
        self.saxo.quotes(uic, 5.00, 5.02)
        self.expected += 1

    def nothing_is_amiss(self) -> None:
        assert not self.saxo.used_twice, f"used twice at Saxo's login: {self.saxo.used_twice}"
        assert len(self.saxo.orders) == self.expected, f"{len(self.saxo.orders)} orders were filled, not {self.expected}: {self.saxo.orders}"
        assert not self.saxo.refused, f"Saxo refused these orders: {self.saxo.refused}"
        trading = [one for one in (self.one, self.two) if one.leads() or one.state().get("alone")]
        assert len(trading) == 1, f"these trade: {[one.name for one in trading]}"
        held = set(trading[0].sql("SELECT position_id FROM turbo_data_position WHERE position_status = 'Open'").split())
        assert held == set(self.saxo.positions), f"open in WATA: {held}; at Saxo: {set(self.saxo.positions)}"

    # The stories.

    def a_server_alone_trades(self):
        """One server, installed by the operator's playbook: it trades, and its agent waits for a cluster"""
        for one in self.servers:
            one.made((self.folder / "key.pub").read_text(), self.folder / "authority.crt")
        images = ["traefik", "postgres", "rabbitmq", "alpine"]
        compose = opened(ROOT / f"wata_app_v{FIRST}.zip")[1]
        named = {found for name, (_, text) in compose.items() if name.endswith((".yml", "ockerfile")) for found in re.findall(r"(?m)^(?:\s+image: |FROM )([a-z][\w./-]*:[\w.-]+)", text.decode())}
        named = sorted(name for name in named if any(name.startswith(one) for one in (*images, "node")))
        print("    brought beforehand:", *named)
        for name in named:
            said("docker", "pull", "-q", name)
        said("bash", "-c", f"docker save {' '.join(named)} > {self.folder}/images.tar")
        for one in (self.one, self.two):
            said("bash", "-c", f"docker exec -i {one.name} docker load < {self.folder}/images.tar")
        (self.folder / "images.tar").unlink()
        config = json.loads((ROOT / "etc/config_example.json").read_text())
        config["postgresql"]["dsn"] = f"postgresql://wata:{PASSWORDS['POSTGRES_PASSWORD']}@postgres1:5432/wata"
        config["rabbitmq"]["authentication"]["password"] = PASSWORDS["RABBITMQ_PASSWORD"]
        for rule in config["trade"]["rules"]:
            if rule["rule_type"] == "risk_management":
                rule["rule_config"] |= {"cooldown_after_loss_minutes": 0, "max_trades_per_day": 100}
            if rule["rule_type"] == "day_trading":
                rule["rule_config"] |= {"max_day_loss_percent": -99.0}
            if rule["rule_type"] == "market_closed_dates":
                rule["rule_config"]["market_closed_dates"] = closed_today()
        self.one.writes("/app/wata/etc/config.json", json.dumps(config, indent=2))
        settings = {**PASSWORDS, "ACME_EMAIL": "nobody@wata.invalid", "API_DOMAIN": "wata.invalid", "COMPOSE_PROFILES": "admin"}
        self.one.writes("/app/wata/.env", "".join(f"{name}={value}\n" for name, value in settings.items()))
        for one in (self.one, self.two):
            one.writes("/app/wata/var/log/clock", str(AHEAD))
        self.deploy(FIRST, "--limit", "srv1", "-e", "apply=none")
        self.log_in(self.one)
        self.one.run("watastart", quiet=False)
        self.trades(self.one, 180)
        assert self.one.state().get("alone"), self.one.state()
        self.falls(self.buys(self.one), self.one)

    def log_in(self, server: Server) -> None:
        """The credentials and a login of Saxo's, sealed as the console seals them, before anything of WATA's starts."""
        from src.vault import credentials, keys, sealed, writer

        server.run("bash", "-c", f"cd /app/wata/{FIRST}/deploy && docker compose --env-file /app/wata/.env --env-file /app/wata/release/images.env up -d --wait postgres1", within=300)
        server.sql("".join((ROOT / f"internal/postgres/schema/{name}.sql").read_text() for name in ("vault", "trading")))
        folder = self.folder / "keys"
        said("docker", "cp", f"{server.name}:/app/wata/keys", folder)
        connection = Psql(server)
        for name, value in (("saxo.live.app", {"app_key": KEY, "app_secret": SECRET}), ("internal.token", {"token": TOKEN})):
            asyncio.run(writer.put(connection, name, value, by="the tests", keys_dir=str(folder)))
        tokens = self.saxo.login()
        publics, then = keys.public_keys(str(folder)), now()
        ends = [then + timedelta(seconds=tokens[name]) for name in ("expires_in", "refresh_token_expires_in")]
        envelope = sealed.seal("saxo.live.tokens", {**tokens, "date_saved": then.replace(tzinfo=None).isoformat()}, {role: publics[role] for role in credentials.SAXO_READERS})
        asyncio.run(connection.execute(
            "INSERT INTO saxo_token (environment, sealed, generation, saved_at, access_expires_at, refresh_expires_at) VALUES ('live', $1::jsonb, 1, $2, $3, $4)", envelope, then, *ends))

    def another_server_comes_in(self):
        """A cluster is set up on it, and another server comes in: it ends ready to take over"""
        address = lambda one: f"--address {one.address}"
        asked = "\n".join([f"https://{BUCKET}:{BUCKET_PORT}", "auto", "wata", "", "an-id", "a-made-up-secret"]) + "\n" if self.vote == "bucket" else ""
        until(no_job_is_near, 900)
        self.one.run("bash", "-c", f"watacluster create --name srv1 {address(self.one)} --vote {self.vote}", reads=asked, quiet=False, within=600)
        self.trades(self.one, 180)
        if self.vote == "bucket":
            self.one.run("watacluster", "vote-check", quiet=False)
        self.deploy(FIRST, "--limit", "srv2", "-e", "joins=true")
        self.joins(self.two)
        if self.vote == "servers":
            self.deploy(FIRST, "--limit", "vote")
            self.joins(self.third, "--vote-only")
        self.is_ready(300)
        for one in self.servers:
            print(one.run("watacluster", "status", code=None))
        self.falls(self.buys(self.one), self.one)

    def joins(self, server: Server, *options: str) -> None:
        code = re.search(r"watacluster join (\S+)", self.leader.run("watacluster", "invite"))[1]
        coming = subprocess.Popen(["docker", "exec", server.name, "watacluster", "join", code, "--name", server.name, "--address", server.address, *options],
                                  stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
        try:
            asks = until(lambda: self.leader.state().get("coming"), 60)
            shown = re.sub(r"\s", "", server.run("bash", "-c", "watacluster status 2>&1 || true"))
            print("    asks to come in:", asks["name"], asks["seen_from"], shown[:80])
            assert (asks["name"], asks["seen_from"]) == (server.name, server.address), asks
            self.leader.run("watacluster", "let-in", asks["key"])
            coming.wait(600)
        finally:
            coming.kill()
            print("".join(f"    {line}" for line in coming.stdout))
        assert coming.returncode == 0

    def a_backtest_goes_to_the_server_that_waits(self):
        """What the console of the leader starts for a backtest runs on the other server, and ends here as it ended there"""
        self.is_ready()
        leads, other = self.leader, self.other
        said = "wata-backtest runs here for the server that leads."
        assert not other.log("wata-admin", said)
        away = ["docker", "exec", "admin1", "/app/bin/wata-away", "--files", "settings,history", "--place", "/tmp/no-run", "--", "/app/bin/wata-backtest", "--run", "/tmp/no-run"]
        leads.run("docker", "exec", "admin1", "mkdir", "/tmp/no-run")
        leads.run(*away, code=2, quiet=False)  # a folder that holds no run
        assert other.log("wata-admin", said) and not leads.log("wata-admin", said)

    def the_lead_is_given_and_given_back(self):
        """The lead is given to the other server while a position is open, and given back"""
        position = self.buys(self.leader)
        for _ in range(2):
            self.is_ready()
            to, before = self.other, time.monotonic()
            to.run("watacluster", "lead", quiet=False, within=180)
            self.trades(to)
            print(f"    {to.name} trades {time.monotonic() - before:.1f} s after the order")
            assert self.leader is to
        self.is_ready()
        self.falls(position, self.leader)

    def the_leader_dies(self):
        """The leader dies with a position open: the other takes over by itself, manages it, and the former one comes back behind it"""
        self.is_ready()
        died, takes = self.leader, self.other
        position = self.buys(died)
        rows = died.sql("SELECT count(*) FROM order_request")
        before = time.monotonic()
        said("docker", "kill", died.name)
        until(takes.leads, 60, 0.2)
        led = time.monotonic() - before
        until(lambda: takes.sql("SELECT count(*) FROM order_request", code=None) == rows, 30, 0.5)  # each confirmed row is there
        self.trades(takes)
        print(f"    {takes.name} led {led:.1f} s after the end of {died.name}, and traded after {time.monotonic() - before:.1f} s")
        self.falls(position, takes)
        said("docker", "start", died.name)
        self.is_ready(400)
        assert self.leader is takes

    def the_link_between_them_is_cut(self):
        """The lead was just given as the link between the two is cut: the one that leads goes on, alone, and nobody else trades"""
        self.is_ready()
        self.other.run("watacluster", "lead", within=180)  # where the servers vote, one that does not lead may order the votes since
        self.is_ready()
        leads, other = self.leader, self.other
        for one, address in ((leads, other.address), (other, leads.address)):
            one.cut(address)
        self.goes_on(45, leads)
        self.falls(self.buys(leads), leads)
        for one, address in ((leads, other.address), (other, leads.address)):
            one.cut(address, gone=False)
        self.is_ready()

    def the_vote_is_lost(self):
        """The vote does not answer: the leader goes on with the other's agreement, and somebody may take over once it is back"""
        self.is_ready()
        leads, other = self.leader, self.other
        away = [(one, HERE, BUCKET_PORT) for one in (leads, other)] if self.vote == "bucket" else [(one, self.third.address, None) for one in (leads, other)]
        for one, address, port in away:
            one.cut(address, port=port)
        self.goes_on(45, leads)
        for one in (leads, other):  # where the servers vote, two of the three still answer
            one.run("watacluster", "may-renew", code=1 if self.vote == "bucket" else 0)
        self.falls(self.buys(leads), leads)
        for one, address, port in away:
            one.cut(address, gone=False, port=port)
        until(lambda: not leads.state()["vote"].get("error"), 60)
        self.is_ready()

    def the_leader_is_frozen(self):
        """The leader is frozen by its host until the other one trades, then woken up: it orders nothing"""
        self.is_ready()
        frozen, takes = self.leader, self.other
        position = self.buys(frozen)
        said("docker", "pause", frozen.name)
        try:
            until(takes.leads, 60, 0.2)
            self.trades(takes)
            self.saxo.quotes(self.turbos[position], 3.9, 3.92)  # what the frozen one would sell on
        finally:
            said("docker", "unpause", frozen.name)
        frozen.signals("short")  # and buy on, were its web server and its trader still at work
        self.falls(position, takes)
        self.is_ready(400)
        assert not frozen.leads()

    def the_leader_is_cut_off_from_saxo(self):
        """The leader reaches neither Saxo nor the internet any more, and the other one does: it gives the lead, once it is sure"""
        self.is_ready()
        leads, takes = self.leader, self.other
        position = self.buys(leads)
        leads.cut(HERE, port=443)
        try:
            began = time.monotonic()
            until(takes.leads, 90, 0.2)
            assert time.monotonic() - began > 15, "at the first look that failed"
            self.falls(position, takes)
        finally:
            leads.cut(HERE, gone=False, port=443)
        self.is_ready(300)

    def a_next_release(self):
        """A next release goes to every server, the one that leads last"""
        self.is_ready()
        leads = self.leader
        self.deploy(NEXT, "-e", "force=true")
        for one in (self.one, self.two):
            assert one.run("cat", "/app/wata/VERSION").strip() == NEXT
            ran = one.run("docker", "inspect", "-f", "{{.Config.Image}}", "web_server1", "trader1").split()
            assert ran == [f"wata-base:{NEXT}", f"wata-base:{FIRST}"], ran
        assert self.leader is leads
        self.trades(leads)
        self.is_ready(300)
        self.falls(self.buys(leads), leads)

    def a_server_stopped_by_hand_is_not_replaced(self):
        """WATA stopped by hand on the leader stays stopped: nobody takes over, and it goes on once started again"""
        self.is_ready()
        leads, other = self.leader, self.other
        leads.run("watastop", within=300)
        end = time.monotonic() + 40
        while time.monotonic() < end:
            assert not other.leads()
            time.sleep(2)
        leads.run("watastart", within=300)
        self.trades(leads, 180)
        self.is_ready(300)
        self.falls(self.buys(leads), leads)

    def a_server_stopped_by_hand_gives_the_lead(self):
        """WATA is stopped by hand on the leader, and the other is made to lead: the former one waits once it is started again"""
        self.is_ready()
        stopped, takes = self.leader, self.other
        stopped.run("watastop", within=300)
        takes.run("watacluster", "lead", quiet=False, within=180)
        self.trades(takes)
        stopped.run("watastart", quiet=False, within=300)
        takes.run("watacluster", "release")  # it alone may switch automatic takeover on again
        self.is_ready(400)
        self.falls(self.buys(takes), takes)

    def a_server_is_made_to_lead_by_force(self):
        """The leader is off, and nobody may take over: the other is made to lead by force, and the former one, once back, trades no more and comes in again"""
        self.is_ready()
        off, takes = self.leader, self.other
        voter = [self.third] if self.vote == "servers" else []
        position = self.buys(off)
        if not voter:
            off.run("watacluster", "hold")
        for one in (off, *voter):
            said("docker", "kill", one.name)
        self.goes_on(40)
        takes.run("watacluster", "lead", "--force", quiet=False, within=240)
        self.trades(takes)
        self.falls(position, takes)
        for one in (off, *voter):
            said("docker", "start", one.name)
        if voter:  # they voted without it: they are told that they were left behind, though they are a majority of those they know
            for one in (off, *voter):
                until(lambda one=one: one.state().get("left_behind"), 240)
        else:  # the bucket tells it: it waits, and copies what it needs
            takes.run("watacluster", "release")
            self.is_ready(400)
        off.signals("short")
        self.goes_on(30, takes)
        for one, how in ((off, "--replace"), *((one, "--vote-only") for one in voter)):
            one.run("systemctl", "disable", "--now", "watacluster")
            one.run("watacluster", "leave", quiet=False)
            takes.run("watacluster", "remove", one.name)
            self.joins(one, how)
        self.is_ready(400)
        self.falls(self.buys(takes), takes)

    def a_server_goes_on_alone(self):
        """Back to one server, as the guide has it: the others are removed, or lost for good with the bucket, and the last one trades"""
        self.is_ready()
        leads, how = self.leader, []
        last = leads
        position = self.buys(leads)
        if self.vote == "bucket":  # nobody can be removed any more, and the last one has a copy of the data
            last, how = self.other, ["--force"]
            last.cut(HERE, port=BUCKET_PORT)
            said("docker", "kill", leads.name)
            self.goes_on(40)
        else:
            for one in self.servers:
                if one is not last:
                    last.run("watacluster", "remove", one.name)
        last.run("systemctl", "disable", "--now", "watacluster")
        last.run("watacluster", "leave", "--alone", *how, quiet=False)
        last.run("watadeploy", "full", "--force", quiet=False, within=600)
        self.trades(last, 180)
        assert last.state().get("alone"), last.state()
        self.falls(position, last)
        self.falls(self.buys(last), last)

    @property
    def all(self):
        return (self.a_server_alone_trades, self.another_server_comes_in, self.a_backtest_goes_to_the_server_that_waits, self.the_lead_is_given_and_given_back,
                self.the_leader_dies, self.the_link_between_them_is_cut, self.the_vote_is_lost, self.the_leader_is_frozen, self.the_leader_is_cut_off_from_saxo,
                self.a_next_release, self.a_server_stopped_by_hand_is_not_replaced, self.a_server_stopped_by_hand_gives_the_lead,
                self.a_server_is_made_to_lead_by_force, self.a_server_goes_on_alone)

    def says(self) -> None:
        """What the servers say, once something failed."""
        for one in self.servers:
            print(f"::group::What {one.name} says")
            one.run("watacluster", "status", code=None, quiet=False)
            one.run("docker", "ps", "-a", "--format", "table {{.Names}}\t{{.Status}}\t{{.Image}}", code=None, quiet=False)
            one.run("journalctl", "--no-pager", "-n", "80", "-u", "watacluster.service", code=None, quiet=False)
            for name in ("trader1", "position_monitor1", "watchlist_manager1", "web_server1", "admin1", "postgres"):
                one.run("docker", "logs", "--tail", "20", name, code=None, quiet=False)
            one.run("bash", "-c", "for one in wata-trader-async wata-position-monitor wata-watchlist-manager; do echo \"== $one\"; tail -n 25 /app/wata/var/log/$one/$one.log; done", code=None, quiet=False)
            print("::endgroup::", flush=True)


@contextlib.contextmanager
def a_place(vote: str):
    folder = pathlib.Path(tempfile.mkdtemp(prefix="cluster-"))
    said("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", folder / "key")
    said("openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "2", "-subj", f"/CN={BUCKET}", "-addext", f"subjectAltName=DNS:{BUCKET}",
         "-keyout", folder / "authority.key", "-out", folder / "authority.crt")
    said("docker", "build", "-t", "wata-server", "-", reads=SERVER, within=600)
    said("docker", "network", "create", "--subnet", NETWORK, "--gateway", HERE, "cluster")
    inventory = "[wata_server]\nsrv1 ansible_host=172.31.7.11\nsrv2 ansible_host=172.31.7.12\n"
    inventory += "[wata_vote]\nvote ansible_host=172.31.7.13\n" if vote == "servers" else ""
    (ROOT / "deploy/tools/ansible/inventory/inventory.ini").write_text(f"{inventory}[all:vars]\nansible_user=root\nansible_python_interpreter=/usr/bin/python3\n")
    saxos.now = lambda: now().strftime("%Y-%m-%dT%H:%M:%S.%fZ")
    Scripted.HOST = HERE
    with Outside(), OneSaxo() as saxo, OneBucket(str(folder / "authority.crt"), str(folder / "authority.key")) as bucket:
        yield Stories(vote, saxo, bucket, folder)


def take_this_machine(vote: str, ansible: str) -> int:
    if sys.platform != "linux" or os.getuid() != 0 or os.environ.get("GITHUB_ACTIONS") != "true":
        print("This takes the whole machine: run by root on one of GitHub's", file=sys.stderr)
        return 2
    os.environ["PATH"] = f"{pathlib.Path(ansible).resolve().parent}:{os.environ['PATH']}"
    outcomes = collections.OrderedDict()
    with a_place(vote) as stories:
        for story in stories.all:
            print(f"::group::{story.__doc__}", flush=True)
            began, wrong = time.monotonic(), None
            try:
                story()
                stories.nothing_is_amiss()
            except Exception as error:
                traceback.print_exc(file=sys.stdout)
                wrong = f"{type(error).__name__}: {error}"
            print("::endgroup::")
            print(f"{'FAILED' if wrong else 'ok':8}{time.monotonic() - began:6.0f} s  {story.__doc__}", flush=True)
            outcomes[story.__doc__] = wrong
            if wrong:  # the ones after go on from it
                print("        " + wrong[:3000], flush=True)
                stories.says()
                break
    return 1 if any(outcomes.values()) else 0


if __name__ == "__main__":
    match sys.argv[1:]:
        case ["package", built]:
            package(built)
        case ["take-this-machine", ("bucket" | "servers") as vote, ansible]:
            sys.exit(take_this_machine(vote, ansible))
        case _:
            sys.exit(__doc__)
