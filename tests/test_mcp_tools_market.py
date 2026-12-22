"""
Claude's read of the Market days page (MCP tool ``market_days``): the real service behind the wrapper the facade
hands the tools, on the sessions made up for the service's own tests. Every mean with its n, a lock-box session
without a result, and never the service itself.
"""

import dataclasses
from datetime import date

import pytest

from src.admin.mcp_server.facade import MarketDayReads, ResearchServices
from src.admin.mcp_server.tools import market
from tests.test_admin_market_days_service import (  # noqa: F401 (fixtures)
    FRIDAY_11,
    Clock,
    backtests,
    config_path,
    filled,
    known_releases,
    make,
    reader,
    with_runs,
)
from tests.test_mcp_tools_read import answer, config, journal, refusal, research, scripts  # noqa: F401 (fixtures)


def reads(service) -> MarketDayReads:
    return MarketDayReads(overview=service.overview, day=service.day, alike=service.alike, today=service.today)


@pytest.fixture
def served(tmp_path, config_path, reader, backtests, research):  # noqa: F811
    service = filled(make(tmp_path, config_path, reader, backtests, with_runs(backtests), calendar=known_releases))
    research.market_days = reads(service)
    return research


def test_the_tools_are_handed_reads_and_never_the_service(tmp_path, config_path, reader):  # noqa: F811
    service = make(tmp_path, config_path, reader)
    handed = {field.name for field in dataclasses.fields(MarketDayReads)}
    # The page's four, and the day map's three (tests/test_mcp_tools_day_map.py).
    assert handed == {"overview", "day", "alike", "today", "by_kind", "similar", "notes"}
    # What saves the page's thresholds or computes sessions again is not among them.
    for never in ("save_settings", "recompute", "catch_up", "keep", "settings", "calibration"):
        assert hasattr(service, never) and never not in handed


def test_without_the_page_the_tool_says_so(research):  # noqa: F811
    assert "not available" in refusal(research, "market_days")


def test_the_sessions_of_a_period_come_with_their_type_and_each_rows_result(served):
    found = answer(served, "market_days", {"start_day": "2026-11-02", "end_day": "2026-11-06"})

    assert (found["asset"], found["window"], found["market_timezone"]) == ("capital/US100", "day", "America/New_York")
    assert [session["day"] for session in found["sessions"]] == ["2026-11-02", "2026-11-03", "2026-11-04", "2026-11-05", "2026-11-06"]
    assert found["left_out"] == 0 and [window["name"] for window in found["windows"]] == ["day", "before_us", "us"]
    # The rows are the configurations made again each evening, each named with its run.
    assert [(row["id"], row["name"]) for row in found["rows"]] == [("aaaaaaaaaaaa", "Mornings"), ("bbbbbbbbbbbb", "US session")]
    monday = found["sessions"][0]
    assert monday["shape"] in ("trend_up", "trend_down", "reversal", "range", "mixed") and "status" not in monday
    # A result is percent, trades, wins; a session a run did not test has none.
    assert monday["results"]["aaaaaaaaaaaa"] == [1.0, 1, 1]
    assert "bbbbbbbbbbbb" not in found["sessions"][-1].get("results", {})
    # With or without one of the releases that count, never left empty.
    assert {session["release"] for session in found["sessions"]} <= {"with", "without", "unknown"}
    assert found["releases"] == {"kept": "all", "kinds": ["FOMC", "CPI", "NFP", "PCE"]}


def test_a_session_whole_says_why_what_was_known_at_its_open_and_the_sessions_like_it(served):
    found = answer(served, "market_days", {"part": "session", "day": "2026-11-04"})

    assert (found["day"], found["window"], found["status"]) == ("2026-11-04", "day", "typed")
    assert set(found["windows"]) == {"day", "before_us", "us"}
    assert found["type"]["shape"] == found["windows"]["day"]["type"]["shape"]
    # Why: the rule that named the shape, or every rule for a mixed session, each check with its figure and its limit.
    assert found["why"] and all(len(check) == 5 for rule in found["why"] for check in rule["checks"])
    assert (len(found["why"]) == 1) == (found["type"]["shape"] != "mixed")
    assert {"range_percent", "efficiency_walk", "close_location", "open", "close"} <= set(found["figures"])
    assert "early" not in found["figures"] and "bars" not in found
    assert found["known_at_open"]["weekday"] == "Wednesday" and "session_before" in found["known_at_open"]
    # Each row's result on it, ranked.
    assert [(entry["id"], entry["percent"], entry["trades"]) for entry in found["results"]][:1] == [("aaaaaaaaaaaa", 1.0, 1)]
    # What it looked like after its first minutes, as counts, and what such a look has been worth.
    hour = found["after_its_first_minutes"][-1]
    assert hour["minutes"] == 60 and hour["sessions_counted"] > 0 and hour["of_another_index"] > 0
    for dimension, ending in hour["endings"].items():
        assert sum(ending["ended"].values()) == ending["sessions"] and ending["looked"] == hour["look"][dimension]
    # A direction is counted on what the session did from those minutes on, which the note says.
    assert hour["ended"]["rest"] in ("up", "down") and "never on its whole move" in found["note"]
    assert {worth["verdict"] for worth in hour["worth"].values()} == {"too_few"}
    # The sessions like it, both ways; a mean only for a row that tested every twin listed.
    alike = found["sessions_like_it"]
    assert set(alike) == {"whole", "start"} and alike["start"]["minutes"] == 60
    for way in alike.values():
        assert way["known"] and len(way.get("twins", [])) <= 5
        for twin in way.get("twins", []):
            assert twin["closeness"] in ("very_alike", "alike", "loosely_alike")
            assert (twin.get("other_index") == "dukascopy/us100") == (twin["day"] < "2026-10-26")
        for mean in way.get("means", {}).values():
            assert mean["n"] > 0 and (mean["mean"] is None or mean["n"] == 5)
    assert found["counted_on"] == {"sessions": 14, "borrowed": 5, "first": "2026-10-12"}

    us = answer(served, "market_days", {"part": "session", "day": "2026-11-04", "window": "us"})
    assert us["window"] == "us" and us["figures"]["start"] != found["figures"]["start"]


