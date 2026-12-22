"""
The day map, for Claude and the AI agent (src/admin/market_days_service.py through ``MarketDayReads``, its notes
through ``DayNoteWrite``): a session's kind with every backtest configuration's result on it, best first, and what
each day risked on its way; every configuration on one kind of day, with whether choosing by that kind held on later
sessions; the sessions like one with their best and worst; and the notes kept on the days, which ``day_map_note``
adds to. Only the notes are stored: the results are the runs' own, worked out again as runs are made.

Nothing here says a configuration fits a kind of day: a table by kind is a selection like any other, and its answer
says on how many sessions it rests and whether it held on the later ones.
"""

from datetime import date

from src.admin.mcp_server.budget import Refused, compact, research_tool
from src.admin.mcp_server.gate import current_caller
from src.admin.mcp_server.shape import compacted

PARTS = ("day", "kind", "similar", "notes")
# The configurations a day or a kind lists at most: the best half and the worst half of this many.
MOST_LISTED = 40
# A page of notes stops at this many characters, whatever their length: under what a tool may answer. A day's own
# answer gives the newest of its notes within its share of that, part notes the others.
NOTES_CHARS = 26_000
DAY_NOTES_CHARS = 7_000
# A twin names its newest notes, by their causes.
TWIN_NOTES = 10
CAUSES = (
    "late_entry", "early_exit", "stop_tight", "stop_wide", "whipsaw", "against_trend", "gap", "release", "no_signal",
    "overtrading", "spread", "unpriced", "knock_out", "streak", "deep_drawdown", "one_trade", "worked", "other",
)

DESCRIPTION = """The day map: what kind of day a session was and which backtest configurations did best and worst on
it (not those made again by caps_off), each by the newest of its runs that tested that day, a forward check's too,
with its experiment. Results are points of the turbo, the session's trades compounded; lowest how low the day went at
a close, drawdown its deepest fall from its own high, to_cap how far lowest stood above the run's max_day_loss,
one_trade a day up only thanks to its best trade; turbos modelled, or bars_of another index history, where a result
does not rest on recorded turbos and the live feed's index: leave those out when refused.
part day (day, window): the session's type and what was known at its open, each configuration's result ranked with
what it risked, and the notes on it.
part kind (shape, size, gap, before: any together; start_day, end_day): every configuration on the sessions of that
kind (n, mean, median, up, worst, lowest, drawdown) and check: ranked on the earlier 60 % of those sessions, judged on
the later 40 % (its_later_rank, rank_correlation; too_few under the fewest sessions).
part similar (day): the sessions most like it, as a whole and by how it started, each with its best and worst.
part notes (start_day, end_day or day, cause): what was noted on the days, by whom.
A kind is known after the close: a strategy per kind is a hypothesis until it holds on later sessions it was not
chosen on (check); always say n. Lock-box sessions have no result."""

NOTE_DESCRIPTION = f"""Keep a note on a session of the day map: why it failed or worked for a strategy, read by Claude
and WATA's AI agent later. causes: one to five of {", ".join(CAUSES)}. text: what was seen, in a few sentences, with
what it rests on (2,000 characters; nothing shaped like a secret). window: day, before_us or us. runs: the backtests
it was seen on (up to 10), experiment_id, task_id: the experiment or research task it belongs to. Never changed nor
removed: a note that turns out wrong is answered by a later one. Not on a lock-box day. A note is an observation, not
a finding: a finding is an experiment's conclusion."""


def _present(entry: dict) -> dict:
    """An entry without None, False or what is empty; a figure of 0 is said."""
    return {key: value for key, value in entry.items()
            if value is not None and value is not False and value != [] and value != {}}


def _cut(entries: list) -> tuple[list, int]:
    """At most the best and the worst halves of ``MOST_LISTED``; how many were left out between them."""
    if len(entries) <= MOST_LISTED:
        return entries, 0
    half = MOST_LISTED // 2
    return entries[:half] + entries[-half:], len(entries) - MOST_LISTED


def _rests_on(entry: dict, asset: str | None) -> dict:
    """What a configuration's results rest on when it is not the recorded turbos and the map's own index: a brief may
    refuse both."""
    return {"turbos": "modelled" if entry.get("modelled") else None,
            "bars_of": entry["chart"] if entry.get("chart") and entry["chart"] != asset else None}


def _result(entry: dict, asset: str | None = None) -> dict:
    return _present({
        "id": entry["configuration"], "name": entry.get("name"), "run": entry.get("run"),
        "experiment": entry.get("experiment"), "rank": entry.get("rank"),
        "percent": entry.get("percent"), "trades": entry.get("trades"), "wins": entry.get("wins"),
        "lowest": entry.get("lowest"), "lowest_within": entry.get("lowest_within"),
        "drawdown": entry.get("drawdown"), "losing_streak": entry.get("losing_streak"), "best_trade": entry.get("best_trade"),
        "without_best": entry.get("without_best"), "one_trade": entry.get("one_trade"), "to_cap": entry.get("to_cap"),
        "best": entry.get("best"), "worst": entry.get("worst"), "tied": entry.get("tied"),
        "partial": entry.get("partial"), "stale": entry.get("stale"), **_rests_on(entry, asset),
    })


