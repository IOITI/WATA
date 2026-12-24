"""
Backtests asked for from the admin interface (src/backtest).

A run is the command ``python -m src.backtest.run`` run as a child process: it
can be stopped, it cannot slow the admin's own answers, and it gives way to
everything else on a machine that trades (lowest priority, one at a time).
It reads the recorded turbos through one read-only connection of its own.

Each run is a folder under ``<backtests_path>/runs``: what was asked
(``request.json``), the rules and settings it runs with (``settings.json``,
with the live value of each one it changed), the sources of its Pine script as
they were when it was asked (``sources/``), the signals of the journal it
replays (``journal.json``, read by the route), its state, and what the command
wrote. Nothing goes to the database. A run id is made here and matched against
``RUN_ID`` before any path is built.

None of this acts on the trading services, so it is neither in the audit
trail nor announced on Telegram.

A run asked for by an agent (Claude, through the MCP endpoint: ``made_by``)
gives way to the others: the worker takes the operator's runs and the paper
runs first, whenever they were asked for.
"""

import asyncio
import hashlib
import json
import logging
import os
import re
import secrets
import shutil
import threading
import time
from datetime import date, datetime, timezone
from decimal import Decimal
from typing import Callable

import pytz

from src.admin import backtest_indicator, day_risk, day_tail, run_research, run_verdict
from src.admin import market_day_features as market_day_kinds
from src.admin.analysis import HOLDING_LABELS, exit_group, given_back, holding_bucket, stats_by
from src.admin.backtest_configurations import ConfigurationStore, base_of, configuration_id, strategy_id
from src.admin.data import AssetNotFound, capital_epic, history_label, saxo_instrument_id
from src.admin.errors import InvalidRequest, LineFull, NotPossible, UnknownRun
from src.admin.processes import (
    CANCELLED,
    DONE,
    FAILED,
    INTERRUPTED,
    QUEUED,
    RUNNING,
    Launcher,
    Process,
    folder_bytes,
    launch,
    read_json,
    tail,
    utc,
    write_json,
)
from src.admin.ta_rules import (
    ALERT_CALL_ACTIONS,
    IGNORE,
    InvalidRule,
    RuleStore,
    acts,
    checked_alerts,
    checked_bars,
    checked_inputs,
)
from src.admin.ta_scripts import ScriptNotFound, ScriptStore
from src.admin.weekday_hour import stats_by_weekday_hour
from src.price_history.process import cgroup_memory, exit_said, oom_kills
from src.backtest.baseline import DEFAULT_REPETITIONS, DEFAULT_SEED, MAX_REPETITIONS
from src.backtest.execution import EXECUTION_FILE, MEASURED, missing, priced_at_fill
from src.backtest.figures import code_digest
from src.backtest.regimes import DAY_KINDS_FILE, KIND_LABELS, MACRO_LABELS, OPEN_LABELS, SESSION_PARTS
from src.backtest.settings import (
    DEFAULT_SIGNAL_DELAY,
    GROUPS,
    BacktestSettings,
    InvalidSettings,
    from_config,
    options as setting_options,
    with_changes,
)
from src.backtest.turbo_model import MODEL_CHECK_FILE, RECORDED_TRADES_FILE
from src.backtest.sweep import (
    DEFAULT_HELD_OUT,
    LEAST_HELD_OUT,
    MAX_AXES,
    MAX_CELLS,
    MAX_INPUT_SETS,
    MAX_VALUES,
    MOST_HELD_OUT,
    SETTING,
    InvalidSweep,
    checked_axes,
)
from src.research.experiments import server_journal
from src.ta_engine.replay import REPLAY_RULE_ID, AssetRows

logger = logging.getLogger(__name__)

# 20261019-213045-a1b2c3: made here, and the only shape a folder is ever looked for with.
RUN_ID = re.compile(r"\d{8}-\d{6}-[0-9a-f]{6}")
# What an admin feature keeps beside a run's results: its check against funded challenges (src/admin/propfirm_check.py),
# what the experiment journal adds to a run of one of its experiments (src/admin/run_research.py), its trade autopsy
# (src/admin/autopsy.py) and where its result comes from beside its twin without the day's caps (src/admin/day_tail.py).
AUTOPSY_FILE, DECOMPOSITION_FILE = "autopsy.json", "decomposition.json"
KEPT_FILES = ("propfirms.json", run_research.RESEARCH_FILE, AUTOPSY_FILE, DECOMPOSITION_FILE)
# A run's twin without the day's caps names it (``without_caps``): every cap at its "off" value, within FIELDS' bounds.
CAPS_OFF = {
    "no_entry_above_day_profit": 10_000.0, "max_day_loss": -100.0, "day_profit_target": 10_000.0,
    "max_trades_per_day": 0, "max_consecutive_losses": 0, "max_drawdown_from_day_best_percent": 0.0,
    "cooldown_after_loss_minutes": 0,
}
DECOMPOSITION_VERSION = 1
# A day's groups in the runs made before v0.110.0, which typed their days by rules of their own: read as they are.
FORMER_KINDS = {
    "volatility": ("Calm", "Ordinary", "Agitated"),
    "day_type": ("Trend up", "Trend down", "Back and forth", "Mixed"),
    "gap": ("Gap down", "No gap", "Gap up"),
}
# The session types a run's days are grouped by since, in the Market days page's own names and order.
SESSION_KINDS = {"shape": market_day_kinds.SHAPES, "size": market_day_kinds.SIZES, "gap": market_day_kinds.GAPS}
# The runs to be made again on today's code (``remake``), beside the runs; in an old run's folder, the run that did.
REMAKES_FILE = "remakes.json"
REMADE_FILE = "remade.json"
# Where each of them stands: to be asked, asked (waiting or running), made, failed, stopped by the operator.
REMAKE_WAITING, REMAKE_ASKED, REMAKE_MADE, REMAKE_FAILED, REMAKE_STOPPED = "waiting", "asked", "made", "failed", "stopped"
RUNS_FOLDER = "runs"
# What the former backtester left at the root of the folder: its runs, its measures of the turbo.
FORMER_FOLDERS = ("_calibration", "_fetch")

PINE, JOURNAL = "pine", "journal"
# The signals a rule raised live, journaled by the TA engine (``ta_signal``): paper trading.
TA_SIGNALS = "ta_signals"
RAISED_FILE = "ta_signals.json"
# Each shadow rule's day made a run, every finished day (src/admin/paper.py): kept apart from the list of runs.
PAPER_FOLDER = "paper"
# The paper days of the signals WATA receives, under the live settings, kept beside the rules' (src/admin/paper.py).
LIVE_PAPER = "live"
# A day of theirs on which no entry signal came: nothing to trade, kept so that it is not asked again.
NO_ENTRY = ""
NO_ENTRY_SIGNAL = "WATA received no signal of entry in that period"
# Each one's report, one run of its days on paper since it began, made again after each finished day: kept beside.
PAPER_REPORTS = "reports.json"
# The signals a rule raised that one run replays at most (AdminQueries.rule_signals keeps the newest).
MAX_RAISED_SIGNALS = 20_000
SIDES = ("bid", "ask")
CHART_PROVIDERS = ("capital", "dukascopy", "saxo")
# A year of days: a configuration's nightly run grows to it (src/admin/backtest_nightly.py).
MAX_PERIOD_DAYS = 365
SIGNAL_CACHE_FOLDER = "_signal_cache"
MAX_WINDOW_DAYS = 365
MAX_QUEUED = 10
MAX_LISTED = 200
MAX_NAME_LENGTH = 120
MAX_TAGS = 6
MAX_TAG_LENGTH = 24
# Who asked for a run through an agent, and for what: set by the caller, never read from the body.
RESEARCH_KEYS = ("made_by", "made_via", "experiment", "lockbox")
# A configuration's nightly run says so (src/admin/backtest_nightly.py): {"configuration": <id>}.
NIGHTLY = "nightly"
# A forward check's run says so (src/admin/forward_checks.py): {"check": <id>}, beside ``forward_of``, its candidate.
FORWARD = "forward"
# A run made again with what WATA's live trades measured says so (src/admin/live_check_service.py): {"rule": <id>,
# "values": {...}}, beside ``calibrated_of``, the run it was made from.
CALIBRATED = "calibrated"
# What a run made from another never takes of it (``_derived``).
DERIVED_DROPS = ("paper", "favourite", "remade_from", NIGHTLY, FORWARD, "forward_of", CALIBRATED, "calibrated_of",
                 "decomposes")
# The runner's answers kept are pruned at most this often, oldest first.
CACHE_PRUNE_SECONDS = 600
# Days of a year of recorded turbos, at the lowest priority on a small machine, with the random repetitions.
RUN_TIMEOUT_SECONDS = 3 * 3600
# A run made again with every order filled later and at a worse price (``stress``): seconds
# added to its orders' time, and euros taken from each fill of a turbo (a tick is 0.01).
STRESS_LATER_SECONDS = (0, 2, 5, 15)
STRESS_WORSE_PRICE = (0, 0.01, 0.02, 0.05)
# A fill-noise stress: each fill moved at random by up to this much of its price, each level drawn four times.
NOISE_PERCENT = (0.1, 0.3, 0.5)
NOISE_SEEDS = (1, 2, 3, 4)
STRESS_KINDS = ("fills", "noise")
# Turbos made up from an index (src/backtest/turbo_model.py): measured on the recorded ones, kept here.
TURBO_MODEL_FOLDER = "_turbo_model"
MODEL_FILE = "turbo_model.json"
# A replay of the journal keeps WATA's real positions of its days beside it.
POSITIONS_FILE = "positions.json"
MODEL_UNDERLYING = "dukascopy/us100"
RECORDED, MODELLED = "recorded", "modelled"
# Two years of an index: the turbos made up cost a few tenths of a second a day.
MODELLED_MAX_PERIOD_DAYS = 731
# The recorded days measured at most at once, and the time it may take.
MEASURE_MAX_DAYS = 92
MEASURE_TIMEOUT_SECONDS = 1800

WEEKDAYS = ("Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday")
# The confidences an entry is put in: (under, label). Without one: "Not given".
_CONFIDENCES = ((0.5, "Under 0.5"), (1.0, "0.5 to 1"), (1.5, "1 to 1.5"), (float("inf"), "1.5 and above"))
NO_CONFIDENCE = "Not given"
# The turbo's price at entry: (under, label).
_PRICES = ((5.0, "Under 5"), (7.0, "5 to 7"), (10.0, "7 to 10"), (15.0, "10 to 15"), (float("inf"), "15 and above"))


def _confidence_group(confidence) -> str:
    if confidence is None:
        return NO_CONFIDENCE
    return next(label for under, label in _CONFIDENCES if confidence < under)


def _price_group(price) -> str | None:
    if price is None:
        return None
    return next(label for under, label in _PRICES if price < under)


def _text(value, what: str, maximum: int, *, required: bool = False) -> str:
    if value is None:
        value = ""
    if not isinstance(value, str):
        raise InvalidRequest(f"{what} is a text")
    value = value.strip()
    if required and not value:
        raise InvalidRequest(f"{what} is needed")
    if len(value) > maximum:
        raise InvalidRequest(f"{what} is {maximum} characters at most")
    return value


def checked_tags(tags) -> list[str]:
    if tags is None:
        return []
    if not isinstance(tags, list) or not all(isinstance(tag, str) for tag in tags):
        raise InvalidRequest("Tags are texts")
    cleaned = [tag.strip() for tag in tags if tag.strip()]
    if len(cleaned) > MAX_TAGS or any(len(tag) > MAX_TAG_LENGTH for tag in cleaned):
        raise InvalidRequest(f"{MAX_TAGS} tags at most, of {MAX_TAG_LENGTH} characters at most each")
    # Each once, in the order they were given.
    return list(dict.fromkeys(cleaned))


def checked_asset(asset) -> dict:
    """An asset of the Data pages a strategy can run on: Capital.com, Dukascopy, or one the recorder kept."""
    if not isinstance(asset, dict) or asset.get("provider") not in CHART_PROVIDERS or not isinstance(asset.get("key"), str):
        raise InvalidRequest("The asset is one of the Data pages': capital/<epic>, dukascopy/<label> or saxo/<id>")
    provider, key = asset["provider"], asset["key"]
    try:
        {"capital": capital_epic, "dukascopy": history_label, "saxo": saxo_instrument_id}[provider](key)
    except AssetNotFound as e:
        raise InvalidRequest(str(e)) from None
    return {"provider": provider, "key": key}


# What a run was doing, by the phase its progress says.
_PHASES = {"signals": "running its script", "days": "trading its days", "report": "writing its report"}


def failure_of(code: int | None, progress: dict | None, memory: tuple[int, int] | None,
               kills_before: int | None, kills_after: int | None) -> dict:
    """What is known of a run that ended badly: how it ended, where it was, the container's memory then."""
    progress = progress or {}
    found = {"exit": code, "said": exit_said(code)}
    for name in ("phase", "day", "done", "total", "engine_day", "bars", "runner_peak_mb"):
        if progress.get(name) is not None:
            found[name] = progress[name]
    if memory is not None:
        found["memory_mb"] = {"used": round(memory[0] / 1024 ** 2), "limit": round(memory[1] / 1024 ** 2)}
    if kills_before is not None and kills_after is not None:
        found["oom_kills"] = max(0, kills_after - kills_before)
    return found


def failure_sentence(failure: dict) -> str:
    """A run's failure in a sentence, for its error."""
    said = [f"The backtest was {failure['said']}" if failure.get("exit", 0) < 0 else f"The backtest {failure['said']}"]
    if failure.get("phase"):
        where = f"while {_PHASES.get(failure['phase'], failure['phase'])}"
        if failure.get("total"):
            where += f" ({failure.get('done', 0)} of {failure['total']}"
            where += f", {failure['day']})" if failure.get("day") else ")"
        said.append(where)
    if failure.get("engine_day") and failure.get("phase") == "signals":
        engine = f"on the engine day from {failure['engine_day']}"
        if failure.get("bars") is not None:
            engine += f", {failure['bars']:,} bars"
        if failure.get("runner_peak_mb") is not None:
            engine += f", the runner having held {failure['runner_peak_mb']:,.0f} MB at most"
        said.append(engine)
    if failure.get("memory_mb"):
        said.append(f"the admin used {failure['memory_mb']['used']:,} of its {failure['memory_mb']['limit']:,} MB then")
    if failure.get("oom_kills"):
        said.append(f"the kernel's OOM killer stopped {failure['oom_kills']} process(es) during the run")
    return ", ".join(said) + "."


def wants_measured(request: dict, settings) -> bool:
    """Whether a run, or one cell of its sweep, fills its orders by drawing from WATA's own."""
    if settings.execution == MEASURED:
        return True
    axes = (request.get("sweep") or {}).get("axes") or []
    return any(axis.get("name") == "execution" and MEASURED in axis.get("values", []) for axis in axes)


def checked_chart(chart) -> dict:
    if not isinstance(chart, dict):
        raise InvalidRequest("The run needs the asset its days are drawn on")
    side = chart.get("side", "bid")
    if side not in SIDES:
        raise InvalidRequest("The price side is bid or ask")
    try:
        bars = checked_bars(chart.get("bars"))
    except InvalidRule as e:
        raise InvalidRequest(str(e)) from None
    return {"asset": checked_asset(chart.get("asset")), "side": side, "bars": bars}


