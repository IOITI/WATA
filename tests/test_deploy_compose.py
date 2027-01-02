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


# Each service's own key and every service's public one (internal/vault), both read-only.
KEYS = {"/app/keys/own": "ro", "/app/keys/public": "ro"}
# Whether this server is one of several, and the folder where its agent says which of them leads (internal/lease).
CLUSTER, LEASE = "WATA_CLUSTER=${WATA_CLUSTER:-}", {"/run/wata": "ro"}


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
        # Its own socket, where the consoles of the other servers are led to it.
        "/run/wata-console/own",
    ]


def test_price_recorder_is_only_started_on_request_and_reachable_by_nothing(compose_services):
    recorder = compose_services["price_recorder1"]

    assert recorder["profiles"] == ["recorder"]
    assert recorder["environment"] == ["WATA_APP_ROLE=price_recorder", "WATA_RUNTIME=go", CLUSTER, "SAXO_REDIRECT_URL=${SAXO_REDIRECT_URL:-}"]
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
        **KEYS, **LEASE,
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
        "WATA_APP_ROLE=capital_feed", "WATA_RUNTIME=go", CLUSTER,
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
        "WATA_APP_ROLE=position_monitor", "WATA_RUNTIME=go", CLUSTER, "SAXO_REDIRECT_URL=${SAXO_REDIRECT_URL:-}",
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
        **KEYS, **LEASE,
    }
    assert not any("docker.sock" in volume for volume in compose_services["capital_feed1"]["volumes"])


def test_the_install_script_makes_the_folders_of_the_capital_com_feed():
    script = open("deploy/install_package.sh").read()

    assert 'mkdir -p "$APP_BASE_DIR/var/log/wata-capital-feed"' in script
    assert 'mkdir -p "$APP_BASE_DIR/var/lib/price_history/capital"' in script


def test_the_ta_engine_is_only_started_on_request_and_reachable_by_nothing(compose_services):
    engine = compose_services["ta_engine1"]

    assert engine["profiles"] == ["ta"]
    assert engine["environment"] == ["WATA_APP_ROLE=ta_engine", "WATA_RUNTIME=go", CLUSTER]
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
        **KEYS, **LEASE,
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

    assert "cat << 'EOF' > /usr/local/bin/watamcptoken" in script and "chmod +x /usr/local/bin/watamcptoken" in script
    assert "watamcptoken create <name>" in script


def test_the_admins_own_folder_is_out_of_the_ta_engines_reach(compose_services):
    assert _mount_modes(compose_services["admin1"])["/app/var/lib/admin"] == "rw"
    assert "/app/var/lib/admin" not in _mount_modes(compose_services["ta_engine1"])


def _runs_wata(service) -> bool:
    return "wata-base" in str(service.get("image")) and service.get("profiles") != ["tools"]


def test_every_wata_service_is_handed_dockers_stop(compose_services):
    services = {name: service for name, service in compose_services.items() if _runs_wata(service)}

    assert len(services) == 11
    for name, service in services.items():
        # tini as PID 1 hands SIGTERM to the program. Without it, one with no handler yet would ignore the
        # signal (PID 1 is spared what it does not handle) and Docker kill it once the time allowed is up.
        assert service.get("init") is True, name
    # The signal in hand (trader) and the sale under way (position monitor) are finished first.
    assert compose_services["trader1"]["stop_grace_period"] == "60s"
    assert compose_services["position_monitor1"]["stop_grace_period"] == "45s"


def test_each_container_starts_its_own_program_on_the_image_its_pin_names(compose_services):
    """/app/wata/release/images.env, read after .env by every command: watadeploy moves one container at a time."""
    services = {name: service for name, service in compose_services.items() if _runs_wata(service)}

    for name, service in services.items():
        program = f"wata-{_role(service).replace('_', '-')}"
        # No shell in between: Docker's stop reaches the program itself.
        assert service["command"] == [f"/app/bin/{program}"] and "entrypoint" not in service, name
        assert os.path.isfile(f"cmd/{program}/main.go"), name
        assert service["image"] == f"${{WATA_IMAGE_{name.upper()}:-wata-base:latest}}", name
        # Read by the releases before 1.2.0 alone, whose image held Python too: going back to one, what runs is known for Go.
        assert [line for line in service["environment"] if "RUNTIME" in line] == ["WATA_RUNTIME=go"], name
    assert compose_services["pg_backup1"]["image"] == "${WATA_IMAGE_PG_BACKUP1:-wata-backup:latest}"
    assert compose_services["vault_tools"]["image"] == "${WATA_IMAGE_TOOLS:-wata-base:latest}"


def test_where_wata_has_several_servers_each_service_waits_for_its_own_to_lead(compose_services):
    waits = {name for name, service in compose_services.items() if CLUSTER in (service.get("environment") or [])}

    # Those that trade, record or serve, and the credentials' tool. The control service restarts this server's own
    # containers, whichever server leads.
    assert waits == {name for name, service in compose_services.items() if "wata-base" in str(service.get("image"))} - {"service_control1"}
    for name, service in compose_services.items():
        mode = _mount_modes(service).get("/run/wata") if "volumes" in service else None
        # Said by the server's agent: no container may write there.
        assert mode == ("ro" if name in waits else None), name


