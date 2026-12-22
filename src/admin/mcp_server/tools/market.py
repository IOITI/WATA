"""
The Market days page for Claude (src/admin/market_days_service.py, through ``MarketDayReads``): what kind of day each
session of the index was, how each backtest configuration did on it, and what could be known of a session before it
was over. Read only: the page's thresholds and windows are the operator's.

Every mean comes with how many sessions it rests on, and "too few" under the fewest a cell is judged from; the lock
box's sessions have their type and never a result (the service leaves them out).
"""

from datetime import date

from src.admin.mcp_server.budget import Refused, research_tool
from src.admin.mcp_server.shape import compacted

PARTS = ("sessions", "session", "table", "today")
# The sessions one call lists at most, the newest: a longer period is asked in pieces.
MOST_SESSIONS = 120
# When what a view of the table reads is known: only what is known in time could ever be acted on.
KNOWN = {
    "shape": "once the session is over",
    "size": "once the session is over",
    "gap": "at the open",
    "before": "before the open",
    "release": "before the open (releases are scheduled ahead)",
    "release_kind": "before the open (releases are scheduled ahead)",
    "early_size": "60 minutes into the window; a cell counts only the trades bought after them",
    "early_shape": "60 minutes into the window; a cell counts only the trades bought after them",
}
# A window's figures a session is read by; the rest is the page's (its minute bars are data_bars' and chart_view's).
FIGURES = (
    "start", "end", "minutes", "coverage", "longest_hole", "open", "high", "low", "close", "change_percent",
    "range_percent", "volatility_percent", "efficiency_walk", "close_location", "body_share", "gap_percent",
    "gap_touched_minute", "high_minute", "low_minute", "average_crosses", "above_average_share", "major_turns",
)

DESCRIPTION = """What kind of day each session of the index was (the Market days page), and how each backtest
configuration, and a live rule's real trades (rows real-<rule>, paper-<rule>), did on it. A session is a weekday of
the market's own time, read through a window (window: day, before_us, us). Its type is a shape (trend_up, trend_down,
reversal, range, mixed) and a size (quiet, normal, expansion).
part sessions (start_day, end_day): each session's type, gap, releases, look so far and each row's result
[percent, trades, wins]. part session (day): its figures, why it has its type, what was known at its open, each row's
result, what it looked like after 30 and 60 minutes with how the sessions that looked so ended (counts) and what such
a look has been worth, and the sessions most like it (whole, start). part table (by: shape, size, gap, before,
early_size, early_shape, release, release_kind): each row against the kinds of day, every cell with its n; too_few
cells are not tested; apart marks one that stands apart once all tested cells are taken together. part today: the
session of now.
Read with care: a type is known after the close, it explains and cannot choose a strategy for the day; only what was
known at the open (gap, session before, releases) or 60 minutes in can be acted on. A cell, a count or a twin is a
hypothesis for an experiment (exp_new), never a finding: say its n. Lock-box sessions have no result."""


def _present(entry: dict) -> dict:
    """
    An entry without what it has nothing to say of: a session's row is read a hundred at a time. A figure of 0 is
    said (a tested session without a trade is 0, and counts): only None, False and what is empty are left out.
    """
    return {key: value for key, value in entry.items()
            if value is not None and value is not False and value != [] and value != {}}


def _results(results: dict) -> dict:
    return {name: [result["percent"], result["trades"], result["wins"]] for name, result in (results or {}).items()}


def _rows(found: dict) -> list[dict]:
    """The rows of the page in the order they are listed: a live rule's own first, then the configurations picked."""
    rules = found.get("rules") or [] if found.get("real") else []
    picked = [row for row in found.get("configurations") or [] if row["id"] in (found.get("picked") or [])]
    return [_present({"id": row["id"], "name": row["name"], "kind": row.get("kind"), "rule": row.get("rule"),
                      "run": row.get("run"), "from": row.get("from"), "to": row.get("to"), "stale": row.get("stale"),
                      "avoids_releases": row.get("avoids_releases")})
            for row in [*rules, *picked]]


