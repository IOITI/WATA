"""
What the AI agent is told of what its conversations are about, on both consoles: runs, a day of one, a script, a signal
rule, a position, a signal, a trading day, an incident, and what is reviewed before it is saved. Each side reads its own
world, the same as the other's, with its own tools; what it then sends to the Claude API is compared whole.

The day of a run is drawn by the runner, which needs Node 22 on the PATH.
"""

import datetime
import json

import pytest

from conformance.admin import compare, runs
from conformance.admin.test_agent_pages import NEAR, environment  # noqa: F401 (the bench's stand-in of the API)
from conformance.admin.test_backtests import CHART, LAST, PERIOD, WEEK, crosses, made, their_programs, told  # noqa: F401 (the bench's data)
from conformance.admin.world import NOW
from conformance.harness import until
from conformance.reference.console_runs import RULE

SETTINGS = {
    "admin.ai_agent.enabled": True, "admin.config_edit_enabled": True, "admin.actions_enabled": True, "admin.mcp.min_free_disk_gb": 1,
    "trade.config.capital_feed": {"enabled": True, "instruments": [{"epic": "US100", "label": "us100"}]},
}
CONVERSATIONS = "/api/agent/conversations"
# What a tool's answer dates by each side's own clock, or measures of its own machine; and a day's picture, which each draws
# with a library of its own.
DRAWN = ("file", "size", "id", "at", "revision", "made_at", "asked_at", "started_at", "finished_at", "checked_at", "seconds", "milliseconds", "age_seconds")


@pytest.fixture(scope="module", autouse=True)
def with_a_key(bench) -> None:
    bench.ask("PUT", "/api/credentials/anthropic.api", json={"parts": {"key": "sk-ant-of-the-tests-0123456789"}}, status=200)


def sent(bench, side) -> list[dict]:
    """The blocks of the side's last request to the API, a text that holds JSON read, a picture by its kind."""
    found = []
    for message in side.anthropic.messages()[-1].json["messages"]:
        for block in [{"type": "text", "text": message["content"]}] if isinstance(message["content"], str) else message["content"]:
            if block["type"] == "image":
                found.append({"picture": block["source"]["media_type"]})
            else:
                found += [_read(line) for line in bench._here(side, block["text"]).splitlines()]
    return found


def _read(line: str):
    try:
        return compare.read(line) if line[:1] in "{[" else line
    except ValueError:
        return line


def asked(bench, path: str, body=None, each=None, status: int = 201) -> list:
    """A conversation begun on both, waited for: the two pages of it the same, and what each sent to the API, which is given."""
    for side in bench.sides:
        answer = side.ask("POST", path, json=body or each(side))
        assert answer.status_code == status, f"{side.name} {path}: {answer.status_code} {answer.text}\n{side.service.output()[-3000:]}"
        side.own["asked"] = answer.json()["id"]
    for side in bench.sides:
        until(lambda: side.ask("GET", f"{CONVERSATIONS}/<asked>").json()["status"] not in ("queued", "running"), 90)
    python, go = (sent(bench, side) for side in bench.sides)
    different = compare.differences(python, go, near=NEAR, own=DRAWN)
    assert not different, f"{path} {str(body)[:200]}:\n  " + "\n  ".join(different[:30])
    assert bench.get(f"{CONVERSATIONS}/<asked>", near=NEAR, own=DRAWN).json()["status"] == "idle"
    return python


def about(bench, subject: dict, **more) -> str:
    return json.dumps(asked(bench, CONVERSATIONS, {"prompt": "Why?", "subject": subject, **more}), ensure_ascii=False)


def test_the_runs(bench, told):  # noqa: F811
    for name in ("idea", "journal", "sweep", "capped", "check", "damaged", "failed", "killed", "of the night"):
        assert name == "of the night" or told[name] in about(bench, {"kind": "run", "id": told[name]}), name


def test_a_day_of_a_run(bench, told):  # noqa: F811
    alive = {"capital": 1000, "trading_start_hour": 0, "trading_end_hour": 24, "max_signal_age_seconds": 3600, "turbo_min_price": 0.5, "min_confidence": 0, "max_trades_per_day": 0}
    source = crosses(told) if runs.runs_scripts() else {"kind": "journal"}
    runs.asked(bench, "made", runs.RUNS, {**PERIOD, "source": source, "indice": "us100", "chart": CHART, "baseline": {"repetitions": 0}, "changes": alive, "name": "Crosses, été"})
    assert runs.ended(bench, "made") == ["done"]
    days = [day["day"] for day in bench.python.ask("GET", f"{runs.RUNS}/<made>/days").json()["items"]]
    said = [about(bench, {"kind": "run", "id": "<made>", "day": day}) for day in days[:3]]
    assert any("Its losing trades" in one for one in said) and any('"picture"' in one for one in said), said[0][-1500:]


def test_a_script_and_a_rule(bench, told):  # noqa: F811
    assert "Crosses" in about(bench, {"kind": "script", "id": told["crosses"]})
    about(bench, {"kind": "script", "id": told["crosses"], "version": 1})
    about(bench, {"kind": "script", "id": "cccccccccccc"})
    assert RULE in about(bench, {"kind": "rule", "id": RULE})


