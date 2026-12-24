"""
The AI agent's sessions (src/admin/agent/tools.py ToolSession): what each call answers the model, what it asks of the
MCP endpoint and of the admin, and what the request made by it. The endpoint, the admin's reads, LuxAlgo and the memory
are scripted stand-ins, each reply made up; the proposals, the verdicts and the charts are the real ones, on folders.
"""

import asyncio
import base64
import copy
import hashlib
import json
import re
import tempfile
from datetime import datetime, timezone
from types import SimpleNamespace
from unittest import mock

from conformance.reference import answers
from conformance.reference.agenttools import FLAGS

PACKAGE = "internal/admin/agent/tools"
CONVERSATION = "20261012-080000-a1b2c3"
START = 1_791_792_000  # 12 Oct 2026, 08:00:00 UTC
PNG = base64.b64encode(b"\x89PNG made up").decode()

SAMPLES = [
    "Trend", "a", "", "  padded  ", "é ß 😀", "x" * 61, "y" * 121, "z" * 2001, "0123456789ab", "20261012-093000-ab12cd",
    "2026-10-12", "2026-13-40", "2026-1-5", "2026-10-12 09:30", "2026-10-12 09:30\n", "08:00", "24:00", "name-1", "Name",
    "library_search", "trackers_latest", "propfirms_get", "library_get_source_code", "nothing_here", "squeeze-momentum",
    "Slug", "run:20261012-093000-ab12cd", "rule:0123456789ab", "day:2026-10-12", "day:2026-02-30", "position:42",
    "luxalgo:squeeze-momentum", "luxalgo:none", "close_position", "sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789",
    "pa_k", "k1", "K",
]


def dumps(value) -> str:
    return json.dumps(value, ensure_ascii=False)


def brief(text: str) -> str:
    return text if len(text) <= 300 else f"{text[:200]}…{len(text)}…{hashlib.sha256(text.encode()).hexdigest()}"


def fitting(rng, schema):
    """A value the schema takes, mostly."""
    if "enum" in schema:
        return rng.choice(schema["enum"])
    kind = schema.get("type")
    if isinstance(kind, list):
        return fitting(rng, {**schema, "type": rng.choice(kind)})
    if kind == "string":
        pattern = schema.get("pattern")
        fit = [text for text in SAMPLES
               if (not pattern or re.search(pattern, text)) and len(text) <= schema.get("maxLength", 10**6)
               and len(text) >= schema.get("minLength", 0)]
        return rng.choice(fit or SAMPLES)
    if kind == "integer":
        low = schema.get("minimum", 0)
        return rng.choice([low, low + 1, schema.get("maximum", low + 30), 2, 2.0])
    if kind == "number":
        return rng.choice([schema.get("minimum", 0), schema.get("maximum", 10), 1.5, 3])
    if kind == "boolean":
        return rng.random() < 0.5
    if kind == "null":
        return None
    if kind == "array":
        low = schema.get("minItems", 0)
        count = min(low + rng.randrange(3), schema.get("maxItems", 9))
        return [fitting(rng, schema.get("items", {"type": "string"})) for _ in range(count)]
    if kind == "object" or "properties" in schema:
        properties, required = schema.get("properties", {}), schema.get("required", [])
        return {key: fitting(rng, value) for key, value in properties.items()
                if key in required or rng.random() < 0.4}
    return rng.choice(["x", 1, True])


def wrong(rng):
    return rng.choice(["text", 3, 2.5, -1, True, None, [], {}, ["a"], {"a": 1}, "y" * 4001, list(range(25))])


def spoiled(rng, value: dict, schema):
    """The arguments, sometimes with something the schema refuses."""
    value = copy.deepcopy(value)
    how = rng.choice(["missing", "wrong", "extra", "inside", "none", "none", "none", "none", "none", "none", "none"])
    if how == "missing" and value:
        del value[rng.choice([key for key in value if key != "id"])]
    elif how == "wrong" and value:
        value[rng.choice(list(value))] = wrong(rng)
    elif how == "extra":
        value[rng.choice(["format", "task_id", "seconds", "other", "é"])] = rng.choice(["csv", 1, "a"])
    elif how == "inside":
        for item in value.values():
            if isinstance(item, list) and item and isinstance(item[0], dict) and item[0]:
                item[0][rng.choice(list(item[0]) + ["odd"])] = wrong(rng)
            elif isinstance(item, dict) and item:
                item[rng.choice(list(item))] = wrong(rng)
    return value


