"""
Research tasks worked from either side (since v0.114.0): by WATA's AI agent, request after request through the Claude
API, and by Claude from outside WATA (Claude Desktop's skill, through the MCP endpoint), which never calls the API and
so spends none of the task's dollars. A part of ``AgentService`` (src/admin/agent/service.py), apart for its size.

**One worker at a time** (``task.worker``: ``agent``, every task's before, or ``claude``). Claude makes a task of its
own (``new_claude_task``: no request is asked, ``request`` is -1 until the agent's first) or takes one of the agent's
between two of its requests (``claude_take``: at once, or once the request under way ends, ``task.handover``, which
``_task_went_on`` settles: then the agent's dollars spent, or a question it asked, end nothing, since Claude spends
none and asks the operator in its own conversation). The operator hands a task of Claude's to the agent on its page
(``hand_to_agent``, with the dollars it may spend): its next request is told what Claude noted and ran, and what the
task it follows found. A task that ended is never taken up again: another follows it (``follows``, ``followed_by``).

**What Claude does is kept in a journal of its own**, ``claude.jsonl`` beside the conversation's (``JOURNALS``): its
notes, its runs (each also an artefact, as the agent's are), when it took the task, when it was handed over, its end.
Not ``activity.jsonl``: the pages make a request of every event there. Its runs count in the task's backtests with
the agent's (``backtests_used``), before each is asked (``claude_room``) and once it is (``claude_ran``), one asked at a
time (``run_for`` of src/admin/mcp_server/tools/tasks.py); past the deadline none is asked, and the task ends
``CLAUDE_GRACE_SECONDS`` after it (``expire_claude_tasks``) unless Claude concluded it (``claude_done``, the agent's
``task_done`` checks): the hooks of a task's end are told as for the agent's (src/admin/agent_routines.py files its next
hypotheses as Claude's).

**The agent is told what Claude did once**, whichever request comes next: in the prompt of the one that hands it the
task, else beside the operator's question once the task is over (``claude_said``, the ``told`` of the request's
activity). ``claude_told`` of the conversation's meta is how many lines of the journal it was told.
"""

import json
import logging
import re
from datetime import datetime, timedelta, timezone

from src.admin.agent import transcript
from src.admin.agent.loop import FAILED, digest_of
from src.admin.agent.prompts import claude_ended_said, claude_work_said, followed_said, task_going_on, task_opening
from src.admin.agent.store import CONVERSATION_ID, UnknownConversation, stamp
from src.admin.errors import InvalidRequest, NotPossible
from src.admin.research_queue import checked_item
from src.logging_helper.redaction import redact

logger = logging.getLogger(__name__)

# A research task: working, done by its worker's word (task_done), or ended for another reason (said with it).
TASK_WORKING, TASK_DONE, TASK_ENDED = "working", "done", "ended"
WORKER_AGENT, WORKER_CLAUDE = "agent", "claude"
CLAUDE_JOURNAL = "claude"
# Tasks Claude works on at once: another waits for one of them to be concluded.
MAX_CLAUDE_WORKING = 5
MAX_NOTE = 4_000
MAX_NOTES = 200
MAX_CONCLUSION = 4_000
MAX_NEXT_STEPS = 2_000
MAX_RUNS_KEPT = 20
MAX_NEXT_HYPOTHESES = 3
# A task of Claude's past its deadline: no backtest more, and this long to conclude it before it ends by itself.
CLAUDE_GRACE_SECONDS = 30 * 60
# What one answer of task_get holds, under the 32,000 characters the endpoint gives (src/admin/mcp_server/budget.py):
# a page of tasks, of notes or of the agent's requests stops at PAGE_CHARS; a task whole shows its longer texts cut at
# the first of TASK_SHOWN with which it holds in TASK_CHARS (its goal and its conclusion are never cut).
TASKS_LISTED = 20
GOAL_LISTED = 200
PAGE = 8
PAGE_CHARS = 26_000
PROMPT_SHOWN = 500
ANSWER_SHOWN = 4_000
TASK_CHARS = 30_000
TASK_SHOWN = (1_500, 400, 100)
RUNS_LISTED = 60
EXPERIMENTS_LISTED = 12
RUN = re.compile(r"\d{8}-\d{6}-[0-9a-f]{6}")
PARTS = ("task", "notes", "requests", "brief")


