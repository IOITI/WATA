"""
What the admin does with LuxAlgo (src/admin/luxalgo.py, luxalgo_auth.py, luxalgo_compat.py, luxalgo_knowledge.py): what
it makes of the answers LuxAlgo gives, of the sources it reads and of its own files. LuxAlgo is never asked: every answer
here is made up.
"""

import asyncio
import base64
import json
import re
from contextlib import asynccontextmanager
from types import SimpleNamespace
from unittest import mock
from urllib.parse import parse_qs, urlsplit

from conformance.reference import answers

PACKAGE = "internal/admin/luxalgo"

WORDS = ["slug", "trend", "a b", "é", "Unknown", "", "x" * 130, "O'Brien", 'say "hi"', "line\nbreak", "#/$defs/a", "😀"]
NUMBERS = [0, 1, -3, 7, 24, 1000, 1.0, 2.5, 1e-7, 1e22, 123456789012345678901234567890]


def said(rng, deep=2):
    """A value of JSON."""
    kinds = ["text", "number", "boolean", "null"] + (["list", "object"] if deep else [])
    kind = rng.choice(kinds)
    if kind == "text":
        return rng.choice(WORDS)
    if kind == "number":
        return rng.choice(NUMBERS)
    if kind == "boolean":
        return rng.random() < 0.5
    if kind == "null":
        return None
    if kind == "list":
        return [said(rng, deep - 1) for _ in range(rng.randrange(3))]
    return {rng.choice(["a", "b", "slug", "page", "é"]): said(rng, deep - 1) for _ in range(rng.randrange(3))}


def dumps(value) -> str:
    return json.dumps(value, ensure_ascii=False)


def a_property(rng, deep=1):
    kind = rng.choice(["string", "integer", "number", "boolean", "array", "object", "enum", "const", "ref", "any"])
    if kind == "string":
        found = {"type": "string"}
        if rng.random() < 0.5:
            found[rng.choice(["minLength", "maxLength"])] = rng.choice([0, 1, 5, 200])
        if rng.random() < 0.2:
            found["pattern"] = rng.choice(["^[a-z-]+$", "a", r"^\d+$"])
        if rng.random() < 0.2:
            found["format"] = "uri"
        return found
    if kind in ("integer", "number"):
        found = {"type": kind}
        if rng.random() < 0.6:
            found[rng.choice(["minimum", "maximum", "exclusiveMinimum", "multipleOf"])] = rng.choice([1, 2, 0.5, 100])
        return found
    if kind == "array":
        found = {"type": "array", "items": a_property(rng, 0) if deep else {"type": "number"}}
        if rng.random() < 0.3:
            found["maxItems"] = rng.choice([0, 1, 3])
        return found
    if kind == "object":
        return {"type": "object", "properties": {"a": a_property(rng, 0)} if deep else {}, "additionalProperties": rng.random() < 0.5}
    if kind == "enum":
        return {"enum": rng.sample(["a", "b", "trend", 1, None, "é"], 2)}
    if kind == "const":
        return {"const": rng.choice(["a", 1, True, None])}
    if kind == "ref":
        return {"$ref": rng.choice(["#/$defs/a", "#/$defs/none", "#", "https://example.com/s.json", "other.json", 5, None,
                                    "é" * 200])}
    return rng.choice([{}, {"anyOf": [{"type": "string"}, {"type": "null"}]}, {"type": ["string", "null"]},
                       {"oneOf": [{"type": "integer"}, {"minimum": 2}]}, {"not": {"type": "string"}}, True, False])


