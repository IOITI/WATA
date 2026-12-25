"""
wata-shadow beside the live service, on the made-up world: the live one in Python, the shadow in Go, one Saxo, one
database, one web server. The report says no difference, a difference that is planted is found, and what is live is
what it would be without the shadow: the shadow sends Saxo no order, changes no session and logs in nowhere.

    pytest conformance/shadow --runtime python
"""

import contextlib
import copy
import json
import os
import re
import shutil
import socket
import subprocess
import time
import urllib.parse
import urllib.request
import uuid
from datetime import datetime, timedelta, timezone

import asyncpg
import pytest

from conformance.conftest import needed
from conformance.fakes import clock
from conformance.fakes.capital import Capital, market
from conformance.fakes.docker import Docker, container
from conformance.fakes.saxo import KEY, SECRET, Saxo, Turbo
from conformance.fakes.scripted import Answer, Scripted
from conformance.fakes.telegram import Telegram
from conformance.harness import ROOT, Place, Runtime, Service, free_port, until
from conformance.here import held_here
from conformance.queues import DURABLE, Queues
from conformance.services import test_price_recorder as recorder
from conformance.services.test_price_recorder import Market, Recorder
from conformance.services.test_position_monitor import NOW, QUICK, Monitoring
from conformance.services.test_saxo import Login
from conformance.services.test_service_control import SERVICES, around
from conformance.services.test_ta_engine import DIGITS, Feed, Rules, engine, moment
from conformance.services.test_trader import INDEX, TOKEN, Trading

DAY = f"{NOW:%Y-%m-%d}"
LIVE_TABLES = ("turbo_data_position", "turbo_data_order", "order_request", "order_execution", "signal_journal", "trade_risk_state")
# What is never the same twice.
MOMENT = re.compile(r"\d{4}-\d\d-\d\d[ T]\d\d:\d\d:\d\d(\.\d+)?(\+00:00|Z)?|(?<=Remaining: )\d+s")  # and what is left of a cooldown


@pytest.fixture(scope="module")
def programs(runtime, tmp_path_factory) -> str:
    if runtime.name != "python":
        pytest.skip("the live service is Python's: the shadow is what runs in Go")
    folder = str(tmp_path_factory.mktemp("shadow-program"))
    clock.build(ROOT, "wata-shadow", folder)
    return os.path.join(folder, "wata-shadow")


class OwnDatabase(Place):
    """A made-up server whose tables are where the live ones are, in ``public``, of a database of its own."""

    def __init__(self, folder: str):
        import asyncpg
        import asyncio

        base = needed("WATA_TEST_POSTGRES_DSN")
        self.name = f"wata_shadow_proof_{uuid.uuid4().hex[:10]}"

        async def make(statement):
            connection = await asyncpg.connect(base)
            try:
                await connection.execute(statement)
            finally:
                await connection.close()

        self.whole = lambda statement: asyncio.run(make(statement))
        self.whole(f"CREATE DATABASE {self.name}")
        at = urllib.parse.urlsplit(base)
        self.address = urllib.parse.urlunsplit(at._replace(path=f"/{self.name}"))
        super().__init__(Runtime("python"), folder, self.address, os.environ.get("WATA_TEST_RABBITMQ", ""))
        self.sql(f'DROP SCHEMA "{self.schema}"')
        self.schema = "public"
        self.config["postgresql"]["dsn"] = f"{self.address}{'&' if '?' in self.address else '?'}search_path=public"

    def close(self) -> None:
        for service in self.services:
            if service.process.poll() is None:
                service.process.kill()
                service.process.wait()
        self.whole(f"DROP DATABASE {self.name} WITH (FORCE)")
        self.whole("DROP ROLE IF EXISTS wata_shadow")


