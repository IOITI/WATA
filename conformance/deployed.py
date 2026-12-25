"""
A made-up server that WATA is deployed on, as ``watadeploy`` finds it: its releases' folders, its pins, its configuration, and
a stand-in for Docker (``fakes/docker_command.py``). It is laid down twice, and each command run on one by the Python
(``src.release.cli``, through ``drivers/watadeploy.py``) and on the other by the Go (``cmd/watadeploy``): what they say, the
code they end with, each call to Docker and every file they leave must be the same, but for the moments and ids of a run, and
for what the Python said of the language that each service ran in (``WORDS``, and ``of_one_language`` of its driver).
"""

import difflib
import hashlib
import json
import os
import re
import signal
import stat
import subprocess
import sys
import threading
from collections.abc import Callable
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime, timezone

from conformance.fakes import docker_command
from conformance.fakes.docker_command import HOLDS_PYTHON, INFRASTRUCTURE, Docker, Fault
from conformance.harness import ROOT
from conformance.here import held_here
from conformance.words import of_the_image

OLD, NEW, NEXT = "0.59.1", "0.61.0", "0.62.0"
OLDER = ("0.58.0", "0.52.1")
SERVICES = {
    "web_server1": "web_server", "telegram1": "telegram", "scheduler1": "scheduler", "trader1": "trader",
    "position_monitor1": "position_monitor", "watchlist_manager1": "watchlist_manager", "admin1": "admin",
    "service_control1": "service_control", "price_recorder1": "price_recorder", "capital_feed1": "capital_feed", "ta_engine1": "ta_engine",
}
BACKUPS = "pg_backup1"
RULES = "internal/rules/rules.go"
CHILD = "cmd/wata-backtest/main.go"  # a program that the console starts, and is made of too
WITH_THE_RULES = ("trader1", "position_monitor1", "admin1", "price_recorder1", "ta_engine1")
# Friday 2026-01-16, 03:00 in New York, then 17:00, and Thanksgiving 2026 at 08:00.
OPEN, CLOSED, HOLIDAY = 1768550400, 1768600800, 1795698000
BASE = "app/wata"
REQUESTS = f"{BASE}/var/lib/admin/deploy/requests"


# What the Python said of a language, and what is said since there is none to choose.
WORDS = (
    ("each container runs, and its language, written", "each container runs, written"), (r"\(apply, rollback, runtime\)", "(apply, rollback)"),
    ("rollback,runtime,full", "rollback,full"), (r"('?)rollback\1, \1runtime\1, ", r"\1rollback\1, "),
    ("whose Python or system alone changed", "whose Go, Node or system alone changed"), ("this release holds no Go version of it", "what it runs could not be read"),
    (r'\n *"runtime": "\w+",', ""),
)


def program(role: str) -> str:
    """The file that a service has of its own."""
    return f"cmd/wata-{role.replace('_', '-')}/main.go"


def image_id(version: str) -> str:
    return "sha256:" + hashlib.sha256(version.encode()).hexdigest()


def manifest(version: str, in_python: bool = False, **changed) -> dict:
    """
    What an image runs, as it says it itself: each service a file of its own, and those that trade the rules, which they share.
    The images of the releases before 1.2.0 held each in Python too, and were started by a script whichever language ran.
    """
    script = ["src/start_python_script.sh"] if in_python else []
    files, containers = {RULES: "r1", CHILD: "c1", **dict.fromkeys(script, "s1")}, {}
    for name, role in SERVICES.items():
        shares, child = [RULES] if name in WITH_THE_RULES else [], [CHILD] if name == "admin1" else []
        containers[name] = {"role": role, "go": {
            "files": sorted([program(role), *shares, *child, *script]), "libraries": "l", "distributions": {"golang.org/x/net": "v0.40.0", "golang.org/x/sys": "v0.30.0"}}}
        files[program(role)] = "1"
        if in_python:
            own = f"src/{role}/__init__.py"
            files[own] = "1"
            containers[name] |= {"files": sorted([own, *child, *script]), "libraries": "pl", "distributions": {"fastapi": "1.0"}, "imports": []}
    files.update(changed)
    for entry in containers.values():
        for one in (entry, entry["go"]):
            if "files" in one:
                one["code"] = hashlib.sha256(json.dumps([(path, files[path]) for path in one["files"]]).encode()).hexdigest()[:16]
    platform = {"go": "go1.27.5", "node": "v24.1.0", "go_digest": "gp"}
    return {"manifest": 1, "version": version, "files": files, "containers": containers,
            "platform": {**platform, "digest": "p", "python": "3.14.10"} if in_python else platform}


