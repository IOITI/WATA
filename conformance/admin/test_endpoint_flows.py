"""
Claude's loop on a WATA with prices recorded: a script saved and studied, an experiment, a shadow rule, a backtest, the
memory and the day map. Then what was written of its calls, and the gate in front of it all.
"""

import datetime
import json

import httpx
import pytest

from conformance.admin import test_data
from conformance.admin.test_endpoint import ALERTS, SCRIPT, answered, call, rpc, tokens  # noqa: F401 (the fixture)
from conformance.admin.world import NOW

# The disk of the machine that tests may be nearly full.
SETTINGS = {"admin.mcp_enabled": True, "admin.mcp.shadow_rules": True, "admin.mcp.min_free_disk_gb": 1}

DAY, BEFORE = test_data.DAY.isoformat(), test_data.BEFORE.isoformat()
YESTERDAY = (NOW - datetime.timedelta(days=1)).date().isoformat()


def made(place) -> None:
    test_data.made(place)
    end = (NOW - datetime.timedelta(hours=1)).replace(second=0)
    start = end - datetime.timedelta(days=4)
    place.sql("""
        INSERT INTO capital_bar_10s (ts, instrument_id, bid_open, bid_high, bid_low, bid_close, ask_open, ask_high, ask_low, ask_close, updates)
        SELECT $1::timestamptz + n * interval '10 seconds', 1, round(b::numeric, 1), round((b + 1.2)::numeric, 1),
               round((b - 1.4)::numeric, 1), round((b + 0.3)::numeric, 1), round((b + 1.8)::numeric, 1), round((b + 3)::numeric, 1),
               round((b + 0.4)::numeric, 1), round((b + 2.1)::numeric, 1), n % 5
        FROM (SELECT n, 20000 + 60 * sin(n / 213.0) + 9 * sin(n / 17.0) AS b
              FROM generate_series(0, (extract(epoch FROM $2::timestamptz - $1::timestamptz)::int / 10) - 1) AS n) made""", start, end)
    place.sql("UPDATE capital_instrument SET last_seen_at = $1", end)


