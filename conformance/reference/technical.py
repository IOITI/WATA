"""
What the Technical Analysis section of the console must answer: the readiness of a rule, its bars counted, its history,
where a script came from, and what the Engine monitor says of the TA engine.
"""

import random
from datetime import date, datetime, timedelta, timezone

from conformance.reference import answers

SIGNALRULES = "internal/admin/signalrules"
HISTORY = "internal/admin/rulehistory"
INDICATORS = "internal/admin/indicators"
MONITOR = "internal/admin/enginemonitor"

# The made-up moment the questions stand around.
NOW = datetime(2026, 3, 27, 14, 3, 7, 250000, tzinfo=timezone.utc)


def said(function, *arguments, **named) -> dict:
    """What a function answers, or that it refuses."""
    try:
        return {"want": function(*arguments, **named)}
    except (ValueError, TypeError, KeyError) as error:
        return {"error": type(error).__name__}


def moment(draw, *, days: int = 40) -> str:
    at = NOW - timedelta(seconds=draw.randrange(days * 86400))
    return draw.choice((at.strftime("%Y-%m-%dT%H:%M:%SZ"), at.isoformat(timespec="seconds"), at.isoformat()))


# ── readiness ──


@answers(SIGNALRULES, "readiness", count=300)
def readiness(draw, count):
    from src.admin.ta_readiness import EDGE_OFF, unmet_readiness

    for _ in range(count):
        rule = {"mode": draw.choice(("shadow", "shadow", "shadow", "off", "live"))}
        for key in ("mode_changed_at", "run_changed_at"):
            if draw.random() < 0.7:
                rule[key] = draw.choice((moment(draw), moment(draw, days=9), None, ""))
        state = draw.choice((None, {}, {
            "state": draw.choice(("ok", "error", "waiting", "off")), "detail": draw.choice((None, "", "Undeclared é")),
            "last_alert_at": draw.choice((None, moment(draw))),
        }))
        off = draw.random() < 0.5
        edge = EDGE_OFF if off else draw.choice((None, {}, {"tracks": {}}, {"tracks": None}, {"tracks": {"paper": None}}))
        check = draw.choice((None, {}, {
            "verdict": draw.choice(("ready", "blocked", "needs_alerts", "repaints", "may_repaint", "to_change", None)),
            "worst": draw.choice((None, {}, {"id": None}, {"id": ""}, {"id": "other"}, *({"id": one} for one in (
                "no-alerts", "alert-messages", "strategy", "ticker", "live-ticker", "no-data", "fails-on-bars", "version",
                "library-missing")))),
            "as_rule": draw.choice((None, False, True)),
        }))
        zone = draw.choice(("Europe/Paris", "America/New_York", "UTC", "Pacific/Auckland"))
        now = NOW + timedelta(hours=draw.randrange(-200, 200))
        yield {"rule": rule, "state": state, "off": off, "check": check, "zone": zone, "now": now.isoformat(),
               **said(unmet_readiness, rule, state, edge, now, zone, rule_check=check)}


# ── the bars counted ──


def candles(draw, start: int, end: int) -> list:
    """Rows of ten seconds from start to end, with holes, as the feed's table gives them."""
    rows, at, price = [], start - start % 10, draw.choice((10.0, 20000.0))
    digits = draw.choice((1, 2, 3))
    while at < end:
        if draw.random() < 0.02:
            at += 10 * draw.randrange(1, 4000)
            continue
        close = price * (1 + draw.uniform(-0.001, 0.001))
        high, low = max(price, close) * 1.0002, min(price, close) * 0.9998
        bid = [round(value, digits) for value in (price, high, low, close)]
        ask = [None] * 4 if draw.random() < 0.02 else [round(value + price / 5000, digits) for value in bid]
        rows.append([at, *bid, *ask, draw.randrange(3)])
        price, at = close, at + 10
    return rows