def definitions() -> dict:
    return {name: {"environment": {"A": "1"}, "image": "x", "depends_on": {"postgres1": {}}, "restart": "always"}
            for name in (*SERVICES, BACKUPS, *INFRASTRUCTURE)}


def config(**hours) -> dict:
    return {"trade": {"config": {"general": {"timezone": "Europe/Paris"}, "price_recorder": {"enabled": True}},
                      "rules": [{"rule_type": "market_hours", "rule_config": {
                          "trading_start_hour": 2, "trading_end_hour": 16, "timezone": "America/New_York", **hours}}]},
            "admin": {"persistant": {}}}


class Made:
    """The server as a test wants it, before it is laid down: ``<server>`` in a text is where it will be."""

    def __init__(self):
        files = f"<server>/{BASE}/{OLD}/deploy/docker-compose.yml"
        images = {reference: {"Id": image_id(name), "Config": {}} for name, reference in INFRASTRUCTURE.items()}
        for version in (OLD, NEW, *OLDER):
            images[f"wata-base:{version}"] = {"Id": image_id(version), "Config": {
                "Env": ["PATH=/usr/bin"], "Cmd": ["start"], "Entrypoint": None, "WorkingDir": "/app", "User": ""}}
            images[f"wata-backup:{version}"] = {"Id": image_id(f"backup {version}"), "Config": {}}
        self.docker = {
            "project": "deploy", "images": images, "manifests": {image_id(version): manifest(version) for version in (OLD, NEW, *OLDER)},
            "services": [*SERVICES, BACKUPS, *INFRASTRUCTURE], "definitions": {version: definitions() for version in (OLD, NEW, *OLDER)},
            "containers": [docker_command.container(name, images[reference], reference, files, f"2026-01-16T07:00:{at:02d}.000000001Z") for at, (name, reference) in enumerate(
                {**dict.fromkeys(SERVICES, f"wata-base:{OLD}"), BACKUPS: f"wata-backup:{OLD}", **INFRASTRUCTURE}.items())],
            "starts": 0, "crash": [], "mute": [], "stubborn": [], "without rows": [], "refuses": {}, "fails": [], "positions": "0", "beat": "",
            "queues": "name\tconsumers\ntrading-ops\t1\ntelegram_channel\t1\n",
            "top": {"admin1": ["/sbin/docker-init -- /app/bin/wata-admin", "/app/bin/wata-admin"], BACKUPS: ["sh /pg_backup.sh"]},
            "pruned": {"images": "Total reclaimed space: 4.857kB\n", "cache": "ID\tRECLAIMABLE\tSIZE\nabc\ttrue\t\t933.2MB\nTotal:\t902.6MB\n"},
        }
        # The configuration, or its text; the pins, or none; the newest release, or none; other files, folders, links and pipes.
        self.config, self.pins, self.newest = config(), {}, NEW
        self.files, self.folders, self.links, self.pipes = {f"{BASE}/.env": "ADMIN_PORT=8443\n# a comment\nPOSTGRES_PASSWORD='of the tests'\n"}, [], {}, []
        for name in SERVICES:
            # With the language that each release before 1.2.0 read there, which it would start in Python without.
            self.pins |= {pin(name): f"wata-base:{OLD}", pin(name, "RUNTIME"): "go"}
        self.pins |= {pin(BACKUPS): f"wata-backup:{OLD}", "WATA_IMAGE_TOOLS": f"wata-base:{NEW}", "WATA_RUNTIME_TOOLS": "go", "WATA_RUNTIME_BACKTESTS": "go"}
        for version in (OLD, NEW, *OLDER):
            self._release(version)

    def _release(self, version: str) -> None:
        self.files[f"{BASE}/{version}/deploy/docker-compose.yml"] = "services: {}\n"
        self.files[f"{BASE}/{version}/deploy/pg_backup.Dockerfile"] = "FROM postgres:16-alpine\n"
        self.files[f"{BASE}/{version}/deploy/pg_backup.sh"] = "echo dump\n"

    def container(self, name: str) -> dict:
        return next(one for one in self.docker["containers"] if one["Config"]["Labels"]["com.docker.compose.service"] == name)

    def image(self, version: str) -> dict:
        """What that release's image runs."""
        return self.docker["manifests"][image_id(version)]

    def runs(self, name: str, version: str) -> None:
        """A container that is on another release already, and its pin with it."""
        found, reference = self.container(name), f"wata-base:{version}"
        image = self.docker["images"][reference]
        found["Image"], found["Config"]["Image"], self.pins[pin(name)] = image["Id"], reference, reference
        found["Config"]["Env"] = [*image["Config"]["Env"], "WATA_RUNTIME=go"]

    def held_python(self, *versions: str) -> None:
        """Releases of before 1.2.0: their images hold each service in Python too, and what runs on them is made of them."""
        for version in versions:
            self.docker["images"][f"wata-base:{version}"]["Config"]["Env"].append(HOLDS_PYTHON)
            self.docker["manifests"][image_id(version)] = manifest(version, in_python=True)
        for one in self.docker["containers"]:
            if one["Image"] in map(image_id, versions):
                one["Config"]["Env"].insert(1, HOLDS_PYTHON)

    def changes(self, *paths: str, version: str = NEW, to: str = "2") -> None:
        """Files that a release changes."""
        self.docker["manifests"][image_id(version)] = manifest(version, **self.image(version)["files"] | dict.fromkeys(paths, to))

    def newer(self, *paths: str, version: str = NEXT) -> None:
        """A newer release installed: the one before it, with these files changed."""
        self.docker["definitions"][version] = json.loads(json.dumps(self.docker["definitions"][self.newest]))
        self.docker["manifests"][image_id(version)] = manifest(version, **self.image(self.newest)["files"] | dict.fromkeys(paths, "3"))
        for image, made in (("wata-base", version), ("wata-backup", f"backup {version}")):
            self.docker["images"][f"{image}:{version}"] = {**self.docker["images"][f"{image}:{self.newest}"], "Id": image_id(made)}
        self.newest = version
        self._release(version)

    def gone(self, name: str) -> None:
        self.docker["containers"].remove(self.container(name))

    def lay(self, server: str) -> dict:
        """The server's files, on the disk, and what its Docker knows."""
        files = {**self.files, f"{BASE}/etc/config.json": json.dumps(self.config) if isinstance(self.config, dict) else self.config}
        if self.newest is not None:
            files[f"{BASE}/VERSION"] = f"{self.newest}\n"
        if self.pins is not None:
            files[f"{BASE}/release/images.env"] = "# pins\n" + "".join(f"{name}={image}\n" for name, image in self.pins.items())
        for path in (*self.folders, "tmp"):
            os.makedirs(os.path.join(server, path), exist_ok=True)
        for path, text in files.items():
            if text is not None:
                os.makedirs(os.path.dirname(os.path.join(server, path)), exist_ok=True)
                with open(os.path.join(server, path), "wb") as written:
                    written.write(text if isinstance(text, bytes) else text.replace("<server>", server).encode())
        for path in (*self.links, *self.pipes):
            os.makedirs(os.path.dirname(os.path.join(server, path)), exist_ok=True)
        for path, target in self.links.items():
            os.symlink(target.replace("<server>", server), os.path.join(server, path))
        for path in self.pipes:
            os.mkfifo(os.path.join(server, path))
        return json.loads(json.dumps(self.docker).replace("<server>", server))


