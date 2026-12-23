"""
How what runs is watched against its backtest: what ``internal/admin/edgewatch`` and its neighbours must answer.

A question is a JSON text, so that a whole number stays one and a float keeps every bit; an answer is a JSON text too,
or its digest when it is long (a model holds some thousands of figures).
"""

import hashlib
import json
from datetime import date, datetime, timedelta, timezone
from statistics import fmean

from conformance.reference import answers

EDGE = "internal/admin/edgewatch"


def text(value) -> str:
    return json.dumps(value)


def digest(value) -> str:
    return hashlib.sha256(text(value).encode()).hexdigest()


def a_result(draw, mean: float, spread: float) -> float:
    """A trade's result in percent: often round, sometimes nothing at all, rarely a negative zero."""
    chance = draw.random()
    if chance < 0.03:
        return 0.0
    if chance < 0.04:
        return -0.0
    if chance < 0.3:
        return float(draw.choice((-7, -3, -0.5, 0.5, 2, 4)))
    return round(draw.gauss(mean, spread), 2)


def a_reference(draw) -> dict:
    """A run's days, trades and random entries, of every size around the thresholds."""
    days_count = draw.choice((0, 1, 9, 10, 11, 14, 19, 20, 25, 40, 59, 60, 70))
    per_day = draw.choice((0, 0.3, 1, 1.5, 2, 3.5, 6))
    mean = draw.choice((-1.0, 0.0, 0.3, 0.6, 1.5, 4.0))
    spread = draw.choice((0.2, 1.0, 3.0, 8.0))
    same = draw.random() < 0.06  # every trade the same: no spread
    days, trades = [], []
    for number in range(days_count + draw.randint(0, 2)):
        day = (date(2026, 10, 12) + timedelta(days=number)).isoformat()
        status = "tested" if number < days_count else draw.choice(("closed", "no_turbos", "no_bars"))
        days.append({"day": day, "status": status})
        many = int(per_day) + (1 if draw.random() < per_day - int(per_day) else 0)
        if per_day and draw.random() < 0.2:
            many = draw.randint(0, many + 3)
        for index in range(many):
            trade = {"day": day, "performance_percent": 1.25 if same else a_result(draw, mean, spread),
                     "exit": {"filled_at": f"{day}T{draw.randint(10, 14)}:{draw.choice((0, 0, 30)):02d}:00+00:00"}}
            chance = draw.random()
            if chance < 0.02:
                trade["performance_percent"] = None
            elif chance < 0.04:
                trade["exit"] = draw.choice((None, {}, {"filled_at": None}))
            elif chance < 0.05:
                trade["day"] = "2031-01-01"
            elif chance < 0.06:
                trade["performance_percent"] = draw.randint(-5, 5)
            trades.append(trade)
    draw.shuffle(trades)
    chance = draw.random()
    if chance < 0.15:
        baseline = draw.choice((None, {}, {"totals": None, "trades": None}, {"totals": [None, 3.0], "trades": [4, 0]}))
    else:
        entries = max(1, len(trades))
        lower = draw.choice((-3.0, -1.0, -0.3, -0.01, 0.0, 0.5, 3.0))
        baseline = {
            "totals": [None if draw.random() < 0.05 else
                       draw.choice((-150.0, round(draw.gauss((mean + lower) * entries, spread * 3), 2))) if draw.random() < 0.1
                       else round(((1 + (mean + lower) / 100) ** entries - 1) * 100 + draw.gauss(0, spread), 2)
                       for _ in range(draw.randint(1, 9))],
            "trades": [0 if draw.random() < 0.05 else entries + draw.randint(-2, 2) * (entries > 2) for _ in range(9)],
        }
    return {"days": days, "trades": trades, "baseline": baseline, "mean": mean, "spread": spread}


def a_track(draw, reference: dict, horizon: int) -> list[float]:
    count = draw.choice((0, 1, 5, 9, 10, 11, 19, 20, 21, 35, 50, 51, 57, 60, 61, 120, horizon, horizon + 1, 213))
    mean = reference["mean"] + draw.choice((0, 0, 0, -0.5, -2, -5, 0.5, 3)) * max(1, reference["spread"] / 2)
    spread = reference["spread"] * draw.choice((0.3, 1, 1, 2))
    results = [a_result(draw, mean, spread) for _ in range(count)]
    if count > 8 and draw.random() < 0.15:
        start = draw.randrange(count - 8)
        results[start:start + 8] = [-abs(result) - 0.1 for result in results[start:start + 8]]
    return results


def a_setting(draw):
    return draw.choice((0, 1, 1.0, 5, 5.0, True, False, "22:00", [], ["a"], None, 0.5))


def settings_pair(draw):
    from src.admin.edge_watch import SHAPING_FIELDS

    if draw.random() < 0.1:
        return draw.choice((None, {})), draw.choice((None, {}, {"max_day_loss": 1}))
    names = list(SHAPING_FIELDS) + ["capital", "slippage", "pause_below_balance_eur", "pause_after_drawdown_percent"]
    reference = {name: a_setting(draw) for name in names if draw.random() < 0.8}
    live = {name: (value if draw.random() < 0.85 else a_setting(draw)) for name, value in reference.items() if draw.random() < 0.9}
    live.update({name: a_setting(draw) for name in names if name not in reference and draw.random() < 0.2})
    return reference, live or {"capital": 1}


def judged(ew, model, draw, reference, differ):
    """One track of ``model`` judged, and all that follows from the verdict."""
    horizon = (model or {}).get("horizon") or 60
    results = a_track(draw, reference, horizon)
    tested = None
    if draw.random() < 0.25:
        tested = results[draw.randint(0, len(results)):]
    judgement = ew.judge(model, results, tested=tested, settings_differ=differ)
    refusal = ew.guard_refusal(judgement)
    assert ew.should_pause(judgement) == (refusal is None)
    asked = {"results": results, "tested": tested, "differ": differ}
    want = {"judgement": digest(judgement), "verdict": judgement["verdict"], "reasons": judgement["reasons"],
            "summary": digest(ew.summary(judgement)), "guard": refusal or "", "unmet": ew.readiness_unmet(judgement),
            "said": ew.said("the live trades", judgement)}
    return asked, want


