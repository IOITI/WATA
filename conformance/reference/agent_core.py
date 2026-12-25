"""
The AI agent's core (src/admin/agent): whole made-up conversations played by the loop against an answer of the Claude API
written here, as the SDK reads it, and tools written here; what is asked of the API, byte for byte, and what is kept in
the files. No network: the SDK's transport is answered in this process.
"""

import asyncio
import hashlib
import json
import random
import re
import tempfile
import types
import warnings

from conformance.reference import answers

# Made-up words, with what a JSON or a line of a file may be cut at.
WORDS = ["momentum", "le", "été", "€", "😀", "a\u2028b", "c\u2029d", "e\u0085f", "<&>", '"q"', "back\\slash", "tab\there",
         "line\nbreak", "\x7f", "\x01", "ÿ", "日本"]


def words(draw, most=12) -> str:
    return " ".join(draw.choice(WORDS) for _ in range(draw.randint(1, most)))


def value(draw, deep=0):
    kind = draw.randint(0, 8 if deep < 2 else 5)
    if kind == 0:
        return draw.choice([None, True, False])
    if kind == 1:
        return draw.choice([0, -7, 12345678901234567890, 1.0, -0.5, 1e-7, 1e22, 3.14])
    if kind <= 5:
        return words(draw, 4)
    if kind == 6:
        return [value(draw, deep + 1) for _ in range(draw.randint(0, 3))]
    return {draw.choice(["a", "b", "run_id", "é", "z z"]): value(draw, deep + 1) for _ in range(draw.randint(0, 3))}


def pieces(draw, text: str) -> list:
    cuts = sorted(draw.sample(range(len(text) + 1), min(draw.randint(0, 6), len(text) + 1)))
    return [text[a:b] for a, b in zip([0, *cuts], [*cuts, len(text)])]


TOOLS = [{"name": name, "description": f"{name}: {name} é <", "input_schema": {
    "type": "object", "properties": {"a": {"type": "string"}, "n": {"type": "number", "minimum": 0.5}}}}
    for name in ("read_one", "read_two", "read_three", "read_four", "write_one", "backtest_start", "backtest_derive",
                 "memory_save", "luxalgo_call")]
READS = {"read_one", "read_two", "read_three", "read_four"}
MODELS = ["claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5", "claude-fable-5-2"]


def a_usage(draw) -> dict:
    size = lambda: draw.choice([0, 3, 900, 60_000, 120_000])
    usage = {"input_tokens": size(), "output_tokens": size()}
    if draw.random() < 0.7:
        usage["cache_read_input_tokens"] = size()
        usage["cache_creation_input_tokens"] = size()
    if draw.random() < 0.4:
        usage["cache_creation"] = {"ephemeral_1h_input_tokens": size(), "ephemeral_5m_input_tokens": size()}
    if draw.random() < 0.3:
        usage["output_tokens_details"] = {"thinking_tokens": size()}
    if draw.random() < 0.3:
        usage["service_tier"] = "standard"
        usage["server_tool_use"] = None
    if draw.random() < 0.2:
        usage["later_field"] = {"x": None, "y": 1.5}
    return usage


def a_block(draw, kind: str, number: list) -> tuple[dict, list]:
    """A block as it starts, and its deltas."""
    number[0] += 1
    if kind == "text":
        block = {"type": "text", "text": ""} if draw.random() < 0.8 else {"text": "", "citations": None, "type": "text"}
        return block, [{"type": "text_delta", "text": piece} for piece in pieces(draw, words(draw, 10))]
    if kind == "thinking":
        deltas = [{"type": "thinking_delta", "thinking": piece} for piece in pieces(draw, words(draw, 6))]
        return ({"type": "thinking", "thinking": "", "signature": ""},
                deltas + [{"type": "signature_delta", "signature": f"sig{number[0]}+/="}])
    if kind == "redacted":
        return {"type": "redacted_thinking", "data": f"red{number[0]}"}, []
    if kind == "unknown":
        return {"type": "later_block", "x": None, "y": [value(draw)], "z": words(draw, 2)}, []
    name = draw.choice([tool["name"] for tool in TOOLS] + ["read_one", "read_two", "write_one"])
    given = {key: value(draw) for key in draw.sample(["a", "n", "why", "é"], draw.randint(0, 3))}
    given["k"] = number[0]  # which answer the tool gives, and how long it takes, whatever the order calls run in
    written = json.dumps(given, ensure_ascii=draw.random() < 0.3,
                         separators=draw.choice([(",", ":"), (", ", ": ")]))
    block = {"type": "tool_use", "id": f"toolu_{number[0]}", "name": name, "input": {}}
    if draw.random() < 0.2:
        block["caller"] = {"type": "direct"}
    return block, [{"type": "input_json_delta", "partial_json": piece} for piece in pieces(draw, written)]