def pin(container: str, what: str = "IMAGE") -> str:
    return f"WATA_{what}_{container.upper()}"


class Watadeploy:
    """
    The command in both languages: the Go is started anew each time, and the Python forked from a driver that read it once.
    What they print goes to two files, or to a reader that has gone for a name that is empty. ``deaf``, they are started with
    Ctrl+C ignored, as a script starts what it runs in its background. Both are held to this machine, and the stand-in for
    Docker with them, which each command is told of by name.
    """

    SECONDS = 60

    def __init__(self, go: str):
        # Started in the background of a script, this program and those that it starts would hear nothing of Ctrl+C.
        signal.signal(signal.SIGINT, signal.default_int_handler)
        self._go = go
        driver = os.path.join(ROOT, "conformance", "drivers", "watadeploy.py")
        around = {"PATH": os.environ["PATH"], "TZ": "UTC", "PYTHONUTF8": "1", "PYTHONDONTWRITEBYTECODE": "1",
                  "PYTHONPATH": os.pathsep.join((ROOT, os.path.join(ROOT, "src")))}
        signal.signal(signal.SIGHUP, signal.SIG_DFL)  # nohup leaves it ignored, by all that is started from here
        self._python = subprocess.Popen(held_here([sys.executable, "-W", "ignore", driver]), stdin=subprocess.PIPE,
                                        stdout=subprocess.PIPE, text=True, env=around, start_new_session=True)

    def close(self) -> None:
        self._python.stdin.close()
        self._python.wait(10)

    def python(self, words: list[str], folder: str, environment: dict, out: str, wrong: str, deaf: bool) -> int:
        asked = {"words": words, "folder": folder, "environment": environment, "out": out, "wrong": wrong, "deaf": deaf}
        late = threading.Timer(self.SECONDS, os.killpg, (self._python.pid, signal.SIGKILL))
        late.start()
        try:
            self._python.stdin.write(json.dumps(asked) + "\n")
            self._python.stdin.flush()
            code = self._python.stdout.readline()
        finally:
            late.cancel()
        assert code, f"the Python did not end within {self.SECONDS} s"
        return int(code)

    def go(self, words: list[str], folder: str, environment: dict, out: str, wrong: str, deaf: bool) -> int:
        command = held_here([*(("/bin/sh", "-c", 'trap "" INT; exec "$@"', "sh") if deaf else ()), self._go, *words])
        printed = []
        for name in (out, wrong):
            if name:
                printed.append(os.open(name, os.O_WRONLY))
            else:
                reading, writing = os.pipe()
                os.close(reading)
                printed.append(writing)
        try:
            return subprocess.run(command, cwd=folder, env=environment, stdin=subprocess.DEVNULL, stdout=printed[0], stderr=printed[1],
                                  timeout=self.SECONDS, check=False).returncode
        finally:
            for descriptor in printed:
                os.close(descriptor)


