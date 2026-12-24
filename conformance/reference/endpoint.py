"""
What Claude's endpoint offers, how it reads a tool's arguments and how it answers the protocol
(src/admin/mcp_server, on the SDK mcp 2.3.0 and pydantic): asked of the server itself, with nothing behind its tools.
"""

import datetime
import hashlib
import json
import logging
import random
import unittest.mock

from conformance.reference import answers
from conformance.reference.agent_core import value, words

TOOLS = "internal/admin/endpoint/tools"
ARGUMENTS = "internal/admin/endpoint/pydantic"
PROTOCOL = "internal/admin/endpoint/protocol"
MODERN = "2026-07-28"


def server():
    from src.admin.mcp_server.server import build_server

    research = unittest.mock.MagicMock()
    research.version = "9.9.9"
    logging.getLogger("mcp").setLevel(logging.CRITICAL)
    return build_server(research)


def app():
    from mcp.server.transport_security import TransportSecuritySettings

    return server().streamable_http_app(
        streamable_http_path="/mcp", json_response=True, stateless_http=True,
        transport_security=TransportSecuritySettings(enable_dns_rebinding_protection=False),
    )


def client():
    from starlette.testclient import TestClient

    return TestClient(app(), raise_server_exceptions=False)


def post(http, body, headers):
    heard = http.post("/mcp", content=body, headers=headers)
    return {"status": heard.status_code, "type": heard.headers.get("content-type"), "answer": heard.text}


def shortened(heard: dict) -> dict:
    """A long answer (the instructions, the tools) by its sum: the same bytes give the same one."""
    if len(heard["answer"]) > 1500:
        text = heard.pop("answer").encode("utf-8")
        heard["sum"] = f"{len(text)} {hashlib.sha256(text).hexdigest()}"
    return heard


def offer() -> dict:
    """The server's instructions and its prompt, and its list of tools as a client is given it."""
    from src.admin.mcp_server.instructions import INSTRUCTIONS, RESEARCH_PROMPT

    with client() as http:
        def ask(method):
            # The shape that carries itself writes a schema as the server holds it; the other sorts its first keys.
            headers = {"Accept": "application/json", "Content-Type": "application/json",
                       "MCP-Protocol-Version": MODERN, "Mcp-Method": method}
            return post(http, json.dumps({"jsonrpc": "2.0", "id": 1, "method": method, "params": {"_meta": meta()}}), headers)

        listed, prompts = ask("tools/list"), ask("prompts/list")
    prompt = json.loads(prompts["answer"])["result"]["prompts"][0]
    return {
        "name": "wata", "title": "WATA research", "instructions": INSTRUCTIONS,
        "prompts": [{"name": prompt["name"], "title": prompt["title"], "description": prompt["description"],
                     "text": RESEARCH_PROMPT}],
        "tools": json.loads(listed["answer"])["result"]["tools"],
    }


@answers(TOOLS, "offer", count=1)
def offered(draw: random.Random, count: int):
    said = offer()
    listed = said.pop("tools")
    written = lambda of: json.dumps(of, ensure_ascii=False, separators=(",", ":"))
    yield {"offer": written(said), "tools": written(listed)}


# What may stand where an argument of each kind is asked: what a client should send, and what it should not.
TEXTS = ["", "x", "a b", "é☃", "1", " 12 ", "+3", "-0", "1_000", "1__0", "_1", "12.0", "12.00", "12.5", "1e3", ".5", "5.",
         "inf", "-Infinity", "nan", "true", "True", "false", "null", "yes", "NO", "on", "off", "t", "f", "y", "n", " true",
         "[]", "{}", '["a"]', '{"a":1}', "[1,2]", '"quoted"', "3", "2.5", "99999999999999999999", "-5", "0x10",
         "2026-10-13", "2026-02-29", "2024-02-29", "2026-13-01", "2026-01-32", "2026-1-3", "26-01-03", "2026/01/03",
         "2026-01-03T00:00:00", "2026-01-03T00:00:00Z", "2026-01-03 00:00", "2026-01-03T12:30", "2026-01-03T00:00:00.000",
         "2026-01-03T00:00:00+02:00", "2026-01-03T24:00", "2026-01-03x", "2026-01-03T", "20260103", "1767398400",
         "1767398400000", "86400", "-86400", "0", "today", "  2026-10-13", "2026-10-13 ", "x" * 80, "é" * 60]
