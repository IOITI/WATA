"""The credentials sealed in PostgreSQL, changed from the console: what is listed, kept, tried and audited."""

import json

import pytest

from conformance.admin import world
from conformance.fakes.scripted import CUT, Answer
from conformance.fakes.telegram import refused

BOT = {"token": world.BOT, "chat_id": str(world.CHAT)}
SET = {
    "telegram.bot": {**BOT, "token": "987654321:AAabcdefghijklmnopqrstuvwxyz0123456"}, "heartbeat.url": {"url": "https://hc.example/ping/0123456789"},
    "anthropic.api": {"key": "sk-ant-of-the-tests-0123456789"}, "capital.login": {"api_key": "0123456789abcdef", "identifier": "me@example.org", "password": "secret of the tests"},
}


def made(place) -> None:
    place.seal("telegram.bot", BOT)
    place.seal("saxo.live.app", {"app_key": "a" * 32, "app_secret": "b" * 32})
    place.sql(
        "INSERT INTO credential_check (name, role, checked_at, ok, detail) VALUES ('telegram.bot', 'telegram', $1, true, NULL), ('saxo.live.app', 'trader', $1, false, 'refused')",
        world.ago(hours=2),
    )
    place.sql(
        "INSERT INTO capital_feed_state (id, updated_at, started_at, version, environment, state, detail, figures) VALUES (1, $1, $1, '0.0.1', 'demo', 'login_refused', 'no such key: ', '{}'::jsonb)",
        world.ago(minutes=1),
    )


def test_what_is_listed(bench):
    items = {item["name"]: item for item in bench.get("/api/credentials").json()["items"]}
    assert items["telegram.bot"]["where"] == "database" and items["capital.login"]["checks"][0]["ok"] is False
    assert BOT["token"] not in bench.get("/api/credentials").text


@pytest.mark.parametrize("answer, works, detail", (
    (None, True, "Sent"), (refused(403, "Forbidden: bot was blocked by the user"), False, "Forbidden: bot was blocked by the user"),
    (refused(400, "x" * 300), False, "x" * 200), (Answer(502, "<html>"), False, "Answered 502"), (CUT, False, "Telegram could not be reached (RemoteProtocolError)"),
))
def test_the_bot_is_tried(bench, answer, works, detail):
    if answer is not None:
        bench.telegram.answers("sendMessage", answer)
    bench.queues.taken("telegram_channel")
    assert bench.post("/api/credentials/telegram.bot/test").json() == {"ok": works, "detail": detail}
    asked = bench.telegram.asked[-1].json
    assert asked["chat_id"] == BOT["chat_id"] and "this bot works" in asked["text"], asked
    kept = bench.place.sql("SELECT role, ok, detail FROM credential_check WHERE name = 'telegram.bot' ORDER BY role")
    assert kept == [{"role": "admin", "ok": works, "detail": detail}, {"role": "telegram", "ok": True, "detail": None}]
    [said] = bench.said()
    assert f"Telegram bot tried\n{detail}\n" in said, said


def nowhere_said(bench, *secrets: str) -> None:
    """What is secret is on no page, in no message and not in the audit."""
    pages = bench.get("/api/credentials").text + bench.get("/api/audit").text
    messages = bench.said()
    for secret in secrets:
        assert secret not in pages and secret not in str(messages) and secret not in bench.place.log("wata-admin"), secret


@pytest.mark.parametrize("name, services, ending, public", (
    ("telegram.bot", ["telegram", "trader", "position_monitor", "price_recorder", "capital_feed", "ta_engine", "admin"], "3456", {"chat_id": BOT["chat_id"]}),
    ("heartbeat.url", ["position_monitor"], "6789", {"host": "hc.example"}), ("anthropic.api", [], "6789", {}),
    ("capital.login", ["capital_feed"], "cdef", {"identifier": "me@example.org"}),
))
def test_one_is_set(bench, name, services, ending, public):
    bench.queues.taken("telegram_channel")
    said = bench.ask("PUT", f"/api/credentials/{name}", json={"parts": SET[name]}, status=200).json()
    assert said == {"name": name, "fingerprint": ending, "services": services}
    [row] = bench.place.sql("SELECT public, fingerprint, set_by, sealed::text AS sealed FROM credential WHERE name = $1", name)
    assert (json.loads(row["public"]), row["fingerprint"], row["set_by"]) == (public, ending, "127.0.0.1"), row
    last = bench.audited()[-1]
    assert last["action"] == "credential set" and f"ending …{ending}; read by {', '.join(services)}" in last["detail"], last
    secrets = [value for key, value in SET[name].items() if key not in public]
    assert not [secret for secret in secrets if secret in row["sealed"]]
    nowhere_said(bench, *secrets)


@pytest.mark.parametrize("name, parts, why", (
    ("telegram.bot", {}, "bot token is missing"), ("telegram.bot", {"token": "x"}, "bot token is not as expected"), ("heartbeat.url", {"url": "ftp://x"}, "ping address is not as expected"),
    ("webhook.token", {"token": "x"}, "is made by WATA: rotate it"), ("luxalgo.oauth", {}, "never typed"), ("none", {}, "not one of WATA's credentials"),
))
def test_what_is_not_set(bench, name, parts, why):
    rows = bench.place.sql("SELECT name, sealed::text AS sealed FROM credential ORDER BY name")
    assert why in bench.ask("PUT", f"/api/credentials/{name}", json={"parts": parts}, status=422).json()["detail"]
    for body in ({}, {"parts": {"token": 5}}):
        bench.ask("PUT", f"/api/credentials/{name}", json=body, status=422)
    assert bench.place.sql("SELECT name, sealed::text AS sealed FROM credential ORDER BY name") == rows


def test_the_tokens(bench):
    bench.post("/api/credentials/webhook.token/show", status=404)
    bench.queues.taken("telegram_channel")
    first = bench.post("/api/credentials/webhook.token/rotate").json()
    assert first["previous_accepted_seconds"] is None
    assert bench.post("/api/credentials/webhook.token/rotate").json()["previous_accepted_seconds"] == 3600
    shown = bench.post("/api/credentials/webhook.token/show").json()
    assert shown["url"] is None and shown["token"] in shown["path"]
    bench.post("/api/credentials/internal.token/rotate")
    bench.post("/api/credentials/telegram.bot/rotate", status=422)
    said = bench.audited()[-4:]
    assert [line["action"] for line in said] == ["token rotated", "token rotated", "webhook address shown", "token rotated"], said
    assert f"TradingView webhook token, ending …{shown['token'][-4:]}; read by web_server" in said[1]["detail"], said
    assert said[3]["detail"].startswith("Internal token, ending …") and said[3]["detail"].endswith("; read by web_server, trader, scheduler, ta_engine"), said
    nowhere_said(bench, shown["token"])


def test_one_is_taken_off(bench):
    bench.ask("DELETE", "/api/credentials/heartbeat.url", status=200)
    bench.ask("DELETE", "/api/credentials/heartbeat.url", status=409)
    bench.ask("DELETE", "/api/credentials/none", status=404)
    [now] = [one for one in bench.get("/api/credentials").json()["items"] if one["name"] == "heartbeat.url"]
    assert now["where"] == "unknown" and now["fingerprint"] is None, now  # it may still be at its place of before, which no page reads


def test_the_claude_key_is_not_there(bench):
    bench.ask("DELETE", "/api/credentials/anthropic.api", status=200)
    bench.post("/api/credentials/anthropic.api/test", status=404)
