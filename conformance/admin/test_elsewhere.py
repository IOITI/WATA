"""
The backtests that the console of the server that leads has the one of the server that waits make: two consoles on one database,
an agent's stand-in beside each, what links the two agents being a link between their folders. Since v1.4.0, in the Go alone.
"""

import json
import os
import subprocess
import time
import types

import pytest

from conformance.admin import runs, world
from conformance.admin.bench import Side
from conformance.admin.runs import RUNS
from conformance.admin.test_backtests import CHART, LAST, PERIOD, SETTINGS, WEEK
from conformance.conftest import needed
from conformance.fakes.cluster import Agent
from conformance.fakes.leads import Leads
from conformance.harness import ROOT, Runtime, until

THERE = "wata-backtest runs here for the server that leads."


@pytest.fixture(scope="module")
def two(programs, tmp_path_factory):
    """The console that leads, the service of the other one, and the agent of each."""
    runs.programs_beside(programs)
    subprocess.run(["go", "build", "-buildvcs=false", "-o", programs + os.sep, "./cmd/wata-away"], cwd=ROOT, check=True)
    leader, waits = Agent("ready"), Agent("ready", server="srv2")
    with leader() as here, waits() as there:
        def made(place):
            runs.files(place)
            runs.recorded(place, WEEK)

        tests = types.SimpleNamespace(SETTINGS=SETTINGS, made=made, environment=lambda _: here)
        side = Side(Runtime("go", programs), str(tmp_path_factory.mktemp("elsewhere")), needed("WATA_TEST_POSTGRES_DSN"), tests)
        try:
            side.sign_in()
            leader.release = waits.release = side.ask("GET", "/api/session").json()["version"]
            other = side.place.start("admin", changes={**world.settings(side), **SETTINGS}, environment={
                **side.telegram.environment, **there, **Leads(tmp_path_factory.mktemp("lease")).environment}).listening()
            works = os.path.join(there["WATA_CLUSTER_SOCKETS"], "own", "works.sock")
            until(lambda: os.path.exists(works))
            os.symlink(works, os.path.join(here["WATA_CLUSTER_SOCKETS"], "agent", "ready.sock"))
            yield side, other, leader, waits
        finally:
            side.close()


def asked(side, name: str, **more) -> str:
    body = {**PERIOD, "source": {"kind": "journal"}, "indice": "us100", "chart": CHART, "baseline": {"repetitions": 5, "seed": 3}, "name": name,
            "changes": {"capital": 1000, "trading_start_hour": 0, "trading_end_hour": 24, "max_signal_age_seconds": 3600, "turbo_min_price": 0.5, "min_confidence": 0}}
    answer = side.ask("POST", RUNS, json={**body, **more})
    assert answer.status_code == 202, answer.text
    return answer.json()["id"]


def state(side, run: str) -> str:
    return side.ask("GET", f"{RUNS}/{run}").json()["status"]["state"]


def ended(side, run: str) -> dict:
    until(lambda: state(side, run) not in ("queued", "running"), 90)
    found = side.ask("GET", f"{RUNS}/{run}").json()
    assert found["status"]["state"] == "done", found["status"]
    return found


def kept(side, run: str, name: str) -> str:
    with open(os.path.join(side.place.folder, "var", "lib", "backtests", "runs", run, name), encoding="utf-8") as file:
        return file.read()


def test_a_run_is_made_on_the_server_that_waits_and_is_the_same(two):
    side, other, leader, waits = two
    leader.members = ["srv1"]  # nobody waits yet
    here = asked(side, "Here")
    alone = ended(side, here)
    assert THERE not in other.log
    leader.members = ["srv1", "srv2"]
    there = asked(side, "There")
    away = ended(side, there)
    assert other.log.count(THERE) == 1, kept(side, there, "output.log")
    assert {body["name"] for order, body in waits.asked if order == "/copy"} == {"settings", "history"}
    trades = json.loads(kept(side, there, "trades.json"))
    assert len(trades) > 5 and trades == json.loads(kept(side, here, "trades.json"))
    for part in ("figures", "against_random"):
        assert alone["summary"].get(part) == away["summary"].get(part)


def test_it_is_made_here_when_the_other_server_is_lost(two):
    side, other, _, _ = two
    before = other.log.count(THERE)
    run = asked(side, "Lost", source={"kind": "journal"}, baseline={"repetitions": 200, "seed": 3})
    until(lambda: other.log.count(THERE) > before, 60)
    other.process.kill()
    other.process.wait()
    began = time.monotonic()
    ended(side, run)
    assert "It runs on this server:" in kept(side, run, "output.log")
    assert time.monotonic() - began < 90