def test_a_script_is_studied_and_kept(bench):
    call(bench, "pine_save", {"source": SCRIPT, "name": "Cross"}, takes="script")
    call(bench, "pine_save", {"source": SCRIPT, "name": "Cross"}, refused=True)
    assert [(one["id"], one["version"], one["made_by"]) for one in call(bench, "pine_list", {})["items"]] == [(bench.own["script"], 1, "claude")]
    assert call(bench, "pine_get", {"script_id": "<script>"})["source"] == SCRIPT
    on = {"asset": "capital/US100", "start_day": DAY, "script_id": "<script>"}
    ran = call(bench, "pine_run", on)
    of_the_day = [row for row in test_data.kept(bench.place, "capital/US100") if row[0] >= test_data.moment(test_data.DAY, 0).timestamp()]
    assert ran["ok"] and ran["plots"]["Fast"]["bars"] == ran["bars"] == len(test_data.together(of_the_day, 60)), ran
    assert call(bench, "pine_run", {**on, "bars": "R60", "max_alerts": 3})["ok"]
    raised = call(bench, "pine_signals", {**on, "alerts": ALERTS})
    ways = [one["action"] for one in raised["signals"]]
    assert raised["signals_by_action"] == {"long": ways.count("long"), "short": ways.count("short")} and len(ways) > 40, raised
    assert all(one != other for one, other in zip(ways, ways[1:])), ways  # two averages cross one way, then the other
    # Beside what TradingView sent that day: another strategy's, none of them at the same moment.
    compared = call(bench, "pine_compare", {**on, "alerts": ALERTS, "rows": 5})
    [sent] = bench.place.sql("""SELECT count(signal_timestamp) AS signals FROM signal_journal WHERE indice = 'us100' AND (decided_at AT TIME ZONE 'Europe/Paris')::date = $1
                                AND signal_uuid NOT IN (SELECT signal_uuid FROM ta_signal WHERE signal_uuid IS NOT NULL)""", test_data.DAY)
    assert (compared["paired"], compared["only_script"], compared["only_tradingview"], len(compared["rows"])) == (0, len(ways), sent["signals"], 5) and sent["signals"], compared
    seen = answered(bench, "chart_view", {"day": DAY, "asset": "capital/US100", "script_id": "<script>"})
    assert [block["type"] for block in seen["content"]] == ["text", "image"] and json.loads(seen["content"][0]["text"])["view"]["bars_shown"] == ran["bars"]
    assert call(bench, "pine_rule_check", {"script_id": "<script>"})["verdict"] == "ready"
    # A second version, the first still read; the list narrowed; one script or a source, never both nor neither.
    call(bench, "pine_save", {"source": SCRIPT + "// two\n", "script_id": "<script>"})
    assert call(bench, "pine_get", {"script_id": "<script>", "version": 1})["source"] == SCRIPT
    assert call(bench, "pine_get", {"script_id": "<script>"})["version"] == 2
    assert call(bench, "pine_list", {"family": "nothing"})["total"] == 0
    assert call(bench, "pine_list", {"made_by": "claude", "kind": "indicator"})["total"] == 1
    call(bench, "pine_list", {"kind": "study"}, refused=True)
    call(bench, "pine_run", {**on, "source": SCRIPT}, refused=True)
    call(bench, "pine_signals", {"asset": "capital/US100", "start_day": DAY, "alerts": ALERTS}, refused=True)
    call(bench, "pine_signals", {**on, "alerts": ALERTS, "history_days": 0, "alert_calls": "message"})
    call(bench, "pine_compare", {**on, "alerts": ALERTS, "rows": 2, "tolerance_seconds": 1})
    call(bench, "pine_compare", {**on, "alerts": ALERTS, "rows": 400, "tolerance_seconds": 3601})
    seen = answered(bench, "chart_view", {"day": DAY, "asset": "capital/US100", "source": SCRIPT, "start": "09:30", "end": "11:00", "picture": False})
    assert [block["type"] for block in seen["content"]] == ["text"] and json.loads(seen["content"][0]["text"])["view"]["bars_shown"] == 90, seen


def test_what_the_operator_keeps_beside_a_script(bench):
    """Its family and How it works, a library, a script of the operator's: as Claude's tools say and refuse them."""
    bench.ask("PUT", "/api/ta/scripts/<script>/family", json={"family": "Trend Été"}, status=200)
    bench.ask("PUT", "/api/ta/scripts/<script>/how-it-works", json={"text": "It crosses. é " * 1200, "revision": 0}, status=200)
    for family, found in (("trend été", 1), ("TREND ÉTÉ", 1), ("other", 0)):
        assert call(bench, "pine_list", {"family": family})["total"] == found, family
    said = json.dumps(call(bench, "pine_get", {"script_id": "<script>"}), ensure_ascii=False)
    assert "Trend Été" in said and "It crosses. é" in said, said
    for takes, source in (("theirs", SCRIPT), ("library", '//@version=6\nlibrary("Maths")\nexport one() =>\n    1\n')):
        bench.own[takes] = bench.post("/api/ta/scripts", {"name": takes, "source": source}, status=201).json()["id"]
    for script in ("<theirs>", "<library>"):
        call(bench, "pine_get", {"script_id": script})
        call(bench, "pine_delete", {"script_id": script}, refused=True)
        call(bench, "pine_save", {"source": SCRIPT + "// mine\n", "script_id": script}, refused=True)
    call(bench, "pine_rule_check", {"script_id": "<library>"})
    call(bench, "pine_rule_check", {}, refused=True)
    call(bench, "pine_check", {"source": SCRIPT, "script_id": "<theirs>"}, refused=True)
    call(bench, "pine_list", {"kind": "library"})
    broken = call(bench, "pine_save", {"source": "//@version=6\nindicator(\"Broken\")\nplot(nothing(\n", "name": "Broken"})
    assert broken["saved"] is False and not broken["check"]["ok"], broken  # what does not compile is not kept, and says why
    call(bench, "pine_save", {"source": SCRIPT}, refused=True)
    call(bench, "pine_save", {"source": SCRIPT, "name": "Described", "description": "What it does"}, takes="described")
    call(bench, "pine_save", {"source": SCRIPT, "script_id": "<described>", "description": "What it does now"})
    on = {"asset": "capital/US100", "start_day": DAY, "script_id": "<theirs>"}
    call(bench, "pine_signals", {**on, "alerts": ALERTS, "alert_calls": "all"}, refused=True)
    call(bench, "chart_view", {"day": DAY, "asset": "capital/US100", "plots": ["a"] * 9}, refused=True)
    call(bench, "chart_view", {"day": DAY, "asset": "capital/US100", "source": SCRIPT, "script_id": "<theirs>"}, refused=True)
    call(bench, "pine_delete", {"script_id": "<described>"})


