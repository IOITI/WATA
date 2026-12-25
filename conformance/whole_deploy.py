"""
A server of WATA made from nothing on the machine that this runs on, which is given away for it: GitHub's. The package that the
operator makes is installed by the playbook. A next release is then installed, applied, undone, and asked for again as the
console asks; every container is restarted; a release that a service does not start on is put back; what is old is cleaned up.
All of it is done by the server's commands in Go, on a real Docker, a real systemd and WATA's own containers. What only reads
is asked in both languages, which must say the same.

    python3 conformance/whole_deploy.py packages wata_app_v1.0.5.zip <folder>     the three releases it deploys, made from that one
    sudo python3 conformance/whole_deploy.py take-this-machine <that folder> <the operator's ansible-playbook>

The containers have no login, and no way out of the machine: these packages cut their network off, so they are kept in a folder
apart, and take the place of the operator's on GitHub's machine alone. The services that wait for a login to Saxo run, and are
never seen at work: no story moves them.
"""

import contextlib
import copy
import datetime
import difflib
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

# The release that was packaged, one that changes three containers, and one that the telegram service does not start on.
FIRST = (ROOT / "VERSION").read_text().strip()
NEXT, BROKEN = (re.sub(r"\d+$", lambda patch, more=more: str(int(patch[0]) + more), FIRST) for more in (1, 2))
IN_ITS_CODE, IN_THEIR_DEFINITION = "web_server1", ("admin1", "service_control1")
UNSTARTED = "telegram1"

# WATA's containers here: those that are seen at work, and those that wait for a login to Saxo.
AT_WORK = ("web_server1", "telegram1", "scheduler1", "admin1", "service_control1", "capital_feed1", "ta_engine1")
WAITING = ("trader1", "position_monitor1", "watchlist_manager1")
BACKUPS = "pg_backup1"

# The image of the set-up service with what it otherwise downloads at each start.
SET_UP = "wata-setup:rehearsal"


# The packages.

def rewritten(text: str, *changes: tuple[str, str]) -> str:
    for before, after in changes:
        assert text.count(before) == 1, f"{before!r} is there {text.count(before)} times"
        text = text.replace(before, after)
    return text


def packages(built: str, folder: str) -> None:
    """The three releases, the first the one that was built, but for its network."""
    rehearsed = pathlib.Path(folder)
    rehearsed.mkdir()
    with zipfile.ZipFile(ROOT / built) as package:
        held = {info.filename: (info, package.read(info)) for info in package.infolist() if not info.is_dir()}
    own = f"wata/{FIRST}/"

    def text(name: str) -> str:
        return held[own + name][1].decode()

    compose = rewritten(text("deploy/docker-compose.yml"), ("\nnetworks:\n  trade-net:\n", "\nnetworks:\n  trade-net:\n    internal: true\n"))
    cut_off = {
        "deploy/docker-compose.yml": compose,
        "deploy/docker-compose.override.yml": rewritten(
            text("deploy/docker-compose.override.yml"), ("image: alpine:latest", f"image: {SET_UP}"), ("        apk add --no-cache jq bash &&\n", "")),
    }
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
    changed = sorted(name for name, program in programs.items() if program != held[own + name][1])
    print("The next release changes", *changed)
    assert "bin/wata-web-server" in changed and "bin/wata-telegram" not in changed, changed
    later = {
        **cut_off, **programs, "VERSION": NEXT,
        "deploy/docker-compose.yml": rewritten(compose, *(
            (f"      - WATA_APP_ROLE={role}\n", f"      - WATA_APP_ROLE={role}\n      - WATA_REHEARSAL=next\n") for role in ("admin", "service_control"))),
    }
    unstarted = {**later, "VERSION": BROKEN, "src/start_python_script.sh": rewritten(
        text("src/start_python_script.sh"), ("# Check if the environment variable is set\n",
                                             'if [ "$WATA_APP_ROLE" = telegram ]; then\n    echo "This release does not start."\n    exit 1\nfi\n\n'))}
    for version, changes in ((FIRST, cut_off), (NEXT, later), (BROKEN, unstarted)):
        with zipfile.ZipFile(rehearsed / f"wata_app_v{version}.zip", "w", zipfile.ZIP_DEFLATED, compresslevel=1) as package:
            for name, (info, content) in held.items():
                info = copy.copy(info)
                if name.startswith(own):
                    content = changes.get(name.removeprefix(own), content)
                    info.filename = f"wata/{version}/{name.removeprefix(own)}"
                package.writestr(info, content)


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


