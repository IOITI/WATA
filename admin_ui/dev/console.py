"""
The development console: WATA's admin as the server runs it (wata-admin, in Go) over a made-up WATA, for working on the
pages without Docker, Saxo or the server.

    npm run dev:api        (from admin_ui/, or: PYTHONPATH=./:src/ python3 admin_ui/dev/console.py)
    npm run dev            (in another terminal; Vite proxies /api to this console)

It needs Go, Node, the Python libraries of requirements.txt, and a PostgreSQL: pgserver's (pip install pgserver), made
here and thrown away, or the one that WATA_TEST_POSTGRES_DSN names, where it has a schema of its own until it ends.

The console and the programs it starts are built from this checkout, led to stand-ins for everything around them
(conformance/fakes): nothing here reaches Saxo, Telegram, Capital.com or Anthropic. What WATA's services would have
written is made up (made_up.py), and goes on while it runs. The backtests are real ones, of the real program and Pine
runner (npm run build:runner), on the made-up days recorded; their runs stay under var/lib/backtests of the checkout.
The history that is downloaded stays under var/lib/price_history, and really comes from Dukascopy. What the console does
of an evening waits for the market to close here too, but with FAKE_EVENING.

FAKE_NOW=2026-12-17T16:42   the day and the hour it is, in Paris, and goes on from: this machine's unless set (fake_clock.py)
FAKE_PICTURES=1       the day the guide's pictures are taken on (npm run dev:pictures), with nothing to look into and an index that goes
                      as a market does; its backtests end with it
FAKE_SAXO_EXPIRED=1   Saxo's login has lapsed: the way to renew it
FAKE_TOTP=1           a one-time code to sign in; its key is printed
FAKE_SELL_REFUSED=1   Saxo refuses the first sale asked from the pages
FAKE_BALANCE=21.82    what the account is worth (10,250 € unless set)
FAKE_EDGE=broken      entries paused by the edge guard
FAKE_DAY_LOSS=18      orders sized to the day's loss (25 % at most), and the account 18 % down today; =25 leaves no room for one
FAKE_TA_TROUBLE=slow  a live rule's runs are slow now
FAKE_NO_KEYS=1        a console without the keys of the credentials
FAKE_MCP=1            Claude's MCP endpoint, on http://127.0.0.1:8082/mcp; its token is printed
FAKE_AI=1             the AI agent, its answers made up (fake_ai.py)
FAKE_LUXALGO=1        LuxAlgo's tools over a Library made up (fake_luxalgo.py); =real reads LuxAlgo's own, signed out
FAKE_EVENING=1        the market has closed: the days on paper, their reports, the nightly runs and the agent's debrief come
FAKE_CLUSTER=ready    one of several servers (conformance/fakes/cluster.py): ready, behind, no-vote, no-leader, coming, three; alone
                      is one server that a cluster may be set up on
FAKE_PORT=8082        the console's port
FAKE_NOTES=1          a strategy whose sessions somebody noted (fake_failures.py): Analysis > Recurring failures; with FAKE_KEPT, since it
                      writes over the notes and the experiments kept there
FAKE_KEPT=<folder>    where the backtests and the history downloaded stay, in the place of the checkout's var/lib
"""

import asyncio
import concurrent.futures
import contextlib
import json
import os
import signal
import subprocess
import sys
import tempfile

import fake_clock  # isort: skip  # before whatever reads the time
from datetime import datetime, timedelta, timezone

import httpx

import fake_api
import fake_disk
import fake_failures
import fake_ta
import made_up
from conformance.fakes import cluster
from conformance.fakes.control import Control
from conformance.fakes.leads import Leads
from conformance.fakes.scripted import Answer, Asked, Scripted
from conformance.fakes.telegram import Telegram
from conformance.harness import ROOT, Place, Programs, go_program

PASSWORD = fake_api.DEV_PASSWORD
PORT = int(os.environ.get("FAKE_PORT") or fake_api.PORT)
TOKEN = "internal-token-of-the-development-console"
SAXO_APP = {"app_key": "a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6", "app_secret": "0" * 32}


