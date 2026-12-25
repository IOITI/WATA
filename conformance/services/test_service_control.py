"""
The control service from outside: which of WATA's containers it says and restarts, and all that it asks of Docker for it.

It holds Docker's socket, and whoever reaches that can have the server do anything: what it asks is looked at whole.
"""

import json
import os
import re
import threading
import time

import httpx
import pytest
import yaml

from conformance.fakes.docker import STARTED, Docker, container
from conformance.fakes.scripted import CUT, Answer
from conformance.harness import ONE_EACH, ROOT, until

ROLE, LOG = "service_control", "wata-service-control"
TOKEN = "made-up-for-the-tests-0123456789abcdef"
SERVICES = {
    "web_server": "web_server1", "trader": "trader1", "position_monitor": "position_monitor1", "scheduler": "scheduler1", "telegram": "telegram1",
    "watchlist_manager": "watchlist_manager1", "admin": "admin1", "price_recorder": "price_recorder1", "capital_feed": "capital_feed1", "ta_engine": "ta_engine1",
}
MOMENT = r"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d{6})?\+00:00"


@pytest.fixture
def docker():
    with Docker([*SERVICES.values(), "postgres", "rabbitmq", "traefik", "pg_backup1", "service_control1"]) as engine:
        yield engine


class Control:
    """The service, asked as the admin asks it."""

    def __init__(self, place, service):
        self._place, self.service, self._before = place, service, 0
        self.client = httpx.Client(base_url=service.url, headers={"Authorization": f"Bearer {TOKEN}"}, timeout=10, limits=ONE_EACH)

    def says(self, service: str) -> dict:
        return next(said for said in self.client.get("/services").json()["services"] if said["service"] == service)

    def restart(self, service: str) -> httpx.Response:
        return self.client.post(f"/services/{service}/restart")

    def over(self, service: str) -> dict:
        """How the restart under way went, once it is over."""
        return until(lambda: None if (said := self.says(service))["restarting"] else said["last_restart"])

    @property
    def log(self) -> list[str]:
        return [line.split(" - ", 1)[1] for line in self._place.log(LOG).rpartition("Starting WATA service control ---\n")[2].splitlines()]


def around(place, docker_at: str, token: str = TOKEN) -> dict:
    path = os.path.join(place.folder, "control-token")
    with open(path, "w", encoding="utf-8") as written:
        written.write(f"{token}\n")
    return {"WATA_CONTROL_TOKEN_FILE": path, "WATA_CONTROL_DOCKER_SOCKET": docker_at, "WATA_CONTROL_LOG_FILE": os.path.join(place.folder, "var", "log", LOG, f"{LOG}.log")}


@pytest.fixture
def control(place, docker):
    started = Control(place, place.start(ROLE, environment=around(place, docker.address)).listening())
    yield started
    docker.may_restart.set()
    started.client.close()
    started.service.stop()


# ── who may ask, and what ──


def test_all_but_its_health_is_asked_with_its_token(control, docker):
    nobody = httpx.Client(base_url=control.service.url)
    assert (nobody.get("/health").status_code, nobody.get("/health").text) == (200, '{"ok":true}')
    for given in (None, "", TOKEN, f"bearer {TOKEN}", f"Bearer  {TOKEN}", f"Bearer {TOKEN}x", f"Bearer {TOKEN[:-1]}", "Bearer", "Bearer été"):
        headers = {} if given is None else {"Authorization": given.encode()}
        for method, path in (("GET", "/services"), ("POST", "/services/trader/restart"), ("POST", "/services/nobody/restart")):
            answer = nobody.request(method, path, headers=headers)
            assert (answer.status_code, answer.text) == (401, '{"detail":"Not authorised"}'), given
            assert "www-authenticate" not in answer.headers
    assert docker.asked == []


def test_there_is_nothing_else_to_ask(control, docker):
    for method, path, status in (
        ("GET", "/", 404), ("GET", "/docs", 404), ("GET", "/openapi.json", 404), ("GET", "/services/trader", 404), ("POST", "/services/trader/stop", 404), ("DELETE", "/services/trader/restart", 405),
        ("GET", "/services/trader/restart", 405), ("POST", "/services", 405), ("POST", "/services/trader/restart/", 307),
    ):
        answer = control.client.request(method, path)
        assert answer.status_code == status, path
        if status == 405:
            assert answer.headers["allow"] in ("POST", "GET") and answer.text == '{"detail":"Method Not Allowed"}'
    assert docker.asked == []


# ── what the containers are doing ──


