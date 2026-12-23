"""
What WATA's own tests ask of the Python, written down with its answers, for the Go tests to ask again.

The seeded questions (conformance/reference) go far and wide; the tests hold the cases someone thought of. While they run,
each call of a function marked ``@heard`` becomes a question of the same shape as the seeded ones, in a file beside
theirs (``guard.recorded.jsonl``), which the same Go test reads. A subject hears the tests it names and no other, so that
what is written of it is the same whichever subjects are asked for beside it.

    python -m conformance.recording write [names or packages] [--to folder]
    python -m conformance.recording check

The tests' own data was made up for the repository, and nothing else is ever recorded. A test that fails fails the
recording: its answers may be anything.
"""

import argparse
import functools
import importlib
import inspect
import os
import sys

import pytest

from conformance.reference import HEARD, ROOT, Heard, difference, line, load, write


class Recorder:
    """The pytest plugin: the functions are wrapped before any test file is imported, and given back at the end."""

    def __init__(self, subjects: list[Heard]):
        self.lines: dict[Heard, dict[str, None]] = {subject: {} for subject in subjects}
        self.unreadable: dict[Heard, set[str]] = {subject: set() for subject in subjects}
        self._asking = False
        self._running = ""  # the file of the test under way
        self._before = []

    def pytest_configure(self):
        by_function: dict[str, list[Heard]] = {}
        for subject in self.lines:
            by_function.setdefault(subject.function, []).append(subject)
        for function, subjects in by_function.items():
            module, _, path = function.partition(":")
            *owners, name = path.split(".")
            owner = functools.reduce(getattr, owners, importlib.import_module(module))
            before = inspect.getattr_static(owner, name)
            if not inspect.isfunction(before) or inspect.iscoroutinefunction(before):
                raise TypeError(f"{function} is no plain function or method: it cannot be heard")
            wrapped = self._wrapped(before, subjects)
            for holder, held in {(owner, name), *taken(before)}:
                self._before.append((holder, held, before))
                setattr(holder, held, wrapped)

    def pytest_unconfigure(self):
        for owner, name, before in reversed(self._before):
            setattr(owner, name, before)

    def pytest_runtest_logstart(self, nodeid, location):
        self._running = nodeid.partition("::")[0]

    def _wrapped(self, function, subjects):
        signature = inspect.signature(function)

        @functools.wraps(function)
        def heard(*arguments, **named):
            if not self._asking:  # the questions call WATA's functions themselves
                self._asking = True
                try:
                    given = signature.bind(*arguments, **named)
                    given.apply_defaults()
                    for subject in subjects:
                        if self._running in subject.tests:
                            self._ask(subject, given)
                finally:
                    self._asking = False
            return function(*arguments, **named)

        return heard

    def _ask(self, subject, given):
        try:
            asked = subject.ask(*given.args, **given.kwargs)
            if asked is not None:
                self.lines[subject][line(asked)] = None
        except Exception as e:  # a stand-in given by the test, a value the function refuses
            self.unreadable[subject].add(f"{type(e).__name__}: {e}")


def taken(function) -> list[tuple]:
    """The modules of WATA that took a function by its name before it is heard, loaded for another subject's sake."""
    return [(module, name) for path, module in list(sys.modules.items()) if path.startswith("src.")
            for name, value in list(vars(module).items()) if value is function]


def recorded(subjects: list[Heard]) -> tuple[int, Recorder]:
    """The tests the subjects name, run with their calls heard: pytest's exit code, and what was heard."""
    recorder = Recorder(subjects)
    tests = sorted({test for subject in subjects for test in subject.tests})
    os.chdir(ROOT)
    return int(pytest.main(["-q", "--no-header", "-p", "no:cacheprovider", *tests], plugins=[recorder])), recorder


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(prog="python -m conformance.recording", description="What WATA's tests ask of the Python, for the Go tests.")
    parser.add_argument("action", choices=("write", "check"))
    parser.add_argument("names", nargs="*", help="guard, internal/rules... (all of them by default)")
    parser.add_argument("--to", help="a folder, instead of the packages' test data")
    arguments = parser.parse_args(argv)
    load()
    subjects = [subject for subject in HEARD if not arguments.names or subject.name in arguments.names or subject.package in arguments.names]
    if not subjects:
        parser.error(f"nothing is named {' or '.join(arguments.names)}")
    failed, recorder = recorded(subjects)
    if failed:
        print("Tests failed: nothing is written or compared")
        return 1
    wrong = 0
    for subject, lines in recorder.lines.items():
        left = "".join(f"\n  left out: {reason}" for reason in sorted(recorder.unreadable[subject]))
        print(f"{subject.path}: {len(lines)} questions heard{left}")
        if not lines:
            print("  its tests no longer call the function: @heard names others, or none")
            wrong += 1
        elif arguments.action == "write":
            write(subject.under(arguments.to), list(lines))
        elif said := difference(subject.path, subject.under(arguments.to), list(lines)):
            wrong += 1
            print(said)
    return 1 if wrong else 0


if __name__ == "__main__":
    sys.exit(main())
