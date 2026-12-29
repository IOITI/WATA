"""WATA's login to Saxo as the console shows it and renews it: its state, the link, the code handed over, Saxo's way back."""

import urllib.parse

import pytest

from conformance.admin import world

SETTINGS = {"authentication.saxo.app_config_object": {"AppName": "WATA", "RedirectUrls": ["https://wata.example/api/saxo/callback"]}}
APP = {"app_key": "a" * 32, "app_secret": "b" * 32}
CODES = "SELECT sealed IS NOT NULL AS sealed, state_sha256 IS NULL AS used, submitted_by, consumed_by FROM saxo_auth_code WHERE environment = 'live'"
UNKNOWN = "This login's link is unknown, used or older than ten minutes: authorise again"


def made(place) -> None:
    place.seal("saxo.live.app", APP)


def link(bench, body=None) -> str:
    """The state of a link just made, after a look at where it leads."""
    url = bench.post("/api/system/saxo/authorize", body or {}).json()["url"]
    address = urllib.parse.urlsplit(url)
    asked = dict(urllib.parse.parse_qsl(address.query))
    state = asked.pop("state")
    assert len(state) == 32 and url.endswith(f"&state={state}") and "redirect_uri=https%3A%2F%2Fwata.example%2Fapi" in url
    # A console built for the tests has no address of Saxo's: internal/saxo's own tests hold the ones that ship.
    assert (address.netloc, address.path, asked) == ("127.0.0.1:9", "/authorize", {
        "response_type": "code", "client_id": APP["app_key"], "redirect_uri": "https://wata.example/api/saxo/callback"})
    return state


@pytest.mark.parametrize("saved, access, refresh, lapsed", (
    (None, None, None, None), (0.2, 0.1, 0.9, None), (3, -2, -1, 1), (1, 0.03, 0.01, None), (1, None, None, 2),
))
def test_its_state(bench, saved, access, refresh, lapsed):
    if saved is not None:
        bench.place.sql("DELETE FROM saxo_token")
        moments = [world.ago(hours=saved), *(None if one is None else world.ago(hours=-one) for one in (access, refresh)), None if lapsed is None else world.ago(hours=lapsed)]
        bench.place.sql(
            "INSERT INTO saxo_token (environment, sealed, saved_at, access_expires_at, refresh_expires_at, needs_authorization_since, last_refusal, saved_by, generation) "
            "VALUES ('live', '{}'::jsonb, $1, $2, $3, $4, 'invalid_grant', 'trader', 1)", *moments)
    state = bench.get("/api/system/saxo").json()
    assert state["callback"] is True and state["apps"]["live"]["app_key"] == APP["app_key"]
    assert "b" * 32 not in str(state)


def back(bench, **asked) -> dict:
    """What the page is told by the address to which the console leads the browser that Saxo sent back to it."""
    page, _, said = bench.get("/api/saxo/callback", params=asked, status=303).headers["location"].partition("?")
    assert page == "/system"
    return dict(urllib.parse.parse_qsl(said))


def test_a_link_and_the_way_back(bench):
    state = link(bench)
    bench.queues.taken("telegram_channel")
    # A code with a space is none, and leaves the state.
    assert back(bench, code="the code", state=state) == {"saxo": "refused", "why": "That is not a code of Saxo's"}
    assert bench.place.sql(CODES) == [{"sealed": False, "used": False, "submitted_by": None, "consumed_by": None}]
    assert back(bench, code="the-code", state=state) == {"saxo": "handed-over"}
    assert bench.place.sql(CODES) == [{"sealed": True, "used": True, "submitted_by": "127.0.0.1", "consumed_by": None}]
    assert back(bench, code="the-code", state=state) == {"saxo": "refused", "why": UNKNOWN}  # used once
    [said] = bench.said()
    assert "Saxo authorization code received\nlive account, through the admin's callback" in said and "the-code" not in said, said
    assert [line["action"] for line in bench.audited()] == ["Saxo authorization code received"]


@pytest.mark.parametrize("asked, why", (
    ({}, "no code"), ({"code": "x"}, "no code"), ({"state": "x"}, "no code"), ({"code": "x", "state": "y"}, UNKNOWN), ({"code": "x" * 2049, "state": "y"}, "That is not a code of Saxo's"),
    ({"error": "access_denied\nand more é /?&=" + "x" * 200}, ("access_denied\nand more é /?&=" + "x" * 200)[:100]),
))
def test_what_the_way_back_refuses(bench, asked, why):
    assert back(bench, **asked) == {"saxo": "refused", "why": why}


def test_what_the_log_says_of_it(bench):
    back(bench, error="one\ntwo")  # on one line: a second one would read as an entry of its own
    assert bench.log_lines(after="without a code") == ["WARNING - src.admin.routers.saxo - Saxo sent the browser back without a code (one two)"]


@pytest.mark.parametrize("environment, status, why", (
    ("simulation", 409, "No Saxo simulation app is set"), ("other", 422, "Saxo's environments are live, simulation"), ("x" * 17, 422, "at most 16 characters"), (5, 422, "a valid string"),
))
def test_the_link_of_another_account(bench, environment, status, why):
    said = bench.post("/api/system/saxo/authorize", {"environment": environment}, status=status).text
    assert why in said, said


def test_the_link_of_no_account_named(bench):
    link(bench, {"environment": ""})


def sealed(bench) -> str | None:
    return bench.place.sql("SELECT sealed::text AS sealed FROM saxo_auth_code WHERE environment = 'live'")[0]["sealed"]


def test_a_code_pasted(bench):
    before = sealed(bench)
    bench.post("/api/system/saxo/auth-code", {"code": "pasted-code"}, status=204)
    assert sealed(bench) != before and "pasted-code" not in sealed(bench)
    assert "pasted-code" not in str(bench.audited()) and len(bench.audited()) == 2


@pytest.mark.parametrize("body, status", (
    ({"code": " "}, 422), ({"code": ""}, 422), ({"code": "a b"}, 422), ({}, 422), ({"code": "x", "state": "unknown"}, 409),
    ({"code": "x", "state": "x" * 257}, 422), ({"code": "x" * 2049}, 422),
))
def test_what_is_no_code(bench, body, status):
    before = sealed(bench)
    bench.post("/api/system/saxo/auth-code", body, status=status)
    assert sealed(bench) == before
