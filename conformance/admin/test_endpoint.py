"""
Claude's endpoint (/mcp) of the console: every tool on a WATA that has nothing yet, those that are refused and why. The other
modules call it through `call`, over what they have made.
"""

import json

import httpx
import pytest

from conformance.admin import test_release

SETTINGS = {"admin.mcp_enabled": True, "admin.mcp.shadow_rules": True}

SCRIPT = """//@version=6
indicator("Cross")
fast = input.int(3, "Fast")
a = ta.sma(close, fast)
b = ta.sma(close, 8)
plot(a, "Fast")
alertcondition(ta.crossover(a, b), "Up", "up")
alertcondition(ta.crossunder(a, b), "Down", "down")
"""


def environment(bench) -> dict:
    return {"WATA_TEST_RELEASES": test_release.lib(bench.place)}


def rpc(bench, method: str, params: dict | None = None, *, token: str | None = None, headers: dict | None = None) -> httpx.Response:
    sent = {"Accept": "application/json, text/event-stream", "MCP-Protocol-Version": "2025-06-18",
            "Authorization": f"Bearer {token or bench.token}", **(headers or {})}
    body = {"jsonrpc": "2.0", "id": 1, "method": method, **({"params": params} if params is not None else {})}
    return httpx.post(bench.service.url + "/mcp", json=body, headers=sent, timeout=90)


@pytest.fixture(scope="module", autouse=True)
def tokens(bench):
    made = bench.post("/api/mcp/tokens", {"name": "claude-bench", "days": 30}).json()
    bench.token, bench.own["token"] = made["token"], made["entry"]["id"]


def answered(bench, tool: str, arguments: dict) -> dict:
    """What the endpoint answers a call: its result as it is. Never a fault of the protocol, whatever was asked."""
    answer = rpc(bench, "tools/call", {"name": tool, "arguments": json.loads(bench.its(json.dumps(arguments)))})
    assert answer.status_code == 200 and "result" in answer.json(), f"{tool} {arguments}: {answer.status_code} {answer.text[:500]}\n{bench.service.output()[-3000:]}"
    return answer.json()["result"]


def call(bench, tool: str, arguments: dict, *, takes: str | None = None, key: str = "id", refused: bool | None = False):
    """
    What the tool says, read as JSON when it is some. ``refused`` says whether it refuses, None when the day or the hour decides;
    ``takes`` keeps what is at ``key`` of its answer under that name, for the calls after.
    """
    result = answered(bench, tool, arguments)
    said = [block["text"] for block in result["content"] if block["type"] == "text"]
    assert said and said[0].strip(), f"{tool} {arguments}: nothing said"
    assert refused is None or bool(result.get("isError")) is refused, f"{tool} {arguments}: {said[0][:1500]}"
    try:
        read = json.loads(said[0])
    except ValueError:
        read = said[0]
    if takes:
        found = read
        for step in key.split("."):
            assert isinstance(found, dict) and step in found, f"{tool}: {said[0][:1500]}"
            found = found[step]
        bench.own[takes] = str(found)
    return read


RUN = "20261019-200000-abcdef"
ALERTS = {"Up": "long", "Down": "short"}

NO_RUN, NO_RULE, NO_SCRIPT, NO_EXPERIMENT = f"No such backtest: {RUN}", "No rule '0123456789ab'", "No script '000000000000'", "No experiment 'nothere'"
NO_SESSION = "No session of the index on 2026-10-13: a weekend, or a day it has no bar of"
NO_AGENT = "Research tasks need WATA's AI agent switched on (Configuration › AI agent)"
ON_A_DAY = {"asset": "capital/US100", "start_day": "2026-10-13", "script_id": "000000000000"}

# A plausible call of each tool on a WATA with nothing recorded yet, and a part of what it answers.
EMPTY = (
    ("status", {}, {}), ("status", {"more": 1}, {}),
    ("docs_search", {"query": "zebra"}, {"found": []}), ("docs_search", {"query": "trailing stop", "limit": 1}, {}),
    ("data_assets", {}, {"total": 0, "items": []}), ("data_signals", {"start_day": "2026-10-13"}, {"total": 0, "items": []}),
    ("data_coverage", {"start_day": "2026-10-13", "end_day": "2026-10-14"}, {}),
    ("data_trades", {"start_day": "2026-10-13"}, {"total": 0, "items": []}), ("data_execution", {}, {"signals": 0, "orders": 0, "requests": 0}),
    ("data_orders", {"start_day": "2026-10-13"}, {"total": 0, "items": []}),
    ("pine_list", {}, {"total": 0, "items": []}), ("pine_check", {"source": SCRIPT}, {"ok": True, "kind": "indicator", "title": "Cross"}),
    ("pine_rule_check", {"source": SCRIPT}, {"ok": False, "error": {"message": "The Capital.com feed has not recorded US100"}}),
    ("pine_run", ON_A_DAY, {"ok": False, "error": {"message": NO_SCRIPT}}),
    ("chart_view", {"day": "2026-10-13", "asset": "capital/US100", "script_id": "000000000000"}, {"ok": False, "error": {"message": NO_SCRIPT}}),
    ("pine_signals", {**ON_A_DAY, "alerts": ALERTS}, {"ok": False, "error": {"message": NO_SCRIPT}}),
    ("pine_compare", {**ON_A_DAY, "alerts": ALERTS}, {"ok": False, "error": {"message": NO_SCRIPT}}),
    ("backtest_options", {}, {}), ("backtest_list", {}, {"total": 0, "items": []}),
    ("turbo_model", {}, {"state": "idle", "measure": None}), ("rule_list", {}, {"rules": [], "shadow_rules_switch": True}),
    ("market_days", {"part": "table", "by": "gap"}, {"by": "gap", "typed_sessions": 0}), ("market_days", {}, {}), ("market_days", {"part": "today"}, {}),
    ("day_map", {"part": "notes"}, {"total": 0, "notes": []}), ("exp_get", {}, {"experiments": []}),
    ("portfolio", {}, {"portfolios": []}),
    ("memory_list", {}, {"entries": [], "count": 0, "paused": None}), ("memory_read", {"names": ["range-ticks"]}, {"entries": [], "unknown": ["range-ticks"]}),
    ("turbo_model_measure", {"start_day": "2026-10-13", "end_day": "2026-10-14"}, {"asked": {"from": "2026-10-13", "to": "2026-10-14"}}),
)

