import glob
import json
import os
import re
import subprocess
import sys

import pytest
import yaml

# Services that authenticate against the web server with its stored token.
# The token file lives under var/lib, so each of them must mount it: a service
# that can't read it silently generates a different token and gets 401s.
SERVICES_USING_THE_WEB_SERVER_TOKEN = ["web_server1", "trader1", "scheduler1"]


@pytest.fixture(scope="module")
def compose():
    with open("deploy/docker-compose.yml") as compose_file:
        return yaml.safe_load(compose_file)


@pytest.fixture(scope="module")
def compose_services(compose):
    return compose["services"]


# Each service's own key and every service's public one (src/vault/), both read-only.
KEYS = {"/app/keys/own": "ro", "/app/keys/public": "ro"}


def _container_paths(service):
    return [volume.split(":")[1].rstrip("/") for volume in service["volumes"]]


def _mount_modes(service):
    """Container path -> "ro" or "rw"."""
    modes = {}
    for volume in service["volumes"]:
        _, container_path, *options = volume.split(":")
        modes[container_path.rstrip("/")] = "ro" if "ro" in options else "rw"
    return modes


@pytest.mark.parametrize("service", SERVICES_USING_THE_WEB_SERVER_TOKEN)
def test_service_using_the_web_server_token_mounts_var_lib(compose_services, service):
    assert "/app/var/lib" in _container_paths(compose_services[service])


def test_admin_is_only_started_on_request(compose_services):
    assert compose_services["admin1"]["profiles"] == ["admin"]


def test_admin_mounts_the_token_directories_it_reads_but_not_all_of_var_lib(compose_services):
    container_paths = _container_paths(compose_services["admin1"])

    # It reads the web server's token file of before; Saxo's login it reads from PostgreSQL.
    assert "/app/var/lib/web_server" in container_paths
    assert "/app/var/lib/saxo_auth" not in container_paths
    assert "/app/var/lib/admin" in container_paths
    # var/lib also holds the PostgreSQL data files.
    assert "/app/var/lib" not in container_paths
    # The Docker socket would let a web-reachable container control the host.
    assert not any("docker.sock" in volume for volume in compose_services["admin1"]["volumes"])


def test_admin_mounts_the_config_directory_so_it_can_replace_the_file(compose_services):
    modes = _mount_modes(compose_services["admin1"])

    assert modes["/app/etc"] == "rw"
    # What else is kept in that directory is not the admin's to change.
    assert modes["/app/etc/rabbitmq"] == "ro"


def test_admin_can_read_every_log_but_only_write_its_own(compose_services):
    modes = _mount_modes(compose_services["admin1"])

    assert modes["/app/var/log"] == "ro"
    # Its log file and the audit trail.
    assert modes["/app/var/log/wata-admin"] == "rw"


def test_admin_writes_nowhere_else(compose_services):
    writable = sorted(path for path, mode in _mount_modes(compose_services["admin1"]).items() if mode == "rw")

    assert writable == [
        "/app/etc",
        "/app/var/lib/admin",
        # Backtests: their results, and the prices fetched for them.
        "/app/var/lib/backtests",
        "/app/var/lib/price_history",
        "/app/var/lib/web_server",
        "/app/var/log/wata-admin",
    ]


def test_price_recorder_is_only_started_on_request_and_reachable_by_nothing(compose_services):
    recorder = compose_services["price_recorder1"]

    assert recorder["profiles"] == ["recorder"]
    assert recorder["environment"] == ["WATA_APP_ROLE=price_recorder", "WATA_RUNTIME=${WATA_RUNTIME_PRICE_RECORDER1:-python}",
                                       "SAXO_REDIRECT_URL=${SAXO_REDIRECT_URL:-}"]
    # It serves nothing: no port, no route.
    assert "ports" not in recorder and "expose" not in recorder and "labels" not in recorder


def test_price_recorder_mounts_only_what_it_uses(compose_services):
    modes = _mount_modes(compose_services["price_recorder1"])

    assert modes == {
        "/app/var/log/wata-price-recorder": "rw",
        # The Saxo token it shares with, and renews like, the other services.
        "/app/var/lib/saxo_auth": "rw",
        "/app/var/lib/price_export": "rw",
        "/app/etc/config.json": "ro",
        **KEYS,
    }
    assert not any("docker.sock" in volume for volume in compose_services["price_recorder1"]["volumes"])


def test_no_trading_service_waits_for_the_price_recorder(compose_services):
    for name, service in compose_services.items():
        depends_on = service.get("depends_on") or {}
        assert "price_recorder1" not in depends_on, name


def test_the_capital_com_feed_is_only_started_on_request_and_reachable_by_nothing(compose_services):
    feed = compose_services["capital_feed1"]

    assert feed["profiles"] == ["capital"]
    # It serves nothing: no port, no route. Its live prices leave through RabbitMQ.
    assert "ports" not in feed and "expose" not in feed and "labels" not in feed
    for name, service in compose_services.items():
        assert "capital_feed1" not in (service.get("depends_on") or {}), name


def test_the_capital_com_login_is_handed_to_the_feed_alone_and_never_written_in_the_file(compose_services):
    variables = ("CAPITAL_API_KEY", "CAPITAL_IDENTIFIER", "CAPITAL_PASSWORD")

    assert compose_services["capital_feed1"]["environment"] == [
        "WATA_APP_ROLE=capital_feed", "WATA_RUNTIME=${WATA_RUNTIME_CAPITAL_FEED1:-python}",
        *(f"{name}=${{{name}:-}}" for name in variables),
    ]
    for name, service in compose_services.items():
        if name == "capital_feed1":
            continue
        assert not any("CAPITAL_" in str(variable) for variable in service.get("environment") or []), name
    example = open("deploy/.env.example", encoding="utf-8").read()
    for name in variables:
        assert f"# {name}=" in example


def test_the_outside_watchers_address_is_handed_to_the_position_monitor_alone(compose_services):
    assert compose_services["position_monitor1"]["environment"] == [
        "WATA_APP_ROLE=position_monitor", "WATA_RUNTIME=${WATA_RUNTIME_POSITION_MONITOR1:-python}",
        "SAXO_REDIRECT_URL=${SAXO_REDIRECT_URL:-}",
        "WATA_HEARTBEAT_URL=${WATA_HEARTBEAT_URL:-}",
    ]
    for name, service in compose_services.items():
        if name == "position_monitor1":
            continue
        assert not any("WATA_HEARTBEAT_URL" in str(variable) for variable in service.get("environment") or []), name
    assert "# WATA_HEARTBEAT_URL=" in open("deploy/.env.example", encoding="utf-8").read()


def test_the_capital_com_feed_mounts_only_what_it_uses(compose_services):
    modes = _mount_modes(compose_services["capital_feed1"])

    assert modes == {
        "/app/var/log/wata-capital-feed": "rw",
        # Its day files, which the admin reads through its own mount of the history of prices.
        "/app/var/lib/price_history/capital": "rw",
        "/app/etc/config.json": "ro",
        **KEYS,
    }
    assert not any("docker.sock" in volume for volume in compose_services["capital_feed1"]["volumes"])


def test_the_install_script_makes_the_folders_of_the_capital_com_feed():
    script = open("deploy/install_package.sh").read()

    assert 'mkdir -p "$APP_BASE_DIR/var/log/wata-capital-feed"' in script
    assert 'mkdir -p "$APP_BASE_DIR/var/lib/price_history/capital"' in script


def test_the_ta_engine_is_only_started_on_request_and_reachable_by_nothing(compose_services):
    engine = compose_services["ta_engine1"]

    assert engine["profiles"] == ["ta"]
    assert engine["environment"] == ["WATA_APP_ROLE=ta_engine", "WATA_RUNTIME=${WATA_RUNTIME_TA_ENGINE1:-python}"]
    # It serves nothing: no port, no route. Its signals leave through the web server.
    assert "ports" not in engine and "expose" not in engine and "labels" not in engine
    for name, service in compose_services.items():
        assert "ta_engine1" not in (service.get("depends_on") or {}), name


def test_the_ta_engine_has_room_for_its_runners_beyond_their_heaps(compose_services):
    # Its two runners' heaps, the native memory PineTS's compiles keep beside them, and the engine:
    # at 1024M, a shadow runner of 256 MB of heap held 729 MB and the container 768 MB.
    assert compose_services["ta_engine1"]["deploy"]["resources"]["limits"]["memory"] == "2560M"


def test_the_ta_engine_writes_only_its_log_and_reads_only_what_it_runs(compose_services):
    modes = _mount_modes(compose_services["ta_engine1"])

    assert modes == {
        "/app/var/log/wata-ta-engine": "rw",
        # The rules and scripts the admin keeps: not the rest of the admin's folder, its credentials.
        "/app/var/lib/ta": "ro",
        # The web server's token file of before, read until the internal token has its row.
        "/app/var/lib/web_server": "ro",
        "/app/etc/config.json": "ro",
        **KEYS,
    }
    hosts = {volume.split(":")[0] for volume in compose_services["ta_engine1"]["volumes"]}
    assert "../../var/lib/admin/ta" in hosts and "../../var/lib/admin" not in hosts
    assert not any("docker.sock" in volume for volume in compose_services["ta_engine1"]["volumes"])