class Shadow:
    """wata-shadow on a place: its configuration's folders read-only, a folder of its own, its database user."""

    def __init__(self, place, program: str, folder: str, running):
        self.place, self.program, self.folder, self.running = place, program, folder, running
        self.given: dict[str, dict] = {}  # the environment each role was started in
        printed = subprocess.run(held_here([program, "setup", "--print-sql"]), check=True, capture_output=True, text=True).stdout
        place.whole("DROP ROLE IF EXISTS wata_shadow")
        until(lambda: self._made(printed.replace(":password", "'made-up'")), 20)
        at = urllib.parse.urlsplit(place.address)
        host = at.netloc.rpartition("@")[2]
        self.dsn = urllib.parse.urlunsplit(at._replace(netloc=f"wata_shadow:made-up@{host}"))

    def _made(self, statements: str) -> bool:
        """
        Whether its database user is made: all of it or nothing. PostgreSQL refuses to give the right to read a table
        while a live service changes that table, as the price recorder does making a month's partition: asked again.
        """
        try:
            self.place.on_a_connection(lambda connection: connection.execute(statements))
        except asyncpg.InternalServerError as e:
            if "concurrently updated" not in str(e):
                raise
            return False
        return True

    def environment(self, role: str, config: dict, saxo, led: clock.Clock, logs: str | None = None) -> dict:
        live = os.path.join(self.folder, f"live-{role}")
        for name in ("etc", "log", "lib"):
            os.makedirs(os.path.join(live, name))
        config = copy.deepcopy(config)
        config["logging"]["persistant"]["log_path"] = os.path.join(live, "log")
        config["authentication"]["persistant"]["token_path"] = os.path.join(live, "lib", "saxo.json")
        config["webserver"]["persistant"]["token_path"] = os.path.join(live, "lib", "token.json")
        if logs:  # the live service's own, which it goes on writing: mounted read-only for the shadow
            config["logging"]["persistant"]["log_path"] = logs
            os.chmod(logs, 0o555)
            self.running.callback(os.chmod, logs, 0o755)
        path = os.path.join(live, "etc", "config.json")
        with open(path, "w", encoding="utf-8") as written:
            json.dump(config, written)
        for name in ("etc", "log", "lib", ""):
            os.chmod(os.path.join(live, name), 0o555)
            self.running.callback(os.chmod, os.path.join(live, name), 0o755)  # so that the folders can be cleared
        keys = os.path.join(self.folder, f"keys-{role}")
        os.makedirs(keys)
        os.symlink(os.path.join(self.place.keys, role), os.path.join(keys, "own"))
        os.symlink(os.path.join(self.place.keys, "public"), os.path.join(keys, "public"))
        self.given[role] = {"PATH": os.environ["PATH"], "HOME": self.folder, "TZ": "UTC", "WATA_CONFIG_PATH": path, "WATA_KEYS_DIR": keys,
                "WATA_SHADOW_DSN": self.dsn, "WATA_SHADOW_DIR": os.path.join(self.folder, f"own-{role}"), **(saxo.environment if saxo else {}), **led.environment}
        return self.given[role]

    def start(self, role: str, config: dict, saxo, led, environment: dict | None = None, logs: str | None = None) -> Service:
        output = os.path.join(self.folder, f"shadow-{role}.out")
        application = {"trader": "wata-trader-async", "position_monitor": "wata-position-monitor", "ta_engine": "wata-ta-engine", "web_server": "wata-api", "price_recorder": "wata-price-recorder",
                       "scheduler": "wata-scheduler", "service_control": "wata-service-control",
                       "watchlist_manager": "wata-watchlist-manager"}[role]
        log = os.path.join(self.folder, f"own-{role}", "logs", application, f"{application}.log")
        service = Service(f"shadow-{role}", 0, "", log, output)
        with open(output, "wb") as written:
            service.process = subprocess.Popen(
                held_here([self.program, "run", role]), env={**self.environment(role, config, saxo, led, logs), **(environment or {})}, cwd=ROOT,
                stdin=subprocess.DEVNULL,
                stdout=written, stderr=subprocess.STDOUT)
        self.running.callback(lambda: service.process.poll() is None and (service.process.kill(), service.process.wait()))
        return service

    def ready(self, service: Service, words: str) -> Service:
        def said():
            assert service.process.poll() is None, f"the shadow ended:\n{service.output()[-3000:]}\n{service.log[-3000:]}"
            return words in service.log

        until(said, 30)
        return service

    def report(self, role: str, day: str = DAY) -> str:
        return subprocess.run(held_here([self.program, "report", "--day", day, "--role", role]), check=True, capture_output=True,
                              text=True, env={"PATH": os.environ["PATH"], "WATA_SHADOW_DSN": self.dsn}).stdout


@pytest.fixture(scope="module")
def queues():
    return Queues(needed("WATA_TEST_RABBITMQ"))


@contextlib.contextmanager
def world(tmp_path, turbos, queues):
    for queue in DURABLE:
        queues.taken(queue)
    place = OwnDatabase(str(tmp_path / "app"))
    try:
        place.tables()
        place.seal("saxo.live.app", {"app_key": KEY, "app_secret": SECRET})
        place.seal("internal.token", {"token": TOKEN})
        with contextlib.ExitStack() as running, Saxo(turbos) as saxo:
            yield place, saxo, running
    finally:
        place.close()


def what_is_live(place) -> dict:
    """The live tables, without what is never the same twice."""
    dropped = {"request_id", "signal_uuid", "request_body", "response_body", "detail"}
    found = {}
    for table in LIVE_TABLES:
        rows = [{key: MOMENT.sub("then", str(value)) for key, value in row.items() if key not in dropped}
                for row in place.sql(f"SELECT * FROM public.{table}")]
        found[table] = sorted(rows, key=lambda row: json.dumps(row, sort_keys=True))
    return found


