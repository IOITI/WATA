"""
``watadeploy`` in Python, on the server that a test made up: the folder ``WATA_TEST_SERVER`` holds its ``app/wata`` and its
``tmp``, and it is the second ``WATA_TEST_MOMENT`` there, a clock that goes on by itself when it is waited for. The Go is
``cmd/watadeploy`` built with the tag ``conformance``, which reads the same two. Docker is the program that ``WATA_DOCKER``
names, or none.

Started without a word, it runs each command that it is given to read, a line of JSON each, in a process of its own, and
answers with the code that it ended with: Python and WATA's code are read once.
"""

import json
import os
import signal
import sys

from conformance import calendars
from conformance.here import stay_here


class Files:
    """The module ``os``, but for the packages that a deploy leaves in ``/tmp``: they are in the server's."""

    def __getattr__(self, name):
        return getattr(os, name)

    @staticmethod
    def led(path):
        return os.path.join(os.environ["WATA_TEST_SERVER"], path[1:]) if path == "/tmp" or os.path.dirname(path) == "/tmp" else path

    def listdir(self, path="."):
        return os.listdir(self.led(path) if isinstance(path, str) else path)

    def unlink(self, path, **more):
        os.unlink(self.led(path), **more)


class Clock:
    def __init__(self):
        self.now = float(os.environ["WATA_TEST_MOMENT"])

    def __call__(self) -> float:
        return self.now

    def wait(self, seconds: float) -> None:
        self.now += seconds


def watadeploy(words: list[str]) -> int:
    from src.release import cli, host

    os.environ.setdefault("WATA_DOCKER", "/nonexistent/docker")
    host.os = Files()
    clock, layout = Clock(), host.Layout(base=os.path.join(os.environ["WATA_TEST_SERVER"], "app", "wata"))
    return cli.main(words, host=host.Host(layout, clock=clock, sleep=clock.wait))


def each_command() -> list[str]:
    """The words of each command read, in the process that is to run it."""
    from src.release import cli  # noqa: F401 (once for all of them)

    calendars.read_the_gos()
    for line in sys.stdin:
        asked = json.loads(line)
        if (command := os.fork()) == 0:
            for number, name in enumerate((os.devnull, asked["out"], asked["wrong"])):
                os.dup2(os.open(name, os.O_RDWR) if name else no_reader(), number)
            os.environ.clear()
            os.environ.update(asked["environment"])
            os.chdir(asked["folder"])
            signal.signal(signal.SIGINT, signal.SIG_IGN if asked["deaf"] else signal.default_int_handler)
            return asked["words"]
        _, ended = os.waitpid(command, 0)
        print(os.waitstatus_to_exitcode(ended), flush=True)
    sys.exit(0)


def no_reader() -> int:
    """What to write to when whoever read it has gone."""
    reading, writing = os.pipe()
    os.close(reading)
    return writing


if __name__ == "__main__":
    stay_here()
    sys.exit(watadeploy(sys.argv[1:] or each_command()))
