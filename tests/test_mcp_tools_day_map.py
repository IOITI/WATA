"""
The day map for Claude and the AI agent (MCP tools ``day_map`` and ``day_map_note``): the real Market days service
behind the wrappers the facade hands the tools, on the sessions made up for the service's own tests. Every
configuration, not the page's picked rows; what a day risked; a kind judged on its later sessions; notes kept as
their writer's, never on the lock box.
"""

import dataclasses
from datetime import date

import pytest

from src.admin.mcp_server.facade import DayNoteWrite, MarketDayReads, _day_note_write, _market_day_reads
from tests.test_admin_market_days_service import (  # noqa: F401 (fixtures)
    backtests,
    config_path,
    filled,
    known_releases,
    make,
    reader,
    with_reruns,
    with_runs,
)
from tests.test_mcp_tools_read import answer, config, journal, refusal, research, scripts  # noqa: F401 (fixtures)


@pytest.fixture
def mapped(tmp_path, config_path, reader, backtests, research):  # noqa: F811
    service = filled(make(tmp_path, config_path, reader, backtests, with_runs(backtests), calendar=known_releases))
    research.market_days = _market_day_reads(service)
    research.day_notes = _day_note_write(service)
    return research


def test_the_tools_are_handed_reads_and_a_note_and_never_the_service():
    reads = {field.name for field in dataclasses.fields(MarketDayReads)}
    assert reads == {"overview", "day", "alike", "today", "by_kind", "similar", "notes"}
    assert {field.name for field in dataclasses.fields(DayNoteWrite)} == {"add"}


def test_without_the_page_the_tools_say_so(research):  # noqa: F811
    assert "not available" in refusal(research, "day_map")
    assert "not available" in refusal(research, "day_map_note", {"day": "2026-11-04", "causes": ["other"], "text": "x"})


def test_a_day_lists_every_configuration_best_first_with_what_its_day_risked(mapped):
    found = answer(mapped, "day_map", {"day": "2026-10-26"})

    assert (found["day"], found["window"], found["asset"]) == ("2026-10-26", "day", "capital/US100")
    assert found["type"]["shape"] and "gap" in found["known_at_open"]
    # Every configuration that tested it, the one that stood aside too, ranked.
    assert [entry["id"] for entry in found["results"]] == ["bbbbbbbbbbbb", "aaaaaaaaaaaa", "cccccccccccc"]
    assert found["tested_by"] == 3 and "left_out" not in found
    us_session = found["results"][0]
    # +3 % then -1 %: it never fell under its start, and its best trade alone made it.
    assert (us_session["percent"], us_session["rank"], us_session["best"]) == (1.97, 1, True)
    assert us_session["lowest"] == 0.0 and us_session["without_best"] == -1.0 and us_session["one_trade"] is True
    # Its loss came after its gain: a fall from its own high, which its lowest does not show.
    assert us_session["drawdown"] == -1.0
    assert us_session["to_cap"] == 25.0
    assert found["results"][-1]["worst"] is True and found["results"][-1]["percent"] == 0.0


def test_a_result_that_does_not_rest_on_recorded_turbos_and_the_feeds_index_says_so(
        tmp_path, config_path, reader, backtests, research):  # noqa: F811
    listed = with_runs(backtests)
    # The first on turbos made up from the index, over Dukascopy's history of it; the second as the live rules run.
    listed[0]["latest"].update(turbos="modelled", chart={"asset": {"provider": "dukascopy", "key": "us100"}})
    listed[1]["latest"].update(turbos="recorded", chart={"asset": {"provider": "capital", "key": "US100"}},
                               experiment="e1234abcd")
    research.market_days = _market_day_reads(filled(make(tmp_path, config_path, reader, backtests, listed)))

    def said(entry: dict) -> tuple:
        return entry.get("turbos"), entry.get("bars_of")

    day = {entry["id"]: said(entry) for entry in answer(research, "day_map", {"day": "2026-10-26"})["results"]}
    assert day == {"aaaaaaaaaaaa": ("modelled", "dukascopy/us100"), "bbbbbbbbbbbb": (None, None), "cccccccccccc": (None, None)}
    rows = answer(research, "day_map", {"part": "kind", "size": "normal"})["rows"]
    assert {row["id"]: said(row) for row in rows} == day
    # The experiment its run was asked for, where it has one.
    assert {row["id"]: row.get("experiment") for row in rows if row.get("experiment")} == {"bbbbbbbbbbbb": "e1234abcd"}
    similar = answer(research, "day_map", {"part": "similar", "day": "2026-11-04"})
    picks = [pick for way in similar["ways"].values() for twin in way.get("twins", [])
             for pick in (twin.get("best"), twin.get("worst")) if pick]
    assert picks and all(said(pick) == day[pick["id"]] and pick["run"] for pick in picks)