def test_a_session_asks_for_its_day_and_a_day_without_one_is_said(served):
    assert "needs the day" in refusal(served, "market_days", {"part": "session"})
    assert "No session of the index on 2026-11-07" in refusal(served, "market_days", {"part": "session", "day": "2026-11-07"})
    assert "part is one of sessions, session, table, today" in refusal(served, "market_days", {"part": "matrix"})
    assert "by is one of" in refusal(served, "market_days", {"part": "table", "by": "weather"})


def test_the_table_gives_every_cell_its_n_and_says_when_its_columns_are_known(served):
    found = answer(served, "market_days", {"part": "table"})

    assert (found["by"], found["known"]) == ("shape", "once the session is over")
    assert found["columns"] == ["trend_up", "trend_down", "reversal", "range", "mixed"] and found["fewest_sessions"] == 5
    assert [row["id"] for row in found["rows"]] == ["aaaaaaaaaaaa", "bbbbbbbbbbbb"]
    for row in found["rows"]:
        assert set(row["cells"]) == set(found["columns"])
        for cell in row["cells"].values():
            # No mean without its n; a cell without a session says only that.
            assert "n" in cell and (cell["n"] > 0 or cell == {"n": 0})
            assert cell.get("too_few", False) == (0 < cell["n"] < 5) and ("p" not in cell or not cell.get("too_few"))
        assert sum(cell["n"] for cell in row["cells"].values()) == row["all"]["n"]

    early = answer(served, "market_days", {"part": "table", "by": "early_size"})
    assert early["columns"] == ["looked_quiet", "looked_normal", "looked_expansion"]
    assert early["known"].startswith("60 minutes into the window") and "only the trades bought after" in early["known"]

    by_release = answer(served, "market_days", {"part": "table", "by": "release", "kinds": ["CPI"]})
    assert by_release["columns"] == ["with_release", "without_release"] and by_release["known"].startswith("before the open")
    assert by_release["releases"]["kinds"] == ["CPI"] and by_release["release_not_known"] >= 0
    assert by_release["avoid_releases"] == []


def test_a_lock_box_session_has_its_type_and_no_result(served, backtests):  # noqa: F811
    backtests.journal.box = {"from": date(2026, 11, 5), "to": None}

    found = answer(served, "market_days", {"start_day": "2026-11-02", "end_day": "2026-11-06"})
    assert found["lockbox"] == {"from": "2026-11-05", "to": None}
    locked = [session for session in found["sessions"] if session.get("lockbox")]
    assert [session["day"] for session in locked] == ["2026-11-05", "2026-11-06"]
    assert "results" not in locked[0] and "shape" in locked[0]
    assert found["sessions"][0]["results"]
    one = answer(served, "market_days", {"part": "session", "day": "2026-11-05"})
    assert one["lockbox"] is True and "results" not in one
    # A twin in the lock box is listed with its type, never with a result.
    alike = answer(served, "market_days", {"part": "session", "day": "2026-11-04"})["sessions_like_it"]
    for way in alike.values():
        for twin in way.get("twins", []):
            assert not (twin.get("lockbox") and twin.get("results"))


def test_the_session_of_now_is_read_window_by_window(tmp_path, config_path, reader, research):  # noqa: F811
    service = filled(make(tmp_path, config_path, reader, clock=Clock(FRIDAY_11)))
    research.market_days = reads(service)

    found = answer(research, "market_days", {"part": "today"})
    assert (found["day"], found["session"], found["current"]) == ("2026-11-06", "under_way", "us")
    assert [window["state"] for window in found["windows"]] == ["under_way", "over", "under_way"]


def test_its_description_fits_and_says_what_a_type_can_and_cannot_be_used_for():
    assert len(market.DESCRIPTION) <= 1500
    for said in ("known after the close", "cannot choose a strategy", "never a finding", "Lock-box sessions have no result",
                 "say its n"):
        assert said in market.DESCRIPTION
    assert set(market.KNOWN) == {"shape", "size", "gap", "before", "early_size", "early_shape", "release", "release_kind"}


def test_the_facade_takes_the_reads_from_the_context_whether_backtests_are_on_or_not(tmp_path, config_path, reader):  # noqa: F811
    from src.admin.mcp_server import facade

    service = make(tmp_path, config_path, reader)
    handed = facade._market_day_reads(service)
    assert handed.overview == service.overview and handed.today == service.today
    assert facade._market_day_reads(None) is None
    assert ResearchServices.__dataclass_fields__["market_days"].default is None
