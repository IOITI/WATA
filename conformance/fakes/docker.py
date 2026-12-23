"""
A stand-in for Docker's Engine, as the control service asks it: containers looked at and restarted, through a Unix socket.

The service is led to it by ``WATA_CONTROL_DOCKER_SOCKET`` (``environment``), which the Go reads, and which
conformance/run_python.py reads for the Python.
"""

import os
import re
import shutil
import tempfile
import threading

from conformance.fakes.scripted import Answer, Asked, Scripted

STARTED = "2026-12-23T07:00:00.123456789Z"


def container(name: str, *, image: str = "wata-base:0.114.2", label: str | None = None, **state) -> dict:
    """What Docker says of a container of WATA's compose file, less what nobody reads."""
    return {
        "Id": "5f1c" * 16, "Name": f"/{name}", "RestartCount": 0,
        "State": {"Status": "running", "Running": True, "OOMKilled": False, "ExitCode": 0, "StartedAt": STARTED, "FinishedAt": "0001-01-01T00:00:00Z", **state},
        "Config": {"Image": image, "Labels": {"com.docker.compose.project": "wata", "com.docker.compose.service": label or name}},
    }


class Docker(Scripted):
    """
    A server's containers. Unless the test says otherwise (``answers``: of "_ping", "json" and "restart"), each is said as
    it is in ``containers``, and restarted: once ``may_restart`` is set, when the test holds it back.
    """

    def __init__(self, names, version: str = "1.51"):
        self._folder = tempfile.mkdtemp(prefix="wata-")  # of its own: a socket's path has some hundred characters at most
        super().__init__(self._as_docker_does, socket_path=os.path.join(self._folder, "docker.sock"))
        self.version = version
        self.containers = {name: container(name) for name in names}
        self.restarted: list[str] = []
        self.may_restart = threading.Event()
        self.may_restart.set()

    def __exit__(self, *_):
        self.may_restart.set()
        super().__exit__()
        shutil.rmtree(self._folder, ignore_errors=True)

    @property
    def calls(self) -> list[str]:
        return [f"{request.method} {request.path}" for request in self.asked]

    def _as_docker_does(self, request: Asked) -> Answer:
        if request.path == "/_ping":
            return Answer(200, "OK", headers={"Api-Version": self.version})
        asked = re.fullmatch(rf"/v{re.escape(self.version)}/containers/([^/?]+)/(json|restart)", request.path)
        if asked is None or request.method != {"json": "GET", "restart": "POST"}[asked[2]]:
            return Answer(404, {"message": "page not found"})
        name = asked[1]
        if name not in self.containers:
            return Answer(404, {"message": f"No such container: {name}"})
        if asked[2] == "json":
            return Answer(200, self.containers[name])
        self.may_restart.wait(30)
        self.restarted.append(name)
        return Answer(204)
