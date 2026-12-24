"""
What the AI agent's pages, prompts and tools make of made-up things (src/admin/agent): a conversation as the pages read
it, the context window's view, what the agent is told, the charts and the files it takes, and an answer's JSON cut
short, as the SDK reads it.
"""

import json
import random

from conformance.reference import answers
from conformance.reference.agent_core import value, words

AT = ["2026-12-24T09:00:00Z", "2026-12-23T18:30:00Z", "2026-01-02", None]


def dumped(made) -> str:
    return json.dumps(made, ensure_ascii=False, separators=(",", ":"))


def some(draw, made: dict) -> dict:
    """``made`` with some of its keys left out, or None."""
    return {key: draw.choice([item, item, item, None]) for key, item in made.items() if draw.random() < 0.9}


def activity(draw) -> list:
    lines = []
    for _ in range(draw.randint(0, 14)):
        kind = draw.choice(["request", "started", "resumed", "note", "tool", "waiting", "tool_done", "run", "proposal",
                            "memory", "chart", "picture", "verdict", "answer", "ended", "feedback", "applied",
                            "dismissed", "later"])
        step = draw.choice(["a", "b", "c", None])
        line = {"at": draw.choice(AT), "event": kind, "request": draw.choice([0, 0, 1, 2, None])}
        if kind == "request":
            line.update(some(draw, {"prompt": words(draw), "shared": draw.choice([{"kind": "run", "id": "x"}, {}]),
                                    "attached": draw.choice([[], [{"kind": "day"}]]), "model": "claude-opus-5-5",
                                    "effort": "low", "by": "task"}))
        elif kind == "ended":
            line.update(some(draw, {"status": draw.choice(["done", "failed"]), "detail": words(draw),
                                    "cost_usd": draw.choice([0, 0.25, 1])}))
        else:
            line.update(some(draw, {
                "id": step, "text": words(draw), "detail": words(draw), "tool": "read_one", "input": value(draw),
                "output": words(draw), "is_error": draw.random() < 0.4, "model": "claude-sonnet-5-5", "effort": "max",
                "name": "n", "action": "created", "chart": {"kind": "line", "title": "é"}, "file": "f0000000001",
                "title": "t", "size": 12, "about": "run:x", "tone": "mixed", "line": words(draw, 3), "value": "up",
                "stop_reason": "end_turn"}))
        if kind in ("tool", "waiting", "tool_done"):
            line.setdefault("id", step)  # the loop writes one on each
        lines.append(line)
    return lines


@answers("internal/admin/agent/transcript", "project", count=18)
def projected(draw: random.Random, count: int):
    from src.admin.agent import transcript

    for _ in range(count):
        meta = some(draw, {"id": "c", "title": words(draw, 3), "subject": {"kind": "run"}, "model": "m", "effort": "low",
                           "status": draw.choice(["queued", "running", "waiting", "idle", "done", "stopped"]),
                           "created_at": AT[1], "updated_at": AT[0], "usage": {"input": 3}, "cost_usd": 0.5,
                           "error": "e", "context": {"tokens": 3}, "task": {"goal": "g"}, "digest": "d"})
        proposals = {f"p{i}": some(draw, {"id": f"p{i}", "created_at": draw.choice(AT), "kind": "x"})
                     for i in range(draw.randint(0, 3))}
        lines = activity(draw)
        pending = draw.choice([None, {"request": 1, "text": words(draw)}])
        yield {"meta": dumped(meta), "activity": dumped(lines), "proposals": dumped(proposals),
               "pending": dumped(pending), "want": dumped(transcript.project(meta, lines, proposals, pending)),
               "shown": dumped(transcript.shown([lines, "é" * draw.choice([5, 41, 2000])], 40))}


def block(draw, role: str) -> dict:
    if role == "assistant":
        kind = draw.choice(["text", "text", "thinking", "redacted_thinking", "tool_use", "server_tool_use", "fallback",
                            "web_search_tool_result", "later"])
    else:
        kind = draw.choice(["text", "text", "tool_result", "tool_result", "wata_file", "image", "document"])
    made = {"type": kind}
    if kind == "text":
        made.update(some(draw, {"text": words(draw, 20) * draw.choice([1, 1, 30])}))
    elif kind in ("tool_use", "server_tool_use"):
        made.update(some(draw, {"name": "read_one", "input": {"a": value(draw)}, "id": "t1"}))
    elif kind == "tool_result":
        made.update(tool_use_id="t1", content=draw.choice([
            words(draw), [{"type": "text", "text": words(draw)}], [{"type": "image", "source": {"data": "x" * 50}}],
            [{"type": "text", "text": words(draw)}, {"type": "wata_file", "file": "f1"}],
            [{"type": "other", "x": value(draw)}], None, []]))
    elif kind == "web_search_tool_result":
        made.update(tool_use_id=draw.choice(["t1", "t2"]), content=[{"type": "web_search_result", "url": "u"}])
    elif kind == "thinking":
        made.update(thinking=words(draw), signature="s")
    return made


