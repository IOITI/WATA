"""
The AI agent over the endpoint's tools, on both consoles: conversations that call them through the stand-in API, what it
proposes applied by the operator, a task that asks and is answered, what the event stream carries, and the same research
tasks worked by Claude through /mcp.
"""

import json
import re
import threading
import time

import httpx
import pytest

from conformance.admin import compare, test_data
from conformance.admin.test_endpoint import SCRIPT, call, rpc, stable, tokens  # noqa: F401 (the fixture)
from conformance.admin.test_endpoint_flows import made  # noqa: F401 (the bench's data)
from conformance.fakes.anthropic import Anthropic
from conformance.harness import until
from conformance.reference.agent_core import sse

SETTINGS = {"admin.ai_agent.enabled": True, "admin.mcp_enabled": True, "admin.config_edit_enabled": True,
            "admin.actions_enabled": True, "admin.mcp.min_free_disk_gb": 1}
NEAR = ("seconds", "milliseconds", "prompt")  # a task's says until when
DAY = test_data.DAY.isoformat()


def environment(side) -> dict:
    side.anthropic = Anthropic()
    side.anthropic.__enter__()
    side.heard, side.said_of, side.blocks = [], [], [0]
    return side.anthropic.environment


def turn(side, *blocks) -> dict:
    """One answer of the API: texts, and calls of tools as (name, arguments)."""
    calls = any(isinstance(block, tuple) for block in blocks)
    events = [{"type": "message_start", "message": {
        "id": f"msg_{side.blocks[0]}", "type": "message", "role": "assistant", "model": "claude-sonnet-5-5", "content": [],
        "stop_reason": None, "stop_sequence": None, "usage": {"input_tokens": 100, "output_tokens": 1}}}]
    for index, block in enumerate(blocks):
        side.blocks[0] += 1
        if isinstance(block, tuple):
            start = {"type": "tool_use", "id": f"toolu_{side.blocks[0]}", "name": block[0], "input": {}}
            delta = {"type": "input_json_delta", "partial_json": json.dumps(side.fill(block[1]))}
        else:
            start, delta = {"type": "text", "text": ""}, {"type": "text_delta", "text": block}
        events += [{"type": "content_block_start", "index": index, "content_block": start},
                   {"type": "content_block_delta", "index": index, "delta": delta},
                   {"type": "content_block_stop", "index": index}]
    events += [{"type": "message_delta", "delta": {"stop_reason": "tool_use" if calls else "end_turn", "stop_sequence": None},
                "usage": {"output_tokens": 20}}, {"type": "message_stop"}]
    return {"status": 200, "body": sse(events)}


def scripted(bench, *turns) -> None:
    """What the stand-in of each side says next: each turn a tuple of blocks, ``<name>`` the id that side drew."""
    for side in bench.sides:
        side.anthropic.says([turn(side, *blocks) for blocks in turns])


def keep(bench, name, method, path, key="id", status=201, **body):
    """Asked of both, each keeping the id it drew."""
    for side in bench.sides:
        answer = side.ask(method, path, **body)
        assert answer.status_code == status, f"{side.name} {path}: {answer.status_code} {answer.text}\n{side.service.output()[-3000:]}"
        found = answer.json()
        for step in key.split("."):
            found = found[int(step) if step.isdigit() else step]
        side.own[name] = str(found)


def over(bench, name) -> None:
    for side in bench.sides:
        until(lambda: side.ask("GET", f"/api/agent/conversations/<{name}>").json()["status"] not in ("queued", "running"), 90)


def results(side) -> list:
    """What the tools answered the model in the side's last request."""
    found = []
    for message in side.anthropic.messages()[-1].json["messages"]:
        for block in message["content"] if isinstance(message["content"], list) else []:
            if block.get("type") == "tool_result":
                content = block.get("content")
                text = content if isinstance(content, str) else "".join(one.get("text", "") for one in content if one["type"] == "text")
                found.append((bool(block.get("is_error")), text))
    return found


def scrubbed(value):
    """What each side drew by itself, an id and what is made of one, left out."""
    if isinstance(value, dict):
        return {key: "drawn" if key in ("id", "proposal", "revision", "configuration", "sha256", "fresh_until", "backup") else scrubbed(item)
                for key, item in value.items()}
    return [scrubbed(item) for item in value] if isinstance(value, list) else value


