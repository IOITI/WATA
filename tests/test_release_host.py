"""
The server's side of a deploy (src/release/host.py and watadeploy,
src/release/cli.py), over a Docker made up in memory: the pins, a plan read
from the server, applying it with its guards and readiness, a container that
does not stay up put back, the admin's requests, rollback, prune.
"""

import json
import os
import pathlib
import shutil
import signal
import subprocess
import sys

import pytest

from src.admin.release import outcome_said
from src.release import cli
from src.release import manifest as manifests
from src.release.host import (
    BACKTESTS,
    BACKUP_CONTAINER,
    HELD,
    NOT_READY,
    READY,
    ROLLED_BACK,
    SKIPPED,
    STUDIES,
    TOOLS_VARIABLE,
    DeployError,
    Docker,
    Host,
    Layout,
    pin_variable,
    read_pins,
    reclaimed,
    runtime_of,
    runtime_variable,
    version_of,
    write_pins,
)

OLD, NEW = "0.59.1", "0.61.0"
OLD_ID, NEW_ID = "sha256:" + "a" * 64, "sha256:" + "b" * 64
CONTAINERS = {"admin1": "admin", "trader1": "trader", "ta_engine1": "ta_engine", "price_recorder1": "price_recorder"}


def files_of(role: str, version: str) -> dict:
    shared = {"src/trade/rules.py": "r1", "src/start_python_script.sh": "s1"}
    own = {"admin": {"src/admin/app.py": "a1" if version == OLD else "a2"},
           "trader": {"src/trader/__init__.py": "t1"},
           "ta_engine": {"src/ta_engine/engine.py": "e1"},
           "price_recorder": {"src/price_recorder/__init__.py": "p1"}}[role]
    return {**shared, **own}


def change(docker, path: str, value: str, of: str = NEW) -> None:
    """A file of the newest release changed, and the code of every container that holds it."""
    found = docker.manifests[docker.images[f"wata-base:{of}"]["Id"]]
    for kept in pathlib.Path(docker.layout.manifests).glob("*"):
        kept.unlink()  # as another image: what one is made of is read once
    found["files"][path] = value
    for entry in found["containers"].values():
        if path in entry["files"]:
            entry["code"] = str(sorted((name, found["files"][name]) for name in entry["files"]))


def newer(host, version: str) -> str:
    """A newer release installed, its image's content that of the newest until now; its id."""
    docker, image_id = host.docker, "sha256:" + "d" * 64
    docker.images[f"wata-base:{version}"] = {"Id": image_id, "Config": {"Env": ["A=1"], "Cmd": ["start"]}}
    docker.images[f"wata-backup:{version}"] = {"Id": "sha256:" + "f" * 64, "Config": {}}
    # Without the Go programs the tests gave the one before: ``in_go`` gives this one its own.
    docker.manifests[image_id] = json.loads(json.dumps(docker.manifests[docker.images[f"wata-base:{NEW}"]["Id"]]))
    docker.manifests[image_id]["version"] = version
    for entry in docker.manifests[image_id]["containers"].values():
        entry.pop("go", None)
    shutil.copytree(os.path.join(host.layout.base, NEW), os.path.join(host.layout.base, version))
    pathlib.Path(host.layout.base, "VERSION").write_text(version)
    return image_id


def recreated(docker) -> list[str]:
    """The containers made again so far, in order."""
    return [call[2][-1] for call in docker.calls if call[0] == "compose" and call[2][:1] == ("up",)]


def read_again(host, image: str) -> None:
    """As another image: what one is made of is read once."""
    for kept in pathlib.Path(host.layout.manifests).glob(image.removeprefix("sha256:")[:12] + "*"):
        kept.unlink()


def in_go(host, container: str, *images, **files) -> None:
    """The images given one more thing: a Go program of the container's service, made of these files."""
    docker, files = host.docker, files or {"cmd/wata/main.go": "g1"}
    for image in images:
        read_again(host, image)
        found = docker.manifests[image]
        found["files"].update(files)
        found["platform"].update(go="go1.27.5", go_digest="gp")
        found["containers"][container]["go"] = {
            "files": sorted(files), "code": str(sorted(files.items())), "libraries": "gl", "distributions": {}}


def made_manifest(version: str) -> dict:
    files, containers = {}, {}
    for name, role in CONTAINERS.items():
        mine = files_of(role, version)
        files.update(mine)
        containers[name] = {"role": role, "files": sorted(mine), "code": str(sorted(mine.items())),
                            "libraries": "l", "distributions": {"fastapi": "1"}, "imports": []}
    return {"manifest": 1, "version": version, "files": files, "containers": containers,
            "platform": {"digest": "p", "python": "3.14.10", "node": "v24"}}


class Clock:
    def __init__(self):
        self.now = 1_800_000_000.0  # a Friday evening, 2027-01-15 08:00 UTC... the market is set per test

    def __call__(self):
        return self.now

    def sleep(self, seconds):
        self.now += seconds


class FakeDocker:
    """What Host asks of Docker, kept in memory."""

    def __init__(self, layout: Layout, clock: Clock):
        self.no_watactl = set()
        self.layout = layout
        self.clock = clock
        self.images = {f"wata-base:{NEW}": {"Id": NEW_ID, "Config": {"Env": ["A=1"], "Cmd": ["start"]}},
                       "wata-base:latest": {"Id": OLD_ID, "Config": {"Env": ["A=1"], "Cmd": ["start"]}},
                       f"wata-backup:{NEW}": {"Id": "sha256:" + "c" * 64, "Config": {}}}
        self.manifests = {OLD_ID: made_manifest(OLD), NEW_ID: made_manifest(NEW)}
        self.running = {}
        for name in [*CONTAINERS, BACKUP_CONTAINER]:
            self.running[name] = self._container(name, OLD_ID, "wata-base:latest" if name != BACKUP_CONTAINER
                                                 else "wata-backup:latest")
        self.calls = []
        self.positions = "0"
        self.beat = None
        self.started_rows = {}
        self.crash = set()        # images on which a container exits at once
        self.mute = set()         # containers never seen at work
        self.top = {"admin1": ["python -u /app/src/admin/__init__.py"], BACKUP_CONTAINER: ["sh /pg_backup.sh"]}
        self.config_refused = set()
        self.definitions = {}

    def _container(self, name, image_id, reference, language=None):
        return {"Id": name + "-id", "Image": image_id, "Name": f"/{name}",
                "Config": {"Image": reference, "Env": [f"WATA_RUNTIME={language or self.language(name)}"], "Labels": {
                    "com.docker.compose.service": name, "com.docker.compose.project": "deploy",
                    "com.docker.compose.project.config_files": f"{self.layout.base}/{OLD}/deploy/docker-compose.yml"}},
                "State": {"Running": True, "Restarting": False, "Status": "running",
                          "StartedAt": f"2027-01-15T07:00:00.{len(name):09d}Z"}}

    def language(self, name):
        """What compose makes of ${WATA_RUNTIME_<CONTAINER>:-python} with the pins as they are."""
        return read_pins(self.layout.pins).get(runtime_variable(name), "python")

    # the interface Host uses
    def project(self):
        return "deploy"

    def call(self, arguments, **_):
        self.calls.append(("call", tuple(arguments)))
        return subprocess.CompletedProcess(arguments, 0, "", "")

    def compose(self, version, arguments, *, files=None, timeout=300, check=True, env=None):
        self.calls.append(("compose", version, tuple(arguments), tuple(files or ())))
        if arguments[:2] == ["config", "--services"]:
            return subprocess.CompletedProcess(arguments, 0, "\n".join([*CONTAINERS, BACKUP_CONTAINER, "postgres1"]), "")
        if arguments[:1] == ["config"]:
            key = "old" if files else "new"
            services = self.definitions.get(key) or {name: {"environment": ["X=1"]} for name in
                                                     [*CONTAINERS, BACKUP_CONTAINER, "postgres1"]}
            return subprocess.CompletedProcess(arguments, 0, json.dumps({"services": services}), "")
        if arguments[:1] == ["up"]:
            # A variable given to the command counts before the same one of the pins' file.
            name, given = arguments[-1], {**read_pins(self.layout.pins), **(env or {})}
            reference, language = given[pin_variable(name)], given.get(runtime_variable(name), "python")
            image_id = self.images[reference]["Id"]
            container = self._container(name, image_id, reference, language)
            container["State"]["StartedAt"] = f"2027-01-15T09:{int(self.clock.now) % 60:02d}:00.000000001Z"
            if image_id in self.crash or (name, language) in self.crash:
                container["State"].update(Running=False, Status="exited", ExitCode=1)
            self.running[name] = container
            self.started_rows[CONTAINERS.get(name, name)] = container["State"]["StartedAt"]
            return subprocess.CompletedProcess(arguments, 0, "", "")
        return subprocess.CompletedProcess(arguments, 0, "", "")

    def containers(self):
        return {name: json.loads(json.dumps(found)) for name, found in self.running.items()}

    def inspect(self, name):
        found = self.running.get(name)
        return json.loads(json.dumps(found)) if found else None

    def image(self, reference):
        if reference.startswith("sha256:"):
            return next((image for image in self.images.values() if image["Id"] == reference), None)
        return self.images.get(reference)

    def manifest(self, image_id):
        self.calls.append(("manifest", image_id))
        return self.manifests[image_id]

    def psql(self, sql):
        if "turbo_data_position" in sql:
            return self.positions
        if "json_build_object" in sql:
            return self.beat
        def epoch(started):
            from src.release.guards import moment

            return None if started is None else str(moment(started).timestamp())

        assert "extract(epoch FROM" in sql, sql
        for role, started in self.started_rows.items():
            if f"'{role}'" in sql or f"{role}_state" in sql:
                container = next(name for name, found in CONTAINERS.items() if found == role)
                return None if role in self.mute or (container, runtime_of(self.running[container])) in self.mute else epoch(started)
        if "price_recorder_coverage" in sql:
            return None if "price_recorder" in self.mute else epoch(self.started_rows.get("price_recorder"))
        return None

    def consumers(self):
        return {"trading-ops": 1, "telegram_channel": 1}

    def processes(self, container):
        return self.top.get(container, [])

    def answers(self, container, url):
        return (False, "no answer yet") if container in self.mute else (True, "answering (200)")

    def tag(self, source, target):
        self.calls.append(("tag", source, target))
        self.images[target] = dict(self.image(source))

    def remove_image(self, reference):
        self.calls.append(("rm", reference))
        return self.images.pop(reference, None) is not None

    pruned = {"images": 4_857, "build_cache": 902_600_000}
    refuse_prune = False

    def prune_dangling_images(self):
        self.calls.append(("prune", "images"))
        return self.pruned["images"]

    def prune_build_cache(self):
        self.calls.append(("prune", "build_cache"))
        if self.refuse_prune:
            raise DeployError("docker builder prune failed: permission denied")
        return self.pruned["build_cache"]

    def runs_watactl(self, image):
        self.calls.append(("runs_watactl", image))
        return image not in self.no_watactl

    def check_config(self, image, runtime="python"):
        self.calls.append(("check_config", image, runtime))
        return (False, "ValueError: Missing required configuration sections: x") if image in self.config_refused else (
            True, "accepted")


