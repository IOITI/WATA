"""The services' pages: their containers, the saved changes each runs without, what holds a restart back, and restarts whole."""

import contextlib
import json
import os
import threading
from datetime import timedelta

import httpx
import pytest

from conformance.admin import ta, world
from conformance.admin.test_config import changed
from conformance.admin.trades import Trades
from conformance.fakes.control import Control
from conformance.fakes.scripted import CUT, Answer
from conformance.harness import until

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


def environment(bench) -> dict:
    bench.control = bench.beside.enter_context(Control(bench.place.folder, containers(), works_again(bench.place)))
    return bench.control.environment


class Told:
    """The events of a kind that the pages are told, for as long as the console runs."""

    def __init__(self, bench, kind: str):
        self.events, self._kind, self._stream = [], kind, bench.browser.stream("GET", "/api/events")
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
                    self.events.append(json.loads(line.partition(":")[2]))


def ended(bench) -> dict:
    """The plan under way, once it has ended."""
    until(lambda: (bench.browser.get(PAGE).json()["plan"] or {}).get("done"), 60)
    return bench.get(PAGE).json()["plan"]


def restart(bench, services: list[str], *, status: int = 202, **more) -> None:
    bench.post(f"{PAGE}/restart", {"services": services, **more}, status=status)


def test_the_page(bench):
    page = bench.get(PAGE).json()
    assert page["available"] and page["starts_known"] and page["situation"]["market_open"] is False
    listed = {one["id"]: one for one in page["services"]}
    assert set(listed) == set(containers()) and not any(one["refusal"] for one in listed.values()), listed
    assert [name for name, one in listed.items() if not one["running"]] == ["telegram"] and listed["telegram"]["oom_killed"] is True, listed["telegram"]
    assert listed["watchlist_manager"]["last_restart"]["detail"] == "Docker answered 500"


def test_what_is_saved_waits_for_a_restart(bench):
    bench.queues.taken("telegram_channel")
    bench.ask("PUT", "/api/config", json=changed(bench, "trade.config.turbo_preference.max_spread_percent", 3.5), status=200)
    waiting = {one["id"] for one in bench.get(PAGE).json()["services"] if one["pending"]["paths"]}
    assert waiting == {one["id"] for one in bench.get("/api/session").json()["restart_services"]} == {"trader", "watchlist_manager"}, waiting
    [said] = bench.said()
    assert "Applies at the next start of: Trader, Watchlist manager." in said, said


def test_a_plan_from_end_to_end(bench):
    bench.queues.taken("telegram_channel")
    told = Told(bench, "restart_plan")
    everything = [service for service in containers() if service != "scheduler"]  # a job of its own may be near
    restart(bench, everything)
    restart(bench, ["telegram"], status=409)  # one at a time
    plan = ended(bench)
    assert plan["services"][-1] == "admin" and [step["state"] for step in plan["steps"]] == ["ready"] * 8 + ["restarting"], plan
    assert bench.control.restarted == plan["services"]
    until(lambda: told.events[-1]["plan"]["done"])
    # The pages follow it from the first step on: told at each change, the last time as it ended.
    assert told.events[0]["plan"]["steps"][0]["state"] == "restarting" and len(told.events) > 20
    assert told.events[-1]["plan"]["steps"] == plan["steps"]
    [said] = bench.said()
    assert "restart Web server, Telegram, Watchlist manager" in said and "The admin restarts last" in said, said
    assert bench.audited()[-1]["action"].startswith("restart Web server, Telegram, Watchlist manager")
    assert bench.get("/api/session").json()["restart_services"] == []  # what was saved is read at a start
    restart(bench, ["scheduler"], force=True)
    assert ended(bench)["steps"][0]["detail"] == f"Running since {NEW_START} (from its log)"
    assert "restart Scheduler" in bench.said()[0]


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
    for refused, why in (
        (Answer(429, {"detail": "trader was restarted lately: again in 200 s"}), "trader was restarted lately: again in 200 s"),
        (Answer(503, {"detail": "Docker could not be asked: <é>"}), "Docker could not be asked: <é>"), (Answer(500, "Internal Server Error"), "Internal Server Error"),
        (CUT, "control service: RemoteProtocolError"),
    ):
        bench.control.answers("restart", refused)
        restart(bench, ["web_server", "trader"])
        failed, skipped = ended(bench)["steps"]
        assert (failed["state"], failed["detail"]) == ("failed", why) and (skipped["state"], skipped["detail"]) == ("skipped", "Not restarted: the plan stopped before it")
        asked, stopped = sorted(bench.said(2), key=lambda one: "a restart stopped" in one)  # sent side by side, in no order
        assert "restart Web server, Trader" in asked and "a restart stopped" in stopped and why in stopped, (asked, stopped)
    bench.control.containers["price_recorder"] = None
    restart(bench, ["price_recorder"])
    [step] = ended(bench)["steps"]
    assert (step["state"], step["detail"]) == ("skipped", "Its container is not created: its compose profile is off"), step
    bench.said()