def usage(draw) -> dict:
    size = lambda: draw.choice([0, 1, 7, 900, 60_000, 333_333, None])
    made = some(draw, {"input_tokens": size(), "output_tokens": size(), "cache_read_input_tokens": size(),
                       "cache_creation_input_tokens": size()})
    if draw.random() < 0.4:
        made["output_tokens_details"] = draw.choice([{"thinking_tokens": size()}, {}, None])
    return made


def transcript_lines(draw) -> list:
    lines = []
    for _ in range(draw.randint(0, 9)):
        role = draw.choice(["user", "assistant", "assistant", "system"])
        content = words(draw) if role == "system" or role == "user" and draw.random() < 0.15 else [
            block(draw, role) for _ in range(draw.randint(0, 4))]
        line = {"at": draw.choice(AT), "request": 0, "role": role, "content": content}
        if role == "assistant":
            line.update(some(draw, {
                "model": draw.choice(["claude-opus-5-5", "claude-sonnet-5-5"]), "usage": usage(draw), "usd": 0.5,
                "context_management": draw.choice([None, {"applied_edits": [
                    {"cleared_input_tokens": draw.choice([0, 30, 5000]), "cleared_tool_uses": draw.choice([0, 2])}
                    for _ in range(draw.randint(0, 2))]}]),
                "input_transformations": draw.choice([None, [
                    {"type": draw.choice(["thinking_dropped", "other"]),
                     "reason": draw.choice(["model_mismatch", "x", None])} for _ in range(draw.randint(0, 3))]])}))
        lines.append(line)
    return lines


@answers("internal/admin/agent/transcript", "view", count=20)
def viewed(draw: random.Random, count: int):
    from src.admin.agent import transcript

    reads = ("claude-opus-5-5",)
    for _ in range(count):
        lines = transcript_lines(draw)
        messages = transcript.api_messages([line for line in lines], lambda file: None) if draw.random() < 0.3 else [
            {"role": line["role"], "content": line["content"]} for line in lines]
        base = draw.choice([None, {"system": 3000, "tools": 9000}, {"system": 1, "tools": 0}])
        counted = draw.choice([None, some_counts(draw)])
        composition = transcript.composition(messages)
        if draw.random() < 0.3:
            composition = {kind: draw.choice([0, 1, 3, 3, 1000, 77]) for kind in composition}
        last = transcript.last_call(lines)
        written = transcript.thinking_written(lines, reads)
        model = draw.choice(["claude-opus-5-5", None])
        view = transcript.context_view(
            model="m", label="M", window=200_000, answer_room=64000, tools=3, counted=counted, base=base,
            composition=composition, last=last, thinking_written=written, unread=["a"], clearing={"at": 1},
            files=2)
        yield {"lines": dumped(lines), "messages": dumped(messages), "composition": dumped(composition),
               "made": dumped(transcript.composition(messages)),
               "without_files": dumped(transcript.without_files(messages)),
               "without_thinking": dumped(transcript.without_thinking(messages)),
               "ending": dumped(transcript.ending_with_operator(messages, {"type": "text", "text": "é"})),
               "writers": sorted(transcript.thinking_writers(lines)), "written": written, "last": dumped(last),
               "size": dumped(transcript.call_size(usage_of(lines), model, AT[0])), "model": model or "",
               "usage": dumped(usage_of(lines)), "counted": dumped(counted), "base": dumped(base),
               "view": dumped(view)}


def some_counts(draw) -> dict:
    size = lambda: draw.choice([0, 5, 900, 60_000, 400_000])
    made = {"conversation": size(), "thinking": size(), "cleared": size()}
    if draw.random() < 0.5:
        made["files"] = draw.choice([None, size()])
    return made


def usage_of(lines: list) -> dict:
    return next((line["usage"] for line in reversed(lines) if line.get("usage")), {})


