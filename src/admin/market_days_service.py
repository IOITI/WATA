"""
The Market days page's service: each session's figures kept once per index and session, and what the page reads of
them (the calendar, a day, the strategies against the kinds of day).

**What is kept**, beside the backtests (``<backtests_path>/market_days/``): ``features/<provider>-<key>.json``, a
session's entry by its day (src/admin/market_day_features.py: each window's figures, the price at the US close),
and ``settings.json`` (the windows when they are not the rules' own, the thresholds changed, the fewest sessions a
cell is judged from). Files, not a table: the admin writes PostgreSQL through one connection and for a short list
of tables. A session is computed once its windows are over, and again only when the windows changed, the figures'
version did, or the operator asks: the same bars give the same entry. A file that cannot be read is never written
over.

**What is worked out when read**: the sessions before each one (medians, the gap, the turns' size), its type, and
the backtests' results. A run's results are read from its own files (its days and its trades), never changed, and
kept in memory only.

**Which backtests**: the configurations picked on the page (those made again each evening unless said), each by its
newest finished run of one combination made by itself. A sweep, a stress or a day on paper is not a row. The lock
box's days show what kind of day they were, never a result.

**The day map** (Claude's and the AI agent's, src/admin/mcp_server/tools/day_map.py) reads every configuration, and
each session from the newest of its runs that tested it (``_joined_results``): a configuration run again on the days
since would otherwise lose what it did on the days before. A forward check's run counts among them: the candidate as
it is, on the days after its conclusion.

**What a backtest's own files hold of it**: a run's days are grouped by their session's shape, size and gap, which
the run does not work out: ``kinds_between`` hands them to it when it starts, as the page has them then, with the
digest of what typed them. A threshold changed later does not reach the runs made before; their page says so.

**A live rule's own rows**: what it really did (the positions opened from its signals, by the window they were
bought in) and its days on paper, each read as a run's days and trades are, from the first window that began once it
was live. A real session without a trade is a result of 0, as a backtest's; one with a position still open has no
result yet. They are rows like the others (n in every cell, greyed under the fewest sessions), never the day's
"best": three readings of one strategy would trade places for a hair.

The index is the one WATA's rules read (the Capital.com feed's instrument of the indice, src/admin/paper.py) and
Dukascopy's history of it, which goes further back: a feed's first days are set against Dukascopy's ranges, said
so, and the thresholds are suggested from the longer history.

**What needs a long history reads the reference** (``_reference``): an index's own sessions and, before its first,
the other index's, said borrowed. Types are in percent of price, so the two compare; quote activity does not, and
is never compared across them. Only the counts of how sessions that looked alike ended and the sessions that look
like one read it (src/admin/market_day_early.py, src/admin/market_day_twins.py): the calendar and the table keep to
an index's own sessions.

**What a look at a session's first hour could have been used for** counts only the trades bought after it: the two
"after 60 minutes" views of the table read each result again from the window's sixtieth minute on
(``session_results``' ``after``), or the table would credit the look with trades made before it was known.

**Releases** come from the trader's calendar alone (src/trade/data/macro_calendar.csv). A release counts for its
whole session, with where it fell against the window; a session before a kind was kept in the calendar is not
known to be without it, and is in neither group.
"""

import asyncio
import hashlib
import json
import logging
import os
import re
import threading
import time
from datetime import date, datetime, timedelta, timezone
from statistics import fmean
from zoneinfo import ZoneInfo

from starlette.concurrency import run_in_threadpool

from src.admin import asset_bars, day_risk
from src.admin import market_day_early as first_looks
from src.admin import market_day_features as kinds
from src.admin import market_day_results as outcomes
from src.admin.market_day_notes import DayNotes
from src.admin import market_day_twins as twin_days
from src.admin.backtest_configurations import BASE_KEYS
from src.admin.data import CAPITAL, DUKASCOPY, AssetNotFound, aggregate, ref_of
from src.admin.errors import DatabaseUnavailable, InvalidRequest, NotPossible, UnknownRun
from src.admin.paper import index_asset
from src.admin.processes import DONE, read_json, utc, write_json
from src.release.guards import rule_config, trading_hours, trading_timezone
from src.trade import macro_calendar, market_calendar

logger = logging.getLogger(__name__)

FOLDER = "market_days"
STORE_VERSION = 1
TICK_SECONDS = 300
# Sessions computed in one pass: a long history fills in pass after pass, the page usable meanwhile.
PER_PASS = 20
# A session without enough bars is tried again once a day for this long (a history downloaded late).
RETRY_DAYS = 14
# A session is over this long after its last window, the feed's last rows written.
SETTLE_SECONDS = 120
MOST_PICKED = 6
DEFAULT_PICKED = 3
LISTING_SECONDS = 60
TODAY_SECONDS = 60
KEPT = 48
# The sessions whose results stay in memory, all runs together (about 5 kB each, 60 MB): the day map reads every
# configuration's runs, many of a few weeks, and a run of a year weighs as five of those.
KEPT_SESSIONS = 12_000
MINUTE_BARS_MOST = 4000
MINIMUM_DAYS = (2, 60)
MIN_COVERAGE = (0.5, 1.0)
ASSET_KEY = re.compile(r"^[A-Za-z0-9._-]{1,40}$")

# What a backtest is handed of its days' sessions (``kinds_between``): its format.
DAY_KINDS_VERSION = 1
# A live rule's two rows: its real trades, and its days on paper.
REAL, PAPER = "real", "paper"
RULE_ROWS = {REAL: "real trades", PAPER: "on paper"}
LIVE = "live"
# A request's ``turbos`` when they were made up from the index (src/admin/backtests.py).
MODELLED = "modelled"
# What a configuration's run made from another is (src/admin/backtest_nightly.py): a forward check's.
FORWARD = "forward"
# What the day map alone reads of a configuration: the page lists it without them.
MAPPED_KEYS = ("modelled", "chart", "experiment", "decomposes", "runs")
REAL_SECONDS = 60
PAPER_NO_ENTRY = "no_entry"

BY_SHAPE, BY_SIZE, BY_GAP, BY_BEFORE = "shape", "size", "gap", "before"
BY_EARLY_SIZE, BY_EARLY_SHAPE, BY_RELEASE, BY_RELEASE_KIND = "early_size", "early_shape", "release", "release_kind"
AFTER = tuple(f"after_{size}" for size in kinds.SIZES)
# The minute the two "after an hour" views read a session's look at, and count its trades from.
EARLY_CUT = 60
LOOKED_SIZES = tuple(f"looked_{size}" for size in kinds.SIZES)
LOOKED_SHAPES = tuple(f"looked_{shape}" for shape in kinds.SHAPES)
WITH_RELEASE, WITHOUT_RELEASE, NO_RELEASE = "with_release", "without_release", "no_release"
# Each view's columns; a release kind's are "none" then the kinds chosen (``_columns``).
VIEWS = {
    BY_SHAPE: kinds.SHAPES, BY_SIZE: kinds.SIZES, BY_GAP: kinds.GAPS, BY_BEFORE: AFTER,
    BY_EARLY_SIZE: LOOKED_SIZES, BY_EARLY_SHAPE: LOOKED_SHAPES,
    BY_RELEASE: (WITH_RELEASE, WITHOUT_RELEASE), BY_RELEASE_KIND: (NO_RELEASE,),
}
EARLY_VIEWS = (BY_EARLY_SIZE, BY_EARLY_SHAPE)
# The sessions kept by their releases: all of them, those with one of the kinds chosen, those known to have none.
ALL_SESSIONS, WITH, WITHOUT = "all", "with", "without"
RELEASE_FILTERS = (ALL_SESSIONS, WITH, WITHOUT)
# Where a release fell against a window.
BEFORE_WINDOW, INSIDE_WINDOW, AFTER_WINDOW = "before", "inside", "after"
# A session and its windows today, for the dashboard's line.
NO_SESSION, NOT_STARTED, UNDER_WAY, OVER = "none", "not_started", "under_way", "over"


class Unreadable(NotPossible):
    """
    A kept file that is there and cannot be read: said, and never written over. A ``NotPossible``, so that whoever
    reads the service without its own word for it (the MCP tool) still says why in words.
    """


class NoSuchSession(LookupError):
    """A day that is no session of the index."""


def _day(text) -> date | None:
    try:
        return date.fromisoformat(str(text)[:10]) if text else None
    except ValueError:
        return None


def _seconds(moment) -> float | None:
    """A moment as the database gives it (a datetime) or as a file writes it, in epoch seconds."""
    if isinstance(moment, datetime):
        return (moment if moment.tzinfo else moment.replace(tzinfo=timezone.utc)).timestamp()
    return outcomes.moment_of(moment) if moment else None


def _weekdays(first: date | None, last: date | None) -> set[date]:
    if first is None or last is None:
        return set()
    return {day for ahead in range((last - first).days + 1) if (day := first + timedelta(days=ahead)).weekday() < 5}


def runs_by_day(latest: dict, lines: list[dict]) -> list[dict]:
    """
    The runs a configuration's results are read from on the day map, in the order they are asked: its newest
    (``latest``), then each older one, or the one that judges it on the days after its conclusion (a forward
    check's), that tested days those before it here did not. A run of the same days again adds nothing and is not
    read; a stress, a model check or a calibrated run is not the configuration as it is.
    """
    found, covered = [], set()
    experiments = {line["id"]: line.get("experiment") for line in lines}
    for line in [latest, *(line for line in lines if line["id"] != latest["id"] and line.get("kind") == "run"
                           and line.get("state") == DONE and line.get("derived") in (None, FORWARD))]:
        days = _weekdays(_day(line.get("from")), _day(line.get("to")))
        if line is latest or days - covered:
            found.append({"run": line["id"], "from": line.get("from"), "to": line.get("to"), "stale": bool(line.get("stale")),
                          "experiment": line.get("experiment") or experiments.get(line.get("of"))})
            covered |= days
    return found


