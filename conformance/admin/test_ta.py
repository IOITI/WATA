"""
The Technical Analysis pages: the scripts and what is said of them, the signal rules and their switch to live, what the
TA engine raised and measured. Going live above all: each requirement refused in turn, then forced, and what is left.

Edge Watch's service is not in Go yet, so the backtests are off here and both say their paper trades are not judged.
"""

import datetime
import json
import os

import pytest

from conformance.admin import ta
from conformance.admin.world import NOW

SETTINGS = {
    "admin.backtests_enabled": False,
    "trade.config.capital_feed": {"enabled": True, "instruments": [{"epic": "US100", "label": "us100"}]},
    "trade.config.ta_engine": {"enabled": True, "history_days": 2, "restart_time": "22:00"},
}

OWN = ("id", "revision", "rule_id", "script_id", "created_at", "updated_at", "mode_changed_at", "run_changed_at", "mode_since", "at")


def made(place) -> None:
    ta.files(place)
    ta.feed(place)
    ta.measures(place)


def revision(side) -> str:
    return side.browser.get("/api/ta/rules").json()["revision"]


def rule(name: str, path: str = "") -> str:
    return "{" + name + "}" + path


class Rules:
    """The rules by their names: both sides have the same ids, those of the template."""

    def __init__(self, bench):
        self.bench = bench

    def __getitem__(self, name: str) -> str:
        return ta.rule_id(self.bench.python, name)

    def switch(self, name: str, mode: str, *, status: int = 200, body=None, **more):
        identity = self[name]
        return self.bench.ask(
            "POST", f"/api/ta/rules/{identity}/mode", status=status, own=OWN,
            each=lambda side: {"json": {"mode": mode, "revision": revision(side), **(body or {})}}, **more,
        )


@pytest.fixture
def rules(bench):
    return Rules(bench)


def audit(side) -> list[dict]:
    path = os.path.join(side.place.folder, "var", "log", "wata-admin", "audit.jsonl")
    if not os.path.exists(path):
        return []
    with open(path, encoding="utf-8") as file:
        return [{key: value for key, value in json.loads(line).items() if key not in ("at", "time")} for line in file]


def same_audit(bench) -> list[dict]:
    """What both wrote in the audit trail, the sign-in left out."""
    python, go = audit(bench.python), audit(bench.go)
    assert python == go
    return [entry for entry in python if entry["action"] != "login"]


def test_the_rules_listed(bench, rules):
    bench.get("/api/ta/rules")
    for name in ("ready", "second", "luxe", "own days"):
        bench.get(f"/api/ta/rules/{rules[name]}")
        bench.get(f"/api/ta/rules/{rules[name]}/history", own=OWN)
    for missing in ("000000000000", "nope", "a%20b"):
        bench.get(f"/api/ta/rules/{missing}", status=404)
        bench.get(f"/api/ta/rules/{missing}/history", status=404)
        bench.get(f"/api/ta/rules/{missing}/comparison?day={NOW.date()}", status=404)
        bench.get(f"/api/ta/rules/{missing}/rule-check", status=404)


def test_the_comparison(bench, rules):
    for query in (f"day={NOW.date()}", f"day={NOW.date()}&tolerance=1", f"day={NOW.date()}&tolerance=3600", "day=2020-01-01"):
        for name in ("ready", "second"):
            bench.get(f"/api/ta/rules/{rules[name]}/comparison?{query}")
    for query in ("", "day=x", f"day={NOW.date()}&tolerance=0", f"day={NOW.date()}&tolerance=3601"):
        bench.get(f"/api/ta/rules/{rules['ready']}/comparison?{query}", status=422)


def test_the_engines_signals(bench, rules):
    today, before = NOW.date(), NOW.date() - datetime.timedelta(days=1)
    for query in ("", f"?from={before}&to={today}", f"?from={today}", f"?rule={rules['ready']}", "?rule=000000000000", "?limit=3",
                  "?from=2020-01-01&to=2020-01-02"):
        bench.get(f"/api/ta/signals{query}")
    for query in ("?limit=0", "?limit=100000", "?from=x", "?rule=none"):
        bench.get(f"/api/ta/signals{query}", status=None)