def sse(events: list) -> str:
    return "".join(f"event: {event['type']}\ndata: {json.dumps(event)}\n\n" for event in events)


def a_message(draw, number: list, stop: str, kinds: list) -> str:
    """One answer of the API, as its stream says it."""
    start = {"id": f"msg_{number[0]}", "type": "message", "role": "assistant", "model": draw.choice(MODELS),
             "content": [], "stop_reason": None, "stop_sequence": None, "usage": a_usage(draw)}
    if draw.random() < 0.3:
        start["container"] = None
        start["later"] = {"kept": None, "n": 2}
    events = [{"type": "message_start", "message": start}]
    for index, kind in enumerate(kinds):
        if kind == "fallback":
            block, deltas = {"type": "fallback", "from": {"model": MODELS[0]}, "to": {"model": "claude-opus-4-8"},
                             "trigger": {"type": "refusal", "category": draw.choice(["cyber", None])}}, []
        else:
            block, deltas = a_block(draw, kind, number)
        events.append({"type": "content_block_start", "index": index, "content_block": block})
        if draw.random() < 0.1:
            events.append({"type": "ping"})
        events += [{"type": "content_block_delta", "index": index, "delta": delta} for delta in deltas]
        events.append({"type": "content_block_stop", "index": index})
    delta = {"type": "message_delta", "delta": {"stop_reason": stop, "stop_sequence": None},
             "usage": {"output_tokens": draw.choice([1, 500, 30_000])}}
    if draw.random() < 0.3:
        delta["usage"].update(input_tokens=draw.choice([None, 4000]), iterations=[
            {"type": "message", "model": "claude-opus-5-5", "input_tokens": 1000, "output_tokens": 20,
             "cache_read_input_tokens": 5, "cache_creation_input_tokens": 0},
            {"type": "fallback_message", "model": "claude-opus-4-8", "input_tokens": 700, "output_tokens": 30,
             "cache_read_input_tokens": 0, "cache_creation_input_tokens": 9}])
    if stop == "refusal":
        delta["delta"]["stop_details"] = {"type": "refusal", "category": draw.choice(["cyber", None]),
                                          "explanation": words(draw, 3)}
    if draw.random() < 0.3:
        delta["context_management"] = {"applied_edits": [
            {"type": "clear_tool_uses_20250919", "cleared_input_tokens": 3000, "cleared_tool_uses": 2}]}
    if draw.random() < 0.2:
        delta["input_transformations"] = [{"type": "thinking_dropped", "reason": "model_mismatch", "path": "m.1"}]
    return sse([*events, delta, {"type": "message_stop"}])


