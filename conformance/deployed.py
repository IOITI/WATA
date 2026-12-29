"""
A made-up server that WATA is deployed on, as ``watadeploy`` finds it: its releases' folders, its pins, its configuration, and
a stand-in for Docker (``fakes/docker_command.py``). What each command says, the code it ends with, its calls to Docker and the
files it changes are kept (``kept.py``), but for the moments and ids of a run; what is long of it, by its fingerprint.
"""

import difflib
import hashlib
import json
import os
import re
import signal
import stat
import subprocess
from collections.abc import Callable
from datetime import datetime, timezone

from conformance.fakes import docker_command
from conformance.fakes.docker_command import HOLDS_PYTHON, INFRASTRUCTURE, Docker, Fault
from conformance.here import held_here
from conformance.kept import fingerprint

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


class Done:
    """What a command did: the code it ended with, its words, what it asked of Docker."""

    def __init__(self, code: int, out: str, wrong: str, calls: list[dict]):
        self.code, self.out, self.wrong, self.calls = code, out, wrong, calls

    @property
    def made_again(self) -> list[str]:
        """The containers that were, in order."""
        return [call["words"][-1] for call in self.calls if "--force-recreate" in call["words"]]


def acts(call: dict) -> bool:
    """Whether a call changes something, or tries an image: the others are questions."""
    words = " ".join(call["words"])
    return bool(re.search(r"^compose .* (up|down)\b|^tag |^image (rm|prune) |^builder prune |pg_backup.sh now$| check-(image|config)\b", words))


def in_a_line(call: dict) -> str:
    """A call to Docker, as somebody would type it: what it is given, where from, and whether a connection that drops ends it."""
    given = "".join(f"{name}={value} " for name, value in call["given"].items())
    return f"{given}docker {' '.join(call['words'])}   # from {call['from']}{', and hears SIGHUP' if call['hangups'] else ''}"


def in_short(calls: list[str], act: list[bool]) -> list[str]:
    """The calls that act, and how many questions came before each, with their fingerprint."""
    found, asked = [], []
    for call, acted in [*zip(calls, act), ("", True)]:
        if not acted:
            asked.append(call)
            continue
        if asked:
            found.append(f"{len(asked)} questions, {fingerprint(asked)}")
        found += [call] if call else []
        asked = []
    return found


def unchanged_together(out: str) -> list[str]:
    """The lines of what is said, those of the containers that do not change made one."""
    return re.sub(r"(?:^\S+: unchanged\n)+", lambda found: f"{', '.join(re.findall(r'^(\S+):', found[0], re.M))}: unchanged\n", out, flags=re.M).splitlines()


def changed(before: str | None, after: str | None) -> str | list[str]:
    """What became of a file: its new lines and those that are gone, or its fingerprint when they are many."""
    if after is None:
        return "gone"
    lines = [line for line in difflib.ndiff((before or "").splitlines(), after.splitlines()) if line[:2] in ("- ", "+ ")]
    return lines if sum(map(len, lines)) < 400 else fingerprint(after)


