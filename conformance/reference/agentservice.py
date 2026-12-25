"""
What ``internal/admin/agent/conversations`` must answer: made-up lives of the AI agent's service, played on WATA's own.
Conversations asked and asked again, research tasks and what Claude does on them, restarts, hours that pass: with a
made-up clock, made-up tools and an answer of the Claude API written here. No network: the SDK's transport is answered
in this process.
"""

import asyncio
import hashlib
import json
import logging
import os
import random
import tempfile
import types
import warnings

from conformance.reference import answers
from conformance.reference.agent_core import (
    MODELS, TOOLS, READS, a_message, a_reply, a_tool_answer, without_its_words, words,
)

PACKAGE = "internal/admin/agent/conversations"

SETTINGS = {"enabled": True, "max_running": 1, "max_task_usd": 20.0, "max_task_backtests": 6, "max_task_hours": 12,
            "max_backtests": 3, "max_tool_calls": 8, "keep_days": 30}
# What a session offers of the admin's own reads, in each life.
OFFERED = ("ops_trading_now", "ops_health", "ops_changes", "rule_list", "rule_live_check", "market_days",
           "luxalgo_known")

RUNS = {"r1": {"id": "r1", "name": "Stops at 7 é"}, "r2": {"id": "r2", "name": None}}
DAYS = {"r1": [{"day": "2026-11-30"}, {"day": "2026-12-01"}]}
SCRIPTS = {"s1": {"id": "s1", "name": "Kernel", "version": 3}}
SOURCES = {("s1", 1): "//@version=6\na\nb\nc\n", ("s1", 3): "//@version=6\nplot(close)\n"}
POSITIONS = {"p1": {"position": {"action": "long", "instrument_name": "Turbo L"}}, "p2": {"position": {}}}
JOURNAL = {"2026-12-01": [{"signal_uuid": "u1", "action": "short"}, {"signal_uuid": "u2", "action": None}]}
PAPER = {"live": {"days": [{"day": "2026-12-01", "run_id": "d1", "state": "done", "day_percent": 1.25, "trades": 3},
                           {"day": "2026-11-30", "state": "no_entry"}],
                  "reference": {"run_id": "r1", "name": "ref é"}}}

SUBJECTS = (
    {"kind": "run", "id": "r1"}, {"kind": "run", "id": "r2"}, {"kind": "run", "id": "r1", "day": "2026-12-01"},
    {"kind": "run", "id": "r1", "day": "2026-12-09"}, {"kind": "run", "id": "r2", "day": "2026-12-01"},
    {"kind": "run", "id": "r1", "day": "soon"}, {"kind": "script", "id": "s1"}, {"kind": "script", "id": "s1", "version": 1},
    {"kind": "script", "id": "s1", "version": 9}, {"kind": "position", "id": "p1"}, {"kind": "position", "id": "p2"},
    {"kind": "position", "id": "p9"}, {"kind": "signal", "id": "u1", "day": "2026-12-01"},
    {"kind": "signal", "id": "u2", "day": "2026-12-01"}, {"kind": "signal", "id": "u9", "day": "2026-12-01"},
    {"kind": "signal", "id": "u1"}, {"kind": "day", "id": "2026-12-01"}, {"kind": "day", "id": "2026-11-30"},
    {"kind": "day", "id": "2026-11-27"}, {"kind": "day", "id": "monday"}, {"kind": "briefing", "id": "2026-12-02"},
    {"kind": "incident", "id": "trader_health", "at": "2026-12-01 10:00"}, {"kind": "incident", "id": "x", "at": "10:00"},
    {"kind": "change", "id": "0a1b2c3d", "label": "a change é", "change": {"of": "config", "changes": [{"path": "a.b"}]}},
    {"kind": "change", "id": "0a1b2c3d", "label": "x", "change": {"of": "other"}},
    {"kind": "change", "id": "nope", "label": "x", "change": {"of": "rule"}},
    {"kind": "draft", "id": "0a1b2c3e", "script_id": "s1", "base_version": 1},
    {"kind": "draft", "id": "0a1b2c3e", "script_id": "s1", "base_version": 7},
    {"kind": "nothing", "id": "x"}, {"kind": "run", "id": ""}, {"kind": "rule", "id": "k1"},
    {"kind": "rule", "id": "k9"}, {"kind": "luxalgo", "id": "smart-money"}, {"kind": "luxalgo", "id": "long"},
    {"kind": "luxalgo", "id": "cut"}, {"kind": "luxalgo", "id": "gone"}, {"kind": "luxalgo", "id": "down"},
    {"kind": "luxalgo", "id": "Bad Slug"},
)
# The files staged: a name and what it holds.
STAGED = (("notes é.txt", "a line\nkey sk-ant-REDACTED\n"), ("day.png", "\x89PNG\r\n\x1a\nxxxx"),
          ("sheet.pdf", "%PDF-1.7\n"), ("program.bin", "\x00\x01"), ("s.pine", "//@version=6\n"), ("empty.txt", ""))


