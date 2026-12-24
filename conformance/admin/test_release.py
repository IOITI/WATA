"""The Release page: what watadeploy says of the containers, what holds each back, and what the operator asks of it; and the
cleanup of the server that the Disk page asks of it too."""

import json
import os
import re
from datetime import timedelta

import pytest

from conformance.admin import compare, world
from conformance.admin.test_disk import GB, MB
from conformance.admin.test_disk import made as disk_made
from conformance.admin.test_services import SETTINGS as CLOSED
from conformance.admin.test_services import Told
from conformance.admin.trades import Trades
from conformance.harness import until

SETTINGS = CLOSED
PAGE = "/api/system/release"
FOLDER = "/app/var/lib/admin/deploy"


def container(name: str, kind: str, version: str = "0.61.0", **more) -> dict:
    return {
        "container": name, "role": name.rstrip("1"), "kind": kind, "version": version, "image": f"wata-base:{version}", "running": True, "runtime": "python",
        "why": ["src/trade/rules.py"] if kind == "change" else [], "group": None, "held": None, **more,
    }


def status(**more) -> dict:
    """watadeploy's, as it is once a release was installed and part of it applied."""
    return {
        "v": 1, "at": world.moment(world.ago(minutes=5)), "newest": "0.61.0",
        "containers": [
            container("web_server1", "unchanged"), container("trader1", "change", "0.59.1"), container("telegram1", "change", "0.59.1"),
            container("price_recorder1", "optional", "0.59.1"), container("scheduler1", "absent"), container("admin1", "change", "0.60.0"),
            {"container": "traefik", "role": None, "kind": "infrastructure", "version": None},
        ],
        "applying": None,
        "last": {
            "id": "20261224-080000", "kind": "apply", "version": "0.61.0", "by": "playbook", "done": True, "error": None,
            "started_at": world.moment(world.ago(minutes=9)), "finished_at": world.moment(world.ago(minutes=7)),
            "steps": [
                {"container": "web_server1", "before": "wata-base:0.59.1", "after": "wata-base:0.61.0", "state": "ready", "detail": "answering (200)"},
                {"container": "ta_engine1", "before": "wata-base:0.59.1", "after": "wata-base:0.61.0", "state": "rolled_back", "detail": "did not stay up; back on wata-base:0.59.1"},
            ],
        },
        "installed": ["0.61.0", "0.60.0", "0.59.1", "0.52.1"], "prunable": ["0.52.1"],
        "kept": [{"version": "0.61.0", "why": ["newest"], "containers": []}, {"version": "0.60.0", "why": ["newest", "pinned"], "containers": ["admin1"]},
                 {"version": "0.59.1", "why": ["newest", "created", "rollback"], "containers": ["traefik", "trader1"]}],
        "cleanup": None, "requests": [], "config": {"at": world.moment(world.ago(hours=2)), "images": [
            {"image": "wata-base:0.59.1", "containers": ["trader1", "telegram1"], "accepted": True, "detail": None},
            {"image": "wata-base:0.60.0", "containers": ["admin1"], "accepted": False, "detail": "ValueError: Missing required configuration sections: x"}]},
        **more,
    }


def lib(place) -> str:
    return os.path.join(place.folder, "var", "lib")


def says(place, text: str | None) -> None:
    """watadeploy writes its status anew, or its file is gone."""
    path = os.path.join(lib(place), "release", "status.json")
    os.makedirs(os.path.dirname(path), exist_ok=True)
    if text is None:
        os.remove(path)
        return
    with open(f"{path}.part", "w", encoding="utf-8") as file:
        file.write(text)
    os.replace(f"{path}.part", path)


def both_say(bench, now: dict | str | None) -> None:
    for side in bench.sides:
        says(side.place, json.dumps(now, indent=1) if isinstance(now, dict) else now)


def made(place) -> None:
    disk_made(place)
    says(place, json.dumps(status(), indent=1))


def environment(side) -> dict:
    return {"WATA_TEST_RELEASES": lib(side.place), "WATA_DISK_PATH": os.path.join(lib(side.place), "disk_made")}


