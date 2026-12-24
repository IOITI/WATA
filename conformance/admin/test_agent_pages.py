"""
The AI agent's pages: a conversation from its question to its removal, a task, the tasks shared with Claude and what is
refused. Each side asks a stand-in of the Claude API of its own, which answers both alike and calls no tool: those that
do are test_endpoint_agent's.
"""

import json
import os
import random

from conformance.admin import compare
from conformance.fakes.anthropic import Anthropic
from conformance.harness import until
from conformance.reference.agent_core import a_message

SETTINGS = {"admin.ai_agent.enabled": True, "admin.config_edit_enabled": True, "admin.actions_enabled": True}
FOLDER = "/app/var/lib/admin/agent"
# What counts time, or is told of by a clock of each side's own.
NEAR = ("seconds",)
NOWHERE = "c0000000000000000"


def environment(side) -> dict:
    side.anthropic = Anthropic()
    side.anthropic.__enter__()
    draw = random.Random("the pages")
    number = [0]
    side.anthropic.says([{"status": 200, "body": a_message(draw, number, "end_turn", ["text"])}])
    return side.anthropic.environment


def both(bench, name, path, body, status=201):
    """Asked of both, each keeping the id it drew under ``name``; the two answers compared but for it."""
    found = []
    for side in bench.sides:
        answer = side.ask("POST", path, json=body)
        assert answer.status_code == status, f"{side.name} {path}: {answer.status_code} {answer.text}\n{side.service.output()[-3000:]}"
        side.own[name] = answer.json()["id"]
        found.append(compare.read(bench._here(side, answer.text)))
    different = compare.differences(*found, near=NEAR)
    assert not different, f"{path}:\n  " + "\n  ".join(different[:30])


def over(bench, name):
    """Waits until neither side works on the conversation."""
    for side in bench.sides:
        until(lambda: side.ask("GET", f"/api/agent/conversations/<{name}>").json()["status"] not in ("queued", "running"))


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
    bench.ask("POST", f"/api/agent/conversations/{NOWHERE}/requests", json={"prompt": "x"})
    bench.ask("POST", f"/api/agent/conversations/{NOWHERE}/stop")
    bench.ask("POST", f"/api/agent/conversations/{NOWHERE}/retry")


def test_the_bodies_refused(bench):
    for body in ({}, {"prompt": ""}, {"prompt": 5}, {"prompt": "x" * 30_000}, {"prompt": "x", "subject": {"kind": "moon", "id": "1"}},
                 {"prompt": "x", "attach": [{"kind": "run"}]}, {"prompt": "x", "extra": 1}, [],
                 # A subject's id may be as long as LuxAlgo's longest slug, and no longer.
                 {"prompt": "x", "subject": {"kind": "luxalgo", "id": "a" * 121}}, {"prompt": "x", "subject": {"kind": "luxalgo", "id": "a" * 122}}):
        bench.ask("POST", "/api/agent/conversations", json=body)
    for body in ({}, {"goal": "x"}, {"goal": "", "budget": {}}, {"goal": "x", "budget": {"usd": -1, "backtests": 0, "hours": 1}}):
        bench.ask("POST", "/api/agent/tasks", json=body)
    bench.ask("POST", "/api/agent/files", status=422)
    bench.ask("DELETE", "/api/agent/files/f0000000000")
    bench.get("/api/agent/context?model=nothing", status=422)


def test_without_a_key(bench):
    bench.post("/api/agent/conversations", {"prompt": "Why?"}, status=409)
    bench.post("/api/agent/tasks", {"goal": "Find one.", "budget": {"usd": 1, "backtests": 1, "hours": 1}}, status=409)
    bench.ask("PUT", "/api/credentials/anthropic.api", json={"parts": {"key": "sk-ant-of-the-tests-0123456789"}}, status=200)
    bench.get("/api/agent", own=("at",))
    bench.ask("POST", "/api/credentials/anthropic.api/test", status=200, near=("at", "seconds"))
    bench.get("/api/credentials", near=("at", "set_at", "checked_at", "seconds"), own=("fingerprint",))
    for model in ("", "?model=claude-opus-5-5", "?model=claude-haiku-5-5"):
        bench.get(f"/api/agent/context{model}", near=NEAR)
    bench.get("/api/agent/context?model=claude-nothing", status=422)


