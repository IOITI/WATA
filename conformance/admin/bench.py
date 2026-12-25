"""
The Python's admin and the Go's side by side: each on a made-up WATA of its own, made alike, and asked the same. What one
answers, writes and sends, the other must too.

    def test_the_positions(bench):
        bench.get("/api/positions?status=open")                 # the two answers compared, Python's given
        bench.post("/api/actions/daily-stats", {})
        bench.same_messages("trading-ops")                      # and what each sent

A part of the console adds what it needs to the made-up WATA (world.py) and a file of tests here.
"""

import json
import os
import re
import subprocess
import sys
import time

import httpx

from conformance.admin import compare, meant, world
from conformance.fakes.scripted import Scripted
from conformance.fakes.telegram import Telegram
from conformance.harness import ONE_EACH, ROOT, Place, Runtime, until
from conformance.queues import Queues

# What the Python console was asked, and the status it gave: a whole run must reach every route (test_whole.py).
ASKED: set[tuple[str, str, int]] = set()
COMPARED_HEADERS = (
    "content-type", "cache-control", "content-security-policy", "x-frame-options", "x-content-type-options", "referrer-policy",
    "location", "content-disposition", "retry-after", "www-authenticate", "allow", "vary", "content-encoding",
)


class Side:
    """One of the two: its WATA, what stands for the other services around it, and the operator's browser."""

    def __init__(self, runtime: Runtime, folder: str, postgres: str, tests):
        # The front stands in the Go's place, and is called by its name by the tests that have something of each side's own.
        self.name, self.front = "go" if runtime.name == "front" else runtime.name, runtime.name == "front"
        self.own: dict[str, str] = {}  # what it drew by itself, the id of a run say, by the name the tests ask for it: <first>
        self.broker = subprocess.Popen([sys.executable, "-m", "conformance.fakes.broker"], cwd=ROOT, stdout=subprocess.PIPE, text=True)
        self.place = None
        try:
            self.rabbitmq = self.broker.stdout.readline().strip()
            self.queues = Queues(self.rabbitmq)
            self.place = Place(runtime, folder, postgres, self.rabbitmq)
            self.web_server, self.watchlist, self.telegram = Scripted(world.web_server), Scripted(world.watchlist), Telegram(world.BOT, world.CHAT)
            for fake in (self.web_server, self.watchlist, self.telegram):
                fake.__enter__()
            self.place.tables()
            world.made(self.place)
            if more := getattr(tests, "made", None):
                more(self.place)
            changes = {**world.settings(self), **getattr(tests, "SETTINGS", {})}
            around = getattr(tests, "environment", None)  # a part's own settings that its environment says
            environment = {**self.telegram.environment, **(around(self) if around else {})}
            self.service = self.place.start("admin", changes=changes, environment=environment).listening()
        except BaseException:
            self.close()
            raise
        self.browse()

    def browse(self) -> None:
        """A browser of the operator's on the console as it runs now; what the Python answers it is noted."""
        noted = {"response": [lambda answer: ASKED.add((answer.request.method, answer.request.url.path, answer.status_code))]}
        self.browser = httpx.Client(base_url=self.service.url, headers={"Origin": self.service.url}, timeout=30, limits=ONE_EACH,
                                    event_hooks=noted if self.name == "python" else {})

    def sign_in(self) -> None:
        answer = self.browser.post("/api/session", json={"password": world.PASSWORD})
        assert answer.status_code == 204, f"{self.name}: {answer.status_code} {answer.text}\n{self.service.output()[-3000:]}"

    def its(self, text: str) -> str:
        """What is asked of it: its own in the place of the names the tests give them."""
        for name, drawn in self.own.items():
            text = text.replace(f"<{name}>", drawn)
        return text

    def ask(self, method: str, path: str, **request) -> httpx.Response:
        if "json" in request:
            request["json"] = json.loads(self.its(json.dumps(request["json"])))
        return self.browser.request(method, self.its(path), **request)

    def compared(self) -> list[str]:
        """
        What the front's own comparison found, once it is stopped and has written it down: a line a place. Everything found is
        also left under WATA_BENCH_FOUND.
        """
        folder = os.path.join(self.place.folder, "var", "lib", "admin", "compared")

        def looked_again() -> bool:
            path = os.path.join(folder, "reads.json")
            return not os.path.exists(path) or not any(one["waiting"] for one in json.loads(open(path, encoding="utf-8").read()).values())

        time.sleep(2)  # for what still waits to be compared, and a minute more for what parted
        until(looked_again, 120, 1)
        self.service.stop()
        read = {}
        for name in ("reads.json", "compared.jsonl"):
            path = os.path.join(folder, name)
            read[name] = open(path, encoding="utf-8").read() if os.path.exists(path) else ""
        if into := os.environ.get("WATA_BENCH_FOUND"):
            with open(into, "a", encoding="utf-8") as written:
                written.write(json.dumps({"module": os.environ.get("PYTEST_CURRENT_TEST", ""), **read}) + "\n")
        lines = [json.loads(line) for line in read["compared.jsonl"].splitlines()]
        return [f"{one['read']} at {one['where'] or '(whole)'}: {one['how']} x{one['times']} ({one['path']})" for one in lines]

    def sent(self, queue: str) -> list:
        return [compare.read(body) for body, _ in self.queues.taken(queue)]

    def close(self) -> None:
        if self.place is not None:
            self.place.close()
            for fake in (self.web_server, self.watchlist, self.telegram):
                fake.__exit__()
        self.broker.kill()
        self.broker.wait()
        self.broker.stdout.close()


