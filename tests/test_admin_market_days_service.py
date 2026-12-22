"""
The Market days page's service (src/admin/market_days_service.py): the sessions kept once per index, what the page
reads of them, and the backtests' results set against the kinds of day.
"""

import asyncio
import json
import os
import random
import sys
import types
from datetime import date, datetime, timedelta, timezone

import pytest

asyncpg_stub = types.ModuleType("asyncpg")
asyncpg_stub.Pool = type("Pool", (), {})
asyncpg_stub.Record = dict
sys.modules.setdefault("asyncpg", asyncpg_stub)
sys.modules.setdefault("aio_pika", types.ModuleType("aio_pika"))

from src.admin import market_day_features as kinds  # noqa: E402
from src.admin.data import AssetNotFound  # noqa: E402
from src.admin.errors import DatabaseUnavailable, InvalidRequest, NotPossible, UnknownRun  # noqa: E402
from src.admin.market_days_service import MarketDaysService, NoSuchSession, Unreadable, runs_by_day  # noqa: E402
from src.backtest.rules import compounded  # noqa: E402
from src.trade.macro_calendar import Calendar, MacroEvent  # noqa: E402
from src.trade.market_calendar import CLOSED, EARLY_CLOSE, MarketCalendar, MarketDay  # noqa: E402

CAPITAL = {"provider": "capital", "key": "US100"}
DUKASCOPY = {"provider": "dukascopy", "key": "us100"}
WINDOWS = kinds.default_windows(("America/New_York", 2, 16))
# A Saturday at noon: every session of the week before is over.
NOW = datetime(2026, 11, 7, 12, 0, tzinfo=timezone.utc).timestamp()
HOLIDAY, EARLY = date(2026, 11, 3), date(2026, 11, 5)
CPI = date(2026, 11, 4)


def weekdays(first: date, last: date) -> list[date]:
    days, day = [], first
    while day <= last:
        if day.weekday() < 5:
            days.append(day)
        day += timedelta(days=1)
    return days