def luxalgo_answer(arguments):
    slug = arguments["arguments"]["slug"]
    if arguments["tool"] == "library_get_indicator":
        return json.dumps({"slug": slug, "name": "SM é", "author": "A", "family": "f", "date_displayed": None,
                           "url": "u", "concepts": ["c"], "body_markdown": "w\u00e9 " * (3000 if slug == "long" else 3)},
                          ensure_ascii=False)
    return json.dumps({"available": True, "complete": slug != "long", "source":
                       "//@version=6\n// © LuxAlgo\n// CC BY-NC-SA 4.0\nplot(close)\n", "chart_url": "v"},
                      ensure_ascii=False)


class Names:
    """The conversations' ids, drawn at random, named in the order they were made."""

    def __init__(self):
        self.known = []
        self.files = []

    def said(self, text: str) -> str:
        for number, identity in enumerate(self.files):
            text = text.replace(identity, f"file-{number}")
        for number, identity in enumerate(self.known):
            text = text.replace(identity, f"conversation-{number}")
        return without_its_words(text, TOOLS)


def an_attachment(draw, state):
    found = [dict(entry) for entry in draw.sample(SUBJECTS[:12] + SUBJECTS[-8:], draw.choice([1, 1, 1, 2, 3, 6]))]
    if state["files"] and draw.random() < 0.7:
        found = [{"kind": "file", "id": draw.randrange(state["files"])}, *found[:draw.choice([0, 0, 1, 4])]]
    elif draw.random() < 0.1:
        found = [{"kind": "file", "id": 99}]
    return found


