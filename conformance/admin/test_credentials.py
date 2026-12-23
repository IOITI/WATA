"""The credentials sealed in PostgreSQL, changed from the console: what is listed, kept, tried and audited."""

import pytest

from conformance.admin import world
from conformance.fakes.scripted import CUT, Answer
from conformance.fakes.telegram import refused

BOT = {"token": world.BOT, "chat_id": str(world.CHAT)}
ROWS = "SELECT name, public, fingerprint, set_by, array(SELECT jsonb_object_keys(sealed->'keys') ORDER BY 1) AS readers FROM credential ORDER BY name"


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


@pytest.mark.parametrize("answer, works", (
    (None, True), (refused(403, "Forbidden: bot was blocked by the user"), False), (refused(400, "x" * 300), False), (Answer(502, "<html>"), False), (CUT, False),
))
def test_the_bot_is_tried(bench, answer, works):
    if answer is not None:
        for side in bench.sides:
            side.telegram.answers("sendMessage", answer)
    assert bench.post("/api/credentials/telegram.bot/test").json()["ok"] is works
    python, go = (side.telegram.asked[-1].json for side in bench.sides)
    assert python == go
    bench.same_rows("SELECT name, role, ok, detail FROM credential_check ORDER BY name, role")
    bench.same_messages("telegram_channel")


@pytest.mark.parametrize("name, parts, status", (
    ("telegram.bot", {**BOT, "token": "987654321:AAabcdefghijklmnopqrstuvwxyz0123456"}, 200), ("telegram.bot", {}, 422), ("telegram.bot", {"token": "x"}, 422),
    ("heartbeat.url", {"url": "https://hc.example/ping/0123456789"}, 200), ("heartbeat.url", {"url": "ftp://x"}, 422),
    ("anthropic.api", {"key": "sk-ant-of-the-tests-0123456789"}, 200), ("capital.login", {"api_key": "0123456789abcdef", "identifier": "me@example.org", "password": "secret of the tests"}, 200),
    ("webhook.token", {"token": "x"}, 422), ("luxalgo.oauth", {}, 422), ("none", {}, 422),
))
def test_one_is_set(bench, name, parts, status):
    bench.ask("PUT", f"/api/credentials/{name}", json={"parts": parts}, status=status)


def test_what_a_set_leaves(bench):
    bench.ask("PUT", "/api/credentials/telegram.bot", json={}, status=422)
    bench.ask("PUT", "/api/credentials/telegram.bot", json={"parts": {"token": 5}}, status=422)
    bench.same_messages("telegram_channel", 4)
    bench.get("/api/credentials")
    bench.same_rows(ROWS)
    bench.get("/api/audit")


def test_the_tokens(bench):
    bench.post("/api/credentials/webhook.token/show", status=404)
    first = bench.post("/api/credentials/webhook.token/rotate", own=("fingerprint",)).json()
    assert first["previous_accepted_seconds"] is None
    assert bench.post("/api/credentials/webhook.token/rotate", own=("fingerprint",)).json()["previous_accepted_seconds"] == 3600
    shown = bench.post("/api/credentials/webhook.token/show", own=("token", "path")).json()
    assert shown["url"] is None and shown["token"] in shown["path"]
    bench.post("/api/credentials/internal.token/rotate", own=("fingerprint",))
    bench.post("/api/credentials/telegram.bot/rotate", status=422)
    bench.same_messages("telegram_channel", 3, own=("message",))
    bench.get("/api/audit", own=("detail",))


def test_one_is_taken_off(bench):
    bench.ask("DELETE", "/api/credentials/heartbeat.url", status=200)
    bench.ask("DELETE", "/api/credentials/heartbeat.url", status=409)
    bench.ask("DELETE", "/api/credentials/none", status=404)
    bench.get("/api/credentials", own=("fingerprint",))


def test_the_claude_key_is_not_there(bench):
    bench.ask("DELETE", "/api/credentials/anthropic.api", status=200)
    bench.post("/api/credentials/anthropic.api/test", status=404)
