"""
Claude's loop on a WATA with prices recorded, asked of the two consoles: a script saved and studied, an experiment, a
shadow rule, a backtest, the memory and the day map. Then what each wrote, and the gate in front of it all.
"""

import datetime
import json

import httpx
import pytest

from conformance.admin import ta, test_data
from conformance.admin.test_endpoint import ALERTS, SCRIPT, call, rpc, stable, tokens  # noqa: F401 (the fixture)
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
    call(bench, "pine_save", {"source": SCRIPT, "name": "Cross"}, takes="script", refused=False)
    call(bench, "pine_save", {"source": SCRIPT, "name": "Cross"}, refused=True)
    call(bench, "pine_list", {})
    call(bench, "pine_get", {"script_id": "<script>"})
    on = {"asset": "capital/US100", "start_day": DAY, "script_id": "<script>"}
    call(bench, "pine_run", on)
    call(bench, "pine_run", {**on, "bars": "R60", "max_alerts": 3})
    call(bench, "pine_signals", {**on, "alerts": ALERTS})
    call(bench, "pine_compare", {**on, "alerts": ALERTS, "rows": 5})
    call(bench, "chart_view", {"day": DAY, "asset": "capital/US100", "script_id": "<script>"})
    call(bench, "pine_rule_check", {"script_id": "<script>"})
    # A second version, the first still read; the list narrowed; one script or a source, never both nor neither.
    call(bench, "pine_save", {"source": SCRIPT + "// two\n", "script_id": "<script>"}, refused=False)
    call(bench, "pine_get", {"script_id": "<script>", "version": 1})
    call(bench, "pine_list", {"family": "nothing"})
    call(bench, "pine_list", {"made_by": "claude", "kind": "indicator"})
    call(bench, "pine_list", {"kind": "study"}, refused=True)
    call(bench, "pine_run", {**on, "source": SCRIPT}, refused=True)
    call(bench, "pine_signals", {"asset": "capital/US100", "start_day": DAY, "alerts": ALERTS}, refused=True)
    call(bench, "pine_signals", {**on, "alerts": ALERTS, "history_days": 0, "alert_calls": "message"})
    call(bench, "pine_compare", {**on, "alerts": ALERTS, "rows": 2, "tolerance_seconds": 1})
    call(bench, "pine_compare", {**on, "alerts": ALERTS, "rows": 400, "tolerance_seconds": 3601})
    call(bench, "chart_view", {"day": DAY, "asset": "capital/US100", "source": SCRIPT, "start": "09:30", "end": "11:00",
                               "picture": False})


def test_what_the_operator_keeps_beside_a_script(bench):
    """Its family and How it works, a library, a script of the operator's: as Claude's tools say and refuse them."""
    bench.ask("PUT", "/api/ta/scripts/<script>/family", json={"family": "Trend Été"}, status=200, own=("updated_at",))
    bench.ask("PUT", "/api/ta/scripts/<script>/how-it-works", json={"text": "It crosses. é " * 1200, "revision": 0}, status=200, own=("at",))
    for family in ("trend été", "TREND ÉTÉ", "other"):
        call(bench, "pine_list", {"family": family})
    call(bench, "pine_get", {"script_id": "<script>"})
    for side in bench.sides:
        for takes, source in (("theirs", SCRIPT), ("library", '//@version=6\nlibrary("Maths")\nexport one() =>\n    1\n')):
            made_one = side.ask("POST", "/api/ta/scripts", json={"name": takes, "source": source})
            assert made_one.status_code == 201, made_one.text
            side.own[takes] = made_one.json()["id"]
    for script in ("<theirs>", "<library>"):
        call(bench, "pine_get", {"script_id": script})
        call(bench, "pine_delete", {"script_id": script}, refused=True)
        call(bench, "pine_save", {"source": SCRIPT + "// mine\n", "script_id": script}, refused=True)
    call(bench, "pine_rule_check", {"script_id": "<library>"})
    call(bench, "pine_rule_check", {}, refused=True)
    call(bench, "pine_check", {"source": SCRIPT, "script_id": "<theirs>"}, refused=True)
    call(bench, "pine_list", {"kind": "library"})
    call(bench, "pine_save", {"source": "//@version=6\nindicator(\"Broken\")\nplot(nothing(\n", "name": "Broken"})
    call(bench, "pine_save", {"source": SCRIPT}, refused=True)
    call(bench, "pine_save", {"source": SCRIPT, "name": "Described", "description": "What it does"}, takes="described", refused=False)
    call(bench, "pine_save", {"source": SCRIPT, "script_id": "<described>", "description": "What it does now"}, refused=False)
    on = {"asset": "capital/US100", "start_day": DAY, "script_id": "<theirs>"}
    call(bench, "pine_signals", {**on, "alerts": ALERTS, "alert_calls": "all"}, refused=True)
    call(bench, "chart_view", {"day": DAY, "asset": "capital/US100", "plots": ["a"] * 9}, refused=True)
    call(bench, "chart_view", {"day": DAY, "asset": "capital/US100", "source": SCRIPT, "script_id": "<theirs>"}, refused=True)
    call(bench, "pine_delete", {"script_id": "<described>"}, refused=False)


