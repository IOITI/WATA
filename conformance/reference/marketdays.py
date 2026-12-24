"""What Python says of the market days: a session's windows and types, what was known early on, its twins.

A question carries its input as JSON, and its answer the JSON Python writes of what it found (its digest when long):
the Go code must write the same, to the letter.
"""
import hashlib
import json
import random
from datetime import date, datetime, timedelta, timezone

from conformance.reference import answers
from src.admin import market_day_early as early
from src.admin import market_day_features as kinds
from src.admin import market_day_twins as twins

PACKAGE = "internal/admin/daykind"
ZONES = ["Europe/Paris", "America/New_York", "Europe/London", "Asia/Tokyo", "Australia/Lord_Howe", "UTC"]
WINDOWS = kinds.default_windows(("America/New_York", 2, 16))


def said(value) -> str:
    text = json.dumps(value)
    return text if len(text) <= 3000 else "sha256:" + hashlib.sha256(text.encode()).hexdigest()


def tried(ask) -> str:
    try:
        return said(ask())
    except kinds.BadSettings as e:
        return "bad: " + str(e)


def a_day(draw: random.Random) -> date:
    # The weeks the clocks change come often.
    near = draw.choice([date(2026, 3, 8), date(2026, 3, 29), date(2026, 10, 25), date(2026, 11, 1), date(2027, 3, 14)])
    return near + timedelta(days=draw.randint(-10, 10)) if draw.random() < 0.7 else date(2026, 1, 1) + timedelta(days=draw.randint(0, 700))


def a_time(draw) -> str:
    if draw.random() < 0.8:
        return f"{draw.randint(0, 23):02d}:{draw.choice([0, 0, 15, 30, 45, 59]):02d}"
    return draw.choice(["24:00", "24:01", "25:00", "9", "9:5", " 9 :30", "+9:30", "1_0:00", "a:b", "09:60", "-1:00",
                        "10:00:00", "", "0009:30", "None"])


def a_window(draw):
    entry = {"name": draw.choice(["day", "us", "a_1", "before_us", "x" * 24, "x" * 25, "Us", "a b", "_", "1", "été", "", None, 7]),
             "label": draw.choice(["Day", " Padded ", "", None, "y" * 40, "y" * 41, 3]),
             "start": a_time(draw), "end": a_time(draw), "timezone": draw.choice(ZONES + ["Nowhere", ""])}
    if draw.random() < 0.5:
        entry["end_timezone"] = draw.choice(ZONES + ["", None, "Nowhere"])
    if draw.random() < 0.05:
        del entry[draw.choice(["start", "end", "label", "name"])]
    return entry


@answers(PACKAGE, "windows", count=260)
def windows(draw: random.Random, count):
    for _ in range(count):
        if draw.random() < 0.05:
            written = draw.choice([None, [], {}, "x", [1], [a_window(draw)] * 7])
        else:
            written = [a_window(draw) for _ in range(draw.choice([1, 1, 2, 3]))]
        day = a_day(draw)
        closing = draw.choice([None, None, kinds.us_close(day) - 3600 * draw.choice([3, 8, 12, 20])])

        def ask():
            found = kinds.checked_windows(written)
            return {"windows": [vars(w) for w in found], "digest": kinds.windows_digest(found),
                    "bounds": [kinds.bounds(w, day, closing) for w in found]}

        yield {"written": json.dumps(written), "day": day.isoformat(), "early": float(closing or 0), "answer": tried(ask)}


def a_value(draw, low, high):
    return draw.choice([low, high, low - 0.01, high + 0.01, (low + high) / 2, int(low), int(high), True, None, "1",
                        round(draw.uniform(low, high), 2), draw.randint(-2, 60)])


