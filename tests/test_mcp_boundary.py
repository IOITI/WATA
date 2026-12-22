"""
What the MCP endpoint can never reach: nothing that trades, speaks for the
operator or holds a credential. Tested by what the tools are given (the
context's attributes that matter are tripwires, and every tool is called) and
by what their code may import. The admin already imports the Saxo client
through the backtest code, so "never imported" could not be the test.
"""

import ast
import asyncio
import pathlib

import pytest
from mcp import Client

from src.admin.agent.store import ConversationStore
from src.admin.mcp_server.facade import ResearchServices
from src.admin.mcp_server.limits import McpLimits
from src.admin.mcp_server.server import build_server
from src.admin.ta_scripts import ScriptStore
from tests.test_admin_api import config_path, make_ctx  # noqa: F401 (fixtures)
from tests.test_admin_ta_rules import BANDS, MATHS, STRATEGY
from tests.test_agent_loop import FakeProvider
from tests.test_agent_tasks import agent_of
from tests.test_mcp_gate import mcp_ctx
from tests.test_mcp_tools_read import FakeQueries

FORBIDDEN_CONTEXT = (
    "services", "saxo", "config_editor", "risk_state", "notifier", "audit_log", "live_prices", "credentials",
    "sessions", "throttle", "config_manager", "downloads", "paper", "service_control", "restarts", "vault",
)

# What the MCP endpoint's code and the research method may import of WATA's own.
ALLOWED_IMPORTS = (
    "src.admin.mcp_server", "src.research",
    "src.admin.asset_bars", "src.admin.backtest_requests", "src.admin.data", "src.admin.downloads",
    "src.admin.errors", "src.admin.prices", "src.admin.processes", "src.admin.studies", "src.admin.ta_compare",
    "src.admin.ta_rules", "src.admin.ta_scripts", "src.admin.auth", "src.admin.ta_readiness",
    # The rule store that keeps what each rule ran: Claude's shadow rules are saved through it.
    "src.admin.rule_history",
    # Pure: the refusal runs of the Orders page.
    "src.admin.order_requests",
    # Pure: a run's trades as R-multiples, for LuxAlgo's prop-firm simulator (backtest_result part r_series).
    "src.admin.propfirm_check",
    # Pure but for its SQL: what the real trades lost between their signal and their fills (data_execution's ledger).
    "src.admin.execution_ledger",
    # Whether a script can become a signal rule: its reports read, Claude's run tests kept beside the operator's.
    "src.admin.rule_checks",
    "src.backtest.clock", "src.ta_engine.runner", "src.ta_engine.replay", "src.ta_engine.bars", "src.ta_engine.rules",
    # Pure: what price did after a moment (the edge's moves) and what kind of day it was, which chart_view reads a
    # day with; never a run's simulation.
    "src.backtest.data", "src.backtest.edge", "src.backtest.regimes",
    "src.ta_engine.signals", "src.price_history.process",
    # Pure: the names of WATA's assets, which a check's made-up series is asked by.
    "src.ta_engine.tickers",
    # The study child reads the configuration for the database's address, as a backtest's child does.
    "src.configuration",
    # The AI agent's memory, which the endpoint reads, and keeps entries in as Claude (memory_write): never forgets,
    # locks or renames one.
    "src.admin.agent_memory",
    # Pure: the bar a run is held to (as the pages judge it), the criteria an experiment set itself, and the record of
    # how the families' kept conclusions held on later days.
    "src.admin.run_verdict", "src.admin.track_record",
    # A run's trade autopsy (pure method, its glue reading the index's bars as data_bars does), and its sweep's
    # plateaus (pure).
    "src.admin.autopsy", "src.admin.sweep_plateau",
)
NEVER = (
    "src.admin.routers", "src.admin.services", "src.admin.config_editor", "src.admin.live_prices", "src.admin.queries",
    "src.admin.context", "src.admin.actions", "src.trade", "src.trader", "src.web_server", "src.mq_telegram",
    "src.saxo_openapi", "src.saxo_authen", "src.saxo_streaming", "src.position_monitor", "src.scheduler",
    "src.capital_feed", "src.database", "src.watchlist_manager", "src.service_control", "src.admin.service_control",
    "src.admin.service_restart", "src.vault", "src.admin.vault", "src.admin.mcp_token_store", "src.admin.saxo",
)


