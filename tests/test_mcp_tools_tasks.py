"""
The research tasks through the MCP endpoint (src/admin/mcp_server/tools/tasks.py, the AI agent's service behind them):
made, read, noted, taken and concluded as Claude's, its backtests and experiments naming the task, its budget never
passed, and never a request of the Claude API.
"""

import asyncio
import json
from dataclasses import replace
from types import SimpleNamespace

import pytest
from mcp import Client

from src.admin.agent.store import ConversationStore
from src.admin.mcp_server.facade import _task_work
from src.admin.mcp_server.gate import CALLER
from src.admin.mcp_server.server import build_server
from tests.test_admin_backtests import config, folder_of, scripts  # noqa: F401 (fixtures)
from tests.test_agent_loop import FakeProvider
from tests.test_agent_tasks import agent_of
from tests.test_mcp_tools_read import SUMMARY, TRADES, answer, finished_run, journal, refusal, research  # noqa: F401
from tests.test_mcp_tools_write import request_of

GOAL = {"goal": "Reach 3 % a day without a deep drawdown", "backtests": 3, "hours": 10}


class FakeTeller:
    def __init__(self):
        self.asked = []

    def add(self, conversation_id, kind, **_):
        self.asked.append((conversation_id, kind))


@pytest.fixture
def provider():
    """The Claude API: any request of it fails the test."""
    return FakeProvider()


@pytest.fixture
def agent(tmp_path, provider, research):
    agent, _ = agent_of(ConversationStore(str(tmp_path / "agent")), provider)
    agent._backtests = research.backtests
    return agent


@pytest.fixture
def teller():
    return FakeTeller()


@pytest.fixture
def tasked(research, agent, teller):
    """The endpoint's services with the AI agent on: its research tasks within Claude's reach."""
    return replace(research, tasks=_task_work(SimpleNamespace(agent=agent, teller=teller)))


@pytest.fixture
def caller():
    token = CALLER.set(SimpleNamespace(name="claude-mac", token_id="t1", expires_at=""))
    yield "claude-mac"
    CALLER.reset(token)


def at_once(research, *calls):
    """Tools called together, as Claude may: each one's answer, or its refusal."""

    async def calling():
        async with Client(build_server(research)) as client:
            results = await asyncio.gather(*(client.call_tool(name, arguments) for name, arguments in calls))
            return [(result.content[0].text, result.is_error) for result in results]

    return asyncio.run(calling())


def test_a_task_is_made_worked_and_concluded_from_outside(tmp_path, tasked, scripts, agent, provider, caller):
    made = answer(tasked, "task_new", GOAL)
    experiment = answer(tasked, "exp_new", {"title": "A tighter stop", "hypothesis": "A stop of -8 % halves the fall",
                                            "family": "stops", "task_id": made["id"]})["id"]
    run = answer(tasked, "backtest_start", {"experiment_id": experiment, "request": request_of(scripts),
                                            "task_id": made["id"]})
    noted = answer(tasked, "task_note", {"task_id": made["id"], "text": "Iteration 1: the stop at -8 %."})
    whole = answer(tasked, "task_get", {"task_id": made["id"]})
    done = answer(tasked, "task_done", {"task_id": made["id"], "conclusion": "It holds on 2 days: too few.",
                                        "runs_kept": [run["id"]], "next_steps": "Wait for 20 days."})

    assert made["worker"] == "claude" and made["claude"]["via"] == made["by"].split(":")[1] == "claude-mac"
    assert run["task"]["backtests_used"] == 1 and run["task"]["backtests_left"] == 2 and run["task"]["hours_left"] == 10
    assert noted["backtests_left"] == 2 and noted["notes"] == 1
    assert whole["claude_runs"] == [run["id"]] and [each["id"] for each in whole["experiments"]] == [experiment]
    assert whole["notes"][0]["text"] == "Iteration 1: the stop at -8 %."
    assert done["state"] == "done" and done["conclusion"]["by"] == "claude:claude-mac"
    # The experiment names its task, and the run its maker, as every run of Claude's.
    assert tasked.journal.get(experiment)["task"] == made["id"]
    request = json.loads((folder_of(tmp_path, run["id"]) / "request.json").read_text())
    assert (request["made_via"], request["experiment"]) == ("claude-mac", experiment)
    assert provider.asked == []


def test_two_backtests_asked_at_once_never_pass_the_budget(tasked, scripts, agent):
    made = answer(tasked, "task_new", {**GOAL, "backtests": 1})["id"]
    experiment = answer(tasked, "exp_new", {"title": "One left", "hypothesis": "h", "family": "f", "task_id": made})["id"]
    asked = ("backtest_start", {"experiment_id": experiment, "request": request_of(scripts), "task_id": made})

    results = at_once(tasked, asked, asked, asked)

    taken = [json.loads(text) for text, refused in results if not refused]
    refused = [text for text, was_refused in results if was_refused]
    assert len(taken) == 1 and taken[0]["task"]["backtests_left"] == 0
    assert len(refused) == 2 and all("The task's 1 backtests are used" in text for text in refused)
    assert agent.claude_task(made)["backtests_used"] == 1 and len(tasked.backtests.run_ids()) == 1