def _session(session: dict) -> dict:
    return _present({
        "day": session["day"], "weekday": session.get("weekday"), "us": None if session.get("us") == "open" else session.get("us"),
        "status": None if session.get("status") == "typed" else session.get("status"),
        "shape": session.get("shape"), "direction": session.get("direction"), "size": session.get("size"),
        "gap": session.get("gap"), "before": session.get("before"), "range_percent": session.get("range_percent"),
        "relative_range": session.get("relative_range"), "change_percent": session.get("change_percent"),
        "releases": session.get("releases"),
        # "unknown": a kind asked was not kept in the calendar on that day; never "without".
        "release": session.get("release") or "unknown", "release_places": session.get("release_places"),
        "look": session.get("look"), "lockbox": session.get("lockbox"), "results": _results(session.get("results")),
    })


def _sessions(found: dict) -> dict:
    sessions = found.get("sessions") or []
    listed = sessions[-MOST_SESSIONS:]
    return {
        "asset": found["asset"], "window": found["window"], "market_timezone": found.get("market_timezone"),
        "windows": [{key: window.get(key) for key in ("name", "label", "start", "end", "timezone")} for window in found.get("windows") or []],
        "kept": {"first": found.get("first"), "last": found.get("last")},
        "sessions": [_session(session) for session in listed],
        "left_out": len(sessions) - len(listed),
        "rows": _rows(found),
        "types": found.get("frequencies"),
        "releases": {"kept": found.get("releases"), "kinds": found.get("release_kinds")},
        "lockbox": found.get("lockbox"),
        "note": "A result is [percent, trades, wins]: the trades bought in the window, compounded, in points of the "
                "turbo; a tested session without a trade is 0, an untested one has no result. A session without a "
                "status is typed; one with us closed or early_close says so.",
    }


def _cell(cell: dict) -> dict:
    if not cell.get("n"):
        return {"n": 0}
    return _present({
        "n": cell["n"], "mean": cell.get("mean"), "median": cell.get("median"), "up": cell.get("up"), "down": cell.get("down"),
        # Under the fewest sessions a cell is judged from: given, never tested.
        "too_few": cell.get("few"), "p": cell.get("p"), "q": cell.get("q"), "apart": cell.get("marked"),
    })


def _table(found: dict) -> dict:
    matrix = found.get("matrix") or {}
    by = found.get("by")
    sessions = found.get("sessions") or []
    answer = {
        "asset": found["asset"], "window": found["window"], "by": by, "views": found.get("views"),
        "known": KNOWN.get(by), "period": {"from": found.get("from"), "to": found.get("to")},
        "typed_sessions": (found.get("frequencies") or {}).get("typed"),
        "columns": matrix.get("columns"),
        "rows": [{"id": row["configuration"], "name": row["name"], "all": {"n": row.get("n"), "mean": row.get("mean")},
                  "cells": {cell["column"]: _cell(cell) for cell in row.get("cells") or []}}
                 for row in matrix.get("rows") or []],
        "fewest_sessions": matrix.get("minimum"), "tested": matrix.get("tested"), "apart": matrix.get("marked"),
        "permutations": matrix.get("permutations"), "false_discovery_rate": matrix.get("q"),
        "releases": {"kept": found.get("releases"), "kinds": found.get("release_kinds")},
        "outside_every_window": _present(found.get("outside") or {}),
        "lockbox": found.get("lockbox"),
        "note": "A cell's mean is over its sessions' results (points of the turbo, compounded over the session's "
                "trades); n is how many sessions it holds. too_few cells are neither tested nor to be compared. A "
                "cell that is apart differs from the row's other sessions once every tested cell is taken together: "
                "a lead to check on later sessions.",
    }
    if by in ("release", "release_kind"):
        # Typed sessions in no column: one of the kinds was not kept in the calendar yet on their day.
        answer["release_not_known"] = sum(1 for session in sessions if session.get("status") == "typed"
                                          and session.get("us") != "closed" and session.get("release") is None)
        answer["avoid_releases"] = [row["id"] for row in found.get("configurations") or []
                                    if row.get("avoids_releases") and row["id"] in (found.get("picked") or [])]
    return answer