@pytest.fixture
def server(tmp_path):
    return a_server(tmp_path)


def a_server(folder: pathlib.Path):
    base = folder / "wata"
    for version in (OLD, NEW, "0.58.0", "0.52.1"):
        deploy = base / version / "deploy"
        deploy.mkdir(parents=True, exist_ok=True)
        (deploy / "docker-compose.yml").write_text("services: {}\n")
        (deploy / "pg_backup.Dockerfile").write_text("FROM postgres:16-alpine\n")
        (deploy / "pg_backup.sh").write_text("echo dump\n")
    (base / "VERSION").write_text(NEW)
    (base / "etc").mkdir(exist_ok=True)
    # The market by WATA's hours: 02:00-16:00 in New York; the clock below is 03:00 there on a Friday.
    config = {"trade": {"config": {"general": {"timezone": "Europe/Paris"}},
                        "rules": [{"rule_type": "market_hours", "rule_config": {
                            "trading_start_hour": 2, "trading_end_hour": 16, "timezone": "America/New_York"}}]}}
    (base / "etc" / "config.json").write_text(json.dumps(config))
    layout = Layout(base=str(base))
    clock = Clock()
    docker = FakeDocker(layout, clock)
    lines = []
    host = Host(layout, docker, clock=clock, sleep=clock.sleep, out=lines.append)
    host.bootstrap()
    # A server past its first deploy: the backups on a release's own image.
    docker.images[f"wata-backup:{OLD}"] = {"Id": "sha256:" + "e" * 64, "Config": {}}
    pins = read_pins(layout.pins)
    pins[pin_variable(BACKUP_CONTAINER)] = f"wata-backup:{OLD}"
    write_pins(layout.pins, pins)
    return host, docker, clock, lines


def market(clock: Clock, open_: bool) -> None:
    # Friday 2027-01-15: 08:00 UTC is 03:00 in New York (open), 22:00 UTC is 17:00 (closed).
    clock.now = 1_768_464_000.0 + (8 if open_ else 22) * 3600


def test_the_first_pins_are_the_images_that_run_so_that_nothing_is_recreated(server):
    host, docker, _, _ = server
    pins = read_pins(host.layout.pins)
    del pins[pin_variable(BACKUP_CONTAINER)]
    write_pins(host.layout.pins, pins)
    host.bootstrap()
    pins = read_pins(host.layout.pins)
    assert pins[pin_variable("admin1")] == f"wata-base:{OLD}"
    assert docker.images[f"wata-base:{OLD}"]["Id"] == OLD_ID
    assert pins[pin_variable(BACKUP_CONTAINER)] == "wata-backup:before-" + "a" * 12
    assert pins[TOOLS_VARIABLE] == f"wata-base:{NEW}"
    assert not [call for call in docker.calls if call[0] == "compose" and call[2][:1] == ("up",)]
    # Bootstrapped twice, nothing changes.
    host.bootstrap()
    assert read_pins(host.layout.pins) == pins


def test_the_first_deploy_moves_the_backups_too_whose_image_names_no_release(server):
    host, docker, _, _ = server
    pins = read_pins(host.layout.pins)
    pins[pin_variable(BACKUP_CONTAINER)] = "wata-backup:before-" + "a" * 12
    write_pins(host.layout.pins, pins)
    _, steps = host.plan()
    backup = next(step for step in steps if step.container == BACKUP_CONTAINER)
    assert backup.kind == "change" and "unknown" in backup.reasons


def test_an_admin_only_release_goes_now_with_the_market_open_and_nothing_else_moves(server):
    host, docker, clock, lines = server
    market(clock, True)
    docker.positions = "1"
    record = host.apply()
    moved = {step["container"]: step for step in record["steps"]}
    assert set(moved) == {"admin1"} and moved["admin1"]["state"] == READY
    assert moved["admin1"]["before"] == f"wata-base:{OLD}" and moved["admin1"]["after"] == f"wata-base:{NEW}"
    ups = [call for call in docker.calls if call[0] == "compose" and call[2][:1] == ("up",)]
    assert ups == [("compose", NEW, ("up", "-d", "--no-deps", "--force-recreate", "--pull", "never", "admin1"), ())]
    assert docker.running["trader1"]["Image"] == OLD_ID
    assert read_pins(host.layout.pins)[pin_variable("admin1")] == f"wata-base:{NEW}"
    # A dump first, the history and the status written.
    assert ("call", ("exec", BACKUP_CONTAINER, "sh", "/pg_backup.sh", "now")) in docker.calls
    assert host.history()[-1]["steps"][0]["state"] == READY
    status = host.read_status()
    assert status["last"]["id"] == record["id"] and status["applying"] is None
    assert {entry["container"]: entry["kind"] for entry in status["containers"]}["admin1"] == "unchanged"


def test_a_change_of_the_trader_waits_for_the_close(server):
    host, docker, clock, _ = server
    change(docker, "src/trade/rules.py", "r2")
    market(clock, True)
    _, steps = host.plan()
    when = {step.container: step.when for step in steps}
    assert when["trader1"] == "pending" and when["price_recorder1"] == "pending"
    # They share src/trade/rules.py with the admin and the TA engine: the whole group waits.
    assert when["admin1"] == when["ta_engine1"] == "pending"
    market(clock, False)
    _, steps = host.plan()
    assert {step.container: step.when for step in steps}["trader1"] == "now"


def test_a_change_of_the_trader_goes_on_a_us_holiday_whatever_the_hour(server):
    host, docker, clock, _ = server
    change(docker, "src/trade/rules.py", "r2")
    # Thanksgiving 2026 at 13:00 UTC: a Thursday at 08:00 in New York, in WATA's hours, and a day nothing is traded.
    holiday = 1_795_698_000.0
    clock.now = holiday
    _, steps = host.plan()
    when = {step.container: step.when for step in steps}
    assert when["trader1"] == when["price_recorder1"] == when["admin1"] == when["ta_engine1"] == "now"
    # The Tuesday before, the same hour: it waits for the close.
    clock.now = holiday - 2 * 86400
    _, steps = host.plan()
    assert {step.container: step.when for step in steps}["trader1"] == "pending"
    # A position is held back for, holiday or not.
    clock.now = holiday
    docker.positions = "1"
    _, steps = host.plan()
    trader = next(step for step in steps if step.container == "trader1")
    assert trader.when == "pending" and "1 position open" in trader.held and "market" not in trader.held


def test_what_cannot_be_read_holds_the_trading_path_back(server):
    host, docker, clock, _ = server
    change(docker, "src/trade/rules.py", "r2")
    market(clock, False)
    docker.positions = None
    _, steps = host.plan()
    trader = next(step for step in steps if step.container == "trader1")
    assert trader.when == "pending" and "cannot be read" in trader.held


def test_the_admin_waits_for_its_backtests_and_its_agent(server):
    host, docker, clock, _ = server
    docker.top["admin1"] = ["python -u /app/src/admin/__init__.py", "python -u -m src.backtest.run --run x"]
    _, steps = host.plan()
    assert next(step for step in steps if step.container == "admin1").held == "1 backtest running"
    docker.top["admin1"] = ["python -u /app/src/admin/__init__.py"]
    conversation = os.path.join(host.layout.base, "var/lib/admin/agent/conversations/c1")
    os.makedirs(conversation)
    with open(os.path.join(conversation, "meta.json"), "w") as meta:
        json.dump({"status": "running"}, meta)
    _, steps = host.plan()
    assert "AI agent" in next(step for step in steps if step.container == "admin1").held


