"""
Settings and shared dependencies of the admin application.

Routes reach everything outside the process (PostgreSQL, the other services,
the Saxo token files, Telegram) through the AdminContext, which is what tests
replace with fakes.
"""

import asyncio
import logging
import os
import time
from dataclasses import dataclass, field
from typing import Any, Awaitable, Callable

from fastapi import Request

from src.admin.agent.settings import AgentSettings
from src.admin.auth import CredentialStore, LoginThrottle, SessionStore, TrustedProxies, client_ip
from src.admin.events import EventHub
from src.admin.mcp_server.limits import McpLimits

logger = logging.getLogger(__name__)
# What an audit's announcement holds at most: Telegram takes 4,096 characters a message.
TELEGRAM_MOST_CHARACTERS = 3500

NOTIFICATION_TIMEOUT_SECONDS = 5
# The reverse proxy in front of the admin: the Traefik container of docker-compose.yml.
DEFAULT_TRUSTED_PROXY_HOSTS = ("traefik",)


def read_version() -> str:
    try:
        version_file = os.path.join(os.path.dirname(os.path.dirname(os.path.dirname(__file__))), "VERSION")
        with open(version_file, "r") as file_handle:
            return file_handle.read().strip()
    except Exception:
        return "unknown"


def _as_host_list(value) -> tuple[str, ...]:
    if isinstance(value, str):
        return (value,)
    if isinstance(value, (list, tuple)) and all(isinstance(host, str) for host in value):
        return tuple(value)
    raise ValueError("Config field 'admin.trusted_proxy_hosts' must be a list of host names or addresses")