@answers(PACKAGE, "thresholds", count=300)
def thresholds(draw: random.Random, count):
    for _ in range(count):
        names = draw.sample(list(kinds.THRESHOLDS), draw.choice([0, 1, 1, 2, 4]))
        written = {name: a_value(draw, *kinds.THRESHOLDS[name][1:3]) for name in names}
        if draw.random() < 0.2:
            written = draw.choice([None, [], "x", {"nothing": 1},
                                   {"trend_walk": 0.6, "range_walk": 0.6}, {"quiet_below": 1.0, "expansion_above": 1.0}])

        def ask():
            found = kinds.checked_thresholds(written)
            return [found, kinds.thresholds_of(found)]

        yield {"written": json.dumps(written), "answer": tried(ask)}


def bars_of(recipe: list, start: int) -> list:
    """Minute bars from a recipe of whole numbers: minute, open, rise, fall, close (tenths), quotes, sides."""
    rows = []
    for minute, o, up, down, c, updates, sides in recipe:
        value = lambda ticks: None if ticks is None else 20000.0 + ticks * 0.1
        low, high = min(o, c) - down, max(o, c) + up
        bid = [value(o), value(high), value(low), value(c)]
        ask = [None if x is None or sides == 1 else x + 1.3 for x in bid]
        if sides == 2:
            bid = [None, bid[1], bid[2], bid[3]]
        if sides == 3:
            ask[2] = None
        rows.append((start + minute * 60, *bid, *ask, updates))
    return rows


