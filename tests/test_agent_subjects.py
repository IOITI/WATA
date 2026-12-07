"""
What a conversation of the AI agent may be about besides a run or a script
(src/admin/agent/service.py): a position, a signal, a trading day, an incident
of the health. Each is checked and named when the conversation starts, and
shared with the model as its tools read it.
"""

import asyncio
import json

import pytest

from src.admin.agent.service import LOG_OF, RUN_DAY_ROWS, AgentService, _identity, _shared_run_day, _shared_trading
from src.admin.agent.settings import AgentSettings
from src.admin.agent.store import ConversationStore
from src.admin.agent.tools import ToolAnswer
from src.admin.errors import InvalidRequest
from tests.test_agent_loop import NOW, FakeBacktests, FakeProvider, FakeScripts, FakeTools, Published

SIGNAL = {"signal_uuid": "c0ffee", "action": "short", "position_id": 5001, "outcome": "executed"}


class Queries:
    """The research tools' named queries the service reads a subject with."""

    async def position_record(self, position_id):
        if position_id != "5001":
            return None
        return {"position": {"position_id": "5001", "action": "long", "instrument_name": "Turbo long US100 21000"},
                "orders": [], "requests": [], "requests_total": 0}

    async def journal_between(self, first, last):
        return [SIGNAL] if first.isoformat() == "2026-10-28" else []


@pytest.fixture
def agent(tmp_path):
    async def the_key():
        return "sk-ant-x"

    return AgentService(settings=AgentSettings(enabled=True), store=ConversationStore(str(tmp_path / "agent")),
                        provider=FakeProvider(), tools=FakeTools(), proposals=None, backtests=FakeBacktests(),
                        scripts=FakeScripts(), key=the_key, publish=Published(), clock=lambda: NOW, queries=Queries())


def started(agent, subject):
    return asyncio.run(agent.create(subject, "Why?", "10.8.0.2"))["subject"]


def test_a_position_a_signal_a_day_and_an_incident_are_named_when_asked_about(agent):
    assert started(agent, {"kind": "position", "id": "5001"}) == {
        "kind": "position", "id": "5001", "label": "long Turbo long US100 21000"}
    assert started(agent, {"kind": "signal", "id": "c0ffee", "day": "2026-10-28"}) == {
        "kind": "signal", "id": "c0ffee", "day": "2026-10-28", "label": "short signal of 2026-10-28"}
    assert started(agent, {"kind": "day", "id": "2026-10-28"})["label"] == "the day of 2026-10-28"
    assert started(agent, {"kind": "incident", "id": "position_monitor", "at": "2026-10-28 15:31"}) == {
        "kind": "incident", "id": "position_monitor", "at": "2026-10-28 15:31",
        "label": "position monitor at 2026-10-28 15:31 UTC"}


@pytest.mark.parametrize("subject, said", [
    ({"kind": "position", "id": "9"}, "no position 9"),
    ({"kind": "signal", "id": "c0ffee"}, "named with its day"),
    ({"kind": "signal", "id": "c0ffee", "day": "2026-10-27"}, "No signal c0ffee"),
    ({"kind": "day", "id": "28/10/2026"}, "A day is YYYY-MM-DD"),
    ({"kind": "incident", "id": "trader", "at": "15:31"}, "a moment"),
    ({"kind": "incident", "id": "../etc", "at": "2026-10-28 15:31"}, "a moment"),
    ({"kind": "order", "id": "1"}, "A conversation is about"),
])
def test_what_it_cannot_be_about_is_refused_before_anything_is_kept(agent, subject, said):
    with pytest.raises(InvalidRequest, match=said):
        started(agent, subject)
    assert agent.store.metas() == []


RUN = "20261027-101010-abcdef"