class AssetReader:
    """An index's minute bars and how far they go, read where the Data pages read them."""

    def __init__(self, queries, history):
        self._queries = queries
        self._history = history

    async def _found(self, asset: dict) -> dict:
        if asset["provider"] == CAPITAL:
            return await asset_bars.capital_instrument(self._queries, asset["key"])
        return await asset_bars.history_asset(self._history, asset["key"])

    async def described(self, asset: dict) -> dict | None:
        """Its name and its first and last bar; None while it has none."""
        try:
            found = await self._found(asset)
        except (AssetNotFound, NotPossible):
            return None
        if found.get("first_t") is None or found.get("last_t") is None:
            return None
        return {"description": found.get("description"), "first_t": int(found["first_t"]), "last_t": int(found["last_t"])}

    async def minutes(self, asset: dict, start: float, end: float) -> list[tuple]:
        """Its minute bars that begin in [start, end), the middle of bid and ask."""
        first = datetime.fromtimestamp(start - start % 60, timezone.utc)
        last = datetime.fromtimestamp(end, timezone.utc)
        try:
            found = await self._found(asset)
        except (AssetNotFound, NotPossible):
            return []
        if asset["provider"] == CAPITAL:
            rows, _ = await self._queries.capital_bars(found["id"], first, last, kinds.MINUTE, MINUTE_BARS_MOST)
        else:
            history = self._history
            rows = await run_in_threadpool(
                lambda: aggregate(history.rows(found["key"], first, last), kinds.MINUTE, MINUTE_BARS_MOST))
        return kinds.mid_bars(rows)


class FeatureStore:
    """The sessions kept, a file per index: read through its time of writing, written whole, one writer at a time."""

    def __init__(self, folder: str):
        self._folder = folder
        self._lock = threading.Lock()
        self._read: dict[str, tuple[int, dict]] = {}

    def _path(self, asset: dict) -> str:
        if asset["provider"] not in (CAPITAL, DUKASCOPY) or not ASSET_KEY.fullmatch(str(asset["key"])):
            raise AssetNotFound(f"No index {asset.get('provider')}/{asset.get('key')}")
        return os.path.join(self._folder, f"{asset['provider']}-{asset['key']}.json")

    def read(self, asset: dict) -> dict:
        """What is kept of an index; nothing yet reads as no session. Never changed by its reader."""
        path = self._path(asset)
        try:
            written = os.stat(path).st_mtime_ns
        except OSError:
            return {"version": STORE_VERSION, "asset": ref_of(asset["provider"], asset["key"]), "sessions": {}}
        known = self._read.get(path)
        if known is not None and known[0] == written:
            return known[1]
        try:
            with open(path, encoding="utf-8") as in_file:
                document = json.load(in_file)
            if not isinstance(document, dict) or not isinstance(document.get("sessions"), dict):
                raise ValueError("not a file of sessions")
        except (OSError, ValueError) as e:
            raise Unreadable(f"{path} cannot be read ({e})") from None
        self._read[path] = (written, document)
        return document

    def token(self, asset: dict) -> int:
        """Changes when the file does: what was worked out from it is then worked out again."""
        try:
            return os.stat(self._path(asset)).st_mtime_ns
        except OSError:
            return 0

    def change(self, asset: dict, entries: dict[str, dict | None]) -> None:
        """Sessions put in (or taken out, for None); the file is written only when something changed."""
        with self._lock:
            document = self.read(asset)
            sessions = dict(document["sessions"])
            for day, entry in entries.items():
                if entry is None:
                    sessions.pop(day, None)
                else:
                    sessions[day] = entry
            if sessions == document["sessions"]:
                return
            os.makedirs(self._folder, exist_ok=True)
            write_json(self._path(asset), {
                "version": STORE_VERSION, "asset": ref_of(asset["provider"], asset["key"]),
                "sessions": dict(sorted(sessions.items())),
            })