@answers(SIGNALRULES, "history", count=8)
def history(draw, count):
    from src.admin.routers.ta import _moment
    from src.admin.ta_history import HistoryCount, last_restart

    for i in range(count):
        chart = draw.choice((
            {"type": "time", "timeframe": draw.choice(("60", "240", "1440", "390"))},
            {"type": "range", "ticks": draw.choice((200, 600))},
        ))
        side = draw.choice(("bid", "ask"))
        decimals = draw.choice((None, 1, 2))
        now = NOW.timestamp() + draw.choice((0.0, 0.5, draw.uniform(-86400, 86400)))
        minute = draw.choice((0, 21 * 60, 21 * 60 + 15, draw.randrange(1440)))
        if i % 5 == 0:
            now = float(last_restart(now, minute))  # the very moment of the restart
        restart = last_restart(now, minute)
        days = draw.choice((0, 1, 3, 7, 9))
        start = restart - days * 86400
        first = min(start, restart - 7 * 86400)
        # Short stretches of prices, so that the file of the answers stays small.
        rows = []
        for _ in range(draw.randrange(0, 4)):
            begins = draw.randrange(first, int(now))
            rows += candles(draw, begins, min(begins + draw.randrange(600, 14400), int(now)))
        if i % 2 == 0:
            # Bars that close on the restart itself.
            rows += candles(draw, restart - 7200, restart + 600)
        if i % 7 == 0:
            rows += candles(draw, int(now) - 3000, int(now))
        rows = sorted({row[0]: row for row in rows}.values())
        counted = HistoryCount(chart, side, decimals, start=start, restart=restart, now=now)
        # A page of the route holds more rows than the decimals are read from.
        cut = max(min(len(rows), 2000), draw.randrange(len(rows) + 1) if rows else 0)
        counted.add(rows[:cut])
        counted.add(rows[cut:])
        counted.finish()
        yield {"chart": chart, "side": side, "decimals": decimals, "now": now, "minute": minute, "start": start,
               "restart": restart, "rows": rows, "cut": cut, "at_restart": counted.at_restart, "loaded": counted.loaded,
               "days": [{**day, "start": _moment(day["start"]), "end": _moment(day["end"])} for day in counted.engine_days()]}


# ── what a rule ran over time ──

RULE = "abcdef012345"
NAMES = {"aaaaaaaaaaaa": "Cross é", "bbbbbbbbbbbb": "Maths", "cccccccccccc": "Levels"}


def runs(draw) -> dict:
    fields = {
        "asset": draw.choice(({"provider": "capital", "key": "US100"}, {"provider": "saxo", "key": "7"})),
        "side": draw.choice(("bid", "ask")),
        "bars": draw.choice(({"type": "time", "timeframe": "1"}, {"type": "time", "timeframe": "45S"}, {"type": "range", "ticks": 60})),
        "script": draw.choice((None, {"id": "aaaaaaaaaaaa", "version": draw.randrange(1, 3), "sha256": draw.choice("ab") * 8},
                               {"id": "dddddddddddd", "version": 1, "sha256": "c"})),
        "libraries": draw.choice(([], [{"name": "Maths", "id": "bbbbbbbbbbbb", "version": draw.randrange(1, 3), "sha256": "d"}])),
        "inputs": draw.choice(([], [{"id": "in_0", "var": "fast", "title": "Fast", "value": draw.choice((9, 9.0, 12, True, "x"))}],
                               [{"id": "in_1", "var": None, "title": None, "value": draw.choice((1.5, 1))}])),
    }
    if draw.random() < 0.3:
        fields["history_days"] = draw.choice((0, 3, None))
    if draw.random() < 0.05:
        del fields[draw.choice(list(fields))]
    return fields


def lines(draw) -> list:
    found, at = [], NOW - timedelta(days=30)
    before = runs(draw)
    if draw.random() < 0.8:
        found.append({"rule_id": RULE, "at": at.isoformat(timespec="seconds"), "after": before})
    for _ in range(draw.randrange(0, 5)):
        at += timedelta(seconds=draw.choice((0, 1, 2, 90000)))
        after = runs(draw)
        line = {"rule_id": draw.choice((RULE, RULE, RULE, "000000000000")), "at": at.isoformat(timespec="seconds"),
                "before": before, "after": after, "before_since": draw.choice((None, (at - timedelta(days=1)).isoformat()))}
        if draw.random() < 0.15:
            line = {"rule_id": RULE, "at": at.isoformat(timespec="seconds"), "deleted": True}
        found.append(line)
        before = after
    return found


