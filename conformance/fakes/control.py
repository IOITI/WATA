"""
WATA's control service as the admin asks it, with no Docker behind: the containers of a made-up server, each running again
as soon as its restart is asked.
"""

import os
from datetime import datetime, timezone

from conformance.fakes.scripted import Answer, Asked, Scripted

TOKEN = "control-token-of-the-tests"


class Control(Scripted):
    """
    ``containers`` are what it says of each service's, None for one that was never made; ``works(service, started)`` has a
    service that was restarted leave what says that it works. The file of the token is made in ``folder``.
    """

    def __init__(self, folder: str, containers: dict[str, dict | None], works=lambda service, started: None):
        super().__init__(self.answered)
        self.containers, self._works = containers, works
        self.token_file = os.path.join(folder, "control_token")
        self.environment = {"WATA_TEST_CONTROL": self.address, "WATA_TEST_CONTROL_TOKEN": self.token_file}
        with open(self.token_file, "w", encoding="ascii") as file:
            file.write(TOKEN + "\n")

    @property
    def restarted(self) -> list[str]:
        """The services whose restart was asked, in order, refused ones too."""
        return [request.path.split("/")[2] for request in self.asked if request.method == "POST"]

    def answered(self, request: Asked) -> Answer:
        if request.headers.get("authorization") != f"Bearer {TOKEN}":
            return Answer(401, {"detail": "Not authenticated"})
        if (request.method, request.path) == ("GET", "/services"):
            return Answer(200, {"services": [{"service": service, "container": f"{service}1", **self._state(service)} for service in self.containers]})
        _, services, service, restart = f"{request.path}///".split("/")[:4]
        if (request.method, services, restart) != ("POST", "services", "restart") or service not in self.containers:
            return Answer(404, {"detail": f"{service} is not one of WATA's services"})
        if self.containers[service] is None:
            return Answer(404, {"detail": f"{service}1 is not created: its compose profile is off"})
        started = datetime.now(timezone.utc)
        asked = started.isoformat()
        self._works(service, started)
        self.containers[service] |= {
            "state": "running", "running": True, "started_at": started.strftime("%Y-%m-%dT%H:%M:%S.%f000Z"), "exit_code": 0, "oom_killed": False,
            "last_restart": {"requested_at": asked, "done_at": asked, "ok": True, "detail": None},
        }
        return Answer(202, {"service": service, "container": f"{service}1", "requested_at": asked})

    def _state(self, service: str) -> dict:
        if self.containers[service] is None:
            return {"state": "absent", "running": False, "restarting": False, "last_restart": None}
        return self.containers[service]
