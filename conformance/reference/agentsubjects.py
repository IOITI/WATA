"""
What ``internal/admin/agent/conversations`` must understand and share of what a conversation is about: a run, one of its
days, a script, a rule, a position, a signal, a day, an incident, the day ahead, a review, one of LuxAlgo's indicators.
WATA's own service answers, its tools made up: they say what the real ones do, short, refuse, or give what cannot be read.
"""

import asyncio
import hashlib
import json
import os
import random
import tempfile
import types

from conformance.reference import answers
from conformance.reference.agentservice import SETTINGS, SUBJECTS, Backtests, LuxAlgo, Queries, Rules, Scripts

PACKAGE = "internal/admin/agent/conversations"
CONVERSATION = "20261201-101010-abcdef"
DAY = "2026-12-01"
OFFERED = ("rule_live_check", "market_days", "chart_view", "ops_logs", "ops_changes", "ops_trading_now", "ops_health", "rule_list", "luxalgo_known")


def said(value) -> str:
    return json.dumps(value, ensure_ascii=False)


def a_service(root: str, **around):
    from src.admin.agent import service as module
    from src.admin.agent.settings import AgentSettings
    from src.admin.agent.store import ConversationStore

    module.RuleStore = Rules
    around = {"tools": types.SimpleNamespace(luxalgo=LuxAlgo()), "backtests": Backtests(), "queries": Queries(), **around}
    return module.AgentService(settings=AgentSettings.from_config(SETTINGS), store=ConversationStore(root), provider=None, proposals=None,
                               scripts=Scripts(), key=None, publish=lambda *_, **__: None, clock=lambda: 1_796_200_000.0, **around)


# ── what a conversation is about ──

MORE_SUBJECTS = (
    {}, {"kind": "day", "id": 5}, {"kind": "day", "id": f"{DAY}\n"}, {"kind": "day", "id": "2026-13-45"}, {"kind": "luxalgo", "id": "long\n"}, {"kind": "luxalgo", "id": "a" * 122},
    {"kind": "incident", "id": "trader", "at": f"{DAY} 10:00\n"}, {"kind": "incident", "id": "trader", "at": None}, {"kind": "incident", "id": "Trader", "at": f"{DAY} 10:00"},
    {"kind": "signal", "id": "u1", "day": "x"}, {"kind": "signal", "id": "u1", "day": 5}, {"kind": "signal", "id": "u1", "day": "2026-11-30"},
    {"kind": "script", "id": "s1", "version": 3}, {"kind": "script", "id": "s1", "version": 0}, {"kind": "script", "id": "s1", "version": "2"},
    {"kind": "script", "id": "s1", "version": 2.0}, {"kind": "script", "id": "s9"}, {"kind": "run", "id": "r9"}, {"kind": "run", "id": "r9", "day": DAY}, {"kind": "run", "id": "r1", "day": 5},
    {"kind": "change", "id": "0a1b2c3d", "label": None, "change": {"of": "rule", "changes": []}}, {"kind": "change", "id": "0a1b2c3d", "label": "l" * 300, "change": {"of": "config"}},
    {"kind": "change", "id": "0a1b2c3d", "label": "x", "change": {"of": "config", "changes": ["é" * 10_700]}}, {"kind": "change", "id": "0a1b2c3d", "label": "x", "change": "config"},
    {"kind": "draft", "id": "0a1b2c3e", "script_id": "s1", "base_version": 3, "label": "mine é"}, {"kind": "draft", "id": "0a1b2c3e", "script_id": "s9", "base_version": 1},
    {"kind": "draft", "id": "0a1b2c3e", "script_id": "s1"}, {"kind": "draft", "id": "0a1b2c3e", "script_id": "s1", "base_version": "1"}, {"kind": "draft", "id": "x", "script_id": "s1", "base_version": 1},
    {"kind": "file", "id": "f0000000000"}, {"kind": None, "id": "x"},
)


