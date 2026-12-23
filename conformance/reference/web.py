"""How a request is read, refused and answered: FastAPI, pydantic and Starlette, as the services use them."""

import asyncio
import json
import re
import urllib.parse
from datetime import date
from typing import Any, Literal

from conformance.reference import answers

WEB = "internal/web"

TEXTS = (
    "", " ", "a", "ab", "abcd", "abcde", "abcdef", "éàü", "日本語です", "5", "-3", "+7", "007", "-0", "1_000", "1__0", "_1", "1_", "5.0", "5.", "5.5", ".5", "-.5", " 5 ", "5 5", "1e3",
    "1E-2", "nan", "inf", "-inf", "infinity", "0x10", "12345678901234567890", "-12345678901234567890", "true", "TRUE", "True", "yes", "no", "off", "On", "t", "F", "0", "1", "2", "null",
    "open", "closed", "opened", "asc", "desc\n", "a/b", "a b", "a%b", "a+b", "x&y", "\u00a05", "5\n", "+", "-", "--5", "1.000", "1.0_0", "0.1", "5.01", "2.0000001",
)
DAYS = (
    "2026-10-12", "2026-1-12", "2026-13-01", "2026-00-01", "2026-02-30", "2024-02-29", "2026-02-29", "2026-10-00", "2026-10-32", "20261012", "2026/10/12", "2026-10/12", "2O26-10-12", "2026-1O-12",
    "2026-10-1x", "12-10-2026", "2026-10-12T00:00:00", "2026-10-12T00:00", "2026-10-12 00:00:00Z", "2026-10-12_00:00:00.000", "2026-10-12t00:00:00,0", "2026-10-12T00:00:00+02:00",
    "2026-10-12T00:00:00-0530", "2026-10-12T00:00:00+02", "2026-10-12T10:00:00", "2026-10-12T00:00:00.5", "2026-10-12T00:00:00.0000001", "2026-10-12T00:00:00.", "2026-10-12T24:00:00",
    "2026-10-12T00:60:00", "2026-10-12T00:00:60", "2026-10-12T0:00:00", "2026-10-12T00-00", "2026-10-12T00:0", "2026-10-12T00:00:0", "2026-10-12T0x:00", "2026-10-12T00:x0", "2026-10-12T00:00:xx",
    "2026-10-12X00:00:00", "2026-10-12T00:00:00Zulu", "2026-10-12T00:00:00*", "2026-10-12T00:00:00+24:00", "2026-10-12T00:00:00+02:60", "2026-10-12T00:00:00+02:0", "2026-10-12T00:00:00+x2:00",
    "2026-10-12T00:00:00+02:001", "2026-10-12T00:00:00\u221202:00", "2026-10-12T", "2026-10-12Z", "2026-10-122", "1760227200", "1760227201", "1760227200000", "1760227200.0", "1760227200.5",
    "-86400", "-20000000000", "300000000000000", "0", "today", "2026-10-12 ", " 2026-10-12", "2026-10", "-19999958400", "20000044800", "-62135596800000", "-62135683200000", "-62167305600000",
    "253402300800000", "9223372036854775808", "+86400", "++1", "+-1", ".", "86400.", "-.0", "1.2.3", "1760227200.0000004", "1760227200.0000006", "1760227200000.4", "0000-01-01", "0001-01-01",
    "2026-10-12T00:00:00.x", "2026-10-12T00:00:00.0000009", "2026-10-12T00:00:00.123456789", "2026-10-12T00:00:00+2", "2026-10-12T00:00:00+02:", "2026-10-12T00:00:00+0200", "2026-10-12T00:00:00+0260",
    "2026-10-12T00:00:00\u22120", "2026-10-12T00:00-1", "2026-10-12T00:00.5", "2026-10-12T000000", "2026-10-12T00:00:00é", "2026-10-12T00:00:00zz", "\uff12\uff10\uff12\uff16-10-12",
)