def session_bars(day: date, *, level: float = 25_000.0, wide: float = 1.0, updates: int = 12) -> list[tuple]:
    """A session's minute bars from the trading start to the US close: a walk of its own, drawn from its day."""
    start, end = kinds.bounds(WINDOWS[0], day)
    draws = random.Random(day.toordinal())
    drift = draws.choice((-1.0, 0.0, 1.0)) * level * 0.00001 * wide
    bars, price = [], level
    for minute in range(int((end - start) // 60)):
        after = price + drift + draws.gauss(0, level * 0.00012 * wide)
        bars.append((int(start) + minute * 60, price, max(price, after), min(price, after), after, updates))
        price = after
    return bars


class Reader:
    """An index's minute bars as the service asks for them."""

    def __init__(self):
        self.bars: dict[str, list[tuple]] = {}
        self.asked: list[tuple] = []

    def give(self, asset: dict, days: list[date], **more) -> None:
        held = self.bars.setdefault(asset["key"], [])
        for day in days:
            held.extend(session_bars(day, **more))
        held.sort()

    async def described(self, asset: dict) -> dict | None:
        bars = self.bars.get(asset["key"])
        if not bars:
            return None
        return {"description": f"{asset['key']} made up", "first_t": bars[0][0], "last_t": bars[-1][0]}

    async def minutes(self, asset: dict, start: float, end: float) -> list[tuple]:
        self.asked.append((asset["key"], start, end))
        return [bar for bar in self.bars.get(asset["key"], []) if start - start % 60 <= bar[0] < end]


class Journal:
    def __init__(self):
        self.box = None

    def lockbox(self):
        return self.box


class Backtests:
    """The runs' files as the service reads them."""

    def __init__(self):
        self.runs: dict[str, dict] = {}
        self.journal = Journal()
        self.hooks = []
        self.read: list[str] = []
        # Each rule's days on paper, as the Paper trading page lists them.
        self.on_paper: dict[str, list[dict]] = {}

    def on_finished(self, hook) -> None:
        self.hooks.append(hook)

    def days(self, run_id: str) -> list[dict]:
        self.read.append(run_id)
        if run_id not in self.runs:
            raise UnknownRun(run_id)
        return self.runs[run_id]["days"]

    def trades(self, run_id: str) -> list[dict]:
        return self.runs[run_id]["trades"]

    def settings_of(self, run_id: str) -> dict:
        return self.runs.get(run_id, {}).get("settings") or {}

    def paper(self, *, with_reports: bool = True) -> dict:
        assert with_reports is False
        return {"rules": {rule: {"days": days, "reference": None} for rule, days in self.on_paper.items()}, "live": None}


def run_of(days: list[date], results: dict[date, list[tuple[str, float]]]) -> dict:
    """A run that tested ``days``; each result is ``(HH:MM of New York it was bought at, its percent)``."""
    trades = []
    for day, bought in results.items():
        for clock_time, percent in bought:
            hour, minute = (int(part) for part in clock_time.split(":"))
            moment = datetime(day.year, day.month, day.day, hour, minute, tzinfo=kinds._zone(kinds.NEW_YORK))
            filled = moment.astimezone(timezone.utc)
            trades.append({
                "id": len(trades) + 1, "day": day.isoformat(), "performance_percent": percent, "profit_loss": percent * 10,
                "entry": {"filled_at": filled.strftime("%Y-%m-%dT%H:%M:%SZ")},
                "exit": {"filled_at": (filled + timedelta(minutes=20)).strftime("%Y-%m-%dT%H:%M:%SZ")},
            })
    return {"days": [{"day": day.isoformat(), "status": "tested"} for day in days], "trades": trades}


@pytest.fixture
def config_path(tmp_path):
    with open("tests/test_config.json") as source:
        config = json.load(source)
    for rule in config["trade"]["rules"]:
        if rule["rule_type"] == "allowed_indices":
            rule["rule_config"]["indice_ids"] = {"us100": "1909050"}
        if rule["rule_type"] == "market_hours":
            rule["rule_config"].update(timezone="America/New_York", trading_start_hour=2, trading_end_hour=16)
    config["trade"]["config"]["capital_feed"] = {"enabled": True}
    path = tmp_path / "etc" / "config.json"
    path.parent.mkdir(parents=True)
    path.write_text(json.dumps(config))
    return str(path)


def us_calendar() -> MarketCalendar:
    return MarketCalendar(by_day={
        HOLIDAY: MarketDay(HOLIDAY, CLOSED, None, "A day made up closed"),
        EARLY: MarketDay(EARLY, EARLY_CLOSE, "13:00", "A day made up short"),
    }, digest="made-up", until=None)


def releases() -> Calendar:
    return Calendar(by_day={CPI: [MacroEvent(CPI, "08:30", "CPI", "2026-10")]}, digest="made-up", until={})


class Clock:
    def __init__(self, now: float = NOW):
        self.now = now

    def __call__(self) -> float:
        return self.now


@pytest.fixture
def reader():
    found = Reader()
    # Dukascopy's history goes four weeks back, the feed's two.
    found.give(DUKASCOPY, weekdays(date(2026, 10, 12), date(2026, 11, 6)), level=25_010.0)
    found.give(CAPITAL, weekdays(date(2026, 10, 26), date(2026, 11, 6)))
    return found


@pytest.fixture
def backtests():
    return Backtests()


def make(tmp_path, config_path, reader, backtests=None, listed=None, clock=None, rules=None, positions=None,
         calendar=None) -> MarketDaysService:
    return MarketDaysService(
        root=str(tmp_path / "backtests"), config_path=config_path, reader=reader, backtests=backtests,
        configurations=(lambda: {"items": listed}) if listed is not None else None,
        rules=(lambda: rules) if rules is not None else None, positions=positions,
        clock=clock or Clock(), us_calendar=us_calendar, releases=calendar or releases,
    )


def filled(service: MarketDaysService) -> MarketDaysService:
    """Every session due computed."""
    while asyncio.run(service.catch_up()):
        pass
    return service


def kept(tmp_path, asset: dict) -> dict:
    with open(tmp_path / "backtests" / "market_days" / "features" / f"{asset['provider']}-{asset['key']}.json") as in_file:
        return json.load(in_file)


# ── the sessions kept ──


def test_the_sessions_due_are_computed_oldest_first_a_few_at_a_time(tmp_path, config_path, reader):
    service = make(tmp_path, config_path, reader)
    # The index the rules read first; its ten sessions, then ten of Dukascopy's twenty.
    assert asyncio.run(service.catch_up()) == 10
    assert list(kept(tmp_path, CAPITAL)["sessions"]) == [day.isoformat() for day in weekdays(date(2026, 10, 26), date(2026, 11, 6))]
    assert list(kept(tmp_path, DUKASCOPY)["sessions"])[0] == "2026-10-12" and len(kept(tmp_path, DUKASCOPY)["sessions"]) == 10
    assert asyncio.run(service.catch_up()) == 0
    assert len(kept(tmp_path, DUKASCOPY)["sessions"]) == 20
    entry = kept(tmp_path, CAPITAL)["sessions"]["2026-10-28"]
    assert entry["v"] == kinds.FEATURES_VERSION and entry["windows_digest"] == kinds.windows_digest(WINDOWS)
    assert set(entry["windows"]) == {"day", "before_us", "us"} and entry["us"] == "open"
    # A week New York is four hours behind UTC and Paris one ahead: the window is New York's 02:00, not Paris's 08:00.
    assert entry["windows"]["day"]["start"] == "2026-10-28T06:00:00Z" and entry["windows"]["day"]["minutes"] == 840
    assert kept(tmp_path, CAPITAL)["sessions"]["2026-11-04"]["windows"]["day"]["start"] == "2026-11-04T07:00:00Z"
    # Each session's gap is against the US close of the one before.
    assert entry["previous"] == {"close": kept(tmp_path, CAPITAL)["sessions"]["2026-10-27"]["close"]["price"], "session": "2026-10-27"}


def test_a_session_computed_again_is_the_same_and_nothing_is_written_for_it(tmp_path, config_path, reader):
    service = filled(make(tmp_path, config_path, reader))
    path = tmp_path / "backtests" / "market_days" / "features" / "capital-US100.json"
    before, written = path.read_bytes(), os.stat(path).st_mtime_ns
    asked = len(reader.asked)
    # Nothing is due: nothing is read nor written.
    assert asyncio.run(service.catch_up()) == 0
    assert len(reader.asked) == asked and os.stat(path).st_mtime_ns == written
    # Asked again for three days: taken out, made again from the same bars, the same entries.
    answer = asyncio.run(service.recompute("capital/US100", date(2026, 10, 28), date(2026, 10, 30)))
    assert answer == {"asset": "capital/US100", "sessions": 3}
    assert "2026-10-29" not in kept(tmp_path, CAPITAL)["sessions"]
    filled(service)
    assert path.read_bytes() == before
    # Another service on the same folder finds them all there.
    again = make(tmp_path, config_path, reader)
    assert asyncio.run(again.catch_up()) == 0 and path.read_bytes() == before


def test_a_file_that_cannot_be_read_is_said_and_never_written_over(tmp_path, config_path, reader):
    service = filled(make(tmp_path, config_path, reader))
    path = tmp_path / "backtests" / "market_days" / "features" / "capital-US100.json"
    path.write_text("{ not json")
    with pytest.raises(Unreadable):
        asyncio.run(service.catch_up())
    with pytest.raises(Unreadable):
        asyncio.run(service.overview())
    assert path.read_text() == "{ not json"


def test_a_us_holiday_and_an_early_close_are_kept_as_such(tmp_path, config_path, reader):
    filled(make(tmp_path, config_path, reader))
    sessions = kept(tmp_path, CAPITAL)["sessions"]
    assert sessions[HOLIDAY.isoformat()]["us"] == "closed" and sessions[HOLIDAY.isoformat()]["us_name"] == "A day made up closed"
    short = sessions[EARLY.isoformat()]
    assert short["us"] == "early_close" and short["us_name"] == "A day made up short"
    # 13:00 in New York: the windows end with it, and the next session's gap is against that close.
    assert short["windows"]["us"]["minutes"] == 210 and short["windows"]["day"]["end"] == "2026-11-05T18:00:00Z"
    assert short["close"]["at"] == "2026-11-05T18:00:00Z"
    assert sessions["2026-11-06"]["previous"]["session"] == EARLY.isoformat()


def test_the_feeds_first_session_is_set_against_another_indexs_close_and_ranges(tmp_path, config_path, reader):
    service = filled(make(tmp_path, config_path, reader))
    # Dukascopy was not computed yet when the feed's first session was: made again once its close is there.
    first = kept(tmp_path, CAPITAL)["sessions"]["2026-10-26"]
    assert first["previous"]["asset"] == "dukascopy/us100" and first["previous"]["session"] == "2026-10-23"
    assert first["windows"]["day"]["gap_percent"] is not None
    found = asyncio.run(service.overview())
    row = found["sessions"][0]
    assert (row["day"], row["status"], row["borrowed"]) == ("2026-10-26", "typed", True)
    # Ten of its own sessions later, nothing is borrowed any more... but it has only nine before its last.
    assert found["sessions"][-1]["borrowed"] is True
    alone = Reader()
    alone.give(CAPITAL, weekdays(date(2026, 10, 26), date(2026, 11, 6)))
    without = asyncio.run(filled(make(tmp_path / "alone", config_path, alone)).overview())
    assert [row["status"] for row in without["sessions"]][:5] == ["no_context"] * 5
    assert without["sessions"][5]["borrowed"] is False


def test_a_session_without_its_bars_is_tried_again_once_a_day(tmp_path, config_path):
    reader = Reader()
    days = weekdays(date(2026, 10, 26), date(2026, 11, 6))
    reader.give(DUKASCOPY, [day for day in days if day != date(2026, 11, 2)])
    clock = Clock()
    service = filled(make(tmp_path, config_path, reader, clock=clock))
    empty = kept(tmp_path, DUKASCOPY)["sessions"]["2026-11-02"]
    assert empty["windows"]["day"]["bars"] == 0 and empty["tried"] == "2026-11-07"
    asked = len(reader.asked)
    assert asyncio.run(service.catch_up()) == 0 and len(reader.asked) == asked
    # The day after, its file has been fetched.
    reader.give(DUKASCOPY, [date(2026, 11, 2)])
    clock.now += 86_400
    filled(service)
    found = kept(tmp_path, DUKASCOPY)["sessions"]["2026-11-02"]
    assert found["windows"]["day"]["bars"] == 840 and "tried" not in found


# ── what the page reads ──


def test_the_overview_lists_each_session_with_its_type_and_what_was_known_at_its_open(tmp_path, config_path, reader):
    service = filled(make(tmp_path, config_path, reader))
    found = asyncio.run(service.overview())
    assert found["asset"] == "capital/US100" and found["window"] == "day" and found["by"] == "shape"
    assert [window["name"] for window in found["windows"]] == ["day", "before_us", "us"]
    assert (found["market_timezone"], found["trading_timezone"]) == ("America/New_York", "Europe/Paris")
    assert [asset["ref"] for asset in found["assets"]] == ["capital/US100", "dukascopy/us100"]
    assert [asset["sessions"] for asset in found["assets"]] == [10, 20]
    assert (found["first"], found["last"], found["from"], found["to"]) == ("2026-10-26", "2026-11-06") * 2
    by_day = {row["day"]: row for row in found["sessions"]}
    assert len(by_day) == 10
    holiday, short, plain = by_day[HOLIDAY.isoformat()], by_day[EARLY.isoformat()], by_day["2026-10-29"]
    assert (holiday["status"], holiday["shape"], holiday["us_name"]) == ("closed", None, "A day made up closed")
    assert short["status"] == "typed" and short["us"] == "early_close"
    assert plain["status"] == "typed" and plain["shape"] in kinds.SHAPES and plain["size"] in kinds.SIZES
    assert plain["gap"] in kinds.GAPS and plain["before"] in kinds.SIZES and plain["weekday"] == "Thursday"
    assert by_day[CPI.isoformat()]["releases"] == ["CPI"] and plain["releases"] == []
    # No backtest is read: the sessions are there all the same.
    assert found["backtests"] is False and found["configurations"] == [] and found["matrix"]["rows"] == []
    assert found["frequencies"]["typed"] == 9
    # A period, another window, another index.
    week = asyncio.run(service.overview(first=date(2026, 11, 2), last=date(2026, 11, 6), window="us", asset="dukascopy/us100"))
    assert (week["from"], week["to"], week["window"], week["asset"]) == ("2026-11-02", "2026-11-06", "us", "dukascopy/us100")
    assert len(week["sessions"]) == 5
    with pytest.raises(AssetNotFound):
        asyncio.run(service.overview(asset="capital/GOLD"))
    with pytest.raises(InvalidRequest):
        asyncio.run(service.overview(by="mood"))
    with pytest.raises(InvalidRequest):
        asyncio.run(service.overview(first=date(2026, 11, 6), last=date(2026, 11, 2)))


def test_todays_session_is_shown_under_way_and_not_kept(tmp_path, config_path, reader):
    # Friday 6 November at 11:00 in New York: nine hours into its trading hours.
    clock = Clock(datetime(2026, 11, 6, 16, 0, tzinfo=timezone.utc).timestamp())
    service = filled(make(tmp_path, config_path, reader, clock=clock))
    assert "2026-11-06" not in kept(tmp_path, CAPITAL)["sessions"]
    found = asyncio.run(service.overview())
    today = found["sessions"][-1]
    assert (today["day"], today["status"], today["shape"]) == ("2026-11-06", "in_progress", None)
    assert today["range_percent"] is not None and today["relative_range"] is not None
    whole = asyncio.run(service.day(date(2026, 11, 6)))
    by_name = {window["name"]: window for window in whole["windows"]}
    assert by_name["day"]["features"]["partial"] is True and by_name["day"]["features"]["minutes"] == 540
    # Its US session is ninety minutes old.
    assert by_name["us"]["features"]["minutes"] == 90 and by_name["us"]["status"] == "in_progress"
    assert len(whole["bars"]) == 540 and whole["bars"][-1][0] < clock.now
    # Once it is over, it is computed and kept like the others.
    clock.now = NOW
    filled(service)
    assert kept(tmp_path, CAPITAL)["sessions"]["2026-11-06"]["windows"]["day"]["minutes"] == 840
    assert asyncio.run(service.overview())["sessions"][-1]["status"] == "typed"


def test_a_session_whole_its_windows_its_bars_and_its_neighbours(tmp_path, config_path, reader):
    service = filled(make(tmp_path, config_path, reader))
    found = asyncio.run(service.day(CPI))
    assert (found["day"], found["weekday"], found["us"], found["asset"]) == ("2026-11-04", "Wednesday", "open", "capital/US100")
    assert [window["name"] for window in found["windows"]] == ["day", "before_us", "us"]
    day, _, us = found["windows"]
    assert (day["start"], day["end"], us["start"]) == ("2026-11-04T07:00:00Z", "2026-11-04T21:00:00Z", "2026-11-04T14:30:00Z")
    assert found["us_open"] == "2026-11-04T14:30:00Z"
    assert day["status"] == "typed" and day["type"]["shape"] in kinds.SHAPES and day["type"]["rules"]
    assert day["context"]["median_range_percent"] > 0 and day["features"]["first_hour"]["share"] > 0
    # The minute bars of its trading hours, and the average price of each window, minute by minute.
    assert len(found["bars"]) == 840 and len(found["bars"][0]) == 5
    assert len(day["average"]) == 840 and len(us["average"]) == 390
    assert day["average"][-1][1] == day["features"]["average_price"]
    assert found["releases"] == [{"event": "CPI", "time_new_york": "08:30", "at": "2026-11-04T13:30:00Z"}]
    # The session before it was the made-up holiday: the index was quoted all the same, and its gap is against that price.
    assert found["previous"]["session"] == "2026-11-03"
    assert (found["earlier"], found["later"]) == ("2026-11-03", "2026-11-05")
    assert found["ranking"] == {"day": [], "before_us": [], "us": []} and found["lockbox"] is False
    assert asyncio.run(service.day(date(2026, 10, 26)))["earlier"] is None
    with pytest.raises(NoSuchSession):
        asyncio.run(service.day(date(2026, 11, 7)))


# ── the backtests ──

DAYS = weekdays(date(2026, 10, 26), date(2026, 11, 6))


def listed(*found: tuple[str, str, str, bool]) -> list[dict]:
    return [
        {"id": identifier, "name": name, "kind": "run", "nightly": {"on": nightly}, "indice": "us100", "distinct": [],
         "latest": {"id": run, "kind": "run", "from": DAYS[0].isoformat(), "to": DAYS[-1].isoformat(),
                    "stale": False, "headline": {"total_percent": 12.5}}}
        for identifier, name, run, nightly in found
    ]


def with_runs(backtests: Backtests) -> list[dict]:
    # One buys every morning and takes 1 % (2 % lost on the two Fridays); the other buys in the US session.
    backtests.runs["20261107-010101-aaaaaa"] = run_of(DAYS, {
        day: [("04:00", -2.0 if day.weekday() == 4 else 1.0)] for day in DAYS})
    backtests.runs["20261107-020202-bbbbbb"] = run_of(DAYS[:-1], {
        day: [("10:15", 3.0), ("11:00", -1.0)] for day in DAYS[:4]})
    backtests.runs["20261107-030303-cccccc"] = run_of(DAYS, {})
    return listed(("aaaaaaaaaaaa", "Mornings", "20261107-010101-aaaaaa", True),
                  ("bbbbbbbbbbbb", "US session", "20261107-020202-bbbbbb", True),
                  ("cccccccccccc", "Stood aside", "20261107-030303-cccccc", False),
                  ("dddddddddddd", "Gone", "20261107-040404-dddddd", False))


def test_each_configurations_result_is_read_in_the_window_shown(tmp_path, config_path, reader, backtests):
    service = filled(make(tmp_path, config_path, reader, backtests, with_runs(backtests)))
    found = asyncio.run(service.overview())
    # The configurations made again each evening are the page's own, unless others are asked for.
    assert found["backtests"] is True and found["picked"] == ["aaaaaaaaaaaa", "bbbbbbbbbbbb"]
    assert [candidate["id"] for candidate in found["configurations"]] == ["aaaaaaaaaaaa", "bbbbbbbbbbbb", "cccccccccccc", "dddddddddddd"]
    by_day = {row["day"]: row for row in found["sessions"]}
    monday = by_day["2026-10-26"]
    assert monday["results"]["aaaaaaaaaaaa"] == {"percent": 1.0, "trades": 1, "wins": 1, "partial": False}
    assert monday["results"]["bbbbbbbbbbbb"] == {"percent": 1.97, "trades": 2, "wins": 1, "partial": False}
    assert monday["best"] == {"configuration": "bbbbbbbbbbbb", "tied": False}
    # A day one of them bought nothing: nothing, which counts; the last day it did not test: no result.
    assert by_day["2026-11-02"]["results"]["bbbbbbbbbbbb"]["percent"] == 0.0
    assert set(by_day["2026-11-06"]["results"]) == {"aaaaaaaaaaaa"} and by_day["2026-11-06"]["best"] is None
    # Through the morning's window the US session's trades are not there, through the US session's the morning's.
    morning = {row["day"]: row for row in asyncio.run(service.overview(window="before_us"))["sessions"]}
    assert morning["2026-10-26"]["results"]["bbbbbbbbbbbb"]["trades"] == 0
    assert morning["2026-10-26"]["best"] == {"configuration": "aaaaaaaaaaaa", "tied": False}
    us = {row["day"]: row for row in asyncio.run(service.overview(window="us"))["sessions"]}
    assert us["2026-10-26"]["results"]["aaaaaaaaaaaa"]["trades"] == 0
    assert us["2026-10-26"]["results"]["bbbbbbbbbbbb"]["percent"] == 1.97
    # Those asked for, in the order asked; one whose run is gone has no result and no row of its own trouble.
    asked = asyncio.run(service.overview(configurations=["cccccccccccc", "dddddddddddd", "nobody"]))
    assert asked["picked"] == ["cccccccccccc", "dddddddddddd"]
    assert asked["sessions"][0]["results"] == {"cccccccccccc": {"percent": 0.0, "trades": 0, "wins": 0, "partial": False}}
    # A run's files are read once, whatever the window.
    assert backtests.read.count("20261107-010101-aaaaaa") == 1


def test_the_matrix_says_how_many_sessions_each_cell_holds_and_follows_the_filters(tmp_path, config_path, reader, backtests):
    service = filled(make(tmp_path, config_path, reader, backtests, with_runs(backtests)))
    found = asyncio.run(service.overview())
    table = found["matrix"]
    assert table["columns"] == list(kinds.SHAPES) and table["minimum"] == 5
    mornings, us = table["rows"]
    assert (mornings["configuration"], mornings["name"]) == ("aaaaaaaaaaaa", "Mornings")
    # Nine typed sessions (the holiday is not one); the other run tested eight of them.
    assert sum(cell["n"] for cell in mornings["cells"]) == mornings["n"] == 9
    assert sum(cell["n"] for cell in us["cells"]) == us["n"] == 8
    assert all(set(cell) >= {"n", "mean", "median", "up", "down", "few", "marked", "days"} for cell in mornings["cells"])
    counted = found["frequencies"]["shapes"]
    assert [cell["n"] for cell in mornings["cells"]] == [counted[shape] for shape in kinds.SHAPES]
    # By size, by gap, by the session before: the same sessions, other columns.
    assert asyncio.run(service.overview(by="size"))["matrix"]["columns"] == list(kinds.SIZES)
    assert asyncio.run(service.overview(by="gap"))["matrix"]["columns"] == list(kinds.GAPS)
    before = asyncio.run(service.overview(by="before"))
    assert before["matrix"]["columns"] == ["after_quiet", "after_normal", "after_expansion"]
    # The first typed session has none before it.
    assert before["matrix"]["rows"][0]["n"] == 8 and before["sessions"][0]["label"] is None
    # Only some types kept: the matrix holds those sessions alone, the calendar says which match.
    sizes = [row["size"] for row in found["sessions"] if row["status"] == "typed"]
    kept_size = max(set(sizes), key=sizes.count)
    narrowed = asyncio.run(service.overview(sizes=[kept_size]))
    assert narrowed["matrix"]["rows"][0]["n"] == sizes.count(kept_size)
    assert [row["matches"] for row in narrowed["sessions"]] == [
        row["status"] == "typed" and row["size"] == kept_size for row in found["sessions"]]
    # A period: its sessions alone.
    week = asyncio.run(service.overview(first=date(2026, 11, 2), last=date(2026, 11, 6)))
    assert week["matrix"]["rows"][0]["n"] == 4


def test_the_lock_boxs_days_show_their_type_and_never_a_result(tmp_path, config_path, reader, backtests):
    service = filled(make(tmp_path, config_path, reader, backtests, with_runs(backtests)))
    backtests.journal.box = {"from": date(2026, 11, 4), "to": None}
    found = asyncio.run(service.overview())
    by_day = {row["day"]: row for row in found["sessions"]}
    assert found["lockbox"] == {"from": "2026-11-04", "to": None}
    assert by_day["2026-11-04"]["lockbox"] and by_day["2026-11-04"]["results"] == {} and by_day["2026-11-04"]["shape"]
    assert not by_day["2026-11-02"]["lockbox"] and by_day["2026-11-02"]["results"]
    # Six typed sessions before it (the holiday is not one).
    assert found["matrix"]["rows"][0]["n"] == 6
    whole = asyncio.run(service.day(date(2026, 11, 4)))
    assert whole["lockbox"] is True and whole["ranking"] == {"day": [], "before_us": [], "us": []}


def test_a_days_ranking_names_each_configurations_run_and_those_that_did_not_test_it(tmp_path, config_path, reader, backtests):
    service = filled(make(tmp_path, config_path, reader, backtests, with_runs(backtests)))
    found = asyncio.run(service.day(date(2026, 10, 30)))
    ranked = found["ranking"]["day"]
    assert [(entry["configuration"], entry["percent"], entry["rank"]) for entry in ranked] == [
        ("bbbbbbbbbbbb", 0.0, 1), ("aaaaaaaaaaaa", -2.0, 2)]
    assert ranked[0]["best"] and ranked[1]["worst"]
    assert ranked[1]["run"] == "20261107-010101-aaaaaa" and ranked[1]["run_day"] == "2026-10-30"
    assert set(ranked[1]) >= {"name", "trades", "wins", "profit_loss", "drawdown", "worst_within", "partial", "stale"}
    assert "trade_ids" not in ranked[1]
    assert found["ranking"]["us"][0]["configuration"] in ("aaaaaaaaaaaa", "bbbbbbbbbbbb") and found["untested"] == []
    # Every configuration: the one that stood aside too; the one whose run is gone is said not to have tested it.
    every = asyncio.run(service.day(date(2026, 10, 30), every=True))
    # Two at nothing: one rank, in the order of their names.
    assert [entry["configuration"] for entry in every["ranking"]["day"]] == ["cccccccccccc", "bbbbbbbbbbbb", "aaaaaaaaaaaa"]
    assert every["ranking"]["day"][0]["tied"] and not every["ranking"]["day"][0]["best"]
    assert [entry["configuration"] for entry in every["untested"]] == ["dddddddddddd"]
    # The last day: one run did not go that far.
    last = asyncio.run(service.day(date(2026, 11, 6)))
    assert [entry["configuration"] for entry in last["untested"]] == ["bbbbbbbbbbbb"]


def test_a_run_that_ended_is_read_at_the_next_look(tmp_path, config_path, reader, backtests):
    found = with_runs(backtests)
    service = filled(make(tmp_path, config_path, reader, backtests, found))
    assert asyncio.run(service.overview())["picked"] == ["aaaaaaaaaaaa", "bbbbbbbbbbbb"]
    found[2]["nightly"]["on"] = True
    # Listed a moment ago: not read again yet.
    assert asyncio.run(service.overview())["picked"] == ["aaaaaaaaaaaa", "bbbbbbbbbbbb"]
    backtests.hooks[0]("20261107-030303-cccccc", "done", {})
    assert asyncio.run(service.overview())["picked"] == ["aaaaaaaaaaaa", "bbbbbbbbbbbb", "cccccccccccc"]


# ── a live rule's own rows ──

RULE = "f13986be5e9b"
REAL_ROW, PAPER_ROW = f"real-{RULE}", f"paper-{RULE}"
# Live from 08:00 in New York on Tuesday 27 October: that day's US session is the first window that began after it.
LIVE_RULE = {"id": RULE, "name": "Kernel VWAP", "mode": "live", "mode_changed_at": "2026-10-27T12:00:00Z", "indice": "us100"}


def new_york(day: date, clock_time: str) -> datetime:
    hour, minute = (int(part) for part in clock_time.split(":"))
    return datetime(day.year, day.month, day.day, hour, minute, tzinfo=kinds._zone(kinds.NEW_YORK)).astimezone(timezone.utc)


def position(identifier: str, day: date, clock_time: str, percent: float | None, *, status: str = "Closed", worst=None) -> dict:
    opened = new_york(day, clock_time)
    return {"rule_id": RULE, "position_id": identifier, "action": "long", "position_status": status,
            "execution_time_open": opened, "execution_time_close": opened + timedelta(minutes=20) if status == "Closed" else None,
            "position_total_performance_percent": percent, "position_profit_loss": None if percent is None else percent * 3,
            "position_min_performance_percent": worst}


class Positions:
    """The positions opened from a rule's signals, as the admin's query gives them."""

    def __init__(self, rows: list[dict], down: bool = False):
        self.rows, self.down, self.asked = rows, down, []

    async def __call__(self, rule_ids, start, end) -> list[dict]:
        self.asked.append((tuple(rule_ids), start, end))
        if self.down:
            raise DatabaseUnavailable("down")
        return [row for row in self.rows if row["rule_id"] in rule_ids and start <= row["execution_time_open"] < end]


def live_rule(backtests: Backtests) -> Positions:
    """Real trades of four sessions, one position still open, and three days on paper (one before it was live)."""
    backtests.runs["paper-1026"] = run_of([date(2026, 10, 26)], {date(2026, 10, 26): [("04:00", 9.0)]})
    backtests.runs["paper-1028"] = run_of([date(2026, 10, 28)], {date(2026, 10, 28): [("04:00", 1.5)]})
    backtests.on_paper[RULE] = [
        {"day": "2026-10-29", "run_id": None, "state": "no_entry", "day_percent": 0.0, "trades": 0, "stale": None},
        {"day": "2026-10-28", "run_id": "paper-1028", "state": "done", "day_percent": 1.5, "trades": 1, "stale": True},
        {"day": "2026-10-26", "run_id": "paper-1026", "state": "done", "day_percent": 9.0, "trades": 1, "stale": False},
    ]
    return Positions([
        position("p1", date(2026, 10, 27), "10:00", 2.0),
        position("p2", date(2026, 10, 28), "04:00", 1.0, worst=-0.8),
        position("p3", date(2026, 10, 28), "11:00", -0.5, worst=-1.2),
        position("p4", date(2026, 10, 30), "05:00", None, status="Open"),
    ])


def test_a_live_rule_has_a_real_and_a_paper_row_from_the_first_window_it_was_live_in(tmp_path, config_path, reader, backtests):
    positions = live_rule(backtests)
    service = filled(make(tmp_path, config_path, reader, backtests, with_runs(backtests),
                          rules=[LIVE_RULE, {"id": "0123456789ab", "name": "In shadow", "mode": "shadow"}], positions=positions))
    found = asyncio.run(service.overview())
    assert [(row["id"], row["kind"], row["rule"], row["name"]) for row in found["rules"]] == [
        (REAL_ROW, "real", RULE, "Kernel VWAP, real trades"), (PAPER_ROW, "paper", RULE, "Kernel VWAP, on paper")]
    assert found["rules"][0]["from"] == "2026-10-27T12:00:00Z" and "since" not in found["rules"][0]
    # A day on paper made with older code is said on its row; the picker lists the configurations alone.
    assert found["rules"][1]["stale"] is True and found["rules"][0]["stale"] is False
    assert found["picked"] == ["aaaaaaaaaaaa", "bbbbbbbbbbbb"] and found["real"] is True
    assert [row["configuration"] for row in found["matrix"]["rows"]] == [REAL_ROW, PAPER_ROW, "aaaaaaaaaaaa", "bbbbbbbbbbbb"]
    by_day = {row["day"]: row for row in found["sessions"]}
    # Before it was live, and the day it went live after the trading hours had begun: no result through that window.
    assert REAL_ROW not in by_day["2026-10-26"]["results"] and PAPER_ROW not in by_day["2026-10-26"]["results"]
    assert REAL_ROW not in by_day["2026-10-27"]["results"]
    # Its trades by the window they were bought in, compounded in the order they closed.
    assert by_day["2026-10-28"]["results"][REAL_ROW] == {"percent": compounded([1.0, -0.5]), "trades": 2, "wins": 1, "partial": False}
    assert by_day["2026-10-28"]["results"][PAPER_ROW] == {"percent": 1.5, "trades": 1, "wins": 1, "partial": False}
    # A session it was live and bought nothing: nothing, which counts; on paper, a day without an entry signal too.
    assert by_day["2026-10-29"]["results"][REAL_ROW] == {"percent": 0.0, "trades": 0, "wins": 0, "partial": False}
    assert by_day["2026-10-29"]["results"][PAPER_ROW]["trades"] == 0
    # A position still open: its session waits; no day on paper yet: no result either.
    assert REAL_ROW not in by_day["2026-10-30"]["results"] and PAPER_ROW not in by_day["2026-10-30"]["results"]
    assert by_day["2026-11-02"]["results"][REAL_ROW]["trades"] == 0
    # The day's best is among the picked configurations: a rule read twice more is not ranked against itself.
    assert by_day["2026-10-28"]["best"] == {"configuration": "bbbbbbbbbbbb", "tied": False}
    real = found["matrix"]["rows"][0]
    assert real["n"] == sum(cell["n"] for cell in real["cells"]) and real["n"] >= 5
    # Through the US session: the day it went live counts, and the session with a position bought before it too.
    us = {row["day"]: row for row in asyncio.run(service.overview(window="us"))["sessions"]}
    assert us["2026-10-27"]["results"][REAL_ROW] == {"percent": 2.0, "trades": 1, "wins": 1, "partial": False}
    assert us["2026-10-28"]["results"][REAL_ROW]["percent"] == -0.5
    assert us["2026-10-30"]["results"][REAL_ROW]["trades"] == 0
    # Asked once for all the windows, from the first one it was live in to the last one over.
    assert len(positions.asked) == 1 and positions.asked[0][0] == (RULE,)
    assert positions.asked[0][1] == new_york(date(2026, 10, 27), "09:30") and positions.asked[0][2] == new_york(date(2026, 11, 6), "16:00")


def test_a_days_ranking_holds_the_rules_real_trades_and_its_day_on_paper(tmp_path, config_path, reader, backtests):
    service = filled(make(tmp_path, config_path, reader, backtests, with_runs(backtests), rules=[LIVE_RULE],
                          positions=live_rule(backtests)))
    found = asyncio.run(service.day(date(2026, 10, 28)))
    ranked = {entry["configuration"]: entry for entry in found["ranking"]["day"]}
    assert set(ranked) == {REAL_ROW, PAPER_ROW, "aaaaaaaaaaaa", "bbbbbbbbbbbb"}
    assert (ranked[REAL_ROW]["kind"], ranked[REAL_ROW]["rule"], ranked[REAL_ROW]["run"], ranked[REAL_ROW]["run_day"]) == (
        "real", RULE, None, "2026-10-28")
    assert ranked[REAL_ROW]["worst_within"] == -1.2 and ranked[REAL_ROW]["profit_loss"] == 1.5 and ranked[REAL_ROW]["stale"] is False
    assert (ranked[PAPER_ROW]["kind"], ranked[PAPER_ROW]["run"], ranked[PAPER_ROW]["stale"]) == ("paper", "paper-1028", True)
    assert "kind" not in ranked["aaaaaaaaaaaa"]
    # A session before it was live: its rows say nothing, not that they did not test it.
    before = asyncio.run(service.day(date(2026, 10, 26)))
    assert {entry["configuration"] for entry in before["ranking"]["day"]} == {"aaaaaaaaaaaa", "bbbbbbbbbbbb"}
    assert before["untested"] == []
    # Left out when asked: the page's switch.
    without = asyncio.run(service.day(date(2026, 10, 28), real=False))
    assert {entry["configuration"] for entry in without["ranking"]["day"]} == {"aaaaaaaaaaaa", "bbbbbbbbbbbb"} and without["real"] is False
    hidden = asyncio.run(service.overview(real=False))
    # Still named, for the switch that brings them back; in no result and no row.
    assert [row["id"] for row in hidden["rules"]] == [REAL_ROW, PAPER_ROW] and hidden["real"] is False
    assert all(REAL_ROW not in row["results"] and PAPER_ROW not in row["results"] for row in hidden["sessions"])
    assert [row["configuration"] for row in hidden["matrix"]["rows"]] == ["aaaaaaaaaaaa", "bbbbbbbbbbbb"]


def test_a_rule_that_is_not_live_has_no_row_and_the_database_away_leaves_the_real_row_empty(tmp_path, config_path, reader, backtests):
    listed_runs = with_runs(backtests)
    shadow = filled(make(tmp_path, config_path, reader, backtests, listed_runs,
                         rules=[{**LIVE_RULE, "mode": "shadow"}], positions=live_rule(backtests)))
    assert asyncio.run(shadow.overview())["rules"] == []
    away = filled(make(tmp_path, config_path, reader, backtests, listed_runs, rules=[LIVE_RULE],
                       positions=Positions([], down=True)))
    found = asyncio.run(away.overview())
    assert [row["id"] for row in found["rules"]] == [REAL_ROW, PAPER_ROW]
    assert found["matrix"]["rows"][0]["n"] == 0 and found["matrix"]["rows"][1]["n"] >= 1
    # Without the positions' query (no database at all): the paper row alone.
    alone = filled(make(tmp_path, config_path, reader, backtests, listed_runs, rules=[LIVE_RULE]))
    assert [row["id"] for row in asyncio.run(alone.overview())["rules"]] == [PAPER_ROW]


def test_the_lock_box_hides_a_rules_own_results_too(tmp_path, config_path, reader, backtests):
    service = filled(make(tmp_path, config_path, reader, backtests, with_runs(backtests), rules=[LIVE_RULE],
                          positions=live_rule(backtests)))
    backtests.journal.box = {"from": date(2026, 10, 28), "to": None}
    found = asyncio.run(service.overview())
    assert {row["day"]: row for row in found["sessions"]}["2026-10-28"]["results"] == {}


# ── its settings ──


# ── the types a backtest is handed ──


def test_a_backtest_is_handed_each_sessions_type_as_the_page_gives_it(tmp_path, config_path, reader):
    service = filled(make(tmp_path, config_path, reader))
    shown = {row["day"]: row for row in asyncio.run(service.overview())["sessions"]}

    handed = asyncio.run(service.kinds_between(date(2026, 10, 12), date(2026, 11, 6)))

    assert (handed["version"], handed["asset"], handed["window"]) == (1, "capital/US100", "day")
    assert handed["thresholds"] == service.typing_digest() and len(handed["thresholds"]) == 12
    days = handed["days"]
    # The index the rules read, where it has the session: exactly what the page shows of it.
    for day, row in shown.items():
        assert days[day]["asset"] == "capital/US100" and days[day]["status"] == row["status"]
        assert (days[day]["shape"], days[day]["size"]) == (row["shape"], row["size"])
        assert days[day]["gap"] == (row["gap"] if row["status"] == "typed" else None)
    assert days["2026-10-29"]["shape"] in kinds.SHAPES and days["2026-10-29"]["session"] == "2026-10-29"
    # A US holiday is a session without a type, said so: its day is in no group.
    assert (days[HOLIDAY.isoformat()]["status"], days[HOLIDAY.isoformat()]["shape"]) == ("closed", None)
    # Before the feed's first session, the other index's: its first five have nothing to be set against.
    assert days["2026-10-23"]["asset"] == "dukascopy/us100" and days["2026-10-23"]["status"] == "typed"
    assert (days["2026-10-12"]["status"], days["2026-10-12"]["shape"], days["2026-10-12"]["gap"]) == ("no_context", None, None)
    # Only the days asked for, each a weekday.
    assert sorted(days) == [day.isoformat() for day in weekdays(date(2026, 10, 12), date(2026, 11, 6))]
    week = asyncio.run(service.kinds_between(date(2026, 11, 2), date(2026, 11, 4)))
    assert sorted(week["days"]) == ["2026-11-02", "2026-11-03", "2026-11-04"]


def test_a_session_the_feed_could_not_type_takes_the_other_indexs_type(tmp_path, config_path):
    reader = Reader()
    days = weekdays(date(2026, 10, 12), date(2026, 11, 6))
    reader.give(DUKASCOPY, days, level=25_010.0)
    # The feed was down on 29 October: no bar of its own that day.
    reader.give(CAPITAL, [day for day in weekdays(date(2026, 10, 26), date(2026, 11, 6)) if day != date(2026, 10, 29)])
    service = filled(make(tmp_path, config_path, reader))

    handed = asyncio.run(service.kinds_between(date(2026, 10, 28), date(2026, 10, 30)))["days"]

    assert (handed["2026-10-28"]["asset"], handed["2026-10-30"]["asset"]) == ("capital/US100", "capital/US100")
    assert handed["2026-10-29"]["asset"] == "dukascopy/us100" and handed["2026-10-29"]["shape"] in kinds.SHAPES


def test_a_session_under_way_or_not_computed_yet_is_not_handed(tmp_path, config_path, reader):
    # Friday 6 November at 11:00 in New York: nine hours into its trading hours.
    clock = Clock(datetime(2026, 11, 6, 16, 0, tzinfo=timezone.utc).timestamp())
    service = filled(make(tmp_path, config_path, reader, clock=clock))

    handed = asyncio.run(service.kinds_between(date(2026, 11, 5), date(2026, 11, 9)))

    assert sorted(handed["days"]) == ["2026-11-05"]


def test_thresholds_changed_since_are_told_by_their_digest(tmp_path, config_path, reader):
    service = filled(make(tmp_path, config_path, reader))
    before = asyncio.run(service.kinds_between(date(2026, 10, 26), date(2026, 11, 6)))

    service.save_settings({"revision": 0, "thresholds": {"quiet_below": 0.1, "expansion_above": 5.0}})
    after = asyncio.run(service.kinds_between(date(2026, 10, 26), date(2026, 11, 6)))

    assert after["thresholds"] == service.typing_digest() != before["thresholds"]
    assert {day["size"] for day in after["days"].values() if day["status"] == "typed"} == {"normal"}


def test_no_index_that_can_be_read_hands_nothing(tmp_path, config_path, reader):
    service = filled(make(tmp_path, config_path, reader))
    for name in ("capital-US100.json", "dukascopy-us100.json"):
        (tmp_path / "backtests" / "market_days" / "features" / name).write_text("{ not json")

    assert asyncio.run(service.kinds_between(date(2026, 10, 26), date(2026, 11, 6))) is None


# ── after 30 and 60 minutes ──

FRIDAY_11 = datetime(2026, 11, 6, 16, 0, tzinfo=timezone.utc).timestamp()   # Friday 6 November, 11:00 in New York


def test_each_session_says_what_it_looked_like_after_its_first_hour_today_included(tmp_path, config_path, reader):
    service = filled(make(tmp_path, config_path, reader, clock=Clock(FRIDAY_11)))

    found = asyncio.run(service.overview())

    by_day = {row["day"]: row for row in found["sessions"]}
    today = by_day["2026-11-06"]
    # Under way: no type yet, and what it looked like after its first hour.
    assert today["status"] == "in_progress" and today["shape"] is None
    assert today["look"]["minutes"] == 60 and today["look"]["shape"] in kinds.SHAPES and today["look"]["size"] in kinds.SIZES
    # A finished session keeps its look beside its type; a closed day has none.
    assert by_day["2026-10-29"]["look"]["minutes"] == 60
    assert by_day[HOLIDAY.isoformat()]["look"] is None
    assert found["early_cut"] == 60
    assert found["views"] == ["shape", "size", "gap", "before", "early_size", "early_shape", "release", "release_kind"]
    # Half an hour into the US session, its look is the one after 30 minutes.
    half = Clock(datetime(2026, 11, 6, 15, 5, tzinfo=timezone.utc).timestamp())
    us = asyncio.run(filled(make(tmp_path / "half", config_path, reader, clock=half)).overview(window="us"))
    assert {row["day"]: row for row in us["sessions"]}["2026-11-06"]["look"]["minutes"] == 30


def test_a_look_after_an_hour_is_set_against_what_was_bought_after_it_alone(tmp_path, config_path, reader, backtests):
    service = filled(make(tmp_path, config_path, reader, backtests, with_runs(backtests)))

    found = asyncio.run(service.overview(window="us", by="early_size"))

    assert found["matrix"]["columns"] == ["looked_quiet", "looked_normal", "looked_expansion"]
    labelled = [row for row in found["sessions"] if row["label"]]
    assert labelled and all(row["label"] in found["matrix"]["columns"] for row in labelled)
    # "US session" buys 45 and 90 minutes into the US session (+3 % then -1 %) on its first four days: once the
    # first hour is known, only the second is still to be bought.
    row = next(row for row in found["matrix"]["rows"] if row["configuration"] == "bbbbbbbbbbbb")
    tested = [each["day"] for each in labelled if "bbbbbbbbbbbb" in each["results"]]
    expected = [-1.0 if day in {each.isoformat() for each in DAYS[:4]} else 0.0 for day in tested]
    assert row["n"] == len(tested) > 0 and row["mean"] == round(sum(expected) / len(expected), 3)
    # The same sessions by their type count both trades.
    whole = asyncio.run(service.overview(window="us"))
    assert {each["day"]: each for each in whole["sessions"]}["2026-10-26"]["results"]["bbbbbbbbbbbb"]["percent"] == 1.97
    by_shape = asyncio.run(service.overview(window="us", by="early_shape"))
    assert by_shape["matrix"]["columns"] == [f"looked_{shape}" for shape in kinds.SHAPES]
    assert {row["label"] for row in by_shape["sessions"] if row["label"]} <= set(by_shape["matrix"]["columns"])


def test_how_the_sessions_that_looked_so_ended_is_counted_on_the_longer_history(tmp_path, config_path, reader, backtests):
    service = filled(make(tmp_path, config_path, reader, backtests, with_runs(backtests)))

    found = asyncio.run(service.alike(date(2026, 11, 4)))

    assert (found["day"], found["asset"], found["window"], found["status"]) == ("2026-11-04", "capital/US100", "day", "typed")
    # The feed's own sessions and, before its first, Dukascopy's that have a type: said borrowed.
    assert found["reference"] == {"sessions": 14, "borrowed": 5, "first": "2026-10-12"}
    assert [look["minutes"] for look in found["early"]] == [30, 60]
    hour = found["early"][1]
    assert hour["look"]["shape"] in kinds.SHAPES and hour["look"]["size"] in kinds.SIZES
    assert hour["final"]["shape"] in kinds.SHAPES and hour["borrowed"] > 0
    for dimension, endings in hour["endings"].items():
        assert endings["looked"] == hour["look"][dimension]
        assert sum(endings["ended"].values()) == endings["sessions"] <= hour["sessions"]
    # A dozen sessions say nothing of what a look is worth, and that is what is said.
    assert {skill["verdict"] for skill in hour["skill"].values()} == {"too_few"}
    # Through another window, its own looks.
    us = asyncio.run(service.alike(date(2026, 11, 4), window="us"))
    assert us["window"] == "us" and us["early"][0]["look"] != found["early"][0]["look"]
    with pytest.raises(NoSuchSession):
        asyncio.run(service.alike(date(2026, 11, 7)))
    # A day the feed has no session of is not its own, whatever the other index holds.
    with pytest.raises(NoSuchSession):
        asyncio.run(service.alike(date(2026, 10, 15)))


# ── the sessions that look alike ──


def test_the_sessions_like_one_come_with_their_type_and_each_rows_result(tmp_path, config_path, reader, backtests):
    service = filled(make(tmp_path, config_path, reader, backtests, with_runs(backtests)))

    found = asyncio.run(service.alike(date(2026, 11, 4)))

    whole, start = found["twins"]["whole"], found["twins"]["start"]
    assert (whole["way"], whole["minutes"], whole["known"], whole["enough"]) == ("whole", None, True, True)
    assert (start["way"], start["minutes"], start["known"]) == ("start", 60, True)
    assert whole["compared"] == 13 and found["most"] == 5
    assert [row["id"] for row in found["rows"]] == ["aaaaaaaaaaaa", "bbbbbbbbbbbb"]
    for way in (whole, start):
        assert len(way["twins"]) <= 5 and "2026-11-04" not in [twin["day"] for twin in way["twins"]]
        assert [twin["distance"] for twin in way["twins"]] == sorted(twin["distance"] for twin in way["twins"])
        assert way["nearest"] is not None and way["nearest"]["distance"] <= (way["twins"] or [way["nearest"]])[0]["distance"]
        for twin in way["twins"]:
            assert twin["closeness"] in ("very_alike", "alike", "loosely_alike") and twin["shape"] in kinds.SHAPES
            # Another index's session before the feed's first is said so, and no run tested it.
            assert twin["borrowed"] is (twin["day"] < "2026-10-26")
            assert twin["asset"] == ("dukascopy/us100" if twin["borrowed"] else None)
            assert set(twin["results"]) <= {"aaaaaaaaaaaa", "bbbbbbbbbbbb"} and (not twin["borrowed"] or twin["results"] == {})
        # A mean only of all five: fewer are named one by one, never averaged.
        for row, mean in way["means"].items():
            assert mean["n"] == sum(row in twin["results"] for twin in way["twins"])
            assert (mean["mean"] is None) is (mean["n"] < 5)
    # "Mornings" buys two hours in: its trade counts by how the session started too.
    own = [twin for twin in start["twins"] if "aaaaaaaaaaaa" in twin["results"]]
    assert all(twin["results"]["aaaaaaaaaaaa"]["trades"] == 1 for twin in own)
    # "US session" is bought in the US session: through the morning's window it stood aside on every twin.
    morning = asyncio.run(service.alike(date(2026, 11, 4), window="before_us"))
    assert all(twin["results"].get("bbbbbbbbbbbb", {"trades": 0})["trades"] == 0 for twin in morning["twins"]["whole"]["twins"])


def test_a_twin_in_the_lock_box_shows_no_result_and_a_session_under_way_is_compared_by_how_it_started(
        tmp_path, config_path, reader, backtests):
    backtests.journal.box = {"from": date(2026, 10, 26), "to": date(2026, 11, 20)}
    service = filled(make(tmp_path, config_path, reader, backtests, with_runs(backtests), clock=Clock(FRIDAY_11)))

    today = asyncio.run(service.alike(date(2026, 11, 6)))

    # No type yet: nothing to compare as a whole; by how it started, the typed sessions it began like.
    assert today["status"] == "in_progress" and today["lockbox"] is True
    assert today["twins"]["whole"]["known"] is False and today["twins"]["whole"]["twins"] == []
    start = today["twins"]["start"]
    assert start["known"] is True and start["minutes"] == 60 and start["compared"] == 13
    assert all(twin["lockbox"] is (twin["day"] >= "2026-10-26") for twin in start["twins"])
    assert all(twin["results"] == {} for twin in start["twins"])
    assert [look["minutes"] for look in today["early"]] == [30, 60] and today["early"][1]["final"] is None


def test_the_twins_scales_are_kept_until_a_session_is_computed(tmp_path, config_path, reader, monkeypatch):
    from src.admin import market_day_twins

    made = []
    prepared = market_day_twins.prepared
    monkeypatch.setattr(market_day_twins, "prepared", lambda *given: made.append(given[1]) or prepared(*given))
    clock = Clock()
    service = filled(make(tmp_path, config_path, reader, clock=clock))

    asyncio.run(service.alike(date(2026, 11, 4)))
    asyncio.run(service.alike(date(2026, 11, 5)))
    clock.now += 600
    asyncio.run(service.alike(date(2026, 11, 2)))

    # All pairs are measured once a way, whatever the session asked and the minute it is asked at.
    assert made == ["whole", "start"]


# ── with and without a release ──


def known_releases() -> Calendar:
    """FOMC, CPI, NFP and PCE kept since 2024; JOLTS only from 2 November 2026."""
    fomc, jolts = date(2026, 10, 28), date(2026, 11, 2)
    majors = {kind: date(2024, 1, 5) for kind in ("FOMC", "CPI", "NFP", "PCE")}
    return Calendar(
        by_day={CPI: [MacroEvent(CPI, "08:30", "CPI", "2026-10")], fomc: [MacroEvent(fomc, "14:00", "FOMC", "")],
                jolts: [MacroEvent(jolts, "10:00", "JOLTS", "2026-09")]},
        digest="made-up", until={**{kind: date(2027, 12, 3) for kind in majors}, "JOLTS": date(2026, 12, 1)},
        since={**majors, "JOLTS": jolts},
    )


def test_a_session_is_with_a_release_without_or_not_known_and_says_where_it_fell(tmp_path, config_path, reader):
    service = filled(make(tmp_path, config_path, reader, calendar=known_releases))

    found = asyncio.run(service.overview())

    by_day = {row["day"]: row for row in found["sessions"]}
    assert (found["releases"], found["release_kinds"]) == ("all", ["FOMC", "CPI", "NFP", "PCE"])
    assert found["release_kinds_known"] == ["FOMC", "CPI", "NFP", "PCE", "PPI", "RETAIL", "GDP", "JOLTS"]
    assert by_day[CPI.isoformat()]["release"] == "with" and by_day["2026-10-28"]["release"] == "with"
    # JOLTS is not among the kinds chosen: its day is without one of them, and still names it.
    assert by_day["2026-11-02"]["release"] == "without" and by_day["2026-11-02"]["releases"] == ["JOLTS"]
    assert sum(row["release"] == "without" for row in found["sessions"]) == 8
    # 08:30 in New York is inside the trading hours and the morning, before the US session; 14:00 after the morning.
    assert by_day[CPI.isoformat()]["release_places"] == {"CPI": "inside"}
    morning = {row["day"]: row for row in asyncio.run(service.overview(window="before_us"))["sessions"]}
    us = {row["day"]: row for row in asyncio.run(service.overview(window="us"))["sessions"]}
    assert (morning[CPI.isoformat()]["release_places"], us[CPI.isoformat()]["release_places"]) == ({"CPI": "inside"}, {"CPI": "before"})
    assert (morning["2026-10-28"]["release_places"], us["2026-10-28"]["release_places"]) == ({"FOMC": "after"}, {"FOMC": "inside"})
    # Before a kind was kept in the calendar, a session is not known to be without it.
    jolts = {row["day"]: row for row in asyncio.run(service.overview(release_kinds=["JOLTS"]))["sessions"]}
    assert jolts["2026-11-02"]["release"] == "with" and jolts["2026-10-30"]["release"] is None
    assert jolts["2026-11-04"]["release"] == "without"
    with pytest.raises(InvalidRequest):
        asyncio.run(service.overview(release_kinds=["EARNINGS"]))
    with pytest.raises(InvalidRequest):
        asyncio.run(service.overview(releases="perhaps"))


def test_a_calendar_that_says_nothing_of_when_it_starts_knows_no_session_without_a_release(tmp_path, config_path, reader):
    found = asyncio.run(filled(make(tmp_path, config_path, reader)).overview())
    by_day = {row["day"]: row for row in found["sessions"]}
    assert by_day[CPI.isoformat()]["release"] == "with"
    assert {row["release"] for row in found["sessions"] if row["day"] != CPI.isoformat()} == {None}


def test_the_table_is_read_with_and_without_a_release_and_narrowed_by_them(tmp_path, config_path, reader, backtests):
    service = filled(make(tmp_path, config_path, reader, backtests, with_runs(backtests), calendar=known_releases))

    by_release = asyncio.run(service.overview(by="release"))

    assert by_release["matrix"]["columns"] == ["with_release", "without_release"]
    mornings = by_release["matrix"]["rows"][0]
    cells = {cell["column"]: cell for cell in mornings["cells"]}
    # Nine typed sessions (the tenth is a US holiday): the FOMC's and the CPI's, and seven known to be without.
    assert (cells["with_release"]["n"], cells["without_release"]["n"], mornings["n"]) == (2, 7, 9)
    assert sorted(cells["with_release"]["days"]) == ["2026-10-28", "2026-11-04"]
    assert cells["with_release"]["few"] is True
    labels = {row["day"]: row["label"] for row in by_release["sessions"]}
    assert labels["2026-11-04"] == "with_release" and labels["2026-10-27"] == "without_release"
    # By the release: none, then each kind chosen, in the calendar's order.
    by_kind = asyncio.run(service.overview(by="release_kind"))
    assert by_kind["matrix"]["columns"] == ["no_release", "FOMC", "CPI", "NFP", "PCE"]
    kinds_cells = {cell["column"]: cell["n"] for cell in by_kind["matrix"]["rows"][0]["cells"]}
    assert kinds_cells == {"no_release": 7, "FOMC": 1, "CPI": 1, "NFP": 0, "PCE": 0}
    chosen = asyncio.run(service.overview(by="release_kind", release_kinds=["JOLTS", "CPI"]))
    assert chosen["matrix"]["columns"] == ["no_release", "CPI", "JOLTS"] and chosen["release_kinds"] == ["CPI", "JOLTS"]
    # Sessions before JOLTS was kept are in no column: not known to be without it.
    assert {cell["column"]: cell["n"] for cell in chosen["matrix"]["rows"][0]["cells"]} == {"no_release": 2, "CPI": 1, "JOLTS": 1}
    # The filter narrows the table and dims the calendar, like the types' filters.
    with_one = asyncio.run(service.overview(releases="with"))
    assert [row["day"] for row in with_one["sessions"] if row["matches"]] == ["2026-10-28", "2026-11-04"]
    assert with_one["matrix"]["rows"][0]["n"] == 2 and with_one["releases"] == "with"
    without = asyncio.run(service.overview(releases="without"))
    assert without["matrix"]["rows"][0]["n"] == 7


def test_a_row_says_when_its_run_kept_entries_away_from_releases(tmp_path, config_path, reader, backtests):
    listed = with_runs(backtests)
    backtests.runs["20261107-010101-aaaaaa"]["settings"] = {"news_window": True}
    backtests.runs["20261107-020202-bbbbbb"]["settings"] = {"news_window": False}
    service = filled(make(tmp_path, config_path, reader, backtests, listed))

    found = {each["id"]: each for each in asyncio.run(service.overview())["configurations"]}

    assert (found["aaaaaaaaaaaa"]["avoids_releases"], found["bbbbbbbbbbbb"]["avoids_releases"]) == (True, False)
    # A run whose settings say nothing of it made its entries whatever the release.
    assert found["cccccccccccc"]["avoids_releases"] is False


# ── the session of now ──


def at_new_york(day: date, clock_time: str) -> Clock:
    return Clock(new_york(day, clock_time).timestamp())


def test_the_session_of_now_is_said_window_by_window(tmp_path, config_path, reader):
    service = filled(make(tmp_path, config_path, reader, clock=Clock(FRIDAY_11)))

    found = asyncio.run(service.today())

    assert (found["day"], found["asset"], found["session"], found["us"]) == ("2026-11-06", "capital/US100", "under_way", "open")
    windows = {window["name"]: window for window in found["windows"]}
    assert [window["state"] for window in found["windows"]] == ["under_way", "over", "under_way"]
    assert (windows["day"]["minutes_in"], windows["us"]["minutes_in"], windows["before_us"]["minutes_in"]) == (540, 90, None)
    # The morning is over: its type. The US session is an hour and a half in: what it looked like after an hour.
    assert windows["before_us"]["status"] == "typed" and windows["before_us"]["type"]["shape"] in kinds.SHAPES
    assert windows["us"]["type"] is None and windows["us"]["early"]["minutes"] == 60
    assert windows["us"]["early"]["endings"] and windows["us"]["early"]["final"] is None
    # What is said first: the window under way that began last.
    assert found["current"] == "us"


@pytest.mark.parametrize("day,clock_time,session,current", [
    # Before the trading hours: nothing has started.
    (date(2026, 11, 6), "01:30", "not_started", None),
    # Ten minutes in: under way, and no look yet.
    (date(2026, 11, 6), "02:10", "under_way", "day"),
    # Once the US session is over, it is the one that ended last and began last.
    (date(2026, 11, 6), "16:30", "over", "us"),
    (date(2026, 11, 7), "11:00", "none", None),
    (HOLIDAY, "11:00", "closed", None),
])
def test_the_session_of_now_before_it_starts_after_it_ends_and_on_a_day_without_one(
        tmp_path, config_path, reader, day, clock_time, session, current):
    service = filled(make(tmp_path, config_path, reader, clock=at_new_york(day, clock_time)))

    found = asyncio.run(service.today())

    assert (found["session"], found["current"]) == (session, current)
    if session == "under_way":
        assert found["windows"][0]["early"] is None and found["windows"][0]["minutes_in"] == 10
    if session == "over":
        assert all(window["type"] for window in found["windows"])
    if session in ("none", "closed"):
        assert found["windows"] == []


def test_the_settings_say_each_threshold_and_are_saved_from_the_revision_read(tmp_path, config_path, reader):
    service = filled(make(tmp_path, config_path, reader))
    found = service.settings()
    assert found["revision"] == 0 and found["custom_windows"] is False and found["minimum_days"] == 5
    assert [window["name"] for window in found["windows"]] == ["day", "before_us", "us"]
    by_name = {threshold["name"]: threshold for threshold in found["thresholds"]}
    assert set(by_name) == set(kinds.THRESHOLDS)
    assert by_name["trend_walk"] == {
        "name": "trend_walk", "value": 2.0, "default": 2.0, "low": 0.5, "high": 10.0, "whole": False, "changed": False,
        "what": kinds.THRESHOLDS["trend_walk"][3],
    }
    saved = service.save_settings({"revision": 0, "thresholds": {"trend_walk": 3.0, "quiet_below": 0.7}, "minimum_days": 3})
    assert saved["revision"] == 1 and saved["minimum_days"] == 3
    changed = {threshold["name"]: threshold["changed"] for threshold in saved["thresholds"]}
    # A threshold saved at its default is not a change.
    assert changed["trend_walk"] and not changed["quiet_below"]
    with open(tmp_path / "backtests" / "market_days" / "settings.json") as in_file:
        assert json.load(in_file)["thresholds"] == {"trend_walk": 3.0}
    assert asyncio.run(service.overview())["settings"] == {
        "revision": 1, "changed_at": saved["changed_at"], "minimum_days": 3, "custom_windows": False,
        "thresholds_changed": ["trend_walk"],
    }
    # From a revision that moved on, or with what cannot be: refused, nothing written.
    with pytest.raises(NotPossible):
        service.save_settings({"revision": 0, "thresholds": {}})
    for wrong in ({"revision": 1, "thresholds": {"trend_walk": 99}}, {"revision": 1, "minimum_days": 1},
                  {"revision": 1, "min_coverage": 0.1}, {"revision": 1, "windows": [{"name": "day"}]}, "settings"):
        with pytest.raises(InvalidRequest):
            service.save_settings(wrong)
    assert service.settings()["revision"] == 1


def test_a_threshold_changed_types_the_same_sessions_again_without_computing_any(tmp_path, config_path, reader):
    service = filled(make(tmp_path, config_path, reader))
    before = asyncio.run(service.overview())
    asked = len(reader.asked)
    path = tmp_path / "backtests" / "market_days" / "features" / "capital-US100.json"
    written = os.stat(path).st_mtime_ns
    # Nothing is an expansion any more, and nothing quiet.
    service.save_settings({"revision": 0, "thresholds": {"quiet_below": 0.1, "expansion_above": 5.0}})
    after = asyncio.run(service.overview())
    assert {row["size"] for row in after["sessions"] if row["status"] == "typed"} == {"normal"}
    assert {row["size"] for row in before["sessions"] if row["status"] == "typed"} != {"normal"}
    assert asyncio.run(service.catch_up()) == 0
    assert len(reader.asked) == asked and os.stat(path).st_mtime_ns == written


def test_other_windows_are_computed_for_every_session_again(tmp_path, config_path, reader):
    service = filled(make(tmp_path, config_path, reader))
    windows = [
        {"name": "europe", "label": "European morning", "start": "09:00", "end": "15:30", "timezone": "Europe/Paris"},
        {"name": "us", "label": "US session", "start": "09:30", "end": "16:00", "timezone": "America/New_York"},
    ]
    service.save_settings({"revision": 0, "windows": windows})
    assert service.settings()["custom_windows"] is True
    # Thirty sessions were made with other windows.
    assert asyncio.run(service.catch_up()) == 10
    filled(service)
    entry = kept(tmp_path, CAPITAL)["sessions"]["2026-11-04"]
    assert set(entry["windows"]) == {"europe", "us"} and entry["windows"]["europe"]["start"] == "2026-11-04T08:00:00Z"
    found = asyncio.run(service.overview())
    # A session is now a day of the first window's timezone.
    assert (found["window"], found["market_timezone"]) == ("europe", "Europe/Paris")
    # Back to the rules' own.
    service.save_settings({"revision": 1, "windows": None})
    filled(service)
    assert set(kept(tmp_path, CAPITAL)["sessions"]["2026-11-04"]["windows"]) == {"day", "before_us", "us"}


def test_thresholds_are_suggested_from_the_longest_history_kept(tmp_path, config_path):
    reader = Reader()
    reader.give(DUKASCOPY, weekdays(date(2026, 8, 3), date(2026, 11, 6)))
    reader.give(CAPITAL, weekdays(date(2026, 10, 26), date(2026, 11, 6)))
    service = filled(make(tmp_path, config_path, reader))
    found = asyncio.run(service.calibration())
    assert found["asset"] == "dukascopy/us100" and found["window"] == "day" and found["revision"] == 0
    assert found["current"]["frequencies"]["typed"] >= 60
    suggested = found["suggested"]
    assert set(suggested["changes"]) == {"quiet_below", "expansion_above", "trend_walk", "range_walk", "range_reversals"}
    assert suggested["thresholds"]["trend_body"] == kinds.DEFAULT_THRESHOLDS["trend_body"]
    assert suggested["frequencies"]["typed"] == found["current"]["frequencies"]["typed"]
    # Nothing changes until they are saved.
    assert service.settings()["revision"] == 0
    # The feed's two weeks are too few to read thresholds from.
    assert asyncio.run(service.calibration("capital/US100"))["suggested"] is None


# ── the day map: every configuration by kind of day, the days alike, the notes ──


def test_every_configuration_is_set_against_the_sessions_of_a_kind(tmp_path, config_path, reader, backtests):
    service = filled(make(tmp_path, config_path, reader, backtests, with_runs(backtests)))
    sessions = asyncio.run(service.overview(configurations=["aaaaaaaaaaaa", "cccccccccccc"]))["sessions"]
    typed = [row for row in sessions if row["status"] == "typed" and row["us"] != "closed"]
    size = typed[0]["size"]
    of_size = [row for row in typed if row["size"] == size]

    found = asyncio.run(service.by_kind(size=size))

    assert found["kind"] == {"size": size} and found["sessions"] == len(of_size) and found["lockbox"] == 0
    assert (found["first"], found["last"]) == (of_size[0]["day"], of_size[-1]["day"])
    rows = {row["configuration"]: row for row in found["rows"]}
    # Every configuration with a result on them, the one that stood aside too; the one whose run is gone has none.
    assert "cccccccccccc" in rows and "dddddddddddd" not in rows
    mornings = [row["results"]["aaaaaaaaaaaa"]["percent"] for row in of_size if "aaaaaaaaaaaa" in row["results"]]
    assert rows["aaaaaaaaaaaa"]["n"] == len(mornings) and rows["aaaaaaaaaaaa"]["mean"] == round(sum(mornings) / len(mornings), 3)
    assert rows["cccccccccccc"]["mean"] == 0.0 and rows["cccccccccccc"]["up"] == 0
    # Ten sessions of a fortnight: too few to say whether a choice by kind holds later.
    assert found["check"]["said"] == "too_few"

    shape = typed[0]["shape"]
    both = asyncio.run(service.by_kind(size=size, shape=shape))
    assert both["sessions"] == sum(row["size"] == size and row["shape"] == shape for row in typed)
    with pytest.raises(InvalidRequest, match="Name the kind of day"):
        asyncio.run(service.by_kind())
    with pytest.raises(InvalidRequest, match="shape is one of"):
        asyncio.run(service.by_kind(shape="weather"))


def test_a_kinds_lock_box_sessions_are_counted_and_never_read(tmp_path, config_path, reader, backtests):
    service = filled(make(tmp_path, config_path, reader, backtests, with_runs(backtests)))
    backtests.journal.box = {"from": date(2026, 11, 2), "to": None}
    typed = [row for row in asyncio.run(service.overview())["sessions"] if row["status"] == "typed" and row["us"] != "closed"]
    size = typed[0]["size"]

    found = asyncio.run(service.by_kind(size=size))

    locked = sum(row["size"] == size and row["day"] >= "2026-11-02" for row in typed)
    assert found["lockbox"] == locked and found["last"] < "2026-11-02"
    assert all(row["n"] <= found["sessions"] - locked for row in found["rows"])


def test_the_days_alike_come_with_their_best_and_worst_and_the_notes_kept_on_them(tmp_path, config_path, reader, backtests):
    service = filled(make(tmp_path, config_path, reader, backtests, with_runs(backtests)))
    wednesday = date(2026, 11, 4)
    note = asyncio.run(service.add_note(by="claude:desktop", day=wednesday, causes=["release"], text="CPI at 08:30."))

    found = asyncio.run(service.similar(wednesday))

    assert found["notes"] == [note] and set(found["twins"]) == {"whole", "start"}
    twins = [twin for way in found["twins"].values() for twin in way["twins"]]
    assert twins
    for twin in twins:
        if (twin["tested_by"] if twin["bought_after"] is None else twin["bought_after"]) > 1:
            assert twin["best"]["percent"] >= twin["worst"]["percent"]
            assert twin["best"]["name"] in ("Mornings", "US session", "Stood aside")
        assert twin["notes"] == []
    # As a whole, standing aside is a result, and each says what its day risked. By how it started, a result is of what
    # was bought after the minutes compared: a configuration that bought nothing by then is neither best nor worst.
    # (A session of the other index, from before this one's first, was tested by none.)
    whole, start = ([twin for twin in found["twins"][way]["twins"] if twin["results"]] for way in ("whole", "start"))
    traded = [twin["best"] for twin in whole if twin["best"]["trades"]]
    assert traded and all({"lowest", "drawdown"} <= set(best) for best in traded)
    assert all(twin["tested_by"] == len(twin["results"]) and twin["bought_after"] is None for twin in whole)
    assert any(not result["trades"] for twin in start for result in twin["results"].values())
    for twin in start:
        bought = {name for name, result in twin["results"].items() if result["trades"]}
        assert twin["bought_after"] == len(bought) < twin["tested_by"] == len(twin["results"])
        assert "cccccccccccc" not in bought
        assert {pick["configuration"] for pick in (twin["best"], twin["worst"]) if pick} <= bought
    # Every configuration's row, not the page's picked ones alone.
    assert {row["id"] for row in found["rows"]} == {"aaaaaaaaaaaa", "bbbbbbbbbbbb", "cccccccccccc", "dddddddddddd"}


def test_a_run_made_again_without_the_days_caps_is_no_configuration_of_the_map(tmp_path, config_path, reader, backtests):
    found = with_runs(backtests)
    # What caps_off makes: a run of its own configuration that, without a target, outranks every other on every day.
    backtests.runs["20261107-050505-eeeeee"] = run_of(DAYS, {day: [("04:00", 60.0), ("10:15", 40.0)] for day in DAYS})
    found += listed(("eeeeeeeeeeee", "Mornings, without the day's caps", "20261107-050505-eeeeee", False))
    found[-1]["latest"]["decomposes"] = "20261107-010101-aaaaaa"
    service = filled(make(tmp_path, config_path, reader, backtests, found))
    friday, wednesday = date(2026, 10, 30), date(2026, 11, 4)
    size = next(row["size"] for row in asyncio.run(service.overview())["sessions"] if row["day"] == wednesday.isoformat())

    day = asyncio.run(service.day(friday, mapped=True, real=False))["ranking"]["day"]
    kind = asyncio.run(service.by_kind(size=size))["rows"]
    alike = asyncio.run(service.similar(wednesday))

    assert [entry["configuration"] for entry in day] == ["cccccccccccc", "bbbbbbbbbbbb", "aaaaaaaaaaaa"]
    assert {row["configuration"] for row in kind} == {"aaaaaaaaaaaa", "bbbbbbbbbbbb", "cccccccccccc"}
    assert "eeeeeeeeeeee" not in {row["id"] for row in alike["rows"]}
    # The Market days page, asked for every configuration, shows it as it did.
    every = asyncio.run(service.day(friday, every=True))["ranking"]["day"]
    assert every[0]["configuration"] == "eeeeeeeeeeee"


def line(run: str, first: date, last: date, **more) -> dict:
    """A run of a configuration, as its page lists it."""
    return {"id": run, "kind": "run", "from": first.isoformat(), "to": last.isoformat(), "state": "done", "derived": None,
            "of": None, "stale": False, "experiment": None, **more}


def with_reruns(backtests: Backtests) -> list[dict]:
    """
    One configuration tested on the first week, then judged on Monday to Wednesday by its forward check, then run
    again on the last two days for a review; stressed and calibrated in between, which are not the configuration as
    it is. (Tuesday, the US holiday, is no session.)
    """
    week, monday = weekdays(date(2026, 10, 26), date(2026, 10, 30)), date(2026, 11, 2)
    first, stressed, forward, calibrated, again = (f"20261107-06060{place}-ffffff" for place in range(1, 6))
    later, last = weekdays(monday, date(2026, 11, 4)), weekdays(date(2026, 11, 5), date(2026, 11, 6))
    backtests.runs[first] = run_of(week, {day: [("04:00", 1.0)] for day in week})
    backtests.runs[stressed] = run_of(week, {day: [("04:00", -50.0)] for day in week})
    backtests.runs[forward] = run_of(later, {day: [("04:00", 2.0)] for day in later})
    backtests.runs[calibrated] = run_of(DAYS, {day: [("04:00", -60.0)] for day in DAYS})
    backtests.runs[again] = run_of(last, {day: [("04:00", 3.0)] for day in last})
    found = listed(("ffffffffffff", "Tested twice", again, False))
    found[0]["latest"] = {**line(again, last[0], last[-1], experiment="review"), "headline": {}}
    found[0]["runs"] = [
        line("20261107-070707-ffffff", DAYS[0], DAYS[-1], state="running"),
        line(again, last[0], last[-1], experiment="review"),
        line(calibrated, DAYS[0], DAYS[-1], derived="calibrated", of=first),
        line(forward, later[0], later[-1], derived="forward", of=first, stale=True),
        line(stressed, week[0], week[-1], derived="stress", of=first),
        line(first, week[0], week[-1], experiment="wider1"),
        # The same days again, by an older run: nothing it could add.
        line("20261101-010101-ffffff", week[0], week[1], experiment="wider1"),
    ]
    return found


def test_a_configuration_run_again_on_later_days_keeps_on_the_map_what_it_did_on_the_days_before(
        tmp_path, config_path, reader, backtests):
    service = filled(make(tmp_path, config_path, reader, backtests, with_runs(backtests) + with_reruns(backtests)))

    def on(day: date) -> dict:
        ranked = asyncio.run(service.day(day, mapped=True, real=False))["ranking"]["day"]
        return next(entry for entry in ranked if entry["configuration"] == "ffffffffffff")

    monday, wednesday, friday = on(date(2026, 10, 26)), on(date(2026, 11, 4)), on(date(2026, 11, 6))
    assert (monday["percent"], monday["run"], monday["experiment"]) == (1.0, "20261107-060601-ffffff", "wider1")
    # The forward check judges the first run: its days are that experiment's, and say when their code is older.
    assert (wednesday["percent"], wednesday["run"], wednesday["experiment"], wednesday["stale"]) == (
        2.0, "20261107-060603-ffffff", "wider1", True)
    assert (friday["percent"], friday["run"], friday["experiment"], friday["stale"]) == (
        3.0, "20261107-060605-ffffff", "review", False)
    # Neither a stress, a calibrated run nor one that adds no day was read.
    assert not {"20261107-060602-ffffff", "20261107-060604-ffffff", "20261101-010101-ffffff"} & set(backtests.read)

    rows = asyncio.run(service.overview(configurations=["ffffffffffff"]))["sessions"]
    typed = [row for row in rows if row["status"] == "typed" and row["us"] != "closed"]
    of_size = [row["day"] for row in typed if row["size"] == typed[0]["size"]]
    row = next(row for row in asyncio.run(service.by_kind(size=typed[0]["size"]))["rows"] if row["configuration"] == "ffffffffffff")
    assert row["n"] == len(of_size)
    used = [on(date.fromisoformat(day))["run"] for day in of_size]
    assert row["run"] == max(used) and row["other_runs"] == sorted(set(used) - {max(used)}, reverse=True)

    twins = [twin for way in asyncio.run(service.similar(date(2026, 11, 4)))["twins"].values() for twin in way["twins"]]
    named = {twin["day"]: twin["results"]["ffffffffffff"]["run"] for twin in twins if "ffffffffffff" in twin["results"]}
    assert named and all(run == on(date.fromisoformat(day))["run"] for day, run in named.items())

    # The page's rows stay each configuration's newest run alone, and it is told nothing of the others.
    assert [row["day"] for row in rows if "ffffffffffff" in row["results"]] == ["2026-11-05", "2026-11-06"]
    mine = next(entry for entry in asyncio.run(service.overview())["configurations"] if entry["id"] == "ffffffffffff")
    assert set(mine) == {"id", "name", "run", "from", "to", "stale", "nightly", "indice", "total_percent", "distinct",
                         "avoids_releases"}


def test_the_results_kept_in_memory_are_bounded_by_their_sessions(tmp_path, config_path, reader, backtests, monkeypatch):
    monkeypatch.setattr("src.admin.market_days_service.KEPT_SESSIONS", 10)
    service = make(tmp_path, config_path, reader, backtests, [])

    def of(sessions: int) -> dict:
        return {"sessions": {str(number): {} for number in range(sessions)}}

    # Many short runs stay, one that could not be read counting as one.
    for number in range(4):
        service._keep_results(number, of(2))
    service._keep_results("unreadable", None)
    assert list(service._results) == [0, 1, 2, 3, "unreadable"]
    # A longer one lets go of the first read, as many as it takes.
    service._keep_results("long", of(6))
    assert list(service._results) == [3, "unreadable", "long"]
    # Longer than all that is kept, it is kept alone.
    service._keep_results("longest", of(40))
    assert list(service._results) == ["longest"]


def test_the_runs_the_map_reads_are_those_that_add_a_day(backtests):
    found = with_reruns(backtests)[0]
    assert [(run["run"][9:15], run["experiment"]) for run in runs_by_day(found["latest"], found["runs"])] == [
        ("060605", "review"), ("060603", "wider1"), ("060601", "wider1")]
    # One run alone, its other lines not given: itself.
    assert [run["run"] for run in runs_by_day(found["latest"], [])] == ["20261107-060605-ffffff"]


def test_a_note_is_kept_on_a_session_of_the_index_only_and_never_on_the_lock_box(tmp_path, config_path, reader, backtests):
    service = filled(make(tmp_path, config_path, reader, backtests, with_runs(backtests)))

    kept = asyncio.run(service.add_note(by="agent:20261208-095143-abc123", day=date(2026, 11, 2), window="us",
                                        causes=["late_entry"], text="Bought at the top of the break."))

    assert kept["by"] == "agent:20261208-095143-abc123"
    assert asyncio.run(service.day_notes(first=date(2026, 11, 1)))["notes"] == [kept]
    with pytest.raises(NoSuchSession):
        asyncio.run(service.add_note(by="claude:desktop", day=date(2026, 11, 7), causes=["other"], text="A Saturday."))
    with pytest.raises(InvalidRequest, match="window is one of day, before_us, us"):
        asyncio.run(service.add_note(by="claude:desktop", day=date(2026, 11, 2), window="night", causes=["other"], text="x"))
    backtests.journal.box = {"from": date(2026, 11, 2), "to": None}
    with pytest.raises(NotPossible, match="lock box"):
        asyncio.run(service.add_note(by="claude:desktop", day=date(2026, 11, 4), causes=["other"], text="Hidden."))
