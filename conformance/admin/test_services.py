"""The services' pages: their containers, the saved changes each runs without, what holds a restart back, and restarts whole."""

import contextlib
import json
import os
import threading
from datetime import timedelta

import httpx
import pytest

from conformance.admin import compare, ta, world
from conformance.admin.test_config import changed
from conformance.admin.trades import Trades
from conformance.fakes.control import Control
from conformance.fakes.scripted import CUT, Answer
from conformance.harness import until

CONTROLS: dict[str, Control] = {}
# The market is closed for sure, whatever the day and the hour the tests run at.
SETTINGS = {
    "admin.actions_enabled": True, "admin.config_edit_enabled": True,
    "trade.rules.market_closed_dates.market_closed_dates": [f"{world.NOW + timedelta(days=day):%d/%m/%Y}" for day in range(-1, 3)],
}
PAGE = "/api/system/services"
NEW_START = "2031-05-02 10:00:00"  # the scheduler's log is told apart by its last line, whatever its moment


def containers() -> dict:
    up = {
        "state": "running", "running": True, "started_at": world.ago(hours=3).strftime("%Y-%m-%dT%H:%M:%S.123456789Z"), "finished_at": "0001-01-01T00:00:00Z",
        "exit_code": 0, "oom_killed": False, "restart_count": 0, "image": "wata-base:0.61.0", "restarting": False, "last_restart": None,
    }
    services = ("web_server", "trader", "position_monitor", "scheduler", "telegram", "watchlist_manager", "admin", "price_recorder", "capital_feed", "ta_engine")
    made = {service: dict(up) for service in services}
    made["telegram"] |= {"state": "exited", "running": False, "exit_code": 137, "oom_killed": True, "restart_count": 2}
    made["watchlist_manager"] |= {"last_restart": {"requested_at": world.moment(world.ago(hours=9)), "done_at": None, "ok": False, "detail": "Docker answered 500"}}
    return made


def works_again(place):
    """What each service writes once it has started again."""
    def works(service: str, started) -> None:
        later = started + timedelta(seconds=1)
        if service in ("trader", "position_monitor"):
            place.sql("UPDATE service_heartbeat SET started_at = $2, beat_at = $2 WHERE service = $1", service, later)
        elif service == "price_recorder":
            place.sql("INSERT INTO price_recorder_coverage (ts, feed_ok, instruments, bars) VALUES ($1, true, 4, 4)", later)
        elif service in ("capital_feed", "ta_engine"):
            detail = {"capital_feed": "1 instrument", "ta_engine": None}[service]
            place.sql(f"INSERT INTO {service}_state (id, updated_at, started_at, state, detail) VALUES (1, $1, $1, 'streaming', $2) "
                      "ON CONFLICT (id) DO UPDATE SET updated_at = $1, started_at = $1, detail = $2", later, detail)
        elif service == "scheduler":
            with open(os.path.join(place.folder, "var", "log", "wata-scheduler", "wata-scheduler.log"), "a", encoding="utf-8") as log:
                log.write(f"{NEW_START},000 - INFO - root - WATA scheduler is running\n")
    return works


def environment(side) -> dict:
    CONTROLS[side.name] = Control(side.place.folder, containers(), works_again(side.place)).__enter__()
    return CONTROLS[side.name].environment


@pytest.fixture(scope="module", autouse=True)
def closed():
    yield
    for control in CONTROLS.values():
        control.__exit__()


def both(does) -> None:
    for control in CONTROLS.values():
        does(control)


class Told:
    """The events of a kind that a side's pages are told, until it is closed."""

    def __init__(self, side, kind: str):
        self.events, self._kind, self._stream = [], kind, side.browser.stream("GET", "/api/events")
        answer = self._stream.__enter__()
        assert answer.status_code == 200, answer.status_code
        self._reading = threading.Thread(target=self._read, args=(answer.iter_lines(),), daemon=True)
        self._reading.start()

    def _read(self, lines) -> None:
        kind = None
        with contextlib.suppress(httpx.HTTPError):  # its console has stopped
            for line in lines:
                if line.startswith("event:"):
                    kind = line.partition(":")[2].strip()
                elif line.startswith("data:") and kind == self._kind:
                    self.events.append(line.partition(":")[2].strip())