def asked_to_change(saxo) -> list[str]:
    """What Saxo was asked that changes something: orders, the session, a login."""
    return [f"{one.method} {urllib.parse.urlsplit(one.path).path}" for name in
            ("POST /openapi/trade", "DELETE /openapi/trade", "PATCH ", "POST /token") for one in saxo.of(name)]


def changed_by(place, config: dict, planted: dict | None) -> dict:
    """The configuration with what a test plants, by dotted path as Place takes one."""
    kept, place.config = place.config, config
    try:
        return place.configured(planted or {})
    finally:
        place.config = kept


def differences(report: str) -> int:
    return int(re.search(r"different (\d+)", report)[1])


def a_traders_day(tmp_path, program, queues, shadowed: bool, planted: dict | None = None):
    turbos = [Turbo(211, "Long", 23000, 5.00, 5.02, underlying=INDEX), Turbo(212, "Short", 24000, 4.50, 4.52, underlying=INDEX)]
    with world(tmp_path, turbos, queues) as (place, saxo, running):
        os.makedirs(tmp_path / "logs")
        trading = Trading(place, saxo, queues, running, str(tmp_path / "logs"))
        login = Login(place)
        login.forget()
        login.put(saxo.login(), ago=(datetime.now(timezone.utc) - NOW).total_seconds())
        trading.ready(Runtime("python"))
        led = clock.Clock(trading.folder, NOW)
        shadow = None
        if shadowed:
            shadow = Shadow(place, program, str(tmp_path), running)
            with open(trading.service.config, encoding="utf-8") as live:
                config = json.load(live)
            config = changed_by(place, config, planted)
            beside = shadow.start("trader", config, saxo, led)
            shadow.ready(beside, "Trader startup complete")
        led.shows(NOW + timedelta(minutes=2))  # past what a shadow is not held to after its start
        time.sleep(0.2)  # a Go program's led clock reads its file every 10 ms

        def given(action: str) -> str:
            moment = datetime.fromtimestamp(led.now(), timezone.utc)
            then = f"{moment:%Y-%m-%dT%H:%M:%SZ}"
            return trading.web.gives(action, signal_timestamp=then, alert_timestamp=then, received_timestamp=f"{moment:%Y-%m-%dT%H:%M:%S.000000Z}")

        def decided(uuid_: str) -> None:
            trading.decided(uuid_)
            if shadowed:
                until(lambda: place.sql("SELECT 1 FROM shadow_trader.signal_journal WHERE signal_uuid = $1", uuid_), 30)

        decided(given("long"))
        decided(given("close-long"))
        decided(given("short"))
        assert trading.service.stop()[0] == 0
        report = ""
        if shadowed:
            assert beside.stop()[0] == 0, beside.output()[-3000:]
            report = shadow.report("trader")
        told = [MOMENT.sub("then", body.decode())[:80] for body, _ in queues.taken("telegram_channel")]
        return report, what_is_live(place), asked_to_change(saxo), len(told), queues.taken("trading-ops")


def test_the_shadow_trader_says_no_difference_and_touches_nothing(tmp_path, programs, queues):
    report, live, changed, told, ops = a_traders_day(tmp_path / "with", programs, queues, shadowed=True)
    _, alone, changed_alone, told_alone, ops_alone = a_traders_day(tmp_path / "without", programs, queues, shadowed=False)
    print(report)
    assert differences(report) == 0, report
    assert int(re.search(r"compared (\d+)", report)[1]) >= 2, report
    assert changed == changed_alone and changed.count("POST /openapi/trade/v2/orders") == 2, changed
    assert (live, told, ops) == (alone, told_alone, ops_alone)


def test_a_difference_in_the_trader_is_found(tmp_path, programs, queues):
    report = a_traders_day(tmp_path, programs, queues, shadowed=True, planted={"trade.rules.risk_management.cooldown_after_loss_minutes": 0})[0]
    print(report)
    assert differences(report) == 1 and "would have bought" in report, report