def test_a_conversation(bench):
    both(bench, "one", "/api/agent/conversations", {"prompt": "What did the last run say?"})
    over(bench, "one")
    one = "/api/agent/conversations/<one>"
    bench.get(one, near=NEAR)
    bench.get(f"{one}/context", near=NEAR)
    bench.get("/api/agent/conversations", near=NEAR)
    bench.get("/api/agent", near=NEAR)
    both_sent = [side.anthropic.messages()[-1].json for side in bench.sides]
    assert both_sent[0]["messages"] == both_sent[1]["messages"]
    assert both_sent[0]["system"] == both_sent[1]["system"]
    assert both_sent[0]["tools"] == both_sent[1]["tools"]
    bench.ask("PATCH", one, json={"title": "A name é"}, status=200, near=NEAR)
    bench.ask("PATCH", one, json={"title": ""})
    bench.ask("POST", f"{one}/feedback", json={"request": 0, "value": "like"})
    bench.ask("POST", f"{one}/feedback", json={"request": 9, "value": "like"})
    bench.ask("POST", f"{one}/stop")
    bench.ask("POST", f"{one}/retry")
    bench.ask("POST", f"{one}/requests", json={"prompt": "And the one before?", "effort": "low"}, near=NEAR)
    over(bench, "one")
    bench.get(one, near=NEAR)
    bench.ask("POST", f"{one}/task/stop")
    bench.ask("POST", f"{one}/task/answer", json={"answer": "yes"})
    bench.ask("POST", f"{one}/proposals/p00000000/apply", json={})
    bench.ask("POST", f"{one}/proposals/p00000000/dismiss")
    bench.ask("POST", f"{one}/proposals/p00000000/preview")


def test_a_file(bench):
    for side in bench.sides:
        answer = side.browser.post("/api/agent/files", files={"file": ("notes é.txt", "a line\nkey sk-ant-REDACTED\n".encode())})
        assert answer.status_code == 201, f"{side.name}: {answer.status_code} {answer.text}"
        side.own["file"] = answer.json()["id"]
        side.said = compare.read(bench._here(side, answer.text))
    assert not compare.differences(bench.python.said, bench.go.said)
    for name, data in (("x.bin", b"\x00\x01"), ("empty.txt", b"")):
        answers = [side.browser.post("/api/agent/files", files={"file": (name, data)}) for side in bench.sides]
        assert answers[0].status_code == answers[1].status_code and answers[0].json() == answers[1].json(), [a.text for a in answers]
    both(bench, "two", "/api/agent/conversations", {"prompt": "Read it.", "attach": [{"kind": "file", "id": "<file>"}]})
    over(bench, "two")
    bench.get("/api/agent/conversations/<two>", near=NEAR)
    bench.get("/api/agent/conversations/<two>/files/<file>")
    bench.get("/api/agent/conversations/<two>/files/f0000000000", status=404)
    for side in bench.sides:  # chosen, then let go
        side.own["let go"] = side.browser.post("/api/agent/files", files={"file": ("a.txt", b"a line")}).json()["id"]
    bench.ask("DELETE", "/api/agent/files/<let go>", status=204)
    bench.ask("DELETE", "/api/agent/files/<let go>", status=404)


def test_the_pause_and_the_tasks(bench):
    bench.post("/api/agent/pause", near=NEAR)
    bench.post("/api/agent/conversations", {"prompt": "Why?"}, status=409)
    bench.post("/api/agent/resume", near=NEAR)
    both(bench, "task", "/api/agent/tasks", {"goal": "Find one.", "budget": {"usd": 0.5, "backtests": 1, "hours": 1}})
    for side in bench.sides:
        until(lambda: side.ask("GET", "/api/agent/conversations/<task>").json()["task"]["state"] != "working", 60)
    bench.get("/api/agent/conversations/<task>", near=NEAR, own=("deadline",))
    bench.get("/api/agent/artefacts", near=NEAR)


def test_what_is_removed(bench):
    for name in ("one", "two", "task"):
        bench.ask("DELETE", f"/api/agent/conversations/<{name}>", status=204)
    bench.get("/api/agent/conversations", near=NEAR)
    bench.get("/api/agent", near=NEAR)