def on(flag: str) -> bool:
    return os.environ.get(flag) == "1"


def kept(place: Place) -> str:
    """Where the backtests and the history downloaded stay: the checkout's, but on the pictures' day, which is the same each time."""
    return os.environ.get("FAKE_KEPT") or os.path.join(place.folder if fake_clock.PICTURES else ROOT, "var", "lib")


# ── what it is made with ──


@contextlib.contextmanager
def postgres():
    """The address of a PostgreSQL: the one named, or one made for this console."""
    if named := os.environ.get("WATA_TEST_POSTGRES_DSN"):
        yield named
        return
    try:
        import pgserver
    except ImportError:
        sys.exit("A PostgreSQL is needed: pip install pgserver, or name one in WATA_TEST_POSTGRES_DSN")
    with tempfile.TemporaryDirectory(prefix="wata-postgres-") as folder:
        server = pgserver.get_server(folder, cleanup_mode="stop")
        try:
            yield server.get_uri()
        finally:
            server.cleanup()


def programs(folder: str) -> str:
    """The console and what it starts, built for this machine: led to the stand-ins, but for the downloads."""
    def go(*asked: str) -> str:
        return subprocess.run(["go", *asked], cwd=ROOT, check=True, stdout=subprocess.PIPE, text=True).stdout

    led = [go_program(name) for name in ("admin", "study", "backtest", "turbo_model")]
    if fake_clock.ASKED:
        fake_clock.build(ROOT, led, folder)
    else:
        go("build", "-tags", "conformance", "-buildvcs=false", "-o", folder + os.sep, *(f"./cmd/{program}" for program in led))
    go("build", "-buildvcs=false", "-o", folder + os.sep, f"./cmd/{go_program('dukascopy')}")
    with open(os.path.join(folder, "manifest.json"), "w", encoding="utf-8") as manifest:
        json.dump({"backtests": go("run", "./internal/tools/programs", "-backtests").strip()}, manifest)
    return folder


# ── what stands around it ──


class Around:
    """The services the console asks over HTTP, answered by the made-up ones of ``life`` once it goes on."""

    def __init__(self):
        self.life: made_up.Life | None = None
        self.loop: asyncio.AbstractEventLoop | None = None

    def _made(self, answer):
        return asyncio.run_coroutine_threadsafe(answer, self.loop).result(10)

    def web_server(self, request: Asked) -> Answer:
        if request.headers.get("authorization") != f"Bearer {TOKEN}":
            return Answer(401, {"detail": "Invalid token"})
        if request.name == "latest-signals":
            return Answer(200, self._made(self.life.services.latest_signals()))
        if request.name == "webhook":
            return Answer(200, {"sources": {"us100": "engine"}, "ignored": {}})
        if request.name == "signal":
            return Answer(200, {"status": "success", "signal_uuid": self._made(self.life.services.send_signal(request.json))})
        return Answer(404, {"detail": "Not Found"})

    def watchlist(self, request: Asked) -> Answer:
        if request.name == "healthz":
            return Answer(200, self._made(self.life.services.watchlist_health()))
        if request.name == "best":
            return Answer(200, self._made(self.life.services.watchlist_best("us100", "short" if "direction=short" in request.path else "long")))
        return Answer(404, {"detail": "Not Found"})


def queues_said(request: Asked) -> Answer:
    """RabbitMQ's word on its queues: each read by its service."""
    return Answer(200, {"messages": 0, "consumers": 1})


def saxo(request: Asked) -> Answer:
    """Saxo's page: it asks nothing, and sends the browser back with a code."""
    asked = httpx.URL(request.path).params
    if request.name != "authorize":
        return Answer(404, {})
    return Answer(302, "", headers={"Location": str(httpx.URL(asked["redirect_uri"]).copy_merge_params({"code": "made-up-code-0123456789", "state": asked["state"]}))})