@answers("internal/admin/agent/prompts", "said", count=4)
def said(draw: random.Random, count: int):
    from src.admin.agent import prompts

    def lines() -> list:
        return [some(draw, {"event": draw.choice(["note", "note", "run", "other"]), "at": AT[0],
                            "text": words(draw) * draw.choice([1, 1, 40]), "run": draw.choice(["r1", "r2", ""])})
                for _ in range(draw.choice([0, 1, 4, 30]))]

    def conclusion() -> dict | None:
        return draw.choice([None, {}, some(draw, {"conclusion": words(draw), "runs_kept": draw.choice([[], ["a", "b"]]),
                                                  "next_steps": words(draw), "by": draw.choice(["claude:x", "agent"])})])

    for _ in range(count):
        calls, backtests, usd = draw.randint(1, 60), draw.choice([0, 1, 8]), draw.choice([0.5, 2.675, 1, 100.0])
        task = some(draw, {"goal": words(draw), "conclusion": conclusion(), "ended_because": words(draw)})
        noted, last = lines(), draw.choice([None, "", words(draw), words(draw) * 60])
        entries = [some(draw, {"created_by": draw.choice(["operator", "agent", "claude", "x"]), "locked": True,
                               "updated_at": AT[0], "kind": "lesson", "name": "a-b", "description": words(draw)})
                   for _ in range(draw.choice([0, 1, 3]))]
        paused = draw.choice([None, {}, {"since": AT[0]}, {"since": None}])
        changes = [some(draw, {"action": draw.choice(["paused", "resumed", "created", "changed", "renamed", "forgotten",
                                                      "restored", "locked", "unlocked", "x"]),
                               "name": draw.choice(["n", ""]), "by": draw.choice(["operator", "claude", "agent:1"]),
                               "from": "old", "after": draw.choice([None, {}, {"description": words(draw)}])})
                   for _ in range(draw.randint(0, 5))]
        files = [some(draw, {"name": words(draw, 2), "type": draw.choice(["image", "pdf", "text", "x"]),
                             "masked": draw.choice([0, 3])}) for _ in range(draw.randint(0, 3))]
        for entry in files:
            entry.setdefault("name", "n")
            entry["name"] = entry["name"] or "n"
        experiment = some(draw, {
            "id": "e1", "candidate": "r1", "family": words(draw) * 9, "hypothesis": "\u201cq\u201d " + words(draw) * 30,
            "notes": draw.choice([None, "", words(draw)]), "motivated_by": draw.choice([[], ["2026-01-02", "2026-02-03"]]),
            "checks": draw.choice([None, {}, {"failed": ["a", "b"], "open": []}, {"failed": [], "open": ["c"]}])})
        facts = some(draw, {"a": value(draw), "b": "", "c": [], "d": 0, "e": 1.5, "f": words(draw)})
        given = {"calls": calls, "backtests": backtests, "usd": float(usd).hex(), "task": dumped(task),
                 "notes": dumped(noted), "last": last or "", "entries": dumped(entries), "paused": dumped(paused),
                 "changes": dumped(changes), "files": dumped(files), "experiment": dumped(experiment),
                 "facts": dumped(facts), "text": words(draw)}
        text, spent = given["text"], draw.choice([0.0, 0.125, 1.005, 2.5])
        yield {**given, "spent": spent.hex(), "want": [
            prompts.limits_note(calls, backtests, usd), prompts.wrap_up_note(text), prompts.memory_index(entries, paused),
            prompts.memory_changes(changes) or "", prompts.subject_text("run", "x", text), prompts.files_note(files),
            prompts.task_opening(text, usd, backtests, "d"),
            prompts.task_going_on(spent, usd, calls, backtests, "d"),
            prompts.claude_work_said(noted, calls, backtests), prompts.claude_ended_said(task, noted, True),
            prompts.claude_ended_said(task, noted, False), prompts.followed_said("t1", task, noted, last),
            prompts.skeptic_prompt(experiment), prompts.triage_prompt(text, facts, backtests),
        ]}


def wrong(draw, good):
    return draw.choice([good] * 12 + [None, "x", True, 1.5, float("nan"), float("inf"), [], {}])


@answers("internal/admin/agent/charts", "checked", count=300)
def charted(draw: random.Random, count: int):
    from src.admin.agent import charts

    for _ in range(count):
        kind = draw.choice([charts.LINE, "bar"])
        keys = draw.sample(["a", "b", "c"], draw.randint(1, 2))
        if draw.random() < 0.05:
            keys.append(draw.choice([keys[0], "t", "label"]))
        made = {"kind": kind, "title": f" {words(draw, 3)} ", "source": words(draw, 3),
                "series": [{"key": key, "label": f" {key} é "} for key in keys]}
        if draw.random() < 0.5:
            made["unit"] = draw.choice(["", " € ", "%"])
        name = "points" if kind == charts.LINE else "categories"
        entries = []
        for _ in range(draw.choice([0, 1, 2, 3, 3, 5])):
            entry = {key: draw.choice([1, -2.5, 0, None, 10**20, 1e-9, "x", True]
                                      if draw.random() < 0.1 else [1, -2.5, 0, None]) for key in keys if draw.random() < 0.9}
            if kind == charts.LINE:
                if draw.random() < 0.95:
                    entry["t"] = draw.choice(["2026-01-02", "2026-01-02T10:00:00Z", "2025-06-01 09:30", "2026-03-04T01:02:03.5+01:00",
                                              "20260102", "2026-W01-1"] if draw.random() < 0.9 else ["later", "2026-13-01", "", 5, 2026])
            elif draw.random() < 0.95:
                entry["label"] = draw.choice([" é ", words(draw, 2)] if draw.random() < 0.95 else ["  ", None, 3])
            if draw.random() < 0.04:
                entry["zz"] = 1
                entry["y"] = 2
            entries.append(entry)
        made[name] = entries
        if draw.random() < 0.3:
            made["references"] = [{"value": draw.choice([1, 2.5, None, "x"]), "label": draw.choice(["l", None])}]
        if draw.random() < 0.3:
            made["zero"] = draw.choice([True, False])
        if draw.random() < 0.3:
            made["tone"] = draw.choice(["sign", "series"])
        try:
            want, refused = dumped(charts.checked_chart(made)), ""
        except charts.ChartRefused as error:
            want, refused = "", str(error)
        yield {"given": json.dumps(made), "want": want, "refused": refused}


