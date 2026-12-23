"""What the operator does to WATA from the pages: a signal, a pause, a position closed, the day's report asked."""

import pytest

from conformance.admin.trades import Trades

SETTINGS = {"admin.actions_enabled": True}
STATE = "SELECT key, value_time IS NULL AS none FROM trade_risk_state ORDER BY key"


def made(place) -> None:
    Trades().put(place)


@pytest.mark.parametrize("body, status", (
    ({"action": "long", "indice": "us100"}, 200), ({"action": "short", "indice": "us100", "confidence": 1.5}, 200), ({"action": "close-position"}, 200),
    ({"action": "long"}, 422), ({"action": "long", "indice": "dax"}, 200), ({"action": "long", "indice": "none"}, 422), ({"action": "buy", "indice": "us100"}, 422), ({}, 422),
    ({"action": "long", "indice": "us100", "confidence": 3}, 422),
))
def test_a_signal(bench, body, status):
    bench.ask("POST", "/api/actions/signal", json=body, status=None if status == 200 else status)
    python, go = ([one.json for one in side.web_server.asked if one.method == "POST"] for side in bench.sides)
    assert len(python) == len(go)
    for one, other in zip(python, go, strict=True):
        assert {**one, "alert_timestamp": 0, "signal_timestamp": 0} == {**other, "alert_timestamp": 0, "signal_timestamp": 0}


def test_entries_paused_and_resumed(bench):
    for path in ("pause-entries", "pause-entries", "resume-entries", "resume-entries"):
        bench.ask("POST", f"/api/actions/{path}", json={}, status=200, own=("paused_since", "entries_paused_since", "since"))
        bench.same_rows(STATE)
    bench.get("/api/audit")


def test_a_position_closed(bench):
    held = [one["position_id"] for one in bench.get("/api/positions?status=open").json()["items"]]
    bench.post("/api/actions/close-position", {"position_id": held[0]}, status=202)
    bench.same_messages("trading-ops", own=("requested_at",))
    for body in ({"position_id": "none"}, {}, {"position_id": ""}, {"position_id": held[0], "proposal": "x"}):
        bench.ask("POST", "/api/actions/close-position", json=body)


def test_the_report_of_the_day(bench):
    bench.post("/api/actions/daily-stats", {}, status=202)
    bench.same_messages("trading-ops", own=("requested_at",))
    bench.get("/api/audit")
