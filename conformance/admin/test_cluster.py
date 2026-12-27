"""
The console on one of several servers: the Cluster page of the one that leads, what it asks of the agent, and what a server
that waits answers. Since v1.3.0, in the Go alone: there is no Python console to set it beside.
"""

import os
import types

import httpx
import pytest

from conformance.admin import world
from conformance.admin.bench import Side
from conformance.admin.trades import Trades
from conformance.conftest import needed
from conformance.fakes.cluster import KEYS, Agent
from conformance.fakes.leads import Leads
from conformance.fakes.scripted import Answer, Scripted
from conformance.harness import Runtime, until

PAGE = "/api/system/cluster"


def whole(side) -> bool:
    """The console of the server that leads answers at its own address."""
    try:
        return "begins." in side.service.log and httpx.get(f"{side.service.url}/api/healthz").status_code == 200
    except httpx.HTTPError:
        return False


@pytest.fixture(scope="module")
def console(programs, tmp_path_factory):
    """Starts a console beside an agent."""
    sides = []

    def started(agent: dict, **more) -> Side:
        tests = types.SimpleNamespace(environment=lambda side: {**agent, **more})
        side = Side(Runtime("go", programs), str(tmp_path_factory.mktemp("cluster")), needed("WATA_TEST_POSTGRES_DSN"), tests)
        sides.append(side)
        side.sign_in()
        return side

    yield started
    for side in sides:
        side.close()


@pytest.fixture(scope="module")
def leads(console):
    agent = Agent("coming")
    with agent() as environment:
        yield agent, console(environment)


def test_the_page_says_what_the_agent_does_and_what_it_comes_to(leads):
    _, side = leads
    said = side.ask("GET", PAGE).json()
    assert said["available"] and said["state"]["leader"] == "srv1" and said["state"]["coming"]["key"] == KEYS["srv3"]
    assert said["judged"]["title"] == "srv1 leads. srv2 is ready to take over." and not said["judged"]["trouble"]
    [srv2] = said["judged"]["servers"]
    assert srv2["able"] and {check["state"] for check in srv2["checks"]} == {"pass"}
    [health] = [one for one in side.ask("GET", "/api/system/health").json()["services"] if one["id"] == "cluster"]
    assert health["status"] == "ok"


def test_what_the_operator_asks_goes_to_the_agent_and_into_the_audit_trail(leads):
    agent, side = leads
    agent.asked.clear()
    Trades().put(side.place)  # one is open
    held = side.ask("POST", f"{PAGE}/lead", json={"to": "srv2", "force": False})
    assert held.status_code == 409 and "osition" in held.json()["detail"], held.text
    code = side.ask("POST", f"{PAGE}/invite").json()["code"]
    for order, body in (("takeover", {"on": False}), ("turn-away", None), ("let-in", {"name": "srv3", "key": KEYS["srv3"]}), ("remove", {"name": "srv3"}),
                        ("start", {"force": True}), ("lead", {"to": "srv2", "force": True})):
        answer = side.ask("POST", f"{PAGE}/{order}", json=body)
        assert answer.status_code == 200, f"{order}: {answer.text}"
    assert [order for order, _ in agent.asked] == ["/invite", "/hold", "/turn-away", "/let-in", "/remove", "/start", "/give"]
    assert dict(agent.asked)["/start"] == {"on": True}
    trail = side.ask("GET", "/api/audit?limit=20").text
    assert "srv3" in trail and code not in trail
    assert "end the invitation into the cluster" in trail and "go on with setting up the cluster ANYWAY" in trail


def test_what_is_refused(leads):
    agent, side = leads
    assert side.ask("GET", PAGE, headers={"Cookie": ""}).status_code == 401
    assert side.ask("POST", f"{PAGE}/invite", headers={"Origin": "http://elsewhere"}).status_code == 403
    assert side.ask("POST", f"{PAGE}/remove", json={}).status_code == 422
    agent.refuses = "This server does not lead: srv2 does."
    try:
        refused = side.ask("POST", f"{PAGE}/invite")
    finally:
        agent.refuses = None
    assert (refused.status_code, refused.json()["detail"]) == (409, "This server does not lead: srv2 does.")


def test_the_buckets_secret_goes_to_the_agent_alone(console):
    agent = Agent("alone")
    with agent() as environment:
        side = console(environment)
        assert side.ask("GET", PAGE).json()["state"]["alone"]
        wanted = {"name": "srv1", "address": "192.0.2.1", "vote_by": "bucket", "endpoint": "https://bucket.example.com", "region": "auto", "bucket": "wata", "folder": "",
                  "key_id": "an-id", "secret_key": "not-for-anyone-to-read"}
        answer = side.ask("POST", f"{PAGE}/create", json=wanted)
        assert answer.status_code == 200, answer.text
        [(order, body)] = agent.asked
        assert order == "/create" and body["secret_key"] == wanted["secret_key"]
        assert wanted["secret_key"] not in side.service.log + side.service.output() + side.ask("GET", "/api/audit?limit=20").text


def test_a_server_that_waits_shows_the_cluster_alone_then_the_leaders_pages_then_its_own(console, tmp_path):
    agent, lead = Agent("no-leader", server="srv2"), Leads(tmp_path)
    with agent() as environment:
        side = console(environment, **lead.environment)
        session = side.ask("GET", "/api/session").json()
        assert session["standby"] and session["authenticated"]
        assert side.ask("GET", PAGE).json()["judged"]["title"] == "srv1 does not answer."
        assert side.ask("GET", "/api/positions").status_code == 404  # nothing is read here: no database, no copy of the pages
        assert side.ask("POST", f"{PAGE}/lead", json={"to": "srv2", "force": True}).status_code == 200
        assert [order for order, _ in agent.asked] == ["/lead"]

        # The one that leads is there: whatever is asked here is asked there, from the address that this server saw.
        def leaders(request):
            return Answer(200, {"path": request.path, "from": request.headers.get("x-forwarded-for")})

        with Scripted(leaders, socket_path=os.path.join(environment["WATA_CLUSTER_SOCKETS"], "agent", "leader.sock")):
            until(lambda: side.ask("GET", "/api/positions").status_code == 200)
            assert side.ask("GET", "/api/positions?status=open").json() == {"path": "/api/positions?status=open", "from": "127.0.0.1"}

        # It leads: the console is whole, and what another server leads here is known by the address that that one saw.
        lead.here()
        until(lambda: whole(side))
        side.browse()
        side.sign_in()
        assert "standby" not in side.ask("GET", "/api/session").json() and side.ask("GET", "/api/positions").status_code == 200
        with httpx.Client(transport=httpx.HTTPTransport(uds=os.path.join(environment["WATA_CLUSTER_SOCKETS"], "own", "admin.sock")), base_url="http://srv1") as other:
            assert other.get("/api/healthz").status_code == 200
            wrong = other.post("/api/session", json={"password": "not this one"}, headers={"Origin": "http://srv1", "X-Forwarded-For": "198.51.100.7"})
            assert wrong.status_code == 401
        assert "198.51.100.7" in side.service.log