def a_schema(rng):
    names = rng.sample(["slug", "page", "text", "limit", "é", "context"], rng.randrange(1, 4))
    schema = {"type": "object", "properties": {name: a_property(rng) for name in names}}
    if rng.random() < 0.6:
        schema["required"] = rng.sample(names + ["context", "query"], rng.randrange(1, 3))
    if rng.random() < 0.3:
        schema["title"] = "Arguments"
    if rng.random() < 0.3:
        schema["$defs"] = {"a": rng.choice([{"type": "string"}, {"type": "integer"}, {"$ref": "http://e.example/x"}])}
    if rng.random() < 0.3:
        schema["additionalProperties"] = rng.choice([False, True, {"type": "string"}])
    if rng.random() < 0.08:
        schema[rng.choice(["type", "required", "properties", "minProperties"])] = rng.choice([5, "no", [1], {"a": 1}])
    if rng.random() < 0.05:
        schema["$schema"] = rng.choice(["http://json-schema.org/draft-07/schema#", "http://json-schema.org/draft-04/schema#",
                                        "https://json-schema.org/draft/2020-12/schema", "urn:none"])
    return schema


def arguments_for(rng, schema):
    properties = schema.get("properties") if isinstance(schema.get("properties"), dict) else {}
    found = {}
    for name in properties:
        if rng.random() < 0.7 and name != "context":
            found[name] = rng.choice([said(rng), "trend", 3, "a-slug"])
    if rng.random() < 0.15:
        found[rng.choice(["extra", "é", "O'Brien"])] = said(rng)
    return found


@answers(PACKAGE, "arguments", count=250)
def arguments(rng, count):
    from src.admin.luxalgo import _without_context, arguments_refusal

    for index in range(count):
        schema = a_schema(rng)
        if index == 0:
            schema = {}
        try:
            cleaned = _without_context(schema)
        except (AttributeError, TypeError):
            continue  # a schema Python cannot clean fails its whole listing
        given = arguments_for(rng, cleaned)
        yield {"schema": dumps(schema), "arguments": dumps(given), "cleaned": dumps(cleaned),
               "want": arguments_refusal("library_search", given, cleaned)}


class Stub:
    """A client of the MCP SDK that answers what a question says."""

    def __init__(self, tools, result, asked):
        self.tools, self.result, self.asked = tools, result, asked

    async def list_tools(self):
        return SimpleNamespace(tools=[SimpleNamespace(**tool) for tool in self.tools])

    async def call_tool(self, name, arguments):
        from mcp_types import CallToolResult

        self.asked.append((name, arguments))
        return CallToolResult.model_validate(self.result)


def client_of(tools, result, asked, **given):
    from src.admin.luxalgo import LuxAlgo

    client = LuxAlgo(**given)

    @asynccontextmanager
    async def answering(token, seconds=None):
        yield Stub(tools, result, asked)

    client._client = answering
    return client


def a_listing(names):
    return [{"name": name, "description": f"  The {name}.\n", "input_schema": {"type": "object", "properties": {
        "context": {"type": "string"}, "slug": {"type": "string"}, "limit": {"type": "integer"}}, "required": ["context"]}}
        for name in names]


def outcome(made):
    from src.admin.luxalgo import LuxAlgoRefused, LuxAlgoUnknown

    try:
        return {"text": asyncio.run(made())}
    except LuxAlgoRefused as e:
        return {"error": str(e), "unknown": isinstance(e, LuxAlgoUnknown)}


def a_result(rng):
    texts = [rng.choice(['{"a": 1}', "plain words", "", '{"error": "Unknown indicator slug \'x\'."}', '{"error": "too many"}',
                         '{"error": 5}', '{"error": null}', '{"other": 1}', "[1, 2]", "Unknown concept slug", "unknown_ slug",
                         "An UNKNOWN family SLUG here", "Unknown é slug", "xUnknown a slug", "e" * 700,
                         '{"error": "%s"}' % ("z" * 600), '{"error": ["a"]}', "NaN"])
             for _ in range(rng.randrange(0, 3))]
    content = [{"type": "text", "text": text} for text in texts]
    if rng.random() < 0.15:
        content.insert(rng.randrange(len(content) + 1), {"type": "image", "data": "aGk=", "mimeType": "image/png"})
    result = {"content": content, "isError": rng.random() < 0.4}
    if rng.random() < 0.5:
        result["structuredContent"] = rng.choice([
            {"result": "x"}, {"result": "x", "more": 1}, {}, {"a": said(rng), "é": said(rng)}, {"z": 1.0, "a": 1e-7}])
    return result


