"""
The Technical Analysis pages: the scripts and what is said of them, the signal rules and their switch to live, what the
TA engine raised and measured. Going live above all: each requirement refused in turn, then forced, and what is left.

The backtests are off here, so the rules' paper trades are not judged. test_evenings has them on.
"""

import datetime
import json

import pytest

from conformance.admin import ta
from conformance.admin.world import NOW

SETTINGS = {
    "admin.backtests_enabled": False,
    "trade.config.capital_feed": {"enabled": True, "instruments": [{"epic": "US100", "label": "us100"}]},
    "trade.config.ta_engine": {"enabled": True, "history_days": 2, "restart_time": "22:00"},
}

def made(place) -> None:
    ta.files(place)
    ta.feed(place)
    ta.measures(place)


def revision(bench) -> str:
    return bench.get("/api/ta/rules").json()["revision"]


class Rules:
    """The rules by their names: their ids are drawn as they are made."""

    def __init__(self, bench):
        self.bench = bench

    def __getitem__(self, name: str) -> str:
        return ta.rule_id(self.bench, name)

    def switch(self, name: str, mode: str, *, status: int | None = 200, body=None):
        return self.bench.post(f"/api/ta/rules/{self[name]}/mode", {"mode": mode, "revision": revision(self.bench), **(body or {})}, status=status)

    def kept(self, name: str) -> dict:
        """The rule as its page has it."""
        return self.bench.get(f"/api/ta/rules/{self[name]}").json()["rule"]


@pytest.fixture
def rules(bench):
    return Rules(bench)


def test_the_rules_listed(bench, rules):
    assert [one["name"] for one in bench.get("/api/ta/rules").json()["rules"]] == [name for name, _ in ta.RULES]
    for name in ("ready", "second", "luxe", "own days"):
        assert rules.kept(name)["name"] == name
        assert [event["kind"] for event in bench.get(f"/api/ta/rules/{rules[name]}/history").json()["events"]] == ["made"]
    for missing in ("000000000000", "nope", "a%20b"):
        bench.get(f"/api/ta/rules/{missing}", status=404)
        bench.get(f"/api/ta/rules/{missing}/history", status=404)
        bench.get(f"/api/ta/rules/{missing}/comparison?day={NOW.date()}", status=404)
        bench.get(f"/api/ta/rules/{missing}/rule-check", status=404)


def test_the_comparison(bench, rules):
    for query in (f"day={NOW.date()}", f"day={NOW.date()}&tolerance=1", f"day={NOW.date()}&tolerance=3600", "day=2020-01-01"):
        for name in ("ready", "second"):
            said = bench.get(f"/api/ta/rules/{rules[name]}/comparison?{query}").json()
            assert said["paired"] + said["only_wata"] + said["only_tradingview"] == len(said["rows"]), said
    for query in ("", "day=x", f"day={NOW.date()}&tolerance=0", f"day={NOW.date()}&tolerance=3601"):
        bench.get(f"/api/ta/rules/{rules['ready']}/comparison?{query}", status=422)


def test_the_engines_signals(bench, rules):
    today, before = NOW.date(), NOW.date() - datetime.timedelta(days=1)
    for query in (f"?from={before}&to={today}", f"?from={today}", f"?rule={rules['ready']}", "?rule=000000000000", "?limit=3", "?from=2020-01-01&to=2020-01-02"):
        bench.get(f"/api/ta/signals{query}")
    said = bench.get("/api/ta/signals").json()
    assert said["total"] == len(said["items"]) == bench.place.sql("SELECT count(*) AS n FROM ta_signal")[0]["n"] > 10
    for query in ("?limit=0", "?limit=100000", "?from=x", "?rule=none"):
        bench.get(f"/api/ta/signals{query}", status=422)


def test_the_engine_monitor(bench, rules):
    engine = bench.get("/api/ta/engine").json()
    assert engine["enabled"] and engine["engine"]["figures"]["memory_mb"] == 412.5 and engine["rules"][rules["failing"]]["state"] == "error", engine
    assert bench.get("/api/ta/monitor/now").json()["checks"]
    # A period of its own is brought within what is kept, the wrong way round too.
    for query in ("", "?hours=1", "?hours=24", "?days=7", "?days=2", f"?from={NOW.date()}&to={NOW.date()}", f"?rule={rules['ready']}&hours=6", "?hours=6&bucket=300",
                  "?from=2020-01-01&to=2020-01-02", "?days=0", "?days=400", "?from=2026-01-02&to=2026-01-01"):
        bench.get(f"/api/ta/monitor{query}")
    for query in ("?hours=0", "?hours=x"):
        bench.get(f"/api/ta/monitor{query}", status=422)


