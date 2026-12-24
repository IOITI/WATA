"""
What ``internal/admin/teller`` must answer: what Telegram is told of made-up conversations, and made-up lives of the
teller, played on WATA's own with a made-up clock and agent, and nothing sent anywhere.
"""

import asyncio
import os
import tempfile

from conformance.reference import answers
from conformance.reference.agentmemory import Heard, files_of

TELLER = "internal/admin/teller"
IDS = ("20261201-090000-aaaaaa", "20261201-100000-bbbbbb", "20261202-090000-cccccc")

PIECES = (
    "# Heading", "### Another\ttitle", "####### seven", "| a | b |", "|---|:--:|", "--- ", "  ----  |  ----  ", "|x|", "|",
    "**bold** and __under__ and `code`", "[the run](/backtests/r1) holds.", "[](x)", "", "", "", "A sentence. Another one.",
    "é Ω 漢 \U0001f600", "w" * 90, "Stops at 7 %. " * 12, "\u3000|\u00a0c\u00a0|\u3000", "end\u2028of line", "   ",
    "key sk-ant-REDACTED", "|a|b|c|",
)


def a_text(draw, long=False):
    count = draw.randint(20, 60) if long or draw.random() < 0.15 else draw.randint(0, 8)
    return draw.choice(("\n", "\n", "\r\n")).join(draw.choice(PIECES) for _ in range(count))


def a_conversation(draw):
    requests = []
    for index in range(draw.randint(0, 3)):
        requests.append({
            "index": index, "status": draw.choice(("done", "done", "failed", "running", "queued", "waiting", "stopped", None)),
            "answer": draw.choice((None, {}, {"text": None}, {"text": ""}, {"text": a_text(draw)}, {"text": "Done."})),
            "detail": draw.choice((None, "", "The budget is spent", "why?", "cut…")),
            "proposals": draw.choice((None, [], ["p1"], ["p1", "p2", "p3"])),
        })
    proposals = [{"id": f"p{number}", "title": draw.choice(("Tighter stop", "A new rule.", "", None, "Really?")),
                  "status": draw.choice(("proposed", "proposed", "applied"))} for number in range(1, 4)]
    task = draw.choice((None, {}, {"state": "working"}, {"state": "done", "conclusion": {"conclusion": a_text(draw)}},
                        {"state": "done", "conclusion": None}, {"state": "done", "conclusion": {"conclusion": ""}},
                        {"state": "ended", "ended_because": draw.choice((None, "Its hours are spent.", "stopped by the operator"))}))
    return {"title": draw.choice(("Why did it lose?", "A run of é", "", None, "Cut…", "Plain")),
            "status": draw.choice(("done", "done", "done", "running", "queued", "failed", None)),
            "error": draw.choice((None, None, "The API refused it.", "no key")), "task": task,
            "requests": requests, "proposals": draw.choice((proposals, [], None))}


def a_note(draw, conversation):
    kind = draw.choice(("answer", "answer", "task", "debrief", "briefing", "triage", "line", "dossier", "routine"))
    return {"kind": kind, "conversation": None if kind == "line" else conversation,
            "request": draw.choice((None, 0, 1, 2, 9)),
            "label": draw.choice(("2026-12-07", "2027-01-01")) if kind in ("debrief", "briefing")
            else draw.choice((None, "", "the breakout rule", "position 7")),
            **({"text": draw.choice((None, "", "☀️ WATA, Fri 25 Dec: closed.", "a line"))} if kind == "line" else {})}


@answers(TELLER, "said", count=60)
def said(draw, count):
    from src.admin.agent_telegram import said_of

    for _ in range(count):
        text = a_text(draw, long=draw.random() < 0.5)
        yield {"text": text, "want": said_of(text)}


@answers(TELLER, "messages", count=250)
def messages(draw, count):
    from src.admin.agent_telegram import message_of

    for _ in range(count):
        note, conversation = a_note(draw, IDS[0]), a_conversation(draw)
        yield {"note": note, "conversation": conversation, "want": message_of(note, conversation)}


class Agent:
    """A made-up agent: the conversations and the questions a step leaves it."""

    def __init__(self):
        self.conversations, self.questions = {}, []

    def conversation(self, identity):
        from src.admin.agent.service import UnknownConversation

        if identity not in self.conversations:
            raise UnknownConversation(identity)
        return self.conversations[identity]

    def waiting_questions(self):
        return self.questions


@answers(TELLER, "lives", count=8)
def lives(draw, count):
    from src.admin import agent_telegram as module
    from src.logging_helper.redaction import redact

    for _ in range(count):
        with tempfile.TemporaryDirectory() as folder, Heard(module.__name__) as heard:
            path = os.path.join(folder, module.FILE)
            clock = [1_796_000_000 + draw.randint(0, 10**6)]
            agent, sent, failing = Agent(), [], []

            async def notify(message):
                if failing and failing.pop(0):
                    raise OSError("Telegram did not answer")
                sent.append(message)

            teller = module.AgentTeller(agent=agent, path=path, notify=notify, clock=lambda: clock[0])
            ids = [0]

            def token_hex(size):
                ids[0] += 1
                return f"{ids[0]:08x}"

            kept, module.secrets.token_hex = module.secrets.token_hex, token_hex
            keep, module.KEPT_QUESTIONS = module.KEPT_QUESTIONS, 3
            try:
                steps = []
                for _ in range(25):
                    clock[0] += draw.choice((0, 20, 60, 3600, 86400, 3 * 86400))
                    if draw.random() < 0.55:
                        identity = draw.choice(IDS)
                        note = a_note(draw, identity)
                        note["label"] = note["label"] or None  # a caller gives a name or nothing
                        if "text" in note:
                            note["text"] = note["text"] or "a line"
                        asked = {"add": note}
                        try:
                            added = teller.add(note["conversation"], note["kind"], request=note["request"],
                                               label=note["label"], text=note.get("text"))
                            asked["gave"] = added["id"]
                        except ValueError as e:
                            asked["refused"] = str(e)
                        if draw.random() < 0.1:
                            wrong = draw.choice((("x", "line"), (None, "answer"), ("x", "other")))
                            try:
                                teller.add(*wrong)
                                asked["wrong"] = [*wrong, None]
                            except ValueError as e:
                                asked["wrong"] = [*wrong, str(e)]
                    else:
                        agent.conversations = {identity: a_conversation(draw) for identity in IDS if draw.random() < 0.75}
                        agent.questions = [
                            {"conversation": draw.choice(IDS), "asked_at": draw.choice(("2026-12-01T10:00:00Z", "2026-12-02T10:00:00Z", None)),
                             "title": draw.choice(("Stops", "Stops?", "é" * 40)), "question": a_text(draw),
                             "choices": draw.choice((None, [], ["yes", "no"]))}
                            for _ in range(draw.choice((0, 0, 1, 2)))]
                        failing[:] = [draw.random() < 0.2 for _ in range(6)]
                        fails = list(failing)
                        sent.clear()
                        gave = asyncio.run(teller.tell_due())
                        assert gave == sent
                        asked = {"tell": {"conversations": agent.conversations, "questions": agent.questions, "fails": fails,
                                          "sent": list(sent)}}
                    steps.append({"at": clock[0], **asked, "warned": heard.taken(), "files": files_of(folder, (module.FILE,), False)})
                yield {"steps": steps, "files": files_of(folder, (module.FILE,), True)}
            finally:
                module.secrets.token_hex = kept
                module.KEPT_QUESTIONS = keep