def containers() -> dict:
    """WATA's containers as the control service would say them, started with the made-up services."""
    up = {
        "state": "running", "running": True, "started_at": made_up.STARTED.strftime("%Y-%m-%dT%H:%M:%S.000000000Z"), "finished_at": "0001-01-01T00:00:00Z",
        "exit_code": 0, "oom_killed": False, "restart_count": 0, "image": "wata-base:dev", "restarting": False, "last_restart": None,
    }
    return {service: dict(up) for service in fake_api.ORDER}


class Releases(fake_api.FakeRelease):
    """The made-up releases, said where the console reads watadeploy's, its requests carried out as they come."""

    def __init__(self, lib: str):
        fake_api.Release.__init__(self, os.path.join(lib, "release", "status.json"), os.path.join(lib, "admin", "deploy", "requests"),
                                  os.path.join(lib, "admin", "deploy", "announced.json"))
        self._lock = fake_api.threading.Lock()
        self._write(self.made_up())

    async def go_on(self) -> None:
        done = set()
        while True:
            for name in sorted(set(os.listdir(self._requests_path) if os.path.isdir(self._requests_path) else ()) - done):
                if name.endswith(".json"):
                    done.add(name)
                    with open(os.path.join(self._requests_path, name), encoding="utf-8") as file:
                        request = json.load(file)
                    await asyncio.to_thread(self._clean_up if request.get("action") == "cleanup" else self._carry_out, request)
                    with contextlib.suppress(FileNotFoundError):
                        os.unlink(os.path.join(self._requests_path, name))
            await asyncio.sleep(0.5)


@contextlib.contextmanager
def queues():
    """RabbitMQ, as far as the console knows it: its address."""
    broker = subprocess.Popen([sys.executable, "-m", "conformance.fakes.broker"], cwd=ROOT, stdout=subprocess.PIPE, text=True)
    try:
        with contextlib.ExitStack() as also:
            with contextlib.suppress(OSError):  # a RabbitMQ of this machine has its port
                also.enter_context(Scripted(queues_said, port=15672))
            yield broker.stdout.readline().strip()
    finally:
        broker.kill()
        broker.wait()


# ── the console ──


def where_it_is_late() -> str:
    """A timezone where it is past 22:00 now, when the market's hours are over (Etc/GMT-3 is three hours ahead)."""
    ahead = 22 - datetime.now(timezone.utc).hour
    return f"Etc/GMT{-ahead:+d}" if ahead <= 14 else f"Etc/GMT{24 - ahead:+d}"


def settings(place: Place, web_server: str, watchlist: str) -> dict:
    """What the example's configuration is changed by, by dotted path."""
    admin = os.path.join(place.folder, "var", "lib", "admin")
    return {
        "admin.api_host": "127.0.0.1", "admin.cookie_secure": False, "admin.trusted_proxy_hosts": [],
        **{f"admin.persistant.{name}_path": path for name, path in {
            "credentials": os.path.join(admin, "credentials.json"), "mcp_tokens": os.path.join(admin, "mcp_tokens.json"), "ta": os.path.join(admin, "ta"),
            "agent": os.path.join(admin, "agent"), "backups": os.path.join(place.folder, "var", "lib", "backups"),
            "backtests": os.path.join(kept(place), "backtests"), "price_history": os.path.join(kept(place), "price_history"),
        }.items()},
        "trade.config.signal_polling.service_url": web_server, "trade.config.watchlist_manager.service_url": watchlist,
        **{f"trade.config.{service}.enabled": True for service in ("price_recorder", "capital_feed", "ta_engine")},
        "trade.config.signal_sources": {"us100": "engine"},
        # Beyond what the made-up position makes: one that WATA would have sold is not open.
        "trade.rules.day_trading.percent_profit_wanted_per_days": 6.0,
        # Where Saxo's page sends the browser back: the page that Vite serves.
        "authentication.saxo.app_config_object": {"AppName": "WATA", "RedirectUrls": ["http://localhost:5173/api/saxo/callback"]},
        "telegram.bot_token": "", "telegram.chat_id": "",
        # Over since a moment, and open all the hours before: the signals of the days gone by are traded on paper.
        **({"trade.rules.market_hours.timezone": where_it_is_late(), "trade.rules.market_hours.trading_start_hour": 0} if on("FAKE_EVENING") else {}),
        **({"trade.rules.risk_management.size_to_day_loss": True} if os.environ.get("FAKE_DAY_LOSS") else {}),
        **({"admin.mcp_enabled": True, "admin.mcp.shadow_rules": True} if on("FAKE_MCP") else {}),
        **({"admin.luxalgo_enabled": True} if os.environ.get("FAKE_LUXALGO") else {}),
        **({f"admin.ai_agent.{name}": True for name in ("enabled", "debrief_enabled", "briefing_enabled", "triage_enabled", "skeptic_review")} if on("FAKE_AI") else {}),
    }