# And those that it refuses, with the words that say why.
REFUSED = (
    ("docs_read", {"page": "trading/nowhere"}, "The documentation has no page trading/nowhere"),
    ("docs_read", {"page": "trading/exits", "section": "nowhere"}, 'trading/exits has no part "nowhere"; it has what-a-percentage-means'),
    ("data_bars", {"asset": "capital/US100", "start_day": "2026-10-13"}, "No Capital.com instrument 'US100' with a bar"),
    ("data_position", {"position_id": "5001"}, "WATA has no position 5001"), ("data_coverage", {}, "Field required"),
    ("pine_get", {"script_id": "000000000000"}, NO_SCRIPT), ("pine_delete", {"script_id": "000000000000"}, NO_SCRIPT),
    *((tool, {"run_id": RUN}, NO_RUN) for tool in ("backtest_result", "backtest_trades", "backtest_days", "backtest_signals", "backtest_remove", "rule_set_reference")),
    ("backtest_compare", {"run_ids": [RUN, "20261019-200001-abcdef"]}, NO_RUN), ("backtest_wait", {"run_ids": [RUN], "seconds": 1}, NO_RUN),
    ("edge_watch", {}, "No live reference: the operator chooses one on a replay's page"),
    ("rule_compare", {"rule_id": "0123456789ab", "day": "2026-10-13"}, NO_RULE),
    ("rule_live_check", {"rule_id": "0123456789ab"}, NO_RULE), ("rule_shadow_remove", {"rule_id": "0123456789ab"}, NO_RULE),
    ("market_days", {"part": "session", "day": "2026-10-13"}, NO_SESSION), ("market_days", {"part": "nothing"}, "part is one of sessions, session, table, today"),
    ("day_map", {"day": "2026-10-13"}, NO_SESSION), ("day_map", {"part": "similar", "day": "2026-10-13"}, NO_SESSION), ("day_map", {"part": "kind"}, "Name the kind of day"),
    ("day_map_note", {"day": "2026-10-13", "causes": ["other"], "text": "A note."}, NO_SESSION),
    ("exp_get", {"experiment_id": "nothere"}, NO_EXPERIMENT), ("exp_conclude", {"experiment_id": "nothere", "verdict": "kept", "notes": "n"}, NO_EXPERIMENT),
    ("exp_trials", {"experiment_id": "nothere", "trials": 1, "note": "n"}, NO_EXPERIMENT),
    ("backtest_start", {"experiment_id": "nothere", "request": {"from": "2026-10-13", "to": "2026-10-13"}}, NO_EXPERIMENT),
    ("backtest_derive", {"run_id": RUN, "kind": "stress", "experiment_id": "nothere"}, NO_EXPERIMENT),
    ("portfolio", {"part": "one", "portfolio_id": "p0123abcd"}, "No portfolio p0123abcd"), ("portfolio", {"part": "all"}, "part is one of list, one, try, partners"),
    ("portfolio_save", {"remove": "p0123abcd"}, "No portfolio p0123abcd"),
    ("job_wait", {"job_id": "000000000000", "seconds": 0}, "No job 000000000000: it was never made for you"),
    ("task_get", {}, NO_AGENT), ("task_new", {"goal": "Reach the goal", "backtests": 1, "hours": 1}, NO_AGENT), ("task_note", {"task_id": RUN, "text": "A note."}, NO_AGENT),
    ("task_take", {"task_id": RUN}, NO_AGENT), ("task_done", {"task_id": RUN, "conclusion": "Nothing."}, NO_AGENT),
    ("memory_read", {"names": "x"}, "Input should be a valid list"), ("nothing", {}, "Unknown tool: nothing"),
)


def test_every_tool_is_called(bench):
    listed = {tool["name"] for tool in rpc(bench, "tools/list").json()["result"]["tools"]}
    called = {tool for tool, _, _ in EMPTY + REFUSED} - {"nothing"}
    assert called < listed and listed - called == {"exp_new", "lockbox_set", "memory_write", "pine_save", "rule_shadow_save"}  # those that keep something


@pytest.mark.parametrize("tool, arguments, part", EMPTY, ids=[f"{i}-{one[0]}" for i, one in enumerate(EMPTY)])
def test_an_empty_wata(bench, tool, arguments, part):
    said = call(bench, tool, arguments)
    assert {key: said.get(key) for key in part} == part, said


@pytest.mark.parametrize("tool, arguments, why", REFUSED, ids=[f"{i}-{one[0]}" for i, one in enumerate(REFUSED)])
def test_what_an_empty_wata_refuses(bench, tool, arguments, why):
    said = call(bench, tool, arguments, refused=True)
    assert why in said, said


def test_the_status_says_what_the_server_runs(bench):
    """Every server has watadeploy's word of its containers: the one part of the status that an empty WATA leaves out."""
    test_release.says(bench, test_release.status())
    said = call(bench, "status", {})["server"]["release"]
    assert said["newest"] == "0.61.0" and said["containers"]["trader1"] == "0.59.1" and said["waiting"], said
    test_release.says(bench, None)
    assert call(bench, "status", {})["server"]["release"] is None