@answers(PACKAGE, "subjects", count=len(SUBJECTS) + len(MORE_SUBJECTS) + 50)
def subjects(draw: random.Random, count: int):
    """How a subject is named, or refused in words; then lists attached to a conversation that holds some already; then what an admin without much refuses."""
    every = (*SUBJECTS, *MORE_SUBJECTS)
    few = [each for each in SUBJECTS if each["kind"] not in ("change", "draft", "briefing")]

    async def tried(ask) -> dict:
        try:
            return {"found": said(await ask)}
        except Exception as refused:
            return {"refused": type(refused).__name__, "words": str(refused)}

    with tempfile.TemporaryDirectory() as root:
        whole = a_service(root)
        bare = a_service(root, tools=types.SimpleNamespace(luxalgo=None), backtests=None, queries=None)
        for number in range(count):
            if number < len(every):
                yield {"given": said(every[number]), **asyncio.run(tried(whole._subject(every[number])))}
            elif number % 4 == 0:
                given = draw.choice(few)
                yield {"given": said(given), "bare": True, **asyncio.run(tried(bare._subject(given)))}
            else:
                attach = [draw.choice(few) for _ in range(draw.choice((1, 1, 2, 3, 6)))]
                if draw.random() < 0.15:
                    attach.append(draw.choice(MORE_SUBJECTS))
                held = []
                for each in draw.sample(few, draw.choice((0, 1, 2, 4))):
                    known = asyncio.run(tried(whole._subject(each)))
                    held += [json.loads(known["found"])] if "found" in known else []
                yield {"given": said(attach), "held": said(held), **asyncio.run(tried(whole._attached(attach, held)))}


# ── what is shared of it ──

def a_kind(draw):
    return draw.choice(({"shape": "trend", "size": "wide", "direction": "up"}, {"shape": "range", "size": "quiet"}, {"shape": "trend", "size": None}, {"shape": "trend"},
                        {"shape": None, "size": "wide"}, {}, None))


def a_session(draw, day: str) -> dict:
    kind = a_kind(draw)
    session = {
        "day": day, "weekday": 2, "us": draw.choice((None, "early_close")), "us_name": None, "window": "day", "windows": [{"name": "day", "type": kind}, {"name": "us", "type": None}],
        "type": kind, "status": draw.choice(("ok", "partial")), "why": draw.choice(([], ["it rose all day é"])), "known_at_open": {"gap": "up", "before": "range"},
        "lockbox": draw.random() < 0.2, "sessions_like_it": [{"day": "2026-11-20"}],
        "figures": draw.choice((None, {}, {"change_percent": 0.5, "range_percent": 1.0, "other": 3, "gap_percent": None}, {"efficiency_walk": 0.25, "close_location": 1})),
        "against_the_sessions_before": draw.choice((None, {}, {"another": 1, "borrowed": False, "relative_range": 1.1, "sessions_before": 20})),
        "after_its_first_minutes": draw.choice((None, [], [{"minutes": 30, "look": {"shape": "trend", "size": "wide", "sessions": 5}}, {"minutes": 60, "look": None}, {"look": {"direction": None}}])),
        "results": draw.choice((None, [], [{"id": "real", "total": -1.5}])), "untested": draw.choice((None, [], ["c1"])),
    }
    for key in draw.sample(tuple(session), draw.choice((0, 0, 0, 1, 5))):
        del session[key]
    return session


def a_table(draw) -> dict:
    cells = (None, {}, {"trend": {"mean": 1.5, "n": 3, "too_few": True}, "range": None, "wide": {"mean": -0.25, "n": 8}}, {"range": {"mean": 0, "n": 9}, "quiet": {"mean": 2.0, "n": 1}})
    rows = [{"id": f"c{number}", "name": "A é", "all": {"mean": 0.5, "n": 12}, "cells": draw.choice(cells)} for number in range(draw.choice((0, 2, 5)))]
    if rows and draw.random() < 0.3:
        rows[0] = {"cells": cells[2]}
    return {"rows": draw.choice((rows, rows, rows, rows, None))}


MOMENTS = ("2026-12-01T09:30:00Z", "2026-12-01T14:59:59.250000Z", "2026-12-01T00:05:00+01:00", "2026-10-25T00:50:00Z", "2026-10-25T01:20:00Z", "2026-03-29T00:50:00Z", "x")


def a_view(draw) -> dict:
    """A run's day as chart_view says it, some of its trades round the hours the clocks change."""
    trades = [{"id": number + 1, "direction": draw.choice(("long", "short")), "in": draw.choice((*MOMENTS, None)), "out": draw.choice((*MOMENTS, None)),
               "result_percent": draw.choice((-7.25, -0.004, -12, -1.005, 0, 3.5, None, "x", True)), "exit_reason": draw.choice(("Stop-loss hit é", None, ""))} for number in range(draw.choice((0, 2, 4)))]
    for trade in trades:
        if draw.random() < 0.1:
            del trade[draw.choice(tuple(trade))]
    zones = ({"timezone": "America/New_York"}, {"timezone": "Europe/Paris"}, {"timezone": "Mars/Base"}, {"timezone": None}, {}, None)
    return {"view": draw.choice((zones[0], zones[1], *zones)), "trades": draw.choice((trades, trades, trades, None))}


