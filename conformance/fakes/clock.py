"""
The clock of a service, led by a test: any hour of any day comes when it is wanted, and the service's code is as it is.

A file says how many seconds ahead that clock is, or the second it stands still at. The program is built once more, for these
tests alone, on a standard library whose ``time.Now`` goes by it. What lasts is left alone: a second that is waited for lasts a
second.
"""

import json
import os
import subprocess
import time
from datetime import datetime

VARIABLE = "WATA_TEST_CLOCK"


class Clock:
    """The clock of the services started with its ``environment``: ``moment`` at first."""

    def __init__(self, folder: str, moment: datetime):
        self._path = os.path.join(folder, "clock")
        self.environment = {VARIABLE: self._path}
        self.shows(moment)

    def shows(self, moment: datetime) -> None:
        """It is this second now, and time goes on from there."""
        self._write(str(int(moment.timestamp()) - int(time.time())))

    def stands(self, moment: datetime) -> None:
        """It is this second, and stays so."""
        self._write(f"={int(moment.timestamp())}")

    def _write(self, shown: str) -> None:
        with open(f"{self._path}.part", "w", encoding="ascii") as file:
            file.write(shown)
        os.replace(f"{self._path}.part", self._path)

    def now(self) -> float:
        """What it shows, in seconds, as it goes."""
        with open(self._path, encoding="ascii") as ahead:
            return time.time() + int(ahead.read())


ASKED = "\tsec, nsec, mono := runtimeNow()\n"  # of the machine, by time.Now
AHEAD = f"""package time

import (
	"strconv"
	"sync/atomic"
	"syscall"
)

var ahead, still atomic.Int64

// led is a moment of the machine's as the clock shows it.
func led(sec int64, nsec int32) (int64, int32) {{
	if at := still.Load(); at != 0 {{
		return at, 0
	}}
	return sec + ahead.Load(), nsec
}}

// The file is read beside: the runtime asks Now of its timers where nothing may wait.
func init() {{
	path, led := syscall.Getenv("{VARIABLE}")
	if !led {{
		return
	}}
	read := func() {{
		written, _ := readFile(path)
		if len(written) > 0 && written[0] == '=' {{
			at, _ := strconv.ParseInt(string(written[1:]), 10, 64)
			still.Store(at)
			return
		}}
		seconds, _ := strconv.ParseInt(string(written), 10, 64)
		ahead.Store(seconds)
		still.Store(0)
	}}
	read()
	go func() {{
		for {{
			Sleep(10 * Millisecond)
			read()
		}}
	}}()
}}
"""


def build(root: str, program: str, folder: str) -> None:
    """The program of that name, from ``root``'s cmd/, on a clock that is led: put in ``folder``."""
    library = subprocess.run(["go", "env", "GOROOT"], cwd=root, check=True, capture_output=True, text=True).stdout.strip() + "/src/time/"
    with open(f"{library}time.go", encoding="utf-8") as file:
        code = file.read()
    assert code.count(ASKED) == 1, f"Go's time.Now no longer asks the machine as {__file__} knows it"
    files = {"time.go": code.replace(ASKED, f"{ASKED}\tsec, nsec = led(sec, nsec)\n"), "ahead.go": AHEAD}
    files["overlay.json"] = json.dumps({"Replace": {library + name: os.path.join(folder, name) for name in files}})
    for name, content in files.items():
        with open(os.path.join(folder, name), "w", encoding="utf-8") as file:
            file.write(content)
    overlay = os.path.join(folder, "overlay.json")
    subprocess.run(["go", "build", "-buildvcs=false", "-tags", "conformance", "-overlay", overlay, "-o", folder + os.sep, f"./cmd/{program}"], cwd=root, check=True)