def test_the_services_are_those_of_the_compose_file_on_wata_s_image(control):
    """All of them but this service itself and the tools, which run and end."""
    with open(os.path.join(ROOT, "deploy", "docker-compose.yml"), encoding="utf-8") as compose_file:
        composed = yaml.safe_load(compose_file)["services"]
    on_the_image = {name for name, container in composed.items() if "wata-base" in container["image"] and "tools" not in container.get("profiles", [])}
    said = control.client.get("/services").json()["services"]
    assert {one["container"] for one in said} == on_the_image - {"service_control1"}
    assert [one["service"] for one in said] == list(SERVICES)


def test_each_container_is_said_in_the_same_order(control, docker):
    del docker.containers["ta_engine1"]
    docker.containers["trader1"] = container("trader1", Status="exited", Running=False, ExitCode=137, OOMKilled=True, FinishedAt="2026-12-23T08:00:00Z")
    docker.containers["telegram1"] = {"Id": "5f1c", "State": {"StartedAt": None}, "Config": None}
    answer = control.client.get("/services")
    assert (answer.status_code, answer.headers["content-type"]) == (200, "application/json")

    def said(service, state="running", running=True, started=STARTED, finished="0001-01-01T00:00:00Z", code=0, killed=False, image="wata-base:0.114.2"):
        return {
            "service": service, "container": SERVICES[service], "state": state, "running": running, "started_at": started, "finished_at": finished, "exit_code": code, "oom_killed": killed,
            "restart_count": 0, "image": image, "restarting": False, "last_restart": None,
        }

    expected = {service: said(service) for service in SERVICES}
    expected["trader"] = said("trader", "exited", False, finished="2026-12-23T08:00:00Z", code=137, killed=True)
    expected["telegram"] = said("telegram", "unknown", False, started=None, finished=None, code=None, image=None)
    expected["ta_engine"] = {"service": "ta_engine", "container": "ta_engine1", "state": "absent", "restarting": False, "last_restart": None}
    assert answer.text == json.dumps({"services": list(expected.values())}, separators=(",", ":"))


def test_a_container_that_docker_does_not_say_is_unknown(control, docker):
    docker.answers("json", Answer(500, "é" * 300), Answer(200, docker.containers["trader1"]), Answer(403, ""))
    found = control.client.get("/services").json()["services"]
    assert found[0] == {"service": "web_server", "container": "web_server1", "state": "unknown", "detail": f"Docker answered 500 for web_server1: {'é' * 200}", "restarting": False, "last_restart": None}
    assert found[1]["state"] == "running" and found[2]["detail"] == "Docker answered 403 for position_monitor1: "


@pytest.mark.parametrize("ping", [Answer(200, "OK"), Answer(200, "OK", headers={"Api-Version": "latest"}), Answer(200, "OK", headers={"Api-Version": "1.51/../.."}), Answer(503, "", headers={"Api-Version": "1.51"})])
def test_a_docker_that_does_not_say_its_version_is_asked_nothing_more(control, docker, ping):
    docker.answers("_ping", *[ping] * 11)
    detail = f"Docker's ping answered {ping.status} without the version of its API"
    assert [said["detail"] for said in control.client.get("/services").json()["services"]] == [detail] * 10
    answer = control.restart("trader")
    assert (answer.status_code, answer.text) == (503, json.dumps({"detail": f"Docker could not be asked: {detail}"}, separators=(",", ":")))
    assert docker.calls == ["GET /_ping"] * 11
    assert control.says("trader")["state"] == "running"  # it is asked again, and says it this time


def test_a_docker_that_is_not_there_is_an_error_of_the_python_and_said_by_the_go(place, docker, runtime):
    alone = Control(place, place.start(ROLE, environment=around(place, f"{docker.address}.none")).listening())
    said = "Docker did not answer (ConnectError): "
    if runtime.name == "python":
        for answer in (alone.client.get("/services"), alone.restart("trader")):
            assert (answer.status_code, answer.text) == (500, "Internal Server Error")
    else:
        found = alone.client.get("/services").json()["services"]
        assert len(found) == 10 and all(one["state"] == "unknown" and one["detail"].startswith(said) for one in found)
        answer = alone.restart("trader")
        assert answer.status_code == 503 and answer.json()["detail"].startswith(f"Docker could not be asked: {said}")
    assert alone.client.get("/health").status_code == 200
    alone.service.stop()


@pytest.mark.parametrize("said", [CUT, Answer(200, "no JSON"), Answer(200, "[]")])
def test_what_is_no_answer_of_docker_s_is_an_error_of_the_python_and_said_by_the_go(control, docker, said, runtime):
    docker.answers("json", said)
    services = control.client.get("/services")
    docker.answers("json", said)
    restart = control.restart("trader")
    if runtime.name == "python":
        for answer in (services, restart):
            assert (answer.status_code, answer.text) == (500, "Internal Server Error")
    else:
        assert services.json()["services"][0]["state"] == "unknown" and services.json()["services"][0]["detail"]
        assert restart.status_code == 503 and restart.json()["detail"].startswith("Docker could not be asked: ")
    assert control.says("trader")["last_restart"] is None and docker.restarted == []