def endpoint_answer(rng, name: str) -> dict:
    """A reply of the MCP endpoint's."""
    roll = rng.random()
    if roll < 0.12:
        return {"text": rng.choice(["Refused: é", "", "No such backtest: x"]), "error": True}
    if roll < 0.2:
        return {"text": dumps({"state": "running", "job": rng.choice(["j1", "", None])})}
    if roll < 0.25:
        return {"text": rng.choice(["not json", "[1, 2]", "3", "", "NaN", '{"a": Infinity}'])}
    if roll < 0.3:
        return {"text": "", "long": rng.choice([31_999, 32_000, 32_001, 300_000, 300_001, 70_000])}
    value = {
        "id": rng.choice(["20261012-093000-ab12cd", "", "e1"]), "saved": rng.choice([True, False, 1, None]),
        "name": rng.choice(["Trend é", None]), "version": rng.choice([1, None]), "mode": rng.choice(["shadow", None]),
        "unfinished": rng.choice([0, 1, []]),
        "runs": [{"id": f"r{n}", "state": rng.choice(["queued", "running", "done", "", None]),
                  "position": rng.choice([0, 1, 2, 3, 4, 11, 12, 13, 21, 22, 23, 101, 111, None]),
                  "progress": rng.choice([None, {}, {"total": 0}, {"total": 5}, {"total": 9, "done": 2, "phase": "days"},
                                          {"total": 3, "done": None, "phase": ""}])}
                 for n in range(rng.randrange(3))],
    }
    if rng.random() < 0.3:
        del value[rng.choice(list(value))]
    if name == "pine_get" and rng.random() < 0.7:
        value["versions"] = [{"number": n, "by": "é"} for n in range(rng.choice([0, 19, 20, 21, 40]))]
    reply = {"text": dumps(value)}
    if rng.random() < 0.35:
        reply["picture"] = PNG
        if rng.random() < 0.7:
            value["picture"] = rng.choice([{"title": "A day"}, {}, None])
            reply["text"] = dumps(value)
    return reply


def job_reply(rng) -> dict:
    roll = rng.random()
    if roll < 0.35:
        return {"running": True}
    if roll < 0.55:
        return {"answer": rng.choice([{"id": "a", "saved": True, "é": 1.5}, "text answer", "{\"id\": \"b\"}", [1], None])}
    if roll < 0.75:
        return {"pictured": [dumps({"picture": {"title": "Later"}}), PNG]}
    return {"raise": rng.choice(["NotPossible", "UnknownRun", "Other"])}


def ops_value(rng, which: str):
    if which == "health":
        return {"status": "ok", "checked_at": "2026-10-12T08:00:00+00:00", "queues": rng.choice([None, {"a": 1}]),
                "services": [{"id": "trader", "name": "Trader", "status": "ok", "detail": "é", "extra": 1}]
                * rng.choice([0, 1, 2, 2000 if rng.random() < 0.1 else 3])}
    if which == "logs":
        entries = []
        for n in range(rng.choice([0, 3, 12, 40])):
            entries.append({"timestamp": rng.choice([
                f"2026-10-12 09:{20 + n % 30:02d}:{n % 60:02d},123", "2026-10-12 09:30:00", None, "", "nonsense",
                "2026-10-12 08:00:00,000", "2026-10-12 09:40:00,999", "2026-10-12 09:20:00,000"]),
                "level": "INFO", "message": "é" * rng.choice([1, 40])})
        return {"service": "trader", "exists": rng.choice([True, False]), "modified_at": None, "entries": entries}
    return {"read": which, "é": [1.5, None], "long": "x" * rng.choice([1, 1, 33_000])}


