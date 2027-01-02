"""
What the pages read from the database say, whole, at one moment: a Wednesday afternoon of a made-up WATA whose clock stands
still. The other tests hold a page to what it must say. Here nothing that a page says changes without being told of: the
statements that the console asks its database, above all.

An answer that is meant to change is written anew, then read in the diff before it is committed (conformance/kept.py):

    WATA_KEEP=1 python -m pytest conformance/admin/test_what_the_pages_say.py

An answer is kept as it is, and what is long in it by its length and its digest: the test prints it whole when it fails.
"""

import datetime
import itertools
import json
import os
import random

import pytest

from conformance.admin import rare, ta
from conformance.admin.trades import Trades, in_fours
from conformance.admin.world import World
from conformance.fakes.clock import Clock
from conformance.harness import until
from conformance.kept import fingerprint

ROLE = "admin"
WORLD = World(datetime.datetime(2026, 11, 18, 14, 30, tzinfo=datetime.timezone.utc))  # after both changes of the clocks
RULES = ta.ids(WORLD)
SETTINGS = {
    "admin.backtests_enabled": False,
    "trade.config.capital_feed": {"enabled": True, "instruments": [{"epic": "US100", "label": "us100"}]},
    "trade.config.price_recorder.enabled": True,
    "trade.config.ta_engine": {"enabled": True, "history_days": 2, "restart_time": "22:00"},
}
OF_SIGNALS = (RULES[0], "a1b2c3d4e5f6", "0f1e2d3c4b5a")  # the rules that raised some
ASSETS = ("saxo/1", "saxo/2", "saxo/3", "capital/US100")
SHORT = 1500  # what is kept as it is, in characters


def environment(bench) -> dict:
    clock = Clock(bench.place.folder, WORLD.now)
    clock.stands(WORLD.now)
    return clock.environment


def ready(bench) -> None:
    """The configuration was saved before the console started, by the clock of this world too: what is sold by it is known."""
    os.utime(bench.service.config, (WORLD.ago(hours=3).timestamp(),) * 2)


def made(place) -> None:
    drawn = Trades(WORLD)
    measured(drawn)
    recorded(drawn)
    rare.add(drawn, WORLD)
    ta.files(place, WORLD)
    ta.feed(place, WORLD)
    ta.measures(place, WORLD)
    drawn.put(place)