def test_the_install_script_makes_the_folders_of_the_ta_engine():
    script = open("deploy/install_package.sh").read()

    assert 'mkdir -p "$APP_BASE_DIR/var/log/wata-ta-engine"' in script
    assert 'mkdir -p "$APP_BASE_DIR/var/lib/admin/ta"' in script
    assert "# COMPOSE_PROFILES=ta" in open("deploy/.env.example", encoding="utf-8").read()


def test_the_install_script_gives_the_operator_the_command_that_makes_mcp_tokens():
    script = open("deploy/install_package.sh").read()

    assert "cat << 'EOF' > /usr/local/bin/watamcptoken" in script
    assert 'exec watatool admin1 python -m src.admin.cli --mcp-token "$@"' in script
    assert "chmod +x /usr/local/bin/watamcptoken" in script
    assert "watamcptoken create <name>" in script


def test_the_mcp_tokens_stay_in_the_admins_folder_out_of_the_ta_engines_reach(compose_services):
    from src.admin.context import AdminSettings

    assert AdminSettings.mcp_tokens_path.startswith("/app/var/lib/admin/")
    assert _mount_modes(compose_services["admin1"])["/app/var/lib/admin"] == "rw"
    assert "/app/var/lib/admin" not in _mount_modes(compose_services["ta_engine1"])


def _runs_wata(service) -> bool:
    return "wata-base" in str(service.get("image")) and service.get("profiles") != ["tools"]


def test_every_wata_service_is_handed_dockers_stop(compose_services):
    services = {name: service for name, service in compose_services.items() if _runs_wata(service)}

    assert len(services) == 11
    for name, service in services.items():
        # tini as PID 1 hands SIGTERM to Python. Without it, a Python with no handler would ignore the
        # signal (PID 1 is spared what it does not handle) and Docker kill it once the time allowed is up.
        assert service.get("init") is True, name
    # The signal in hand (trader) and the sale under way (position monitor) are finished first.
    assert compose_services["trader1"]["stop_grace_period"] == "60s"
    assert compose_services["position_monitor1"]["stop_grace_period"] == "45s"


def test_each_container_runs_the_image_its_pin_names(compose_services):
    """/app/wata/release/images.env, read after .env by every command: watadeploy moves one container at a time."""
    from src.release.host import BACKUP_CONTAINER, TOOLS_VARIABLE, pin_variable
    from src.release.manifest import CONTAINERS

    for name in CONTAINERS:
        assert compose_services[name]["image"] == f"${{{pin_variable(name)}:-wata-base:latest}}", name
    assert compose_services[BACKUP_CONTAINER]["image"] == f"${{{pin_variable(BACKUP_CONTAINER)}:-wata-backup:latest}}"
    assert compose_services["vault_tools"]["image"] == f"${{{TOOLS_VARIABLE}:-wata-base:latest}}"


def test_each_container_runs_the_language_its_pin_names_python_without_one(compose_services):
    from src.release.host import runtime_variable
    from src.release.manifest import CONTAINERS

    for name in CONTAINERS:
        assert f"WATA_RUNTIME=${{{runtime_variable(name)}:-python}}" in compose_services[name]["environment"], name
    said = [line for service in compose_services.values() for line in service.get("environment") or []
            if line.startswith("WATA_RUNTIME=")]
    assert len(said) == len(CONTAINERS)
    # What the admin makes its backtests with is a pin of its own (src/admin/go_beside.py).
    of_the_backtests = f"WATA_RUNTIME_BACKTESTS=${{{runtime_variable('backtests')}:-python}}"
    assert [name for name, service in compose_services.items() if of_the_backtests in (service.get("environment") or [])] == ["admin1"]


def test_no_container_names_a_file_of_a_releases_folder(compose_services):
    """Every host path is under /app/wata whatever the release: a container left on an older release keeps
    its mounts when the newer one's files are what compose reads, and pruning a release's folder takes none."""
    for name, service in compose_services.items():
        for volume in service.get("volumes") or []:
            assert not volume.startswith("./"), (name, volume)


def test_the_start_script_hands_its_place_to_python():
    script = open("src/start_python_script.sh").read()
    starts = [line.strip() for line in script.splitlines() if "python -u" in line and not line.strip().startswith("#")]

    # A shell left in between would never pass Docker's stop on to Python.
    assert len(starts) == 11
    assert all(line.startswith("exec python -u ") for line in starts)


@pytest.fixture
def start(tmp_path):
    """The start script as an image runs it, with programs that say how they were started."""
    import subprocess

    script = tmp_path / "start.sh"
    script.write_text(open("src/start_python_script.sh").read().replace("/app/bin/", f"{tmp_path}/bin/"))
    (tmp_path / "bin").mkdir()
    for name in ("python", "wata-web-server", "wata-trader", "wata-admin"):
        (tmp_path / "bin" / name).write_text(f'#!/bin/bash\necho "{name} $$ $*"\n')
        (tmp_path / "bin" / name).chmod(0o755)

    def run(**environment):
        started = subprocess.Popen(["bash", str(script)], stdout=subprocess.PIPE, text=True,
                                   env={"PATH": f"{tmp_path}/bin:{os.environ['PATH']}", **environment})
        said = started.communicate(timeout=20)[0].strip()
        return started.returncode, said, started.pid

    return run


def test_the_start_script_starts_the_language_asked_for_in_its_own_place(start):
    code, said, pid = start(WATA_APP_ROLE="web_server", WATA_RUNTIME="go")
    # The program has the shell's own process: Docker's stop reaches it.
    assert (code, said) == (0, f"wata-web-server {pid}")
    for environment in ({}, {"WATA_RUNTIME": "python"}, {"WATA_RUNTIME": ""}):
        code, said, pid = start(WATA_APP_ROLE="trader", **environment)
        assert (code, said) == (0, f"python {pid} -u /app/src/trader/__init__.py")


def test_the_start_script_never_starts_one_language_for_want_of_the_other(start):
    code, said, _ = start(WATA_APP_ROLE="ta_engine", WATA_RUNTIME="go")
    assert code == 1 and "This image holds no Go version of ta_engine" in said
    code, said, _ = start(WATA_APP_ROLE="trader", WATA_RUNTIME="Go")
    assert code == 1 and "WATA_RUNTIME: Go" in said
    code, said, _ = start(WATA_RUNTIME="go")
    assert code == 1 and "WATA_APP_ROLE is not set" in said


def test_the_start_script_starts_the_admin_in_both_languages_and_no_other_container(start):
    code, said, pid = start(WATA_APP_ROLE="admin", WATA_RUNTIME="both")
    assert (code, said) == (0, f"wata-admin {pid} --both")
    code, said, _ = start(WATA_APP_ROLE="trader", WATA_RUNTIME="both")
    assert (code, said) == (1, "Only the admin runs in both languages (WATA_APP_ROLE is trader).")


def test_a_release_holds_its_go_programs_built_before_its_image(ci_jobs):
    package = open("package.sh").read()
    assert package.index("./go_build.sh") < package.index("cp -r ./bin _tmp_package/wata/$VERSION/") < package.index("zip -r")
    # Executable whatever the playbook made of the files' modes, and what an image is made of.
    assert "COPY --chmod=755 ./bin /app/bin" in open("Dockerfile").read()
    assert 'content Dockerfile requirements.txt VERSION bin src' in open("docker_build.sh").read()
    for job in ("image", "image-as-deployed"):
        steps = ci_jobs[job]["steps"]
        built = next(index for index, step in enumerate(steps) if "./go_build.sh" in step.get("run", ""))
        assert built < next(index for index, step in enumerate(steps) if "docker" in step.get("run", "")), job
        go = next(step for step in steps[:built] if step.get("uses", "").startswith("actions/setup-go@"))
        assert go["with"]["go-version-file"] == "go.mod"
    # What is wrong with the Go refuses CI's image, though no container runs it yet.
    checked = next(step["run"] for step in ci_jobs["image"]["steps"] if "src.release.check" in step.get("run", ""))
    assert "src.release.check --go-used" in checked


def _runs(job) -> str:
    return "\n".join(step.get("run", "") for step in job["steps"])


def test_ci_holds_the_go_to_the_answers_of_the_images_own_python(dockerfile, ci_jobs):
    # The C library's last digit and the words of a refusal are the image's: the same Python, on the same Debian.
    assert ci_jobs["answers"]["container"] == f"python:{_image_python(dockerfile)}"
    asked = _runs(ci_jobs["answers"])
    assert "conformance.reference check" in asked and "conformance.recording check" in asked and "WATA_REFERENCE=" in asked
    # At every change: the Go gives the answers kept, and the Python is the one that gave them.
    assert "go vet ./..." in _runs(ci_jobs["go"]) and "go test -race ./..." in _runs(ci_jobs["go"])
    assert "conformance.ledger check" in _runs(ci_jobs["files"])


def test_ci_looks_at_wata_from_outside(ci_jobs):
    job = ci_jobs["side-by-side"]
    parts = job["strategy"]["matrix"]["part"]
    run = next(step for step in job["steps"] if "pytest" in step.get("run", ""))

    assert run["run"] == "PYTHONPATH=./:src/ pytest ${{ matrix.part }}" and run["env"]["WATA_TEST_REQUIRE_LIVE"] == "1"
    assert job["services"] == ci_jobs["infrastructure"]["services"] == ci_jobs["services"]["services"]
    # A test that no part names would never run, and one that two name would run twice.
    ran = [path for part in parts for word in part.split() for name in glob.glob(word)
           for path in (glob.glob(f"{name}/**/test_*.py", recursive=True) if os.path.isdir(name) else [name])]
    assert sorted(ran) == sorted(glob.glob("conformance/**/test_*.py", recursive=True))
    assert all("--runtime go" in part for part in parts if "conformance/services" in part)
    assert "pytest conformance/services --runtime python" in _runs(ci_jobs["services"])