def a_step(draw, number: list, state: dict) -> dict:
    """The next thing that happens, chosen knowing what there is."""
    conversations, queued = state["conversations"], state["queued"]

    def one(task=False):
        if not conversations or draw.random() < 0.03:
            return 99
        among = state["tasks"] if task and state["tasks"] and draw.random() < 0.85 else range(len(conversations))
        return draw.choice(list(among)) if draw.random() < 0.5 else list(among)[-1]

    if queued and draw.random() < 0.45:
        replies = []
        turns = draw.randint(1, 3)
        for turn in range(turns):
            replies += a_reply(draw, number, turn == turns - 1)
        replies += [{"status": 200, "body": a_message(draw, number, "end_turn", ["text"])}]
        given = []
        for _ in range(5):
            answer = a_tool_answer(draw, number, "backtest" if draw.random() < 0.3 else "read")
            answer.pop("picture", None)
            answer.pop("picture_title", None)
            chance = draw.random()
            if chance < 0.2:
                answer["task_done"] = {"conclusion": words(draw), "runs_kept": ["r1"], "next_steps": words(draw, 3)}
            elif chance < 0.35:
                answer["question"] = {"question": words(draw), "choices": draw.choice([["a", "b"], None])}
            given.append(answer)
        return {"op": "work", "replies": replies, "answers": given}
    if state["paused"] and draw.random() < 0.4:
        return {"op": "pause", "paused": False}
    if state["asking"] and draw.random() < 0.3:
        return {"op": "answer", "conversation": draw.choice(state["asking"]), "prompt": words(draw)}
    if state["queued"] and draw.random() < 0.08:
        return {"op": "restart", "running": draw.random() < 0.6}
    if draw.random() < 0.08:
        return {"op": "stage", "file": draw.randrange(len(STAGED))}
    if draw.random() < 0.05:
        day = draw.choice(["2026-11-30", "2026-12-01", "2026-12-02"])
        if draw.random() < 0.5:
            return {"op": "debrief", "day": day}
        return {"op": "job", "day": day, "kind": draw.choice(["briefing", "skeptic"]),
                "read_only": draw.random() < 0.5, "max_usd": draw.choice([0.001, 0.3, 50.0]),
                "backtests": draw.choice([0, 9])}
    if draw.random() < 0.02:
        return {"op": "prune"}
    kind = draw.choices(
        ["create", "task", "ask", "retry", "stop", "stop_task", "answer", "expire", "rename", "remove", "feedback",
         "pause", "claude_new", "claude_take", "claude_note", "claude_room", "claude_ran", "claude_done", "claude_expire",
         "hand", "restart", "read", "claude_read", "list", "state", "context", "models", "nothing"],
        [14, 10, 12, 2, 4, 4, 5, 2, 1, 1, 2, 2, 5, 6, 4, 3, 4, 5, 2, 3, 3, 6, 5, 2, 2, 3, 1, 3])[0]
    step = {"op": kind}
    if kind in ("create", "task"):
        subject = draw.choice(SUBJECTS) if draw.random() < 0.5 else None
        step.update(subject=subject, prompt=draw.choice([words(draw), words(draw), "", "  é  ", "x" * 8001]),
                    model=draw.choice([None, None, *MODELS, "gpt"]), effort=draw.choice([None, None, "low", "max", "huge"]))
        if kind == "task":
            step["budget"] = draw.choice([
                {"usd": 2.0, "backtests": 3, "hours": 2.0}, {"usd": 0.5, "backtests": 0, "hours": 0.5},
                {"usd": 20.0, "backtests": 6, "hours": 12.0}, {"usd": 1.234, "backtests": 1, "hours": 1.0},
                {"usd": 2.0, "backtests": 3, "hours": 2.0}, {"usd": 30.0, "backtests": 3, "hours": 2.0},
                {"usd": 2.0, "backtests": 9, "hours": 2.0}, {"usd": 2.0, "backtests": 3, "hours": 99.0}])
        elif draw.random() < 0.3:
            step["attach"] = an_attachment(draw, state)
    elif kind in ("ask", "answer"):
        step.update(conversation=one(kind == "answer"), prompt=draw.choice([words(draw), words(draw), words(draw), "", "y" * 2001]))
        if kind == "ask":
            step.update(model=draw.choice([None, None, *MODELS]), effort=draw.choice([None, None, "low"]),
                        attach=an_attachment(draw, state) if draw.random() < 0.3 else None)
    elif kind in ("retry", "stop", "stop_task", "remove", "claude_take", "read", "claude_done", "claude_note",
                  "claude_room", "claude_ran", "claude_read", "hand", "context", "rename", "feedback"):
        step["conversation"] = one(kind.startswith("claude") or kind in ("stop_task", "hand"))
        if kind == "claude_note":
            step["text"] = draw.choice([words(draw), "", "z" * 4001, words(draw, 40)])
        if kind == "claude_room":
            step["backtest"] = draw.random() < 0.7
        if kind == "claude_ran":
            step["run"] = draw.choice(["20261201-101010-abcdef", f"20261201-101010-{draw.randrange(16**6):06x}", "../x"])
            step["tool"] = draw.choice(["backtest_start", "backtest_derive"])
        if kind == "claude_done":
            step.update(conclusion=draw.choice([words(draw), words(draw), ""]), next_steps=draw.choice(["", words(draw)]),
                        runs_kept=draw.choice([[], ["20261201-101010-abcdef"], ["no"]]),
                        hypotheses=draw.choice([None, None, [], [{"title": "T é", "hypothesis": "h", "family": "f"}]]))
        if kind == "claude_read":
            step["part"] = draw.choice(["task", "task", "conversation", "journal", "nothing"])
            step["offset"] = draw.choice([0, 0, 1, 500])
        if kind == "hand":
            step["usd"] = draw.choice([None, 1.0, 2.5, 0.1, 99.0])
        if kind == "rename":
            step["title"] = draw.choice([words(draw), "", "t" * 300])
        if kind == "feedback":
            step.update(request=draw.choice([0, 0, 1, 7]), value=draw.choice(["like", "dislike", None]))
        if kind == "context":
            step["model"] = draw.choice([None, *MODELS])
    elif kind == "pause":
        step["paused"] = not state["paused"] and draw.random() < 0.5
    elif kind == "claude_new":
        step.update(goal=draw.choice([words(draw), words(draw), words(draw), ""]), backtests=draw.choice([0, 3, 6, 9]),
                    hours=draw.choice([0.5, 2, 12, 99]), usd=draw.choice([0, 0, 2.0, 99.0]),
                    follows=one() if draw.random() < 0.25 else None)
    elif kind == "list":
        step["subject"] = draw.choice([None, "run:r1", "day:2026-12-01", "script:s1"])
    return step


# ── what stands around the service ──