def a_reply(draw, number: list, last: bool) -> list:
    chance = draw.random()
    if chance < 0.04:
        status = draw.choice([400, 401, 403, 404, 409, 413, 429, 500, 529])
        body = draw.choice([json.dumps({"type": "error", "error": {"type": "x", "message": words(draw, 40)},
                                        "n": None, "f": 1.5, "b": True}), "not JSON " + words(draw), "", '"a text"'])
        return [{"status": status, "body": body}]
    if chance < 0.06:
        return [{"status": 200, "body": "event: error\ndata: " + json.dumps(
            {"type": "error", "error": {"type": "overloaded_error", "message": "é"}}) + "\n\n"}]
    if chance < 0.09:
        start = {"type": "message_start", "message": {"id": "m", "type": "message", "role": "assistant",
                                                      "model": MODELS[0], "content": [], "usage": a_usage(draw)}}
        bad = sse([start, {"type": "content_block_start", "index": 0,
                           "content_block": {"type": "tool_use", "id": "t", "name": "read_one", "input": {}}},
                   {"type": "content_block_delta", "index": 0,
                    "delta": {"type": "input_json_delta", "partial_json": '{"a": 1,}'}}])
        return [{"status": 200, "body": bad}] * draw.choice([1, 2, 3])
    kinds = draw.sample(["thinking", "text", "redacted", "unknown"], draw.choice([0, 1, 1, 2]))
    calls = 0 if last else draw.choice([0, 1, 1, 2, 3, 4])
    kinds += ["tool"] * calls
    if draw.random() < 0.1:
        kinds = ["thinking", "tool", "text", "fallback", *kinds]
    if calls:
        stop = draw.choice(["tool_use"] * 8 + ["max_tokens"])
    else:
        stop = draw.choice(["end_turn"] * 8 + ["max_tokens", "refusal", "model_context_window_exceeded", "pause_turn"])
        kinds = kinds or ["text"]
    return [{"status": 200, "body": a_message(draw, number, stop, kinds)}]


def a_tool_answer(draw, number: list, tool: str) -> dict:
    number[0] += 1
    n = number[0]
    answer = {"text": words(draw, 20) if draw.random() < 0.97 else "long é " * 290 if draw.random() < 0.5 else "é" * 4001,
              "is_error": draw.random() < 0.1}
    if tool.startswith("backtest"):
        answer["runs"] = [f"run-{n}-{i}" for i in range(draw.choice([0, 1, 3]))]
    for key, made, chance in (
            ("proposal", {"id": f"p{n:08x}", "kind": "x"}, 0.1), ("script", {"id": f"s{n}", "version": 2}, 0.1),
            ("experiment", f"e{n}", 0.1), ("rule", {"id": f"r{n}", "name": "é"}, 0.05),
            ("task_done", {"conclusion": words(draw), "runs_kept": []}, 0.05),
            ("question", {"question": words(draw), "choices": ["a", "b"]}, 0.05),
            ("memory", {"name": f"m{n}", "action": "created", "description": words(draw)}, 0.1),
            ("chart", {"kind": "line", "points": [{"t": "2026-01-02", "v": 1.0}]}, 0.1),
            ("verdict", {"about": f"run:{n}", "tone": "mixed", "line": words(draw)}, 0.1)):
        if draw.random() < chance:
            answer[key] = made
    if draw.random() < 0.12:
        answer["picture"] = f"PNG-{n}-{words(draw, 3)}"
        answer["picture_title"] = draw.choice([None, "day é"])
    if draw.random() < 0.05:
        return {"raises": True}
    if draw.random() < 0.04:
        answer["stop"] = True
    if draw.random() < 0.08:
        answer["waiting"] = words(draw, 4)
    return answer


def a_conversation(draw) -> dict:
    number = [0]
    requests = []
    for index in range(draw.choice([1, 1, 2, 3])):
        replies = []
        turns = draw.randint(1, 4)
        for turn in range(turns):
            replies += a_reply(draw, number, turn == turns - 1)
        replies += [{"status": 200, "body": a_message(draw, number, "end_turn", ["text"])}]
        opening = {"prompt": words(draw), "memory": draw.choice([None, ["", 3], [words(draw), index + 4]]),
                   "brief": draw.choice([None, None, "", words(draw)]), "told": draw.choice([None, words(draw)]),
                   "attached": []}
        for _ in range(draw.choice([0, 0, 1, 2])):
            number[0] += 1
            opening["attached"].append(draw.choice([
                {"kind": "run", "id": f"r{number[0]}", "label": words(draw, 2),
                 "pictures": draw.choice([0, 1])},
                {"kind": "file", "id": f"f{number[0]:010x}", "type": draw.choice(["text", "pdf", "image"]),
                 "media_type": "image/png", "name": words(draw, 2), "masked": draw.choice([0, 2]),
                 "kept": draw.random() < 0.9, "data": words(draw)}]))
        requests.append({
            "model": draw.choice([None, *MODELS]), "effort": draw.choice([None, "low", "max"]),
            "tools": draw.choice([len(TOOLS)] * 6 + [6, 4]), "opening": opening, "replies": replies,
            "answers": [a_tool_answer(draw, number, "backtest" if draw.random() < 0.3 else "read") for _ in range(5)],
            "max_tool_calls": draw.choice([1, 3, 5, 60]), "max_backtests": draw.choice([0, 1, 8]),
            "max_request_usd": draw.choice([0.5, 5.0, 5.0, 100.0]),
            # A restart: the request is left after its first answer's line, then taken up again.
            "cut": draw.random() < 0.08,
        })
    return {"requests": requests}