def a_monitors_sale(tmp_path, program, queues, planted: dict | None = None, how: str = "quote"):
    turbos = [Turbo(211, "Long", 23500, 5.00, 5.02), Turbo(212, "Short", 24000, 4.50, 4.52)]
    with world(tmp_path, turbos, queues) as (place, saxo, running):
        os.makedirs(tmp_path / "logs")
        watching = Monitoring(place, saxo, queues, running, str(tmp_path / "logs"))
        held = watching.holds()
        watching.ready(Runtime("python"))
        [live_stream] = saxo.references("positions")
        shadow = Shadow(place, program, str(tmp_path), running)
        with open(watching.service.config, encoding="utf-8") as live:
            config = json.load(live)
        config = changed_by(place, config, planted)
        beside = shadow.start("position_monitor", config, saxo, watching.clock)
        shadow.ready(beside, "Position Monitor startup complete")
        until(lambda: len(saxo.references("positions")) >= 2, 30)
        watching.clock.shows(NOW + timedelta(minutes=2))
        time.sleep(0.2)  # a Go program's led clock reads its file every 10 ms
        if how == "asked":  # over the queue, which the live monitor alone reads
            watching.asks(action="close_position", position_id=held, requested_at=watching.moment())
            watching.ends(held)
        elif how == "unseen":  # a quote the live stream alone is told: the sale takes the position away from the shadow's
            turbo, position = saxo.turbos[211], saxo.positions[held]
            turbo.bid, turbo.ask = 4.1, 4.12
            position["PositionView"].update(saxo._view(turbo, position))
            saxo.tells((live_stream, {"Data": [{"PositionId": held, "PositionView": position["PositionView"]}]}))
            watching.ends(held)
        else:
            saxo.filling = False  # the live order rests, so that its position stays on the shadow's stream: Saxo takes a moment
            watching.moves(4.1)
            with contextlib.suppress(AssertionError):
                until(lambda: place.sql("SELECT 1 FROM shadow_position_monitor.order_request"), 5)
            [order] = until(lambda: list(saxo.resting), 20)
            saxo.fills(order)
            watching.ends(held)
        time.sleep(0.5)  # the shadow keeps the quotes it saw five times a second
        assert beside.stop()[0] == 0, beside.output()[-3000:]
        assert watching.service.stop()[0] == 0
        return shadow.report("position_monitor"), asked_to_change(saxo)


def test_the_shadow_monitor_would_sell_as_the_live_one_and_sends_nothing(tmp_path, programs, queues):
    report, changed = a_monitors_sale(tmp_path, programs, queues)
    print(report)
    assert differences(report) == 0 and "compared 1, the same 1" in report, report
    assert changed == ["POST /openapi/trade/v2/orders"], changed


def test_a_difference_in_the_monitor_is_found(tmp_path, programs, queues):
    report = a_monitors_sale(tmp_path, programs, queues, planted={"trade.config.position_management.performance_thresholds.stoploss_percent": -40})[0]
    print(report)
    assert differences(report) == 1 and "would sell" not in report and "not sold" in report, report


def after_the_close(program, shadow: Shadow, led, folder: str) -> str:
    """The same day, worked through once it is over, on what the two left in the database and by no engine running."""
    led.shows(NOW + timedelta(days=1))
    environment = {**shadow.given["ta_engine"], "WATA_TA_DIR": folder}
    command = held_here([program, "run", "ta_engine", "--after-close", "--day", f"{moment('21:15:00'):%Y-%m-%d}"])
    ran = subprocess.run(command, env=environment, cwd=ROOT, capture_output=True, text=True, timeout=60)
    assert ran.returncode == 0, ran.stderr[-3000:]
    return ran.stdout


def an_engines_two_minutes(tmp_path, program, queues, planted: bool = False) -> str:
    """Two minutes of the feed's bars, a live rule and a shadow one, the real Pine runner in both."""
    if shutil.which("node") is None or not os.path.exists(os.path.join(ROOT, "src", "ta_engine", "runner", "runner.mjs")):
        pytest.skip("no Node, or no Pine runner (npm run build:runner in admin_ui)")
    place = OwnDatabase(str(tmp_path / "app"))
    try:
        with contextlib.ExitStack() as running, Scripted(lambda _: Answer(200, {"status": "success", "signal_uuid": str(uuid.uuid4())})) as web:
            place.tables()
            place.seal("internal.token", {"token": TOKEN})
            place.seal("telegram.bot", {"token": "123456:made-up", "chat_id": "4242"})
            led = clock.Clock(place.folder, moment("21:13:39"))
            rules = Rules(os.path.join(place.folder, "ta"))
            digits = rules.script("Digits", DIGITS)
            rules.add("Live", digits, "live")
            rules.add("In shadow", digits, bars={"type": "time", "timeframe": "20S"})
            path = os.path.join(rules.folder, "rules.json")
            with open(path, encoding="utf-8") as kept:  # as rules made before the day, whenever this runs
                made = kept.read().replace(f"{datetime.now(timezone.utc):%Y-%m-%d}T", "2026-09-01T")
            with open(path, "w", encoding="utf-8") as kept:
                kept.write(made)
            feed = Feed(place, led, "21:11:00")
            running.callback(feed.close)
            feed.writes("21:13:30")
            feed.follows()
            live = engine(place, Runtime("python"), {
                "enabled": True, "history_days": 0, "restart_time": "21:15", "run_timeout_seconds": 5,
            }, {**led.environment, "WATA_TA_DIR": rules.folder}, {
                "trade.rules.allowed_indices.indice_ids": {"us100": "1"}, "trade.config.signal_sources": {"us100": "engine"},
                "trade.config.signal_polling.service_url": web.address,
            })
            running.callback(lambda: live.process.poll() is None and (live.process.kill(), live.process.wait()))
            live.says("TA Engine startup complete")
            shadow = Shadow(place, program, str(tmp_path), running)
            read = rules.folder
            if planted:  # the shadow reads the rules as they were, but for what one alert does
                read = shutil.copytree(rules.folder, os.path.join(place.folder, "ta-planted"))
                path = os.path.join(read, "rules.json")
                with open(path, encoding="utf-8") as kept:
                    changed = kept.read().replace('"action": "short"', '"action": "long"')
                with open(path, "w", encoding="utf-8") as kept:
                    kept.write(changed)
            for folder, _, files in os.walk(read, topdown=False):
                for one in [*(os.path.join(folder, name) for name in files), folder]:
                    os.chmod(one, 0o555)
                    running.callback(os.chmod, one, 0o755)
            with open(live.config, encoding="utf-8") as written:
                config = json.load(written)
            beside = shadow.start("ta_engine", config, None, led, {"WATA_TA_DIR": read})
            shadow.ready(beside, "TA Engine startup complete")
            time.sleep(max(0.0, moment("21:15:05" if planted else "21:15:35").timestamp() - led.now()))
            assert beside.stop()[0] == 0, beside.output()[-3000:]
            live.stop()
            report = shadow.report("ta_engine", day=f"{moment('21:15:00'):%Y-%m-%d}")
            print(report)
            tables = "SELECT count(*) AS n FROM public.ta_signal"
            before = place.sql(tables)[0]["n"]
            later = after_the_close(program, shadow, led, read)
            print(later)
            assert place.sql(tables)[0]["n"] == before  # nothing is journaled by it
            if planted:
                assert differences(later) >= 1 and "live:   short" in later and "shadow: long" in later, later
            if not planted:
                assert differences(later) == 0 and int(re.search(r"compared (\d+)", later)[1]) >= 5, later
                assert differences(report) == 0 and int(re.search(r"compared (\d+)", report)[1]) >= 5, report
                sent = [one for one in web.asked if one.path.startswith("/internal/signal")]
                raised = place.sql("SELECT count(*) AS n FROM public.ta_signal WHERE mode = 'live' AND sent_at IS NOT NULL")
                assert len(sent) == raised[0]["n"], sent  # the live engine's alone
            return report
    finally:
        place.close()