def test_what_was_recorded_is_read(bench):
    call(bench, "status", {})
    call(bench, "data_assets", {})
    for provider, found in (("saxo", 8), ("capital", 1), ("dukascopy", 1)):
        assert call(bench, "data_assets", {"provider": provider})["total"] == found, provider
    call(bench, "data_assets", {"provider": "nothing"}, refused=True)
    days = call(bench, "data_coverage", {"start_day": BEFORE, "end_day": DAY})["days"]
    assert [(day["day"], day["turbos"]) for day in days] == [(BEFORE, {"long": 1, "short": 1}), (DAY, {"long": 2, "short": 1})], days
    midnight = test_data.moment(test_data.DAY, 0).timestamp()
    for asset, seconds in (("capital/US100", 300), ("saxo/2", 60)):
        made = test_data.together([row for row in test_data.kept(bench.place, asset) if row[0] >= midnight], seconds)
        asked = {"asset": asset, "start_day": DAY, "interval_seconds": seconds}
        told = call(bench, "data_bars", asked)
        assert (told["interval_seconds"], told["count"], told["bars"]) == (seconds, len(made), made), asset
        named, *table = call(bench, "data_bars", {**asked, "format": "csv"}).splitlines()
        assert named.split(",") == told["columns"] and [[float(cell) for cell in line.split(",")] for line in table] == made, table[:2]
    of_the_days = {"start_day": BEFORE, "end_day": DAY}
    named, *signals = call(bench, "data_signals", {**of_the_days, "format": "csv"}).splitlines()
    [journaled] = bench.place.sql("SELECT count(*) AS signals FROM signal_journal WHERE decided_at BETWEEN $1 AND $2", test_data.moment(test_data.BEFORE, 0), test_data.moment(test_data.DAY, 23))
    assert "signal_uuid" in named and len(signals) == call(bench, "data_signals", of_the_days)["total"] == journaled["signals"] > 0, signals
    traded = call(bench, "data_trades", of_the_days)
    assert traded["total"] == traded["summary"]["trades"] == sum(traded["summary"]["close_reasons"].values()) == len(traded["items"]) == 4, traded
    assert call(bench, "data_execution", {})["orders"] > 0
    assert call(bench, "data_orders", {"start_day": YESTERDAY})["summary"]["requests"] >= 0