def test_what_was_recorded_is_read(bench):
    call(bench, "status", {})
    call(bench, "data_assets", {})
    for provider in ("saxo", "capital", "dukascopy", "nothing"):
        call(bench, "data_assets", {"provider": provider})
    call(bench, "data_coverage", {"start_day": BEFORE, "end_day": DAY})
    call(bench, "data_bars", {"asset": "capital/US100", "start_day": DAY, "interval": 300})
    call(bench, "data_bars", {"asset": "capital/US100", "start_day": DAY, "interval": 300, "format": "csv"})
    call(bench, "data_bars", {"asset": "saxo/2", "start_day": DAY, "interval": 60, "limit": 4})
    call(bench, "data_signals", {"start_day": BEFORE, "end_day": DAY, "format": "csv"})
    call(bench, "data_trades", {"start_day": BEFORE})
    call(bench, "data_execution", {})
    call(bench, "data_orders", {"start_day": BEFORE})


def test_the_journal_the_memory_and_the_day_map(bench):
    exp = {"title": "Cross", "hypothesis": "Crosses point the way", "family": "ema-cross", "plan": "Sweep the stop",
           "motivated_by": [DAY], "criteria": [{"figure": "trades", "bound": "at_least", "value": 5}]}
    call(bench, "exp_new", {**exp, "criteria": [{"figure": "luck", "bound": "at_least", "value": 5}]}, refused=True)
    call(bench, "exp_new", exp, takes="experiment", refused=False)
    call(bench, "exp_new", {**exp, "family": "ema crosses"}, refused=None)
    call(bench, "exp_trials", {"experiment_id": "<experiment>", "trials": 7, "note": "Screened elsewhere"})
    call(bench, "exp_get", {})
    call(bench, "exp_get", {"experiment_id": "<experiment>"})
    note = {"name": "range-ticks", "kind": "lesson", "description": "A range counts ticks", "body": "R60 is six points."}
    call(bench, "memory_write", note, refused=False)
    call(bench, "memory_write", note, refused=True)
    call(bench, "memory_write", {**note, "body": "R60 is 6 points on US100.", "revision": 1})
    call(bench, "memory_write", {**note, "body": "R60 is 6 points on US100.", "revision": 2})
    call(bench, "memory_list", {})
    call(bench, "memory_read", {"names": ["range-ticks", "nothing", "range-ticks"]})
    call(bench, "day_map_note", {"day": DAY, "causes": ["other"], "text": "A quiet day.", "experiment_id": "<experiment>"},
         takes="note", key="kept.id")
    call(bench, "day_map", {"part": "notes"})
    call(bench, "day_map", {"part": "day", "day": DAY})
    call(bench, "day_map", {"part": "similar", "day": DAY})
    call(bench, "market_days", {"part": "session", "day": DAY})
    call(bench, "market_days", {})
    call(bench, "lockbox_set", {"start_day": "2026-10-19", "end_day": "2026-10-23"}, refused=False)
    call(bench, "lockbox_set", {"start_day": "2026-10-20", "end_day": "2026-10-23"}, refused=True)


