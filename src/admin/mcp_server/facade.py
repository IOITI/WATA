"""
What the MCP tools may use, and nothing else.

``ResearchServices`` is built from the admin's context by name, attribute by
attribute: the services that trade or speak for the operator (``services``,
``saxo``, ``config_editor``, ``risk_state``, ``notifier``, ``audit_log``,
``live_prices``, the credentials and sessions) are never handed over, so no
tool can reach them, whatever it is asked. The database is reached through
``ReadQueries``, a list of named queries, never the pool or a statement; the
configuration is read for a few facts only (``ConfigFacts``).
"""

import asyncio
import json
import os
import shutil
import time
from dataclasses import dataclass, field
from datetime import date, datetime, timezone
from typing import Any, Callable

import pytz

from src.admin.downloads import trading_hours
from src.admin.mcp_server.jobs import Jobs
from src.admin.mcp_server.limits import McpLimits
from src.admin.rule_history import RecordedRuleStore
from src.backtest.clock import TradingClock
from src.research.experiments import SERVER_FOLDER, ExperimentJournal, server_journal

# Who Claude's work is written as, whichever of its tokens asked: a token replaced keeps what it made.
CLAUDE = "claude"
RESEARCH_FOLDER = SERVER_FOLDER


def journal_of(backtests_path: str) -> ExperimentJournal:
    """The experiment journal and the lock box Claude keeps on the server, beside the backtests."""
    return server_journal(backtests_path)


class ReadQueries:
    """The queries the tools may run, by name: never the pool, a statement, or anything that writes."""

    ALLOWED = frozenset({
        "backtest_turbo_days", "backtest_recorder_days", "backtest_asset_days", "capital_instrument", "capital_assets",
        "capital_feed_state", "price_assets", "price_instrument", "price_bars", "capital_bars", "journal_between",
        "closed_positions", "last_balance", "execution_rows", "ta_signals", "ta_other_signals", "ta_rule_states",
        "ta_engine_state",
        # Saxo's order requests and one position whole, never the requests' bodies (src/admin/queries.py).
        "order_attempts", "position_record",
        # What the real trades lost between their signal and their fills (src/admin/execution_ledger.py).
        "execution_ledger_rows",
    })

    def __init__(self, queries):
        self._queries = queries

    def __getattr__(self, name):
        if name not in self.ALLOWED:
            raise AttributeError(f"{name} is not a query the research tools may run")
        return getattr(self._queries, name)


class ConfigFacts:
    """The few things of config.json the tools need, read again at each question (the operator may edit it)."""

    def __init__(self, config_path: str):
        self._config_path = config_path

    def _config(self) -> dict:
        with open(self._config_path, encoding="utf-8") as config_file:
            return json.load(config_file)

    def market(self, now: float) -> dict:
        """Whether WATA may be trading now by its live rules (``market_hours`` on a weekday); unknown counts as open."""
        try:
            zone, start_hour, end_hour = trading_hours(self._config())
            local = TradingClock(zone).local(now)
        except (OSError, ValueError, KeyError, TypeError, pytz.UnknownTimeZoneError):
            return {"open": True, "detail": "The trading hours could not be read: taken as open"}
        is_open = local.weekday() < 5 and start_hour <= local.hour < end_hour
        return {
            "open": is_open,
            "timezone": zone,
            "local_time": local.isoformat(timespec="seconds"),
            "trading_hours": f"{start_hour:02d}:00-{end_hour:02d}:00 on weekdays",
        }

    def hours(self) -> tuple[str, int, int] | None:
        """The live rules' trading hours and the timezone they are written in; None when they cannot be read."""
        try:
            return trading_hours(self._config())
        except (OSError, ValueError, KeyError, TypeError):
            return None

    def allowed_indices(self) -> list[str]:
        try:
            rules = (self._config().get("trade") or {}).get("rules") or []
        except (OSError, ValueError):
            return []
        for rule in rules:
            if isinstance(rule, dict) and rule.get("rule_type") == "allowed_indices":
                return sorted(((rule.get("rule_config") or {}).get("indice_ids") or {}).keys())
        return []


def _forward_reads(service) -> "ForwardReads | None":
    if service is None:
        return None
    return ForwardReads(start=service.start, of_experiments=service.of_experiments, checks=service.checks,
                        check=service.check, board=service.board)


@dataclass
class ForwardReads:
    """
    What the tools may do of the forward checks (src/admin/forward_checks.py): start one for a kept conclusion, read
    them, and their board against the live configuration. Never the service itself, which speaks on Telegram.
    """
    start: Callable[..., dict]
    of_experiments: Callable[[], dict]
    checks: Callable[[], list]
    check: Callable[[str], dict]
    board: Callable[[], list] = lambda: []


def _live_check_reads(service) -> "LiveCheckReads | None":
    if service is None:
        return None
    return LiveCheckReads(summary=service.summary, day=service.day)