def test_the_journal_the_memory_and_the_day_map(bench):
    exp = {"title": "Cross", "hypothesis": "Crosses point the way", "family": "ema-cross", "plan": "Sweep the stop",
           "motivated_by": [DAY], "criteria": [{"figure": "trades", "bound": "at_least", "value": 5}]}
    call(bench, "exp_new", {**exp, "criteria": [{"figure": "luck", "bound": "at_least", "value": 5}]}, refused=True)
    call(bench, "exp_new", exp, takes="experiment")
    call(bench, "exp_new", {**exp, "family": "ema crosses"}, refused=True)  # its trials would count from nothing
    call(bench, "exp_trials", {"experiment_id": "<experiment>", "trials": 7, "note": "Screened elsewhere"})
    assert call(bench, "exp_get", {})["trials_by_family"] == {"ema-cross": 7}
    kept = call(bench, "exp_get", {"experiment_id": "<experiment>"})
    assert (kept["trials"], kept["made_via"], kept["motivated_by"], kept["criteria"], kept["verdict"]) == (7, "claude-bench", [DAY], exp["criteria"], None), kept
    note = {"name": "range-ticks", "kind": "lesson", "description": "A range counts ticks", "body": "R60 is six points."}
    call(bench, "memory_write", note)
    call(bench, "memory_write", note, refused=True)
    changed = {**note, "body": "R60 is 6 points on US100."}
    assert call(bench, "memory_write", {**changed, "revision": 1})["changed"] == "range-ticks"
    assert call(bench, "memory_write", {**changed, "revision": 2})["unchanged"] == "range-ticks"
    call(bench, "memory_write", {**changed, "body": "R60 is 60 points.", "revision": 1}, refused=True)
    assert [one["name"] for one in call(bench, "memory_list", {})["entries"]] == ["range-ticks"]
    read = call(bench, "memory_read", {"names": ["range-ticks", "nothing", "range-ticks"]})
    assert read["unknown"] == ["nothing"] and [(one["body"], one["revision"], one["updated_via"]) for one in read["entries"]] == [(changed["body"], 2, "claude-bench")], read
    call(bench, "day_map_note", {"day": DAY, "causes": ["other"], "text": "A quiet day.", "experiment_id": "<experiment>"},
         takes="note", key="kept.id")
    [noted] = call(bench, "day_map", {"part": "notes"})["notes"]
    assert (noted["id"], noted["by"], noted["day"], noted["text"], noted["experiment"]) == (bench.own["note"], "claude:claude-bench", DAY, "A quiet day.", bench.own["experiment"]), noted
    assert call(bench, "day_map", {"part": "day", "day": DAY})["notes"] == [noted]
    call(bench, "day_map", {"part": "similar", "day": DAY})
    call(bench, "market_days", {"part": "session", "day": DAY})
    call(bench, "market_days", {})
    call(bench, "lockbox_set", {"start_day": "2026-10-19", "end_day": "2026-10-23"})
    call(bench, "lockbox_set", {"start_day": "2026-10-20", "end_day": "2026-10-23"}, refused=True)


def test_a_shadow_rule(bench):
    rule = {"name": "Cross", "script_id": "<script>", "asset": "capital/US100", "indice": "us100", "alerts": ALERTS}
    call(bench, "rule_shadow_save", {**rule, "asset": "saxo/2"}, refused=True)
    call(bench, "rule_shadow_save", {**rule, "mode": "live"}, refused=True)
    call(bench, "rule_shadow_save", rule, takes="rule")
    call(bench, "rule_shadow_save", {**rule, "name": " "}, refused=True)
    call(bench, "rule_shadow_save", {**rule, "name": "Ranged", "bars": "R60", "history_days": 0}, takes="ranged")
    call(bench, "rule_set_reference", {"run_id": "20200101-000000-abcdef"}, refused=True)
    listed = {one["name"]: (one["mode"], one["made_by"], one["bars"]) for one in call(bench, "rule_list", {})["rules"]}
    assert listed == {"Claude · Cross": ("shadow", "claude", "1"), "Claude · Ranged": ("shadow", "claude", "R60")}, listed
    call(bench, "rule_compare", {"rule_id": "<rule>", "day": YESTERDAY})
    call(bench, "edge_watch", {"owner": "<rule>"}, refused=True)
    call(bench, "rule_live_check", {"rule_id": "<rule>"})
    assert call(bench, "rule_shadow_save", {"rule_id": "<rule>", "mode": "off"})["mode"] == "off"
    assert call(bench, "rule_shadow_save", {"rule_id": "<rule>", "bars": "5"})["mode"] == "shadow"
    call(bench, "pine_delete", {"script_id": "<script>"}, refused=True)
    call(bench, "rule_shadow_remove", {"rule_id": "<rule>"})