def same_results(bench, count: int, refused=()) -> None:
    said = []
    for side in bench.sides:
        found = results(side)[-count:]
        assert len(found) == count, f"{side.name}: {found}"
        said.append([(error, scrubbed(stable(compare.read(bench._here(side, text)))) if text[:1] in "{[" else bench._here(side, text))
                     for error, text in found])
    python, go = said
    for at, (one, other) in enumerate(zip(python, go)):
        assert one[0] == other[0] == (at in refused), f"result {at}:\n  Python {str(one)[:700]}\n  Go     {str(other)[:700]}"
        different = compare.differences(one[1], other[1], near=NEAR)
        assert not different, f"result {at}:\n  " + "\n  ".join(different[:12])


def shown(bench, name) -> None:
    bench.get(f"/api/agent/conversations/<{name}>", near=NEAR, own=("id", "revision", "deadline", "fresh_until", "sha256", "configuration"))


def listen(side) -> None:
    def heard():
        try:
            with side.browser.stream("GET", "/api/events", timeout=None) as stream:
                for line in stream.iter_lines():
                    if line.startswith("event: "):
                        side.heard.append(line[7:])
                    elif line.startswith("data: "):
                        side.said_of.append((side.heard[-1], json.loads(line[6:])))
        except httpx.HTTPError:
            pass

    threading.Thread(target=heard, daemon=True).start()
    until(lambda: side.heard, 20)


def test_the_key_and_the_stream(bench):
    for side in bench.sides:
        side.fill = lambda value, side=side: json.loads(
            re.sub(r"<([a-z_]+)>", lambda found: side.own.get(found[1], found[0]), json.dumps(value)))
    bench.ask("PUT", "/api/credentials/anthropic.api", json={"parts": {"key": "sk-ant-of-the-tests-0123456789"}}, status=200)
    for side in bench.sides:
        listen(side)


def test_it_calls_the_endpoints_tools(bench):
    scripted(bench,
             (("memory_list", {}), ("pine_save", {"source": SCRIPT, "name": "Its own cross"})),
             (("pine_run", {"asset": "capital/US100", "start_day": DAY, "script_id": "nothing"}),
              ("pine_signals", {"asset": "capital/US100", "start_day": DAY, "source": SCRIPT,
                                "alerts": {"Up": "long", "Down": "short"}}),
              ("rule_shadow_save", {"name": "x", "script_id": "nothing", "asset": "capital/US100", "indice": "us100",
                                    "alerts": {"Up": "long"}})),
             ("Done.",))
    keep(bench, "one", "POST", "/api/agent/conversations", json={"prompt": "What is there?"})
    over(bench, "one")
    same_results(bench, 5, refused=(4,))


def test_a_change_of_a_script_is_put_in_the_editor(bench):
    keep(bench, "script", "POST", "/api/ta/scripts", json={"name": "Cross", "kind": "indicator", "source": SCRIPT})
    changed = SCRIPT.replace("9", "12") + "// longer\n"
    scripted(bench, (("pine_save", {"source": changed, "name": "A longer cross"}),), ("Saved.",))
    keep(bench, "two", "POST", "/api/agent/reviews/script", json={"script_id": "<script>", "base_version": 1, "source": changed})
    over(bench, "two")
    for side in bench.sides:
        side.own["mine"] = json.loads(results(side)[-1][1])["id"]
    scripted(bench, (("propose_script_change", {"script_id": "<script>", "base_version": 1, "from_script_id": "<mine>",
                                                "from_version": 1, "title": "Longer", "rationale": "It trades less."}),),
             ("Proposed.",))
    bench.ask("POST", "/api/agent/conversations/<two>/requests", json={"prompt": "Propose it."}, near=NEAR, own=("id",))
    over(bench, "two")
    same_results(bench, 1)
    for side in bench.sides:
        side.own["proposal"] = json.loads(results(side)[-1][1])["proposal"]
    bench.ask("POST", "/api/agent/conversations/<two>/proposals/<proposal>/apply", json={"into_editor": True}, status=200, near=NEAR)
    shown(bench, "two")
    bench.get("/api/ta/scripts/<script>", near=NEAR)
    # The same change asked for in a conversation is applied: a new version of the script.
    scripted(bench, (("propose_script_change", {"script_id": "<script>", "base_version": 1, "from_script_id": "<mine>",
                                                "from_version": 1, "title": "Longer", "rationale": "It trades less."}),),
             ("Proposed.",))
    keep(bench, "plain", "POST", "/api/agent/conversations", json={"prompt": "Propose it here."})
    over(bench, "plain")
    for side in bench.sides:
        side.own["applied"] = json.loads(results(side)[-1][1])["proposal"]
    bench.ask("POST", "/api/agent/conversations/<plain>/proposals/<applied>/apply", json={}, status=200, near=NEAR)
    shown(bench, "plain")
    bench.get("/api/ta/scripts/<script>", near=NEAR)