def test_the_shadow_engine_raises_the_live_engines_signals_and_sends_none(tmp_path, programs, queues):
    print(an_engines_two_minutes(tmp_path, programs, queues))


def test_a_sale_the_live_monitor_was_asked_for_is_no_difference(tmp_path, programs, queues):
    report, changed = a_monitors_sale(tmp_path, programs, queues, how="asked")
    print(report)
    assert differences(report) == 0 and "asked, not decided: 1" in report, report
    assert changed == ["POST /openapi/trade/v2/orders"], changed


def test_a_sale_on_a_quote_the_shadow_never_had_is_not_compared(tmp_path, programs, queues):
    report = a_monitors_sale(tmp_path, programs, queues, how="unseen")[0]
    print(report)
    assert differences(report) == 0 and "not compared, 1: the live sale took the position away" in report, report


def test_a_difference_in_the_engine_is_found(tmp_path, programs, queues):
    report = an_engines_two_minutes(tmp_path, programs, queues, planted=True)
    print(report)
    assert differences(report) >= 1 and "live:   short" in report and "shadow: long" in report, report


def the_web_servers(tmp_path, program, queues, planted: bool = False):
    """Signals posted to the live web server, and what the shadow's says of each."""
    place = OwnDatabase(str(tmp_path / "app"))
    try:
        with contextlib.ExitStack() as running:
            place.tables()
            place.seal("internal.token", {"token": TOKEN})
            place.seal("webhook.token", {"token": "made-up-token-of-tradingview-0123456789abcdefgh"})
            led = clock.Clock(place.folder, NOW)
            live = place.start("web_server", runtime=Runtime("python"), environment=led.environment).listening()
            running.callback(lambda: live.process.poll() is None and (live.process.kill(), live.process.wait()))
            listen = f"127.0.0.1:{free_port()}"
            with open(live.config, encoding="utf-8") as written:
                config = json.load(written)
            config["trade"]["config"]["signal_polling"]["service_url"] = live.url
            shadow = Shadow(place, program, str(tmp_path), running)
            beside = shadow.start("web_server", config, None, led, {"WATA_SHADOW_LISTEN": listen})

            def post(url: str, action: str, seconds: int) -> None:
                then = f"{NOW + timedelta(seconds=seconds):%Y-%m-%dT%H:%M:%SZ}"
                body = {"action": action, "indice": "us100", "signal_timestamp": then, "alert_timestamp": then, "confidence": 1.0}
                request = urllib.request.Request(f"{url}/internal/signal", json.dumps(body).encode(),
                                                 {"Authorization": f"Bearer {TOKEN}", "Content-Type": "application/json"})
                with urllib.request.urlopen(request, timeout=10) as answer:
                    assert answer.status == 200

            def answers() -> bool:
                assert beside.process.poll() is None, beside.output()[-3000:] + beside.log[-3000:]
                with socket.socket() as reached:
                    return reached.connect_ex(("127.0.0.1", int(listen.rpartition(":")[2]))) == 0

            until(answers, 30)
            if planted:  # the shadow's holds a newer signal than any that will be relayed: it keeps its own
                post(f"http://{listen}", "short", 200)
            compared = lambda: place.sql("SELECT count(*) AS n FROM shadow.compared")[0]["n"]
            for number, action in enumerate(("long", "close-position", "short"), 1):
                post(live.url, action, number)
                until(lambda: compared() >= number, 30)
            post(live.url, "long", 1)  # older than what is kept: stored by neither
            taken = lambda: set(re.findall("^.*Received internal signal.*$", live.log, re.MULTILINE))  # Python writes each line twice
            posted = len(taken())
            assert beside.stop()[0] == 0, beside.output()[-3000:]
            live.stop()
            assert posted == 4 and len(taken()) == 4, live.log  # the test's alone
            return shadow.report("web_server", day=DAY)
    finally:
        place.close()


