"""
How what runs is watched against its backtest: what ``internal/admin/edgewatch`` and its neighbours must answer.

A question is a JSON text, so that a whole number stays one and a float keeps every bit; an answer is a JSON text too,
or its digest when it is long (a model holds some thousands of figures).
"""

import hashlib
import json
from datetime import date, datetime, timedelta, timezone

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