def test_the_folder_that_says_who_leads_is_made_at_each_boot_before_a_container_mounts_it():
    script = open("deploy/install_package.sh").read()
    made = script.split("cat << 'EOF' > /etc/tmpfiles.d/wata.conf\n")[-1].split("EOF\n")[0]

    # "d", with no age: made when it is missing, never emptied.
    assert made.splitlines()[0] == "d /run/wata 0755 root root -" and all(line.startswith("d /run/wata") and line.endswith(" -") for line in made.splitlines())
    assert len(made.splitlines()) == 7
    assert script.rindex("systemd-tmpfiles --create /etc/tmpfiles.d/wata.conf\n") < script.index("docker run ")


def test_the_ways_of_the_copies_are_the_databases_alone(compose_services):
    """A socket of its own and one that leads to the leader's database: whoever reaches them reads everything."""
    script = open("deploy/install_package.sh").read()
    ways = {"/run/wata-postgres/own": "/var/run/postgresql", "/run/wata-postgres/leader": "/run/wata-leader"}

    for name, service in compose_services.items():
        given = {volume.split(":")[0]: volume.split(":")[1] for volume in service.get("volumes") or [] if volume.startswith("/run/wata-postgres")}
        assert given == (ways if name == "postgres1" else {}), name
    # The user postgres of the image, whom the agent gives the leader's socket to.
    assert "d /run/wata-postgres/own 0775 70 70 -\nd /run/wata-postgres/leader 0700 70 70 -\n" in script
    assert compose_services["postgres1"]["image"].endswith("-alpine")


def test_the_agent_of_a_cluster_runs_outside_docker_and_only_where_there_is_one():
    script = open("deploy/install_package.sh").read()
    unit = script.split("/etc/systemd/system/watacluster.service")[1].split("\nEOF\n")[0]

    # On a server that is alone too, where it waits for a cluster to be set up from the console.
    assert "ConditionPathExists" not in unit and "ExecStart=/usr/local/bin/watacluster serve" in unit
    # It never gives up, and never takes away the folders that the containers mount.
    assert "Restart=always" in unit and "StartLimitIntervalSec=0" in unit and "RuntimeDirectory" not in unit
    # An update has the new release's agent take over from the one before.
    assert script.index("systemctl enable watacluster.service\n") < script.index("systemctl restart watacluster.service\n")
    # Its key and the cluster's secret, after the playbook loosened the whole folder.
    assert script.count('chmod -R u=rwX,go= "$APP_BASE_DIR/cluster"') == 2


def test_the_orders_to_the_agent_are_the_consoles_alone(compose_services):
    """Whoever reaches the agent's socket moves the lead, and lets servers in."""
    ways = {"/run/wata-console/agent": "/run/wata-console/agent:ro", "/run/wata-console/own": "/run/wata-console/own"}

    for name, service in compose_services.items():
        given = {volume.split(":")[0]: volume.split(":", 1)[1] for volume in service.get("volumes") or [] if volume.startswith("/run/wata-console")}
        assert given == (ways if name == "admin1" else {}), name
    script = open("deploy/install_package.sh").read()
    assert "d /run/wata-console 0711 root root -\nd /run/wata-console/agent 0700 root root -\nd /run/wata-console/own 0700 root root -\n" in script


def test_a_stop_by_hand_is_said_to_the_agent_before_and_a_start_after():
    script = open("deploy/install_package.sh").read()
    stop = script.split("> /usr/local/bin/watastop")[1].split("\nEOF\n")[0]
    start = script.split("> /usr/local/bin/watastart")[1].split("\nEOF\n")[0]

    assert stop.index('watacluster" rests') < stop.index("\ndocker compose")
    assert start.index("up -d --no-recreate") < start.index('watacluster" resumes')


def test_a_server_that_holds_a_copy_sends_no_dump():
    script = open("deploy/pg_backup.sh").read()
    send = script.split("send_offsite() {")[1].split("\n}\n")[0]

    assert send.index("pg_is_in_recovery()") < send.index("if ! age ")


@pytest.fixture
def backups(tmp_path):
    """The backups' script over a made-up pg_dump, whose disk is full while the file "full" is there. Left to its nights, the second
    wait makes room, and the fifth ends them."""
    programs, kept, full, waits = (tmp_path / name for name in ("bin", "backups", "full", "waits"))
    programs.mkdir()
    for name, does in {
        "pg_dump": f'while [ "$1" != -f ]; do shift; done; echo rows > "$2"\n'
                   f'[ ! -e "{full}" ] || {{ echo "pg_dump: error: No space left on device" >&2; exit 1; }}',
        "psql": "echo f",
        "sleep": f'echo "$1" >> "{waits}"; waited=$(wc -l < "{waits}")\n[ "$waited" -lt 2 ] || rm -f "{full}"\n[ "$waited" -lt 5 ]',
    }.items():
        (programs / name).write_text(f"#!/bin/sh\n{does}\n")
        (programs / name).chmod(0o755)

    def run(*asked, disk_full=False):
        if disk_full:
            full.touch()
        done = subprocess.run(["sh", "deploy/pg_backup.sh", *asked], capture_output=True, text=True, timeout=60,
                              env={"PATH": f"{programs}:{os.environ['PATH']}", "BACKUPS": str(kept)})
        return done, json.loads((kept / "last.json").read_text()), sorted(path.name for path in kept.glob("wata-*"))

    return run


def test_a_dump_that_fails_ends_with_an_error_for_the_release_that_waits_for_it(backups):
    done, said, kept = backups("now")
    assert done.returncode == 0 and said["ok"] is True and kept == [said["file"]]

    # It ended as if all was well, and the release went on without a copy of the database.
    done, said, left = backups("now", disk_full=True)
    assert done.returncode == 1 and done.stderr.splitlines()[-1] == "pg_dump: error: No space left on device"
    assert said["ok"] is False and said["detail"] == "pg_dump failed" and left == kept


