"""
The AI agent over the endpoint's tools: conversations that call them through the stand-in API, what it proposes applied by
the operator, a task that asks and is answered, what the event stream carries, and the same research tasks worked by Claude
through /mcp.
"""

import json
import threading
import time

import httpx

from conformance.admin import test_data
from conformance.admin.test_endpoint import SCRIPT, call, tokens  # noqa: F401 (the fixture)
from conformance.admin.test_endpoint_flows import made  # noqa: F401 (the bench's data)
from conformance.fakes.anthropic import Anthropic
from conformance.harness import until

SETTINGS = {"admin.ai_agent.enabled": True, "admin.mcp_enabled": True, "admin.config_edit_enabled": True,
            "admin.actions_enabled": True, "admin.mcp.min_free_disk_gb": 1}
CONVERSATIONS = "/api/agent/conversations"
DAY = test_data.DAY.isoformat()


def environment(bench) -> dict:
    bench.anthropic, bench.heard = bench.beside.enter_context(Anthropic()), []
    return bench.anthropic.environment


def with_its_key(bench) -> None:
    bench.ask("PUT", "/api/credentials/anthropic.api", json={"parts": {"key": "sk-ant-of-the-tests-0123456789"}}, status=200)


def scripted(bench, *turns) -> None:
    """What the API says next: each turn a tuple of texts, and of calls of tools, where ``<name>`` is what the console drew."""
    drawn = [[block if isinstance(block, str) else (block[0], json.loads(bench.its(json.dumps(block[1])))) for block in blocks] for blocks in turns]
    bench.anthropic.says([bench.anthropic.turn(*blocks) for blocks in drawn])


def keep(bench, name: str, path: str, body=None, *, key: str = "id", status: int = 201) -> None:
    """Asked; the id it drew goes by that name."""
    bench.own[name] = bench.post(path, body, status=status).json()[key]


def over(bench, name: str) -> dict:
    """The conversation, once the agent is done with what it was asked."""
    def ended():
        one = bench.get(f"{CONVERSATIONS}/<{name}>").json()
        return one if one["status"] not in ("queued", "running") else None

    return until(ended, 90)


def results(bench, count: int, refused=()) -> list:
    """What the last calls were answered, read when it is JSON: as the model has it in the last request. ``refused`` says which were."""
    found = []
    for message in bench.anthropic.messages()[-1].json["messages"]:
        for block in message["content"] if isinstance(message["content"], list) else []:
            if block.get("type") == "tool_result":
                content = block.get("content")
                text = content if isinstance(content, str) else "".join(one.get("text", "") for one in content if one["type"] == "text")
                found.append((bool(block.get("is_error")), json.loads(text) if text[:1] in "{[" else text))
    assert len(found) >= count, found
    for at, (error, said) in enumerate(found[-count:]):
        assert error is (at in refused), f"result {at}: {str(said)[:1500]}"
    return [said for _, said in found[-count:]]


def listen(bench) -> None:
    def heard():
        try:
            with bench.browser.stream("GET", "/api/events", timeout=None) as stream:
                for line in stream.iter_lines():
                    if line.startswith("event: "):
                        kind = line[7:]
                    elif line.startswith("data: "):
                        bench.heard.append((kind, json.loads(line[6:])))
        except httpx.HTTPError:
            pass

    threading.Thread(target=heard, daemon=True).start()
    until(lambda: bench.heard, 20)


def test_the_key_and_the_stream(bench):
    with_its_key(bench)
    listen(bench)


def test_it_calls_the_endpoints_tools(bench):
    scripted(bench,
             (("memory_list", {}), ("pine_save", {"source": SCRIPT, "name": "Its own cross"})),
             (("pine_run", {"asset": "capital/US100", "start_day": DAY, "script_id": "nothing"}),
              ("pine_signals", {"asset": "capital/US100", "start_day": DAY, "source": SCRIPT, "alerts": {"Up": "long", "Down": "short"}}),
              ("rule_shadow_save", {"name": "x", "script_id": "nothing", "asset": "capital/US100", "indice": "us100", "alerts": {"Up": "long"}})),
             ("Done.",))
    keep(bench, "one", CONVERSATIONS, {"prompt": "What is there?"})
    one = over(bench, "one")
    remembered, saved, ran, raised, why = results(bench, 5, refused=(4,))
    assert remembered["entries"] == [] and (saved["name"], saved["version"], saved["plots"]) == ("Its own cross", 1, ["Fast"]), saved
    assert ran["error"]["message"] == "No script 'nothing'" and "Claude's shadow rules are switched off" in why, (ran, why)
    assert sum(raised["signals_by_action"].values()) == len(raised["signals"]) > 10 and set(raised["signals_by_action"]) == {"long", "short"}, raised["signals_by_action"]
    # What the page shows of it: each call with its answer, the answer's words, what it cost.
    [asked] = one["requests"]
    assert [step["tool"] for step in asked["steps"] if step["kind"] == "tool"] == ["memory_list", "pine_save", "pine_run", "pine_signals", "rule_shadow_save"], asked["steps"]
    assert (one["status"], asked["status"], asked["answer"]["text"], one["usage"]["input"], one["usage"]["output"]) == ("idle", "done", "Done.", 300, 60) and one["cost_usd"] > 0, one
    assert [item["name"] for item in bench.get("/api/ta/scripts").json()["items"] if item.get("made_by") == "claude"] == ["Its own cross"]


