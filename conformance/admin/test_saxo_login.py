"""WATA's login to Saxo as the console shows it and renews it: its state, the link, the code handed over, Saxo's way back."""

import urllib.parse

import pytest

from conformance.admin import world

SETTINGS = {"authentication.saxo.app_config_object": {"AppName": "WATA", "RedirectUrls": ["https://wata.example/api/saxo/callback"]}}
APP = {"app_key": "a" * 32, "app_secret": "b" * 32}
CODES = "SELECT environment, sealed IS NOT NULL AS sealed, state_sha256 IS NULL AS used, submitted_by, consumed_by FROM saxo_auth_code ORDER BY 1"


def made(place) -> None:
    place.seal("saxo.live.app", APP)


def link(bench, body=None) -> dict:
    """Each side's own state, from a link just made."""
    states = {}
    for side in bench.sides:
        answer = side.browser.post("/api/system/saxo/authorize", json=body or {})
        address = urllib.parse.urlsplit(answer.json()["url"])
        asked = dict(urllib.parse.parse_qsl(address.query))
        states[side] = asked.pop("state")
        assert len(states[side]) == 32
        # A console built for the tests has no address of Saxo's: its answers to Python's questions hold the shipped ones.
        saxo = "live.logonvalidation.net" if side is bench.python or side.front else "127.0.0.1:9"
        assert (address.netloc, address.path, asked) == (saxo, "/authorize", {
            "response_type": "code", "client_id": APP["app_key"], "redirect_uri": "https://wata.example/api/saxo/callback"})
        assert answer.json()["url"].endswith("&state=" + states[side]) and "redirect_uri=https%3A%2F%2Fwata.example%2Fapi" in answer.json()["url"]
    return states


@pytest.mark.parametrize("saved, access, refresh, lapsed", (
    (None, None, None, None), (0.2, 0.1, 0.9, None), (3, -2, -1, 1), (1, 0.03, 0.01, None), (1, None, None, 2),
))
def test_its_state(bench, saved, access, refresh, lapsed):
    if saved is not None:
        for side in bench.sides:
            side.place.sql("DELETE FROM saxo_token")
        moments = [world.ago(hours=saved), *(None if one is None else world.ago(hours=-one) for one in (access, refresh)), None if lapsed is None else world.ago(hours=lapsed)]
        for side in bench.sides:
            side.place.sql(
                "INSERT INTO saxo_token (environment, sealed, saved_at, access_expires_at, refresh_expires_at, needs_authorization_since, last_refusal, saved_by, generation) "
                "VALUES ('live', '{}'::jsonb, $1, $2, $3, $4, 'invalid_grant', 'trader', 1)", *moments)
    state = bench.get("/api/system/saxo").json()
    assert state["callback"] is True and state["apps"]["live"]["app_key"] == APP["app_key"]
    assert "b" * 32 not in str(state)


def test_a_link_and_the_way_back(bench):
    states = link(bench)
    back = {"each": lambda side: {"params": {"code": "the code", "state": states[side]}}}
    bench.ask("GET", "/api/saxo/callback", status=303, **back)  # a code with a space is none, and leaves the state
    good = {"each": lambda side: {"params": {"code": "the-code", "state": states[side]}}}
    bench.ask("GET", "/api/saxo/callback", status=303, **good)
    bench.same_rows(CODES)
    bench.ask("GET", "/api/saxo/callback", status=303, **good)  # used once
    bench.same_messages("telegram_channel")
    bench.get("/api/audit")


@pytest.mark.parametrize("asked", (
    {}, {"code": "x"}, {"state": "x"}, {"error": "access_denied\nand more é /?&=" + "x" * 200}, {"code": "x", "state": "y"}, {"code": "x" * 2049, "state": "y"},
))
def test_what_the_way_back_refuses(bench, asked):
    bench.ask("GET", "/api/saxo/callback", params=asked, status=303)


def test_what_the_log_says_of_it(bench):
    bench.ask("GET", "/api/saxo/callback", params={"error": "one\ntwo"}, status=303)
    bench.same_log(after="without a code")


@pytest.mark.parametrize("body, status", (
    ({"environment": "simulation"}, 409), ({"environment": "other"}, 422), ({"environment": "x" * 17}, 422), ({"environment": 5}, 422), ({"environment": ""}, 200),
))
def test_the_link_of_another_account(bench, body, status):
    if status == 200:
        link(bench, body)
    else:
        bench.post("/api/system/saxo/authorize", body, status=status)


@pytest.mark.parametrize("body, status", (
    ({"code": "pasted-code"}, 204), ({"code": " "}, 422), ({"code": ""}, 422), ({"code": "a b"}, 422), ({}, 422), ({"code": "x", "state": "unknown"}, 409),
    ({"code": "x", "state": "x" * 257}, 422), ({"code": "x" * 2049}, 422),
))
def test_a_code_pasted(bench, body, status):
    bench.post("/api/system/saxo/auth-code", body, status=status)
    bench.same_rows(CODES)
