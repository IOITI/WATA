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
from src.admin.errors import InvalidRequest, NotPossible, UnknownRun  # noqa: E402
from src.admin.market_days_service import MarketDaysService, NoSuchSession, Unreadable  # noqa: E402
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

    def on_finished(self, hook) -> None:
        self.hooks.append(hook)

    def days(self, run_id: str) -> list[dict]:
        self.read.append(run_id)
        if run_id not in self.runs:
            raise UnknownRun(run_id)
        return self.runs[run_id]["days"]

    def trades(self, run_id: str) -> list[dict]:
        return self.runs[run_id]["trades"]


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


def make(tmp_path, config_path, reader, backtests=None, listed=None, clock=None) -> MarketDaysService:
    return MarketDaysService(
        root=str(tmp_path / "backtests"), config_path=config_path, reader=reader, backtests=backtests,
        configurations=(lambda: {"items": listed}) if listed is not None else None,
        clock=clock or Clock(), us_calendar=us_calendar, releases=releases,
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


# ── its settings ──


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
