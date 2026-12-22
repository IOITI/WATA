"""
The day map's notes (src/admin/market_day_notes.py): why a day failed or worked, written by Claude or the AI agent,
appended and never changed nor removed, read by period, day and cause; each refused in words for what it may not say.
"""

import json
from datetime import date

import pytest

from src.admin import market_day_notes as notes_module
from src.admin.errors import InvalidRequest, NotPossible
from src.admin.market_day_notes import CAUSES, DayNotes

FINE = {"by": "claude:desktop", "day": date(2026, 11, 2), "window": "day", "causes": ["deep_drawdown"],
        "text": "Fell to -21 % by 11:00: three stops in a row against the range."}


def test_a_note_is_kept_and_read_back_by_period_day_and_cause(tmp_path):
    notes = DayNotes(str(tmp_path), now=lambda: "2026-12-21T10:00:00Z")

    first = notes.add(**{**FINE, "causes": ["deep_drawdown", "whipsaw", "whipsaw"]}, runs=["20261107-010101-aaaaaa"],
                      experiment="a1b2c3", task="20261208-095143-abc123")
    notes.add(by="agent:20261208-095143-abc123", day=date(2026, 11, 10), window="us", causes=["late_entry"],
              text="Bought 40 s after the break, at its top.")

    assert first["id"].startswith("n") and first["at"] == "2026-12-21T10:00:00Z"
    # A cause said twice is one.
    assert first["causes"] == ["deep_drawdown", "whipsaw"] and first["task"] == "20261208-095143-abc123"
    found = notes.read()
    assert found["total"] == 2 and [note["day"] for note in found["notes"]] == ["2026-11-02", "2026-11-10"]
    assert found["by_cause"] == {"late_entry": 1, "whipsaw": 1, "deep_drawdown": 1}
    assert notes.read(first=date(2026, 11, 3))["total"] == 1
    assert [note["day"] for note in notes.read(cause="whipsaw")["notes"]] == ["2026-11-02"]
    assert set(notes.of_days(["2026-11-10", "2026-11-11"])) == {"2026-11-10"}
    # A line a note: what a calendar view reads later, never written again.
    lines = (tmp_path / "notes.jsonl").read_text().splitlines()
    assert len(lines) == 2 and json.loads(lines[0])["text"].startswith("Fell to")


@pytest.mark.parametrize("change, said", [
    ({"by": "operator"}, "written by Claude"),
    ({"causes": []}, "causes"),
    ({"causes": ["bad_luck"]}, "causes"),
    ({"causes": list(CAUSES[:6])}, "causes"),
    ({"text": "   "}, "Write what"),
    ({"text": "x" * 2001}, "2,000"),
    ({"text": "The key is sk-ant-api03-" + "a" * 40}, "shaped like"),
    ({"runs": ["last-week"]}, "runs"),
    ({"experiment": "exp-1"}, "experiment_id"),
    ({"task": "20261208"}, "task_id"),
    ({"window": "Day!"}, "window"),
])
def test_a_note_is_refused_in_words_for_what_it_may_not_say(tmp_path, change, said):
    notes = DayNotes(str(tmp_path))

    with pytest.raises(InvalidRequest, match=said):
        notes.add(**{**FINE, **change})
    assert notes.read()["total"] == 0


def test_the_notes_hold_a_number_at_most_and_a_line_cut_by_a_stop_loses_only_itself(tmp_path, monkeypatch):
    notes = DayNotes(str(tmp_path))
    notes.add(**FINE)
    with open(tmp_path / "notes.jsonl", "a", encoding="utf-8") as file:
        file.write('{"id": "n1234')
        file.write("\n")
    notes.add(**{**FINE, "day": date(2026, 11, 3)})

    assert notes.read()["total"] == 2
    monkeypatch.setattr(notes_module, "MOST_NOTES", 2)
    with pytest.raises(NotPossible, match="2 notes at most"):
        notes.add(**FINE)
    # Read in pages.
    assert notes.read(limit=1)["next_offset"] == 1 and notes.read(offset=1, limit=1)["next_offset"] is None
    with pytest.raises(InvalidRequest, match="cause is one of"):
        notes.read(cause="bad_luck")


def test_the_forms_of_what_a_note_rests_on_are_those_of_the_stores(tmp_path):
    from src.admin.agent.store import CONVERSATION_ID
    from src.admin.backtests import RUN_ID
    from src.admin.mcp_server.tools import day_map
    from src.research.experiments import ExperimentJournal

    assert notes_module.RUN.pattern == RUN_ID.pattern
    assert f"^{notes_module.TASK.pattern}$" == CONVERSATION_ID.pattern
    opened = ExperimentJournal(str(tmp_path / "journal.jsonl"), str(tmp_path / "lockbox.json")).new("T", "H", "F")
    assert notes_module.EXPERIMENT.fullmatch(opened["experiment"])
    # The tool names the causes it takes: the store's own.
    assert day_map.CAUSES == CAUSES