@dataclass
class AdminSettings:
    config_path: str
    log_path: str
    timezone: str
    api_host: str = "0.0.0.0"
    api_port: int = 8082
    credentials_path: str = "/app/var/lib/admin/credentials.json"
    # Backtests asked for from the interface: their results, and the prices they run on.
    backtests_enabled: bool = True
    backtests_path: str = "/app/var/lib/backtests"
    # One run at a time beside the trading services; a research machine (lab/) runs several, over longer periods.
    backtests_workers: int = 1
    backtests_max_queued: int = 10
    backtests_max_period_days: int = 365
    # The Pine runner's answers kept for the runs asked again (_signal_cache): pruned, oldest first, past this.
    backtests_signal_cache_mb: int = 1024
    price_history_path: str = "/app/var/lib/price_history"
    # The database's dumps (pg_backup1), only read: health says the last one.
    backups_path: str = "/app/var/lib/backups"
    # The Pine scripts and chart layouts of the Technical Analysis pages, inside the
    # admin's own folder: the signal engine mounts this subfolder alone, read-only.
    ta_path: str = "/app/var/lib/admin/ta"
    session_idle_minutes: int = 60
    session_max_age_minutes: int = 720
    cookie_secure: bool = True
    actions_enabled: bool = True
    config_edit_enabled: bool = True
    # Whose X-Forwarded-For header says where a request comes from: host names,
    # addresses or networks. Anything else is known by its own address.
    trusted_proxy_hosts: tuple[str, ...] = DEFAULT_TRUSTED_PROXY_HOSTS
    # The MCP endpoint for Claude (src/admin/mcp_server/): off unless asked for, and then
    # opened only with a token of this file (watamcptoken on the server).
    mcp_enabled: bool = False
    mcp_tokens_path: str = "/app/var/lib/admin/mcp_tokens.json"
    mcp_limits: McpLimits = field(default_factory=McpLimits)
    # The AI agent of the pages (src/admin/agent/): off unless asked for, its conversations kept as files
    # beside the scripts' folder (which the signal engine mounts alone).
    ai_agent: AgentSettings = field(default_factory=AgentSettings)
    agent_path: str = "/app/var/lib/admin/agent"
    # LuxAlgo's public MCP tools (src/admin/luxalgo.py): its Library, market trackers and prop-firm tools, for the AI
    # agent and the Technical Analysis pages. Off unless asked for.
    luxalgo_enabled: bool = False

    @classmethod
    def from_config(cls, config_manager) -> "AdminSettings":
        admin_config = config_manager.get_config_value("admin", {})
        mcp_enabled = admin_config.get("mcp_enabled", cls.mcp_enabled)
        if not isinstance(mcp_enabled, bool):
            raise ValueError("Config field 'admin.mcp_enabled' must be true or false")
        luxalgo_enabled = admin_config.get("luxalgo_enabled", cls.luxalgo_enabled)
        if not isinstance(luxalgo_enabled, bool):
            raise ValueError("Config field 'admin.luxalgo_enabled' must be true or false")
        return cls(
            config_path=config_manager.config_path,
            log_path=config_manager.get_logging_config()["persistant"]["log_path"],
            timezone=config_manager.get_config_value("trade.config.general.timezone", "Europe/Paris"),
            api_host=admin_config.get("api_host", cls.api_host),
            api_port=admin_config.get("api_port", cls.api_port),
            credentials_path=admin_config.get("persistant", {}).get("credentials_path", cls.credentials_path),
            backtests_enabled=admin_config.get("backtests_enabled", cls.backtests_enabled),
            backtests_workers=int(admin_config.get("backtests_workers", cls.backtests_workers)),
            backtests_max_queued=int(admin_config.get("backtests_max_queued", cls.backtests_max_queued)),
            backtests_max_period_days=int(admin_config.get("backtests_max_period_days", cls.backtests_max_period_days)),
            backtests_signal_cache_mb=int(admin_config.get("backtests_signal_cache_mb", cls.backtests_signal_cache_mb)),
            backtests_path=admin_config.get("persistant", {}).get("backtests_path", cls.backtests_path),
            price_history_path=admin_config.get("persistant", {}).get("price_history_path", cls.price_history_path),
            backups_path=admin_config.get("persistant", {}).get("backups_path", cls.backups_path),
            ta_path=admin_config.get("persistant", {}).get("ta_path", cls.ta_path),
            session_idle_minutes=admin_config.get("session_idle_minutes", cls.session_idle_minutes),
            session_max_age_minutes=admin_config.get("session_max_age_minutes", cls.session_max_age_minutes),
            cookie_secure=admin_config.get("cookie_secure", cls.cookie_secure),
            actions_enabled=admin_config.get("actions_enabled", cls.actions_enabled),
            config_edit_enabled=admin_config.get("config_edit_enabled", cls.config_edit_enabled),
            trusted_proxy_hosts=_as_host_list(admin_config.get("trusted_proxy_hosts", cls.trusted_proxy_hosts)),
            mcp_enabled=mcp_enabled,
            mcp_tokens_path=admin_config.get("persistant", {}).get("mcp_tokens_path", cls.mcp_tokens_path),
            mcp_limits=McpLimits.from_config(admin_config.get("mcp")),
            ai_agent=AgentSettings.from_config(admin_config.get("ai_agent")),
            agent_path=admin_config.get("persistant", {}).get("agent_path", cls.agent_path),
            luxalgo_enabled=luxalgo_enabled,
        )