class Dies(BaseException):
    """The admin stopped, in the middle of a request: what the loop catches nothing of."""


def without_its_words(said: str, tools: list[dict]) -> str:
    """
    What the agent sends or keeps, its system prompt left out: those words go on in the Go alone, and what the agent
    does is asked whatever they are.
    """
    from src.admin.agent import loop

    return said.replace(json.dumps(loop.prompt_for(tools), ensure_ascii=False), '"<prompt>"').replace(loop.digest_of(tools), "<digest>")


async def play(script: dict, root: str, over=None) -> dict:
    """``over`` is a stand-in for the API to ask over HTTP (conformance/fakes/anthropic.py), else it is answered here."""
    import anthropic
    import httpx2

    from src.admin.agent import loop, prompts
    from src.admin.agent import provider as claude
    from src.admin.agent.store import ConversationStore
    from src.admin.agent.tools import ToolAnswer

    store = ConversationStore(root)
    conversation = "20261224-090000-0a1b2c"
    store.create({"id": conversation, "title": "é", "status": "running", "updated_at": "2026-12-24T09:00:00Z",
                  "usage": {}})
    bodies, published, outcomes = [], [], []
    ticks = [1_766_566_800.0]

    def clock():
        ticks[0] += 1
        return ticks[0]

    loop.time = types.SimpleNamespace(monotonic=lambda: 0.0)
    for index, asked in enumerate(script["requests"]):
        tools = TOOLS[:asked["tools"]]
        replies, given = list(asked["replies"]), list(asked["answers"])
        state = {"stopped": False}

        def answered(request):
            # A digest each: a body holds the tools and the whole conversation.
            said = without_its_words(f"{request.headers.get('anthropic-beta')} {request.content.decode()}", tools)
            bodies.append(hashlib.sha256(said.encode()).hexdigest()[:24])
            reply = replies.pop(0) if len(replies) > 1 else replies[0]
            kind = "text/event-stream" if reply["status"] == 200 else "application/json"
            return httpx2.Response(reply["status"], content=reply["body"].encode(),
                                   headers={"content-type": kind, "x-should-retry": "false"})

        if over is not None:
            over.says(replies)
        else:
            claude._client = lambda key: anthropic.AsyncAnthropic(
                api_key=key, max_retries=0,
                http_client=anthropic.DefaultAsyncHttpxClient(transport=httpx2.MockTransport(answered)))

        async def key():
            return "test-key"

        class Session:
            async def __aenter__(self):
                return self

            async def __aexit__(self, *_):
                return False

            async def call(self, name, arguments, request, progress, stopping):
                k = arguments["k"]
                answer = dict(given[k % len(given)])
                if answer.pop("stop", False):
                    state["stopped"] = True
                if name in READS:
                    await asyncio.sleep(0.025 * (4 + (4 - k) % 5))
                if answer.pop("raises", False):
                    raise KeyError("x")
                waiting = answer.pop("waiting", None)
                if waiting:
                    progress(waiting)
                if "picture" in answer:
                    answer["picture"] = answer["picture"].encode()
                return ToolAnswer(**answer)

        class Tools:
            def definitions(self):
                return tools

            def is_read(self, name):
                return name in READS

            def session(self, conversation_id, task=False, read_only=False):
                return Session()

        opening = asked["opening"]
        attached = []
        for entry in opening["attached"]:
            entry = dict(entry)
            if entry["kind"] == "file":
                if entry.pop("kept"):
                    store.write_attachment(conversation, entry["id"], entry["data"].encode())
                del entry["data"]
            attached.append(entry)

        async def shared(session, entry, request):
            text = f"shared {entry['label']} {request}"
            if entry["pictures"]:
                return text, [(f"PIC-{entry['id']}".encode(), "t é", "chart_view")]
            return text

        limits = prompts.limits_note(asked["max_tool_calls"], asked["max_backtests"], asked["max_request_usd"])
        memory = opening["memory"]
        settings = types.SimpleNamespace(model="claude-sonnet-5-5", effort="high",
                                         max_tool_calls=asked["max_tool_calls"], max_backtests=asked["max_backtests"],
                                         max_request_usd=asked["max_request_usd"])

        def run_of(opened):
            return loop.RequestRun(
                conversation_id=conversation, request=index, store=store,
                provider=claude.ClaudeProvider(key), tools=Tools(), settings=settings,
                publish=lambda event: published.append(json.dumps(event, ensure_ascii=False, separators=(",", ":"))),
                stopping=lambda: state["stopped"], clock=clock, model_id=asked["model"], effort=asked["effort"],
                opening={"prompt": opening["prompt"], "attached": attached, "limits": limits,
                         "brief": None if opening["brief"] is None else (lambda: opening["brief"]),
                         "told": opening["told"], "shared": shared,
                         "memory": None if memory is None else (lambda: (memory[0] or None, memory[1]))}
                if opened else None)

        store.update_meta(conversation, request=index)
        run = run_of(True)
        kept = store.add_spend
        if asked["cut"]:
            # Stopped once its first answer is written, before what follows it.
            def dies(line):
                raise Dies()

            store.add_spend = dies
        try:
            outcome = await run.run()
        except Dies:
            store.add_spend = kept
            run = run_of(False)
            run.resume_counts()
            outcome = await run.run()
        store.add_spend = kept
        outcomes.append([outcome.status, outcome.detail or "", outcome.retry, float(outcome.usd).hex(),
                         run.used.tool_calls, run.used.backtests])
        store.update_meta(conversation, digest=loop.digest_of(tools))

    def file(*path):
        try:
            with open("/".join((root, *path)), encoding="utf-8") as in_file:
                return in_file.read()
        except FileNotFoundError:
            return ""

    return {"bodies": bodies, "published": published, "outcomes": outcomes,
            "messages": file("conversations", conversation, "messages.jsonl"),
            "activity": file("conversations", conversation, "activity.jsonl"),
            "meta": without_its_words(file("conversations", conversation, "meta.json"), tools),
            "artefacts": file("artefacts.jsonl"), "spend": file("spend.jsonl")}


def normalized(played: dict) -> dict:
    """The ids of the pictures, drawn at random, named in the order they first appear."""
    names: dict = {}

    def said(text):
        return re.sub(r"\bf[0-9a-f]{10}\b", lambda found: names.setdefault(found[0], f"picture{len(names)}")
                      if not found[0].startswith("f00000") else found[0], text)

    for key in ("messages", "activity", "meta", "artefacts"):
        played[key] = said(played[key])
    played["published"] = [said(event) for event in played["published"]]
    return played


@answers("internal/admin/agent/loop", "conversations", count=4)
def conversations(draw: random.Random, count: int):
    import logging

    logging.getLogger("src.admin.agent").setLevel(logging.CRITICAL + 1)
    from src.admin.agent import loop, provider

    # An unknown kind of block is read as a text's: the SDK says so at each write of it.
    warnings.filterwarnings("ignore", message="Pydantic serializer warnings")
    before = loop.time, provider._client
    try:
        for _ in range(count):
            script = a_conversation(draw)
            with tempfile.TemporaryDirectory() as root:
                played = normalized(asyncio.run(play(script, root)))
            yield {"script": json.dumps(script), **played}
    finally:
        loop.time, provider._client = before
