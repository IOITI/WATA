"""
Claude's endpoint (/mcp) of the two consoles side by side: the same calls, tool by tool, must answer the same, leave the
same files and rows, and be written the same in the call log.
"""

import json
import re

import httpx
import pytest

from conformance.admin import compare, test_release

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


def environment(side) -> dict:
    return {"WATA_TEST_RELEASES": test_release.lib(side.place)}


# What differs for no fault: moments of the call, what the machine has left, and the digests of what holds an id each
# side drew by itself.
VOLATILE = re.compile(r"(_at|^time|^local_time|^seconds|^milliseconds|_milliseconds|^free_disk_gb|^at|^took|^configuration|^sha256)$")


def rpc(side, method: str, params: dict | None = None, *, token: str | None = None, headers: dict | None = None) -> httpx.Response:
    sent = {"Accept": "application/json, text/event-stream", "MCP-Protocol-Version": "2025-06-18",
            "Authorization": f"Bearer {token or side.token}", **(headers or {})}
    body = {"jsonrpc": "2.0", "id": 1, "method": method, **({"params": params} if params is not None else {})}
    return httpx.post(side.service.url + "/mcp", json=body, headers=sent, timeout=90)


@pytest.fixture(scope="module", autouse=True)
def tokens(bench):
    for side in bench.sides:
        answer = side.ask("POST", "/api/mcp/tokens", json={"name": "claude-bench", "days": 30})
        assert answer.status_code == 200, f"{side.name}: {answer.status_code} {answer.text}\n{side.service.output()[-3000:]}"
        side.token = answer.json()["token"]
        side.own["token"] = answer.json()["entry"]["id"]


def stable(value):
    if isinstance(value, dict):
        return {key: stable(item) for key, item in value.items() if not VOLATILE.search(key)}
    if isinstance(value, list):
        return [stable(item) for item in value]
    return value


def parsed(text: str):
    try:
        return compare.read(text)
    except ValueError:
        return text


def call(bench, tool: str, arguments: dict, *, takes: str | None = None, key: str = "id", refused: bool | None = None, keep_order=True):
    """Both called; their answers compared. ``takes`` names what each drew at ``key``, for the calls after."""
    said = []
    for side in bench.sides:
        given = json.loads(side.its(json.dumps(arguments)))
        answer = rpc(side, "tools/call", {"name": tool, "arguments": given})
        assert answer.status_code == 200, f"{side.name} {tool}: {answer.status_code} {answer.text[:500]}\n{side.service.output()[-3000:]}"
        result = answer.json().get("result")
        assert result is not None, f"{side.name} {tool}: {answer.text[:500]}"
        said.append(result)
    values = [[parsed(block["text"]) for block in result["content"] if block["type"] == "text"] for result in said]
    if takes:
        for side, value in zip(bench.sides, values):
            found_at = value[0]
            for step in key.split("."):
                assert isinstance(found_at, dict) and step in found_at, f"{side.name} {tool}: {value}"
                found_at = found_at[step]
            side.own[takes] = str(found_at)
    python, go = (
        stable({"isError": result.get("isError"), "content": compare.read(bench._here(side, json.dumps(value))),
                "images": sum(block["type"] == "image" for block in result["content"])})
        for side, result, value in zip(bench.sides, said, values)
    )
    found = compare.differences(python, go, near=("deadline",))  # an hour from when each was asked
    assert not found, f"{tool} {arguments}:\n  " + "\n  ".join(found[:30]) + f"\n  Python: {json.dumps(python)[:1500]}\n  Go: {json.dumps(go)[:1500]}"
    if refused is not None:
        assert python["isError"] is refused, f"{tool} {arguments}: {json.dumps(python)[:800]}"
    return python["content"][0] if python["content"] else None


RUN = "20261019-200000-abcdef"
ALERTS = {"Up": "long", "Down": "short"}