# ── a restart ──


def test_a_restart_is_taken_then_done_behind(control, docker):
    docker.may_restart.clear()
    answer = control.restart("scheduler")
    requested_at = answer.json()["requested_at"]
    assert answer.status_code == 202 and re.fullmatch(MOMENT, requested_at)
    assert answer.text == f'{{"service":"scheduler","container":"scheduler1","requested_at":"{requested_at}"}}'
    during = control.says("scheduler")
    assert during["restarting"] is True and during["last_restart"] is None and during["state"] == "running"
    assert control.says("trader")["restarting"] is False
    docker.may_restart.set()
    outcome = control.over("scheduler")
    assert list(outcome) == ["requested_at", "done_at", "ok", "detail"]
    assert outcome["requested_at"] == requested_at and re.fullmatch(MOMENT, outcome["done_at"]) and outcome["done_at"] > requested_at
    assert outcome["ok"] is True and outcome["detail"] is None
    assert docker.restarted == ["scheduler1"]
    assert control.log == ["INFO - src.service_control.app - Restart of scheduler1 asked", "INFO - src.service_control.app - Restarted scheduler1"]


def test_docker_is_asked_two_things_and_no_other(control, docker):
    """Pinged once, then a container's state and its restart alone, at the version of its API that the ping says; no time to wait is given, so Docker waits the container's own."""
    docker.version = "1.47"
    control.client.get("/services")
    control.restart("trader")
    until(lambda: docker.restarted)
    assert docker.calls == [
        "GET /_ping", *(f"GET /v1.47/containers/{name}/json" for name in SERVICES.values()), "GET /v1.47/containers/trader1/json", "POST /v1.47/containers/trader1/restart",
    ]
    assert not any(request.body for request in docker.asked)


def test_nothing_else_is_restarted(control, docker):
    del docker.containers["ta_engine1"]
    docker.containers["trader1"] = container("trader1", label="postgres")
    docker.containers["admin1"] = container("admin1", image="postgres:16")
    docker.containers["telegram1"]["Config"]["Labels"] = None
    docker.containers["scheduler1"]["Config"] = None
    for service in ("postgres", "rabbitmq", "traefik", "service_control", "pg_backup", "trader1", "Trader", "été", "tra der"):
        answer = control.restart(service)
        assert (answer.status_code, answer.json()) == (404, {"detail": f"{service} is not one of WATA's services"})
    assert docker.asked == []
    answer = control.restart("ta_engine")
    assert (answer.status_code, answer.text) == (404, '{"detail":"ta_engine1 is not created: its compose profile is off"}')
    for service in ("trader", "admin", "telegram", "scheduler"):
        answer = control.restart(service)
        assert (answer.status_code, answer.json()) == (409, {"detail": f"{service}1 is not the container of WATA's compose file"})
    assert docker.restarted == [] and control.log == []
    assert not any(request.method == "POST" for request in docker.asked)


def test_one_restart_at_a_time(control, docker):
    docker.may_restart.clear()
    assert control.restart("telegram").status_code == 202
    for service in ("scheduler", "telegram"):
        answer = control.restart(service)
        assert (answer.status_code, answer.text) == (409, '{"detail":"telegram is being restarted: one at a time"}')
    assert control.restart("postgres").status_code == 404
    docker.may_restart.set()
    control.over("telegram")
    assert control.restart("scheduler").status_code == 202
    control.over("scheduler")
    assert docker.restarted == ["telegram1", "scheduler1"]


def test_two_restarts_asked_at_one_moment_are_both_done_by_the_python_alone(control, docker, runtime):
    """Nothing is under way yet for the Python while Docker is asked about the first."""
    docker.may_restart.clear()
    docker.answers("json", Answer(200, docker.containers["telegram1"], after=0.5), Answer(200, docker.containers["scheduler1"], after=0.5))
    answered = []
    first = threading.Thread(target=lambda: answered.append(httpx.post(f"{control.service.url}/services/telegram/restart", headers={"Authorization": f"Bearer {TOKEN}"})))
    first.start()
    until(lambda: any(call.endswith("/telegram1/json") for call in docker.calls))
    answered.append(control.restart("scheduler"))
    first.join()
    if runtime.name == "go":
        assert sorted(answer.status_code for answer in answered) == [202, 409]
        docker.may_restart.set()
        assert control.over("telegram")["ok"] and docker.restarted == ["telegram1"]
        return
    assert [answer.status_code for answer in answered] == [202, 202]
    assert control.restart("trader").json() == {"detail": "telegram, scheduler is being restarted: one at a time"}
    docker.may_restart.set()
    assert control.over("telegram")["ok"] and control.over("scheduler")["ok"]
    assert sorted(docker.restarted) == ["scheduler1", "telegram1"]