def test_a_day_of_a_run_is_named_with_the_run_and_told_apart_from_it(agent):
    assert started(agent, {"kind": "run", "id": RUN, "day": "2026-10-28"}) == {
        "kind": "run", "id": RUN, "day": "2026-10-28", "label": "Cross R60, Wed 28 Oct 2026"}
    assert started(agent, {"kind": "run", "id": RUN}) == {"kind": "run", "id": RUN, "label": "Cross R60"}
    assert _identity({"kind": "run", "id": RUN}) != _identity({"kind": "run", "id": RUN, "day": "2026-10-28"})
    for subject, said in (({"kind": "run", "id": RUN, "day": "2026-10-29"}, "not one of the run's days"),
                          ({"kind": "run", "id": RUN, "day": "28/10/2026"}, "YYYY-MM-DD"),
                          ({"kind": "run", "id": "20261027-101010-0000ff", "day": "2026-10-28"}, "no results yet")):
        with pytest.raises(InvalidRequest, match=said):
            started(agent, subject)


def test_a_day_of_a_run_is_shared_with_the_day_as_the_run_ran_it_and_its_picture():
    viewed = json.dumps({"ok": True, "view": {"rows": 120, "timezone": "Europe/Paris"}, "trades": [
        {"id": 1, "direction": "long", "in": "2026-10-28T07:16:00Z", "out": "2026-10-28T08:02:00Z", "result_percent": 2.4},
        {"id": 2, "direction": "short", "in": "2026-10-28T13:40:00Z", "out": "2026-10-28T14:05:00Z", "result_percent": -5.23,
         "exit_reason": "Stop loss hit"}]}, separators=(",", ":"))
    picture = ToolAnswer(viewed, picture=b"\x89PNG", picture_title="Cross v1 · 28 Oct")

    class Viewing(Session):
        async def call(self, name, arguments, request, **_):
            self.asked.append((name, arguments))
            return picture if name == "chart_view" else ToolAnswer(json.dumps({"tool": name}))

    session = Viewing(offered=("chart_view",))
    subject = {"kind": "run", "id": RUN, "day": "2026-10-28", "label": "Cross R60, Wed 28 Oct 2026"}

    text, pictures = asyncio.run(_shared_run_day(session, subject, 0, "Its settings: …"))

    assert session.asked == [("backtest_days", {"run_id": RUN, "day": "2026-10-28"}),
                             ("chart_view", {"run_id": RUN, "day": "2026-10-28", "rows": RUN_DAY_ROWS})]
    assert text.startswith("The operator shares a day of the backtest run Cross R60, Wed 28 Oct 2026")
    assert "The day as the run ran it" in text and viewed in text
    assert pictures == [(b"\x89PNG", "Cross v1 · 28 Oct", "chart_view")]
    # Its losing trades alone, each with the hours to zoom on in the trading timezone; its verdict goes on the run.
    assert "- #2 short 14:40-15:05, -5.23 %, Stop loss hit: zoom with start 14:25, end 15:20" in text
    assert "#1 long" not in text and f"A verdict on this day goes on the run (run:{RUN})" in text
    # Without chart_view (an agent of before), the day's line alone, and no picture.
    alone = asyncio.run(_shared_run_day(Session(offered=()), subject, 0, "Its settings: …"))
    assert isinstance(alone, str) and "The day among its days" in alone and "losing trades" not in alone


class Session:
    """The tools of a request, answering each call with what it was asked; the admin's reads it is given."""

    def __init__(self, answers=None, offered=("ops_health", "ops_logs", "ops_changes")):
        self.asked = []
        self.answers = answers or {}
        self.offered = offered

    def offers(self, name):
        return name in self.offered

    async def call(self, name, arguments, request, **_):
        self.asked.append((name, arguments))
        return ToolAnswer(self.answers.get(name, json.dumps({"tool": name})))


def shared(subject, answers=None, **given):
    session = Session(answers, **given)
    return asyncio.run(_shared_trading(session, subject, 0)), session.asked