def test_a_change_of_a_script_is_put_in_the_editor(bench):
    keep(bench, "script", "/api/ta/scripts", {"name": "Cross", "kind": "indicator", "source": SCRIPT})
    changed = SCRIPT.replace("9", "12") + "// longer\n"
    scripted(bench, (("pine_save", {"source": changed, "name": "A longer cross"}),), ("Saved.",))
    keep(bench, "two", "/api/agent/reviews/script", {"script_id": "<script>", "base_version": 1, "source": changed})
    over(bench, "two")
    bench.own["mine"] = results(bench, 1)[0]["id"]
    proposed = (("propose_script_change", {"script_id": "<script>", "base_version": 1, "from_script_id": "<mine>", "from_version": 1, "title": "Longer", "rationale": "It trades less."}),)
    scripted(bench, proposed, ("Proposed.",))
    bench.post(f"{CONVERSATIONS}/<two>/requests", {"prompt": "Propose it."})
    over(bench, "two")
    bench.own["proposal"] = results(bench, 1)[0]["proposal"]
    applied = bench.post(f"{CONVERSATIONS}/<two>/proposals/<proposal>/apply", {"into_editor": True}).json()
    assert (applied["status"], applied["lines"], applied["result"]["into_editor"]) == ("applied", {"added": 1, "removed": 0}, True), applied
    shown = bench.get("/api/ta/scripts/<script>").json()
    assert (shown["version"], shown["source"]) == (1, SCRIPT), "nothing is saved: the editor holds it"
    # The same change asked for in a conversation is applied: a new version of the script.
    scripted(bench, proposed, ("Proposed.",))
    keep(bench, "plain", CONVERSATIONS, {"prompt": "Propose it here."})
    over(bench, "plain")
    bench.own["applied"] = results(bench, 1)[0]["proposal"]
    applied = bench.post(f"{CONVERSATIONS}/<plain>/proposals/<applied>/apply", {}).json()
    assert (applied["status"], applied["result"]) == ("applied", {"script_id": bench.own["script"], "version": 2}), applied
    shown = bench.get("/api/ta/scripts/<script>").json()
    assert (shown["version"], shown["source"], [one.get("made_by") for one in shown["versions"]]) == (2, changed, [None, "claude"]), shown["versions"]


def a_run() -> dict:
    return {"from": test_data.BEFORE.isoformat(), "to": DAY, "indice": "us100", "source": {
        "kind": "pine", "script": {"id": "<script>", "version": 1}, "asset": {"provider": "capital", "key": "US100"}, "side": "bid",
        "bars": {"type": "time", "timeframe": "1"}, "inputs": [], "alerts": [{"title": "Up", "action": "long"}, {"title": "Down", "action": "short"}]}}