def test_the_history_counted(bench):
    for query in ("epic=US100&timeframe=1", "epic=US100&timeframe=5&side=ask", "epic=US100&timeframe=45S&days=2", "epic=US100&ticks=60&days=30", "epic=US100&timeframe=1440"):
        assert bench.get(f"/api/ta/history?{query}").json()["at_restart"] > 0
    # The engine's two days, a bar a minute: less the last hour, which the bars made up do not have, when it restarted in it.
    assert 2 * 24 * 60 - 61 <= bench.get("/api/ta/history?epic=US100&timeframe=1").json()["at_restart"] <= 2 * 24 * 60
    assert bench.get("/api/ta/history?epic=US100&ticks=600&days=0").json()["at_restart"] == 0
    for query in ("epic=US100&timeframe=1&side=mid", "epic=US100", "epic=US100&timeframe=7S", "epic=US100&ticks=0", "epic=US100&timeframe=1&days=31",
                  "epic=a%20b&timeframe=1", "timeframe=1"):
        bench.get(f"/api/ta/history?{query}", status=422)
    bench.get("/api/ta/history?epic=US500&timeframe=1", status=404)


def test_a_day_of_a_rule(bench, rules):
    """The bars and the script of a day the feed recorded; no day of a weekend, before the rule was made, nor without a bar."""
    for back, status in ((0, 200), (1, 200), (2, 200), (60, 422), (-3, 409)):
        day = NOW.date() - datetime.timedelta(days=back)
        for name in ("ready", "second"):
            answer = bench.get(f"/api/ta/rules/{rules[name]}/days/{day}/indicator", status=status if day.weekday() < 5 else 422)
            assert answer.status_code != 200 or answer.json()["bars"], (day, name)
    bench.get(f"/api/ta/rules/{rules['ready']}/days/x/indicator", status=422)


# ── going live: what holds it back, in the order it is read ──


def test_what_is_not_a_switch(bench, rules):
    path = f"/api/ta/rules/{rules['ready']}/mode"
    for body in ({}, {"mode": "live"}, {"revision": "x"}, {"mode": "on", "revision": "x"}, {"mode": "live", "revision": "x" * 65},
                 {"mode": "live", "revision": "x", "proposal": "x" * 41}, {"mode": "live", "revision": "x", "proposal": "bad"},
                 {"mode": "live", "revision": "x", "proposal": "a/b"}):
        bench.post(path, body, status=422)
    bench.post("/api/ta/rules/000000000000/mode", {"mode": "live", "revision": "x"}, status=404)


@pytest.mark.parametrize("name, why", (
    ("foreign", "not one of the allowed indices"), ("elsewhere", "does not record US500"), ("dax", "takes TradingView's signals"), ("mute", "Not ready"), ("edited", "Not ready"),
    ("failing", "Not ready"), ("young", "0 weekday(s) in shadow of 5"), ("off", "it is not in shadow"), ("ready", "Edge Watch is not running"),
))
def test_each_requirement_refused(bench, rules, name, why):
    said = rules.switch(name, "live", status=409).json()["detail"]
    assert why in said, said


@pytest.mark.parametrize("name, status, why", (
    ("foreign", 409, "not one of the allowed indices"), ("elsewhere", 409, "does not record US500"), ("dax", 409, "takes TradingView's signals"),
    ("mute", 422, "No alert of 'mute' becomes a signal"), ("edited", 422, "changed on disk since the rule was saved"), ("luxe", 409, "say you checked the terms"),
))
def test_what_force_does_not_skip(bench, rules, name, status, why):
    before = bench.files("/app/var/lib/admin/ta")
    said = rules.switch(name, "live", status=status, body={"force": True}).json()["detail"]
    assert why in said, said
    assert rules.kept(name)["mode"] == "shadow" and bench.files("/app/var/lib/admin/ta") == before


def test_a_stale_revision(bench, rules):
    for body in ({"mode": "live", "force": True, "revision": "0" * 64}, {"mode": "off", "revision": "0" * 64}):
        bench.post(f"/api/ta/rules/{rules['ready']}/mode", body, status=409)
    assert rules.kept("ready")["mode"] == "shadow" and not bench.audited()