def worker_of(task: dict | None) -> str:
    return (task or {}).get("worker") or WORKER_AGENT


def claude_by(via: str | None) -> str:
    return f"claude:{via or 'claude'}"


def _seconds(moment: str) -> float:
    return datetime.strptime(moment, "%Y-%m-%dT%H:%M:%SZ").replace(tzinfo=timezone.utc).timestamp()


def _cut(text, most: int) -> str | None:
    if text is None:
        return None
    text = str(text)
    return text if len(text) <= most else f"{text[:most - 1]}…"


def _size(value) -> int:
    return len(json.dumps(value, ensure_ascii=False, separators=(",", ":"), default=str))


def _page_of(entries: list, offset: int, most: int = PAGE) -> tuple[list, int | None]:
    """Entries from ``offset``, ``most`` at most and PAGE_CHARS of them (one at least); where the next page starts."""
    page, room = [], PAGE_CHARS
    for entry in entries[offset:offset + most]:
        room -= _size(entry)
        if page and room < 0:
            break
        page.append(entry)
    following = offset + len(page)
    return page, following if following < len(entries) else None


def _clean(text: str, what: str) -> str:
    if redact(text) != text:
        raise InvalidRequest(f"{what} holds nothing shaped like a key, a token or a password: it reaches the agent")
    return text


def claude_runs(lines: list[dict]) -> list[str]:
    return [line["run"] for line in lines if line.get("event") == "run" and line.get("run")]


def untold(meta: dict, lines: list[dict]) -> list[dict]:
    """What Claude did that no request of the agent's was told yet."""
    return lines[meta.get("claude_told") or 0:]


