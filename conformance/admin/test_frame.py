"""The console's frame: signing in, the doors, the system's pages, the files."""

import httpx
import pytest


def test_nobody_is_answered_before_signing_in(bench):
    for path in ("/api/signals", "/api/system/health", "/api/logs", "/api/audit", "/api/watchlist", "/api/session"):
        bench.get(path, status=401, headers={"Cookie": ""})
    bench.get("/api/healthz")
    bench.get("/api/nothing-here", status=404)


def test_the_pages_of_the_system(bench):
    bench.get("/api/session", near=("version",))
    bench.get("/api/signals")
    bench.get("/api/watchlist")
    bench.get("/api/logs")
    bench.get("/api/execution-timing")


@pytest.mark.parametrize("query", ("", "?lines=5", "?level=WARNING", "?q=failed", "?level=ERROR&q=no%20more&lines=1", "?level=NONE", "?lines=0", "?lines=x"))
def test_a_log(bench, query):
    for service in ("wata-trader-async", "wata-scheduler", "wata-api"):
        bench.get(f"/api/logs/{service}{query}", status=None)
    bench.get(f"/api/logs/wata-nothing{query}", status=None)


def test_what_is_not_as_a_route_takes_it(bench):
    bench.post("/api/client-errors", {"message": 3}, status=422)
    bench.post("/api/client-errors", status=422)
    bench.ask("POST", "/api/client-errors", content=b"{", headers={"Content-Type": "application/json"}, status=422)
    bench.ask("DELETE", "/api/signals", status=405)
    bench.get("/api/audit?limit=0", status=422)


def test_a_failure_of_a_page_is_written_in_the_log(bench):
    bench.post("/api/client-errors", {"source": "route", "message": "It broke\nhere", "path": "/positions", "stack": "at x\nat y"}, status=204)
    assert len(bench.same_log("It broke")) == 4


def test_another_page_changes_nothing(bench):
    bench.post("/api/client-errors", {"message": "x", "path": "/"}, headers={"Origin": "https://elsewhere.example"}, status=403)


def test_signing_out(bench):
    bench.ask("DELETE", "/api/session", status=204)
    bench.get("/api/session", status=401)
    bench.sign_in()
    bench.get("/api/session", near=("version",))


def test_a_wrong_password_and_what_the_trail_keeps_of_it(bench):
    for side in bench.sides:  # from an address of their own, not to lock the tests out
        with httpx.Client(base_url=side.service.url, headers={"Origin": side.service.url, "X-Forwarded-For": "192.0.2.7"}) as stranger:
            answers = [stranger.post("/api/session", json={"password": f"wrong {i}"}) for i in range(7)]
        assert [answer.status_code for answer in answers] == [401] * 5 + [429] * 2, side.name
    bench.get("/api/audit", own=("retry_after",))
    bench.same_messages("telegram_channel", 2)