class MarketDaysService:
    def __init__(self, *, root: str, config_path: str, reader, backtests=None, configurations=None, rules=None,
                 positions=None, clock=time.time,
                 us_calendar=market_calendar.read_market_calendar, releases=macro_calendar.read_calendar):
        self._folder = os.path.join(root, FOLDER)
        self._settings_path = os.path.join(self._folder, "settings.json")
        # Why a day failed or worked, written by Claude and the AI agent as they analyse it (the day map's notes).
        self.notes = DayNotes(self._folder)
        self._store = FeatureStore(os.path.join(self._folder, "features"))
        self._config_path = config_path
        self._reader = reader
        self._backtests = backtests
        # () -> every backtest configuration as the Backtests page lists them (src/admin/backtest_nightly.py).
        self._configurations = configurations
        # () -> the signal rules as rules.json holds them: the live ones get a real and a paper row.
        self._rules = rules
        # async (rule ids, start, end) -> the positions opened from their signals (AdminQueries.rule_positions_between).
        self._positions = positions
        self._clock = clock
        self._read_us_calendar, self._read_releases = us_calendar, releases
        self._calendars: tuple | None = None
        self._settings_lock = threading.Lock()
        self._computing = False
        self._pending: dict[str, int] = {}
        self._said: str | None = None
        self._wakeup: asyncio.Event | None = None
        self._listing: tuple[float, list[dict]] | None = None
        self._today: dict[str, tuple[float, dict]] = {}
        self._typed: dict[tuple, list[dict]] = {}
        self._results: dict[tuple, dict | None] = {}
        self._matrices: dict[str, dict] = {}
        self._analyses: dict[tuple, dict] = {}
        self._prepared: dict[tuple, dict] = {}
        self._real: dict[tuple, tuple[float, dict | None]] = {}
        self._paper: tuple[float, dict] | None = None
        if backtests is not None:
            backtests.on_finished(self._finished)

    # ── the live rules, the calendars, the settings ──

    def _config(self) -> dict:
        """Read again each time: the trading hours may have been edited."""
        with open(self._config_path, encoding="utf-8") as config_file:
            return json.load(config_file)

    def _both_calendars(self) -> tuple:
        """The US market's days and the releases, read once; one that cannot be read is done without."""
        if self._calendars is None:
            found = []
            for read in (self._read_us_calendar, self._read_releases):
                try:
                    found.append(read())
                except Exception as e:
                    logger.warning(f"Market days: a calendar could not be read, done without: {e}")
                    found.append(None)
            self._calendars = tuple(found)
        return self._calendars

    def _written_settings(self) -> dict:
        found = read_json(self._settings_path)
        if found is None and os.path.exists(self._settings_path):
            raise Unreadable(f"{self._settings_path} cannot be read")
        return found if isinstance(found, dict) else {}

    def _windows(self, config: dict, written: dict) -> list[kinds.Window]:
        if written.get("windows"):
            try:
                return kinds.checked_windows(written["windows"])
            except kinds.BadSettings as e:
                logger.warning(f"Market days: the windows of settings.json are left aside ({e})")
        return kinds.default_windows(trading_hours(config))

    def _read_settings(self, config: dict) -> dict:
        """The settings in force: the file's where it says, the rules' windows and the defaults otherwise."""
        written = self._written_settings()
        try:
            overrides = kinds.checked_thresholds(written.get("thresholds"))
        except kinds.BadSettings as e:
            logger.warning(f"Market days: the thresholds of settings.json are left aside ({e})")
            overrides = {}
        minimum = written.get("minimum_days")
        coverage = written.get("min_coverage")
        return {
            "revision": int(written.get("revision") or 0), "changed_at": written.get("changed_at"),
            "windows": self._windows(config, written), "custom_windows": bool(written.get("windows")),
            "overrides": overrides, "thresholds": kinds.thresholds_of(overrides),
            "minimum_days": minimum if isinstance(minimum, int) and MINIMUM_DAYS[0] <= minimum <= MINIMUM_DAYS[1]
            else outcomes.DEFAULT_MINIMUM,
            "min_coverage": float(coverage) if isinstance(coverage, (int, float)) and MIN_COVERAGE[0] <= coverage <= MIN_COVERAGE[1]
            else kinds.MIN_COVERAGE,
        }

    def settings(self) -> dict:
        """The settings as the page shows them: each threshold with its default, its bounds and what it is."""
        found = self._read_settings(self._config())
        return {
            "revision": found["revision"], "changed_at": found["changed_at"],
            "windows": [window.to_dict() for window in found["windows"]], "custom_windows": found["custom_windows"],
            "thresholds": [
                {"name": name, "value": found["thresholds"][name], "default": default, "low": low, "high": high,
                 "what": what, "whole": name in kinds.WHOLE_THRESHOLDS, "changed": name in found["overrides"]}
                for name, (default, low, high, what) in kinds.THRESHOLDS.items()
            ],
            "minimum_days": found["minimum_days"], "minimum_days_bounds": list(MINIMUM_DAYS),
            "min_coverage": found["min_coverage"], "min_coverage_bounds": list(MIN_COVERAGE),
        }

    def save_settings(self, body: dict) -> dict:
        """
        The settings changed from the page, from the revision it read (refused once they moved on). ``thresholds``
        holds those that differ from their default, ``windows`` the windows or None for the rules' own. From a
        route's thread: ``wake`` on the event loop afterwards, other windows being computed again.
        """
        if not isinstance(body, dict):
            raise InvalidRequest("The settings are an object")
        try:
            overrides = kinds.checked_thresholds(body.get("thresholds") or {})
            overrides = {name: value for name, value in overrides.items() if value != kinds.DEFAULT_THRESHOLDS[name]}
            windows = None if body.get("windows") is None else [w.to_dict() for w in kinds.checked_windows(body["windows"])]
        except kinds.BadSettings as e:
            raise InvalidRequest(str(e)) from None
        minimum, coverage = body.get("minimum_days", outcomes.DEFAULT_MINIMUM), body.get("min_coverage", kinds.MIN_COVERAGE)
        if isinstance(minimum, bool) or not isinstance(minimum, int) or not MINIMUM_DAYS[0] <= minimum <= MINIMUM_DAYS[1]:
            raise InvalidRequest(f"The fewest sessions a cell is judged from is {MINIMUM_DAYS[0]} to {MINIMUM_DAYS[1]}")
        if isinstance(coverage, bool) or not isinstance(coverage, (int, float)) or not MIN_COVERAGE[0] <= coverage <= MIN_COVERAGE[1]:
            raise InvalidRequest(f"The share of its minutes a window needs is {MIN_COVERAGE[0]:g} to {MIN_COVERAGE[1]:g}")
        with self._settings_lock:
            written = self._written_settings()
            if int(written.get("revision") or 0) != body.get("revision"):
                raise NotPossible("The settings were changed meanwhile: read them again")
            os.makedirs(self._folder, exist_ok=True)
            write_json(self._settings_path, {
                "revision": int(written.get("revision") or 0) + 1, "changed_at": utc(self._clock()),
                "windows": windows, "thresholds": overrides, "minimum_days": minimum, "min_coverage": float(coverage),
            })
        self._typed.clear()
        self._results.clear()
        self._matrices.clear()
        return self.settings()

    # ── the indices ──

    @staticmethod
    def tracked(config: dict) -> list[dict]:
        """The index the rules read, then Dukascopy's history of it."""
        indices = list((rule_config(config, "allowed_indices").get("indice_ids") or {}).keys()) or ["us100"]
        primary = index_asset(config, indices[0])
        history = {"provider": DUKASCOPY, "key": indices[0]}
        return [primary] if primary == history else [primary, history]

    def _asset(self, config: dict, ref: str | None) -> dict:
        tracked = self.tracked(config)
        if not ref:
            return tracked[0]
        found = next((asset for asset in tracked if ref_of(asset["provider"], asset["key"]) == ref), None)
        if found is None:
            raise AssetNotFound(f"No index {ref!r} among those whose sessions are kept")
        return found

    # ── computing the sessions ──

    def _us_day(self, session: date) -> tuple[str, float | None, str | None]:
        calendar = self._both_calendars()[0]
        closed = calendar.closed_on(session) if calendar else None
        early = calendar.early_close_on(session) if calendar else None
        if closed:
            return kinds.US_CLOSED, None, closed.name
        if early:
            return kinds.US_EARLY_CLOSE, early.close_moment(), early.name
        return kinds.US_OPEN_DAY, None, None

    def _span(self, session: date, windows: list[kinds.Window]) -> tuple[float, float, float | None]:
        """From the first moment a session's entry reads to the last, and its early close."""
        _, early, _ = self._us_day(session)
        found = [span for span in (kinds.bounds(window, session, early) for window in windows) if span]
        closing = kinds.us_close(session, early)
        start = min([span[0] for span in found] + [closing - kinds.REFERENCE_MINUTES * kinds.MINUTE])
        return start, max([span[1] for span in found] + [closing]), early

    def _previous(self, asset: dict, session: date, sessions: dict, others: list[dict]) -> dict | None:
        """The close a session's gap is measured against: the session before's, another index's while it has none."""
        for source, held in [(None, sessions)] + [(ref_of(other["provider"], other["key"]), self._sessions_of(other)) for other in others]:
            for back in range(1, kinds.PREVIOUS_CLOSE_DAYS + 1):
                day = (session - timedelta(days=back)).isoformat()
                close = (held.get(day) or {}).get("close")
                if close:
                    found = {"close": close["price"], "session": day}
                    return {**found, "asset": source} if source else found
        return None

    def _sessions_of(self, asset: dict) -> dict:
        try:
            return self._store.read(asset)["sessions"]
        except Unreadable:
            return {}

    async def _entry(self, asset: dict, session: date, windows: list[kinds.Window], digest: str, sessions: dict,
                     others: list[dict], upto: float | None = None) -> dict:
        us, early, name = self._us_day(session)
        start, end, _ = self._span(session, windows)
        bars = await self._reader.minutes(asset, start, end if upto is None else min(end, upto))
        entry = kinds.session_entry(session, windows, bars, self._previous(asset, session, sessions, others),
                                    us=us, early_close=early, upto=upto)
        entry["windows_digest"] = digest
        if name:
            entry["us_name"] = name
        return entry

    @staticmethod
    def _whole(entry: dict, min_coverage: float) -> bool:
        return entry.get("us") == kinds.US_CLOSED or any(
            kinds.complete(features, min_coverage) for features in (entry.get("windows") or {}).values())

    def _due(self, asset: dict, described: dict, windows: list[kinds.Window], digest: str, sessions: dict,
             others: list[dict], settings: dict, now: float) -> list[date]:
        """The sessions to compute, oldest first: those over that have no entry, or one made otherwise."""
        zone = windows[0].timezone
        day, last = kinds.session_of(described["first_t"], zone), kinds.session_of(now, zone)
        today = kinds.session_of(now, zone).isoformat()
        due = []
        while day <= last:
            if kinds.is_session(day):
                start, end, _ = self._span(day, windows)
                entry = sessions.get(day.isoformat())
                if end + SETTLE_SECONDS <= now and start < described["last_t"]:
                    if entry is None or entry.get("v") != kinds.FEATURES_VERSION or entry.get("windows_digest") != digest:
                        due.append(day)
                    elif not self._whole(entry, settings["min_coverage"]) and entry.get("tried") != today \
                            and (last - day).days <= RETRY_DAYS:
                        due.append(day)
                    elif entry.get("previous") is None and entry.get("us") != kinds.US_CLOSED \
                            and self._previous(asset, day, sessions, others) is not None:
                        due.append(day)
            day += timedelta(days=1)
        return due

    async def catch_up(self, most: int = PER_PASS) -> int:
        """Computes the sessions that are due, ``most`` at most; how many are still due afterwards."""
        if self._computing:
            return sum(self._pending.values())
        self._computing = True
        try:
            config = self._config()
            settings = self._read_settings(config)
            windows, digest = settings["windows"], kinds.windows_digest(settings["windows"])
            now, left = self._clock(), most
            tracked = self.tracked(config)
            for asset in tracked:
                ref = ref_of(asset["provider"], asset["key"])
                described = await self._reader.described(asset)
                if described is None:
                    self._pending.pop(ref, None)
                    continue
                sessions = dict(self._store.read(asset)["sessions"])
                others = [other for other in tracked if other != asset]
                due = self._due(asset, described, windows, digest, sessions, others, settings, now)
                made: dict[str, dict] = {}
                today = kinds.session_of(now, windows[0].timezone).isoformat()
                for session in due[:max(0, left)]:
                    entry = await self._entry(asset, session, windows, digest, sessions, others)
                    if not self._whole(entry, settings["min_coverage"]):
                        entry["tried"] = today
                    made[session.isoformat()] = sessions[session.isoformat()] = entry
                if made:
                    await run_in_threadpool(self._store.change, asset, made)
                left -= len(made)
                self._pending[ref] = len(due) - len(made)
            self._said = None
            return sum(self._pending.values())
        finally:
            self._computing = False

    async def keep(self) -> None:
        """Keeps the sessions computed: at start, every few minutes, and when told."""
        self._wakeup = asyncio.Event()
        while True:
            left = 0
            try:
                left = await self.catch_up()
            except asyncio.CancelledError:
                raise
            except Exception as e:
                said = f"{type(e).__name__}: {e}"
                if said != self._said:
                    logger.warning(f"Market days: the sessions could not be computed ({said})")
                    self._said = said
            if left:
                await asyncio.sleep(1)
                continue
            try:
                await asyncio.wait_for(self._wakeup.wait(), TICK_SECONDS)
            except asyncio.TimeoutError:
                pass
            self._wakeup.clear()

    def wake(self) -> None:
        if self._wakeup is not None:
            self._wakeup.set()

    def _finished(self, *_) -> None:
        """A backtest ended: the configurations' newest runs, and the days on paper, are read again."""
        self._listing = None
        self._paper = None

    async def recompute(self, asset_ref: str | None, first: date | None, last: date | None) -> dict:
        """Sessions computed again from their bars: taken out, they are due at the next pass. Nothing else changes."""
        config = self._config()
        asset = self._asset(config, asset_ref)
        sessions = self._store.read(asset)["sessions"]
        chosen = [day for day in sessions if (first is None or day >= first.isoformat()) and (last is None or day <= last.isoformat())]
        await run_in_threadpool(self._store.change, asset, dict.fromkeys(chosen))
        self._pending[ref_of(asset["provider"], asset["key"])] = len(chosen)
        self.wake()
        return {"asset": ref_of(asset["provider"], asset["key"]), "sessions": len(chosen)}

    # ── the sessions as the page reads them ──

    def _remember(self, kept: dict, key, value) -> None:
        if len(kept) >= KEPT:
            kept.pop(next(iter(kept)))
        kept[key] = value

    def _keep_results(self, key, found: dict | None) -> None:
        """A run's results kept in memory, the first read let go past ``KEPT_SESSIONS`` sessions in all."""
        def size(results: dict | None) -> int:
            return max(1, len((results or {}).get("sessions") or {}))

        self._results[key] = found
        held = sum(size(results) for results in self._results.values())
        while held > KEPT_SESSIONS and len(self._results) > 1:
            held -= size(self._results.pop(next(iter(self._results))))

    async def _under_way(self, asset: dict, windows: list[kinds.Window], digest: str, sessions: dict, others: list[dict],
                         now: float) -> tuple[date, dict] | None:
        """Today's session until it is kept: its figures so far, read again each minute."""
        zone = windows[0].timezone
        session = kinds.session_of(now, zone)
        if not kinds.is_session(session) or session.isoformat() in sessions:
            return None
        start, _, _ = self._span(session, windows)
        if now < start + kinds.LEAST_BARS * kinds.MINUTE:
            return None
        ref = ref_of(asset["provider"], asset["key"])
        known = self._today.get(ref)
        if known is None or now - known[0] > TODAY_SECONDS or known[1].get("day") != session.isoformat():
            entry = await self._entry(asset, session, windows, digest, sessions, others, upto=now)
            known = (now, {"day": session.isoformat(), "entry": entry})
            self._today[ref] = known
        return session, known[1]["entry"]

    def _seed(self, asset: dict, others: list[dict], window: str, first: date | None, min_coverage: float) -> list[float]:
        """The ranges of another index's sessions before this one's first: what its first days are set against."""
        if first is None:
            return []
        for other in others:
            ranges = [
                entry["windows"][window]["range_percent"]
                for day, entry in sorted(self._sessions_of(other).items())
                if day < first.isoformat() and entry.get("us") == kinds.US_OPEN_DAY
                and kinds.complete((entry.get("windows") or {}).get(window), min_coverage)
            ]
            if ranges:
                return ranges[-kinds.RANGE_SESSIONS:]
        return []

    async def _rows(self, config: dict, settings: dict, asset: dict, window: str, thresholds: dict | None = None) -> list[dict]:
        """Every session of an index through one window, typed, oldest first; today's under way last."""
        windows, digest = settings["windows"], kinds.windows_digest(settings["windows"])
        others = [other for other in self.tracked(config) if other != asset]
        kept = self._store.read(asset)["sessions"]
        now = self._clock()
        today = await self._under_way(asset, windows, digest, kept, others, now)
        thresholds = thresholds or settings["thresholds"]
        key = (ref_of(asset["provider"], asset["key"]), window, self._store.token(asset),
               tuple(self._store.token(other) for other in others), json.dumps(thresholds, sort_keys=True),
               settings["min_coverage"], digest, None if today is None else int(now // TODAY_SECONDS))
        known = self._typed.get(key)
        if known is not None:
            return known
        sessions = [(date.fromisoformat(day), entry) for day, entry in sorted(kept.items()) if _day(day)]
        if today is not None:
            sessions.append(today)
        seed = self._seed(asset, others, window, sessions[0][0] if sessions else None, settings["min_coverage"])
        rows = kinds.typed(sessions, window, thresholds, seed=seed, min_coverage=settings["min_coverage"])
        for row, (_, entry) in zip(rows, sessions):
            row["us_name"] = entry.get("us_name")
            row["previous"] = entry.get("previous")
        self._remember(self._typed, key, rows)
        return rows

    # ── the longer history: looks and twins ──

    async def _reference(self, config: dict, settings: dict, asset: dict, window: str) -> list[dict]:
        """
        An index's sessions through a window and, before its first, the other index's (``borrowed``): the history
        the counts of how sessions ended and the sessions that look alike are read from. Oldest first.
        """
        own = await self._rows(config, settings, asset, window)
        first = own[0]["day"] if own else None
        for other in self.tracked(config):
            if other == asset:
                continue
            try:
                rows = await self._rows(config, settings, other, window)
            except Unreadable:
                continue
            ref = ref_of(other["provider"], other["key"])
            earlier = [{**row, "borrowed": True, "asset": ref} for row in rows
                       if (first is None or row["day"] < first) and row["status"] != kinds.IN_PROGRESS]
            if earlier:
                return earlier + own
        return own

    def _state(self, config: dict, settings: dict, asset: dict, window: str) -> tuple:
        """What the typed sessions of an index's reference depend on: a key for what is worked out from them."""
        return (ref_of(asset["provider"], asset["key"]), window, tuple(self._store.token(found) for found in self.tracked(config)),
                json.dumps(settings["thresholds"], sort_keys=True), settings["min_coverage"],
                kinds.windows_digest(settings["windows"]))

    async def _analysis(self, config: dict, settings: dict, asset: dict, window: str) -> dict:
        """The reference of a window with each session's look after 30 and 60 minutes, and what such looks are worth."""
        reference = await self._reference(config, settings, asset, window)
        key = (*self._state(config, settings, asset, window), int(self._clock() // TODAY_SECONDS))
        known = self._analyses.get(key)
        if known is None:
            def work() -> dict:
                pairs = {minutes: first_looks.looks(reference, minutes, settings["thresholds"], settings["min_coverage"])
                         for minutes in first_looks.MINUTES}
                return {
                    "reference": reference, "by_day": {row["day"]: row for row in reference}, "pairs": pairs,
                    "looks": {minutes: {pair["day"]: pair["look"] for pair in found} for minutes, found in pairs.items()},
                    "skills": {minutes: first_looks.skills(found) for minutes, found in pairs.items()},
                    "sessions": sum(1 for row in reference if row.get("type")),
                    "borrowed": sum(1 for row in reference if row.get("type") and row.get("borrowed")),
                    "first": reference[0]["day"] if reference else None,
                }
            known = await asyncio.to_thread(work)
            self._remember(self._analyses, key, known)
        return known

    async def _ready(self, config: dict, settings: dict, asset: dict, window: str, analysis: dict, way: str,
                     minutes: int | None) -> tuple[dict, dict]:
        """
        The typed sessions of a reference made comparable (src/admin/market_day_twins.py), kept until a session is
        computed or the thresholds change, and each session's figures by day (those of one under way among them).
        """
        if way == twin_days.WHOLE:
            figures = {row["day"]: twin_days.whole_figures(row) for row in analysis["reference"]}
        else:
            figures = twin_days.start_figures(analysis["reference"], analysis["pairs"][minutes], minutes)
        key = (*self._state(config, settings, asset, window), way, minutes)
        known = self._prepared.get(key)
        if known is None:
            typed = [{"day": row["day"], "figures": figures.get(row["day"])} for row in analysis["reference"] if row.get("type")]
            known = await asyncio.to_thread(twin_days.prepared, typed, way)
            self._remember(self._prepared, key, known)
        return known, figures

    # ── the types a backtest is handed ──

    @staticmethod
    def _typing_digest(settings: dict) -> str:
        """What decides a session's type through its first window: the window, the thresholds, the bars it needs."""
        said = [DAY_KINDS_VERSION, kinds.FEATURES_VERSION, settings["windows"][0].to_dict(), settings["thresholds"],
                settings["min_coverage"]]
        return hashlib.sha256(json.dumps(said, sort_keys=True).encode()).hexdigest()[:12]

    def typing_digest(self) -> str | None:
        """The same for the settings in force now: a run typed otherwise says so. None when they cannot be read."""
        try:
            return self._typing_digest(self._read_settings(self._config()))
        except (Unreadable, OSError, ValueError):
            return None

    async def kinds_between(self, first: date, last: date) -> dict | None:
        """
        The type of each session of a period as the page gives it now, by the run's day that tests it: what a
        backtest is handed when it starts, so that its days' shape, size and gap are the page's
        (src/backtest/regimes.py copies them, and types nothing itself). Through the first window (the trading
        hours), from the index the rules read and, for a session it has no type for, the other index kept. A session
        without a type is there with why; one not computed yet is not.
        """
        config = self._config()
        settings = self._read_settings(config)
        windows = settings["windows"]
        tracked = self.tracked(config)
        typed = []
        for asset in tracked:
            try:
                rows = await self._rows(config, settings, asset, windows[0].name)
            except Unreadable:
                continue
            typed.append((ref_of(asset["provider"], asset["key"]), {row["day"]: row for row in rows}))
        if not typed:
            return None
        spans = self._spans(first - timedelta(days=1), last + timedelta(days=1), windows, trading_timezone(config))
        days = {}
        for session, described in spans.items():
            if not first.isoformat() <= described["run_day"] <= last.isoformat():
                continue
            found = [(ref, rows[session]) for ref, rows in typed if session in rows and rows[session]["status"] != kinds.IN_PROGRESS]
            if not found:
                continue
            ref, row = next(((ref, row) for ref, row in found if row["status"] == kinds.TYPED), found[0])
            kind = row.get("type") or {}
            days[described["run_day"]] = {
                "session": session, "status": row["status"], "asset": ref,
                "shape": kind.get("shape"), "direction": kind.get("direction"), "size": kind.get("size"),
                "gap": (row.get("context") or {}).get("gap") if row["status"] == kinds.TYPED else None,
            }
        return {
            "version": DAY_KINDS_VERSION, "made_at": utc(self._clock()), "asset": typed[0][0], "window": windows[0].name,
            "thresholds": self._typing_digest(settings), "days": days,
        }

    # ── the backtests ──

    async def _strategies(self) -> list[dict]:
        """
        The day map's configurations: every one but the runs made again without the day's caps, which say what a
        run's entries were worth and are nothing to choose for a day: without a target, they outrank the others.
        """
        return [candidate for candidate in await self._candidates() if not candidate["decomposes"]]

    async def _candidates(self) -> list[dict]:
        """Each configuration that can be a row: its newest finished run of one combination made by itself."""
        if self._configurations is None or self._backtests is None:
            return []
        now = self._clock()
        if self._listing is not None and now - self._listing[0] <= LISTING_SECONDS:
            return self._listing[1]
        listed = await run_in_threadpool(self._configurations)
        found = []
        for item in listed.get("items") or []:
            latest = item.get("latest") or {}
            if item.get("kind") != "run" or latest.get("kind") != "run" or latest.get("paper") \
                    or any(latest.get(key) for key in BASE_KEYS):
                continue
            asset = (latest.get("chart") or {}).get("asset") or {}
            found.append({
                "id": item["id"], "name": item.get("name") or item["id"], "run": latest["id"],
                "from": latest.get("from"), "to": latest.get("to"), "stale": bool(latest.get("stale")),
                # What its results rest on: turbos made up from the index, the index's history its script read.
                "modelled": latest.get("turbos") == MODELLED,
                "chart": ref_of(asset["provider"], asset["key"]) if asset.get("provider") and asset.get("key") else None,
                # The experiment of the journal its run was asked for (Claude's and the agent's runs have one).
                "experiment": latest.get("experiment"),
                # The run it was made again from without the day's caps (backtest_derive kind caps_off).
                "decomposes": latest.get("decomposes"),
                "nightly": bool((item.get("nightly") or {}).get("on")), "indice": item.get("indice"),
                "total_percent": (latest.get("headline") or {}).get("total_percent"),
                "distinct": item.get("distinct") or [],
                # The runs the day map reads its sessions from; the page's rows are its newest run alone.
                "runs": runs_by_day(latest, item.get("runs") or []),
            })

        def avoiding() -> None:
            # A run that kept its entries away from releases made none around them: its row says so.
            for candidate in found:
                try:
                    candidate["avoids_releases"] = bool(self._backtests.settings_of(candidate["run"]).get("news_window"))
                except Exception:
                    candidate["avoids_releases"] = None

        await run_in_threadpool(avoiding)
        self._listing = (now, found)
        return found

    @staticmethod
    def _picked(candidates: list[dict], asked: list[str] | None) -> list[dict]:
        """The configurations of the page: those asked for, else those made again each evening, else the newest."""
        if asked:
            by_id = {candidate["id"]: candidate for candidate in candidates}
            return [by_id[name] for name in dict.fromkeys(asked) if name in by_id][:MOST_PICKED]
        nightly = [candidate for candidate in candidates if candidate["nightly"]]
        return (nightly or candidates[:DEFAULT_PICKED])[:MOST_PICKED]

    def _spans(self, first: date, last: date, windows: list[kinds.Window], trading_zone: str) -> dict[str, dict]:
        """Each session's windows as moments, and the run's day it is tested by (the trading timezone's)."""
        zone, spans, day = ZoneInfo(trading_zone), {}, first
        while day <= last:
            if kinds.is_session(day):
                _, early, _ = self._us_day(day)
                found = {window.name: span for window in windows if (span := kinds.bounds(window, day, early))}
                if found:
                    opening = min(span[0] for span in found.values())
                    spans[day.isoformat()] = {
                        "run_day": datetime.fromtimestamp(opening, zone).date().isoformat(), "windows": found,
                    }
            day += timedelta(days=1)
        return spans

    async def _run_results(self, candidate: dict, windows: list[kinds.Window], digest: str, trading_zone: str) -> dict | None:
        """A run's result in each window of each session of its days; None when its files cannot be read."""
        key = (candidate["run"], digest, trading_zone)
        if key in self._results:
            return self._results[key]
        first, last = _day(candidate.get("from")), _day(candidate.get("to"))
        found = None
        if first and last:
            try:
                days = await run_in_threadpool(self._backtests.days, candidate["run"])
                trades = await run_in_threadpool(self._backtests.trades, candidate["run"])
                cap = day_risk.cap_of(await run_in_threadpool(self._backtests.settings_of, candidate["run"]))
                spans = self._spans(first - timedelta(days=1), last + timedelta(days=1), windows, trading_zone)
                found = outcomes.session_results(days, trades, spans, first_looks.MINUTES, cap=cap)
            except (NotPossible, UnknownRun):
                found = None
        self._keep_results(key, found)
        return found

    async def _joined_results(self, candidate: dict, windows: list[kinds.Window], digest: str,
                              trading_zone: str) -> dict | None:
        """
        A configuration's result in each session by the newest of its runs that tested it, each session naming that
        run (``of``); None when none of them can be read.
        """
        sessions: dict[str, dict] = {}
        for run in candidate["runs"]:
            results = await self._run_results(run, windows, digest, trading_zone)
            for day, session in ((results or {}).get("sessions") or {}).items():
                held = sessions.get(day)
                if held is None or (held["status"] != outcomes.TESTED and session["status"] == outcomes.TESTED):
                    sessions[day] = {**session, "of": {key: run[key] for key in ("run", "stale", "experiment")}}
        return {"sessions": sessions} if sessions else None

    async def _rule_rows(self) -> list[dict]:
        """A real and a paper row for each rule that is live, from the moment it went live."""
        if self._rules is None or self._backtests is None:
            return []
        try:
            rules = await run_in_threadpool(self._rules)
        except Exception as e:
            logger.warning(f"Market days: the signal rules could not be read, their rows left out: {e}")
            return []
        paper = await self._paper_days()
        found = []
        for rule in rules or []:
            since = _seconds(rule.get("mode_changed_at"))
            if rule.get("mode") != LIVE or since is None:
                continue
            days = paper.get(rule["id"]) or []
            for kind in (REAL, PAPER):
                if kind == REAL and self._positions is None:
                    continue
                found.append({
                    "id": f"{kind}-{rule['id']}", "kind": kind, "rule": rule["id"],
                    "name": f"{rule.get('name') or rule['id']}, {RULE_ROWS[kind]}", "run": None,
                    "from": kinds.utc_iso(since), "to": None, "since": since,
                    "stale": kind == PAPER and any(day.get("stale") for day in days),
                    "nightly": False, "indice": rule.get("indice"), "total_percent": None, "distinct": [],
                })
        return found

    async def _paper_days(self) -> dict[str, list[dict]]:
        """Each rule's days on paper, as the Paper trading page lists them; read again each minute."""
        now = self._clock()
        if self._paper is None or now - self._paper[0] > LISTING_SECONDS:
            try:
                listed = await run_in_threadpool(lambda: self._backtests.paper(with_reports=False))
                found = {rule: entry.get("days") or [] for rule, entry in (listed.get("rules") or {}).items()}
            except Exception as e:
                logger.warning(f"Market days: the days on paper could not be read, done without: {e}")
                found = {}
            self._paper = (now, found)
        return self._paper[1]

    def _lived(self, row: dict, windows: list[kinds.Window], trading_zone: str, now: float) -> dict[str, dict]:
        """The sessions a live rule's row can have a result on: their windows that began once it was live and are over."""
        zone, since = windows[0].timezone, row["since"]
        spans = self._spans(kinds.session_of(since, zone) - timedelta(days=1), kinds.session_of(now, zone), windows, trading_zone)
        lived = {}
        for day, described in spans.items():
            whole = {name: span for name, span in described["windows"].items() if span[0] >= since and span[1] <= now}
            if whole:
                lived[day] = {"run_day": described["run_day"], "windows": whole}
        return lived

    async def _real_results(self, row: dict, windows: list[kinds.Window], digest: str, trading_zone: str) -> dict | None:
        """A live rule's real trades in each window of each session since it went live; None with the database away."""
        now = self._clock()
        key = (row["id"], row["since"], digest, trading_zone)
        known = self._real.get(key)
        if known is not None and now - known[0] <= REAL_SECONDS:
            return known[1]
        lived = self._lived(row, windows, trading_zone, now)
        found: dict | None = {"sessions": {}, "outside": 0}
        if lived:
            moments = [moment for described in lived.values() for span in described["windows"].values() for moment in span]
            try:
                positions = await self._positions(
                    [row["rule"]], datetime.fromtimestamp(min(moments), timezone.utc), datetime.fromtimestamp(max(moments), timezone.utc))
            except DatabaseUnavailable:
                positions = None
            if positions is None:
                found = None
            else:
                trades, waiting = [], []
                for position in positions:
                    opened = _seconds(position.get("execution_time_open"))
                    result = position.get("position_total_performance_percent")
                    if opened is None:
                        continue
                    if position.get("position_status") != "Closed" or result is None:
                        waiting.append(opened)
                        continue
                    closed = _seconds(position.get("execution_time_close"))
                    trades.append({
                        "id": position.get("position_id"), "performance_percent": result,
                        "min_performance_percent": position.get("position_min_performance_percent"),
                        "profit_loss": position.get("position_profit_loss"),
                        "entry": {"filled_at": kinds.utc_iso(opened)},
                        "exit": {"filled_at": kinds.utc_iso(closed) if closed is not None else None},
                    })
                days = [{"day": run_day, "status": outcomes.TESTED} for run_day in {described["run_day"] for described in lived.values()}]
                found = outcomes.session_results(days, trades, lived, first_looks.MINUTES)
                # A position still open: the windows it was bought in have no result yet.
                for day, described in lived.items():
                    for name, (start, end) in described["windows"].items():
                        if any(start <= opened < end for opened in waiting):
                            found["sessions"].get(day, {}).get("windows", {}).pop(name, None)
        self._remember(self._real, key, (now, found))
        return found

    async def _paper_results(self, row: dict, windows: list[kinds.Window], digest: str, trading_zone: str) -> dict | None:
        """A live rule's days on paper since it went live, each a one-day run read as any run is."""
        listed = sorted((await self._paper_days()).get(row["rule"]) or [], key=lambda day: str(day.get("day")))
        key = (row["id"], row["since"], tuple((day.get("day"), day.get("run_id"), day.get("state")) for day in listed),
               digest, trading_zone, int(self._clock() // LISTING_SECONDS))
        if key in self._results:
            return self._results[key]
        lived = self._lived(row, windows, trading_zone, self._clock())
        wanted = {described["run_day"] for described in lived.values()}

        def read() -> tuple[list[dict], list[dict]]:
            days, trades = [], []
            for day in listed:
                if day.get("day") not in wanted:
                    continue
                if day.get("state") == PAPER_NO_ENTRY:
                    days.append({"day": day["day"], "status": outcomes.TESTED})
                    continue
                if not day.get("run_id"):
                    continue
                try:
                    days.extend(self._backtests.days(day["run_id"]))
                    trades.extend(self._backtests.trades(day["run_id"]))
                except (NotPossible, UnknownRun):
                    continue
            return days, trades

        days, trades = await run_in_threadpool(read)
        found = outcomes.session_results(days, trades, lived, first_looks.MINUTES)
        self._keep_results(key, found)
        return found

    async def _results_of(self, row: dict, windows: list[kinds.Window], digest: str, trading_zone: str,
                          mapped: bool = False) -> dict | None:
        """
        A row's result in each window of each session: a configuration's newest run (``mapped``: each session by the
        newest of its runs that tested it), or a live rule's own.
        """
        if row.get("kind") == REAL:
            return await self._real_results(row, windows, digest, trading_zone)
        if row.get("kind") == PAPER:
            return await self._paper_results(row, windows, digest, trading_zone)
        if mapped:
            return await self._joined_results(row, windows, digest, trading_zone)
        return await self._run_results(row, windows, digest, trading_zone)

    @staticmethod
    def _described_rule(row: dict) -> dict:
        return {key: value for key, value in row.items() if key != "since"}

    def _lockbox(self) -> dict | None:
        journal = getattr(self._backtests, "journal", None)
        try:
            return journal.lockbox() if journal is not None else None
        except Exception:
            return None

    @staticmethod
    def _locked(box: dict | None, day: str) -> bool:
        return bool(box and box.get("from") and day >= box["from"].isoformat()
                    and (box.get("to") is None or day <= box["to"].isoformat()))

    @staticmethod
    def _result_of(results: dict | None, day: str, window: str) -> dict | None:
        session = ((results or {}).get("sessions") or {}).get(day)
        if session is None or session.get("status") != outcomes.TESTED:
            return None
        found = session["windows"].get(window)
        return None if found is None else {**found, "partial": session["partial"], **(session.get("of") or {})}

    @staticmethod
    def _label(row: dict, by: str) -> str | None:
        if row.get("type") is None:
            return None
        if by == BY_SHAPE:
            return row["type"]["shape"]
        if by == BY_SIZE:
            return row["type"]["size"]
        if by == BY_GAP:
            return (row.get("context") or {}).get("gap")
        size = (row.get("before") or {}).get("size")
        return f"after_{size}" if size else None

    def _releases(self, day: str) -> list[dict]:
        calendar = self._both_calendars()[1]
        if calendar is None:
            return []
        return [{"event": event.event, "time_new_york": event.time_new_york, "at": kinds.utc_iso(event.moment())}
                for event in calendar.on(date.fromisoformat(day))]

    @staticmethod
    def _release_kinds(asked: list[str] | None) -> tuple[str, ...]:
        """The kinds of release a session is with or without: those asked among the calendar's, else the four majors."""
        if not asked:
            return tuple(macro_calendar.DEFAULT_EVENTS)
        unknown = [kind for kind in asked if kind not in macro_calendar.MACRO_EVENTS]
        if unknown:
            raise InvalidRequest(f"Releases are among {', '.join(macro_calendar.MACRO_EVENTS)}")
        return tuple(kind for kind in macro_calendar.MACRO_EVENTS if kind in asked)

    def _release_of(self, day: str, chosen: tuple[str, ...], span: tuple[float, float] | None) -> dict:
        """
        A session against the releases chosen: with one, known to be without (every kind chosen is kept in the
        calendar on that day), or not known (``release`` None); the first of them it had (``kind``, "no_release"
        when without); and where each release of its day fell against the window (``places``).
        """
        calendar = self._both_calendars()[1]
        found = {"release": None, "kind": None, "places": {}}
        if calendar is None:
            return found
        on = date.fromisoformat(day)
        events = calendar.on(on)
        for event in events:
            moment = event.moment()
            found["places"][event.event] = None if span is None else BEFORE_WINDOW if moment < span[0] \
                else AFTER_WINDOW if moment >= span[1] else INSIDE_WINDOW
        had = [kind for kind in chosen if any(event.event == kind for event in events)]
        since, until = calendar.since or {}, calendar.until or {}
        known = all(kind in since and kind in until and since[kind] <= on <= until[kind] for kind in chosen)
        if had:
            found.update(release=WITH, kind=had[0])
        elif known:
            found.update(release=WITHOUT, kind=NO_RELEASE)
        return found

    @staticmethod
    def _columns(by: str, chosen: tuple[str, ...]) -> list[str]:
        return [NO_RELEASE, *chosen] if by == BY_RELEASE_KIND else list(VIEWS[by])

    @staticmethod
    def _look_label(look: dict | None, by: str) -> str | None:
        found = (look or {}).get("size" if by == BY_EARLY_SIZE else "shape")
        return f"looked_{found}" if found else None

    @staticmethod
    def _look_said(looks: dict, day: str) -> dict | None:
        """A session's latest look in short: after how many minutes, and what it looked like."""
        for minutes in sorted(looks, reverse=True):
            look = looks[minutes].get(day)
            if look:
                return {"minutes": minutes, "shape": look["shape"], "size": look["size"], "direction": look["direction"]}
        return None

    async def _matrix(self, rows: list[dict], labels: dict, columns: list[str], minimum: int, seed: str) -> dict:
        key = hashlib.sha256(json.dumps([rows, labels, columns, minimum, seed], sort_keys=True).encode()).hexdigest()
        known = self._matrices.get(key)
        if known is None:
            known = await asyncio.to_thread(outcomes.matrix, rows, labels, columns, minimum=minimum, seed=seed)
            self._remember(self._matrices, key, known)
        return known

    async def _assets(self, config: dict) -> list[dict]:
        found = []
        for asset in self.tracked(config):
            ref = ref_of(asset["provider"], asset["key"])
            described = await self._reader.described(asset)
            days = sorted(self._sessions_of(asset))
            found.append({
                "ref": ref, "provider": asset["provider"], "key": asset["key"],
                "description": (described or {}).get("description") or ref, "bars": described is not None,
                "sessions": len(days), "first": days[0] if days else None, "last": days[-1] if days else None,
                "pending": self._pending.get(ref, 0),
            })
        return found

    async def overview(self, *, first: date | None = None, last: date | None = None, asset: str | None = None,
                       window: str | None = None, by: str = BY_SHAPE, configurations: list[str] | None = None,
                       shapes: list[str] | None = None, sizes: list[str] | None = None, real: bool = True,
                       releases: str = ALL_SESSIONS, release_kinds: list[str] | None = None) -> dict:
        """
        The sessions of a period with their type, each picked configuration's result on them, and the
        configurations against the kinds of day (``by``: shape, size, gap, the session before; what the session
        looked like after its first hour, by size or shape, counting only the trades bought after it; with or
        without a release, or by the release). ``shapes``, ``sizes`` and ``releases`` (all, with, without, for
        ``release_kinds``) keep only those sessions in the matrix, as the page filters them. ``real``: with each
        live rule's real trades and days on paper as rows of their own, before the others.
        """
        if by not in VIEWS:
            raise InvalidRequest(f"by is one of {', '.join(VIEWS)}")
        if releases not in RELEASE_FILTERS:
            raise InvalidRequest(f"releases is one of {', '.join(RELEASE_FILTERS)}")
        chosen_kinds = self._release_kinds(release_kinds)
        config = self._config()
        settings = self._read_settings(config)
        found_asset = self._asset(config, asset)
        windows = settings["windows"]
        chosen = next((entry for entry in windows if entry.name == window), windows[0])
        rows = await self._rows(config, settings, found_asset, chosen.name)
        if first is not None and last is not None and last < first:
            raise InvalidRequest("The period ends before it starts")
        within = [row for row in rows if (first is None or row["day"] >= first.isoformat())
                  and (last is None or row["day"] <= last.isoformat())]
        candidates = await self._candidates()
        picked = self._picked(candidates, configurations)
        # The live rules' rows are always named: the page's switch needs to know there are some.
        live_rules = await self._rule_rows()
        of_rules = live_rules if real else []
        listed = of_rules + picked
        digest, trading_zone = kinds.windows_digest(windows), trading_timezone(config)
        results = {candidate["id"]: await self._results_of(candidate, windows, digest, trading_zone) for candidate in listed}
        box = self._lockbox()
        looks = (await self._analysis(config, settings, found_asset, chosen.name))["looks"]
        sessions, labels, per_configuration = [], {}, {candidate["id"]: {} for candidate in listed}
        for row in within:
            day, features, context, kind = row["day"], row.get("features") or {}, row.get("context") or {}, row.get("type") or {}
            locked = self._locked(box, day)
            of_day, later = {}, {}
            if not locked:
                for candidate in listed:
                    result = self._result_of(results[candidate["id"]], day, chosen.name)
                    if result is not None:
                        of_day[candidate["id"]] = {key: result[key] for key in ("percent", "trades", "wins", "partial")}
                        later[candidate["id"]] = (result.get("after") or {}).get(str(EARLY_CUT))
            released = self._release_of(day, chosen_kinds, kinds.bounds(chosen, date.fromisoformat(day), self._us_day(date.fromisoformat(day))[1]))
            shown = (not shapes or kind.get("shape") in shapes) and (not sizes or kind.get("size") in sizes) \
                and (releases == ALL_SESSIONS or released["release"] == releases)
            label = self._look_label(looks[EARLY_CUT].get(day), by) if by in EARLY_VIEWS \
                else (None if released["release"] is None else f"{released['release']}_release") if by == BY_RELEASE \
                else released["kind"] if by == BY_RELEASE_KIND else self._label(row, by)
            if row["status"] == kinds.TYPED and shown and row["us"] != kinds.US_CLOSED:
                labels[day] = label
                for name, result in of_day.items():
                    # A look at the first hour is set against what was bought after it alone.
                    counted = later[name] if by in EARLY_VIEWS else result
                    if counted is not None:
                        per_configuration[name][day] = counted["percent"]
            sessions.append({
                "day": day, "weekday": row["weekday"], "us": row["us"], "us_name": row.get("us_name"),
                "status": row["status"], "shape": kind.get("shape"), "direction": kind.get("direction"),
                "size": kind.get("size"), "gap": context.get("gap"), "before": (row.get("before") or {}).get("size"),
                "label": label if row["status"] == kinds.TYPED else None, "matches": row["status"] == kinds.TYPED and shown,
                "borrowed": bool(context.get("borrowed")), "lockbox": locked,
                "range_percent": features.get("range_percent"), "relative_range": context.get("relative_range"),
                "change_percent": features.get("change_percent"),
                "releases": [release["event"] for release in self._releases(day)],
                # With one of the kinds chosen, known to be without, or not known (None); where each fell.
                "release": released["release"], "release_places": released["places"],
                # What it looked like after its first minutes: all that is known of a session still under way.
                "look": self._look_said(looks, day),
                "results": of_day,
                # Among the picked configurations alone: a rule's real and paper rows are one strategy read twice.
                "best": outcomes.best_of([{"configuration": candidate["id"], **of_day[candidate["id"]]}
                                          for candidate in picked if candidate["id"] in of_day]),
            })
        columns = self._columns(by, chosen_kinds)
        table = await self._matrix(
            [{"configuration": candidate["id"], "name": candidate["name"], "results": per_configuration[candidate["id"]]}
             for candidate in listed],
            labels, columns, settings["minimum_days"],
            f"{ref_of(found_asset['provider'], found_asset['key'])}:{chosen.name}:{by}"
            + (f":{','.join(chosen_kinds)}" if by == BY_RELEASE_KIND else ""),
        )
        return {
            "asset": ref_of(found_asset["provider"], found_asset["key"]), "assets": await self._assets(config),
            "window": chosen.name, "windows": [entry.to_dict() for entry in windows],
            "by": by, "views": list(VIEWS), "early_cut": EARLY_CUT,
            "releases": releases, "release_kinds": list(chosen_kinds), "release_kinds_known": list(macro_calendar.MACRO_EVENTS),
            "market_timezone": windows[0].timezone, "trading_timezone": trading_zone,
            "from": within[0]["day"] if within else None, "to": within[-1]["day"] if within else None,
            "first": rows[0]["day"] if rows else None, "last": rows[-1]["day"] if rows else None,
            "sessions": sessions,
            "configurations": [{key: value for key, value in candidate.items() if key not in MAPPED_KEYS}
                               for candidate in candidates],
            "picked": [candidate["id"] for candidate in picked],
            "rules": [self._described_rule(row) for row in live_rules], "real": real,
            "outside": {candidate["id"]: (results[candidate["id"]] or {}).get("outside", 0) for candidate in listed},
            "matrix": table,
            "frequencies": kinds.frequencies(within),
            "settings": {
                "revision": settings["revision"], "changed_at": settings["changed_at"],
                "minimum_days": settings["minimum_days"], "custom_windows": settings["custom_windows"],
                "thresholds_changed": sorted(settings["overrides"]),
            },
            "lockbox": None if box is None else {"from": box["from"].isoformat(), "to": box["to"].isoformat() if box.get("to") else None},
            "backtests": self._backtests is not None and self._configurations is not None,
        }

    async def day(self, day: date, *, asset: str | None = None, configurations: list[str] | None = None,
                  every: bool = False, real: bool = True, mapped: bool = False) -> dict:
        """
        A session whole: each window's figures, what the sessions before add, its type and why, its minute bars
        with the average price, the releases scheduled, and how the backtests did on it (``every``: every
        configuration that tested it, not the picked ones alone; ``mapped``: every one of the day map's
        (``_strategies``), by the newest of its runs that tested it; ``real``: with each live rule's real trades and
        day on paper).
        """
        config = self._config()
        settings = self._read_settings(config)
        found_asset = self._asset(config, asset)
        windows, name = settings["windows"], day.isoformat()
        described, order = {}, []
        for window in windows:
            rows = await self._rows(config, settings, found_asset, window.name)
            order = order or [row["day"] for row in rows]
            row = next((row for row in rows if row["day"] == name), None)
            if row is not None:
                described[window.name] = {
                    "label": window.label, "status": row["status"], "features": row["features"],
                    "context": row["context"], "type": row["type"], "before": row["before"],
                }
        if not described:
            raise NoSuchSession(name)
        any_row = next(row for row in await self._rows(config, settings, found_asset, windows[0].name) if row["day"] == name)
        start, end, _ = self._span(day, windows)
        bars = await self._reader.minutes(found_asset, start, min(end, self._clock()))
        us, early, us_name = self._us_day(day)
        spans = {window.name: span for window in windows if (span := kinds.bounds(window, day, early))}
        digest, trading_zone = kinds.windows_digest(windows), trading_timezone(config)
        box = self._lockbox()
        locked = self._locked(box, name)
        candidates = await (self._strategies() if mapped else self._candidates())
        picked = candidates if every or mapped else self._picked(candidates, configurations)
        of_rules = await self._rule_rows() if real else []
        ranking, untested = {window.name: [] for window in windows}, []
        run_day = self._spans(day, day, windows, trading_zone).get(name, {}).get("run_day")
        if not locked:
            paper = await self._paper_days() if of_rules else {}
            for candidate in of_rules + picked:
                results = await self._results_of(candidate, windows, digest, trading_zone, mapped)
                session = ((results or {}).get("sessions") or {}).get(name)
                if session is None or session.get("status") != outcomes.TESTED:
                    # A live rule's row says nothing of a session it has no result on: before it was live, or not over.
                    if not candidate.get("kind"):
                        untested.append({"configuration": candidate["id"], "name": candidate["name"], "run": candidate["run"],
                                         "status": (session or {}).get("status")})
                    continue
                of = session.get("of") or candidate
                run, stale, about = of["run"], of["stale"], {}
                if candidate.get("kind"):
                    about = {"kind": candidate["kind"], "rule": candidate["rule"]}
                    on_paper = next((each for each in paper.get(candidate["rule"]) or [] if each.get("day") == run_day), {})
                    run = on_paper.get("run_id") if candidate["kind"] == PAPER else None
                    stale = candidate["kind"] == PAPER and bool(on_paper.get("stale"))
                for window in windows:
                    result = session["windows"].get(window.name)
                    if result is not None:
                        ranking[window.name].append({
                            "configuration": candidate["id"], "name": candidate["name"], "run": run,
                            "run_day": run_day, **about,
                            "stale": stale, "partial": session["partial"],
                            "modelled": bool(candidate.get("modelled")), "chart": candidate.get("chart"),
                            "experiment": of.get("experiment"),
                            **{key: value for key, value in result.items() if key != "trade_ids"},
                        })
        place = order.index(name) if name in order else -1
        return {
            "day": name, "weekday": any_row["weekday"], "asset": ref_of(found_asset["provider"], found_asset["key"]),
            "us": us, "us_name": us_name, "previous": any_row.get("previous"),
            "market_timezone": windows[0].timezone, "trading_timezone": trading_zone,
            "windows": [
                {"name": window.name, **described[window.name],
                 "start": kinds.utc_iso(spans[window.name][0]) if window.name in spans else None,
                 "end": kinds.utc_iso(spans[window.name][1]) if window.name in spans else None,
                 "average": [[t, round(price, 4)] for t, price in kinds.average_line(bars, *spans[window.name])]
                 if window.name in spans else []}
                for window in windows if window.name in described
            ],
            "us_open": kinds.utc_iso(kinds.us_open(day)),
            "bars": [[t, round(o, 4), round(h, 4), round(low, 4), round(c, 4)] for t, o, h, low, c, _ in bars],
            "releases": self._releases(name),
            "lockbox": locked,
            "ranking": {window: outcomes.ranking(found) for window, found in ranking.items()},
            "untested": untested, "every": every, "real": real,
            "earlier": order[place - 1] if place > 0 else None,
            "later": order[place + 1] if 0 <= place < len(order) - 1 else None,
            "thresholds": settings["thresholds"],
        }

    async def alike(self, day: date, *, asset: str | None = None, window: str | None = None,
                    configurations: list[str] | None = None, real: bool = True, mapped: bool = False) -> dict:
        """
        What a session looked like after its first 30 and 60 minutes with how the sessions that looked so ended,
        and the sessions that look like it: as a whole, and by how it started (its gap, the session before, its
        first hour), each with its type and the listed rows' results on it (``mapped``: every one of the day map's,
        with what the whole day risked). Through one window; read from the reference (the other index's sessions
        before this one's first, said borrowed).
        """
        config = self._config()
        settings = self._read_settings(config)
        found_asset = self._asset(config, asset)
        windows, name = settings["windows"], day.isoformat()
        chosen = next((entry for entry in windows if entry.name == window), windows[0])
        analysis = await self._analysis(config, settings, found_asset, chosen.name)
        by_day = analysis["by_day"]
        own = by_day.get(name)
        if own is None or own.get("borrowed"):
            raise NoSuchSession(name)
        seen = first_looks.early_of(analysis["pairs"], name, analysis["skills"])
        candidates = await (self._strategies() if mapped else self._candidates())
        listed = (await self._rule_rows() if real else []) + (candidates if mapped else self._picked(candidates, configurations))
        kept = ("percent", "trades", "wins", *(("lowest", "drawdown") if mapped else ()))
        digest, trading_zone = kinds.windows_digest(windows), trading_timezone(config)
        results = {candidate["id"]: await self._results_of(candidate, windows, digest, trading_zone, mapped)
                   for candidate in listed}
        box = self._lockbox()

        def described(twin: dict, minutes: int | None) -> dict:
            other = by_day[twin["day"]]
            kind = other.get("type") or {}
            locked, of_day = self._locked(box, twin["day"]), {}
            if not locked:
                for candidate in listed:
                    result = self._result_of(results[candidate["id"]], twin["day"], chosen.name)
                    # By how it started: only what was bought after the minutes the sessions are compared on.
                    counted = result if result is None or minutes is None else (result.get("after") or {}).get(str(minutes))
                    if counted is not None:
                        of_day[candidate["id"]] = {
                            **{key: counted[key] for key in kept if key in counted},
                            **({"run": result["run"], "experiment": result["experiment"]} if mapped else {}),
                        }
            return {
                **twin, "weekday": other["weekday"], "shape": kind.get("shape"), "direction": kind.get("direction"),
                "size": kind.get("size"), "borrowed": bool(other.get("borrowed")),
                # A session read on the other index's prices is opened on that index.
                "asset": other.get("asset") if other.get("borrowed") else None, "lockbox": locked, "results": of_day,
            }

        # By how it started, sessions are compared on the latest minutes this one has a look at.
        cut = max((look["minutes"] for look in seen), default=None)
        ways = {}
        for way in twin_days.WAYS:
            minutes = None if way == twin_days.WHOLE else cut
            found = {"way": way, "minutes": minutes, "known": False, "twins": [], "compared": 0, "nearest": None,
                     "enough": False, "means": {}}
            ways[way] = found
            if (way == twin_days.WHOLE and not own.get("type")) or (way == twin_days.START and cut is None):
                continue
            ready, figures = await self._ready(config, settings, found_asset, chosen.name, analysis, way, minutes)
            if not figures.get(name):
                continue
            near = twin_days.nearest(ready, name, figures=None if name in ready["scored"] else figures[name])
            found.update(
                known=True, compared=near["compared"], enough=near["enough"],
                twins=[described(twin, minutes) for twin in near["twins"]],
                nearest=described(near["nearest"], minutes) if near["nearest"] else None,
            )
            for candidate in listed:
                values = [twin["results"][candidate["id"]]["percent"] for twin in found["twins"] if candidate["id"] in twin["results"]]
                # Five sessions chosen for looking alike are an illustration: a mean of all five, never a test.
                found["means"][candidate["id"]] = {
                    "n": len(values), "mean": round(fmean(values), 3) if len(values) >= twin_days.TWINS else None,
                }
        return {
            "day": name, "asset": ref_of(found_asset["provider"], found_asset["key"]), "window": chosen.name,
            "status": own["status"], "lockbox": self._locked(box, name),
            "reference": {"sessions": analysis["sessions"], "borrowed": analysis["borrowed"], "first": analysis["first"]},
            "early": seen, "twins": ways, "most": twin_days.TWINS,
            "rows": [{"id": candidate["id"], "name": candidate["name"], "run": candidate.get("run"),
                      "experiment": candidate.get("experiment"), "modelled": bool(candidate.get("modelled")),
                      "chart": candidate.get("chart"), **({"kind": candidate["kind"], "rule": candidate["rule"]}
                                                          if candidate.get("kind") else {})}
                     for candidate in listed],
        }

    # ── the day map: every configuration by kind of day, the days alike, the notes ──

    async def by_kind(self, *, shape: str | None = None, size: str | None = None, gap: str | None = None,
                      before: str | None = None, first: date | None = None, last: date | None = None,
                      asset: str | None = None, window: str | None = None) -> dict:
        """
        Every configuration on the sessions of one kind of day (a ``shape``, a ``size``, a ``gap``, the size of the
        session ``before``, any of them together), each session by the newest of its runs that tested it (``run``
        the newest of them, ``other_runs`` the others): how many sessions it tested, their mean and median, how many
        went up, its best and worst, what they risked; and whether choosing by that kind holds on later sessions
        (``kind_table``). Lock-box sessions are counted, never read.
        """
        wanted = {"shape": shape, "size": size, "gap": gap, "before": before}
        known = {"shape": kinds.SHAPES, "size": kinds.SIZES, "gap": kinds.GAPS, "before": kinds.SIZES}
        if not any(wanted.values()):
            raise InvalidRequest("Name the kind of day: a shape, a size, a gap, or the size of the session before")
        for name, value in wanted.items():
            if value is not None and value not in known[name]:
                raise InvalidRequest(f"{name} is one of {', '.join(known[name])}")
        if first is not None and last is not None and last < first:
            raise InvalidRequest("The period ends before it starts")
        config = self._config()
        settings = self._read_settings(config)
        found_asset = self._asset(config, asset)
        windows = settings["windows"]
        chosen = next((entry for entry in windows if entry.name == window), windows[0])
        rows = await self._rows(config, settings, found_asset, chosen.name)

        def of_kind(row: dict) -> bool:
            kind, context = row.get("type") or {}, row.get("context") or {}
            said = {"shape": kind.get("shape"), "size": kind.get("size"), "gap": context.get("gap"),
                    "before": (row.get("before") or {}).get("size")}
            return all(value is None or said[name] == value for name, value in wanted.items())

        sessions = [row["day"] for row in rows
                    if row["status"] == kinds.TYPED and row["us"] != kinds.US_CLOSED and of_kind(row)
                    and (first is None or row["day"] >= first.isoformat()) and (last is None or row["day"] <= last.isoformat())]
        box = self._lockbox()
        days = [day for day in sessions if not self._locked(box, day)]
        digest, trading_zone = kinds.windows_digest(windows), trading_timezone(config)
        listed = []
        for candidate in await self._strategies():
            results = await self._results_of(candidate, windows, digest, trading_zone, mapped=True)
            found = {day: result for day in days if (result := self._result_of(results, day, chosen.name)) is not None}
            if found:
                by_run = {result["run"]: result for result in found.values()}
                runs = sorted(by_run, reverse=True)
                listed.append({"configuration": candidate["id"], "name": candidate["name"], "run": runs[0],
                               "other_runs": runs[1:], "stale": any(result["stale"] for result in by_run.values()),
                               "modelled": candidate["modelled"], "chart": candidate["chart"],
                               "experiment": by_run[runs[0]]["experiment"], "results": found})
        table = outcomes.kind_table(listed, days, settings["minimum_days"])
        return {
            "asset": ref_of(found_asset["provider"], found_asset["key"]), "window": chosen.name,
            "kind": {name: value for name, value in wanted.items() if value is not None},
            "period": {"from": first.isoformat() if first else None, "to": last.isoformat() if last else None},
            # Every session of the kind; those of the lock box among them are counted, never read.
            "sessions": len(sessions), "lockbox": len(sessions) - len(days),
            "first": days[0] if days else None, "last": days[-1] if days else None,
            "rows": table["rows"], "check": table["check"],
        }

    async def similar(self, day: date, *, asset: str | None = None, window: str | None = None) -> dict:
        """
        The sessions that look like ``day`` (``alike``'s twins, as a whole and by how it started), each with every
        configuration's result on it, its best and its worst, and the notes kept on it. By how it started, a result
        is of what was bought after the minutes compared: a configuration that bought nothing by then says nothing,
        and ``bought_after`` how many did, beside how many tested the session (``tested_by``).
        """
        found = await self.alike(day, asset=asset, window=window, real=False, mapped=True)
        names = {row["id"]: {key: row.get(key) for key in ("name", "run", "experiment", "modelled", "chart")}
                 for row in found["rows"]}
        twins = [twin for way in found["twins"].values() for twin in [*way["twins"], *([way["nearest"]] if way.get("nearest") else [])]]
        notes = await run_in_threadpool(self.notes.of_days, [found["day"], *(twin["day"] for twin in twins)])
        for name, way in found["twins"].items():
            for twin in [*way["twins"], *([way["nearest"]] if way.get("nearest") else [])]:
                ranked = outcomes.ranking([{"configuration": key, **names.get(key, {}), **result}
                                           for key, result in twin["results"].items()
                                           if name != twin_days.START or result["trades"]])
                twin["tested_by"] = len(twin["results"])
                twin["bought_after"] = len(ranked) if name == twin_days.START and twin["results"] else None
                twin["best"] = ranked[0] if ranked else None
                twin["worst"] = ranked[-1] if len(ranked) > 1 else None
                twin["notes"] = notes.get(twin["day"], [])
        found["notes"] = notes.get(found["day"], [])
        return found

    async def day_notes(self, *, first: date | None = None, last: date | None = None, days: list[str] | None = None,
                        cause: str | None = None, offset: int = 0, limit: int = 100) -> dict:
        return await run_in_threadpool(lambda: self.notes.read(first=first, last=last, days=days, cause=cause,
                                                               offset=offset, limit=limit))

    async def add_note(self, *, by: str, day: date, window: str = "day", causes: list[str], text: str,
                       runs: list[str] | None = None, experiment: str | None = None, task: str | None = None,
                       asset: str | None = None) -> dict:
        """A note on a session of the index: a window it has, never a day of the lock box."""
        config = self._config()
        settings = self._read_settings(config)
        found_asset = self._asset(config, asset)
        names = [entry.name for entry in settings["windows"]]
        if window not in names:
            raise InvalidRequest(f"window is one of {', '.join(names)}")
        rows = await self._rows(config, settings, found_asset, names[0])
        if day.isoformat() not in {row["day"] for row in rows}:
            raise NoSuchSession(day.isoformat())
        if self._locked(self._lockbox(), day.isoformat()):
            raise NotPossible("A day of the lock box is never noted: its results are kept for a candidate's last check")
        return await run_in_threadpool(lambda: self.notes.add(by=by, day=day, window=window, causes=causes, text=text,
                                                              runs=runs, experiment=experiment, task=task))

    async def today(self, asset: str | None = None) -> dict:
        """
        The session of now, a window at a time: not started, under way with what it looks like so far (and how
        the sessions that looked so ended), or over with its type. ``current`` names the window to say first: the
        one under way that began last, else the one that ended last. The dashboard's line reads it; it decides
        nothing, and no rule reads it.
        """
        config = self._config()
        settings = self._read_settings(config)
        found_asset = self._asset(config, asset)
        windows, zone, now = settings["windows"], settings["windows"][0].timezone, self._clock()
        session = kinds.session_of(now, zone)
        name = session.isoformat()
        answer = {
            "day": name, "asset": ref_of(found_asset["provider"], found_asset["key"]), "market_timezone": zone,
            "session": NO_SESSION, "us": None, "us_name": None, "current": None, "windows": [], "at": kinds.utc_iso(now),
        }
        if not kinds.is_session(session):
            return answer
        us, early, us_name = self._us_day(session)
        answer.update(us=us, us_name=us_name)
        if us == kinds.US_CLOSED:
            answer["session"] = kinds.CLOSED
            return answer
        for window in windows:
            span = kinds.bounds(window, session, early)
            if span is None:
                continue
            state = NOT_STARTED if now < span[0] else OVER if now >= span[1] else UNDER_WAY
            entry = {
                "name": window.name, "label": window.label, "start": kinds.utc_iso(span[0]), "end": kinds.utc_iso(span[1]),
                "state": state, "minutes_in": int((now - span[0]) // kinds.MINUTE) if state == UNDER_WAY else None,
                "status": None, "type": None, "early": None,
            }
            if state != NOT_STARTED:
                analysis = await self._analysis(config, settings, found_asset, window.name)
                row = analysis["by_day"].get(name)
                if row is not None and not row.get("borrowed"):
                    kind = row.get("type")
                    entry["status"] = row["status"]
                    entry["type"] = None if not kind else {key: kind[key] for key in ("shape", "direction", "size")}
                    seen = first_looks.early_of(analysis["pairs"], name, analysis["skills"])
                    entry["early"] = seen[-1] if seen else None
            answer["windows"].append(entry)
        states = {entry["state"] for entry in answer["windows"]}
        answer["session"] = NO_SESSION if not states else NOT_STARTED if states == {NOT_STARTED} \
            else OVER if states == {OVER} else UNDER_WAY
        under_way = [entry for entry in answer["windows"] if entry["state"] == UNDER_WAY]
        over = [entry for entry in answer["windows"] if entry["state"] == OVER]
        if under_way:
            answer["current"] = max(under_way, key=lambda entry: entry["start"])["name"]
        elif over:
            answer["current"] = max(over, key=lambda entry: (entry["end"], entry["start"]))["name"]
        return answer

    async def calibration(self, asset_ref: str | None = None, window: str | None = None) -> dict:
        """
        The thresholds read from an index's sessions (the longest history kept unless one is named), beside those
        in force: what each would call the same sessions. A suggestion: nothing changes until it is saved.
        """
        config = self._config()
        settings = self._read_settings(config)
        tracked = self.tracked(config)
        asset = self._asset(config, asset_ref) if asset_ref else max(tracked, key=lambda found: len(self._sessions_of(found)))
        windows = settings["windows"]
        chosen = next((entry for entry in windows if entry.name == window), windows[0])
        rows = await self._rows(config, settings, asset, chosen.name)
        suggested = kinds.suggested_thresholds(rows)
        answer = {
            "asset": ref_of(asset["provider"], asset["key"]), "window": chosen.name,
            "least": kinds.LEAST_CALIBRATION, "revision": settings["revision"],
            "current": {"thresholds": settings["thresholds"], "frequencies": kinds.frequencies(rows)},
            "suggested": None,
        }
        if suggested is not None:
            merged = {**settings["thresholds"], **suggested}
            again = await self._rows(config, settings, asset, chosen.name, thresholds=merged)
            answer["suggested"] = {"thresholds": merged, "changes": suggested, "frequencies": kinds.frequencies(again)}
        return answer