def test_settings_proposed_previewed_and_saved(bench):
    request = {"from": test_data.BEFORE.isoformat(), "to": DAY, "indice": "us100", "source": {
        "kind": "pine", "script": {"id": "<script>", "version": 1}, "asset": {"provider": "capital", "key": "US100"}, "side": "bid",
        "bars": {"type": "time", "timeframe": "1"}, "inputs": [],
        "alerts": [{"title": "Up", "action": "long"}, {"title": "Down", "action": "short"}]}}
    for side in bench.sides:
        answer = side.ask("POST", "/api/backtests", json=side.fill(request))
        assert answer.status_code == 202, f"{side.name}: {answer.status_code} {answer.text}"
        side.own["run"] = answer.json()["id"]
        until(lambda: side.ask("GET", "/api/backtests/<run>").json().get("status", {}).get("state") == "done", 90)
    scripted(bench, (("propose_settings_change", {"changes": [{"setting": "stoploss_percent", "value": -9}], "runs": ["<run>"],
                                                  "title": "A tighter stop", "rationale": "The run."}),
                      ("propose_action", {"action": "pause_entries", "title": "Pause", "rationale": "To see."})),
             ("Proposed.",))
    keep(bench, "three", "POST", "/api/agent/conversations", json={"prompt": "Set the stop."})
    over(bench, "three")
    same_results(bench, 2)
    for side in bench.sides:
        side.own["settings"], side.own["action"] = (json.loads(text)["proposal"] for _, text in results(side)[-2:])
    for side in bench.sides:
        answer = side.ask("POST", "/api/agent/conversations/<three>/proposals/<settings>/preview")
        assert answer.status_code == 200, f"{side.name}: {answer.status_code} {answer.text}"
        side.said, side.own["revision"] = answer.json(), answer.json()["revision"]
    different = compare.differences(*(stable({**side.said, "revision": None}) for side in bench.sides))
    assert not different, different
    for side in bench.sides:
        answer = side.ask("POST", "/api/agent/conversations/<three>/proposals/<settings>/apply",
                          json={"revision": side.own["revision"]})
        assert answer.status_code == 200, f"{side.name}: {answer.status_code} {answer.text}"
        side.said = stable(compare.read(bench._here(side, answer.text)))
    different = compare.differences(*(scrubbed(side.said) for side in bench.sides), near=NEAR)
    assert not different, different
    # The action is applied by the dashboard's own route, given the proposal.
    bench.ask("POST", "/api/risk/pause", json={"proposal": "<three>/<action>"}, near=NEAR)
    shown(bench, "three")


def test_a_change_of_config_is_reviewed(bench):
    scripted(bench, ("Looks right.",))
    for side in bench.sides:
        config = side.ask("GET", "/api/config").json()["config"]
        config["logging"]["level"] = "ERROR"
        answer = side.ask("POST", "/api/agent/reviews/config", json={"config": config})
        assert answer.status_code == 201, f"{side.name}: {answer.status_code} {answer.text}"
        side.own["review"] = answer.json()["id"]
    over(bench, "review")
    shown(bench, "review")
    asked = [side.anthropic.messages()[-1].json["messages"] for side in bench.sides]
    assert not compare.differences(*(stable(compare.read(bench._here(side, json.dumps(said)))) for side, said in zip(bench.sides, asked)))


