"""
What the agent of a server says of who leads, where WATA has several (internal/lease): for the services that a test starts
as on one of them. ``Leads(folder)``, its ``environment`` given to each; ``here()`` and ``elsewhere()`` as the test goes.
"""

import json
import os
import subprocess
import sys
import time


def _clock() -> int:
    """The machine's own, in nanoseconds: what a lead is counted by."""
    return time.clock_gettime_ns(time.CLOCK_BOOTTIME if sys.platform == "linux" else time.CLOCK_MONOTONIC)


def _boot() -> str:
    if sys.platform == "linux":
        with open("/proc/sys/kernel/random/boot_id", encoding="ascii") as boot:
            return boot.read().strip()
    return subprocess.run(["/usr/sbin/sysctl", "-n", "kern.bootsessionuuid"], capture_output=True, text=True, check=True).stdout.strip()


class Leads:
    """This server is srv1, the other one srv2. Nobody is known to lead at first."""

    def __init__(self, folder):
        self.folder, self.term = os.path.join(str(folder), "lease"), 0
        self.environment = {"WATA_CLUSTER": "on", "WATA_LEASE_DIR": self.folder}
        os.makedirs(self.folder)

    def here(self, lasts: float = 3600) -> None:
        """This server takes the lead, for so many seconds."""
        self.term += 1
        self._says({"leader": "srv1", "leads": True, "until": _clock() + round(lasts * 1e9)})

    def elsewhere(self) -> None:
        """The other one took it."""
        self.term += 1
        self._says({"leader": "srv2", "leads": False})

    def _says(self, state: dict) -> None:
        partial = os.path.join(self.folder, ".partial")
        with open(partial, "w", encoding="utf-8") as written:
            json.dump({"server": "srv1", "term": self.term, "boot": _boot(), **state}, written)
        os.replace(partial, os.path.join(self.folder, "lease.json"))
