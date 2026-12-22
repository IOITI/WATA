"""
A research task worked from either side (src/admin/agent/shared_tasks.py): by Claude from outside WATA, which never
asks the Claude API, and by the agent; one at a time, on one budget of backtests, handed over between two requests.
"""

import asyncio

import pytest

from src.admin.agent.provider import NoKey
from src.admin.agent.shared_tasks import CLAUDE_GRACE_SECONDS, MAX_CLAUDE_WORKING, MAX_NOTE, MAX_NOTES, worker_of
from src.admin.mcp_server.budget import CONTEXT_CHARS, compact
from src.admin.agent.store import ConversationStore, stamp
from src.admin.errors import InvalidRequest, NotPossible
from src.admin.research_queue import ResearchQueue
from tests.test_agent_loop import NOW, FakeProvider, FakeTools, answer, call, settled, text
from tests.test_agent_tasks import BUDGET, Clock, agent_of, asked_text, until_the_task_ends

VIA = "claude-mac"
RUN = "20261029-080000-aaaaaa"
OTHER_RUN = "20261029-090000-bbbbbb"


@pytest.fixture
def store(tmp_path):
    return ConversationStore(str(tmp_path / "agent"))


async def worked(agent, seconds=0.1):
    """The agent's worker beside, for a moment: its start's recovery, and whatever it would ask."""
    worker = asyncio.create_task(agent.run())
    await asyncio.sleep(seconds)
    return worker


def new_task(agent, **changes):
    given = {"goal": "Reach 3 % a day without a deep drawdown", "backtests": 40, "hours": 10, **changes}
    return agent.new_claude_task(given["goal"], given["backtests"], given["hours"], VIA,
                                 usd=given.get("usd", 0), follows=given.get("follows"))


# ── made and worked by Claude ──


def test_a_task_of_claudes_shows_with_the_agents_and_asks_nothing_of_the_api(store):
    provider = FakeProvider()
    agent, _ = agent_of(store, provider)

    async def scenario():
        made = new_task(agent)
        # The admin starts again: its recovery leaves Claude's task alone.
        worker = await worked(agent)
        worker.cancel()
        return made

    made = asyncio.run(scenario())

    meta = store.meta(made["id"])
    assert provider.asked == [] and meta["status"] == "idle" and (meta["request"], meta["requests"]) == (-1, 0)
    assert meta["task"]["worker"] == "claude" and meta["by"] == "claude:claude-mac"
    assert made["budget"] == {"usd": 0.0, "backtests": 40, "hours": 10.0} and made["backtests_left"] == 40
    assert made["hours_left"] == 10.0 and "task_note" in made["next"]
    shown = agent.conversation(made["id"])
    assert shown["requests"] == [] and [line["event"] for line in shown["claude_work"]] == ["took"]
    listed = agent.claude_tasks()
    assert listed["total"] == 1 and listed["tasks"][0]["worker"] == "claude"
    # What a task may ask on this admin, said before Claude proposes a budget.
    assert listed["a_task_may_ask"] == {"backtests": 40, "hours": 12.0, "usd": 20.0}
    assert [entry["id"] for entry in agent.conversations()] == [made["id"]]


def test_claudes_runs_are_counted_before_and_after_each_is_asked(store):
    agent, _ = agent_of(store, FakeProvider())
    made = new_task(agent, backtests=2)["id"]

    first = agent.claude_room(made, VIA)
    after = agent.claude_ran(made, RUN, "backtest_start", VIA)
    agent.claude_ran(made, OTHER_RUN, "backtest_derive", VIA)

    assert first["backtests_left"] == 2
    assert after == {"task": made, "backtests_used": 1, "backtests_left": 1, "deadline": stamp(NOW + 36_000),
                     "hours_left": 10.0}
    with pytest.raises(NotPossible, match="2 backtests are used"):
        agent.claude_room(made, VIA)
    # An experiment opened for the task asks no backtest: it is still taken.
    assert agent.claude_room(made, VIA, backtest=False)["backtests_left"] == 0
    whole = agent.claude_task(made)
    assert whole["claude_runs"] == [RUN, OTHER_RUN] and whole["backtests_used"] == 2
    # Each is an artefact of the task, as the agent's runs are.
    assert [(entry["kind"], entry["id"], entry["by"]) for entry in store.artefacts()
            if entry["conversation"] == made] == [("run", RUN, "claude:claude-mac"), ("run", OTHER_RUN, "claude:claude-mac")]


