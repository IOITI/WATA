"""What the operator does to WATA from the pages: a signal, a pause, a position closed, the day's report asked."""

import pytest

from conformance.admin.trades import Trades

SETTINGS = {"admin.actions_enabled": True}
STATE = "SELECT key FROM trade_risk_state WHERE key LIKE 'entries_%' ORDER BY key"


def made(place) -> None:
    Trades().put(place)


@pytest.mark.parametrize("body, status", (
    ({"action": "long", "indice": "us100"}, 200), ({"action": "short", "indice": "us100", "confidence": 1.5}, 200), ({"action": "close-position"}, 200),
    ({"action": "long"}, 422), ({"action": "long", "indice": "dax"}, 200), ({"action": "long", "indice": "none"}, 422), ({"action": "buy", "indice": "us100"}, 422), ({}, 422),
    ({"action": "long", "indice": "us100", "confidence": 3}, 422),
))
def test_a_signal(bench, body, status):
    before = len(bench.web_server.of("signal"))
    bench.post("/api/actions/signal", body, status=status)
    sent = [one.json for one in bench.web_server.of("signal")[before:]]
    assert len(sent) == (status == 200), sent
    for one in sent:  # what the web server is told: what was asked, and when
        assert one["action"] == body["action"] and one["indice"] == body.get("indice", "n/a"), one
        assert one.get("confidence") == body.get("confidence") and one["alert_timestamp"] and one["signal_timestamp"], one


def test_entries_paused_and_resumed(bench):
    for path, kept in (("pause-entries", "entries_paused_since"), ("resume-entries", "entries_resumed_at")):
        for _ in range(2):  # a second time changes nothing
            bench.post(f"/api/actions/{path}", {})
            assert [row["key"] for row in bench.place.sql(STATE)] == [kept]
            assert bool(bench.get("/api/overview").json()["entries_paused_since"]) == (path == "pause-entries")
    said = [line["action"] for line in bench.get("/api/audit").json()["items"]]
    assert "new entries paused" in said and "new entries resumed" in said, said


def test_a_position_closed(bench):
    bench.queues.taken("trading-ops")
    held = [one["position_id"] for one in bench.get("/api/positions?status=open").json()["items"]]
    bench.post("/api/actions/close-position", {"position_id": held[0]}, status=202)
    [asked] = bench.messages("trading-ops")
    assert asked["position_id"] == held[0] and asked["requested_at"], asked
    for body, status in (({"position_id": "none"}, 404), ({}, 422), ({"position_id": ""}, 422), ({"position_id": held[0], "proposal": "x"}, 422)):
        bench.post("/api/actions/close-position", body, status=status)
    assert not bench.queues.taken("trading-ops")


def test_the_report_of_the_day(bench):
    bench.post("/api/actions/daily-stats", {}, status=202)
    [asked] = bench.messages("trading-ops")
    assert asked["action"] == "daily_stats", asked
    assert bench.get("/api/audit").json()["items"][0]["action"] == "daily stats requested"