def test_a_pipe_left_where_watadeploy_reads_never_holds_it(server):
    # Containers write, as root, where these are: a named pipe no one writes to would hold a plan for good, and
    # an apply with the deploy's lock.
    import threading

    host, docker, clock, _ = server
    base = host.layout.base
    conversation = os.path.join(base, "var/lib/admin/agent/conversations/c1")
    os.makedirs(conversation)
    os.makedirs(os.path.join(base, "var/lib/admin/ta"))
    os.makedirs(os.path.join(base, "var/log/wata-scheduler"))
    for path in ("var/lib/admin/ta/rules.json", "var/lib/admin/agent/conversations/c1/meta.json",
                 "var/log/wata-scheduler/wata-scheduler.log"):
        os.mkfifo(os.path.join(base, path))
    planned = []
    thread = threading.Thread(target=lambda: planned.append(host.plan()), daemon=True)
    thread.start()
    thread.join(10)
    assert not thread.is_alive() and planned
    assert host._scheduler_line() is None
    # config.json made a pipe too: read as nothing, never waited on.
    os.remove(host.layout.config)
    os.mkfifo(host.layout.config)
    thread = threading.Thread(target=lambda: planned.append(host._config()), daemon=True)
    thread.start()
    thread.join(10)
    assert not thread.is_alive() and planned[-1] == {}


def test_a_container_that_does_not_stay_up_goes_back_and_the_rest_waits(server):
    host, docker, clock, _ = server
    change(docker, "src/trade/rules.py", "r2")
    market(clock, False)
    docker.crash.add(NEW_ID)
    docker.images[f"wata-base:{OLD}"] = docker.images["wata-base:latest"]
    record = host.apply()
    states = {step["container"]: step["state"] for step in record["steps"]}
    first = record["steps"][0]["container"]
    assert states[first] == ROLLED_BACK
    assert all(state == SKIPPED for name, state in states.items() if name != first)
    assert read_pins(host.layout.pins)[pin_variable(first)] == f"wata-base:{OLD}"
    assert cli._outcome(record) == 3


def test_a_container_not_seen_at_work_stops_the_apply_and_stays(server):
    host, docker, clock, _ = server
    docker.mute.add("admin1")
    record = host.apply()
    assert record["steps"][0]["state"] == NOT_READY
    assert read_pins(host.layout.pins)[pin_variable("admin1")] == f"wata-base:{NEW}"


def test_rollback_puts_the_last_apply_back(server):
    host, docker, clock, _ = server
    host.apply()
    record = host.rollback()
    assert [(step["container"], step["after"]) for step in record["steps"]] == [("admin1", f"wata-base:{OLD}")]
    assert read_pins(host.layout.pins)[pin_variable("admin1")] == f"wata-base:{OLD}"
    with pytest.raises(DeployError, match="Not moved by the last apply: trader1"):
        host.rollback(["trader1"])
    # Asked twice, it restarts nothing a second time.
    before = recreated(docker)
    with pytest.raises(DeployError, match="undone already"):
        host.rollback()
    assert recreated(docker) == before


def test_rollback_undoes_the_last_release_whatever_was_switched_since(server):
    host, docker, clock, _ = switched(server)
    host.apply()
    docker.images[f"wata-base:{OLD}"] = docker.image(OLD_ID)
    # A switch made, one refused, one that did not work: none is what a rollback undoes.
    assert host.runtime("ta_engine1", "go")["steps"][0]["state"] == READY
    with pytest.raises(DeployError):
        host.runtime("trader1", "go")
    docker.mute.add(("ta_engine1", "python"))
    assert host.runtime("ta_engine1", "python")["steps"][0]["state"] == ROLLED_BACK
    record = host.rollback()
    assert [(step["container"], step["state"], step["after"]) for step in record["steps"]] == [
        ("admin1", READY, f"wata-base:{OLD}")]
    assert host.runtimes()["ta_engine1"] == "go"


def test_a_container_in_go_is_rolled_back_in_go_and_from_the_image_it_runs(server):
    host, docker, clock, _ = server
    market(clock, False)
    docker.images[f"wata-base:{OLD}"] = docker.image(OLD_ID)
    host.apply()
    in_go(host, "admin1", NEW_ID)
    newest = newer(host, "0.62.0")
    in_go(host, "admin1", newest)
    assert host.runtime("admin1", "go")["steps"][0]["after"] == "wata-base:0.62.0"
    # The image before the last apply holds no Go: said, and nothing moves.
    assert cli.main(["rollback"], host=host) == 1
    record = host.history()[-1]
    assert record["steps"][0]["state"] == HELD and "watadeploy runtime admin1 python first" in record["steps"][0]["detail"]
    assert outcome_said(record).startswith("⚠️ WATA: 0.62.0 not rolled back")
    in_go(host, "admin1", OLD_ID)
    # It does not stay up there: back on the image it ran, not on the one the apply had put.
    docker.crash.add(OLD_ID)
    step, = host.rollback()["steps"]
    assert step["state"] == ROLLED_BACK and (step["before"], step["after"]) == ("wata-base:0.62.0", f"wata-base:{OLD}")
    assert docker.running["admin1"]["Image"] == newest and host.runtimes()["admin1"] == "go"


def test_a_rollback_held_back_is_not_said_done(server, capsys):
    host, docker, clock, _ = server
    change(docker, "src/trader/__init__.py", "t2")
    market(clock, False)
    host.apply(["trader1"])
    market(clock, True)
    assert cli.main(["rollback"], host=host) == 1
    said = outcome_said(host.history()[-1]).splitlines()
    assert said[0] == "⚠️ WATA: 0.61.0 not rolled back, by watadeploy" and "held back" in said[1]


def test_one_apply_at_a_time(server):
    host, _, _, _ = server
    with host.locked():
        with pytest.raises(DeployError, match="one at a time"):
            host.apply()


def _request(host: Host, clock: Clock, name: str = "0" * 32, **changes) -> str:
    request = {"id": name, "version": NEW, "containers": ["admin1"], "force": False, "asked_by": "operator",
               "asked_at": __import__("datetime").datetime.fromtimestamp(clock.now, __import__("datetime").timezone.utc)
               .isoformat()}
    request.update(changes)
    os.makedirs(host.layout.requests_in, exist_ok=True)
    path = os.path.join(host.layout.requests_in, f"{name}.json")
    with open(path, "w") as request_file:
        json.dump(request, request_file)
    return path


def test_a_request_of_the_admin_is_taken_out_of_its_reach_then_applied(server):
    host, docker, clock, _ = server
    path = _request(host, clock)
    assert host.serve_requests() == 1
    assert not os.path.exists(path)
    assert os.path.exists(os.path.join(host.layout.requests_kept, os.path.basename(path)))
    assert docker.running["admin1"]["Image"] == NEW_ID
    assert host.read_status()["requests"][0]["state"] == "done"
    assert host.history()[-1]["by"] == "admin (operator)"


@pytest.mark.parametrize("changes, said", [
    ({"version": OLD}, "newest release"),
    ({"containers": ["trader1"]}, "not waiting"),
    ({"containers": []}, "no container"),
    ({"asked_at": "2020-01-01T00:00:00+00:00"}, "too long ago"),
    ({"force": "yes"}, "not a request"),
    ({"shell": "rm -rf /"}, "not a request"),
])
def test_a_request_out_of_bounds_is_refused_and_said(server, changes, said):
    host, docker, clock, _ = server
    _request(host, clock, **changes)
    host.serve_requests()
    found = host.read_status()["requests"][0]
    assert found["state"] == "refused" and said in found["detail"]
    assert docker.running["admin1"]["Image"] == OLD_ID


def test_a_link_or_a_stranger_in_the_requests_folder_is_never_followed(server, tmp_path):
    host, docker, clock, _ = server
    secret = tmp_path / "secret.txt"
    secret.write_text('{"id": "x"}')
    os.makedirs(host.layout.requests_in, exist_ok=True)
    os.symlink(secret, os.path.join(host.layout.requests_in, "1" * 32 + ".json"))
    (tmp_path / "wata/var/lib/admin/deploy/requests/notes.txt").write_text("hello")
    host.serve_requests()
    assert host.read_status()["requests"][0]["state"] == "refused"
    assert os.listdir(host.layout.requests_in) == []
    assert secret.read_text() == '{"id": "x"}'


@pytest.mark.parametrize("replaced", ["requests", "deploy", "admin"])
def test_a_requests_folder_made_a_link_to_another_folder_is_never_entered(server, tmp_path, replaced):
    # The admin writes var/lib/admin, and five services mount var/lib whole: any part of the way may be a link.
    host, docker, clock, _ = server
    # Another folder of the host, where the path would lead through the link whichever part it replaced.
    elsewhere = tmp_path / "dumps"
    for folder in (elsewhere, elsewhere / "requests", elsewhere / "deploy" / "requests"):
        folder.mkdir(parents=True, exist_ok=True)
        (folder / "wata-2026-11-26.dump").write_text("a dump")
        (folder / ("2" * 32 + ".json")).write_text("{}")
    admin = tmp_path / "wata/var/lib/admin"
    link = {"requests": admin / "deploy" / "requests", "deploy": admin / "deploy", "admin": admin}[replaced]
    link.parent.mkdir(parents=True, exist_ok=True)
    os.symlink(elsewhere, link)
    before = sorted(str(path.relative_to(elsewhere)) for path in elsewhere.rglob("*"))

    assert host.serve_requests() == 0

    assert sorted(str(path.relative_to(elsewhere)) for path in elsewhere.rglob("*")) == before
    assert not os.path.exists(host.layout.requests_kept) or os.listdir(host.layout.requests_kept) == []
    assert docker.running["admin1"]["Image"] == OLD_ID