def test_the_notes_are_paged_and_the_newest_come_with_the_task(store):
    agent, _ = agent_of(store, FakeProvider())
    made = new_task(agent)["id"]
    for number in range(10):
        left = agent.claude_note(made, f"Iteration {number}", VIA)
    assert (left["notes"], left["backtests_left"], left["hours_left"]) == (10, 40, 10.0)

    whole = agent.claude_task(made)
    first = agent.claude_task(made, "notes")
    rest = agent.claude_task(made, "notes", first["next_offset"])

    assert [note["text"] for note in whole["notes"]] == ["Iteration 9", "Iteration 8", "Iteration 7"]
    assert whole["notes_total"] == 10 and whole["goal"] == "Reach 3 % a day without a deep drawdown"
    assert (first["total"], len(first["notes"]), first["next_offset"]) == (10, 8, 8)
    assert [note["text"] for note in rest["notes"]] == ["Iteration 1", "Iteration 0"] and rest["next_offset"] is None


@pytest.mark.parametrize("note,said", [
    ("", "Write what the note says"),
    ("x" * (MAX_NOTE + 1), "4,000 characters at most"),
    ("the key is sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789", "nothing shaped like a key"),
])
def test_a_note_that_says_nothing_too_much_or_a_secret_is_refused(store, note, said):
    agent, _ = agent_of(store, FakeProvider())
    made = new_task(agent)["id"]

    with pytest.raises(InvalidRequest, match=said):
        agent.claude_note(made, note, VIA)


@pytest.mark.parametrize("changes,said", [
    ({"backtests": -1}, "backtests are from 0"),
    ({"backtests": 10_000}, "max_task_backtests"),
    ({"backtests": True}, "backtests are from 0"),
    ({"hours": 0.1}, "hours are from 0.5"),
    ({"hours": 10_000}, "max_task_hours"),
    ({"usd": 0.2}, r"0, or from \$0.50"),
    ({"goal": "  "}, "Ask the agent something"),
    ({"follows": "not-an-id"}, "A task's id is its conversation's"),
    ({"follows": "20261028-080000-ffffff"}, "No research task"),
])
def test_a_task_outside_the_admins_limits_is_refused_and_nothing_is_made(store, changes, said):
    agent, _ = agent_of(store, FakeProvider())

    with pytest.raises(InvalidRequest, match=said):
        new_task(agent, **changes)

    assert store.metas() == []


# ── one worker at a time ──


def test_claude_takes_a_task_once_the_agents_request_under_way_ends(store):
    provider = FakeProvider(answer(call("status", "s"), stop="tool_use"), answer(text("A first look, read.")))
    seen = {}

    def take_it(_):
        # While the agent's request works: Claude asks for the task, and reads it.
        seen["took"] = agent.claude_take(seen["id"], VIA)
        seen["during"] = agent.claude_task(seen["id"])

    agent, _ = agent_of(store, provider, tools=FakeTools(on_call=take_it))

    async def scenario():
        worker = asyncio.create_task(agent.run())
        meta = await agent.create_task("Find whether a slower line holds", None, None, BUDGET)
        seen["id"] = meta["id"]
        for _ in range(500):
            if worker_of(store.meta(meta["id"])["task"]) == "claude" and store.meta(meta["id"])["status"] == "idle":
                break
            await asyncio.sleep(0.01)
        # Time for a next request, were one asked.
        await asyncio.sleep(0.05)
        worker.cancel()
        return meta["id"]

    task_id = asyncio.run(scenario())
    took, during = seen["took"], seen["during"]

    assert took["now"] is False and during["worker"] == "agent" and during["handover"]["via"] == VIA
    assert "once the agent's request under way ends" in during["next"]
    # The request ended as it would have; none followed it.
    assert len(provider.asked) == 2 and store.meta(task_id)["request"] == 0
    task = store.meta(task_id)["task"]
    assert (task["worker"], task["claude"]["via"], "handover" in task) == ("claude", VIA, False)
    assert agent.claude_room(task_id, VIA)["backtests_left"] == 10


