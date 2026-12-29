"""
The console on one of several servers: the Cluster page of the one that leads, what it asks of the agent, and what a server
that waits answers.
"""

import os
import types

import httpx
import pytest

from conformance.admin.bench import Bench
from conformance.admin.trades import Trades
from conformance.conftest import needed
from conformance.fakes.cluster import KEYS, Agent
from conformance.fakes.leads import Leads
from conformance.fakes.scripted import Answer, Scripted
from conformance.harness import until

PAGE = "/api/system/cluster"


def whole(bench) -> bool:
    """The console of the server that leads answers at its own address."""
    try:
        return "begins." in bench.service.log and httpx.get(f"{bench.service.url}/api/healthz").status_code == 200
    except httpx.HTTPError:
        return False


@pytest.fixture(scope="module")
def console(programs, tmp_path_factory):
    """Starts a console beside an agent."""
    benches = []

    def started(agent: dict, **more) -> Bench:
        tests = types.SimpleNamespace(environment=lambda bench: {**agent, **more})
        bench = Bench(str(tmp_path_factory.mktemp("cluster")), needed("WATA_TEST_POSTGRES_DSN"), programs, tests)
        benches.append(bench)
        bench.sign_in()
        return bench

    yield started
    for bench in benches:
        bench.close()


@pytest.fixture(scope="module")
def leads(console):
    agent = Agent("coming")
    with agent() as environment:
        yield agent, console(environment)


def test_the_page_says_what_the_agent_does_and_what_it_comes_to(leads):
    _, bench = leads
    said = bench.ask("GET", PAGE).json()
    assert said["available"] and said["state"]["leader"] == "srv1" and said["state"]["coming"]["key"] == KEYS["srv3"]
    assert said["judged"]["title"] == "srv1 leads. srv2 is ready to take over." and not said["judged"]["trouble"]
    [srv2] = said["judged"]["servers"]
    assert srv2["able"] and {check["state"] for check in srv2["checks"]} == {"pass"}
    [health] = [one for one in bench.ask("GET", "/api/system/health").json()["services"] if one["id"] == "cluster"]
    assert health["status"] == "ok"


def test_what_the_operator_asks_goes_to_the_agent_and_into_the_audit_trail(leads):
    agent, bench = leads
    agent.asked.clear()
    Trades().put(bench.place)  # one is open
    held = bench.ask("POST", f"{PAGE}/lead", json={"to": "srv2", "force": False})
    assert held.status_code == 409 and "osition" in held.json()["detail"], held.text
    code = bench.ask("POST", f"{PAGE}/invite").json()["code"]
    for order, body in (("takeover", {"on": False}), ("turn-away", None), ("let-in", {"name": "srv3", "key": KEYS["srv3"]}), ("remove", {"name": "srv3"}),
                        ("start", {"force": True}), ("lead", {"to": "srv2", "force": True})):
        answer = bench.ask("POST", f"{PAGE}/{order}", json=body)
        assert answer.status_code == 200, f"{order}: {answer.text}"
    assert [order for order, _ in agent.asked] == ["/invite", "/hold", "/turn-away", "/let-in", "/remove", "/start", "/give"]
    assert dict(agent.asked)["/start"] == {"on": True}
    trail = bench.ask("GET", "/api/audit?limit=20").text
    assert "srv3" in trail and code not in trail
    assert "end the invitation into the cluster" in trail and "go on with setting up the cluster ANYWAY" in trail


def test_what_is_refused(leads):
    agent, bench = leads
    assert bench.ask("GET", PAGE, headers={"Cookie": ""}).status_code == 401
    assert bench.ask("POST", f"{PAGE}/invite", headers={"Origin": "http://elsewhere"}).status_code == 403
    assert bench.ask("POST", f"{PAGE}/remove", json={}).status_code == 422
    agent.refuses = "This server does not lead: srv2 does."
    try:
        refused = bench.ask("POST", f"{PAGE}/invite")
    finally:
        agent.refuses = None
    assert (refused.status_code, refused.json()["detail"]) == (409, "This server does not lead: srv2 does.")


def test_the_buckets_secret_goes_to_the_agent_alone(console):
    agent = Agent("alone")
    with agent() as environment:
        bench = console(environment)
        assert bench.ask("GET", PAGE).json()["state"]["alone"]
        wanted = {"name": "srv1", "address": "192.0.2.1", "vote_by": "bucket", "endpoint": "https://bucket.example.com", "region": "auto", "bucket": "wata", "folder": "",
                  "key_id": "an-id", "secret_key": "not-for-anyone-to-read"}
        answer = bench.ask("POST", f"{PAGE}/create", json=wanted)
        assert answer.status_code == 200, answer.text
        [(order, body)] = agent.asked
        assert order == "/create" and body["secret_key"] == wanted["secret_key"]
        assert wanted["secret_key"] not in bench.service.log + bench.service.output() + bench.ask("GET", "/api/audit?limit=20").text


def test_a_server_that_waits_shows_the_cluster_alone_then_the_leaders_pages_then_its_own(console, tmp_path):
    agent, lead = Agent("no-leader", server="srv2"), Leads(tmp_path)
    with agent() as environment:
        bench = console(environment, **lead.environment)
        session = bench.ask("GET", "/api/session").json()
        assert session["standby"] and session["authenticated"]
        assert bench.ask("GET", PAGE).json()["judged"]["title"] == "srv1 does not answer."
        assert bench.ask("GET", "/api/positions").status_code == 404  # nothing is read here: no database, no copy of the pages
        assert bench.ask("POST", f"{PAGE}/lead", json={"to": "srv2", "force": True}).status_code == 200
        assert [order for order, _ in agent.asked] == ["/lead"]

        # The one that leads is there: whatever is asked here is asked there, from the address that this server saw.
        def leaders(request):
            return Answer(200, {"path": request.path, "from": request.headers.get("x-forwarded-for")})

        with Scripted(leaders, socket_path=os.path.join(environment["WATA_CLUSTER_SOCKETS"], "agent", "leader.sock")):
            until(lambda: bench.browser.get("/api/positions").status_code == 200)
            assert bench.browser.get("/api/positions?status=open").json() == {"path": "/api/positions?status=open", "from": "127.0.0.1"}

        # It leads: the console is whole, and what another server leads here is known by the address that that one saw.
        lead.here()
        until(lambda: whole(bench))
        bench.browse()
        bench.sign_in()
        assert "standby" not in bench.ask("GET", "/api/session").json() and bench.ask("GET", "/api/positions").status_code == 200
        with httpx.Client(transport=httpx.HTTPTransport(uds=os.path.join(environment["WATA_CLUSTER_SOCKETS"], "own", "admin.sock")), base_url="http://srv1") as other:
            assert other.get("/api/healthz").status_code == 200
            wrong = other.post("/api/session", json={"password": "not this one"}, headers={"Origin": "http://srv1", "X-Forwarded-For": "198.51.100.7"})
            assert wrong.status_code == 401
        assert "198.51.100.7" in bench.service.log