class Tripwire:
    """Stands for something no tool may use: any use is written down."""

    touched: list = []

    def __init__(self, name):
        object.__setattr__(self, "_name", name)

    def __getattr__(self, attribute):
        Tripwire.touched.append(f"{self._name}.{attribute}")
        raise AssertionError(f"An MCP tool used {self._name}.{attribute}")

    def __call__(self, *args, **kwargs):
        Tripwire.touched.append(f"{self._name}()")
        raise AssertionError(f"An MCP tool called {self._name}")


# A plausible call of each tool: what matters is that none reaches a tripwire, whatever it answers.
CALLS = {
    "status": {},
    "data_assets": {}, "data_coverage": {"start_day": "2026-10-13", "end_day": "2026-10-14"},
    "data_bars": {"asset": "capital/US100", "start_day": "2026-10-13"}, "data_signals": {"start_day": "2026-10-13"},
    "data_trades": {"start_day": "2026-10-13"}, "data_execution": {}, "data_position": {"position_id": "5001"},
    "data_orders": {"start_day": "2026-10-13"},
    "pine_list": {}, "pine_get": {"script_id": "000000000000"},
    "pine_check": {"source": "//@version=6\nindicator('x')\nplot(close)\n"},
    "pine_rule_check": {"source": "//@version=6\nindicator('x')\nplot(close)\n"},
    "pine_run": {"asset": "capital/US100", "start_day": "2026-10-13", "script_id": "000000000000"},
    "chart_view": {"day": "2026-10-13", "asset": "capital/US100", "script_id": "000000000000"},
    "pine_signals": {"asset": "capital/US100", "start_day": "2026-10-13", "alerts": {"Up": "long"}, "script_id": "000000000000"},
    "pine_compare": {"asset": "capital/US100", "start_day": "2026-10-13", "alerts": {"Up": "long"}, "script_id": "000000000000"},
    "pine_save": {"source": "//@version=6\nindicator('x')\nplot(close)\n", "name": "X"},
    "pine_delete": {"script_id": "000000000000"},
    "backtest_options": {}, "backtest_list": {}, "backtest_result": {"run_id": "20261019-200000-abcdef"},
    "backtest_trades": {"run_id": "20261019-200000-abcdef"}, "backtest_days": {"run_id": "20261019-200000-abcdef"},
    "backtest_signals": {"run_id": "20261019-200000-abcdef"},
    "backtest_compare": {"run_ids": ["20261019-200000-abcdef", "20261019-200001-abcdef"]},
    "turbo_model": {},
    "rule_list": {}, "edge_watch": {}, "rule_compare": {"rule_id": "0123456789ab", "day": "2026-10-13"},
    "rule_live_check": {"rule_id": "0123456789ab"},
    "market_days": {"part": "table", "by": "gap"},
    "day_map": {"day": "2026-10-13"}, "day_map_note": {"day": "2026-10-13", "causes": ["other"], "text": "A note."},
    "exp_new": {"title": "T", "hypothesis": "H", "family": "F"}, "exp_get": {},
    "exp_conclude": {"experiment_id": "nothere", "verdict": "kept", "notes": "n"},
    "exp_trials": {"experiment_id": "nothere", "trials": 1, "note": "n"},
    "lockbox_set": {"start_day": "2026-10-19"},
    "backtest_start": {"experiment_id": "nothere", "request": {"from": "2026-10-13", "to": "2026-10-13"}},
    "backtest_derive": {"run_id": "20261019-200000-abcdef", "kind": "stress", "experiment_id": "nothere"},
    "backtest_wait": {"run_ids": ["20261019-200000-abcdef"], "seconds": 1},
    "job_wait": {"job_id": "000000000000", "seconds": 0},
    "backtest_remove": {"run_id": "20261019-200000-abcdef"},
    "turbo_model_measure": {"start_day": "2026-10-13", "end_day": "2026-10-14"},
    "rule_shadow_save": {"name": "X", "script_id": "000000000000", "asset": "capital/US100", "indice": "us100",
                         "alerts": {"Up": "long"}},
    "rule_shadow_remove": {"rule_id": "0123456789ab"}, "rule_set_reference": {"run_id": "20261019-200000-abcdef"},
    "memory_list": {}, "memory_read": {"names": ["range-ticks"]},
    "memory_write": {"name": "boundary-note", "kind": "lesson", "description": "A line", "body": "A text."},
    "task_get": {}, "task_new": {"goal": "Reach the goal", "backtests": 1, "hours": 1},
    "task_note": {"task_id": "20261019-200000-abcdef", "text": "A note."},
    "task_take": {"task_id": "20261019-200000-abcdef"},
    "task_done": {"task_id": "20261019-200000-abcdef", "conclusion": "Nothing."},
}