def test_the_checks_that_wait_for_a_change_know_what_they_look_at(workflows):
    for name in ("python.yml", "deploy.yml"):
        events = workflows[name][True]  # "on", as YAML 1.1 reads it
        assert "workflow_dispatch" in events and events["push"]["branches"] == ["main"]
        paths = events["push"]["paths"]
        assert paths == events["pull_request"]["paths"] and f".github/workflows/{name}" in paths
        for path in paths:
            assert glob.glob(path.removeprefix("!"), recursive=True), f"{name}: {path} names nothing"
    # What a deploy goes through.
    deploy = workflows["deploy.yml"][True]["push"]["paths"]
    for path in ("VERSION", "'*.sh'", "'deploy/**'", "'cmd/watadeploy/**'", "'internal/release/**'"):
        assert path.strip("'") in deploy, path


def test_ci_sees_a_service_stop_at_once_and_cleanly(ci_jobs):
    check = next(step["run"] for step in ci_jobs["image"]["steps"]
                 if step.get("name") == "A service stops at once and cleanly on Docker's stop")

    assert "--init" in check and "docker stop" in check and "WATA scheduler stopped" in check


def test_a_deploy_stops_nothing():
    with open("deploy/tools/ansible/playbooks/deploy_app.yml") as playbook:
        tasks = yaml.safe_load(playbook)[0]["tasks"]
    script = open("deploy/install_package.sh").read()
    install = script.split("# Create command wrappers")[0]

    assert not any("Stop the application" in task.get("name", "") for task in tasks)
    assert "docker compose down" not in open("deploy/tools/ansible/playbooks/deploy_app.yml").read()
    assert "docker compose down" not in install and "docker compose" not in install.replace("docker compose run", "")
    # Built, checked, keyed, named the newest, pinned: in that order, so that a release whose image fails its
    # checks leaves the running one as it was.
    named = "printf '%s' \"$VERSION\" > \"$APP_BASE_DIR/VERSION\""
    steps = ['"$VERSION_DIR/docker_build.sh"', 'deploy check-image "$VERSION"', "python -m src.vault keygen", named,
             "deploy bootstrap"]
    positions = [install.index(step) for step in steps]
    assert positions == sorted(positions)
    # The package no longer names the newest release itself.
    assert "cp ./VERSION _tmp_package/wata/\n" not in open("package.sh").read()
    assert "cp ./VERSION _tmp_package/wata/$VERSION/" in open("package.sh").read()


def test_the_start_script_knows_every_role_of_the_compose_file(compose_services):
    script = open("src/start_python_script.sh").read()
    roles = {
        variable.split("=", 1)[1]
        for service in compose_services.values()
        for variable in service.get("environment") or []
        if isinstance(variable, str) and variable.startswith("WATA_APP_ROLE=")
    }

    assert "price_recorder" in roles
    for role in roles:
        assert f'"{role}")' in script, role


# ── The credentials' keys ──


def _role(service) -> str | None:
    for variable in service.get("environment") or []:
        if isinstance(variable, str) and variable.startswith("WATA_APP_ROLE="):
            return variable.split("=", 1)[1]
    return None


def test_each_service_is_given_its_own_key_and_no_other(compose_services):
    from src.vault.keys import ROLES

    given = {}
    for name, service in compose_services.items():
        private = [volume for volume in service.get("volumes") or [] if volume.startswith("../../keys/") and "/public" not in volume]
        if _role(service) in ROLES:
            assert private == [f"../../keys/{_role(service)}:/app/keys/own:ro"], name
            assert "../../keys/public:/app/keys/public:ro" in service["volumes"], name
            given[_role(service)] = name
        else:
            # The control service, PostgreSQL, RabbitMQ, Traefik, the backups and the tools: no private key.
            assert private == [], name
    assert sorted(given) == sorted(ROLES)
    # The keys are nowhere else: not under var/lib, which five services mount whole, nor etc.
    for name, service in compose_services.items():
        for volume in service.get("volumes") or []:
            assert not volume.startswith(("../../var/lib/keys", "../../etc/keys")), name


def test_the_services_that_read_no_database_before_wait_for_it_now(compose_services):
    for name in ("telegram1", "scheduler1", "watchlist_manager1"):
        assert compose_services[name]["depends_on"]["postgres1"] == {"condition": "service_healthy"}, name


def test_the_credentials_are_moved_by_a_tool_run_by_hand_that_holds_no_private_key(compose_services):
    tools = compose_services["vault_tools"]

    assert tools["profiles"] == ["tools"]
    assert tools["entrypoint"] == ["python", "-m", "src.vault"] and tools["command"] == ["migrate", "--dry-run"]
    modes = _mount_modes(tools)
    # .env is read as lines, never run, and never written.
    assert modes["/app/wata.env"] == "ro" and modes["/app/keys/public"] == "ro"
    assert "/app/keys/own" not in modes
    assert "ports" not in tools and "labels" not in tools
    # Run with every service stopped, at a deploy: it starts the database itself.
    assert tools["depends_on"]["postgres1"] == {"condition": "service_healthy"}


def test_the_install_script_gives_the_operator_the_command_that_moves_the_credentials():
    script = open("deploy/install_package.sh").read()

    assert "cat << 'EOF' > /usr/local/bin/watavault" in script
    assert ('exec docker compose --env-file "$APP_BASE/.env" --env-file "$APP_BASE/release/images.env" '
            '--profile tools run --rm vault_tools "$@"') in script
    # Saxo's login is written back by a container that can open it.
    assert "exec watatool trader1 python -m src.vault export-saxo" in script
    assert "chmod +x /usr/local/bin/watavault" in script


def test_the_servers_commands_run_on_the_newest_release_in_a_container_of_their_own():
    script = open("deploy/install_package.sh").read()
    tool = script.split("cat << 'EOF' > /usr/local/bin/watatool")[1].split("\nEOF\n")[0]

    assert '"$VARIABLE=wata-base:$VERSION"' in tool
    # Its mounts and key, never its dependencies, and never one of Traefik's servers: a container of the web
    # server's taking part of TradingView's webhooks would answer none of them.
    assert "run --rm --no-deps --label traefik.enable=false" in tool
    for wrapper, line in (("watasaxoauth", "exec watatool trader1 python -m src.saxo_authen.cli"),
                          ("watawebtoken", "exec watatool web_server1 python -m src.web_server.cli $OPTIONS"),
                          ("wataadminpasswd", "exec watatool admin1 python -m src.admin.cli --set-password"),
                          ("watamcptoken", 'exec watatool admin1 python -m src.admin.cli --mcp-token "$@"'),
                          ("wataprices", 'exec watatool price_recorder1 python -m src.price_recorder.probe "$@"'),
                          ("wataprices", 'exec watatool price_recorder1 python -m src.price_recorder.tradable_probe "$@"')):
        assert line in script.split(f"/usr/local/bin/{wrapper}\n")[1].split("\nEOF\n")[0], wrapper


def test_every_compose_command_of_the_server_reads_the_pins_after_env():
    script = open("deploy/install_package.sh").read()
    # The shadows' own project has no pin: they always run the newest release (docker-compose.shadow.yml).
    lines = [line for line in script.splitlines() if "docker compose" in line and not line.lstrip().startswith("#")
             and "-f docker-compose.shadow.yml" not in line]

    assert len(lines) >= 5
    for line in lines:
        assert "release/images.env" in line or "PINS_FILE" in line or line.rstrip().endswith("\\"), line
    start = script.split("> /usr/local/bin/watastart")[1].split("\nEOF\n")[0]
    assert 'PINS_FILE="\\$APP_BASE/release/images.env"' in start
    # What exists is never recreated by a start: watadeploy recreates, one container at a time.
    assert "up -d --no-recreate" in start


def test_the_admins_requests_and_config_changes_reach_watadeploy_through_systemd():
    from src.release.host import Layout

    script = open("deploy/install_package.sh").read()
    requests = script.split("/etc/systemd/system/watadeploy-requests.path")[1].split("\nEOF\n")[0]
    served = script.split("/etc/systemd/system/watadeploy-requests.service")[1].split("\nEOF\n")[0]
    config = script.split("/etc/systemd/system/watadeploy-config.path")[1].split("\nEOF\n")[0]

    assert f"DirectoryNotEmpty={Layout().requests_in}" in requests
    assert "ExecStart=/usr/local/bin/watadeploy serve-requests" in served and "Type=oneshot" in served
    assert f"PathChanged={Layout().config}" in config
    assert "systemctl enable --now watadeploy-requests.path watadeploy-config.path" in script