def test_a_kind_of_day_lists_every_configuration_and_whether_choosing_by_it_held(mapped):
    found = answer(mapped, "day_map", {"part": "kind", "size": "normal"})

    assert found["kind"] == {"size": "normal"} and found["sessions"] >= 1
    rows = {row["id"]: row for row in found["rows"]}
    assert set(rows) == {"aaaaaaaaaaaa", "bbbbbbbbbbbb", "cccccccccccc"}
    # Earlier and later are [n, mean] on the sessions the check chose on and judged on.
    assert sum(rows["aaaaaaaaaaaa"]["earlier"][:1] + rows["aaaaaaaaaaaa"]["later"][:1]) == rows["aaaaaaaaaaaa"]["n"]
    assert found["check"]["said"] == "too_few" and "does not tell" in found["note"]
    assert "Name the kind of day" in refusal(mapped, "day_map", {"part": "kind"})
    assert "size is one of" in refusal(mapped, "day_map", {"part": "kind", "size": "huge"})


def test_a_configuration_tested_by_several_runs_names_the_one_of_each_day(
        tmp_path, config_path, reader, backtests, research):  # noqa: F811
    research.market_days = _market_day_reads(filled(make(tmp_path, config_path, reader, backtests, with_reruns(backtests))))

    days = {day: answer(research, "day_map", {"day": day})["results"][0] for day in ("2026-10-26", "2026-11-04", "2026-11-06")}
    assert [(entry["percent"], entry["run"][9:15], entry["experiment"], entry.get("stale")) for entry in days.values()] == [
        (1.0, "060601", "wider1", None), (2.0, "060603", "wider1", True), (3.0, "060605", "review", None)]
    row = answer(research, "day_map", {"part": "kind", "size": "normal"})["rows"][0]
    assert row["n"] > 1 and row["run"] not in row.get("other_runs", [])


def test_the_days_alike_each_say_their_best_and_worst(mapped):
    found = answer(mapped, "day_map", {"part": "similar", "day": "2026-11-04"})

    assert set(found["ways"]) == {"whole", "start"}
    twins = [twin for way in found["ways"].values() for twin in way.get("twins", [])]
    assert twins and all(twin["closeness"] in ("very_alike", "alike", "loosely_alike") for twin in twins)
    ranked = [twin for twin in twins if twin.get("bought_after", twin["tested_by"]) > 1]
    assert ranked and all(twin["best"]["percent"] >= twin["worst"]["percent"] for twin in ranked)
    # What a whole day risked goes with its best and its worst; by how it started, only who bought after its minutes.
    traded = [twin["best"] for twin in found["ways"]["whole"]["twins"] if twin.get("best", {}).get("trades")]
    assert traded and all({"lowest", "drawdown"} <= set(best) for best in traded)
    assert all(pick["trades"] for twin in found["ways"]["start"]["twins"] for pick in (twin.get("best"), twin.get("worst")) if pick)
    # A session tested where nothing was bought after its minutes was tested all the same.
    started = [twin for twin in found["ways"]["start"]["twins"] if twin["tested_by"]]
    assert started and all(twin["bought_after"] < twin["tested_by"] for twin in started)
    assert not any("bought_after" in twin for twin in found["ways"]["whole"]["twins"])
    assert "(bought_after)" in found["note"]
    assert "needs the day" in refusal(mapped, "day_map", {"part": "similar"})
    assert "No session of the index on 2026-11-07" in refusal(mapped, "day_map", {"part": "similar", "day": "2026-11-07"})