def _why(kind: dict | None) -> list[dict] | None:
    """The rule that named the shape with the figures it compared; for a mixed session, every rule with what failed."""
    if not kind:
        return None
    rules = [{"shape": rule["shape"], "direction": rule.get("direction"),
              "held": all(check.get("met") for check in rule.get("checks") or []),
              "checks": [[check["name"], check.get("value"), check.get("bound"), check.get("limit"), bool(check.get("met"))]
                         for check in rule.get("checks") or []]}
             for rule in kind.get("rules") or []]
    decided = [rule for rule in rules if rule["held"]]
    return decided[:1] or rules


def _twin(twin: dict) -> dict:
    return _present({
        "day": twin["day"], "closeness": twin.get("closeness"), "standing": twin.get("standing"),
        "distance": twin.get("distance"), "shares": twin.get("shares"), "differs": twin.get("differs"),
        "shape": twin.get("shape"), "direction": twin.get("direction"), "size": twin.get("size"),
        "other_index": twin.get("asset"), "lockbox": twin.get("lockbox"), "results": _results(twin.get("results")),
    })


def _twins(found: dict) -> dict:
    answer = {
        "minutes": found.get("minutes"), "known": found.get("known"), "enough_sessions": found.get("enough"),
        "compared": found.get("compared"), "twins": [_twin(twin) for twin in found.get("twins") or []],
        # A mean only for a row that tested every twin listed: a handful of sessions is an illustration.
        "means": {name: mean for name, mean in (found.get("means") or {}).items() if mean.get("n")},
    }
    if not answer["twins"] and found.get("nearest"):
        # No close twin: how far the nearest one stands, which is no closer than most pairs of sessions are.
        answer["nearest_not_close"] = _twin(found["nearest"])
    return _present(answer)