@answers(PACKAGE, "answers", count=360)
def results(rng, count):
    for _ in range(count):
        tool = rng.choice(["library_search", "library_get_indicator", "journal_add_trade", "propfirms_get", "quant_save"])
        served = [tool] if rng.random() < 0.93 else []
        result, structured = a_result(rng), rng.random() < 0.5
        given = rng.choice([{}, {"slug": "a-slug"}, {"slug": "No Slug"}, {"limit": 5, "context": "mine"},
                            {"limit": "five"}, {"slug": "é"}, {"slug": "a", "limit": 3}])
        asked = []
        client = client_of(a_listing(served), result, asked)
        answered = outcome(lambda: client.call(tool, given, structured=structured))
        yield {"tool": tool, "served": served, "arguments": dumps(given), "structured": structured, "result": dumps(result),
               "sent": dumps(asked[0][1]) if asked else None, "want": answered}


@answers(PACKAGE, "tools", count=90)
def tools(rng, count):
    names = ["library_search", "library_get_indicator", "journal_add_trade", "luxalgo_account", "trackers_latest",
             "edge_stats", "propfirms_validate_strategy"]
    for _ in range(count):
        listed = []
        for name in rng.sample(names, rng.randrange(1, len(names))):
            schema = a_schema(rng)
            if not isinstance(schema.get("properties"), dict) or not isinstance(schema.get("required", []), list):
                schema = {}
            listed.append({"name": name, "description": rng.choice([None, "", "  words \n", "é"]), "input_schema": schema})
        client = client_of(listed, {}, [])
        yield {"listed": dumps([{"name": tool["name"], "description": tool["description"], "inputSchema": tool["input_schema"]}
                                for tool in listed]), "want": dumps(asyncio.run(client.tools()))}


@answers(PACKAGE, "source", count=250)
def sources(rng, count):
    for _ in range(count):
        found = {"slug": "x", "name": rng.choice(["The Name", "", None]), "available": rng.choice([True, False, 1, None]),
                 "complete": rng.choice([True, True, False, None]), "chart_url": rng.choice(["https://c.example/x", None]),
                 "source": rng.choice(["", "plot(close)\r\nplot(open)", None,
                                       "// licensed under CC BY-NC-SA 4.0\r\n// © LuxAlgo\r\nplot(1)\r\n"])}
        if rng.random() < 0.5:
            found["shown_lines"], found["total_lines"] = rng.choice([8, 0, None]), rng.choice([120, None])
        if rng.random() < 0.1:
            found = rng.choice(["words", [1], 5])
        result = {"content": [{"type": "text", "text": dumps(found)}]}
        client = client_of(a_listing(["library_get_source_code"]), result, [])
        yield {"result": dumps(result), "want": outcome(lambda: whole(client))}


async def whole(client):
    return dumps(await client.source("a-slug"))


class Times:
    at = 1_000_000.0

    def __call__(self):
        return self.at


@answers(PACKAGE, "limits", count=14)
def limits(rng, count):
    """Calls one after the other, at their moments: which of them LuxAlgo is asked, which are kept, which wait."""
    for _ in range(count):
        clock = Times()
        asked = []
        client = client_of(a_listing(["library_get_indicator", "library_search"]), {"content": []}, asked, clock=clock)
        steps = []
        for _ in range(rng.randrange(5, 40)):
            clock.at += rng.choice([0, 1, 500, 3599, 3600, 3601, 30000])
            step = {"at": clock.at, "tool": rng.choice(["library_get_indicator", "library_search"]),
                    "slug": rng.choice("abc"), "times": rng.choice([1, 1, 1, 150, 299]) if rng.random() < 0.15 else 1}
            before = len(asked)
            for number in range(step["times"]):
                given = {"slug": step["slug"]} if step["times"] == 1 else {"limit": number}
                answered = outcome(lambda: client.call(step["tool"], given))
            steps.append({**step, "asked": len(asked) - before, "error": answered.get("error")})
        yield {"steps": steps}