def test_the_shadow_web_server_keeps_what_the_live_one_keeps(tmp_path, programs, queues):
    report = the_web_servers(tmp_path, programs, queues)
    print(report)
    assert differences(report) == 0 and "compared 3, the same 3" in report, report


def test_a_difference_in_the_web_server_is_found(tmp_path, programs, queues):
    report = the_web_servers(tmp_path, programs, queues, planted=True)
    print(report)
    assert differences(report) == 3 and "shadow: {" in report, report


def the_watchlist_managers(tmp_path, program, queues, planted: dict | None = None):
    """Both keep turbos ready from one made-up market, and are asked which they would buy."""
    turbos = [Turbo(211, "Long", 23000, 5.00, 5.02, underlying=INDEX), Turbo(213, "Long", 22900, 6.10, 6.13, underlying=INDEX),
              Turbo(212, "Short", 24000, 4.50, 4.52, "WarrantOpenEndKnockOut", INDEX)]
    with world(tmp_path, turbos, queues) as (place, saxo, running):
        place.seal("saxo.live.app", {"app_key": KEY, "app_secret": SECRET})
        login = Login(place)
        login.forget()
        login.put(saxo.login())
        led = clock.Clock(place.folder, NOW)
        live = place.start("watchlist_manager", runtime=Runtime("python"), environment={**saxo.environment, **led.environment}).listening()
        running.callback(lambda: live.process.poll() is None and (live.process.kill(), live.process.wait()))
        until(lambda: len(saxo.references("infoprices")) == 2, 30)
        with open(live.config, encoding="utf-8") as written:
            config = json.load(written)
        config["trade"]["config"]["watchlist_manager"]["service_url"] = live.url
        config = changed_by(place, config, planted)
        shadow = Shadow(place, program, str(tmp_path), running)
        listen = f"127.0.0.1:{free_port()}"
        def rows() -> list:
            try:
                return place.sql("SELECT what, same, live, shadow, not_why FROM shadow.compared ORDER BY what")
            except Exception:  # the shadow has not made its table yet
                return []

        beside = shadow.start("watchlist_manager", config, saxo, led, {"WATA_SHADOW_LISTEN": listen})
        until(lambda: beside.process.poll() is None and len(rows()) >= 2 or beside.process.poll() is not None, 60)
        assert beside.stop()[0] == 0, beside.output()[-3000:] + beside.log[-3000:]
        live.stop()
        print(rows())
        return shadow.report("watchlist_manager"), asked_to_change(saxo)


def test_the_shadow_watchlist_manager_would_buy_the_same_turbos(tmp_path, programs, queues):
    report, changed = the_watchlist_managers(tmp_path, programs, queues)
    print(report)
    assert differences(report) == 0 and "compared 2, the same 2" in report, report
    assert changed and all("/infoprices/subscriptions" in one for one in changed), changed  # no order, session nor login


def test_a_difference_in_the_watchlist_managers_is_found(tmp_path, programs, queues):
    report = the_watchlist_managers(tmp_path, programs, queues, planted={"trade.config.turbo_preference.price_range.min": 6})[0]
    print(report)
    assert differences(report) >= 1 and "turbo 213" in report, report