def test_a_task_asks_and_is_answered(bench):
    scripted(bench, (("ask_operator", {"question": "Long or short?", "choices": ["long", "short"], "why": "Budget."}),),
             ("I wait.",))
    keep(bench, "task", "POST", "/api/agent/tasks", json={"goal": "Find one.", "budget": {"usd": 1, "backtests": 2, "hours": 1}})
    for side in bench.sides:
        until(lambda: side.ask("GET", "/api/agent/conversations/<task>").json()["task"].get("question"), 90)
    over(bench, "task")
    same_results(bench, 1)
    scripted(bench, (("task_done", {"conclusion": "Long, then.", "next_hypotheses": []}),), ("Concluded.",))
    bench.ask("POST", "/api/agent/conversations/<task>/task/answer", json={"answer": "long"}, status=200, near=NEAR,
              own=("deadline", "asked_at", "answered_at"))
    for side in bench.sides:
        until(lambda: side.ask("GET", "/api/agent/conversations/<task>").json()["task"]["state"] != "working", 90)
    over(bench, "task")
    same_results(bench, 1)
    shown(bench, "task")


def test_claude_works_a_task_of_its_own(bench):
    time.sleep(1.1)  # the tasks are listed by the second of their last change
    call(bench, "task_new", {"goal": "Find a better stop.", "backtests": 1, "hours": 1, "tell": True}, takes="claudes",
         key="id", refused=False)
    call(bench, "task_new", {"goal": "x", "backtests": 999, "hours": 1}, refused=True)
    call(bench, "task_note", {"task_id": "<claudes>", "text": "Tried 12: fewer trades."})
    call(bench, "exp_new", {"title": "Stop", "hypothesis": "A tighter stop loses less", "family": "stops",
                            "task_id": "<claudes>"}, takes="experiment", refused=False)
    request = {"from": test_data.BEFORE.isoformat(), "to": DAY, "indice": "us100", "source": {
        "kind": "pine", "script": {"id": "<script>", "version": 1}, "asset": {"provider": "capital", "key": "US100"}, "side": "bid",
        "bars": {"type": "time", "timeframe": "1"}, "inputs": [],
        "alerts": [{"title": "Up", "action": "long"}, {"title": "Down", "action": "short"}]}}
    started = {"experiment_id": "<experiment>", "request": request, "task_id": "<claudes>"}
    call(bench, "backtest_start", started, takes="second", refused=False)
    call(bench, "backtest_start", started, refused=True)
    call(bench, "backtest_wait", {"run_ids": ["<second>"], "seconds": 45})
    for part in ("task", "notes", "requests", "brief"):
        call(bench, "task_get", {"task_id": "<claudes>", "part": part})
    call(bench, "task_get", {})
    call(bench, "task_take", {"task_id": "<task>"}, refused=True)
    call(bench, "task_note", {"task_id": "<task>", "text": "x"}, refused=True)
    call(bench, "task_done", {"task_id": "<claudes>", "conclusion": "No better stop.", "runs_kept": ["<second>"],
                              "next_hypotheses": [{"title": "Trail", "hypothesis": "A trailing stop keeps more", "family": "stops",
                                                   "rationale": "r", "criteria": [], "motivated_by": []}]})
    call(bench, "task_get", {})
    call(bench, "status", {})
    bench.get("/api/agent/queue", near=NEAR, own=("revision", "id"))


def test_a_task_of_claudes_is_handed_to_the_agent(bench):
    call(bench, "task_new", {"goal": "Find a better hour.", "backtests": 1, "hours": 1}, takes="handed", key="id", refused=False)
    call(bench, "task_note", {"task_id": "<handed>", "text": "The first hour loses."})
    bench.ask("POST", "/api/agent/conversations/<handed>/task/agent", json={"usd": 0})
    scripted(bench, (("task_done", {"conclusion": "No better hour.", "next_hypotheses": []}),), ("Concluded.",))
    bench.ask("POST", "/api/agent/conversations/<handed>/task/agent", json={"usd": 1, "effort": "low"}, status=200, near=NEAR, own=("id", "deadline"))
    for side in bench.sides:
        until(lambda: side.ask("GET", "/api/agent/conversations/<handed>").json()["task"]["state"] != "working", 90)
    over(bench, "handed")
    shown(bench, "handed")


def test_the_stream_told_the_same(bench):
    # What the watcher says of services goes by each side's own clock, and the paper days each console starts by itself
    # may be over before the stream is open.
    python, go = ([name for name, said in side.said_of
                   if name != "service_status" and not str(said.get("name")).startswith("Paper:")] for side in bench.sides)
    assert "agent_finished" in python and "agent_question" in python, python
    assert sorted(python) == sorted(go), f"\nPython {sorted(python)}\nGo     {sorted(go)}"
