"""
The AI agent's files (src/admin/agent: store, verdicts) after made-up things done to them, and what it asks the Claude
API besides an answer (provider: a model's entry, a count of tokens), answered in this process.
"""

import asyncio
import json
import os
import random
import tempfile

from conformance.reference import answers
from conformance.reference.agent_core import TOOLS, value, words

IDS = ["20261224-090000-0a1b2c", "20261101-000000-ffffff", "20250101-120000-123456", "../../etc", "x",
       "20261224-090000-0A1B2C"]
ABOUTS = ["run:abc", "rule:f1", "day:2026-12-24", "position:12", "luxalgo:kernel-x", "no", "run:", "other:1"]
AT = ["2026-12-24T09:00:00Z", "2026-11-30T23:59:59Z", "2025-01-02T00:00:00Z", ""]


def dumped(made) -> str:
    return json.dumps(made, ensure_ascii=False, separators=(",", ":"))


def files_under(root: str) -> list:
    found = []
    for folder, _, names in os.walk(root):
        for name in names:
            with open(os.path.join(folder, name), "rb") as kept:
                found.append([os.path.relpath(os.path.join(folder, name), root), kept.read().decode("utf-8", "replace")])
    return sorted(found)


def an_operation(draw) -> dict:
    name = draw.choice(["create", "create", "create", "update", "update", "append", "append", "append", "meta", "read",
                        "metas", "proposals", "file", "attach", "remove", "artefact", "spend", "spent", "pause", "prune",
                        "torn", "verdict", "verdict", "of", "forget"])
    return {"op": name, "id": draw.choice(IDS[:3] * 4 + IDS[3:]),
            "meta": {"status": draw.choice(["idle", "running", "queued", "waiting"]), "updated_at": draw.choice(AT),
                     "title": words(draw, 3)},
            "line": {"at": draw.choice(AT), "text": words(draw), "usd": draw.choice([0, 0.125, 0.1, 2, None])},
            "journal": draw.choice(["messages", "activity", "claude"]), "file": draw.choice(["f0123456789", "bad"]),
            "month": draw.choice(["2026-12", "2026-11", "2025"]), "paused": draw.random() < 0.6,
            "by": draw.choice([None, "203.0.113.4"]), "days": draw.choice([0, 30, 400]),
            "about": draw.choice(ABOUTS), "tone": draw.choice(["positive", "mixed", "negative", "neutral", "bad"]),
            "said": draw.choice([f"  {words(draw)}\n\t{words(draw)}  ", "é " * 300, ""])}


def done(store, verdicts, op: dict):
    """What one operation gives, or the name of what it refuses."""
    from src.admin.agent.store import UnknownConversation

    key, name = op["id"], op["op"]
    try:
        if name == "create":
            if key not in IDS[:3] or key in store.ids():
                return None
            store.create({"id": key, **op["meta"]})
        elif name == "update":
            return store.update_meta(key, **op["meta"])
        elif name == "meta":
            return store.meta(key)
        elif name == "append":
            store.append(key, op["journal"], op["line"])
        elif name == "read":
            return store.read(key, op["journal"])
        elif name == "torn":
            with open(os.path.join(store.root, "conversations", key, "messages.jsonl"), "a", encoding="utf-8") as out:
                out.write('{"at":"x\n\n')
        elif name == "metas":
            return store.metas()
        elif name == "proposals":
            store.write_proposals(key, {"p00000001": op["line"]})
            return store.proposals(key)
        elif name == "file":
            before = store.read_file(key, "draft.pine")
            store.write_file(key, "draft.pine", op["said"])
            return [before, store.read_file(key, "draft.pine")]
        elif name == "attach":
            before = store.read_attachment(key, op["file"])
            if op["file"] != "bad":
                store.write_attachment(key, op["file"], op["said"].encode())
            after = store.read_attachment(key, op["file"])
            return [None if data is None else data.decode() for data in (before, after)]
        elif name == "remove":
            store.remove(key)
        elif name == "artefact":
            store.add_artefact(op["line"])
            return store.artefacts()
        elif name == "spend":
            store.add_spend(op["line"])
        elif name == "spent":
            return float(store.spent(op["month"])).hex()
        elif name == "pause":
            store.set_pause(op["paused"], op["by"], 1_766_566_800.5)
            return store.pause()
        elif name == "prune":
            return store.prune(1_766_566_800.0, op["days"])
        elif name == "verdict":
            return verdicts.save(op["about"], op["tone"], op["said"], conversation=key, request=1, at=op["line"]["at"])
        elif name == "of":
            return verdicts.of([op["about"], "run:abc"])
        elif name == "forget":
            return verdicts.forget({key})
    except UnknownConversation:
        return "unknown"
    except ValueError:
        return "refused"
    except FileNotFoundError:
        return "missing"
    return None


