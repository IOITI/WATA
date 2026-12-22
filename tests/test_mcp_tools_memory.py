"""
The AI agent's memory as Claude reads and keeps it through the MCP endpoint
(src/admin/mcp_server/tools/memory.py), in process through the SDK's client:
the entries listed without their text, by kind, read whole with the reader
noted on them and nothing changed; Claude's own entries kept with
``memory_write`` under its token's name, from the revision read, never in a
locked entry nor while paused, a finding's review dated; and the agent told
them as Claude's.
"""

import asyncio
import dataclasses
import json

import pytest
from mcp import Client

from src.admin.agent.prompts import memory_changes, memory_index
from src.admin.agent_memory import Author, MemoryStore, stamp
from src.admin.errors import NotPossible
from src.admin.mcp_server.gate import CALLER
from src.admin.mcp_server.server import build_server
from src.admin.mcp_server.tokens import Caller
from tests.test_admin_backtests import NOW, config, scripts  # noqa: F401 (fixtures)
from tests.test_mcp_tools_read import journal, research  # noqa: F401 (fixtures)

OPERATOR = Author.operator("10.8.0.2")


@pytest.fixture
def memory(tmp_path):
    memory = MemoryStore(str(tmp_path / "agent" / "memory"), clock=lambda: NOW)
    memory.save(OPERATOR, "answer-short", kind="preference", description="The verdict first, five lines at most",
                body="The operator reads on a phone.", locked=True)
    memory.save(Author.agent("20261028-080000-a1b2c3", 0), "range-ticks", kind="lesson",
                description="R60 is 6 points on capital/US100, 0.06 on dukascopy/us100",
                body="Dukascopy's files hold thousandths: 6 points there are R6000.")
    return memory


def called(research, tool: str, arguments: dict, caller: str = "claude-mac"):
    async def calling():
        token = CALLER.set(Caller(name=caller, token_id="t1", expires_at=""))
        try:
            async with Client(build_server(research)) as client:
                result = await client.call_tool(tool, arguments)
                return result.content[0].text, result.is_error
        finally:
            CALLER.reset(token)

    return asyncio.run(calling())


def test_the_entries_are_listed_without_their_text_kind_by_kind(research, memory):
    research = dataclasses.replace(research, memory=memory)

    listed, error = called(research, "memory_list", {})
    lessons, _ = called(research, "memory_list", {"kind": "lesson"})
    wrong, refused = called(research, "memory_list", {"kind": "rumour"})

    assert not error
    said = json.loads(listed)
    assert [entry["name"] for entry in said["entries"]] == ["answer-short", "range-ticks"]
    assert said["entries"][0]["locked"] is True and said["entries"][0]["created_by"] == "operator"
    assert "body" not in said["entries"][0] and said["count"] == 2 and said["paused"] is None
    assert [entry["name"] for entry in json.loads(lessons)["entries"]] == ["range-ticks"]
    assert refused and "preference, lesson, finding, reference" in wrong


def test_a_pause_is_said_with_its_moment_never_the_operators_address(research, memory):
    research = dataclasses.replace(research, memory=memory)
    memory.set_pause(OPERATOR, True)

    listed, error = called(research, "memory_list", {})

    assert not error and set(json.loads(listed)["paused"]) == {"since"}
    assert "10.8.0.2" not in listed


def test_an_entry_is_read_whole_and_who_read_it_is_noted_without_a_change(research, memory):
    research = dataclasses.replace(research, memory=memory)
    seq = memory.seq()

    text, error = called(research, "memory_read", {"names": ["range-ticks", "nothing-here", "range-ticks"]})

    assert not error
    said = json.loads(text)
    assert [entry["name"] for entry in said["entries"]] == ["range-ticks"]
    assert said["entries"][0]["body"].startswith("Dukascopy's files") and said["entries"][0]["revision"] == 1
    assert said["unknown"] == ["nothing-here"]
    read = memory.entry("range-ticks")
    assert read["read_by"] == "claude-mac" and read["read_at"] and read["revision"] == 1
    assert memory.seq() == seq


def test_too_many_or_no_entries_at_once_and_a_server_without_a_memory_are_refused(research, memory):
    none, refused = called(research, "memory_list", {})
    many, too_many = called(dataclasses.replace(research, memory=memory), "memory_read",
                            {"names": [f"entry-{index}" for index in range(11)]})

    assert refused and "not kept on this server" in none
    assert too_many and "1 to 10" in many


class WritesForbidden(MemoryStore):
    """The memory, whose changes the endpoint must never reach."""

    def _forbidden(self, *args, **kwargs):
        raise AssertionError("The MCP endpoint changed the AI agent's memory")

    save = forget = restore = set_lock = set_pause = prune = _forbidden


def test_reading_the_memory_changes_nothing(research, memory):
    guarded = WritesForbidden(memory.root, clock=lambda: NOW)
    research = dataclasses.replace(research, memory=guarded)

    for tool, arguments in (("memory_list", {}), ("memory_list", {"kind": "preference"}),
                            ("memory_read", {"names": ["answer-short", "range-ticks"]})):
        text, error = called(research, tool, arguments)
        assert not error, text


# ── Claude's own entries ──

