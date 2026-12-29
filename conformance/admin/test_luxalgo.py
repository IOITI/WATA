"""LuxAlgo's Library as the console shows it, its sign-in, what is taken from it and checked."""

import time
import urllib.parse

from conformance.fakes.luxalgo import LuxAlgo

SETTINGS = {"admin.luxalgo_enabled": True}
LIBRARY = "/api/luxalgo"


def environment(bench) -> dict:
    bench.luxalgo = bench.beside.enter_context(LuxAlgo())
    return {"WATA_LUXALGO_API": bench.luxalgo.address}


def first_slug(bench) -> str:
    return bench.get(f"{LIBRARY}/indicators").json()["indicators"][0]["slug"]


def test_the_library_signed_out(bench):
    assert bench.get(f"{LIBRARY}/status").json() == {"enabled": True, "account": None, "expires_at": None, "refused": None, "signed_in": False}
    bench.get(f"{LIBRARY}/families")
    for query in ("family=trend&sort=name&direction=asc&page=0&page_size=2", "text=a&page=99"):
        bench.get(f"{LIBRARY}/indicators?{query}")
    for query in ("page=-1", "page_size=x&sort=other"):
        bench.get(f"{LIBRARY}/indicators?{query}", status=422)
    for query in ("query=trend", "query=trend&type=indicators&limit=3"):
        bench.get(f"{LIBRARY}/search?{query}")
    for query in ("?query=", ""):
        bench.get(f"{LIBRARY}/search{query}", status=422)
    slug = first_slug(bench)
    concept = bench.get(f"{LIBRARY}/indicators/{slug}").json()["concepts"][0]["slug"]
    bench.get(f"{LIBRARY}/concepts/{concept}")
    for kind in ("indicators", "concepts"):
        bench.get(f"{LIBRARY}/{kind}/nothing-here", status=404)
    asked = len(bench.luxalgo.called)
    bench.get(f"{LIBRARY}/indicators/Not%20a%20slug", status=422)
    bench.post(f"{LIBRARY}/compat", {"slugs": []}, status=422)
    bench.post(f"{LIBRARY}/compat", {"slugs": ["Not a slug"]}, status=422)
    assert len(bench.luxalgo.called) == asked  # what is not a slug never leaves
    # A part of a source is shown, and nothing is made of it.
    assert bench.get(f"{LIBRARY}/indicators/{slug}/source").json()["complete"] is False
    for said in (bench.post(f"{LIBRARY}/indicators/{slug}/import", {}, status=409), bench.get(f"{LIBRARY}/indicators/{slug}/rule-check", status=409)):
        assert "sign in" in said.json()["detail"], said.text
    assert bench.get(f"{LIBRARY}/known").json() == {"items": []} and bench.get("/api/ta/scripts").json()["items"] == []
    # LuxAlgo is told why each is asked, in words that never change, and nothing of what WATA holds.
    assert {name for name, _ in bench.luxalgo.called} <= {f"library_{one}" for one in (
        "list_families", "list_indicators", "search", "get_indicator", "get_concept", "get_source_code")}
    assert len({said["context"] for _, said in bench.luxalgo.called}) == 1


def begun(bench) -> str:
    """The state of a sign-in just begun, after a look at where the browser is led."""
    address = urllib.parse.urlsplit(bench.post(f"{LIBRARY}/sign-in").json()["url"])
    asked = dict(urllib.parse.parse_qsl(address.query))
    # A program built for the tests leads the browser to the stand-in; internal/admin/luxalgo's tests hold where a shipped one does.
    assert address.netloc == urllib.parse.urlsplit(bench.luxalgo.address).netloc
    assert len(asked["state"]) == 32 and len(asked["code_challenge"]) == 43 and asked["code_challenge_method"] == "S256", asked
    assert asked["redirect_uri"] == f"{bench.service.url}{LIBRARY}/callback" and asked["resource"] == "https://mcp.luxalgo.com/mcp", asked
    return asked["state"]


def landed(bench, state: str, *, status: int = 200, **query) -> dict:
    """What is said of the address that the browser came back to, pasted."""
    address = f"{bench.service.url}{LIBRARY}/callback?" + urllib.parse.urlencode({"state": state, **query})
    return bench.post(f"{LIBRARY}/sign-in/pasted", {"address": address}, status=status).json()


