"""
Notes on the sessions of the Market days page: why a day failed or worked for a strategy, written by Claude (through
the MCP endpoint, ``claude:<its token's name>``) or by the AI agent (``agent:<conversation>``) as they analyse it, and
read by both, and by a calendar to come. One line of JSON a note in ``<backtests_path>/market_days/notes.jsonl``,
appended, never changed nor removed: a note that turns out wrong is answered by a later one.

A note says its day, the window it is about, its causes from a fixed list (so that days can be counted by cause),
its words, and what it rests on: runs, an experiment, a research task, each checked by its form. A note's words reach
the AI agent, and so Anthropic: a text that holds the shape of a secret is refused, as the memory refuses it. The
lock box's days are never noted (``locked``, the service's check), nor a day that is not a session of the index.
"""

import json
import os
import re
import secrets
import threading
from datetime import date, datetime, timezone

from src.admin.errors import InvalidRequest, NotPossible
from src.logging_helper.redaction import redact

FILE = "notes.jsonl"
MOST_NOTES = 10_000
MOST_CHARACTERS = 2_000
MOST_CAUSES = 5
MOST_RUNS = 10
MOST_LISTED = 100
CAUSES = (
    "late_entry", "early_exit", "stop_tight", "stop_wide", "whipsaw", "against_trend", "gap", "release", "no_signal",
    "overtrading", "spread", "unpriced", "knock_out", "streak", "deep_drawdown", "one_trade", "worked", "other",
)
# The forms of what a note rests on: a run (src/admin/backtests.py's RUN_ID), an experiment of the journal
# (src/research/experiments.py: six hexadecimal digits), a research task's conversation (CONVERSATION_ID of
# src/admin/agent/store.py). tests/test_market_day_notes.py holds them to those.
RUN = re.compile(r"\d{8}-\d{6}-[0-9a-f]{6}")
EXPERIMENT = re.compile(r"[0-9a-f]{6}")
TASK = re.compile(r"\d{8}-\d{6}-[0-9a-f]{6}")
BY = re.compile(r"(claude:[a-z0-9][a-z0-9-]{0,39}|agent:\d{8}-\d{6}-[0-9a-f]{6})")
WINDOW = re.compile(r"[a-z0-9_]{1,24}")


def _utc_now() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


class DayNotes:
    """The notes, kept in one file: appended under a lock, read whole (and kept while the file stays the same)."""

    def __init__(self, folder: str, now=_utc_now):
        self._path = os.path.join(folder, FILE)
        self._now = now
        self._lock = threading.Lock()
        self._kept: tuple[tuple[int, int], list[dict]] | None = None

    def _read(self) -> list[dict]:
        try:
            seen = os.stat(self._path)
        except FileNotFoundError:
            return []
        key = (seen.st_size, seen.st_mtime_ns)
        if self._kept is not None and self._kept[0] == key:
            return self._kept[1]
        notes = []
        with open(self._path, encoding="utf-8") as file:
            for line in file:
                try:
                    note = json.loads(line)
                except ValueError:
                    # A line cut by a stop: the notes before and after it are read.
                    continue
                if isinstance(note, dict) and note.get("id") and note.get("day"):
                    notes.append(note)
        self._kept = (key, notes)
        return notes

    def read(self, *, first: date | None = None, last: date | None = None, days: list[str] | None = None,
             cause: str | None = None, offset: int = 0, limit: int = MOST_LISTED) -> dict:
        """The notes of a period, of some days or of a cause, oldest day first and in the order written."""
        if cause is not None and cause not in CAUSES:
            raise InvalidRequest(f"cause is one of {', '.join(CAUSES)}")
        if first is not None and last is not None and last < first:
            raise InvalidRequest("The period ends before it starts")
        wanted = set(days) if days is not None else None
        with self._lock:
            notes = list(self._read())
        found = [note for note in notes
                 if (first is None or note["day"] >= first.isoformat()) and (last is None or note["day"] <= last.isoformat())
                 and (wanted is None or note["day"] in wanted) and (cause is None or cause in note.get("causes", []))]
        found.sort(key=lambda note: note["day"])
        offset, limit = max(0, int(offset)), max(1, min(int(limit), MOST_LISTED))
        listed = found[offset:offset + limit]
        return {"total": len(found), "offset": offset, "notes": listed,
                "next_offset": offset + limit if offset + limit < len(found) else None,
                "by_cause": {name: count for name in CAUSES
                             if (count := sum(name in note.get("causes", []) for note in found))}}

    def of_days(self, days: list[str]) -> dict[str, list[dict]]:
        """The notes of each of ``days``, as a day's answer gives them."""
        with self._lock:
            notes = list(self._read())
        wanted, found = set(days), {}
        for note in notes:
            if note["day"] in wanted:
                found.setdefault(note["day"], []).append(note)
        return found

    def add(self, *, by: str, day: date, window: str, causes: list[str], text: str, runs: list[str] | None = None,
            experiment: str | None = None, task: str | None = None) -> dict:
        """A note kept; refused in words for what it may not say. The caller checked the day is a session, not locked."""
        if not BY.fullmatch(str(by or "")):
            raise InvalidRequest("A note is written by Claude (claude:<token>) or by the AI agent (agent:<conversation>)")
        if not WINDOW.fullmatch(str(window or "")):
            raise InvalidRequest("window is a window's name: day, before_us, us")
        causes = list(dict.fromkeys(causes or []))
        if not 1 <= len(causes) <= MOST_CAUSES or any(cause not in CAUSES for cause in causes):
            raise InvalidRequest(f"causes: one to {MOST_CAUSES} of {', '.join(CAUSES)}")
        text = str(text or "").strip()
        if not text:
            raise InvalidRequest("Write what the note says")
        if len(text) > MOST_CHARACTERS:
            raise InvalidRequest(f"A note holds {MOST_CHARACTERS:,} characters at most")
        if redact(text) != text:
            raise InvalidRequest("A note holds nothing shaped like a key, a token or a password")
        runs = list(dict.fromkeys(runs or []))
        if len(runs) > MOST_RUNS or not all(RUN.fullmatch(str(run)) for run in runs):
            raise InvalidRequest(f"runs: up to {MOST_RUNS} backtests' ids (YYYYMMDD-HHMMSS-xxxxxx)")
        if experiment and not EXPERIMENT.fullmatch(experiment):
            raise InvalidRequest("experiment_id is an experiment's id, as exp_new gave it")
        if task and not TASK.fullmatch(task):
            raise InvalidRequest("task_id is a research task's id, as task_get gives it")
        note = {
            "id": "n" + secrets.token_hex(4), "at": self._now(), "by": by, "day": day.isoformat(), "window": window,
            "causes": causes, "text": text, "runs": runs, "experiment": experiment or None, "task": task or None,
        }
        with self._lock:
            if len(self._read()) >= MOST_NOTES:
                raise NotPossible(f"The day notes hold {MOST_NOTES:,} notes at most: none is removed, ask the operator")
            os.makedirs(os.path.dirname(self._path), exist_ok=True)
            with open(self._path, "a", encoding="utf-8") as file:
                file.write(json.dumps(note, ensure_ascii=False, separators=(",", ":")) + "\n")
            self._kept = None
        return note