def test_a_night_whose_dump_fails_does_not_end_the_nights(backups, tmp_path):
    done, said, kept = backups(disk_full=True)

    assert done.stderr == "pg_dump: error: No space left on device\n"
    assert len((tmp_path / "waits").read_text().splitlines()) == 5 and said["ok"] is True and kept == [said["file"]]


def test_no_python_is_left_in_what_runs_on_the_server():
    """The server keeps its own for Ansible, which installs."""
    shipped = [*glob.glob("deploy/*.yml"), *glob.glob("deploy/*.sh"), "deploy/pg_backup.Dockerfile", "Dockerfile", "docker_build.sh", "package.sh",
               "deploy/tools/ansible/playbooks/deploy_app.yml", "deploy/tools/ansible/playbooks/apply_release.yml",
               "deploy/tools/ansible/playbooks/renew_agent.yml"]
    assert "deploy/install_package.sh" in shipped and "deploy/docker-compose.yml" in shipped
    for path in shipped:
        text = open(path).read()
        assert not re.search(r"python|\.py\b|\bpip\b", re.sub(r"(?m)^\s*#.*$", "", text)), path


def test_no_container_names_a_file_of_a_releases_folder(compose_services):
    """Every host path is under /app/wata whatever the release: a container left on an older release keeps
    its mounts when the newer one's files are what compose reads, and pruning a release's folder takes none."""
    for name, service in compose_services.items():
        for volume in service.get("volumes") or []:
            assert not volume.startswith("./"), (name, volume)


def test_a_release_holds_what_its_image_is_made_of_built_before_it(ci_jobs, dockerfile):
    package, build = open("package.sh").read(), open("docker_build.sh").read()
    assert package.index("./go_build.sh") < package.index("cp -r ./bin _tmp_package/wata/$VERSION/") < package.index("zip -r")
    assert package.index("npm run build:runner") < package.index("cp -r ./src/admin/static ")
    # Executable whatever the playbook made of the files' modes.
    assert "COPY --chmod=755 ./bin /app/bin" in dockerfile
    # Each thing copied into the image is shipped, and a change of it builds the image again.
    copied = [line.split()[-2].removeprefix("./") for line in dockerfile if line.startswith("COPY ")]
    assert sorted(copied) == ["VERSION", "bin", "src/admin/static", "src/ta_engine/checker", "src/ta_engine/runner"]
    content = re.search(r'BASE_CONTENT="\$\(content (.*)\)"', build)[1].split()
    assert sorted(content) == sorted(["Dockerfile", *copied])
    for path in copied:
        assert re.search(rf"^cp (-r )?.*\./{re.escape(path)}\b.* _tmp_package/wata/\$VERSION/", package, re.M), path
    # Nothing else of src/ leaves the repository.
    assert not re.search(r"^cp (-r )?\./src ", package, re.M)

    steps = ci_jobs["image"]["steps"]
    built = {name: next(index for index, step in enumerate(steps) if name in step.get("run", ""))
             for name in ("./go_build.sh", "npm run build:checker", "./docker_build.sh")}
    assert max(built["./go_build.sh"], built["npm run build:checker"]) < built["./docker_build.sh"]
    go = next(step for step in steps if step.get("uses", "").startswith("actions/setup-go@"))
    assert go["with"]["go-version-file"] == "go.mod"
    # What an install checks before it names the release the newest.
    assert "/app/bin/watactl check-image" in _runs(ci_jobs["image"])


def _runs(job) -> str:
    return "\n".join(step.get("run", "") for step in job["steps"])


def test_ci_runs_every_test_of_the_go(ci_jobs):
    asked = _runs(ci_jobs["go"])
    assert "go vet ./..." in asked and "go vet -tags conformance ./..." in asked and "go test -race ./..." in asked
    # Those built with the tag alone are run where they are, each by its name.
    [names, packages] = re.search(r"go test -race -tags conformance -run '([^']+)' (.+)", asked).groups()
    tagged = {os.path.dirname(path): open(path, encoding="utf-8").read() for path in glob.glob("internal/**/*_test.go", recursive=True)
              if open(path, encoding="utf-8").readline().startswith("//go:build conformance")}
    assert sorted(f"./{folder}" for folder in tagged) == sorted(packages.split())
    for folder, text in tagged.items():
        assert all(re.search(names, test) for test in re.findall(r"^func (Test\w+)", text, re.M)), folder


def test_ci_looks_at_wata_from_outside(ci_jobs):
    job = ci_jobs["outside"]
    parts = job["strategy"]["matrix"]["part"]
    run = next(step for step in job["steps"] if "pytest" in step.get("run", ""))

    assert run["run"] == "PYTHONPATH=./:src/ pytest ${{ matrix.part }}" and run["env"]["WATA_TEST_REQUIRE_LIVE"] == "1"
    assert job["services"] == ci_jobs["infrastructure"]["services"]
    # A test that no part names would never run, and one that two name would run twice.
    ran = [path for part in parts for word in part.split() for name in glob.glob(word)
           for path in (glob.glob(f"{name}/**/test_*.py", recursive=True) if os.path.isdir(name) else [name])]
    assert sorted(ran) == sorted(glob.glob("conformance/**/test_*.py", recursive=True))