def _date(value, what: str) -> date:
    try:
        return date.fromisoformat(value)
    except (TypeError, ValueError):
        raise InvalidRequest(f"{what} is a day, YYYY-MM-DD") from None


def _plain(value):
    """A value of the journal as a JSON file keeps it: a moment as a time of UTC, a decimal as a number."""
    if isinstance(value, datetime):
        moment = value if value.tzinfo else value.replace(tzinfo=timezone.utc)
        return moment.astimezone(timezone.utc).isoformat().replace("+00:00", "Z")
    if isinstance(value, date):
        return value.isoformat()
    if isinstance(value, Decimal):
        return float(value)
    if isinstance(value, dict):
        return {key: _plain(item) for key, item in value.items()}
    if isinstance(value, (list, tuple)):
        return [_plain(item) for item in value]
    return value


def _checked_windows(asked) -> dict | None:
    """The windows of a walk-forward: days to choose on, days to judge on."""
    if asked in (None, {}):
        return None
    if not isinstance(asked, dict):
        raise InvalidRequest("A walk-forward is its days to choose on and its days to judge on")
    windows = {}
    for name in ("train_days", "test_days"):
        value = asked.get(name)
        if isinstance(value, bool) or not isinstance(value, int) or not 1 <= value <= MAX_WINDOW_DAYS:
            raise InvalidRequest(f"The walk-forward's {name.replace('_', ' ')} are 1 to {MAX_WINDOW_DAYS}")
        windows[name] = value
    return windows


def _research_fields(made_by, made_via, experiment, lockbox) -> dict:
    """What a run says of who asked for it; nothing for the operator's own runs."""
    fields = {"made_by": made_by, "made_via": made_via, "experiment": experiment, "lockbox": lockbox}
    return {key: value for key, value in fields.items() if value is not None}


def _derived(request: dict) -> dict:
    """
    What a run made from another (a stress sweep, a sweep's combination, a model check) keeps of its request: it
    says by itself who asked for it, and it is an ordinary run, never a paper day or report of its own, nor one of
    the favourites (the operator's choice of the run it comes from). Nor is it the run that made its own run again
    (``remade_from``: settled as a remake once done, it would say the original was made again by it, and move the
    original's references to it), nor a configuration's nightly run (``nightly``: replaced by the next one).
    """
    return {key: value for key, value in request.items() if key not in RESEARCH_KEYS and key not in DERIVED_DROPS}


def compact_grid(sweep: dict | None) -> dict | None:
    """
    A sweep's grid with what the list's verdict reads of it (stressVerdict and sweepVerdict of the interface): its
    axes, and each combination's values and totals over its days, its days held out and all its days.
    """
    if not isinstance(sweep, dict) or not isinstance(sweep.get("cells"), list):
        return None

    def part(figures):
        return {"total_percent": figures.get("total_percent"), "days": figures.get("days")} if isinstance(figures, dict) else None

    return {
        "axes": sweep.get("axes") or [],
        "held_out": sweep.get("held_out"),
        "held_out_from": sweep.get("held_out_from"),
        "cells": [
            {"values": cell.get("values") or [], "tuning": part(cell.get("tuning")), "held_out": part(cell.get("held_out")),
             "whole": part(cell.get("whole"))}
            for cell in sweep["cells"] if isinstance(cell, dict)
        ],
    }


def _kept_rows(rows) -> list[dict]:
    """Rows of the database as a run's file keeps them (``_plain``)."""
    return [{key: _plain(value) for key, value in row.items()} for row in rows or []]


def _journal_source(journal) -> dict:
    """What a replay of the signals WATA received says of them; NotPossible without a signal of entry among them."""
    entries = [row for row in journal or [] if row.get("action") in ("long", "short")]
    if not entries:
        raise NotPossible(NO_ENTRY_SIGNAL)
    return {"kind": JOURNAL, "signals": len(journal or []), "entries": len(entries)}


def _raised_source(rule: dict, kept: list[dict]) -> dict:
    """What a run of the signals a rule raised says of them, with the versions of its script that raised them."""
    source = {"kind": TA_SIGNALS, "signals": len(kept), "rule": rule}
    # A rule changed during the period raised them by several.
    versions = sorted({row["script_version"] for row in kept
                       if isinstance(row.get("script_version"), int) and not isinstance(row["script_version"], bool)})
    if versions:
        source["versions"] = versions
    return source


def _seconds_between(started: str | None, finished: str | None) -> float | None:
    try:
        return max(0.0, (datetime.fromisoformat(finished) - datetime.fromisoformat(started)).total_seconds())
    except (TypeError, ValueError):
        return None


def _checked_count(value, what: str) -> int:
    if value is None:
        return 0
    if isinstance(value, bool) or not isinstance(value, int) or not 0 <= value <= 1_000_000:
        raise InvalidRequest(f"{what} is a whole number")
    return value


