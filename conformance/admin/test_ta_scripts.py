"""
The Indicators pages and a script's: the scripts and their versions, their star, family, How it works and picture, the
libraries, the layouts of the charts, and what is refused of each.
"""

import base64

from conformance.admin import compare, ta

SETTINGS = {"admin.backtests_enabled": False, "trade.config.ta_engine": {"enabled": True}}
made = ta.files

OWN = ("id", "script_id", "created_at", "updated_at", "at", "how_updated_at", "picture_at", "favourite_at", "source")
# Ids are made by each: the scripts of a side are asked for by their names.
PNG = base64.b64decode("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")
NEW = '//@version=6\nindicator("New é")\nplot(close)\n'


def identity(side, name: str) -> str:
    return next(one["id"] for one in side.browser.get("/api/ta/scripts").json()["items"] if one["name"] == name)


def both(bench, method: str, path: str, name: str, *, status=None, **request):
    """Both asked of the script of a name, path holding {id}: each by the id its own side gave it."""
    python, go = (side.browser.request(method, path.replace("{id}", identity(side, name)), **request) for side in bench.sides)
    assert (python.status_code, python.headers.get("content-type")) == (go.status_code, go.headers.get("content-type")), (
        method, path, python.text, go.text)
    found = compare.differences(compare.read(python.text), compare.read(go.text), own=OWN) if python.content else []
    assert not found, f"{method} {path}:\n  " + "\n  ".join(found[:20])
    assert status is None or python.status_code == status, f"{method} {path}: {python.status_code} {python.text[:500]}"
    return python


def test_the_scripts_listed(bench):
    listed = bench.get("/api/ta/scripts", own=OWN).json()["items"]
    assert {one["name"] for one in listed} >= {"Maths", "Cross", "Luxe"}
    for name in ("Maths", "Cross", "Luxe", "Spare"):
        both(bench, "GET", "/api/ta/scripts/{id}", name, status=200)
        both(bench, "GET", "/api/ta/scripts/{id}/versions/1", name, status=200)
        both(bench, "GET", "/api/ta/scripts/{id}/how-it-works", name, status=200)
        both(bench, "GET", "/api/ta/scripts/{id}/how-it-works/history", name, status=200)
        both(bench, "GET", "/api/ta/scripts/{id}/picture", name, status=404)
    both(bench, "GET", "/api/ta/scripts/{id}/versions/2", "Spare", status=200)
    both(bench, "GET", "/api/ta/scripts/{id}/versions/9", "Spare", status=404)
    both(bench, "GET", "/api/ta/scripts/{id}/versions/x", "Spare", status=422)
    for name in ("Cross", "Maths", "Spare"):
        python, go = (side.browser.get(f"/api/ta/scripts/{identity(side, name)}/source.pine") for side in bench.sides)
        assert (python.status_code, python.content, python.headers["content-disposition"]) == (
            go.status_code, go.content, go.headers["content-disposition"])
    bench.get("/api/ta/libraries/Maths", own=OWN, status=200)
    bench.get("/api/ta/libraries/None", status=404)
    bench.get("/api/ta/libraries/Cross", status=404)


def test_what_is_not_there(bench):
    for missing in ("000000000000", "nope"):
        for method, path, body in (
            ("GET", "", None), ("PUT", "", {"base_version": 1}), ("DELETE", "", None), ("POST", "/duplicate", {"name": "x"}),
            ("PUT", "/family", {"family": "x"}), ("GET", "/how-it-works", None), ("PUT", "/how-it-works", {"text": "x", "revision": 0}),
            ("GET", "/how-it-works/history", None), ("GET", "/picture", None), ("DELETE", "/picture", None),
            ("POST", "/from-luxalgo", {}), ("GET", "/versions/1", None), ("GET", "/source.pine", None),
        ):
            bench.ask(method, f"/api/ta/scripts/{missing}{path}", own=OWN, **({"json": body} if body is not None else {}))


def test_a_script_made_saved_and_removed(bench):
    for body, status in (
        ({"name": "New é", "source": NEW}, 201), ({"name": "New é", "source": NEW}, 409), ({"name": "new É", "source": NEW}, None),
        ({"name": "", "source": NEW}, 422), ({"name": "x" * 161, "source": NEW}, 422), ({"name": "x" * 81, "source": NEW}, 422),
        ({"name": "No version", "source": "plot(close)"}, 422), ({"name": "JS", "source": "//@version=6\n//@PineTS\n"}, None),
        ({"name": "Empty", "source": ""}, 422), ({"name": "Big", "source": NEW + "//" + "x" * 300_000}, None),
        ({"name": "Said", "source": NEW.replace("New é", "s"), "description": "d" * 600}, None), ({"name": "x"}, 422), ({}, 422),
    ):
        bench.ask("POST", "/api/ta/scripts", json=body, own=OWN, status=status)
    for body, status in (
        ({}, 422), ({"base_version": 0}, 422), ({"base_version": 1}, None), ({"base_version": 1, "source": NEW + "// 2\n"}, 200),
        ({"base_version": 1, "source": NEW}, 409), ({"base_version": 2, "name": "Renamed"}, None), ({"base_version": 3, "description": "é"}, None),
        ({"base_version": 2, "source": "no"}, None),
    ):
        first = "Renamed" if any(one["name"] == "Renamed" for one in bench.python.browser.get("/api/ta/scripts").json()["items"]) else "New é"
        both(bench, "PUT", "/api/ta/scripts/{id}", first, json=body, status=status)
    both(bench, "PUT", "/api/ta/scripts/{id}", "Maths", json={"base_version": 1, "name": "Other"})
    both(bench, "PUT", "/api/ta/scripts/{id}", "Cross", json={"base_version": 1, "name": "Luxe"}, status=409)
    # The library a rule pins, renamed just above.
    for name, status in (("Other", 409), ("Cross", 409), ("Spare", 204)):
        python, go = (side.browser.delete(f"/api/ta/scripts/{identity(side, name)}") for side in bench.sides)
        assert (python.status_code, python.content) == (go.status_code, go.content), name
        assert python.status_code == status, python.text
    # The newest first, to the second: two saved in one second on one side only are in another order.
    python, go = (sorted(side.browser.get("/api/ta/scripts").json()["items"], key=lambda one: one["name"]) for side in bench.sides)
    assert not compare.differences(python, go, own=OWN)


