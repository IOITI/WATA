"""
What the AI agent reads of the console itself: the health, the logs, the trading, the changes, the engine and the release, in
a world that has all of them. It asks for each through the stand-in of the Claude API, and what it is answered is what the
pages say.
"""

import datetime

import pytest

from conformance.admin import ta, test_release
from conformance.admin.test_endpoint_agent import CONVERSATIONS, keep, over, results, scripted, with_its_key
from conformance.admin.test_endpoint_agent import environment as an_agent
from conformance.admin.trades import Trades
from conformance.admin.world import NOW

SETTINGS = {
    **test_release.SETTINGS, "admin.ai_agent.enabled": True, "admin.backtests_enabled": False,
    "trade.config.capital_feed": {"enabled": True, "instruments": [{"epic": "US100", "label": "us100"}]},
    "trade.config.ta_engine": {"enabled": True}, "trade.config.price_recorder": {"enabled": True},
}


def made(place) -> None:
    Trades().put(place)
    ta.files(place)
    ta.feed(place)
    ta.measures(place)
    test_release.made(place)


def environment(bench) -> dict:
    return {**an_agent(bench), **test_release.environment(bench)}


@pytest.fixture(scope="module", autouse=True)
def with_a_key(bench) -> None:
    with_its_key(bench)


def answered(bench, *calls, refused=()) -> list:
    """What the agent is answered, which makes those calls."""
    scripted(bench, calls, ("Seen.",))
    keep(bench, "asked", CONVERSATIONS, {"prompt": "What is there?"})
    over(bench, "asked")
    return results(bench, len(calls), refused)


def minute(**back) -> str:
    return f"{NOW - datetime.timedelta(**back):%Y-%m-%d %H:%M}"


def test_what_it_reads_of_the_console(bench):
    health, trading, engine, release = answered(bench, ("ops_health", {}), ("ops_trading_now", {}), ("ops_engine", {}), ("ops_release", {}))
    shown = {one["id"]: one["status"] for one in bench.get("/api/system/health").json()["services"]}
    assert {one["id"]: one["status"] for one in health["services"]} == shown and {"price_recorder", "capital_feed", "ta_engine"} <= set(shown), (health, shown)
    overview = bench.get("/api/overview").json()
    assert [one["position_id"] for one in trading["open_positions"]] == [one["position_id"] for one in overview["open_positions"]] != [], trading["open_positions"]
    assert {**trading["limits"], **trading["market"]["hours"]} == overview["limits"] and "month" not in trading, trading  # its month of days is left out
    last = bench.place.sql("SELECT milliseconds, rules_on FROM ta_engine_tick ORDER BY tick_at DESC LIMIT 1")[0]
    assert (engine["last_tick"]["milliseconds"], engine["last_tick"]["rules_on"], engine["window"]["live_signals"]) == (last["milliseconds"], last["rules_on"], 1), engine
    held = {one["container"]: one["held"] for one in release["waiting"]}
    assert held["trader1"] == f"{len(overview['open_positions'])} positions open" and held["admin1"] == "the AI agent is working on 1 request", held
    assert (release["newest"], release["last"]["steps"][1]["state"]) == ("0.61.0", "rolled_back"), release


def test_the_changes_it_reads(bench):
    bench.post("/api/actions/pause-entries", {})
    config = bench.get("/api/config").json()
    config["config"]["trade"]["config"]["position_management"]["performance_thresholds"]["stoploss_percent"] = -9.5
    bench.ask("PUT", "/api/config", json={"config": config["config"], "revision": config["revision"]}, status=200)
    changes, trading, lately, before, why = answered(
        bench, ("ops_changes", {}), ("ops_trading_now", {}), ("ops_changes", {"hours": 0.25}), ("ops_changes", {"until": minute(hours=30), "hours": 12}),
        ("ops_changes", {"hours": 200}), refused=(4,))
    for one in (changes, lately):
        kinds = [(said["what"], said.get("action") or said.get("version") or said["how"]) for said in one["changes"]]
        # The newest first, and never who did it.
        assert sorted(kinds) == [("config.json", "saved"), ("deploy", "0.61.0"), ("operator action", "credential set"), ("operator action", "new entries paused")] and "127.0.0.1" not in str(one), one
    [change] = next(said["changes"] for said in changes["changes"] if said["what"] == "config.json")
    assert (change["path"].rpartition(".")[2], change["after"]) == ("stoploss_percent", -9.5), change
    assert trading["entries_paused_since"] and before["changes"] == [] and "200 is greater than the maximum of 168" in why, (trading, before, why)
    bench.post("/api/actions/resume-entries", {})


def test_the_logs_it_reads(bench):
    around = minute(hours=1)
    whole, warned, failed, telegram, *refused = answered(
        bench, ("ops_logs", {"service": "wata-trader-async", "around": around, "minutes": 60}), ("ops_logs", {"service": "wata-scheduler", "around": minute(), "level": "WARNING"}),
        ("ops_logs", {"service": "wata-trader-async", "around": around, "minutes": 60, "contains": "failed"}), ("ops_logs", {"service": "wata-telegram", "around": around}),
        ("ops_logs", {"service": "wata-nothing", "around": around}), ("ops_logs", {"service": "wata-api", "around": "yesterday"}), refused=(4, 5))
    assert whole["lines"] == whole["shown"] == len(whole["entries"]) > failed["lines"] > 0 and warned["entries"] == [], (whole, warned)
    assert [one for one in whole["entries"] if "failed" in one["message"]] == failed["entries"], failed
    assert failed["entries"][0]["level"] == "ERROR" and "Traceback" in failed["entries"][0]["message"], "the lines after it are its own"
    assert telegram["entries"] and all(telegram["from"] <= one["timestamp"][:16] <= telegram["to"] for one in telegram["entries"]), telegram
    assert "'wata-nothing' is not one of" in refused[0] and "'yesterday' does not match" in refused[1], refused