@dataclass
class AdminContext:
    config_manager: Any
    settings: AdminSettings
    credentials: CredentialStore
    sessions: SessionStore
    throttle: LoginThrottle
    queries: Any
    services: Any
    saxo: Any
    config_editor: Any
    # The one thing the admin writes to the database: the pause of new entries.
    # Through a connection of its own, the rest being read through a read-only pool.
    risk_state: Any = None
    audit_log: Any = None
    # Backtests run as child processes, and their results kept as files (src/admin/backtests.py).
    backtests: Any = None
    # The downloads of Dukascopy's history and keeping it up to date (src/admin/downloads.py).
    downloads: Any = None
    # Each finished day written as files for a research machine (src/admin/research_export.py).
    research: Any = None
    # Each shadow rule's finished days traded on paper (src/admin/paper.py).
    paper: Any = None
    # The backtest configurations, each made again after each trading day once switched on (src/admin/backtest_nightly.py).
    nightly: Any = None
    # The experiments' kept conclusions judged on the days after them (src/admin/forward_checks.py).
    forward: Any = None
    # Each signal rule's real trades, paper days and backtest set side by side, and the backtest calibrated on the live
    # trades each evening (src/admin/live_check_service.py).
    live_check: Any = None
    # The live trades and the rules' paper trades judged against their reference, and the edge guard
    # (src/admin/edge_watch_service.py).
    edge_watch: Any = None
    # What kind of day each session of the index was, and how the backtests did on each (src/admin/market_days_service.py).
    market_days: Any = None
    # Each run and each study made again by the Go beside the Python (src/admin/go_beside.py).
    go_beside: Any = None
    # The prices fetched from Dukascopy, read as files for the Data pages (src/admin/data.py).
    history: Any = None
    # The live prices of the Capital.com feed, for the charts that follow them (src/admin/live_prices.py).
    live_prices: Any = None
    # The Pine scripts of the Technical Analysis pages, kept as files (src/admin/ta_scripts.py).
    ta_scripts: Any = None
    # The tokens the MCP endpoint is opened with, and what was asked of it (src/admin/mcp_server/).
    mcp_tokens: Any = None
    mcp_calls: Any = None
    # The operator's pause of the endpoint, from the System page (src/admin/mcp_server/pause.py).
    mcp_pause: Any = None
    # The Pine studies, child processes one at a time (src/admin/studies.py): always there, each started only when asked.
    studies: Any = None
    # The control service, which restarts WATA's containers for the admin (src/admin/service_control.py),
    # and the restarts asked of it, one plan at a time (src/admin/service_restart.py).
    service_control: Any = None
    restarts: Any = None
    # The release each container runs and the requests to apply the newest (src/admin/release.py): watadeploy's
    # status read, a request written; never Docker nor the pins.
    release: Any = None
    # The credentials sealed in PostgreSQL (src/admin/vault.py): listed, set, rotated; never read back.
    vault: Any = None
    # The server's disk as the hourly samples of watadisk say it (src/admin/disk.py): read-only.
    disk: Any = None
    # What the Disk page may clean up (src/admin/disk_cleanups.py): the server's through watadeploy.
    disk_cleanups: Any = None
    # The AI agent of the pages (src/admin/agent/service.py): with admin.ai_agent.enabled only.
    agent: Any = None
    # Its daily debrief (src/admin/agent_debrief.py): with the agent, acting only while debrief_enabled.
    debrief: Any = None
    # What it says on Telegram once written (src/admin/agent_telegram.py): with the agent.
    teller: Any = None
    # Its morning briefing (src/admin/agent_briefing.py): with the agent, acting only while briefing_enabled.
    briefing: Any = None
    # Its triage of the alerts as they fire (src/admin/agent_triage.py): with admin.ai_agent.triage_enabled only.
    triage: Any = None
    # Its go-live dossiers of the rules ready (src/admin/agent_dossier.py): with the agent, acting while dossier_when_ready.
    dossiers: Any = None
    # Its routines, research tasks that come back by themselves (src/admin/agent_routines.py): with the agent.
    routines: Any = None
    # Its skeptic's reviews of the kept conclusions (src/admin/agent_skeptic.py): with the agent, acting while
    # skeptic_review.
    skeptic: Any = None
    # The hypotheses waiting to be tried, the operator's and the agent's (src/admin/research_queue.py), beside the
    # conversations: there whether the agent is on or not, worked by the autopilot routine.
    research_queue: Any = None
    # LuxAlgo's MCP tools (src/admin/luxalgo.py) and the admin's sign-in to a LuxAlgo account
    # (src/admin/luxalgo_auth.py), while admin.luxalgo_enabled.
    luxalgo: Any = None
    luxalgo_sign_in: Any = None
    # Where each Pine script came from (src/admin/script_origins.py: LuxAlgo's Library), beside the scripts.
    script_origins: Any = None
    # What the Indicators pages say of a script beside its code (src/admin/script_details.py): its star, family,
    # picture and How it works.
    script_details: Any = None
    # What WATA's check found of LuxAlgo's indicators, and the checks asked (src/admin/luxalgo_compat.py).
    luxalgo_compat: Any = None
    luxalgo_checks: Any = None
    # Whether each script, and each LuxAlgo indicator read whole, can become a signal rule as it is, and the run
    # tests asked (src/admin/rule_checks.py).
    rule_checks: Any = None
    # Its memory (src/admin/agent_memory.py), beside its conversations: there whether the agent is on or not, read by
    # the Memory page and by Claude Code's endpoint too.
    agent_memory: Any = None
    # Nobody's X-Forwarded-For header is believed unless said otherwise.
    trusted_proxies: TrustedProxies = field(default_factory=TrustedProxies)
    events: EventHub = field(default_factory=EventHub)
    notifier: Callable[[str], Awaitable[None]] | None = None
    version: str = "unknown"
    started_at: float = field(default_factory=time.time)
    closers: list[Callable[[], Awaitable[None]]] = field(default_factory=list)
    _background_tasks: set = field(default_factory=set)

    async def _notify(self, message: str) -> None:
        try:
            await asyncio.wait_for(self.notifier(message), timeout=NOTIFICATION_TIMEOUT_SECONDS)
        except Exception as e:
            logger.warning(f"Unable to send the admin notification to Telegram: {e}")

    def audit(self, request: Request, action: str, detail: str = "") -> None:
        """Record an operator action in the admin log and announce it on Telegram."""
        ip = client_ip(request, self.trusted_proxies)
        logger.info(f"AUDIT ip={ip} action={action} {detail}".rstrip())
        if self.audit_log is not None:
            self.audit_log.append(ip, action, detail)
        if self.notifier is None:
            return
        lines = [f"🛠 WATA Admin: {action}", detail, f"From {ip}"]
        text = "\n".join(line for line in lines if line)
        if len(text) > TELEGRAM_MOST_CHARACTERS:
            # Telegram refuses a longer message, and the telegram service drops what it refuses: the announcement
            # would never arrive. Its start and its address kept.
            tail = f"… (cut: the whole entry is in the audit trail)\nFrom {ip}"
            text = text[:TELEGRAM_MOST_CHARACTERS - len(tail)] + tail
        # In the background: a slow RabbitMQ must not hold up the operator's request.
        task = asyncio.create_task(self._notify(text))
        self._background_tasks.add(task)
        task.add_done_callback(self._background_tasks.discard)

    async def close(self) -> None:
        for closer in self.closers:
            try:
                await closer()
            except Exception as e:
                logger.warning(f"Error while shutting down the admin: {e}")