def _one(detail: dict, alike: dict | None, window: str) -> dict:
    windows = detail.get("windows") or []
    chosen = next((each for each in windows if each["name"] == window), windows[0] if windows else None)
    if chosen is None:
        raise Refused(f"No window of {detail['day']} has figures")
    features, context, kind = chosen.get("features") or {}, chosen.get("context") or {}, chosen.get("type")
    releases = [{"event": release["event"], "time_new_york": release["time_new_york"], "at": release["at"]}
                for release in detail.get("releases") or []]
    answer = {
        "day": detail["day"], "weekday": detail.get("weekday"), "asset": detail.get("asset"), "us": detail.get("us"),
        "us_name": detail.get("us_name"), "market_timezone": detail.get("market_timezone"),
        "window": chosen["name"],
        "windows": {each["name"]: _present({
            "label": each.get("label"), "status": each.get("status"), "start": each.get("start"), "end": each.get("end"),
            "type": None if not each.get("type") else {key: each["type"].get(key) for key in ("shape", "direction", "size")},
        }) for each in windows},
        "type": None if not kind else {key: kind.get(key) for key in ("shape", "direction", "size")},
        "status": chosen.get("status"),
        "why": _why(kind),
        "figures": _present({key: features.get(key) for key in FIGURES}),
        "first_hour": features.get("first_hour"),
        "against_the_sessions_before": _present({key: context.get(key) for key in (
            "median_range_percent", "relative_range", "relative_activity", "reversals", "reversal_size_percent",
            "sessions_before", "borrowed")}),
        # What was known before the first trade of the session: all a type can ever be set against in time.
        "known_at_open": _present({
            "gap": context.get("gap"), "gap_percent": features.get("gap_percent"), "session_before": chosen.get("before"),
            "weekday": detail.get("weekday"), "releases_scheduled": releases,
        }),
        "lockbox": detail.get("lockbox"),
        "results": [_present({
            "id": entry["configuration"], "name": entry["name"], "kind": entry.get("kind"), "run": entry.get("run"),
            "run_day": entry.get("run_day"), "percent": entry.get("percent"), "trades": entry.get("trades"),
            "wins": entry.get("wins"), "drawdown": entry.get("drawdown"), "lowest": entry.get("lowest"),
            "losing_streak": entry.get("losing_streak"), "without_best": entry.get("without_best"),
            "one_trade": entry.get("one_trade"), "to_cap": entry.get("to_cap"), "rank": entry.get("rank"),
            "tied": entry.get("tied"), "best": entry.get("best"), "worst": entry.get("worst"),
            "partial": entry.get("partial"), "stale": entry.get("stale"),
        }) for entry in (detail.get("ranking") or {}).get(chosen["name"]) or []],
        "untested": [{"id": entry["configuration"], "why": entry.get("status") or "outside its days"}
                     for entry in detail.get("untested") or []],
        "earlier": detail.get("earlier"), "later": detail.get("later"),
    }
    if alike is not None:
        answer["after_its_first_minutes"] = [{
            "minutes": early["minutes"], "look": early["look"], "ended": early.get("final"),
            "sessions_counted": early.get("sessions"), "of_another_index": early.get("borrowed"),
            # How the other sessions that looked the same ended, as counts; then what such a look has been worth.
            "endings": early.get("endings"), "worth": early.get("skill"),
        } for early in alike.get("early") or []]
        answer["sessions_like_it"] = {way: _twins(found) for way, found in (alike.get("twins") or {}).items()}
        answer["counted_on"] = alike.get("reference")
    answer["note"] = (
        "worth: walking forward, how often naming the most common ending of the earlier sessions that looked the same "
        "was right (right of guesses) against always naming the usual ending (usual_right); verdict better, no_better, "
        "worse or too_few. A look's direction is counted on what the session did from those minutes to its close "
        "(ended.rest), never on its whole move, which the first minutes are part of. A twin's results by start "
        "count only the trades bought after its minutes. One session ranks nothing, and five twins are an illustration."
    )
    return _present(answer)


def register(server, research) -> None:
    calls = research.calls

    @research_tool(server, calls, name="market_days", title="What kind of day each session was, and who did well on it",
                   read_only=True, description=DESCRIPTION)
    async def market_days(part: str = "sessions", day: date | None = None, start_day: date | None = None,
                          end_day: date | None = None, window: str = "", by: str = "shape", asset: str = "",
                          configurations: list[str] | None = None, releases: str = "all",
                          kinds: list[str] | None = None, real: bool = True) -> dict:
        reads = research.market_days
        if reads is None:
            raise Refused("The market days are not available on this admin")
        if part not in PARTS:
            raise Refused(f"part is one of {', '.join(PARTS)}")
        asked = {"asset": asset or None, "configurations": configurations or None, "real": real}
        if part == "today":
            return compacted(await reads.today(asset or None))
        if part == "session":
            if day is None:
                raise Refused("part session needs the day: day=YYYY-MM-DD")
            try:
                detail = await reads.day(day, **asked)
            except LookupError:
                raise Refused(f"No session of the index on {day.isoformat()}: a weekend, or a day it has no bar of") from None
            try:
                alike = await reads.alike(day, window=window or None, **asked)
            except LookupError:
                # A session of the other index alone: its figures and type, without the longer history's reads.
                alike = None
            return compacted(_one(detail, alike, window or (alike or {}).get("window") or ""))
        found = await reads.overview(first=start_day, last=end_day, window=window or None, by=by, releases=releases,
                                     release_kinds=kinds or None, **asked)
        return compacted(_table(found) if part == "table" else _sessions(found))