@dataclass
class LiveCheckReads:
    """
    What the tools may read of the live check (src/admin/live_check_service.py): a rule's days side by side, and one
    day whole. Never the service itself, which links configurations and asks for runs.
    """
    summary: Callable[..., Any]
    day: Callable[..., Any]


def _market_day_reads(service) -> "MarketDayReads | None":
    if service is None:
        return None
    return MarketDayReads(overview=service.overview, day=service.day, alike=service.alike, today=service.today,
                          by_kind=service.by_kind, similar=service.similar, notes=service.day_notes)


def _day_note_write(service) -> "DayNoteWrite | None":
    return None if service is None else DayNoteWrite(add=service.add_note)


@dataclass
class MarketDayReads:
    """
    What the tools may read of the Market days page (src/admin/market_days_service.py): the sessions of a period with
    their types and the configurations set against the kinds of day, a session whole, what it looked like after its
    first minutes with the sessions like it, and the session of now. Never the service itself, which saves the page's
    thresholds and computes sessions again.
    """
    overview: Callable[..., Any]
    day: Callable[..., Any]
    alike: Callable[..., Any]
    today: Callable[..., Any]
    # The day map: every configuration on a kind of day, the sessions alike with their best and worst, the notes.
    by_kind: Callable[..., Any] = None
    similar: Callable[..., Any] = None
    notes: Callable[..., Any] = None


@dataclass
class DayNoteWrite:
    """A note kept on a session of the day map (src/admin/market_day_notes.py), as Claude or the agent: never one
    changed nor removed, never a day of the lock box."""
    add: Callable[..., Any]


@dataclass
class TaskWork:
    """
    The research tasks (AI agent › New research task), worked from outside WATA as Claude's
    (src/admin/agent/shared_tasks.py, the AI agent's service): read, made, noted, taken between two of the agent's
    requests, their backtests counted, concluded. Nothing here asks the Claude API, nor hands a task to the agent:
    that is the operator's, on its page.
    """
    tasks: Callable[[], dict]
    task: Callable[..., dict]
    new: Callable[..., dict]
    note: Callable[..., dict]
    take: Callable[..., dict]
    room: Callable[..., dict]
    ran: Callable[..., dict]
    done: Callable[..., dict]
    # One backtest asked for a task at a time: two asked at once would both find the last one free.
    asking: asyncio.Lock = field(default_factory=asyncio.Lock)


def _task_work(ctx) -> "TaskWork | None":
    """Built from the AI agent's service, whose conversations the tasks are: None while the agent is off."""
    agent = getattr(ctx, "agent", None)
    if agent is None:
        return None
    teller, queue = getattr(ctx, "teller", None), getattr(ctx, "research_queue", None)

    def new(goal, backtests, hours, via, usd=0, follows=None, tell=False):
        made = agent.new_claude_task(goal, backtests, hours, via, usd=usd, follows=follows)
        if tell and teller is not None:
            # Said on Telegram once it ends, as a task asked from its page with "Tell me on Telegram".
            teller.add(made["id"], "task")
        return made

    def done(conversation_id, conclusion, runs_kept, next_steps, next_hypotheses, via):
        """The task ended, with which of its hypotheses the research queue took: a full queue takes none."""
        ended = agent.claude_done(conversation_id, conclusion, runs_kept, next_steps, next_hypotheses, via)
        left = [each["title"] for each in (ended.get("conclusion") or {}).get("next_hypotheses") or []]
        there = {item["title"] for item in queue.load()["items"]
                 if item.get("conversation_from") == conversation_id} if left and queue is not None else set()
        return {**ended, "queued": [title for title in left if title in there],
                "not_queued": [title for title in left if title not in there]}

    return TaskWork(tasks=agent.claude_tasks, task=agent.claude_task, new=new, note=agent.claude_note,
                    take=agent.claude_take, room=agent.claude_room, ran=agent.claude_ran, done=done)