def test_a_shadow_rule(bench):
    rule = {"name": "Cross", "script_id": "<script>", "asset": "capital/US100", "indice": "us100", "alerts": ALERTS}
    call(bench, "rule_shadow_save", {**rule, "asset": "saxo/2"}, refused=True)
    call(bench, "rule_shadow_save", {**rule, "mode": "live"}, refused=True)
    call(bench, "rule_shadow_save", rule, takes="rule", refused=False)
    call(bench, "rule_shadow_save", {**rule, "name": " "}, refused=True)
    call(bench, "rule_shadow_save", {**rule, "name": "Ranged", "bars": "R60", "history_days": 0}, takes="ranged")
    call(bench, "rule_set_reference", {"run_id": "20200101-000000-abcdef"}, refused=True)
    call(bench, "rule_list", {})
    call(bench, "rule_compare", {"rule_id": "<rule>", "day": YESTERDAY})
    call(bench, "edge_watch", {"owner": "<rule>"})
    call(bench, "rule_live_check", {"rule_id": "<rule>"})
    call(bench, "rule_shadow_save", {"rule_id": "<rule>", "mode": "off"})
    call(bench, "rule_shadow_save", {"rule_id": "<rule>", "bars": "5"})
    call(bench, "pine_delete", {"script_id": "<script>"}, refused=True)
    call(bench, "rule_shadow_remove", {"rule_id": "<rule>"}, refused=False)


def test_a_backtest(bench):
    request = {"from": BEFORE, "to": DAY, "indice": "us100", "source": {
        "kind": "pine", "script": {"id": "<script>", "version": 1}, "asset": {"provider": "capital", "key": "US100"}, "side": "bid",
        "bars": {"type": "time", "timeframe": "1"}, "inputs": [], "alerts": [{"title": "Up", "action": "long"}, {"title": "Down", "action": "short"}]}}
    call(bench, "backtest_options", {})
    call(bench, "backtest_start", {"experiment_id": "<experiment>", "request": request, "idempotency_key": "one"}, takes="run", refused=False)
    call(bench, "backtest_start", {"experiment_id": "<experiment>", "request": request, "idempotency_key": "one"})
    call(bench, "backtest_wait", {"run_ids": ["<run>"], "seconds": 45})
    call(bench, "backtest_wait", {"run_ids": ["<run>"], "seconds": 45})
    call(bench, "backtest_list", {})
    for part in ("summary", "risk", "edge", "regimes", "baseline", "breakdowns", "autopsy", "decomposition", "r_series", "settings"):
        call(bench, "backtest_result", {"run_id": "<run>", "part": part})
    ran = call(bench, "backtest_result", {"run_id": "<run>"})
    assert ran["state"] == "done" and int(ran["headline"]["trades"]) > 0, ran
    call(bench, "backtest_trades", {"run_id": "<run>"})
    call(bench, "backtest_days", {"run_id": "<run>"})
    call(bench, "backtest_signals", {"run_id": "<run>"})
    call(bench, "backtest_compare", {"run_ids": ["<run>", "<run>"]})
    call(bench, "chart_view", {"day": DAY, "run_id": "<run>"})
    call(bench, "exp_conclude", {"experiment_id": "<experiment>", "verdict": "kept", "notes": "n"}, refused=True)
    call(bench, "exp_conclude", {"experiment_id": "<experiment>", "verdict": "kept", "notes": "Holds", "candidate": "<run>"})
    call(bench, "exp_get", {})
    call(bench, "backtest_remove", {"run_id": "<run>"})
    call(bench, "status", {})


