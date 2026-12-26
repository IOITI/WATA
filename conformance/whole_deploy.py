"""
A server of WATA made from nothing on the machine that this runs on, which is given away for it: GitHub's. The last release
whose image held each service in Python too is installed on it by its own playbook, and every service runs in Go, as they did
in production. The package that the operator makes is then installed over it: each service goes to the image without Python,
back to the former release, and to the new one again. A next release is installed, applied, undone, and asked for again as the
console asks; every container is restarted; a release that a service does not start on is put back; what is old is cleaned up.
All of it on a real Docker, a real systemd and WATA's own containers.

    python3 conformance/whole_deploy.py packages wata_app_v1.2.0.zip <the former release's checkout, packaged> <folder>
    sudo python3 conformance/whole_deploy.py take-this-machine <that folder> <the operator's ansible-playbook>

The containers have no login, and no way out of the machine: these packages cut their network off, so they are kept in a folder
apart, and take the place of the operator's on GitHub's machine alone. The services that wait for a login to Saxo run, and are
never seen at work: no deploy moves them, they are made again by compose alone.
"""

import contextlib
import copy
import datetime
import json
import os
import pathlib
import re
import secrets
import shutil
import subprocess
import sys
import tempfile
import time
import traceback
import zipfile

ROOT = pathlib.Path(__file__).resolve().parent.parent
BASE = pathlib.Path("/app/wata")
CONFIG, PINS, STATUS = BASE / "etc/config.json", BASE / "release/images.env", BASE / "release/status/status.json"

# The last release whose image held Python, the one that was packaged, one that changes three containers, and one that the
# telegram service does not start on.
FORMER = "0.99.0"
FIRST = (ROOT / "VERSION").read_text().strip()
NEXT, BROKEN = (re.sub(r"\d+$", lambda patch, more=more: str(int(patch[0]) + more), FIRST) for more in (1, 2))
IN_ITS_CODE, IN_THEIR_DEFINITION = "web_server1", ("admin1", "service_control1")
UNSTARTED = "telegram1"

# WATA's containers here: those that are seen at work, and those that wait for a login to Saxo.
AT_WORK = ("web_server1", "telegram1", "scheduler1", "admin1", "service_control1", "capital_feed1", "ta_engine1")
WAITING = ("trader1", "position_monitor1", "watchlist_manager1")
BACKUPS, DATABASE = "pg_backup1", "postgres1"

# The image of the set-up service with what it otherwise downloads at each start.
SET_UP = "wata-setup:rehearsal"


# The packages.

def rewritten(text: str, *changes: tuple[str, str]) -> str:
    for before, after in changes:
        assert text.count(before) == 1, f"{before!r} is there {text.count(before)} times"
        text = text.replace(before, after)
    return text


def opened(package: pathlib.Path) -> tuple[str, dict[str, tuple[zipfile.ZipInfo, bytes]]]:
    """The release of a package, and its files."""
    release = re.fullmatch(r"wata_app_v(.+)\.zip", package.name)[1]
    with zipfile.ZipFile(package) as held:
        return release, {info.filename: (info, held.read(info)) for info in held.infolist() if not info.is_dir()}


def packed(folder: pathlib.Path, version: str, release: str, held: dict, changes: dict[str, str | bytes]) -> None:
    """The package of a release under another number, with these files changed."""
    own = f"wata/{release}/"
    with zipfile.ZipFile(folder / f"wata_app_v{version}.zip", "w", zipfile.ZIP_DEFLATED, compresslevel=1) as package:
        for name, (info, content) in held.items():
            info = copy.copy(info)
            if name.startswith(own):
                content = changes.get(name.removeprefix(own), content)
                info.filename = f"wata/{version}/{name.removeprefix(own)}"
            package.writestr(info, content)


def cut_off(release: str, held: dict) -> dict[str, str]:
    """The compose files of a release whose containers have no way out."""
    def text(name: str) -> str:
        return held[f"wata/{release}/deploy/{name}"][1].decode()

    return {
        "deploy/docker-compose.yml": rewritten(text("docker-compose.yml"), ("\nnetworks:\n  trade-net:\n", "\nnetworks:\n  trade-net:\n    internal: true\n")),
        "deploy/docker-compose.override.yml": rewritten(
            text("docker-compose.override.yml"), ("image: alpine:latest", f"image: {SET_UP}"), ("        apk add --no-cache jq bash &&\n", "")),
    }