def lux_reply(rng, which: str):
    if rng.random() < 0.15:
        return {"raise": rng.choice(["LuxAlgo does not answer", "", "é" * 1500])}
    if which == "tools":
        tools = {f"library_t{n}": {"group": rng.choice(["library", "trackers"]),
                                   "description": rng.choice(["One line\nTwo", "", "l" * 400, "a\r\nb"]),
                                   "input_schema": {"type": "object", "x": "s" * (65_000 if rng.random() < 0.06 else 1)}}
                 for n in range(rng.randrange(4))}
        tools["library_search"] = {"group": "library", "description": "Search", "input_schema": {}}
        return {"value": tools}
    if which == "call":
        return {"value": "", "long": rng.choice([0, 5, 31_999, 32_000, 32_001, 90_000])}
    if which == "source":
        return {"value": {"slug": "squeeze-momentum", "name": rng.choice(["Squeeze é", "n" * 90]), "source": "//@version=6",
                          "licence": rng.choice(["CC BY-NC-SA 4.0", "see LuxAlgo's NOTICE"]),
                          "owner": rng.choice(["LuxAlgo", None, ""])}}
    if which == "keep":
        return {"value": {"provider": "luxalgo", "slug": "s"}}
    if which == "indicator":
        return {"value": rng.choice([{"slug": "a"}, None])}
    return {"value": {"squeeze-momentum": {"scripts": []}, "é": "x" * rng.choice([1, 33_000])}}


def position_value(rng):
    return rng.choice([None, {"position": {"position_id": "42", "position_status": "Open", "action": "long",
                                           "instrument_name": "Turbo é", "execution_time_open": "2026-10-12 09:00:00"}},
                       {"position": {"position_id": "42", "position_status": "Closed"}}])


class World:
    """The stand-ins of one story: each call takes its replies from the step's, and notes what was asked."""

    def __init__(self):
        self.replies: dict = {}
        self.asked: list = []
        self.clock = 0.0

    def take(self, kind: str, *about):
        self.asked.append([kind, *about])
        queue = self.replies.get(kind) or []
        return queue.pop(0) if queue else None


def raising(reply):
    if reply is not None and "raise" in reply:
        raise RuntimeError(reply["raise"])


def answer_text(reply) -> str:
    return reply["text"] + "x" * reply.get("long", 0)


class Client:
    def __init__(self, world):
        self.world = world

    async def call_tool(self, name, arguments):
        reply = self.world.take("mcp", name, dumps(arguments)) or {"text": "{}"}
        self.world.clock += reply.get("elapsed", 0)
        content = [SimpleNamespace(type="text", text=answer_text(reply))]
        if "picture" in reply:
            content.append(SimpleNamespace(type="image", data=reply["picture"]))
        return SimpleNamespace(content=content, is_error=reply.get("error", False))


def job_answer(name: str, reply: dict):
    """What a job gives, as the MCP endpoint's jobs would."""
    from src.admin.errors import NotPossible, UnknownRun
    from src.admin.mcp_server.budget import Pictured

    if "running" in reply:
        return {"state": "running", "job": "j1"}
    if "answer" in reply:
        return reply["answer"]
    if "pictured" in reply:
        return Pictured(reply["pictured"][0], base64.b64decode(reply["pictured"][1]))
    raise {"NotPossible": NotPossible("not now é"), "UnknownRun": UnknownRun("r9")}.get(reply["raise"], KeyError("k"))


def as_go_job(name: str, reply: dict) -> dict:
    """The same, as the Go endpoint's Wait gives it: an answer as text."""
    from src.admin.mcp_server.budget import said

    if "running" in reply:
        return reply
    try:
        answer = job_answer(name, reply)
    except Exception as e:
        return {"text": str(said(name, e)[2]), "error": True}
    if "pictured" in reply:
        return {"text": answer.answer, "picture": reply["pictured"][1]}
    return {"text": answer if isinstance(answer, str) else dumps(answer)}


def research_of(world, state):
    from src.admin.errors import UnknownRun
    from src.admin.ta_rules import RuleNotFound
    from src.admin.ta_scripts import InvalidScript, ScriptConflict, ScriptNotFound

    research = mock.MagicMock()
    research.version = "0.0"

    async def wait(job, caller, seconds):
        reply = world.take("job", job, caller, seconds) or {"answer": "done"}
        return job_answer("t", reply)

    async def position_record(thing):
        return world.take("position", thing)

    def get(run):
        if world.take("run", run) is False:
            raise UnknownRun(run)  # as WATA's service says it
        return {}

    def rule(rule_id):
        if world.take("rule", rule_id) is False:
            raise RuleNotFound(f"No rule {rule_id!r}")
        return {}

    def script(script_id):
        reply = world.take("script", script_id)
        if reply is None:
            raise ScriptNotFound(f"No script {script_id!r}")
        return reply

    def refusing(reply):
        if reply and "refuse" in reply:
            kind, message = reply["refuse"]
            raise {"NotFound": ScriptNotFound, "NotPossible": ScriptConflict, "Invalid": InvalidScript}[kind](message)

    def set_family(script_id, family, by):
        reply = world.take("family", script_id, family, by)
        refusing(reply)
        return reply

    def save_how(script_id, how, revision, by):
        reply = world.take("how", script_id, how, int(revision), by)
        refusing(reply)
        return reply

    research.jobs.wait = wait
    research.queries.position_record = position_record
    research.backtests.get = get
    research.rules.rule = rule
    research.scripts.script = script
    research.details.set_family = set_family
    research.details.save_how = save_how
    if not state["details"]:
        research.details = None
    if not state["backtests"]:
        research.backtests = None
    if not state["rules"]:
        research.rules = None
    return research


