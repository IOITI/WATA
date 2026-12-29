"""The Release page: what watadeploy says of the containers, what holds each back, and what the operator asks of it; and the
cleanup of the server that the Disk page asks of it too."""

import json
import os
import re
from datetime import timedelta

import pytest

from conformance.admin import world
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


def written(place, text: str | None) -> None:
    """watadeploy writes its status anew, or its file is gone."""
    path = os.path.join(lib(place), "release", "status.json")
    os.makedirs(os.path.dirname(path), exist_ok=True)
    if text is None:
        os.remove(path)
        return
    with open(f"{path}.part", "w", encoding="utf-8") as file:
        file.write(text)
    os.replace(f"{path}.part", path)


def says(bench, now: dict | str | None) -> None:
    written(bench.place, json.dumps(now, indent=1) if isinstance(now, dict) else now)


def made(place) -> None:
    disk_made(place)
    written(place, json.dumps(status(), indent=1))


def environment(bench) -> dict:
    return {"WATA_TEST_RELEASES": lib(bench.place), "WATA_DISK_PATH": os.path.join(lib(bench.place), "disk_made")}


def left(bench) -> list[dict]:
    """The requests that wait in the console's folder for watadeploy, which takes them away."""
    folder, found = bench.place.folder + FOLDER.removeprefix("/app") + "/requests", []
    for name in sorted(os.listdir(folder)) if os.path.isdir(folder) else ():
        path = os.path.join(folder, name)
        with open(path, encoding="utf-8") as file:
            request = json.load(file)
        assert re.fullmatch(r"[0-9a-f]{32}\.json", name) and name == request["id"] + ".json", name
        assert os.stat(path).st_mode & 0o777 == 0o644, oct(os.stat(path).st_mode)
        found.append(request)
        os.remove(path)
    return found


def offered(bench) -> dict:
    """The server's cleanup as the Disk page offers it; the others are the backtests'."""
    return next(one for one in bench.get("/api/system/disk/cleanups").json()["items"] if one["id"] == "server")


def test_what_ended_and_what_a_configuration_would_break_is_said_once(bench):
    said = []
    until(lambda: said.extend(bench.said(0)) or len(said) >= 4)  # the sign-in's among them, and the disk's, which is low: each by a loop of its own
    applied, = [one for one in said if "applied only in part" in one]
    assert applied == ("⚠️ WATA: 0.61.0 applied only in part, by playbook\nweb_server1: at work\n"
                       "ta_engine1: put back (did not stay up; back on wata-base:0.59.1)")
    broken, = [one for one in said if "would not start" in one]
    assert "admin1 on wata-base:0.60.0 would not start on config.json as it is (ValueError: Missing required configuration sections: x)" in broken, broken
    kept = bench.files(FOLDER)
    assert list(kept) == ["announced.json"] and kept["announced.json"]["applies"] == ["20261224-080000"] and len(kept["announced.json"]["config"]) == 1, kept


def test_the_page(bench):
    page = bench.get(PAGE).json()
    assert page["available"] and page["applying"] is None and page["held"] == {}, page["held"]
    assert bench.get("/api/session").json()["release"]["waiting"]
    bench.get("/api/system/services")  # no control service beside this one
    bench.post("/api/system/services/telegram/restart", {}, status=503)


def test_a_release_asked_for(bench):
    bench.post(f"{PAGE}/apply", {"containers": ["telegram1", "price_recorder1", "telegram1"]}, status=202)
    asked, = left(bench)
    assert asked["containers"] == ["telegram1", "price_recorder1"] and asked["force"] is False, asked
    bench.post(f"{PAGE}/apply", {"containers": ["admin1"], "force": True}, status=202)
    assert left(bench)[0]["force"] is True
    first, second = bench.said(2)
    assert "apply 0.61.0 to telegram1, price_recorder1" in first and "apply 0.61.0 to admin1\nThe admin goes last: its sessions end" in second, (first, second)
    assert [line["action"] for line in bench.audited()] == ["apply 0.61.0 to telegram1, price_recorder1", "apply 0.61.0 to admin1"]


@pytest.mark.parametrize("body, status", (
    ({}, 422), ({"containers": []}, 422), ({"containers": "trader1"}, 422), ({"containers": ["trader1"] * 21}, 422), ({"containers": ["trader1"], "force": 3}, 422),
    ({"containers": ["web_server1"]}, 409), ({"containers": ["traefik"]}, 409), ({"containers": ["scheduler1", "x", "trader1"]}, 409), ({"containers": [""]}, 409),
    ({"containers": ["trader"], "force": True}, 409),
))
def test_what_does_not_wait_is_not_asked(bench, body, status):
    bench.post(f"{PAGE}/apply", body, status=status)
    assert not left(bench)


def test_what_holds_a_container_back(bench):
    Trades().put(bench.place)
    held = bench.get(PAGE).json()["held"]
    assert "3 positions open" in held["trader1"] and "telegram1" not in held, held
    bench.post(f"{PAGE}/apply", {"containers": ["telegram1", "trader1"]}, status=409)
    assert not left(bench)
    bench.post(f"{PAGE}/apply", {"containers": ["telegram1", "trader1"], "force": True}, status=202)
    assert left(bench)[0]["containers"] == ["telegram1", "trader1"]
    anyway = "apply 0.61.0 to telegram1, trader1 ANYWAY (trader1: 3 positions open)"
    assert bench.audited()[-1]["action"] == anyway and anyway in bench.said()[0]