def test_the_checks_that_wait_for_a_change_know_what_they_look_at(workflows):
    for name in ("deploy.yml", "cluster.yml"):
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
    steps = ['"$VERSION_DIR/docker_build.sh"', '"$VERSION_DIR/bin/watadeploy" check-image "$VERSION"', "/app/bin/watactl vault keygen", named,
             '"$VERSION_DIR/bin/watadeploy" bootstrap']
    positions = [install.index(step) for step in steps]
    assert positions == sorted(positions)
    # The package no longer names the newest release itself.
    assert "cp ./VERSION _tmp_package/wata/\n" not in open("package.sh").read()
    assert "cp ./VERSION _tmp_package/wata/$VERSION/" in open("package.sh").read()


# ── The credentials' keys ──


def _role(service) -> str | None:
    for variable in service.get("environment") or []:
        if isinstance(variable, str) and variable.startswith("WATA_APP_ROLE="):
            return variable.split("=", 1)[1]
    return None


def test_each_service_is_given_its_own_key_and_no_other(compose_services):
    # Those that read a credential (internal/vault holds its list to this one): all but the control service.
    readers = {_role(service) for service in compose_services.values() if _runs_wata(service)} - {"service_control"}
    given = {}
    for name, service in compose_services.items():
        private = [volume for volume in service.get("volumes") or [] if volume.startswith("../../keys/") and "/public" not in volume]
        if _role(service) in readers:
            assert private == [f"../../keys/{_role(service)}:/app/keys/own:ro"], name
            assert "../../keys/public:/app/keys/public:ro" in service["volumes"], name
            given[_role(service)] = name
        else:
            # The control service, PostgreSQL, RabbitMQ, Traefik, the backups and the tools: no private key.
            assert private == [], name
    assert set(given) == readers and len(readers) == 10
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
    assert tools["entrypoint"] == ["/app/bin/watactl", "vault"] and tools["command"] == ["migrate", "--dry-run"]
    modes = _mount_modes(tools)
    # .env is read as lines, never run, and never written.
    assert modes["/app/wata.env"] == "ro" and modes["/app/keys/public"] == "ro"
    assert "/app/keys/own" not in modes
    assert "ports" not in tools and "labels" not in tools
    # Run with every service stopped, at a deploy: it starts the database itself.
    assert tools["depends_on"]["postgres1"] == {"condition": "service_healthy"}


def test_the_servers_commands_run_on_the_newest_release_in_a_container_of_their_own():
    script = open("deploy/install_package.sh").read()
    tool = script.split("cat << 'EOF' > /usr/local/bin/watatool")[1].split("\nEOF\n")[0]

    assert '"$VARIABLE=wata-base:$VERSION"' in tool
    # Its mounts and key, never its dependencies, and never one of Traefik's servers: a container of the web
    # server's taking part of TradingView's webhooks would answer none of them.
    assert "run --rm --no-deps --label traefik.enable=false" in tool
    # Run inside a service, it would be the program of the release that its container was last made with.
    assert not re.search(r"^\s*(exec )?docker (compose .*)?exec ", script, re.M)


def test_every_compose_command_of_the_server_reads_the_pins_after_env():
    script = open("deploy/install_package.sh").read()
    lines = [line for line in script.splitlines() if "docker compose" in line and not line.lstrip().startswith("#")]

    assert len(lines) >= 5
    for line in lines:
        assert "release/images.env" in line or "PINS_FILE" in line or line.rstrip().endswith("\\"), line
    start = script.split("> /usr/local/bin/watastart")[1].split("\nEOF\n")[0]
    assert 'PINS_FILE="\\$APP_BASE/release/images.env"' in start
    # What exists is never recreated by a start: watadeploy recreates, one container at a time.
    assert "up -d --no-recreate" in start


def test_the_admins_requests_and_config_changes_reach_watadeploy_through_systemd():
    script = open("deploy/install_package.sh").read()
    requests = script.split("/etc/systemd/system/watadeploy-requests.path")[1].split("\nEOF\n")[0]
    served = script.split("/etc/systemd/system/watadeploy-requests.service")[1].split("\nEOF\n")[0]
    config = script.split("/etc/systemd/system/watadeploy-config.path")[1].split("\nEOF\n")[0]

    assert "DirectoryNotEmpty=/app/wata/var/lib/admin/deploy/requests" in requests
    assert "ExecStart=/usr/local/bin/watadeploy serve-requests" in served and "Type=oneshot" in served
    assert "PathChanged=/app/wata/etc/config.json" in config
    assert "systemctl enable --now watadeploy-requests.path watadeploy-config.path" in script


def test_the_disk_is_sampled_every_hour_on_the_host_and_only_read_by_the_admin(compose_services):
    script = open("deploy/install_package.sh").read()
    wrapper = script.split("/usr/local/bin/watadisk\n")[1].split("\nEOF\n")[0]
    timer = script.split("/etc/systemd/system/watadisk.timer")[1].split("\nEOF\n")[0]
    service = script.split("/etc/systemd/system/watadisk.service")[1].split("\nEOF\n")[0]

    # The newest release's own program, on the server itself, as watadeploy.
    assert 'exec "/app/wata/$VERSION/bin/watadisk" "$@"' in wrapper
    assert "OnCalendar=*-*-* *:07:00" in timer and "Persistent=true" in timer
    # Never in the trading services' way.
    assert "ExecStart=/usr/local/bin/watadisk now" in service and "Type=oneshot" in service
    assert "Nice=19" in service and "IOSchedulingClass=idle" in service
    assert "watadisk.timer" in script.split("systemctl enable --now")[1].splitlines()[0]
    # What the collector writes is what the admin reads, and only reads.
    assert "mkdir -p /app/wata/var/lib/disk\n" in script
    assert "../../var/lib/disk:/app/var/lib/disk:ro" in compose_services["admin1"]["volumes"]
    # The scheduler reads it through the whole of var/lib, which it mounts already.
    assert "/app/var/lib" in _container_paths(compose_services["scheduler1"])


