"""
The backtests and the studies in Go, beside the Python or in its place
(docs/go-port/README.md, phase 1): WATA_RUNTIME_BACKTESTS of the admin's
container says which.

- ``python`` (unless it says otherwise): the admin starts the Python's
  commands, as before.
- ``go``: it starts the Go programs of the image (bin/), asked the same.
- ``both``: the Python's, whose answers are the ones used; then each finished
  run and each study is made again by the Go on a copy, once nothing else runs,
  and what differs is written down (``_go/compared.jsonl`` beside the runs).
  While the market is closed, older runs of every kind are made again by both.

What a run reads may have changed since the Python made it (a day that was
going on): where the two differ, the Python's is made again beside the Go's,
and only what still differs is a difference.

    python -m src.admin.go_beside [--since 2027-01-04]     what was compared
"""

import argparse
import asyncio
import json
import logging
import os
import re
import shutil
import sys
import time
from collections import deque
from datetime import datetime
from typing import Callable

from src.admin.errors import UnknownRun
from src.admin.processes import APP_ROOT, DONE, Launcher, Process, launch, read_json, utc
from src.backtest.figures import code_digest
from src.backtest.regimes import DAY_KINDS_FILE

logger = logging.getLogger(__name__)

VARIABLE = "WATA_RUNTIME_BACKTESTS"
PYTHON, GO, BOTH = "python", "go", "both"
# The Go program in the place of each command of the admin's (cmd/).
PROGRAMS = {
    "src.backtest.run": "wata-backtest",
    "src.backtest.turbo_model": "wata-turbo-model",
    "src.research.study": "wata-study",
}

FOLDER = "_go"
COMPARED_FILE = "compared.jsonl"
WORK_FOLDER = "work"
WAITING_FOLDER = "waiting"
DIFFERENT_FOLDER = "different"
# What a run is made from, and what it leaves: every other file of its folder is the service's.
GIVEN = ("request.json", "settings.json", "journal.json", "positions.json", "ta_signals.json", "turbo_model.json",
         "execution.json", "recorded_trades.json", DAY_KINDS_FILE, "sources")
LEFT = ("signals.json", "trades.json", "days.json", "edge.json", "reconciliation.json", "model_check.json", "baseline.json",
        "sweep.json", "summary.json")
# What a run's summary says of who made it and how long the scripts took.
OF_THE_MAKER = (("made_with", "version"), ("made_with", "code"), ("made_with", "engine", "milliseconds"))

# How often it looks whether there is something to compare, and nothing else running.
LOOK_SECONDS = 15
# One made again may take as long as the admin leaves a run.
LONGEST_SECONDS = 3 * 3600
# Waiting at most: what comes then is not compared.
MOST_WAITING = 200
# The older runs made again by both: the newest of each kind.
OLDER_OF_A_KIND = 3
# The folders kept of those that differed, and what is said of a difference.
KEPT_DIFFERENT = 10
MOST_DIFFERENCES = 20
AROUND = 160


def language(environ=os.environ) -> str:
    """The language the backtests and the studies are made in; the Python's for a word that is none."""
    said = (environ.get(VARIABLE) or PYTHON).strip().lower()
    if said in (PYTHON, GO, BOTH):
        return said
    logger.warning(f"{VARIABLE} is {said!r}, none of {PYTHON}, {GO} and {BOTH}: the backtests stay in Python")
    return PYTHON


def program(name: str) -> str:
    return os.path.join(APP_ROOT, "bin", name)


async def launch_go(arguments: list[str], log_path: str) -> Process:
    """The Go program of a command of the admin's, asked the same; a command that has none, as before."""
    command, *asked = arguments
    if command not in PROGRAMS:
        return await launch(arguments, log_path)
    if command == "src.backtest.run":
        # What decides a run's result is still the Python the image holds: a run says it was made with it, and is not stale.
        asked += ["--code", code_digest()]
    with open(log_path, "ab") as log:
        return await asyncio.create_subprocess_exec(
            program(PROGRAMS[command]), *asked,
            stdin=asyncio.subprocess.DEVNULL, stdout=log, stderr=asyncio.subprocess.STDOUT, cwd=APP_ROOT, env=dict(os.environ),
        )


def launcher(said: str) -> Launcher:
    return launch_go if said == GO else launch


# ── what differs ──


def without_its_maker(summary: str) -> str:
    whole = json.loads(summary)
    for *path, last in OF_THE_MAKER:
        place = whole
        for key in path:
            place = (place or {}).get(key)
        if place and last in place:
            place[last] = None
    return json.dumps(whole, separators=(",", ":"))