def left(bench) -> list[dict]:
    """The requests that wait in each side's folder: the same but for their ids, which are taken away. Python's are given."""
    sides = []
    for side in bench.sides:
        folder, found = side.place.folder + FOLDER.removeprefix("/app") + "/requests", []
        for name in os.listdir(folder) if os.path.isdir(folder) else ():
            path = os.path.join(folder, name)
            with open(path, encoding="utf-8") as file:
                text = file.read()
            request = json.loads(text)
            assert re.fullmatch(r"[0-9a-f]{32}\.json", name) and name == request["id"] + ".json", name
            assert os.stat(path).st_mode & 0o777 == 0o644, oct(os.stat(path).st_mode)
            found.append(re.sub(r'"asked_at": "[^"]*"', '"asked_at": "<now>"', text.replace(request["id"], "<id>")))
            os.remove(path)
        sides.append(sorted(found))
    assert sides[0] == sides[1]
    return [json.loads(text) for text in sides[0]]


def offered(bench) -> dict:
    """The server's cleanup as the Disk page of each side offers it, the same; the others are the backtests'."""
    python, go = (next(one for one in compare.read(side.browser.get("/api/system/disk/cleanups").text)["items"] if one["id"] == "server") for side in bench.sides)
    assert not compare.differences(python, go, own=("id",))
    return python


def test_what_ended_and_what_a_configuration_would_break_is_said_once(bench):
    said = [[], []]

    def there():
        for side, one in zip(bench.sides, said, strict=True):
            one += side.sent("telegram_channel")
        return len(said[0]) == len(said[1]) >= 3

    until(there)
    # The disk, which is low, is said by a loop of its own: before or after. What waits is said too, once the day is over.
    python, go = (sorted(one, key=lambda message: "Disk" in message["message"]) for one in said)
    assert not compare.differences(python, go)
    assert "ta_engine1" in python[0]["message"] and "admin1" in python[1]["message"], python
    assert bench.same_files(FOLDER) == ["announced.json"]


def test_the_page(bench):
    page = bench.get(PAGE).json()
    assert page["available"] and page["applying"] is None and page["held"] == {}, page["held"]
    assert bench.get("/api/session", near=("version",)).json()["release"]["waiting"]
    bench.get("/api/system/services")  # no control service beside this one
    bench.post("/api/system/services/telegram/restart", {}, status=503)


def test_a_release_asked_for(bench):
    bench.post(f"{PAGE}/apply", {"containers": ["telegram1", "price_recorder1", "telegram1"]}, status=202, own=("id",))
    asked, = left(bench)
    assert asked["containers"] == ["telegram1", "price_recorder1"] and asked["force"] is False, asked
    bench.post(f"{PAGE}/apply", {"containers": ["admin1"], "force": True}, status=202, own=("id",))
    assert left(bench)[0]["force"] is True
    bench.same_messages("telegram_channel", 2)
    bench.get("/api/audit")


@pytest.mark.parametrize("body, status", (
    ({}, 422), ({"containers": []}, 422), ({"containers": "trader1"}, 422), ({"containers": ["trader1"] * 21}, 422), ({"containers": ["trader1"], "force": 3}, 422),
    ({"containers": ["web_server1"]}, 409), ({"containers": ["traefik"]}, 409), ({"containers": ["scheduler1", "x", "trader1"]}, 409), ({"containers": [""]}, 409),
    ({"containers": ["trader"], "force": True}, 409),
))
def test_what_does_not_wait_is_not_asked(bench, body, status):
    bench.post(f"{PAGE}/apply", body, status=status)
    assert not left(bench)


def test_what_holds_a_container_back(bench):
    for side in bench.sides:
        Trades().put(side.place)
    held = bench.get(PAGE).json()["held"]
    assert "3 positions open" in held["trader1"] and "telegram1" not in held, held
    bench.post(f"{PAGE}/apply", {"containers": ["telegram1", "trader1"]}, status=409)
    assert not left(bench)
    bench.post(f"{PAGE}/apply", {"containers": ["telegram1", "trader1"], "force": True}, status=202, own=("id",))
    assert left(bench)[0]["containers"] == ["telegram1", "trader1"]
    assert "ANYWAY" in bench.get("/api/audit").json()["items"][0]["action"]
    bench.same_messages("telegram_channel")