def test_the_feeds_bars_are_made_again_from_its_quotes(tmp_path, programs, queues):
    """No shadow of the feed runs: a second session of the login could end the live one's."""
    login = {"api_key": "made-up-key-0123456789", "identifier": "someone@demo.example", "password": "made-up-password"}
    place = OwnDatabase(str(tmp_path / "app"))
    try:
        place.tables()
        place.seal("capital.login", login)
        with contextlib.ExitStack() as running, Capital(login, {"US100": market("US100", "US Tech 100")}) as capital:
            prices = os.path.join(place.folder, "var/lib/price_history")
            settings = {"trade.config.capital_feed": {"enabled": True, "minute_volume": False, "instruments": [{"epic": "US100", "label": "us100"}]},
                        "admin.persistant.price_history_path": prices}
            live = place.start("capital_feed", runtime=Runtime("python"), changes=settings, environment=capital.environment)
            running.callback(lambda: live.process.poll() is None and (live.process.kill(), live.process.wait()))
            until(lambda: capital.listeners("US100"), 30)
            for bid in (21000.5, 21001.5, 20998.1):
                time.sleep(10 - time.time() % 10 + 1)
                capital.quotes("US100", bid, bid + 0.8)
                time.sleep(0.5)
                capital.quotes("US100", bid + 2, bid + 2.8)
            time.sleep(1)
            assert live.stop()[0] == 0
            shadow = Shadow(place, programs, str(tmp_path), running)
            environment = {"PATH": os.environ["PATH"], "WATA_SHADOW_DSN": shadow.dsn, "WATA_CONFIG_PATH": live.config}

            def replayed() -> str:
                return subprocess.run(held_here([programs, "replay", "capital_feed", "--day", f"{datetime.now(timezone.utc):%Y-%m-%d}"]),
                                      check=True, capture_output=True, text=True, env=environment).stdout

            before = place.sql("SELECT * FROM public.capital_bar_10s ORDER BY ts")
            report = replayed()
            print(report)
            compared = int(re.search(r"compared (\d+)", report)[1])
            assert compared == len(before) >= 3 and differences(report) == 0 and "6 quotes replayed" in report, report
            assert place.sql("SELECT * FROM public.capital_bar_10s ORDER BY ts") == before
            place.sql("UPDATE public.capital_bar_10s SET bid_high = bid_high + 1 WHERE ts = (SELECT min(ts) FROM public.capital_bar_10s)")
            report = replayed()
            print(report)
            assert differences(report) == 1 and "us100 bar" in report, report
    finally:
        place.close()


def test_the_shadow_recorder_keeps_the_live_recorders_bars(tmp_path, programs, queues):
    place = OwnDatabase(str(tmp_path / "app"))
    try:
        place.tables()
        place.seal("saxo.live.app", {"app_key": KEY, "app_secret": SECRET})
        with contextlib.ExitStack() as running, Market() as saxo, Telegram(recorder.TOKEN, recorder.CHAT) as telegram:
            login = Login(place)
            login.forget()
            login.put(saxo.login())
            live = Recorder(place, Runtime("python"), saxo, telegram).starts()
            running.callback(lambda: live.service.process.poll() is None and (live.service.process.kill(), live.service.process.wait()))
            live.follows()
            with open(live.service.config, encoding="utf-8") as written:
                config = json.load(written)
            shadow = Shadow(place, programs, str(tmp_path), running)
            beside = shadow.start("price_recorder", config, saxo, live._clock)
            until(lambda: beside.process.poll() is None and len(saxo.references("infoprices")) >= 6 or beside.process.poll() is not None, 40)
            assert beside.process.poll() is None, beside.output()[-3000:] + beside.log[-3000:]
            for bid in (5.20, 5.35, 5.10):
                live.in_the_next_ten_seconds()
                live.tells(211, Bid=bid, Ask=bid + 0.02)
                time.sleep(1)
                live.tells(211, Bid=bid + 0.05, Ask=bid + 0.07)
            live.in_the_next_ten_seconds()
            live.in_the_next_ten_seconds()
            assert beside.stop()[0] == 0, beside.output()[-3000:] + beside.log[-3000:]
            assert live.service.stop()[0] == 0
            before = place.sql("SELECT * FROM public.price_bar_10s ORDER BY instrument_id, ts")
            report = shadow.report("price_recorder")
            print(report)
            assert differences(report) == 0 and int(re.search(r"compared (\d+)", report)[1]) >= 8, report
            assert asked_to_change(saxo) and all("/infoprices/subscriptions" in one for one in asked_to_change(saxo))
            assert place.sql("SELECT * FROM public.price_bar_10s ORDER BY instrument_id, ts") == before
            # A live bar that closed elsewhere is found.
            place.sql("UPDATE public.price_bar_10s b SET bid_close = 7, bid_high = 7 FROM public.price_instrument i "
                      "WHERE i.id = b.instrument_id AND i.uic = 211 AND b.ts = (SELECT ts FROM public.price_bar_10s "
                      "WHERE instrument_id = i.id AND updates > 0 ORDER BY ts DESC LIMIT 1)")
            report = shadow.report("price_recorder")
            print(report)
            assert differences(report) == 1 and "211 bar" in report, report
    finally:
        place.close()


