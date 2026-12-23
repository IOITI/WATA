"""
Python's answers, written down for the Go code that must give the same ones.

Each function marked ``@answers("internal/pynum", "round")`` asks one thing many times and yields a question with its
answer, as a dict; they are written, one JSON object a line, in ``internal/pynum/testdata/python/round.jsonl``, which
the Go tests read (``internal/reference``). A float is written as ``float.hex()`` writes it: every bit is there.

    python -m conformance.reference write [name...]    the answers the repository keeps
    python -m conformance.reference check              made again, and compared with those kept
    python -m conformance.reference write --scale 50 --seed 7 --to /tmp/answers
                                                       many more of them, for one run of the Go tests:
                                                       WATA_REFERENCE=/tmp/answers go test ./internal/...

**Which Python.** The reference is the image's: Python 3.14 on Debian, x86-64. Most answers are the same everywhere.
Those marked ``image=True`` are not (the C library's last digit in a logarithm, words that changed after 3.12): they
are written there and nowhere else. CI's ``go`` job makes every answer again there, and fails when one differs from what
is kept.

Nothing WATA recorded is ever asked: the repository is public. The questions are made up, from a seed.
"""

import dataclasses
import datetime
import json
import os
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


def lines_of(subject: Subject, *, seed: int = SEED, scale: float = 1.0) -> list[str]:
    draw = random.Random(f"{subject.package}/{subject.name}:{seed}")
    count = max(1, int(subject.count * scale))
    return [json.dumps(plain(case), ensure_ascii=True) for case in subject.ask(draw, count)]


def is_the_reference() -> bool:
    """Whether this Python is the one the services run on."""
    return sys.version_info[:2] >= (3, 14) and platform.system() == "Linux" and platform.machine() == "x86_64"


def raised(function: Callable, *arguments):
    """What a call gives: ``{"want": answer}``, or ``{"error": "ValueError: ..."}`` when it raises."""
    try:
        return {"want": function(*arguments)}
    except Exception as e:
        return {"error": f"{type(e).__name__}: {e}"}


def load() -> list[Subject]:
    """Every subject, by package and name."""
    from conformance.reference import credentials, documents, logs, moments, numbers, randomness, settings, trading  # noqa: F401  (each registers its own)

    return sorted(SUBJECTS, key=lambda subject: (subject.package, subject.name))
