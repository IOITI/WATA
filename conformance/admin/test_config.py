"""config.json read and changed from the console: its pages, the file each writes, and what is said of a save."""

import json
import os
import re

import pytest

OWN = ("revision", "revision_before", "revision_after", "backup", "name", "hostname")
SETTINGS = {"admin.not_known": 3, "reporting.api_key": "a-secret-of-the-tests", "reporting.disk_warning_free_percent": 15}


def loaded(side) -> dict:
    """The configuration as the page has it."""
    return side.browser.get("/api/config").json()


def changed(path: str, value):
    """What the page sends to save a change of its side's configuration."""
    def sent(side) -> dict:
        now = loaded(side)
        node, *keys = now["config"], *path.split(".")
        for key in keys[:-1]:
            node = node[key]
        if value is None:
            node.pop(keys[-1], None)
        else:
            node[keys[-1]] = value
        return {"json": {"config": now["config"], "revision": now["revision"]}}
    return sent


def file_of(side) -> str:
    return os.path.join(side.place.folder, "etc", "config-0.json")


def same_file(bench) -> None:
    """The two files are the same, but for what is each side's own."""
    python, go = (bench._here(side, open(file_of(side), encoding="utf-8").read()) for side in bench.sides)
    assert _alike(python) == _alike(go)


def _alike(text: str) -> str:
    return re.sub(r'"(dsn|hostname|api_port)": [^\n]*', r'"\1": …', text)


def test_what_is_known_of_each_parameter(bench):
    bench.get("/api/config/catalog")


def test_the_configuration_as_the_page_has_it(bench):
    config = bench.get("/api/config", own=OWN).json()
    assert config["config"]["reporting"]["api_key"] == config["config"]["postgresql"]["dsn"] == "********"
    assert "admin.not_known" in [one["path"] for one in config["unknown"]]
    bench.get("/api/config/history")
    bench.get("/api/config/backups")


@pytest.mark.parametrize("path, value", (
    ("reporting.disk_warning_free_percent", 20), ("reporting.disk_warning_free_percent", 101), ("admin.session_idle_minutes", 2),
    ("admin.ai_agent", {"enabled": True, "model": "none"}), ("admin.mcp", {"shadow_rules": 1}), ("trade.config.signal_polling.service_url", "http://elsewhere"),
    ("trade.config.signal_sources", {"us100": "tradingview"}), ("trade.config.price_recorder", {"enabled": True, "max_instruments": 0}), ("trade.rules", []),
    ("trade.rules", "none"), ("postgresql.dsn", "postgresql://elsewhere"), ("reporting.api_key", "********"), ("reporting.another_password", "********"),
))
def test_a_change_before_it_is_saved(bench, path, value):
    bench.ask("POST", "/api/config/validate", each=lambda side: {"json": {"config": changed(path, value)(side)["json"]["config"]}})


def test_what_is_no_configuration(bench):
    bench.post("/api/config/validate", {}, status=422)
    bench.post("/api/config/validate", {"config": []}, status=422)
    bench.ask("PUT", "/api/config", json={"config": {}}, status=422)
    bench.ask("PUT", "/api/config", json={"config": {}, "revision": "of another day"}, status=409)


def test_a_save_and_an_older_version_put_back(bench):
    before = [open(file_of(side), encoding="utf-8").read() for side in bench.sides]
    saved = bench.ask("PUT", "/api/config", each=changed("reporting.signal_silence_minutes", 25), own=OWN, status=200).json()
    assert saved["changes"][0]["after"] == 25 and saved["restart_required"]
    same_file(bench)
    bench.same_messages("telegram_channel", own=("message",))
    bench.get("/api/config/history?limit=0", own=OWN)
    bench.get("/api/config/backups", own=OWN)
    bench.ask("PUT", "/api/config", each=lambda side: {"json": {**changed("reporting.signal_silence_minutes", 30)(side)["json"], "revision": "of another day"}}, status=409)

    kept = {side.name: side.browser.get("/api/config/backups").json()["items"][0]["name"] for side in bench.sides}
    for side, was in zip(bench.sides, before):  # the version kept is the one replaced
        with open(os.path.join(side.place.folder, "etc", kept[side.name]), encoding="utf-8") as backup:
            assert backup.read() == was, side.name

    def of_the_backup(method, path, own, **body):
        answers = [side.browser.request(method, f"/api/config/backups/{kept[side.name]}{path}", **body.get(side.name, {})) for side in bench.sides]
        bench._compared(path or "the backup", *(json.loads(bench._here(side, answer.text), parse_int=str, parse_float=str) for side, answer in zip(bench.sides, answers)), own=own)
        return [answer.status_code for answer in answers]

    assert of_the_backup("GET", "", OWN) == [200, 200]
    assert of_the_backup("POST", "/restore", OWN, **{side.name: {"json": {"revision": "of another day"}} for side in bench.sides}) == [409, 409]
    assert of_the_backup("POST", "/restore", (*OWN, "restored", "action"), **{side.name: {"json": {"revision": loaded(side)["revision"]}} for side in bench.sides}) == [200, 200]
    same_file(bench)
    bench.same_messages("telegram_channel", own=("message",))
    bench.get("/api/audit", own=("detail",))
    bench.get("/api/config/history", own=(*OWN, "action"))


def test_a_version_that_is_not_there(bench):
    for name in ("config-0.json", "config-0.json.bak-20260101-000000", "..%2Fconfig-0.json", "none"):
        bench.get(f"/api/config/backups/{name}", status=404)
    bench.post("/api/config/backups/none/restore", {"revision": "x"}, status=404)
    bench.post("/api/config/backups/none/restore", {}, status=422)