def reads_of(world, state):
    from src.admin.agent import tools as t

    def read(which):
        async def reading(*about):
            if which == "changes":
                about = [at.isoformat() for at in about]
            else:
                about = []
            reply = world.take(which, *about) or {"value": {}}
            raising(reply)
            return reply["value"]

        return reading

    def logs(service, lines, level, contains):
        reply = world.take("logs", service, lines, level or "", contains or "") or {"value": {"entries": [], "exists": False}}
        raising(reply)
        return reply["value"]

    ops = None
    if state["ops"]:
        ops = t.OpsReads(health=read("health"), logs=logs if state["logs"] else None,
                         **{which: read(which) if state[which] else None
                            for which in ("trading", "changes", "engine", "release")})
    if not state["luxalgo"]:
        return ops, None

    async def tools():
        reply = world.take("tools")
        raising(reply)
        return reply["value"]

    async def call(tool, arguments):
        reply = world.take("call", tool, dumps(arguments))
        raising(reply)
        return reply["value"] + "é" * reply.get("long", 0)

    async def source(slug):
        reply = world.take("source", slug)
        raising(reply)
        return reply["value"]

    async def keep(script_id, found, by):
        reply = world.take("keep", script_id, dumps(found), by)
        raising(reply)
        return reply["value"]

    async def indicator(slug):
        reply = world.take("indicator", slug)
        raising(reply)
        return reply["value"]

    async def known(slugs):
        reply = world.take("known", dumps(slugs))
        raising(reply)
        return reply["value"]

    return ops, t.LuxAlgoReads(tools=tools, call=call, source=source, keep=keep, indicator=indicator,
                               known=known if state["known"] else None)


class MemoryFake:
    def __init__(self, world):
        self.world = world

    def answer(self, reply):
        from src.admin.agent_memory import UnknownEntry
        from src.admin.errors import InvalidRequest, NotPossible

        if "refuse" in reply:
            kind, message = reply["refuse"]
            raise {"NotFound": UnknownEntry, "NotPossible": NotPossible, "Invalid": InvalidRequest}[kind](message)
        return reply["entry"], reply.get("action")

    def save(self, author, name, *, kind, description, body, revision):
        return self.answer(self.world.take("save", name, kind, description, body, dumps(revision)))

    def forget(self, author, name, *, revision, why):
        return self.answer(self.world.take("forget", name, dumps(revision), why))[0]


def replies_for(rng, name: str, arguments) -> dict:
    """What the stand-ins answer while one call runs."""
    refuse = lambda *kinds: {"refuse": [rng.choice(kinds), rng.choice(["é is refused", "Saved meanwhile"])]}  # noqa: E731
    entry = {"name": "a-note", "revision": rng.randrange(1, 5)}
    mcp = [endpoint_answer(rng, "chart_view" if name == "luxalgo_view" else
                           "pine_save" if name == "luxalgo_save_script" else name) for _ in range(5)]
    if name == "backtest_wait":
        for reply in mcp:
            reply["elapsed"] = rng.choice([0, 40, 2000, 5400])
        mcp[-1] = {"text": dumps({"unfinished": 0})}
    jobs = [job_reply(rng) for _ in range(3)]
    jobs.append({"answer": "done"})
    return {
        "mcp": mcp, "job": jobs,
        "health": [{"value": ops_value(rng, "health")}],
        "logs": [{"value": ops_value(rng, "logs")}],
        "changes": [{"value": ops_value(rng, "changes")}],
        **{which: [rng.choice([{"value": ops_value(rng, which)}, {"raise": "no database é" * rng.choice([1, 60])}])]
           for which in ("trading", "engine", "release")},
        **{which: [lux_reply(rng, which)] for which in ("tools", "call", "source", "keep", "indicator", "known")},
        "position": [position_value(rng)], "run": [rng.random() < 0.6], "rule": [rng.random() < 0.6],
        "script": [rng.choice([None, {"name": "Trend é"}, {"name": "Trend é"}])],
        "family": [rng.choice([{"family": "Trend"}, {"family": None}, refuse("NotFound", "Invalid")])],
        "how": [rng.choice([{"revision": 2}, {"revision": 1}, refuse("NotFound", "Invalid", "NotPossible")])],
        "save": [rng.choice([{"entry": entry, "action": "created"}, {"entry": entry, "action": "changed"},
                             {"entry": entry, "action": None}, refuse("NotFound", "Invalid", "NotPossible")])],
        "forget": [rng.choice([{"entry": entry}, refuse("NotFound", "Invalid", "NotPossible")])],
    }