def a_pine(rng):
    pieces = ["alertcondition", "alert", "strategy", "plot", "(", ")", "[", "]", ",", " ", "  ", "\n", "=", "title", "title =",
              "message", '"Long"', '"Short"', "'é'", '"a\\"b"', '"', "'", "//", "cond", ".", "_", "x", '""', "é", "\\", "\t",
              'alertcondition(c, "A", "m")', 'alertcondition(c, title="B")', "alert(", "my.alert(", "strategy(\"s\")",
              "alertcondition (x, \n title = 'C' , message='m')", "ta.crossover(a, b)"]
    return "".join(rng.choice(pieces) for _ in range(rng.randrange(0, 30)))


@answers(PACKAGE, "declared", count=900)
def declarations(rng, count):
    from src.admin.luxalgo_compat import declared

    for _ in range(count):
        source = a_pine(rng)
        yield {"source": source, "want": dumps(declared(source))}


@answers(PACKAGE, "entry", count=250)
def entries(rng, count):
    from src.admin.luxalgo_compat import entry_of

    for _ in range(count):
        source = rng.choice(['alertcondition(c, "Long", "m")', "plot(close)", "alert('x')", a_pine(rng)])
        checked = {}
        if rng.random() < 0.9:
            checked["ok"] = rng.choice([True, False, 1, 0])
        if rng.random() < 0.6:
            checked["error"] = rng.choice([{"message": "Undeclared x"}, {"message": "e" * 500}, {"line": 2}, "words", "", None,
                                           {}, {"message": None}, {"message": ""}, 5])
        if rng.random() < 0.6:
            checked["tradingview_rules"] = [rng.choice([{"severity": "error", "message": "bad"}, {"severity": "warning"},
                                                        {"severity": "error"}, "no"]) for _ in range(rng.randrange(6))]
        if rng.random() < 0.6:
            checked["runner"] = rng.choice([{"pinets": "0.13.1+zone-format"}, {}, None])
        for key in ("plots", "inputs"):
            if rng.random() < 0.5:
                checked[key] = rng.choice([[1, 2], [], {"a": 1, "b": 2}, None])
        if rng.random() < 0.5:
            checked["alerts_on_made_up_bars"] = rng.choice([{"Long": 3}, {}, None])
        if rng.random() < 0.05:
            checked = None
        found = {"slug": "a-slug", "name": rng.choice(["Name", None]), "source": source}
        at = rng.choice([0.0, 1_791_763_200.999, 1_800_000_000.5])
        yield {"found": dumps(found), "checked": dumps(checked), "at": at, "want": dumps(entry_of(found, checked, at))}


@answers(PACKAGE, "account", count=300)
def accounts(rng, count):
    from src.admin.luxalgo_auth import _account_of

    for _ in range(count):
        claims = {}
        for key in ("email", "name", "preferred_username"):
            if rng.random() < 0.5:
                claims[key] = rng.choice(["op@example.com", "", "é" * 300, 5, None, "A Name"])
        middle = base64.urlsafe_b64encode(dumps(claims).encode()).decode()
        if rng.random() < 0.7:
            middle = middle.rstrip("=")
        for _ in range(rng.choice([0, 0, 0, 1, 2])):
            where = rng.randrange(len(middle) + 1)
            middle = middle[:where] + rng.choice(["!", "=", "==", " ", "+", "/", "A", "é", "\n"]) + middle[where:]
        if re.search(r"=.*[\w+/-]", middle, re.DOTALL):
            continue  # 3.14.11 reads on past padding that is not at the end, those before it stop there: the Go's test
        token = rng.choice(["head." + middle + ".sig", "head." + middle, middle, "a.b.c", "", None, "x.!!!.y"])
        try:
            want = _account_of(token)
        except AttributeError:
            continue  # claims that are no object: Python fails the sign-in, Go names nobody
        yield {"token": dumps(token), "want": want}