def taken_during(store, *answers, budget=BUDGET, tool="status"):
    """A task of the agent's Claude asks for while its first request works; the task once it settled."""
    provider, seen = FakeProvider(*answers), {}
    agent, published = agent_of(store, provider, tools=FakeTools(
        on_call=lambda name: seen.setdefault("took", agent.claude_take(seen["id"], VIA))))

    async def scenario():
        worker = asyncio.create_task(agent.run())
        meta = await agent.create_task("Look at the exits", None, None, budget)
        seen["id"] = meta["id"]
        await settled(agent, meta["id"])
        await asyncio.sleep(0.05)
        worker.cancel()
        return meta["id"]

    task_id = asyncio.run(scenario())
    assert seen["took"]["now"] is False
    return agent, published, provider, store.meta(task_id)


def test_the_agents_dollars_spent_do_not_end_a_task_claude_asked_for(store):
    dear = {"input_tokens": 300_000, "output_tokens": 20_000}

    agent, _, provider, meta = taken_during(store, answer(call("status", "s"), stop="tool_use"),
                                            answer(text("A long look."), usage=dear),
                                            budget={"usd": 0.5, "backtests": 3, "hours": 1})

    # Without Claude it would have ended there: "its budget of $0.50 is spent".
    assert meta["cost_usd"] > 0.5 and meta["task"]["state"] == "working" and meta["task"]["worker"] == "claude"
    assert agent.claude_room(meta["id"], VIA)["backtests_left"] == 3


def test_a_question_the_agent_asked_as_claude_took_the_task_is_claudes_to_ask(store):
    agent, published, _, meta = taken_during(
        store, answer(call("ask_operator", "q", question="Which risk?", why="Two hold", choices=["1 %", "2 %"]),
                      stop="tool_use"), answer(text("I asked.")))

    assert meta["task"]["worker"] == "claude" and not meta["task"].get("question")
    whole = agent.claude_task(meta["id"])
    assert whole["agent_asked"] == {"question": "Which risk?", "choices": ["1 %", "2 %"], "why": "Two hold"}
    # Nobody else is asked: no question on the pages nor on Telegram.
    assert "agent_question" not in [event["type"] for event in published.events] and agent.waiting_questions() == []


def test_a_request_that_concludes_the_task_leaves_nothing_to_take(store):
    _, _, _, meta = taken_during(store, answer(call("task_done", "d", conclusion="No edge."), stop="tool_use"),
                                 answer(text("Done.")))

    assert meta["task"]["state"] == "done" and meta["task"]["conclusion"]["conclusion"] == "No edge."
    assert "handover" not in meta["task"] and worker_of(meta["task"]) == "agent"


def test_a_task_whose_request_failed_is_taken_at_once_and_its_retry_refused(store):
    provider = FakeProvider(NoKey())
    agent, _ = agent_of(store, provider)

    async def scenario():
        worker = asyncio.create_task(agent.run())
        meta = await agent.create_task("Look at the exits", None, None, BUDGET)
        await settled(agent, meta["id"])
        worker.cancel()
        return meta["id"]

    task_id = asyncio.run(scenario())
    assert store.meta(task_id)["status"] == "failed"

    assert agent.claude_take(task_id, VIA)["now"] is True
    assert store.meta(task_id)["status"] == "idle"
    with pytest.raises(NotPossible, match="Only a request that failed"):
        agent.retry(task_id)


def test_the_agent_is_asked_nothing_in_a_task_claude_works_on(store):
    provider = FakeProvider()
    agent, _ = agent_of(store, provider)
    made = new_task(agent)["id"]

    with pytest.raises(NotPossible, match="Claude works on this research task"):
        asyncio.run(agent.ask(made, "What do you think of it?", "10.8.0.2"))
    assert provider.asked == []


def test_claude_works_only_on_what_it_took(store):
    provider = FakeProvider(answer(text("Read.")), answer(call("task_done", "d", conclusion="Nothing."), stop="tool_use"),
                            answer(text("Done.")))
    agent, _ = agent_of(store, provider)

    async def scenario():
        worker = asyncio.create_task(agent.run())
        meta = await agent.create_task("A task of the agent's", None, None, BUDGET)
        with pytest.raises(NotPossible, match="take it first"):
            agent.claude_note(meta["id"], "Not mine", VIA)
        ended = await until_the_task_ends(agent, meta["id"])
        worker.cancel()
        return ended["id"]

    task_id = asyncio.run(scenario())

    with pytest.raises(NotPossible, match="ended"):
        agent.claude_take(task_id, VIA)
    with pytest.raises(NotPossible, match="never taken up again"):
        agent.claude_note(task_id, "Too late", VIA)