def same(in_python: str, in_go: str) -> None:
    assert in_python == in_go, "\n".join(difflib.unified_diff(in_python.splitlines(), in_go.splitlines(), "python", "go", lineterm=""))


def both(*words, code: int | None = 0, stderr: bool = True, **how) -> str:
    """What a command that only reads says in both languages: the same."""
    in_python, in_go = (said(*words, code=code, quiet=language == "python", WATA_TOOLS=language, **how) for language in ("python", "go"))
    same(in_python.stdout, in_go.stdout)
    if stderr:
        same(in_python.stderr, in_go.stderr)
    assert in_python.returncode == in_go.returncode, (in_python.returncode, in_go.returncode)
    python_asked()
    return in_go.stdout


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
    return run("bash", "deploy_app_to_your_server.sh", "-e", f"version={version}", *options, folder=ROOT / "deploy/tools", within=1800,
               ANSIBLE_NOCOLOR="1", ANSIBLE_STDOUT_CALLBACK="default", ANSIBLE_CALLBACK_RESULT_FORMAT="yaml")


def inspected(name: str) -> dict:
    return json.loads(run("docker", "inspect", name, quiet=True))[0]


def runs(name: str) -> tuple[str, str]:
    """The release and the language a container runs."""
    config = inspected(name)["Config"]
    return config["Image"].rpartition(":")[2], next((one.partition("=")[2] for one in config["Env"] if one.startswith("WATA_RUNTIME=")), "")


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
    """A server from nothing, installed by the playbook in Go alone"""
    run("docker", "build", "-t", SET_UP, "-", quiet=True, reads="FROM alpine:latest\nRUN apk add --no-cache jq bash\n")
    CONFIG.parent.mkdir(parents=True)
    write_config(configuration())
    settings = {**PASSWORDS, "ACME_EMAIL": "nobody@wata.invalid", "API_DOMAIN": "wata.invalid", "COMPOSE_PROFILES": "admin,capital,ta"}
    (BASE / ".env").write_text("".join(f"{name}={value}\n" for name, value in settings.items()))
    deploy(FIRST, "-e", "tools=go", "-e", "apply=none")
    # The first sample of the disk is systemd's to take, which goes by the pin: there is none yet.
    assert not [line for line in python_asked() if "src.disk.collect" not in line]
    assert (BASE / "VERSION").read_text() == FIRST
    pinned = pins()
    assert {pinned.pop(f"WATA_IMAGE_{name.upper()}") for name in (*AT_WORK, *WAITING, "price_recorder1", "tools")} == {f"wata-base:{FIRST}"}
    assert pinned == {f"WATA_IMAGE_{BACKUPS.upper()}": f"wata-backup:{FIRST}"}
    keys_are_roots_alone()
    for unit in ("watadeploy-requests.path", "watadeploy-config.path", "watadisk.timer"):
        run("systemctl", "is-active", unit)


def its_containers_start():
    """Its containers start: in Go, all but one"""
    with PINS.open("a") as pinned:
        pinned.writelines(f"WATA_RUNTIME_{name.upper()}=go\n" for name in (*AT_WORK, *WAITING) if name != UNSTARTED)
    run("watastart")
    until(lambda: sql("SELECT count(*) FROM turbo_data_position", code=None) == "0")  # the trader makes the tables
    assert {name: runs(name) for name in (*AT_WORK, *WAITING)} == {
        name: (FIRST, "python" if name == UNSTARTED else "go") for name in (*AT_WORK, *WAITING)}
    both("watadeploy", "status")
    assert status()["plan"]["now"] == status()["plan"]["pending"] == status()["plan"]["infrastructure"] == [], status()["plan"]
    both("watadeploy", "--json", "plan", "--force", "--platform")
    both("watadeploy", "runtime")