@answers(PACKAGE, "origin", count=400)
def origins(rng, count):
    from src.admin.luxalgo_auth import _ORIGIN

    pieces = ["http://", "https://", "ftp://", "admin.example", ":8443", "/", "?", "#", " ", "\n", "\t", "é", "\x1c", "@",
              "HTTP://", "\xa0"]
    for _ in range(count):
        origin = rng.choice(["https://", "http://", ""]) + "".join(rng.choice(pieces) for _ in range(rng.randrange(5)))
        if _ORIGIN.match(origin):
            origin = origin.removesuffix("\n")  # which Python takes after it, and Go does not
        yield {"origin": origin, "want": bool(_ORIGIN.match(origin))}


@answers(PACKAGE, "pasted", count=600)
def pasted(rng, count):
    pieces = ["code", "state", "error", "iss", "=", "&", "?", "#", "+", "%41", "%", "%zz", "%C3%A9", "%FF", " ", "\t", "\n",
              "abc", "é", ";", "https://a.example/api/luxalgo/callback"]
    for _ in range(count):
        address = rng.choice(["", "https://a.example/cb?", "?", "  "]) + "".join(
            rng.choice(pieces) for _ in range(rng.randrange(14)))
        query = parse_qs(urlsplit(address).query)
        yield {"address": address, "want": {name: values[0] for name, values in query.items()}}


@answers(PACKAGE, "server", count=250)
def server(rng, count):
    """What the authorisation server answers, and what the admin makes of it."""
    import httpx

    from src.admin.errors import NotPossible
    from src.admin.luxalgo_auth import LuxAlgoSignIn

    good = {"issuer": "https://app.luxalgo.com/api/auth",
            "authorization_endpoint": "https://app.luxalgo.com/api/auth/oauth2/authorize",
            "token_endpoint": "https://app.luxalgo.com/api/auth/oauth2/token",
            "registration_endpoint": "https://app.luxalgo.com/api/auth/oauth2/register",
            "code_challenge_methods_supported": ["S256"]}
    for _ in range(count):
        metadata = dict(good)
        for key in rng.sample(list(good), rng.choice([0, 0, 1, 2, 5])):
            metadata[key] = rng.choice(["https://elsewhere.example", None, [], ["plain"]])
        status = rng.choice([200, 200, 200, 201, 301, 400, 401, 500, 503])
        body = dumps(metadata)
        if status >= 400:
            body = rng.choice(["", "words", dumps({"error": "invalid_grant"}), dumps({"error_description": "d" * 300}),
                               dumps({"error_description": "", "error": "e"}), dumps({"error": 5}), "{}"])
        elif rng.random() < 0.1:
            body = rng.choice(["", "not json", "{}"])
        registered = rng.choice([{"client_id": "c-1"}, {"client_id": ""}, {}, {"client_id": 42}])

        def handler(request, status=status, body=body, registered=registered):
            if request.url.path.endswith("oauth-authorization-server"):
                return httpx.Response(status, content=body.encode())
            return httpx.Response(200, json=registered)

        sign_in = LuxAlgoSignIn(vault=None, http=lambda: httpx.AsyncClient(transport=httpx.MockTransport(handler)))
        try:
            url = asyncio.run(sign_in.begin("https://admin.example"))
            query = {name: values[0] for name, values in parse_qs(urlsplit(url).query).items()}
            want = {"client": query["client_id"], "names": list(query)}
        except NotPossible as e:
            want = {"error": str(e)}
        yield {"status": status, "metadata": body, "registered": dumps(registered), "want": want}


