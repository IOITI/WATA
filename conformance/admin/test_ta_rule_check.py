"""
The rule check of a script and of a rule: what both read in a source, and a run test really run on the Pine runner, by
each on its own made-up bars. Needs Node 22 on the PATH, the runner and the checker built.
"""

import json
import os
import subprocess
import time

import pytest

from conformance.admin import compare, ta
from conformance.admin.test_luxalgo import begun, closed, environment, first_slug, landed  # noqa: F401 (LuxAlgo's stand-in)
from conformance.harness import ROOT, go_program, until

SETTINGS = {
    "admin.backtests_enabled": False, "admin.luxalgo_enabled": True,
    "trade.config.capital_feed": {"enabled": True, "instruments": [{"epic": "US100", "label": "us100"}]},
    "trade.config.ta_engine": {"enabled": True},
}

# What each times or measures by itself.
OWN = ("id", "script_id", "at", "asked_at", "made_at", "checked_at", "tested_at", "node", "rule_check", "validator", "version")
NEAR = ("seconds", "ms", "milliseconds")


def made(place) -> None:
    ta.files(place)
    ta.feed(place)


@pytest.fixture(scope="module", autouse=True)
def study_program(programs) -> None:
    """The console starts the program that stands beside it for a study."""
    built = os.path.join(programs, go_program("study"))
    if not os.path.exists(built):
        subprocess.run(["go", "build", "-buildvcs=false", "-o", built, "./cmd/wata-study"], cwd=ROOT, check=True)


def waited(side, path: str) -> dict:
    """The report once no run test waits or runs."""
    end = time.monotonic() + 150
    while time.monotonic() < end:
        answer = side.browser.get(path).json()
        state = answer["state"]
        if not state.get("queued") and not state.get("testing"):
            return answer
        time.sleep(0.5)
    raise AssertionError(f"{side.name}: the run test never ended: {answer['state']}\n{side.service.output()[-3000:]}")


def untimed(value):
    """An answer without how long each took."""
    if isinstance(value, dict):
        return {key: untimed(one) for key, one in value.items() if key not in ("milliseconds", "seconds", "ms", "took_seconds")}
    return [untimed(one) for one in value] if isinstance(value, list) else value


def same(python: dict, go: dict) -> None:
    found = compare.differences(compare.read(json.dumps(untimed(python))), compare.read(json.dumps(untimed(go))), own=OWN)
    assert not found, "\n".join(found[:40])


def test_what_is_read_of_a_source(bench):
    for side in bench.sides:
        side.identity = {one["name"]: one["id"] for one in side.browser.get("/api/ta/scripts").json()["items"]}
    read = lambda side, name: side.browser.get(f"/api/ta/scripts/{side.identity[name]}/versions/1/rule-check").json()  # noqa: E731
    for side in bench.sides:  # what the pages asked for meanwhile is read first
        until(lambda: not read(side, "Cross")["state"]["checking"], 60, 0.2)
    for name in ("Cross", "Luxe", "Maths", "Spare"):
        same(*(read(side, name) for side in bench.sides))
    bench.get(f"/api/ta/rules/{ta.rule_id(bench.python, 'ready')}/rule-check", own=OWN, near=NEAR)
    bench.get(f"/api/ta/rules/{ta.rule_id(bench.python, 'edited')}/rule-check", status=None, own=OWN, near=NEAR)


def test_a_run_test_really_run(bench):
    rule = ta.rule_id(bench.python, "ready")
    path = f"/api/ta/rules/{rule}/rule-check"
    for side in bench.sides:
        asked = side.browser.post(path)
        assert asked.status_code == 202, f"{side.name}: {asked.status_code} {asked.text}\n{side.service.output()[-3000:]}"
    python, go = (waited(side, path) for side in bench.sides)
    same(python, go)
    tested = python["report"]["tested"]
    assert tested["days"] and tested["alerts"] and python["report"]["as_rule"], python["report"]
    print(python["report"]["verdict"], tested["checkpoints"])
    python, go = (side.browser.get("/api/ta/rule-checks").json() for side in bench.sides)
    same(python, go)


def test_a_version_asked(bench):
    for side in bench.sides:
        side.identity = {one["name"]: one["id"] for one in side.browser.get("/api/ta/scripts").json()["items"]}
    for body in ({"asset": "capital/US100", "bars": "R60", "inputs": {"in_0": 5}, "history_days": 1}, {"bars": "x"}):
        python, go = (side.browser.post(f"/api/ta/scripts/{side.identity['Cross']}/versions/1/rule-check", json=body) for side in bench.sides)
        assert python.status_code == go.status_code, (python.text, go.text)
    path = {side.name: f"/api/ta/scripts/{side.identity['Cross']}/versions/1/rule-check" for side in bench.sides}
    python, go = (waited(side, path[side.name]) for side in bench.sides)
    same(python, go)


def test_an_indicator_of_luxalgos(bench):
    """Its whole source, read once signed in, then run on what was recorded."""
    path = f"/api/luxalgo/indicators/{first_slug(bench)}/rule-check"
    bench.ask("POST", path, json={}, status=409)
    assert landed(bench, begun(bench), code="made-up-code").status_code == 200
    bench.ask("POST", path, json={"bars": "7x"})
    for side in bench.sides:
        asked = side.browser.post(path, json={"bars": "5"})
        assert asked.status_code == 202, f"{side.name}: {asked.status_code} {asked.text}"
    python, go = (waited(side, path) for side in bench.sides)
    same(python, go)
    assert python["report"]["tested"], python["report"]