def the_app():
    """Routes that take each kind of field the services' routes take, and answer what they were given."""
    from fastapi import APIRouter, Body, Depends, FastAPI, File, HTTPException, Query, Request, UploadFile
    from pydantic import BaseModel, Field

    app = FastAPI()

    @app.get("/texts")
    async def texts(plain: str = "none", needed: str = Query(max_length=5), short: str | None = Query(None, max_length=5), between: str | None = Query(None, min_length=2, max_length=4),
                    status: str | None = Query(None, pattern="^(open|closed)$"), order: str = Query("asc", pattern="^(asc|desc)$"), renamed: str | None = Query(None, alias="from")):
        return {"plain": plain, "needed": needed, "short": short, "between": between, "status": status, "order": order, "from": renamed}

    @app.get("/numbers")
    async def numbers(limit: int = Query(200, ge=1, le=2000), offset: int = Query(0, ge=0), whole: int | None = None, least: int | None = Query(None, ge=1), above: float | None = Query(None, gt=0),
                      share: float = Query(0.5, ge=0.1, le=5), on: bool = False):
        return {"limit": limit, "offset": offset, "whole": whole, "least": least, "above": above, "share": share, "on": on}

    @app.get("/days/{day}")
    async def days(day: date, first: date | None = Query(None, alias="from"), last: date | None = Query(None, alias="to")):
        return {"day": day, "from": first, "to": last}

    @app.get("/lists")
    async def lists(ref: list[str] | None = Query(None), about: list[str] = Query(default=[], max_length=3), few: list[str] | None = Query(None, max_length=2)):
        return {"ref": ref, "about": about, "few": few}

    @app.get("/places/{place}/of/{count}")
    async def places(place: str, count: int):
        return {"place": place, "count": count}

    class Pin(BaseModel):
        id: str = Field(max_length=12)
        version: int = Field(ge=1)

    class Everything(BaseModel):
        name: str = Field(max_length=8)
        path: str = Field("/", min_length=1, max_length=6, pattern="^/")
        revision: int
        mode: Literal["off", "shadow", "live"] = "off"
        kind: Literal["autopilot"] | None = None
        days: int | None = Field(None, ge=0, le=30)
        percent: float = Field(1.5, ge=0.1, le=5)
        amount: float | None = Field(None, ge=1000, le=1_000_000)
        on: bool
        off: bool | None = None
        first: date | None = Field(None, alias="from")
        tags: list[str] | None = None
        ids: list[str] = Field(min_length=1, max_length=3)
        horizons: list[int] | None = None
        pin: Pin
        pins: list[Pin] = Field([], max_length=2)
        other: Pin | None = None
        config: dict[str, Any]
        parts: dict[str, str] = {}
        kept: dict[str, int] = {}
        rows: list[dict] | None = Field(None, max_length=2)
        value: bool | int | float | str

    @app.post("/everything")
    async def everything(body: Everything):
        return {**{("from" if name == "first" else name): value for name, value in body.model_dump().items()}, "given": sorted("from" if name == "first" else name for name in body.model_fields_set)}

    @app.post("/pins/{pin}", status_code=201)
    async def pin(pin: str, body: Pin, force: bool = False):
        return {"pin": pin, "id": body.id, "version": body.version, "force": force}

    @app.put("/object")
    async def an_object(body: dict[str, Any]):
        return body

    @app.put("/maybe-object")
    async def maybe_object(body: dict[str, Any] = Body(default={})):
        return body

    @app.patch("/maybe")
    async def maybe(body: Pin | None = None):
        return None if body is None else body.model_dump()

    @app.put("/file")
    async def a_file(file: UploadFile = File(...)):
        return {"name": file.filename, "size": len(await file.read())}

    @app.delete("/pins/{pin}", status_code=204)
    async def gone(pin: str):
        return None

    @app.get("/refused/{status}")
    async def refused(status: int):
        raise HTTPException(status_code=status, detail="No, « thank you »", headers={"Retry-After": "5"} if status == 429 else None)

    async def signed_in(request: Request):
        if "x-session" not in request.headers:
            raise HTTPException(status_code=401, detail="Not signed in")

    private = APIRouter(dependencies=[Depends(signed_in)])

    @private.get("/private/{number}")
    async def private_number(number: int):
        return {"number": number}

    app.include_router(private)
    return app