def test_the_install_script_makes_the_keys_once_for_root_alone():
    script = open("deploy/install_package.sh").read()

    keygen = 'docker run --rm -v "$APP_BASE_DIR/keys:/keys" "wata-base:$VERSION" /app/bin/watactl vault keygen --root /keys'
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
    assert control["environment"] == ["WATA_APP_ROLE=service_control", "WATA_RUNTIME=go"]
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


def test_the_image_is_nodes_small_one_and_starts_nothing_by_itself(dockerfile):
    version = open("admin_ui/.nvmrc").read().strip()

    # The Node that the Pine runner is built and tested with, which runs it.
    assert dockerfile[0] == f"FROM node:{version}-trixie-slim" and sum(line.startswith("FROM") for line in dockerfile) == 1
    # Node's own entry point would have Node read the program that the compose file names.
    assert "ENTRYPOINT []" in dockerfile and not any(line.startswith("CMD") for line in dockerfile)
    assert dockerfile[1] == "WORKDIR /app" and 'ENV WATA_CONFIG_PATH="/app/etc/config.json"' in dockerfile


def test_the_image_knows_the_authorities_before_it_holds_the_release(dockerfile):
    """Node's small image has none: nobody could be asked over TLS. Before the release, or each deploy would fetch them again."""
    fetched = next(i for i, line in enumerate(dockerfile) if line.startswith("RUN apt-get update"))
    assert "ca-certificates" in " ".join(dockerfile[fetched:fetched + 3])
    assert fetched < min(i for i, line in enumerate(dockerfile) if line.startswith("COPY "))


def test_the_checker_of_tradingviews_rules_is_built_beside_the_runner_never_inside_it(ci_jobs):
    built = "npm ci && npm run build && npm run build:runner && npm run build:checker"
    assert built in open("package.sh").read() and built in _runs(ci_jobs["image"])
    config = open("admin_ui/vite.checker.config.ts").read()
    assert "outDir: '../src/ta_engine/checker'" in config and "entryFileNames: 'check.mjs'" in config
    assert "src/ta_engine/checker/" in open(".gitignore").read()


def test_ci_runs_the_images_own_checks_and_its_pine_runner_in_it(ci_jobs):
    asked = _runs(ci_jobs["image"])
    for command in ("check-image", "manifest", "ta-runner"):
        assert re.search(rf"/app/bin/watactl (wata-base:ci )?{command}\b", asked), command
    assert "node --version" in asked and "no Python" in " ".join(step.get("name", "") for step in ci_jobs["image"]["steps"])


def test_ci_runs_on_one_python(ci_jobs):
    asked = {name: step["with"]["python-version"] for name, job in ci_jobs.items() for step in job["steps"]
             if step.get("uses", "").startswith("actions/setup-python@")}

    assert {"files", "outside", "whole-cluster"} == set(asked) and len(set(asked.values())) == 1, asked


def test_ci_builds_the_images_as_the_server_does(ci_jobs):
    assert "./docker_build.sh" in _runs(ci_jobs["image"]) and "docker build ." not in _runs(ci_jobs["image"])
    assert open("docker_build.sh").read().count("--platform=linux/amd64") == 2


def test_ci_checks_that_nothing_is_installed_that_requirements_does_not_name(ci_jobs):
    commands = _runs(ci_jobs["files"])
    assert "pip freeze > installed.txt" in commands and "tests/requirements_lock.py requirements.txt installed.txt" in commands


def test_the_live_tests_get_the_database_and_the_queue_of_the_compose_file(compose_services, ci_jobs):
    services = ci_jobs["infrastructure"]["services"]

    assert services["postgres"]["image"] == compose_services["postgres1"]["image"]
    assert services["rabbitmq"]["image"] == compose_services["rabbitmq1"]["image"]
    [step] = [step for step in ci_jobs["infrastructure"]["steps"] if step.get("run") == "go test -count=1 ./internal/..."]
    # Without it the tests would be skipped, and the job green for nothing.
    assert step["env"]["WATA_TEST_REQUIRE_LIVE"] == "1" and "WATA_TEST_RABBITMQ" in step["env"]
    assert step["env"]["WATA_TEST_POSTGRES_DSN"].endswith("@localhost:5432/wata")
    # Those that make servers of their own make them of the version that the server runs.
    major = re.fullmatch(r"postgres:(\d+)-alpine", compose_services["postgres1"]["image"])[1]
    assert step["env"]["WATA_TEST_POSTGRES_BIN"] == f"/usr/lib/postgresql/{major}/bin"
    assert any(f"install -y --no-install-recommends postgresql-{major}\n" in step.get("run", "") for step in ci_jobs["infrastructure"]["steps"])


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
    step = next(step for step in ci_jobs["image"]["steps"] if "/pg_backup.sh now" in step.get("run", ""))

    assert "RCLONE_CONFIG_OFFSITE_TYPE=local" in step["run"] and "age-keygen" in step["run"]
    assert "age -d -i /key/identity.txt" in step["run"] and "pg_restore --list" in step["run"]
    # Read without the key, the step fails (a "!" would not fail it under bash -e).
    assert 'pg_restore --list "/bucket/$sealed"; then' in step["run"] and "exit 1" in step["run"]
    # So does a dump of a database that is not there, were it said to be made.
    assert '-e PGDATABASE=none "$backup" /pg_backup.sh now; then' in step["run"]


