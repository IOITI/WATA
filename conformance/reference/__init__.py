"""
Python's answers, written down for the Go code that must give the same ones.

Each function marked ``@answers("internal/pynum", "round")`` asks one thing many times and yields a question with its
answer, as a dict; they are written, one JSON object a line, in ``internal/pynum/testdata/python/round.jsonl``, which
the Go tests read (``internal/reference``). A float is written as ``float.hex()`` writes it: every bit is there.

    python -m conformance.reference write [name...]    the answers the repository keeps
    python -m conformance.reference check              made again, and compared with those kept (--jobs 4: by four at once)
    python -m conformance.reference build              what the Go programs hold of them, written again (BUILT)
    python -m conformance.reference write --scale 50 --seed 7 --to /tmp/answers
                                                       many more of them, for one run of the Go tests:
                                                       WATA_REFERENCE=/tmp/answers go test ./internal/...

**Which Python.** The reference is the image's: Python 3.14 on Debian, x86-64. Most answers are the same everywhere.
Those marked ``image=True`` are not (the C library's last digit in a logarithm, words that changed after 3.12): they
are written there and nowhere else. CI's ``go`` job makes every answer again there, and fails when one differs from what
is kept.

Nothing WATA recorded is ever asked: the repository is public. The questions are made up, from a seed. And none leaves
this machine: the command refuses it, and fails (``stay_here``).
"""

import contextlib
import dataclasses
import datetime
import glob
import importlib
import gzip
import json
import logging
import os
import pkgutil
import platform
import random
import sys
from typing import Callable, Iterator

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
sys.path[:0] = [path for path in (ROOT, os.path.join(ROOT, "src")) if path not in sys.path]  # WATA's own Python
SEED = 20261223


@dataclasses.dataclass(frozen=True)
class Subject:
    package: str
    name: str
    count: int
    image: bool
    ask: Callable[[random.Random, int], Iterator[dict]]

    @property
    def path(self) -> str:
        return os.path.join(self.package, "testdata", "python", f"{self.name}.jsonl")

    def under(self, folder: str | None) -> str:
        """Where its answers go: among the package's test data, or in ``folder`` for one run."""
        if folder is None:
            return os.path.join(ROOT, self.path)
        return os.path.join(folder, self.package, f"{self.name}.jsonl")


SUBJECTS: list[Subject] = []


def answers(package: str, name: str, *, count: int = 400, image: bool = False):
    """The function asks ``name`` of ``package``: given a draw and how many questions, it yields them answered."""
    def kept(ask):
        SUBJECTS.append(Subject(package, name, count, image, ask))
        return ask
    return kept


@dataclasses.dataclass(frozen=True)
class Heard:
    """A function of WATA whose calls, while its own tests run, are questions too (conformance/recording.py)."""

    package: str
    name: str
    function: str
    tests: tuple[str, ...]
    ask: Callable[..., dict]

    @property
    def path(self) -> str:
        return os.path.join(self.package, "testdata", "python", f"{self.name}.recorded.jsonl")

    def under(self, folder: str | None) -> str:
        return os.path.join(ROOT, self.path) if folder is None else os.path.join(folder, self.package, f"{self.name}.recorded.jsonl")


HEARD: list[Heard] = []


def heard(package: str, name: str, function: str, *tests: str):
    """
    Each call of ``function`` ("src.trade.account_guard:AccountGuard.trip") made while ``tests`` run asks ``name`` too:
    given the call's arguments, the function so marked gives the question, answered, as ``answers`` writes it.
    """
    def kept(ask):
        HEARD.append(Heard(package, name, function, tests, ask))
        return ask
    return kept


def plain(value):
    """``value`` as JSON can hold it without losing a bit."""
    if isinstance(value, bool) or value is None or isinstance(value, (int, str)):
        return value
    if isinstance(value, float):
        return value.hex()
    if isinstance(value, dict):
        return {str(key): plain(item) for key, item in value.items()}
    if isinstance(value, (list, tuple)):
        return [plain(item) for item in value]
    if isinstance(value, (datetime.datetime, datetime.date, datetime.time)):
        return value.isoformat()
    raise TypeError(f"No way to write a {type(value).__name__} as an answer")


def line(case: dict) -> str:
    return json.dumps(plain(case), ensure_ascii=True)


