"""
A stand-in for Docker's own command, for what a deploy asks of it (``watadeploy``). The program is
``conformance/drivers/docker``, which hands each call to the test and prints what is answered here: the containers, the
images and what is in them are plain objects that a test fills and changes, and each call is kept (``calls``).

Compose is done as far as a deploy goes: the variables of a container's image and language are read from the files that it
is given, and one of its own environment counts before them. A container made again has a start of its own, and writes what
its service writes once at work, unless it is ``mute``; on an image, or in a language, that is in ``crash``, it exits at once.
"""

import base64
import dataclasses
import hashlib
import json
import os
import re
import shutil
import signal
import socketserver
import tempfile
import threading
import time
from collections.abc import Callable

# The second that the starts are counted from, 2026-01-16 09:00 UTC: each container made again starts a second after the last.
STARTS = 1768554000
# What runs beside WATA's own, whose images the compose file names.
INFRASTRUCTURE = {"traefik": "traefik:v3", "postgres1": "postgres:16-alpine", "rabbitmq1": "rabbitmq:4"}


def container(name: str, image_id: str, reference: str, language: str, files: str, started: str, backtests: str = "python") -> dict:
    """
    A container of the compose project, as ``docker inspect`` says it, less what nobody reads. The console's has a second
    language, the one of the backtests it makes.
    """
    return {
        "Id": hashlib.sha256(name.encode()).hexdigest(), "Image": image_id,
        "Name": "/" + {"postgres1": "postgres", "rabbitmq1": "rabbitmq"}.get(name, name),
        "Config": {"Image": reference, "Env": ["PATH=/usr/bin", f"WATA_RUNTIME={language}", *([f"WATA_RUNTIME_BACKTESTS={backtests}"] if name == "admin1" else [])], "Labels": {
            "com.docker.compose.project": "deploy", "com.docker.compose.service": name, "com.docker.compose.oneoff": "False",
            "com.docker.compose.project.config_files": files}},
        "State": {"Status": "running", "Running": True, "Restarting": False, "ExitCode": 0, "StartedAt": started},
    }


class Refused(Exception):
    """What Docker answers with an exit code of 1: its complaint, and what it printed before."""

    def __init__(self, wrong: str, out: str = ""):
        self.wrong, self.out = wrong, out


@dataclasses.dataclass
class Fault:
    """What comes to pass at a call that ``match`` is found in, ``times`` of them, once ``skip`` went by."""

    match: str
    skip: int = 0
    times: int = 1
    answer: tuple[int, str, str] | None = None  # given in Docker's place: its code, what it prints, its complaint
    signal: str = ""  # sent to whoever called while the call is under way
    undone: bool = False  # it never comes to its end: whoever called is told before
    then: Callable | None = None  # what else happens meanwhile, given this stand-in