class Side:
    """The server as one of the two languages has it."""

    def __init__(self, folder: str, command: Callable[..., int], stand_in: str, made: Made, words: tuple[tuple[str, str], ...] = ()):
        self.server, self.command, self.ids, self.words = folder, command, {}, words
        self.docker = Docker(stand_in, folder, made.lay(folder))

    def path(self, name: str) -> str:
        return os.path.join(self.server, name)

    def run(self, words: tuple[str, ...], at: int, closed: bool, deaf: bool) -> tuple[int, str, str]:
        environment = {"PATH": os.environ["PATH"], "TZ": "UTC", "COLUMNS": "80", "WATA_TEST_SERVER": self.server, "WATA_TEST_MOMENT": str(at),
                       **self.docker.environment}
        printed = ["", ""] if closed else [self.path("out"), self.path("wrong")]
        for name in filter(None, printed):
            open(name, "w").close()
        code = self.command(list(words), self.server, environment, *printed, deaf)
        said = []
        for name in printed:
            with open(name or os.devnull, encoding="utf-8") as text:
                said.append(text.read())
        return code, *said

    def plainly(self, text: str) -> str:
        """Without what a run has of its own: where its server is, its moments, and its ids, by the order they come in."""
        for theirs, now in self.words:
            text = re.sub(theirs, now, text)
        text = text.replace(os.path.realpath(self.server), "<server>").replace(self.server, "<server>")
        text = re.sub(r"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\+00:00", "<now>", text)
        return re.sub(r'"([0-9a-f]{16})"', lambda found: f'"<id {self.ids.setdefault(found[1], len(self.ids) + 1)}>"', text)

    def left(self) -> dict[str, str]:
        """Every file of the server, with its rights."""
        found = {}
        for folder, folders, files in os.walk(self.path("app")):
            folders.sort()
            for name in sorted((*folders, *files)):
                path = os.path.join(folder, name)
                about = os.lstat(path)
                what = stat.filemode(about.st_mode)
                if stat.S_ISLNK(about.st_mode):
                    what += f" to {os.readlink(path)}"
                elif stat.S_ISREG(about.st_mode):
                    with open(path, "rb") as data:
                        what += "\n" + data.read().decode(errors="replace")
                found[os.path.relpath(path, self.server)] = what
        return {name: self.plainly(what) for name, what in sorted(found.items())} | {"tmp": " ".join(sorted(os.listdir(self.path("tmp"))))}