def test_a_rule_goes_live_and_leaves(bench, rules):
    rules.switch("ready", "shadow")  # no change: nothing is recorded
    rules.switch("off", "shadow")
    rules.switch("off", "off")
    assert not bench.audited()
    bench.queues.taken("telegram_channel")
    rules.switch("ready", "live", body={"force": True})
    [said] = bench.said()
    assert "live WITHOUT its readiness" in said and "'ready'" in said, said
    rules.switch("ready", "live", body={"force": True})  # already live: nothing more
    said = rules.switch("second", "live", status=409, body={"force": True}).json()["detail"]
    assert "ready" in said, said  # one live rule an index
    path = f"/api/ta/rules/{rules['ready']}"
    bench.ask("DELETE", path, params={"revision": "x"}, status=409)
    bench.ask("DELETE", path, status=422)
    bench.ask("DELETE", path, status=409, params={"revision": revision(bench)})  # a live rule is not deleted
    body = rules.kept("ready")
    fields = {key: body[key] for key in ("asset", "side", "bars", "inputs", "alerts", "alert_calls", "confidence_plot", "indice")}
    fields["script"] = {"id": body["script"]["id"], "version": 1}
    for change in ({"name": "ready"}, {"name": "renamed é"}, {"name": "ready", "alerts": ta.ENTRY[:1]},
                   {"name": "ready", "bars": {"type": "time", "timeframe": "5"}, "history_days": 2}):
        bench.ask("PUT", path, json={**fields, **change, "revision": revision(bench)}, status=200)
    assert [one.partition("changed=")[2].partition("\n")[0] for one in bench.said(3)] == ["name", "name,alerts", "bars,alerts,history_days"]
    rules.switch("ready", "shadow")
    rules.switch("ready", "live", body={"force": True})
    rules.switch("ready", "off")
    told = ["no longer live (shadow)", "live WITHOUT its readiness (0 weekday(s) in shadow of 5", "no longer live (off)"]
    for said, what in zip(bench.said(3), told, strict=True):  # a change of what it runs began its week in shadow again
        assert what in said, said
    kept = [line["action"] for line in bench.audited()]
    assert len(kept) == 7 and all(what in line for what, line in zip(told, kept[-3:], strict=True)), kept
    assert [event["kind"] for event in bench.get(f"{path}/history").json()["events"]] == [
        "left_live", "live", "left_live", "changed", "changed_live", "changed_live", "live", "made"]
    assert rules.kept("ready")["mode"] == "off"


def test_a_licence_is_ticked(bench, rules):
    rules.switch("luxe", "live", status=409, body={"force": True})
    rules.switch("luxe", "live", status=409, body={"licence_checked": True})
    rules.switch("luxe", "live", body={"force": True, "licence_checked": True})
    [said] = bench.said()
    checked = "the licence of its script (CC BY-NC-SA 4.0) checked by the operator"
    assert checked in said and checked in bench.audited()[-1]["action"], said
    rules.switch("luxe", "shadow")
    assert "no longer live (shadow)" in bench.said()[0]


def test_rules_made_and_removed(bench, rules):
    script = rules.kept("ready")["script"]["id"]
    fields = {**ta.FIELDS, "alerts": ta.ENTRY, "name": "new é", "script": {"id": script, "version": 1}}
    before = [one["name"] for one in bench.get("/api/ta/rules").json()["rules"]]
    made = []
    for number, (change, status) in enumerate((
        ({"name": "new é"}, 201), ({"name": "new é"}, 409), ({"name": ""}, 422), ({"name": "x" * 161}, 422), ({"name": "x" * 81}, 422), ({"mode": "live"}, 422),
        ({"mode": "off", "name": "off one"}, 201), ({"side": "mid"}, 422), ({"bars": {"type": "time", "timeframe": "7S"}}, 422),
        ({"bars": {"type": "range"}}, 422), ({"script": {"id": "000000000000", "version": 1}}, 422),
        ({"script": {"id": script, "version": 9}}, 422), ({"script": {"id": script, "version": 0}}, 422),
        ({"asset": {"provider": "nowhere", "key": "x"}}, 422), ({"indice": "us 100"}, 422), ({"alerts": [{"title": "Exit", "action": "sell"}]}, 422),
        ({"history_days": 31}, 422), ({"confidence_plot": "Mid"}, 201), ({"inputs": [{"id": "x", "value": 1}]}, 422),
        ({"inputs": [{"id": "in_0", "value": 1.5}]}, 201), ({"inputs": [{"id": "in_0", "value": [1]}]}, 422),
    )):
        changed = {"name": f"new é {number}", **change}
        bench.post("/api/ta/rules", {**fields, **changed, "revision": revision(bench)}, status=status)
        made += [changed["name"]] if status == 201 else []
    bench.post("/api/ta/rules", {**fields, "revision": "0" * 64}, status=409)
    bench.post("/api/ta/rules", {"name": "x"}, status=422)
    listed = bench.get("/api/ta/rules").json()
    assert [one["name"] for one in listed["rules"]] == before + made
    bench.ask("DELETE", f"/api/ta/rules/{rules['off one']}", params={"revision": listed["revision"]}, status=204)
    assert [one["name"] for one in bench.get("/api/ta/rules").json()["rules"]] == [name for name in before + made if name != "off one"]
    assert not [entry for entry in bench.audited() if "new é" in json.dumps(entry, ensure_ascii=False)]  # none of them is live