class Docker:
    def __init__(self, program: str, server: str, known: dict):
        self.server, self.known, self.calls, self.faults, self.strange = server, known, [], [], []
        self._one_at_a_time = threading.RLock()
        self._folder = tempfile.mkdtemp(prefix="wata-")  # of its own: a socket's path has some hundred characters at most
        stand_in = self

        class Handler(socketserver.StreamRequestHandler):
            def handle(self):
                stand_in._answer(self.rfile, self.wfile)

        class Server(socketserver.ThreadingUnixStreamServer):
            daemon_threads = True

        self._server = Server(os.path.join(self._folder, "docker"), Handler)
        self.environment = {"WATA_DOCKER": program, "WATA_TEST_DOCKER": self._server.server_address}
        threading.Thread(target=self._server.serve_forever, args=(0.05,), daemon=True).start()

    def close(self) -> None:
        self._server.shutdown()
        self._server.server_close()
        shutil.rmtree(self._folder, ignore_errors=True)

    def _answer(self, reading, writing) -> None:
        asked = json.loads(reading.readline())
        variables = dict(one.split("=", 1) for one in asked["given"])
        call = {"words": asked["words"], "from": asked["from"], "hangups": asked["hangups"],
                "given": {name: value for name, value in sorted(variables.items()) if name.startswith(("WATA_IMAGE_", "WATA_RUNTIME_"))}}
        if asked["read"]:
            call["read"] = hashlib.sha256(base64.b64decode(asked["read"])).hexdigest()
        with self._one_at_a_time:
            self.calls.append(call)
            fault = self._fault(" ".join(asked["words"]))
        if fault and fault.undone:
            os.kill(asked["caller"], getattr(signal, fault.signal))
            if fault.signal == "SIGINT":
                reading.read()  # until whoever called has ended it
            return
        with self._one_at_a_time:
            if fault and fault.then:
                fault.then(self)
            code, out, wrong = fault.answer if fault and fault.answer else self._done(call)
        if fault and fault.signal:
            os.kill(asked["caller"], getattr(signal, fault.signal))
            time.sleep(0.03)  # heard before the call is over
        said = {"code": code, **{name: base64.b64encode(text.encode() if isinstance(text, str) else text).decode()
                                 for name, text in (("out", out), ("wrong", wrong))}}
        try:
            writing.write(json.dumps(said).encode() + b"\n")
        except OSError:
            pass  # ended meanwhile

    def _fault(self, words: str) -> Fault | None:
        for fault in self.faults:
            if fault.times > 0 and re.search(fault.match, words):
                if fault.skip > 0:
                    fault.skip -= 1
                    continue
                fault.times -= 1
                return fault
        return None

    def _done(self, call: dict) -> tuple[int, str, str]:
        try:
            return 0, self.do(call), ""
        except Refused as e:
            return 1, e.out, e.wrong + "\n" if e.wrong else ""
        except Exception as e:  # nothing a deploy asks: the test says so
            self.strange.append(f"{call['words']}: {type(e).__name__}: {e}")
            return 98, "", "not understood"

    # What a container is, and what its service does.

    def container(self, name: str) -> dict | None:
        return next((one for one in self.known["containers"] if name in (one["Id"], one["Name"][1:])), None)

    def language(self, name: str) -> str:
        return "go" if "WATA_RUNTIME=go" in (self.container(name)["Config"]["Env"] or []) else "python"

    def image(self, reference: str) -> dict | None:
        by_id = (image for image in self.known["images"].values() if image["Id"] == reference)
        return self.known["images"].get(reference) or next(by_id, None)

    def mute(self, name: str) -> bool:
        return name in self.known["mute"] or f"{name} {self.language(name)}" in self.known["mute"]

    def _newest_row(self, name: str) -> str:
        """The second of the last row that its service wrote: just after its start, or long before when it is mute."""
        if self.container(name) is None or name in self.known["without rows"]:
            return ""
        started = re.match(r"2026-01-16T09:(\d\d):(\d\d)\.", self.container(name)["State"]["StartedAt"])
        second = STARTS + 60 * int(started[1]) + int(started[2]) if started else STARTS - 7200
        return f"{second - 3600 if self.mute(name) else second + 1}.500000"

    def _make(self, name: str, reference: str, language: str, files: str, backtests: str) -> None:
        image = self.image(reference)
        if image is None:
            raise Refused(f"Error response from daemon: No such image: {reference}")
        self.known["starts"] += 1
        minute, second = divmod(self.known["starts"], 60)
        made = container(name, image["Id"], reference, language, files, f"2026-01-16T09:{minute:02d}:{second:02d}.000123456Z", backtests)
        if image["Id"] in self.known["crash"] or f"{name} {language}" in self.known["crash"]:
            made["State"].update(Running=False, Status="exited", ExitCode=1)
        containers = self.known["containers"]
        at = next((place for place, one in enumerate(containers) if one["Name"] == made["Name"]), len(containers))
        containers[at:at + 1] = [made]
        log = os.path.join(self.server, "app/wata/var/log/wata-scheduler/wata-scheduler.log")
        writes = os.path.isfile(log) or not os.path.lexists(log)
        if name == "scheduler1" and made["State"]["Running"] and not self.mute(name) and writes:
            os.makedirs(os.path.dirname(log), exist_ok=True)
            with open(log, "a", encoding="utf-8") as lines:
                lines.write(f"2026-01-16 09:{minute:02d}:{second:02d},000 - INFO - WATA scheduler is running\n")

    # What is asked.

    def do(self, call: dict) -> str:
        match call["words"]:
            case ["ps", "-a", "-q", "--no-trunc", "--filter", which]:
                same = which == f"label=com.docker.compose.project={self.known['project']}"
                return "".join(one["Id"] + "\n" for one in self.known["containers"] if same)
            case ["inspect", *names]:
                found = [self.container(name) for name in names]
                if None in found:
                    raise Refused(f"Error: No such object: {names[found.index(None)]}", "[]\n")
                return json.dumps(found, indent=4)
            case ["image", "inspect", reference]:
                if (image := self.image(reference)) is None:
                    raise Refused(f"Error response from daemon: No such image: {reference}", "[]\n")
                return json.dumps([image], indent=4)
            case ["run", "--rm", "-i", "--network", "none", "--entrypoint", "python", image, "-", "--root", "/app"]:
                return json.dumps(self.known["manifests"][self.image(image)["Id"]])
            case ["run", "--rm", "--network", "none", "--pull", "never", "--entrypoint", "/app/bin/watactl", image, "--help"]:
                if image in self.known.get("no watactl", []):
                    raise Refused(f'exec: "/app/bin/watactl": stat /app/bin/watactl: no such file or directory')
                if self.image(image) is None:
                    raise Refused(f"Error response from daemon: No such image: {image}")
                return "usage: watactl check-config [config.json]\n"
            case ["run", "--rm", "--network", "none", "-v", config, "--entrypoint", entry, image, *more]:
                return self._on_config(config, image, entry, more)
            case ["exec", name, *more]:
                return self._execute(name, more)
            case ["top", name, "-eo", "pid,args"]:
                if name not in self.known["top"]:
                    raise Refused(f"Error response from daemon: container {name} is not running")
                return "    PID COMMAND\n" + "".join(f"{100 + n:>7} {line}\n" for n, line in enumerate(self.known["top"][name]))
            case ["tag", source, target]:
                self.known["images"][target] = dict(self.image(source))
                return ""
            case ["image", "rm", reference]:
                self.known["images"].pop(reference)
                return f"Untagged: {reference}\n"
            case ["image", "prune", "--force"]:
                return self.known["pruned"]["images"]
            case ["builder", "prune", "--force", "--filter", "until=24h"]:
                return self.known["pruned"]["cache"]
            case ["compose", *more]:
                return self._compose(call, more)
        raise ValueError("a deploy asks nothing like it")

    def _compose(self, call: dict, words: list[str]) -> str:
        files, given = [], {}
        while words[0] in ("-f", "--env-file"):
            if words[0] == "-f":
                files.append(words[1])
            else:
                try:
                    with open(words[1], encoding="utf-8") as lines:
                        given.update(line.strip().split("=", 1) for line in lines if "=" in line and not line.startswith("#"))
                except FileNotFoundError:
                    raise Refused(f"couldn't find env file: {words[1]}") from None
            words = words[2:]
        if not os.path.isfile(os.path.join(call["from"], "docker-compose.yml")):
            raise Refused("no configuration file provided: not found")
        services = self.known["services"]
        match words:
            case ["config", "--services"]:
                return "\n".join(services) + "\n"
            case ["config", "--format", "json"]:
                release = re.search(r"/(\d+\.\d+\.\d+)/deploy(?:/|$)", files[0] if files else call["from"])[1]
                return json.dumps({"name": "deploy", "services": self.known["definitions"][release]})
            case ["down"]:
                self.known["containers"].clear()
                return ""
            case ["up", "-d", "--pull", "never"]:
                names = services
            case ["up", "-d", "--no-deps", "--force-recreate", "--pull", "never", name]:
                names = [name]
        for name in names:
            own = {} if name in self.known["stubborn"] else call["given"]
            variable = re.sub(r"[^A-Z0-9]", "_", name.upper())
            image, language = f"WATA_IMAGE_{variable}", f"WATA_RUNTIME_{variable}"
            reference = INFRASTRUCTURE.get(name) or own.get(image) or given.get(image)
            if reference is None:
                raise Refused(f"error while interpolating services.{name}.image: required variable {image} is missing a value")
            self._make(name, reference, own.get(language) or given.get(language) or "python", os.path.join(call["from"], "docker-compose.yml"),
                       own.get("WATA_RUNTIME_BACKTESTS") or given.get("WATA_RUNTIME_BACKTESTS") or "python")
        return ""

    def _execute(self, name: str, words: list[str]) -> str:
        """What is asked inside a container."""
        if self.container(name) is None or not self.container(name)["State"]["Running"]:
            raise Refused(f"Error response from daemon: No such container: {name}")
        match words:
            case ["psql", "-X", "-q", "-U", "wata", "-d", "wata", "-tA", "-v", "ON_ERROR_STOP=1", "-c", sql]:
                return self._psql(sql) + "\n"
            case ["rabbitmqctl", "-q", "list_queues", "name", "consumers"]:
                return self.known["queues"]
            case ["sh", "/pg_backup.sh", "now"]:
                return "dumped\n"
            case ["python", "-c", probe, url] if "urlopen(sys.argv[1], timeout=10)" in probe:
                if self.mute(name):
                    raise Refused("urllib.error.URLError: <urlopen error [Errno 111] Connection refused>")
                return "404\n" if url.endswith("/services") else "200\n"
        raise ValueError("a deploy asks no container anything like it")

    def _psql(self, sql: str) -> str:
        if sql == "SELECT count(*) FROM turbo_data_position WHERE position_status = 'Open'":
            return self.known["positions"]
        if sql.startswith("SELECT json_build_object('beat_at', beat_at, 'figures', figures) FROM service_heartbeat"):
            return self.known["beat"]
        column, table, role = re.fullmatch(r"SELECT extract\(epoch FROM max\((\w+)\)\) FROM (\w+)(?: WHERE service = '(\w+)')?", sql).groups()
        name = {"service_heartbeat": f"{role}1", "price_recorder_coverage": "price_recorder1", "capital_feed_state": "capital_feed1",
                "ta_engine_state": "ta_engine1"}[table]
        assert column == ("ts" if name == "price_recorder1" else "started_at")
        return self._newest_row(name)

    def _on_config(self, mounted: str, reference: str, entry: str, words: list[str]) -> str:
        """A check of an image on config.json, which must be there as its container would see it."""
        assert os.path.exists(mounted.removesuffix(":/app/etc/config.json:ro"))
        if words[:2] == ["-m", "src.release.check"]:
            if reference in self.known["fails"]:
                raise Refused("Error: a service does not load\nAnd another line", "3 checks passed\n")
            return f"{reference}: every check passed\n" if len(words) == 2 else f"{reference}: Go is used: {' '.join(words[2:])}\n"
        in_go = [entry, *words] == ["/app/bin/watactl", "check-config", "/app/etc/config.json"]
        assert in_go or entry == "python" and words[0] == "-c" and "ConfigurationManager(" in words[1]
        why = self.known["refuses"].get(f"{reference} {'go' if in_go else 'python'}")
        if why is not None:
            raise Refused("", why)
        return "a line of its own\nACCEPTED\n\n"
