"""LuxAlgo's Library as the console shows it, its sign-in, what is taken from it and checked, both asked the same."""

import os
import subprocess
import time
import urllib.parse

import pytest

from conformance.fakes.luxalgo import LuxAlgo
from conformance.harness import ROOT, go_program

SETTINGS = {"admin.luxalgo_enabled": True}
FAKES = {}


def environment(side) -> dict:
    if side.name == "go":  # a program that cannot be led to the stand-in would ask LuxAlgo itself
        runtime = side.place.runtime
        with open(os.path.join(runtime.programs, go_program("admin")), "rb") as program:
            assert b"WATA_LUXALGO_API" in program.read(), "the console is not built with -tags conformance"
    FAKES[side.name] = LuxAlgo().__enter__()
    return {"WATA_LUXALGO_API": FAKES[side.name].address}


@pytest.fixture(scope="module", autouse=True)
def closed():
    yield
    for fake in FAKES.values():
        fake.__exit__()


@pytest.fixture(scope="module", autouse=True)
def study_program(programs) -> None:
    """The console starts the program that stands beside it to check an indicator."""
    built = os.path.join(programs, go_program("study"))
    if not os.path.exists(built):
        subprocess.run(["go", "build", "-buildvcs=false", "-o", built, "./cmd/wata-study"], cwd=ROOT, check=True)


def first_slug(bench) -> str:
    return bench.get("/api/luxalgo/indicators").json()["indicators"][0]["slug"]


def test_the_library_signed_out(bench):
    bench.get("/api/luxalgo/status")
    bench.get("/api/luxalgo/families")
    bench.get("/api/luxalgo/indicators")
    bench.get("/api/luxalgo/indicators?family=trend&sort=name&direction=asc&page=0&page_size=2")
    bench.get("/api/luxalgo/indicators?text=a&page=99")
    bench.ask("GET", "/api/luxalgo/indicators?page=-1")
    bench.ask("GET", "/api/luxalgo/indicators?page_size=x&sort=other")
    bench.get("/api/luxalgo/search?query=trend")
    bench.get("/api/luxalgo/search?query=trend&type=indicators&limit=3")
    bench.ask("GET", "/api/luxalgo/search?query=")
    bench.ask("GET", "/api/luxalgo/search")
    slug = first_slug(bench)
    bench.get(f"/api/luxalgo/indicators/{slug}")
    assert bench.get(f"/api/luxalgo/indicators/{slug}/source").json()["complete"] is False
    bench.ask("GET", "/api/luxalgo/indicators/nothing-here", status=404)
    bench.ask("GET", "/api/luxalgo/indicators/Not%20a%20slug")
    bench.ask("GET", "/api/luxalgo/concepts/nothing-here", status=404)
    concept = bench.get(f"/api/luxalgo/indicators/{slug}").json()["concepts"][0]["slug"]
    bench.get(f"/api/luxalgo/concepts/{concept}")
    bench.ask("POST", f"/api/luxalgo/indicators/{slug}/import", json={})
    bench.ask("GET", f"/api/luxalgo/indicators/{slug}/rule-check")
    bench.ask("POST", "/api/luxalgo/compat", json={"slugs": []})
    bench.ask("POST", "/api/luxalgo/compat", json={"slugs": ["Not a slug"]})
    bench.get("/api/luxalgo/known")
    assert [name for name, _ in FAKES["go"].called] == [name for name, _ in FAKES["python"].called]
    assert FAKES["go"].called == FAKES["python"].called


def begun(bench, origin=None) -> dict:
    """Each side's own state, from a sign-in just begun."""
    states, seen = {}, []
    for side in bench.sides:
        answer = side.browser.post("/api/luxalgo/sign-in", headers={"Origin": side.service.url})
        assert answer.status_code == 200, f"{side.name}: {answer.text}\n{side.service.output()[-3000:]}"
        address = urllib.parse.urlsplit(answer.json()["url"])
        asked = dict(urllib.parse.parse_qsl(address.query))
        states[side] = asked.pop("state")
        assert len(states[side]) == 32 and len(asked.pop("code_challenge")) == 43
        assert asked.pop("redirect_uri") == side.service.url + "/api/luxalgo/callback"
        # A Go built for the tests leads the browser to the stand-in; internal/admin/luxalgo's tests hold where a shipped one does.
        assert address.netloc == ("app.luxalgo.com" if side.name == "python" else urllib.parse.urlsplit(FAKES["go"].address).netloc)
        seen.append((list(answer.json()), address.path, list(asked.items())))
    assert seen[0] == seen[1]
    return states


