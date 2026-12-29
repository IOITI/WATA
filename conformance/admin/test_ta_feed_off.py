"""Without the Capital.com feed a rule has no bars to go live on, and there is none to choose among."""

from conformance.admin import ta
from conformance.admin.test_ta import Rules

SETTINGS = {"admin.backtests_enabled": False, "trade.config.capital_feed": {"enabled": False, "instruments": [{"epic": "US100", "label": "us100"}]}}
made = ta.files


def test_a_rule_does_not_go_live(bench):
    rules = Rules(bench)
    said = rules.switch("ready", "live", status=409, body={"force": True}).json()["detail"]
    assert "feed is off" in said, said
    assert rules.kept("ready")["mode"] == "shadow"
    bench.get("/api/ta/history?epic=US100&timeframe=1", status=404)