@dataclass
class ResearchServices:
    version: str
    timezone: str
    limits: McpLimits
    calls: Any
    tokens: Any
    config: ConfigFacts
    journal: ExperimentJournal
    backtests_path: str = ""
    # Backtests asked for and their results (src/admin/backtests.py).
    backtests: Any = None
    # The live trades and the rules' paper trades judged against their reference (src/admin/edge_watch_service.py):
    # read here, its guard never acted on.
    edge_watch: Any = None
    # The Pine scripts (src/admin/ta_scripts.py) and the signal rules (src/admin/ta_rules.py, read here).
    scripts: Any = None
    rules: Any = None
    # The database, by named queries only.
    queries: ReadQueries | None = None
    # Dukascopy's history, as files (src/admin/data.py).
    history: Any = None
    # Whether each finished day is written for a research machine (read only).
    research_export: Any = None
    # The admin's live events: a backtest's end is waited for there.
    events: Any = None
    # Pine studies, child processes one at a time (src/admin/studies.py).
    studies: Any = None
    # The AI agent's memory (src/admin/agent_memory.py): read, and written by memory_write as Claude's.
    memory: Any = None
    # What each container runs and what waits for the newest release, in short: read here, never applied.
    release: Callable[[], dict | None] | None = None
    # Where each script came from (src/admin/script_origins.py: LuxAlgo's Library), read here.
    origins: Any = None
    # What the pages say of each script beside its code (src/admin/script_details.py): read here; the AI agent writes
    # a family and a How it works (describe_script), the endpoint never.
    details: Any = None
    # Whether each script can become a signal rule as it is (src/admin/rule_checks.py): read, and run tests kept.
    rule_checks: Any = None
    # The experiments' kept conclusions judged on the days after them: started by a conclusion, read here.
    forward: ForwardReads | None = None
    # A rule's real trades, paper days and backtest side by side: read here, never linked nor asked.
    live_check: LiveCheckReads | None = None
    # What kind of day each session was, and how each configuration did on it: read here, its settings never saved.
    market_days: MarketDayReads | None = None
    # The day map's notes: added here, never changed nor removed.
    day_notes: DayNoteWrite | None = None
    # The research tasks, worked from outside WATA as Claude's: None while the AI agent is off.
    tasks: TaskWork | None = None
    clock: Callable[[], float] = field(default=time.time)
    # A request's idempotency key and the run it made: a request sent again is not queued twice.
    asked: dict = field(default_factory=dict)
    # The studies that outlasted their call, until job_wait gives their answers.
    jobs: Jobs = field(default_factory=Jobs)

    @classmethod
    def from_context(cls, ctx) -> "ResearchServices":
        return cls(
            version=ctx.version,
            timezone=ctx.settings.timezone,
            limits=ctx.settings.mcp_limits,
            calls=ctx.mcp_calls,
            tokens=ctx.mcp_tokens,
            config=ConfigFacts(ctx.settings.config_path),
            journal=journal_of(ctx.settings.backtests_path),
            backtests_path=ctx.settings.backtests_path,
            # Switched off in the configuration, backtests are off for Claude too.
            backtests=ctx.backtests if ctx.settings.backtests_enabled else None,
            edge_watch=getattr(ctx, "edge_watch", None) if ctx.settings.backtests_enabled else None,
            scripts=ctx.ta_scripts,
            rules=RecordedRuleStore(ctx.ta_scripts) if ctx.ta_scripts is not None else None,
            queries=ReadQueries(ctx.queries) if ctx.queries is not None else None,
            history=ctx.history,
            research_export=ctx.research,
            events=ctx.events,
            studies=ctx.studies,
            memory=getattr(ctx, "agent_memory", None),
            release=ctx.release.summary if getattr(ctx, "release", None) is not None else None,
            origins=getattr(ctx, "script_origins", None),
            details=getattr(ctx, "script_details", None),
            rule_checks=getattr(ctx, "rule_checks", None),
            forward=_forward_reads(getattr(ctx, "forward", None)) if ctx.settings.backtests_enabled else None,
            live_check=_live_check_reads(getattr(ctx, "live_check", None)) if ctx.settings.backtests_enabled else None,
            # The sessions are typed whether backtests are on or not: without them, they come without results.
            market_days=_market_day_reads(getattr(ctx, "market_days", None)),
            day_notes=_day_note_write(getattr(ctx, "market_days", None)),
            tasks=_task_work(ctx),
        )

    def service(self):
        """The backtests, or a refusal when the operator switched them off."""
        if self.backtests is None:
            from src.admin.mcp_server.budget import Refused

            raise Refused("Backtests are switched off in the configuration (admin.backtests_enabled)")
        return self.backtests

    def origin_of(self, script_id: str, version: int, source: Callable[[], str] | None = None) -> dict | None:
        """Where a script's version came from: as recorded, or as its header says. None when unknown."""
        if self.origins is None or self.scripts is None:
            return None
        return self.origins.of(script_id, version, source or (lambda: self.scripts.source(script_id, version)))

    def details_of(self, script_id: str) -> dict | None:
        """A script's star, family and How it works (without its text) and whether it has a picture; None unknown."""
        if self.details is None:
            return None
        try:
            found = self.details.of(script_id)
        except Exception:
            # A script gone meanwhile, or details that cannot be read: listed without them.
            return None
        return {"favourite": found["favourite"], "family": found["family"], "how": found["how"],
                "picture": found["picture"] is not None or found["luxalgo_picture"] is not None}

    def now_iso(self) -> str:
        return datetime.fromtimestamp(self.clock(), timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")

    def today(self) -> date:
        return TradingClock(self.timezone).day_of(self.clock())

    def free_disk_gb(self) -> float | None:
        try:
            return shutil.disk_usage(self.backtests_path or ".").free / 1024 ** 3
        except OSError:
            return None
