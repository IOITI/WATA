"""
The AI agent's pages: a conversation from its question to its removal, a file it is given, a task, and what is refused. The
stand-in of the Claude API answers in words and calls no tool: those that do are test_endpoint_agent's.
"""

import time

from conformance.admin.test_endpoint_agent import CONVERSATIONS, keep, over, with_its_key
from conformance.fakes.anthropic import Anthropic
from conformance.harness import until

SETTINGS = {"admin.ai_agent.enabled": True, "admin.config_edit_enabled": True, "admin.actions_enabled": True}
SAID = "On twelve days, à peine."
NOWHERE = "c0000000000000000"


def environment(bench) -> dict:
    bench.anthropic = bench.beside.enter_context(Anthropic())
    bench.anthropic.says([bench.anthropic.turn(SAID)])
    return bench.anthropic.environment


def test_nothing_yet(bench):
    bench.get("/api/agent")
    bench.get("/api/agent/conversations")
    bench.get("/api/agent/artefacts")
    bench.get("/api/agent/verdicts")
    bench.get("/api/agent/verdicts?about=run%3Aabc&about=rule%3Ax")
    bench.get(f"/api/agent/conversations/{NOWHERE}", status=404)
    bench.get("/api/agent/conversations/nothing", status=404)
    bench.get(f"/api/agent/conversations/{NOWHERE}/stream", status=404)
    bench.ask("PATCH", f"/api/agent/conversations/{NOWHERE}", json={"title": "x"}, status=404)
    bench.ask("DELETE", f"/api/agent/conversations/{NOWHERE}", status=404)
    bench.ask("POST", f"/api/agent/conversations/{NOWHERE}/requests", json={"prompt": "x"}, status=409)  # no key yet
    bench.ask("POST", f"/api/agent/conversations/{NOWHERE}/stop", status=404)
    bench.ask("POST", f"/api/agent/conversations/{NOWHERE}/retry", status=404)


def test_the_bodies_refused(bench):
    # A subject's id may be as long as LuxAlgo's longest slug, and no longer.
    for body in ({}, {"prompt": 5}, {"prompt": "x" * 30_000}, {"prompt": "x", "attach": [{"kind": "run"}]}, [], {"prompt": "x", "subject": {"kind": "luxalgo", "id": "a" * 122}}):
        bench.ask("POST", "/api/agent/conversations", json=body, status=422)
    for body in ({"prompt": ""}, {"prompt": "x", "subject": {"kind": "moon", "id": "1"}}, {"prompt": "x", "extra": 1}, {"prompt": "x", "subject": {"kind": "luxalgo", "id": "a" * 121}}):
        assert "No Claude API key is set" in bench.ask("POST", "/api/agent/conversations", json=body, status=409).text
    for body in ({}, {"goal": "x"}, {"goal": "", "budget": {}}, {"goal": "x", "budget": {"usd": -1, "backtests": 0, "hours": 1}}):
        bench.ask("POST", "/api/agent/tasks", json=body, status=422)
    bench.ask("POST", "/api/agent/files", status=422)
    bench.ask("DELETE", "/api/agent/files/f0000000000", status=404)
    bench.get("/api/agent/context?model=nothing", status=422)


def test_without_a_key(bench):
    bench.post("/api/agent/conversations", {"prompt": "Why?"}, status=409)
    bench.post("/api/agent/tasks", {"goal": "Find one.", "budget": {"usd": 1, "backtests": 1, "hours": 1}}, status=409)
    with_its_key(bench)
    bench.get("/api/agent")
    bench.ask("POST", "/api/credentials/anthropic.api/test", status=200)
    bench.get("/api/credentials")
    for model in ("", "?model=claude-opus-5-5", "?model=claude-haiku-5-5"):
        bench.get(f"/api/agent/context{model}")
    bench.get("/api/agent/context?model=claude-nothing", status=422)
    # What is refused once there is one.
    assert bench.post(CONVERSATIONS, {"prompt": ""}, status=422).json()["detail"] == "Ask the agent something"
    assert "A conversation is about a run, a script," in bench.post(CONVERSATIONS, {"prompt": "x", "subject": {"kind": "moon", "id": "1"}}, status=422).text
    assert "LuxAlgo's tools are switched off" in bench.post(CONVERSATIONS, {"prompt": "x", "subject": {"kind": "luxalgo", "id": "a" * 121}}, status=409).text


