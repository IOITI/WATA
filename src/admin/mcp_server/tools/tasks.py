"""
The research tasks of AI agent › New research task, worked from outside WATA (src/admin/agent/shared_tasks.py, through
``TaskWork``): read, made, noted, taken and concluded as Claude's. A task is worked by one at a time, Claude or the AI
agent request after request; the operator hands Claude's to the agent on its page. Nothing here asks the Claude API:
Claude spends none of a task's dollars. Its backtests count when backtest_start or backtest_derive names it.
"""

from contextlib import asynccontextmanager

from starlette.concurrency import run_in_threadpool

from src.admin.mcp_server.budget import Refused, research_tool
from src.admin.mcp_server.gate import current_caller
from src.admin.mcp_server.shape import compacted

GET_DESCRIPTION = """The research tasks of WATA's AI agent (AI agent › New research task), which Claude may work from
outside WATA too. Without task_id: each task in short, newest first: its goal, state, who works on it (worker: agent
or claude; handover: Claude takes it once the agent's request under way ends), its budget (dollars the agent's alone:
Claude spends none), backtests used and left, hours left; and what a task may ask here (a_task_may_ask). With task_id:
part task, the brief whole, the newest notes, the runs, the experiments it opened, the agent's last answer, a question
waiting for the operator, the conclusion; part notes, Claude's notes whole; part requests, the agent's requests and
answers; part brief, the research so far as the agent is told it at a task's first request (families, experiments and
how they held, the queue). Newest first, offset for the next page. An ended task is never taken up again: task_new
with follows starts one after it."""

NEW_DESCRIPTION = """Make a research task worked by Claude from outside WATA: it shows on AI agent › Activity with the
agent's tasks, and its page says what Claude notes and runs. goal: the brief whole (what to reach, the hard
constraints, the levers allowed), as the operator gave it. backtests and hours: its budget (each within the admin's
max_task_backtests and max_task_hours); a run counts when backtest_start or backtest_derive names the task, and none is
asked past its deadline. usd: what the AI agent may spend should the operator hand it the task (0: they say it then).
follows: an ended task this one goes on from (its notes and runs are read with task_get). tell: said on Telegram once
it ends, only when the operator asks for it. Claude works on 5 tasks at once at most. The brief is the operator's: one
they gave whole is taken as it is, one written with them is shown to them before the task is made."""

NOTE_DESCRIPTION = """Note on a task Claude works on what an iteration found: the hypothesis, the change, the result on
the failing days and the others, what comes next. Kept for whoever goes on with it: Claude in another chat, or the AI
agent once the operator hands it the task (its next request is told the notes). 4,000 characters a note, 200 notes a
task; nothing shaped like a key or a token. One note after each iteration keeps the task resumable. Answers what is
left of the task."""

TAKE_DESCRIPTION = """Take a research task the AI agent works on: at once between two of its requests, else once the
request under way ends (task_get says handover until then; read it again). Refused while it waits for the operator's
answer to a question, and for an ended task. Its budget, deadline, runs and notes stay the task's: the backtests the
agent used count. agent_asked (task_get): what the agent asked in its last request, for the operator to answer in the
chat. The operator may hand the task back to the agent from its page."""

DONE_DESCRIPTION = """Conclude a task Claude works on, as the AI agent's task_done does: conclusion (what was found,
with the runs and days it rests on; "the goal is not reachable without overfitting" is a conclusion), runs_kept (the
runs that show it, up to 20), next_steps (what to try next, in words), next_hypotheses (up to 3, each title,
hypothesis, family, rationale, criteria [{figure, bound: at_least|at_most, value}], motivated_by [days]: filed in the
research queue as Claude's). Conclude its experiments with exp_conclude first. The task ends: it is never taken up
again."""


def task_via() -> str:
    """Who works on a task here: the token's name (Claude Desktop's, Claude Code's)."""
    caller = current_caller()
    name = caller.name if caller else ""
    if name.startswith("agent:"):
        raise Refused("The AI agent works on its own tasks with its own tools")
    return name or "claude"


def tasks_of(research):
    if research.tasks is None:
        raise Refused("Research tasks need WATA's AI agent switched on (Configuration › AI agent): they are its "
                      "conversations")
    return research.tasks


async def claudes(research, task_id: str) -> None:
    """Refused in words unless the task is one Claude works on now (an experiment is opened for it)."""
    if task_id:
        await run_in_threadpool(tasks_of(research).room, task_id, task_via(), False)


@asynccontextmanager
async def run_for(research, task_id: str, tool: str):
    """
    A backtest asked for a task Claude works on: refused in words before it is asked when none is left, the deadline is
    past or the task is not Claude's. Gives what counts the run once it is made, and says what is left. One at a time:
    two asked at once would both find the last backtest free. Without a task, nothing is checked nor counted.
    """
    if not task_id:
        async def nothing(_: str) -> None:
            return None

        yield nothing
        return
    work, via = tasks_of(research), task_via()
    async with work.asking:
        await run_in_threadpool(work.room, task_id, via, True)

        async def count(run_id: str) -> dict:
            return await run_in_threadpool(work.ran, task_id, run_id, tool, via)

        yield count


def register(server, research) -> None:
    calls = research.calls

    def work():
        return tasks_of(research)

    @research_tool(server, calls, name="task_get", title="Research tasks", read_only=True, description=GET_DESCRIPTION)
    async def task_get(task_id: str = "", part: str = "task", offset: int = 0) -> dict:
        found = work()
        if not task_id:
            return compacted(await run_in_threadpool(found.tasks, offset))
        return compacted(await run_in_threadpool(found.task, task_id, part, offset))

    @research_tool(server, calls, name="task_new", title="Make a research task worked by Claude", read_only=False,
                   description=NEW_DESCRIPTION)
    async def task_new(goal: str, backtests: int, hours: float, usd: float = 0.0, follows: str = "",
                       tell: bool = False) -> dict:
        found, via = work(), task_via()
        return compacted(await run_in_threadpool(
            lambda: found.new(goal, backtests, hours, via, usd=usd, follows=follows or None, tell=tell)))

    @research_tool(server, calls, name="task_note", title="Note an iteration on a research task", read_only=False,
                   description=NOTE_DESCRIPTION)
    async def task_note(task_id: str, text: str) -> dict:
        found, via = work(), task_via()
        return compacted(await run_in_threadpool(found.note, task_id, text, via))

    @research_tool(server, calls, name="task_take", title="Take a research task from the AI agent", read_only=False,
                   description=TAKE_DESCRIPTION)
    async def task_take(task_id: str) -> dict:
        found, via = work(), task_via()
        return compacted(await run_in_threadpool(found.take, task_id, via))

    @research_tool(server, calls, name="task_done", title="Conclude a research task", read_only=False,
                   description=DONE_DESCRIPTION)
    async def task_done(task_id: str, conclusion: str, runs_kept: list[str] | None = None, next_steps: str = "",
                        next_hypotheses: list[dict] | None = None) -> dict:
        found, via = work(), task_via()
        ended = await run_in_threadpool(
            lambda: found.done(task_id, conclusion, runs_kept or [], next_steps, next_hypotheses or [], via))
        answer = {"task": task_id, "state": ended.get("state"), "conclusion": ended.get("conclusion"),
                  "queued": ended["queued"], "note": "Ended. queued: its next hypotheses the research queue took, as Claude's."}
        if ended["not_queued"]:
            answer.update(not_queued=ended["not_queued"], note=f"{answer['note']} not_queued: those it did not take (it "
                          "keeps a few of the agent's and Claude's waiting at most): tell the operator, who may file them.")
        return compacted(answer)