@answers(EDGE, "models", count=14)
def models(draw, count):
    from src.admin import edge_watch as ew
    from src.backtest.settings import from_config  # noqa: F401  (the settings' names are those of its fields)

    assert ew.readiness_unmet(None)
    for number in range(count):
        reference = a_reference(draw)
        run_id = f"run-{draw.randrange(10**9)}-é" if draw.random() < 0.1 else f"20261111-{draw.randrange(10**6):06d}-{number:x}"
        options = {"paths": draw.choice((1, 7, 40, 100)), "h1_paths": draw.choice((1, 5, 30, 60)),
                   "alpha": draw.choice((0.05, 0.05, 0.05, 0.3, 1.0))}
        if number % 13 == 1:
            options = {}  # as the admin draws it
        blocks = ew.day_blocks(reference["days"], reference["trades"])
        model = ew.build_model(blocks, reference["baseline"], run_id=run_id, **options)
        tracks = []
        for _ in range(draw.randint(3, 7)):
            differ = draw.choice((None, None, [], ["day_profit_target"], ["a", "b", "c", "d", "e"]))
            tracks.append(judged(ew, None if draw.random() < 0.04 else model, draw, reference, differ) + (None,))
        asked = {"days": reference["days"], "trades": reference["trades"], "baseline": reference["baseline"],
                 "run_id": run_id, "options": options, "tracks": [track[0] for track in tracks],
                 "none": [track[1]["judgement"] == digest(ew.judge(None, track[0]["results"], tested=track[0]["tested"],
                                                                   settings_differ=track[0]["differ"])) for track in tracks]}
        yield {"in": text(asked), "blocks": digest(blocks), "model": digest(model), "usable": model["usable"],
               "tracks": [text(track[1]) for track in tracks]}


@answers(EDGE, "settings", count=60)
def settings_differ(draw, count):
    from src.admin import edge_watch as ew

    for _ in range(count):
        reference, live = settings_pair(draw)
        yield {"in": text({"reference": reference, "live": live}), "want": text(ew.settings_differ(reference, live))}


@answers(EDGE, "cusum", count=4)
def near_thresholds(draw, count):
    """Judgements on made-up models, so that every figure stands on each side of its bound."""
    from src.admin import edge_watch as ew

    for _ in range(count):
        reference = a_reference(draw)
        reference["days"] = reference["days"] + [{"day": f"2027-01-{n:02d}", "status": "tested"} for n in range(1, 21)]
        reference["trades"] += [{"day": f"2027-01-{n:02d}", "performance_percent": a_result(draw, reference["mean"], reference["spread"]),
                                 "exit": {"filled_at": "x"}} for n in range(1, 21)]
        options = {"paths": 40, "h1_paths": 20, "alpha": 0.05}
        blocks = ew.day_blocks(reference["days"], reference["trades"])
        model = ew.build_model(blocks, reference["baseline"], run_id="near", **options)
        tracks = [judged(ew, model, draw, reference, draw.choice((None, ["x"]))) for _ in range(14)]
        asked = {"days": reference["days"], "trades": reference["trades"], "baseline": reference["baseline"],
                 "run_id": "near", "options": options, "tracks": [track[0] for track in tracks], "none": []}
        yield {"in": text(asked), "blocks": digest(blocks), "model": digest(model), "usable": model["usable"],
               "tracks": [text(track[1]) for track in tracks]}