def test_a_note_is_kept_as_its_writers_and_read_back_with_its_day(mapped):
    kept = answer(mapped, "day_map_note", {"day": "2026-11-04", "causes": ["release", "whipsaw"], "window": "us",
                                           "text": "CPI at 08:30: two stops in the first ten minutes.",
                                           "runs": ["20261107-010101-aaaaaa"]})["kept"]

    # Called without a token here: the endpoint names Claude by the token it was opened with.
    assert kept["by"] == "claude:claude" and kept["window"] == "us" and kept["runs"] == ["20261107-010101-aaaaaa"]
    day = answer(mapped, "day_map", {"day": "2026-11-04"})
    assert [note["id"] for note in day["notes"]] == [kept["id"]]
    notes = answer(mapped, "day_map", {"part": "notes", "start_day": "2026-11-01", "cause": "release"})
    assert notes["total"] == 1 and notes["by_cause"] == {"whipsaw": 1, "release": 1}
    similar = answer(mapped, "day_map", {"part": "similar", "day": "2026-11-04"})
    assert [note["id"] for note in similar["notes"]] == [kept["id"]]
    assert "causes: one to 5" in refusal(mapped, "day_map_note", {"day": "2026-11-04", "causes": ["luck"], "text": "x"})
    assert "No session of the index" in refusal(mapped, "day_map_note", {"day": "2026-11-07", "causes": ["other"], "text": "x"})


def test_whatever_the_notes_and_the_configurations_an_answer_fits_and_the_rest_is_paged(
        tmp_path, config_path, reader, backtests, research):  # noqa: F811
    listed, one = with_runs(backtests), "20261107-010101-aaaaaa"
    # Sixty configurations of long names on one run's days, and forty notes as long as a note may be on one day.
    for number in range(60):
        listed.append({**listed[0], "id": f"{number:012x}", "name": f"Kernel VWAP, flat-market filter {number} " + "x" * 80,
                       "latest": {**listed[0]["latest"], "id": one, "experiment": "a1b2c3"}})
    service = filled(make(tmp_path, config_path, reader, backtests, listed))
    research.market_days, research.day_notes = _market_day_reads(service), _day_note_write(service)
    for number in range(40):
        answer(research, "day_map_note", {"day": "2026-11-04", "causes": ["whipsaw"], "text": f"{number:02d} " + "y" * 1_990})

    pages, offset = [], 0
    while offset is not None:
        page = answer(research, "day_map", {"part": "notes", "day": "2026-11-04", "offset": offset})
        pages.append(page["notes"])
        offset = page.get("next_offset")
    # Every note once, in the order written, whatever the pages.
    assert len(pages) > 1 and [note["text"][:2] for page in pages for note in page] == [f"{number:02d}" for number in range(40)]
    day = answer(research, "day_map", {"day": "2026-11-04"})
    assert day["tested_by"] == 63 and len(day["results"]) == 40 and day["left_out"] == 23
    # The newest notes, and how many there are.
    assert [note["text"][:2] for note in day["notes"]] == ["37", "38", "39"] and day["notes_total"] == 40
    alike = answer(research, "day_map", {"part": "similar", "day": "2026-11-04"})
    assert alike["notes_total"] == 40 and alike["notes"][-1]["text"].startswith("39")
    assert answer(research, "day_map", {"part": "kind", "size": day["type"]["size"]})["left_out"] == 23

    # A day of more notes than a page of the file: its newest all the same, and all of them counted.
    for number in range(120):
        service.notes.add(by="claude:mac", day=date(2026, 11, 5), window="day", causes=["gap"], text=f"note {number}")
    day = answer(research, "day_map", {"day": "2026-11-05"})
    assert day["notes"][-1]["text"] == "note 119" and day["notes_total"] == 120
    assert answer(research, "day_map", {"part": "notes", "day": "2026-11-05", "offset": 119})["notes"][0]["text"] == "note 119"


def test_a_lock_box_day_has_no_result_and_takes_no_note(mapped, backtests):  # noqa: F811
    backtests.journal.box = {"from": date(2026, 11, 2), "to": None}

    found = answer(mapped, "day_map", {"day": "2026-11-04"})

    assert found["lockbox"] is True and "results" not in found
    assert "lock box" in refusal(mapped, "day_map_note", {"day": "2026-11-04", "causes": ["other"], "text": "x"})