def first_difference(name: str, python: str, go: str) -> str:
    at = next((place for place, pair in enumerate(zip(python, go)) if pair[0] != pair[1]), min(len(python), len(go)))
    theirs, ours = (text[max(0, at - AROUND):at + 60] for text in (python, go))
    return f"{name}, from character {at}: Python …{theirs}… Go …{ours}…"


def runs_differ(python: str, go: str) -> list[str]:
    """Where two folders of one run differ: a file only one of them has, or the first place their contents part."""
    found = []
    for name in LEFT:
        texts = [_text(os.path.join(folder, name)) for folder in (python, go)]
        if name == "summary.json":
            texts = [None if text is None else without_its_maker(text) for text in texts]
        if texts[0] == texts[1]:
            continue
        found.append(first_difference(name, *texts) if None not in texts else f"{name} is only {'Go' if texts[0] is None else 'Python'}'s")
    return found


def timeless(answer: str) -> str:
    """A study's answer but for what each making has of its own: how long it took, and the bytes of its picture."""
    return re.sub(r'"png": "[^"]*"', '"png": ""', re.sub(r'"(milliseconds|seconds)": [0-9.]+', r'"\1": 0', answer))


def answers_differ(python: str | None, go: str | None) -> list[str]:
    if python is None or go is None:
        return [] if python is go else [f"only {'Go' if python is None else 'Python'} answered"]
    texts = timeless(python), timeless(go)
    return [] if texts[0] == texts[1] else [first_difference("answer", *texts)]


def _text(path: str) -> str | None:
    try:
        with open(path, encoding="utf-8") as in_file:
            return in_file.read()
    except FileNotFoundError:
        return None


def kind_of(request: dict) -> str:
    """What sets a run apart from others: what it was asked for, its turbos, its fills and where its signals come from."""
    whose = next((name for key, name in (("stress_of", "stress"), ("noise_of", "noise"), ("model_check_of", "model check"),
                                         ("decomposes", "without caps"), ("calibrated_of", "calibrated"), ("forward_of", "forward"))
                  if request.get(key)), "sweep" if request.get("kind") == "sweep" else "run")
    parts = [whose, (request.get("source") or {}).get("kind") or "pine"]
    parts += ["paper"] if request.get("paper") else []
    parts += ["made-up turbos"] if request.get("turbos") == "modelled" else []
    parts += ["measured fills"] if (request.get("changes") or {}).get("execution") == "measured" else []
    return ", ".join(parts)


# ── made again ──


class GaveWay(Exception):
    """A backtest or a study was asked for meanwhile: they share the admin's memory, and go first."""