def _asked(draw) -> dict:
    """A request: a method, a target, headers, a body."""
    text = lambda: draw.choice(TEXTS)  # noqa: E731
    query = lambda *names: [(name, text()) for name in names if draw.random() < 0.6 for _ in range(draw.choice((1, 1, 1, 2)))]  # noqa: E731
    headers, body, method = {}, None, "GET"
    kind = draw.choice(("texts", "numbers", "days", "days", "lists", "places", "everything", "everything", "everything", "everything", "pins", "object", "maybe", "file", "elsewhere", "refused", "private"))
    if kind == "texts":
        path, asked = "/texts", query("plain", "needed", "short", "between", "status", "order", "from", "unknown")
        asked += [("needed", "yes")] if draw.random() < 0.5 else []
    elif kind == "numbers":
        path, asked = "/numbers", query("limit", "offset", "whole", "least", "above", "share", "on")
    elif kind == "days":
        path, asked = f"/days/{urllib.parse.quote(draw.choice(DAYS), safe='')}", [(name, draw.choice((*DAYS, text()))) for name in ("from", "to") if draw.random() < 0.6]
    elif kind == "lists":
        path, asked = "/lists", query("ref", "about", "about", "few", "few")
    elif kind == "places":
        path, asked = f"/places/{urllib.parse.quote(text(), safe='')}/of/{urllib.parse.quote(text(), safe='')}", []
    elif kind == "private":
        path, asked, headers = f"/private/{draw.choice(('5', 'x'))}", [], draw.choice(({}, {"x-session": "1"}))
    elif kind == "refused":
        path, asked = f"/refused/{draw.choice((404, 409, 422, 429, 503))}", []
    elif kind == "file":
        method, path, asked = "PUT", "/file", []
        headers, body = _form(draw)
    elif kind == "elsewhere":
        method = draw.choice(("GET", "POST", "DELETE", "HEAD", "PUT"))
        path, asked = draw.choice(("/", "/nowhere", "/texts/", "/texts/needed", "/numbers//", "/pins/a", "/pins/", "/days/2026-10-12/", "/everything", "/object", "/object/", "/places/a/of")), [("needed", "x")]
    else:
        method = {"everything": "POST", "pins": "POST", "object": "PUT", "maybe": "PATCH"}[kind]
        path = {"everything": "/everything", "pins": "/pins/a%20b", "object": draw.choice(("/object", "/maybe-object")), "maybe": "/maybe"}[kind]
        asked = [("force", text())] if kind == "pins" and draw.random() < 0.3 else []
        headers = {"content-type": draw.choice(("application/json",) * 9 + ("application/json; charset=utf-8", "application/problem+json", "text/plain", "application/x-www-form-urlencoded", ""))}
        if draw.random() < 0.06:
            body = draw.choice(('', 'null', '{', '[1', "{'a': 1}", '"text"', '5', '[]', '{"a": 1} x', '{"é": tru}', '\ufeff{}'))
        else:
            body = json.dumps(_everything(draw) if kind == "everything" else _pin(draw) if draw.random() < 0.8 else _any(draw), ensure_ascii=draw.random() < 0.5)
    if not headers.get("content-type", "x"):
        del headers["content-type"]
    target = path + ("?" + urllib.parse.urlencode(asked) if asked else "")
    return {"method": method, "target": target, "headers": headers, "body": body}


def _form(draw) -> tuple[dict, str]:
    """A form with a file in it, or something else."""
    parts, names = [], draw.sample(("file", "other"), draw.choice((0, 1, 1, 2)))
    for named in names:
        file_name = draw.choice(('; filename="a.pine"', '; filename="é.csv"', "", '; filename="a b.txt"'))
        kind = draw.choice(("", "Content-Type: text/plain\r\n"))
        parts.append(f'--edge\r\nContent-Disposition: form-data; name="{named}"{file_name}\r\n{kind}\r\n{draw.choice(("", "abc", "é", "a line"))}\r\n')
    body = "".join(parts) + "--edge--\r\n"
    said = draw.choice(("multipart/form-data; boundary=edge",) * 8 + ("application/x-www-form-urlencoded", "application/json", "text/plain"))
    if said.startswith("application/x"):
        body = draw.choice(("file=abc", "other=1", ""))
    return {"content-type": said}, body


def _any(draw, depth: int = 0) -> Any:
    kind = draw.randrange(12)
    if kind < 4:
        return draw.choice(TEXTS + DAYS[:6])
    if kind < 6:
        return draw.choice((0, 1, 2, -1, 5, 30, 31, 1000, 2**63, -(2**70), 10**6, 86400, 1760227200, 1760227200000, 1760227200001, -(2**63)))
    if kind < 8:
        return draw.choice((0.0, 1.0, -0.0, 0.5, 5.0, 5.000001, 1e16, 1e300, -1e300, 0.1, 999.9, 2.5e-7, 86400.0, 1760227200000.0))
    if kind < 10 or depth > 1:
        return draw.choice((True, False, None))
    if kind == 10:
        return [_any(draw, depth + 1) for _ in range(draw.randrange(4))]
    return {draw.choice(("a", "b", "id", "é")): _any(draw, depth + 1) for _ in range(draw.randrange(3))}