def landed(bench, states, **query):
    return bench.ask("POST", "/api/luxalgo/sign-in/pasted", own=("expires_at",), each=lambda side: {"json": {
        "address": side.service.url + "/api/luxalgo/callback?" + urllib.parse.urlencode({"state": states[side], **query})}})


def test_the_sign_in(bench):
    landed(bench, begun(bench), error="access_denied")
    landed(bench, begun(bench), code="made-up-code", iss="https://elsewhere.example")
    landed(bench, begun(bench), code="short")
    landed(bench, begun(bench), code="a-code-refused")
    states = begun(bench)
    answer = landed(bench, states, code="made-up-code")
    assert answer.status_code == 200 and answer.json()["signed_in"] is True, answer.text
    landed(bench, states, code="made-up-code")  # used once
    bench.get("/api/luxalgo/status")
    for name in ("register", "token"):
        python, go = ([form for kind, form in FAKES[side].forms if kind == name] for side in ("python", "go"))
        assert len(python) == len(go)
        for one, other in zip(python, go):
            assert list(one) == list(other)
            for key in one:
                if key not in ("code_verifier", "redirect_uri", "redirect_uris"):
                    assert one[key] == other[key], (name, key)
    states = begun(bench)
    params = {"each": lambda side: {"params": {"code": "made-up-code", "state": states[side], "iss": "https://app.luxalgo.com/api/auth"}}}
    bench.ask("GET", "/api/luxalgo/callback", status=303, **params)
    bench.ask("GET", "/api/luxalgo/callback", status=303, **params)
    bench.ask("GET", "/api/luxalgo/callback?error=a%0Ab", status=303)
    bench.same_log("LuxAlgo sent the browser back")
    bench.get("/api/audit")
    sealed = bench.same_rows("SELECT name, set_by, sealed IS NOT NULL AS sealed FROM credential WHERE name = 'luxalgo.oauth'")
    assert sealed, "the account's tokens were not sealed"


def checked(bench, slug) -> None:
    """Both have checked the indicator, or both say the same of why not."""
    limit = time.monotonic() + 90
    while True:
        said = [side.browser.get("/api/luxalgo/compat").json() for side in bench.sides]
        done = [any(one.get("slug") == slug and one.get("state") not in (None, "cut") for one in answer["items"]) and not answer["checks"]["queued"]
                for answer in said]
        if all(done):
            return
        assert time.monotonic() < limit, said
        time.sleep(0.5)


def test_signed_in_an_indicator_is_taken_and_checked(bench):
    slug = first_slug(bench)
    assert bench.get(f"/api/luxalgo/indicators/{slug}/source").json()["complete"] is True
    bench.ask("POST", "/api/luxalgo/compat", json={"slugs": [slug]})
    checked(bench, slug)
    bench.ask("GET", "/api/luxalgo/compat", own=("checked_at", "at"))
    bench.ask("GET", "/api/luxalgo/status", own=("expires_at",))
    taken = bench.ask("POST", f"/api/luxalgo/indicators/{slug}/import", json={}, status=201, own=("id", "taken_at", "saved_at", "created_at", "updated_at"))
    assert taken.json()
    bench.ask("POST", f"/api/luxalgo/indicators/{slug}/import", json={}, status=409, own=("detail",))
    bench.ask("GET", f"/api/luxalgo/indicators/{slug}", own=("id", "taken_at", "checked_at", "at", "script_id"))
    bench.ask("GET", "/api/luxalgo/known", own=("id", "taken_at", "checked_at", "at", "script_id"))
    bench.ask("GET", "/api/ta/scripts", own=("id", "taken_at", "created_at", "updated_at", "saved_at", "picture_url"))
    assert FAKES["go"].called[-3:] == FAKES["python"].called[-3:]
    for side in bench.sides:
        side.own["taken"] = side.ask("GET", "/api/ta/scripts").json()["items"][0]["id"]
    for body in ({}, {"replace": True}):
        bench.ask("POST", "/api/ta/scripts/<taken>/from-luxalgo", json=body, status=200, own=("id", "taken_at", "created_at", "updated_at", "saved_at", "picture_url", "at", "set_at"))
    bench.ask("GET", f"/api/luxalgo/indicators/{slug}/rule-check", status=200, own=("at", "made_at", "checked_at", "checking", "node", "seconds", "milliseconds"))


def test_signed_out_again(bench):
    bench.ask("DELETE", "/api/luxalgo/sign-in")
    bench.get("/api/luxalgo/status")
    assert [form.get("token_type_hint") for name, form in FAKES["go"].forms if name == "revoke"] == \
           [form.get("token_type_hint") for name, form in FAKES["python"].forms if name == "revoke"]
    bench.get("/api/audit")