# ── handed to the agent, by the operator ──


def test_the_agent_goes_on_from_what_claude_noted_and_ran(store):
    provider = FakeProvider(answer(text("Going on from your notes.")),
                            answer(call("task_done", "d", conclusion="The tighter stop holds."), stop="tool_use"),
                            answer(text("Done.")))
    agent, _ = agent_of(store, provider)
    made = new_task(agent, backtests=5)["id"]
    agent.claude_note(made, "A stop of -8 % halves the drawdown of 2 Nov, same result elsewhere.", VIA)
    agent.claude_ran(made, RUN, "backtest_start", VIA)

    async def scenario():
        worker = asyncio.create_task(agent.run())
        await agent.hand_to_agent(made, 2.0, "10.8.0.2")
        ended = await until_the_task_ends(agent, made)
        worker.cancel()
        return ended

    ended = asyncio.run(scenario())

    first = asked_text(provider.asked[0])
    assert "Reach 3 % a day" in first and "$2.00 and 5 backtests" in first
    assert "Claude worked on this task from outside WATA" in first
    assert "A stop of -8 % halves the drawdown of 2 Nov" in first and RUN in first and "1 are used" in first
    assert ended["task"]["state"] == "done" and ended["task"]["worker"] == "agent"
    assert ended["task"]["backtests"] == 1 and ended["task"]["budget"]["usd"] == 2.0
    assert [line["event"] for line in agent.conversation(made)["claude_work"]] == ["took", "note", "run", "handed"]


def test_the_agent_is_told_what_the_task_before_found(store):
    provider = FakeProvider(answer(text("Read.")), answer(call("task_done", "d", conclusion="Done."), stop="tool_use"),
                            answer(text("Done.")))
    agent, _ = agent_of(store, provider)
    first = new_task(agent)["id"]
    agent.claude_note(first, "The trailing stop is what loses on 10 Nov.", VIA)
    agent.claude_done(first, "A wider trailing stop holds on 22 days.", [RUN], "Try it with the new filter.", [], VIA)
    second = new_task(agent, follows=first)["id"]

    async def scenario():
        worker = asyncio.create_task(agent.run())
        await agent.hand_to_agent(second, 2.0, "10.8.0.2")
        await until_the_task_ends(agent, second)
        worker.cancel()

    asyncio.run(scenario())

    told = asked_text(provider.asked[0])
    assert f"goes on from another on the same brief, {first}, which ended: it was concluded" in told
    assert "A wider trailing stop holds on 22 days." in told and RUN in told
    assert "Try it with the new filter." in told and "The trailing stop is what loses on 10 Nov." in told


def test_a_task_that_follows_one_cut_short_is_told_its_last_answer(store):
    dear = {"input_tokens": 300_000, "output_tokens": 20_000}
    provider = FakeProvider(answer(text("The losses of 2 Nov come from three late entries."), usage=dear))
    agent, _ = agent_of(store, provider)

    async def scenario():
        worker = asyncio.create_task(agent.run())
        meta = await agent.create_task("Look at 2 Nov", None, None, {"usd": 0.5, "backtests": 0, "hours": 1})
        await until_the_task_ends(agent, meta["id"])
        worker.cancel()
        return meta["id"]

    cut_short = asyncio.run(scenario())

    assert agent.claude_task(cut_short)["agent"]["last"]["answer"].startswith("The losses of 2 Nov")
    assert "its budget of $0.50 is spent" in agent._followed(cut_short)
    assert "Its last answer: The losses of 2 Nov come from three late entries." in agent._followed(cut_short)
    assert agent._followed("20261028-080000-ffffff") == ""