def test_settings_proposed_previewed_and_saved(bench):
    keep(bench, "run", "/api/backtests", a_run(), status=202)
    until(lambda: bench.get("/api/backtests/<run>").json()["status"]["state"] == "done", 90)
    scripted(bench, (("propose_settings_change", {"changes": [{"setting": "stoploss_percent", "value": -9}], "runs": ["<run>"], "title": "A tighter stop", "rationale": "The run."}),
                     ("propose_action", {"action": "pause_entries", "title": "Pause", "rationale": "To see."})), ("Proposed.",))
    keep(bench, "three", CONVERSATIONS, {"prompt": "Set the stop."})
    over(bench, "three")
    bench.own["settings"], bench.own["action"] = (one["proposal"] for one in results(bench, 2))
    before = bench.get("/api/config").json()
    seen = bench.post(f"{CONVERSATIONS}/<three>/proposals/<settings>/preview").json()
    [change] = seen["changes"]
    stop = before["config"]["trade"]["config"]["position_management"]["performance_thresholds"]["stoploss_percent"]
    assert (change["path"].rpartition(".")[2], change["before"], change["after"]) == ("stoploss_percent", stop, -9) and seen["revision"] == before["revision"], seen
    assert "position_monitor" in seen["impact"]["services"] and seen["impact"]["risk"] == "trading", seen["impact"]
    apply = f"{CONVERSATIONS}/<three>/proposals/<settings>/apply"
    bench.post(apply, {"revision": "0" * 64}, status=409)
    applied = bench.post(apply, {"revision": seen["revision"]}).json()
    after = bench.get("/api/config").json()
    assert after["config"]["trade"]["config"]["position_management"]["performance_thresholds"]["stoploss_percent"] == -9
    assert (applied["status"], applied["result"]["revision"]) == ("applied", after["revision"]), applied
    assert applied["runs"][0]["headline"]["trades"] == bench.get("/api/backtests/<run>").json()["summary"]["figures"]["trades"], applied["runs"]
    assert bench.get("/api/config/history").json()["items"][0]["action"] == "saved from an AI agent's proposal"
    # The action is applied by the dashboard's own route, given the proposal: once.
    bench.post("/api/actions/pause-entries", {"proposal": "<three>/<action>"})
    assert bench.get("/api/overview").json()["entries_paused_since"]
    settled = {one["id"]: one["status"] for one in bench.get(f"{CONVERSATIONS}/<three>").json()["proposals"]}
    assert settled == {bench.own["settings"]: "applied", bench.own["action"]: "applied"}, settled
    bench.post("/api/actions/pause-entries", {"proposal": "<three>/<action>"}, status=409)
    saved, paused = bench.audited()[-2:]
    assert saved["detail"].startswith("From the AI agent's proposal 'A tighter stop'. Changed") and paused["detail"] == "Proposed by the AI agent: 'Pause'", (saved, paused)


def test_a_change_of_config_is_reviewed(bench):
    scripted(bench, ("Looks right.",))
    config = bench.get("/api/config").json()["config"]
    config["logging"]["level"] = "ERROR"
    keep(bench, "review", "/api/agent/reviews/config", {"config": config})
    subject = over(bench, "review")["subject"]
    assert subject["change"]["changes"] == [{"path": "logging.level", "before": "INFO", "after": "ERROR", "added": False, "removed": False}], subject
    told = json.dumps(bench.anthropic.messages()[-1].json["messages"])
    assert "logging.level" in told and "Propose nothing" in told, told[:3000]
    assert bench.get("/api/config").json()["config"]["logging"]["level"] == "INFO", "a review saves nothing"


def test_a_task_asks_and_is_answered(bench):
    scripted(bench, (("ask_operator", {"question": "Long or short?", "choices": ["long", "short"], "why": "Budget."}),), ("I wait.",))
    keep(bench, "task", "/api/agent/tasks", {"goal": "Find one.", "budget": {"usd": 1, "backtests": 2, "hours": 1}})
    until(lambda: bench.get(f"{CONVERSATIONS}/<task>").json()["task"].get("question"), 90)
    task = over(bench, "task")["task"]
    assert (task["state"], task["question"]["question"], task["question"]["choices"]) == ("working", "Long or short?", ["long", "short"]), task
    assert results(bench, 1)[0]["asked"] is True
    scripted(bench, (("task_done", {"conclusion": "Long, then.", "next_hypotheses": []}),), ("Concluded.",))
    bench.post(f"{CONVERSATIONS}/<task>/task/answer", {"answer": "long"})
    until(lambda: bench.get(f"{CONVERSATIONS}/<task>").json()["task"]["state"] != "working", 90)
    task = over(bench, "task")["task"]
    assert (task["state"], task["question"], task["answers"][0]["answer"], task["conclusion"]["conclusion"], task["requests"]) == ("done", None, "long", "Long, then.", 2), task
    assert results(bench, 1)[0]["noted"] is True