def _pin(draw) -> Any:
    pin = {"id": "aaaa", "version": draw.choice((1, 2, 7))}
    if draw.random() < 0.25:
        pin[draw.choice(("id", "version", "more"))] = _any(draw)
    if draw.random() < 0.1:
        pin.pop(draw.choice(("id", "version")), None)
    return pin


def _everything(draw) -> dict:
    """Every field as it should be, but for a few."""
    body = {
        "name": "a name", "path": "/a", "revision": 3, "mode": draw.choice(("off", "shadow", "live")), "kind": draw.choice(("autopilot", None)), "days": draw.choice((None, 0, 30)), "percent": draw.choice((1, 2.5)),
        "amount": draw.choice((None, 1000, 2500.5)), "on": draw.random() < 0.5, "off": draw.choice((None, True)), "from": draw.choice((None, "2026-10-12")), "tags": draw.choice((None, [], ["a", "b"])), "ids": ["a"],
        "horizons": draw.choice((None, [1, 2])), "pin": _pin(draw), "pins": [_pin(draw) for _ in range(draw.choice((0, 1, 2, 3)))], "other": draw.choice((None, {"id": "b", "version": 1})), "config": {"b": 1, "a": [1.0, None]},
        "parts": {"token": "x"}, "kept": {"bars": 3}, "rows": draw.choice((None, [{"a": 1}])), "value": draw.choice((True, 5, 5.0, "x", 0.1)),
    }
    for _ in range(draw.choice((0, 0, 1, 2, 5))):
        body[draw.choice(list(body))] = _any(draw)
    for name in draw.sample(list(body), draw.choice((0, 0, 1, 3))):
        del body[name]
    return body


@answers(WEB, "requests", count=260)
def requests(draw, count):
    """A request, and all of its answer that a client reads."""
    from fastapi.testclient import TestClient

    client = TestClient(the_app(), base_url="http://admin.test", raise_server_exceptions=False, follow_redirects=False)
    for _ in range(count):
        asked = _asked(draw)
        body = asked["body"].encode() if asked["body"] is not None else None
        answer = client.request(asked["method"], asked["target"], headers=asked["headers"], content=body)
        if answer.status_code == 500 or asked["target"].split("?")[0].endswith("/."):
            continue  # what pydantic takes and Python then cannot write; a path the client asks otherwise
        if answer.is_success and re.search(r"[:\[]-?\d{19}", answer.text):
            continue  # a whole number past what a machine counts in, which no page of WATA sends
        yield {**asked, "status": answer.status_code, "said": {name: answer.headers[name] for name in ("content-type", "allow", "location", "retry-after", "content-length") if name in answer.headers},
               "answer": answer.text}


async def as_it_comes(app, method: str, target: str, *, headers: tuple[tuple[bytes, bytes], ...] = (), body: bytes = b"", client: str = "127.0.0.1") -> tuple[int, dict[str, str], str]:
    """
    A request handed over as uvicorn hands one, no client having put its address or its headers in order: its status, its
    headers and its text. What the application raises was answered first, as uvicorn's caller reads it.
    """
    path, _, query = target.partition("?")
    scope = {"type": "http", "asgi": {"version": "3.0"}, "http_version": "1.1", "method": method, "scheme": "http", "path": urllib.parse.unquote(path), "raw_path": path.encode(), "root_path": "",
             "query_string": query.encode(), "headers": list(headers), "client": (client, 40000), "server": ("127.0.0.1", 80), "state": {}}
    bodies, answered = [{"type": "http.request", "body": body, "more_body": False}], []

    async def receive():
        if bodies:
            return bodies.pop()
        await asyncio.Event().wait()  # whoever asks stays there

    async def send(message):
        answered.append(message)

    try:
        await app(scope, receive, send)
    except Exception:
        if not answered:
            raise
    start = next(message for message in answered if message["type"] == "http.response.start")
    return start["status"], {name.decode(): value.decode("latin-1") for name, value in start["headers"]}, b"".join(message.get("body", b"") for message in answered).decode()