def a_recipe(draw, minutes: int) -> list:
    """A walk with a drift, holes and quiet stretches."""
    price, recipe, minute = 0, [], draw.choice([0, 0, 0, -5, 3, 40])
    drift = draw.choice([0, 0, 3, -3, 8, -8])
    step = draw.choice([1, 4, 12, 40])
    gap_every = draw.choice([1, 1, 1, 2, 7])
    turn = draw.choice([minutes, minutes // 3, 90])
    while minute < minutes:
        way = drift if (minute // max(1, turn)) % 2 == 0 else -drift
        close = price + way + draw.randint(-step, step)
        recipe.append([minute, price, draw.randint(0, step), draw.randint(0, step), close,
                       draw.choice([0, 1, 5, 20, None] if step > 1 else [0]),
                       draw.choice([0] * 30 + [1, 2, 3])])
        price = close
        minute += 1 if draw.random() > 0.02 else draw.randint(2, 30)
        if gap_every > 1:
            minute += draw.randint(0, gap_every)
    return recipe


@answers(PACKAGE, "session", count=24)
def session(draw: random.Random, count):
    for _ in range(count):
        day = a_day(draw)
        short = draw.random() < 0.8
        zone = draw.choice(["America/New_York", "Europe/Paris"])
        hour = draw.randint(8, 11)
        found = [kinds.Window("w", "W", f"{hour:02d}:00", f"{hour + draw.choice([1, 2, 4]):02d}:{draw.choice([0, 7, 30]):02d}", zone)]
        if not short:
            found = WINDOWS
        start = int(min(kinds.bounds(w, day)[0] for w in found)) - 60 * draw.choice([0, 30, 45])
        end = int(max(kinds.bounds(w, day)[1] for w in found))
        recipe = [] if draw.random() < 0.03 else a_recipe(draw, (end - start) // 60 + draw.choice([0, 30]))
        if draw.random() < 0.1:
            recipe = recipe[: draw.choice([1, 9, 10, 11])]
        rows = bars_of(recipe, start)
        previous = draw.choice([None, {"close": 20000.0 + draw.randint(-200, 200) * 0.1, "session": "2026-01-02"}, {"close": 0.0}])
        closing = draw.choice([None, None, None, kinds.us_close(day) - 3 * 3600])
        upto = draw.choice([None, None, None, start + draw.randint(0, end - start) + 0.5])
        us = "early_close" if closing else draw.choice(["open", "open", "closed"])

        def ask():
            entry = kinds.session_entry(day, found, kinds.mid_bars(rows), previous, us=us, early_close=closing, upto=upto)
            bars = kinds.mid_bars(rows)
            return {"entry": entry, "line": kinds.average_line(bars, *kinds.bounds(found[0], day))[::17],
                    "us": [kinds.us_open(day), kinds.us_close(day, closing), kinds.utc_iso(upto or start),
                           kinds.session_of(start, zone).isoformat()]}

        yield {"day": day.isoformat(), "windows": json.dumps([vars(w) for w in found]), "start": start,
               "recipe": json.dumps(recipe, separators=(",", ":")), "previous": json.dumps(previous), "us": us,
               "early": float(closing or 0), "upto": upto, "answer": tried(ask)}


def figures(draw, minutes) -> dict:
    """The figures of a window, any of them at the limit of a rule."""
    low = round(draw.uniform(19000, 21000), 1)
    spread = draw.choice([0.0, 40.0, 100.0, 200.0, round(draw.uniform(5, 600), 1)])
    opened, closed = (low + spread * draw.choice([0, 0.1, 0.3, 0.35, 0.5, 0.65, 0.7, 0.9, 1]) for _ in range(2))
    at_open = draw.choice([0, 1, minutes // 2, minutes - 1])
    body = abs(closed - opened) / spread if spread else 0.0
    found = {"minutes": minutes, "coverage": draw.choice([1.0] * 12 + [0.9, 0.89, 0.5]),
             "longest_hole": draw.choice([0] * 12 + [15, 16]), "open": round(opened, 4), "close": round(closed, 4),
             "high": round(low + spread, 4), "low": low, "high_minute": draw.randint(0, minutes - 1), "low_minute": at_open,
             "range_percent": draw.choice([round(draw.uniform(0.05, 3), 4), 1.0, 0.7, 1.4, 0.0]),
             "change_percent": round((closed - opened) / low * 100, 4), "efficiency_walk": draw.choice([None, 0.6, 2.0, round(draw.uniform(0, 5), 4)]),
             "close_location": round((closed - low) / spread, 4) if spread else 0.5, "body_share": round(body, 4),
             "major_turns": draw.choice([0, 1, 1, 2, 5]), "gap_percent": draw.choice([None, 0.0, 0.25, -0.25, round(draw.uniform(-2, 2), 4)]),
             "volatility_percent": round(draw.uniform(0, 1), 4), "above_average_share": draw.choice([None, round(draw.random(), 4)]),
             "average_crosses": draw.randint(0, 9), "updates": draw.choice([0, 100, 5000]), "bars": draw.choice([minutes, 50]),
             "first_hour": draw.choice([None, {"share": round(draw.random(), 4)}, {"share": None}]),
             "reversals": {key: draw.randint(0, 6) for key in ("0.1", "0.15", "0.2", "0.3", "0.4", "0.5", "0.75", "1")}}
    if draw.random() < 0.03:
        found["partial"] = True
    if draw.random() < 0.03:
        found["range_percent"] = None
    return found


def a_history(draw, length) -> list:
    """Sessions of one window, with their first minutes."""
    found, day = [], date(2026, 6, 1)
    steady = draw.random() < 0.4
    for _ in range(length):
        day += timedelta(days=draw.choice([1, 1, 1, 3]))
        features = figures(draw, 390)
        features["early"] = {}
        for minutes in (30, 60):
            if draw.random() < 0.95:
                cut = figures(draw, minutes)
                if steady:
                    cut["change_percent"] = features["change_percent"]
                features["early"][str(minutes)] = cut
        entry = {"us": draw.choice(["open"] * 14 + ["closed", "early_close", None]), "windows": {"w": features}}
        if draw.random() < 0.03:
            entry = {"us": "open", "windows": {}}
        found.append((day, entry))
    return found


@answers(PACKAGE, "history", count=4)
def history(draw: random.Random, count):
    for _ in range(count):
        length = draw.choice([3, 9, 16, 30, 45, 60])
        sessions = a_history(draw, length)
        written = draw.choice([None, None, {"quiet_below": 0.9, "range_reversals": 1}, {"trend_walk": 0.7, "range_walk": 0.65, "gap_share": 0.0}])
        chosen = kinds.thresholds_of(kinds.checked_thresholds(written))
        seed = draw.choice([[], [], [1.0, 0.8, 1.2, 0.9, 1.1], [round(draw.uniform(0.2, 2), 4) for _ in range(12)]])
        coverage = draw.choice([0.9, 0.9, 0.5, 1.0])

        def ask():
            rows = kinds.typed(sessions, "w", chosen, seed=seed, min_coverage=coverage)
            for place, row in enumerate(rows):
                row["borrowed"] = place % 7 == 3
            pairs = {minutes: early.looks(rows, minutes, chosen, coverage) for minutes in (30, 60)}
            days = [rows[0]["day"], rows[len(rows) // 2]["day"], rows[-1]["day"], "2000-01-03"]
            answer = {"rows": rows, "frequencies": kinds.frequencies(rows), "suggested": kinds.suggested_thresholds(rows),
                      "vectors": [kinds.vector(row) for row in rows if row["features"]],
                      "looks": pairs, "skills": {m: early.skills(pairs[m]) for m in pairs},
                      "early": [early.early_of(pairs, day) for day in days]}
            ways = []
            for way in twins.WAYS:
                if way == twins.WHOLE:
                    known = {row["day"]: twins.whole_figures(row) for row in rows}
                else:
                    known = twins.start_figures(rows, pairs[30], 30)
                ready = twins.prepared([{"day": row["day"], "figures": known.get(row["day"])} for row in rows if row["type"]], way)
                stray = next((known.get(row["day"]) for row in rows if not row["type"] and known.get(row["day"])), None)
                ways.append([known, sorted(ready["scored"]), [twins.nearest(ready, day) for day in days],
                             None if stray is None else twins.nearest(ready, days[1], figures=stray)])
            answer["twins"] = ways
            # Each part apart, so that a difference says where it is.
            return answer

        answer = ask()
        yield {"sessions": json.dumps([[day.isoformat(), entry] for day, entry in sessions], separators=(",", ":")),
               "thresholds": json.dumps(written), "seed": json.dumps(seed), "coverage": coverage,
               **{name: said(value) for name, value in answer.items()}}


@answers(PACKAGE, "signs", count=200)
def signs(draw: random.Random, count):
    for _ in range(count):
        better, worse = (draw.choice([0, 1, draw.randint(0, 40), draw.randint(0, 3000)]) for _ in range(2))
        yield {"better": better, "worse": worse, "p": early.sign_test(better, worse)}


@answers(PACKAGE, "suggested", count=30)
def suggested(draw: random.Random, count):
    for _ in range(count):
        walk, spread = draw.choice([0.3, 1.0, 2.5, 6.0]), draw.choice([0.01, 0.2, 1.5])
        turns = draw.choice([None, 0, 3, 60])
        rows = [{"type": None if draw.random() < 0.02 else {"shape": "mixed"},
                 "context": {"relative_range": round(draw.uniform(max(0.0, 1 - spread), 1 + spread), 4),
                             "reversals": None if turns is None else turns + draw.randint(0, 1)},
                 "features": {"efficiency_walk": None if draw.random() < 0.05 else round(draw.random() * walk, 4)}}
                for _ in range(draw.choice([3, 39, 40, 41, 55]))]
        rows[0]["features"]["efficiency_walk"] = walk
        yield {"rows": json.dumps(rows, separators=(",", ":")), "answer": said(kinds.suggested_thresholds(rows))}


@answers(PACKAGE, "defaults", count=40)
def defaults(draw: random.Random, count):
    for _ in range(count):
        zone, start, end, day = draw.choice(ZONES), draw.randint(0, 9), draw.randint(10, 24), a_day(draw)

        def ask():
            found = kinds.default_windows((zone, start, end))
            return {"windows": [vars(w) for w in found], "bounds": [kinds.bounds(w, day) for w in found],
                    "session": kinds.is_session(day)}

        yield {"zone": zone, "start": start, "end": end, "day": day.isoformat(), "answer": tried(ask)}