def test_a_question_about_a_task_claude_concluded_is_told_what_claude_did_once(store):
    provider = FakeProvider(answer(text("It rests on few days.")), answer(text("22 of them.")))
    agent, _ = agent_of(store, provider)
    made = new_task(agent)["id"]
    agent.claude_note(made, "The stop at -8 % halves the fall of 2 Nov.", VIA)
    agent.claude_ran(made, RUN, "backtest_start", VIA)
    agent.claude_done(made, "A stop of -8 % holds on 22 days.", [RUN], "Check it on ten more.", [], VIA)

    async def scenario():
        worker = asyncio.create_task(agent.run())
        await agent.ask(made, "Do you agree?", "10.8.0.2")
        await settled(agent, made)
        await agent.ask(made, "On how many days?", "10.8.0.2")
        meta = await settled(agent, made)
        worker.cancel()
        return meta

    meta = asyncio.run(scenario())

    first = asked_text(provider.asked[0])
    # The agent never worked on it: its goal, Claude's notes and runs, its conclusion, then the question.
    assert "It is over: what follows is a question about it." in first and "until it concluded it" in first
    assert "Its goal: Reach 3 % a day" in first and "The stop at -8 % halves the fall of 2 Nov." in first
    assert f"Its backtests: {RUN}." in first and "What it concluded: A stop of -8 % holds on 22 days." in first
    assert "What it left to try: Check it on ten more." in first and first.index("What it left") < first.index("Do you agree?")
    # Told once, and what the operator typed is what their page shows.
    assert asked_text(provider.asked[1]).count("What it concluded") == 1
    assert [request["prompt"] for request in agent.conversation(made)["requests"]] == ["Do you agree?", "On how many days?"]
    assert meta["task"]["state"] == "done" and meta["digest"]


def test_a_question_about_a_task_the_agent_began_and_claude_ended_does_not_say_its_goal_again(store):
    clock = Clock()
    provider = FakeProvider(NoKey("No Claude API key"), answer(text("Read.")))
    agent, _ = agent_of(store, provider, clock=clock)

    async def scenario():
        worker = asyncio.create_task(agent.run())
        meta = await agent.create_task("Look at 2 Nov", None, None, {"usd": 1, "backtests": 2, "hours": 1})
        await settled(agent, meta["id"])
        agent.claude_take(meta["id"], VIA)
        agent.claude_note(meta["id"], "Three late entries lose it.", VIA)
        clock.now = NOW + 3600 + CLAUDE_GRACE_SECONDS + 1
        assert agent.expire_claude_tasks() == [meta["id"]]
        await agent.ask(meta["id"], "What was found?", "10.8.0.2")
        await settled(agent, meta["id"])
        worker.cancel()

    asyncio.run(scenario())

    told = asked_text(provider.asked[-1])
    assert "until it ended (its 1 hours are over)" in told and "Three late entries lose it." in told
    assert "Its goal:" not in told and "What it concluded" not in told


def test_what_the_agent_was_told_when_it_took_the_task_is_not_told_again_after_its_end(store):
    provider = FakeProvider(answer(call("task_done", "d", conclusion="It holds."), stop="tool_use"), answer(text("Done.")),
                            answer(text("Because of the stop.")))
    agent, _ = agent_of(store, provider)
    made = new_task(agent)["id"]
    agent.claude_note(made, "The stop at -8 % halves the fall of 2 Nov.", VIA)

    async def scenario():
        worker = asyncio.create_task(agent.run())
        await agent.hand_to_agent(made, 2.0, "10.8.0.2")
        await until_the_task_ends(agent, made)
        await agent.ask(made, "Why?", "10.8.0.2")
        await settled(agent, made)
        worker.cancel()

    asyncio.run(scenario())

    told = asked_text(provider.asked[-1])
    assert told.count("halves the fall of 2 Nov") == 1 and "It is over" not in told


def test_a_hand_over_needs_dollars_and_a_task_still_open(store):
    clock = Clock()
    agent, _ = agent_of(store, FakeProvider(), clock=clock)
    made = new_task(agent, hours=1)["id"]

    with pytest.raises(InvalidRequest, match=r"from \$0.50"):
        asyncio.run(agent.hand_to_agent(made, 0.1, None))
    clock.now = NOW + 3601
    with pytest.raises(NotPossible, match="is past"):
        asyncio.run(agent.hand_to_agent(made, 2.0, None))


# ── ended ──


def test_claude_concludes_a_task_as_the_agent_does_and_its_hypotheses_are_filed_as_its_own(store, tmp_path):
    from src.admin.agent_routines import Routines

    clock = Clock()
    agent, published = agent_of(store, FakeProvider(), clock=clock)
    queue = ResearchQueue(str(tmp_path / "agent"), clock=clock)
    routines = Routines.__new__(Routines)
    routines._queue, routines._journal, routines._clock = queue, None, clock
    agent.on_task_ended(routines.task_ended)
    made = new_task(agent)["id"]
    agent.claude_ran(made, RUN, "backtest_start", VIA)

    ended = agent.claude_done(made, "Not reachable without overfitting, on 22 days.", [RUN], "Wait for more days.", [
        {"title": "A stop by volatility", "hypothesis": "A stop scaled by the day's range holds", "family": "stops"},
    ], VIA)

    assert ended["state"] == "done" and ended["backtests"] == 1
    assert ended["conclusion"]["by"] == "claude:claude-mac" and ended["conclusion"]["runs_kept"] == [RUN]
    waiting = queue.load()["items"]
    assert [(item["title"], item["by"], item["conversation_from"]) for item in waiting] == [
        ("A stop by volatility", "claude:claude-mac", made)]
    said = published.events[-1]
    assert (said["type"], said["task"], said["by"]) == ("agent_finished", "done", "claude")