@answers(WEB, "queries", count=150)
def queries(draw, count):
    """A query as an address has it, put in order by nobody."""
    names = ("needed", "needed", "needed", "short", "from", "n%65eded", "nee+ded", "", "needed%", "\u00e9")
    values = ("a", "", "a%20b", "a+b", "%", "a%", "%4", "%zz", "%C3%A9", "%c3%a9", "%E9", "\u00e9", "\u00e9%A9", "%C3\u00e9", "a;b", ";", "a=b", "=", "%26", "%2", "%00", "%25", "\u65e5")

    async def ask():
        for _ in range(count):
            parts = [name + (draw.choice(("=", "=", "=", "=", "")) and "=" + draw.choice(values)) for name in (draw.choice(names) for _ in range(draw.randint(0, 3)))]
            query = draw.choice(("&", "&", "&", "&&", ";")).join(parts)
            status, _, answer = await as_it_comes(app, "GET", "/texts?" + query)
            yield {"query": query, "status": status, "answer": answer}

    app = the_app()
    yield from _all(ask())


@answers(WEB, "headers", count=40)
def headers(draw, count):
    """A header sent once, twice or not at all, in whatever bytes."""
    from fastapi import FastAPI, Request

    app = FastAPI()

    @app.get("/header")
    async def header(request: Request):
        return {"value": request.headers.get("X-Asked")}

    async def ask():
        for _ in range(count):
            sent = ["".join(draw.choice(("a", "Bearer ", ",", "127.0.0.1", "\u00e9", "\u00c3\u00a9", "\u00a0", "\u0085")) for _ in range(draw.randint(0, 4))) for _ in range(draw.choice((0, 1, 1, 1, 2)))]
            _, _, answer = await as_it_comes(app, "GET", "/header", headers=[(b"x-asked", value.encode("latin-1")) for value in sent])
            yield {"sent": sent, "value": json.loads(answer)["value"]}

    yield from _all(ask())


def _all(asked) -> list:
    async def gathered():
        return [one async for one in asked]
    return asyncio.run(gathered())


@answers(WEB, "unwritable", count=1)
def unwritable(draw, count):
    """What an answer cannot hold: a number JSON has not, half a pair of UTF-16."""
    from fastapi import FastAPI
    from fastapi.responses import JSONResponse

    app = FastAPI()

    @app.put("/given")
    async def given(body: Any = _body()):
        return JSONResponse(content=body)

    async def ask():
        for body in ('{"a": 1.5}', "NaN", '{"a": [Infinity]}', '"\\ud800"', '{"\\udfff": 1}', '["a\\ud83d\\ude00"]', '"\u00e9"', "-Infinity"):
            status, headers, answer = await as_it_comes(app, "PUT", "/given", headers=((b"content-type", b"application/json"),), body=body.encode())
            yield {"body": body, "status": status, "kind": headers["content-type"], "answer": answer}

    yield from _all(ask())


def _body():
    from fastapi import Body
    return Body()


def described(app, only=lambda path: True) -> list[dict]:
    """What each route of an application takes, from its OpenAPI document, without the words around it."""
    document = app.openapi()

    def bare(schema):
        if "$ref" in schema:
            schema = document["components"]["schemas"][schema["$ref"].rsplit("/", 1)[1]]
        kept = {}
        for key, value in schema.items():
            if key in ("title", "description", "examples") and not isinstance(value, dict) or key == "default" and value is None:
                continue
            if key == "properties":
                value = {name: bare(one) for name, one in value.items()}
            elif key in ("items", "additionalProperties") and isinstance(value, dict):
                value = bare(value)
            elif key == "anyOf":
                value = [bare(one) for one in value]
            elif isinstance(value, float) and value.is_integer():
                value = int(value)
            kept[key] = value
        return kept

    routes = []
    for path, item in document["paths"].items():
        for method, one in item.items():
            if not only(path):
                continue
            body = one.get("requestBody")
            routes.append({
                "method": method.upper(), "path": path, "status": int(next(iter(one["responses"]))),
                "takes": [{"in": taken["in"], "name": taken["name"], "required": taken["required"], "schema": bare(taken["schema"])} for taken in one.get("parameters", [])],
                "body": body and {"required": body.get("required", False), **{"type": kind for kind in body["content"]}, "schema": bare(next(iter(body["content"].values()))["schema"])},
            })
    return routes


@answers(WEB, "routes", count=1)
def routes(draw, count):
    """What each route says it takes, as OpenAPI has it."""
    for route in described(the_app()):
        yield {"route": f"{route['method']} {route['path']}", "described": json.dumps(route, sort_keys=True, ensure_ascii=False)}