# The tools whose own code is here: asked for more often than the endpoint's, which are all answered alike.
OWN = ("task_done", "ask_operator", "show_chart", "set_verdict", "describe_script", "memory_save", "memory_forget",
       "propose_action", "propose_settings_change", "propose_script_change", "ops_health", "ops_logs",
       "ops_trading_now", "ops_changes", "ops_engine", "ops_release", "luxalgo_tools", "luxalgo_call",
       "luxalgo_save_script", "luxalgo_view", "luxalgo_known", "backtest_wait", "chart_view", "pine_get", "pine_save",
       "backtest_start", "backtest_derive", "exp_new", "rule_shadow_save", "data_trades")


def a_call(rng, definitions):
    named = {one["name"]: one for one in definitions}
    mine = [name for name in OWN if name in named]
    name = rng.choice([*mine, *mine, rng.choice(list(named)), "nope", "é'"])
    schema = named[name]["input_schema"] if name in named else {"type": "object", "properties": {}}
    arguments = fitting(rng, schema)
    if name == "set_verdict":
        arguments["about"] = rng.choice(["run:20261012-093000-ab12cd", "rule:0123456789ab", "day:2026-10-12",
                                         "day:2026-02-30", "position:42", "luxalgo:squeeze-momentum", "run:r1"])
    if name == "show_chart" and rng.random() < 0.7:
        arguments = {"title": "A chart", "kind": rng.choice(["line", "bar"]), "source": "made up",
                     "series": [{"key": "a", "label": "A"}],
                     **({"points": [{"t": "2026-10-12", "a": 1.5}, {"t": "2026-10-13T10:00:00", "a": None}]}),
                     "categories": [{"label": "Mon", "a": 2}]}
        del arguments["categories" if arguments["kind"] == "line" else "points"]
    if name == "ops_logs" and rng.random() < 0.9:
        arguments["around"] = rng.choice(["2026-10-12 09:30", "2026-10-12 09:30", "2026-10-12 09:30\n", "2026-13-01 09:30"])
    if rng.random() < 0.03:
        return name, rng.choice([None, [1], "text é", 3.5])
    if name in named:
        arguments = spoiled(rng, arguments, schema)
    return name, arguments


def run_states(rng) -> dict:
    """A backtest_wait's answer with runs still at it, for what a wait says of them."""
    runs = [{"id": f"r{n}", "state": rng.choice(["queued", "running", "running", "done", None]),
             "position": rng.choice([0, 1, 2, 3, 4, 11, 12, 13, 21, 22, 23, 101, 111, None]),
             "progress": rng.choice([None, {}, {"total": 5}, {"total": 9, "done": 2, "phase": "days"},
                                     {"total": 3, "done": None, "phase": ""}])} for n in range(rng.randrange(1, 4))]
    return {"text": dumps({"unfinished": rng.choice([1, 2]), "runs": runs}), "elapsed": rng.choice([1, 2000])}