def test_each_subject_is_shared_as_the_tools_read_it():
    text, asked = shared({"kind": "position", "id": "5001", "label": "long Turbo"})
    assert asked == [("data_position", {"position_id": "5001"})] and "the position long Turbo (5001)" in text

    text, asked = shared({"kind": "day", "id": "2026-10-28", "label": "the day of 2026-10-28"})
    assert [name for name, _ in asked] == ["data_trades", "data_signals", "data_orders"]
    assert "Its trades:" in text and "What Saxo refused:" in text

    listed = json.dumps({"items": [{"signal_uuid": "other"}, SIGNAL]})
    text, asked = shared({"kind": "signal", "id": "c0ffee", "day": "2026-10-28", "label": "short signal"},
                         {"data_signals": listed})
    assert asked[1] == ("data_position", {"position_id": "5001"}) and '"signal_uuid": "c0ffee"' in text

    text, asked = shared({"kind": "incident", "id": "trader", "at": "2026-10-28 15:31", "label": "trader at 15:31"})
    before = ("ops_changes", {"until": "2026-10-28 15:31", "hours": 2})
    assert asked == [("ops_health", {}), ("ops_logs", {"service": LOG_OF["trader"], "around": "2026-10-28 15:31",
                                                       "minutes": 15}), before]
    assert "What changed in the 2 hours before it:" in text
    # An entry of the health no log is kept for: its health and what changed before it.
    _, asked = shared({"kind": "incident", "id": "postgres", "at": "2026-10-28 15:31", "label": "postgres"})
    assert asked == [("ops_health", {}), before]
    # Without leave to read the logs, nor the changes: its health alone.
    _, asked = shared({"kind": "incident", "id": "trader", "at": "2026-10-28 15:31", "label": "trader"},
                      offered=("ops_health",))
    assert asked == [("ops_health", {})]



class PaperDays:
    """The backtests' paper days as the Performance page reads them: one day traded, one without an entry."""

    def get(self, run_id):
        return {"id": run_id, "name": "Cross R60"}

    def paper(self, *, with_reports=True):
        return {"rules": {}, "live": {
            "days": [{"day": "2026-10-28", "run_id": "20261028-220000-abcdef", "state": "done", "day_percent": -3.25,
                      "trades": 4, "outside": True},
                     {"day": "2026-10-27", "run_id": None, "state": "no_entry", "day_percent": 0.0, "trades": 0,
                      "outside": None}],
            "reference": {"run_id": "20261020-090000-fedcba", "name": "Replay of October", "days": 20}}}


def test_a_day_is_shared_with_how_it_traded_on_paper(agent):
    agent._backtests = PaperDays()

    assert asyncio.run(agent._paper_day("2026-10-28")) == (
        "Run 20261028-220000-abcdef (done): -3.25 % on 4 trades; the live reference is run 20261020-090000-fedcba "
        "(Replay of October): edge_watch says whether the live trades are what it led to expect. Its trades: "
        "backtest_trades of that run.")
    assert asyncio.run(agent._paper_day("2026-10-27")).startswith("No entry signal that day")
    assert asyncio.run(agent._paper_day("2026-10-26")).startswith("Not traded on paper")
    agent._backtests = None
    assert asyncio.run(agent._paper_day("2026-10-28")) == "Not known: backtests are switched off."

    text = asyncio.run(_shared_trading(Session(), {"kind": "day", "id": "2026-10-28", "label": "the day"}, 0,
                                       "No entry signal that day."))
    assert text.endswith("traded on paper under the live settings:\nNo entry signal that day.")