def test_the_engine_monitor(bench, rules):
    near = ("age_seconds", "seconds", "uptime_seconds", "detail", "value", "from", "to", "start", "end", "since", "sentence")
    bench.get("/api/ta/engine", near=near, status=None)
    bench.get("/api/ta/monitor/now", near=near)
    for query in ("", "?hours=1", "?hours=24", "?days=7", "?days=2", f"?from={NOW.date()}&to={NOW.date()}",
                  f"?rule={rules['ready']}&hours=6", "?hours=6&bucket=300", "?from=2020-01-01&to=2020-01-02"):
        bench.get(f"/api/ta/monitor{query}", near=near, status=None)
    for query in ("?hours=0", "?days=0", "?days=400", "?hours=x", "?from=2026-01-02&to=2026-01-01"):
        bench.get(f"/api/ta/monitor{query}", near=near, status=None)


def test_the_history_counted(bench):
    for query in ("epic=US100&timeframe=1", "epic=US100&timeframe=5&side=ask", "epic=US100&timeframe=45S&days=2",
                  "epic=US100&ticks=60", "epic=US100&ticks=600&days=0", "epic=US100&ticks=60&days=30", "epic=US100&timeframe=1440"):
        bench.get(f"/api/ta/history?{query}")
    for query in ("epic=US500&timeframe=1", "epic=US100&timeframe=1&side=mid", "epic=US100", "epic=US100&timeframe=7S",
                  "epic=US100&ticks=0", "epic=US100&timeframe=1&days=31", "epic=a%20b&timeframe=1", "timeframe=1"):
        bench.get(f"/api/ta/history?{query}", status=None)


def test_a_day_of_a_rule(bench, rules):
    for day in (NOW.date(), NOW.date() - datetime.timedelta(days=1), NOW.date() - datetime.timedelta(days=2),
                NOW.date() - datetime.timedelta(days=60), NOW.date() + datetime.timedelta(days=3)):
        for name in ("ready", "second"):
            bench.get(f"/api/ta/rules/{rules[name]}/days/{day}/indicator", status=None)
    bench.get(f"/api/ta/rules/{rules['ready']}/days/x/indicator", status=422)


# ── going live: what holds it back, in the order it is read ──


def test_what_is_not_a_switch(bench, rules):
    identity = rules["ready"]
    for body in ({}, {"mode": "live"}, {"revision": "x"}, {"mode": "on", "revision": "x"}, {"mode": "live", "revision": "x" * 65},
                 {"mode": "live", "revision": "x", "proposal": "x" * 41}):
        bench.ask("POST", f"/api/ta/rules/{identity}/mode", status=422, json=body)
    bench.ask("POST", "/api/ta/rules/000000000000/mode", status=404, json={"mode": "live", "revision": "x"})
    bench.ask("POST", f"/api/ta/rules/{identity}/mode", status=None, json={"mode": "live", "revision": "x", "proposal": "bad"})
    bench.ask("POST", f"/api/ta/rules/{identity}/mode", status=None, json={"mode": "live", "revision": "x", "proposal": "a/b"})


@pytest.mark.parametrize("name", ["foreign", "elsewhere", "dax", "mute", "edited", "luxe", "failing", "young", "off", "ready"])
def test_each_requirement_refused(bench, rules, name):
    rules.switch(name, "live", status=409)
    rules.switch(name, "live", status=None, body={"licence_checked": True})


@pytest.mark.parametrize("name", ["foreign", "elsewhere", "dax", "mute", "edited", "luxe"])
def test_what_force_does_not_skip(bench, rules, name):
    rules.switch(name, "live", status=None, body={"force": True})
    assert bench.get(f"/api/ta/rules/{rules[name]}", own=OWN).json()["rule"]["mode"] == "shadow"
    bench.same_files("/app/var/lib/admin/ta", own=OWN)


def test_a_stale_revision(bench, rules):
    bench.ask("POST", f"/api/ta/rules/{rules['ready']}/mode", status=409, json={"mode": "live", "force": True, "revision": "0" * 64})
    bench.ask("POST", f"/api/ta/rules/{rules['ready']}/mode", status=409, json={"mode": "off", "revision": "0" * 64})
    assert not same_audit(bench)