def test_a_folder_named_like_a_request_is_refused_and_the_next_served(server):
    host, docker, clock, _ = server
    os.makedirs(os.path.join(host.layout.requests_in, "4" * 32 + ".json"))
    path = _request(host, clock)
    os.utime(path, (clock.now + 1, clock.now + 1))

    assert host.serve_requests() == 2

    states = {entry["id"]: entry["state"] for entry in host.read_status()["requests"]}
    assert states["4" * 32] == "refused" and states["0" * 32] == "done"
    assert docker.running["admin1"]["Image"] == NEW_ID


# ── a service in the other language ──


def switched(server, container="ta_engine1"):
    """A server where the newest release holds the container's Go program, at a closed market."""
    host, docker, clock, lines = server
    market(clock, False)
    pins = read_pins(host.layout.pins)
    pins[pin_variable(container)] = f"wata-base:{NEW}"
    write_pins(host.layout.pins, pins)
    docker.running[container] = docker._container(container, NEW_ID, f"wata-base:{NEW}")
    in_go(host, container, NEW_ID)
    return host, docker, clock, lines


def test_a_service_is_run_in_go_then_in_python_again(server):
    host, docker, _, lines = switched(server)
    others = {name: found["Id"] + found["State"]["StartedAt"] for name, found in docker.running.items()}
    record = host.runtime("ta_engine1", "go")
    step, = record["steps"]
    assert record["kind"] == "runtime" and step["state"] == READY
    assert (step["runtime_before"], step["runtime_after"]) == ("python", "go")
    assert step["before"] == step["after"] == f"wata-base:{NEW}"
    # That container alone, its pin beside its image's.
    assert recreated(docker) == ["ta_engine1"]
    assert {name for name, found in docker.running.items() if found["Id"] + found["State"]["StartedAt"] != others[name]} \
        == {"ta_engine1"}
    assert read_pins(host.layout.pins)["WATA_RUNTIME_TA_ENGINE1"] == "go"
    assert docker.running["ta_engine1"]["Config"]["Env"] == ["WATA_RUNTIME=go"]
    assert "ta_engine1: python → go on wata-base:0.61.0" in lines
    status = {entry["container"]: entry for entry in host.read_status()["containers"]}
    assert status["ta_engine1"]["runtime"] == "go" and status["ta_engine1"]["kind"] == "unchanged"
    assert status["trader1"]["runtime"] == "python"
    assert host.runtime("ta_engine1", "go") == {"steps": []}
    # Back by the same command, and as if nothing had been.
    assert host.runtime("ta_engine1", "python")["steps"][0]["state"] == READY
    assert host.runtimes()["ta_engine1"] == "python"
    assert "WATA_RUNTIME_TA_ENGINE1" not in read_pins(host.layout.pins)
    assert docker.running["ta_engine1"]["Config"]["Env"] == ["WATA_RUNTIME=python"]


def test_a_service_goes_to_go_on_the_newest_release_and_back_with_its_newest_python(server):
    """A release that changes one language alone is nothing to a container that runs the other: the switch brings it."""
    host, docker, clock, _ = server
    market(clock, False)
    in_go(host, "ta_engine1", OLD_ID)
    in_go(host, "ta_engine1", NEW_ID, **{"cmd/wata/main.go": "g2"})
    assert {step.container: step.kind for step in host.plan()[1]}["ta_engine1"] == "unchanged"
    step, = host.runtime("ta_engine1", "go")["steps"]
    assert (step["state"], step["before"], step["after"]) == (READY, f"wata-base:{OLD}", f"wata-base:{NEW}")
    assert docker.running["ta_engine1"]["Image"] == NEW_ID
    assert read_pins(host.layout.pins)[pin_variable("ta_engine1")] == f"wata-base:{NEW}"
    # The other way: a fix of its Python alone, which nothing says to a container in Go.
    in_go(host, "ta_engine1", newer(host, "0.62.0"), **{"cmd/wata/main.go": "g2"})
    change(docker, "src/ta_engine/engine.py", "e2", of="0.62.0")
    assert {step.container: step.kind for step in host.plan()[1]}["ta_engine1"] == "unchanged"
    step, = host.runtime("ta_engine1", "python")["steps"]
    assert (step["state"], step["after"]) == (READY, "wata-base:0.62.0")


def test_a_change_that_waits_is_applied_before_a_service_goes_to_go_and_never_keeps_it_from_python(server):
    host, docker, clock, _ = server
    market(clock, False)
    in_go(host, "ta_engine1", OLD_ID, NEW_ID)
    change(docker, "src/ta_engine/engine.py", "e2")
    with pytest.raises(DeployError, match=r"0\.61\.0 changes ta_engine1.*watadeploy apply --services ta_engine1"):
        host.runtime("ta_engine1", "go", force=True)
    assert recreated(docker) == [] and host.runtimes()["ta_engine1"] == "python"
    assert host.apply(["ta_engine1"])["steps"][0]["state"] == READY
    assert host.runtime("ta_engine1", "go")["steps"][0]["state"] == READY
    # In Go, a release that changes it: the way back waits for nothing, on the image it runs.
    in_go(host, "ta_engine1", newer(host, "0.62.0"), **{"cmd/wata/main.go": "g2"})
    assert {step.container: step.kind for step in host.plan()[1]}["ta_engine1"] == "change"
    step, = host.runtime("ta_engine1", "python")["steps"]
    assert (step["state"], step["after"]) == (READY, f"wata-base:{NEW}")


def test_a_change_of_language_held_back_is_refused_and_written_down_nowhere(server, capsys):
    host, docker, clock, _ = switched(server, "trader1")
    market(clock, True)
    before = docker.running["trader1"]["State"]["StartedAt"]
    with pytest.raises(DeployError, match="trader1 is held back: .*market"):
        host.runtime("trader1", "go")
    market(clock, False)
    docker.positions = "1"
    with pytest.raises(DeployError, match="1 position open"):
        host.runtime("trader1", "go")
    assert cli.main(["runtime", "trader1", "go"], host=host) == 1 and "1 position open" in capsys.readouterr().err
    assert docker.running["trader1"]["State"]["StartedAt"] == before
    assert host.runtimes()["trader1"] == "python"
    assert host.history() == [] and "last" not in host.read_status()
    # Forced, it goes, and the history says so.
    record = host.runtime("trader1", "go", force=True)
    assert record["steps"][0]["state"] == READY and record["force"] is True


def test_a_position_opened_while_the_database_is_dumped_holds_a_change_of_language_back(server, monkeypatch):
    host, docker, _, _ = switched(server, "trader1")
    monkeypatch.setattr(host, "_dump", lambda: setattr(docker, "positions", "1"))
    assert cli.main(["runtime", "trader1", "go"], host=host) == 1
    record = host.history()[-1]
    assert record["steps"][0]["state"] == HELD and "1 position open" in record["steps"][0]["detail"]
    assert outcome_said(record).splitlines()[0] == "⚠️ WATA: trader1 not moved from Python to Go, on 0.61.0, by watadeploy"
    assert recreated(docker) == [] and host.runtimes()["trader1"] == "python"


def test_a_change_of_language_asks_first_whether_it_takes_the_configuration(server):
    host, docker, _, _ = switched(server)
    refused = {"go"}
    docker.check_config = lambda image, runtime="python": (runtime not in refused, "ValueError: Missing required x")
    with pytest.raises(DeployError, match=r"wata-base:0\.61\.0 would not start on config\.json in Go: ValueError: Missing required x"):
        host.runtime("ta_engine1", "go")
    assert recreated(docker) == [] and host.history() == []
    refused.clear()
    assert host.runtime("ta_engine1", "go")["steps"][0]["state"] == READY
    # The way back too, unless forced: a check that fails for its own reasons must not keep a service in Go.
    refused.add("python")
    with pytest.raises(DeployError, match="in Python"):
        host.runtime("ta_engine1", "python")
    assert host.runtime("ta_engine1", "python", force=True)["steps"][0]["state"] == READY


@pytest.mark.parametrize("how", ["crash", "mute"])
def test_a_service_that_does_not_work_in_go_goes_back_to_python(server, how):
    """Even one that runs without being seen at work: it was at work in the language it had."""
    host, docker, clock, _ = server
    market(clock, False)
    in_go(host, "ta_engine1", NEW_ID)
    pins = read_pins(host.layout.pins)
    getattr(docker, how).add(("ta_engine1", "go"))
    step, = host.runtime("ta_engine1", "go")["steps"]
    assert step["state"] == ROLLED_BACK and f"back on python on wata-base:{OLD}" in step["detail"]
    assert docker.running["ta_engine1"]["Config"]["Env"] == ["WATA_RUNTIME=python"]
    assert docker.running["ta_engine1"]["State"]["Running"] and host.runtimes()["ta_engine1"] == "python"
    # Its language and its image: on trial until it is at work, the pins never said them.
    assert docker.running["ta_engine1"]["Image"] == OLD_ID and read_pins(host.layout.pins) == pins