def test_a_conversation(bench):
    keep(bench, "one", CONVERSATIONS, {"prompt": "What did the last run say?"})
    said, one = over(bench, "one"), f"{CONVERSATIONS}/<one>"
    [asked] = said["requests"]
    assert (said["title"], said["status"], asked["status"], asked["answer"]["text"]) == ("What did the last run say?", "idle", "done", SAID), said
    [listed] = bench.get(CONVERSATIONS).json()["items"]
    assert (listed["id"], listed["cost_usd"], listed["outcome"]) == (bench.own["one"], said["cost_usd"], "done"), listed
    state = bench.get("/api/agent").json()
    assert (state["conversations"], state["month"]["spent_usd"], state["under_way"], state["key"]) == (1, said["cost_usd"], [], True), state
    counted = bench.get(f"{one}/context").json()
    assert counted["how"] == "counted" and counted["last"]["usd"] == said["cost_usd"] and next(part["count"] for part in counted["parts"] if part["id"] == "tools") > 40, counted
    # What the API was sent: the question last, with the limits of a request, and the tools.
    sent = bench.anthropic.messages()[-1].json
    question, limits = sent["messages"]
    assert (question["role"], question["content"][-1]["text"], limits["role"]) == ("user", "What did the last run say?", "system") and "This request may make up to 60 tool calls" in limits["content"], sent["messages"]
    assert sent["model"] == said["model"] and sent["stream"] is True and "You are the research assistant inside WATA's admin." in sent["system"][0]["text"], sent["system"]
    assert {"status", "backtest_start", "ops_health", "task_done", "memory_save"} <= {tool["name"] for tool in sent["tools"]}

    assert bench.ask("PATCH", one, json={"title": "A name é"}, status=200).json()["title"] == "A name é"
    bench.ask("PATCH", one, json={"title": ""}, status=422)
    bench.post(f"{one}/feedback", {"request": 0, "value": "like"}, status=204)
    bench.post(f"{one}/feedback", {"request": 9, "value": "like"}, status=422)
    bench.post(f"{one}/stop", status=409)
    bench.post(f"{one}/retry", status=409)
    bench.post(f"{one}/requests", {"prompt": "And the one before?", "effort": "low"})
    first, second = over(bench, "one")["requests"]
    assert (first["feedback"], second["prompt"], second["effort"], second["answer"]["text"]) == ("like", "And the one before?", "low", SAID), (first, second)
    # The turns before are sent again as they were.
    assert bench.anthropic.messages()[-1].json["messages"][:2] == sent["messages"], bench.anthropic.messages()[-1].json["messages"]
    bench.post(f"{one}/task/stop", status=422)
    bench.post(f"{one}/task/answer", {"answer": "yes"}, status=409)
    bench.post(f"{one}/proposals/p00000000/apply", {}, status=422)
    bench.post(f"{one}/proposals/p00000000/dismiss", status=422)
    bench.post(f"{one}/proposals/p00000000/preview", status=422)


def test_a_file(bench):
    def sent(name: str, content: bytes, status: int = 201) -> dict:
        return bench.ask("POST", "/api/agent/files", files={"file": (name, content)}, status=status).json()

    file = sent("notes é.txt", b"a line\nkey sk-ant-api03-abcdefghijklmnopqrstuvwxyz\n")
    assert (file["name"], file["type"], file["masked"]) == ("notes é.txt", "text", 1), file
    bench.own["file"], masked = file["id"], "a line\nkey sk-ant-***\n"
    assert "Attach an image" in sent("x.bin", b"\x00\x01", 422)["detail"] and "empty" in sent("empty.txt", b"", 422)["detail"]
    keep(bench, "two", CONVERSATIONS, {"prompt": "Read it.", "attach": [{"kind": "file", "id": "<file>"}]})
    assert [one["id"] for one in over(bench, "two")["requests"][0]["attached"]] == [file["id"]]
    [document] = [block for block in bench.anthropic.messages()[-1].json["messages"][0]["content"] if block["type"] == "document"]
    assert (document["title"], document["source"]["data"]) == ("notes é.txt", masked), document
    assert bench.get(f"{CONVERSATIONS}/<two>/files/<file>").text == masked
    bench.get(f"{CONVERSATIONS}/<two>/files/f0000000000", status=404)
    # chosen, then let go
    bench.own["let go"] = sent("a.txt", b"a line")["id"]
    bench.ask("DELETE", "/api/agent/files/<let go>", status=204)
    bench.ask("DELETE", "/api/agent/files/<let go>", status=404)


def test_the_pause_and_the_tasks(bench):
    bench.post("/api/agent/pause")
    assert "The AI agent is paused" in bench.post(CONVERSATIONS, {"prompt": "Why?"}, status=409).text
    bench.post("/api/agent/resume")
    keep(bench, "task", "/api/agent/tasks", {"goal": "Find one.", "budget": {"usd": 0.5, "backtests": 1, "hours": 1}})
    bench.post("/api/agent/pause")

    def held() -> bool:
        """Its next request waits, and nothing more is asked of the API."""
        asked = len(bench.anthropic.messages())
        time.sleep(0.5)
        return bench.get(f"{CONVERSATIONS}/<task>").json()["status"] == "queued" and len(bench.anthropic.messages()) == asked

    until(held, 60)  # once the request under way is over
    assert held() and bench.get(f"{CONVERSATIONS}/<task>").json()["task"]["state"] == "working", "the pause ends no task"
    bench.post("/api/agent/resume")
    until(lambda: bench.get(f"{CONVERSATIONS}/<task>").json()["task"]["state"] != "working", 60)
    # It never says that it is done: it is asked again as long as it may be.
    ended = over(bench, "task")
    assert (ended["task"]["state"], ended["task"]["requests"], len(ended["requests"])) == ("ended", 30, 30) and "it made 30 requests" in ended["task"]["ended_because"], ended["task"]
    assert bench.get("/api/agent/artefacts").json() == {"items": []}


def test_what_is_removed(bench):
    for name in ("one", "two", "task"):
        bench.ask("DELETE", f"{CONVERSATIONS}/<{name}>", status=204)
        bench.get(f"{CONVERSATIONS}/<{name}>", status=404)
    assert bench.get(CONVERSATIONS).json()["items"] == []
    state = bench.get("/api/agent").json()
    assert state["conversations"] == 0 and state["month"]["spent_usd"] > 0, "what was spent stays"
    assert list(bench.files("/app/var/lib/admin/agent")) == ["research_queue.json", "spend.jsonl"]