class Bench:
    def __init__(self, folder: str, postgres: str, programs: str, tests=None):
        self.sides: list[Side] = []
        # How RabbitMQ says its queues are, on a port that is its own: one for the two, which only read it.
        self.management = Scripted(world.management, port=15672)
        self.management.__enter__()
        try:
            # WATA_BENCH_FRONT: the other side is not the Go console but the front, which passes to a Python one of its own.
            other = "front" if os.environ.get("WATA_BENCH_FRONT") else "go"
            for runtime in (Runtime("python"), Runtime(other, programs)):
                # Their folders are as long: some answers say a file's size.
                self.sides.append(Side(runtime, os.path.join(folder, runtime.name.ljust(6, "_")), postgres, tests))
        except BaseException:
            self.close()
            raise
        self.python, self.go = self.sides

    def sign_in(self) -> "Bench":
        for side in self.sides:
            side.sign_in()
        return self

    def close(self) -> None:
        found = [side.compared() for side in self.sides if side.front]
        for side in self.sides:
            side.close()
        self.management.__exit__()
        parted = [one for side in found for one in side]
        assert not parted, "the front's comparison found:\n  " + "\n  ".join(parted[:40])

    # ── asking both ──

    def ask(self, method: str, path: str, *, own=(), near=(), status: int | tuple[int, ...] | None = None, each=None, **request) -> httpx.Response:
        """
        Both asked, their answers compared; Python's is given. ``own`` and ``near`` are compare.differences's; ``status`` is
        what the test takes the answer to be, or may be, so that it never compares two refusals by mistake; ``each`` gives what a side is
        asked with of its own, the revision of its file say.
        """
        python, go = (side.ask(method, path, **request, **(each(side) if each else {})) for side in self.sides)
        found = [] if python.status_code == go.status_code else [f"the status: Go {go.status_code}, Python {python.status_code}"]
        for name in COMPARED_HEADERS:
            if python.headers.get(name) != go.headers.get(name):
                found.append(f"{name}: Go {go.headers.get(name)!r}, Python {python.headers.get(name)!r}")
        cookies = [re.sub(r"=[\w-]{30,}", "=<token>", answer.headers.get("set-cookie", "")) for answer in (python, go)]
        if self._attributes(cookies[0]) != self._attributes(cookies[1]):
            found.append(f"set-cookie: Go {cookies[1]!r}, Python {cookies[0]!r}")
        if python.headers.get("content-type", "").startswith("application/json") and go.headers.get("content-type", "").startswith("application/json"):
            answers = meant.left_out(path, compare.read(self._here(self.python, python.text)), compare.read(self._here(self.go, go.text)))
            found += compare.differences(*answers, own=own, near=near)
        elif python.content != go.content:
            found.append(f"the body: Go {go.content[:300]!r}, Python {python.content[:300]!r}")
        assert not found, f"{method} {path}:\n  " + "\n  ".join(found[:30])
        taken = (status,) if isinstance(status, int) else status
        assert taken is None or python.status_code in taken, f"{method} {path}: {python.status_code} {python.text[:500]}"
        return python

    @staticmethod
    def _attributes(cookie: str) -> set[str]:
        """What a browser reads of it: a value of nothing is written "" by Python, and a time to end beside the seconds left."""
        return {part.strip().lower().removesuffix('""') for part in cookie.split(";") if not part.strip().lower().startswith("expires")}

    @staticmethod
    def _here(side: Side, text: str) -> str:
        """An answer that names what is its side's own, a folder, an address or what it drew, names the same as the other's."""
        for its, everyones in (
            (side.place.folder, "/app"), (side.service.url, "http://admin"), (side.rabbitmq.rpartition("@")[2], "rabbitmq:5672"), (side.web_server.address, "http://web_server"),
            (side.watchlist.address, "http://watchlist"), *((drawn, f"<{name}>") for name, drawn in side.own.items()),
        ):
            text = text.replace(its, everyones)
        return meant.in_pythons_words(text) if side.name == "go" else text

    def get(self, path: str, *, status: int = 200, **more) -> httpx.Response:
        return self.ask("GET", path, status=status, **more)

    def post(self, path: str, body=None, *, status: int = 200, **more) -> httpx.Response:
        return self.ask("POST", path, status=status, **({"json": body} if body is not None else {}), **more)

    # ── what each did ──

    def same_messages(self, queue: str, least: int = 1, *, sorted_by: str = "", **more) -> list:
        """What each put in a queue since the last look; ``sorted_by`` what puts in an order those that owe each other none."""
        found = [[], []]

        def there():
            for i, side in enumerate(self.sides):
                found[i] += side.sent(queue)
            return min(map(len, found)) >= least

        until(there)
        time.sleep(0.1)  # for one too many
        there()
        for one in found if sorted_by else ():
            one.sort(key=lambda message: message[sorted_by])
        self._compared(f"the messages of {queue}", *found, **more)
        return found[0]

    def same_rows(self, statement: str, *arguments, **more) -> list[dict]:
        rows = [json.dumps(side.place.sql(statement, *arguments), default=str) for side in self.sides]
        self._compared(statement, *(compare.read(one) for one in rows), **more)
        return json.loads(rows[0])

    def same_files(self, folder: str, **more) -> list[str]:
        """The files under a folder of WATA's, /app/var/lib/admin say: the same names, and the same in each."""
        trees = []
        for side in self.sides:
            top, tree = side.place.folder + folder.removeprefix("/app"), {}
            for where, folders, names in os.walk(top):
                folders[:] = [one for one in folders if one != "compared"]  # the front's own
                for name in names:
                    path = os.path.join(where, name)
                    with open(path, "rb") as file:
                        tree[os.path.relpath(path, top)] = self._here(side, file.read().decode(errors="replace"))
            trees.append(dict(sorted(tree.items())))
        python, go = trees
        assert list(python) == list(go), f"{folder}: Go has {list(go)}, Python {list(python)}"
        for name in python:
            if name.endswith(".json"):
                self._compared(f"{folder}/{name}", compare.read(python[name]), compare.read(go[name]), **more)
            elif name.endswith(".jsonl"):
                self._compared(f"{folder}/{name}", *([compare.read(line) for line in tree[name].splitlines()] for tree in trees), **more)
            else:
                assert python[name] == go[name], f"{folder}/{name} is not the same"
        return list(python)

    def same_log(self, after: str = "") -> list[str]:
        """What each wrote in the console's log, its moments and its clients left out: from the last line that holds ``after`` on."""
        logs = []
        for side in self.sides:
            lines = [re.sub(r"^\S+ \S+ - ", "", line) for line in self._here(side, side.place.log("wata-admin")).splitlines()]
            begins = max((i for i, line in enumerate(lines) if after in line), default=0)
            logs.append(lines[begins:])
        self._compared("the console's log", *logs)
        return logs[0]

    def _compared(self, what: str, python, go, **more) -> None:
        found = compare.differences(*meant.left_out(what, python, go), **more)
        assert not found, f"{what}:\n  " + "\n  ".join(found[:30])