def test_the_disk_is_sampled_every_hour_on_the_host_and_only_read_by_the_admin(compose_services):
    from src.disk.collect import BASE, FOLDER
    from src.admin.disk import DISK_PATH

    script = open("deploy/install_package.sh").read()
    wrapper = script.split("/usr/local/bin/watadisk\n")[1].split("\nEOF\n")[0]
    timer = script.split("/etc/systemd/system/watadisk.timer")[1].split("\nEOF\n")[0]
    service = script.split("/etc/systemd/system/watadisk.service")[1].split("\nEOF\n")[0]

    # On the server's own python3, from the newest release, as watadeploy.
    assert 'PYTHONPATH="$VERSION_DIR" exec python3 -m src.disk.collect "$@"' in wrapper
    assert "OnCalendar=*-*-* *:07:00" in timer and "Persistent=true" in timer
    # Never in the trading services' way.
    assert "ExecStart=/usr/local/bin/watadisk now" in service and "Type=oneshot" in service
    assert "Nice=19" in service and "IOSchedulingClass=idle" in service
    assert "watadisk.timer" in script.split("systemctl enable --now")[1].splitlines()[0]
    # What the collector writes is what the admin reads, and only reads.
    assert f"mkdir -p {BASE}/{FOLDER}" in script
    assert _mount_modes(compose_services["admin1"])[DISK_PATH] == "ro"
    assert f"../../{FOLDER}:{DISK_PATH}:ro" in compose_services["admin1"]["volumes"]
    # The scheduler reads it through the whole of var/lib, which it mounts already.
    assert "/app/var/lib" in _container_paths(compose_services["scheduler1"])


def test_the_install_script_makes_the_keys_once_for_root_alone():
    script = open("deploy/install_package.sh").read()

    keygen = 'docker run --rm -v "$APP_BASE_DIR/keys:/keys" "wata-base:$VERSION" python -m src.vault keygen --root /keys'
    assert keygen in script
    # After the image it runs in is built and checked, and after the playbook loosened /app/wata.
    assert script.index('"$VERSION_DIR/docker_build.sh"') < script.index(keygen)
    assert 'find "$APP_BASE_DIR/keys" -name private.key -exec chmod 600 {} +' in script
    assert 'chmod 700 "$APP_BASE_DIR/keys" "$APP_BASE_DIR/keys"/*' in script


def test_the_saxo_redirect_is_the_servers_given_to_who_logs_in_and_to_the_admin(compose_services):
    told = sorted(
        name for name, service in compose_services.items()
        if "SAXO_REDIRECT_URL=${SAXO_REDIRECT_URL:-}" in (service.get("environment") or [])
    )

    assert told == ["admin1", "position_monitor1", "price_recorder1", "trader1", "watchlist_manager1"]
    assert "# SAXO_REDIRECT_URL=" in open("deploy/.env.example", encoding="utf-8").read()


def test_the_admin_is_told_the_api_domain_for_the_webhooks_address(compose_services):
    assert "WATA_API_DOMAIN=${API_DOMAIN:-}" in compose_services["admin1"]["environment"]


# ── The control service ──


def test_only_traefik_and_the_control_service_hold_dockers_socket(compose_services):
    holders = sorted(
        name for name, service in compose_services.items()
        if any("docker.sock" in volume for volume in service.get("volumes") or [])
    )

    # Read-only or not, the socket answers anything: the control service's code is what limits it.
    assert holders == ["service_control1", "traefik"]


def test_the_control_service_is_reached_by_the_admin_alone(compose, compose_services):
    control = compose_services["service_control1"]
    on_control_net = sorted(name for name, service in compose_services.items() if "control-net" in (service.get("networks") or []))

    assert on_control_net == ["admin1", "service_control1"]
    # No route out of that network, and nothing published or routed by Traefik.
    assert compose["networks"]["control-net"] == {"internal": True}
    assert control["networks"] == ["control-net"]
    assert "ports" not in control and "expose" not in control and "labels" not in control
    # Started with the admin, which is what it serves.
    assert control["profiles"] == ["admin"]
    assert control["environment"] == ["WATA_APP_ROLE=service_control", "WATA_RUNTIME=${WATA_RUNTIME_SERVICE_CONTROL1:-python}"]
    assert control["init"] is True


def test_the_control_service_writes_only_its_log(compose_services):
    assert _mount_modes(compose_services["service_control1"]) == {
        "/var/run/docker.sock": "rw",
        "/app/var/log/wata-service-control": "rw",
    }


def test_the_control_services_token_is_handed_to_it_and_the_admin_alone(compose, compose_services):
    holders = sorted(name for name, service in compose_services.items() if "service_control_token" in (service.get("secrets") or []))

    assert holders == ["admin1", "service_control1"]
    assert compose["secrets"]["service_control_token"] == {"file": "../../var/lib/service_control/token"}
    # Its folder is no container's: the token reaches the two only as a secret, read-only.
    for name, service in compose_services.items():
        assert not any("var/lib/service_control" in volume for volume in service.get("volumes") or []), name


def test_traefik_reaches_the_admin_on_trade_net_alone(compose_services):
    admin = compose_services["admin1"]

    assert admin["networks"] == ["trade-net", "control-net"]
    # On two networks, Traefik would otherwise route to whichever address it finds first.
    assert "traefik.docker.network=${COMPOSE_PROJECT_NAME:-deploy}_trade-net" in admin["labels"]


def test_the_install_script_makes_the_control_services_token_once_for_root_alone():
    script = open("deploy/install_package.sh").read()

    assert 'mkdir -p "$APP_BASE_DIR/var/lib/service_control"' in script
    assert 'mkdir -p "$APP_BASE_DIR/var/log/wata-service-control"' in script
    assert 'if [ ! -s "$CONTROL_TOKEN" ]; then' in script
    assert '(umask 077 && openssl rand -hex 32 > "$CONTROL_TOKEN")' in script
    assert 'chmod 600 "$CONTROL_TOKEN"' in script


def test_admin_is_routed_on_its_own_domain_behind_its_own_allowlist(compose_services):
    labels = compose_services["admin1"]["labels"]

    assert any("routers.admin.rule=Host(`${ADMIN_DOMAIN" in label for label in labels)
    assert any("admin-ip-allowlist.ipallowlist.sourcerange=${ADMIN_ALLOWED_IPS" in label for label in labels)
    middlewares = next(label for label in labels if "routers.admin.middlewares=" in label)
    assert "admin-ip-allowlist" in middlewares
    # Not the allowlist of the webhook route, which contains TradingView's servers.
    assert "api-ip-whitelist" not in middlewares


def _routers(compose_services):
    """Router name -> {setting: value}, from the Traefik labels of every service."""
    routers = {}
    prefix = "traefik.http.routers."
    for service in compose_services.values():
        for label in service.get("labels") or []:
            if label.startswith(prefix):
                key, value = label[len(prefix):].split("=", 1)
                name, setting = key.split(".", 1)
                routers.setdefault(name, {})[setting] = value
    return routers


def test_second_https_port_stays_on_the_machine_unless_asked(compose_services):
    traefik = compose_services["traefik"]

    assert "--entrypoints.adminsecure.address=:8443" in traefik["command"]
    # Published on the loopback address by default: an upgrade opens nothing.
    assert "${ADMIN_PORT:-127.0.0.1:8443}:8443" in traefik["ports"]
    assert not any(port.endswith(":8443") and not port.startswith("${ADMIN_PORT") for port in traefik["ports"])


def test_http_and_https_ports_of_the_server_are_80_and_443_unless_asked(compose_services):
    traefik = compose_services["traefik"]

    assert "${HTTP_PORT:-80}:80" in traefik["ports"]
    assert "${HTTPS_PORT:-443}:443" in traefik["ports"]
    # The ports inside the container stay the same: the routes and the redirection name them.
    assert "--entrypoints.web.address=:80" in traefik["command"]
    assert "--entrypoints.websecure.address=:443" in traefik["command"]
    assert len(traefik["ports"]) == 3


def test_http_is_redirected_to_the_port_https_is_published_on(compose_services):
    # The name of the entrypoint would send browsers to 443 whatever HTTPS_PORT says.
    assert (
        "--entrypoints.web.http.redirections.entryPoint.to=:${HTTPS_PORT:-443}"
        in compose_services["traefik"]["command"]
    )


def test_the_install_script_opens_the_ports_of_the_env_file():
    script = open("deploy/install_package.sh").read()

    assert 'sudo ufw allow "$HTTP_PORT/tcp"' in script
    assert 'sudo ufw allow "$HTTPS_PORT/tcp"' in script
    assert "HTTP_PORT=$(env_port HTTP_PORT 80)" in script
    assert "HTTPS_PORT=$(env_port HTTPS_PORT 443)" in script


def test_the_env_example_names_every_port_the_compose_file_reads():
    compose = open("deploy/docker-compose.yml").read()
    example = open("deploy/.env.example").read()

    for variable in ("HTTP_PORT", "HTTPS_PORT", "ADMIN_PORT"):
        assert "${" + variable + ":-" in compose, variable
        assert f"# {variable}=" in example, variable


def test_admin_is_on_the_usual_https_port_unless_asked(compose_services):
    assert _routers(compose_services)["admin"]["entrypoints"] == "${ADMIN_ENTRYPOINT:-websecure}"


def test_webhook_keeps_its_route_when_the_admin_is_given_its_domain(compose_services):
    routers = _routers(compose_services)

    # Two routes for one domain on one port: the higher priority wins, and a
    # route without one has the length of its rule, which is more than 1.
    assert routers["admin"]["priority"] == "1"
    assert "priority" not in routers["fastapi"]
    assert routers["fastapi"]["entrypoints"] == "websecure"


def test_every_route_names_its_entrypoint(compose_services):
    # A route that names none is attached to all of them, the admin's port included.
    for name, router in _routers(compose_services).items():
        assert router.get("entrypoints"), name