def the_commands_go_over_to_go():
    """The server's commands go over to Go, as the operator asks of the Python"""
    run("watadeploy", "runtime", "tools", "go")
    assert any("runtime tools go" in line for line in python_asked())
    assert run("watadeploy", "runtime").splitlines()[-1] == "tools: go"
    in_go_alone()


def a_service_changes_its_language():
    """A service goes over to Go, back to Python, and to Go again"""
    for language, options in (("go", []), ("python", ["--no-dump"]), ("go", ["--no-dump"])):
        with moves(UNSTARTED):
            run("watadeploy", "runtime", UNSTARTED, language, *options)
        assert runs(UNSTARTED) == (FIRST, language)
    in_go_alone()


def the_next_release_waits_for_a_position():
    """The next release, installed by the playbook in Go: what changed is made again, but the web server, held by a position"""
    older("0.9.7")
    older("0.9.8")
    sql("INSERT INTO turbo_data_position (position_id, action, position_status) VALUES ('rehearsal', 'long', 'Open')")
    dumped = json.loads((BASE / "var/lib/backups/last.json").read_text())
    with moves(*IN_THEIR_DEFINITION):
        deploy(NEXT)
    in_go_alone()
    assert {name: runs(name) for name in (IN_ITS_CODE, *IN_THEIR_DEFINITION)} == {
        IN_ITS_CODE: (FIRST, "go"), **dict.fromkeys(IN_THEIR_DEFINITION, (NEXT, "go"))}
    assert json.loads((BASE / "var/lib/backups/last.json").read_text()) != dumped, "the database was not dumped before"
    # The newest three releases are kept: the install cleaned up what was before them.
    assert is_gone("0.9.7") and not is_gone("0.9.8")
    keys_are_roots_alone()
    # What the position monitor's heartbeat says counts too.
    sql("INSERT INTO service_heartbeat (service, beat_at, figures) "
        "VALUES ('position_monitor', now(), '{\"positions_listed\": 2, \"close_intents\": []}')")
    assert "2 positions open" in both("watadeploy", "plan")
    assert status()["plan"]["pending"] == [IN_ITS_CODE], status()["plan"]
    said("watadeploy", "apply", "--services", IN_ITS_CODE)
    assert runs(IN_ITS_CODE) == (FIRST, "go")


def what_waited_goes_once_the_position_is_closed():
    """The position closed, what waited goes"""
    sql("DELETE FROM service_heartbeat; DELETE FROM turbo_data_position")
    with moves(IN_ITS_CODE):
        run("watadeploy", "apply")
    assert runs(IN_ITS_CODE) == (NEXT, "go")
    in_go_alone()


def it_is_undone_then_asked_for_by_the_console():
    """It is undone, then asked for again as the console asks"""
    with moves(IN_ITS_CODE):
        run("watadeploy", "rollback", IN_ITS_CODE)
    assert runs(IN_ITS_CODE) == (FIRST, "go")
    both("watadeploy", "plan")
    assert status()["plan"]["now"] == [IN_ITS_CODE], status()["plan"]
    with moves(IN_ITS_CODE):
        asks(version=NEXT, containers=[IN_ITS_CODE], force=False)
    assert runs(IN_ITS_CODE) == (NEXT, "go")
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
        both("watadeploy", "check-config", code=code)
    python_asked()
    assert run("systemctl", "show", "-p", "Result", "--value", "watadeploy-config.service").strip() == "success"


def shape(sample, depth: int = 3):
    """What a sample is made of, without its figures."""
    if isinstance(sample, dict) and depth:
        return {name: shape(value, depth - 1) for name, value in sample.items()}
    return "a figure" if sample is None or isinstance(sample, int | float) else type(sample).__name__


def the_disk_is_sampled():
    """The disk, sampled in both languages"""
    samples = {}
    for language in ("python", "go"):
        run("watadisk", "now", WATA_TOOLS=language)
        samples[language] = json.loads((BASE / "var/disk/latest.json").read_text())
        assert not samples[language]["errors"], samples[language]["errors"]
    same(*(json.dumps(shape(sample), indent=1, sort_keys=True) for sample in samples.values()))
    both("watadisk", "show")
    run("systemctl", "start", "watadisk.service")
    in_go_alone()