@contextlib.contextmanager
def logging_put_back():
    """
    A subject that changes Python's logging (a logger made to say nothing) leaves it as it found it: every subject is
    asked in one process, and one that reads what WATA writes would otherwise find nothing written.
    """
    def loggers():
        return [logging.root, *(logger for logger in logging.root.manager.loggerDict.values() if isinstance(logger, logging.Logger))]
    off, before = logging.root.manager.disable, {logger.name: (logger.level, logger.propagate, logger.disabled) for logger in loggers()}
    try:
        yield
    finally:
        logging.disable(off)
        for logger in loggers():
            if logger.name in before or logger.name.startswith("src."):  # another library's sets its own as it is imported
                level, logger.propagate, logger.disabled = before.get(logger.name, (logging.NOTSET, True, False))
                logger.setLevel(level)


def lines_of(subject: Subject, *, seed: int = SEED, scale: float = 1.0) -> list[str]:
    draw = random.Random(f"{subject.package}/{subject.name}:{seed}")
    count = max(1, int(subject.count * scale))
    with logging_put_back():
        return [line(case) for case in subject.ask(draw, count)]


def write(path: str, lines: list[str]) -> None:
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w", encoding="ascii") as out:
        out.write("".join(f"{text}\n" for text in lines))


# What the Go programs hold of Python's, each a file beside the code that reads it: the question whose answer it is, and
# which part of it. A test of that package holds the two to the same.
BUILT = {
    "internal/admin/toolbox/tools.json": ("listed", "json"),
    "internal/admin/agent/tools/definitions.json": ("pieces", "json"),
    "internal/admin/endpoint/tools/offer.json": ("offer", "offer"),
}


def build() -> None:
    """Writes those files again from the answers kept."""
    for path, (name, part) in BUILT.items():
        path = os.path.join(ROOT, path)
        with open(os.path.join(os.path.dirname(path), "testdata", "python", f"{name}.jsonl"), encoding="ascii") as kept:
            said = json.loads(json.loads(kept.readline())[part])
        with open(path, "w", encoding="utf-8") as out:
            out.write(json.dumps(said, ensure_ascii=False, indent=1) + "\n")


def difference(name: str, path: str, lines: list[str]) -> str:
    """How the answers kept in ``path`` differ from ``lines``, "" when they are the same."""
    try:
        with open(path, encoding="ascii") as kept:
            before = kept.read().splitlines()
    except FileNotFoundError:
        before = []
    if before == lines:
        return ""
    first = next((i for i, (old, new) in enumerate(zip(before, lines)) if old != new), min(len(before), len(lines)))
    return (f"{name}: {len(before)} answers kept, {len(lines)} given now; the first to differ is line {first + 1}\n"
            f"  kept: {before[first] if first < len(before) else 'none'}\n  now:  {lines[first] if first < len(lines) else 'none'}")


def is_the_reference() -> bool:
    """Whether this Python is the one the services run on."""
    return sys.version_info[:2] >= (3, 14) and platform.system() == "Linux" and platform.machine() == "x86_64"


def a_gauss(draw: random.Random, mean: float, spread: float) -> float:
    """One of a bell, rounded: it is made of a logarithm and a cosine, whose last digit is the C library's own."""
    return round(draw.gauss(mean, spread), 9)


def gzipped(content: bytes) -> bytes:
    """As gzip writes it, but for the system it says it was written on, which zlib does not say alike everywhere."""
    written = gzip.compress(content, mtime=0)
    return written[:9] + b"\xff" + written[10:]


def raised(function: Callable, *arguments):
    """What a call gives: ``{"want": answer}``, or ``{"error": "ValueError: ..."}`` when it raises."""
    try:
        return {"want": function(*arguments)}
    except Exception as e:
        return {"error": f"{type(e).__name__}: {e}"}


def unasked() -> list[str]:
    """
    The answers kept that no question gives any more, once every module is loaded: the Go would still be held to them, and
    nobody would see Python change.
    """
    given = {subject.path for subject in (*SUBJECTS, *HEARD)}
    kept = glob.glob(os.path.join(ROOT, "internal", "**", "testdata", "python", "*.jsonl"), recursive=True)
    return sorted({os.path.relpath(path, ROOT) for path in kept} - given)


def load() -> list[Subject]:
    """Every subject, by package and name: each module of this folder registers its own as it is imported."""
    for module in pkgutil.iter_modules(__path__):
        if not module.name.startswith("__"):
            importlib.import_module(f"{__name__}.{module.name}")
    return sorted(SUBJECTS, key=lambda subject: (subject.package, subject.name))