def test_what_is_said_of_a_script(bench):
    ids = [identity(bench.python, name) for name in ("Cross", "Luxe")]
    for body in ({}, {"ids": [], "favourite": True}, {"ids": ids, "favourite": "maybe"}, {"ids": ids, "favourite": True},
                 {"ids": ids, "favourite": True}, {"ids": [ids[0], "000000000000", "bad"], "favourite": False}):
        bench.ask("POST", "/api/ta/scripts/favourites", json=body, own=OWN)
    for family in ("Trend é", "  spaced   out ", "x" * 41, "x" * 201, "two\nlines", "", None):
        both(bench, "PUT", "/api/ta/scripts/{id}/family", "Cross", json={"family": family})
    for body in ({"text": "# How\n\né", "revision": 0}, {"text": "again", "revision": 0}, {"text": "again", "revision": 1},
                 {"text": "", "revision": 2}, {"text": "x" * 30_001, "revision": 3}, {"text": "x" * 60_001, "revision": 3},
                 {"text": "y", "revision": -1}, {"text": "y"}):
        both(bench, "PUT", "/api/ta/scripts/{id}/how-it-works", "Cross", json=body)
    both(bench, "GET", "/api/ta/scripts/{id}/how-it-works", "Cross", status=200)
    both(bench, "GET", "/api/ta/scripts/{id}/how-it-works/history", "Cross", status=200)
    both(bench, "POST", "/api/ta/scripts/{id}/from-luxalgo", "Luxe", json={}, status=409)
    both(bench, "GET", "/api/ta/scripts/{id}", "Cross", status=200)


def test_the_pictures(bench):
    for data, status in ((PNG, 200), (b"<svg/>", 422), (b"", 422), (b"\xff\xd8\xff\xe0 jpeg", 200), (b"RIFF0000WEBPVP8 ", 200),
                         (PNG + b"0" * (2 * 1024 * 1024), 413), (PNG + b"0" * (3 * 1024 * 1024), 413)):
        both(bench, "PUT", "/api/ta/scripts/{id}/picture", "Cross", files={"file": ("p.png", data)}, status=status)
    both(bench, "PUT", "/api/ta/scripts/{id}/picture", "Cross", status=422)
    for query in ("", "?v=1", "?v="):
        python, go = (side.browser.get(f"/api/ta/scripts/{identity(side, 'Cross')}/picture{query}") for side in bench.sides)
        kept = ("content-type", "cache-control", "content-disposition", "x-content-type-options")
        assert (python.status_code, python.content, [python.headers.get(name) for name in kept]) == (
            go.status_code, go.content, [go.headers.get(name) for name in kept]), query
    for _ in range(2):
        python, go = (side.browser.delete(f"/api/ta/scripts/{identity(side, 'Cross')}/picture") for side in bench.sides)
        assert (python.status_code, python.content) == (go.status_code, go.content)
    python, go = (side.browser.post(f"/api/ta/scripts/{identity(side, 'Cross')}/duplicate", json={"name": "Cross again"}) for side in bench.sides)
    assert python.status_code == go.status_code == 201, (python.text, go.text)
    both(bench, "GET", "/api/ta/scripts/{id}", "Cross again", status=200)
    both(bench, "POST", "/api/ta/scripts/{id}/duplicate", "Cross", json={"name": "Cross again"}, status=409)


def test_the_layouts(bench):
    for key in ("charts", "bad key", "x" * 100, "none"):
        bench.get(f"/api/ta/workspaces/{key}", status=None)
    for key, body in (("charts", {"value": '{"a": "é"}'}), ("charts", {"value": "x" * 3_000_000}), ("charts", {}),
                      ("bad key", {"value": "x"}), ("x" * 100, {"value": "x"})):
        python, go = (side.browser.put(f"/api/ta/workspaces/{key}", json=body) for side in bench.sides)
        assert (python.status_code, python.content) == (go.status_code, go.content), (key, python.text, go.text)
    bench.get("/api/ta/workspaces/charts", status=200)