def changed_fields(draw, history: list) -> tuple:
    """The fields one of the lines changed, as its audit entry names them, and its moment."""
    from src.admin.rule_history import RUN_FIELDS

    made = [line for line in history if line.get("before") is not None and line.get("after") is not None]
    if not made:
        return None, ""
    line = draw.choice(made)
    fields = [name for name in RUN_FIELDS if line["before"].get(name) != line["after"].get(name)]
    return line["at"], ",".join(fields + draw.choice(([], ["name"])))


def audit(draw, history: list) -> list:
    moments = [line["at"] for line in history] or [NOW.isoformat()]
    found = []
    for _ in range(draw.randrange(0, 6)):
        at = datetime.fromisoformat(draw.choice(moments)) + timedelta(seconds=draw.choice((0, 0.5, 3, 10, -10, 11, 12, 4000)))
        rule = draw.choice((RULE, RULE, "000000000000"))
        action = draw.choice((
            "signal rule live", "signal rule no longer live (shadow)", "signal rule no longer live (off)",
            "live signal rule changed", "signal rule live WITHOUT its readiness (no signal journaled yet; 0 weekday(s) in shadow of 5)",
            "signal rule live, the licence of its script (CC BY-NC-SA 4.0) checked by the operator",
            "signal rule live WITHOUT its readiness (a (b); c), the licence of its script (x) checked by the operator", "login",
        ))
        detail = f"rule 'é' ({rule}): indice=us100 asset=capital/US100 bid bars=1 script='Cross' v1"
        if action == "live signal rule changed":
            detail += draw.choice(("", " changed=inputs", " changed=name,bars", " changed=name", " changed=script,libraries,history_days",
                                   " changed="))
        if draw.random() < 0.2:
            detail += " Proposed by the AI agent: " + draw.choice((
                "'go é'", "'go é'", "\'it\\'s a title\'", '"it\'s (rule) é"', "go (unquoted", "7", "'a\\tb\\u00e9'", "", "'x' 'y'"))
        entry = {"at": at.isoformat(), "action": action, "detail": detail, "ip": "127.0.0.1"}
        if draw.random() < 0.3:
            moved, fields = changed_fields(draw, history)
            if moved:
                later = timedelta(seconds=draw.choice((0, 0, 10, -10, 11)), microseconds=draw.choice((0, 0, 500000)))
                entry = {**entry, "at": (datetime.fromisoformat(moved) + later).isoformat(), "action": "live signal rule changed",
                         "detail": f"rule 'é' ({RULE}): indice=us100 changed={fields}"}
        if draw.random() < 0.1:
            entry["at"] = draw.choice(("never", True, None))
        if draw.random() < 0.03:
            entry = {key: value for key, value in entry.items() if key != draw.choice(("at", "detail", "action"))}
        found.append(entry)
    # Newest first, as the trail is read.
    return sorted(found, key=lambda entry: str(entry.get("at") or ""), reverse=True)


@answers(HISTORY, "timeline", count=50)
def timeline(draw, count):
    from src.admin.rule_history import rule_timeline

    for _ in range(count):
        history = lines(draw)
        rule = {"id": RULE}
        if draw.random() < 0.8:
            rule["created_at"] = (NOW - timedelta(days=30)).isoformat(timespec="seconds")
        if draw.random() < 0.4:
            rule["made_by"] = draw.choice(("claude", "agent:x", None))
        trail = audit(draw, history)
        yield {"lines": history, "audit": trail, "rule": rule, "names": NAMES, **said(rule_timeline, history, trail, rule, NAMES)}


@answers(HISTORY, "definition", count=90)
def definition(draw, count):
    from src.admin.rule_history import definition_at

    for _ in range(count):
        history = lines(draw)
        rule = draw.choice((None, {**runs(draw), "id": RULE, "created_at": moment(draw), "updated_at": moment(draw)},
                            {**runs(draw), "id": RULE, "run_changed_at": moment(draw), "created_at": moment(draw)}, {"id": RULE}))
        # The callers give whole seconds: a signal's moment or an engine day's start.
        stamps = [int(datetime.fromisoformat(line["at"]).timestamp()) for line in history]
        at = draw.choice((*stamps, *(stamp - 1 for stamp in stamps), int((NOW - timedelta(seconds=draw.randrange(40 * 86400))).timestamp())))
        want = said(definition_at, history, rule, RULE, at)
        yield {"lines": history, "rule": rule, "at": at, **want}