def packages(built: str, former: str, folder: str) -> None:
    """The four releases: the former with its own playbook, and three of the one that was built, the first but for its network."""
    rehearsed = pathlib.Path(folder)
    (rehearsed / "former/deploy").mkdir(parents=True)
    [package] = pathlib.Path(former).glob("wata_app_v*.zip")
    release, held = opened(package)
    packed(rehearsed / "former", FORMER, release, held, {**cut_off(release, held), "VERSION": FORMER})
    (rehearsed / "former/VERSION").write_text(FORMER)
    shutil.copytree(pathlib.Path(former) / "deploy/tools", rehearsed / "former/deploy/tools")

    release, held = opened(ROOT / built)
    assert release == FIRST, release
    first = cut_off(release, held)
    # A program changes for real: only the web server's is made of this file.
    source = ROOT / "internal/webserver/webserver.go"
    before = source.read_text()
    with tempfile.TemporaryDirectory() as aside:
        try:
            source.write_text(before + '\nvar _ = "the next release of a rehearsal"\n')
            subprocess.run([ROOT / "go_build.sh", f"{aside}/bin"], cwd=ROOT, check=True)
        finally:
            source.write_text(before)
        programs = {f"bin/{one.name}": one.read_bytes() for one in pathlib.Path(aside, "bin").iterdir()}
    changed = sorted(name for name, program in programs.items() if program != held[f"wata/{release}/{name}"][1])
    print("The next release changes", *changed)
    assert "bin/wata-web-server" in changed and "bin/wata-telegram" not in changed, changed
    later = {
        **first, **programs, "VERSION": NEXT,
        "deploy/docker-compose.yml": rewritten(first["deploy/docker-compose.yml"], *(
            (f"      - WATA_APP_ROLE={role}\n", f"      - WATA_APP_ROLE={role}\n      - WATA_REHEARSAL=next\n") for role in ("admin", "service_control"))),
    }
    made_of = json.loads(programs["bin/manifest.json"])
    made_of["files"]["cmd/wata-telegram/main.go"] = "of a rehearsal"
    unstarted = {**later, "VERSION": BROKEN, "bin/manifest.json": json.dumps(made_of),
                 "bin/wata-telegram": '#!/bin/sh\necho "This release does not start."\nexit 1\n'}
    for version, changes in ((FIRST, first), (NEXT, later), (BROKEN, unstarted)):
        packed(rehearsed, version, release, held, changes)


# What is asked of the machine.

# What stands before the server's Python for whoever looks for it by its name, as the commands do: each call is written
# down, then made.
ASKED = pathlib.Path("/var/tmp/python-asked")
STAND_IN = f"""#!/bin/bash
printf '%s\\n' "$*" >> {ASKED}
exec /usr/bin/python3 "$@"
"""