def test_the_sign_in(bench):
    for query, status, why in (
        ({"error": "access_denied"}, 422, "LuxAlgo said: access_denied"), ({"code": "made-up-code", "iss": "https://elsewhere.example"}, 422, "another server than LuxAlgo's"),
        ({"code": "short"}, 422, "gave back no code"), ({"code": "a-code-refused"}, 409, "LuxAlgo refused: The code was used"),
    ):
        said = landed(bench, begun(bench), status=status, **query)["detail"]
        assert why in said, said
    assert bench.get(f"{LIBRARY}/status").json()["signed_in"] is False
    state = begun(bench)
    assert landed(bench, state, code="made-up-code")["signed_in"] is True
    assert "used" in landed(bench, state, code="made-up-code", status=422)["detail"]  # a state is used once
    now = bench.get(f"{LIBRARY}/status").json()
    assert (now["signed_in"], now["account"], now["refused"]) == (True, "someone@example.com", None) and now["expires_at"] > time.time(), now
    # The client is registered once; the two codes that looked right were handed over, each with a verifier of its own.
    registered, refused, taken = [dict(form) for _, form in bench.luxalgo.forms]
    assert [name for name, _ in bench.luxalgo.forms] == ["register", "token", "token"]
    assert registered["redirect_uris"] == [f"{bench.service.url}{LIBRARY}/callback"] and registered["token_endpoint_auth_method"] == "none", registered
    assert (refused["code"], taken["code"]) == ("a-code-refused", "made-up-code")
    assert len(taken["code_verifier"]) >= 43 and taken["code_verifier"] != refused["code_verifier"]
    # The browser comes back by itself: once, and what it says is flattened before the log keeps it.
    params = {"code": "made-up-code", "state": begun(bench), "iss": "https://app.luxalgo.com/api/auth"}
    back = [bench.get(f"{LIBRARY}/callback", params=params, status=303).headers["location"] for _ in range(2)]
    assert back[0] == "/ta/luxalgo?luxalgo=signed-in" and back[1].startswith("/ta/luxalgo?luxalgo=refused&why=This%20sign-in%20is%20unknown"), back
    assert bench.get(f"{LIBRARY}/callback?error=a%0Ab", status=303).headers["location"] == "/ta/luxalgo?luxalgo=refused&why=a%0Ab"
    [line] = bench.log_lines("LuxAlgo sent the browser back")
    assert line.endswith("without a code (a b)"), line
    assert [(line["action"], line["detail"]) for line in bench.audited()] == [
        ("LuxAlgo account signed in", "from the address pasted"), ("LuxAlgo account signed in", "through the admin's callback")]
    [kept] = bench.place.sql("SELECT sealed::text AS sealed FROM credential WHERE name = 'luxalgo.oauth'")
    assert kept["sealed"] and "made-up-" not in kept["sealed"], "the account's tokens were not sealed"


def checked(bench, slug: str) -> dict:
    """What the check of an indicator found, once it is done."""
    limit = time.monotonic() + 90
    while True:
        said = bench.get(f"{LIBRARY}/compat").json()
        found = [one for one in said["items"] if one["slug"] == slug and one["state"] not in (None, "cut")]
        if found and not said["checks"]["queued"]:
            return found[0]
        assert time.monotonic() < limit, said
        time.sleep(0.2)


def test_signed_in_an_indicator_is_taken_and_checked(bench):
    slug = first_slug(bench)
    source = bench.get(f"{LIBRARY}/indicators/{slug}/source").json()
    assert source["complete"] is True
    bench.post(f"{LIBRARY}/compat", {"slugs": [slug]})
    found = checked(bench, slug)
    assert (found["state"], found["compiles"], found["error"], found["alertconditions"], found["strategy"]) == ("runs", True, None, ["Long", "Short"], False), found
    assert min(found["alerts_on_made_up_bars"].values()) > 0 and found["rule_check"]["verdict"] == "ready", found
    taken = bench.post(f"{LIBRARY}/indicators/{slug}/import", {}, status=201).json()
    assert taken["origin"]["slug"] == slug and taken["origin"]["licence"] == "CC BY-NC-SA 4.0" and taken["filled"] == ["how", "family"], taken
    assert "already exists" in bench.post(f"{LIBRARY}/indicators/{slug}/import", {}, status=409).json()["detail"]
    [script] = bench.get("/api/ta/scripts").json()["items"]
    assert (script["id"], script["origin"], script["made_by"], script["version"]) == (taken["id"], taken["origin"], None, 1), script
    assert script["family"] and script["how"]["from"]["slug"] == slug and "CC BY-NC-SA 4.0" in script["description"], script
    kept = bench.get(f"/api/ta/scripts/{script['id']}/versions/1").json()
    assert kept["source"] == source["source"]
    for known in (bench.get(f"{LIBRARY}/indicators/{slug}").json()["known"], bench.get(f"{LIBRARY}/known").json()["items"][0]):
        assert [one["id"] for one in known["scripts"]] == [script["id"]] and known["compat"]["state"] == "runs", known
    for body in ({}, {"replace": True}):
        bench.post(f"/api/ta/scripts/{script['id']}/from-luxalgo", body)
    report = bench.get(f"{LIBRARY}/indicators/{slug}/rule-check").json()["report"]
    assert report["verdict"] == "ready" and [one["title"] for one in report["alerts"]] == ["Long", "Short"], report


def test_signed_out_again(bench):
    bench.ask("DELETE", f"{LIBRARY}/sign-in", status=200)
    assert bench.get(f"{LIBRARY}/status").json()["signed_in"] is False
    [revoked] = [form for name, form in bench.luxalgo.forms if name == "revoke"]
    assert revoked["token"].startswith("made-up-refresh-") and revoked["token_type_hint"] == "refresh_token", revoked
    assert bench.audited()[-1]["action"] == "LuxAlgo account signed out"
    assert not bench.place.sql("SELECT name FROM credential WHERE name = 'luxalgo.oauth' AND sealed IS NOT NULL")