def the_commands_that_run_in_a_container():
    """The commands that run in a container of their own, and touch no other"""
    with moves():
        run("watawebtoken", "--new")
        # Compose says on stderr which container it makes, under a name of its own.
        both("watawebtoken", stderr=False)
        run("watamcptoken", "create", "rehearsal", "--days", "3")
        assert "rehearsal" in both("watamcptoken", "list", stderr=False)
        run("watamcptoken", "revoke", "rehearsal")
        both("watamcptoken", "list", stderr=False)
        both("watavault", "migrate", "--dry-run", code=None, stderr=False)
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
    assert {name: runs(name) for name in AT_WORK} == dict.fromkeys(AT_WORK, (NEXT, "go"))
    in_go_alone()


def a_release_that_does_not_start_is_put_back():
    """A release that a service does not start on: the service goes back to its image of before"""
    deploy(BROKEN, "-e", "apply=none")
    assert is_gone("0.9.8")
    with moves(UNSTARTED):
        told = run("watadeploy", "apply", "--services", UNSTARTED, code=3)
    assert f"back to wata-base:{NEXT}" in told and runs(UNSTARTED) == (NEXT, "go"), told
    assert status()["last"]["steps"][0]["state"] == "rolled_back", status()["last"]
    assert inspected(UNSTARTED)["State"]["Status"] == "running"
    both("watadeploy", "status")
    in_go_alone()


def the_console_asks_for_a_cleanup():
    """What is old is cleaned up, as the console asks"""
    older("0.9.9")
    for content in "12":  # the first is left without a name
        run("docker", "build", "-t", "rehearsal:untagged", "-", quiet=True, reads=f"FROM {SET_UP}\nRUN echo {content} > /made\n")
    asks(action="cleanup")
    done = status()["cleanup"]
    print("    the clean-up:", done)
    assert done["removed"] == ["0.9.9"] and is_gone("0.9.9"), done
    # What Docker gave back is read from what it prints.
    assert isinstance(done["images_bytes"], int) and isinstance(done["build_cache_bytes"], int) and not done.get("errors"), done
    in_go_alone()


def the_way_back():
    """The way back: the commands in Python again, and an install by them"""
    run("watadeploy", "runtime", "tools", "python", WATA_TOOLS="python")
    assert run("watadeploy", "runtime").splitlines()[-1] == "tools: python"
    python_asked()
    deploy(BROKEN, "-e", "apply=none")
    asked = python_asked()  # by systemd too, for the disk and for a configuration whose file was touched
    assert [line for line in asked if line.startswith("-m src.release.cli") and "check-config" not in line] == [
        f"-m src.release.cli {words}" for words in (f"check-image {BROKEN}", "bootstrap", "prune", "plan")], asked


STORIES = (
    a_server_from_nothing, its_containers_start, the_commands_go_over_to_go, a_service_changes_its_language,
    the_next_release_waits_for_a_position, what_waited_goes_once_the_position_is_closed, it_is_undone_then_asked_for_by_the_console,
    the_configuration_is_checked_at_each_change, the_disk_is_sampled, the_commands_that_run_in_a_container,
    every_container_is_stopped_and_started_again, a_release_that_does_not_start_is_put_back, the_console_asks_for_a_cleanup, the_way_back,
)


def take_this_machine(rehearsed: str, ansible: str) -> int:
    if sys.platform != "linux" or os.getuid() != 0 or os.environ.get("GITHUB_ACTIONS") != "true" or BASE.parent.exists():
        print("This takes the whole machine: run by root on one of GitHub's, where there is no /app", file=sys.stderr)
        return 2
    for package in pathlib.Path(rehearsed).iterdir():
        shutil.move(package, ROOT / package.name)
    first = pathlib.Path("/usr/local/sbin")
    (first / "ansible-playbook").symlink_to(pathlib.Path(ansible).resolve(strict=True))
    (first / "python3").write_text(STAND_IN)
    (first / "python3").chmod(0o755)
    (ROOT / "deploy/tools/ansible/inventory/inventory.ini").write_text(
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
        case ["packages", built, folder]:
            packages(built, folder)
        case ["take-this-machine", rehearsed, ansible]:
            sys.exit(take_this_machine(rehearsed, ansible))
        case _:
            sys.exit(__doc__)