# A plausible call of each tool on a WATA with nothing recorded yet (tests/test_mcp_boundary.py's).
EMPTY = [
    ("status", {}),
    ("data_assets", {}), ("data_coverage", {"start_day": "2026-10-13", "end_day": "2026-10-14"}),
    ("data_bars", {"asset": "capital/US100", "start_day": "2026-10-13"}), ("data_signals", {"start_day": "2026-10-13"}),
    ("data_trades", {"start_day": "2026-10-13"}), ("data_execution", {}), ("data_position", {"position_id": "5001"}),
    ("data_orders", {"start_day": "2026-10-13"}),
    ("pine_list", {}), ("pine_get", {"script_id": "000000000000"}),
    ("pine_check", {"source": SCRIPT}),
    ("pine_rule_check", {"source": SCRIPT}),
    ("pine_run", {"asset": "capital/US100", "start_day": "2026-10-13", "script_id": "000000000000"}),
    ("chart_view", {"day": "2026-10-13", "asset": "capital/US100", "script_id": "000000000000"}),
    ("pine_signals", {"asset": "capital/US100", "start_day": "2026-10-13", "alerts": ALERTS, "script_id": "000000000000"}),
    ("pine_compare", {"asset": "capital/US100", "start_day": "2026-10-13", "alerts": ALERTS, "script_id": "000000000000"}),
    ("pine_delete", {"script_id": "000000000000"}),
    ("backtest_options", {}), ("backtest_list", {}), ("backtest_result", {"run_id": RUN}),
    ("backtest_trades", {"run_id": RUN}), ("backtest_days", {"run_id": RUN}), ("backtest_signals", {"run_id": RUN}),
    ("backtest_compare", {"run_ids": [RUN, "20261019-200001-abcdef"]}),
    ("turbo_model", {}),
    ("rule_list", {}), ("edge_watch", {}), ("rule_compare", {"rule_id": "0123456789ab", "day": "2026-10-13"}),
    ("rule_live_check", {"rule_id": "0123456789ab"}),
    ("market_days", {"part": "table", "by": "gap"}), ("market_days", {}), ("market_days", {"part": "today"}),
    ("market_days", {"part": "session", "day": "2026-10-13"}), ("market_days", {"part": "nothing"}),
    ("day_map", {"day": "2026-10-13"}), ("day_map", {"part": "notes"}), ("day_map", {"part": "kind"}),
    ("day_map", {"part": "similar", "day": "2026-10-13"}),
    ("day_map_note", {"day": "2026-10-13", "causes": ["other"], "text": "A note."}),
    ("exp_get", {}), ("exp_get", {"experiment_id": "nothere"}),
    ("exp_conclude", {"experiment_id": "nothere", "verdict": "kept", "notes": "n"}),
    ("exp_trials", {"experiment_id": "nothere", "trials": 1, "note": "n"}),
    ("backtest_start", {"experiment_id": "nothere", "request": {"from": "2026-10-13", "to": "2026-10-13"}}),
    ("backtest_derive", {"run_id": RUN, "kind": "stress", "experiment_id": "nothere"}),
    ("backtest_wait", {"run_ids": [RUN], "seconds": 1}),
    ("job_wait", {"job_id": "000000000000", "seconds": 0}),
    ("backtest_remove", {"run_id": RUN}),
    ("turbo_model_measure", {"start_day": "2026-10-13", "end_day": "2026-10-14"}),
    ("rule_shadow_remove", {"rule_id": "0123456789ab"}), ("rule_set_reference", {"run_id": RUN}),
    ("memory_list", {}), ("memory_read", {"names": ["range-ticks"]}),
    ("task_get", {}), ("task_new", {"goal": "Reach the goal", "backtests": 1, "hours": 1}),
    ("task_note", {"task_id": RUN, "text": "A note."}), ("task_take", {"task_id": RUN}),
    ("task_done", {"task_id": RUN, "conclusion": "Nothing."}),
    ("nothing", {}), ("status", {"more": 1}), ("data_coverage", {}), ("memory_read", {"names": "x"}),
]


@pytest.mark.parametrize("tool,arguments", EMPTY, ids=[f"{i}-{name}" for i, (name, _) in enumerate(EMPTY)])
def test_an_empty_wata(bench, tool, arguments):
    call(bench, tool, arguments)


def test_the_status_says_what_the_server_runs(bench):
    """Every server has watadeploy's word of its containers: the one part of the status that an empty WATA leaves out."""
    test_release.both_say(bench, test_release.status())
    said = call(bench, "status", {}, refused=False)["server"]["release"]
    assert said["newest"] == "0.61.0" and said["containers"]["trader1"] == "0.59.1" and said["waiting"], said
    test_release.both_say(bench, None)
