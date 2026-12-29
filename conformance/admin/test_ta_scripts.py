"""
The Indicators pages and a script's: the scripts and their versions, their star, family, How it works and picture, the
libraries, the layouts of the charts, and what is refused of each.
"""

import base64

from conformance.admin import ta

SETTINGS = {"admin.backtests_enabled": False, "trade.config.ta_engine": {"enabled": True}}
made = ta.files

SCRIPTS = "/api/ta/scripts"
PNG = base64.b64decode("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")
NEW = '//@version=6\nindicator("New é")\nplot(close)\n'


def names(bench) -> dict[str, str]:
    """The scripts' ids by their names: each is drawn as it is made."""
    return {one["name"]: one["id"] for one in bench.get(SCRIPTS).json()["items"]}


def of(bench, name: str, method: str = "GET", path: str = "", *, status: int | None = 200, **request):
    """Asked of the script of a name."""
    return bench.ask(method, f"{SCRIPTS}/{names(bench)[name]}{path}", status=status, **request)


def test_the_scripts_listed(bench):
    assert set(names(bench)) == {"Maths", "Cross", "Luxe", "Edited", "Spare"}
    for name in ("Maths", "Cross", "Luxe", "Spare"):
        assert of(bench, name).json()["name"] == name
        of(bench, name, path="/versions/1")
        of(bench, name, path="/how-it-works")
        of(bench, name, path="/how-it-works/history")
        of(bench, name, path="/picture", status=404)
    assert "Spare two" in of(bench, "Spare", path="/versions/2").json()["source"]
    of(bench, "Spare", path="/versions/9", status=404)
    of(bench, "Spare", path="/versions/x", status=422)
    for name, source in (("Cross", ta.CROSS), ("Maths", ta.MATHS)):
        answer = of(bench, name, path="/source.pine")
        assert answer.text == source and "attachment" in answer.headers["content-disposition"], answer.headers
    assert bench.get("/api/ta/libraries/Maths").json()
    bench.get("/api/ta/libraries/None", status=404)
    bench.get("/api/ta/libraries/Cross", status=404)


def test_what_is_not_there(bench):
    for missing in ("000000000000", "nope"):
        for method, path, body in (
            ("GET", "", None), ("PUT", "", {"base_version": 1}), ("DELETE", "", None), ("POST", "/duplicate", {"name": "x"}),
            ("PUT", "/family", {"family": "x"}), ("GET", "/how-it-works", None), ("PUT", "/how-it-works", {"text": "x", "revision": 0}),
            ("GET", "/how-it-works/history", None), ("GET", "/picture", None), ("DELETE", "/picture", None),
            ("GET", "/versions/1", None), ("GET", "/source.pine", None),
        ):
            bench.ask(method, f"{SCRIPTS}/{missing}{path}", status=404, **({"json": body} if body is not None else {}))
        bench.post(f"{SCRIPTS}/{missing}/from-luxalgo", {}, status=409)  # LuxAlgo is off here, whatever the script


def test_a_script_made_saved_and_removed(bench):
    for body, status in (
        ({"name": "New é", "source": NEW}, 201), ({"name": "New é", "source": NEW}, 409), ({"name": "new É", "source": NEW}, 409),
        ({"name": "", "source": NEW}, 422), ({"name": "x" * 161, "source": NEW}, 422), ({"name": "x" * 81, "source": NEW}, 422),
        ({"name": "No version", "source": "plot(close)"}, 422), ({"name": "JS", "source": "//@version=6\n//@PineTS\n"}, 422),
        ({"name": "Empty", "source": ""}, 422), ({"name": "Big", "source": NEW + "//" + "x" * 300_000}, 422),
        ({"name": "Said", "source": NEW.replace("New é", "s"), "description": "d" * 600}, 422), ({"name": "x"}, 422), ({}, 422),
    ):
        bench.post(SCRIPTS, body, status=status)
    name = "New é"
    for body, status in (
        ({}, 422), ({"base_version": 0}, 422), ({"base_version": 1}, 200), ({"base_version": 1, "source": NEW + "// 2\n"}, 200),
        ({"base_version": 1, "source": NEW}, 409), ({"base_version": 2, "name": "Renamed"}, 200), ({"base_version": 3, "description": "é"}, 409),
        ({"base_version": 2, "source": "no"}, 422),
    ):
        of(bench, name, "PUT", json=body, status=status)
        name = "Renamed" if "Renamed" in names(bench) else name
    kept = of(bench, "Renamed").json()
    assert (kept["version"], len(kept["versions"]), kept["source"]) == (2, 2, NEW + "// 2\n"), kept
    of(bench, "Maths", "PUT", json={"base_version": 1, "name": "Other"})
    of(bench, "Cross", "PUT", json={"base_version": 1, "name": "Luxe"}, status=409)
    # The library a rule pins, renamed just above, and the script of rules: neither goes.
    for name, status in (("Other", 409), ("Cross", 409), ("Spare", 204)):
        of(bench, name, "DELETE", status=status)
    assert set(names(bench)) == {"Cross", "Edited", "Luxe", "Other", "Renamed"}