def test_ci_deploys_a_whole_server_from_the_operators_package(ci_jobs):
    said = "\n".join(step.get("run", "") for step in ci_jobs["whole-deploy"]["steps"])
    order = [said.index(command) for command in ("git worktree add", "./package.sh", "whole_deploy.py packages", "whole_deploy.py take-this-machine")]
    assert order == sorted(order)
    # The former release is found in the history.
    assert ci_jobs["whole-deploy"]["steps"][0]["with"]["fetch-depth"] == 0


def test_the_whole_deploy_takes_no_machine_but_githubs():
    asked = subprocess.run([sys.executable, "conformance/whole_deploy.py", "take-this-machine", "rehearsed", "ansible-playbook"],
                           env={"PATH": os.environ["PATH"]}, capture_output=True, text=True, timeout=60)
    assert asked.returncode == 2 and "takes the whole machine" in asked.stderr and not asked.stdout


def test_the_mac_does_not_pull_a_dump_being_encrypted():
    assert "--exclude '.offsite/'" in open("lab/sync.sh").read()


def test_a_deploy_installs_then_applies_what_may_go_through_watadeploy():
    with open("deploy/tools/ansible/playbooks/deploy_app.yml") as playbook:
        installs, *applies = yaml.safe_load(playbook)
    with open("deploy/tools/ansible/playbooks/apply_release.yml") as applied:
        tasks = [*installs["tasks"], *yaml.safe_load(applied)]
    names = [task.get("name", "") for task in tasks]
    # Where there are several servers, the one that leads comes last, and not at all when another failed.
    assert [play["hosts"] for play in applies] == ["wata_waits", "wata_votes", "wata_leads"]
    for play in applies:
        assert play["serial"] == 1 and play["any_errors_fatal"] is True
        renewed = [{"import_tasks": "renew_agent.yml"}]
        assert play["tasks"] == (renewed if play["hosts"] == "wata_votes" else [*renewed, {"import_tasks": "apply_release.yml"}])
    assert installs["any_errors_fatal"] is True
    # So are their agents, which the install leaves as they are.
    assert "later" in tasks[names.index("Run the installation script")]["environment"]["WATA_AGENT"]
    assert '"${WATA_AGENT:-}" != later' in open("deploy/install_package.sh").read()

    assert names.index("Transfer the application package") < names.index("Run the installation script") \
        < names.index("Say what the release changes, container by container") < names.index("Apply what may go now")
    apply = tasks[names.index("Apply what may go now")]
    # The guards are watadeploy's, container by container: the playbook keeps none of its own.
    assert "/usr/local/bin/watadeploy apply --by playbook" in apply["command"]
    assert "'--force' if (force | bool)" in apply["command"] and "'--services ' + services" in apply["command"]
    assert apply["when"] == ["apply == 'now'", "not (full | bool)"]
    assert all(play["vars"] == {"apply": "now", "services": "", "force": False, "full": False} for play in applies if play["hosts"] != "wata_votes")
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
    for path in ("Dockerfile", "bin/manifest.json", "src/admin/static/index.html", "src/ta_engine/checker/check.mjs",
                 "src/ta_engine/runner/runner.mjs", "deploy/pg_backup.Dockerfile", "deploy/pg_backup.sh"):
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
    # Installed again, nothing is built; something that the image is made of changed, it alone is built again.
    assert run().returncode == 0 and len(builds()) == 2
    for number, path in enumerate(("src/ta_engine/runner/runner.mjs", "src/admin/static/index.html", "bin/wata-trader"), 1):
        (release / path).write_text("changed")
        assert run().returncode == 0
        assert [build["tag"] for build in builds()][2:] == ["wata-base:0.61.0"] * number, path


def test_a_failed_build_fails_the_script(stand_in_docker):
    """The install stops there, the running release untouched (bash ran the script without -e before v0.61.0)."""
    _, run, builds, fail = stand_in_docker
    fail("wata-base:0.61.0")

    done = run()
    assert done.returncode != 0
    assert builds() == []


# The server's commands: the wrappers of the install script, taken out of it and run by bash in a folder made up as the
# server's, with a docker and programs that only write down how they were called. And the install itself, up to where it
# changes anything.

INSTALLED = ("watadeploy", "watadisk", "watatool", "watasaxoauth", "watawebtoken", "wataadminpasswd", "wataadmintotp",
             "watamcptoken", "watavault", "wataprices")


def _written(script, path):
    """What the install script writes at ``path``."""
    return script.split(f"cat << 'EOF' > {path}\n")[1].split("\nEOF\n")[0] + "\n"


@pytest.fixture
def commands(tmp_path):
    script = open("deploy/install_package.sh").read()
    base, commands, log = tmp_path / "wata", tmp_path / "bin", tmp_path / "called"

    def put(path, text):
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text)
        path.chmod(0o755)

    def moved(text):
        return text.replace("/app/wata", str(base)).replace("/usr/local/bin/", f"{commands}/")

    for name in INSTALLED:
        put(commands / name, moved(_written(script, f"/usr/local/bin/{name}")))

    def moved_all(text):
        return moved(text).replace(" /etc/", f" {tmp_path}/etc/")

    def stand_in(path, name):
        put(path, f'#!/bin/bash\nprintf "%s\\n" "{name} $*" >> "{log}"\nexit "${{STAND_IN_ENDS:-0}}"\n')

    stand_in(commands / "docker", "docker")
    # For whoever still asks it something: it would be seen.
    stand_in(commands / "python3", "python3")
    for name in ("watadeploy", "watadisk", "watacluster"):
        stand_in(base / "0.61.0" / "bin" / name, name)
    # What a server that only votes is given beside.
    for name in ("systemctl", "systemd-tmpfiles", "ufw"):
        stand_in(commands / name, name)
    for folder in ("tmpfiles.d", "systemd/system"):
        (tmp_path / "etc" / folder).mkdir(parents=True)
    # An install: what it does before it changes anything, then the deploy's own commands as it calls them.
    first, then = script.split("# Create necessary directories\n")
    asked = re.findall(r'^(?:if ! )?("\$VERSION_DIR/bin/watadeploy" [^;>|]*|watadeploy prune)', then, re.MULTILINE)
    put(base / "0.61.0" / "deploy" / "install_package.sh", moved_all(first) + "\n".join(asked) + "\n")
    (base / "0.61.0" / "VERSION").write_text("0.61.0")
    (base / "VERSION").write_text("0.61.0")
    (base / ".env").write_text("POSTGRES_PASSWORD=one\nRABBITMQ_PASSWORD=two\n")
    (base / "etc").mkdir()
    (base / "etc/config.json").write_text('{"mine": 1}')

    class Server:
        folder = base

        def install(self, *words):
            return self.run(base / "0.61.0" / "deploy" / "install_package.sh", *words)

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