def test_a_container_that_comes_back_in_another_language_than_asked_is_no_change_of_language(server):
    """A compose that would let the pins' file count before the command's variables."""
    host, docker, _, _ = switched(server)
    compose = docker.compose
    docker.compose = lambda *arguments, env=None, **options: compose(*arguments, **options)
    step, = host.runtime("ta_engine1", "go")["steps"]
    assert step["state"] == ROLLED_BACK and f"made again in python on wata-base:{NEW} instead" in step["detail"]
    assert host.runtimes()["ta_engine1"] == "python"


# ── a command cut short ──


def test_a_change_of_language_stopped_by_hand_is_undone(server, monkeypatch, capsys):
    host, docker, _, _ = switched(server, "trader1")

    def stopped(*_):
        monkeypatch.undo()
        raise KeyboardInterrupt

    monkeypatch.setattr(host, "_until_ready", stopped)
    assert cli.main(["runtime", "trader1", "go"], host=host) == 3
    assert "stopped by hand" in capsys.readouterr().err
    assert docker.running["trader1"]["Config"]["Env"] == ["WATA_RUNTIME=python"]
    assert host.runtimes()["trader1"] == "python" and host.cut_short() == {}
    record = host.history()[-1]
    assert record["error"] == "cut short: stopped by hand" and record["steps"][0]["state"] == ROLLED_BACK
    assert host.read_status()["applying"] is None


# A watadeploy of its own on the same folders, killed while it watches the container it made again.
KILLED = """
import json, os, pathlib, signal, sys
import tests.test_release_host as made
folder, switched, command, arguments = json.loads(sys.argv[1])
server = made.a_server(pathlib.Path(folder))
if switched:
    made.switched(server, switched)
server[0]._until_ready = lambda *_: os.kill(os.getpid(), signal.SIGKILL)
getattr(server[0], command)(*arguments)
"""


def killed(host, docker, name: str, command: str, *arguments, language: str, switched: str | None = None) -> None:
    """``watadeploy`` killed while it watches ``name``: nothing it had still to do is done."""
    root = pathlib.Path(__file__).parents[1]
    asked = json.dumps([str(pathlib.Path(host.layout.base).parent), switched, command, arguments])
    done = subprocess.run([sys.executable, "-c", KILLED, asked], cwd=root, capture_output=True, text=True, timeout=60,
                          env={**os.environ, "PYTHONPATH": os.pathsep.join([str(root), str(root / "src")])})
    assert done.returncode == -signal.SIGKILL, done.stderr
    # What its Docker did: the container was made again, and runs.
    docker.running[name] = docker._container(name, NEW_ID, f"wata-base:{NEW}", language)
    docker.started_rows[CONTAINERS[name]] = docker.running[name]["State"]["StartedAt"]


def test_a_change_of_language_that_was_killed_is_seen_and_the_next_apply_puts_it_back(server):
    host, docker, _, lines = switched(server, "trader1")
    killed(host, docker, "trader1", "runtime", "trader1", "go", language="go", switched="trader1")
    # What the kill left: the pins on what worked, a status that says an apply runs, no line in the history.
    assert "WATA_RUNTIME_TRADER1" not in read_pins(host.layout.pins)
    assert host.read_status()["applying"]["steps"][0]["state"] == "starting" and host.history() == []
    # Any command says it over, once, and what the container runs.
    assert cli.main(["runtime"], host=host) == 0
    assert any(line.startswith("trader1: go, on trial when a switch was cut short: its pin says python") for line in lines)
    assert cli.main(["plan"], host=host) == 0 and cli.main(["status"], host=host) == 0
    status = host.read_status()
    assert status["applying"] is None and status["last"] == host.history()[-1] and len(host.history()) == 1
    assert status["last"]["error"] == "cut short: the command ended before it was done"
    assert status["last"]["steps"][0]["state"] == NOT_READY
    trader = {entry["container"]: entry for entry in status["containers"]}["trader1"]
    assert (trader["runtime"], trader["kind"], trader["when"]) == ("go", "change", "now")
    assert trader["reasons"] == {"language": "it runs Go and its pin says Python: a switch was cut short"}
    # The next apply puts it back in the language it was at work in.
    step = next(step for step in host.apply()["steps"] if step["container"] == "trader1")
    assert step["state"] == READY and docker.running["trader1"]["Config"]["Env"] == ["WATA_RUNTIME=python"]
    assert host.cut_short() == {}


@pytest.mark.parametrize("language", ["go", "python"])
def test_a_change_of_language_that_was_killed_may_be_asked_again_or_undone_by_its_own_command(server, language):
    host, docker, _, _ = switched(server, "trader1")
    killed(host, docker, "trader1", "runtime", "trader1", "go", language="go", switched="trader1")
    step, = host.runtime("trader1", language)["steps"]
    assert step["state"] == READY and step["runtime_after"] == language != step["runtime_before"]
    assert docker.running["trader1"]["Config"]["Env"] == [f"WATA_RUNTIME={language}"]
    assert host.runtimes()["trader1"] == language and host.cut_short() == {}
    # The one that was cut short was closed by the command that found it.
    assert [record["error"] for record in host.history() if "error" in record] == [
        "cut short: the command ended before it was done"]


def test_an_apply_that_was_killed_is_the_one_a_rollback_undoes(server):
    host, docker, _, _ = server
    killed(host, docker, "admin1", "apply", ["admin1"], language="python")
    assert host.read_status()["applying"] and host.history() == []
    docker.images[f"wata-base:{OLD}"] = docker.image(OLD_ID)
    step, = host.rollback()["steps"]
    assert (step["container"], step["state"], step["after"]) == ("admin1", READY, f"wata-base:{OLD}")
    assert docker.running["admin1"]["Image"] == OLD_ID


def test_an_apply_under_way_is_never_said_cut_short_by_who_reads_beside_it(server):
    host, _, _, _ = server
    with host.locked():
        host.write_status(applying={"id": "a", "done": False, "steps": []})
        host.write_status()
        assert host.read_status()["applying"]["id"] == "a" and host.history() == []
    host.write_status()
    assert host.read_status()["applying"] is None and host.history()[-1]["id"] == "a"


def test_a_connection_that_drops_ends_nothing_under_way(server, monkeypatch):
    host, _, _, _ = server
    before = signal.getsignal(signal.SIGHUP)
    with host.locked():
        assert signal.getsignal(signal.SIGHUP) == signal.SIG_IGN
    assert signal.getsignal(signal.SIGHUP) == before

    class Gone:
        def write(self, _):
            raise BrokenPipeError

        flush = write

    monkeypatch.setattr(sys, "stdout", Gone())
    said = Host(host.layout, host.docker)._out
    said("one")
    said("two")


def test_a_full_restart_cut_short_before_it_stopped_anything_moved_nothing(server, monkeypatch):
    host, docker, clock, _ = server
    market(clock, False)

    def stopped():
        raise KeyboardInterrupt

    monkeypatch.setattr(host, "_dump", stopped)
    with pytest.raises(KeyboardInterrupt):
        host.full()
    record = host.history()[-1]
    assert record["error"] == "cut short: stopped by hand" and {step["state"] for step in record["steps"]} == {SKIPPED}
    with pytest.raises(DeployError, match="moved no container"):
        host.rollback()


def test_a_service_that_stopped_in_go_goes_back_to_python_and_one_that_stopped_is_not_put_in_go(server):
    host, docker, _, _ = switched(server)
    assert host.runtime("ta_engine1", "go")["steps"][0]["state"] == READY
    docker.running["ta_engine1"]["State"].update(Running=False, Status="exited", ExitCode=1)
    assert host.runtime("ta_engine1", "python")["steps"][0]["state"] == READY
    assert docker.running["ta_engine1"]["State"]["Running"] and host.runtimes()["ta_engine1"] == "python"
    docker.running["ta_engine1"]["State"].update(Running=False, Status="exited", ExitCode=1)
    with pytest.raises(DeployError, match="ta_engine1 does not run here"):
        host.runtime("ta_engine1", "go")


def test_no_container_is_put_in_go_on_an_image_that_holds_no_go_version_of_it(server):
    host, docker, clock, _ = server
    market(clock, False)
    with pytest.raises(DeployError, match=f"wata-base:{NEW} holds no Go version of it"):
        host.runtime("trader1", "go", force=True)
    assert recreated(docker) == [] and host.history() == []
    assert host.runtimes()["trader1"] == "python"
    with pytest.raises(DeployError, match="Not a container of WATA's"):
        host.runtime("postgres1", "go")
    with pytest.raises(DeployError, match="Not a language"):
        host.runtime("trader1", "rust")