def test_a_run_made_from_another_counts_and_one_refused_does_not(tmp_path, tasked, scripts, agent):
    run_id = finished_run(tmp_path, tasked, scripts, {"summary.json": SUMMARY, "trades.json": TRADES})
    made = answer(tasked, "task_new", GOAL)["id"]
    experiment = answer(tasked, "exp_new", {"title": "Stress it", "hypothesis": "h", "family": "f", "task_id": made})["id"]
    asked = {"run_id": run_id, "experiment_id": experiment, "task_id": made}

    assert "kind is one of" in refusal(tasked, "backtest_derive", {**asked, "kind": "everything"})
    assert "Name the parameter" in refusal(tasked, "backtest_derive", {**asked, "kind": "neighbours"})
    assert agent.claude_task(made)["backtests_used"] == 0
    stress = answer(tasked, "backtest_derive", {**asked, "kind": "stress"})

    assert stress["task"]["backtests_used"] == 1 and agent.claude_task(made)["claude_runs"] == [stress["id"]]


def test_a_run_without_a_task_is_asked_as_before(tasked, scripts):
    experiment = answer(tasked, "exp_new", {"title": "Alone", "hypothesis": "h", "family": "f"})["id"]

    run = answer(tasked, "backtest_start", {"experiment_id": experiment, "request": request_of(scripts)})

    assert "task" not in run and tasked.journal.get(experiment)["task"] is None


def test_a_task_of_the_agents_takes_nothing_of_claudes_before_it_is_taken(tasked, scripts, agent):
    async def the_agents():
        return await agent.create_task("The agent's own", None, None, {"usd": 1, "backtests": 2, "hours": 1})

    agents = asyncio.run(the_agents())["id"]
    agent.store.update_meta(agents, status="idle")
    experiment = answer(tasked, "exp_new", {"title": "x", "hypothesis": "h", "family": "f"})["id"]
    asked = {"experiment_id": experiment, "request": request_of(scripts), "task_id": agents}

    assert "take it first" in refusal(tasked, "backtest_start", asked)
    assert "take it first" in refusal(tasked, "exp_new", {"title": "y", "hypothesis": "h", "family": "f", "task_id": agents})
    assert answer(tasked, "task_take", {"task_id": agents})["now"] is True
    assert answer(tasked, "backtest_start", asked)["task"]["backtests_left"] == 1


def test_the_tasks_are_listed_with_what_one_may_ask(tasked):
    first = answer(tasked, "task_new", GOAL)["id"]

    listed = answer(tasked, "task_get")

    assert listed["total"] == 1 and listed["tasks"][0]["id"] == first
    assert listed["a_task_may_ask"] == {"backtests": 40, "hours": 12, "usd": 20}
    assert "No research task" in refusal(tasked, "task_get", {"task_id": "20261028-080000-ffffff"})
    assert "part is one of" in refusal(tasked, "task_get", {"task_id": first, "part": "all"})


def test_concluding_says_which_hypotheses_the_queue_took(research, agent, tmp_path, monkeypatch):
    from src.admin import research_queue
    from src.admin.agent_routines import Routines
    from src.admin.research_queue import ResearchQueue

    monkeypatch.setattr(research_queue, "AGENT_WAITING", 1)
    queue = ResearchQueue(str(tmp_path / "agent"))
    routines = Routines.__new__(Routines)
    routines._queue, routines._journal, routines._clock = queue, None, agent._clock
    agent.on_task_ended(routines.task_ended)
    tasked = replace(research, tasks=_task_work(SimpleNamespace(agent=agent, teller=None, research_queue=queue)))
    made = answer(tasked, "task_new", GOAL)["id"]
    hypotheses = [{"title": title, "hypothesis": "It holds on later days", "family": "stops"} for title in ("First", "Second")]

    done = answer(tasked, "task_done", {"task_id": made, "conclusion": "Not yet.", "next_hypotheses": hypotheses})
    without = answer(tasked, "task_done", {"task_id": answer(tasked, "task_new", GOAL)["id"], "conclusion": "Nothing."})

    assert (done["queued"], done["not_queued"]) == (["First"], ["Second"]) and "tell the operator" in done["note"]
    assert [item["title"] for item in queue.load()["items"]] == ["First"]
    assert without["queued"] == [] and "not_queued" not in without


def test_a_task_is_told_on_telegram_only_when_asked(tasked, teller):
    answer(tasked, "task_new", GOAL)
    assert teller.asked == []

    made = answer(tasked, "task_new", {**GOAL, "tell": True})

    assert teller.asked == [(made["id"], "task")]


@pytest.mark.parametrize("tool,arguments", [
    ("task_get", {}),
    ("task_new", GOAL),
    ("task_note", {"task_id": "20261028-080000-ffffff", "text": "x"}),
    ("task_take", {"task_id": "20261028-080000-ffffff"}),
    ("task_done", {"task_id": "20261028-080000-ffffff", "conclusion": "x"}),
    ("exp_new", {"title": "x", "hypothesis": "h", "family": "f", "task_id": "20261028-080000-ffffff"}),
])
def test_without_the_ai_agent_there_is_no_task(research, tool, arguments):
    assert "need WATA's AI agent switched on" in refusal(research, tool, arguments)


def test_the_agent_is_not_offered_them(tasked):
    from src.admin.agent.tools import AGENT_TOOLS, _definition

    async def listed():
        async with Client(build_server(tasked)) as client:
            return {tool.name: tool for tool in (await client.list_tools()).tools}

    tools = asyncio.run(listed())

    assert not {"task_get", "task_new", "task_note", "task_take", "task_done"} & set(AGENT_TOOLS)
    for name in ("backtest_start", "backtest_derive", "exp_new"):
        assert "task_id" in tools[name].input_schema["properties"]
        assert "task_id" not in _definition(tools[name])["input_schema"]["properties"], name