def _note(note: dict) -> dict:
    return _present({key: note.get(key) for key in ("id", "at", "by", "day", "window", "causes", "text", "runs",
                                                     "experiment", "task")})


def _fitting(notes: list[dict], room: int) -> list[dict]:
    """The first of ``notes`` that hold in ``room`` characters, one at least."""
    listed = []
    for note in notes:
        said = _note(note)
        room -= len(compact(said)) + 1
        if listed and room < 0:
            break
        listed.append(said)
    return listed


def _notes(found: dict) -> dict:
    """A page of notes, held to its size: what is left of it is the next page's."""
    listed = _fitting(found["notes"], NOTES_CHARS)
    following = found["offset"] + len(listed)
    return {**found, "notes": listed, "next_offset": following if following < found["total"] else None}


def _notes_of_day(notes: list[dict], total: int | None = None) -> dict:
    """A day's newest notes, in the order written, with how many there are when some are left out (part notes)."""
    newest, total = _fitting(notes[::-1], DAY_NOTES_CHARS)[::-1], len(notes) if total is None else total
    return {"notes": newest, "notes_total": total if len(newest) < total else None}


async def _newest_notes(found, day: str) -> tuple[list[dict], int]:
    """The last page of a day's notes, and how many it has."""
    page = await found.notes(days=[day])
    if page["next_offset"] is not None:
        page = await found.notes(days=[day], offset=page["total"] - len(page["notes"]))
    return page["notes"], page["total"]


def _day(detail: dict, notes: list[dict], total: int, window: str) -> dict:
    windows = detail.get("windows") or []
    chosen = next((each for each in windows if each["name"] == window), windows[0] if windows else None)
    if chosen is None:
        raise Refused(f"No window of {detail['day']} has figures")
    features, context, kind = chosen.get("features") or {}, chosen.get("context") or {}, chosen.get("type") or {}
    ranked = (detail.get("ranking") or {}).get(chosen["name"]) or []
    listed, left_out = _cut(ranked)
    return _present({
        "day": detail["day"], "weekday": detail.get("weekday"), "asset": detail.get("asset"), "window": chosen["name"],
        "us": None if detail.get("us") == "open" else detail.get("us"), "status": chosen.get("status"),
        "type": _present({key: kind.get(key) for key in ("shape", "direction", "size")}),
        "figures": _present({key: features.get(key) for key in ("range_percent", "change_percent", "efficiency_walk",
                                                                "gap_percent", "major_turns")}),
        "relative_range": context.get("relative_range"),
        "known_at_open": _present({
            "gap": context.get("gap"), "session_before": chosen.get("before"),
            "releases_scheduled": [f"{release['event']} {release['time_new_york']} New York"
                                   for release in detail.get("releases") or []],
        }),
        "lockbox": detail.get("lockbox"),
        "tested_by": len(ranked), "results": [_result(entry, detail.get("asset")) for entry in listed],
        "left_out": left_out or None,
        "untested": len(detail.get("untested") or []),
        **_notes_of_day(notes, total),
        "earlier": detail.get("earlier"), "later": detail.get("later"),
    })


def _kind_row(row: dict, asset: str | None = None) -> dict:
    return _present({
        "id": row["configuration"], "name": row.get("name"), "run": row.get("run"), "other_runs": row.get("other_runs"),
        "experiment": row.get("experiment"), "stale": row.get("stale"),
        **_rests_on(row, asset),
        **{key: row.get(key) for key in ("n", "mean", "median", "up", "best", "worst", "lowest", "drawdown", "cap_reached",
                                         "one_trade")},
        "earlier": [row["earlier"].get("n"), row["earlier"].get("mean")],
        "later": [row["later"].get("n"), row["later"].get("mean")],
    })


def _kind(found: dict) -> dict:
    listed, left_out = _cut(found.get("rows") or [])
    return _present({
        "asset": found.get("asset"), "window": found.get("window"), "kind": found.get("kind"),
        "period": _present(found.get("period") or {}), "sessions": found.get("sessions"),
        "lockbox_sessions": found.get("lockbox"), "first": found.get("first"), "last": found.get("last"),
        "rows": [_kind_row(row, found.get("asset")) for row in listed], "left_out": left_out or None,
        "check": found.get("check"),
        "note": "earlier and later are [n, mean] on the sessions check chose on and judged on. A configuration ranked "
                "first on the earlier sessions that ranks low on the later ones, or a rank correlation near 0, says "
                "the kind of day does not tell which strategy to use.",
    })