def test_what_is_said_of_a_script(bench):
    ids = [names(bench)[name] for name in ("Cross", "Luxe")]
    for body, changed, left in (({"ids": ids, "favourite": True}, ids, 0), ({"ids": ids, "favourite": True}, ids, 0),
                                ({"ids": [ids[0], "000000000000", "bad"], "favourite": False}, ids[:1], 2)):
        said = bench.post(f"{SCRIPTS}/favourites", body).json()
        assert said["changed"] == changed and len(said["kept"]) == left, said
    for body in ({}, {"ids": [], "favourite": True}, {"ids": ids, "favourite": "maybe"}):
        bench.post(f"{SCRIPTS}/favourites", body, status=422)
    assert [of(bench, name).json()["favourite"] for name in ("Cross", "Luxe")] == [False, True]
    for family, kept in (("Trend é", "Trend é"), ("  spaced   out ", "spaced out"), ("two\nlines", "two lines"), ("", None), (None, None)):
        assert of(bench, "Cross", "PUT", "/family", json={"family": family}).json()["family"] == kept
    for family in ("x" * 41, "x" * 201):
        of(bench, "Cross", "PUT", "/family", json={"family": family}, status=422)
    for body, status in (({"text": "# How\n\né", "revision": 0}, 200), ({"text": "again", "revision": 0}, 409), ({"text": "again", "revision": 1}, 200),
                         ({"text": "", "revision": 2}, 200), ({"text": "x" * 30_001, "revision": 3}, 422), ({"text": "x" * 60_001, "revision": 3}, 422),
                         ({"text": "y", "revision": -1}, 422), ({"text": "y"}, 422)):
        of(bench, "Cross", "PUT", "/how-it-works", json=body, status=status)
    assert of(bench, "Cross", path="/how-it-works").json()["revision"] == 3
    assert [one["text"] for one in of(bench, "Cross", path="/how-it-works/history").json()["items"]] == ["", "again", "# How\n\né"]
    of(bench, "Luxe", "POST", "/from-luxalgo", json={}, status=409)


def test_the_pictures(bench):
    for data, status in ((PNG, 200), (b"<svg/>", 422), (b"", 422), (b"\xff\xd8\xff\xe0 jpeg", 200), (b"RIFF0000WEBPVP8 ", 200),
                         (PNG + b"0" * (2 * 1024 * 1024), 413), (PNG + b"0" * (3 * 1024 * 1024), 413)):
        of(bench, "Cross", "PUT", "/picture", files={"file": ("p.png", data)}, status=status)
    of(bench, "Cross", "PUT", "/picture", status=422)
    for query, keeps in (("", "no-store"), ("?v=1", "private, max-age=31536000, immutable"), ("?v=", "no-store")):
        answer = of(bench, "Cross", path=f"/picture{query}")
        assert answer.content == b"RIFF0000WEBPVP8 " and answer.headers["content-type"] == "image/webp", answer.headers
        assert answer.headers["cache-control"] == keeps and answer.headers["content-disposition"] == "inline", answer.headers
    for _ in range(2):  # a second time, there is none left to take away
        of(bench, "Cross", "DELETE", "/picture", status=204)
    of(bench, "Cross", path="/picture", status=404)
    of(bench, "Cross", "POST", "/duplicate", json={"name": "Cross again"}, status=201)
    assert of(bench, "Cross again").json()["name"] == "Cross again"
    of(bench, "Cross", "POST", "/duplicate", json={"name": "Cross again"}, status=409)


def test_the_layouts(bench):
    for key, status in (("charts", 200), ("none", 200), ("bad key", 422), ("x" * 100, 422)):
        bench.get(f"/api/ta/workspaces/{key}", status=status)
    for key, body, status in (("charts", {"value": '{"a": "é"}'}, 204), ("charts", {"value": "x" * 3_000_000}, 422), ("charts", {}, 422),
                              ("bad key", {"value": "x"}, 422), ("x" * 100, {"value": "x"}, 422)):
        bench.ask("PUT", f"/api/ta/workspaces/{key}", json=body, status=status)
    assert bench.get("/api/ta/workspaces/charts").json() == {"value": '{"a": "é"}'}