def test_admin_keeps_backtests_and_their_prices_outside_the_container(compose_services):
    modes = _mount_modes(compose_services["admin1"])

    # Written by the admin: the prices it fetches and the results of its runs must survive a restart.
    assert modes["/app/var/lib/price_history"] == "rw"
    assert modes["/app/var/lib/backtests"] == "rw"


def test_backtests_cannot_take_more_than_one_processor_from_the_services_that_trade(compose_services):
    limits = compose_services["admin1"]["deploy"]["resources"]["limits"]

    assert float(limits["cpus"]) <= 1.0
    # The admin, a backtest's command with a day of recorded turbos, the Pine runner it starts,
    # and one of Claude's Pine studies beside them, on a server of 8 GB.
    assert limits["memory"] == "3072M"
    # No other service is capped: the trader and the position monitor keep what the machine has.
    for name, service in compose_services.items():
        if name != "admin1":
            assert "cpus" not in ((service.get("deploy") or {}).get("resources") or {}).get("limits", {}), name


def test_the_database_keeps_the_price_tables_in_memory(compose_services):
    postgres = compose_services["postgres1"]
    command = postgres["command"]
    settings = dict(value.split("=", 1) for flag, value in zip(command[1::2], command[2::2]) if flag == "-c")

    assert command[0] == "postgres" and len(command) == 1 + 2 * len(settings)
    assert postgres["deploy"]["resources"]["limits"]["memory"] == "1536M"
    # A third of the container for its own buffers, the file cache the planner counts on beside them.
    assert settings == {"shared_buffers": "512MB", "effective_cache_size": "1GB", "work_mem": "16MB"}
    # Parallel queries share memory through /dev/shm, 64 MB in a container unless it is said.
    assert postgres["shm_size"] == "256m"


# ── The image and what CI does with it ──


@pytest.fixture(scope="module")
def dockerfile():
    with open("Dockerfile") as image_file:
        return [line.strip() for line in image_file if line.strip() and not line.strip().startswith("#")]


@pytest.fixture(scope="module")
def workflows():
    found = {}
    for path in glob.glob(".github/workflows/*.yml"):
        with open(path) as workflow:
            found[os.path.basename(path)] = yaml.safe_load(workflow)
    return found


@pytest.fixture(scope="module")
def ci_jobs(workflows):
    """Every job, whichever its workflow: ci.yml's at each change, those of the others when what they look at does."""
    jobs = [job for workflow in workflows.values() for job in workflow["jobs"].items()]
    assert len(dict(jobs)) == len(jobs), "two jobs have one name"
    return dict(jobs)


def _image_python(dockerfile) -> str:
    """The Python the server builds the image with: the one named when nothing else is asked."""
    return next(line.split("=", 1)[1] for line in dockerfile if line.startswith("ARG PYTHON_VERSION="))


def test_the_image_is_built_on_the_python_named_at_its_top(dockerfile):
    assert dockerfile[0].startswith("ARG PYTHON_VERSION=3.")
    assert dockerfile[1] == "FROM python:${PYTHON_VERSION}"


def test_the_image_has_the_node_the_interface_is_built_with_before_the_code(dockerfile):
    node = next(index for index, line in enumerate(dockerfile) if line.startswith("COPY --from=node:"))
    code = next(index for index, line in enumerate(dockerfile) if line.startswith("COPY ./src"))
    version = open("admin_ui/.nvmrc").read().strip()

    # The binary alone, from Node's own image: no npm, the runner being one file built by package.sh.
    assert dockerfile[node] == f"COPY --from=node:{version}-bookworm-slim /usr/local/bin/node /usr/local/bin/node"
    assert node < code
    assert "npm run build:runner" in open("package.sh").read()


def test_the_checker_of_tradingviews_rules_is_built_beside_the_runner_never_inside_it(ci_jobs):
    assert "npm run build:runner && npm run build:checker" in open("package.sh").read()
    built = next(step["run"] for step in ci_jobs["image"]["steps"] if step.get("name") == "Build the Pine runner")
    assert "npm run build:checker" in built
    config = open("admin_ui/vite.checker.config.ts").read()
    assert "outDir: '../src/ta_engine/checker'" in config and "entryFileNames: 'check.mjs'" in config
    assert "src/ta_engine/checker/" in open(".gitignore").read()


def test_ci_builds_the_pine_runner_into_the_image_and_runs_it_there(ci_jobs):
    steps = ci_jobs["image"]["steps"]
    names = [step.get("name") for step in steps]

    assert names.index("Build the Pine runner") < names.index("Build the image")
    check = next(step["run"] for step in steps if step.get("name") == "The TA engine's Pine runner runs in it, confined")
    assert "node --version" in check and "python -m src.ta_engine.runner" in check


def test_the_image_installs_its_libraries_before_it_copies_the_code(dockerfile):
    """Otherwise every deploy downloads them again, while the trading services are stopped."""
    libraries = next(i for i, line in enumerate(dockerfile) if line.startswith("RUN pip install"))
    code = next(i for i, line in enumerate(dockerfile) if line.startswith("COPY ./src"))

    assert dockerfile.index("COPY ./requirements.txt /app/requirements.txt") < libraries < code
    # Nothing compiled on the server: a library with no ready-made build fails at once.
    assert "--only-binary=:all:" in dockerfile[libraries]


def test_ci_runs_on_the_python_of_the_image(dockerfile, ci_jobs):
    asked = {name: step["with"]["python-version"] for name, job in ci_jobs.items() for step in job["steps"]
             if step.get("uses", "").startswith("actions/setup-python@")}

    assert {"files", "tests", "services", "infrastructure", "side-by-side"} <= set(asked)
    assert set(asked.values()) == {_image_python(dockerfile)}, asked


def test_ci_builds_the_image_as_the_server_does(ci_jobs):
    build = next(step["run"] for step in ci_jobs["image"]["steps"] if step.get("name") == "Build the image")
    on_the_server = open("docker_build.sh").read()

    assert "--build-arg" not in build
    assert "--platform=linux/amd64" in build and "--platform=linux/amd64" in on_the_server


def test_ci_checks_that_nothing_is_installed_that_requirements_does_not_name(ci_jobs):
    for job in ("tests", "image"):
        commands = "\n".join(step.get("run", "") for step in ci_jobs[job]["steps"])
        assert "pip freeze > installed.txt" in commands, job
        assert "tests/requirements_lock.py requirements.txt installed.txt" in commands, job


def test_the_live_tests_get_the_database_and_the_queue_of_the_compose_file(compose_services, ci_jobs):
    services = ci_jobs["infrastructure"]["services"]

    assert services["postgres"]["image"] == compose_services["postgres1"]["image"]
    assert services["rabbitmq"]["image"] == compose_services["rabbitmq1"]["image"]
    step = next(step for step in ci_jobs["infrastructure"]["steps"] if "test_infrastructure_live.py" in step.get("run", ""))
    # Without it the tests would be skipped, and the job green for nothing.
    assert step["env"]["WATA_TEST_REQUIRE_LIVE"] == "1"
    assert step["env"]["WATA_TEST_POSTGRES_DSN"].endswith("@localhost:5432/wata")


def test_ci_builds_the_images_once_with_the_servers_own_script(dockerfile, ci_jobs):
    """The server asks for no Python: what it gets is the one the Dockerfile names."""
    steps = ci_jobs["image-as-deployed"]["steps"]
    build = next(step["run"] for step in steps if step.get("name") == "Build the images with the server's own script")

    assert build.strip() == "./docker_build.sh"
    assert "--build-arg" not in open("docker_build.sh").read()
    check = next(step["run"] for step in steps if "python --version" in step.get("run", ""))
    assert "ARG PYTHON_VERSION=" in check and 'grep -F "Python $expected."' in check
    assert 'wata-base:$(cat VERSION)' in check


def test_the_documents_name_the_go_that_the_programs_are_built_with():
    project = open("AGENTS.md", encoding="utf-8").read().split("## Service map")[0]
    [version] = re.findall(r"^go (\S+)$", open("go.mod", encoding="utf-8").read(), re.M)

    assert f"Go {version}:" in project


# ── What keeps the trading path alive ──


def test_out_of_memory_the_kernel_kills_research_before_the_trading_path(compose_services):
    trading = ("postgres1", "rabbitmq1", "web_server1", "telegram1", "scheduler1", "trader1", "position_monitor1")

    for name in trading:
        assert compose_services[name]["oom_score_adj"] == -500, name
    assert compose_services["admin1"]["oom_score_adj"] == 500
    assert compose_services["pg_backup1"]["oom_score_adj"] == 300
    # The TA engine may run live rules and the recorders keep what cannot be fetched again: left as they are.
    for name in ("ta_engine1", "price_recorder1", "capital_feed1", "watchlist_manager1"):
        assert "oom_score_adj" not in compose_services[name], name


def _backup_image() -> list[str]:
    with open("deploy/pg_backup.Dockerfile") as image_file:
        return [line.strip() for line in image_file if line.strip() and not line.strip().startswith("#")]


def test_the_database_is_dumped_by_a_container_that_reaches_it_alone(compose_services):
    backup = compose_services["pg_backup1"]

    # The database's own image, with age, rclone and the script: pg_dump of the server's version.
    assert backup["image"] == "${WATA_IMAGE_PG_BACKUP1:-wata-backup:latest}"
    assert _backup_image()[0] == f"FROM {compose_services['postgres1']['image']}"
    assert _backup_image()[-1] == "COPY pg_backup.sh /pg_backup.sh"
    assert backup["entrypoint"] == ["sh", "/pg_backup.sh"]
    assert _mount_modes(backup) == {"/backups": "rw"}
    assert "PGPASSWORD=${POSTGRES_PASSWORD:?set POSTGRES_PASSWORD in /app/wata/.env}" in backup["environment"]
    assert "ports" not in backup and "expose" not in backup and "labels" not in backup
    # The admin reads the dumps' report, never writes there.
    assert _mount_modes(compose_services["admin1"])["/app/var/lib/backups"] == "ro"