def test_a_rule_goes_live_and_leaves(bench, rules):
    rules.switch("ready", "shadow")  # no change: nothing is recorded
    rules.switch("off", "shadow")
    rules.switch("off", "off")
    assert not same_audit(bench)
    rules.switch("ready", "live", body={"force": True})
    bench.same_messages("telegram_channel")
    rules.switch("ready", "live", body={"force": True})  # already live: nothing more
    rules.switch("second", "live", status=409, body={"force": True})  # one live rule an index
    bench.ask("DELETE", f"/api/ta/rules/{rules['ready']}?revision=x", status=409)
    identity = rules["ready"]
    bench.ask("DELETE", f"/api/ta/rules/{identity}", status=422)
    bench.ask("DELETE", f"/api/ta/rules/{identity}", status=409, each=lambda side: {"params": {"revision": revision(side)}})
    body = bench.get(f"/api/ta/rules/{identity}", own=OWN).json()["rule"]
    fields = {key: body[key] for key in ("asset", "side", "bars", "inputs", "alerts", "alert_calls", "confidence_plot", "indice")}
    fields["script"] = {"id": body["script"]["id"], "version": 1}
    for change in ({"name": "ready"}, {"name": "renamed é"}, {"name": "ready", "alerts": ta.ENTRY[:1]},
                   {"name": "ready", "bars": {"type": "time", "timeframe": "5"}, "history_days": 2}):
        bench.ask("PUT", f"/api/ta/rules/{identity}", own=OWN,
                  each=lambda side, change=change: {"json": {**fields, **change, "revision": revision(side)}})
    bench.same_messages("telegram_channel")
    rules.switch("ready", "shadow")
    bench.same_messages("telegram_channel")
    rules.switch("ready", "live", body={"force": True})
    rules.switch("ready", "off")
    bench.same_messages("telegram_channel", least=2)
    said = same_audit(bench)
    assert [entry for entry in said if "WITHOUT its readiness" in json.dumps(entry)]
    bench.get(f"/api/ta/rules/{identity}/history", own=OWN)
    bench.same_files("/app/var/lib/admin/ta", own=OWN)


def test_a_licence_is_ticked(bench, rules):
    rules.switch("luxe", "live", status=409, body={"force": True})
    rules.switch("luxe", "live", status=409, body={"licence_checked": True})
    rules.switch("luxe", "live", body={"force": True, "licence_checked": True})
    bench.same_messages("telegram_channel")
    assert "licence" in json.dumps(same_audit(bench)[-1])
    rules.switch("luxe", "shadow")
    bench.same_messages("telegram_channel")
    same_audit(bench)


def test_rules_made_and_removed(bench, rules):
    listed = bench.get("/api/ta/rules", own=OWN).json()
    script = next(one for one in listed["rules"] if one["name"] == "ready")["script"]["id"]
    fields = {**ta.FIELDS, "alerts": ta.ENTRY, "name": "new é", "script": {"id": script, "version": 1}}
    tried = []
    for change, status in (
        ({"name": "new é"}, 201), ({"name": "new é"}, 409), ({"name": ""}, 422), ({"name": "x" * 161}, 422), ({"name": "x" * 81}, 422), ({"mode": "live"}, 422),
        ({"mode": "off", "name": "off one"}, 201), ({"side": "mid"}, 422), ({"bars": {"type": "time", "timeframe": "7S"}}, 422),
        ({"bars": {"type": "range"}}, 422), ({"script": {"id": "000000000000", "version": 1}}, None),
        ({"script": {"id": script, "version": 9}}, None), ({"script": {"id": script, "version": 0}}, 422),
        ({"asset": {"provider": "nowhere", "key": "x"}}, 422), ({"indice": "us 100"}, None), ({"alerts": [{"title": "Exit", "action": "sell"}]}, 422),
        ({"history_days": 31}, 422), ({"confidence_plot": "Mid"}, None), ({"inputs": [{"id": "x", "value": 1}]}, 422),
        ({"inputs": [{"id": "in_0", "value": 1.5}]}, None), ({"inputs": [{"id": "in_0", "value": [1]}]}, 422),
    ):
        changed = {"name": f"new é {len(tried)}", **change}
        tried.append(changed)
        bench.ask("POST", "/api/ta/rules", status=status, own=OWN,
                  each=lambda side, changed=changed: {"json": {**fields, **changed, "revision": revision(side)}})
    bench.ask("POST", "/api/ta/rules", status=409, json={**fields, "revision": "0" * 64})
    bench.ask("POST", "/api/ta/rules", status=422, json={"name": "x"})
    for side in bench.sides:
        answer = side.browser.get("/api/ta/rules").json()
        identity = next(one["id"] for one in answer["rules"] if one["name"] == "off one")
        assert side.browser.delete(f"/api/ta/rules/{identity}", params={"revision": answer["revision"]}).status_code == 204
    bench.get("/api/ta/rules", own=OWN)
    bench.same_files("/app/var/lib/admin/ta", own=OWN)
    assert not [entry for entry in same_audit(bench) if "new é" in json.dumps(entry, ensure_ascii=False)]