class GoBeside:
    """
    What the Python answered, made again by the Go: one at a time, once no backtest and no study runs, and left for
    later as soon as one does. ``backtests`` and ``studies`` are the admin's services; ``closed()`` says whether
    WATA's market is closed.
    """

    def __init__(self, *, backtests, studies, closed: Callable[[], bool], clock: Callable[[], float] = time.time,
                 python: Launcher = launch, go: Launcher = launch_go, look_seconds: float = LOOK_SECONDS):
        self._backtests = backtests
        self._studies = studies
        self._closed = closed
        self._clock = clock
        self._launchers = {PYTHON: python, GO: go}
        self._look_seconds = look_seconds
        self.root = os.path.join(backtests.root, FOLDER)
        self._waiting: deque[Callable] = deque()
        self._older: deque[str] | None = None
        self._studied = 0
        self._process: Process | None = None
        backtests.on_finished(self._finished)
        studies.on_answered(self._answered)

    def _finished(self, run_id: str, state: str, request: dict) -> None:
        if state == DONE and len(self._waiting) < MOST_WAITING:
            self._waiting.append(lambda: self._run(run_id))

    def _answered(self, command: list[str], seconds: float) -> None:
        if len(self._waiting) >= MOST_WAITING:
            return
        # Its files go once it is told: copied, not kept in memory.
        self._studied += 1
        folder = os.path.join(self.root, WAITING_FOLDER, f"study-{int(self._clock())}-{self._studied}")
        os.makedirs(folder)
        shutil.copyfile(_given(command, "--request"), os.path.join(folder, "request.json"))
        shutil.copyfile(_given(command, "--out"), os.path.join(folder, "python.json"))
        self._waiting.append(lambda: self._study(command, folder, seconds))

    def _busy(self) -> bool:
        return not self._backtests.idle() or self._studies.busy

    async def keep(self) -> None:
        """Until cancelled: what the Python finished, made again; then the older runs, while the market is closed."""
        for folder in (WORK_FOLDER, WAITING_FOLDER):
            shutil.rmtree(os.path.join(self.root, folder), ignore_errors=True)
        try:
            while True:
                await asyncio.sleep(self._look_seconds)
                if self._busy() or (again := await self._next()) is None:
                    continue
                try:
                    await again()
                except GaveWay:
                    self._waiting.appendleft(again)
                except Exception as e:
                    logger.warning(f"The Go could not be set beside the Python: {e}", exc_info=True)
                finally:
                    shutil.rmtree(self._work(), ignore_errors=True)
        finally:
            if self._process is not None and self._process.returncode is None:
                self._process.kill()

    async def _next(self) -> Callable | None:
        if self._waiting:
            return self._waiting.popleft()
        if not self._closed():
            return None
        if self._older is None:
            self._older = deque(await asyncio.to_thread(self._older_runs))
        if not self._older:
            return None
        run_id = self._older.popleft()
        return lambda: self._run(run_id, older=True)

    def _older_runs(self) -> list[str]:
        """The newest runs of each kind, but those that this version compared already."""
        done = {line["id"] for line in compared(self.root) if line.get("version") == self._version()}
        count, chosen = {}, []
        for run_id in self._backtests.every_id():
            try:
                kind, state = kind_of(self._backtests.request_of(run_id)), self._backtests.state(run_id).get("state")
            except UnknownRun:
                continue
            if state != DONE or count.get(kind, 0) >= OLDER_OF_A_KIND:
                continue
            count[kind] = count.get(kind, 0) + 1
            if run_id not in done:
                chosen.append(run_id)
        return chosen

    @staticmethod
    def _version() -> str:
        try:
            with open(os.path.join(APP_ROOT, "VERSION"), encoding="utf-8") as version:
                return version.read().strip()
        except OSError:
            return "unknown"

    def _work(self) -> str:
        return os.path.join(self.root, WORK_FOLDER)

    async def _make(self, who: str, arguments: list[str], log_path: str) -> tuple[int, float]:
        """A command started in one language and waited for: how it ended, and how long it took."""
        began = self._clock()
        self._process = await self._launchers[who](arguments, log_path)
        ending = asyncio.ensure_future(self._process.wait())
        while not (await asyncio.wait({ending}, timeout=self._look_seconds))[0]:
            busy = self._busy()
            if busy or self._clock() - began > LONGEST_SECONDS:
                self._process.kill()
                await ending
                if busy:
                    raise GaveWay
        return ending.result(), round(self._clock() - began, 1)

    async def _run(self, run_id: str, *, older: bool = False) -> None:
        try:
            folder, request = self._backtests.folder_of(run_id), self._backtests.request_of(run_id)
        except UnknownRun:
            return  # removed since

        ended = {PYTHON: 0}

        async def made(who: str) -> tuple[str, float]:
            copy = os.path.join(self._work(), who)
            await asyncio.to_thread(copied, folder, copy)
            command = [copy if part == folder else part.replace(folder + os.sep, copy + os.sep)
                       for part in self._backtests.command_of(run_id)]
            ended[who], seconds = await self._make(who, command, os.path.join(copy, "output.log"))
            return copy, seconds

        async def differ() -> list[str]:
            badly = [f"the {'Go' if who == GO else 'Python'} ended with {code}" for who, code in ended.items() if code != 0]
            return badly + await asyncio.to_thread(runs_differ, python, go)

        python, took = (await made(PYTHON)) if older else (folder, _took(read_json(os.path.join(folder, "status.json")) or {}))
        go, go_took = await made(GO)
        found = await differ()
        again = bool(found) and not older
        if again:
            python, took = await made(PYTHON)
            found = await differ()
        if found:
            await asyncio.to_thread(self._keep, run_id, python, go)
        self._write("run", run_id, kind_of(request), found, older=older, again=again, seconds={PYTHON: took, GO: go_took})

    async def _study(self, arguments: list[str], folder: str, took: float) -> None:
        async def made(who: str) -> tuple[str | None, float]:
            out = os.path.join(folder, f"{who}.json")
            places = {_given(arguments, "--request"): os.path.join(folder, "request.json"), _given(arguments, "--out"): out}
            _, seconds = await self._make(who, [places.get(part, part) for part in arguments], os.path.join(folder, f"{who}.log"))
            return _text(out), seconds

        python = _text(os.path.join(folder, "python.json"))
        go, go_took = await made(GO)
        found = answers_differ(python, go)
        again = bool(found)
        if again:
            python, took = await made(PYTHON)
            found = answers_differ(python, go)
        name = os.path.basename(folder)
        if found:
            await asyncio.to_thread(self._keep, name, folder)
        shutil.rmtree(folder, ignore_errors=True)
        self._write("study", name, arguments[1], found, older=False, again=again, seconds={PYTHON: round(took, 1), GO: go_took})

    def _keep(self, name: str, *folders: str) -> None:
        """The files of one that differs, kept to be looked at: the newest ones."""
        root = os.path.join(self.root, DIFFERENT_FOLDER)
        kept = os.path.join(root, name)
        shutil.rmtree(kept, ignore_errors=True)
        for folder in folders:
            shutil.copytree(folder, os.path.join(kept, os.path.basename(folder)) if len(folders) > 1 else kept)
        older = sorted(os.listdir(root), key=lambda one: os.path.getmtime(os.path.join(root, one)))[:-KEPT_DIFFERENT]
        for one in older:
            shutil.rmtree(os.path.join(root, one), ignore_errors=True)

    def _write(self, what: str, name: str, kind: str, found: list[str], **more) -> None:
        os.makedirs(self.root, exist_ok=True)
        line = {"at": utc(self._clock()), "what": what, "id": name, "kind": kind, "version": self._version(), "same": not found,
                **more, "differences": found[:MOST_DIFFERENCES]}
        with open(os.path.join(self.root, COMPARED_FILE), "a", encoding="utf-8") as lines:
            lines.write(json.dumps(line, ensure_ascii=False) + "\n")
        # Never what differs: it is the operator's own trading, and stays in the file.
        if found:
            logger.warning(f"The Go's {what} {name} ({kind}) differs from the Python's in {len(found)} place(s): {FOLDER}/{COMPARED_FILE}")
        else:
            logger.info(f"The Go's {what} {name} ({kind}) is the Python's.")


