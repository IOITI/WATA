"""
WATA on one of several servers, from outside: a service that trades, records or serves begins once its server leads, has done
nothing before, and ends with its lead. What the trader and the position monitor owe to it besides is with their own tests.
"""

import re

import pytest

from conformance.conftest import needed
from conformance.fakes.leads import Leads
from conformance.harness import LOGS, go_program, until

# Every service but the one that restarts the others, which goes on where another server leads.
WAIT = ("web_server", "telegram", "scheduler", "trader", "position_monitor", "watchlist_manager", "price_recorder", "capital_feed", "ta_engine", "admin")


@pytest.fixture(autouse=True)
def in_go(runtime):
    if runtime.name == "python":
        pytest.skip("since v1.3.0, in the Go alone")


def test_a_service_begins_once_its_server_leads_and_ends_with_its_lead(place, tmp_path):
    needed("WATA_TEST_RABBITMQ")
    leads = Leads(tmp_path)
    with place.a_way_to_the_database() as (way, address):
        started = {role: place.start(role, environment=leads.environment, changes={"postgresql.dsn": address}) for role in WAIT}
        for role, service in started.items():
            until(lambda: "Waiting for the lead. " in service.output())
        assert not way.taken
        for role, service in started.items():
            assert service.process.poll() is None and not service.log, role
            assert re.fullmatch(rf"{LOGS.get(role, go_program(role))}: Waiting for the lead\. Nothing says that this server leads: .*\n", service.output()), role

        leads.here()
        for role, service in started.items():
            service.says(f"This server leads (term 1): {LOGS.get(role, go_program(role))} begins.")
        # Each goes its own way from there: several have nobody to talk to here. Those that serve or wait are there until the end.
        until(lambda: way.taken)
        stay = [started[role] for role in ("web_server", "telegram", "scheduler")]
        started["web_server"].listening()
        assert all(service.process.poll() is None for service in stay)

        leads.elsewhere()
        for service in stay:
            assert service.process.wait(5) == 1, service.role
            until(lambda: service.output().rstrip().endswith("ended: srv2 leads, not this server (srv1)."))  # its last words, read a moment later


def test_a_stop_ends_one_that_waits(place, tmp_path):
    service = place.start("scheduler", environment=Leads(tmp_path).environment)
    until(lambda: "Waiting for the lead. " in service.output())
    code, took = service.stop()
    assert code == 0 and took < 2


def test_what_restarts_the_others_waits_for_nothing(place, tmp_path):
    service = place.start("service_control", environment=Leads(tmp_path).environment)
    until(lambda: service.log or service.process.poll() is not None)
    assert "Waiting for the lead" not in service.output()