def test_an_apply_under_way_and_its_end(bench):
    bench.queues.taken("telegram_channel")
    told = Told(bench, "release")
    step = {"container": "telegram1", "before": "wata-base:0.59.1", "after": "wata-base:0.61.0", "state": "restarting", "detail": None}
    apply = {"id": "20261224-090000", "kind": "apply", "version": "0.61.0", "by": "the System page, 10.8.0.2", "done": False, "error": None, "steps": [step]}
    says(bench, status(at=world.moment(world.NOW), applying=apply))
    until(lambda: told.events)
    assert bench.get(PAGE).json()["applying"]["steps"][0]["state"] == "restarting"
    assert bench.get("/api/session").json()["release"]["applying"]
    bench.post(f"{PAGE}/apply", {"containers": ["telegram1"]}, status=409)
    bench.post("/api/system/disk/cleanups/server", status=409)
    assert not left(bench)
    done = {**apply, "done": True, "finished_at": world.moment(world.NOW), "steps": [{**step, "state": "ready", "detail": "consuming telegram_channel"}]}
    says(bench, status(at=world.moment(world.NOW), last=done))
    assert bench.said() == ["🚀 WATA: 0.61.0 applied, by the System page, 10.8.0.2\ntelegram1: at work"]
    until(lambda: len(told.events) == 2)
    assert told.events == [{"type": "release", "applying": True, "last": "20261224-080000"}, {"type": "release", "applying": False, "last": "20261224-090000"}]
    # One that stopped without a word an hour ago runs no more.
    says(bench, status(at=world.moment(world.ago(minutes=61)), applying={**apply, "id": "20261224-070000"}))
    [said] = bench.said()
    assert "was applying (0.61.0) stopped without a word" in said, said
    assert bench.get(PAGE).json()["applying"] is None
    assert bench.files(FOLDER)["announced.json"]["applies"] == ["20261224-080000", "20261224-090000", "20261224-070000"]


def test_the_servers_cleanup_asked_from_the_disk_page(bench):
    says(bench, status())
    offer = offered(bench)
    assert offer["available"] and offer["releases"][0]["version"] == "0.52.1" and offer["bytes"] >= 900 * MB, offer
    bench.post("/api/system/disk/cleanups/server", status=200)
    assert offered(bench)["waiting"]
    bench.post("/api/system/disk/cleanups/server", status=409)  # it waits already
    asked, = left(bench)
    assert asked["action"] == "cleanup" and asked["asked_by"] == "the Disk page, 127.0.0.1", asked
    assert "disk cleanup on the server" in bench.said()[0] and bench.audited()[-1]["action"] == "disk cleanup on the server"
    done = {"id": "20261224-100000", "by": "the Disk page, 10.8.0.2", "started_at": world.moment(world.NOW), "finished_at": world.moment(world.NOW), "removed": ["0.52.1"],
            "build_cache_bytes": 1.5 * GB, "images_bytes": 900 * MB, "errors": [], "error": None}
    says(bench, status(cleanup=done))
    [said] = bench.said()
    assert said == ("🧹 WATA: cleanup by the Disk page, 10.8.0.2\nReleases removed: 0.52.1\nDocker's build cache: 1,500.0 MB given back\n"
                    "Images no tag names: 900.0 MB given back")
    now = offered(bench)
    assert now["last"]["id"] == "20261224-100000" and now["waiting"] is None and now["available"], now


@pytest.mark.parametrize("said, read, cleanup", (
    (None, False, False), ("", False, False), ("{", False, False), ("[]", False, False), ("null", False, False), ("{}", False, False),
    ('{"newest": null}', True, False), ('{"newest": "0.61.0", "containers": null}', True, True),
), ids=("no file", "empty", "cut", "a list", "null", "nothing", "no release", "no container"))
def test_a_status_that_says_nothing(bench, said, read, cleanup):
    says(bench, status())
    says(bench, said)
    page = bench.get(PAGE).json()
    assert page["available"] is read and offered(bench)["available"] is cleanup, page
    assert read or "watadeploy has said nothing yet on this server" in page["error"], page
    of_the_shell = bench.get("/api/session").json()["release"]
    assert (of_the_shell is not None) is read and not (of_the_shell or {}).get("waiting"), of_the_shell
    bench.post(f"{PAGE}/apply", {"containers": ["trader1"], "force": True}, status=409)
    assert not left(bench)
    bench.post("/api/system/disk/cleanups/server", status=200 if cleanup else 409)
    assert [one["action"] for one in left(bench)] == ["cleanup"] * cleanup


def test_who_may_ask(bench):
    says(bench, status(at=world.moment(world.NOW - timedelta(minutes=1))))
    bench.get(PAGE, status=401, headers={"Cookie": ""})
    bench.ask("POST", f"{PAGE}/apply", json={"containers": ["telegram1"]}, status=401, headers={"Cookie": ""})
    bench.post(f"{PAGE}/apply", {"containers": ["telegram1"]}, status=403, headers={"Origin": "https://elsewhere.example"})
    bench.ask("GET", f"{PAGE}/apply", status=(404, 405))  # as the interface is built here, whose pages answer any path, or not
    assert not left(bench)