def test_an_apply_under_way_and_its_end(bench):
    told = [Told(side, "release") for side in bench.sides]
    step = {"container": "telegram1", "before": "wata-base:0.59.1", "after": "wata-base:0.61.0", "state": "restarting", "detail": None}
    apply = {"id": "20261224-090000", "kind": "apply", "version": "0.61.0", "by": "the System page, 10.8.0.2", "done": False, "error": None, "steps": [step]}
    both_say(bench, status(at=world.moment(world.NOW), applying=apply))
    until(lambda: all(one.events for one in told))
    assert bench.get(PAGE).json()["applying"]["steps"][0]["state"] == "restarting"
    assert bench.get("/api/session", near=("version",)).json()["release"]["applying"]
    bench.post(f"{PAGE}/apply", {"containers": ["telegram1"]}, status=409)
    bench.post("/api/system/disk/cleanups/server", status=409)
    assert not left(bench)
    done = {**apply, "done": True, "finished_at": world.moment(world.NOW), "steps": [{**step, "state": "ready", "detail": "consuming telegram_channel"}]}
    both_say(bench, status(at=world.moment(world.NOW), last=done))
    bench.same_messages("telegram_channel")
    until(lambda: all(len(one.events) == 2 for one in told))
    assert not compare.differences(*([compare.read(event) for event in one.events] for one in told))
    # One that stopped without a word an hour ago runs no more.
    both_say(bench, status(at=world.moment(world.ago(minutes=61)), applying={**apply, "id": "20261224-070000"}))
    bench.same_messages("telegram_channel")
    assert bench.get(PAGE).json()["applying"] is None
    bench.same_files(FOLDER)


def test_the_servers_cleanup_asked_from_the_disk_page(bench):
    both_say(bench, status())
    offer = offered(bench)
    assert offer["available"] and offer["releases"][0]["version"] == "0.52.1" and offer["bytes"].value >= 900 * MB, offer
    bench.post("/api/system/disk/cleanups/server", status=200, own=("id",))
    assert offered(bench)["waiting"]
    bench.post("/api/system/disk/cleanups/server", status=409)  # it waits already
    asked, = left(bench)
    assert asked["action"] == "cleanup", asked
    bench.same_messages("telegram_channel")
    bench.get("/api/audit")
    done = {"id": "20261224-100000", "by": "the Disk page, 10.8.0.2", "started_at": world.moment(world.NOW), "finished_at": world.moment(world.NOW), "removed": ["0.52.1"],
            "build_cache_bytes": 1.5 * GB, "images_bytes": 900 * MB, "errors": [], "error": None}
    both_say(bench, status(cleanup=done))
    bench.same_messages("telegram_channel")
    assert offered(bench)["last"]


@pytest.mark.parametrize("said", (None, "", "{", "[]", "null", "{}", '{"newest": null}', '{"newest": "0.61.0", "containers": null}'),
                         ids=("no file", "empty", "cut", "a list", "null", "nothing", "no release", "no container"))
def test_a_status_that_says_nothing(bench, said):
    both_say(bench, status())
    both_say(bench, said)
    bench.get(PAGE)
    assert not left(bench)
    bench.post(f"{PAGE}/apply", {"containers": ["trader1"], "force": True}, status=409)
    offered(bench)
    bench.post("/api/system/disk/cleanups/server", status=None, own=("id",))
    left(bench)
    bench.get("/api/session", near=("version",))


def test_who_may_ask(bench):
    both_say(bench, status(at=world.moment(world.NOW - timedelta(minutes=1))))
    bench.get(PAGE, status=401, headers={"Cookie": ""})
    bench.ask("POST", f"{PAGE}/apply", json={"containers": ["telegram1"]}, status=401, headers={"Cookie": ""})
    bench.post(f"{PAGE}/apply", {"containers": ["telegram1"]}, status=403, headers={"Origin": "https://elsewhere.example"})
    bench.ask("GET", f"{PAGE}/apply", status=(404, 405))  # as the interface is built here, whose pages answer any path, or not
    assert not left(bench)