def test_what_was_traded(bench):
    positions = bench.get("/api/positions?limit=40", own=DRAWN).json()["items"]
    for status in ("Open", "Closed"):
        position = next(one["position_id"] for one in positions if one["position_status"] == status)
        assert position in about(bench, {"kind": "position", "id": position})
    signals = bench.get(f"/api/journal?from={WEEK}&to={LAST}&limit=500").json()["items"]
    for outcome in ("executed", "refused"):
        signal = next(one for one in signals if one["outcome"] == outcome and one["received_timestamp"])
        about(bench, {"kind": "signal", "id": signal["signal_uuid"], "day": signal["received_timestamp"][:10]})
    for day in (WEEK, LAST, WEEK - datetime.timedelta(days=30), NOW.date()):
        about(bench, {"kind": "day", "id": day.isoformat()})


def test_an_incident(bench):
    for entry in ("saxo", "trader", "rabbitmq"):
        about(bench, {"kind": "incident", "id": entry, "at": f"{NOW - datetime.timedelta(minutes=50):%Y-%m-%d %H:%M}"})


def test_several_at_once(bench, told):  # noqa: F811
    attach = [{"kind": "run", "id": told["journal"]}, {"kind": "script", "id": told["crosses"]}, {"kind": "day", "id": LAST.isoformat()}]
    about(bench, {"kind": "rule", "id": RULE}, attach=attach)
    for refused in ([*attach, attach[0]], [*attach, *attach], [{"kind": "run", "id": "20200101-000000-abcdef"}], [{"kind": "briefing", "id": "2026-12-02"}]):
        bench.ask("POST", CONVERSATIONS, json={"prompt": "x", "attach": refused})


# ── reviewed before it is saved ──


def test_a_change_of_config(bench):
    def changed(side, *changes) -> dict:
        config = side.ask("GET", "/api/config").json()["config"]
        for change in changes:
            change(config)
        return {"config": config}

    def the_stop(config):
        next(rule for rule in config["trade"]["rules"] if rule["rule_type"] == "day_trading")["rule_config"]["percent_profit_wanted_per_days"] = 2.25
        config["trade"]["config"]["position_management"]["performance_thresholds"]["stoploss_percent"] = -9.5

    def a_level(config):
        config["logging"]["level"] = "DEBUG"

    def a_wrong_one(config):
        config["trade"]["config"]["position_management"] = 5

    path = "/api/agent/reviews/config"
    said = json.dumps(asked(bench, path, each=lambda side: changed(side, the_stop, a_level)), ensure_ascii=False)
    assert "stoploss_percent" in said, said[-2000:]
    asked(bench, path, each=lambda side: {**changed(side, a_level), "prompt": "Is it wise é?", "effort": "low"})
    bench.ask("POST", path, each=lambda side: {"json": changed(side)}, status=422)
    bench.ask("POST", path, each=lambda side: {"json": changed(side, a_wrong_one)}, status=422)
    bench.ask("POST", path, json={"config": {}}, status=422)
    bench.ask("POST", path, json={"config": 5}, status=422)


def test_a_change_of_a_rule(bench, told):  # noqa: F811
    listed = bench.get("/api/ta/rules", own=DRAWN).json()
    fields = {**CHART, "indice": "us100", "alerts": [{"title": "Enter Long", "action": "long"}], "name": "A new one é", "revision": listed["revision"],
              "script": {"id": told["crosses"], "version": 1}, "inputs": [{"id": "in_0", "var": "length", "title": "Length", "value": 4}]}
    path = "/api/agent/reviews/rule"
    bench.ask("POST", "/api/ta/rules", json=fields, status=201, own=DRAWN)
    asked(bench, path, {"fields": {**fields, "name": "Another é"}})
    rule = next(one for one in bench.get("/api/ta/rules", own=DRAWN).json()["rules"] if one["name"] == "A new one é")
    for side in bench.sides:
        side.own["rule"] = next(one["id"] for one in side.ask("GET", "/api/ta/rules").json()["rules"] if one["name"] == "A new one é")
    assert rule
    for change in ({"name": "Renamed"}, {"side": "ask", "history_days": 3}, {"inputs": [], "alerts": [{"title": "Out", "action": "close-position"}], "bars": {"type": "range", "ticks": 60}}):
        asked(bench, path, {"rule_id": "<rule>", "fields": {**fields, **change}, "prompt": "Better?"})
    bench.ask("POST", path, json={"rule_id": "<rule>", "fields": fields}, status=422)
    bench.ask("POST", path, json={"rule_id": "000000000000", "fields": fields}, status=404)
    for wrong in ({"script": {"id": "000000000000", "version": 1}}, {"script": {"id": told["crosses"], "version": 9}}, {"side": "neither"}, {"indice": "x" * 40}):
        bench.ask("POST", path, json={"fields": {**fields, **wrong}})


def test_a_draft(bench, told):  # noqa: F811
    source = bench.get(f"/api/ta/scripts/{told['crosses']}/versions/1", own=DRAWN).json()["source"]
    path, draft = "/api/agent/reviews/script", {"script_id": told["crosses"], "base_version": 1}
    said = json.dumps(asked(bench, path, {**draft, "source": source.replace("Enter Long", "Enter long é")}), ensure_ascii=False)
    assert "Enter long é" in said, said[-2000:]
    asked(bench, path, {**draft, "source": source, "prompt": "The same?"})
    asked(bench, path, {**draft, "source": "//@version=6\nindicator('x')\nplot(clos)\n"})
    asked(bench, path, {**draft, "source": source + "".join(f"// line {number}\n" for number in range(4000))})
    bench.ask("POST", path, json={**draft, "base_version": 9, "source": source})
    bench.ask("POST", path, json={**draft, "base_version": 0, "source": source}, status=422)
    bench.ask("POST", path, json={**draft, "script_id": "000000000000", "source": source}, status=404)