def test_a_backtest(bench):
    request = {"from": BEFORE, "to": DAY, "indice": "us100", "source": {
        "kind": "pine", "script": {"id": "<script>", "version": 1}, "asset": {"provider": "capital", "key": "US100"}, "side": "bid",
        "bars": {"type": "time", "timeframe": "1"}, "inputs": [], "alerts": [{"title": "Up", "action": "long"}, {"title": "Down", "action": "short"}]}}
    call(bench, "backtest_options", {})
    call(bench, "backtest_start", {"experiment_id": "<experiment>", "request": request, "idempotency_key": "one"}, takes="run")
    again = call(bench, "backtest_start", {"experiment_id": "<experiment>", "request": request, "idempotency_key": "one"})
    assert again["id"] == bench.own["run"], again  # asked twice under one key, it is made once
    for _ in range(3):
        waited = call(bench, "backtest_wait", {"run_ids": ["<run>"], "seconds": 45})
        if not waited["unfinished"]:
            break
    assert [one["state"] for one in waited["runs"]] == ["done"], waited
    assert [one["id"] for one in call(bench, "backtest_list", {})["items"]] == [bench.own["run"]]
    for part in ("summary", "edge", "baseline", "breakdowns", "autopsy", "decomposition", "r_series", "settings"):
        assert call(bench, "backtest_result", {"run_id": "<run>", "part": part}), part
    for part in ("risk", "regimes"):
        call(bench, "backtest_result", {"run_id": "<run>", "part": part}, refused=True)
    ran = call(bench, "backtest_result", {"run_id": "<run>"})
    trades = ran["headline"]["trades"]
    assert ran["state"] == "done" and trades > 0 and ran["made_by"] == "claude" and ran["experiment"] == bench.own["experiment"], ran
    assert call(bench, "backtest_trades", {"run_id": "<run>"})["total"] == trades
    days = call(bench, "backtest_days", {"run_id": "<run>"})["items"]
    assert [day["day"] for day in days] == [BEFORE, DAY] and sum(day["trades"] for day in days) == trades, days
    assert call(bench, "backtest_signals", {"run_id": "<run>"})["total"] == sum(sum(day["signals"].values()) for day in days)
    call(bench, "backtest_compare", {"run_ids": ["<run>", "<run>"]}, refused=True)
    assert [block["type"] for block in answered(bench, "chart_view", {"day": DAY, "run_id": "<run>"})["content"]] == ["text", "image"]
    call(bench, "exp_conclude", {"experiment_id": "<experiment>", "verdict": "kept", "notes": "n"}, refused=True)
    kept = call(bench, "exp_conclude", {"experiment_id": "<experiment>", "verdict": "kept", "notes": "Holds", "candidate": "<run>"})
    # Kept as it was asked, and what it fails is said beside it: two days, and few trades.
    assert (kept["verdict"], kept["bar"], kept["trials"]) == ("kept", "fail", 8) and "sample" in kept["checks"]["failed"] and "days" in kept["forward"]["refused"], kept
    assert kept["checks"]["criteria"] == [{"figure": "trades", "bound": "at_least", "value": 5, "figure_value": trades, "met": trades >= 5}], kept["checks"]
    assert call(bench, "exp_get", {})["track_record"]["families"][0]["kept_against_bar"] == 1
    assert call(bench, "backtest_remove", {"run_id": "<run>"})["removed"] == bench.own["run"]
    call(bench, "status", {})


def test_what_is_written_of_the_calls(bench):
    """Each with who asked it, what it was asked and how it ended: the newest first on its page, all of them in its log."""
    said = bench.get("/api/mcp").json()
    assert [(one["name"], one["state"]) for one in said["tokens"]] == [("claude-bench", "active")] and bench.token not in json.dumps(said), said["tokens"]
    assert (said["share"]["scripts"], said["share"]["rules"], said["share"]["live_rules"], said["limits"]["min_free_disk_gb"]) == (1, 1, 0, 1), said
    newest = said["calls"][0]
    assert (newest["caller"], newest["tool"], newest["arguments"], newest["outcome"]) == ("claude-bench", "status", {}, "ok"), newest
    logged = bench.files("/app/var/log/wata-admin")["mcp.jsonl"]
    assert logged[::-1][:len(said["calls"])] == said["calls"] and len(logged) > len(said["calls"]) == 100, (len(logged), logged[-1], newest)
    refused = [one for one in said["calls"] if one["outcome"] == "refused"]
    assert refused and all(one["detail"] for one in refused), refused