@answers("internal/admin/agent/uploads", "checked", count=300)
def uploaded(draw: random.Random, count: int):
    from src.admin.agent import uploads
    from src.admin.errors import InvalidRequest

    names = ["a.csv", "B.PINE", "c.md", "d.exe", "e", "f.txt", "dir/x.json", "g.tsv", " .txt", "é" * 130 + ".csv",
             "x" * 200, "y" * 130 + ".extensionlong", "a\x00b\x1f.txt", "w\\v.md", "", "...."]
    heads = [b"", b"\x89PNG\r\n\x1a\n", b"\xff\xd8\xff", b"GIF89a", b"GIF87a", b"RIFF0000WEBP", b"%PDF-", b"\xef\xbb\xbf",
             b"\xff\xfe", b"RIFF0000WAVE"]
    for _ in range(count):
        name = draw.choice(names)
        data = draw.choice(heads) + draw.choice([
            b"", words(draw).encode(), b"a\x00b", b"\xc3", b"\xed\xa0\x80",
            b"token=abcdef123456 Authorization: Bearer sk-ant-abcdefgh12345678 ***"])
        try:
            made = uploads.checked(name, data)
            want = [made["kind"], made["media_type"], made["data"].hex(), str(made["masked"]), ""]
        except InvalidRequest as error:
            want = ["", "", "", "", str(error)]
        yield {"name": name, "data": data.hex(), "said": uploads.said_name(name), "want": want}


@answers("internal/admin/agent/claude", "partial", count=600)
def cut_short(draw: random.Random, count: int):
    from jiter import from_json

    for _ in range(count):
        text = json.dumps({"a": value(draw), "b": [value(draw), value(draw)]}, ensure_ascii=draw.random() < 0.5)
        if draw.random() < 0.85:
            text = text[:draw.randrange(len(text) + 1)]
        for _ in range(draw.choice([1, 1, 1, 2, 3])):
          if draw.random() < 0.15 and text:
            at = draw.randrange(len(text))
            text = text[:at] + draw.choice([",", "}", "]", '"', "x", "1", ".", "-", "e", "\\", " ", "\n", "NaN",
                                             "Infinity", "\\u", "\\ud800", "{", "[", ":", "0"]) + text[at + draw.choice([0, 1]):]
        try:
            text.encode()
        except UnicodeEncodeError:
            continue
        try:
            want, failed = repr(from_json(text.encode(), partial_mode=True)), False
        except ValueError:
            want, failed = "", True
        yield {"text": text, "want": want, "failed": failed}


def a_file(draw) -> dict:
    return {"type": "wata_file", "file": draw.choice(["f1", "f2", "gone"]),
            "file_type": draw.choice(["text", "pdf", "image"]), "media_type": "image/png", "name": words(draw, 2)}


@answers("internal/admin/agent/transcript", "sent", count=25)
def sent(draw: random.Random, count: int):
    from src.admin.agent import transcript

    held = {"f1": "contenu é\u2028".encode(), "f2": b"x" * 7}
    for _ in range(count):
        lines = transcript_lines(draw)
        for line in lines:
            if line["role"] == "user" and isinstance(line["content"], list):
                for _ in range(draw.choice([0, 1, 2])):
                    line["content"].insert(draw.randint(0, len(line["content"])), draw.choice([
                        a_file(draw), a_file(draw),
                        {"type": "tool_result", "tool_use_id": "t", "content": [{"type": "text", "text": "a"}, a_file(draw)]}]))
        yield {"lines": dumped(lines), "want": dumped(transcript.api_messages(lines, held.get)),
               "without": dumped(transcript.api_messages(lines, None)), "files": transcript.files_in(lines)}