NUMBERS = [0, 1, 2, -1, 40, 10**20, -(10**20), 0.0, 1.0, 2.5, -0.5, 1e300, 86400, 86400.0, 1767398400, 3]


def anything(draw):
    pick = draw.random()
    if pick < 0.45:
        return draw.choice(TEXTS)
    if pick < 0.65:
        return draw.choice(NUMBERS)
    if pick < 0.75:
        return draw.choice([None, True, False])
    if pick < 0.85:
        return draw.choice([[], ["a"], [1, "b", None], [{}], [{"a": 1}, 2], ["x" * 70], [1.5, "2", True, "z"]])
    return value(draw)


def fitting(draw, schema):
    """A value of the kind asked."""
    if "anyOf" in schema:
        return None if draw.random() < 0.3 else fitting(draw, schema["anyOf"][0])
    kind = schema.get("type")
    if kind == "string":
        return draw.choice(["2026-10-13", "2025-01-02"]) if schema.get("format") else draw.choice(["", "x", "us100", "1"])
    if kind == "integer":
        return draw.choice([0, 1, 7, "3", 2.0, True])
    if kind == "number":
        return draw.choice([0, 1.5, 7, "3.5", True])
    if kind == "boolean":
        return draw.choice([True, False, 0, "yes"])
    if kind == "array":
        return [fitting(draw, schema["items"]) for _ in range(draw.randint(0, 3))]
    return draw.choice([{}, {"a": 1, "b": "é"}])


@answers(ARGUMENTS, "arguments", count=700)
def validated(draw: random.Random, count: int):
    from pydantic import ValidationError

    tools = server()._tool_manager.list_tools()
    tools = [tool for tool in tools if tool.parameters.get("properties")]
    for _ in range(count):
        tool = draw.choice(tools)
        schema = tool.parameters
        given = {}
        odds = draw.choice([0.05, 0.3, 0.9])
        for name, described in schema["properties"].items():
            if draw.random() < (0.9 if name in schema.get("required", []) else 0.4):
                given[name] = anything(draw) if draw.random() < odds else fitting(draw, described)
        if draw.random() < 0.1:
            given["unknown"] = anything(draw)
        made = json.loads(json.dumps(given))
        case = {"tool": tool.name, "given": json.dumps(made, ensure_ascii=False)}
        try:
            taken = tool.fn_metadata.validate_arguments(made)
            case["want"] = json.dumps(taken, ensure_ascii=False, default=str)
        except ValidationError as e:
            case["error"] = str(e)
        yield case


def meta(**over):
    held = {"io.modelcontextprotocol/protocolVersion": MODERN,
            "io.modelcontextprotocol/clientInfo": {"name": "t", "version": "1"},
            "io.modelcontextprotocol/clientCapabilities": {}}
    held.update(over)
    return {key: item for key, item in held.items() if item is not ...}


METHODS = ["initialize", "ping", "tools/list", "tools/call", "prompts/list", "prompts/get", "resources/list",
           "resources/templates/list", "resources/read", "resources/subscribe", "completion/complete", "logging/setLevel",
           "server/discover", "subscriptions/listen", "notifications/initialized", "nothing/here", ""]