@pytest.mark.parametrize("given,said", [
    ({"conclusion": " "}, "A conclusion says what the task found"),
    ({"runs_kept": ["not-a-run"]}, "runs' ids"),
    ({"next_hypotheses": [{"title": "x"}]}, "Next hypothesis 1"),
    ({"next_hypotheses": [{"title": "a", "hypothesis": "b", "family": "c"}] * 4}, "up to 3"),
])
def test_a_conclusion_with_a_fault_ends_nothing(store, given, said):
    agent, _ = agent_of(store, FakeProvider())
    made = new_task(agent)["id"]
    whole = {"conclusion": "Found.", "runs_kept": [], "next_hypotheses": [], **given}

    with pytest.raises(InvalidRequest, match=said):
        agent.claude_done(made, whole["conclusion"], whole["runs_kept"], "", whole["next_hypotheses"], VIA)

    assert store.meta(made)["task"]["state"] == "working"


def test_claude_works_on_a_few_tasks_at_once(store):
    agent, _ = agent_of(store, FakeProvider())
    made = [new_task(agent)["id"] for _ in range(MAX_CLAUDE_WORKING)]

    with pytest.raises(NotPossible, match="works on 5 tasks already"):
        new_task(agent)
    agent.claude_done(made[0], "Concluded.", [], "", [], VIA)
    assert new_task(agent)["state"] == "working"


def test_an_ended_task_is_followed_by_another_never_taken_up_again(store):
    agent, _ = agent_of(store, FakeProvider())
    first = new_task(agent)["id"]
    with pytest.raises(NotPossible, match="still works"):
        new_task(agent, follows=first)
    agent.claude_done(first, "The stop holds.", [], "", [], VIA)

    second = new_task(agent, follows=first)

    assert second["follows"] == first and agent.claude_task(first)["followed_by"] == second["id"]
    assert "task_new with follows" in agent.claude_task(first)["next"]
    with pytest.raises(NotPossible, match="followed already"):
        new_task(agent, follows=first)


def test_past_its_deadline_no_backtest_is_asked_and_the_task_ends_after_its_grace(store):
    clock = Clock()
    agent, published = agent_of(store, FakeProvider(), clock=clock)
    made = new_task(agent, hours=1)["id"]
    ended = []
    agent.on_task_ended(lambda conversation_id, task: ended.append((conversation_id, task["state"])))

    clock.now = NOW + 3601
    with pytest.raises(NotPossible, match="deadline .* is past"):
        agent.claude_room(made, VIA)
    # Still open to write down what was found.
    assert agent.claude_note(made, "The deadline came.", VIA)["hours_left"] == 0.0
    assert agent.expire_claude_tasks() == []
    clock.now = NOW + 3600 + CLAUDE_GRACE_SECONDS + 1

    assert agent.expire_claude_tasks() == [made]
    assert agent.expire_claude_tasks() == []
    task = store.meta(made)["task"]
    assert (task["state"], task["ended_because"], task["ended_at"]) == (
        "ended", "its 1 hours are over", stamp(clock.now))
    assert ended == [(made, "ended")] and published.events[-1]["task_detail"] == "its 1 hours are over"


def test_the_operator_stops_a_task_of_claudes(store):
    agent, _ = agent_of(store, FakeProvider())
    made = new_task(agent)["id"]

    agent.stop_task(made, "10.8.0.2")

    assert store.meta(made)["task"]["ended_because"] == "stopped by the operator"
    with pytest.raises(NotPossible, match="stopped by the operator"):
        agent.claude_room(made, VIA)


# ── read ──