class LuxAlgo:
    async def indicator(self, slug):
        if slug == "down":
            raise OSError("no answer")
        return None if slug == "gone" else {"name": "SM é" if slug == "smart-money" else None}


class Rules:
    def __init__(self, scripts):
        pass

    def rule(self, identity):
        from src.admin.ta_rules import RuleNotFound

        if identity != "k1":
            raise RuleNotFound(f"No rule {identity!r}")
        return {"id": "k1", "name": "The breakout é"}


class Queries:
    async def position_record(self, identity):
        return POSITIONS.get(identity)

    async def journal_between(self, first, last):
        return JOURNAL.get(first.isoformat(), [])


class Backtests:
    def get(self, identity):
        from src.admin.backtests import UnknownRun

        if identity not in RUNS:
            raise UnknownRun(f"No run {identity}")
        return RUNS[identity]

    def days(self, identity):
        from src.admin.errors import NotPossible

        if identity not in DAYS:
            raise NotPossible("no results")
        return DAYS[identity]

    def paper(self, with_reports=True):
        return PAPER


class Scripts:
    def script(self, identity):
        from src.admin.ta_scripts import ScriptNotFound

        if identity not in SCRIPTS:
            raise ScriptNotFound(f"No script {identity}")
        return SCRIPTS[identity]

    def source(self, identity, version):
        return SOURCES[identity, version]