# ── where a script came from ──

HEADERS = (
    "// © LuxAlgo", "//© LuxAlgo", "// (c) LuxAlgo", "// © luxalgo", "// © Someone", "// @ LuxAlgo", "x = '© LuxAlgo'",
    "// This work is licensed under a Attribution-NonCommercial-ShareAlike 4.0 International (CC BY-NC-SA 4.0)",
    "// https://creativecommons.org/licenses/by-nc-sa/4.0/", "// Mozilla Public License 2.0", "//   licensed under MIT  ",
    "// This source code is subject to the terms of the Mozilla Public License 2.0 at https://mozilla.org/MPL/2.0/",
    "// CC BY 4.0", "// License: GPL-3.0", "// noncommercial use only", "//@version=6", 'indicator("x [LuxAlgo]")', "", "plot(close)",
    "// © LuxAlgo - all rights reserved", "// Owner é ©", "\u00a0// © LuxAlgo",
)


@answers(INDICATORS, "licence", count=300)
def licence(draw, count):
    from src.admin.luxalgo import licence_of
    from src.admin.script_origins import derived_from_header

    for _ in range(count):
        source = draw.choice(("\n", "\r\n")).join(
            draw.choice(HEADERS) if draw.random() < 0.8 else "// " + "x" * 5 for _ in range(draw.choice((0, 1, 3, 6, 45))))
        found, owner = licence_of(source).values()
        yield {"source": source, "licence": found, "owner": owner, "derived": derived_from_header(source)}


@answers(INDICATORS, "needs", count=100)
def needs(draw, count):
    from src.admin.script_origins import needs_licence_check

    for _ in range(count):
        origin = draw.choice((None, {}, {
            "provider": draw.choice(("luxalgo", "other", None)),
            "licence": draw.choice((None, "", "CC BY-NC-SA 4.0", "see LuxAlgo's NOTICE", "Mozilla Public License 2.0", "cc by-nc 4.0",
                                    "NonCommercial", "BYNC", "NC", "Once upon", "CC-BY-SA")),
        }))
        yield {"origin": origin, "want": bool(needs_licence_check(origin))}


@answers(INDICATORS, "image", count=100)
def image(draw, count):
    from src.admin.images import image_type

    heads = (b"\x89PNG\r\n\x1a\n", b"\xff\xd8\xff", b"RIFF1234WEBP", b"GIF89a", b"GIF87a", b"<svg", b"RIFF1234WAVE", b"", b"%PDF")
    for _ in range(count):
        head = draw.choice(heads)
        data = head[: draw.randrange(len(head) + 1)] if draw.random() < 0.3 else head + bytes(draw.randrange(256) for _ in range(4))
        yield {"data": data.hex(), "want": image_type(data)}


# ── the Engine monitor ──

RULES = {
    "r1": {"id": "r1", "name": "one é", "mode": "live", "bars": {"type": "time", "timeframe": "45S"}},
    "r2": {"id": "r2", "name": "two", "mode": "shadow", "bars": {"type": "range", "ticks": 60}, "made_by": "claude"},
    "r3": {"id": "r3", "name": "three", "mode": "off", "bars": {"type": "time", "timeframe": "5"}},
}
IDS = ("r1", "r2", "r3", "gone")


class Config:
    def __init__(self, section):
        self.section = section

    def get_config_value(self, key, default=None):
        return self.section if key == "trade.config.ta_engine" else default


def held(value):
    """A question's moments, {"@": ...}, as the database gives them."""
    if isinstance(value, dict):
        return datetime.fromisoformat(value["@"]) if set(value) == {"@"} else {key: held(one) for key, one in value.items()}
    return [held(one) for one in value] if isinstance(value, list) else value


def at(draw, *, within: int = 900) -> dict:
    return {"@": (NOW - timedelta(seconds=draw.randrange(within), microseconds=draw.choice((0, 250000)))).isoformat()}