def said(*words, code: int | None = 0, within: float = 900, folder: pathlib.Path = ROOT, quiet: bool = False, reads: str = "",
         **variables) -> subprocess.CompletedProcess:
    """A command run to its end, as root's own shell would: what it said, once it ended with this code (None for any)."""
    words = [str(word) for word in words]
    done = subprocess.run(words, cwd=folder, input=reads, capture_output=True, text=True, timeout=within, env={
        "PATH": "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "HOME": "/root", "LANG": "C.UTF-8", **variables})
    wrong = code is not None and done.returncode != code
    if wrong or not quiet:
        print("$", *(f"{name}={value}" for name, value in variables.items()), *words)
        print("".join(f"    {line}\n" for line in (done.stdout + done.stderr).splitlines()), end="")
    assert not wrong, f"{' '.join(words)} ended with {done.returncode}, not {code}"
    return done


def run(*words, **how) -> str:
    return said(*words, **how).stdout


def until(true, seconds: float = 180, every: float = 1.0):
    """What ``true()`` gives once it is something."""
    end = time.monotonic() + seconds
    while not (found := true()):
        assert time.monotonic() < end, f"still not so after {seconds:.0f} s"
        time.sleep(every)
    return found


def python_asked() -> list[str]:
    """What was asked of the server's Python for WATA since the last time."""
    asked = ASKED.read_text().splitlines() if ASKED.exists() else []
    ASKED.unlink(missing_ok=True)
    return [line for line in asked if "src." in line or "version_info" in line]


def in_go_alone() -> None:
    asked = python_asked()
    assert not asked, f"asked of the server's Python: {asked}"


def deploy(version: str, *options: str) -> str:
    """The release sent and installed, as the operator does."""
    checkout = ROOT / "former" if version == FORMER else ROOT
    return run("bash", "deploy_app_to_your_server.sh", "-e", f"version={version}", *options, folder=checkout / "deploy/tools", within=1800,
               ANSIBLE_NOCOLOR="1", ANSIBLE_STDOUT_CALLBACK="default", ANSIBLE_CALLBACK_RESULT_FORMAT="yaml")


def inspected(name: str) -> dict:
    return json.loads(run("docker", "inspect", name, quiet=True))[0]


def runs(name: str) -> str:
    """The release that a container runs, in Go always."""
    config = inspected(name)["Config"]
    assert "WATA_RUNTIME=go" in config["Env"], f"{name}: {config['Env']}"
    return config["Image"].rpartition(":")[2]


def containers() -> dict[str, str]:
    """Each container by its name, and which one it is: another once it is made again."""
    return dict(line.split() for line in run("docker", "ps", "-a", "--no-trunc", "--format", "{{.Names}} {{.ID}}", quiet=True).splitlines())


@contextlib.contextmanager
def moves(*names: str):
    """What is done meanwhile makes these containers again, and leaves every other as it was."""
    before = containers()
    yield
    after = containers()
    assert before.keys() == after.keys(), before.keys() ^ after.keys()
    moved = sorted(name for name, made in after.items() if made != before[name])
    assert moved == sorted(names), f"made again: {moved}"


def sql(text: str, code: int | None = 0) -> str:
    return run("docker", "exec", "postgres", "psql", "-X", "-q", "-U", "wata", "-d", "wata", "-tA", "-v", "ON_ERROR_STOP=1", "-c", text,
               code=code, quiet=True).strip()


def status() -> dict:
    return json.loads(STATUS.read_text())


def pins() -> dict[str, str]:
    return dict(line.split("=", 1) for line in PINS.read_text().splitlines() if "=" in line and not line.startswith("#"))


def image(name: str) -> bool:
    return said("docker", "image", "inspect", name, code=None, quiet=True).returncode == 0


def made_again_by_compose(names: tuple[str, ...], version: str) -> None:
    """Containers that no deploy moves, on a release's image and as its files say. They stay up, and wait."""
    text = PINS.read_text()
    for name in names:
        text = re.sub(rf"^(WATA_IMAGE_{name.upper()}=wata-base):.*$", rf"\1:{version}", text, flags=re.MULTILINE)
    PINS.write_text(text)
    run("docker", "compose", "--env-file", BASE / ".env", "--env-file", PINS, "up", "-d", "--no-deps", "--force-recreate", "--pull", "never", *names,
        folder=BASE / version / "deploy")
    time.sleep(20)
    for name in names:
        found = inspected(name)
        print(run("docker", "logs", "--tail", "5", name, quiet=True), end="")
        assert found["State"]["Running"] and found["RestartCount"] == 0 and runs(name) == version, (name, found["State"], found["RestartCount"])


def the_database_made_again(version: str) -> None:
    """The database as a release's files say: what a full restart does of it, which would wait here for services without a login."""
    run("docker", "compose", "--env-file", BASE / ".env", "--env-file", PINS, "up", "-d", "--no-deps", "--force-recreate", "--pull", "never", DATABASE,
        folder=BASE / version / "deploy")
    until(lambda: sql("SELECT count(*) FROM turbo_data_position", code=None) == "0")  # with what it held


def older(version: str) -> None:
    """A release of before, as an install left it: its folder and its image."""
    folder = BASE / version / "deploy"
    folder.mkdir(parents=True)
    (folder / "docker-compose.yml").write_text("services: {}\n")
    run("docker", "tag", SET_UP, f"wata-base:{version}", quiet=True)


def is_gone(version: str) -> bool:
    return not (BASE / version).exists() and not image(f"wata-base:{version}")


def keys_are_roots_alone() -> None:
    """What opens the credentials, which the playbook loosens at each deploy and the install closes again."""
    keys = {str(key): oct(key.stat().st_mode & 0o777) for key in (BASE / "keys").glob("*/private.key")}
    assert keys and set(keys.values()) == {"0o600"}, keys


def write_config(config: dict) -> None:
    """In the place of the one before, as the console's editor does."""
    partial = CONFIG.with_suffix(".tmp")
    partial.write_text(json.dumps(config, indent=2))
    partial.replace(CONFIG)


def asks(**wanted) -> dict:
    """What the console asks, left where it leaves it: systemd has watadeploy carry it out. Gives what became of it."""
    request = {"id": secrets.token_hex(16), **wanted, "asked_by": "a rehearsal",
               "asked_at": datetime.datetime.now(datetime.UTC).isoformat(timespec="seconds")}
    partial = BASE / "var/lib/admin/deploy" / request["id"]
    partial.write_text(json.dumps(request))
    partial.rename(BASE / f"var/lib/admin/deploy/requests/{request['id']}.json")
    done = until(lambda: next((one for one in status().get("requests", []) if one["id"] == request["id"] and one["state"] != "accepted"), None), 300)
    print("    the console's request:", done)
    assert done["state"] == "done", done
    return done


# The stories, each going on from the one before.

PASSWORDS = {"POSTGRES_PASSWORD": secrets.token_hex(16), "RABBITMQ_PASSWORD": secrets.token_hex(16)}


def configuration() -> dict:
    """The example's, on the database and the queue of this server, on days that the market is closed: nothing waits for the evening."""
    config = json.loads((ROOT / "etc/config_example.json").read_text())
    config["postgresql"]["dsn"] = f"postgresql://wata:{PASSWORDS['POSTGRES_PASSWORD']}@postgres1:5432/wata"
    config["rabbitmq"]["authentication"]["password"] = PASSWORDS["RABBITMQ_PASSWORD"]
    today = datetime.date.today()
    for rule in config["trade"]["rules"]:
        if rule["rule_type"] == "market_closed_dates":
            rule["rule_config"]["market_closed_dates"] = [(today + datetime.timedelta(more)).strftime("%d/%m/%Y") for more in (-1, 0, 1)]
    for service in ("ta_engine", "capital_feed"):
        config["trade"]["config"][service]["enabled"] = True
    return config


def a_server_from_nothing():
    """A server from nothing, installed by the playbook of the last release whose image held Python"""
    run("docker", "build", "-t", SET_UP, "-", quiet=True, reads="FROM alpine:latest\nRUN apk add --no-cache jq bash\n")
    CONFIG.parent.mkdir(parents=True)
    write_config(configuration())
    settings = {**PASSWORDS, "ACME_EMAIL": "nobody@wata.invalid", "API_DOMAIN": "wata.invalid", "COMPOSE_PROFILES": "admin,capital,ta"}
    (BASE / ".env").write_text("".join(f"{name}={value}\n" for name, value in settings.items()))
    deploy(FORMER, "-e", "tools=go", "-e", "apply=none")
    assert (BASE / "VERSION").read_text() == FORMER
    pinned = pins()
    assert {pinned.pop(f"WATA_IMAGE_{name.upper()}") for name in (*AT_WORK, *WAITING, "price_recorder1", "tools")} == {f"wata-base:{FORMER}"}
    assert pinned == {f"WATA_IMAGE_{BACKUPS.upper()}": f"wata-backup:{FORMER}"}
    keys_are_roots_alone()


def its_containers_start():
    """Its containers start, in Go as in production, and so do the server's commands"""
    with PINS.open("a") as pinned:
        pinned.writelines(f"WATA_RUNTIME_{name.upper()}=go\n" for name in (*AT_WORK, *WAITING, "backtests", "tools"))
    run("watastart")
    until(lambda: sql("SELECT count(*) FROM turbo_data_position", code=None) == "0")  # the trader makes the tables
    assert {name: runs(name) for name in (*AT_WORK, *WAITING)} == dict.fromkeys((*AT_WORK, *WAITING), FORMER)
    run("watadeploy", "status")
    assert status()["plan"]["now"] == status()["plan"]["pending"] == status()["plan"]["infrastructure"] == [], status()["plan"]
    python_asked()


def the_release_without_python():
    """The release without Python, installed by the playbook: each service goes to its image, one after the other"""
    with moves(*AT_WORK, BACKUPS):
        deploy(FIRST, "-e", f"services={','.join((*AT_WORK, BACKUPS))}")
    assert (BASE / "VERSION").read_text() == FIRST
    assert {name: runs(name) for name in AT_WORK} == dict.fromkeys(AT_WORK, FIRST)
    assert sorted(status()["plan"]["now"]) == sorted(WAITING) and status()["plan"]["pending"] == [], status()["plan"]
    # The database has two folders more: a deploy says so and leaves it as it is.
    assert status()["plan"]["infrastructure"] == [DATABASE], status()["plan"]
    assert not pathlib.Path("/usr/local/lib/wata/tools.sh").exists()
    keys_are_roots_alone()
    for unit in ("watadeploy-requests.path", "watadeploy-config.path", "watadisk.timer"):
        run("systemctl", "is-active", unit)
    with moves(*WAITING, "postgres"):  # the name of its container
        the_database_made_again(FIRST)
        made_again_by_compose(WAITING, FIRST)
    run("watadeploy", "status")
    assert status()["plan"]["now"] == status()["plan"]["pending"] == status()["plan"]["infrastructure"] == [], status()["plan"]
    in_go_alone()


def back_to_the_former_release_and_forward():
    """Back to the former release, installed again by its playbook: each service runs in Go on it. Then forward again"""
    for version in (FORMER, FIRST):
        with moves(*AT_WORK):
            deploy(version, "-e", f"services={','.join(AT_WORK)}")
        assert (BASE / "VERSION").read_text() == version
        assert {name: runs(name) for name in AT_WORK} == dict.fromkeys(AT_WORK, version)
        in_go_alone()


def two_of_them_are_undone_and_applied_again():
    """Two of them undone by the new release's command alone, then applied again"""
    for version, words in ((FORMER, ["rollback", *IN_THEIR_DEFINITION]), (FIRST, ["apply", "--services", ",".join(IN_THEIR_DEFINITION)])):
        with moves(*IN_THEIR_DEFINITION):
            run("watadeploy", *words)
        assert {name: runs(name) for name in IN_THEIR_DEFINITION} == dict.fromkeys(IN_THEIR_DEFINITION, version)
    in_go_alone()


def the_next_release_waits_for_a_position():
    """The next release, installed by the playbook: what changed is made again, but the web server, held by a position"""
    older("0.9.8")
    sql("INSERT INTO turbo_data_position (position_id, action, position_status) VALUES ('rehearsal', 'long', 'Open')")
    dumped = json.loads((BASE / "var/lib/backups/last.json").read_text())
    with moves(*IN_THEIR_DEFINITION):
        deploy(NEXT)
    in_go_alone()
    assert {name: runs(name) for name in (IN_ITS_CODE, *IN_THEIR_DEFINITION)} == {IN_ITS_CODE: FIRST, **dict.fromkeys(IN_THEIR_DEFINITION, NEXT)}
    assert json.loads((BASE / "var/lib/backups/last.json").read_text()) != dumped, "the database was not dumped before"
    # The newest three releases are kept: the install cleaned up what was before them.
    assert is_gone("0.9.8") and not is_gone(FORMER)
    keys_are_roots_alone()
    # What the position monitor's heartbeat says counts too.
    sql("INSERT INTO service_heartbeat (service, beat_at, figures) "
        "VALUES ('position_monitor', now(), '{\"positions_listed\": 2, \"close_intents\": []}')")
    assert "2 positions open" in run("watadeploy", "plan")
    assert status()["plan"]["pending"] == [IN_ITS_CODE], status()["plan"]
    run("watadeploy", "apply", "--services", IN_ITS_CODE)
    assert runs(IN_ITS_CODE) == FIRST


def what_waited_goes_once_the_position_is_closed():
    """The position closed, what waited goes"""
    sql("DELETE FROM service_heartbeat; DELETE FROM turbo_data_position")
    with moves(IN_ITS_CODE):
        run("watadeploy", "apply")
    assert runs(IN_ITS_CODE) == NEXT
    in_go_alone()


def it_is_undone_then_asked_for_by_the_console():
    """It is undone, then asked for again as the console asks"""
    with moves(IN_ITS_CODE):
        run("watadeploy", "rollback", IN_ITS_CODE)
    assert runs(IN_ITS_CODE) == FIRST
    run("watadeploy", "plan")
    assert status()["plan"]["now"] == [IN_ITS_CODE], status()["plan"]
    with moves(IN_ITS_CODE):
        asks(version=NEXT, containers=[IN_ITS_CODE], force=False)
    assert runs(IN_ITS_CODE) == NEXT
    in_go_alone()


def the_configuration_is_checked_at_each_change():
    """The configuration is checked each time it changes, on every image in use"""
    good = json.loads(CONFIG.read_text())
    wrong = copy.deepcopy(good)
    next(rule for rule in wrong["trade"]["rules"] if rule["rule_type"] == "market_hours")["rule_config"]["trading_start_hour"] = 23
    for config, taken, code in ((wrong, False, 1), (good, True, 0)):
        write_config(config)  # systemd sees it, and has it checked
        checked = until(lambda taken=taken: (one := status().get("config")) and all(use["accepted"] is taken for use in one["images"]) and one)
        assert {use["version"] for use in checked["images"]} == {FIRST, NEXT}, checked
        run("watadeploy", "check-config", code=code)
    in_go_alone()
    assert run("systemctl", "show", "-p", "Result", "--value", "watadeploy-config.service").strip() == "success"


def the_disk_is_sampled():
    """The disk is sampled"""
    run("watadisk", "now")
    sample = json.loads((BASE / "var/disk/latest.json").read_text())
    assert not sample["errors"], sample["errors"]
    run("watadisk", "show")
    run("systemctl", "start", "watadisk.service")
    in_go_alone()


def the_commands_that_run_in_a_container():
    """The commands that run in a container of their own, and touch no other"""
    with moves():
        made = re.search(r"^Token: (\S+)$", run("watawebtoken", "--new"), re.MULTILINE)[1]
        assert f"token: {made}\n" in run("watawebtoken")
        run("watamcptoken", "create", "rehearsal", "--days", "3")
        assert "rehearsal" in run("watamcptoken", "list")
        run("watamcptoken", "revoke", "rehearsal")
        run("watamcptoken", "list")
        assert "dry run" in run("watavault", "migrate", "--dry-run", code=None).lower()
    in_go_alone()


def every_container_is_stopped_and_started_again():
    """Every container is stopped and started again, on the newest release"""
    # The services that wait for a login are never at work: out of the project from here on.
    run("docker", "rm", "-f", *WAITING)
    compose = BASE / NEXT / "deploy/docker-compose.yml"
    compose.write_text(rewritten(compose.read_text(), *((f"\n  {name}:\n    image:", f'\n  {name}:\n    profiles: ["saxo"]\n    image:') for name in WAITING)))
    before = containers()
    run("watadeploy", "full", "--force", within=1500)
    after = containers()
    assert after.keys() == before.keys() and not set(after.values()) & set(before.values()), (before, after)
    assert {name: runs(name) for name in AT_WORK} == dict.fromkeys(AT_WORK, NEXT)
    in_go_alone()


def a_release_that_does_not_start_is_put_back():
    """A release that a service does not start on: the service goes back to its image of before"""
    deploy(BROKEN, "-e", "apply=none")
    with moves(UNSTARTED):
        told = run("watadeploy", "apply", "--services", UNSTARTED, code=3)
    assert f"back to wata-base:{NEXT}" in told and runs(UNSTARTED) == NEXT, told
    assert status()["last"]["steps"][0]["state"] == "rolled_back", status()["last"]
    assert inspected(UNSTARTED)["State"]["Status"] == "running"
    run("watadeploy", "status")
    in_go_alone()


def the_console_asks_for_a_cleanup():
    """What is old is cleaned up, as the console asks"""
    older("0.9.9")
    for content in "12":  # the first is left without a name
        run("docker", "build", "-t", "rehearsal:untagged", "-", quiet=True, reads=f"FROM {SET_UP}\nRUN echo {content} > /made\n")
    asks(action="cleanup")
    done = status()["cleanup"]
    print("    the clean-up:", done)
    assert "0.9.9" in done["removed"] and is_gone("0.9.9"), done
    # Three have come after it, and no container needs it any more: it stays all the same, as the last that holds Python.
    assert not is_gone(FORMER), done
    # What Docker gave back is read from what it prints.
    assert isinstance(done["images_bytes"], int) and isinstance(done["build_cache_bytes"], int) and not done.get("errors"), done
    in_go_alone()


STORIES = (
    a_server_from_nothing, its_containers_start, the_release_without_python, back_to_the_former_release_and_forward,
    two_of_them_are_undone_and_applied_again, the_next_release_waits_for_a_position, what_waited_goes_once_the_position_is_closed,
    it_is_undone_then_asked_for_by_the_console, the_configuration_is_checked_at_each_change, the_disk_is_sampled,
    the_commands_that_run_in_a_container, every_container_is_stopped_and_started_again, a_release_that_does_not_start_is_put_back,
    the_console_asks_for_a_cleanup,
)


def take_this_machine(rehearsed: str, ansible: str) -> int:
    if sys.platform != "linux" or os.getuid() != 0 or os.environ.get("GITHUB_ACTIONS") != "true" or BASE.parent.exists():
        print("This takes the whole machine: run by root on one of GitHub's, where there is no /app", file=sys.stderr)
        return 2
    for made in pathlib.Path(rehearsed).iterdir():  # the three packages, and the former release with its playbook
        shutil.move(made, ROOT / made.name)
    first = pathlib.Path("/usr/local/sbin")
    (first / "ansible-playbook").symlink_to(pathlib.Path(ansible).resolve(strict=True))
    (first / "python3").write_text(STAND_IN)
    (first / "python3").chmod(0o755)
    for checkout in (ROOT, ROOT / "former"):
        (checkout / "deploy/tools/ansible/inventory/inventory.ini").write_text(
            "[wata_server]\nlocalhost ansible_connection=local ansible_python_interpreter=/usr/bin/python3\n")
    failed = []
    for story in STORIES:
        print(f"::group::{story.__doc__}", flush=True)
        began, wrong = time.monotonic(), None
        try:
            story()
        except Exception as error:  # the next stories may still say something
            traceback.print_exc(file=sys.stdout)
            wrong = f"{type(error).__name__}: {error}"
            failed.append(story.__doc__)
        print("::endgroup::")
        print(f"{'FAILED' if wrong else 'ok':8}{time.monotonic() - began:6.0f} s  {story.__doc__}", flush=True)
        if wrong:
            print("        " + "\n        ".join(wrong.splitlines()), flush=True)
    if failed:
        print("::group::What the machine says")
        said("docker", "ps", "-a", code=None)
        for name in containers():
            said("docker", "logs", "--tail", "25", name, code=None)
        said("journalctl", "--no-pager", "-n", "200", "-u", "watadeploy-requests.service", "-u", "watadeploy-config.service", "-u", "watadisk.service", code=None)
        said("cat", STATUS, PINS, code=None)
        print("::endgroup::")
        print(f"{len(failed)} of {len(STORIES)} failed")
    return 1 if failed else 0


if __name__ == "__main__":
    match sys.argv[1:]:
        case ["packages", built, former, folder]:
            packages(built, former, folder)
        case ["take-this-machine", rehearsed, ansible]:
            sys.exit(take_this_machine(rehearsed, ansible))
        case _:
            sys.exit(__doc__)
