"""
What a program answers, kept in a file of the repository beside the tests that ask it: a change of WATA that changes one of
its answers is told of, and shows in its own diff what it changes.

An answer that is meant to change is written anew, then read in the diff before it is committed:

    WATA_KEEP=1 python -m pytest conformance/programs/test_watadisk.py -k show
"""

import difflib
import hashlib
import json
import os

import pytest

KEEPS = os.environ.get("WATA_KEEP") == "1"
LINES_SHOWN, WIDTH = 60, 160


def fingerprint(answer) -> str:
    """What stands for a long answer. A test prints the answer itself, which pytest shows when it fails."""
    text = answer if isinstance(answer, str) else json.dumps(answer, ensure_ascii=False)
    return f"{len(text)} characters, {hashlib.sha256(text.encode()).hexdigest()[:16]}"


def written(value, depth: int = 0) -> str:
    """JSON to be read, and to be compared line by line: what is short stands on one line."""
    whole = json.dumps(value, ensure_ascii=False)
    if len(whole) + depth <= WIDTH or not isinstance(value, dict | list):
        return whole
    parts = [f"{json.dumps(name, ensure_ascii=False)}: {written(one, depth + 1)}" for name, one in value.items()] if isinstance(value, dict) else [written(one, depth + 1) for one in value]
    opened, closed = "{}" if isinstance(value, dict) else "[]"
    return opened + ",".join(f"\n{' ' * (depth + 1)}{part}" for part in parts) + f"\n{' ' * depth}{closed}"


class Kept:
    """The answers of one test, in the order in which it asks for them."""

    def __init__(self, module: str, test: str):
        folder, name = os.path.split(module)
        self._path, self._test = os.path.join(folder, "kept", name.removeprefix("test_").removesuffix(".py") + ".json"), test
        self._found, self._answers = [], self._all().get(test)

    def _all(self) -> dict:
        if not os.path.exists(self._path):
            return {}
        with open(self._path, encoding="utf-8") as file:
            return json.load(file)

    def __call__(self, answer) -> None:
        """The next answer of the test: the same as the one that is kept."""
        answer = json.loads(json.dumps(answer))
        self._found.append(answer)
        if KEEPS:
            return
        if self._answers is None or len(self._found) > len(self._answers):
            pytest.fail("no such answer is kept: WATA_KEEP=1 writes it (conformance/kept.py)")
        before = self._answers[len(self._found) - 1]
        if answer != before:
            lines = list(difflib.unified_diff(*(written(one).splitlines() for one in (before, answer)), "kept", "now", lineterm="", n=2))
            more = f"\n… and {len(lines) - LINES_SHOWN} lines more" if len(lines) > LINES_SHOWN else ""
            pytest.fail(f"answer {len(self._found)} is not the one that is kept (WATA_KEEP=1 writes it anew, if it is meant):\n"
                        + "\n".join(line[:400] for line in lines[:LINES_SHOWN]) + more)

    def done(self) -> None:
        """Once the test has passed: every answer kept was asked for."""
        if KEEPS and self._found:
            every = self._all() | {self._test: self._found}
            os.makedirs(os.path.dirname(self._path), exist_ok=True)
            with open(self._path, "w", encoding="utf-8") as file:
                file.write(written(dict(sorted(every.items()))) + "\n")
        elif not KEEPS and len(self._answers or []) != len(self._found):
            pytest.fail(f"{len(self._answers or [])} answers are kept, and the test asked for {len(self._found)}")


@pytest.hookimpl(wrapper=True)
def pytest_runtest_call(item):
    """After the test itself, and as a part of it."""
    done = yield
    kept = getattr(item, "funcargs", {}).get("kept")
    if kept is not None:
        kept.done()
    return done


@pytest.fixture
def kept(request) -> Kept:
    return Kept(str(request.node.path), request.node.name)