def maybe(draw, value, chance: float = 0.2):
    return None if draw.random() < chance else value


def ms(draw):
    return draw.choice((None, 0, 3, 999, 999.5, 1000, 2500.25, 9999, 10000, 15500, 29999, 31000, 61000.5, draw.uniform(0, 40000)))


def state_of(draw) -> dict | None:
    figures = draw.choice((None, {}, {"monitoring": None}, {"monitoring": {
        "days": draw.choice((None, 0, 1, 3, 9, True)), "written_at": draw.choice((None, NOW.timestamp() - 3, int(NOW.timestamp()) - 40)),
        "waiting": draw.choice((None, 0, 4)), "dropped": draw.choice((None, 0, 1, 12)), "error": draw.choice((None, "no é")),
    }}))
    return draw.choice((None, {"state": "running", "figures": figures, "updated_at": at(draw)}))


def rule_state(draw) -> dict:
    figures = draw.choice((None, {}, {
        "whole_since": draw.choice((None, at(draw)["@"], "2026-03-01T23:30:00+00:00")), "continued": draw.choice((None, False, True)),
        "whole_for": draw.choice((None, "heap", "differed", "runner")), "whole": draw.choice((None, "its heap is full é")),
        "runner": draw.choice((None, "live", "shadow")),
    }))
    return {"mode": draw.choice(("live", "shadow", "off")), "state": "ok", "figures": figures}


def recent_of(draw) -> dict:
    def some(make, most: int = 4):
        return [make() for _ in range(draw.choice((0, 0, 1, 2, most)))]

    ticks = draw.choice(({}, None, {
        "ticks": draw.choice((0, 1, 90)), "tick_p50_ms": ms(draw), "tick_max_ms": maybe(draw, draw.randrange(40000)),
        "steady_tick_max_ms": maybe(draw, draw.randrange(20000)), "slow_ticks": draw.choice((None, 0, 0, 1, 2, 3, 9)),
        "feed_lag_max_ms": ms(draw), "memory_used_max_mb": maybe(draw, draw.choice((12.5, 900, 1306.5, 1400.25, 1535.5))),
        "memory_limit_mb": draw.choice((None, 0, 1536, 1536, 1536, 2048.5)), "oom_kills": draw.choice((None, 0, 0, 1, 2)),
        "deferred": draw.choice((None, 0, 5)),
    }))
    return {
        "last_tick": draw.choice((None, {
            "tick_at": at(draw), "covered_until": maybe(draw, at(draw)), "milliseconds": draw.randrange(500), "error": None,
            "kept_since": at(draw),
        })),
        "kept_since": draw.choice((None, at(draw, within=10**6))),
        "ticks": ticks,
        "runs": some(lambda: {
            "rule_id": draw.choice(IDS), "mode": draw.choice(("live", "shadow")), "runner": draw.choice(("live", "shadow")),
            "runs": maybe(draw, draw.randrange(90)), "failed": draw.choice((None, 0, 0, 1, 3)), "ended": draw.choice((None, 0, 0, 1)),
            "append_max_ms": maybe(draw, draw.randrange(40000)), "load_max_ms": maybe(draw, draw.randrange(40000), 0.5),
            "age_max_ms": ms(draw), "delay_max_ms": ms(draw), "last_failure": draw.choice((None, "", "it broke é")),
        }),
        "signals": some(lambda: {
            "rule_id": draw.choice(IDS), "outcome": draw.choice(("sent", "refused", "failed", "sending", None)),
            "detail": detail(draw), "signals": maybe(draw, draw.randrange(1, 4)),
        }),
        "checks": some(lambda: {
            "rule_id": draw.choice(IDS), "mode": draw.choice(("live", "shadow")), "checks": maybe(draw, draw.randrange(1, 5)),
            "differed": draw.choice((None, 0, 0, 1)), "last_difference": draw.choice((None, "bar 3 é")),
        }),
        "deferred": some(lambda: {"rule_id": draw.choice(IDS), "ticks": draw.choice((None, 1, 7))}),
    }