def test_claude_works_a_task_of_its_own(bench):
    time.sleep(1.1)  # the tasks are listed by the second of their last change
    begun = call(bench, "task_new", {"goal": "Find a better stop.", "backtests": 1, "hours": 1, "tell": True}, takes="claudes")
    assert (begun["state"], begun["worker"], begun["by"], begun["backtests_left"]) == ("working", "claude", "claude:claude-bench", 1), begun
    assert "A task's backtests are from 0 to" in call(bench, "task_new", {"goal": "x", "backtests": 999, "hours": 1}, refused=True)
    assert call(bench, "task_note", {"task_id": "<claudes>", "text": "Tried 12: fewer trades."})["notes"] == 1
    call(bench, "exp_new", {"title": "Stop", "hypothesis": "A tighter stop loses less", "family": "stops", "task_id": "<claudes>"}, takes="experiment")
    started = {"experiment_id": "<experiment>", "request": a_run(), "task_id": "<claudes>"}
    assert call(bench, "backtest_start", started, takes="second")["task"]["backtests_left"] == 0
    assert "The task's 1 backtests are used" in call(bench, "backtest_start", started, refused=True)
    assert call(bench, "backtest_wait", {"run_ids": ["<second>"], "seconds": 45})["runs"][0]["state"] == "done"
    task, notes, requests, brief = (call(bench, "task_get", {"task_id": "<claudes>", "part": part}) for part in ("task", "notes", "requests", "brief"))
    assert task["claude_runs"] == [bench.own["second"]] and [one["id"] for one in task["experiments"]] == [bench.own["experiment"]], task
    assert [note["text"] for note in notes["notes"]] == ["Tried 12: fewer trades."] and requests["total"] == 0 and "“stops” (1 trials" in brief["brief"], (notes, requests, brief)
    assert [one["id"] for one in call(bench, "task_get", {})["tasks"]] == [bench.own["claudes"], bench.own["task"]]
    for tool, more in (("task_take", {}), ("task_note", {"text": "x"})):
        assert "This task ended (done)" in call(bench, tool, {"task_id": "<task>", **more}, refused=True)
    trail = {"title": "Trail", "hypothesis": "A trailing stop keeps more", "family": "stops", "rationale": "r", "criteria": [], "motivated_by": []}
    ended = call(bench, "task_done", {"task_id": "<claudes>", "conclusion": "No better stop.", "runs_kept": ["<second>"], "next_hypotheses": [trail]})
    assert (ended["state"], ended["queued"], ended["conclusion"]["runs_kept"]) == ("done", ["Trail"], [bench.own["second"]]), ended
    assert {one["id"]: one["state"] for one in call(bench, "task_get", {})["tasks"]} == {bench.own["claudes"]: "done", bench.own["task"]: "done"}
    assert [one["title"] for one in call(bench, "status", {})["journal"]["open_experiments"]] == ["Stop"]
    [waits] = bench.get("/api/agent/queue").json()["items"]
    assert (waits["title"], waits["by"], waits["state"], waits["conversation_from"]) == ("Trail", "claude:claude-bench", "waiting", bench.own["claudes"]), waits


def test_a_task_of_claudes_is_handed_to_the_agent(bench):
    call(bench, "task_new", {"goal": "Find a better hour.", "backtests": 1, "hours": 1}, takes="handed")
    call(bench, "task_note", {"task_id": "<handed>", "text": "The first hour loses."})
    bench.post(f"{CONVERSATIONS}/<handed>/task/agent", {"usd": 0}, status=422)
    scripted(bench, (("task_done", {"conclusion": "No better hour.", "next_hypotheses": []}),), ("Concluded.",))
    bench.post(f"{CONVERSATIONS}/<handed>/task/agent", {"usd": 1, "effort": "low"})
    until(lambda: bench.get(f"{CONVERSATIONS}/<handed>").json()["task"]["state"] != "working", 90)
    handed = over(bench, "handed")
    assert "The first hour loses." in handed["requests"][0]["prompt"], "what Claude noted is told to it"
    task = handed["task"]
    assert (task["worker"], task["by"], task["claude"]["via"], task["conclusion"]["conclusion"]) == ("agent", "claude:claude-bench", "claude-bench", "No better hour."), task


def test_what_the_stream_told(bench):
    """Of each request that ended, and of the one that asked; a task's says where the task is."""
    ended = [(said["conversation_id"], said.get("task")) for kind, said in bench.heard if kind == "agent_finished"]
    assert ended == [(bench.own[name], task) for name, task in (
        ("one", None), ("two", None), ("two", None), ("plain", None), ("three", None), ("review", None), ("task", "working"), ("task", "done"), ("claudes", "done"), ("handed", "done"))], ended
    assert [said["question"] for kind, said in bench.heard if kind == "agent_question"] == ["Long or short?"]
    assert {bench.own["run"], bench.own["second"]} <= {said["run_id"] for kind, said in bench.heard if kind == "backtest_finished"}, bench.heard