def one_thing(rng, theme: str, definitions, index: int):
    """A call of a story about one thing: its bounds are only reached by asking it again and again."""
    named = {one["name"]: one for one in definitions}
    wanted = {"pictures": ["chart_view", "luxalgo_view"], "waits": ["backtest_wait", "pine_run"],
              "charts": ["show_chart"], "reads": ["ops_logs", "luxalgo_tools", "luxalgo_call"],
              "writes": ["describe_script", "set_verdict", "luxalgo_save_script", "propose_action",
                         "propose_settings_change"]}[theme]
    offered = [name for name in wanted if name in named]
    if not offered:
        return None
    name = rng.choice(offered)
    if name == "show_chart":
        return name, {"title": f"Chart {index}", "kind": "bar", "source": "made up",
                      "series": [{"key": "a", "label": "A"}], "categories": [{"label": "Mon", "a": index}]}
    arguments = fitting(rng, named[name]["input_schema"])
    if name == "set_verdict":
        arguments["about"] = rng.choice(["rule:0123456789ab", "day:2026-02-30", "position:42", "run:r1",
                                         "luxalgo:squeeze-momentum"])
    if name == "describe_script":
        arguments = {"script_id": "0123456789ab", "how_it_works": "It buys.", "revision": 0}
        if rng.random() < 0.6:
            arguments["family"] = "Trend"
            if rng.random() < 0.4:
                del arguments["how_it_works"], arguments["revision"]
        if rng.random() < 0.2 and "how_it_works" in arguments:
            arguments["how_it_works"] = "sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789"
    if name == "chart_view" and "luxalgo_view" in offered:
        name = rng.choice(["chart_view", "chart_view", "chart_view", "luxalgo_view"])
        arguments = fitting(rng, named[name]["input_schema"])
    if name in ("chart_view", "luxalgo_view") and "picture" in named[name]["input_schema"]["properties"]:
        arguments["picture"] = rng.choice([True, True, False])
        if rng.random() < 0.4:
            del arguments["picture"]
    if name == "ops_logs":
        arguments["around"] = "2026-10-12 09:30"
    if name == "luxalgo_tools":
        arguments = {} if rng.random() < 0.3 else {"tool": rng.choice(["library_search", "library_t0", "nothing"])}
    return name, arguments


def themed(rng, theme: str, name: str, replies: dict) -> dict:
    if theme == "pictures" and replies["mcp"]:
        reply = {"text": dumps({"picture": {"title": "A day"}}), "picture": PNG}
        if rng.random() < 0.1:
            reply = {"text": "refused", "error": True}
        replies["mcp"] = [reply] * 3
    if theme == "waits":
        if name == "backtest_wait":
            replies["mcp"] = [run_states(rng), run_states(rng), run_states(rng),
                              {"text": dumps({"unfinished": 0}), "elapsed": 6000}]
        else:
            replies["mcp"] = [{"text": dumps({"state": "running", "job": "j1"})}]
            replies["job"] = [{"running": True}, job_reply(rng), {"answer": "done"}]
    if theme == "writes":
        refused = {"refuse": [rng.choice(["NotFound", "Invalid", "NotPossible"]), "é is refused"]}
        replies["script"] = [{"name": "Trend é"}]
        replies["family"] = [rng.choice([{"family": "Trend"}, {"family": "Trend"}, refused])]
        replies["how"] = [rng.choice([{"revision": 1}, refused])]
        replies["source"] = [{"value": {"slug": "squeeze-momentum", "name": "Squeeze", "source": "//@version=6",
                                        "licence": "CC BY-NC-SA 4.0", "owner": "LuxAlgo"}}]
        replies["keep"] = [rng.choice([{"value": {"provider": "luxalgo"}}, {"raise": "no"}])]
        replies["mcp"] = [rng.choice([{"text": dumps({"saved": True, "id": "e1", "name": "n", "version": 1})},
                                      {"text": dumps({"saved": False})}, {"text": "taken", "error": True}])]
        replies["indicator"] = [rng.choice([{"value": {"slug": "a"}}, {"value": None}, {"raise": "no answer"}])]
    if theme == "reads":
        if name == "ops_logs":
            entries = [{"timestamp": f"2026-10-12 09:29:{n % 60:02d},000", "level": "INFO", "message": "é" + "x" * 900}
                       for n in range(rng.choice([2, 2, 38]))]
            replies["logs"] = [{"value": {"service": "trader", "exists": True, "modified_at": None,
                                          "entries": entries}}]
    return replies