def test_a_container_in_go_never_moves_to_a_release_without_its_go_version(server):
    host, docker, clock, _ = switched(server, "trader1")
    host.runtime("trader1", "go")
    newest = newer(host, "0.62.0")
    trader = {step.container: step for step in host.plan()[1]}["trader1"]
    assert trader.kind == "change" and trader.reasons == {"unknown": "this release holds no Go version of it"}
    step = next(step for step in host.apply()["steps"] if step["container"] == "trader1")
    assert step["state"] == HELD
    assert step["detail"] == "wata-base:0.62.0 holds no Go version of it: watadeploy runtime trader1 python first"
    with pytest.raises(DeployError, match="holds no Go version of it"):
        host.full(force=True)
    assert docker.running["trader1"]["Image"] == NEW_ID
    # Its language kept when the release has it, the image alone moving.
    in_go(host, "trader1", newest, **{"cmd/wata/main.go": "g2"})
    step = next(step for step in host.apply()["steps"] if step["container"] == "trader1")
    assert step["state"] == READY and "runtime_after" not in step
    assert docker.running["trader1"]["Config"]["Env"] == ["WATA_RUNTIME=go"]
    assert docker.running["trader1"]["Config"]["Image"] == "wata-base:0.62.0"


def test_a_container_is_compared_in_the_language_it_runs(server):
    host, docker, clock, _ = switched(server)
    host.runtime("ta_engine1", "go")
    newest = newer(host, "0.62.0")
    in_go(host, "ta_engine1", newest)
    kinds = lambda: {step.container: step for step in host.plan()[1]}  # noqa: E731
    # A file of its Python changed: it runs none of it.
    change(docker, "src/ta_engine/engine.py", "e2", of="0.62.0")
    assert kinds()["ta_engine1"].kind == "unchanged"
    # A file of its Go changed: it alone is recreated for it.
    in_go(host, "ta_engine1", newest, **{"cmd/wata/main.go": "g2"})
    found = kinds()
    assert found["ta_engine1"].kind == "change" and found["ta_engine1"].reasons["code"] == ["cmd/wata/main.go"]
    assert found["trader1"].kind == "unchanged"
    # The Python it left runs nowhere: another version of it is nothing to say, another Go is optional.
    in_go(host, "ta_engine1", newest)
    docker.manifests[newest]["platform"].update(digest="p2", go_digest="gp2", go="go1.28.0")
    found = kinds()
    assert found["ta_engine1"].kind == "optional" and "Go 1.28.0" in str(found["ta_engine1"].reasons)
    assert "Python" in str(found["trader1"].reasons)


def test_a_fix_made_in_both_languages_moves_the_containers_of_both_together(server):
    """The trader in Go, what shares its rules in Python: its Go and their Python have no file in common."""
    host, docker, clock, _ = switched(server, "trader1")
    host.runtime("trader1", "go")
    newest = newer(host, "0.62.0")
    change(docker, "src/trade/rules.py", "r2", of="0.62.0")
    in_go(host, "trader1", newest, **{"cmd/wata/main.go": "g2"})
    market(clock, True)
    found = {step.container: step for step in host.plan()[1]}
    assert found["trader1"].reasons["code"] == ["cmd/wata/main.go"] and "market" in found["trader1"].held
    assert found["trader1"].group == found["admin1"].group is not None
    assert found["admin1"].when == "pending" and "trader1" in found["admin1"].held_with
    # A change of the Go alone is the trader's own: the admin, which changes too, need not wait for it.
    change(docker, "src/trade/rules.py", "r1", of="0.62.0")
    found = {step.container: step for step in host.plan()[1]}
    assert found["trader1"].when == "pending" and found["admin1"].when == "now"
    assert found["trader1"].group != found["admin1"].group


def test_the_admin_waits_for_its_children_in_go_too(server):
    host, docker, clock, _ = server
    # The programs its manifest gives it are the ones its guards look for; a download goes on where it was cut.
    children = {f"/bin/{name}" for name in manifests.CHILDREN["admin"]}
    assert children - {"/bin/wata-dukascopy"} == {name for name in BACKTESTS + STUDIES if "/bin/" in name}
    market(clock, False)
    docker.top["admin1"] = ["/app/bin/wata-admin", "/app/bin/wata-backtest --run x"]
    assert "backtest" in {step.container: step for step in host.plan()[1]}["admin1"].held
    docker.top["admin1"] = ["/app/bin/wata-admin", "/app/bin/wata-study"]
    assert "stud" in {step.container: step for step in host.plan()[1]}["admin1"].held


def test_five_changes_of_language_do_not_take_the_place_of_the_applies_a_rollback_may_need(server):
    host, docker, clock, _ = switched(server)
    host.apply()
    docker.images[f"wata-base:{OLD}"] = docker.image(OLD_ID)
    for language in ("go", "python") * 3:
        assert host.runtime("ta_engine1", language, dump=False)["steps"][0]["state"] == READY
    assert "rollback" in host.kept_releases(keep=0)[OLD]["why"]


def with_backtests(host, *images) -> None:
    """Images whose admin holds the Go program of the backtests."""
    for image in images:
        read_again(host, image)
        host.docker.manifests[image]["containers"]["admin1"]["files"].append("cmd/wata-backtest/main.go")


def test_the_backtests_have_a_language_of_their_own_which_the_admin_reads_as_it_starts(server):
    host, docker, clock, out = server
    market(clock, False)
    with pytest.raises(DeployError, match="holds no Go program to make backtests with"):
        host.runtime("backtests", "both")
    with_backtests(host, OLD_ID, NEW_ID)
    before = read_pins(host.layout.pins)
    step, = host.runtime("backtests", "both")["steps"]
    # The admin alone, on the image and in the language it had: what waits for the newest release still waits.
    assert (step["container"], step["state"], step["before"], step["after"]) == ("admin1", READY, *[f"wata-base:{OLD}"] * 2)
    assert (step["backtests_before"], step["backtests_after"]) == ("python", "both") and "runtime_after" not in step
    assert recreated(docker) == ["admin1"] and host.runtimes()["admin1"] == "python"
    assert read_pins(host.layout.pins) == {**before, "WATA_RUNTIME_BACKTESTS": "both"}
    assert outcome_said(host.history()[-1]).splitlines()[0] == (
        f"🚀 WATA: the backtests moved from Python to Python and Go, on {OLD}, by watadeploy")
    assert cli.main(["runtime"], host=host) == 0 and out[-2:] == ["backtests: both", "tools: python"]

    assert host.runtime("backtests", "both") == {"steps": []} and recreated(docker) == ["admin1"]
    # An apply leaves it, and so does a rollback.
    host.apply(["admin1"])
    assert read_pins(host.layout.pins)["WATA_RUNTIME_BACKTESTS"] == "both"
    host.rollback()
    assert cli.main(["runtime", "backtests", "python"], host=host) == 0
    assert "WATA_RUNTIME_BACKTESTS" not in read_pins(host.layout.pins)


def test_the_backtests_change_of_language_is_held_back_and_undone_as_the_others_are(server):
    host, docker, clock, _ = server
    with_backtests(host, OLD_ID)
    market(clock, False)
    docker.top["admin1"].append("/app/bin/wata-turbo-model calibrate --from 2027-01-04")
    with pytest.raises(DeployError, match="admin1 is held back: .*backtest"):
        host.runtime("backtests", "go")
    # One the admin only compares is nobody's: it is made again later.
    docker.top["admin1"][-1] = "python -u -m src.backtest.run --run /app/var/lib/backtests/_go/work/python"
    docker.top["admin1"].append("/app/bin/wata-study view --request /app/var/lib/backtests/_go/waiting/study-1-1/request.json")
    pins = read_pins(host.layout.pins)
    docker.mute.add("admin1")
    step, = host.runtime("backtests", "go")["steps"]
    assert step["state"] == "not_ready" and read_pins(host.layout.pins)["WATA_RUNTIME_BACKTESTS"] == "go"
    docker.mute.clear()
    host.runtime("backtests", "python")
    docker.crash.add(("admin1", "python"))
    step, = host.runtime("backtests", "go")["steps"]
    assert step["state"] == ROLLED_BACK and read_pins(host.layout.pins) == pins
    with pytest.raises(DeployError, match="Not a language of the backtests: rust"):
        host.runtime("backtests", "rust")
    with pytest.raises(DeployError, match="Not a language of WATA's: both"):
        host.runtime("trader1", "both")


def test_watadeploy_runtime_says_the_languages_and_changes_one(server):
    host, docker, _, lines = switched(server)
    assert cli.main(["runtime"], host=host) == 0
    assert "ta_engine1: python" in lines and "trader1: python" in lines
    assert cli.main(["runtime", "ta_engine1"], host=host) == 1
    assert cli.main(["runtime", "ta_engine1", "go"], host=host) == 0
    assert cli.main(["runtime", "ta_engine1", "go"], host=host) == 0 and "ta_engine1 runs go already" in lines
    lines.clear()
    assert cli.main(["runtime"], host=host) == 0 and "ta_engine1: go" in lines
    assert cli.main(["plan"], host=host) == 0
    assert any(line.startswith("  ta_engine1") and line.endswith("[Go]") for line in lines)
    docker.mute.add(("ta_engine1", "python"))
    assert cli.main(["runtime", "ta_engine1", "python"], host=host) == 3


def test_prune_keeps_the_newest_and_whatever_is_still_named(server):
    host, docker, _, _ = server
    docker.images["wata-base:0.52.1"] = {"Id": "sha256:" + "d" * 64}
    removed = host.prune(keep=2)
    # 0.61.0 and 0.59.1 are the newest two (and 0.59.1 is pinned); 0.58.0 is named by the containers' labels? no.
    assert "0.52.1" in removed and "0.58.0" in removed
    assert not os.path.isdir(os.path.join(host.layout.base, "0.52.1"))
    assert os.path.isdir(os.path.join(host.layout.base, OLD))
    assert ("rm", "wata-base:0.52.1") in docker.calls