def same(words: tuple[str, ...], what: str, theirs: str, ours: str) -> None:
    if theirs != ours:
        lines = difflib.unified_diff(theirs.splitlines(), ours.splitlines(), "python", "go", lineterm="", n=1)
        raise AssertionError(f"watadeploy {' '.join(words)}: {what} differs\n" + "\n".join(line[:600] for line in lines))


class Done:
    """What a command did, in both languages: the code it ended with, its words, what it asked of Docker."""

    def __init__(self, code: int, out: str, wrong: str, calls: list[dict]):
        self.code, self.out, self.wrong, self.calls = code, out, wrong, calls

    @property
    def made_again(self) -> list[str]:
        """The containers that were, in order."""
        return [call["words"][-1] for call in self.calls if "--force-recreate" in call["words"]]


#: What a command says whose error nothing in the Python catches.
CRASHED = "it crashed"


class Servers:
    """The two servers, and the commands run on them."""

    def __init__(self, folder, watadeploy: Watadeploy, stand_in: str, made: Made):
        self.sides, self.at = [], CLOSED
        for name, command, words in (("python", watadeploy.python, WORDS), ("go", watadeploy.go, ())):
            os.makedirs(folder / name)
            self.sides.append(Side(str(folder / name), command, stand_in, made, words))
        self.files = self.sides[0].left()

    def close(self) -> None:
        for side in self.sides:
            side.docker.close()

    def apart(self, *words: str, at: int = 0, closed: bool = False, deaf: bool = False) -> tuple[Done, Done]:
        """
        One command on each, what each did given without a comparison: where the Go does not have a fault of the Python's
        (docs/go-port/README.md). What the two leave may differ from there on.
        """
        self.at = at or self.at
        for side in self.sides:
            side.docker.calls.clear()
        with ThreadPoolExecutor(2) as pool:
            ended = list(pool.map(lambda side: side.run(words, self.at, closed, deaf), self.sides))
        found = []
        for side, (code, out, wrong) in zip(self.sides, ended):
            assert side.docker.strange == []
            if "Traceback" in wrong:  # an error that nothing in the Python catches
                wrong = CRASHED
            found.append(Done(code, side.plainly(out), side.plainly(wrong), json.loads(side.plainly(json.dumps(side.docker.calls)))))
        return found[0], found[1]

    def run(self, *words: str, at: int = 0, closed: bool = False, deaf: bool = False, calls: bool = True) -> Done:
        """One command, at a moment (the last one's unless it is given), its output closed or Ctrl+C ignored if that is said."""
        theirs, ours = found = self.apart(*words, at=at, closed=closed, deaf=deaf)
        if theirs.wrong == CRASHED:  # which the Go says in a line
            assert re.fullmatch(r"watadeploy: .*\n", ours.wrong), ours.wrong or "the Go goes on"
            ours.wrong = CRASHED
        # Go never gives back a signal that it ignored: a connection that drops ends nothing from the first lock on, and in
        # Python as long as the lock is held. All that comes after it is a status written once more.
        heard = True
        for call in theirs.calls:
            heard = call["hangups"] = heard and call["hangups"]
        told = [(of_the_image(done.out), of_the_image(done.wrong), done.code) for done in found]
        same(words, "what it says", *(f"{out}{wrong}and ends with {code}" for out, wrong, code in told))
        same(words, "where it says it", *(wrong for _, wrong, _ in told))
        if calls:
            same(words, "what it asks of Docker", *("\n".join(json.dumps(call) for call in done.calls) for done in (theirs, ours)))
        self.files, left = (side.left() for side in self.sides)
        same(words, "the files it leaves", *("\n".join(f"{name}: {what}" for name, what in files.items()) for files in (self.files, left)))
        return theirs

    # What a test changes, on both.

    def docker(self, **known) -> None:
        for side in self.sides:
            side.docker.known.update(json.loads(json.dumps(known)))

    def comes(self, match: str, **what) -> None:
        """Something comes to pass at a call (``Fault``), once."""
        for side in self.sides:
            side.docker.faults.append(Fault(match, **what))

    def docker_is_well(self) -> None:
        """What was to come to pass and did not will not."""
        for side in self.sides:
            side.docker.faults.clear()

    def write(self, path: str, text: str, at: float | None = None) -> None:
        for side in self.sides:
            os.makedirs(os.path.dirname(side.path(path)), exist_ok=True)
            with open(side.path(path), "w", encoding="utf-8") as written:
                written.write(text.replace("<server>", side.server))
            if at is not None:
                os.utime(side.path(path), (at, at))

    def request(self, name: str = "0" * 32, at: float | None = None, **changes) -> str:
        """What the console leaves, but for the fields that are Ellipsis."""
        request = {"id": name, "version": NEW, "containers": ["admin1"], "force": False, "asked_by": "operator",
                   "asked_at": datetime.fromtimestamp(self.at, timezone.utc).isoformat(), **changes}
        self.write(f"{REQUESTS}/{name}.json", json.dumps({key: value for key, value in request.items() if value is not ...}), at)
        return name

    # What was left, on both.

    def text(self, path: str) -> str:
        return self.files[f"{BASE}/{path}"].partition("\n")[2]

    @property
    def status(self) -> dict:
        return json.loads(self.text("release/status/status.json"))

    @property
    def history(self) -> list[dict]:
        return [json.loads(line) for line in self.text("release/history.jsonl").splitlines()] if f"{BASE}/release/history.jsonl" in self.files else []

    @property
    def pins(self) -> dict:
        return dict(line.split("=", 1) for line in self.text("release/images.env").splitlines() if not line.startswith("#"))

    def step(self, container: str) -> dict:
        """What became of a container in the last record of the history."""
        return next(step for step in self.history[-1]["steps"] if step["container"] == container)

    def planned(self, container: str) -> dict:
        return next(entry for entry in self.status["containers"] if entry["container"] == container)