def parameters(draw, method):
    good = {
        "initialize": {"protocolVersion": draw.choice(["2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05", MODERN, "1", 3]),
                       "capabilities": draw.choice([{}, {}, {"roots": {}}, 1]),
                       "clientInfo": draw.choice([{"name": "a", "version": "1"}, {"name": "a"}, {"name": 1, "version": "1"}, "x"])},
        "tools/call": {"name": draw.choice(["nope", "data_bars", "exp_new", "", 3]),
                       "arguments": draw.choice([{}, {"zz": 1}, {"title": 3}, None, [1], "x"])},
        "prompts/get": {"name": draw.choice(["research", "research", "nope", 1]),
                        "arguments": draw.choice([None, {}, {"a": "b"}, {"a": 1}, []])},
        "resources/read": {"uri": draw.choice(["x://y", "file:///a", 1])},
        "resources/subscribe": {"uri": "x://y"},
        "completion/complete": draw.choice([{}, {"ref": {"type": "ref/prompt", "name": "research"},
                                                 "argument": {"name": "a", "value": "b"}}]),
        "logging/setLevel": {"level": draw.choice(["debug", "info", "loud"])},
        "tools/list": draw.choice([{}, {"cursor": "x"}, {"cursor": 1}]),
    }.get(method, draw.choice([{}, {"a": 1}]))
    if draw.random() < 0.15:
        good = {key: item for key, item in good.items() if draw.random() < 0.6}
    return good


def asked(draw):
    """A request of either shape, mostly well made."""
    method = draw.choice(METHODS)
    headers = {"Accept": "application/json, text/event-stream", "Content-Type": "application/json"}
    body = {"jsonrpc": "2.0", "id": draw.choice([1, 0, "a", "é", 10**19]), "method": method}
    alone = draw.random() < 0.5
    params = parameters(draw, method)
    if alone:
        headers["MCP-Protocol-Version"] = MODERN
        headers["Mcp-Method"] = method
        params["_meta"] = meta()
        named = params.get("uri" if method == "resources/read" else "name")
        if method in ("tools/call", "prompts/get", "resources/read") and isinstance(named, str):
            headers["Mcp-Name"] = named
    elif draw.random() < 0.3:
        headers["MCP-Protocol-Version"] = draw.choice(["2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"])
    if params or draw.random() < 0.7:
        body["params"] = params
    if draw.random() < 0.08:
        body["id"] = draw.choice([1.5, True, None, [], ...])
    if draw.random() < 0.06:
        body[draw.choice(["jsonrpc", "method", "params"])] = draw.choice(["1.0", 3, [], None, ...])
    if draw.random() < 0.04:
        body[draw.choice(["result", "error", "extra"])] = draw.choice([{}, {"code": 1, "message": "m"}, 3])
        if draw.random() < 0.7:
            body.pop("method", None)
    body = {key: item for key, item in body.items() if item is not ...}
    if alone and draw.random() < 0.2:
        key = draw.choice(["MCP-Protocol-Version", "Mcp-Method", "Mcp-Name"])
        wrong = draw.choice(["other", "2027-01-01", "=?base64?cmVzZWFyY2g=?=", "=?base64?@@?=", ...])
        if wrong is ...:
            headers.pop(key, None)
        else:
            headers[key] = wrong
    if alone and draw.random() < 0.12 and isinstance(params.get("_meta"), dict):
        params["_meta"] = draw.choice([
            meta(**{"io.modelcontextprotocol/protocolVersion": draw.choice(["2027-01-01", 3, ...])}),
            meta(**{"io.modelcontextprotocol/clientCapabilities": ...}), meta(**{"io.modelcontextprotocol/clientInfo": ...}),
            {}, 3, None])
        headers["MCP-Protocol-Version"] = draw.choice([MODERN, "2027-01-01"])
    if draw.random() < 0.08:
        headers["Accept"] = draw.choice(["application/json", "text/event-stream", "*/*", "text/*", "application/*;q=1", ""])
    if draw.random() < 0.05:
        headers["Content-Type"] = draw.choice(["text/plain", "APPLICATION/JSON", "application/json; charset=utf-8",
                                               "application/json,text/plain", "application/jsonx"])
    text = json.dumps(body, ensure_ascii=draw.random() < 0.5)
    if draw.random() < 0.03:
        text = draw.choice(["", " ", "nul", "[]", "[1]", "3", '"x"', "null", "[" + text + "]"])
    return text, headers