def test_a_conversation_that_is_no_task_is_said_so(store):
    agent, _ = agent_of(store, FakeProvider(answer(text("Hello."))))

    async def scenario():
        worker = asyncio.create_task(agent.run())
        meta = await agent.create(None, "Hello", None)
        await settled(agent, meta["id"])
        worker.cancel()
        return meta["id"]

    conversation = asyncio.run(scenario())

    with pytest.raises(InvalidRequest, match="is a conversation, not a research task"):
        agent.claude_task(conversation)
    with pytest.raises(InvalidRequest, match="part is one of"):
        agent.claude_task(conversation, "everything")
    assert (agent.claude_tasks()["total"], agent.claude_tasks()["tasks"]) == (0, [])


def test_the_agents_requests_and_the_research_brief_are_read(store):
    provider = FakeProvider(answer(call("task_done", "d", conclusion="No edge on 22 days."), stop="tool_use"),
                            answer(text("No edge on 22 days: nothing to propose.")))
    agent, _ = agent_of(store, provider)

    async def scenario():
        worker = asyncio.create_task(agent.run())
        meta = await agent.create_task("Find whether a slower line holds", None, None, BUDGET)
        ended = await until_the_task_ends(agent, meta["id"])
        worker.cancel()
        return ended["id"]

    task_id = asyncio.run(scenario())

    whole, requests = agent.claude_task(task_id), agent.claude_task(task_id, "requests")
    assert whole["agent"]["requests"] == 1 and whole["agent"]["last"]["answer"].startswith("No edge on 22 days")
    assert whole["conclusion"]["conclusion"] == "No edge on 22 days." and whole["state"] == "done"
    assert requests["total"] == 1 and "Find whether a slower line holds" in requests["requests"][0]["prompt"]
    assert agent.claude_task(task_id, "brief")["brief"] is None

    agent._brief = lambda meta: f"The research so far, for {meta['id']}"
    assert agent.claude_task(task_id, "brief")["brief"] == f"The research so far, for {task_id}"


def test_every_answer_fits_what_a_tool_may_give_whatever_the_task_holds(store):
    """The longest brief, notes, conclusion and hypotheses, with quotes and line breaks a JSON answer doubles."""
    agent, _ = agent_of(store, FakeProvider(), clock=Clock())
    words = 'He said "stop",\n'
    made = new_task(agent, goal=(words * 600)[:8000])["id"]
    for number in range(30):
        agent.claude_note(made, (f"{number} " + words * 400)[:MAX_NOTE], VIA)
        agent.claude_ran(made, f"20261029-0800{number:02d}-aaaaaa", "backtest_start", VIA)
    agent.claude_done(made, (words * 300)[:4000], [RUN], (words * 200)[:2000], [
        {"title": f"H{number}", "hypothesis": (words * 200)[:2000], "family": "stops"} for number in range(3)], VIA)
    for number in range(25):
        listed = new_task(agent, goal=f"{number} {words * 200}"[:3000])["id"]
        agent.claude_done(listed, "Concluded.", [], "", [], VIA)

    whole = agent.claude_task(made)
    assert len(compact(whole)) <= CONTEXT_CHARS
    # Its brief and its conclusion are never cut.
    assert whole["goal"] == (words * 600)[:8000].strip() and whole["conclusion"]["conclusion"] == (words * 300)[:4000].strip()
    assert whole["notes_total"] == 30 and len(whole["claude_runs"]) == 30

    seen, offset = [], 0
    while offset is not None:
        page = agent.claude_task(made, "notes", offset)
        assert len(compact(page)) <= CONTEXT_CHARS
        seen.extend(note["text"].split(" ")[0] for note in page["notes"])
        offset = page["next_offset"]
    assert seen == [str(number) for number in reversed(range(30))]

    listed, offset = [], 0
    while offset is not None:
        page = agent.claude_tasks(offset)
        assert len(compact(page)) <= CONTEXT_CHARS
        listed.extend(task["id"] for task in page["tasks"])
        offset = page["next_offset"]
    assert len(listed) == len(set(listed)) == 26


def test_a_task_keeps_a_bounded_number_of_notes(store, monkeypatch):
    monkeypatch.setattr("src.admin.agent.shared_tasks.MAX_NOTES", 2)
    agent, _ = agent_of(store, FakeProvider())
    made = new_task(agent)["id"]
    agent.claude_note(made, "One", VIA)
    agent.claude_note(made, "Two", VIA)

    with pytest.raises(NotPossible, match="2 notes at most"):
        agent.claude_note(made, "Three", VIA)
    assert MAX_NOTES == 200