def files(place: Place, scripts, now: datetime) -> None:
    """What WATA's folders hold besides: the operator's password, logs, Claude's calls, the disk's samples."""
    lib, log = os.path.join(place.folder, "var", "lib"), os.path.join(place.folder, "var", "log")
    credentials = fake_api.CredentialStore(os.path.join(lib, "admin", "credentials.json"))
    credentials.set_password(PASSWORD)
    if on("FAKE_TOTP"):
        print(f"One-time code key for an authenticator app: {credentials.enable_totp()}")
    fake_api.write_sample_logs(log)
    fake_api.seeded_mcp_calls(fake_api.CallLog(os.path.join(log, "wata-admin", "mcp.jsonl")))
    fake_api.seed_queue(fake_api.ResearchQueue(os.path.join(lib, "admin", "agent")))
    fake_disk.write(os.path.join(lib, "disk"), now)
    if on("FAKE_NOTES"):
        fake_failures.keep(os.path.join(kept(place), "backtests"), scripts, now)


async def rows(tables: made_up.Tables, now: datetime) -> None:
    """What the services wrote of themselves, and of a login."""
    await tables.put("saxo_token", "environment", [made_up.saxo_token(now, lapsed=on("FAKE_SAXO_EXPIRED"))])
    if os.environ.get("FAKE_EDGE") == "broken":
        await tables.put("trade_risk_state", "key", [{"key": key, "value_time": now - timedelta(minutes=25)} for key in ("entries_paused_since", "entries_paused_by_edge_guard")])


@contextlib.contextmanager
def claude(place: Place, scripts):
    """The Claude API made up by fake_ai.py: the environment that leads to it."""
    if not on("FAKE_AI"):
        yield {}
        return
    import made_up_claude

    place.seal("anthropic.api", {"key": made_up_claude.KEY})
    with made_up_claude.api(scripts, os.path.join(place.folder, "var", "lib", "admin", "agent"), os.path.join(kept(place), "backtests")) as address:
        yield {"WATA_ANTHROPIC_API": address}


@contextlib.contextmanager
def luxalgo():
    """LuxAlgo's tools, made up or its own: the environment that leads to them."""
    asked = os.environ.get("FAKE_LUXALGO")
    if asked == "real":
        yield {"WATA_LUXALGO_API": "https://mcp.luxalgo.com"}
    elif asked:
        from conformance.fakes.luxalgo import LuxAlgo

        with LuxAlgo() as fake:
            yield {"WATA_LUXALGO_API": fake.address}
    else:
        yield {}


def claude_code_may_come(address: str) -> None:
    """A token of the MCP endpoint, made as the operator makes one."""
    with httpx.Client(base_url=address, headers={"Origin": address}, timeout=30) as browser:
        browser.post("/api/session", json={"password": PASSWORD}).raise_for_status()
        made = browser.post("/api/mcp/tokens", json={"name": "dev", "days": 30})
        made.raise_for_status()
        print(f"Claude's MCP endpoint on {address}/mcp, token: {made.json()['token']}", flush=True)