@answers("internal/admin/agent/store", "done", count=4)
def stored(draw: random.Random, count: int):
    import logging

    logging.getLogger("src.admin.agent.store").setLevel(logging.CRITICAL + 1)
    from src.admin.agent.store import ConversationStore
    from src.admin.agent.verdicts import VerdictStore

    for _ in range(count):
        operations = [an_operation(draw) for _ in range(30)]
        with tempfile.TemporaryDirectory() as root:
            store, verdicts = ConversationStore(root), VerdictStore(root)
            got = [dumped(done(store, verdicts, op)) for op in operations]
            yield {"operations": dumped(operations), "got": got, "files": files_under(root)}


@answers("internal/admin/agent/claude", "asked", count=40)
def asked(draw: random.Random, count: int):
    import anthropic
    import httpx2

    from src.admin.agent import provider as claude

    before = claude._client
    try:
        for _ in range(count):
            status = draw.choice([200] * 6 + [400, 401, 403, 404, 413, 429, 500, 529])
            counting = draw.random() < 0.5
            if status != 200:
                reply = draw.choice([json.dumps({"type": "error", "error": {"type": "x", "message": words(draw)}}),
                                     "no JSON " + words(draw), ""])
            elif counting:
                made = {"input_tokens": draw.randint(0, 900_000)}
                if draw.random() < 0.5:
                    made["context_management"] = draw.choice([None, {"original_input_tokens": draw.randint(0, 900_000)}])
                reply = json.dumps(made)
            else:
                supported = lambda: draw.choice([{"supported": True}, {"supported": False}])
                capabilities = {name: supported() for name in ("image_input", "pdf_input") if draw.random() < 0.8}
                if draw.random() < 0.8:
                    capabilities["effort"] = {"supported": True, **{level: draw.choice([None, {"supported": True},
                                              {"supported": False}]) for level in ("low", "medium", "high", "xhigh", "max")
                                              if draw.random() < 0.8}}
                reply = json.dumps({"type": "model", "id": "m", "display_name": words(draw, 3),
                                    "created_at": "2026-09-01T00:00:00Z",
                                    "max_input_tokens": draw.choice([None, 200_000]), "max_tokens": 64000,
                                    "capabilities": draw.choice([capabilities] * 6 + [None])})
            seen = []

            def answered(request):
                seen.append([request.method, request.url.path, request.headers.get("anthropic-beta") or "",
                             request.content.decode()])
                return httpx2.Response(status, content=reply.encode(),
                                       headers={"content-type": "application/json", "x-should-retry": "false"})

            claude._client = lambda key: anthropic.AsyncAnthropic(
                api_key=key, max_retries=0,
                http_client=anthropic.DefaultAsyncHttpxClient(transport=httpx2.MockTransport(answered)))
            params = {"model": "claude-opus-5-5", "messages": [{"role": "user", "content": words(draw)}],
                      "system": words(draw), "tools": TOOLS[:2],
                      "betas": draw.choice([[], ["context-management-2025-06-27"]]),
                      "thinking": {"type": "adaptive"}, "cache_control": {"type": "ephemeral", "ttl": "1h"},
                      "output_config": {"effort": "low"},
                      "context_management": {"edits": [{"type": "clear_tool_uses_20250919"}]}}

            async def ask():
                async def key():
                    return "test-key"

                provider = claude.ClaudeProvider(key)
                if counting:
                    return await provider.count_tokens(params)
                return await provider.model_info("claude-sonnet-5-5")

            try:
                got, failed = dumped(asyncio.run(ask())), ""
            except Exception as error:
                got, failed = "", claude.failure_of(error)[0]
            yield {"counting": counting, "status": status, "reply": reply, "params": dumped(params), "seen": seen,
                   "got": got, "failed": failed}
    finally:
        claude._client = before


@answers("internal/admin/agent/claude", "cost", count=300)
def costs(draw: random.Random, count: int):
    from src.admin.agent import provider as claude

    models = ["claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5", "claude-fable-5-2", "claude-opus-4-8", "x", ""]
    size = lambda: draw.choice([0, 1, 999, 100_000, 199_999, 200_000, 200_001, 800_000, None])

    def usage(deep: bool) -> dict:
        made = {key: size() for key in ("input_tokens", "output_tokens", "cache_read_input_tokens",
                                        "cache_creation_input_tokens") if draw.random() < 0.8}
        if draw.random() < 0.4:
            made["cache_creation"] = draw.choice([None, {}, {"ephemeral_5m_input_tokens": size(),
                                                             "ephemeral_1h_input_tokens": size()},
                                                  {"ephemeral_1h_input_tokens": size()}])
        if deep and draw.random() < 0.3:
            made["iterations"] = draw.choice([None, [], [1], [
                {**usage(False), **draw.choice([{}, {"model": draw.choice(models)}])}
                for _ in range(draw.randint(1, 3))]])
        return made

    for _ in range(count):
        used, model = usage(True), draw.choice(models)
        known = draw.choice(models[:4])
        writers = draw.sample(models[:5], draw.randint(0, 3))
        yield {"usage": dumped(used), "model": model, "cost": float(claude.cost_of(used, model)).hex(),
               "label": claude.label_of(model), "known": known, "writers": writers,
               "unread": claude.unread_by(known, set(writers))}