FINDING = {"name": "breakout-late-entries", "kind": "finding",
           "description": "Late range-breakout entries lose on back-and-forth days",
           "body": "Experiment e1a2b3c4, candidate 20261201-090000-abc123: on 14 back-and-forth days."}


def test_claude_keeps_an_entry_under_its_tokens_name_and_the_journal_says_so(research, memory):
    research = dataclasses.replace(research, memory=memory)

    text, error = called(research, "memory_write", {**FINDING, "review": {"status": "holds", "new_days": 12}})

    assert not error, text
    said = json.loads(text)
    assert said["created"] == "breakout-late-entries" and said["revision"] == 1
    entry = memory.entry("breakout-late-entries")
    assert entry["created_by"] == entry["updated_by"] == "claude"
    assert entry["created_via"] == entry["updated_via"] == "claude-mac" and entry["created_in"] is None
    assert entry["review"] == {"status": "holds", "new_days": 12, "at": stamp(NOW)[:10]}
    line = memory.history()[0]
    assert (line["action"], line["by"], line["via"], line["after"]["review"]["status"]) == (
        "created", "claude", "claude-mac", "holds")
    listed = json.loads(called(research, "memory_list", {"kind": "finding"})[0])["entries"][0]
    assert listed["created_via"] == "claude-mac" and listed["review"]["status"] == "holds"
    read = json.loads(called(research, "memory_read", {"names": ["breakout-late-entries"]})[0])["entries"][0]
    assert read["review"]["new_days"] == 12 and read["updated_via"] == "claude-mac"


def test_a_change_is_made_from_the_revision_read_and_keeps_the_last_review(research, memory):
    research = dataclasses.replace(research, memory=memory)
    called(research, "memory_write", {**FINDING, "review": {"status": "holds", "new_days": 12}})

    again, refused = called(research, "memory_write", FINDING)
    stale, stale_refused = called(research, "memory_write", {**FINDING, "body": "Older.", "revision": 4})
    changed, error = called(research, "memory_write", {**FINDING, "body": "On 20 days now.", "revision": 1})
    reviewed, _ = called(research, "memory_write", {**FINDING, "body": "On 20 days now.", "revision": 2,
                                                    "review": {"status": "weakening", "new_days": 8}})
    same, _ = called(research, "memory_write", {**FINDING, "body": "On 20 days now.", "revision": 3})

    assert refused and "named 'breakout-late-entries' already" in again
    assert stale_refused and "changed since it was read" in stale
    assert not error and json.loads(changed)["changed"] == "breakout-late-entries"
    assert memory.entry("breakout-late-entries")["review"]["status"] == "weakening"
    assert json.loads(reviewed)["revision"] == 3 and json.loads(same) == {"unchanged": "breakout-late-entries",
                                                                          "revision": 3}
    assert [line["action"] for line in reversed(memory.history())][-3:] == ["created", "changed", "changed"]


def test_a_locked_entry_a_pause_a_secret_and_a_review_off_a_finding_are_refused(research, memory):
    research = dataclasses.replace(research, memory=memory)
    locked, locked_refused = called(research, "memory_write", {
        "name": "answer-short", "kind": "preference", "description": "Longer answers", "body": "Write more.",
        "revision": 1})
    secret, secret_refused = called(research, "memory_write", {
        **FINDING, "body": "The key is sk-ant-api03-" + "x" * 40})
    lesson, lesson_refused = called(research, "memory_write", {
        "name": "a-lesson", "kind": "lesson", "description": "A lesson", "body": "Text.",
        "review": {"status": "holds", "new_days": 3}})
    status, status_refused = called(research, "memory_write", {**FINDING, "review": {"status": "fine", "new_days": 3}})
    memory.set_pause(OPERATOR, True)
    paused, paused_refused = called(research, "memory_write", FINDING)

    assert locked_refused and "locked by the operator" in locked
    assert secret_refused and "looks like a secret" in secret
    assert lesson_refused and "Only a finding has a review" in lesson
    assert status_refused and "holds, weakening, doubtful, too_few_days" in status
    assert paused_refused and "paused the memory's changes" in paused
    assert [entry["name"] for entry in memory.entries()] == ["answer-short", "range-ticks"]


def test_claude_forgets_locks_and_pauses_nothing():
    claude = Author.claude("desktop")
    store = MemoryStore("/nonexistent", clock=lambda: NOW)

    for change in (lambda: store.forget(claude, "range-ticks", revision=1), lambda: store.set_lock(claude, "x", True),
                   lambda: store.set_pause(claude, True), lambda: store.restore(claude, 1)):
        with pytest.raises(NotPossible):
            change()


def test_the_agent_is_told_claudes_entries_and_changes_as_claudes(research, memory):
    research = dataclasses.replace(research, memory=memory)
    seq = memory.seq()
    called(research, "memory_write", FINDING)

    index = memory_index(memory.entries(), None)
    changes = memory_changes(memory.changes_since(seq, "20261028-080000-a1b2c3"))

    assert "breakout-late-entries: Late range-breakout entries lose on back-and-forth days (Claude's, from outside WATA" in index
    assert "range-ticks: R60 is 6 points on capital/US100, 0.06 on dukascopy/us100 (yours" in index
    assert changes == ("Your memory changed since your last request:\n- Claude, from outside WATA, saved "
                       "breakout-late-entries: Late range-breakout entries lose on back-and-forth days")