async def run(place: Place, scripts, around: Around, start) -> None:
    """The made-up rows, then the console on them until either ends; ``start`` starts it."""
    now = datetime.now(timezone.utc)
    tables = await made_up.Tables.at(place.config["postgresql"]["dsn"])
    going = []
    try:
        trading = await made_up.begin(tables, scripts, now)
        await rows(tables, now)
        around.loop, around.life = asyncio.get_running_loop(), made_up.Life(trading, tables, place.rabbitmq, float(os.environ.get("FAKE_DAY_LOSS") or 0))
        going.append(asyncio.create_task(around.life.go_on()))
        going.append(asyncio.create_task(Releases(os.path.join(place.folder, "var", "lib")).go_on()))
        service = await asyncio.to_thread(start)
        if on("FAKE_MCP") and not on("FAKE_TOTP"):
            await asyncio.to_thread(claude_code_may_come, service.url)
        print(f"WATA's console over a made-up WATA on {service.url}  (password: {PASSWORD})\nIts folder: {place.folder}", flush=True)
        while service.process.poll() is None:
            for one in going:
                if one.done():
                    one.result()
            await asyncio.sleep(0.5)
        print(f"The console ended ({service.process.returncode}):\n{service.output()[-4000:]}", file=sys.stderr)
    finally:
        for one in going:
            one.cancel()
        await asyncio.gather(*going, return_exceptions=True)
        await tables.close()


@contextlib.contextmanager
def several_servers(folder: str):
    """The agent of a server that is one of several: the environment that leads to it."""
    story = os.environ.get("FAKE_CLUSTER")
    if not story:
        yield {}
        return
    waits = story == "no-leader"
    with cluster.Agent(story, server="srv2" if waits else "srv1")() as environment:
        if waits:
            environment = {**environment, **Leads(os.path.join(folder, "lease")).environment}
        yield environment


def main() -> None:
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(0))
    if on("FAKE_NOTES") and not os.environ.get("FAKE_KEPT"):
        sys.exit("FAKE_NOTES writes over the notes and the experiments kept: name a folder of its own in FAKE_KEPT")
    now, around = datetime.now(timezone.utc), Around()
    with (tempfile.TemporaryDirectory(prefix="wata-console-") as folder, postgres() as dsn, queues() as rabbitmq,
          concurrent.futures.ThreadPoolExecutor(1) as beside):
        built = beside.submit(programs, os.path.join(folder, "bin"))  # while the rows are made up
        place = Place(Programs(os.path.join(folder, "bin")), os.path.join(folder, "app"), dsn, rabbitmq)
        place.rabbitmq = rabbitmq
        try:
            place.tables()
            lib = os.path.join(place.folder, "var", "lib")
            scripts = fake_ta.seeded_store(os.path.join(lib, "admin", "ta"))
            files(place, scripts, now)
            place.seal("internal.token", {"token": TOKEN})
            place.seal("saxo.live.app", SAXO_APP)
            with (Scripted(around.web_server) as web_server, Scripted(around.watchlist) as watchlist, Scripted(saxo) as saxos_page,
                  Telegram("1:none", 1) as telegram, Control(folder, containers()) as control, claude(place, scripts) as to_claude, luxalgo() as to_luxalgo,
                  several_servers(folder) as to_agent):
                environment = {
                    **telegram.environment, **control.environment, **to_claude, **to_luxalgo, **to_agent, "WATA_TEST_SAXO": saxos_page.address,
                    "WATA_TEST_RELEASES": lib, "WATA_DISK_PATH": os.path.join(lib, "disk"),
                    **({"WATA_KEYS_DIR": os.path.join(folder, "no-keys")} if on("FAKE_NO_KEYS") else {}),
                    **(fake_clock.environment(folder) if fake_clock.ASKED else {}),
                }

                def start():
                    built.result()
                    service = place.start("admin", changes=settings(place, web_server.address, watchlist.address), environment=environment, port=PORT)
                    # The services started after it was last saved: what is saved from now on is what they do not run with.
                    os.utime(service.config, (made_up.STARTED.timestamp() - 3600,) * 2)
                    return service.listening()

                asyncio.run(run(place, scripts, around, start))
        except KeyboardInterrupt:
            pass
        finally:
            place.close()


if __name__ == "__main__":
    main()
