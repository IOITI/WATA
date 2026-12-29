"""The console's frame: signing in, the doors, the system's pages, the files."""

import httpx
import pytest


def test_nobody_is_answered_before_signing_in(bench):
    for path in ("/api/signals", "/api/system/health", "/api/logs", "/api/audit", "/api/watchlist", "/api/session"):
        bench.get(path, status=401, headers={"Cookie": ""})
    bench.get("/api/healthz")
    bench.get("/api/nothing-here", status=404)


def test_the_pages_of_the_system(bench):
    bench.get("/api/session")
    bench.get("/api/signals")
    bench.get("/api/watchlist")
    bench.get("/api/logs")
    bench.get("/api/execution-timing")


@pytest.mark.parametrize("query, status", (
    ("", 200), ("?lines=5", 200), ("?level=WARNING", 200), ("?q=failed", 200), ("?level=ERROR&q=no%20more&lines=1", 200), ("?level=NONE", 422), ("?lines=0", 422), ("?lines=x", 422),
))
def test_a_log(bench, query, status):
    for service in ("wata-trader-async", "wata-scheduler", "wata-api"):
        bench.get(f"/api/logs/{service}{query}", status=status)
    bench.get(f"/api/logs/wata-nothing{query}", status=404 if status == 200 else status)


def test_what_a_log_says(bench):
    said = bench.get("/api/logs/wata-trader-async?level=ERROR&q=no%20more&lines=1").json()
    assert "It failed" in str(said) and "Trader startup complete" not in str(said), said


def test_what_is_not_as_a_route_takes_it(bench):
    bench.post("/api/client-errors", {"message": 3}, status=422)
    bench.post("/api/client-errors", status=422)
    bench.ask("POST", "/api/client-errors", content=b"{", headers={"Content-Type": "application/json"}, status=422)
    bench.ask("DELETE", "/api/signals", status=405)
    bench.get("/api/audit?limit=0", status=422)


def test_a_failure_of_a_page_is_written_in_the_log(bench):
    bench.post("/api/client-errors", {"source": "route", "message": "It broke\nhere", "path": "/positions", "stack": "at x\nat y"}, status=204)
    assert len(bench.log_lines("It broke")) == 4


def test_another_page_changes_nothing(bench):
    bench.post("/api/client-errors", {"message": "x", "path": "/"}, headers={"Origin": "https://elsewhere.example"}, status=403)


def test_signing_out(bench):
    bench.ask("DELETE", "/api/session", status=204)
    bench.get("/api/session", status=401)
    bench.sign_in()
    bench.get("/api/session")


def test_a_wrong_password_and_what_the_trail_keeps_of_it(bench):
    # From an address of its own, not to lock the tests out.
    with httpx.Client(base_url=bench.service.url, headers={"Origin": bench.service.url, "X-Forwarded-For": "192.0.2.7"}) as stranger:
        answers = [stranger.post("/api/session", json={"password": f"wrong {i}"}) for i in range(7)]
    assert [answer.status_code for answer in answers] == [401] * 5 + [429] * 2
    [locked] = [line for line in bench.get("/api/audit").json()["items"] if line["ip"] == "192.0.2.7"]
    assert locked["action"] == "login locked", locked
    assert "192.0.2.7" in bench.said(2)[-1]