class Server:
    """The server laid down in a folder, and the commands run on it."""

    SECONDS = 60

    def __init__(self, folder: str, watadeploy: str, stand_in: str, made: Made, kept: Callable[[object], None]):
        self.folder, self.at, self._command, self._kept, self._ids = folder, CLOSED, watadeploy, kept, {}
        self.stand_in = Docker(stand_in, folder, made.lay(folder))
        self.files = self.left()

    def close(self) -> None:
        self.stand_in.close()

    def path(self, name: str) -> str:
        return os.path.join(self.folder, name)

    def run(self, *words: str, at: int = 0, closed: bool = False, deaf: bool = False) -> Done:
        """
        One command, at a moment, the last one's unless it is given. ``closed``, what it prints goes to a reader that has gone;
        ``deaf``, it is started with Ctrl+C ignored, as a script starts what it runs in its background.
        """
        self.at = at or self.at
        self.stand_in.calls.clear()
        done, before = self._run(words, closed, deaf), self.files
        assert self.stand_in.strange == []
        self.files = self.left()
        calls, touched = [in_a_line(call) for call in done.calls], [name for name in sorted({*before, *self.files}) if self.files.get(name) != before.get(name)]
        print(f"$ watadeploy {' '.join(words)}", *calls, *(f"{name}: {self.files.get(name)}" for name in touched), sep="\n")  # shown when a test fails
        self._kept({
            "command": " ".join(("watadeploy", *words)), "at": datetime.fromtimestamp(self.at, timezone.utc).strftime("%a %d %b %H:%M"), "code": done.code,
            "out": unchanged_together(done.out), "wrong": done.wrong.splitlines(), "docker": in_short(calls, [acts(call) for call in done.calls]),
            "files": {name: changed(before.get(name), self.files.get(name)) for name in touched},
        })
        return done

    def _run(self, words: tuple[str, ...], closed: bool, deaf: bool) -> Done:
        # Started in the background of a script, this program and those that it starts would hear nothing of Ctrl+C; and by
        # nohup, nothing of a connection that drops.
        signal.signal(signal.SIGINT, signal.default_int_handler)
        signal.signal(signal.SIGHUP, signal.SIG_DFL)
        environment = {"PATH": os.environ["PATH"], "TZ": "UTC", "COLUMNS": "80", "WATA_TEST_SERVER": self.folder, "WATA_TEST_MOMENT": str(self.at),
                       **self.stand_in.environment}
        command = held_here([*(("/bin/sh", "-c", 'trap "" INT; exec "$@"', "sh") if deaf else ()), self._command, *words])
        printed = []
        for name in ("out", "wrong"):
            if closed:
                reading, writing = os.pipe()
                os.close(reading)
                printed.append(writing)
            else:
                printed.append(os.open(self.path(name), os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600))
        try:
            code = subprocess.run(command, cwd=self.folder, env=environment, stdin=subprocess.DEVNULL, stdout=printed[0], stderr=printed[1],
                                  timeout=self.SECONDS, check=False).returncode
        finally:
            for descriptor in printed:
                os.close(descriptor)
        said = ["", ""]
        if not closed:
            for place, name in enumerate(("out", "wrong")):
                with open(self.path(name), encoding="utf-8") as text:
                    said[place] = self.plainly(text.read())
        return Done(code, *said, json.loads(self.plainly(json.dumps(self.stand_in.calls))))

    def plainly(self, text: str) -> str:
        """Without what a run has of its own: where its server is, its moments, and its ids, by the order they come in."""
        text = text.replace(os.path.realpath(self.folder), "<server>").replace(self.folder, "<server>")
        text = re.sub(r"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\+00:00", "<now>", text)
        return re.sub(r'"([0-9a-f]{16})"', lambda found: f'"<id {self._ids.setdefault(found[1], len(self._ids) + 1)}>"', text)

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
                found[os.path.relpath(path, self.folder)] = what
        return {name: self.plainly(what) for name, what in sorted(found.items())} | {"tmp": " ".join(sorted(os.listdir(self.path("tmp"))))}

    # What a test changes.

    def docker(self, **known) -> None:
        self.stand_in.known.update(json.loads(json.dumps(known)))

    def comes(self, match: str, **what) -> None:
        """Something comes to pass at a call (``Fault``), once."""
        self.stand_in.faults.append(Fault(match, **what))

    def docker_is_well(self) -> None:
        """What was to come to pass and did not will not."""
        self.stand_in.faults.clear()

    def write(self, path: str, text: str, at: float | None = None) -> None:
        os.makedirs(os.path.dirname(self.path(path)), exist_ok=True)
        with open(self.path(path), "w", encoding="utf-8") as written:
            written.write(text.replace("<server>", self.folder))
        if at is not None:
            os.utime(self.path(path), (at, at))

    def request(self, name: str = "0" * 32, at: float | None = None, **changes) -> str:
        """What the console leaves, but for the fields that are Ellipsis."""
        request = {"id": name, "version": NEW, "containers": ["admin1"], "force": False, "asked_by": "operator",
                   "asked_at": datetime.fromtimestamp(self.at, timezone.utc).isoformat(), **changes}
        self.write(f"{REQUESTS}/{name}.json", json.dumps({key: value for key, value in request.items() if value is not ...}), at)
        return name

    # What was left.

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