class SharedTasks:
    """Claude's side of the research tasks; the agent's is AgentService's own."""

    # ── reading ──

    def _task_meta(self, conversation_id: str) -> tuple[dict, dict]:
        """A research task's meta and task, refused in words for an id that names none."""
        if not isinstance(conversation_id, str) or not CONVERSATION_ID.match(conversation_id):
            raise InvalidRequest("A task's id is its conversation's (YYYYMMDD-HHMMSS-xxxxxx), as task_get lists them")
        try:
            meta = self.store.meta(conversation_id)
        except UnknownConversation:
            raise InvalidRequest(f"No research task {conversation_id}: task_get lists them") from None
        task = meta.get("task")
        if not task:
            raise InvalidRequest(f"{conversation_id} is a conversation, not a research task")
        return meta, dict(task)

    def claude_lines(self, conversation_id: str) -> list[dict]:
        try:
            return self.store.read(conversation_id, CLAUDE_JOURNAL)
        except UnknownConversation:
            return []

    def backtests_used(self, conversation_id: str, lines: list[dict] | None = None) -> int:
        """The task's runs, the agent's and Claude's together."""
        agents = sum(1 for event in self.store.read(conversation_id, "activity") if event.get("event") == "run")
        return agents + len(claude_runs(lines if lines is not None else self.claude_lines(conversation_id)))

    def _said(self, meta: dict, task: dict, used: int) -> dict:
        """A task in a few lines: what a list of them says, and the head of one read whole."""
        now = self._clock()
        budget = task.get("budget") or {}
        deadline = task.get("deadline")
        return {
            "id": meta["id"], "title": meta.get("title"), "goal": _cut(task.get("goal"), GOAL_LISTED),
            "state": task.get("state"), "worker": worker_of(task),
            "claude": task.get("claude"), "handover": task.get("handover"),
            "created_at": meta.get("created_at"), "by": task.get("by") or meta.get("by"),
            "budget": budget, "spent_usd": round(meta.get("cost_usd") or 0.0, 4), "backtests_used": used,
            "backtests_left": max(0, int(budget.get("backtests") or 0) - used),
            "deadline": deadline,
            "hours_left": round(max(0.0, _seconds(deadline) - now) / 3600, 2) if deadline else None,
            "ended_at": task.get("ended_at"), "ended_because": task.get("ended_because"),
            "question": (task.get("question") or {}).get("question"),
            # The research queue's, which the autopilot's task took.
            "hypothesis": (task.get("hypothesis") or {}).get("title"),
            "follows": task.get("follows"), "followed_by": task.get("followed_by"),
        }

    def claude_tasks(self, offset: int = 0) -> dict:
        """The research tasks, the newest changed first, a page at a time: each in a few lines, with what a new one
        may ask."""
        offset = max(0, int(offset or 0))
        tasks = [{key: value for key, value in self._said(meta, meta["task"], int(meta["task"].get("backtests") or 0)).items()
                  if value is not None}
                 for meta in self.store.metas() if meta.get("task")]
        listed, following = _page_of(tasks, offset, TASKS_LISTED)
        settings = self.settings
        return {"total": len(tasks), "offset": offset, "tasks": listed, "next_offset": following,
                "a_task_may_ask": {"backtests": settings.max_task_backtests, "hours": settings.max_task_hours,
                                   "usd": settings.max_task_usd}}

    def claude_said(self, meta: dict) -> tuple[str | None, dict]:
        """
        What Claude did on a task that is over, for the operator's next question in its conversation, and what its meta
        keeps of it: nothing when the agent was told, or when no task is there.
        """
        task = meta.get("task")
        lines = self.claude_lines(meta["id"]) if task else []
        new = untold(meta, lines)
        if not new:
            return None, {}
        return claude_ended_said(task, new, goal=meta["request"] < 0), {"claude_told": len(lines)}

    def _experiments_of(self, conversation_id: str) -> list[dict]:
        journal = getattr(self._backtests, "journal", None)
        if journal is None:
            return []
        try:
            found = journal.experiments()
        except Exception:
            logger.exception(f"Research task {conversation_id}: its experiments could not be read")
            return []
        return [{"id": experiment["id"], "title": experiment["title"], "family": experiment["family"],
                 "verdict": experiment.get("verdict"), "opened_at": experiment.get("opened_at"),
                 "runs": len(experiment.get("runs") or []), "candidate": experiment.get("candidate")}
                for experiment in found
                if experiment.get("task") == conversation_id or experiment.get("made_via") == f"agent:{conversation_id}"]

    def _brief_of(self, meta: dict) -> str | None:
        """What the research so far says, as the agent is told it at a task's first request; None when it cannot be."""
        if self._brief is None:
            return None
        try:
            return self._brief(meta)
        except Exception:
            logger.exception(f"Research task {meta['id']}: the research brief could not be made")
            return None

    def claude_task(self, conversation_id: str, part: str = "task", offset: int = 0) -> dict:
        """
        A task whole, a part at a time: ``task`` its brief, budget, worker, runs, experiments, question and conclusion
        with Claude's newest notes and the agent's last answer; ``notes`` Claude's notes, newest first, a page at a
        time; ``requests`` the agent's requests with their answers, newest first; ``brief`` what the research so far
        says, as the agent is told it at a task's first request.
        """
        if part not in PARTS:
            raise InvalidRequest(f"part is one of {', '.join(PARTS)}")
        meta, task = self._task_meta(conversation_id)
        lines = self.claude_lines(conversation_id)
        offset = max(0, int(offset or 0))
        if part == "brief":
            text = self._brief_of(meta)
            return {"id": conversation_id, "brief": text,
                    "note": "What the research so far says (families, experiments and how they held, the queue), as "
                            "the agent is told it at a task's first request." if text else "No research brief here."}
        notes = [{key: line.get(key) for key in ("at", "via", "text")} for line in reversed(lines)
                 if line.get("event") == "note"]
        if part == "notes":
            page, following = _page_of(notes, offset)
            return {"id": conversation_id, "total": len(notes), "offset": offset, "notes": page, "next_offset": following}
        requests = [self._request_said(request)
                    for request in reversed(self.conversation(conversation_id).get("requests") or [])]
        if part == "requests":
            page, following = _page_of(requests, offset)
            return {"id": conversation_id, "total": len(requests), "offset": offset, "requests": page,
                    "next_offset": following}
        experiments, runs = self._experiments_of(conversation_id), claude_runs(lines)
        said = self._said(meta, task, self.backtests_used(conversation_id, lines))
        # A question the agent asked in the request after which Claude took the task: Claude's to ask in its chat.
        took = next((line for line in reversed(lines) if line.get("event") == "took"), {})
        for shown in TASK_SHOWN:
            last = {**requests[0], "answer": _cut(requests[0]["answer"], shown)} if requests else None
            answer = {
                **said, "goal": task.get("goal"),
                "notes": [{**note, "text": _cut(note["text"], shown)} for note in notes[:3]], "notes_total": len(notes),
                "claude_runs": runs[-RUNS_LISTED:], "agent": {"requests": len(requests), "last": last},
                "agent_asked": took.get("question"),
                "experiments": experiments[-EXPERIMENTS_LISTED:], "experiments_total": len(experiments),
                "answers": [{"question": _cut(each.get("question"), shown), "answer": _cut(each.get("answer"), shown)}
                            for each in (task.get("answers") or [])[-3:]],
                "conclusion": self._concluded(task.get("conclusion"), shown),
                "next": self._next_said(task),
            }
            if _size(answer) <= TASK_CHARS:
                break
        return answer

    @staticmethod
    def _concluded(conclusion: dict | None, shown: int) -> dict | None:
        if not conclusion:
            return None
        return {**conclusion, "next_hypotheses": [
            {"title": each.get("title"), "family": each.get("family"), "hypothesis": _cut(each.get("hypothesis"), shown)}
            for each in conclusion.get("next_hypotheses") or []]}

    @staticmethod
    def _request_said(request: dict) -> dict:
        return {
            "asked_at": request.get("asked_at"), "status": request.get("status"), "by": request.get("by"),
            "prompt": _cut(request.get("prompt"), PROMPT_SHOWN), "runs": request.get("runs") or [],
            "answer": _cut((request.get("answer") or {}).get("text"), ANSWER_SHOWN),
            "cost_usd": request.get("cost_usd"),
        }

    @staticmethod
    def _next_said(task: dict) -> str:
        if task.get("state") != TASK_WORKING:
            return "Ended: it is never taken up again. task_new with follows starts one after it."
        if task.get("question"):
            return "It waits for the operator's answer to its question, on its page."
        if worker_of(task) == WORKER_AGENT and task.get("handover"):
            return "Yours once the agent's request under way ends: read it again then."
        if worker_of(task) == WORKER_AGENT:
            return "The AI agent works on it: task_take takes it between two of its requests."
        return ("Yours: backtest_start and backtest_derive with task_id count against its backtests, task_note after "
                "each iteration, task_done to conclude it.")

    # ── Claude's side ──

    def _claudes(self, conversation_id: str) -> tuple[dict, dict]:
        """A working task of Claude's, refused in words otherwise."""
        meta, task = self._task_meta(conversation_id)
        if task.get("state") != TASK_WORKING:
            raise NotPossible(f"This task ended ({task.get('ended_because') or task.get('state')}): an ended task is "
                              "never taken up again; task_new with follows starts one after it")
        if worker_of(task) != WORKER_CLAUDE:
            if task.get("handover"):
                raise NotPossible("The agent finishes its request under way first: the task is yours once it ends")
            raise NotPossible("The AI agent works on this task: take it first (task_take)")
        return meta, task

    def new_claude_task(self, goal: str, backtests, hours, via: str | None, usd=0, follows: str | None = None) -> dict:
        """
        A research task of Claude's, made from outside WATA: it shows beside the agent's, and nothing is asked of the
        Claude API. ``usd``: what the agent may spend should the operator hand it the task (0: they say it then).
        ``follows``: an ended task it follows.
        """
        goal = _clean(self._checked_goal(goal), "A task's goal")
        settings = self.settings
        if isinstance(backtests, bool) or not isinstance(backtests, int) or not 0 <= backtests <= settings.max_task_backtests:
            raise InvalidRequest(f"A task's backtests are from 0 to {settings.max_task_backtests} (max_task_backtests)")
        if isinstance(hours, bool) or not isinstance(hours, (int, float)) or not 0.5 <= hours <= settings.max_task_hours:
            raise InvalidRequest(f"A task's hours are from 0.5 to {settings.max_task_hours:g} (max_task_hours)")
        if isinstance(usd, bool) or not isinstance(usd, (int, float)) or not (usd == 0 or 0.5 <= usd <= settings.max_task_usd):
            raise InvalidRequest(f"A task's dollars are 0, or from $0.50 to ${settings.max_task_usd:.2f} (max_task_usd)")
        now = self._clock()
        model, effort = self._kept_choice({})
        task = {
            "goal": goal, "budget": {"usd": round(float(usd), 2), "backtests": backtests, "hours": float(hours)},
            "state": TASK_WORKING, "started_at": stamp(now), "deadline": stamp(now + float(hours) * 3600),
            "spent_usd": 0.0, "backtests": 0, "requests": 0, "by": claude_by(via), "ended_at": None,
            "ended_because": None, "conclusion": None, "worker": WORKER_CLAUDE,
            "claude": {"via": via, "since": stamp(now)},
        }
        with self._task_lock:
            working = sum(1 for listed in self.store.metas()
                          if (listed.get("task") or {}).get("state") == TASK_WORKING
                          and worker_of(listed["task"]) == WORKER_CLAUDE)
            if working >= MAX_CLAUDE_WORKING:
                raise NotPossible(f"Claude works on {working} tasks already: conclude one first (task_done)")
            if follows:
                _, followed = self._task_meta(follows)
                if followed.get("state") == TASK_WORKING:
                    raise NotPossible("That task still works: take it (task_take) rather than follow it")
                if followed.get("followed_by"):
                    raise NotPossible(f"That task is followed already, by {followed['followed_by']}")
                task["follows"] = follows
            conversation_id = self.store.new_id(now)
            meta = {
                "id": conversation_id, "title": self._title_of(goal), "subject": None, "status": "idle", "model": model,
                "effort": effort, "created_at": stamp(now), "updated_at": stamp(now), "by": claude_by(via),
                "request": -1, "requests": 0, "cost_usd": 0.0, "usage": {}, "digest": None, "outcome": None,
                "error": None, "retry": False, "task": task,
            }
            self.store.create(meta)
            self.store.append(conversation_id, CLAUDE_JOURNAL, {"at": stamp(now), "event": "took", "via": via, "from": None})
            if follows:
                self.store.update_meta(follows, task={**followed, "followed_by": conversation_id})
        self._changed(conversation_id)
        return self.claude_task(conversation_id)

    def claude_take(self, conversation_id: str, via: str | None) -> dict:
        """A task of the agent's taken: at once between two of its requests, else once the request under way ends."""
        with self._task_lock:
            meta, task = self._task_meta(conversation_id)
            if task.get("state") != TASK_WORKING:
                raise NotPossible(f"This task ended ({task.get('ended_because') or task.get('state')}): task_new with "
                                  "follows starts one after it")
            if task.get("question"):
                raise NotPossible("It waits for the operator's answer to its question: they answer it on its page, or "
                                  "stop the task")
            now = self._clock()
            if worker_of(task) == WORKER_CLAUDE:
                task["claude"] = {"via": via, "since": (task.get("claude") or {}).get("since") or stamp(now)}
                self.store.update_meta(conversation_id, task=task)
                return {"taken": conversation_id, "now": True, "next": self._next_said(task)}
            if meta.get("status") in transcript.UNDER_WAY:
                task["handover"] = {"via": via, "asked_at": stamp(now)}
                self.store.update_meta(conversation_id, task=task, updated_at=stamp(now))
                self._changed(conversation_id)
                return {"taken": conversation_id, "now": False, "next": self._next_said(task)}
            task.update(worker=WORKER_CLAUDE, claude={"via": via, "since": stamp(now)})
            task.pop("handover", None)
            changes = {"status": "idle", "error": None, "retry": False} if meta.get("status") == FAILED else {}
            self.store.update_meta(conversation_id, task=task, updated_at=stamp(now), **changes)
            self.store.append(conversation_id, CLAUDE_JOURNAL, {"at": stamp(now), "event": "took", "via": via,
                                                                "from": WORKER_AGENT})
        self._changed(conversation_id)
        return {"taken": conversation_id, "now": True, "next": self._next_said(task)}

    def _handed_to_claude(self, conversation_id: str, task: dict, now: float, question: dict | None = None,
                          **changes) -> dict:
        """
        The hand-over Claude asked for, at the end of the agent's request (``_task_went_on``, under the task's lock).
        ``question``: one the agent asked the operator in it, which is Claude's to ask in its own conversation.
        """
        handover = task.pop("handover")
        task.update(worker=WORKER_CLAUDE, claude={"via": handover.get("via"), "since": stamp(now)})
        took = {"at": stamp(now), "event": "took", "via": handover.get("via"), "from": WORKER_AGENT}
        if question:
            took["question"] = {key: question.get(key) for key in ("question", "choices", "why")}
        self.store.append(conversation_id, CLAUDE_JOURNAL, took)
        meta = self.store.update_meta(conversation_id, task=task, updated_at=stamp(now), **changes)
        self._changed(conversation_id)
        return meta["task"]

    def claude_note(self, conversation_id: str, text: str, via: str | None) -> dict:
        """What an iteration found, kept on a task of Claude's for whoever works on it next."""
        text = str(text or "").strip()
        if not text:
            raise InvalidRequest("Write what the note says")
        if len(text) > MAX_NOTE:
            raise InvalidRequest(f"A note holds {MAX_NOTE:,} characters at most: say the rest in another")
        _clean(text, "A note")
        with self._task_lock:
            _, task = self._claudes(conversation_id)
            lines = self.claude_lines(conversation_id)
            kept = sum(1 for line in lines if line.get("event") == "note")
            if kept >= MAX_NOTES:
                raise NotPossible(f"A task keeps {MAX_NOTES} notes at most: conclude it, or start one after it")
            now = self._clock()
            self.store.append(conversation_id, CLAUDE_JOURNAL, {"at": stamp(now), "event": "note", "via": via, "text": text})
            self.store.update_meta(conversation_id, updated_at=stamp(now))
        self._changed(conversation_id)
        return {**self._left(conversation_id, task, self.backtests_used(conversation_id, lines), now), "notes": kept + 1}

    @staticmethod
    def _left(conversation_id: str, task: dict, used: int, now: float) -> dict:
        """What is left of a task, said with every step of Claude's on it."""
        return {"task": conversation_id, "backtests_used": used,
                "backtests_left": max(0, int(task["budget"].get("backtests") or 0) - used),
                "deadline": task["deadline"],
                "hours_left": round(max(0.0, _seconds(task["deadline"]) - now) / 3600, 2)}

    def claude_room(self, conversation_id: str, via: str | None, backtest: bool = True) -> dict:
        """Whether Claude may ask a backtest for a task of its own now: what is left, refused in words otherwise."""
        with self._task_lock:
            _, task = self._claudes(conversation_id)
            used = self.backtests_used(conversation_id)
        now = self._clock()
        budget = task["budget"]
        left = int(budget.get("backtests") or 0) - used
        if backtest and stamp(now) >= task["deadline"]:
            raise NotPossible(f"The task's deadline ({task['deadline']} UTC) is past: no backtest more; conclude it with "
                              "task_done")
        if backtest and left <= 0:
            raise NotPossible(f"The task's {budget['backtests']} backtests are used: conclude it with task_done, or "
                              "start a task after it")
        return self._left(conversation_id, task, used, now)

    def claude_ran(self, conversation_id: str, run_id: str, tool: str, via: str | None) -> dict:
        """A run Claude asked for a task of its own, counted in its backtests: what is left."""
        if not RUN.fullmatch(str(run_id or "")):
            raise InvalidRequest("A run's id is YYYYMMDD-HHMMSS-xxxxxx")
        now = self._clock()
        with self._task_lock:
            # Counted whoever works on it now: it was asked for the task (claude_room said so just before).
            _, task = self._task_meta(conversation_id)
            self.store.append(conversation_id, CLAUDE_JOURNAL, {"at": stamp(now), "event": "run", "via": via,
                                                                "run": run_id, "tool": tool})
            task["backtests"] = self.backtests_used(conversation_id)
            self.store.update_meta(conversation_id, task=task, updated_at=stamp(now))
        self.store.add_artefact({"at": stamp(now), "kind": "run", "conversation": conversation_id, "id": run_id,
                                 "tool": tool, "by": claude_by(via)})
        self._changed(conversation_id)
        return self._left(conversation_id, task, task["backtests"], now)

    def claude_done(self, conversation_id: str, conclusion: str, runs_kept, next_steps, next_hypotheses,
                    via: str | None) -> dict:
        """A task of Claude's ended as the agent ends one: its conclusion, the runs that show it, what comes next."""
        conclusion = str(conclusion or "").strip()
        if not conclusion or len(conclusion) > MAX_CONCLUSION:
            raise InvalidRequest(f"A conclusion says what the task found, in {MAX_CONCLUSION:,} characters at most")
        runs_kept = list(dict.fromkeys(runs_kept or []))
        if len(runs_kept) > MAX_RUNS_KEPT or not all(RUN.fullmatch(str(run)) for run in runs_kept):
            raise InvalidRequest(f"runs_kept: up to {MAX_RUNS_KEPT} runs' ids (YYYYMMDD-HHMMSS-xxxxxx)")
        next_steps = str(next_steps or "").strip() or None
        if next_steps and len(next_steps) > MAX_NEXT_STEPS:
            raise InvalidRequest(f"next_steps: {MAX_NEXT_STEPS:,} characters at most")
        _clean(f"{conclusion}\n{next_steps or ''}", "A conclusion")
        given = next_hypotheses or []
        if not isinstance(given, list) or len(given) > MAX_NEXT_HYPOTHESES:
            raise InvalidRequest(f"next_hypotheses: up to {MAX_NEXT_HYPOTHESES}")
        today = datetime.fromtimestamp(self._clock(), timezone.utc).date() + timedelta(days=1)
        hypotheses = []
        for number, fields in enumerate(given, start=1):
            if not isinstance(fields, dict):
                raise InvalidRequest(f"Next hypothesis {number} is an object: title, hypothesis, family...")
            try:
                hypotheses.append(checked_item(fields, today))
            except InvalidRequest as e:
                raise InvalidRequest(f"Next hypothesis {number}: {e}. Nothing was noted") from None
        now = self._clock()
        with self._task_lock:
            _, task = self._claudes(conversation_id)
            task.update(state=TASK_DONE, ended_at=stamp(now), backtests=self.backtests_used(conversation_id),
                        conclusion={"conclusion": conclusion, "runs_kept": runs_kept, "next_steps": next_steps,
                                    "next_hypotheses": hypotheses, "by": claude_by(via)})
            meta = self.store.update_meta(conversation_id, task=task, updated_at=stamp(now))
            self.store.append(conversation_id, CLAUDE_JOURNAL, {"at": stamp(now), "event": "done", "via": via})
        self._tell_ended(conversation_id, meta["task"])
        self._publish("agent_finished", conversation_id=conversation_id, title=meta.get("title"), outcome="done",
                      detail=None, cost_usd=0.0, task=TASK_DONE, task_detail=None, by=WORKER_CLAUDE)
        self._changed(conversation_id)
        return meta["task"]

    def expire_claude_tasks(self) -> list[str]:
        """Claude's tasks past their deadline and its grace, ended as the agent's are when their hours are over."""
        ended = []
        for listed in self.store.metas():
            task = listed.get("task") or {}
            if task.get("state") != TASK_WORKING or worker_of(task) != WORKER_CLAUDE:
                continue
            if self._clock() < _seconds(task["deadline"]) + CLAUDE_GRACE_SECONDS:
                continue
            with self._task_lock:
                _, task = self._task_meta(listed["id"])
                if task.get("state") != TASK_WORKING or worker_of(task) != WORKER_CLAUDE:
                    # Concluded, stopped or handed over since it was listed.
                    continue
                why = f"its {task['budget']['hours']:g} hours are over"
                task.update(state=TASK_ENDED, ended_at=stamp(self._clock()), ended_because=why,
                            backtests=self.backtests_used(listed["id"]))
                meta = self.store.update_meta(listed["id"], task=task)
            self._tell_ended(listed["id"], meta["task"])
            self._publish("agent_finished", conversation_id=listed["id"], title=meta.get("title"), outcome="done",
                          detail=None, cost_usd=0.0, task=TASK_ENDED, task_detail=why, by=WORKER_CLAUDE)
            ended.append(listed["id"])
        return ended

    # ── the operator's ──

    async def hand_to_agent(self, conversation_id: str, usd, by: str | None, model: str | None = None,
                            effort: str | None = None) -> dict:
        """
        A task of Claude's handed to the agent by the operator, with the dollars it may spend from now: its next
        request is asked, told what Claude noted and ran since it last took the task.
        """
        self._check_room()
        await self._check_key()
        settings = self.settings
        if isinstance(usd, bool) or not isinstance(usd, (int, float)) or not 0.5 <= usd <= settings.max_task_usd:
            raise InvalidRequest(f"The agent's dollars are from $0.50 to ${settings.max_task_usd:.2f} (max_task_usd)")
        with self._task_lock:
            meta, task = self._task_meta(conversation_id)
            if task.get("state") != TASK_WORKING:
                raise NotPossible("This task has ended: start a task after it instead")
            if worker_of(task) != WORKER_CLAUDE:
                raise NotPossible("The AI agent works on this task already")
            model, effort = self._choice(model, effort, meta)
            now = self._clock()
            if stamp(now) >= task["deadline"]:
                raise NotPossible(f"Its deadline ({task['deadline']} UTC) is past: start a task after it instead")
            lines = self.claude_lines(conversation_id)
            task["backtests"] = self.backtests_used(conversation_id, lines)
            task["spent_usd"] = round(meta.get("cost_usd") or 0.0, 6)
            budget = task["budget"] = {**task["budget"], "usd": round(task["spent_usd"] + float(usd), 2)}
            task.update(worker=WORKER_AGENT, requests=(task.get("requests") or 0) + 1)
            task.pop("handover", None)
            request = meta["request"] + 1
            if request == 0:
                prompt = task_opening(task["goal"], budget["usd"], budget["backtests"], task["deadline"])
            else:
                prompt = task_going_on(task["spent_usd"], budget["usd"], task["backtests"], budget["backtests"],
                                       task["deadline"])
            said = [claude_work_said(untold(meta, lines), task["backtests"], budget["backtests"])]
            if request == 0 and task.get("follows"):
                said.insert(0, self._followed(task["follows"]))
            prompt = "\n\n".join([prompt, *(part for part in said if part)])
            more = {"digest": digest_of(self._tools.definitions())} if request == 0 else {}
            with self._queuing(conversation_id):
                meta = self.store.update_meta(conversation_id, task=task, status="queued", request=request,
                                              requests=(meta.get("requests") or 0) + 1, updated_at=stamp(now),
                                              outcome=None, error=None, retry=False, model=model, effort=effort,
                                              # Told all of them, and the line written next.
                                              claude_told=len(lines) + 1, **more)
            self.store.append(conversation_id, CLAUDE_JOURNAL, {"at": stamp(now), "event": "handed", "to": WORKER_AGENT,
                                                                "by": by, "usd": round(float(usd), 2)})
            self._asked_now(conversation_id, request, prompt, None, "task", model, effort)
        return meta

    def _followed(self, conversation_id: str) -> str:
        """What the task this one follows found, for the agent's first request on it; nothing once it was removed."""
        try:
            _, task = self._task_meta(conversation_id)
            requests = self.conversation(conversation_id).get("requests") or []
        except (InvalidRequest, UnknownConversation):
            return ""
        last = ((requests[-1].get("answer") or {}).get("text") if requests else None)
        return followed_said(conversation_id, task, self.claude_lines(conversation_id), last)