def test_the_passwords_have_no_fallback_and_the_install_refuses_without_them(compose_services, tmp_path):
    # A password written in the compose files is public: the database and the broker were made with it whenever
    # .env had none.
    compose = open("deploy/docker-compose.yml").read()
    for name in ("POSTGRES_PASSWORD", "RABBITMQ_PASSWORD"):
        for path in ("deploy/docker-compose.yml", "deploy/docker-compose.override.yml", "deploy/docker-compose_dev.yml",
                     "deploy/update_rabbit_password.sh"):
            assert f"{name}:-" not in open(path).read(), (name, path)
        assert f"{name}=" in open("deploy/.env.example").read()
    assert "x-common" not in compose
    assert ("POSTGRES_PASSWORD=${POSTGRES_PASSWORD:?set POSTGRES_PASSWORD in /app/wata/.env}"
            in compose_services["postgres1"]["environment"])
    assert ("RABBITMQ_DEFAULT_PASS=${RABBITMQ_PASSWORD:?set RABBITMQ_PASSWORD in /app/wata/.env}"
            in compose_services["rabbitmq1"]["environment"])
    override = yaml.safe_load(open("deploy/docker-compose.override.yml"))
    assert "RABBITMQ_PASSWORD=${RABBITMQ_PASSWORD:?set RABBITMQ_PASSWORD in /app/wata/.env}" in \
        override["services"]["setup"]["environment"]
    assert ': "${RABBITMQ_PASSWORD:?' in open("deploy/update_rabbit_password.sh").read()
    assert "\nPOSTGRES_PASSWORD=\n" in open("deploy/.env.example").read()
    # The example's address carries no password that works: the operator writes theirs.
    with open("etc/config_example.json") as example:
        assert json.load(example)["postgresql"]["dsn"] == "postgresql://wata:POSTGRES_PASSWORD_OF_ENV@postgres1:5432/wata"

    # Refused before the script changes anything on the server (its first mkdir, the newest release's name).
    script = open("deploy/install_package.sh").read()
    for name in ("POSTGRES_PASSWORD", "RABBITMQ_PASSWORD"):
        refusal = script.index(f"required_password {name} ")
        assert refusal < script.index("mkdir -p") and refusal < script.index('> "$APP_BASE_DIR/VERSION"')
    functions = script[script.index("env_value() {"):script.index("required_password POSTGRES_PASSWORD ")]

    def run(env: str, call: str):
        (tmp_path / ".env").write_text(env)
        return subprocess.run(["bash", "-c", f'APP_BASE_DIR="{tmp_path}"\n{functions}\n{call}'],
                              capture_output=True, text=True)

    # .env read as compose reads it, without running it.
    for written, read in [("POSTGRES_PASSWORD=s3cr3t", "s3cr3t"), ('POSTGRES_PASSWORD="a b$c"', "a b$c"),
                          ("POSTGRES_PASSWORD='x'", "x"), ("  POSTGRES_PASSWORD=late  ", "late"),
                          ("POSTGRES_PASSWORD=", ""), ("# POSTGRES_PASSWORD=commented", ""), ("OTHER=1", "")]:
        found = run(f"RABBITMQ_PASSWORD=r\n{written}\n", "env_value POSTGRES_PASSWORD")
        assert found.stdout.rstrip("\n") == read, written
    refused = run("RABBITMQ_PASSWORD=r\n", 'required_password POSTGRES_PASSWORD 0 "how"; echo went-on')
    assert refused.returncode == 1 and "went-on" not in refused.stdout and "POSTGRES_PASSWORD is not set" in refused.stderr
    taken = run("POSTGRES_PASSWORD=long-and-random\n", 'required_password POSTGRES_PASSWORD 0 "how"; echo went-on')
    assert taken.returncode == 0 and "went-on" in taken.stdout and taken.stderr == ""


def test_the_package_carries_the_backup_script_and_the_server_makes_its_folder():
    assert "cp ./deploy/pg_backup.sh _tmp_package/wata/$VERSION/deploy/" in open("package.sh").read()
    assert "cp ./deploy/pg_backup.Dockerfile _tmp_package/wata/$VERSION/deploy/" in open("package.sh").read()
    assert 'mkdir -p "$APP_BASE_DIR/var/lib/backups"' in open("deploy/install_package.sh").read()


def test_the_backup_image_takes_age_and_rclone_at_one_version_checked_by_its_sha256():
    image = _backup_image()
    arguments = dict(line[len("ARG "):].split("=", 1) for line in image if line.startswith("ARG "))

    assert set(arguments) == {"PINNED_AGE", "PINNED_AGE_SHA256", "PINNED_RCLONE", "PINNED_RCLONE_SHA256"}
    assert re.fullmatch(r"v\d+\.\d+\.\d+", arguments["PINNED_AGE"]) and re.fullmatch(r"v\d+\.\d+\.\d+", arguments["PINNED_RCLONE"])
    assert re.fullmatch(r"[0-9a-f]{64}", arguments["PINNED_AGE_SHA256"])
    assert re.fullmatch(r"[0-9a-f]{64}", arguments["PINNED_RCLONE_SHA256"])
    commands = " ".join(image)
    assert 'echo "${PINNED_AGE_SHA256}  age.tar.gz" | sha256sum -c -' in commands
    assert 'echo "${PINNED_RCLONE_SHA256}  rclone.zip" | sha256sum -c -' in commands
    assert "releases/download/${PINNED_AGE}/age-${PINNED_AGE}-linux-amd64.tar.gz" in commands
    assert "downloads.rclone.org/${PINNED_RCLONE}/rclone-${PINNED_RCLONE}-linux-amd64.zip" in commands
    # Built from its two files alone: nothing else of the release's folder (its .env link) reaches the build.
    assert "tar -c -C deploy pg_backup.Dockerfile pg_backup.sh \\\n        | docker build" in open("docker_build.sh").read()


def test_rclone_is_given_no_variable_it_would_take_for_a_flag(compose_services):
    """rclone takes every RCLONE_<flag> of its environment for that flag: the build's RCLONE_VERSION was --version."""
    arguments = [line.split()[1].split("=", 1)[0] for line in _backup_image() if line.startswith("ARG ")]
    names = [variable.split("=", 1)[0] for variable in compose_services["pg_backup1"]["environment"]]

    assert [name for name in arguments if name.startswith("RCLONE_")] == []
    assert [name for name in names if name.startswith("RCLONE_") and not name.startswith("RCLONE_CONFIG_OFFSITE_")] == []


def test_no_key_that_opens_the_copies_off_the_server_is_ever_on_it(compose_services):
    backup = compose_services["pg_backup1"]
    script = open("deploy/pg_backup.sh").read()
    names = [variable.split("=", 1)[0] for variable in backup["environment"]]

    assert _mount_modes(backup) == {"/backups": "rw"}
    assert [name for name in names if "IDENTITY" in name or "PRIVATE" in name] == []
    assert "BACKUP_AGE_RECIPIENT" in names
    # The script encrypts, never decrypts, and sends only what it encrypted.
    assert not re.search(r"\bage\b[^\n]*(\s-d\b|--decrypt|\s-i\b|--identity)", script)
    assert 'copyto "$SEALED/$name.age"' in script and script.count(" copyto ") == 1
    assert "nothing is sent unencrypted" in script


def test_the_env_example_names_every_variable_of_the_backups():
    compose = open("deploy/docker-compose.yml").read()
    example = open("deploy/.env.example").read()
    variables = sorted(set(re.findall(r"\$\{(BACKUP_[A-Z0-9_]+):-", compose)))

    assert len(variables) >= 10
    for variable in variables:
        assert f"# {variable}=" in example, variable


def test_ci_sends_a_dump_off_the_server_and_opens_it_with_the_key_kept_elsewhere(ci_jobs):
    step = next(step for step in ci_jobs["image-as-deployed"]["steps"] if "/pg_backup.sh now" in step.get("run", ""))

    assert "RCLONE_CONFIG_OFFSITE_TYPE=local" in step["run"] and "age-keygen" in step["run"]
    assert "age -d -i /key/identity.txt" in step["run"] and "pg_restore --list" in step["run"]
    # Read without the key, the step fails (a "!" would not fail it under bash -e).
    assert 'pg_restore --list "/bucket/$sealed"; then' in step["run"] and "exit 1" in step["run"]


def test_ci_deploys_a_whole_server_from_the_operators_package(ci_jobs):
    said = "\n".join(step.get("run", "") for step in ci_jobs["whole-deploy"]["steps"])
    order = [said.index(command) for command in ("./package.sh", "whole_deploy.py packages", "whole_deploy.py take-this-machine")]
    assert order == sorted(order)


def test_the_whole_deploy_takes_no_machine_but_githubs():
    asked = subprocess.run([sys.executable, "conformance/whole_deploy.py", "take-this-machine", "rehearsed", "ansible-playbook"],
                           env={"PATH": os.environ["PATH"]}, capture_output=True, text=True, timeout=60)
    assert asked.returncode == 2 and "takes the whole machine" in asked.stderr and not asked.stdout


