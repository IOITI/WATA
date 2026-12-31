"""config.json read and changed from the console: its pages, the file it writes, and what is said of a save."""

import json
import os

import pytest

SETTINGS = {"admin.not_known": 3, "reporting.api_key": "a-secret-of-the-tests", "reporting.disk_warning_free_percent": 15}
SILENCE = "reporting.signal_silence_minutes"


def loaded(bench) -> dict:
    """The configuration as the page has it."""
    return bench.get("/api/config").json()


def changed(bench, path: str, value) -> dict:
    """What the page sends to save a change of the configuration."""
    now = loaded(bench)
    node, *keys = now["config"], *path.split(".")
    for key in keys[:-1]:
        node = node[key]
    if value is None:
        node.pop(keys[-1], None)
    else:
        node[keys[-1]] = value
    return {"config": now["config"], "revision": now["revision"]}


def kept(bench, name: str = "config-0.json") -> dict:
    """The file, or a version of it, as the server has it: nothing masked."""
    with open(os.path.join(bench.place.folder, "etc", name), encoding="utf-8") as file:
        return json.load(file)


def test_what_is_known_of_each_parameter(bench):
    bench.get("/api/config/catalog")


def test_the_configuration_as_the_page_has_it(bench):
    config = loaded(bench)
    assert config["config"]["reporting"]["api_key"] == config["config"]["postgresql"]["dsn"] == "********"
    assert "admin.not_known" in [one["path"] for one in config["unknown"]]
    assert bench.get("/api/config/history").json() == bench.get("/api/config/backups").json() == {"items": []}


NOBODY_LIVE = "us100 would take the TA engine's signals and no rule is live on it"


@pytest.mark.parametrize("path, value, services, warned", (
    ("reporting.disk_warning_free_percent", 20, [], True), ("trade.config.signal_sources", {"us100": "tradingview"}, ["web_server", "ta_engine"], False),
    ("postgresql.dsn", "postgresql://elsewhere", None, True), ("reporting.api_key", "********", None, True),
))
def test_a_change_before_it_is_saved(bench, path, value, services, warned):
    """What it would change, whom it restarts, and what it would leave at odds. None: nothing of it, what a page may not change being left as it is."""
    before = kept(bench)
    said = bench.post("/api/config/validate", {"config": changed(bench, path, value)["config"]}).json()
    assert [one["path"] for one in said["changes"]] == ([] if services is None else [path]) and said["impact"]["services"] == (services or []), said
    assert [NOBODY_LIVE in one["message"] for one in said["warnings"]] == [True] * warned, said
    assert kept(bench) == before


@pytest.mark.parametrize("path, value, why", (
    ("reporting.disk_warning_free_percent", 101, "between 1 and 50"), ("admin.session_idle_minutes", 2, "from 5 to 1440"),
    ("admin.ai_agent", {"enabled": True, "model": "none"}, "admin.ai_agent.model' must be one of claude-"), ("admin.mcp", {"shadow_rules": 1}, "must be true or false"),
    ("trade.config.signal_polling.service_url", "http://elsewhere", "can only be changed on the server"),
    ("trade.config.position_management.performance_thresholds.stoploss_percent", 15, "a loss of 15 % is written -15"),
    ("trade.config.price_recorder", {"enabled": True, "max_instruments": 0}, "at least 1"), ("trade.rules", [], "Missing required trading rules: allowed_indices"),
    ("trade.rules", "none", "trade.rules must be a list"), ("reporting.another_password", "********", "sent masked but has no value on the server"),
))
def test_what_no_configuration_may_say(bench, path, value, why):
    before, body = kept(bench), changed(bench, path, value)
    for answer in (bench.post("/api/config/validate", {"config": body["config"]}, status=422), bench.ask("PUT", "/api/config", json=body, status=422)):
        assert why in answer.json()["detail"], answer.text
    assert kept(bench) == before


def test_what_is_no_configuration(bench):
    for body in ({}, {"config": []}):
        bench.post("/api/config/validate", body, status=422)
    bench.ask("PUT", "/api/config", json={"config": {}}, status=422)
    bench.ask("PUT", "/api/config", json={"config": {}, "revision": "of another day"}, status=409)


def test_a_save_and_an_older_version_put_back(bench):
    bench.queues.taken("telegram_channel")
    before = kept(bench)
    saved = bench.ask("PUT", "/api/config", json=changed(bench, SILENCE, 25), status=200).json()
    assert saved["changes"] == [{"path": SILENCE, "before": None, "after": 25, "added": True, "removed": False}] and saved["restart_required"], saved
    now = kept(bench)
    assert now["reporting"].pop("signal_silence_minutes") == 25 and now == before  # that, and nothing else
    [said] = bench.said()
    assert SILENCE in said and "Applies at the next start of: Trader" in said and saved["backup"] in said, said
    assert kept(bench, saved["backup"]) == before  # the version kept is the one replaced
    assert [one["name"] for one in bench.get("/api/config/backups").json()["items"]] == [saved["backup"]]
    bench.ask("PUT", "/api/config", json={**changed(bench, SILENCE, 30), "revision": "of another day"}, status=409)

    path = f"/api/config/backups/{saved['backup']}"
    version = bench.get(path).json()["config"]
    assert version["reporting"]["api_key"] == "********" and "signal_silence_minutes" not in version["reporting"]
    bench.post(f"{path}/restore", {"revision": "of another day"}, status=409)
    restored = bench.post(f"{path}/restore", {"revision": loaded(bench)["revision"]}).json()
    assert kept(bench) == before and [(one["path"], one["before"], one["after"]) for one in restored["changes"]] == [(SILENCE, 25, None)], restored
    [said] = bench.said()
    assert "configuration restored" in said and restored["backup"] in said, said
    assert [line["action"] for line in bench.audited()] == ["configuration saved", "configuration restored"]
    last, first = bench.get("/api/config/history").json()["items"]
    assert last["revision_before"] == first["revision_after"] == saved["revision"] and last["revision_after"] == loaded(bench)["revision"], (last, first)
    for limit in (0, 1):  # one at least
        assert bench.get(f"/api/config/history?limit={limit}").json()["items"] == [last]


def test_a_version_that_is_not_there(bench):
    for name in ("config-0.json", "config-0.json.bak-20260101-000000", "..%2Fconfig-0.json", "none"):
        bench.get(f"/api/config/backups/{name}", status=404)
    bench.post("/api/config/backups/none/restore", {"revision": "x"}, status=404)
    bench.post("/api/config/backups/none/restore", {}, status=422)