def test_what_holds_a_restart_back(bench):
    Trades().put(bench.place)
    ta.files(bench.place)
    path = os.path.join(bench.place.folder, "var", "lib", "admin", "ta", "rules.json")
    with open(path, encoding="utf-8") as file:
        rules = json.load(file)
    next(rule for rule in rules["rules"] if rule["name"] == "ready")["mode"] = "live"
    with open(path, "w", encoding="utf-8") as file:
        json.dump(rules, file, indent=2)
    bench.place.sql("UPDATE service_heartbeat SET beat_at = now(), figures = $1::jsonb WHERE service = 'position_monitor'", json.dumps(
        {"positions": 1, "positions_listed": 4, "close_intents": [{"position_id": "5000001", "reason": "x"}, {"position_id": 5000002}]}))
    page = bench.get(PAGE).json()
    held = {one["id"]: one["refusal"] for one in page["services"] if one["refusal"]}
    assert page["situation"]["positions_open"] == 3 and page["situation"]["live_rules"] == 1, page["situation"]
    # The most of what the database and the monitor say is open.
    assert {name for name, why in held.items() if why == "4 positions open"} == {"web_server", "watchlist_manager", "scheduler", "trader"}, held
    assert held["position_monitor"] == "4 positions open; 2 sales still being tried (position 5000001, 5000002), which the restart puts off", held
    already = list(bench.control.restarted)
    restart(bench, ["ta_engine", "trader", "telegram"], status=409)
    bench.post(f"{PAGE}/position_monitor/restart", {}, status=409)
    assert bench.control.restarted == already
    bench.post(f"{PAGE}/trader/restart", {"force": True}, status=202)
    ended(bench)
    [said] = bench.said()
    anyway = "restart Trader ANYWAY (Trader: 4 positions open)"
    assert bench.audited()[-1]["action"] == anyway and anyway in said, said
    # Nothing holds the telegram service back: a plan that is not forced reads the guards again before each step.
    restart(bench, ["telegram"])
    assert ended(bench)["steps"][0]["state"] == "ready" and bench.control.restarted == [*already, "trader", "telegram"]
    bench.said()


def sold(bench) -> set:
    """The stop-loss of the open positions, and whether other exits were saved since the position monitor started."""
    return {(one["exits"]["stop_loss"]["percent"], one["exits"]["saved_since"]) for one in bench.get("/api/overview").json()["open_positions"]}


def test_a_position_is_sold_by_what_the_position_monitor_started_with(bench):
    """It reads the configuration as it starts: what is saved after that is said to be, and given once it is restarted."""
    [(before, since)] = sold(bench)
    assert since is False and before != -9.5
    bench.ask("PUT", "/api/config", json=changed(bench, "trade.config.position_management.performance_thresholds.stoploss_percent", -9.5), status=200)
    assert sold(bench) == {(before, True)}
    bench.post(f"{PAGE}/position_monitor/restart", {"force": True}, status=202)
    ended(bench)
    until(lambda: sold(bench) == {(-9.5, False)}, 15)  # what the control service said may be given again for ten seconds
    bench.queues.taken("telegram_channel")


@pytest.mark.parametrize("answer, why", (
    (CUT, "RemoteProtocolError"), (Answer(401, {"detail": "Not authenticated"}), "answered 401"), (Answer(500, "Internal Server Error"), "answered 500"),
    (Answer(200, {"services": []}), None),
), ids=("cut", "401", "500", "none"))
def test_a_control_service_that_does_not_say(bench, answer, why):
    # Again and again: what was read over a connection that was kept is asked once more over the next, when that one is cut.
    bench.control.answers("services", *[answer] * 20)
    said = bench.get(PAGE).json()
    bench.control._next.clear()
    assert said["available"] is (why is None) and not said["starts_known"] and {one["state"] for one in said["services"]} == {None}, said
    assert why is None or why in said["error"], said


@pytest.mark.parametrize("answer", ("not JSON", [], {}), ids=("no JSON", "a list", "nothing"))
def test_a_control_service_that_says_nothing_known(bench, answer):
    """Its fault is said as one of the console's own."""
    bench.control.answers("services", *[Answer(200, answer)] * 20)
    said = bench.browser.get(PAGE)
    bench.control._next.clear()
    assert (said.status_code, said.text) == (500, "Internal Server Error")


def test_the_words_in_the_log(bench):
    said = [line.partition("Restart plan done: ")[2] for line in bench.log_lines() if "src.admin.service_restart - " in line]
    assert said[1:] == ["[('scheduler', 'ready')]", *["[('web_server', 'failed'), ('trader', 'skipped')]"] * 4, "[('price_recorder', 'skipped')]", "[('trader', 'ready')]", "[('telegram', 'ready')]",
                        "[('position_monitor', 'ready')]"], said
    assert said[0].startswith("[('web_server', 'ready'), ") and said[0].endswith(", ('trader', 'ready'), ('admin', 'restarting')]"), said[0]


def test_without_its_token_there_is_no_control_service(bench):
    os.remove(bench.control.token_file)
    page = bench.get(PAGE).json()
    assert not page["available"] and not page["starts_known"] and page["services"][0]["state"] is None
    restart(bench, ["telegram"], status=503)
    assert sold(bench) == {(-9.5, None)}  # nobody says when the position monitor started, and the console itself did before the save