def test_the_mac_does_not_pull_a_dump_being_encrypted():
    assert "--exclude '.offsite/'" in open("lab/sync.sh").read()


def test_a_deploy_installs_then_applies_what_may_go_through_watadeploy():
    with open("deploy/tools/ansible/playbooks/deploy_app.yml") as playbook:
        play = yaml.safe_load(playbook)[0]
    tasks = play["tasks"]
    names = [task.get("name", "") for task in tasks]

    assert names.index("Transfer the application package") < names.index("Run the installation script") \
        < names.index("Say what the release changes, container by container") < names.index("Apply what may go now")
    apply = tasks[names.index("Apply what may go now")]
    # The guards are watadeploy's, container by container: the playbook keeps none of its own.
    assert "/usr/local/bin/watadeploy apply --by playbook" in apply["command"]
    assert "'--force' if (force | bool)" in apply["command"] and "'--services ' + services" in apply["command"]
    assert apply["when"] == ["apply == 'now'", "not (full | bool)"]
    assert play["vars"]["apply"] == "now" and play["vars"]["force"] is False
    assert not any("market" in name.lower() or "refuse" in name.lower() for name in names)
    assert '"$@"' in open("deploy/tools/deploy_app_to_your_server.sh").read()


@pytest.fixture
def stand_in_docker(tmp_path):
    """A docker that keeps its images in a file, says their labels and records each build (and what it was sent)."""
    state = tmp_path / "docker.json"
    state.write_text("{}")
    binary = tmp_path / "bin" / "docker"
    binary.parent.mkdir()
    binary.write_text(f"""#!{__import__("sys").executable}
import io, json, sys, tarfile
state = json.load(open({str(state)!r}))
arguments = sys.argv[1:]
if arguments[:2] == ["image", "inspect"]:
    image = state.get("images", {{}}).get(arguments[-1])
    if image is None:
        sys.exit(1)
    print(image["label"])
    sys.exit(0)
if arguments[0] == "build":
    tag = arguments[arguments.index("-t") + 1]
    label = arguments[arguments.index("--label") + 1].split("=", 1)[1]
    sent = None
    if arguments[-1] == "-":
        sent = sorted(tarfile.open(fileobj=io.BytesIO(sys.stdin.buffer.read())).getnames())
    if tag in state.get("fail", []):
        sys.exit(1)
    state.setdefault("images", {{}})[tag] = {{"label": label}}
    state.setdefault("builds", []).append({{"tag": tag, "sent": sent}})
    json.dump(state, open({str(state)!r}, "w"))
    sys.exit(0)
sys.exit(2)
""")
    binary.chmod(0o755)
    release = tmp_path / "release"
    for path in ("Dockerfile", "requirements.txt", "src/app.py", "bin/manifest.json", "deploy/pg_backup.Dockerfile",
                 "deploy/pg_backup.sh"):
        (release / path).parent.mkdir(parents=True, exist_ok=True)
        (release / path).write_text(path)
    (release / "VERSION").write_text("0.61.0")
    (release / "deploy" / ".env").write_text("POSTGRES_PASSWORD=never-sent")
    import shutil

    shutil.copy("docker_build.sh", release / "docker_build.sh")
    env = {**os.environ, "PATH": f"{binary.parent}:{os.environ['PATH']}"}

    def run():
        import subprocess

        return subprocess.run(["bash", str(release / "docker_build.sh")], env=env, capture_output=True, text=True)

    def builds():
        return json.loads(state.read_text()).get("builds", [])

    def fail(tag):
        found = json.loads(state.read_text())
        found.setdefault("fail", []).append(tag)
        state.write_text(json.dumps(found))

    return release, run, builds, fail


def test_a_release_is_built_once_under_its_version_its_backup_image_from_its_two_files(stand_in_docker):
    release, run, builds, _ = stand_in_docker

    assert run().returncode == 0
    assert [build["tag"] for build in builds()] == ["wata-base:0.61.0", "wata-backup:0.61.0"]
    assert builds()[1]["sent"] == ["pg_backup.Dockerfile", "pg_backup.sh"]
    # Installed again, nothing is built; a file of the code changed, its image alone is built again.
    assert run().returncode == 0 and len(builds()) == 2
    (release / "src" / "app.py").write_text("changed")
    assert run().returncode == 0
    assert [build["tag"] for build in builds()][2:] == ["wata-base:0.61.0"]
    (release / "bin" / "wata-trader").write_text("a Go program")
    assert run().returncode == 0
    assert [build["tag"] for build in builds()][3:] == ["wata-base:0.61.0"]


def test_a_failed_build_fails_the_script(stand_in_docker):
    """The install stops there, the running release untouched (bash ran the script without -e before v0.61.0)."""
    _, run, builds, fail = stand_in_docker
    fail("wata-base:0.61.0")

    done = run()
    assert done.returncode != 0
    assert builds() == []


def test_the_shadows_can_touch_nothing_of_the_live_services(compose):
    """The Go services beside the Python ones: what is theirs alone is the only thing they may write (watashadow)."""
    shadow = yaml.safe_load(open("deploy/docker-compose.shadow.yml"))
    roles = {name.removeprefix("shadow_"): one for name, one in shadow["services"].items()}

    assert shadow["name"] == "wata-shadow"  # a project of its own: watastop, watadeploy and the live file never see them
    assert not set(shadow["services"]) & set(compose["services"])
    for role, one in roles.items():
        assert one["entrypoint"] == ["/app/bin/wata-shadow", "run", role] and "command" not in one
        assert one["read_only"] is True and one["oom_score_adj"] == 1000 and one["cpu_shares"] == 2 and one["mem_limit"]
        assert not {"ports", "secrets", "privileged", "cap_add", "labels", "env_file"} & set(one)
        assert one["networks"] == ["trade-net"]
        written = [volume for volume in one["volumes"] if not volume.endswith(":ro")]
        assert written == [f"../../var/shadow/{role}:/app/shadow"]
        assert f"../../keys/{role}:/app/keys/own:ro" in one["volumes"] and not any("docker.sock" in volume for volume in one["volumes"])
        # Neither the owner's password nor the queue's: what it is given opens nothing that may write.
        assert set(one["environment"]) == {"WATA_CONFIG_PATH", "WATA_SHADOW_DSN", "WATA_SHADOW_DIR", "WATA_SHADOW_REQUESTS"}
    program = open("cmd/wata-shadow/main.go").read()
    assert all(re.search(rf'"{role}": +\{{role:', program) for role in roles)
    assert shadow["networks"]["trade-net"]["external"] is True and "trade-net" in compose["networks"]

    script = open("deploy/install_package.sh").read()
    tool = script.split("cat << 'EOF' > /usr/local/bin/watashadow")[1].split("\nEOF\n")[0]
    assert "-p wata-shadow -f docker-compose.shadow.yml" in tool and "docker compose --env-file" not in tool
    assert "deploy/docker-compose.shadow.yml" in open("package.sh").read()


# The server's commands in either language: the wrappers of the install script, taken out of it and run by bash in a
# folder made up as the server's, with a docker, a python3 and Go programs that only write down how they were called. And
# the install itself, up to where it changes anything.

INSTALLED = ("watadeploy", "watadisk", "watatool", "watasaxoauth", "watawebtoken", "wataadminpasswd", "wataadmintotp",
             "watamcptoken", "watavault", "wataprices")


def _written(script, path):
    """What the install script writes at ``path``."""
    return script.split(f"cat << 'EOF' > {path}\n")[1].split("\nEOF\n")[0] + "\n"


@pytest.fixture
def commands(tmp_path):
    script = open("deploy/install_package.sh").read()
    base, commands, library, log = tmp_path / "wata", tmp_path / "bin", tmp_path / "tools.sh", tmp_path / "called"

    def put(path, text):
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text)
        path.chmod(0o755)

    def moved(text):
        return text.replace("/usr/local/lib/wata/tools.sh", str(library)).replace('"/app/wata"', f'"{base}"')

    shared = open("deploy/commands.sh").read()
    put(library, shared)
    for name in INSTALLED:
        put(commands / name, moved(_written(script, f"/usr/local/bin/{name}")))

    def stand_in(path, name):
        put(path, f'#!/bin/bash\nprintf "%s\\n" "{name} $*" >> "{log}"\nexit "${{STAND_IN_ENDS:-0}}"\n')

    stand_in(commands / "docker", "docker")
    stand_in(commands / "python3", "python3")
    for name in ("watadeploy", "watadisk"):
        stand_in(base / "0.61.0" / "bin" / name, f"go-{name}")
    put(base / "0.61.0" / "deploy" / "commands.sh", shared)
    # An install: what it does before it changes anything, then two of the deploy's commands as it calls them.
    first, then = script.split("# Create necessary directories\n")
    asked = re.findall(r"^(?:if ! )?((?:deploy check-image|watadeploy prune)[^;|]*)", then, re.MULTILINE)
    put(base / "0.61.0" / "deploy" / "install_package.sh", moved(first) + "\n".join(asked) + "\n")
    (base / "0.61.0" / "VERSION").write_text("0.61.0")
    (base / "VERSION").write_text("0.61.0")
    (base / ".env").write_text("POSTGRES_PASSWORD=one\nRABBITMQ_PASSWORD=two\n")
    (base / "release").mkdir()

    class Server:
        folder = base

        def pins(self, text):
            (base / "release" / "images.env").write_text(text)

        def install(self, **variables):
            return self.run(base / "0.61.0" / "deploy" / "install_package.sh", **variables)

        def run(self, *words, **variables):
            """What was called, as one line each, the code the command ended with and what it said."""
            log.write_text("")
            env = {"PATH": f"{commands}:/usr/bin:/bin", "HOME": str(tmp_path), **variables}
            done = subprocess.run(["/bin/bash", str(commands / words[0]), *words[1:]], env=env, capture_output=True,
                                  text=True, timeout=60)
            compose = (f"docker compose --env-file {base}/.env --env-file {base}/release/images.env ")
            called = [line.replace(compose, "compose ").replace("run --rm --no-deps --label traefik.enable=false", "tool:")
                      for line in log.read_text().splitlines()]
            return called, done.returncode, done.stderr

    return Server()