SESSION = {
    "day": "2026-11-24", "weekday": "Tuesday", "asset": "capital/US100", "us": "open", "window": "day",
    "windows": {"day": {"label": "Trading hours", "status": "typed", "type": {"shape": "trend_up", "direction": "up", "size": "expansion"}},
                "us": {"label": "US session", "status": "typed", "type": {"shape": "range", "direction": "up", "size": "normal"}}},
    "type": {"shape": "trend_up", "direction": "up", "size": "expansion"}, "status": "typed",
    "why": [{"shape": "trend_up", "direction": "up", "held": True, "checks": [["efficiency_walk", 3.4, "at_least", 2.0, True]]}],
    "figures": {"start": "2026-11-24T07:00:00Z", "open": 25000.0, "change_percent": 1.2, "range_percent": 1.6,
                "efficiency_walk": 3.4, "close_location": 0.97, "gap_percent": 0.4, "major_turns": 0},
    "against_the_sessions_before": {"relative_range": 1.7, "median_range_percent": 0.94, "sessions_before": 10, "reversals": 0},
    "known_at_open": {"gap": "gap_up", "gap_percent": 0.4, "weekday": "Tuesday",
                      "releases_scheduled": [{"event": "CPI", "time_new_york": "08:30", "at": "2026-11-24T13:30:00Z"}]},
    "results": [{"id": "real-f13986be5e9b", "name": "Kernel R60, real", "kind": "real", "percent": 2.8, "trades": 1, "wins": 1}],
    "untested": [{"id": "bbbbbbbbbbbb", "why": "outside its days"}],
    "after_its_first_minutes": [{"minutes": 60, "look": {"shape": "mixed", "size": "expansion", "direction": "up", "range_percent": 0.4},
                                 "ended": {"shape": "trend_up"}, "endings": {"size": {"sessions": 4}}, "worth": {"size": {"verdict": "too_few"}}}],
    "sessions_like_it": {"whole": {"twins": [{"day": "2026-11-05"}]}}, "note": "worth: walking forward…",
}
TABLES = {
    "shape": {"by": "shape", "rows": [{"id": "real-f13986be5e9b", "name": "Kernel R60, real", "all": {"n": 9, "mean": 0.4},
                                       "cells": {"trend_up": {"n": 3, "mean": 1.9, "up": 3, "down": 0, "too_few": True},
                                                 "range": {"n": 4, "mean": -0.8}}}]},
    "size": {"by": "size", "rows": [{"id": "real-f13986be5e9b", "name": "Kernel R60, real", "all": {"n": 9, "mean": 0.4},
                                      "cells": {"expansion": {"n": 5, "mean": 1.1, "up": 4, "down": 1}}}]},
}


class Days(Session):
    """A request whose market_days answers by part, as the tool does."""

    def __init__(self, session=None, refused=None, **given):
        super().__init__(**given)
        self.session, self.refused = SESSION if session is None else session, refused

    async def call(self, name, arguments, request, **_):
        if name != "market_days":
            return await super().call(name, arguments, request)
        self.asked.append((name, arguments))
        if self.refused:
            return ToolAnswer(self.refused, is_error=True)
        if arguments["part"] == "session":
            return ToolAnswer(json.dumps(self.session))
        return ToolAnswer(json.dumps(TABLES[arguments["by"]]))


DAY = {"kind": "day", "id": "2026-11-24", "label": "the day"}


def test_a_day_shares_the_session_it_was_and_what_each_row_made_on_such_sessions():
    session = Days(offered=("market_days",))
    text = asyncio.run(_shared_trading(session, DAY, 0))

    assert session.asked[3:] == [("market_days", {"part": "session", "day": "2026-11-24"}),
                                 ("market_days", {"part": "table", "by": "shape"}),
                                 ("market_days", {"part": "table", "by": "size"})]
    assert "The session it was (market_days: its type is known once it is over, and explains;" in text
    said = json.loads(text.split("could have been acted on):\n")[1].split("\n\n")[0])
    # Its types, why, what was known at its open and each row's result; a few of its figures, never all of them.
    assert said["type"] == {"shape": "trend_up", "direction": "up", "size": "expansion"} and said["why"][0]["held"]
    assert said["windows"]["us"]["type"]["shape"] == "range" and said["known_at_open"]["releases_scheduled"][0]["event"] == "CPI"
    assert said["figures"] == {"change_percent": 1.2, "range_percent": 1.6, "efficiency_walk": 3.4, "close_location": 0.97,
                               "gap_percent": 0.4}
    assert said["against_the_sessions_before"] == {"relative_range": 1.7, "median_range_percent": 0.94, "sessions_before": 10}
    assert said["after_its_first_minutes"] == [{"minutes": 60, "look": {"shape": "mixed", "size": "expansion", "direction": "up"}}]
    assert said["results"][0]["percent"] == 2.8 and said["untested"] == [{"id": "bbbbbbbbbbbb", "why": "outside its days"}]
    # The sessions like it, the counts and the tool's own note stay the tool's.
    assert not {"sessions_like_it", "note", "asset"} & set(said) and "endings" not in text and "twins" not in text
    # What each row made on such sessions, by its shape and by its size, each with its n and its every session beside.
    usual = json.loads(text.rsplit("its result is in):\n", 1)[1])
    assert set(usual) == {"shape_trend_up", "size_expansion"}
    assert usual["shape_trend_up"] == [{"id": "real-f13986be5e9b", "name": "Kernel R60, real",
                                        "on_such_sessions": {"n": 3, "mean": 1.9, "up": 3, "down": 0, "too_few": True},
                                        "on_all_its_sessions": {"n": 9, "mean": 0.4}}]
    assert usual["size_expansion"][0]["on_such_sessions"]["n"] == 5


