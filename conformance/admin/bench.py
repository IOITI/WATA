"""
The console on a made-up WATA of its own, asked as its pages ask it. Every answer has the status that the test says; what the
console keeps, writes and sends is looked at where it leaves it.

    def test_the_positions(bench):
        assert bench.get("/api/positions?status=open").json()["items"]  # answered 200, in JSON that can be read
        bench.post("/api/actions/daily-stats", {}, status=202)
        [asked] = bench.messages("trading-ops")                         # and what it sent

A part of the console adds what it needs to the made-up WATA (world.py) and a file of tests here.
"""

import contextlib
import json
import os
import re
import subprocess
import sys
import time

import httpx

from conformance.admin import world
from conformance.fakes.scripted import Scripted
from conformance.fakes.telegram import Telegram
from conformance.harness import ONE_EACH, ROOT, Place, Programs, until
from conformance.queues import Queues

# What the console was asked, and the status it gave: a whole run must reach every route (test_whole.py).
ASKED: set[tuple[str, str, int]] = set()
# What each of its answers tells the browser, whatever was asked.
GUARDED = {"x-frame-options": "DENY", "x-content-type-options": "nosniff", "referrer-policy": "no-referrer"}
# A moment that nobody wrote, but where Docker says it of a container that never stopped; and a text that Go could not make of what it was given.
SLIPS = re.compile(r'(?<!"finished_at":")0001-01-01T00:00:00Z|%!(?:[a-zA-Z]\(|\()')


def held(answer: httpx.Response) -> None:
    """What every answer of the console is held to, whatever its status."""
    asked = f"{answer.request.method} {answer.request.url}: {answer.status_code}"
    for name, value in GUARDED.items():
        assert answer.headers.get(name) == value, f"{asked}: {name} is {answer.headers.get(name)!r}"
    assert "default-src" in answer.headers.get("content-security-policy", ""), asked
    if answer.status_code == 204:
        assert not answer.content, f"{asked}: {answer.text[:200]}"
    if not answer.content or not answer.headers.get("content-type", "").startswith("application/json"):
        return
    said = answer.json()
    assert not SLIPS.search(answer.text), f"{asked}: {SLIPS.findall(answer.text)[:3]} in {answer.text[:2000]}"
    if answer.status_code >= 400:
        assert said.get("detail"), f"{asked}: refused without a word of why: {answer.text[:500]}"


class Bench:
    """The console, what stands for the services around it, and the operator's browser."""

    def __init__(self, folder: str, postgres: str, programs: str, tests=None):
        self.own: dict[str, str] = {}  # what the console drew, the id of a run say, by the name the tests ask for it: <first>
        self.beside = contextlib.ExitStack()  # what stands around the console, and goes after it; a part's own is entered there too
        self.place, at = None, getattr(tests, "WORLD", world.HERE)
        try:
            broker = self.beside.enter_context(subprocess.Popen([sys.executable, "-m", "conformance.fakes.broker"], cwd=ROOT, stdout=subprocess.PIPE, text=True))
            self.beside.callback(broker.kill)
            self.rabbitmq = broker.stdout.readline().strip()
            self.queues = Queues(self.rabbitmq)
            self.place = Place(Programs(programs), folder, postgres, self.rabbitmq)
            self.web_server = self.beside.enter_context(Scripted(at.web_server))
            self.watchlist = self.beside.enter_context(Scripted(at.watchlist))
            self.telegram = self.beside.enter_context(Telegram(world.BOT, world.CHAT))
            self.place.tables()
            at.made(self.place)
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
        """A browser of the operator's on the console as it runs now; what it is answered is noted."""
        noted = {"response": [lambda answer: ASKED.add((answer.request.method, answer.request.url.path, answer.status_code))]}
        self.browser = httpx.Client(base_url=self.service.url, headers={"Origin": self.service.url}, timeout=30, limits=ONE_EACH, event_hooks=noted)

    def sign_in(self) -> None:
        answer = self.browser.post("/api/session", json={"password": world.PASSWORD})
        assert answer.status_code == 204, f"{answer.status_code} {answer.text}\n{self.service.output()[-3000:]}"

    def close(self) -> None:
        with self.beside:
            if self.place is not None:
                self.place.close()

    # ── asking it ──

    def its(self, text: str) -> str:
        """What is asked of it: what it drew in the place of the names the tests give it."""
        for name, drawn in self.own.items():
            text = text.replace(f"<{name}>", drawn)
        return text

    def ask(self, method: str, path: str, *, status: int | tuple[int, ...] | None = None, **request) -> httpx.Response:
        """
        Its answer, which must have that status, or one of those. Where a test says none, the day or the hour decides, or the
        test looks at it by itself: a failure of the console's own is still one.
        """
        if "json" in request:
            request["json"] = json.loads(self.its(json.dumps(request["json"])))
        answer = self.browser.request(method, self.its(path), **request)
        taken = (status,) if isinstance(status, int) else status
        assert answer.status_code in taken if taken else answer.status_code < 500, (
            f"{method} {path}: {answer.status_code} {answer.text[:1500]}\n{self.service.output()[-3000:]}")
        held(answer)
        return answer

    def get(self, path: str, *, status: int | tuple[int, ...] | None = 200, **more) -> httpx.Response:
        return self.ask("GET", path, status=status, **more)

    def post(self, path: str, body=None, *, status: int | tuple[int, ...] | None = 200, **more) -> httpx.Response:
        return self.ask("POST", path, status=status, **({"json": body} if body is not None else {}), **more)

    # ── what it did ──

    def messages(self, queue: str, least: int = 1) -> list[dict]:
        """What it put in a queue since the last look, once there are as many as that: each as its reader has it."""
        found = []

        def there() -> bool:
            found.extend(json.loads(body) for body, _ in self.queues.taken(queue))
            return len(found) >= least

        until(there)
        time.sleep(0.1)  # for one too many
        there()
        return found

    def said(self, least: int = 1) -> list[str]:
        """What it told the operator on Telegram since the last look."""
        return [message["message"] for message in self.messages("telegram_channel", least)]

    def files(self, folder: str) -> dict[str, object]:
        """The files under a folder of WATA's, /app/var/lib/admin say, by their names there: JSON as it is read, the rest, and what is not JSON after all, as text."""
        top, found = self.place.folder + self.its(folder).removeprefix("/app"), {}
        for where, _, names in os.walk(top):
            for name in names:
                path = os.path.join(where, name)
                with open(path, "rb") as file:
                    text = file.read().decode(errors="replace")
                try:
                    read = json.loads(text) if name.endswith(".json") else [json.loads(line) for line in text.splitlines()] if name.endswith(".jsonl") else text
                except ValueError:
                    read = text
                found[os.path.relpath(path, top)] = read
        return dict(sorted(found.items()))

    def log_lines(self, after: str = "") -> list[str]:
        """What it wrote in its log, from the last line that holds ``after`` on when one is said, without the moments."""
        lines = [re.sub(r"^\S+ \S+ - ", "", line) for line in self.place.log("wata-admin").splitlines()]
        return lines[max((i for i, line in enumerate(lines) if after in line), default=len(lines)):] if after else lines

    def audited(self) -> list[dict]:
        """What it wrote in the audit trail, the sign-ins left out, without the moments."""
        path = os.path.join(self.place.folder, "var", "log", "wata-admin", "audit.jsonl")
        if not os.path.exists(path):
            return []
        with open(path, encoding="utf-8") as file:
            lines = [json.loads(line) for line in file]
        return [{key: value for key, value in line.items() if key not in ("at", "time")} for line in lines if line["action"] != "login"]