@answers(PROTOCOL, "protocol", count=260)
def spoken(draw: random.Random, count: int):
    with client() as http:
        for _ in range(count):
            body, headers = asked(draw)
            yield {"body": body, "headers": headers, **shortened(post(http, body.encode("utf-8"), headers))}


PIECES = ('{"a": 1', '{"jsonrpc": "2.0", "id": 1}', '["a", 2.5, true, null]', "tru", "fals", "nul", "NaN", "Infinity", "-Infinity", "-Inf", "01", "-", "1.", "2e", "3e+",
          "-0.5E-3x", '"\\u12', '"\\ud83d\\ude00"', '"\\ud800"', '"\\ud800\\n"', '"\\ud800x', '"\\udc00"', '"\\ud800\\u0041"', '"\\x"', '"\\', '"\t"', "[", "]", "{", "}", ",", ":",
          '"a"', "\n", " ", "+1", "\ufeff", "é", '"é', "[1,]", '{"a": 1,}', "{1: 2}", '{"a" 1}', "[" * 201 + "]" * 201, "[" * 203, '{"a":' * 201 + "1", "1" * 4301, "-" + "7" * 4300)


@answers(PROTOCOL, "broken", count=400)
def broken(draw: random.Random, count: int):
    """What the SDK's reader says of a body, which is most often no JSON. A body is of any bytes, one a letter here."""
    import pydantic_core

    for number in range(count):
        text = PIECES[number] if number < len(PIECES) else "".join(draw.choice(PIECES) for _ in range(draw.choice((1, 2, 3, 5))))
        body = text.encode("utf-8")
        if draw.random() < 0.3:
            body = body[:draw.randrange(len(body) + 1)]
        if draw.random() < 0.15:
            at = draw.randrange(len(body) + 1)
            body = body[:at] + draw.choice((b"\xff", b'"\xff"', b'"\\n\xc3"', b"\x01", b"\xed\xa0\x80")) + body[at:]
        try:
            pydantic_core.from_json(body)
            said = ""
        except ValueError as e:
            said = str(e)
        yield {"body": body.decode("latin-1"), "said": said}


def made_value(draw: random.Random, depth: int = 0):
    """A value an answer may hold: numbers of every size, texts that a CSV must quote, lists and objects."""
    kinds = ["float", "float", "float", "int", "text", "none", "bool"] + (["list", "object"] if depth < 2 else [])
    kind = draw.choice(kinds)
    if kind == "float":
        number = draw.choice([draw.random(), draw.uniform(-2, 2) * 10 ** draw.randint(-9, 9), 29143.5435, 999.9999999, -1000.00049,
                              1000.0005, 0.0, -0.0, 1e16, 1.5e-7, float("nan"), float("inf")])
        return number
    if kind == "int":
        return draw.choice([0, -1, 12, 10 ** draw.randint(3, 18)])
    if kind == "text":
        return draw.choice(["", "a", "a,b", 'say "x"', "line\nnext", "cr\r", "é☃", " spaced ", ";"])
    if kind == "none":
        return None
    if kind == "bool":
        return draw.random() < 0.5
    if kind == "list":
        return [made_value(draw, depth + 1) for _ in range(draw.randint(0, 3))]
    return {f"k{index}": made_value(draw, depth + 1) for index in range(draw.randint(0, 3))}


def said_of(work):
    """What a call answers, or what it refuses with."""
    from src.admin.mcp_server.budget import Refused

    try:
        return {"gave": work()}
    except Refused as refusal:
        return {"refused": str(refusal)}


