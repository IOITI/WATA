"""
What the AI agent reads of the console itself, on both: the health, the logs, the trading, the changes, the engine and the
release, in a world that has all of them; and what its own tools answer it. The agent asks for each through the stand-in of
the Claude API, and what it is answered is compared.
"""

import datetime

import pytest

from conformance.admin import ta, test_release
from conformance.admin.test_endpoint_agent import environment as an_agent
from conformance.admin.test_endpoint_agent import keep, over, results, scripted
from conformance.admin import compare
from conformance.admin.trades import Trades
from conformance.admin.world import NOW

SETTINGS = {
    **test_release.SETTINGS, "admin.ai_agent.enabled": True, "admin.backtests_enabled": False,
    "trade.config.capital_feed": {"enabled": True, "instruments": [{"epic": "US100", "label": "us100"}]},
    "trade.config.ta_engine": {"enabled": True}, "trade.config.price_recorder": {"enabled": True},
}
# What counts up to now, or is each side's own machine's.
NEAR = ("detail", "seconds", "age_seconds", "size", "lines", "live_performance_percent", "ago", "from", "ticks", "memory_used_max_mb")


def made(place) -> None:
    Trades().put(place)
    ta.files(place)
    ta.feed(place)
    ta.measures(place)
    test_release.made(place)


def environment(side) -> dict:
    return {**an_agent(side), **test_release.environment(side)}


@pytest.fixture(scope="module", autouse=True)
def with_a_key(bench) -> None:
    bench.ask("PUT", "/api/credentials/anthropic.api", json={"parts": {"key": "sk-ant-of-the-tests-0123456789"}}, status=200)
    for side in bench.sides:
        side.fill = lambda value: value


def answered(bench, *calls, refused=()) -> list:
    """The agent asked, which makes those calls: what each was answered, the same on both."""
    scripted(bench, tuple(calls), ("Seen.",))
    keep(bench, "asked", "POST", "/api/agent/conversations", json={"prompt": "What is there?"})
    over(bench, "asked")
    said = []
    for side in bench.sides:
        found = results(side)[-len(calls):]
        assert len(found) == len(calls), f"{side.name}: {found}"
        said.append([(error, compare.read(bench._here(side, text)) if text[:1] in "{[" else bench._here(side, text)) for error, text in found])
    for at, (call, python, go) in enumerate(zip(calls, *said)):
        assert python[0] == (at in refused), f"{call}: {str(python)[:600]}"
        different = [] if python[0] == go[0] else [f"refused: Go {go[0]}, Python {python[0]}"]
        different += compare.differences(python[1], go[1], near=NEAR, own=("id", "proposal"))
        assert not different, f"{call}:\n  " + "\n  ".join(different[:20])
    return [one for _, one in said[0]]


def minute(**back) -> str:
    return f"{NOW - datetime.timedelta(**back):%Y-%m-%d %H:%M}"


def test_what_it_reads_of_the_console(bench):
    beaten = datetime.datetime.now(datetime.timezone.utc)  # of today, or a service would be found silent between the two asked
    for side in bench.sides:
        side.place.sql("UPDATE service_heartbeat SET beat_at = $1", beaten)
    health, trading, engine, release = answered(bench, ("ops_health", {}), ("ops_trading_now", {}), ("ops_engine", {}), ("ops_release", {}))
    assert {"price_recorder", "capital_feed", "ta_engine"} <= {one["id"] for one in health["services"]}
    assert trading["open_positions"] and engine and release


def test_the_changes_it_reads(bench):
    for side in bench.sides:
        assert side.ask("POST", "/api/actions/pause-entries", json={}).status_code == 200
    for side in bench.sides:
        config = side.ask("GET", "/api/config").json()
        config["config"]["trade"]["config"]["position_management"]["performance_thresholds"]["stoploss_percent"] = -9.5
        assert side.ask("PUT", "/api/config", json={"config": config["config"], "revision": config["revision"]}).status_code == 200
    changes, trading, *_ = answered(
        bench, ("ops_changes", {}), ("ops_trading_now", {}), ("ops_changes", {"hours": 0.25}), ("ops_changes", {"until": minute(hours=30), "hours": 12}),
        ("ops_changes", {"hours": 200}), refused=(4,))
    assert "pause" in str(changes).lower() and "stoploss_percent" in str(changes), changes
    assert "paused" in str(trading), trading
    for side in bench.sides:
        assert side.ask("POST", "/api/actions/resume-entries", json={}).status_code == 200


def test_the_logs_it_reads(bench):
    around = minute(hours=1)
    answered(bench, ("ops_logs", {"service": "wata-trader-async", "around": around, "minutes": 60}), ("ops_logs", {"service": "wata-scheduler", "around": minute(), "level": "WARNING"}),
             ("ops_logs", {"service": "wata-trader-async", "around": around, "minutes": 60, "contains": "failed"}), ("ops_logs", {"service": "wata-telegram", "around": around}),
             ("ops_logs", {"service": "wata-nothing", "around": around}), ("ops_logs", {"service": "wata-api", "around": "yesterday"}), refused=(4, 5))