def test_a_restart_is_done_when_whoever_asked_it_has_left(control, docker):
    docker.answers("json", Answer(200, docker.containers["trader1"], after=0.5))
    with pytest.raises(httpx.ReadTimeout):
        httpx.post(f"{control.service.url}/services/trader/restart", headers={"Authorization": f"Bearer {TOKEN}"}, timeout=0.2)
    until(lambda: docker.restarted)
    assert control.over("trader")["ok"] is True and docker.restarted == ["trader1"]


def test_the_trading_path_is_paced(control, docker):
    assert control.restart("trader").status_code == 202
    control.over("trader")
    answer = control.restart("trader")
    wait = answer.headers["retry-after"]
    assert answer.status_code == 429 and wait in ("300", "299", "298")
    assert answer.text == f'{{"detail":"trader was restarted lately: again in {wait} s"}}'
    assert control.restart("position_monitor").status_code == 202  # each has a pace of its own
    control.over("position_monitor")
    assert docker.restarted == ["trader1", "position_monitor1"]


def test_the_others_are_restarted_twelve_times_an_hour(control, docker):
    for _ in range(12):
        assert control.restart("telegram").status_code == 202
        control.over("telegram")
    answer = control.restart("telegram")
    assert answer.status_code == 429 and 3590 <= int(answer.headers["retry-after"]) <= 3600
    assert len(docker.restarted) == 12


def test_what_is_not_restarted_is_not_counted(control, docker):
    kept = docker.containers.pop("trader1")
    assert [control.restart("trader").status_code for _ in range(3)] == [404] * 3
    docker.containers["trader1"] = kept
    assert control.restart("trader").status_code == 202
    control.over("trader")


@pytest.mark.parametrize("said, detail", [
    (Answer(500, "boom"), "Docker answered 500 for trader1: boom"), (Answer(404, {"message": "No such container: trader1"}), 'Docker answered 404 for trader1: {"message": "No such container: trader1"}'),
    (Answer(200, "x" * 300), f"Docker answered 200 for trader1: {'x' * 200}"), (Answer(304), "Docker answered 304 for trader1: "), (CUT, "Server disconnected without sending a response."),
])
def test_a_restart_that_docker_refused_is_said_and_counted(control, docker, said, detail, runtime):
    if said is CUT and runtime.name == "go":
        detail = f"Docker did not answer (RemoteProtocolError): {detail}"
    docker.answers("restart", said)
    assert control.restart("trader").status_code == 202
    outcome = control.over("trader")
    assert outcome["ok"] is False and outcome["detail"] == detail
    assert control.log[-1] == f"ERROR - src.service_control.app - Could not restart trader1: {detail}"
    assert len([call for call in docker.calls if call.endswith("/restart")]) == 1  # never twice
    assert control.restart("trader").status_code == 429


# ── its start and its stop ──


def test_it_does_not_start_without_its_token(place, docker):
    short = around(place, docker.address, token="made-up-and-short")
    for environment, why in (
        (short, f"The token in {short['WATA_CONTROL_TOKEN_FILE']} is too short: at least 32 characters"),
        ({**short, "WATA_CONTROL_TOKEN_FILE": f"{place.folder}/none"}, f"[Errno 2] No such file or directory: '{place.folder}/none'"),
        ({**short, "WATA_CONTROL_TOKEN_FILE": place.folder}, f"[Errno 21] Is a directory: '{place.folder}'"),
    ):
        service = place.start(ROLE, environment=environment)
        assert service.process.wait(30) == 1
        assert place.log(LOG).splitlines()[-1].endswith(f" - CRITICAL - root - No token to open the control service with: {why}")
    assert docker.asked == []


def test_its_log_and_what_docker_keeps_hold_no_token(control, place, docker):
    control.client.get("/services", params={"token": TOKEN})
    control.client.get("/services", params={"a": f"Bearer {TOKEN}"})
    assert re.search(r"^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d,\d{3} - INFO - root - --- Starting WATA service control ---$", place.log(LOG), re.M)
    assert '"GET /services?' in control.service.output()
    assert TOKEN not in control.service.output() and TOKEN not in place.log(LOG)


def test_it_stops_at_once_even_in_a_restart(control, docker):
    docker.may_restart.clear()
    assert control.restart("trader").status_code == 202
    until(lambda: any(call.endswith("/restart") for call in docker.calls))
    began = time.monotonic()
    control.service.stop()
    assert time.monotonic() - began < 3
    assert control.log == ["INFO - src.service_control.app - Restart of trader1 asked"]