# Each command, what it calls in Python (as before there was a choice) and in Go.
CALLED = [
    (("watadeploy", "apply", "--services", "a b"), "python3 -m src.release.cli apply --services a b",
     "go-watadeploy apply --services a b"),
    (("watadisk", "now"), "python3 -m src.disk.collect now", "go-watadisk now"),
    (("watasaxoauth",), "compose tool: trader1 python -m src.saxo_authen.cli",
     "compose tool: trader1 /app/bin/watactl saxo-login"),
    (("watawebtoken",), "compose tool: web_server1 python -m src.web_server.cli",
     "compose tool: web_server1 /app/bin/watactl web-token"),
    (("watawebtoken", "--new"), "compose tool: web_server1 python -m src.web_server.cli --new",
     "compose tool: web_server1 /app/bin/watactl web-token --new"),
    (("wataadminpasswd",), "compose tool: admin1 python -m src.admin.cli --set-password",
     "compose tool: admin1 /app/bin/watactl admin --set-password"),
    (("wataadmintotp",), "compose tool: admin1 python -m src.admin.cli --enable-totp",
     "compose tool: admin1 /app/bin/watactl admin --enable-totp"),
    (("wataadmintotp", "--disable"), "compose tool: admin1 python -m src.admin.cli --disable-totp",
     "compose tool: admin1 /app/bin/watactl admin --disable-totp"),
    (("watamcptoken",), "compose tool: admin1 python -m src.admin.cli --mcp-token list",
     "compose tool: admin1 /app/bin/watactl admin --mcp-token list"),
    (("watamcptoken", "create", "a", "--days", "9"), "compose tool: admin1 python -m src.admin.cli --mcp-token create a --days 9",
     "compose tool: admin1 /app/bin/watactl admin --mcp-token create a --days 9"),
    (("watavault", "export-saxo"), "compose tool: trader1 python -m src.vault export-saxo",
     "compose tool: trader1 /app/bin/watactl vault export-saxo"),
    (("watavault", "migrate", "--purge-old"), "compose --profile tools run --rm vault_tools migrate --purge-old",
     "compose --profile tools run --rm --entrypoint /app/bin/watactl vault_tools vault migrate --purge-old"),
    (("watavault",), "compose --profile tools run --rm vault_tools",
     "compose --profile tools run --rm --entrypoint /app/bin/watactl vault_tools vault migrate --dry-run"),
    (("wataprices", "--from", "2026-10-12"), "compose tool: price_recorder1 python -m src.price_recorder.export --from 2026-10-12",
     "compose tool: price_recorder1 /app/bin/watactl prices export --from 2026-10-12"),
    (("wataprices", "probe", "--keywords", "US Tech 100"),
     "compose tool: price_recorder1 python -m src.price_recorder.probe --keywords US Tech 100",
     "compose tool: price_recorder1 /app/bin/watactl prices probe --keywords US Tech 100"),
    (("wataprices", "tradable"), "compose tool: price_recorder1 python -m src.price_recorder.tradable_probe",
     "compose tool: price_recorder1 /app/bin/watactl prices tradable"),
]


@pytest.mark.parametrize("words, in_python, in_go", CALLED, ids=[" ".join(words) for words, _, _ in CALLED])
def test_each_command_runs_in_the_language_the_pin_or_the_variable_says(commands, words, in_python, in_go):
    # No file of pins, none of the tools', and anything but "go": Python.
    assert commands.run(*words)[:2] == ([in_python], 0)
    for text in ("", "WATA_IMAGE_TOOLS=wata-base:0.61.0\n", "WATA_RUNTIME_TOOLS=\n", "WATA_RUNTIME_TOOLS=Go\n",
                 "# WATA_RUNTIME_TOOLS=go\n", "WATA_RUNTIME_TOOLS=go\nWATA_RUNTIME_TOOLS=python\n",
                 "WATA_RUNTIME_TRADER1=go\n"):
        commands.pins(text)
        assert commands.run(*words)[:2] == ([in_python], 0), text
    assert commands.run(*words, WATA_TOOLS="go")[:2] == ([in_go], 0)
    for text in ("WATA_RUNTIME_TOOLS=go\n", " WATA_RUNTIME_TOOLS = go \r\n", "WATA_RUNTIME_TOOLS=rust\nWATA_RUNTIME_TOOLS=go\n"):
        commands.pins(text)
        assert commands.run(*words)[:2] == ([in_go], 0), text
    # Said for one command, the variable counts before the pin; empty, it says nothing.
    assert commands.run(*words, WATA_TOOLS="python")[:2] == ([in_python], 0)
    assert commands.run(*words, WATA_TOOLS="")[:2] == ([in_go], 0)


def test_a_command_run_in_go_that_fails_says_the_way_back(commands):
    commands.pins("WATA_RUNTIME_TOOLS=go\n")
    for words in (("watawebtoken",), ("watavault", "migrate"), ("watavault", "export-saxo")):
        _, code, said = commands.run(*words, STAND_IN_ENDS="127")
        assert code == 127 and f"The same in Python: WATA_TOOLS=python {words[0]}" in said
    # What the host's own programs end with is theirs.
    assert commands.run("watadeploy", "status", STAND_IN_ENDS="3")[1:] == (3, "")
    _, code, said = commands.run("watawebtoken", WATA_TOOLS="python", STAND_IN_ENDS="1")
    assert (code, said) == (1, "")


@pytest.mark.parametrize("broken", ["missing", "closed", "no program", "no interpreter"])
def test_a_go_program_that_cannot_be_started_is_said_and_never_replaced_by_the_python(commands, broken):
    commands.pins("WATA_RUNTIME_TOOLS=go\n")
    program = commands.folder / "0.61.0" / "bin" / "watadeploy"
    match broken:
        case "missing":
            program.unlink()
        case "closed":
            program.chmod(0o644)
        case "no program":
            program.write_bytes(b"\x7fELF\x00\x00of another machine\x00")
        case "no interpreter":
            program.write_text("#!/nonexistent/sh\n")
    called, code, said = commands.run("watadeploy", "runtime", "tools", "python")
    assert called == [] and code != 0
    assert "could not be started" in said and "WATA_TOOLS=python watadeploy runtime tools python" in said
    assert commands.run("watadeploy", "runtime", "tools", "python", WATA_TOOLS="python")[:2] == (
        ["python3 -m src.release.cli runtime tools python"], 0)


def test_an_install_runs_in_the_language_of_the_servers_commands(commands):
    in_python = ["python3 -c import sys; sys.exit(sys.version_info < (3, 10))",
                 "python3 -m src.release.cli check-image 0.61.0", "python3 -m src.release.cli prune"]
    # Its programs are seen to run first: it is refused before it changes anything when they do not.
    in_go = ["go-watadeploy --help", "go-watadisk --help", "go-watadeploy check-image 0.61.0", "go-watadeploy prune"]
    assert commands.install()[:2] == (in_python, 0)
    assert commands.install(WATA_TOOLS="go")[:2] == (in_go, 0)
    commands.pins("WATA_RUNTIME_TOOLS=go\n")
    assert commands.install()[:2] == commands.install(WATA_TOOLS="")[:2] == (in_go, 0)
    assert commands.install(WATA_TOOLS="python")[:2] == (in_python, 0)


@pytest.mark.parametrize("program", ["watadeploy", "watadisk"])
def test_an_install_in_go_is_refused_before_it_changes_anything_when_its_programs_do_not_run(commands, program):
    (commands.folder / "0.61.0" / "bin" / program).write_bytes(b"\x7fELF\x00\x00of another machine\x00")
    called, code, said = commands.install(WATA_TOOLS="go")
    assert code == 1 and called == ["go-watadeploy --help"][:program == "watadisk"]
    assert f"bin/{program} does not run here" in said and "nothing was changed" in said and "WATA_TOOLS=python" in said


def test_the_playbook_leaves_the_language_to_the_server_unless_it_is_told_one():
    with open("deploy/tools/ansible/playbooks/deploy_app.yml") as playbook:
        play = yaml.safe_load(playbook)[0]
    # For the install and for every watadeploy after it: empty, the pin of the server's commands says.
    assert play["environment"] == {"WATA_TOOLS": "{{ tools }}"} and play["vars"]["tools"] == ""
    assert not any("environment" in task for task in play["tasks"])
    assert "cp ./deploy/commands.sh _tmp_package/wata/$VERSION/deploy/" in open("package.sh").read()
    assert 'cp "$VERSION_DIR/deploy/commands.sh" /usr/local/lib/wata/tools.sh' in open("deploy/install_package.sh").read()