def outcome(answer) -> dict:
    said = {"text": brief(answer.text), "is_error": answer.is_error}
    for key in ("runs", "proposal", "script", "experiment", "rule", "task_done", "question", "memory", "chart",
                "verdict", "picture_title"):
        value = getattr(answer, key)
        if value not in (None, []):
            said[key] = value
    if answer.picture is not None:
        said["picture"] = base64.b64encode(answer.picture).decode()
    return said


def play(rng, state, steps: int, theme: str = "") -> dict:
    from src.admin.agent import tools as t
    from src.admin.agent.proposals import Proposals
    from src.admin.agent.store import ConversationStore
    from src.admin.agent.verdicts import VerdictStore
    from src.admin.ta_scripts import ScriptStore
    from src.logging_helper.redaction import redact  # noqa: F401 (what describe_script cleans with)

    world = World()
    with tempfile.TemporaryDirectory() as folder:
        conversations = ConversationStore(f"{folder}/agent")
        conversations.create({"id": CONVERSATION, "title": "t", "status": "running", "request": 0})
        verdicts = VerdictStore(f"{folder}/agent")
        proposals = Proposals(conversations, ScriptStore(f"{folder}/ta"), lambda: START)
        research = research_of(world, state)
        ops, luxalgo = reads_of(world, state)
        tools = t.AgentTools(research, proposals, clock=lambda: START + world.clock, ops=ops, luxalgo=luxalgo,
                             memory=MemoryFake(world) if state["memory"] else None,
                             verdicts=verdicts if state["verdicts"] else None, actions=state["actions"])
        asyncio.run(tools.start())
        read_only = not theme and rng.random() < 0.08
        task = rng.random() < 0.6
        session = t.ToolSession(tools, Client(world), CONVERSATION, f"agent:{CONVERSATION}", task, read_only)
        made = []

        async def all_steps():
            for index in range(steps):
                own = theme and one_thing(rng, theme, tools.definitions(), index)
                name, arguments = own or a_call(rng, tools.definitions())
                replies = replies_for(rng, name, arguments)
                if own:
                    replies = themed(rng, theme, name, replies)
                world.replies, world.asked = copy.deepcopy(replies), []
                progress: list = []
                stop = rng.random() < 0.1
                try:
                    want = outcome(await session.call(name, arguments, index % 3, progress.append, lambda: stop))
                except Exception as e:
                    want = {"raised": type(e).__name__}
                # The hypotheses a task leaves are checked as the queue checks them, which is not this code's: what it
                # said is told to the Go side.
                given = {kind: queue for kind, queue in replies.items() if kind in {entry[0] for entry in world.asked}}
                if "job" in given:
                    asked_of = {"luxalgo_view": "chart_view", "luxalgo_save_script": "pine_save"}.get(name, name)
                    given["job"] = [as_go_job(asked_of, reply) for reply in given["job"]]
                if name == "task_done":
                    given["hypothesis"] = checked_hypotheses(arguments)
                text = dumps(want)
                text = re.sub(r"p[0-9a-f]{8}", "p#", text)
                made.append({"name": name, "arguments": dumps(arguments), "replies": dumps(given), "stop": stop,
                             "want": text, "asked": brief(dumps(world.asked)), "progress": progress})

        real_time = t.time
        with mock.patch.object(t, "time", SimpleNamespace(monotonic=lambda: world.clock, time=real_time.time)):
            asyncio.run(all_steps())
        return {"state": state, "task": task, "review": read_only, "calls": made,
                "verdicts": dumps(verdicts.all()) if state["verdicts"] else "{}"}


def checked_hypotheses(arguments) -> list:
    from datetime import date

    from src.admin.errors import InvalidRequest
    from src.admin.research_queue import checked_item

    found = []
    listed = arguments.get("next_hypotheses") if isinstance(arguments, dict) else None
    for given in listed if isinstance(listed, list) else []:
        try:
            found.append({"value": checked_item(given, date(2026, 10, 13))})
        except InvalidRequest as e:
            found.append({"refuse": str(e)})
            break
        except Exception:
            break
    return found


@answers(PACKAGE, "sessions", count=6, image=True)
def sessions(rng, count):
    themes = ["", "pictures", "waits", "charts", "reads", "writes"]
    for number in range(count):
        theme = themes[number % len(themes)]
        state = {flag: bool(theme) or rng.random() < 0.85 for flag in (*FLAGS, "backtests", "rules")}
        yield play(rng, state, 14 if theme == "pictures" else 12, theme)