def detail(draw):
    from src.ta_engine.engine import NO_SENDER, NOT_ALONE, NOT_SOURCE, NOT_TAKEN, STALE_FEED, TOO_OLD
    from src.ta_engine.signals import CLOSE_WITH_ENTRY

    return draw.choice((None, "", "another é", CLOSE_WITH_ENTRY, *(
        template.split("{")[0] + draw.choice(("", " x é")) for template in (NOT_ALONE, NOT_SOURCE, TOO_OLD, STALE_FEED, NO_SENDER, NOT_TAKEN))))


def section_of(draw) -> dict:
    section = {}
    for key, choices in (("runner_memory_mb", (256, 512)), ("shadow_runner_memory_mb", (128, 1024)),
                         ("run_timeout_seconds", (5, 30)), ("max_signal_age_seconds", (30, 60)), ("stale_feed_seconds", (20, 90)),
                         ("shadow_seconds_per_tick", (1, 5)), ("monitoring_days", (1, 2, 7, 30)), ("restart_time", ("21:15", "03:00"))):
        if draw.random() < 0.3:
            section[key] = draw.choice(choices)
    return section


def watched(draw):
    from src.ta_engine.settings import TaEngineSettings

    class Mcp:
        shadow_day_ms = draw.choice((500, 2000, 10000))

    section = section_of(draw)
    rules = {key: rule for key, rule in RULES.items() if draw.random() < 0.85}
    states = {key: rule_state(draw) for key in IDS if draw.random() < 0.25}
    zone = draw.choice(("Europe/Paris", "UTC", "America/New_York"))
    question = {"section": section, "shadow_day": Mcp.shadow_day_ms, "rules": rules, "states": states, "zone": zone}
    return question, TaEngineSettings.from_config(Config(section)), Mcp, rules, held(states), zone


@answers(MONITOR, "now", count=40)
def now_panel(draw, count):
    from src.admin.ta_monitor import health_warning, now_answer

    for _ in range(count):
        question, settings, mcp, rules, states, zone = watched(draw)
        state, recent = state_of(draw), recent_of(draw)
        answer = now_answer(state=held(state), settings=settings, mcp_limits=mcp, recent=held(recent), rules=rules, now=NOW,
                            states=states, zone=zone)
        yield {**question, "state": state, "recent": recent, "now": NOW.isoformat(), "want": answer,
               "warning": health_warning(answer["checks"]) or ""}