@answers(TOOLS, "shape", count=500)
def shaped(draw: random.Random, count: int):
    from src.admin.mcp_server import shape

    start = datetime.date(2026, 10, 1)
    for _ in range(count):
        items = [made_value(draw, 2) for _ in range(draw.choice([0, 1, 3, 7]))]
        offset, limit = draw.choice([-1, 0, 1, 3, 7, 9]), draw.choice([0, 1, 2, 7, 499, 500, 501])
        columns = [f"c{index}" for index in range(draw.randint(1, 3))]
        rows = [[made_value(draw, 2) for _ in columns] for _ in range(draw.randint(0, 3))]
        first = start + datetime.timedelta(days=draw.randint(0, 9))
        last = draw.choice([None, first + datetime.timedelta(days=draw.choice([-1, 0, 1, 4, 5, 6, 40]))])
        longest = draw.choice([1, 5, 40])
        given = {"value": made_value(draw), "items": items, "offset": offset, "limit": limit, "columns": columns, "rows": rows,
                 "first": first.isoformat(), "last": last and last.isoformat(), "longest": longest}
        said = {
            "compacted": shape.compacted(given["value"]),
            "page": said_of(lambda: shape.page(items, offset, limit)),
            "csv": shape.csv_text(columns, rows),
            "period": said_of(lambda: [day.isoformat() for day in shape.period(first, last, longest)]),
        }
        yield {"given": json.dumps(given), "said": json.dumps(said)}


class Room:
    """What check_room asks of Claude's research, made up."""

    def __init__(self, given: dict):
        self.limits = unittest.mock.Mock(max_waiting_runs=given["most_waiting"], runs_per_day=given["a_day"],
                                         max_day_simulations=given["most_days"], min_free_disk_gb=given["disk_kept"])
        self.clock = lambda: given["now"]
        self.free_disk_gb = lambda: given["free"]
        self.given = given

    def service(self):
        return unittest.mock.Mock(waiting_of=lambda _: self.given["waiting"], run_ids=lambda made_by: self.given["ids"],
                                  live_settings=lambda: unittest.mock.Mock(closed_dates=self.given["closed"]))


@answers(TOOLS, "guards", count=500)
def guarded(draw: random.Random, count: int):
    from src.admin.mcp_server import guards

    for _ in range(count):
        now = datetime.datetime(2026, 10, 20, draw.randint(0, 23), 30, tzinfo=datetime.timezone.utc).timestamp()
        first = datetime.date(2025, 12, 15) + datetime.timedelta(days=draw.randint(0, 40))
        last = first + datetime.timedelta(days=draw.randint(-3, 30))
        body = draw.choice([
            {}, {"baseline": {"repetitions": draw.choice([0, 1, 100, 500, "7", 2.5, True, None])}}, {"baseline": 3},
            {"sweep": {"axes": [{"values": [1] * draw.randint(0, 4)} for _ in range(draw.randint(0, 3))]}},
            {"sweep": {"axes": [3, {}]}}, {"sweep": [1]}, {"sweep": {}}, {"sweep": {"axes": None}},
        ])
        given = {
            "first": first.isoformat(), "last": last.isoformat(), "body": body,
            "closed": draw.sample(["25/12/2025", "01/01/2026", "26/12/2025", "19/01/2026", "2025-12-24"], draw.randint(0, 3)),
            "most_waiting": draw.randint(1, 4), "waiting": draw.randint(0, 5), "a_day": draw.randint(1, 4),
            "ids": [draw.choice(["20261020-a", "20261019-b", "20261021-c", "20261020-d"]) for _ in range(draw.randint(0, 5))],
            "most_days": draw.choice([1, 100, 1000, 10000, 1234567]), "disk_kept": draw.choice([1, 5]),
            "free": draw.choice([None, 0.0, 0.96, 1.0, 4.949, 5.0, 120.0]), "now": now,
        }
        room = Room(given)
        days = guards.trading_days(room, first, last)
        cost = draw.choice([guards.cost_of(body, days), given["most_days"], given["most_days"] + 1])
        given["cost"] = cost
        said = {
            "days": days, "cost": guards.cost_of(body, days), "room": said_of(lambda: guards.check_room(room, cost)),
        }
        yield {"given": json.dumps(given), "said": json.dumps(said)}