class BacktestService:
    def __init__(
        self,
        *,
        root: str,
        prices_root: str,
        config_path: str,
        scripts: ScriptStore,
        launcher: Launcher = launch,
        publish: Callable[..., None] | None = None,
        clock: Callable[[], float] = time.time,
        data: str = "database",
        node: str = "node",
        workers: int = 1,
        max_queued: int = MAX_QUEUED,
        max_period_days: int = MAX_PERIOD_DAYS,
        signal_cache_bytes: int | None = None,
    ):
        self._root = root
        self._runs_root = os.path.join(root, RUNS_FOLDER)
        self._prices_root = prices_root
        self._config_path = config_path
        self._scripts = scripts
        self._launcher = launcher
        self._publish = publish
        self._clock = clock
        # Where the command reads the recorded turbos: the database of the configuration, or files:<folder>.
        self._data = data
        self._node = node
        # On the server one at a time, beside the trading services; a research machine runs several.
        self._workers = max(1, workers)
        self.max_queued = max_queued
        self.max_period_days = max_period_days
        # The runs waiting, in the order they were asked for; who asked through an agent, for those that were.
        self._waiting: list[str] = []
        self._owners: dict[str, str] = {}
        self._wakeup = asyncio.Event()
        self._cancelled: set[str] = set()
        # The runner's answers kept for the runs asked again: pruned, oldest first, past this size (None: never).
        self._signal_cache_bytes = signal_cache_bytes
        self._cache_pruned_at = 0.0
        # The runs going on, and their command.
        self._running: dict[str, Process] = {}
        # The turbos being measured, when they are.
        self._measuring: Process | None = None
        self._measure_task: asyncio.Task | None = None
        # What a run made now is made with: read once, the code does not change under a running admin.
        self._code = code_digest()
        # Each sweep's grid as the list's verdict reads it, with the time its file was written.
        self._grids: dict[str, tuple[float, dict | None]] = {}
        # A run's request changed by one at a time (its name, tags, favourite), from the routes' threads.
        self._lock = threading.Lock()
        # What the operator gave each configuration, and what its nightly runs said (src/admin/backtest_configurations.py).
        self.configurations = ConfigurationStore(root)
        # Each run's own configuration, its strategy and the run it was made from: what decides them never changes.
        self._identities: dict[str, tuple[str | None, str, str | None]] = {}
        # Told of each run that ends, once it is settled: (run id, state, request). A configuration's nightly runs.
        self._finish_hooks: list[Callable[[str, str, dict], None]] = []
        # The session types of a period, and the digest of what types them now (``provide_day_kinds``).
        self._day_kinds: Callable | None = None
        self._kinds_digest: Callable[[], str | None] | None = None
        # The journal of the agents' experiments, kept beside the runs, and the runs of its experiments whose research
        # figures are to be worked out (src/admin/run_research.py), in a thread of their own.
        self.journal = server_journal(root)
        self._research_wanted: set[str] = set()
        self._research_tried: set[str] = set()
        self._research_lock = threading.Lock()
        # One working out at a time, the background's and an asked one's: each writes its run's file.
        self._working_out = threading.Lock()
        self._research_thread: threading.Thread | None = None

    # ── the live settings ──

    def live_settings(self, capital: float | None = None) -> BacktestSettings:
        try:
            with open(self._config_path, encoding="utf-8") as config_file:
                return from_config(json.load(config_file), capital=capital)
        except (OSError, ValueError, KeyError, TypeError) as e:
            raise NotPossible(f"The live configuration cannot be read: {e}") from e

    def options(self, balance: float | None = None) -> dict:
        """
        What the form offers: every setting with its live value, the limits of a
        run, and the account a run starts with beside the live one (``balance``,
        the account's value at the last daily report), which it may start from.
        """
        settings = self.live_settings()
        return {
            "fields": setting_options(settings),
            "groups": list(GROUPS),
            "timezone": settings.timezone,
            "indices": list(settings.allowed_indices),
            "capital": {"value": settings.capital, "balance": balance},
            "signal_delay": DEFAULT_SIGNAL_DELAY,
            # What a run shows but does not change: they are the configuration's own.
            "fixed": {
                "time_periods": [vars(period) for period in settings.time_periods],
                "confidence_bands": [vars(band) for band in settings.confidence_bands],
                "default_confidence": settings.default_confidence,
                "closed_dates": len(settings.closed_dates),
            },
            "baseline": {"repetitions": DEFAULT_REPETITIONS, "most": MAX_REPETITIONS, "seed": DEFAULT_SEED},
            "sweep": {
                "axes": MAX_AXES, "cells": MAX_CELLS, "values": MAX_VALUES, "input_sets": MAX_INPUT_SETS,
                "held_out": DEFAULT_HELD_OUT, "least": LEAST_HELD_OUT, "most": MOST_HELD_OUT,
            },
            "limits": {
                "period_days": self.max_period_days, "queued": self.max_queued, "name_length": MAX_NAME_LENGTH,
                "tags": MAX_TAGS, "tag_length": MAX_TAG_LENGTH, "modelled_period_days": self.modelled_period_days,
            },
            # Turbos made up from an index, once measured: what they were measured on, and how well.
            "turbo_model": self._model_summary(read_json(self._model_path())),
        }

    @property
    def modelled_period_days(self) -> int:
        return max(self.max_period_days, MODELLED_MAX_PERIOD_DAYS)

    # ── turbos made up from an index ──

    def _model_path(self, name: str = "calibration.json") -> str:
        return os.path.join(self._root, TURBO_MODEL_FOLDER, name)

    @staticmethod
    def _model_summary(calibration: dict | None) -> dict | None:
        if not calibration or not calibration.get("directions"):
            return None
        days = calibration.get("days") or []
        return {
            "made_at": calibration.get("made_at"), "underlying": calibration.get("underlying"), "indice": calibration.get("indice"),
            "days": len(days), "first": days[0] if days else None, "last": days[-1] if days else None,
            "few_days": bool(calibration.get("few_days")), "directions": calibration["directions"],
            "quoting": calibration.get("quoting"), "issuer": calibration.get("issuer"),
        }

    def turbo_model(self) -> dict:
        """The measure of the turbos the model makes up, and whether one is being made."""
        status = read_json(self._model_path("status.json")) or {}
        state = status.get("state") or "idle"
        if state == RUNNING and self._measuring is None and self._measure_task is None:
            state = INTERRUPTED
        return {
            "state": state, "error": status.get("error"), "asked": status.get("asked"),
            "finished_at": status.get("finished_at"),
            "measure": self._model_summary(read_json(self._model_path())),
            "underlying": MODEL_UNDERLYING, "max_days": MEASURE_MAX_DAYS,
        }

    def measure_turbos(self, first_day: date, last_day: date) -> dict:
        """Measure the recorded turbos of a period against the index, in a command of its own; one at a time."""
        if self._measuring is not None or self._measure_task is not None:
            raise NotPossible("The turbos are being measured already")
        if last_day < first_day:
            raise InvalidRequest("The period ends before it starts")
        if (last_day - first_day).days >= MEASURE_MAX_DAYS:
            raise InvalidRequest(f"{MEASURE_MAX_DAYS} days at most")
        if first_day > datetime.fromtimestamp(self._clock(), timezone.utc).date():
            raise InvalidRequest("Nothing was recorded in the future")
        os.makedirs(self._model_path("").rstrip(os.sep), exist_ok=True)
        write_json(self._model_path("status.json"), {
            "state": RUNNING, "asked": {"from": first_day.isoformat(), "to": last_day.isoformat()}, "started_at": utc(self._clock()),
        })
        self._measure_task = asyncio.get_running_loop().create_task(self._measure(first_day, last_day))
        return self.turbo_model()

    async def _measure(self, first_day: date, last_day: date) -> None:
        live = self.live_settings()
        command = [
            "src.backtest.turbo_model", "calibrate", "--from", first_day.isoformat(), "--to", last_day.isoformat(),
            "--indice", (list(live.allowed_indices) or ["us100"])[0], "--underlying", MODEL_UNDERLYING,
            "--timezone", live.timezone, "--data", self._data, "--prices", self._prices_root,
            "--out", self._model_path(), "--low-priority",
        ]
        error, code = None, None
        try:
            try:
                self._measuring = await self._launcher(command, self._model_path("output.log"))
            except Exception as e:
                error = f"The measure could not be started: {e}"
            else:
                try:
                    code = await asyncio.wait_for(self._measuring.wait(), MEASURE_TIMEOUT_SECONDS)
                except asyncio.TimeoutError:
                    self._measuring.kill()
                    await self._measuring.wait()
                    error = f"Stopped after {MEASURE_TIMEOUT_SECONDS // 60} minutes"
            if error is None and code != 0:
                error = "\n".join(tail(self._model_path("output.log"), 5)) or f"The command ended with code {code}"
            state = FAILED if error else DONE
            status = read_json(self._model_path("status.json")) or {}
            write_json(self._model_path("status.json"), {**status, "state": state, "error": error, "finished_at": utc(self._clock())})
            self._announce("turbos_measured", state=state)
        finally:
            self._measuring = None
            self._measure_task = None

    # ── asking for one ──

    def _pine_rule(self, source: dict, indice: str) -> tuple[dict, list[tuple[dict, str]], str]:
        """The rule a Pine source runs as, the sources to keep with the run, and the script's name."""
        script = source.get("script")
        if not isinstance(script, dict):
            raise InvalidRequest("A Pine run names one of the scripts and its version")
        store = RuleStore(self._scripts)
        try:
            pinned, libraries = store.pin(script.get("id"), script.get("version"))
            meta = self._scripts.script(pinned["id"])
            rule = {
                "id": REPLAY_RULE_ID,
                "name": meta["name"],
                "asset": checked_asset(source.get("asset")),
                "side": source.get("side", "bid"),
                "bars": checked_bars(source.get("bars")),
                "script": pinned,
                "libraries": libraries,
                "inputs": checked_inputs(source.get("inputs")),
                "alerts": checked_alerts(source.get("alerts")),
                "alert_calls": source.get("alert_calls", IGNORE),
                "confidence_plot": source.get("confidence_plot") or None,
                "indice": indice,
                "mode": "shadow",
            }
            if rule["side"] not in SIDES:
                raise InvalidRequest("The price side is bid or ask")
            if rule["alert_calls"] not in ALERT_CALL_ACTIONS:
                raise InvalidRequest("alert() calls are ignored or read as messages")
            if rule["confidence_plot"] is not None and (
                not isinstance(rule["confidence_plot"], str) or len(rule["confidence_plot"]) > 120
            ):
                raise InvalidRequest("The confidence plot is named by its title")
            store.verify(rule)
            sources = [(pinned, self._scripts.source(pinned["id"], pinned["version"]))]
            sources += [(library, self._scripts.source(library["id"], library["version"])) for library in libraries]
        except (InvalidRule, ScriptNotFound) as e:
            raise InvalidRequest(str(e)) from None
        if not acts(rule):
            raise InvalidRequest("No alert of the script is made a signal: map one to an action")
        return rule, sources, meta["name"]

    def _checked(self, body: dict, journal: list[dict] | None, capital: float | None,
                 execution: dict | None = None) -> tuple[dict, dict, list, list | None]:
        if not isinstance(body, dict):
            raise InvalidRequest("A backtest is asked for with its source, period and settings")
        first_day, last_day = _date(body.get("from"), "The first day"), _date(body.get("to"), "The last day")
        if last_day < first_day:
            raise InvalidRequest("The period ends before it starts")
        turbos = body.get("turbos") or RECORDED
        if turbos not in (RECORDED, MODELLED):
            raise InvalidRequest("The turbos are the recorded ones or made up from the index")
        model = None
        if turbos == MODELLED:
            model = read_json(self._model_path())
            if not self._model_summary(model):
                raise NotPossible("The turbos have not been measured yet: measure them on the recorded days first")
        limit = self.modelled_period_days if turbos == MODELLED else self.max_period_days
        if (last_day - first_day).days >= limit:
            raise InvalidRequest(f"A period of {limit} days at most")
        live = self.live_settings(capital)
        today = datetime.fromtimestamp(self._clock(), timezone.utc).date()
        if first_day > today:
            raise InvalidRequest("Nothing was recorded in the future")
        indice = body.get("indice")
        if indice not in live.allowed_indices:
            raise InvalidRequest(f"The indice is one the trader takes: {', '.join(live.allowed_indices) or 'none'}")
        if model is not None and model.get("indice") != indice:
            raise InvalidRequest(f"The turbos were measured for {model.get('indice')}, not {indice}")

        source = body.get("source")
        if not isinstance(source, dict) or source.get("kind") not in (PINE, JOURNAL, TA_SIGNALS):
            raise InvalidRequest("The signals are a Pine script's, those WATA received, or those a rule raised")
        sources: list = []
        kept_journal = None
        if source["kind"] == PINE:
            rule, sources, script_name = self._pine_rule(source, indice)
            from_rule = source.get("from_rule")
            kept_source = {
                "kind": PINE, "rule": rule,
                "from_rule": {"id": str(from_rule.get("id"))[:12], "name": _text(from_rule.get("name"), "The rule's name", 80)}
                if isinstance(from_rule, dict) else None,
            }
            chart = {"asset": rule["asset"], "side": rule["side"], "bars": rule["bars"]}
            default_name = f"{script_name} on {rule['asset']['key']}"
        elif source["kind"] == TA_SIGNALS:
            rule_ref = source.get("rule") if isinstance(source.get("rule"), dict) else {}
            if not rule_ref.get("id"):
                raise InvalidRequest("The signals a rule raised are named by the rule")
            kept_journal = _kept_rows(journal)
            kept_source = _raised_source(
                {"id": str(rule_ref["id"])[:12], "name": _text(rule_ref.get("name"), "The rule's name", 80)}, kept_journal,
            )
            chart = checked_chart(body.get("chart"))
            default_name = f"Paper: {kept_source['rule']['name'] or kept_source['rule']['id']}"
        else:
            kept_source = _journal_source(journal)
            kept_journal = _kept_rows(journal)
            chart = checked_chart(body.get("chart"))
            default_name = "Signals WATA received"

        changes = body.get("changes") or {}
        if not isinstance(changes, dict):
            raise InvalidRequest("The changes are given by setting name")
        # A rule's raised signals have had the engine's time already: what remains is the journal's.
        defaults = {"signal_delay_seconds": DEFAULT_SIGNAL_DELAY.get(source["kind"], DEFAULT_SIGNAL_DELAY[JOURNAL])}
        try:
            base, _, _ = with_changes(live, defaults)
            settings, kept, before = with_changes(base, changes)
        except InvalidSettings as e:
            raise InvalidRequest(str(e)) from None

        sweep = body.get("sweep")
        baseline = None
        if sweep:
            if not isinstance(sweep, dict):
                raise InvalidRequest("A sweep names its axes")
            known_inputs = None
            if source["kind"] == PINE:
                # Any input of the script: PineTS names them in_0, in_1... in their order.
                known_inputs = {axis.get("name") for axis in sweep.get("axes") or [] if isinstance(axis, dict)}
            try:
                axes = checked_axes(sweep.get("axes"), inputs_known=known_inputs)
                for axis in axes:
                    for value in axis.values:
                        if axis.kind == SETTING:
                            with_changes(settings, {axis.name: value})
                        else:
                            checked_inputs([{"id": axis.name, "value": value}])
            except (InvalidSweep, InvalidSettings, InvalidRule) as e:
                raise InvalidRequest(str(e)) from None
            held_out = sweep.get("held_out", DEFAULT_HELD_OUT)
            if isinstance(held_out, bool) or not isinstance(held_out, (int, float)) or not LEAST_HELD_OUT <= held_out <= MOST_HELD_OUT:
                raise InvalidRequest(f"The days held out are {LEAST_HELD_OUT:.0%} to {MOST_HELD_OUT:.0%} of them")
            sweep = {
                "axes": [{"kind": axis.kind, "name": axis.name, "values": list(axis.values)} for axis in axes],
                "held_out": float(held_out),
                "walk_forward": _checked_windows(sweep.get("walk_forward")),
                "trials_before": _checked_count(sweep.get("trials_before"), "The trials made before"),
            }
        else:
            asked = body.get("baseline") or {}
            repetitions = asked.get("repetitions", DEFAULT_REPETITIONS)
            seed = asked.get("seed", DEFAULT_SEED)
            if isinstance(repetitions, bool) or not isinstance(repetitions, int) or not 0 <= repetitions <= MAX_REPETITIONS:
                raise InvalidRequest(f"0 to {MAX_REPETITIONS} repetitions with entries at random")
            if isinstance(seed, bool) or not isinstance(seed, int) or seed < 0:
                raise InvalidRequest("The seed of the random entries is a whole number")
            baseline = {"repetitions": repetitions, "seed": seed}

        request = {
            "format": 1,
            "kind": "sweep" if sweep else "run",
            "name": _text(body.get("name"), "The name", MAX_NAME_LENGTH) or default_name,
            "tags": checked_tags(body.get("tags")),
            "from": first_day.isoformat(),
            "to": last_day.isoformat(),
            "indice": indice,
            "source": kept_source,
            "chart": chart,
            "changes": kept,
            "baseline": baseline,
            "sweep": sweep,
            "turbos": turbos,
            "asked_at": utc(self._clock()),
        }
        paper = body.get("paper")
        if paper is not None:
            # One day, or the report of the days since it began: of the signals one rule raised, or of those WATA
            # received under the live settings.
            owner = kept_source["rule"]["id"] if source["kind"] == TA_SIGNALS else LIVE_PAPER if source["kind"] == JOURNAL else None
            if owner is None or not isinstance(paper, dict) or paper.get("rule") != owner:
                raise InvalidRequest("A paper run is one day of the signals one rule raised, or of those WATA received")
            if paper.get("report") is True:
                request["paper"] = {"rule": owner, "report": True}
            elif paper.get("day") == first_day.isoformat() and first_day == last_day:
                request["paper"] = {"rule": owner, "day": first_day.isoformat()}
            else:
                raise InvalidRequest("A paper run is one day of the signals one rule raised, or of those WATA received")
        settings_doc = {"settings": settings.to_dict(), "changed": kept, "live_before": before}
        if model is not None:
            # The measure the run is made with goes with it: a later one does not change what it found.
            settings_doc["turbo_model"] = model
        if wants_measured(request, settings):
            # So do WATA's orders it draws its fills from.
            samples = (execution or {}).get("samples")
            short = missing(samples, at_fill=priced_at_fill(settings, samples))
            if short:
                raise NotPossible(
                    f"A run on measured fills draws each order from WATA's own, and too few were measured "
                    f"in the last months ({', '.join(short)}; 10 of each at least): use fixed fills"
                )
            settings_doc["execution"] = execution
        return request, settings_doc, sources, kept_journal

    def _new_run_id(self) -> str:
        moment = datetime.fromtimestamp(self._clock(), timezone.utc)
        return f"{moment:%Y%m%d-%H%M%S}-{secrets.token_hex(3)}"

    def _check_room(self) -> None:
        if len(self._waiting) + len(self._running) >= self.max_queued:
            raise LineFull(f"{self.max_queued} backtests are waiting already: let some finish")

    @property
    def code(self) -> str:
        """The digest of the code a run made now is made with: a run made with another is stale."""
        return self._code

    def queue(self) -> dict:
        """What runs now, and what waits in the order it will start."""
        return {"running": list(self._running), "waiting": self._in_turn()}

    @property
    def under_way(self) -> int:
        """How many children run now (runs, a measure of the turbos): a restart of the admin stops them."""
        return len(self._running) + (1 if self._measuring is not None else 0)

    def waiting_of(self, made_by: str) -> int:
        """How many runs asked for by ``made_by`` wait their turn."""
        return sum(1 for run_id in self._waiting if self._owners.get(run_id) == made_by)

    def create(self, body: dict, *, journal: list[dict] | None = None, positions: list[dict] | None = None,
               capital: float | None = None, made_by: str | None = None, made_via: str | None = None,
               experiment: str | None = None, lockbox: dict | None = None, execution: dict | None = None) -> dict:
        """
        Ask for a run (or a sweep): checked, written to its folder, and queued.
        A replay of the journal keeps WATA's real positions of the period
        (``positions``) beside it, to be set against them. ``made_by`` and the
        rest say who asked through an agent, and for which experiment.
        ``execution``: WATA's orders measured, which a run on measured fills draws from.
        """
        self._check_room()
        request, settings_doc, sources, kept_journal = self._checked(body, journal, capital, execution)
        request.update(_research_fields(made_by, made_via, experiment, lockbox))
        kept_positions = [{key: _plain(value) for key, value in row.items()} for row in positions] \
            if positions is not None and kept_journal is not None and request["source"]["kind"] == JOURNAL else None
        if request["source"]["kind"] == TA_SIGNALS:
            made = self._queue_run(request, settings_doc, sources, None, raised=kept_journal)
        else:
            made = self._queue_run(request, settings_doc, sources, kept_journal, positions=kept_positions)
        paper = request.get("paper")
        if paper and paper.get("report"):
            self._index_paper_report(paper["rule"], made["id"])
        elif paper:
            self._index_paper(paper["rule"], paper["day"], made["id"])
        return made

    def _index_paper(self, owner: str, day: str, run_id: str) -> None:
        index = self.paper_index()
        index.setdefault(owner, {})[day] = run_id
        self._write_paper("index.json", index)

    def mark_live_paper_without_entry(self, day: str) -> None:
        """A day on which WATA received no entry signal: a paper day with nothing to trade, not asked again."""
        self._index_paper(LIVE_PAPER, day, NO_ENTRY)

    def extend(self, template: str, first_day: date, last_day: date, *, name: str, nightly: dict | None = None,
               forward: dict | None = None, journal: list | None = None, positions: list | None = None,
               raised: list | None = None) -> dict:
        """
        A finished run asked again over other days: a configuration's nightly run (src/admin/backtest_nightly.py),
        ``nightly`` naming its configuration, or a forward check's run (src/admin/forward_checks.py), ``forward``
        naming its check: the candidate judged on the days after it, without random entries (the candidate's own
        judge it). Its request, settings, sources, turbo model and measured fills as they were, its period and name
        changed. Its settings stay as the template resolved them, whatever config.json says now: that is its
        configuration. The signals WATA received with WATA's positions of those days (``journal``, ``positions``), or
        those a rule raised (``raised``), are read again by the caller for the new days; the template's are of its own
        and never copied. Not a trial of the experiment journal (``_derived``).
        """
        if (nightly is None) == (forward is None):
            raise InvalidRequest("A run asked again over other days is a configuration's nightly run or a forward check's")
        folder = self._directory(template)
        request = read_json(os.path.join(folder, "request.json"))
        settings_doc = read_json(os.path.join(folder, "settings.json"))
        if request is None or not isinstance(settings_doc, dict):
            raise NotPossible("What was asked of this backtest cannot be read")
        if request.get("kind") != "run" or request.get("paper") or base_of(request) or self._status(template).get("state") != DONE:
            raise NotPossible("Only a finished run of one combination, made by itself, is asked again over other days")
        if last_day < first_day:
            raise InvalidRequest("The period ends before it starts")
        turbos = request.get("turbos") or RECORDED
        limit = self.modelled_period_days if turbos == MODELLED else self.max_period_days
        if (last_day - first_day).days >= limit:
            raise InvalidRequest(f"A period of {limit} days at most")
        source = dict(request.get("source") or {})
        kept_journal = kept_positions = kept_raised = None
        if source.get("kind") == JOURNAL:
            source = _journal_source(journal)
            kept_journal = _kept_rows(journal)
            kept_positions = _kept_rows(positions) if positions is not None else None
        elif source.get("kind") == TA_SIGNALS:
            kept_raised = _kept_rows(raised)
            source = _raised_source(source.get("rule") or {}, kept_raised)
        # The template's measures, read before the new folder is made: one removed meanwhile makes nothing.
        doc = dict(settings_doc)
        model = read_json(os.path.join(folder, MODEL_FILE))
        if turbos == MODELLED and model is None:
            raise NotPossible("The turbo model this run was made with cannot be read")
        if model is not None:
            doc["turbo_model"] = model
        execution = read_json(os.path.join(folder, EXECUTION_FILE))
        if execution is not None:
            doc["execution"] = execution
        self._check_room()
        new_request = {
            **{key: value for key, value in _derived(request).items() if key != "from_sweep"},
            "name": _text((name or request.get("name") or template)[:MAX_NAME_LENGTH], "The name", MAX_NAME_LENGTH, required=True),
            "from": first_day.isoformat(), "to": last_day.isoformat(), "source": source,
            "asked_at": utc(self._clock()),
        }
        if nightly is not None:
            new_request[NIGHTLY] = nightly
        else:
            new_request.update({FORWARD: forward, "forward_of": template, "baseline": {"repetitions": 0, "seed": 1}})
        return self._queue_run(new_request, doc, [], kept_journal, copy_from=folder, copy_data=False,
                               positions=kept_positions, raised=kept_raised)

    def calibrate(self, template: str, *, name: str, changes: dict, execution: dict | None, calibrated: dict) -> dict:
        """
        A finished Pine run made again over its own days with what WATA's live trades measured (src/admin/
        live_check_service.py): its request, script, libraries and turbo model as they were, its settings changed by
        ``changes`` (checked as a request's are), its fills drawn from ``execution`` (WATA's orders, read fresh) when
        it asks for measured ones. A run of its template's configuration (``calibrated_of``): never a nightly run's
        template, never made again by a remake, not a trial, without random entries.
        """
        folder = self._directory(template)
        request = read_json(os.path.join(folder, "request.json"))
        settings_doc = read_json(os.path.join(folder, "settings.json"))
        if request is None or not isinstance(settings_doc, dict) or not isinstance(settings_doc.get("settings"), dict):
            raise NotPossible("What was asked of this backtest cannot be read")
        if request.get("kind") != "run" or request.get("paper") or base_of(request) or self._status(template).get("state") != DONE:
            raise NotPossible("Only a finished run of one combination, made by itself, is calibrated")
        if (request.get("source") or {}).get("kind") != PINE:
            raise NotPossible("Only a replay of a Pine script is calibrated: the signals of the others are WATA's own")
        try:
            settings, kept, before = with_changes(BacktestSettings.from_dict(settings_doc["settings"]), changes)
        except InvalidSettings as e:
            raise InvalidRequest(str(e)) from None
        doc = {"settings": settings.to_dict(), "changed": {**(settings_doc.get("changed") or {}), **kept},
               "live_before": {**(settings_doc.get("live_before") or {}), **before}}
        model = read_json(os.path.join(folder, MODEL_FILE))
        if (request.get("turbos") or RECORDED) == MODELLED and model is None:
            raise NotPossible("The turbo model this run was made with cannot be read")
        if model is not None:
            doc["turbo_model"] = model
        if settings.execution == MEASURED:
            samples = (execution or {}).get("samples")
            short = missing(samples, at_fill=priced_at_fill(settings, samples))
            if short:
                raise NotPossible(f"Too few of WATA's orders were measured to draw fills from ({', '.join(short)})")
            doc["execution"] = execution
        self._check_room()
        new_request = {
            **{key: value for key, value in _derived(request).items() if key != "from_sweep"},
            "name": _text((name or request.get("name") or template)[:MAX_NAME_LENGTH], "The name", MAX_NAME_LENGTH, required=True),
            # Its changes said beside its template's: "Run again with changes" opens the form with both.
            "changes": {**(request.get("changes") or {}), **kept},
            "asked_at": utc(self._clock()),
            CALIBRATED: calibrated, "calibrated_of": template, "baseline": {"repetitions": 0, "seed": 1},
        }
        return self._queue_run(new_request, doc, [], None, copy_from=folder, copy_data=False)

    def operator_waiting(self) -> int:
        """How many runs wait that no agent asked for: the operator's, paper days and reports, runs made again."""
        return sum(1 for run_id in self._waiting if run_id not in self._owners)

    def is_active(self, run_id: str) -> bool:
        """Whether a run waits its turn or runs now."""
        return run_id in self._waiting or run_id in self._running

    def idle(self) -> bool:
        """Whether no run at all waits or runs: what a forward check's run waits for (src/admin/forward_checks.py)."""
        return not self._waiting and not self._running

    def provide_day_kinds(self, kinds: Callable, digest: Callable[[], str | None] | None = None) -> None:
        """
        Where a run's days get their shape, size and gap: ``await kinds(first, last)`` gives the session types of a
        period as the Market days page has them (src/admin/market_days_service.py), written into the run's folder as
        it starts; ``digest()`` says what types the sessions today, for a run to be told from one typed otherwise.
        """
        self._day_kinds, self._kinds_digest = kinds, digest

    async def _hand_day_kinds(self, run_id: str, request: dict) -> None:
        """The session types of a run's days written beside its request as it starts. Never in a run's way."""
        if self._day_kinds is None:
            return
        try:
            found = await self._day_kinds(date.fromisoformat(request["from"]), date.fromisoformat(request["to"]))
            if found is not None:
                write_json(self._file(run_id, DAY_KINDS_FILE), found)
        except asyncio.CancelledError:
            raise
        except Exception as e:
            logger.warning(f"Backtest {run_id}: its days' session types could not be handed to it, made without ({e})")

    def on_finished(self, hook: Callable[[str, str, dict], None]) -> None:
        """``hook(run_id, state, request)`` called on the event loop once each run ends, after a remake is settled."""
        self._finish_hooks.append(hook)

    def _queue_run(self, request: dict, settings_doc: dict, sources: list, journal: list | None, copy_from: str | None = None,
                   *, positions: list | None = None, raised: list | None = None,
                   recorded_trades: list | None = None, copy_data: bool = True) -> dict:
        """
        A run's folder written and the run queued. ``copy_from``: a run whose sources are copied, and (``copy_data``)
        its turbo model, measured fills, positions and raised signals where none are given.
        """
        run_id = self._new_run_id()
        folder = os.path.join(self._runs_root, run_id)
        os.makedirs(os.path.join(folder, "sources"))
        settings_doc = dict(settings_doc)
        copies = copy_from if copy_data else None
        model = settings_doc.pop("turbo_model", None)
        if model is None and copies is not None:
            model = read_json(os.path.join(copies, MODEL_FILE))
        execution = settings_doc.pop("execution", None)
        if execution is None and copies is not None:
            execution = read_json(os.path.join(copies, EXECUTION_FILE))
        if positions is None and copies is not None:
            positions = read_json(os.path.join(copies, POSITIONS_FILE))
        if raised is None and copies is not None:
            raised = read_json(os.path.join(copies, RAISED_FILE))
        try:
            if model is not None:
                write_json(os.path.join(folder, MODEL_FILE), model)
            if execution is not None:
                write_json(os.path.join(folder, EXECUTION_FILE), execution)
            for pin, text in sources:
                with open(os.path.join(folder, "sources", f"{pin['id']}-v{pin['version']}.pine"), "w", encoding="utf-8") as out_file:
                    out_file.write(text)
            if copy_from is not None:
                for name in os.listdir(os.path.join(copy_from, "sources")):
                    shutil.copyfile(os.path.join(copy_from, "sources", name), os.path.join(folder, "sources", name))
            if journal is not None:
                write_json(os.path.join(folder, "journal.json"), journal)
            if positions is not None:
                write_json(os.path.join(folder, POSITIONS_FILE), positions)
            if raised is not None:
                write_json(os.path.join(folder, RAISED_FILE), raised)
            if recorded_trades is not None:
                write_json(os.path.join(folder, RECORDED_TRADES_FILE), recorded_trades)
            write_json(os.path.join(folder, "settings.json"), settings_doc)
            write_json(os.path.join(folder, "status.json"), {"state": QUEUED, "created_at": utc(self._clock())})
            # Last: a folder without its request is not a run.
            write_json(os.path.join(folder, "request.json"), request)
        except BaseException:
            shutil.rmtree(folder, ignore_errors=True)
            raise
        self._waiting.append(run_id)
        if request.get("made_by"):
            self._owners[run_id] = request["made_by"]
        self._wakeup.set()
        return self.get(run_id)

    def run_cell(self, run_id: str, cell: int, *, made_by: str | None = None, made_via: str | None = None,
                 experiment: str | None = None, lockbox: dict | None = None) -> dict:
        """A combination of a sweep made a run of its own, with its random repetitions."""
        self._check_room()
        folder = self._directory(run_id)
        request = read_json(os.path.join(folder, "request.json")) or {}
        sweep = read_json(os.path.join(folder, "sweep.json"))
        settings_doc = read_json(os.path.join(folder, "settings.json"))
        if request.get("kind") != "sweep" or sweep is None or settings_doc is None:
            raise NotPossible("Only a finished sweep has combinations to run")
        if not isinstance(cell, int) or not 0 <= cell < len(sweep["cells"]):
            raise InvalidRequest("No such combination")
        values = sweep["cells"][cell]["values"]
        axes = request["sweep"]["axes"]
        changes = dict(request.get("changes") or {})
        source = json.loads(json.dumps(request["source"]))
        for axis, value in zip(axes, values):
            if axis["kind"] == SETTING:
                changes[axis["name"]] = value
            else:
                inputs = [entry for entry in source["rule"]["inputs"] if entry["id"] != axis["name"]]
                source["rule"]["inputs"] = sorted(
                    inputs + [{"id": axis["name"], "var": None, "title": None, "value": value}],
                    key=lambda entry: int(entry["id"][3:]),
                )
        settings = BacktestSettings.from_dict(settings_doc["settings"])
        try:
            settings, _, _ = with_changes(settings, {name: value for name, value in changes.items()})
        except InvalidSettings as e:
            raise InvalidRequest(str(e)) from None
        described = ", ".join(f"{axis['name']} {value}" for axis, value in zip(axes, values))
        new_request = {
            # An ordinary run, even made from a stress: it judges none (its verdict is its own).
            **{key: value for key, value in _derived(request).items() if key not in ("stress_of", "noise_of")},
            "kind": "run", "sweep": None, "changes": changes, "source": source,
            "name": f"{request['name']} ({described})"[:MAX_NAME_LENGTH],
            "baseline": {"repetitions": DEFAULT_REPETITIONS, "seed": DEFAULT_SEED},
            "asked_at": utc(self._clock()), "from_sweep": {"id": run_id, "cell": cell},
            **_research_fields(made_by, made_via, experiment, lockbox),
        }
        new_settings = {**settings_doc, "settings": settings.to_dict(), "changed": changes}
        journal = read_json(os.path.join(folder, "journal.json"))
        return self._queue_run(new_request, new_settings, [], journal, copy_from=folder)

    def model_check(self, run_id: str, *, made_by: str | None = None, made_via: str | None = None,
                    experiment: str | None = None, lockbox: dict | None = None) -> dict:
        """
        A finished run on the recorded turbos made again on turbos made up from
        the index, by the measure of now: the same signals on the same days,
        without random entries. The run it checks keeps its trades in the new
        folder, which pairs its own with them by signal (``model_check.json``):
        how far the made-up turbos are from the recorded ones.
        """
        self._check_room()
        folder = self._directory(run_id)
        request = read_json(os.path.join(folder, "request.json")) or {}
        settings_doc = read_json(os.path.join(folder, "settings.json"))
        trades = read_json(os.path.join(folder, "trades.json"))
        if (request.get("kind") != "run" or (request.get("turbos") or RECORDED) != RECORDED
                or self._status(run_id).get("state") != DONE or settings_doc is None or trades is None):
            raise NotPossible("Only a finished run on the recorded turbos can be set beside made-up ones")
        model = read_json(self._model_path())
        if not self._model_summary(model):
            raise NotPossible("The turbos have not been measured yet: measure them on the recorded days first")
        if model.get("indice") != request.get("indice"):
            raise NotPossible(f"The turbos were measured for {model.get('indice')}, not {request.get('indice')}")
        new_request = {
            **{key: value for key, value in _derived(request).items() if key not in ("from_sweep", "stress_of")},
            "turbos": MODELLED, "baseline": {**(request.get("baseline") or {}), "repetitions": 0},
            "name": f"Model check: {request.get('name') or run_id}"[:MAX_NAME_LENGTH],
            "asked_at": utc(self._clock()), "model_check_of": run_id,
            **_research_fields(made_by, made_via, experiment, lockbox),
        }
        journal = read_json(os.path.join(folder, "journal.json"))
        return self._queue_run(new_request, {**settings_doc, "turbo_model": model}, [], journal, copy_from=folder,
                               recorded_trades=trades)

    def stress(self, run_id: str, *, kind: str = "fills", made_by: str | None = None, made_via: str | None = None,
               experiment: str | None = None, lockbox: dict | None = None) -> dict:
        """
        A finished run made again as a sweep, with each order filled later and
        at a worse price than it was: the same signals on the same days, the
        run's own fills first. What it says is how much of the result its
        fills hold. ``kind`` "noise": each fill moved at random by a few tenths
        of a percent instead, each level drawn four times (``noise_of``): how
        much of the result rests on fill luck.
        """
        if kind not in STRESS_KINDS:
            raise NotPossible(f"A stress is one of {', '.join(STRESS_KINDS)}")
        self._check_room()
        folder = self._directory(run_id)
        request = read_json(os.path.join(folder, "request.json")) or {}
        settings_doc = read_json(os.path.join(folder, "settings.json"))
        if request.get("kind") != "run" or self._status(run_id).get("state") != DONE or settings_doc is None:
            raise NotPossible("Only a finished run can be stressed")
        settings = BacktestSettings.from_dict(settings_doc["settings"])
        axes = [
            {"kind": SETTING, "name": "order_seconds",
             "values": [round(settings.order_seconds + later, 6) for later in STRESS_LATER_SECONDS]},
            {"kind": SETTING, "name": "slippage",
             "values": [round(settings.slippage + worse, 6) for worse in STRESS_WORSE_PRICE]},
        ] if kind == "fills" else [
            {"kind": SETTING, "name": "fill_noise_percent", "values": list(NOISE_PERCENT)},
            {"kind": SETTING, "name": "fill_noise_seed", "values": list(NOISE_SEEDS)},
        ]
        try:
            for axis in checked_axes(axes, inputs_known=None):
                for value in axis.values:
                    with_changes(settings, {axis.name: value})
        except (InvalidSweep, InvalidSettings) as e:
            raise NotPossible(f"This run cannot be stressed: {e}") from None
        # A stress is the run's (stress_of, which its verdict reads); a fill-noise one is said apart (noise_of).
        new_request = {
            **_derived(request), "kind": "sweep", "baseline": None,
            "name": f"{'Stress' if kind == 'fills' else 'Fill noise'}: {request.get('name') or run_id}"[:MAX_NAME_LENGTH],
            "sweep": {"axes": axes, "held_out": DEFAULT_HELD_OUT, "walk_forward": None, "trials_before": 0},
            "asked_at": utc(self._clock()), ("stress_of" if kind == "fills" else "noise_of"): run_id,
            **_research_fields(made_by, made_via, experiment, lockbox),
        }
        journal = read_json(os.path.join(folder, "journal.json"))
        return self._queue_run(new_request, settings_doc, [], journal, copy_from=folder)

    def without_caps(self, run_id: str, *, made_by: str | None = None, made_via: str | None = None,
                     experiment: str | None = None, lockbox: dict | None = None) -> dict:
        """
        A finished run made again on the same days and signals with every cap of the day off (``CAPS_OFF``: no target,
        no level above or under which entries stop, no breaker, no cooldown, no number of entries), its random entries
        as they were: its twin, which says what the caps made of its entries (src/admin/day_tail.py). Its own
        configuration (its settings differ), ``decomposes`` naming the run.
        """
        self._check_room()
        folder = self._directory(run_id)
        request = read_json(os.path.join(folder, "request.json")) or {}
        settings_doc = read_json(os.path.join(folder, "settings.json"))
        if (request.get("kind") != "run" or request.get("paper") or request.get("decomposes")
                or self._status(run_id).get("state") != DONE or not isinstance(settings_doc, dict)):
            raise NotPossible("Only a finished run of one combination, not a twin itself, is made again without its caps")
        settings = BacktestSettings.from_dict(settings_doc["settings"])
        try:
            with_changes(settings, CAPS_OFF)
        except InvalidSettings as e:
            raise NotPossible(f"This run cannot be made without its caps: {e}") from None
        doc = {**settings_doc, "settings": {**settings_doc["settings"], **CAPS_OFF},
               "changed": {**(settings_doc.get("changed") or {}), **CAPS_OFF}}
        new_request = {
            **_derived(request),
            "name": f"Without the day's caps: {request.get('name') or run_id}"[:MAX_NAME_LENGTH],
            "asked_at": utc(self._clock()), "decomposes": run_id,
            **_research_fields(made_by, made_via, experiment, lockbox),
        }
        journal = read_json(os.path.join(folder, "journal.json"))
        return self._queue_run(new_request, doc, [], journal, copy_from=folder)

    def twin_under_way(self, run_id: str) -> str | None:
        """A twin of the run without the day's caps that waits or runs; None when none does."""
        for other in self.every_id():
            if (read_json(self._file(other, "request.json")) or {}).get("decomposes") == run_id and self.is_active(other):
                return other
        return None

    def twin_of(self, run_id: str) -> str | None:
        """The newest finished twin of a run without the day's caps; None while there is none."""
        for other in self.every_id():
            request = read_json(self._file(other, "request.json")) or {}
            if request.get("decomposes") == run_id and self._status(other).get("state") == DONE:
                return other
        return None

    def decomposition(self, run_id: str) -> dict | None:
        """
        Where a run's result comes from, beside its newest finished twin without the day's caps, and the tail those caps
        hide (src/admin/day_tail.py): kept beside the run once worked out, made again for a newer twin. None without a
        twin.
        """
        self._directory(run_id)
        twin = self.twin_of(run_id)
        if twin is None:
            return None
        kept = read_json(self._file(run_id, DECOMPOSITION_FILE))
        if isinstance(kept, dict) and kept.get("twin") == twin and kept.get("version") == DECOMPOSITION_VERSION:
            return kept
        settings = BacktestSettings.from_dict(self.settings_of(run_id))
        seed = int(hashlib.sha256(run_id.encode()).hexdigest()[:8], 16)
        found = {
            "version": DECOMPOSITION_VERSION, "twin": twin,
            **day_tail.decomposition(read_json(self._file(run_id, "summary.json")), self.baseline(run_id),
                                     read_json(self._file(twin, "summary.json")), self.baseline(twin)),
            "tail": day_tail.tail(self.days(run_id), self.days(twin), self.trades(twin), settings, seed=seed,
                                  run_trades=self.trades(run_id)),
        }
        write_json(self._file(run_id, DECOMPOSITION_FILE), found)
        return found

    # ── folders ──

    def _directory(self, run_id: str) -> str:
        if not isinstance(run_id, str) or not RUN_ID.fullmatch(run_id):
            raise UnknownRun(run_id)
        path = os.path.join(self._runs_root, run_id)
        if not os.path.isfile(os.path.join(path, "request.json")):
            raise UnknownRun(run_id)
        return path

    def _file(self, run_id: str, name: str) -> str:
        return os.path.join(self._directory(run_id), name)

    @property
    def root(self) -> str:
        return self._root

    def folder_of(self, run_id: str) -> str:
        """The run's own folder; UnknownRun for one that is gone."""
        return self._directory(run_id)

    def _status(self, run_id: str) -> dict:
        return read_json(self._file(run_id, "status.json")) or {"state": FAILED, "error": "Its state cannot be read"}

    def _set_status(self, run_id: str, **changes) -> dict:
        status = {**self._status(run_id), **changes}
        write_json(self._file(run_id, "status.json"), status)
        return status

    def _run_folders(self) -> list[str]:
        try:
            names = os.listdir(self._runs_root)
        except OSError:
            return []
        return [name for name in names if RUN_ID.fullmatch(name)]

    def every_id(self) -> list[str]:
        """The runs, newest first, those on paper among them: the folders that hold their request (it is written last)."""
        return sorted(
            (name for name in self._run_folders() if os.path.isfile(os.path.join(self._runs_root, name, "request.json"))),
            reverse=True,
        )

    # ── running them, one at a time ──

    def recover(self) -> None:
        """
        Runs a previous admin left waiting or running were never finished: say
        so. A folder left without its request (the admin stopped while making
        it) was never a run: it goes.
        """
        for name in self._run_folders():
            if not os.path.isfile(os.path.join(self._runs_root, name, "request.json")):
                shutil.rmtree(os.path.join(self._runs_root, name), ignore_errors=True)
        for run_id in self.every_id():
            if self._status(run_id).get("state") in (QUEUED, RUNNING) and run_id not in self._waiting:
                self._set_status(run_id, state=INTERRUPTED, error="The admin stopped before this run was finished")
        self._recover_remakes()

    def _recover_remakes(self) -> None:
        """
        The runs being made again when the admin stopped: one its stop cut is asked again (its unfinished run goes),
        one that ended meanwhile is settled as ``_execute`` would have.
        """
        batch = self._remakes()
        changed = False
        for entry in batch["entries"]:
            if entry["state"] != REMAKE_ASKED:
                continue
            try:
                status = self._status(entry["new"])
            except UnknownRun:
                status = None
            if status is None or status.get("state") in (QUEUED, RUNNING, INTERRUPTED):
                if status is not None and entry["new"] not in self._waiting:
                    shutil.rmtree(os.path.join(self._runs_root, entry["new"]), ignore_errors=True)
                entry.update(state=REMAKE_WAITING, new=None)
                changed = True
        if changed:
            self._write_remakes(batch)
        for entry in batch["entries"]:
            if entry["state"] == REMAKE_ASKED:
                status = self._status(entry["new"])
                if status.get("state") in (DONE, FAILED, CANCELLED):
                    self._settle_remake(entry["new"], entry["run"], status.get("state"), status.get("error"))

    def _in_turn(self) -> list[str]:
        """The waiting runs in the order they will start: those an agent asked for give way to the others."""
        return [run_id for run_id in self._waiting if run_id not in self._owners] + \
            [run_id for run_id in self._waiting if run_id in self._owners]

    async def _next(self) -> str:
        """The run to start now, taken out of the line: once nothing else waits, a run to be made again."""
        while not self._waiting:
            if self._feed_remake():
                break
            self._wakeup.clear()
            await self._wakeup.wait()
        run_id = self._in_turn()[0]
        self._waiting.remove(run_id)
        self._owners.pop(run_id, None)
        return run_id

    async def run(self) -> None:
        """Take the runs asked for in turn, ``workers`` at a time, until cancelled."""
        self.recover()
        slots = asyncio.Semaphore(self._workers)
        going: set[asyncio.Task] = set()
        try:
            while True:
                # A run leaves the line only when it can start: its place in it stays true meanwhile.
                await slots.acquire()
                run_id = await self._next()
                task = asyncio.create_task(self._execute_in(run_id, slots))
                going.add(task)
                task.add_done_callback(going.discard)
        finally:
            for task in going:
                task.cancel()

    async def _execute_in(self, run_id: str, slots: asyncio.Semaphore) -> None:
        try:
            await self._execute(run_id)
        except asyncio.CancelledError:
            raise
        except Exception as e:
            logger.error(f"Backtest {run_id} failed outside the command itself: {e}", exc_info=True)
            try:
                self._set_status(run_id, state=FAILED, error=str(e), finished_at=utc(self._clock()))
            except Exception:
                pass
        finally:
            slots.release()

    def command_of(self, run_id: str) -> list[str]:
        folder = self._directory(run_id)
        data = ["--data", self._data]
        if (read_json(os.path.join(folder, "request.json")) or {}).get("turbos") == MODELLED:
            # Turbos made up from the index, by the measure the run keeps; the index read where the recorded days are.
            data = ["--data", f"model:{os.path.join(folder, MODEL_FILE)}"]
            if self._data.startswith("files:"):
                data += ["--files", self._data.removeprefix("files:")]
        return [
            "src.backtest.run", "--run", folder, *data,
            "--prices", self._prices_root, "--node", self._node, "--low-priority",
            # The runner's answers, read back by the runs of the same script on the same days.
            "--signal-cache", os.path.join(self._root, SIGNAL_CACHE_FOLDER),
        ]

    async def _execute(self, run_id: str) -> None:
        if run_id in self._waiting:
            self._waiting.remove(run_id)
        if run_id in self._cancelled:
            self._cancelled.discard(run_id)
            return
        try:
            request = read_json(self._file(run_id, "request.json"))
        except UnknownRun:
            return
        if request is None:
            self._set_status(run_id, state=FAILED, error="What was asked cannot be read")
            return
        self._set_status(run_id, state=RUNNING, started_at=utc(self._clock()))
        await self._hand_day_kinds(run_id, request)
        error, code, failure = None, None, None
        kills_before = oom_kills()
        try:
            process = await self._launcher(self.command_of(run_id), self._file(run_id, "output.log"))
        except Exception as e:
            error = f"The backtest could not be started: {e}"
        else:
            self._running[run_id] = process
            try:
                code = await asyncio.wait_for(process.wait(), RUN_TIMEOUT_SECONDS)
            except asyncio.TimeoutError:
                process.kill()
                await process.wait()
                error = f"Stopped after {RUN_TIMEOUT_SECONDS // 60} minutes"
            finally:
                self._running.pop(run_id, None)
        if run_id in self._cancelled:
            self._cancelled.discard(run_id)
            state, error = CANCELLED, None
        elif error is None and code == 0 and os.path.exists(self._file(run_id, "summary.json")):
            state = DONE
        else:
            state = FAILED
            if error is None:
                # It ended badly by itself: what is known of where it was and of the memory then.
                failure = failure_of(code, read_json(self._file(run_id, "progress.json")), cgroup_memory(), kills_before, oom_kills())
                lines = "\n".join(tail(self._file(run_id, "output.log"), 5))
                if code is not None and code < 0:
                    error = failure_sentence(failure) + (f"\n{lines}" if lines else "")
                else:
                    error = lines or failure_sentence(failure)
        self._set_status(run_id, state=state, error=error, finished_at=utc(self._clock()),
                         **({"failure": failure} if failure is not None else {}))
        if request.get("remade_from"):
            self._settle_remake(run_id, request["remade_from"], state, error)
        for hook in self._finish_hooks:
            # Never in the way of the run's own state: an error here would read as the run's failure.
            try:
                hook(run_id, state, request)
            except Exception as e:
                logger.warning(f"Could not settle what backtest {run_id} ended: {e}", exc_info=True)
        self._announce("backtest_finished", run_id=run_id, state=state, name=request.get("name") or "")
        if self._signal_cache_bytes is not None and self._clock() - self._cache_pruned_at >= CACHE_PRUNE_SECONDS:
            self._cache_pruned_at = self._clock()
            try:
                await asyncio.to_thread(self.prune_signal_cache)
            except OSError as e:
                logger.warning(f"Could not prune the runner's answers kept: {e}")

    def _announce(self, event: str, **data) -> None:
        if self._publish is None:
            return
        try:
            self._publish(event, **data)
        except Exception as e:
            logger.warning(f"Could not announce {event}: {e}")

    def cancel(self, run_id: str) -> dict:
        state = self._status(run_id).get("state")
        if state == QUEUED and run_id in self._waiting:
            self._waiting.remove(run_id)
            self._owners.pop(run_id, None)
            self._cancelled.add(run_id)
            self._set_status(run_id, state=CANCELLED, finished_at=utc(self._clock()))
        elif state == RUNNING and run_id in self._running:
            self._cancelled.add(run_id)
            self._running[run_id].terminate()
        else:
            raise NotPossible("Only a backtest that is waiting or running can be stopped")
        return self.get(run_id)

    def delete(self, run_id: str) -> None:
        directory = self._directory(run_id)
        if run_id in self._waiting or run_id in self._running:
            raise NotPossible("Stop this backtest before removing it")
        shutil.rmtree(directory)

    def delete_many(self, run_ids: list[str]) -> dict:
        """Remove several runs at once. One that waits, runs or is not there is left, and said to be."""
        removed, kept = [], []
        for run_id in run_ids:
            try:
                self.delete(run_id)
                removed.append(run_id)
            except UnknownRun:
                kept.append({"id": run_id, "reason": "No such backtest"})
            except NotPossible as e:
                kept.append({"id": run_id, "reason": str(e)})
        return {"removed": removed, "kept": kept}

    def update(self, run_id: str, *, name: str | None = None, tags: list[str] | None = None,
               favourite: bool | None = None) -> dict:
        """
        Name a run again, tag it, or put it among the favourites or out of them: what it is called and how it is
        kept, not what it was asked. A run made again on today's code keeps them all; one made from it does not
        take its favourite (``_derived``).
        """
        path = self._file(run_id, "request.json")
        with self._lock:
            request = read_json(path)
            if request is None:
                raise NotPossible("What was asked of this backtest cannot be read")
            if name is not None:
                request["name"] = _text(name, "The name", MAX_NAME_LENGTH, required=True)
            if tags is not None:
                request["tags"] = checked_tags(tags)
            if favourite is True:
                request["favourite"] = True
            elif favourite is False:
                request.pop("favourite", None)
            write_json(path, request)
        return self.get(run_id)

    def set_favourites(self, run_ids: list[str], favourite: bool) -> dict:
        """Several runs put among the favourites, or out of them, at once; one that is not there is said to be."""
        changed, kept = [], []
        for run_id in run_ids:
            try:
                self.update(run_id, favourite=favourite)
                changed.append(run_id)
            except UnknownRun:
                kept.append({"id": run_id, "reason": "No such backtest"})
            except NotPossible as e:
                kept.append({"id": run_id, "reason": str(e)})
        return {"changed": changed, "kept": kept}

    async def close(self) -> None:
        """The admin is stopping: the runs, and a measure of the turbos, stop with it."""
        for process in [*self._running.values(), *([self._measuring] if self._measuring is not None else [])]:
            if process.returncode is None:
                try:
                    process.terminate()
                except ProcessLookupError:
                    pass

    # ── disk ──

    def _former(self) -> list[str]:
        try:
            names = os.listdir(self._root)
        except OSError:
            return []
        return [name for name in names if RUN_ID.fullmatch(name) or name in FORMER_FOLDERS]

    def _cache_files(self) -> list[tuple[float, int, str]]:
        """
        The runner's answers kept: (last read or written, size, path). A run that reads an answer leaves its file as it
        was (src/ta_engine/replay.py): its time of access says it was read, so that the days a configuration's nightly
        run reads again every evening are not the first pruned, being the oldest written.
        """
        found = []
        for folder, _, names in os.walk(os.path.join(self._root, SIGNAL_CACHE_FOLDER)):
            for name in names:
                path = os.path.join(folder, name)
                try:
                    stat = os.stat(path)
                except OSError:
                    continue
                found.append((max(stat.st_mtime, stat.st_atime), stat.st_size, path))
        return found

    def prune_signal_cache(self) -> int:
        """The oldest answers removed until the cache holds ``signal_cache_bytes`` at most; how many went."""
        if self._signal_cache_bytes is None:
            return 0
        files = sorted(self._cache_files())
        total = sum(size for _, size, _ in files)
        removed = 0
        for _, size, path in files:
            if total <= self._signal_cache_bytes:
                break
            try:
                os.remove(path)
            except FileNotFoundError:
                pass
            total -= size
            removed += 1
        return removed

    def clear_signal_cache(self) -> dict:
        """Every answer of the Pine runner kept removed (the Disk page's cleanup); refused while a run is under way."""
        if self.under_way:
            raise NotPossible("A backtest is under way: its answers are read as it goes. Empty the cache once it ends")
        files = self._cache_files()
        removed = 0
        freed = 0
        for _, size, path in files:
            try:
                os.remove(path)
            except FileNotFoundError:
                continue
            removed += 1
            freed += size
        return {"removed": removed, "bytes": freed}

    def storage(self) -> dict:
        """The disk the runs take, the runner's answers kept, and what the former backtester left."""
        runs = [folder_bytes(os.path.join(self._runs_root, run_id)) for run_id in self.every_id()]
        former = self._former()
        cache = self._cache_files()
        return {
            "runs": {"count": len(runs), "bytes": sum(runs)},
            "signal_cache": {"count": len(cache), "bytes": sum(size for _, size, _ in cache),
                             "limit": self._signal_cache_bytes},
            "former": {
                "count": sum(1 for name in former if RUN_ID.fullmatch(name)),
                "bytes": sum(folder_bytes(os.path.join(self._root, name)) for name in former),
            },
        }

    def delete_former(self) -> dict:
        """Remove what the former backtester left: its runs, its measures of the turbo."""
        removed = 0
        for name in self._former():
            shutil.rmtree(os.path.join(self._root, name), ignore_errors=True)
            removed += 1 if RUN_ID.fullmatch(name) else 0
        return {"removed": removed}

    # ── reading them ──

    def _headline(self, summary: dict | None, grid: dict | None = None) -> dict | None:
        if not summary:
            return None
        figures = summary.get("figures") or {}
        against = summary.get("against_random") or {}

        def kept(found, *names):
            return {name: found.get(name) for name in names} if isinstance(found, dict) else None

        return {
            "total_percent": figures.get("total_percent"),
            "trades": figures.get("trades"),
            "win_rate": figures.get("win_rate"),
            "worst_drawdown": figures.get("worst_drawdown"),
            "sample": figures.get("sample"),
            "beaten": against.get("beaten"),
            "days_tested": (summary.get("days") or {}).get("tested"),
            "profit_loss": (summary.get("money") or {}).get("profit_loss"),
            "cells": summary.get("cells"),
            # What the list's verdict reads (verdict.ts), as a run's page reads it from the whole summary.
            "days": figures.get("days"),
            "repetitions": against.get("repetitions"),
            "edge": summary.get("edge"),
            "pbo": kept(summary.get("pbo"), "probability"),
            "deflated_sharpe": kept(summary.get("deflated_sharpe"), "probability", "trials"),
            "model_check": kept(summary.get("model_check"), "paired", "correlation"),
            # What its result rests on beyond the recorded quotes (src/backtest/figures.py ``rests_on``), whole: a
            # few counts and the days recorded in part, which the list's verdict says as the run's page does.
            "rests_on": summary.get("rests_on"),
            "grid": grid,
        }

    def _grid_of(self, run_id: str) -> dict | None:
        """A sweep's grid as the list's verdict reads it (``compact_grid``), kept while its file stays as it was."""
        path = self._file(run_id, "sweep.json")
        try:
            written = os.stat(path).st_mtime
        except OSError:
            return None
        known = self._grids.get(run_id)
        if known is not None and known[0] == written:
            return known[1]
        grid = compact_grid(read_json(path))
        self._grids[run_id] = (written, grid)
        return grid

    def identity(self, run_id: str) -> tuple[str | None, str, str | None]:
        """
        A run's own configuration (None: a paper run, or settings that cannot be read), its strategy, and the run it
        was made from (src/admin/backtest_configurations.py): read once, what decides them never changes after it was
        asked.
        """
        known = self._identities.get(run_id)
        if known is not None:
            return known
        request = read_json(self._file(run_id, "request.json")) or {}
        own = None if request.get("paper") else configuration_id(request, read_json(self._file(run_id, "settings.json")))
        found = (own, strategy_id(request), base_of(request))
        if request and (own is not None or request.get("paper")):
            # Kept only once known: a file that could not be read this time is read again the next.
            self._identities[run_id] = found
        return found

    def configuration_of(self, run_id: str) -> str | None:
        """
        A run's configuration: a stress, a fill-noise one or a model check is that of the run it was made from, while
        that run is there; None for a paper run, or one whose settings cannot be read.
        """
        try:
            own, _, base = self.identity(run_id)
            if base and base != run_id and RUN_ID.fullmatch(base) and os.path.isfile(os.path.join(self._runs_root, base, "request.json")):
                return self.identity(base)[0] or own
        except UnknownRun:
            return None
        return own

    def _described(self, run_id: str, *, whole: bool) -> dict:
        request = read_json(self._file(run_id, "request.json")) or {}
        nightly = request.get(NIGHTLY) if isinstance(request.get(NIGHTLY), dict) else None
        status = self._status(run_id)
        if status.get("state") == RUNNING and run_id not in self._running:
            status = {**status, "state": INTERRUPTED}
        summary = read_json(self._file(run_id, "summary.json")) if status.get("state") == DONE else None
        grid = self._grid_of(run_id) if summary is not None and request.get("kind") == "sweep" else None
        source = request.get("source") or {}
        rule = source.get("rule") or {}
        described = {
            "id": run_id,
            "kind": request.get("kind"),
            "name": request.get("name"),
            "tags": request.get("tags") or [],
            # Among the operator's favourites (the list's filter, a run page's button).
            "favourite": bool(request.get("favourite")),
            "from": request.get("from"),
            "to": request.get("to"),
            "indice": request.get("indice"),
            "source": {
                "kind": source.get("kind"),
                "script": {"id": rule["script"]["id"], "version": rule["script"]["version"], "name": rule.get("name")}
                if rule.get("script") else None,
                # A paper run is the rule's own signals.
                "from_rule": source.get("from_rule") or (rule if source.get("kind") == TA_SIGNALS else None),
                "signals": source.get("signals"),
            },
            "chart": request.get("chart"),
            "changes": request.get("changes") or {},
            # The run a stress sweep made again with worse fills, or with fills moved at random (a fill-noise one).
            "stress_of": request.get("stress_of"),
            "noise_of": request.get("noise_of"),
            # The run on the recorded turbos a model check made again on made-up ones.
            "model_check_of": request.get("model_check_of"),
            "turbos": request.get("turbos") or RECORDED,
            "paper": request.get("paper"),
            # Who asked for it through an agent, through what (the MCP endpoint's token, or "agent:<conversation>"
            # for the admin's AI agent), and for which experiment of its journal.
            "made_by": request.get("made_by"),
            "made_via": request.get("made_via"),
            "experiment": request.get("experiment"),
            # A forward check's run (src/admin/forward_checks.py): the candidate it judges on the days after it, and
            # its check. Not judged itself.
            "forward_of": request.get("forward_of"),
            "forward": request.get(FORWARD) if isinstance(request.get(FORWARD), dict) else None,
            # A run made again with what WATA's live trades measured (src/admin/live_check_service.py): the run it was
            # made from, and the rule and values it was calibrated with. Not judged itself.
            "calibrated_of": request.get("calibrated_of"),
            "calibrated": request.get(CALIBRATED) if isinstance(request.get(CALIBRATED), dict) else None,
            # A run's twin without the day's caps (``without_caps``): the run it decomposes.
            "decomposes": request.get("decomposes"),
            # The run it makes again on today's code, and the run that made it again once that one was done.
            "remade_from": request.get("remade_from"),
            "remade_by": (read_json(self._file(run_id, REMADE_FILE)) or {}).get("by"),
            # The runs whose result is decided by the same things, but their days (src/admin/backtest_configurations.py),
            # and for a configuration's nightly run, whether its configuration is made again each evening still.
            "configuration": self.configuration_of(run_id),
            "nightly": {"configuration": nightly.get("configuration"),
                        "on": self.configurations.nightly_on(nightly.get("configuration"))} if nightly else None,
            "status": status,
            "headline": self._headline(summary, grid),
            "position": self._in_turn().index(run_id) + 1 if run_id in self._waiting else None,
        }
        if summary is not None:
            described["stale"] = (summary.get("made_with") or {}).get("code") != self._code
            # What the experiment journal adds to a run of one of its experiments, once worked out (in the background).
            if request.get("experiment") and request.get("kind") == "run":
                described["research"] = run_research.kept(self._runs_root, run_id)
                if described["research"] is None:
                    self._want_research(run_id)
        if whole:
            settings = read_json(self._file(run_id, "settings.json")) or {}
            described.update(
                request=request,
                settings=settings,
                summary=summary,
                progress=read_json(self._file(run_id, "progress.json")) if status.get("state") == RUNNING else None,
                lines=tail(self._file(run_id, "output.log")) if status.get("state") in (FAILED, RUNNING) else [],
            )
        return described

    def get(self, run_id: str) -> dict:
        return self._described(run_id, whole=True)

    def exists(self, run_id) -> bool:
        """Whether a run is there (its folder with its request)."""
        try:
            self._directory(run_id)
        except UnknownRun:
            return False
        return True

    def listed(self, run_id: str) -> dict:
        """A run as the list describes it: what it was asked, its state and its headline figures."""
        return self._described(run_id, whole=False)

    # ── what the experiment journal adds to a run, and the bar ──

    def _want_research(self, run_id: str) -> None:
        """A finished run of an experiment whose research figures are not kept yet: worked out in the background, once."""
        with self._research_lock:
            if run_id in self._research_tried:
                return
            self._research_wanted.add(run_id)
            if self._research_thread is not None and self._research_thread.is_alive():
                return
            self._research_thread = threading.Thread(target=self._work_out_research, name="run-research", daemon=True)
            self._research_thread.start()

    def _work_out_research(self) -> None:
        while True:
            with self._research_lock:
                if not self._research_wanted:
                    self._research_thread = None
                    return
                run_id = self._research_wanted.pop()
                # Once a process: a run its journal does not name is not looked at again at each listing.
                self._research_tried.add(run_id)
            try:
                with self._working_out:
                    if run_research.kept(self._runs_root, run_id) is None:
                        run_research.work_out(self._runs_root, run_id, self.journal)
            except Exception as e:
                logger.warning(f"Could not work out what the journal adds to backtest {run_id}: {e}")

    def research(self, run_id: str) -> dict | None:
        """What the experiment journal adds to a finished run of one of its experiments, worked out now if need be."""
        self._directory(run_id)
        with self._working_out:
            return run_research.kept(self._runs_root, run_id) or run_research.work_out(self._runs_root, run_id, self.journal)

    def judging_runs(self, run: dict) -> list[dict]:
        """The runs a run's checks read, as the list describes them, newest first: its stresses, and the model checks."""
        found = []
        for other in self.every_id():
            if other == run.get("id"):
                continue
            request = read_json(self._file(other, "request.json")) or {}
            if request.get("stress_of") == run.get("id") or (run.get("turbos") == MODELLED and request.get("model_check_of")):
                found.append(self.listed(other))
        return found

    def judged(self, run_id: str) -> dict | None:
        """
        A finished run held to the research's bar (src/admin/run_verdict.py, as the pages judge it): each check and what
        they say together; None for a run not judged (not done, a stress, a model check, a forward check's run).
        """
        run = self.listed(run_id)
        if not run_verdict.is_judged(run):
            return None
        if run.get("research") is None and run.get("experiment") and run.get("kind") == "run":
            run["research"] = self.research(run_id)
        return run_verdict.judged(run, self.judging_runs(run))

    def request_of(self, run_id: str) -> dict:
        """What was asked of a run (its request.json)."""
        return read_json(self._file(run_id, "request.json")) or {}

    def chosen_in(self, run_id: str) -> dict | None:
        """
        The sweep a run was made from (``run_cell``), whole, with the place of its combination in it (``cell``): where
        an experiment's criteria on the choice are read (``figure_of`` of src/admin/run_verdict.py). None for any other
        run, once that sweep is removed, and for its twin without the day's caps, which is not that combination.
        """
        request = self.request_of(run_id)
        origin = request.get("from_sweep")
        if request.get("kind") != "run" or request.get("decomposes") or not isinstance(origin, dict):
            return None
        try:
            return {**self.get(origin.get("id")), "cell": origin.get("cell")}
        except UnknownRun:
            return None

    def made_with_version(self, run_id: str) -> str | None:
        """The version of WATA a finished run was made with."""
        return self._made_with(run_id).get("version")

    def state(self, run_id: str) -> dict:
        """Where a run stands, without its results: its state, place in line, and progress while it runs."""
        status = self._status(run_id)
        if status.get("state") == RUNNING and run_id not in self._running:
            status = {**status, "state": INTERRUPTED}
        return {
            "id": run_id, "state": status.get("state"), "error": status.get("error"),
            "position": self._in_turn().index(run_id) + 1 if run_id in self._waiting else None,
            "progress": read_json(self._file(run_id, "progress.json")) if status.get("state") == RUNNING else None,
        }

    def made_by(self, run_id: str) -> str | None:
        """Who asked for a run through an agent; None for the operator's."""
        return (read_json(self._file(run_id, "request.json")) or {}).get("made_by")

    def rule_of(self, run_id: str) -> str | None:
        """The id of the signal rule a run was made from; None for any other run."""
        request = read_json(self._file(run_id, "request.json")) or {}
        return ((request.get("source") or {}).get("from_rule") or {}).get("id")

    def run_ids(self, *, made_by: str | None = None, experiment: str | None = None, script: str | None = None) -> list[str]:
        """
        The runs, newest first, without the paper runs; only those of ``made_by`` or ``experiment`` when given,
        and those that ran the Pine script ``script`` (any version: a script's page).
        """
        paper = self._paper_ids()
        chosen = []
        for run_id in self.every_id():
            if run_id in paper:
                continue
            if made_by is not None or experiment is not None or script is not None:
                request = read_json(os.path.join(self._runs_root, run_id, "request.json")) or {}
                ran = (((request.get("source") or {}).get("rule") or {}).get("script") or {}).get("id")
                if (made_by is not None and request.get("made_by") != made_by) or \
                        (experiment is not None and request.get("experiment") != experiment) or \
                        (script is not None and ran != script):
                    continue
            chosen.append(run_id)
        return chosen

    def list_runs(self, *, made_by: str | None = None, experiment: str | None = None, script: str | None = None,
                  offset: int = 0, limit: int = MAX_LISTED) -> list[dict]:
        """The runs, newest first; the paper runs of the signal rules have their own place."""
        chosen = self.run_ids(made_by=made_by, experiment=experiment, script=script)[offset:offset + limit]
        return [self._described(run_id, whole=False) for run_id in chosen]

    # ── made again on today's code ──

    def _remakes(self) -> dict:
        found = read_json(os.path.join(self._root, REMAKES_FILE))
        if not isinstance(found, dict) or not isinstance(found.get("entries"), list):
            return {"asked_at": None, "entries": []}
        return found

    def _write_remakes(self, batch: dict) -> None:
        os.makedirs(self._root, exist_ok=True)
        write_json(os.path.join(self._root, REMAKES_FILE), batch)

    def _why_not_remade(self, run_id: str, paper: set[str] | None = None) -> str | None:
        """Why a run is not to be made again on today's code; None when it is. UnknownRun for no run."""
        self._directory(run_id)
        if run_id in (self._paper_ids() if paper is None else paper):
            return "A day on paper, or a report, is made again by paper trading"
        if self._status(run_id).get("state") != DONE:
            return "Only a finished backtest is made again"
        request = read_json(self._file(run_id, "request.json")) or {}
        nightly = request.get(NIGHTLY)
        if isinstance(nightly, dict) and self.configurations.nightly_on(nightly.get("configuration")):
            return "Its configuration makes it again each evening, on the server's code"
        if isinstance(request.get(FORWARD), dict):
            return "A forward check makes it again each evening, on the server's code"
        if isinstance(request.get(CALIBRATED), dict):
            return "The live check makes it again each evening, on the server's code"
        made_by = (read_json(self._file(run_id, REMADE_FILE)) or {}).get("by")
        if made_by:
            return f"Made again already, as {made_by}"
        if self._made_with(run_id).get("code") == self._code:
            return "Made with today's code already"
        return None

    def _remakable(self) -> list[str]:
        """The finished runs made with other code than today's and not made again yet, newest first; no paper run."""
        paper = self._paper_ids()
        found = []
        for run_id in self.run_ids():
            try:
                if self._why_not_remade(run_id, paper) is None:
                    found.append(run_id)
            except UnknownRun:
                continue
        return found

    def remake_preview(self) -> dict:
        """What making every stale run again would ask: how many, how many of them Claude's, how long they took to make."""
        chosen = self._remakable()
        seconds = 0.0
        claude = 0
        for run_id in chosen:
            status = self._status(run_id)
            seconds += _seconds_between(status.get("started_at"), status.get("finished_at")) or 0.0
            claude += 1 if self.made_by(run_id) else 0
        return {"runs": len(chosen), "claude": claude, "seconds": round(seconds)}

    def remake(self, run_ids: list[str] | None = None, *, stale: bool = False) -> dict:
        """
        Runs to be made again on today's code: those named, or every stale one (``stale``). Each is the same request
        with the same settings, sources and signals; only the code differs. They are kept in REMAKES_FILE and given
        to the line one at a time, while nothing else waits (``_next``): never in the way of a run asked for.
        """
        found = self.add_remakes(self.remake_candidates(run_ids, stale=stale))
        self.wake()
        return found

    def remake_candidates(self, run_ids: list[str] | None = None, *, stale: bool = False) -> list[str]:
        """The runs ``remake`` would add, read without changing anything (from a thread); NotPossible says why not one."""
        if stale:
            return self._remakable()
        chosen = []
        for run_id in run_ids or []:
            reason = self._why_not_remade(run_id)
            if reason is not None:
                raise NotPossible(reason)
            if run_id not in chosen:
                chosen.append(run_id)
        return chosen

    def add_remakes(self, chosen: list[str]) -> dict:
        """
        ``chosen`` added to the runs to be made again, on the event loop (the line changes the same file). Those
        already to be made again are not added twice. Call ``wake`` then.
        """
        batch = self._remakes()
        active = {entry["run"] for entry in batch["entries"] if entry["state"] in (REMAKE_WAITING, REMAKE_ASKED)}
        chosen = [run_id for run_id in chosen if run_id not in active]
        if not chosen:
            if active:
                return self.remaking()
            raise NotPossible("No backtest made with older code is left to make again")
        if not active:
            # The batch before is over: this is a new one.
            batch = {"asked_at": utc(self._clock()), "entries": []}
        batch["entries"] += [{"run": run_id, "state": REMAKE_WAITING, "new": None, "error": None} for run_id in chosen]
        self._write_remakes(batch)
        return self.remaking()

    def wake(self) -> None:
        """Let the line look again for something to start (on the event loop)."""
        self._wakeup.set()

    def remaking(self) -> dict | None:
        """Where the runs being made again stand; None when none was asked for, or the last were dismissed."""
        batch = self._remakes()
        entries = batch["entries"]
        if not entries:
            return None

        def count(state):
            return sum(1 for entry in entries if entry["state"] == state)

        return {
            "asked_at": batch.get("asked_at"),
            "total": len(entries),
            "waiting": count(REMAKE_WAITING),
            "under_way": [entry["new"] for entry in entries if entry["state"] == REMAKE_ASKED],
            "made": count(REMAKE_MADE),
            "failed": [{"run": entry["run"], "error": entry.get("error")} for entry in entries if entry["state"] == REMAKE_FAILED],
            "stopped": count(REMAKE_STOPPED),
        }

    def stop_remaking(self) -> dict | None:
        """
        No more runs made again: those still to be asked are dropped, one waiting in the line is stopped; one that
        runs goes on (it can be stopped from its page). Once nothing is under way, the batch is forgotten.
        """
        batch = self._remakes()
        for entry in batch["entries"]:
            if entry["state"] == REMAKE_WAITING:
                entry["state"] = REMAKE_STOPPED
            elif entry["state"] == REMAKE_ASKED and entry["new"] in self._waiting:
                self.cancel(entry["new"])
                entry["state"] = REMAKE_STOPPED
        if any(entry["state"] == REMAKE_ASKED for entry in batch["entries"]):
            self._write_remakes(batch)
        else:
            try:
                os.remove(os.path.join(self._root, REMAKES_FILE))
            except FileNotFoundError:
                pass
        return self.remaking()

    def newest_of(self, run_id: str) -> str:
        """The newest run made again from ``run_id`` (itself when none was): what a forward check follows."""
        return self._newest_of(run_id)

    def _newest_of(self, run_id: str) -> str:
        """The run that made ``run_id`` again, and the one that made that one again, and so on."""
        seen = {run_id}
        while True:
            later = (read_json(os.path.join(self._runs_root, run_id, REMADE_FILE)) or {}).get("by")
            if not later or later in seen or not RUN_ID.fullmatch(later):
                return run_id
            seen.add(later)
            run_id = later

    def _feed_remake(self) -> bool:
        """
        Nothing else waits: the next run to be made again joins the line. One that cannot be (removed meanwhile, its
        own run not made again) is said to have failed. Whether one joined the line.
        """
        try:
            batch = self._remakes()
            changed = False
            for entry in batch["entries"]:
                if entry["state"] != REMAKE_WAITING:
                    continue
                try:
                    made = self._remade(entry["run"], batch)
                except (UnknownRun, NotPossible, InvalidRequest, OSError, KeyError, TypeError) as e:
                    entry.update(state=REMAKE_FAILED, error=str(e) if not isinstance(e, UnknownRun) else "No such backtest")
                    changed = True
                    continue
                if made is None:
                    continue
                entry.update(state=REMAKE_ASKED, new=made["id"])
                self._write_remakes(batch)
                return True
            if changed:
                self._write_remakes(batch)
        except Exception as e:
            logger.error(f"Could not give a backtest to be made again to the line: {e}", exc_info=True)
        return False

    def _remade(self, old: str, batch: dict) -> dict | None:
        """
        ``old`` asked again on today's code: its request, settings, sources and signals, as a stress copies them.
        A stress or a model check of a run made again in the same batch waits for that one, then judges it.
        None while it waits.
        """
        reason = self._why_not_remade(old)
        if reason is not None:
            raise NotPossible(reason)
        folder = self._directory(old)
        request = read_json(os.path.join(folder, "request.json"))
        settings_doc = read_json(os.path.join(folder, "settings.json"))
        if request is None or settings_doc is None:
            raise NotPossible("What was asked of this backtest cannot be read")
        # A nightly run made again is an ordinary run: the next nightly run of its configuration replaces only its own.
        new_request = {**{key: value for key, value in request.items() if key != NIGHTLY},
                       "asked_at": utc(self._clock()), "remade_from": old}
        recorded_trades = None
        for key in ("stress_of", "noise_of", "model_check_of"):
            base = request.get(key)
            if not base:
                continue
            entry = next((entry for entry in batch["entries"] if entry["run"] == base), None)
            if entry is not None and entry["state"] in (REMAKE_WAITING, REMAKE_ASKED):
                return None
            if entry is not None and entry["state"] in (REMAKE_FAILED, REMAKE_STOPPED):
                raise NotPossible("The run it was made from was not made again")
            new_request[key] = self._newest_of(base)
            if key == "model_check_of":
                # The trades it pairs its own with: those of the run it checks, made again or not.
                recorded_trades = read_json(os.path.join(self._runs_root, new_request[key], "trades.json"))
        if request.get("model_check_of") and recorded_trades is None:
            recorded_trades = read_json(os.path.join(folder, RECORDED_TRADES_FILE))
        journal = read_json(os.path.join(folder, "journal.json"))
        return self._queue_run(new_request, settings_doc, [], journal, copy_from=folder, recorded_trades=recorded_trades)

    def _settle_remake(self, run_id: str, old: str, state: str, error: str | None) -> None:
        """
        A run made again has ended. Done: the old one says so (REMADE_FILE), and a reference that named it names
        the new one. Otherwise the old one stays as it was, and the failure is said.
        """
        if state == DONE:
            try:
                write_json(self._file(old, REMADE_FILE), {"by": run_id, "at": utc(self._clock())})
            except UnknownRun:
                pass
            references = self.references()
            moved = {owner: run_id for owner, kept in references.items() if kept == old}
            if moved:
                self._write_paper("references.json", {**references, **moved})
        batch = self._remakes()
        entry = next((entry for entry in batch["entries"] if entry.get("new") == run_id), None)
        if entry is None:
            return
        if state == DONE:
            entry.update(state=REMAKE_MADE, error=None)
        elif state == CANCELLED:
            entry.update(state=REMAKE_STOPPED, error=None)
        else:
            entry.update(state=REMAKE_FAILED, error=(error or "It did not finish").splitlines()[0])
        self._write_remakes(batch)
        # A stress of it may wait for it, while another worker waits for something to start.
        self._wakeup.set()

    # ── paper trading of the signal rules ──

    def _paper_path(self, name: str) -> str:
        return os.path.join(self._root, PAPER_FOLDER, name)

    def _write_paper(self, name: str, content) -> None:
        os.makedirs(os.path.join(self._root, PAPER_FOLDER), exist_ok=True)
        write_json(self._paper_path(name), content)

    def paper_file(self, name: str):
        """A file kept beside the paper index (the drift said last, say); None when there is none."""
        return read_json(self._paper_path(name))

    def write_paper_file(self, name: str, content) -> None:
        self._write_paper(name, content)

    def paper_index(self) -> dict:
        """By rule, by day: the run made of the signals the rule raised that day."""
        found = read_json(self._paper_path("index.json"))
        return found if isinstance(found, dict) else {}

    def paper_reports(self) -> dict:
        """By rule (or ``live``): its reports' runs, newest first (``runs``), and for ``live`` the day it began (``since``)."""
        found = read_json(self._paper_path(PAPER_REPORTS))
        return found if isinstance(found, dict) else {}

    def _paper_ids(self) -> set[str]:
        days = {run_id for days in self.paper_index().values() for run_id in days.values() if run_id != NO_ENTRY}
        return days | {run_id for entry in self.paper_reports().values() for run_id in entry.get("runs") or []}

    def _index_paper_report(self, owner: str, run_id: str) -> None:
        reports = self.paper_reports()
        entry = reports.setdefault(owner, {})
        entry["runs"] = [run_id, *(other for other in entry.get("runs") or [] if other != run_id)]
        self._write_paper(PAPER_REPORTS, reports)

    def paper_since(self, owner: str) -> str | None:
        """The day an owner's report starts at when nothing else says it (the signals received's first day on paper)."""
        return (self.paper_reports().get(owner) or {}).get("since")

    def keep_paper_since(self, owner: str, day: str) -> None:
        reports = self.paper_reports()
        reports.setdefault(owner, {})["since"] = day
        self._write_paper(PAPER_REPORTS, reports)

    def nothing_to_report(self, owner: str) -> str | None:
        """The last day up to which an owner had nothing to make a report of (no entry signal): not asked again for it."""
        return (self.paper_reports().get(owner) or {}).get("nothing_to")

    def mark_nothing_to_report(self, owner: str, day: str) -> None:
        reports = self.paper_reports()
        reports.setdefault(owner, {})["nothing_to"] = day
        self._write_paper(PAPER_REPORTS, reports)

    def _report_runs(self, owner: str) -> list[dict]:
        """An owner's reports whose run is still there, newest first: each run's request and state."""
        found = []
        for run_id in (self.paper_reports().get(owner) or {}).get("runs") or []:
            try:
                request = read_json(self._file(run_id, "request.json")) or {}
                status = self._status(run_id)
            except UnknownRun:
                continue
            if status.get("state") == RUNNING and run_id not in self._running:
                status = {**status, "state": INTERRUPTED}
            found.append({"run_id": run_id, "request": request, "status": status})
        return found

    def newest_paper_report(self, owner: str) -> dict | None:
        """The newest report asked for an owner, whatever its state: its run, period and state."""
        runs = self._report_runs(owner)
        if not runs:
            return None
        newest = runs[0]
        return {"run_id": newest["run_id"], "from": newest["request"].get("from"), "to": newest["request"].get("to"),
                "state": newest["status"].get("state")}

    def _reports_of(self, owner: str) -> dict:
        """
        An owner's report to show, the newest finished one (``report``), and a newer one that waits, runs or did not
        finish (``next_report``), with its place in line or what stopped it.
        """
        report, next_report = None, None
        for found in self._report_runs(owner):
            request, status = found["request"], found["status"]
            if status.get("state") == DONE:
                source = request.get("source") or {}
                report = {
                    "run_id": found["run_id"], "from": request.get("from"), "to": request.get("to"),
                    "made_at": status.get("finished_at"), "signals": source.get("signals"),
                    "versions": source.get("versions") or [],
                    "headline": self._headline(self._summary_of(found["run_id"])),
                }
                break
            if next_report is None:
                waiting = self._in_turn()
                next_report = {
                    "run_id": found["run_id"], "from": request.get("from"), "to": request.get("to"),
                    "state": status.get("state"), "error": status.get("error"),
                    "position": waiting.index(found["run_id"]) + 1 if found["run_id"] in waiting else None,
                }
        return {"report": report, "next_report": next_report}

    def _summary_of(self, run_id: str) -> dict | None:
        """A finished run's summary; None when it is gone meanwhile (read from the routes' threads)."""
        try:
            return read_json(self._file(run_id, "summary.json"))
        except UnknownRun:
            return None

    def settle_paper_reports(self) -> int:
        """
        Each owner's reports down to the newest finished one and the newest of all (a report waiting, running, or
        one that did not finish, said beside it until the next is asked): the others removed, and the ids whose
        run is gone forgotten. How many runs were removed.
        """
        reports, removed, changed = self.paper_reports(), 0, False
        for entry in reports.values():
            listed = entry.get("runs") or []
            states = {}
            for run_id in listed:
                try:
                    states[run_id] = self._status(run_id).get("state")
                except UnknownRun:
                    continue
            present = [run_id for run_id in listed if run_id in states]
            finished = next((run_id for run_id in present if states[run_id] == DONE), None)
            kept = []
            for place, run_id in enumerate(present):
                if place == 0 or run_id == finished or run_id in self._waiting or run_id in self._running:
                    kept.append(run_id)
                    continue
                try:
                    self.delete(run_id)
                    removed += 1
                except (UnknownRun, NotPossible):
                    kept.append(run_id)
            if kept != listed:
                entry["runs"] = kept
                changed = True
        if changed:
            self._write_paper(PAPER_REPORTS, reports)
        return removed

    def references(self) -> dict:
        found = read_json(self._paper_path("references.json"))
        return found if isinstance(found, dict) else {}

    def set_reference(self, run_id: str) -> dict:
        """
        A finished run made from a rule becomes the one its paper days are set against; a replay of the
        signals WATA received, the one the live paper days and WATA's real days are set against.
        """
        request = read_json(self._file(run_id, "request.json")) or {}
        source = request.get("source") or {}
        rule = (source.get("from_rule") or {}).get("id")
        if request.get("kind") != "run" or self._status(run_id).get("state") != DONE:
            raise NotPossible("Only a finished run can be a reference")
        if source.get("kind") == JOURNAL and not request.get("paper"):
            rule = LIVE_PAPER
        if not rule:
            raise NotPossible(
                "This run was not made from a signal rule nor of the signals WATA received: start one from the rule to "
                "make it its reference"
            )
        references = self.references()
        references[rule] = run_id
        self._write_paper("references.json", references)
        return self.paper()

    def reference_of(self, run_id: str) -> dict | None:
        """
        What a reference run is, without its results: its name, its tested days and the last of them, whether it is
        done and made with the server's code. None for a run that is gone. Edge Watch (src/admin/edge_watch.py)
        judges the trades after its last day against it.
        """
        try:
            request = read_json(self._file(run_id, "request.json")) or {}
            done = self._status(run_id).get("state") == DONE
            days = (read_json(self._file(run_id, "days.json")) or []) if done else []
            made_with = self._made_with(run_id) if done else {}
        except UnknownRun:
            return None
        tested = sorted(day["day"] for day in days if day.get("status") == "tested")
        return {
            "run_id": run_id, "name": request.get("name"), "done": done, "days": len(tested),
            "first_day": tested[0] if tested else None, "last_day": tested[-1] if tested else None,
            "stale": self._stale(made_with) if done else None, "made_with": made_with.get("version"),
        }

    def paper(self, *, with_reports: bool = True) -> dict:
        """
        Each rule's paper days, newest first, with the reference run Edge Watch judges them against, and its report
        since it began; and apart (``live``), the same of the signals WATA received, with the live reference.
        ``with_reports`` False: the days and references alone.
        """
        references = self.references()
        index = self.paper_index()
        rules = {}
        for rule_id in sorted(set(index) | (set(self.paper_reports()) if with_reports else set())):
            days = index.get(rule_id) or {}
            reference = self.reference_of(references[rule_id]) if rule_id in references else None
            listed = []
            for day, run_id in sorted(days.items(), reverse=True):
                if run_id == NO_ENTRY:
                    listed.append({"day": day, "run_id": None, "state": "no_entry", "day_percent": 0.0, "trades": 0,
                                   "stale": None, "made_with": None})
                    continue
                try:
                    status = self._status(run_id)
                    done = status.get("state") == DONE
                    record = next(iter(read_json(self._file(run_id, "days.json")) or []), None) if done else None
                    made_with = self._made_with(run_id) if done else {}
                except UnknownRun:
                    continue
                result = record.get("day_percent") if record and record.get("status") == "tested" else None
                listed.append({
                    "day": day, "run_id": run_id, "state": status.get("state"), "day_percent": result,
                    "trades": record.get("trades") if record else None,
                    # Made with other backtest code than the server's: paper trading makes it again (stale_paper_days).
                    "stale": self._stale(made_with), "made_with": made_with.get("version"),
                })
            rules[rule_id] = {"days": listed, "reference": reference,
                              **(self._reports_of(rule_id) if with_reports else {})}
        live = rules.pop(LIVE_PAPER, None)
        if live is None and LIVE_PAPER in references:
            live = {"days": [], "reference": self.reference_of(references[LIVE_PAPER]),
                    **({"report": None, "next_report": None} if with_reports else {})}
        return {"rules": rules, "live": live}

    def _made_with(self, run_id: str) -> dict:
        """What a finished run was made with: the digest of its code and WATA's version; empty when its summary says none."""
        return (read_json(self._file(run_id, "summary.json")) or {}).get("made_with") or {}

    def _stale(self, made_with: dict) -> bool | None:
        """Whether a run was made with other code than the server's; None when it names none."""
        code = made_with.get("code")
        return None if code is None else code != self._code

    def stale_paper_days(self) -> list[tuple[str, str, str]]:
        """
        The days on paper whose run is done and was made with other backtest code than the server's, newest first:
        each owner, day and run. Paper trading makes them again, so that its days, its reports and the go-live check
        rest on the same code (a day of 23 Oct 2026 made by v0.33.0 said +0.51 %, the report -11.30 %).
        """
        found = []
        for owner, days in self.paper_index().items():
            for day, run_id in days.items():
                if run_id == NO_ENTRY:
                    continue
                try:
                    if self._status(run_id).get("state") != DONE or not self._stale(self._made_with(run_id)):
                        continue
                except UnknownRun:
                    continue
                found.append((owner, day, run_id))
        return sorted(found, key=lambda stale: (stale[1], stale[0]), reverse=True)

    def prune_paper(self, keep_days: int, today: date, *, keep: set[str] | None = None) -> int:
        """
        The paper runs of days older than ``keep_days`` removed, with their place in the index, but the days of the
        owners in ``keep`` (a live rule's, kept while it is); and the reports that end on such a day (a rule's last,
        once it was switched off), with theirs.
        """
        index, removed = self.paper_index(), 0
        for owner, days in index.items():
            if keep and owner in keep:
                continue
            for day in [day for day in days if (today - date.fromisoformat(day)).days > keep_days]:
                run_id = days.pop(day)
                if run_id != NO_ENTRY:
                    try:
                        self.delete(run_id)
                    except (UnknownRun, NotPossible):
                        pass
                removed += 1
        if removed:
            self._write_paper("index.json", index)
        reports, dropped = self.paper_reports(), 0
        for entry in reports.values():
            for run_id in list(entry.get("runs") or []):
                try:
                    ends = (read_json(self._file(run_id, "request.json")) or {}).get("to")
                except UnknownRun:
                    continue
                if not ends or (today - date.fromisoformat(ends)).days <= keep_days:
                    continue
                entry["runs"].remove(run_id)
                try:
                    self.delete(run_id)
                except (UnknownRun, NotPossible):
                    pass
                dropped += 1
        if dropped:
            self._write_paper(PAPER_REPORTS, reports)
        return removed + dropped

    def _done_file(self, run_id: str, name: str):
        content = read_json(self._file(run_id, name))
        if content is None:
            raise NotPossible("This backtest has no results yet")
        return content

    def days(self, run_id: str) -> list[dict]:
        return self._done_file(run_id, "days.json")

    def day_cap(self, run_id: str) -> float | None:
        """The day's loss cap a run traded under (max_day_loss); None when unreadable."""
        return day_risk.cap_of(self.settings_of(run_id))

    def day_risk(self, run_id: str, held_short: bool = False) -> dict[str, dict]:
        """What each day of a finished run risked on its way (src/admin/day_risk.py), by day."""
        return day_risk.by_day(self._done_file(run_id, "trades.json"), self.day_cap(run_id), held_short)

    def settings_of(self, run_id: str) -> dict:
        """The settings a run was made with (those of its settings.json)."""
        return (read_json(self._file(run_id, "settings.json")) or {}).get("settings") or {}

    def to_live(self, run_id: str) -> dict:
        """A run whose settings may be applied to WATA (the run page's "Apply to WATA"): its name and settings.json whole.

        Only a finished run of one combination: a sweep's cells each ran with other values, and a paper day traded the
        live settings of its night (applied, it would only undo what changed since).
        """
        request = read_json(self._file(run_id, "request.json")) or {}
        if request.get("kind") != "run":
            raise NotPossible("A sweep's combinations each ran with their own values: make one a run of its own first")
        if request.get("paper"):
            raise NotPossible("A day on paper traded WATA's settings of its night: there is nothing of its own to apply")
        if self._status(run_id).get("state") != DONE:
            raise NotPossible("Only a finished run's settings can be applied")
        settings = read_json(self._file(run_id, "settings.json"))
        if not isinstance(settings, dict) or not isinstance(settings.get("settings"), dict):
            raise NotPossible("The settings this run was made with cannot be read")
        return {"id": run_id, "name": request.get("name") or run_id, "settings": settings}

    def kept(self, run_id: str, name: str):
        """A file an admin feature keeps beside a run's results (KEPT_FILES), None while it has none."""
        if name not in KEPT_FILES:
            raise InvalidRequest(f"A run keeps no {name}")
        return read_json(self._file(run_id, name))

    def keep(self, run_id: str, name: str, content) -> None:
        if name not in KEPT_FILES:
            raise InvalidRequest(f"A run keeps no {name}")
        write_json(self._file(run_id, name), content)

    def signals(self, run_id: str, day: date | None = None, fate: str | None = None) -> list[dict]:
        rows = self._done_file(run_id, "signals.json")
        if day is not None:
            rows = [row for row in rows if row.get("day") == day.isoformat()]
        if fate is not None:
            rows = [row for row in rows if row.get("fate") == fate]
        return rows

    def trades(self, run_id: str, day: date | None = None) -> list[dict]:
        rows = self._done_file(run_id, "trades.json")
        if day is not None:
            rows = [row for row in rows if row.get("day") == day.isoformat()]
        return rows

    async def day_indicator(self, run_id: str, day: date, *, db=None, rows=None) -> dict:
        """
        A day of a run with the script that made its signals, as it ran, and the bars it ran on
        (src/admin/backtest_indicator.py). The asset's rows are read where the runs read them: through
        ``db``, the admin's read-only database, or from the recorded days' files (``files:<folder>``).
        """
        return await backtest_indicator.day_indicator(self._directory(run_id), day, scripts=self._scripts,
                                                      rows=rows or self.asset_rows(db))

    def day_parts(self, run_id: str, day: date) -> dict:
        """
        What a finished run ran on one of its days, without its bars (src/admin/backtest_indicator.py):
        its script, libraries, inputs and bars as it ran them, the engine day, its settings.
        """
        return backtest_indicator.day_parts(self._directory(run_id), day, scripts=self._scripts)

    def asset_rows(self, db=None) -> AssetRows:
        """
        The assets' ten-second rows where the runs read them: through ``db``, the admin's read-only
        database, or from the recorded days' files (``files:<folder>``). A rule's day is drawn on them too.
        """
        files = self._data.removeprefix("files:") if self._data.startswith("files:") else None
        return AssetRows(self._prices_root, None if files else db, files_root=files)

    def edge(self, run_id: str) -> dict | None:
        """How the asset moved after the run's entry signals; None for a run made before it was measured."""
        found = read_json(self._file(run_id, "edge.json"))
        if found is not None:
            # The signals one by one are for the lab: the pages read the figures.
            found = {key: value for key, value in found.items() if key != "signals"}
        return found

    def reconciliation(self, run_id: str) -> dict | None:
        """A replay of the journal beside WATA's real positions; None for any other run, or one made before."""
        return read_json(self._file(run_id, "reconciliation.json"))

    def model_check_result(self, run_id: str) -> dict | None:
        """A model check's trades paired with those of the recorded run it checks; None for any other run."""
        return read_json(self._file(run_id, MODEL_CHECK_FILE))

    def baseline(self, run_id: str) -> dict | None:
        return read_json(self._file(run_id, "baseline.json"))

    def sweep(self, run_id: str) -> dict:
        return self._done_file(run_id, "sweep.json")

    def breakdowns(self, run_id: str) -> dict:
        """The trades of a run by what could explain them, with the figures of the Exits page."""
        days = {row["day"]: row for row in self.days(run_id)}
        trades = [trade for trade in self.trades(run_id) if (days.get(trade["day"]) or {}).get("status") == "tested"]
        settings = (read_json(self._file(run_id, "settings.json")) or {}).get("settings") or {}
        local = pytz.timezone(settings.get("timezone", "Europe/Paris"))

        def opened(trade):
            moment = datetime.strptime(trade["entry"]["filled_at"], "%Y-%m-%dT%H:%M:%SZ").replace(tzinfo=timezone.utc)
            return moment.astimezone(local)

        groups = {
            "hour": stats_by(trades, lambda trade: opened(trade).hour, name="hour"),
            "weekday": stats_by(trades, lambda trade: WEEKDAYS[opened(trade).weekday()], list(WEEKDAYS[:5]), name="weekday"),
            "weekday_hour": stats_by_weekday_hour(trades, lambda trade: (opened(trade).isoweekday(), opened(trade).hour)),
            "direction": stats_by(trades, lambda trade: trade["direction"], ["long", "short"], name="direction"),
            "exit": stats_by(trades, lambda trade: exit_group(trade["exit"]["reason"]), name="exit"),
            "confidence": stats_by(
                trades, lambda trade: _confidence_group(trade.get("confidence")),
                [label for _, label in _CONFIDENCES] + [NO_CONFIDENCE], name="confidence",
            ),
            "holding": stats_by(trades, lambda trade: holding_bucket(trade.get("holding_seconds")), list(HOLDING_LABELS), name="holding"),
            "turbo_price": stats_by(
                trades, lambda trade: _price_group(trade["entry"].get("price")), [label for _, label in _PRICES], name="price",
            ),
            "issuer": stats_by(trades, lambda trade: trade["turbo"].get("issuer") or "Unknown", name="issuer"),
        }

        # The kind of day a trade was made on, and its place against the US open: runs made before have neither.
        def label(kind):
            return lambda trade: ((days[trade["day"]].get("regime") or {}).get("labels") or {}).get(kind)

        # Its days' shape, size and gap are the sessions' types the run was handed when it started; a run made before
        # v0.110.0 keeps the groups of its own rules, read as they are.
        named = {kind for row in days.values() for kind in ((row.get("regime") or {}).get("labels") or {})}
        typed = any(kind in named for kind in KIND_LABELS if kind != "gap")
        orders = {**FORMER_KINDS, **(SESSION_KINDS if typed else {}), "us_open": OPEN_LABELS, "news": MACRO_LABELS}
        for kind in ("shape", "size", "volatility", "day_type", "gap", "us_open", "news"):
            if kind in named or kind in ("gap", "us_open", "news"):
                groups[kind] = stats_by(trades, label(kind), list(orders[kind]), name="group")
        groups["session_part"] = stats_by(trades, lambda trade: trade.get("session_part"), list(SESSION_PARTS), name="group")
        return {"trades": len(trades), "groups": groups, "given_back": given_back(trades),
                "day_kinds": self._day_kinds_of(run_id, typed)}

    def _day_kinds_of(self, run_id: str, typed: bool) -> dict | None:
        """
        Where a run's days got their shape and size: what its summary says of the types it was handed, and whether
        they are typed the same way today (``current``; None when that cannot be told). None for a run made before
        its days had any; ``{"handed": False}`` for one made without them.
        """
        if not typed:
            return None
        made = self._made_with(run_id).get("day_kinds")
        if not isinstance(made, dict):
            return {"handed": False}
        digest = None
        if self._kinds_digest is not None:
            try:
                digest = self._kinds_digest()
            except Exception:
                digest = None
        return {"handed": True, **made, "current": None if digest is None or not made.get("thresholds") else digest == made["thresholds"]}