async def play(draw, root: str, steps_wanted: int, names: Names) -> dict:
    import anthropic
    import httpx2

    from src.admin.agent import loop, provider as claude, service as module
    from src.admin.agent.settings import AgentSettings
    from src.admin.agent.store import ConversationStore
    from src.admin.agent.tools import ToolAnswer
    from src.admin.agent.verdicts import VerdictStore

    now = [1_796_200_000.0]
    bodies, published, asked_of_tools = [], [], []
    replies: list = []
    answered_with: list = []
    number = [0]
    loop.time = types.SimpleNamespace(monotonic=lambda: 0.0)

    def answered(request):
        path = request.url.path
        if request.method == "GET":
            model = path.rsplit("/", 1)[1]
            if model.endswith("haiku-5-5"):
                return httpx2.Response(404, json={"type": "error", "error": {"type": "not_found_error", "message": "no"}},
                                       headers={"x-should-retry": "false"})
            return httpx2.Response(200, json={
                "id": model, "type": "model", "display_name": "D " + model, "created_at": "2026-01-01T00:00:00Z",
                "max_input_tokens": 400_000, "max_tokens": 64_000,
                "capabilities": {"effort": {"supported": True, "low": {"supported": True}, "high": {"supported": True},
                                            "max": {"supported": False}},
                                 "image_input": {"supported": "fable" not in model}, "pdf_input": {"supported": True}}})
        said = f"{request.headers.get('anthropic-beta')} {names.said(request.content.decode())}"
        bodies.append(hashlib.sha256(said.encode()).hexdigest()[:24])
        if path.endswith("count_tokens"):
            return httpx2.Response(200, json={"input_tokens": len(said) // 7})
        reply = replies.pop(0) if len(replies) > 1 else replies[0]
        kind = "text/event-stream" if reply["status"] == 200 else "application/json"
        return httpx2.Response(reply["status"], content=reply["body"].encode(),
                               headers={"content-type": kind, "x-should-retry": "false"})

    claude._client = lambda key: anthropic.AsyncAnthropic(
        api_key=key, max_retries=0,
        http_client=anthropic.DefaultAsyncHttpxClient(transport=httpx2.MockTransport(answered)))

    async def key():
        return "test-key"

    class Session:
        def __init__(self, conversation_id):
            self.conversation_id = conversation_id

        async def __aenter__(self):
            return self

        async def __aexit__(self, *_):
            return False

        def offers(self, name):
            return name in OFFERED

        async def call(self, name, arguments, request, progress=None, stopping=None):
            if not isinstance(arguments, dict) or "k" not in arguments:
                said = json.dumps(arguments, ensure_ascii=False)
                asked_of_tools.append(f"{name} {said} {request}")
                if name == "luxalgo_call":
                    return ToolAnswer(text=luxalgo_answer(arguments), is_error=arguments["arguments"]["slug"] == "cut")
                return ToolAnswer(text=f"<{name} {said}>", is_error=name == "ops_health")
            k = arguments["k"]
            answer = dict(answered_with[k % len(answered_with)])
            answer.pop("stop", None)
            if name in READS:
                # Reads run together: what each takes says in which order they end.
                await asyncio.sleep(0.025 * (4 + (4 - k) % 5))
            if answer.pop("raises", False):
                raise KeyError("x")
            waiting = answer.pop("waiting", None)
            if waiting and progress:
                progress(waiting)
            return ToolAnswer(**answer)

    module.RuleStore = Rules

    class Tools:
        luxalgo = LuxAlgo()

        def definitions(self):
            return TOOLS

        def is_read(self, name):
            return name in READS

        def session(self, conversation_id, task=False, read_only=False):
            return Session(conversation_id)

    class NoProposals:
        pass

    def clock():
        return now[0]

    async def brief(meta):
        return None

    def made():
        service = module.AgentService(
            settings=AgentSettings.from_config(SETTINGS), store=ConversationStore(root),
            provider=claude.ClaudeProvider(key), tools=Tools(), proposals=NoProposals(), backtests=Backtests(),
            scripts=Scripts(), key=key, publish=lambda kind, **data: published.append(
                names.said(f"{kind} {json.dumps(data, ensure_ascii=False)}")),
            clock=clock, queries=Queries(), verdicts=VerdictStore(root),
            brief=lambda meta: f"BRIEF of {(meta.get('task') or {}).get('by')}")
        service._started = True
        service._refresh_soon = lambda: None
        return service

    service = made()

    async def work():
        cid, resumed = service._queue.get_nowait()
        service._queued.discard(cid)
        try:
            await service._work(cid, resumed)
        except module.UnknownConversation:
            pass
        except Exception:
            service.store.update_meta(cid, status="failed", error="Unexpected error: the admin's log has "
                                      "the details", updated_at=module.stamp(clock()))
        finally:
            service._working.discard(cid)
            if cid not in service._queued:
                service._stopping.discard(cid)
            service._pending.pop(cid, None)
            service._changed(cid)

    state = {"conversations": names.known, "queued": False, "tasks": [], "paused": False, "asking": [], "files": 0}
    steps = []
    for _ in range(steps_wanted):
        now[0] += draw.choice((1, 1, 2, 7, 60, 600, 600, 3600, 5 * 3600, 3 * 86400))
        state["queued"] = service._queue.qsize() > 0
        state["paused"] = service.store.pause() is not None
        state["tasks"], state["asking"] = [], []
        state["files"] = len(names.files)
        for at, identity in enumerate(names.known):
            try:
                task = service.store.meta(identity).get("task")
                if task:
                    state["tasks"].append(at)
                    if task.get("question"):
                        state["asking"].append(at)
            except module.UnknownConversation:
                pass
        step = a_step(draw, number, state)
        kind = step["op"]

        def which():
            at = step["conversation"]
            return names.known[at] if at is not None and at < len(names.known) else "20200101-000000-000000"

        def attached(given):
            if not given:
                return given
            return [{**entry, "id": names.files[entry["id"]] if entry["id"] < len(names.files) else "f0000000000"}
                    if entry["kind"] == "file" else entry for entry in given]

        async def did():
            nonlocal service
            if kind == "stage":
                name, data = STAGED[step["file"]]
                said = service.uploads.stage(name, data.encode("latin-1", "replace"))
                names.files.append(said["id"])
                return said
            if kind == "debrief":
                return await service.create({"kind": "day", "id": step["day"]}, "Debrief it", "debrief",
                                            debrief={"day": step["day"], "max_usd": 0.5})
            if kind == "job":
                return await service.create(
                    {"kind": "briefing", "id": step["day"]}, "Brief it", step["kind"],
                    job={"kind": step["kind"], "day": step["day"], "max_usd": step["max_usd"],
                         "backtests": step["backtests"], "read_only": step["read_only"], "title": f"Job é {step['day']}"})
            if kind == "prune":
                service._prune()
                return None
            if kind == "work":
                replies[:] = step["replies"]
                answered_with[:] = step["answers"]
                await work()
                return None
            if kind == "create":
                return await service.create(step["subject"], step["prompt"], "203.0.113.7", step["model"], step["effort"],
                                            attach=attached(step.get("attach")))
            if kind == "task":
                return await service.create_task(step["prompt"], step["subject"], "203.0.113.7", step["budget"],
                                                 step["model"], step["effort"])
            if kind == "ask":
                return await service.ask(which(), step["prompt"], "203.0.113.7", step["model"], step["effort"],
                                         attach=attached(step["attach"]))
            if kind == "answer":
                return service.answer_question(which(), step["prompt"], "203.0.113.7")
            if kind == "retry":
                return service.retry(which())
            if kind == "stop":
                return service.stop(which())
            if kind == "stop_task":
                return service.stop_task(which(), "203.0.113.7")
            if kind == "expire":
                return service.expire_questions()
            if kind == "rename":
                return service.rename(which(), step["title"])
            if kind == "remove":
                return service.remove(which())
            if kind == "feedback":
                return service.feedback(which(), step["request"], step["value"])
            if kind == "pause":
                return service.set_pause(step["paused"], "203.0.113.7")
            if kind == "claude_new":
                follows = step["follows"]
                if follows is not None:
                    follows = names.known[follows] if follows < len(names.known) else "20200101-000000-000000"
                return service.new_claude_task(step["goal"], step["backtests"], step["hours"], "desk é", step["usd"], follows)
            if kind == "claude_take":
                return service.claude_take(which(), "desk")
            if kind == "claude_note":
                return service.claude_note(which(), step["text"], "desk")
            if kind == "claude_room":
                return service.claude_room(which(), "desk", step["backtest"])
            if kind == "claude_ran":
                return service.claude_ran(which(), step["run"], step["tool"], "desk")
            if kind == "claude_done":
                return service.claude_done(which(), step["conclusion"], step["runs_kept"], step["next_steps"],
                                           step["hypotheses"], "desk")
            if kind == "claude_expire":
                return service.expire_claude_tasks()
            if kind == "claude_read":
                return service.claude_task(which(), step["part"], step["offset"])
            if kind == "hand":
                return await service.hand_to_agent(which(), step["usd"], "203.0.113.7")
            if kind == "restart":
                if step.get("running") and service._queue.qsize():
                    cid, _ = service._queue.get_nowait()
                    service.store.update_meta(cid, status="running")
                service = made()
                service._recover()
                return None
            if kind == "read":
                return service.conversation(which())
            if kind == "list":
                return {"items": service.conversations(step["subject"]), "claude": service.claude_tasks()}
            if kind == "state":
                said = service.state()
                return {**said, "waiting": service.waiting_questions()}
            if kind == "context":
                return await service.context(which(), step["model"])
            if kind == "models":
                await service.refresh_models()
                return None
            return service.artefacts()

        step["at"] = now[0]
        try:
            gave = await did()
        except module.UnknownConversation:
            step["refused"] = ["unknown", ""]
        except Exception as error:
            step["refused"] = [type(error).__name__, names.said(str(error))]
        else:
            if isinstance(gave, dict) and kind in ("create", "task", "claude_new", "debrief", "job") or (
                    kind == "claude_new" and isinstance(gave, dict)):
                identity = gave.get("id") or (gave.get("task") or {}).get("id")
                if identity and identity not in names.known:
                    names.known.append(identity)
            step["gave"] = names.said(json.dumps(gave, ensure_ascii=False, default=str))
        step["published"] = list(published)
        published.clear()
        step["tools"] = [names.said(line) for line in asked_of_tools]
        asked_of_tools.clear()
        step["bodies"] = list(bodies)
        bodies.clear()
        step["queued"] = service._queue.qsize()
        steps.append(step)

    files = {}
    for folder, _, found in os.walk(root):
        for name in found:
            path = os.path.join(folder, name)
            # A file of any bytes is read as latin-1, so that a JSON can carry it.
            with open(path, encoding="latin-1" if name.endswith(".bin") else "utf-8", newline="") as in_file:
                files[names.said(os.path.relpath(path, root))] = names.said(in_file.read())
    return {"steps": steps, "files": dict(sorted(files.items()))}


def twice_paid(steps: list[dict]) -> bool:
    """Whether a request that may have cost something was taken up again: Python then counts it twice, and Go once (its own test)."""
    given = [json.loads(step["gave"]) for step in steps if step["op"] == "retry" and "gave" in step]
    return any(isinstance(gave, dict) and gave.get("cost_usd") for gave in given)


@answers(PACKAGE, "lives", count=2)
def lives(draw: random.Random, count: int):
    logging.getLogger("src.admin").setLevel(logging.CRITICAL + 1)
    from src.admin.agent import loop, provider

    warnings.filterwarnings("ignore", message="Pydantic serializer warnings")
    before = loop.time, provider._client
    try:
        told = 0
        while told < count:
            names = Names()
            with tempfile.TemporaryDirectory() as root:
                played = asyncio.run(play(draw, root, 60, names))
            if not twice_paid(played["steps"]):
                yield {"life": json.dumps(played)}
                told += 1
    finally:
        loop.time, provider._client = before