def ended(bench) -> dict:
    """The plan under way, once it has ended on both sides."""
    until(lambda: all((side.browser.get(PAGE).json()["plan"] or {}).get("done") for side in bench.sides), 60)
    return bench.get(PAGE).json()["plan"]


def restart(bench, services: list[str], *, status: int = 202, **more) -> None:
    bench.post(f"{PAGE}/restart", {"services": services, **more}, status=status)


def test_the_page(bench):
    page = bench.get(PAGE).json()
    assert page["available"] and page["starts_known"] and page["situation"]["market_open"] is False
    bench.get("/api/session", near=("version",))


def test_what_is_saved_waits_for_a_restart(bench):
    saved = changed("trade.config.turbo_preference.max_spread_percent", 3.5)
    bench.ask("PUT", "/api/config", each=saved, status=200, own=("revision", "backup"))
    waiting = [one["id"] for one in bench.get(PAGE).json()["services"] if one["pending"]["paths"]]
    assert "trader" in waiting and "telegram" not in waiting, waiting
    assert bench.get("/api/session", near=("version",)).json()["restart_services"]
    bench.same_messages("telegram_channel")  # the save's


def test_a_plan_from_end_to_end(bench):
    told = [Told(side, "restart_plan") for side in bench.sides]
    everything = [service for service in containers() if service != "scheduler"]  # a job of its own may be near
    restart(bench, everything)
    restart(bench, ["telegram"], status=409)  # one at a time
    plan = ended(bench)
    assert plan["services"][-1] == "admin" and [step["state"] for step in plan["steps"]] == ["ready"] * 8 + ["restarting"], plan
    python, go = (control.restarted for control in CONTROLS.values())
    assert python == go == plan["services"]
    until(lambda: all(json.loads(one.events[-1])["plan"]["done"] for one in told))
    assert not compare.differences(*([compare.read(event) for event in one.events] for one in told))
    assert len(told[0].events) > 20
    bench.same_messages("telegram_channel")
    bench.get("/api/audit")
    bench.get("/api/session", near=("version",))
    restart(bench, ["scheduler"], force=True)
    assert ended(bench)["steps"][0]["detail"] == f"Running since {NEW_START} (from its log)"
    bench.same_messages("telegram_channel")


@pytest.mark.parametrize("body, status", (
    ({}, 422), ({"services": []}, 422), ({"services": "trader"}, 422), ({"services": ["trader"] * 11}, 422), ({"services": ["trader", 3]}, 422),
    ({"services": ["trader", "postgres", "x"]}, 422), ({"services": ["trader"], "force": "maybe"}, 422), ({"services": ["trader"], "proposal": "x" * 41}, 422),
    ({"services": ["trader"], "proposal": "x"}, 422), ({"services": ["trader"], "proposal": "20261224-100000-abcdef/p00000001"}, 409),
    ({"services": ["postgres"], "proposal": "x"}, 422),
))
def test_what_is_no_restart(bench, body, status):
    bench.post(f"{PAGE}/restart", body, status=status)
    if body.get("services") == ["trader"]:
        bench.post(f"{PAGE}/trader/restart", {key: value for key, value in body.items() if key != "services"}, status=status)


def test_one_that_is_not_watas(bench):
    for service in ("postgres", "Trader", "trader1", "%20trader"):
        bench.post(f"{PAGE}/{service}/restart", {}, status=404)
    of_no_page = (404, 405)  # as the interface is built here, whose pages answer any path, or not
    bench.post(f"{PAGE}/admin/x/restart", {}, status=of_no_page)
    bench.ask("GET", f"{PAGE}/trader/restart", status=of_no_page)
    bench.post(f"{PAGE}/trader/restart", {}, status=403, headers={"Origin": "https://elsewhere.example"})
    bench.ask("POST", f"{PAGE}/trader/restart", json={}, status=401, headers={"Cookie": ""})
    bench.ask("GET", PAGE, status=401, headers={"Cookie": ""})