def the_schedulers(tmp_path, program, queues, planted: dict | None = None) -> str:
    """The close of the day and the report's request, by the live scheduler and by the shadow's."""
    for queue in DURABLE:
        queues.taken(queue)
    place = OwnDatabase(str(tmp_path / "app"))
    try:
        place.tables()
        place.seal("internal.token", {"token": TOKEN})
        with contextlib.ExitStack() as running, Scripted(lambda request: Answer(200, {"status": "success"})) as web:
            led, logs = clock.Clock(place.folder, NOW), os.path.join(place.folder, "live-log")
            changes = {"logging.persistant.log_path": logs, "trade.config.signal_polling.service_url": web.address,
                       "trade.rules.day_trading.close_position_time": "17:00"}
            live = place.start("scheduler", runtime=Runtime("python"), changes=changes, environment=led.environment)
            running.callback(lambda: live.process.poll() is None and (live.process.kill(), live.process.wait()))
            live_log = os.path.join(logs, "wata-scheduler", "wata-scheduler.log")
            written = lambda: open(live_log, encoding="utf-8").read() if os.path.exists(live_log) else ""  # noqa: SIM115
            until(lambda: "WATA scheduler is running" in written(), 30)
            with open(live.config, encoding="utf-8") as kept:
                config = changed_by(place, json.load(kept), planted)
            shadow = Shadow(place, program, str(tmp_path), running)
            beside = shadow.start("scheduler", config, None, led, logs=logs)
            shadow.ready(beside, "WATA scheduler is running")
            paris = lambda hour, minute, second=0: NOW.replace(hour=hour - 1, minute=minute, second=second)  # Paris is UTC+1 then
            led.shows(paris(16, 59, 59))
            until(lambda: "Sent internal signal" in written(), 20)
            time.sleep(3)  # the two logs are read every second
            led.shows(paris(17, 6))
            time.sleep(3)
            led.shows(paris(21, 59, 59))
            until(lambda: "Send message to channel trading-ops" in written(), 20)
            time.sleep(3)
            assert beside.stop()[0] == 0, beside.output()[-3000:] + beside.log[-3000:]
            assert live.stop()[0] == 0
            assert len(web.asked) == 1  # the live scheduler's close alone
            return shadow.report("scheduler")
    finally:
        place.close()


def test_the_shadow_scheduler_would_send_what_the_live_one_sends(tmp_path, programs, queues):
    report = the_schedulers(tmp_path, programs, queues)
    print(report)
    assert differences(report) == 0 and "compared 2, the same 2" in report, report


def test_a_difference_in_the_scheduler_is_found(tmp_path, programs, queues):
    report = the_schedulers(tmp_path, programs, queues, planted={"trade.rules.day_trading.close_position_time": "18:30"})
    print(report)
    assert differences(report) == 1 and "close-position" in report and "shadow: nothing" in report, report


def the_control_services(tmp_path, program, queues, planted: bool = False):
    """The live control service and the shadow look at one made-up Docker, or the shadow at another."""
    place = OwnDatabase(str(tmp_path / "app"))
    names = [*SERVICES.values(), "postgres", "service_control1"]
    try:
        place.tables()
        with contextlib.ExitStack() as running, Docker(names) as docker, Docker(names) as other:
            if planted:
                other.containers["trader1"] = container("trader1", Status="exited", Running=False)
            environment = around(place, docker.address)
            live = place.start("service_control", runtime=Runtime("python"), environment=environment).listening()
            running.callback(lambda: live.process.poll() is None and (live.process.kill(), live.process.wait()))
            with open(live.config, encoding="utf-8") as written:
                config = json.load(written)
            shadow = Shadow(place, program, str(tmp_path), running)
            docker.asked.clear()
            looked = other if planted else docker
            beside = shadow.start("service_control", config, None, clock.Clock(place.folder, NOW),
                                  {**environment, "WATA_CONTROL_DOCKER_SOCKET": looked.address, "WATA_SHADOW_CONTROL_URL": live.url})

            def rows() -> int:
                assert beside.process.poll() is None, beside.output()[-3000:] + beside.log[-3000:]
                try:
                    return place.sql("SELECT count(*) AS n FROM shadow.compared")[0]["n"]
                except Exception:  # the shadow has not made its table yet
                    return 0

            until(lambda: rows() >= len(SERVICES), 30)
            assert beside.stop()[0] == 0, beside.output()[-3000:]
            live.stop()
            assert {one.method for one in [*docker.asked, *other.asked]} == {"GET"}, "a restart was asked"
            return shadow.report("service_control")
    finally:
        place.close()


def test_the_shadow_control_service_says_of_the_containers_what_the_live_one_says(tmp_path, programs, queues):
    report = the_control_services(tmp_path, programs, queues)
    print(report)
    assert differences(report) == 0 and f"compared {len(SERVICES)}, the same {len(SERVICES)}" in report, report


def test_a_difference_in_the_control_service_is_found(tmp_path, programs, queues):
    report = the_control_services(tmp_path, programs, queues, planted=True)
    print(report)
    assert differences(report) == 1 and "container of trader" in report and "state=exited" in report, report