def _pick(entry: dict | None, asset: str | None = None) -> dict | None:
    if not entry:
        return None
    return _present({"id": entry["configuration"], "name": entry.get("name"), "run": entry.get("run"),
                     "experiment": entry.get("experiment"), "percent": entry.get("percent"),
                     "trades": entry.get("trades"), "lowest": entry.get("lowest"), "drawdown": entry.get("drawdown"),
                     **_rests_on(entry, asset)})


def _twin(twin: dict, asset: str | None = None) -> dict:
    return _present({
        "day": twin["day"], "closeness": twin.get("closeness"), "standing": twin.get("standing"),
        "shares": twin.get("shares"), "differs": twin.get("differs"), "shape": twin.get("shape"),
        "direction": twin.get("direction"), "size": twin.get("size"), "other_index": twin.get("asset"),
        "lockbox": twin.get("lockbox"), "tested_by": twin.get("tested_by"), "bought_after": twin.get("bought_after"),
        "best": _pick(twin.get("best"), asset), "worst": _pick(twin.get("worst"), asset),
        "notes": [[note["id"], note.get("causes")] for note in (twin.get("notes") or [])[-TWIN_NOTES:]],
    })


def _similar(found: dict) -> dict:
    ways = {}
    for way, entry in (found.get("twins") or {}).items():
        ways[way] = _present({
            "minutes": entry.get("minutes"), "known": entry.get("known"), "enough_sessions": entry.get("enough"),
            "compared": entry.get("compared"),
            "twins": [_twin(twin, found.get("asset")) for twin in entry.get("twins") or []],
            "nearest_not_close": _twin(entry["nearest"], found.get("asset"))
            if not entry.get("twins") and entry.get("nearest") else None,
        })
    return _present({
        "day": found["day"], "asset": found.get("asset"), "window": found.get("window"), "lockbox": found.get("lockbox"),
        "ways": ways, **_notes_of_day(found.get("notes") or []),
        "note": "A twin's best and worst are among the configurations that tested it (tested_by); by how it started "
                "(way start), among those that bought after its minutes (bought_after), of what they bought then. notes "
                "are [id, causes], read whole with part notes. Five sessions alike are an illustration: count how often "
                "one configuration is best before saying it suits such days, and test it on sessions that were not "
                "looked at.",
    })


def _by() -> str:
    caller = current_caller()
    name = caller.name if caller else "claude"
    return name if name.startswith("agent:") else f"claude:{name}"


def register(server, research) -> None:
    calls = research.calls

    def reads():
        if research.market_days is None:
            raise Refused("The market days are not available on this admin")
        return research.market_days

    @research_tool(server, calls, name="day_map", title="The day map: which configurations did best on which days",
                   read_only=True, description=DESCRIPTION)
    async def day_map(part: str = "day", day: date | None = None, window: str = "", start_day: date | None = None,
                      end_day: date | None = None, shape: str = "", size: str = "", gap: str = "", before: str = "",
                      cause: str = "", asset: str = "", offset: int = 0) -> dict:
        found = reads()
        if part not in PARTS:
            raise Refused(f"part is one of {', '.join(PARTS)}")
        if part == "notes":
            return compacted(_notes(await found.notes(first=day or start_day, last=day or end_day, cause=cause or None,
                                                      offset=offset)))
        if part == "kind":
            return compacted(_kind(await found.by_kind(
                shape=shape or None, size=size or None, gap=gap or None, before=before or None, first=start_day,
                last=end_day, asset=asset or None, window=window or None,
            )))
        if day is None:
            raise Refused(f"part {part} needs the day: day=YYYY-MM-DD")
        try:
            if part == "similar":
                return compacted(_similar(await found.similar(day, asset=asset or None, window=window or None)))
            detail = await found.day(day, asset=asset or None, real=False, mapped=True)
        except LookupError:
            raise Refused(f"No session of the index on {day.isoformat()}: a weekend, or a day it has no bar of") from None
        return compacted(_day(detail, *await _newest_notes(found, day.isoformat()), window))

    @research_tool(server, calls, name="day_map_note", title="Keep a note on a day of the day map", read_only=False,
                   description=NOTE_DESCRIPTION)
    async def day_map_note(day: date, causes: list[str], text: str, window: str = "day", runs: list[str] | None = None,
                           experiment_id: str = "", task_id: str = "") -> dict:
        writes = research.day_notes
        if writes is None:
            raise Refused("The market days are not available on this admin")
        try:
            note = await writes.add(by=_by(), day=day, window=window, causes=causes, text=text, runs=runs,
                                    experiment=experiment_id or None, task=task_id or None)
        except LookupError:
            raise Refused(f"No session of the index on {day.isoformat()}: a weekend, or a day it has no bar of") from None
        return {"kept": _note(note), "next": "day_map part notes reads it back; part day shows it with the day."}
