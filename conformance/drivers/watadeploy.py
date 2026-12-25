"""
``watadeploy`` in Python, on the server that a test made up: the folder ``WATA_TEST_SERVER`` holds its ``app/wata`` and its
``tmp``, and it is the second ``WATA_TEST_MOMENT`` there, a clock that goes on by itself when it is waited for. The Go is
``cmd/watadeploy`` built with the tag ``conformance``, which reads the same two. Docker is the program that ``WATA_DOCKER``
names, or none.

The Python knew two languages, which one image held. ``of_one_language`` is all that the Go does otherwise since 1.2.0, whose
image holds no Python any more: the rest of the two is held to be the same.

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


WATACTL = "/app/bin/watactl"


def of_one_language(cli, host):
    """
    The Python with no language to choose, and its Docker: what a deploy asks of an image, or of what runs on it, is asked of
    its ``watactl``, and of its Python only where it holds one, as those of the releases before 1.2.0 do. The last of these is
    never cleaned up.
    """
    host.PYTHON = host.GO  # what a service runs in where nothing says it
    host.Host.runtimes, host.Host.tools_language = lambda self: {}, lambda self: None
    cli.GO = "a language, which is not said"

    def in_python(one: dict | None) -> bool:
        return any(variable.startswith("PYTHON_VERSION=") for variable in ((one or {}).get("Config") or {}).get("Env") or [])

    those_kept = host.Host.kept_releases

    def kept_releases(self, keep: int = host.KEEP_RELEASES) -> dict[str, dict]:
        kept = those_kept(self, keep)
        for version in self.layout.installed():
            if in_python(self.docker.image(f"{host.WATA_IMAGE}:{version}")):
                kept.setdefault(version, {"why": [], "containers": []})["why"].append("python")
                break
        return kept

    host.Host.kept_releases = kept_releases

    class Docker(host.Docker):
        def manifest(self, image_id: str) -> dict:
            program, *asked = (["python", "/app/src/release/manifest.py", "--root", "/app"] if in_python(self.image(image_id)) else [WATACTL, "manifest"])
            return json.loads(self.call(["run", "--rm", "--network", "none", "--entrypoint", program, image_id, *asked], timeout=180).stdout)

        def answers(self, container: str, url: str) -> tuple[bool, str]:
            if in_python(self.inspect(container)):
                return super().answers(container, url)
            done = self.call(["exec", container, WATACTL, "answers", url], check=False, timeout=30)
            status = done.stdout.strip()
            return (True, f"answering ({status})") if done.returncode == 0 and status.isdigit() else (False, "no answer yet")

        def check_image(self, version: str, *_, **__):
            self.containers()  # none may still run Python
            return self.call(["run", "--rm", "--network", "none", "-v", f"{self._layout.config}:/app/etc/config.json:ro",
                              "--entrypoint", WATACTL, f"{host.WATA_IMAGE}:{version}", "check-image"], check=False, timeout=900)

    return Docker


def watadeploy(words: list[str]) -> int:
    from src.release import cli, host

    os.environ.setdefault("WATA_DOCKER", "/nonexistent/docker")
    docker, host.os = of_one_language(cli, host), Files()
    clock, layout = Clock(), host.Layout(base=os.path.join(os.environ["WATA_TEST_SERVER"], "app", "wata"))
    return cli.main(words, host=host.Host(layout, docker(layout), clock=clock, sleep=clock.wait))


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