def agent_of(ctx):
    """
    The AI agent over the admin's services, given what it may read of the admin
    itself (src/admin/agent_ops.py): its health, its services' logs when
    admin.ai_agent.read_logs allows, trading now, what changed, the TA engine's
    last minutes, what waits to be deployed, and LuxAlgo's tools while
    admin.luxalgo_enabled (never a service: src/admin/agent/ reaches none,
    tests/test_agent_boundary.py).
    """
    from src.admin.agent.service import build_agent
    from src.admin.agent_ops import luxalgo_reads, ops_reads

    return build_agent(ctx, ops=ops_reads(ctx), luxalgo=luxalgo_reads(ctx), brief=research_brief_of(ctx))


def research_brief_of(ctx):
    """
    What a research task is told of the research so far at its first request (src/admin/research_brief.py): read from
    the experiment journal, the forward checks with their challenger board, the research queue and, for a routine's
    task, what its routine's task before it concluded. Never a service: the agent is handed the text alone.
    """
    from src.admin.research_brief import brief
    from src.admin.research_queue import tired_families
    from src.admin.track_record import record
    from src.research.experiments import server_journal

    def last_task_of(by: str | None, conversation_id: str) -> dict | None:
        routines, agent = getattr(ctx, "routines", None), getattr(ctx, "agent", None)
        if not (by or "").startswith("routine:") or routines is None or agent is None:
            return None
        routine = next((found for found in routines.store.load()["routines"] if f"routine:{found['id']}" == by), None)
        for run in (routine or {}).get("runs") or []:
            if run.get("conversation") in (None, conversation_id):
                continue
            try:
                task = agent.conversation(run["conversation"]).get("task") or {}
            except Exception:
                continue
            if task.get("state") in ("done", "ended"):
                said = task.get("conclusion") or {}
                return {"conclusion": said.get("conclusion") or f"ended: {task.get('ended_because')}",
                        "next_steps": said.get("next_steps")}
        return None

    def said(meta: dict) -> str | None:
        task = meta.get("task") or {}
        journal = server_journal(ctx.settings.backtests_path)
        experiments = journal.experiments()
        forward = getattr(ctx, "forward", None)
        checks = forward.of_experiments() if forward is not None else {}
        board = forward.board() if forward is not None else []
        found = record(experiments, checks)
        queue = ctx.research_queue.load(tired_families(found))["items"] if ctx.research_queue is not None else []
        lockbox = journal.lockbox()
        return brief(experiments=experiments, checks=checks, record=found, queue=queue, board=board,
                     family=(task.get("hypothesis") or {}).get("family"),
                     last_task=last_task_of(task.get("by"), meta["id"]),
                     lockbox={"from": lockbox["from"].isoformat(),
                              "to": lockbox["to"].isoformat() if lockbox.get("to") else None} if lockbox else None)

    return said