def an_indicator(draw, slug: str) -> dict:
    found = {"slug": slug, "name": "SM é", "author": "LuxAlgo", "family": "f", "date_displayed": None, "url": "u", "concepts": ["c"], "body_markdown": draw.choice(("wé " * 3, "word " * 1_202, None, "")), "image_url": "i"}
    for key in draw.sample(tuple(found), draw.choice((0, 0, 2))):
        del found[key]
    return found


def a_source(draw) -> dict:
    licence = draw.choice(("// CC BY-NC-SA 4.0\n// © LuxAlgo\n", "", "// This work is licensed under the Mozilla Public License 2.0\n// © someone\n"))
    source = {"available": True, "complete": draw.random() < 0.7, "source": draw.choice((f"{licence}//@version=6\r\nplot(close)\n", None)), "total_lines": draw.choice((None, 0, 420)), "chart_url": draw.choice(("v", None))}
    return source if draw.random() < 0.8 else {key: source[key] for key in ("available", "source")}


def an_answer(draw, name: str, arguments: dict) -> tuple[str, bool]:
    chance = draw.random()
    if chance < 0.07:
        return f"{name} cannot be read é", True
    if chance < 0.13:
        return draw.choice(("no JSON", "[]", "[1]", "null", "{}", "5", '"a text é"', '{"rules": 5}' if name != "rule_list" else "{}")), False
    if name == "rule_list":
        rules = [{"id": draw.choice((f"k{number}", f"k{number}", None)), "name": draw.choice(("The breakout é", "It's", None, "")), "mode": draw.choice(("live", "live", "shadow", "off")), "signals": 3.0}
                 for number in range(draw.choice((0, 2, 5)))]
        return said({"rules": draw.choice((rules, rules, rules, None)), "revision": "x"}), False
    if name == "market_days":
        return said(a_session(draw, arguments["day"]) if arguments["part"] == "session" else a_table(draw)), False
    if name == "data_signals" and arguments["limit"] == 500:
        rows = [{"signal_uuid": uuid, "action": "long", "at": None, "position_id": draw.choice((None, 7829220002, "p1", 0, ""))} for uuid in draw.sample(("u1", "u2", "u3"), draw.choice((1, 3, 3)))]
        return said({"items": draw.choice((rows, rows, rows, None))}), False
    if name == "chart_view":
        return said(a_view(draw)), False
    if name == "luxalgo_call":
        slug = arguments["arguments"]["slug"]
        return said(an_indicator(draw, slug) if arguments["tool"] == "library_get_indicator" else a_source(draw)), False
    return f"<{name} é>", False


class Told:
    """A session of tools, each call kept with what it was answered."""

    def __init__(self, draw, offered):
        self.draw, self.offered, self.calls, self.conversation_id = draw, offered, [], CONVERSATION

    def offers(self, name):
        return name in self.offered

    async def call(self, name, arguments, request, progress=None, stopping=None):
        from src.admin.agent.tools import ToolAnswer

        text, is_error = an_answer(self.draw, name, arguments)
        picture = "a picture" if name == "chart_view" and self.draw.random() < 0.7 else None
        self.calls.append({"tool": name, "arguments": said(arguments).replace(said(LINES)[1:-1], "<lines>"), "request": request, "text": text, "is_error": is_error, "picture": picture})
        return ToolAnswer(text=text, is_error=is_error, picture=picture and picture.encode(), picture_title=picture and "Its day é")