# Each command, and what it calls.
CALLED = [
    (("watadeploy", "apply", "--services", "a b"), "watadeploy apply --services a b"),
    (("watadisk", "now"), "watadisk now"),
    (("watasaxoauth",), "compose tool: trader1 /app/bin/watactl saxo-login"),
    (("watawebtoken",), "compose tool: web_server1 /app/bin/watactl web-token"),
    (("watawebtoken", "--new"), "compose tool: web_server1 /app/bin/watactl web-token --new"),
    (("wataadminpasswd",), "compose tool: admin1 /app/bin/watactl admin --set-password"),
    (("wataadmintotp",), "compose tool: admin1 /app/bin/watactl admin --enable-totp"),
    (("wataadmintotp", "--disable"), "compose tool: admin1 /app/bin/watactl admin --disable-totp"),
    (("watamcptoken",), "compose tool: admin1 /app/bin/watactl admin --mcp-token list"),
    (("watamcptoken", "create", "a", "--days", "9"), "compose tool: admin1 /app/bin/watactl admin --mcp-token create a --days 9"),
    # Saxo's login is written back by a container that can open it.
    (("watavault", "export-saxo"), "compose tool: trader1 /app/bin/watactl vault export-saxo"),
    (("watavault", "migrate", "--purge-old"), "compose --profile tools run --rm vault_tools migrate --purge-old"),
    (("watavault",), "compose --profile tools run --rm vault_tools"),
    (("wataprices", "--from", "2026-10-12"), "compose tool: price_recorder1 /app/bin/watactl prices export --from 2026-10-12"),
    (("wataprices",), "compose tool: price_recorder1 /app/bin/watactl prices export"),
    (("wataprices", "probe", "--keywords", "US Tech 100"), "compose tool: price_recorder1 /app/bin/watactl prices probe --keywords US Tech 100"),
    (("wataprices", "tradable"), "compose tool: price_recorder1 /app/bin/watactl prices tradable"),
    (("wataprices", "history", "--days", "2026-11-24"), "compose tool: price_recorder1 /app/bin/watactl prices history --days 2026-11-24"),
]


@pytest.mark.parametrize("words, calls", CALLED, ids=[" ".join(words) for words, _ in CALLED])
def test_what_each_command_of_the_server_runs(commands, words, calls):
    assert commands.run(*words) == ([calls], 0, "")
    # What it ends with is the program's.
    assert commands.run(*words, STAND_IN_ENDS="3")[:2] == ([calls], 3)


@pytest.mark.parametrize("words", [("watasaxoauth",), ("watawebtoken", "--new"), ("wataadminpasswd",), ("watavault", "migrate"), ("wataprices",)], ids=" ".join)
def test_a_command_is_for_the_server_that_leads(commands, words):
    (commands.folder / "cluster").mkdir()
    (commands.folder / "cluster" / "cluster.json").write_text("{}")

    called, code, _ = commands.run(*words)
    assert code == 0 and called[0] == "watacluster leads" and len(called) == 2
    # Another leads: nothing is made.
    called, code, _ = commands.run(*words, STAND_IN_ENDS="1")
    assert code == 1 and called == ["watacluster leads"]


def test_a_new_server_joins_without_the_settings_that_the_leader_gives(commands):
    (commands.folder / ".env").unlink()
    (commands.folder / "etc/config.json").unlink()
    assert commands.install()[1] == 1
    called, code, _ = commands.install("--joins")
    assert code == 0 and "watadeploy check-image 0.61.0" in called
    # One that has a WATA of its own is left as it is, unless it only holds the example.
    (commands.folder / "etc/config_example.json").write_text("{}")
    (commands.folder / "etc/config.json").write_text("{}")
    assert commands.install("--joins")[1] == 0
    (commands.folder / "etc/config.json").write_text('{"mine": 1}')
    for mode in ("--joins", "--vote-only"):
        called, code, wrong = commands.install(mode)
        assert code == 1 and "nothing was changed" in wrong and called == [], mode
    assert commands.install("--else")[1] == 1


def test_an_install_without_its_configuration_is_refused_before_docker_makes_a_folder_of_it(commands):
    config = commands.folder / "etc/config.json"
    config.unlink()
    called, code, wrong = commands.install()
    assert code == 1 and "config.json is not there: nothing was changed" in wrong and "watadeploy check-image 0.61.0" not in called
    # What an install of before left there: the file copied over it would go inside.
    config.mkdir()
    for mode in ((), ("--joins",)):
        called, code, wrong = commands.install(*mode)
        assert code == 1 and f"rmdir {config}" in wrong and "watadeploy check-image 0.61.0" not in called, mode