def test_a_session_without_its_type_or_without_bars_is_said_as_it_is():
    under_way = {key: value for key, value in SESSION.items() if key not in ("type", "why")} | {"status": "in_progress"}
    session = Days(session=under_way, offered=("market_days",))
    text = asyncio.run(_shared_trading(session, DAY, 0))
    # No type yet: the session alone, and no table is asked.
    assert [arguments["part"] for name, arguments in session.asked if name == "market_days"] == ["session"]
    assert '"status":"in_progress"' in text and "What each row made" not in text

    session = Days(refused="No session of the index on 2026-11-24: a weekend, or a day it has no bar of", offered=("market_days",))
    text = asyncio.run(_shared_trading(session, DAY, 0))
    assert text.endswith("(not read: No session of the index on 2026-11-24: a weekend, or a day it has no bar of)")
    # An agent of before, without the tool: nothing of the session, and no call.
    _, asked = shared(DAY, offered=())
    assert [name for name, _ in asked] == ["data_trades", "data_signals", "data_orders"]


def test_a_day_of_a_run_shares_the_session_that_day_was_without_other_rows_results():
    session = Days(offered=("market_days",))
    subject = {"kind": "run", "id": RUN, "day": "2026-11-24", "label": "Cross R60, Tue 24 Nov 2026"}

    text = asyncio.run(_shared_run_day(session, subject, 0, "Its settings: …"))

    assert session.asked == [("backtest_days", {"run_id": RUN, "day": "2026-11-24"}),
                             ("market_days", {"part": "session", "day": "2026-11-24"})]
    assert "The session that day was (market_days:" in text and '"shape":"trend_up"' in text
    assert '"known_at_open"' in text and '"results"' not in text and "What each row made" not in text
    assert text.index("The session that day was") < text.index("A verdict on this day goes on the run")


def test_a_day_shares_each_live_rule_s_real_trades_beside_its_paper_day_and_its_backtest():
    rules = json.dumps({"rules": [{"id": "f13986be5e9b", "name": "Kernel R60", "mode": "live"},
                                  {"id": "0123456789ab", "name": "EMA", "mode": "shadow"}]})
    text, asked = shared({"kind": "day", "id": "2026-11-24", "label": "the day"}, {"rule_list": rules},
                         offered=("rule_live_check",))

    assert asked[3:] == [("rule_list", {}), ("rule_live_check", {"rule_id": "f13986be5e9b", "part": "day", "day": "2026-11-24"})]
    assert "The live rule 'Kernel R60' (f13986be5e9b): its real trades beside its paper day and its backtest:" in text
    # Without the tool (an agent of before), no rule is read.
    _, asked = shared({"kind": "day", "id": "2026-11-24", "label": "the day"}, {"rule_list": rules}, offered=())
    assert [name for name, _ in asked] == ["data_trades", "data_signals", "data_orders"]