def measured(drawn: Trades) -> None:
    """
    What the TA engine measured of itself for some days: every kind of tick, of run and of check, and all of them at the very
    moments that a page asks from and until.
    """
    draw, ago = random.Random("measured"), WORLD.ago
    at_the_bounds = [ago(**back) for back in ({"minutes": 15}, {"minutes": 15, "microseconds": 1}, {"hours": 1}, {"hours": 6}, {"hours": 24}, {"microseconds": 0})]
    moments = sorted({*at_the_bounds, *(ago(seconds=draw.uniform(0, 1200)) for _ in range(40)), *(ago(seconds=draw.uniform(0, 4 * 86400)) for _ in range(260))})
    for i, at in enumerate(moments):
        bound, rules = at in at_the_bounds, RULES[:4]
        left = "run, check" if bound else draw.choice(("run", "check", "", "", "", "", "", ""))  # what found that a rule's bars no longer continue its run
        checks = [{
            "rule_id": rule, "mode": draw.choice(("live", "shadow")), "runner": draw.choice(("live", "shadow")), "outcome": draw.choice(("ok", "ok", "failed")),
            "same": draw.random() < 0.8, "ms": draw.randint(200, 9000), "difference": draw.choice((None, f"The alert of bar {i}")),
            **({"left_continued": draw.choice(("differed", "failed")), "cause": "A whole run gave something else"} if "check" in left and n == 0 else {}),
        } for n, rule in enumerate(draw.sample(rules, 2 if bound else draw.choice((0, 0, 1, 2))))]
        lasted = draw.choice((draw.randint(20, 900), draw.randint(9000, 14000), 10_000))  # a slow one lasts more than ten seconds
        figures = {**({"checks": checks} if checks else {}), **({"first": True} if draw.random() < 0.05 else {}), "settle_ms": draw.randint(20, 90)}
        drawn.add("ta_engine_tick", tick_at=at, ended_at=at + datetime.timedelta(milliseconds=lasted), milliseconds=lasted, read_ms=draw.randint(1, 40), rows_read=draw.randint(0, 9),
                  write_ms=draw.randint(1, 9), covered_until=at - datetime.timedelta(milliseconds=draw.randint(20, 9000)), rules_on=5, runs=draw.randint(0, 5), loads=draw.choice((0, 0, 0, 1)),
                  failed=draw.choice((0, 0, 1)), deferred_rules=draw.sample(rules, 2 if bound else draw.choice((0, 0, 0, 1, 2))), skipped=draw.choice((0, 0, 2)), restarted=draw.random() < 0.05,
                  error=draw.choice((None, None, None, "The database did not answer")), runner_starts=1 + i // 90, shadow_runner_starts=1 + i // 70, live_rss_mb=draw.randint(150, 400),
                  live_peak_mb=draw.randint(400, 500), shadow_rss_mb=draw.randint(150, 500), shadow_peak_mb=draw.randint(500, 600), engine_rss_mb=draw.randint(60, 130),
                  memory_used_mb=draw.randint(500, 1400), memory_limit_mb=draw.choice((1536, 2048)), oom_kills=i // 120, figures=json.dumps(figures))
        for n, rule in enumerate(draw.sample(RULES[:5], 5 if bound else draw.choice((0, 1, 2, 3)))):
            took, waited = in_fours(draw.randint(4, 9003)), in_fours(draw.randint(0, 900))
            began = at + datetime.timedelta(milliseconds=waited)
            ended = began + datetime.timedelta(milliseconds=took)
            found = {"left_continued": draw.choice(("differed", "heap")), "cause": draw.choice(("heap", None))} if "run" in left and n == 0 else {}
            outcome = draw.choice(("ok", "ok", "ok", "ok", "failed", "ended"))
            drawn.add("ta_rule_run", rule_id=rule, tick_at=at, mode=draw.choice(("live", "shadow")), runner=draw.choice(("live", "shadow")), kind=draw.choice(("append", "append", "load")),
                      started_at=began, ended_at=ended, done_at=ended + datetime.timedelta(milliseconds=in_fours(draw.randint(4, 303))), milliseconds=took, pinets_ms=draw.choice((None, took // 2)),
                      bars_given=draw.randint(1, 3), bars_held=draw.choice((None, 9000 + i)), bar_closed_at=at - datetime.timedelta(milliseconds=in_fours(draw.randint(12, 20002))), alerts=draw.randint(0, 3),
                      signals=draw.randint(0, 1), outcome=outcome, figures=json.dumps({"continued": draw.random() < 0.7, **found}), asks=draw.randint(0, 2), asks_ms=draw.randint(0, 40),
                      detail=None if outcome == "ok" else f"It stopped at bar {i}")


def recorded(drawn: Trades) -> None:
    """What the price recorder and the Capital.com feed lived through on the last days, and the volumes that they counted."""
    draw = random.Random("recorded")
    for back in range(6):
        opens = WORLD.now.replace(hour=7, minute=0) - datetime.timedelta(days=back)
        for n in range(0, 2400, 7):
            at = opens + datetime.timedelta(seconds=10 * n)
            if at > WORLD.now or 700 <= n < 760:
                continue
            for table in ("price_recorder_coverage", "capital_coverage"):
                drawn.add(table, ts=at, feed_ok=draw.random() < 0.95, instruments=draw.randint(1, 9), bars=draw.randint(0, 9))
            if n % 21 == 0:
                drawn.add("price_volume", instrument_id=draw.randint(1, 3), ts=at, day_volume=draw.choice((float(n), n * 1.5)))
                drawn.add("capital_minute", instrument_id=1, ts=at.replace(second=0), volume=draw.choice((None, 0.0, draw.randint(4, 360) / 4)))


def abridged(said):
    """What is long in an answer, wherever it is, as its length and its digest."""
    if len(json.dumps(said, ensure_ascii=False)) <= SHORT:
        return said
    if isinstance(said, dict):
        return {name: abridged(part) for name, part in said.items()}
    return f"{len(said)} of them: {fingerprint(said)}" if isinstance(said, list) else fingerprint(said)


def settled(rows: list[dict], by: str) -> None:
    """Rows that come by one thing alone: those that are the same in it are put in an order of their own."""
    rows[:] = [one for _, same in itertools.groupby(rows, key=lambda one: one[by]) for one in sorted(same, key=json.dumps)]


def asked(bench, page: str):
    said = bench.get(page).json()
    if page.startswith("/api/ta/monitor?"):
        settled(said["delivery"]["trader"], "count")
        settled(said["series"]["marks"], "t")
    print(page, json.dumps(said, ensure_ascii=False))
    return said


def held(bench, kept, *pages: str) -> None:
    for page in pages:
        kept({"asked": page, "said": abridged(asked(bench, page))})


def each(bench, kept, pages) -> None:
    """Many pages of one kind: which of them says something else is known by its digest."""
    kept({page: fingerprint(asked(bench, page)) for page in pages})


def day(back: int) -> str:
    return (WORLD.today - datetime.timedelta(days=back)).isoformat()


# The days asked: all of them, a few, those of the clocks' changes, one alone, up to one, none that traded.
PERIODS = ("", f"?from={day(9)}", "?from=2026-10-23&to=2026-11-03", f"?from={day(1)}&to={day(1)}", f"?to={day(40)}", "?from=2020-01-01&to=2020-02-01")


@pytest.mark.parametrize("page", ("overview", "market-calendar", "execution-timing", "signals", "watchlist"))
def test_what_the_first_pages_say(bench, kept, page):
    held(bench, kept, f"/api/{page}")


@pytest.mark.parametrize("page", ("positions", "orders", "journal", "exits", "performance", "execution", "ta/signals"))
def test_the_days(bench, kept, page):
    held(bench, kept, *(f"/api/{page}{days}" for days in PERIODS))


def test_the_positions_looked_for(bench, kept):
    held(bench, kept, "/api/positions?status=open", *(f"/api/positions?limit=2&{looked}" for looked in (
        "status=closed", "q=citi", "q=soci%C3%A9t%C3%A9", "q=S103", "q=stoploss", "action=long", "action=long&action=short", "action=neither", "offset=60")))
    each(bench, kept, [f"/api/positions?sort={column}&direction={way}&limit=2000" for way in ("asc", "desc") for column in (
        "instrument_name", "action", "position_amount", "position_open_price", "position_close_price", "position_close_reason", "position_profit_loss", "position_status",
        "position_total_performance_percent", "position_max_performance_percent", "position_min_performance_percent", "execution_time_open", "execution_time_close")])


def test_each_position(bench, kept):
    ids = [one["position_id"] for one in bench.get("/api/positions?limit=2000").json()["items"]]
    held(bench, kept, f"/api/positions/{ids[0]}", f"/api/positions/{ids[1]}/chart")
    each(bench, kept, [f"/api/positions/{one}{part}" for one in sorted(ids) for part in ("", "/chart")])


def test_each_signal(bench, kept):
    journal = [one["signal_uuid"] for one in bench.get("/api/journal?limit=2000").json()["items"]]
    raised = [f"engine-{one['id']}" for one in bench.get("/api/ta/signals?limit=2000").json()["items"]]
    held(bench, kept, f"/api/signals/{journal[0]}", f"/api/signals/{raised[-1]}")
    each(bench, kept, [f"/api/signals/{one}" for one in sorted(journal) + sorted(raised)])


def test_the_reports(bench, kept):
    held(bench, kept, "/api/report")
    each(bench, kept, [f"/api/report?day={day(back)}" for back in range(1, 76)])


def test_the_engine(bench, kept):
    held(bench, kept, "/api/ta/engine", "/api/ta/monitor/now", *(f"/api/ta/monitor?hours={hours}" for hours in (1, 6, 24, 72, 168)))
    each(bench, kept, [f"/api/ta/monitor?hours={hours}&rule={rule}" for hours in (1, 24, 168) for rule in OF_SIGNALS])


def test_the_engines_signals(bench, kept):
    held(bench, kept, "/api/ta/signals?limit=2", *(f"/api/ta/signals?rule={rule}{days}&limit=1" for rule in OF_SIGNALS for days in ("", f"&from={day(20)}&to={day(3)}")))


def test_the_rules(bench, kept):
    # The console reads each script by itself, and a rule's page says how many it has still to read.
    until(lambda: not bench.get("/api/ta/rule-checks").json()["state"]["checking"], 60)
    held(bench, kept, "/api/ta/rules", *(f"/api/ta/rules/{RULES[0]}{part}" for part in ("", "/history", "/protections", "/rule-check")))
    held(bench, kept, *(f"/api/ta/rules/{rule}/comparison?day={day(back)}{more}" for rule in (RULES[0], RULES[2]) for back in (0, 1) for more in ("", "&tolerance=600")))
    held(bench, kept, *(f"/api/ta/rules/{RULES[0]}/days/{day(back)}/indicator" for back in (0, 1, 7)))
    held(bench, kept, *(f"/api/ta/history?epic=US100&{bars}" for bars in ("timeframe=1", "timeframe=45S&days=5", "ticks=60&side=ask", "ticks=600&days=0")))


def test_the_providers(bench, kept):
    held(bench, kept, *(f"/api/data/providers{page}" for page in ("", "/saxo", "/capital", "/dukascopy", "/dukascopy/instruments")))
    held(bench, kept, *(f"/api/data/providers/saxo/availability{days}" for days in ("", f"?from={day(1)}&to={day(1)}", f"?from={day(8)}&to={day(2)}")))


def test_the_assets(bench, kept):
    held(bench, kept, *(f"/api/data/assets?seen={seen}" for seen in ("all", "30d", "7d", "today")))
    held(bench, kept, *(f"/api/data/assets/{asset}{days}" for asset in ASSETS for days in ("", f"?from={day(9)}&to={day(5)}")))


@pytest.mark.parametrize("asset", ASSETS)
def test_what_is_drawn_of_an_asset(bench, kept, asset):
    held(bench, kept, *(f"/api/data/assets/{asset}/{part}" for part in ("bars", f"bars?from={day(8)}&to={day(2)}&interval=900", "context", "statistics", f"statistics?from={day(8)}&to={day(5)}", "range-bars?ticks=20",
                                                                       f"range-bars?from={day(1)}&to={day(1)}&ticks=60&side=ask", "range-bars?ticks=60&newest=true")))
    if asset.startswith("capital"):
        held(bench, kept, *(f"/api/data/assets/{asset}/volume?{asked}" for asked in ("interval=60", f"from={day(3)}&to={day(1)}&interval=3600")))