@answers(EDGE, "edges", count=4)
def edges(draw, count):
    """References that are too even, too poor or too odd to be drawn from as the others, and tracks past their cones."""
    from src.admin import edge_watch as ew

    days = [{"day": (date(2026, 10, 12) + timedelta(days=n)).isoformat(), "status": "tested"} for n in range(20)]
    kinds = (
        # Every trade the same: nothing to draw from.
        (lambda n: 1.25, {"totals": [5.0], "trades": [20]}, {}),
        # No random entries to set the edge against.
        (lambda n: (-1) ** n * 2.0 + 0.5, None, {"paths": 40, "h1_paths": 20}),
        # A threshold of nothing: every path a loser, the test never above zero.
        (lambda n: 3.0 + (n % 3), {"totals": [-30.0, -20.0], "trades": [40, 40]}, {"paths": 7, "h1_paths": 5, "alpha": 1.0}),
        # Losses mostly, and random entries that do worse still.
        (lambda n: 1.0 if n % 5 == 0 else -2.0, {"totals": [-90.0], "trades": [40]}, {"paths": 100, "h1_paths": 30}),
    )
    for number in range(count):
        result, baseline, options = kinds[number % len(kinds)]
        trades = [{"day": days[n // 2]["day"], "performance_percent": result(n), "exit": {"filled_at": f"{n:03d}"}}
                  for n in range(40)]
        blocks = ew.day_blocks(days, trades)
        model = ew.build_model(blocks, baseline, run_id=f"edge-{number}", **options)
        reference = {"mean": fmean(t["performance_percent"] for t in trades), "spread": 2.0}
        tracks = [judged(ew, model, draw, reference, None) for _ in range(8)]
        for results in ([50.0] * 70, [-9.0] * 70, [0.0] * 420, [result(n) for n in range(500)], [-0.0, 2.0] * 6):
            judgement = ew.judge(model, results)
            refusal = ew.guard_refusal(judgement)
            tracks.append(({"results": results, "tested": None, "differ": None},
                           {"judgement": digest(judgement), "verdict": judgement["verdict"], "reasons": judgement["reasons"],
                            "summary": digest(ew.summary(judgement)), "guard": refusal or "",
                            "unmet": ew.readiness_unmet(judgement), "said": ew.said("the live trades", judgement)}))
        asked = {"days": days, "trades": trades, "baseline": baseline, "run_id": f"edge-{number}", "options": options,
                 "tracks": [track[0] for track in tracks], "none": []}
        yield {"in": text(asked), "blocks": digest(blocks), "model": digest(model), "usable": model["usable"],
               "tracks": [text(track[1]) for track in tracks]}


# ── the signals side by side ──

COMPARED = "internal/admin/compared"
LIVE_CHECK = "internal/admin/livecheck"
ACTIONS = ("long", "short", "close-position", "close-long", "close-short", "message", None)
BASE = datetime(2026, 10, 26, 7, 0, tzinfo=timezone.utc)  # the week Europe changes its clocks


def stamp(seconds: float) -> str:
    return (BASE + timedelta(seconds=seconds)).isoformat()


@answers(COMPARED, "compare", count=60)
def comparisons(draw, count):
    from src.admin.ta_compare import compare, default_tolerance

    frames = ("10S", "45S", "1", "5", "60", "1440", "1441", "5S", "0", "01", "x", "86400S", "86410S", "10s", "")
    for _ in range(count):
        bars = draw.choice(({"type": "range", "range": 60}, {"type": "time", "timeframe": draw.choice(frames)}, {}))
        tolerance = draw.choice((default_tolerance(bars), 0, 30, 60, 120))
        sides = []
        for moment in ("bar_time", "signal_timestamp"):
            rows = []
            for number in range(draw.randint(0, 9)):
                at = draw.choice((0, 30, 60, 90, 120, 150, 180, 600)) + draw.choice((0, 0, 0.5, 1.5, 0.000001))
                row = {moment: None if draw.random() < 0.1 else stamp(at), "action": draw.choice(ACTIONS), "n": number}
                if draw.random() < 0.05:
                    del row["action"]
                rows.append(row)
            sides.append(rows)

        def read(rows, column):
            return [{**row, column: row[column] and datetime.fromisoformat(row[column])} for row in rows]

        found = compare(read(sides[0], "bar_time"), read(sides[1], "signal_timestamp"), tolerance)
        yield {"in": text({"bars": bars, "wata": sides[0], "tradingview": sides[1], "tolerance": tolerance}),
               "default": default_tolerance(bars), "want": json.dumps(found, default=lambda value: value.isoformat())}


# ── the live check ──

def maybe(draw, value, chance=0.08):
    return None if draw.random() < chance else value


def a_price(draw):
    return draw.choice((None, 0, 0.0, 4.5, 5, "5.25", "x", True, round(draw.uniform(1, 20), 2), round(draw.uniform(1, 20), 2)))


def a_percent(draw):
    return draw.choice((None, 0.0, 0, -0.0, round(draw.gauss(0.3, 4), 2), round(draw.gauss(0.3, 4), 2), -7, 12.5))


def good(draw, low=1.0, high=20.0):
    return round(draw.uniform(low, high), 2) if draw.random() < 0.92 else a_price(draw)


class ADay:
    """One day's signals as the four paths saw them: most alike, some missing, some at another bar, some otherwise."""

    def __init__(self, draw, day_number: int, present=None, measured=0.8, closed=0.92):
        self.draw, self.measured, self.closed = draw, measured, closed
        start = day_number * 86400
        taken: set[int] = set()
        self.run = {name: ([], []) for name in ("backtest", "calibrated", "paper")}
        self.rows, self.positions, self.ledger = [], [], []
        drawn = [name for name in ("backtest", "calibrated", "paper", "live") if draw.random() < 0.75]
        self.present = present or drawn or ["live"]
        for number in range(draw.randint(0, 7)):
            at = start + draw.randrange(0, 30) * draw.choice((60, 300)) + draw.choice((0, 0, 0, 10))
            while at in taken:
                at += 10
            taken.add(at)
            action = draw.choice(("long", "short", "long", "short", "close-position", "close-long", "close-short", "message"))
            title = draw.choice(("In Long", "In Short", "Out", "é|x"))
            later = at
            if draw.random() < 0.3:  # the engine raised it at another bar than the replay
                later = at + draw.choice((-120, -60, -30, 30, 60, 120, 600))
                while later in taken:
                    later += 1
                taken.add(later)
            uic = draw.choice((101, 101, 101, 102, None, 101.0))
            for name in ("backtest", "calibrated", "paper"):
                seen = draw.random() < 0.8
                if seen:
                    self.run_signal(name, number, later if name == "paper" else at, action, title, uic)
            if draw.random() < 0.8:
                self.live_signal(number, later, action, title, uic)

    def run_signal(self, name, number, at, action, title, uic):
        draw = self.draw
        signals, trades = self.run[name]
        identity = draw.choice((f"s{number}", number, float(number))) if draw.random() < 0.95 else None
        record = {"id": identity, "action": action, "bar_time": maybe(draw, stamp(at).replace("+00:00", draw.choice(("Z", "+00:00", ""))), 0.03),
                  "bar_closed_at": stamp(at + 60) if draw.random() < self.closed else None, "alert": maybe(draw, {"title": maybe(draw, title, 0.03)}, 0.03),
                  "fate": draw.choice(("traded", "refused", None)), "reason": draw.choice((None, "Outside trading hours")),
                  "rule": draw.choice((None, "market_hours")), "arrived_at": maybe(draw, stamp(at + 62.5)),
                  "decided_at": maybe(draw, stamp(at + 63.4)), "trade_id": draw.choice((None, f"t{number}"))}
        signals.append(record)
        if draw.random() < 0.04:
            signals.append(dict(record, fate="twice"))
        for twice in range(2 if draw.random() < 0.08 else 1):
            if draw.random() < 0.75:
                entry = {"decided_at": stamp(at + 63), "filled_at": maybe(draw, stamp(at + 64.7)), "price": good(draw)}
                exit_ = {"filled_at": maybe(draw, stamp(at + 600)), "price": good(draw), "reason": draw.choice(
                    (None, "", "Performance (Stoploss (-15%) hit at -16.2%)", "Explicit Close (All)", "other")),
                    "group": draw.choice((None, "", "Stop-loss"))}
                if draw.random() < 0.8:
                    exit_["bid"] = good(draw) if draw.random() < 0.9 else None
                trade = {"id": f"t{number}-{twice}", "signal_id": identity if draw.random() < 0.9 else draw.choice(("none", number)),
                         "direction": action, "turbo": maybe(draw, {"uic": uic, "description": "US100 TURBO"}, 0.03),
                         "entry": maybe(draw, entry, 0.03), "exit": maybe(draw, exit_, 0.05), "performance_percent": a_percent(draw),
                         "max_performance_percent": a_percent(draw), "min_performance_percent": a_percent(draw),
                         "units": draw.choice((None, 100)), "flags": draw.choice((None, [], ["carried"]))}
                trades.append(trade)

    def live_signal(self, number, at, action, title, uic):
        draw = self.draw
        position = f"p{number}" if draw.random() < 0.8 else number
        trader = None
        if draw.random() < 0.75:
            trader = {"decided_at": maybe(draw, stamp(at + 64)), "outcome": draw.choice(("traded", "traded", "refused", None)),
                      "reason": draw.choice((None, "Cooldown")), "position_id": maybe(draw, position, 0.2)}
        row = {"id": number + 1, "bar_time": maybe(draw, stamp(at), 0.03), "bar_closed_at": maybe(draw, stamp(at + 60)),
               "alert_title": maybe(draw, title, 0.03), "action": action, "mode": draw.choice(("live", "live", "live", "shadow")),
               "outcome": draw.choice(("sent", "sent", "refused", "failed", "shadow", "other", None)),
               "raised_at": maybe(draw, stamp(at + 60.04)), "sent_at": maybe(draw, stamp(at + 60.26)),
               "http_status": draw.choice((None, 0, 500)), "detail": draw.choice((None, "", "x" * 320, "Not alone")),
               "signal_uuid": draw.choice((None, "0f8fad5b-d9cb-469f-a165-70867728950e", "not-one")), "trader": trader}
        self.rows.append(row)
        if draw.random() < 0.05:
            self.rows.append(dict(row, id=number + 100, raised_at=draw.choice((None, stamp(at + 59)))))
        if draw.random() < 0.85:
            self.positions.append({
                "position_id": position, "action": action, "instrument_uic": uic, "instrument_name": "US100 TURBO",
                "execution_time_open": stamp(at + 64.6), "execution_time_close": maybe(draw, stamp(at + 640)),
                "position_open_price": good(draw), "position_close_price": good(draw),
                "position_total_performance_percent": a_percent(draw), "position_max_performance_percent": a_percent(draw),
                "position_min_performance_percent": a_percent(draw),
                "position_close_reason": draw.choice((None, "SaxoAPI", "Performance (Takeprofit hit)"))})
        if draw.random() < self.measured:
            figure = lambda: draw.choice((None, 0.0, round(draw.uniform(-1, 3), 2), round(draw.uniform(0, 3), 3)))
            self.ledger.append({"position_id": str(position), "signal_to_received": figure(), "received_to_order": figure(),
                                "price_decided": draw.choice((None, 6.1, round(draw.uniform(1, 20), 2))), "ask_decided": figure(),
                                "decided_on": draw.choice((None, "Saxo's quote")), "entry_slippage_percent": figure(),
                                "exit_slippage_percent": figure(), "delay_percent": figure()})

    def tracks(self, lc):
        found = {name: lc.run_track(*self.run[name]) for name in self.present if name != "live"}
        if "live" in self.present:
            found["live"] = lc.live_track(self.rows, self.positions, self.ledger)
        return found

    def asked(self, day_number):
        return {"day": (date(2026, 10, 26) + timedelta(days=day_number)).isoformat(), "present": self.present,
                "run": {name: {"signals": signals, "trades": trades} for name, (signals, trades) in self.run.items()},
                "rows": self.rows, "positions": self.positions, "ledger": self.ledger}


@answers(LIVE_CHECK, "days", count=9)
def days(draw, count):
    from src.admin import live_check as lc
    from src.admin.live_check_service import _gap, _without_keys

    # A case in three is made for what the drawn ones reach seldom: no ledger, no time of close, two tracks alone.
    made = ({"present": ["paper", "live"], "measured": 0.0}, {"present": ["backtest", "paper"], "closed": 0.0},
            {"present": ["backtest", "calibrated"]})
    for index in range(count):
        asked, answered, whole = [], [], []
        for day_number in range(draw.choice((1, 1, 2, 4))):
            day = ADay(draw, day_number, **(made[index % 9 // 3] if index % 3 == 0 else {}))
            tolerance = draw.choice((0, 30, 120, 120, 600))
            closes = day_number * 86400
            starts = [(BASE + timedelta(seconds=closes + draw.choice((-60, 0, 100, 3000, 20000, 90000)))).timestamp()
                      for _ in range(draw.choice((0, 0, 1, 2)))]
            kept = draw.choice((None, (BASE + timedelta(seconds=closes - 10)).timestamp(), (BASE + timedelta(seconds=closes + 4000)).timestamp()))
            found = day.tracks(lc)
            compared = lc.day_comparison(date.fromisoformat(day.asked(day_number)["day"]), found, tolerance,
                                         engine_starts=starts, kept_since=kept)
            whole.append(compared)
            asked.append({**day.asked(day_number), "tolerance": tolerance, "starts": starts, "kept": kept})
            live_trades = list(found["live"]["trades"].values()) if "live" in found else []
            missing = draw.choice(([], ["order times"], ["purchases", "sales"]))
            balance = draw.choice((None, 0.0, -5.0, 21.82, 1234.567))
            template = draw.choice(({}, {"signal_delay_seconds": 2, "execution": "fixed", "capital": 1000},
                                    {"signal_delay_seconds": 1.3, "execution": "measured", "capital": 21.82}))
            factor = draw.choice((1, 1, 5, 12))  # enough live entries, or too few
            calibration = lc.calibration(live_trades * factor, samples_missing=missing, balance=balance, template=template)
            asked[-1].update(missing=missing, balance=balance, template=template, factor=factor)
            answered.append({"day": digest(compared), "gap": _gap(compared), "bridge": digest(_without_keys(compared["bridge"])),
                             "calibration": text(calibration), "changes": text(lc.changes_of(calibration))})
        yield {"in": text(asked), "days": [text(one) for one in answered], "summary": text(lc.summary(whole))}


def a_strategy(draw):
    """A rule, and a run of it with a few things changed."""
    rule = {"script": {"id": "a1", "version": 3, "sha256": "abc"}, "libraries": [{"name": "lib", "sha256": "l1"}, {"name": "B", "sha256": "l2"}],
            "asset": {"provider": "capital", "key": "US100"}, "side": "mid", "bars": {"type": "range", "range": 60},
            "alerts": [{"title": "In Long", "action": "long"}, {"title": "Out", "action": "close-position"}],
            "inputs": [{"id": "in_0", "value": 14}, {"id": "in_1", "value": "close"}, {"id": "in_2", "value": True},
                       {"id": "in_3", "value": [1, {"b": 2, "a": 1.5}]}, {"id": "in_4", "value": None}]}
    ran = json.loads(json.dumps(rule))
    changes = {
        "script": lambda: (ran["script"] or {}).update(draw.choice(({"sha256": "def"}, {"sha256": None}, {"id": "zz", "version": 1}))),
        "noscript": lambda: (ran.update(script=None), rule.update(script=draw.choice((None, rule["script"])))),
        "libraries": lambda: ran.update(libraries=draw.choice((None, [], [{"name": "lib", "sha256": "l9"}],
                                                               [{"name": "B", "sha256": "l2"}, {"name": "C", "sha256": "1"}, {"sha256": "x"}, 5],
                                                               {"lib": "l1", "B": "l2"}))),
        "nolibraries": lambda: (ran.update(libraries=None), rule.update(libraries=[])),
        "asset": lambda: ran.update({draw.choice(("asset", "side", "bars")): "other"}),
        "bars": lambda: ran.update(bars={"range": 60.0, "type": "range"}),
        "alerts": lambda: ran.update(alerts=draw.choice(([], rule["alerts"][:1], [{"title": "In Long", "action": "short"}]))),
        "inputs": lambda: ran.update(inputs=draw.choice(([], [{"id": "in_0", "value": 20}, {"id": "in_3", "value": [2]}],
                                                         [{"id": "in_0", "value": 14.0}, {"id": "in_2", "value": 1}],
                                                         {"in_0": 14, "in_9": 2.5}, [{"id": "in_1", "value": "é'"}, {"id": "in_7", "value": 1}]))),
    }
    for name in draw.sample(sorted(changes), draw.randint(0, 3)):
        changes[name]()
    if draw.random() < 0.3:
        rule["history_days"] = draw.choice((0, 3, 5.0, None))
    settings = draw.choice(({}, {"history_days": 3}, {"history_days": 1.0}, {"history_days": 2}, {"history_days": None}))
    request = draw.choice(({"source": {"kind": "pine", "rule": ran}},) * 9 + ({"source": {"kind": "journal"}}, {}))
    return rule, request, settings, draw.choice((1, 3, 1.0))


@answers(LIVE_CHECK, "strategy", count=90)
def strategies(draw, count):
    from src.admin.live_check import same_strategy

    for _ in range(count):
        rule, request, settings, history = a_strategy(draw)
        yield {"in": text({"rule": rule, "request": request, "settings": settings, "history": history}),
               "want": text(same_strategy(rule, request, settings, history))}


@answers(LIVE_CHECK, "moments", count=60)
def moments(draw, count):
    from src.admin.live_check import iso, moment, number

    values = [None, True, 0, 1.5, 2.5, -0.5, 1792999999.5, "2026-10-25T02:30:00", "2026-10-25T02:30:00Z", "2026-10-25 02:30:00.5+01:00",
              "2026-10-25", "x", "", [1], "1.5", " 2 ", "1e3", "inf", "nan", "0x1p3", "1_0", "1_0_0", "1__0", float("inf"), float("nan"), 1e10]
    for index in range(count):
        value = values[index] if index < len(values) else draw.choice(values + [stamp(draw.uniform(-1e6, 1e6))])
        found = moment(value)
        yield {"in": text([value]), "moment": None if found is None else found.hex(), "iso": iso(value), "number": text(number(value))}


@answers(LIVE_CHECK, "split", count=80)
def splits(draw, count):
    from src.admin.live_check import same_turbo_split

    for _ in range(count):
        price = lambda: draw.choice((None, 0.0, round(draw.uniform(1, 20), 2), round(draw.uniform(1, 20), 2),
                                     round(draw.uniform(1, 20), 2), draw.uniform(1, 20)))
        paper = {"result": round(draw.gauss(0, 4), 2), "entry_price": price(), "exit_price": price()}
        live = {"result": round(draw.gauss(0, 4), 2), "entry_price": price(), "decided_price": price()}
        yield {"in": text({"paper": paper, "live": live}), "want": text(same_turbo_split(paper, live))}


@answers(LIVE_CHECK, "calibration", count=40)
def calibrations(draw, count):
    from src.admin.live_check import calibration, changes_of

    for index in range(count):
        figure = lambda low, high: draw.choice((None, round(draw.uniform(low, high), 1), round(draw.uniform(low, high), 3), 0.0))
        trades = [{"order_seconds": figure(-1, 4), "entry_slippage_percent": figure(-2, 2), "exit_slippage_percent": figure(-2, 2)}
                  for _ in range(index if index < 14 else draw.randint(0, 30))]
        missing = draw.choice(([], [], ["order times"], ["purchases", "sales"]))
        balance = draw.choice((None, 0.0, -5.0, 21.82, 1234.567, 100.005))
        template = draw.choice(({}, {"signal_delay_seconds": 2, "execution": "fixed", "capital": 1000},
                                {"signal_delay_seconds": 1.3, "execution": "measured", "capital": 21.82},
                                {"signal_delay_seconds": None, "capital": 100.0}))
        found = calibration(trades, samples_missing=missing, balance=balance, template=template)
        yield {"in": text({"trades": trades, "missing": missing, "balance": balance, "template": template}),
               "want": text(found), "changes": text(changes_of(found))}


# ── a run's settings applied to WATA ──

TO_LIVE = "internal/admin/tolive"


def a_config(draw):
    config = json.loads(open("etc/config_example.json", encoding="utf-8").read())
    trade = config["trade"]
    config = {"trade": trade, "logging": {"level": "INFO"}}
    rules = {rule["rule_type"]: rule for rule in trade["rules"]}
    for kind in ("market_hours", "risk_management", "day_trading", "signal_validation"):
        if draw.random() < 0.08:
            trade["rules"].remove(rules[kind])
    if draw.random() < 0.45:
        news = {"minutes_before": draw.choice((5, 30)), "minutes_after": 10, "minutes_after_fomc": 60,
                "flatten_minutes_before": draw.choice((0, 5))}
        if draw.random() < 0.5:
            news["events"] = draw.choice((["FOMC"], ["CPI", "PPI"], ["FOMC", "CPI", "NFP", "PCE"]))
        trade["rules"].append({"rule_name": "macro_news", "rule_type": "macro_news", "rule_config": news})
    if "market_hours" in rules and draw.random() < 0.4:
        rules["market_hours"]["rule_config"]["timezone"] = "America/New_York"
    for section in ("ta_engine", "position_sizing", "position_management", "buying_power"):
        if draw.random() < 0.15:
            trade["config"].pop(section, None)
    return config


def another(draw, field, held):
    """A value a run could hold for a setting: mostly another, sometimes one config.json would not take."""
    if field.kind == "boolean":
        return not held if draw.random() < 0.9 else held
    if field.kind == "time":
        return draw.choice(("00:00", "13:30", "21:55", held))
    if field.kind == "choice":
        return draw.choice(field.choices)
    low, high = float(field.least or 0), float(field.most or 100)
    value = draw.choice((low, high, high + 1, low - 1, (held or 0) + 1, held, round(draw.uniform(low, min(high, low + 100)), 1),
                         float(draw.randint(int(low), int(min(high, low + 100))))))
    return int(value) if field.kind == "integer" and draw.random() < 0.5 else value


@answers(TO_LIVE, "apply", count=16)
def applications(draw, count):
    from src.admin import run_to_live
    from src.admin.errors import InvalidRequest
    from src.backtest.settings import FIELDS, from_config

    for _ in range(count):
        config = a_config(draw)
        live = from_config(config).to_dict()
        settings = dict(live)
        changed = {}
        share = draw.choice((0.03, 0.15, 0.5))
        for field in FIELDS:
            if draw.random() < share or field.name.startswith("news") and draw.random() < 0.35:
                settings[field.name] = another(draw, field, settings.get(field.name))
                if draw.random() < 0.6:
                    changed[field.name] = settings[field.name]
            if draw.random() < 0.01:
                settings.pop(field.name, None)
        if draw.random() < 0.08:
            for name in run_to_live.NEWS_EVENTS:
                settings[name] = False
            settings["news_window"] = True
        if draw.random() < 0.6:
            settings["market_timezone"] = draw.choice(("trading", "trading", "America/New_York", "Europe/London"))
        run_file = {"settings": settings, "changed": changed}
        found = run_to_live.differences(run_file, config)
        names = [row["setting"] for row in found["differences"]]
        choices = [[row["setting"] for row in found["differences"] if row["apply"]]]
        if names:
            choices.append(draw.sample(names, draw.randint(1, len(names))) + draw.choice(([], [names[0]], ["nothing", "x"])))
            choices.append(names)
        choices.append([])
        applied = []
        for chosen in choices:
            try:
                applied.append({"chosen": chosen, "placed": digest(run_to_live.placed(run_file, config, chosen)),
                                "said": run_to_live.said(found["differences"], chosen)})
            except KeyError:  # a run without one of the window's minutes: Python fails
                applied.append({"chosen": chosen, "failed": True, "said": run_to_live.said(found["differences"], chosen)})
            except InvalidRequest as refused:
                applied.append({"chosen": chosen, "refused": str(refused), "said": run_to_live.said(found["differences"], chosen)})
        yield {"in": text({"run": run_file, "config": config, "live": live}), "found": text(found), "applied": text(applied)}


# ── a run's pace over the days to come ──

PROJECTION = "internal/admin/projection"


@answers(PROJECTION, "nyse", count=90)
def nyse(draw, count):
    from src.admin.us_market_rules import nyse_days

    for year in (1999, 2100, 2199, 2285, *range(2010, 2010 + count - 4)):
        days = nyse_days(year)
        yield {"year": year, "days": [f"{day.isoformat()} {found.kind} {found.close_new_york} {found.name}"
                                      for day, found in days.items()]}


def a_run_of_days(draw):
    start = draw.choice((date(2026, 10, 12), date(2026, 11, 20), date(2026, 12, 18), date(2027, 3, 22), date(2029, 6, 25),
                         date(2030, 12, 20)))
    days, trades, signals = [], [], []
    length = draw.choice((0, 3, 5, 6, 12, 30))
    day = start
    for _ in range(length):
        while day.weekday() >= 5:
            day += timedelta(days=1)
        text_of = day.isoformat()
        record = {"day": text_of, "status": "tested" if draw.random() < 0.9 else draw.choice(("missing", None))}
        if draw.random() < 0.15:
            record["partial"] = True
        if draw.random() < 0.03:
            record["day"] = draw.choice((None, "x", ""))
        days.append(record)
        for _ in range(draw.choice((0, 1, 1, 2, 4))):
            hour = draw.choice((8, 13, 15, 16, 17, 18, 20, 21))
            entered = f"{text_of}T{hour:02d}:{draw.choice((0, 20, 45, 59)):02d}:00Z"
            left = f"{text_of}T{draw.choice((hour, 17, 18, 19, 21)):02d}:{draw.choice((0, 50, 59)):02d}:30Z"
            trade = {"day": text_of, "entry": {"decided_at": draw.choice((entered,) * 9 + (None, "2026-10-12 09:00"))},
                     "exit": {"filled_at": draw.choice((left,) * 9 + (None,))},
                     "profit_loss": draw.choice((round(draw.gauss(2, 25), 2), round(draw.gauss(2, 25), 2), None, "3", True, 7))}
            if draw.random() < 0.02:
                trade["profit_loss"] = -5000.0
            trades.append(trade)
        if draw.random() < 0.15:
            signals.append({"day": draw.choice((text_of, text_of, None)), "rule": draw.choice(("account_guard", "cooldown"))})
        day += timedelta(days=1)
    draw.shuffle(days)
    return days, trades, signals


@answers(PROJECTION, "projections", count=28)
def projections(draw, count):
    from src.admin import run_projection
    from src.backtest.settings import BacktestSettings
    from src.trade.market_calendar import read_market_calendar

    for index in range(count):
        days, trades, signals = a_run_of_days(draw)
        settings = BacktestSettings().to_dict()
        if draw.random() < 0.3:
            settings[draw.choice(("pause_below_balance_eur", "pause_after_drawdown_percent"))] = draw.choice((50, 12.5))
        if draw.random() < 0.3:
            settings["closed_dates"] = [f"{d[8:]}/{d[5:7]}/{d[:4]}" for d in (r["day"] for r in days) if isinstance(d, str) and len(d) == 10][:2] + ["x"]
        if draw.random() < 0.3:
            settings.update(draw.choice(({"trading_end_hour": 18, "close_position_time": "17:40"}, {"capital": 0},
                                         {"risky_start_hour": 20, "risky_start_minute": 30, "nobody_knows": 1})))
        run = {"id": draw.choice(("20261012-090000-abc123", "é", None)) if index % 7 == 0 else f"2026-{index}", "kind": "run",
               "status": {"state": "done"}, "summary": {"figures": {"trades": 1}, "money": {"capital": draw.choice((1000, 100.0, 21.82, 0, None, "x"))}}}
        for name in ("stale", "forward_of", "calibrated_of", "decomposes"):
            if draw.random() < 0.15:
                run[name] = draw.choice((True, "r1", "", None))
        if draw.random() < 0.25:
            run["paper"] = draw.choice(({"report": True}, {"report": True}, {"rule": "x"}, None))
        if index == 16:
            run["kind"] = "sweep"
        if index % 11 == 5:
            run.update(draw.choice(({"kind": "sweep"}, {"status": {"state": "failed"}}, {"summary": {}}, {"summary": None})))
        closed = draw.choice(([], ["25/12/2026", "01/01/2027"], ["04/11/2026", "x", 5, None, "29/02/2028"], "25/12/2026", None))
        rules = [{"rule_type": "market_closed_dates", "rule_config": {"market_closed_dates": closed}}, "x"]
        if draw.random() < 0.6:
            rules.append({"rule_type": "market_hours", "rule_config": draw.choice(
                ({"timezone": "America/New_York"}, {"timezone": ""}, {}, {"timezone": "Asia/Tokyo"}))})
        now = draw.choice((datetime(2026, 11, 25, 23, 30, tzinfo=timezone.utc), datetime(2026, 12, 23, 8, 0, tzinfo=timezone.utc),
                           datetime(2028, 2, 28, 12, 0, tzinfo=timezone.utc), datetime(2027, 3, 1, 1, 0, tzinfo=timezone.utc),
                           datetime(2030, 7, 3, 12, 0, tzinfo=timezone.utc), datetime(2026, 11, 27, 23, 30, tzinfo=timezone.utc)))
        unreadable = draw.random() < 0.12
        calendar = None if unreadable else read_market_calendar()
        error = "unreadable" if unreadable else None
        try:
            found = run_projection.projection(run, days, trades, settings, rules, "Europe/Paris", now,
                                              signals_of=lambda: signals, calendar=calendar, calendar_error=error)
        except run_projection.NotProjectable as refused:
            found = {"usable": False, "why_not": str(refused), "run_id": run.get("id")}
        short = {key: value for key, value in found.items() if key not in ("days", "skipped")}
        yield {"in": text({"run": run, "days": days, "trades": trades, "settings": settings, "rules": rules, "signals": signals,
                           "now": now.isoformat(), "error": error}), "short": text(short), "whole": digest(found)}


# ── the days as they were traded, real and on paper ──

@answers(LIVE_CHECK, "live_days", count=40)
def live_days_asked(draw, count):
    from src.admin.live_drift import live_days

    for _ in range(count):
        day = lambda: f"2026-11-{draw.randint(2, 9):02d}"
        paper = []
        for _ in range(draw.randint(0, 6)):
            one = {"day": day()}
            for key in ("day_percent", "state", "run_id", "trades", "stale", "made_with"):
                if draw.random() < 0.7:
                    one[key] = draw.choice((None, 0, 1.25, "done", True, ["a"]))
            paper.append(one)
        real = {day(): draw.choice((None, 0.0, -2.5, 3)) for _ in range(draw.randint(0, 5))}
        real = {key: value for key, value in real.items() if value is not None}
        yield {"in": text({"paper": paper, "real": real}), "want": text(live_days(paper, {k: float(v) for k, v in real.items()}))}


# ── a run for LuxAlgo's prop-firm simulator ──

PROPFIRM = "internal/admin/propfirm"


@answers(PROPFIRM, "checks", count=60)
def checks(draw, count):
    from src.admin import propfirm_check

    for index in range(count):
        size = draw.choice((0, 9, 10, 10, 11, 25, 99, 100, 101)) if index % 9 else draw.choice((0, 9, 10))
        trades = []
        for number in range(size):
            trade = {"performance_percent": draw.choice((round(draw.gauss(0, 12), 2), round(draw.gauss(0, 12), 2), -15.0, 15, 0.0))}
            if draw.random() < 0.05:
                trade["performance_percent"] = draw.choice((None, "3", True))
            if draw.random() < 0.9:
                trade["day"] = f"2026-11-{draw.randint(2, 6):02d}"
            if draw.random() < 0.9:
                trade["exit"] = draw.choice(({"filled_at": f"2026-11-0{draw.randint(2, 6)}T1{draw.randint(0, 2)}:00:00Z"},) * 8
                                            + ({}, None, {"filled_at": None}))
            trades.append(trade)
        days = [{"status": draw.choice(("tested", "tested", "missing", None))} for _ in range(draw.choice((0, 1, 3, 7, 30)))]
        settings = draw.choice(({"stoploss_percent": -15}, {"stoploss_percent": -20.0}, {"stoploss_percent": 7.5},
                                {"stoploss_percent": -3}) * 3 + ({"stoploss_percent": 0}, {"stoploss_percent": True}, {}))
        asked = {"risk_percent": draw.choice((0.5, 0.5, 0.1, 5.0, 5.01, 0.09, 1.0)),
                 "product_type": draw.choice(("futures", "cfd", "futures", "cfd", "stocks")),
                 "account_min": draw.choice((None, None, 1000.0, 999.0, 50000.0, 1000001.0)),
                 "account_max": draw.choice((None, None, 1000000.0, 2000000.0, 25000.0))}
        answer: dict = {}
        try:
            said = propfirm_check.figures(trades, days, settings)
            answer["figures"] = said
            answer["asked"] = propfirm_check.request_of(said, **asked)
            kept = {"asked_at": "2026-12-23T10:00:00Z", "bar": propfirm_check.BAR,
                    "asked": {key: value for key, value in answer["asked"].items() if key != "rSeries"},
                    "figures": {key: value for key, value in said.items() if key != "r_series"}, "answer": {"ok": 1}}
            answer["kept"] = kept
        except propfirm_check.NotCheckable as refused:
            answer["refused"] = str(refused)
        yield {"in": text({"trades": trades, "days": days, "settings": settings, "asked": asked}), "want": digest(answer),
               "said": answer.get("refused", "")}


# ── backtest configurations ──

CONFIGURATIONS = "internal/admin/configurations"


def a_request(draw):
    rule = {
        "script": {"id": draw.choice(("a1", "a2", None)), "version": draw.choice((1, 2, 2.0, None)), "sha256": draw.choice(("s", "t"))},
        "libraries": draw.choice(([], None, [{"id": "l2", "version": 1, "sha256": "x"}, {"name": "l10", "version": 2.0, "sha256": "é"},
                                             {"id": "l1", "version": 10}, "no"], [{"id": "", "name": "n", "sha256": None}], {"a": 1})),
        "asset": {"provider": "capital", "key": draw.choice(("US100", "us500"))}, "side": draw.choice(("mid", "bid")),
        "bars": draw.choice(({"type": "range", "range": 60}, {"type": "range", "range": 60.0}, {"type": "time", "timeframe": "1"})),
        "inputs": draw.choice(([], [{"id": "in_1", "value": 14}, {"id": "in_0", "value": True}, {"value": "é"}],
                               [{"id": "in_0", "value": [1, {"b": 2, "a": 0.1}]}, {"id": "in_0", "value": 3}, 4])),
        "alerts": draw.choice(([], [{"title": "In Long", "action": "long"}, {"action": "short"}])),
        "alert_calls": draw.choice((None, True, False, 0)), "confidence_plot": draw.choice((None, "Confidence")),
        "name": "not part of it",
    }
    kind = draw.choice(("pine", "pine", "pine", "ta_signals", "journal", None))
    source = draw.choice(({"kind": kind, "rule": rule},) * 8 + ({"kind": kind}, None, "x"))
    request = {"kind": draw.choice(("run", "sweep")), "indice": draw.choice(("us100", None)), "chart": draw.choice((None, "capital/US100")),
               "source": source, "from": "2026-10-12", "name": "n", "tags": ["t"]}
    if draw.random() < 0.5:
        request["turbos"] = draw.choice(("recorded", "modelled", "", None))
    if draw.random() < 0.3:
        request["sweep"] = draw.choice(({"axes": [{"name": "stoploss_percent", "values": [-15, -20.0]}], "held_out": 0.3},
                                        {"walk_forward": True}, None, []))
    if draw.random() < 0.2:
        request[draw.choice(("stress_of", "noise_of", "model_check_of", "forward_of", "calibrated_of", "decomposes"))] = \
            draw.choice(("20261012-1", "", None, 5))
    return request


def a_settings_document(draw):
    from src.backtest.settings import BacktestSettings, FIELDS

    if draw.random() < 0.08:
        return draw.choice((None, {}, {"settings": None}, {"settings": []}, "x"))
    settings = BacktestSettings().to_dict()
    for _ in range(draw.choice((0, 0, 1, 1, 2, 5))):
        field = draw.choice(FIELDS)
        settings[field.name] = another(draw, field, settings.get(field.name))
    if draw.random() < 0.2:
        settings["closed_dates"] = ["25/12/2026"]
    if draw.random() < 0.1:
        settings["time_periods"] = [{"start_minute": 480, "end_minute": 600, "scale_percent": 50, "label": "open"}]
        settings["confidence_bands"] = [{"least": 0, "below": 0.5, "scale_percent": 25.0, "label": "low"}]
    if draw.random() < 0.15:
        for name in draw.sample(sorted(settings), 20):
            del settings[name]
    if draw.random() < 0.1:
        settings["a_setting_of_tomorrow"] = 1
    return {"settings": settings, "changed": {}}


@answers(CONFIGURATIONS, "identity", count=45)
def identities(draw, count):
    from src.admin import backtest_configurations as bc

    previous: dict = {}
    for _ in range(count):
        request, document = a_request(draw), a_settings_document(draw)
        mine = document.get("settings") if isinstance(document, dict) else None
        yield {"in": text({"request": request, "settings": document, "other": previous}),
               "id": bc.configuration_id(request, document), "strategy": bc.strategy_id(request), "base": bc.base_of(request),
               "differences": digest(bc.differences(mine, previous))}
        previous = mine


@answers(CONFIGURATIONS, "names", count=80)
def names(draw, count):
    from src.admin.backtest_configurations import base_name, nightly_window

    for index in range(count):
        words = draw.choice(("A run", "é  two\twords", "", "  ", "(again)", "x" * 110, "x" * 119, "y" * 121))
        tail = "".join(draw.choice((" (again)", " (again)", "(again)", " ", " (ag", " (again", " (", " (agains", "z"))
                       for _ in range(draw.randint(0, 3)))
        name = None if index == 0 else (words + tail)[: draw.choice((120, 119, 200))]
        anchor = date(2026, 1, 1) + timedelta(days=draw.randint(0, 800))
        day, most = anchor + timedelta(days=draw.randint(-5, 500)), draw.choice((365, 1, 0, -3, 731, 30))
        first, last = nightly_window(anchor, day, most)
        yield {"name": text([name]), "base": base_name(name), "anchor": anchor.isoformat(), "day": day.isoformat(),
               "most": most, "window": [first.isoformat(), last.isoformat()]}


@answers(CONFIGURATIONS, "store", count=6)
def stores(draw, count):
    import shutil
    import tempfile
    from pathlib import Path

    from src.admin.backtest_configurations import ConfigurationStore, UnknownConfiguration

    ids = ("0123456789ab", "ffffffffffff", "aaaaaaaaaaaa", "bad", "../etc")
    for _ in range(count):
        folder = tempfile.mkdtemp()
        try:
            store = ConfigurationStore(folder)
            steps = []
            for number in range(draw.randint(5, 25)):
                what = draw.choice(("name", "nightly", "history", "history", "forget", "entry", "replaced", "spoil"))
                which = draw.choice(ids[:3] * 4 + ids[3:])
                step = {"do": what, "id": which}
                try:
                    if what == "name":
                        step["value"] = draw.choice(("Kernel", "é 2", None))
                        step["got"] = store.update(which, lambda entry: entry.update(name=step["value"]))
                    elif what == "nightly":
                        step["value"] = draw.choice((True, False, {}, None))
                        step["got"] = store.update(which, lambda entry: entry.update(nightly={"on": step["value"]}))
                    elif what == "history":
                        step["value"] = {"run": draw.choice(("r1", "r2", f"r{number}", None)), "name": "n", "to": "2026-11-02", "total": 1.5}
                        store.add_history(which, step["value"])
                        step["got"] = store.history(which)
                    elif what == "forget":
                        wanted = draw.sample(ids[:3], draw.randint(0, 2))
                        step["value"] = wanted
                        step["got"] = store.forget(set(wanted))
                    elif what == "entry":
                        step["got"] = [store.entry(which), store.nightly_on(which), store.history(which)]
                    elif what == "replaced":
                        step["value"] = draw.choice(("r1", "r2", "r5", "absent"))
                        found = store.replaced(step["value"])
                        step["got"] = found is not None
                    else:
                        step["value"] = draw.choice(("[1]", "{", '{"0123456789ab": 3, "short": {}, "ffffffffffff": {"name": "k"}}'))
                        Path(folder, "configurations").mkdir(exist_ok=True)
                        Path(folder, "configurations", "index.json").write_text(step["value"], encoding="utf-8")
                        step["got"] = store.index()
                except UnknownConfiguration:
                    step["got"] = "unknown"
                step["got"] = text(step["got"])
                steps.append(step)
            files = {path.name: path.read_text(encoding="utf-8") for path in sorted(Path(folder, "configurations").glob("*"))} \
                if Path(folder, "configurations").is_dir() else {}
            yield {"steps": text(steps), "files": files}
        finally:
            shutil.rmtree(folder)


@answers(CONFIGURATIONS, "history_kept", count=1)
def history_kept(draw, count):
    from src.admin.backtest_configurations import HISTORY_LINES

    yield {"lines": HISTORY_LINES}