def measures_of(draw) -> dict:
    def some(make, most: int = 5):
        return [make() for _ in range(draw.choice((0, 0, 1, 2, most)))]

    def spread(*names):
        return {f"{name}_{what}_ms": ms(draw) for name in names for what in ("p50", "p95", "max")}

    times = sorted(draw.sample(range(0, 60), 6))
    starts = iter(sorted(draw.choice((1, 1, 2, 3)) for _ in range(6)))

    def tick(t):
        low = draw.choice((None, 1, 2, next(starts, 3)))
        return {"t": 1774000000 + t * 600, "ticks": draw.randrange(1, 9), "tick_p50_ms": ms(draw), "feed_lag_p50_ms": ms(draw),
                "feed_lag_max_ms": ms(draw), "restarted": draw.choice((None, False, False, True)), "runner_starts_min": low,
                "runner_starts_max": None if low is None else low + draw.choice((0, 0, 1))}

    return {
        "kept_since": draw.choice((None, at(draw, within=10**6))),
        "ticks": [tick(t) for t in times[: draw.randrange(7)]],
        "runs_by_bucket": some(lambda: {"t": 1774000000, "rule_id": draw.choice(IDS), "run_p50_ms": ms(draw), "run_p95_ms": ms(draw),
                                        "delay_p50_ms": ms(draw), "delay_max_ms": ms(draw), "runs": 3}),
        "signals_by_bucket": some(lambda: {"t": 1774000000, "signals": draw.randrange(5)}, 2),
        "rules": [{
            "rule_id": key, "runs": maybe(draw, 9), "loads": maybe(draw, 1), "continued": maybe(draw, 7), "failed": maybe(draw, 1),
            "ended": maybe(draw, 0), "asks": maybe(draw, 2), "pinets_avg_ms": ms(draw), "load_max_ms": maybe(draw, 120),
            "bars_max": maybe(draw, 1500), "age_max_ms": ms(draw), "last_run_at": maybe(draw, at(draw)),
            "last_failure": draw.choice((None, "é")), **spread("run", "delay"),
        } for key in IDS if draw.random() < 0.3],
        "deferred": some(lambda: {"rule_id": draw.choice(IDS), "ticks": draw.choice((None, 2))}),
        "checks": some(lambda: {
            "rule_id": draw.choice(IDS), "checks": maybe(draw, 2), "differed": draw.choice((None, 0, 1)),
            "check_max_ms": maybe(draw, draw.randrange(5000)), "last_difference": draw.choice((None, "", "bar é")),
        }),
        "left_continued": some(lambda: {
            "rule_id": draw.choice(IDS), "at": maybe(draw, at(draw, within=86400), 0.1), "why": draw.choice((None, "é")),
            "cause": draw.choice((None, "heap", "differed", "runner", "other")),
        }),
        "signals": some(lambda: {
            "rule_id": draw.choice(IDS), "mode": draw.choice(("live", "shadow")), "outcome": draw.choice(("sent", "refused", "failed", "sending", "shadow", None)),
            "detail": detail(draw), "signals": maybe(draw, draw.randrange(1, 4)), "late": draw.choice((None, 0, 1)),
        }, 8),
        "steps": some(lambda: {"step": draw.choice(("engine", "sent", "received", "decided", "ordered", "filled", "total", "other")),
                               "signals": maybe(draw, 3), "p50": ms(draw), "p95": ms(draw), "max": ms(draw)}),
        "slowest": some(lambda: {
            "signal_uuid": draw.choice((None, "aaaaaaaa-bbbb-4ccc-8ddd-000000000001")), "ta_signal_id": draw.choice((None, 7)),
            "rule_id": draw.choice(IDS), "rule_name": "é", "action": "long", "bar_closed_at": maybe(draw, at(draw)), "total_ms": ms(draw),
            "to_position": draw.choice((None, False, True)), "trader_outcome": draw.choice((None, "executed")),
            "position_id": draw.choice((None, "1")),
        }, 3),
        "trader": some(lambda: {"outcome": draw.choice((None, "executed", "refused", "failed", "ignored", "superseded", "other")),
                                "reason": draw.choice((None, "Outside é")), "signals": maybe(draw, draw.randrange(1, 3))}),
        "results": [{
            "rule_id": key, "positions": maybe(draw, 3), "open": maybe(draw, 1), "won": maybe(draw, 2), "lost": maybe(draw, 0),
            "profit_loss": maybe(draw, draw.choice((0, 2.675, -12.005, draw.uniform(-50, 50)))),
            "average_percent": maybe(draw, draw.choice((1.0005, -3.3335, draw.uniform(-9, 9)))),
        } for key in IDS if draw.random() < 0.2],
    }


@answers(MONITOR, "page", count=25)
def page(draw, count):
    from src.admin.ta_monitor import BUCKET_SECONDS, PERIOD_HOURS, bucket_of, period_answer, period_bounds, period_of, periods

    for i in range(count):
        question, settings, mcp, rules, states, zone = watched(draw)
        days = draw.choice((1, 2, 3, 7, 30, 45))
        hours = draw.choice((*PERIOD_HOURS, days * 24, 5, 0, -1))
        chosen = said(period_of, hours, days)
        if "error" in chosen:
            yield {**question, "days": days, "hours": hours, "periods": periods(days), "refused": True}
            continue
        hours = chosen["want"]
        bucket = bucket_of(hours)
        start, end = period_bounds(NOW, hours, bucket)
        rule = draw.choice((None, None, "r1", "gone"))
        state, rows = state_of(draw), measures_of(draw)
        answer = period_answer(hours=hours, days=days, bucket=bucket, start=start, end=end, rule_id=rule, state=held(state),
                               settings=settings, mcp_limits=mcp, rows=held(rows), rules=rules, states=states)
        yield {**question, "days": days, "hours": hours, "asked": chosen["want"], "periods": periods(days), "bucket": bucket,
               "start": start.isoformat(), "end": end.isoformat(), "rule": rule, "state": state, "measures": rows,
               "want": answer}