def test_a_server_that_only_votes_keeps_its_newest_releases(commands):
    """It has no Docker to ask what runs, and a disk as small as itself."""
    (commands.folder / ".env").unlink()
    (commands.folder / "etc/config.json").unlink()
    for name in ("0.9.0", "0.10.0", "0.59.1", "0.60.0", "0.62.0", "1.2", "0.60.0.old", "cluster"):
        (commands.folder / name / "bin").mkdir(parents=True)
    called, code, wrong = commands.install("--vote-only")
    assert code == 0, wrong
    assert "systemctl restart watacluster.service" in called and not [line for line in called if line.startswith(("docker", "watadeploy prune"))]
    assert {one.name for one in commands.folder.iterdir()} == {"VERSION", "0.60.0", "0.61.0", "0.62.0", "1.2", "0.60.0.old", "etc", "cluster"}
    # One of before is installed again: it is kept whatever its number.
    for name in ("0.63.0", "0.64.0"):
        (commands.folder / name).mkdir()
    assert commands.install("--vote-only")[1] == 0
    assert {one.name for one in commands.folder.iterdir() if re.fullmatch(r"\d+\.\d+\.\d+", one.name)} == {"0.61.0", "0.62.0", "0.63.0", "0.64.0"}


def test_an_agent_is_not_made_again_while_the_vote_is_silent(commands):
    """What trades goes on by the word of the agents then, and one that was made again gives none."""
    (commands.folder / ".env").unlink()
    (commands.folder / "etc/config.json").unlink()
    program = commands.folder / "0.61.0/bin/watacluster"
    program.write_text('#!/bin/bash\n[ "$1" != may-renew ] || { echo "The vote does not answer this server." >&2; exit 1; }\n')
    called, code, wrong = commands.install("--vote-only")
    assert code == 0 and "systemctl enable watacluster.service" in called and "systemctl restart watacluster.service" not in called
    assert "The vote does not answer" in wrong and "Once the vote answers: systemctl restart watacluster.service" in wrong

    with open("deploy/tools/ansible/playbooks/renew_agent.yml") as playbook:
        asks, starts, waits = yaml.safe_load(playbook)
    assert asks["command"].endswith("watacluster may-renew") and asks["when"] == "not (force | default(false) | bool)"
    assert starts["command"].endswith("systemctl restart watacluster.service") and waits["command"].endswith("watacluster at-work")


@pytest.mark.parametrize("ends", [0, 2, 4])
def test_a_deploy_that_fails_is_not_said_to_be_installed(tmp_path, ends):
    tools, bin = tmp_path / "deploy/tools", tmp_path / "bin"
    (tools / "ansible/inventory").mkdir(parents=True)
    (tools / "ansible/inventory/inventory.ini").write_text("[wata_server]\n")
    (tmp_path / "VERSION").write_text("0.61.0")
    script = tools / "deploy_app_to_your_server.sh"
    script.write_text(open("deploy/tools/deploy_app_to_your_server.sh").read())
    script.chmod(0o755)
    bin.mkdir()
    (bin / "ansible-playbook").write_text(f'#!/bin/bash\necho "$*"\nexit {ends}\n')
    (bin / "ansible-playbook").chmod(0o755)
    done = subprocess.run([script, "-e", "apply=none"], cwd=tools, env={"PATH": f"{bin}:/usr/bin:/bin"}, capture_output=True, text=True, timeout=60)
    assert done.returncode == ends and "deploy_app.yml -i ansible/inventory/inventory.ini -e apply=none" in done.stdout
    assert ("0.61.0 is installed" in done.stdout) is (ends == 0) and ("did not go to its end" in done.stderr) is (ends != 0)


def test_every_command_of_the_server_may_be_run():
    script = open("deploy/install_package.sh").read()
    written = re.findall(r"^cat << '?EOF'? > /usr/local/bin/(\w+)$", script, re.M)
    assert set(INSTALLED) < set(written) and {words[0] for words, _ in CALLED} | {"watatool"} == set(INSTALLED)
    for name in written:
        assert script.count(f"chmod +x /usr/local/bin/{name}\n") == 1, name
    # What the releases with two languages left on the server goes.
    assert "rm -f /usr/local/lib/wata/tools.sh /usr/local/bin/watashadow\n" in script


def test_an_install_goes_by_the_programs_of_the_release_it_installs(commands):
    called, code, _ = commands.install()
    # They are seen to run first: it is refused before it changes anything when they do not.
    assert code == 0 and called == ["watadeploy --help", "watadisk --help", "watacluster --help", "watadeploy check-image 0.61.0", "watadeploy bootstrap", "watadeploy prune"]


@pytest.mark.parametrize("program", ["watadeploy", "watadisk", "watacluster"])
@pytest.mark.parametrize("broken", ["missing", "closed", "of another machine"])
def test_an_install_is_refused_before_it_changes_anything_when_its_programs_do_not_run(commands, program, broken):
    path = commands.folder / "0.61.0" / "bin" / program
    match broken:
        case "missing":
            path.unlink()
        case "closed":
            path.chmod(0o644)
        case _:
            path.write_bytes(b"\x7fELF\x00\x00of another machine\x00")
    called, code, said = commands.install()
    assert code == 1 and called == ["watadeploy --help", "watadisk --help"][:["watadeploy", "watadisk", "watacluster"].index(program)]
    assert f"bin/{program} does not run here" in said and "nothing was changed" in said