def test_a_cleanup_prunes_the_old_releases_the_untagged_images_and_the_old_build_cache_and_says_it(server):
    host, docker, _, _ = server
    record = host.cleanup(keep=2, by="operator")

    assert "0.52.1" in record["removed"] and OLD not in record["removed"]
    assert (record["images_bytes"], record["build_cache_bytes"]) == (4_857, 902_600_000)
    assert ("prune", "images") in docker.calls and ("prune", "build_cache") in docker.calls
    assert host.read_status()["cleanup"]["id"] == record["id"] and record["by"] == "operator"


def test_a_cleanup_waits_for_no_apply_and_one_part_that_fails_leaves_the_others_done(server):
    host, docker, _, _ = server
    with host.locked():
        with pytest.raises(DeployError, match="one at a time"):
            host.cleanup()
    assert ("prune", "images") not in docker.calls
    assert "one at a time" in host.read_status()["cleanup"]["error"]

    docker.refuse_prune = True
    record = host.cleanup()
    assert record["images_bytes"] == 4_857 and record["build_cache_bytes"] is None
    assert record["errors"] == ["docker builder prune failed: permission denied"]


def test_docker_is_asked_for_the_untagged_images_and_the_build_cache_unused_for_a_day(tmp_path):
    asked = []

    def runner(arguments, **_):
        asked.append(arguments)
        said = "Deleted build cache objects:\nabc\n\nTotal reclaimed space: 902.6MB\n"
        return subprocess.CompletedProcess(arguments, 0, said if "builder" in arguments else "Total reclaimed space: 0B\n", "")

    docker = Docker(Layout(str(tmp_path)), binary="docker", runner=runner)
    assert docker.prune_build_cache() == 902_600_000
    assert docker.prune_dangling_images() == 0
    assert asked == [["docker", "builder", "prune", "--force", "--filter", "until=24h"],
                     ["docker", "image", "prune", "--force"]]
    # Never every image, nor every layer of the cache: without --all, Docker keeps what an image shares.
    assert all("--all" not in arguments and "-a" not in arguments for arguments in asked)


def test_what_docker_gave_back_is_read_from_the_words_of_either_prune():
    assert reclaimed("Deleted Images:\nuntagged: x\n\nTotal reclaimed space: 902.6MB\n") == 902_600_000
    # ``docker builder prune`` is buildx's once buildx is installed (Docker 29 on the server, 2026-11-19): a table,
    # then its total.
    buildx = ("ID\t\t\t\t\tRECLAIMABLE\tSIZE\t\tLAST ACCESSED\n"
              "oppbzsba4754y9p10okj7x0og\ttrue\t\t933.2MB\t\t2 days ago\n"
              "Total:\t1.527GB\n")
    assert reclaimed(buildx) == 1_527_000_000
    assert reclaimed("Total:\t0B\n") == 0
    # Nothing said is not nothing given back.
    assert reclaimed("") is None and reclaimed("ID RECLAIMABLE SIZE LAST ACCESSED\n") is None


def _history(host, *records):
    os.makedirs(host.layout.release, exist_ok=True)
    with open(host.layout.history, "a", encoding="utf-8") as history:
        for record in records:
            history.write(json.dumps(record) + "\n")


def test_a_release_is_kept_for_a_rollback_only_while_its_image_is_there_and_each_kept_one_says_why(server):
    host, docker, _, _ = server
    # The last apply moved the trader from 0.58.0, whose image is there, and the TA engine from 0.52.1, whose image
    # something else removed (the server's own nightly prune did so to 0.84.0-0.88.0, 2026-11-19).
    docker.images["wata-base:0.58.0"] = {"Id": "sha256:" + "f" * 64}
    _history(host, {"kind": "apply", "version": NEW, "steps": [
        {"container": "trader1", "before": "wata-base:0.58.0", "after": f"wata-base:{NEW}"},
        {"container": "ta_engine1", "before": "wata-base:0.52.1", "after": f"wata-base:{NEW}"}]})

    kept = host.kept_releases(keep=1)

    assert kept[NEW]["why"][0] == "newest" and "tools" in kept[NEW]["containers"]
    # The containers are pinned to OLD and were made from its compose files.
    assert kept[OLD]["why"] == ["pinned", "created"] and {"admin1", BACKUP_CONTAINER} <= set(kept[OLD]["containers"])
    assert kept["0.58.0"] == {"why": ["rollback"], "containers": ["trader1"]}
    assert "0.52.1" not in kept
    assert host.prune(keep=1) == ["0.52.1"]
    assert os.path.isdir(os.path.join(host.layout.base, "0.58.0"))


def test_a_cleanup_says_which_releases_are_left_so_that_the_page_offers_none_that_is_gone(server):
    host, docker, _, _ = server
    record = host.cleanup(by="operator")
    status = host.read_status()

    assert record["removed"] == ["0.52.1"]
    assert status["installed"] == [NEW, OLD, "0.58.0"] and status["prunable"] == []
    assert [(entry["version"], entry["why"]) for entry in status["kept"]] == [
        (NEW, ["newest", "pinned"]), (OLD, ["newest", "pinned", "created"]), ("0.58.0", ["newest"])]

    def silent():
        raise DeployError("docker ps failed: Cannot connect to the Docker daemon")

    docker.containers = silent
    assert host.releases_said() == {"installed": [NEW, OLD, "0.58.0"], "kept": None, "prunable": None}


def test_the_admin_may_ask_for_a_cleanup_and_nothing_else_of_it(server):
    host, docker, clock, _ = server
    _request(host, clock, name="2" * 32, action="cleanup", version=None, containers=None, force=None)
    host.serve_requests()
    # Only the fields of a cleanup.
    assert host.read_status()["requests"][0]["state"] == "refused"

    path = os.path.join(host.layout.requests_in, "3" * 32 + ".json")
    with open(path, "w") as request_file:
        json.dump({"id": "3" * 32, "action": "cleanup", "asked_by": "the Disk page",
                   "asked_at": __import__("datetime").datetime.fromtimestamp(
                       clock.now, __import__("datetime").timezone.utc).isoformat()}, request_file)
    host.serve_requests()
    status = host.read_status()
    assert status["requests"][0]["state"] == "done" and status["requests"][0]["cleanup"] == status["cleanup"]["id"]
    assert status["cleanup"]["by"] == "admin (the Disk page)" and ("prune", "build_cache") in docker.calls
    # An apply is untouched by it.
    assert docker.running["admin1"]["Image"] == OLD_ID

    _request(host, clock, name="4" * 32, action="reboot")
    host.serve_requests()
    assert host.read_status()["requests"][0]["state"] == "refused"


def test_watadeploy_prune_says_what_it_gave_back(server):
    host, docker, _, lines = server
    assert cli.main(["prune", "--keep", "2"], host=host) == 0
    assert any(line.startswith("Removed: ") and "0.52.1" in line for line in lines)
    assert "Given back, build cache: 902.6 MB" in lines


def test_config_json_checked_against_every_image_in_use(server):
    host, docker, _, _ = server
    docker.config_refused.add(f"wata-base:{OLD}")
    found = {entry["image"]: entry for entry in host.check_config()}
    assert found[f"wata-base:{OLD}"]["accepted"] is False
    assert set(found[f"wata-base:{OLD}"]["containers"]) == set(CONTAINERS)
    assert found[f"wata-base:{NEW}"]["accepted"] is True
    assert host.read_status()["config"]["images"]


def test_config_json_is_checked_by_the_language_that_will_read_it(server):
    host, docker, _, lines = switched(server)
    host.runtime("ta_engine1", "go")
    asked = {(entry["image"], entry["runtime"]): entry["containers"] for entry in host.check_config()}
    assert asked[(f"wata-base:{NEW}", "go")] == ["ta_engine1"]
    assert "ta_engine1" not in asked[(f"wata-base:{OLD}", "python")]
    assert (f"wata-base:{NEW}", "python") in asked  # the newest, as the Python services would read it
    assert cli.main(["check-config"], host=host) == 0
    assert f"wata-base:{NEW}, in Go (ta_engine1) accepts it" in lines


def test_a_compose_definition_is_compared_without_the_pins_and_with_the_infrastructures_image():
    before = {"image": "wata-base:0.59.1", "environment": ["A=1"], "depends_on": {"x": {}}}
    after = {"image": "wata-base:0.61.0", "environment": ["A=1"], "depends_on": {}}
    assert Host.compose_changes(before, after) == []
    assert Host.compose_changes({**before, "image": "traefik:v3.7.7"}, {**after, "image": "traefik:v3.7.8"},
                                pinned=False) == ["image"]
    assert Host.compose_changes(None, after) is None
    assert Host.compose_changes({}, after) == ["environment"]


def test_the_names_of_pins_and_releases():
    assert pin_variable("pg_backup1") == "WATA_IMAGE_PG_BACKUP1"
    assert version_of("wata-base:0.61.0") == "0.61.0"
    assert version_of("wata-base:0.59.1-abcdef123456") == "0.59.1"
    assert version_of("wata-base:latest") is None and version_of("wata-backup:before-abc") is None