def _given(command: list[str], name: str) -> str:
    return command[command.index(name) + 1]


def _took(status: dict) -> float | None:
    began, ended = (status.get(key) for key in ("started_at", "finished_at"))
    return (datetime.fromisoformat(ended) - datetime.fromisoformat(began)).total_seconds() if began and ended else None


def copied(folder: str, to: str) -> None:
    """What a run is made from, in a folder of its own."""
    shutil.rmtree(to, ignore_errors=True)
    os.makedirs(to)
    for name in GIVEN:
        path = os.path.join(folder, name)
        if os.path.isdir(path):
            shutil.copytree(path, os.path.join(to, name))
        elif os.path.exists(path):
            shutil.copy2(path, os.path.join(to, name))


# ── what was compared ──


def compared(root: str) -> list[dict]:
    lines = []
    try:
        with open(os.path.join(root, COMPARED_FILE), encoding="utf-8") as in_file:
            for line in in_file:
                try:
                    lines.append(json.loads(line))
                except ValueError:
                    continue  # cut by a stop
    except FileNotFoundError:
        pass
    return lines


def report(lines: list[dict]) -> str:
    """What was compared, by kind, and what differs: a screen of it."""
    if not lines:
        return "Nothing was compared yet."
    kinds: dict[tuple[str, str], list[dict]] = {}
    for line in lines:
        kinds.setdefault((line["what"], line["kind"]), []).append(line)
    said = [f"{'':42} {'made':>5} {'same':>5} {'Python':>8} {'Go':>8}"]
    for (what, kind), of_it in sorted(kinds.items()):
        took = [[line["seconds"].get(who) for line in of_it if line["seconds"].get(who) is not None] for who in (PYTHON, GO)]
        median = [f"{sorted(seconds)[len(seconds) // 2]:.1f} s" if seconds else "—" for seconds in took]
        said.append(f"{what + ': ' + kind:42} {len(of_it):>5} {sum(line['same'] for line in of_it):>5} {median[0]:>8} {median[1]:>8}")
    different = [line for line in lines if not line["same"]]
    said.append("")
    said.append(f"{len(different)} of {len(lines)} differ." if different else f"All {len(lines)} are the same.")
    for line in different[-5:]:
        said.append(f"{line['at']} {line['what']} {line['id']} ({line['kind']}):")
        said += [f"  {difference}" for difference in line["differences"][:3]]
    return "\n".join(said)


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(prog="python -m src.admin.go_beside", description="What the Go made again, and what differs.")
    parser.add_argument("--since", default="", help="from this day on, as 2027-01-04")
    parser.add_argument("--root", default="/app/var/lib/backtests", help="the folder of the backtests")
    asked = parser.parse_args(argv)
    print(report([line for line in compared(os.path.join(asked.root, FOLDER)) if line["at"] >= asked.since]))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