@pytest.mark.parametrize("method, params, holds", (
    ("initialize", {"protocolVersion": "2025-06-18", "capabilities": {}, "clientInfo": {"name": "bench", "version": "1"}}, "This server is its research side"),
    ("tools/list", None, "Start here. The server's version and time"), ("prompts/list", None, "Research a strategy on WATA's data"),
    ("prompts/get", {"name": "research"}, "Work on WATA's strategies through the `wata` tools"), ("ping", None, '"result":{}'),
    ("resources/list", None, '"result":{"resources":[]}'), ("resources/templates/list", None, '"result":{"resourceTemplates":[]}'),
    ("nothing", None, '"error":{"code":-32601,"message":"Method not found","data":"nothing"}'),
))
def test_the_protocol(bench, method, params, holds):
    answer = rpc(bench, method, params)
    assert (answer.status_code, answer.headers["content-type"], answer.json()["jsonrpc"], answer.json()["id"]) == (200, "application/json", "2.0", 1), answer.text[:500]
    assert holds in answer.text, answer.text[:2000]
    if method == "initialize":
        assert answer.json()["result"]["protocolVersion"] == "2025-06-18" and set(answer.json()["result"]["capabilities"]) == {"prompts", "resources", "tools"}, answer.text[:500]


@pytest.mark.parametrize("sends, status, says, more", (
    ({"token": "wata_mcp_nothing"}, 401, "A valid token is needed", {"www-authenticate": 'Bearer realm="wata"'}),
    ({"headers": {"Authorization": ""}}, 401, "A valid token is needed", {"www-authenticate": 'Bearer realm="wata"'}),
    ({"headers": {"Origin": "https://a.page.test"}}, 403, "Requests from a web page are refused", {}),
), ids=("wrong", "nothing", "origin"))
def test_the_gate(bench, sends, status, says, more):
    answer = rpc(bench, "ping", **sends)
    assert answer.status_code == status and says in answer.json()["error"] and answer.headers["cache-control"] == "no-store", (answer.status_code, answer.text)
    assert {name: answer.headers.get(name) for name in more} == more, dict(answer.headers)


def test_the_ways_to_the_gate(bench):
    sent = {"Accept": "application/json, text/event-stream", "Authorization": f"Bearer {bench.token}"}
    read = httpx.get(bench.service.url + "/mcp", headers=sent)
    assert (read.status_code, read.headers["allow"], read.json()["error"]) == (405, "POST", "The MCP endpoint takes POST requests only"), read.text
    for path, status in (("/mcp/", (200,)), ("/mcp/x", (404, 405))):  # below it is a page's address, which is read where the pages are built
        assert httpx.post(bench.service.url + path, json={"jsonrpc": "2.0", "id": 1, "method": "ping"}, headers=sent).status_code in status, path


def test_the_operator_pauses_it_and_revokes_a_token(bench):
    bench.ask("PUT", "/api/mcp/paused", json={"paused": True}, status=200)
    paused = rpc(bench, "ping")
    assert paused.status_code == 503 and "The operator has switched the MCP endpoint off" in paused.text, paused.text
    bench.ask("PUT", "/api/mcp/paused", json={"paused": False}, status=200)
    assert rpc(bench, "ping").status_code == 200
    bench.post("/api/mcp/tokens/nothing/revoke", {}, status=404)
    bench.post("/api/mcp/tokens", {"name": "Not A Name"}, status=409)
    bench.post("/api/mcp/tokens", {"name": "claude-bench"}, status=409)
    bench.post("/api/mcp/tokens/<token>/revoke")
    assert rpc(bench, "ping").status_code == 401
    # One that goes on with it is not listened to for a while.
    said = [rpc(bench, "ping") for _ in range(12)][-1]
    assert (said.status_code, said.headers["retry-after"]) == (429, "900") and "Too many refused tokens" in said.text, said.text