def test_what_each_wrote_is_the_same(bench):
    said = [side.ask("GET", "/api/mcp").json() for side in bench.sides]
    for side, value in zip(bench.sides, said):
        value["tokens"] = [{key: item for key, item in token.items() if key in ("name", "state")} for token in value["tokens"]]
    python, go = (stable(value["calls"]) for value in said)
    assert len(python) == len(go), (len(python), len(go))
    for one, other in zip(python, go):
        one, other = (bench._here(side, json.dumps(value)) for side, value in zip(bench.sides, (one, other)))
        assert json.loads(one) == json.loads(other), f"a line of the call log:\n  Python {one[:600]}\n  Go     {other[:600]}"
    # The hour's studies took each language its own time.
    for value in said:
        value["share"].pop("study_seconds_last_hour")
    assert said[0]["share"] == said[1]["share"]
    assert said[0]["limits"] == said[1]["limits"]


@pytest.mark.parametrize("method,params", [
    ("initialize", {"protocolVersion": "2025-06-18", "capabilities": {}, "clientInfo": {"name": "bench", "version": "1"}}),
    ("tools/list", None), ("prompts/list", None), ("prompts/get", {"name": "research"}), ("ping", None),
    ("resources/list", None), ("resources/templates/list", None), ("nothing", None),
])
def test_the_protocol(bench, method, params):
    python, go = (rpc(side, method, params) for side in bench.sides)
    assert (python.status_code, go.headers.get("content-type")) == (go.status_code, python.headers.get("content-type"))
    assert python.text == go.text


@pytest.mark.parametrize("how", ["nothing", "wrong", "origin", "get", "slash", "below"])
def test_the_gate(bench, how):
    answers = []
    for side in bench.sides:
        url = side.service.url + "/mcp"
        body = {"jsonrpc": "2.0", "id": 1, "method": "ping"}
        sent = {"Accept": "application/json, text/event-stream", "Authorization": f"Bearer {side.token}"}
        if how == "nothing":
            answers.append(httpx.post(url, json=body))
        elif how == "wrong":
            answers.append(httpx.post(url, json=body, headers={**sent, "Authorization": "Bearer wata_mcp_nothing"}))
        elif how == "origin":
            answers.append(httpx.post(url, json=body, headers={**sent, "Origin": side.service.url}))
        elif how == "get":
            answers.append(httpx.get(url, headers=sent))
        else:
            answers.append(httpx.post(url + ("/" if how == "slash" else "/x"), json=body, headers=sent))
    python, go = answers
    for name in ("content-type", "cache-control", "www-authenticate", "allow", "retry-after"):
        assert python.headers.get(name) == go.headers.get(name), name
    assert (python.status_code, python.text) == (go.status_code, go.text)


def test_the_operator_pauses_it_and_revokes_a_token(bench):
    bench.ask("PUT", "/api/mcp/paused", json={"paused": True}, own=("changed_at",), status=200)
    python, go = (rpc(side, "ping") for side in bench.sides)
    assert (python.status_code, python.text) == (go.status_code, go.text) and python.status_code == 503
    bench.ask("PUT", "/api/mcp/paused", json={"paused": False}, own=("changed_at",), status=200)
    bench.post("/api/mcp/tokens/nothing/revoke", {}, status=404)
    bench.post("/api/mcp/tokens", {"name": "Not A Name"}, status=409)
    bench.post("/api/mcp/tokens", {"name": "claude-bench"}, status=409)
    for side in bench.sides:
        assert side.ask("POST", "/api/mcp/tokens/<token>/revoke").status_code == 200
    python, go = (rpc(side, "ping") for side in bench.sides)
    assert (python.status_code, python.text) == (go.status_code, go.text) and python.status_code == 401
    for _ in range(12):
        python, go = (rpc(side, "ping") for side in bench.sides)
    assert (python.status_code, python.text) == (go.status_code, go.text) and python.status_code == 429