def test_the_pins_file_is_written_whole_and_read_back(tmp_path):
    path = tmp_path / "release" / "images.env"
    write_pins(str(path), {"WATA_IMAGE_ADMIN1": "wata-base:0.61.0"})
    assert read_pins(str(path)) == {"WATA_IMAGE_ADMIN1": "wata-base:0.61.0"}
    assert path.read_text().startswith("# ")


def test_the_real_docker_commands_are_the_ones_meant(tmp_path):
    """The command lines the server runs: both env files, the release's folder, no pull, the exact psql."""
    seen = []

    def runner(command, **options):
        seen.append((command, options.get("cwd")))
        if command[1] == "exec" and command[2] == "postgres":
            return subprocess.CompletedProcess(command, 0, "3\n", "")
        if command[1] == "run" and "-c" in command:
            return subprocess.CompletedProcess(command, 1, "REFUSED ValueError: Missing required x\n", "")
        if command[1] == "top":
            # As Docker 29 answers, and only with the PID column asked for.
            if "pid,args" not in command:
                return subprocess.CompletedProcess(command, 1, "", "Error response from daemon: Couldn't find PID field in ps output")
            return subprocess.CompletedProcess(command, 0, "PID                 COMMAND\n1996182             python -u /app/src/admin/__init__.py\n"
                                               "1996190             python -u -m src.backtest.run --run x\n", "")
        return subprocess.CompletedProcess(command, 0, "", "")

    layout = Layout(base=str(tmp_path))
    docker = Docker(layout, binary="docker", runner=runner)
    docker.compose(NEW, ["up", "-d", "--no-deps", "--pull", "never", "admin1"])
    command, cwd = seen[-1]
    assert command[:6] == ["docker", "compose", "--env-file", f"{tmp_path}/.env", "--env-file",
                           f"{tmp_path}/release/images.env"]
    assert cwd == f"{tmp_path}/{NEW}/deploy"
    assert docker.psql("SELECT 1") == "3"
    assert seen[-1][0][:4] == ["docker", "exec", "postgres", "psql"]
    assert docker.check_config("wata-base:0.59.1") == (False, "ValueError: Missing required x")
    docker.check_config("wata-base:0.59.1", "go")
    assert seen[-1][0] == ["docker", "run", "--rm", "--network", "none", "-v", f"{tmp_path}/etc/config.json:/app/etc/config.json:ro",
                           "--entrypoint", "/app/bin/watactl", "wata-base:0.59.1", "check-config", "/app/etc/config.json"]
    docker.check_image("0.59.1")
    assert seen[-1][0][-2:] == ["-m", "src.release.check"]
    docker.check_image("0.59.1", ["trader1", "admin1"])
    assert seen[-1][0][-5:] == ["-m", "src.release.check", "--go-used", "trader1", "admin1"]
    docker.check_image("0.59.1", backtests_in_go=True)
    assert seen[-1][0][-3:] == ["-m", "src.release.check", "--backtests-in-go"]
    assert docker.runs_watactl("wata-base:0.59.1")
    assert seen[-1][0] == ["docker", "run", "--rm", "--network", "none", "--pull", "never", "--entrypoint", "/app/bin/watactl",
                           "wata-base:0.59.1", "--help"]
    assert docker.processes("admin1") == ["python -u /app/src/admin/__init__.py", "python -u -m src.backtest.run --run x"]


def test_watadeploy_says_the_plan_and_fails_on_a_container_that_did_not_come_back(server, capsys):
    host, docker, clock, lines = server
    assert cli.main(["plan"], host=host) == 0
    assert any(line.startswith("  admin1: code (1 file: src/admin/app.py) → now") for line in lines)
    docker.crash.add(NEW_ID)
    assert cli.main(["apply", "--services", "admin1"], host=host) == 3
    assert cli.main(["apply", "--services", "nobody1"], host=host) == 1


def programs(host, version=NEW, **bodies):
    """The newest release's programs for the server itself, each one that answers unless said otherwise."""
    folder = pathlib.Path(host.layout.base) / version / "bin"
    folder.mkdir(parents=True, exist_ok=True)
    for name in ("watadeploy", "watadisk", "watactl"):
        body = bodies.get(name, "#!/bin/sh\nexit 0\n")
        if body is not None:
            (folder / name).write_text(body)
            (folder / name).chmod(0o755)
    return folder


def test_the_servers_commands_are_put_in_go_by_a_pin_alone(server, capsys):
    host, docker, _, lines = server
    programs(host)
    assert cli.main(["runtime"], host=host) == 0 and lines[-1] == "tools: python"
    record = host.runtime("tools", "go")
    step, = record["steps"]
    assert record["kind"] == "runtime" and step["state"] == READY
    assert (step["runtime_before"], step["runtime_after"]) == ("python", "go")
    assert "WATA_TOOLS=python watadeploy runtime tools python" in step["detail"]
    assert read_pins(host.layout.pins)["WATA_RUNTIME_TOOLS"] == "go" and recreated(docker) == []
    assert host.read_status()["tools"] == "go" and host.history()[-1] == record
    assert host.runtime("tools", "go") == {"steps": []}
    assert cli.main(["runtime", "tools", "python"], host=host) == 0
    assert "WATA_RUNTIME_TOOLS" not in read_pins(host.layout.pins) and "tools" not in host.read_status()


@pytest.mark.parametrize("name, body", [
    ("watadeploy", None), ("watadisk", "#!/bin/sh\nexit 2\n"), ("watactl", "not a program\n"),
])
def test_the_servers_commands_stay_in_python_while_a_program_does_not_run(server, capsys, name, body):
    host, docker, _, _ = server
    programs(host, **{name: body})
    assert cli.main(["runtime", "tools", "go", "--force"], host=host) == 1
    assert f"bin/{name}" in capsys.readouterr().err and host.tools_language() == "python" and host.history() == []


def test_the_servers_commands_stay_in_python_on_an_image_without_watactl(server):
    host, docker, _, _ = server
    programs(host)
    docker.no_watactl.add(f"wata-base:{NEW}")
    with pytest.raises(DeployError, match="holds no watactl"):
        host.runtime("tools", "go")
    with pytest.raises(DeployError, match="Not a language of the server's commands"):
        host.runtime("tools", "both")
    assert host.tools_language() == "python"


# ── both: the admin's Go program in front of its Python one ──


def applied(host):
    """The admin brought to the newest release, which a change of language waits for."""
    assert host.apply(["admin1"])["steps"][0]["state"] == READY
    host.docker.calls.clear()


def test_the_admin_runs_in_both_languages_and_in_python_again(server):
    host, docker, clock, _ = server
    market(clock, False)
    in_go(host, "admin1", NEW_ID, **{"cmd/wata-admin/main.go": "g1"})
    applied(host)
    step, = host.runtime("admin1", "both")["steps"]
    assert (step["state"], step["runtime_before"], step["runtime_after"]) == (READY, "python", "both")
    assert recreated(docker) == ["admin1"]
    assert read_pins(host.layout.pins)["WATA_RUNTIME_ADMIN1"] == "both"
    assert docker.running["admin1"]["Config"]["Env"] == ["WATA_RUNTIME=both"]
    status = {entry["container"]: entry for entry in host.read_status()["containers"]}
    assert status["admin1"]["runtime"] == "both" and status["admin1"]["kind"] == "unchanged"
    assert host.runtime("admin1", "both") == {"steps": []}
    step, = host.runtime("admin1", "python")["steps"]
    assert (step["state"], step["runtime_before"], step["runtime_after"]) == (READY, "both", "python")
    assert "WATA_RUNTIME_ADMIN1" not in read_pins(host.layout.pins)


def test_no_other_container_runs_in_both_languages(server):
    host, docker, clock, _ = server
    market(clock, False)
    in_go(host, "ta_engine1", NEW_ID)
    with pytest.raises(DeployError, match="Not a language of WATA's: both"):
        host.runtime("ta_engine1", "both", force=True)
    assert recreated(docker) == [] and host.history() == []


def test_the_admin_is_not_run_in_both_without_its_go_version(server):
    host, docker, clock, _ = server
    market(clock, False)
    applied(host)
    with pytest.raises(DeployError, match="holds no Go version of it"):
        host.runtime("admin1", "both", force=True)
    assert recreated(docker) == [] and len(host.history()) == 1


@pytest.mark.parametrize("changed", ["src/admin/app.py", "cmd/wata-admin/main.go"])
def test_an_admin_in_both_is_changed_by_a_change_of_either_language(server, changed):
    host, docker, clock, _ = server
    market(clock, False)
    in_go(host, "admin1", OLD_ID, NEW_ID, **{"cmd/wata-admin/main.go": "g1"})
    applied(host)
    assert host.runtime("admin1", "both")["steps"][0]["state"] == READY
    newest = newer(host, "0.62.0")
    if changed.startswith("src/"):
        in_go(host, "admin1", newest, **{"cmd/wata-admin/main.go": "g1"})
        change(docker, changed, "p2", of="0.62.0")
    else:
        in_go(host, "admin1", newest, **{"cmd/wata-admin/main.go": "g2"})
    assert {step.container: step.kind for step in host.plan()[1]}["admin1"] == "change"