@answers(PACKAGE, "known", count=45)
def knowledge(rng, count):
    from src.admin import luxalgo_knowledge

    slugs, scripts = ["one", "two", "three", "four"], ["s1", "s2", "s3", "s4", "s5"]
    for _ in range(count):
        origins = {script: rng.choice([
            {"provider": "luxalgo", "slug": rng.choice(slugs), "taken_at": "2026-10-01T08:00:00Z", "by": "operator"},
            {"provider": "luxalgo", "slug": rng.choice(slugs)}, {"provider": "other", "slug": "one"},
            {"provider": "luxalgo", "slug": ""}]) for script in rng.sample(scripts, rng.randrange(5))}
        metas = [{"id": script, "name": f"Script {script}", "made_by": rng.choice([None, "claude"]),
                  "version": rng.randrange(1, 4)} for script in rng.sample(scripts, rng.randrange(6))]
        rules = [{"id": f"r{number}", "name": f"Rule {number}", "mode": rng.choice(["off", "shadow", "live"]),
                  "made_by": rng.choice([None, "claude"]), "script": {"id": rng.choice(scripts)}}
                 for number in range(rng.randrange(4))]
        runs = [{"id": f"run{number}", "name": rng.choice(["A run", None]), "source": rng.choice(
            [{"script": {"id": rng.choice(scripts)}}, {"script": None}, {}, None]),
            "status": rng.choice([{"state": "done"}, None]), "headline": rng.choice([{"total_percent": 1.5}, None]),
            "made_by": rng.choice(["claude", None])} for number in range(rng.choice([0, 3, 14, 30]))]
        days = [{"day": f"2026-10-{day:02d}", "day_percent": 0.5, "trades": 2,
                 "outside": rng.random() < 0.3} for day in range(20, 20 - rng.randrange(8), -1)]
        paper = {"rules": {rule["id"]: {"days": days} for rule in rules if rng.random() < 0.7}}
        compat = {slug: rng.choice([{"state": "runs", "checked_at": "2026-10-02T00:00:00Z", "compiles": True, "error": None,
                                     "alertconditions": ["Long"], "alert_calls": 0, "strategy": False, "plots": 2,
                                     "inputs": 1, "sha256": "x", "pinets": "1"}, {}, {"state": "cut"}])
                  for slug in rng.sample(slugs, rng.randrange(3))}
        checked = rng.sample(slugs, rng.randrange(3))
        summaries = {slug: {"verdict": "ready"} for slug in slugs if rng.random() < 0.3}
        abouts = ([f"luxalgo:{slug}" for slug in slugs] + [f"run:{run['id']}" for run in runs]
                  + [f"rule:{rule['id']}" for rule in rules])
        verdicts = {about: {"tone": "mixed", "line": "Said.", "at": "2026-10-03T00:00:00Z", "conversation": "c1",
                            "subject": about} for about in rng.sample(abouts, len(abouts) // 2)}

        class Verdicts:
            def __init__(self, path, verdicts=verdicts):
                self.verdicts = verdicts

            def all(self):
                return self.verdicts

            def of(self, asked):
                return {about: self.verdicts[about] for about in asked[:200] if about in self.verdicts}

        class Rules:
            def __init__(self, store, rules=rules):
                self.rules = rules

            def load(self):
                return {"rules": self.rules}

        backtests = rng.random() < 0.85
        ctx = SimpleNamespace(
            script_origins=SimpleNamespace(all=lambda: origins), ta_scripts=SimpleNamespace(scripts=lambda: metas),
            luxalgo_compat=SimpleNamespace(all=lambda: compat),
            rule_checks=SimpleNamespace(store=SimpleNamespace(luxalgo_slugs=lambda: checked),
                                        luxalgo_summary=lambda slug: summaries.get(slug)),
            settings=SimpleNamespace(agent_path="", backtests_enabled=backtests),
            backtests=SimpleNamespace(list_runs=lambda: runs, paper=lambda with_reports: paper))
        asked = rng.choice([None, None, ["one"], ["two", "two", "nowhere"], []])
        whole = rng.random() < 0.6
        with mock.patch.object(luxalgo_knowledge, "VerdictStore", Verdicts), \
                mock.patch.object(luxalgo_knowledge, "RuleStore", Rules):
            want = luxalgo_knowledge.known(ctx, asked, whole=whole)
        yield {"origins": dumps(origins), "scripts": metas, "rules": rules, "runs": dumps(runs) if backtests else None,
               "paper": dumps(paper), "compat": dumps(compat), "checked": checked, "summaries": dumps(summaries),
               "verdicts": dumps(verdicts), "asked": asked, "whole": whole, "want": dumps(want)}