SHARED = (
    {"kind": "run", "id": "r1", "label": "Stops at 7 é"}, {"kind": "run", "id": "r2", "label": ""}, *({"kind": "run", "id": "r1", "day": DAY, "label": "Stops at 7 é, Tue 01 Dec 2026"},) * 4,
    {"kind": "script", "id": "s1", "label": "Kernel", "version": 3}, {"kind": "script", "id": "s1", "label": None}, *({"kind": "rule", "id": "k1", "label": "The breakout é"},) * 2,
    {"kind": "position", "id": "p1", "label": "long Turbo L"}, *({"kind": "signal", "id": "u1", "day": DAY, "label": f"long signal of {DAY}"},) * 2,
    *({"kind": "day", "id": DAY, "label": f"the day of {DAY}"},) * 5, {"kind": "incident", "id": "trader", "at": f"{DAY} 10:00", "label": f"trader at {DAY} 10:00 UTC"},
    {"kind": "incident", "id": "rabbitmq", "at": f"{DAY} 10:00", "label": f"rabbitmq at {DAY} 10:00 UTC"}, *({"kind": "briefing", "id": "2026-12-02", "label": "the day ahead, 2026-12-02"},) * 2,
    {"kind": "change", "id": "0a1b2c3d", "label": "a change é", "change": {"of": "config", "changes": [{"path": "a.b", "before": 7, "after": 7.0}]}},
    *({"kind": "draft", "id": "0a1b2c3e", "label": "a draft of Kernel", "script_id": "s1", "base_version": 1},) * 2, *({"kind": "luxalgo", "id": "smart-money", "label": "LuxAlgo's SM é"},) * 2,
)


def a_paper(draw) -> dict:
    """The days on paper of the signals received, as the Backtests service lists them."""
    day = {"day": DAY, "run_id": "d1", "state": draw.choice(("done", "done", "done", "failed", "no_entry")), "day_percent": draw.choice((1.25, -0.004, 0, None, -3)), "trades": draw.choice((3, 0, None))}
    return draw.choice(({}, {"live": None}, *({"live": {"days": draw.choice(([day], [{"day": "2026-11-30", "state": "no_entry"}, day], [], None)),
                                                        "reference": draw.choice((None, {"run_id": "r1", "name": "ref é"}, {"run_id": "r1", "name": None}, {"run_id": None}))}},) * 6))


# A draft whose changes are too long to be shared whole: its lines are named, not repeated, in what is kept.
LINES = "".join(f"line {number}\n" for number in range(4000))


def short(text: str) -> str:
    """A long text by its digest and its length."""
    return text if len(text) <= 6_000 else f"{hashlib.sha256(text.encode()).hexdigest()} of {len(text)}"


def written(draw, store) -> None:
    """What the store holds: the draft of a review, and the debriefs of days before."""
    store.create({"id": CONVERSATION})
    base = "//@version=6\na\nb\nc\n"
    draft = draw.choice((base, base.replace("b", "B é"), base + LINES, "", "x"))
    if draw.random() < 0.9:
        store.write_file(CONVERSATION, "draft.pine", draft)
    for number, day in enumerate(draw.sample(("2026-11-27", "2026-11-30", DAY, "2026-12-02"), draw.choice((0, 1, 3)))):
        identity = f"20261202-08000{number}-abcdef"
        store.create({"id": identity, "status": draw.choice(("done", "done", "running", "failed")), "debrief": draw.choice(({"day": day}, {"day": day}, {"day": None}))})
        for event in draw.choice(([], [{"event": "request", "prompt": "Debrief it"}], *([{"event": "request", "prompt": "Debrief it"}, {"event": "answer", "text": draw.choice(("Flat é", "d" * 3100, ""))}],) * 3)):
            store.append(identity, "activity", {"at": "2026-12-02T08:00:00Z", "request": 0, **event})


@answers(PACKAGE, "shared", count=130)
def shared(draw: random.Random, count: int):
    for _ in range(count):
        with tempfile.TemporaryDirectory() as root:
            paper = a_paper(draw)
            backtests = types.SimpleNamespace(paper=lambda with_reports=True: paper) if draw.random() < 0.95 else None
            service, subject = a_service(root, backtests=backtests), draw.choice(SHARED)
            written(draw, service.store)
            offered = OFFERED if draw.random() < 0.8 else draw.sample(OFFERED, 4)
            session = Told(draw, offered)
            found = asyncio.run(service._shared(session, subject, 2))
            text, pictures = found if isinstance(found, tuple) else (found, [])
            files = {}
            for folder, _, names in os.walk(root) if subject["kind"] in ("draft", "briefing") else ():
                for name in names:
                    with open(os.path.join(folder, name), encoding="utf-8", newline="") as in_file:
                        files[os.path.relpath(os.path.join(folder, name), root)] = in_file.read().replace(LINES, "<lines>")
            yield {"subject": said(subject), "offered": list(offered), "paper": said(paper) if backtests else None, "files": files, "calls": session.calls, "text": short(text),
                   "pictures": [f"{picture.decode()}, {title}, {tool}" for picture, title, tool in pictures]}