def test_what_the_control_service_refuses(bench):
    for refused in (Answer(429, {"detail": "trader was restarted lately: again in 200 s"}), Answer(503, {"detail": "Docker could not be asked: <é>"}), Answer(500, "Internal Server Error"), CUT):
        both(lambda control, refused=refused: control.answers("restart", refused))
        restart(bench, ["web_server", "trader"])
        plan = ended(bench)
        assert [step["state"] for step in plan["steps"]] == ["failed", "skipped"], plan
        bench.same_messages("telegram_channel", 2)  # that it was asked, and that it stopped
    both(lambda control: control.containers.update(price_recorder=None))
    restart(bench, ["price_recorder"])
    ended(bench)
    bench.same_messages("telegram_channel")
    bench.get(PAGE)


def test_what_holds_a_restart_back(bench):
    for side in bench.sides:
        Trades().put(side.place)
        ta.files(side.place)
        path = os.path.join(side.place.folder, "var", "lib", "admin", "ta", "rules.json")
        with open(path, encoding="utf-8") as file:
            rules = json.load(file)
        next(rule for rule in rules["rules"] if rule["name"] == "ready")["mode"] = "live"
        with open(path, "w", encoding="utf-8") as file:
            json.dump(rules, file, indent=2)
        side.place.sql("UPDATE service_heartbeat SET beat_at = now(), figures = $1::jsonb WHERE service = 'position_monitor'", json.dumps(
            {"positions": 1, "positions_listed": 4, "close_intents": [{"position_id": "5000001", "reason": "x"}, {"position_id": 5000002}]}))
    page = bench.get(PAGE).json()
    held = {one["id"]: one["refusal"] for one in page["services"] if one["refusal"]}
    assert page["situation"]["positions_open"] == 3 and page["situation"]["live_rules"] == 1 and {"trader", "position_monitor"} <= set(held), page
    restart(bench, ["ta_engine", "trader", "telegram"], status=409)
    bench.post(f"{PAGE}/position_monitor/restart", {}, status=409)
    bench.post(f"{PAGE}/trader/restart", {"force": True}, status=202)
    ended(bench)
    entry = bench.get("/api/audit").json()["items"][0]
    assert "ANYWAY" in entry["action"], entry
    bench.same_messages("telegram_channel")
    # A plan that is not forced reads the guards again before each step.
    restart(bench, ["telegram"])
    ended(bench)
    bench.same_messages("telegram_channel")


@pytest.mark.parametrize("answer", (
    CUT, Answer(401, {"detail": "Not authenticated"}), Answer(500, "Internal Server Error"), Answer(200, {"services": []}), Answer(200, "not JSON"), Answer(200, []), Answer(200, {}),
), ids=("cut", "401", "500", "none", "no JSON", "a list", "nothing"))
def test_a_control_service_that_answers_oddly(bench, answer):
    # Twice: Go asks once more what it read over a connection that was kept, when that one is cut.
    both(lambda control: control.answers("services", answer, answer))
    python, go = (side.browser.get(PAGE) for side in bench.sides)
    both(lambda control: control._next.clear())
    assert (python.status_code, python.headers["content-type"]) == (go.status_code, go.headers["content-type"])
    if python.status_code == 200:
        assert not compare.differences(compare.read(python.text), compare.read(go.text))
    else:  # a fault of the control service's, said as one of the console's own
        assert python.status_code == 500 and python.text == go.text


def test_the_same_words_in_the_log(bench):
    lines = [[line for line in side.place.log("wata-admin").splitlines() if "service_restart" in line or "service_control" in line] for side in bench.sides]
    python, go = ([line.split(" - ", 1)[1] for line in one] for one in lines)
    assert python == go and python


def test_without_its_token_there_is_no_control_service(bench):
    both(lambda control: os.remove(control.token_file))
    page = bench.get(PAGE).json()
    assert not page["available"] and not page["starts_known"] and page["services"][0]["state"] is None
    restart(bench, ["telegram"], status=503)
    bench.get("/api/session", near=("version",))