@pytest.fixture
def ctx(config_path, tmp_path):
    from src.admin.backtests import BacktestService

    ctx = mcp_ctx(config_path, tmp_path)
    scripts = ScriptStore(str(tmp_path / "ta"))
    for name, source in (("Maths", MATHS), ("Bands", BANDS), ("Cross", STRATEGY)):
        scripts.create(name, source)
    ctx.ta_scripts = scripts
    ctx.queries = FakeQueries()
    ctx.backtests = BacktestService(
        root=str(tmp_path / "backtests"), prices_root=str(tmp_path / "prices"), config_path=config_path, scripts=scripts,
    )
    # Claude's shadow rules switched on: their tools go past the switch.
    ctx.settings.mcp_limits = McpLimits(shadow_rules=True)
    # The AI agent on, whose research tasks Claude works from outside: the Claude API it would ask fails the test, and
    # what speaks on Telegram is reached by a task asked to be told alone.
    ctx.agent, _ = agent_of(ConversationStore(str(tmp_path / "agent")), FakeProvider())
    ctx.teller = Tripwire("teller")
    for name in FORBIDDEN_CONTEXT:
        setattr(ctx, name, Tripwire(name))
    Tripwire.touched = []
    return ctx


def test_the_tools_are_given_nothing_that_trades_or_speaks_for_the_operator(ctx):
    research = ResearchServices.from_context(ctx)
    server = build_server(research)

    async def every_tool():
        async with Client(server) as client:
            listed = {tool.name for tool in (await client.list_tools()).tools}
            assert listed == set(CALLS), "a tool without a call here: add one"
            for name, arguments in CALLS.items():
                await client.call_tool(name, arguments)

    asyncio.run(every_tool())

    assert Tripwire.touched == []
    assert ctx.agent._provider.asked == [], "Claude's tasks never ask the Claude API"
    assert [meta["task"]["worker"] for meta in ctx.agent.store.metas()] == ["claude"]


def test_the_research_tasks_are_handed_to_the_agent_by_the_operator_alone(ctx):
    """What the endpoint is given of the AI agent: Claude's side of its tasks, never a request of its own."""
    work = ResearchServices.from_context(ctx).tasks

    given = {name: value for name, value in vars(work).items() if name != "asking"}
    assert set(given) == {"tasks", "task", "new", "note", "take", "room", "ran", "done"}
    asking = {"create", "create_task", "ask", "retry", "answer_question", "hand_to_agent", "stop", "stop_task", "settle"}
    assert not asking & {getattr(value, "__name__", "") for value in given.values()}


def test_the_facade_takes_none_of_them_from_the_context(ctx):
    research = ResearchServices.from_context(ctx)

    held = [getattr(research, field) for field in vars(research)]
    assert not any(isinstance(value, Tripwire) for value in held)


def _imports(path: pathlib.Path) -> set[str]:
    found = set()
    for node in ast.walk(ast.parse(path.read_text(encoding="utf-8"))):
        if isinstance(node, ast.Import):
            found.update(alias.name for alias in node.names)
        elif isinstance(node, ast.ImportFrom) and node.level == 0 and node.module:
            # ``from src.admin import backtest_requests`` imports src.admin.backtest_requests: each name counts.
            found.update(f"{node.module}.{alias.name}" for alias in node.names)
    return {name for name in found if name.startswith("src")}


@pytest.mark.parametrize("root", ["src/admin/mcp_server", "src/research"])
def test_the_endpoint_imports_only_what_research_needs(root):
    for path in pathlib.Path(root).rglob("*.py"):
        for module in _imports(path):
            assert not any(module == never or module.startswith(f"{never}.") for never in NEVER), (str(path), module)
            assert any(module == allowed or module.startswith(f"{allowed}.") for allowed in ALLOWED_IMPORTS), (str(path), module)