def build_context(config_manager) -> AdminContext:
    """The context used in production, wired to the real services."""
    import httpx

    from src.admin.agent_memory import memory_of
    from src.admin.research_queue import ResearchQueue
    from src.admin.release import Release
    from src.admin.audit import AuditLog
    from src.admin.backtests import BacktestService
    from src.admin.config_editor import ConfigEditor
    from src.admin.data import PriceHistory
    from src.admin.downloads import HistoryDownloads, config_hours, may_be_trading
    from src.admin.live_prices import LivePrices, rabbitmq_source
    from src.admin.mcp_server.calls import CallLog
    from src.admin.mcp_server.pause import McpPause
    from src.admin.queries import AdminQueries, LazyDatabase
    from src.admin.paper import PaperTrading
    from src.admin.disk import DISK_PATH, DiskWatch
    from src.admin.edge_watch_service import EdgeWatch
    from src.admin.research_export import ResearchExport
    from src.admin.errors import ServiceUnavailable
    from src.admin.mcp_token_store import DbTokenStore
    from src.admin.service_control import ServiceControl
    from src.admin.vault import AdminVault
    from src.admin.ta_rules import RuleStore
    from src.admin.saxo import AdminSaxo
    from src.admin.script_details import ScriptDetails
    from src.admin.go_beside import BOTH, GoBeside, language, launcher
    from src.admin.script_origins import ScriptOrigins
    from src.admin.services import WataServices
    from src.admin.ta_scripts import ScriptStore
    from src.database.postgres import AsyncDbRiskStateManager, PostgresConnectionManager
    from src.mq_telegram.async_tools import AsyncTelegramSender

    settings = AdminSettings.from_config(config_manager)
    events = EventHub()

    downloads = HistoryDownloads(
        prices_root=settings.price_history_path,
        hours=config_hours(settings.config_path),
        publish=events.publish,
        # The switch and the days settled, kept there by the former backtester.
        legacy_state=os.path.join(settings.backtests_path, "_fetch"),
    )
    ta_scripts = ScriptStore(settings.ta_path)
    # The language the backtests and the studies are made in (WATA_RUNTIME_BACKTESTS): Python unless it says otherwise.
    made_in = language()
    backtests = BacktestService(
        root=settings.backtests_path,
        prices_root=settings.price_history_path,
        config_path=settings.config_path,
        scripts=ta_scripts,
        publish=events.publish,
        workers=settings.backtests_workers,
        max_queued=settings.backtests_max_queued,
        max_period_days=settings.backtests_max_period_days,
        signal_cache_bytes=settings.backtests_signal_cache_mb * 1024 * 1024,
        launcher=launcher(made_in),
    )

    postgres_config = config_manager.get_config_value("postgresql", {})
    dsn = postgres_config.get("dsn", "postgresql://wata:wata@localhost:5432/wata")
    database = LazyDatabase(
        PostgresConnectionManager(
            dsn=dsn,
            # A pool of its own, small and read-only: the admin must neither
            # starve the trading services of connections nor write their tables.
            min_size=1,
            max_size=3,
            server_settings={"default_transaction_read_only": "on"},
        )
    )
    # Opened on first use and used for one statement at a time (pause, resume).
    pause_database = LazyDatabase(PostgresConnectionManager(dsn=dsn, min_size=0, max_size=1))
    http_client = httpx.AsyncClient(timeout=3.0)
    telegram_sender = AsyncTelegramSender(config_manager)
    rabbitmq = config_manager.get_rabbitmq_config()
    rabbitmq_url = (
        f"amqp://{rabbitmq['authentication']['username']}:{rabbitmq['authentication']['password']}@{rabbitmq['hostname']}/"
    )

    queries = AdminQueries(database, settings.timezone)
    version = read_version()
    service_control = ServiceControl()
    vault = AdminVault(reader=database, writer=pause_database, config_manager=config_manager,
                       feed_state=queries.capital_feed_state)
    mcp_tokens = DbTokenStore(reader=database, writer=pause_database, legacy_path=settings.mcp_tokens_path)

    async def internal_token() -> str:
        # Opened again at the first signal sent from the pages and after a refusal: rotated since.
        value = await vault.open("internal.token")
        if not value:
            raise ServiceUnavailable("web_server: no internal token is set (Credentials)")
        return value["token"]
    # Claude Code's endpoint and the AI agent run the same Pine studies, LuxAlgo's indicators are checked with them,
    # and the run test of a script's rule check is one: there whatever is switched on, a study only starts when asked.
    from src.admin.backtests import SIGNAL_CACHE_FOLDER
    from src.admin.studies import StudyService

    studies = StudyService(
        root=os.path.join(settings.backtests_path, "_studies"), ta_root=settings.ta_path,
        prices_root=settings.price_history_path,
        # The runner's answers the backtests keep: a study and a run of the same days share them.
        signal_cache=os.path.join(settings.backtests_path, SIGNAL_CACHE_FOLDER),
        memory_mb=settings.mcp_limits.study_memory_mb, timeout_seconds=settings.mcp_limits.study_timeout_seconds,
        minutes_per_hour=settings.mcp_limits.study_minutes_per_hour, launcher=launcher(made_in),
    )

    ctx = AdminContext(
        config_manager=config_manager,
        settings=settings,
        credentials=CredentialStore(settings.credentials_path),
        sessions=SessionStore(
            idle_seconds=settings.session_idle_minutes * 60,
            max_age_seconds=settings.session_max_age_minutes * 60,
        ),
        throttle=LoginThrottle(),
        queries=queries,
        services=WataServices(
            config_manager,
            http_client,
            web_server_token_getter=internal_token,
        ),
        saxo=AdminSaxo(reader=database, writer=pause_database, config_manager=config_manager),
        config_editor=ConfigEditor(settings.config_path),
        risk_state=AsyncDbRiskStateManager(pause_database),
        audit_log=AuditLog(os.path.join(settings.log_path, "wata-admin", "audit.jsonl")),
        backtests=backtests,
        downloads=downloads,
        research=ResearchExport(
            prices_root=settings.price_history_path, queries=queries, config_path=settings.config_path, version=version,
        ),
        paper=PaperTrading(
            backtests=backtests, queries=queries, rules=RuleStore(ta_scripts),
            config_path=settings.config_path, notify=telegram_sender.send,
        ),
        history=PriceHistory(settings.price_history_path),
        live_prices=LivePrices(rabbitmq_source(rabbitmq_url)),
        ta_scripts=ta_scripts,
        mcp_tokens=mcp_tokens,
        mcp_calls=CallLog(os.path.join(settings.log_path, "wata-admin", "mcp.jsonl")),
        mcp_pause=McpPause(os.path.join(os.path.dirname(settings.mcp_tokens_path), "mcp_pause.json")),
        studies=studies,
        service_control=service_control,
        release=Release(),
        vault=vault,
        script_origins=ScriptOrigins(settings.ta_path),
        script_details=ScriptDetails(ta_scripts),
        agent_memory=memory_of(settings.agent_path),
        research_queue=ResearchQueue(settings.agent_path),
        trusted_proxies=TrustedProxies(settings.trusted_proxy_hosts),
        events=events,
        notifier=telegram_sender.send,
        version=version,
        closers=[backtests.close, downloads.close, database.close, pause_database.close, http_client.aclose, telegram_sender.close,
                 service_control.close, studies.close],
    )
    # The disk as watadisk samples it on the host, read from its folder (mounted read-only; another for the
    # development admin and the lab), what was said kept in the admin's own folder.
    ctx.disk = DiskWatch(
        config_path=settings.config_path, prices_root=settings.price_history_path,
        root=os.environ.get("WATA_DISK_PATH", DISK_PATH),
        state_folder=os.path.join(os.path.dirname(settings.agent_path.rstrip("/")), "disk"),
        notify=telegram_sender.send, publish=events.publish,
    )
    from src.admin.agent.verdicts import VerdictStore
    from src.admin.backtest_nightly import NightlyBacktests
    from src.admin.disk_cleanups import DiskCleanups

    # A configuration's nightly run keeps the runs the AI agent gave a verdict on: their verdicts stay on something.
    verdicts = VerdictStore(settings.agent_path)
    ctx.nightly = NightlyBacktests(
        backtests=backtests, queries=queries, config_path=settings.config_path, notify=telegram_sender.send,
        verdict_runs=lambda: {about.split(":", 1)[1] for about in verdicts.all() if about.startswith("run:")},
    )

    from src.admin.forward_checks import ForwardChecks

    # Each kept conclusion of the experiment journal judged on the days after it, after the nightly runs.
    ctx.forward = ForwardChecks(
        root=settings.backtests_path, backtests=backtests, queries=queries, config_path=settings.config_path,
        nightly=ctx.nightly, notify=telegram_sender.send, publish=events.publish,
    )

    from src.admin.live_check_service import LiveCheck

    # Each signal rule's days side by side: its real trades, its paper days, the backtest configuration linked to it and
    # that configuration made again each evening with what the live trades measured, after the nightly runs.
    ctx.live_check = LiveCheck(
        root=settings.backtests_path, backtests=backtests, queries=queries, rules=RuleStore(ta_scripts),
        config_path=settings.config_path, nightly=ctx.nightly,
    )

    from src.admin.market_days_service import AssetReader, MarketDaysService

    # Each session of the index, kept beside the backtests; the configurations' results only while backtests are on
    # (each with every run of it: the day map reads a day from the newest that tested it), and with them each live
    # rule's real trades (read, never written) and days on paper as rows of their own.
    ctx.market_days = MarketDaysService(
        root=settings.backtests_path, config_path=settings.config_path, reader=AssetReader(queries, ctx.history),
        backtests=backtests if settings.backtests_enabled else None,
        configurations=(lambda: ctx.nightly.configurations(every_run=True)) if settings.backtests_enabled else None,
        rules=lambda: RuleStore(ta_scripts).load()["rules"], positions=queries.rule_positions_between,
    )
    # A run's days get their shape, size and gap from here as it starts: the run types nothing itself.
    backtests.provide_day_kinds(ctx.market_days.kinds_between, ctx.market_days.typing_digest)

    if made_in == BOTH:
        ctx.go_beside = GoBeside(
            backtests=backtests, studies=studies,
            closed=lambda: not may_be_trading(config_hours(settings.config_path), time.time()),
        )

    ctx.disk_cleanups = DiskCleanups(disk=ctx.disk, release=ctx.release, backtests=backtests, studies=studies)
    # The live trades and the rules' paper trades judged against their reference; its guard pauses entries through
    # the admin's one writable connection, as the operator's pause does.
    ctx.edge_watch = EdgeWatch(
        root=settings.backtests_path, backtests=backtests, queries=queries, rules=RuleStore(ta_scripts),
        risk_state=ctx.risk_state, config_path=settings.config_path,
        notify=telegram_sender.send, publish=events.publish, audit_log=ctx.audit_log,
    )
    from src.admin.rule_checks import RuleCheckStore, RuleChecks
    from src.research.experiments import ExperimentJournal

    # Claude's research lock box (beside the backtests, as the MCP endpoint keeps it): a run test asked without its
    # days leaves those out.
    research = os.path.join(settings.backtests_path, "_research")
    lockbox = ExperimentJournal(os.path.join(research, "experiments.jsonl"), os.path.join(research, "lockbox.json")).lockbox
    ctx.rule_checks = RuleChecks(RuleCheckStore(settings.ta_path), ta_scripts, studies, lockbox=lockbox)
    ctx.closers.append(ctx.rule_checks.close)
    if settings.luxalgo_enabled:
        from src.admin.luxalgo import LuxAlgo
        from src.admin.luxalgo_auth import LuxAlgoSignIn
        from src.admin.luxalgo_compat import CompatChecker, CompatStore

        ctx.luxalgo_sign_in = LuxAlgoSignIn(vault=vault)
        ctx.luxalgo = LuxAlgo(bearer=ctx.luxalgo_sign_in.bearer)
        ctx.luxalgo_compat = CompatStore(settings.ta_path)
        ctx.luxalgo_checks = CompatChecker(ctx.luxalgo_compat, ctx.luxalgo, studies, rule_checks=ctx.rule_checks)
    if settings.ai_agent.enabled:
        from src.admin import (agent_briefing, agent_debrief, agent_dossier, agent_routines, agent_skeptic, agent_telegram,
                               agent_triage)

        ctx.agent = agent_of(ctx)
        ctx.closers.insert(0, ctx.agent.close)
        ctx.teller = agent_telegram.AgentTeller(agent=ctx.agent, path=os.path.join(settings.agent_path, agent_telegram.FILE),
                                                notify=telegram_sender.send)
        ctx.debrief = agent_debrief.DailyDebrief(agent=ctx.agent, queries=queries, config_path=settings.config_path,
                                                 path=os.path.join(settings.agent_path, agent_debrief.FILE),
                                                 teller=ctx.teller)
        ctx.briefing = agent_briefing.MorningBriefing(agent=ctx.agent, config_path=settings.config_path,
                                                      path=os.path.join(settings.agent_path, agent_briefing.FILE),
                                                      teller=ctx.teller)
        if settings.ai_agent.triage_enabled:
            ctx.triage = agent_triage.triage_of(ctx, ctx.teller)
        ctx.dossiers = agent_dossier.dossiers_of(ctx, ctx.teller)
        ctx.routines = agent_routines.routines_of(ctx, ctx.teller)
        ctx.skeptic = agent_skeptic.skeptic_of(ctx)
    return ctx
