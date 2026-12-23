"""
What Python's Market days service answers, over an index, runs, rules, days on paper and positions made up: the same
stand-ins as the Go test makes, the calls made one after the other on one folder.
"""
import asyncio
import hashlib
import json
import os
import random
import re
import tempfile
from datetime import date, datetime, timedelta, timezone

from conformance.reference import answers
from src.admin import market_days_service as service_module
from src.admin.market_day_features import default_windows

PACKAGE = "internal/admin/marketdays"
FULL = bool(os.environ.get("SAID_FULL"))


def said(value) -> str:
    # A note's id is random and its moment the real clock's.
    text = re.sub(r'"id": "n[0-9a-f]{8}", "at": "[^"]*"', '"id": "n", "at": "t"', json.dumps(value))
    return text if FULL or len(text) <= 1500 else "sha256:" + hashlib.sha256(text.encode()).hexdigest()


def seed_of(key: str) -> int:
    return sum(ord(c) for c in key)


def bars(key: str, first: int, last: int, start: float, end: float) -> list:
    """Minute bars of an index, made of whole numbers alone."""
    s, found = seed_of(key), []
    begins = int(start) - int(start) % 60
    for t in range(max(begins, first - first % 60), last + 1, 60):
        if t >= end:
            break
        d, m = t // 86400, (t % 86400) // 60
        if (d + s) % 19 == 3 or (m * 7 + d * 3 + s) % 41 == 0 or ((d + s) % 11 == 5 and 600 <= m < 900):
            continue
        amp, slope, period = 1 + (d * 13 + s) % 9, (d * 7 + s) % 11 - 5, 60 + (d + s) % 5 * 45
        wave = abs(m % (2 * period) - period)
        o = (amp * wave) // 2 + (slope * m + 100000) // 8 - 12500 + (d * 31 + s) % 50 * 6
        c = o + (m * 7919 + d * 104729 + s) % 23 - 11
        high, low = max(o, c) + (m * 13 + s) % 7, min(o, c) - (m * 17 + s) % 5
        value = lambda ticks: 20000.0 + ticks / 10
        found.append((t, value(o), value(high), value(low), value(c), (m + d) % 4))
    return found


class Reader:
    def __init__(self, held: dict):
        self.held = held

    async def described(self, asset):
        found = self.held.get(asset["key"])
        if not found:
            return None
        return {"description": f"{asset['key']} made up", "first_t": found[0], "last_t": found[1]}

    async def minutes(self, asset, start, end):
        found = self.held.get(asset["key"])
        return bars(asset["key"], found[0], found[1], start, end) if found else []


class Journal:
    def __init__(self, box):
        self.box = box

    def lockbox(self):
        if not self.box:
            return None
        return {"from": date.fromisoformat(self.box[0]), "to": date.fromisoformat(self.box[1]) if self.box[1] else None}


class Backtests:
    def __init__(self, world):
        self.runs, self.on_paper, self.journal = world["runs"], world["paper"], Journal(world["box"])

    def on_finished(self, hook):
        pass

    def _run(self, run):
        if run not in self.runs:
            raise service_module.UnknownRun(run)
        return self.runs[run]

    def days(self, run):
        return self._run(run)["days"]

    def trades(self, run):
        return self._run(run)["trades"]

    def settings_of(self, run):
        return self._run(run)["settings"]

    def paper(self, *, with_reports=True):
        return {"rules": {rule: {"days": days} for rule, days in self.on_paper.items()}, "live": None}


def instant(day: date, minutes: int) -> str:
    return (datetime(day.year, day.month, day.day, tzinfo=timezone.utc) + timedelta(minutes=minutes)).strftime("%Y-%m-%dT%H:%M:%SZ")


def weekdays(first: date, last: date) -> list:
    return [first + timedelta(days=i) for i in range((last - first).days + 1) if (first + timedelta(days=i)).weekday() < 5]


def a_trade(draw, i: int, day: date) -> dict:
    at = draw.randint(420, 1260)
    percent = round(draw.uniform(-12, 14), 2)
    return {"id": i, "performance_percent": percent, "profit_loss": round(percent * 3.1, 2),
            "min_performance_percent": draw.choice([None, round(percent - draw.uniform(0, 5), 2)]),
            "entry": {"filled_at": instant(day, at)}, "exit": {"filled_at": instant(day, at + draw.randint(1, 200))}}


def a_run(draw, first: date, last: date) -> dict:
    days, trades = [], []
    for day in weekdays(first, last):
        status = draw.choice(["tested"] * 9 + ["no_data"])
        days.append({"day": day.isoformat(), "status": status})
        if status == "tested":
            for _ in range(draw.choice([0, 1, 1, 2, 4])):
                trades.append(a_trade(draw, len(trades) + 1, day))
    settings = draw.choice([{}, {"news_window": True}, {"day_take_profit_percent": 3.0, "day_stop_loss_percent": -5}])
    return {"days": days, "trades": trades, "settings": settings}


def a_world(draw: random.Random, now: datetime) -> dict:
    today = now.date()
    first = today - timedelta(days=draw.choice([12, 30, 45]))
    stamp = lambda day, hour: int(datetime(day.year, day.month, day.day, hour, tzinfo=timezone.utc).timestamp())
    held = {"US100": [stamp(first, 7), int(now.timestamp()) - draw.choice([0, 3600, 200000])]}
    if draw.random() < 0.8:
        held["us100"] = [stamp(first - timedelta(days=draw.choice([0, 20, 35])), 0), int(now.timestamp()) - 90000]
    if draw.random() < 0.05:
        held = {}
    config = {
        "trade": {
            "rules": [
                {"rule_type": "allowed_indices", "rule_config": {"indice_ids": {"us100": 1}}},
                {"rule_type": "market_hours", "rule_config": {"trading_start_hour": draw.choice([8, 9]), "trading_end_hour": draw.choice([21, 22])}},
            ],
            "config": {"general": {"timezone": "Europe/Paris"},
                       "capital_feed": draw.choice([{"enabled": True}] * 4 + [{"enabled": False}])},
        }
    }
    runs, items = {}, []
    for c in range(draw.choice([0, 1, 3, 5])):
        identifier, lines = f"{c + 1:012x}", []
        begin, end = first - timedelta(days=draw.randint(0, 10)), today - timedelta(days=draw.randint(0, 8))
        for r in range(draw.choice([1, 1, 2, 3])):
            run = f"2026{11 - r:02d}01-000000-{c:03d}{r:03d}"
            if r:
                end = begin + timedelta(days=draw.randint(1, 14))
                begin = begin - timedelta(days=draw.randint(0, 14))
            if draw.random() < 0.9:
                runs[run] = a_run(draw, begin, end)
            lines.append({"id": run, "kind": draw.choice(["run"] * 8 + ["sweep"]), "state": draw.choice(["done"] * 8 + ["failed"]),
                          "from": begin.isoformat(), "to": end.isoformat(), "derived": draw.choice([None] * 6 + ["forward", "stress"]),
                          "stale": draw.random() < 0.2, "experiment": draw.choice([None, "abc123"]),
                          "of": draw.choice([None, f"202611" "01-000000-{c:03d}000"])})
        latest = {**lines[0], "kind": "run", "turbos": draw.choice(["recorded", "modelled"]),
                  "chart": draw.choice([None, {"asset": {"provider": "capital", "key": "US100"}}]),
                  "decomposes": draw.choice([None] * 6 + ["x"]), "headline": {"total_percent": round(draw.uniform(-20, 30), 2)}}
        for key in draw.choice([[]] * 9 + [["paper"], ["stress_of"]]):
            latest[key] = "x"
        items.append({"id": identifier, "name": draw.choice([f"Config {c}", "", None]), "kind": draw.choice(["run"] * 9 + ["sweep"]),
                      "latest": latest, "nightly": {"on": draw.random() < 0.3}, "indice": "us100",
                      "distinct": draw.choice([[], ["x"], None]), "runs": lines})
    rules, paper, positions = [], {}, []
    for k in range(draw.choice([0, 0, 1, 2])):
        rule = f"rule{k}"
        since = now - timedelta(days=draw.randint(0, 25), hours=draw.randint(0, 23))
        rules.append({"id": rule, "name": draw.choice([f"Rule {k}", ""]), "mode": draw.choice(["live"] * 4 + ["shadow"]),
                      "mode_changed_at": draw.choice([since.strftime("%Y-%m-%dT%H:%M:%SZ")] * 6 + [None]), "indice": "us100"})
        listed = []
        for day in weekdays(today - timedelta(days=20), today):
            state = draw.choice(["done"] * 6 + ["no_entry", "failed", None])
            if state is None:
                continue
            run = f"paper-{k}-{day.isoformat()}"
            entry = {"day": day.isoformat(), "state": state, "stale": draw.random() < 0.1}
            if state == "done":
                entry["run_id"] = run
                if draw.random() < 0.9:
                    runs[run] = a_run(draw, day, day)
            listed.append(entry)
        paper[rule] = draw.sample(listed, len(listed))
        for day in weekdays(today - timedelta(days=25), today):
            for _ in range(draw.choice([0, 0, 1, 2])):
                at = draw.randint(420, 1260)
                closed = draw.random() < 0.95
                positions.append({"rule_id": rule, "position_id": f"p{len(positions):04d}", "position_status": "Closed" if closed else "Open",
                                  "execution_time_open": instant(day, at),
                                  "execution_time_close": instant(day, at + draw.randint(1, 90)) if closed else None,
                                  "position_total_performance_percent": round(draw.uniform(-9, 9), 2) if closed else None,
                                  "position_profit_loss": round(draw.uniform(-9, 9), 2),
                                  "position_min_performance_percent": draw.choice([None, -3.5])})
    box = draw.choice([None, None, "one", "open"])
    if box:
        locked = today - timedelta(days=draw.randint(1, 15))
        box = [locked.isoformat(), None if box == "open" else (locked + timedelta(days=2)).isoformat()]
    return {"config": config, "held": held, "runs": runs, "items": items, "rules": rules, "paper": paper, "positions": positions,
            "box": box, "now": now.strftime("%Y-%m-%dT%H:%M:%SZ")}


DAY_VIEWS = ["shape", "size", "gap", "before", "early_size", "early_shape", "release", "release_kind"]


def a_call(draw: random.Random, today: date, items: list) -> dict:
    day = lambda: (today - timedelta(days=draw.choice([0, 0, 1, 2, 3, 6, 9, 14, 20, 27, 40]))).isoformat()
    window = draw.choice([None, None, "day", "us", "before_us", "none"])
    asset = draw.choice([None] * 8 + ["capital/US100", "dukascopy/us100", "capital/NONE"])
    chosen = draw.choice([None, None, [], [i["id"] for i in items[:2]], [i["id"] for i in items][::-1], ["ffffffffffff"]])
    op = draw.choice(["overview"] * 4 + ["day"] * 3 + ["alike"] * 2 + ["similar", "by_kind", "by_kind", "today", "calibration",
                                                                  "kinds_between", "add_note", "notes", "catch_up", "recompute",
                                                                  "save", "settings", "finished", "later"])
    call = {"op": op}
    if op == "overview":
        call.update(first=draw.choice([None, None, day()]), last=draw.choice([None, None, day()]), asset=asset, window=window,
                    by=draw.choice(DAY_VIEWS), configurations=chosen, shapes=draw.choice([None, None, ["range"], ["trend_up", "mixed"]]),
                    sizes=draw.choice([None, None, ["quiet", "expansion"]]), real=draw.random() < 0.8,
                    releases=draw.choice(["all", "all", "with", "without"]), kinds=draw.choice([None, None, ["PPI", "FOMC"], ["CPI"]]))
    elif op == "day":
        call.update(day=day(), asset=asset, configurations=chosen, every=draw.random() < 0.3, real=draw.random() < 0.8,
                    mapped=draw.random() < 0.3)
    elif op == "alike":
        call.update(day=day(), asset=asset, window=window, configurations=chosen, real=draw.random() < 0.8, mapped=draw.random() < 0.3)
        # A rule's row has no run of its own: asked as the days' likeness is, the rules are left out.
        call["real"] = call["real"] and not call["mapped"]
    elif op == "similar":
        call.update(day=day(), asset=asset, window=window)
    elif op == "by_kind":
        call.update(shape=draw.choice([None, None, "range", "mixed", "trend_up"]), size=draw.choice([None, "normal", "quiet"]),
                    gap=draw.choice([None, None, None, "flat"]), before=draw.choice([None, None, None, "normal"]),
                    first=draw.choice([None, None, day()]), last=draw.choice([None, None, day()]), asset=asset, window=window)
    elif op in ("today", "calibration"):
        call.update(asset=asset, window=window)
    elif op == "kinds_between":
        call.update(first=(today - timedelta(days=draw.choice([3, 10, 60]))).isoformat(), last=day())
    elif op == "add_note":
        call.update(day=day(), window=draw.choice(["day", "day", "us", "none"]), causes=["gap"], text="a note", asset=asset)
    elif op == "catch_up":
        call.update(most=draw.choice([3, 20, 1000]))
    elif op == "recompute":
        call.update(asset=asset, first=draw.choice([None, day()]), last=draw.choice([None, day()]))
    elif op == "save":
        call.update(body={"revision": draw.choice([0, 0, 1, 2]), "minimum_days": draw.choice([2, 2, 5, 61]),
                          "min_coverage": draw.choice([0.9, 0.5, 1, 0.2]),
                          "thresholds": draw.choice([{}, {"trend_body": 0.45, "range_reversals": 2}, {"nothing": 1}]),
                          "windows": draw.choice([None, None, [{"name": "day", "label": "Day", "start": "09:00", "end": "17:30",
                                                                "timezone": "Europe/Paris"}]])})
    elif op == "later":
        call.update(seconds=draw.choice([30, 90, 400, 90000]))
    return call


async def ask(service, call: dict, clock: list):
    op = call["op"]
    days = lambda *names: {n: date.fromisoformat(call[n]) if call[n] else None for n in names}
    if op == "overview":
        return await service.overview(**days("first", "last"), asset=call["asset"], window=call["window"], by=call["by"],
                                      configurations=call["configurations"], shapes=call["shapes"], sizes=call["sizes"],
                                      real=call["real"], releases=call["releases"], release_kinds=call["kinds"])
    if op == "day":
        return await service.day(date.fromisoformat(call["day"]), **{k: call[k] for k in ("asset", "configurations", "every", "real", "mapped")})
    if op == "alike":
        return await service.alike(date.fromisoformat(call["day"]), **{k: call[k] for k in ("asset", "window", "configurations", "real", "mapped")})
    if op == "similar":
        return await service.similar(date.fromisoformat(call["day"]), asset=call["asset"], window=call["window"])
    if op == "by_kind":
        return await service.by_kind(**{k: call[k] for k in ("shape", "size", "gap", "before", "asset", "window")}, **days("first", "last"))
    if op == "today":
        return await service.today(call["asset"])
    if op == "calibration":
        return await service.calibration(call["asset"], call["window"])
    if op == "kinds_between":
        return await service.kinds_between(**days("first", "last"))
    if op == "add_note":
        return await service.add_note(by="claude:mac", day=date.fromisoformat(call["day"]), window=call["window"],
                                      causes=call["causes"], text=call["text"], asset=call["asset"])
    if op == "notes":
        found = await service.day_notes()
        return found["total"]
    if op == "catch_up":
        return await service.catch_up(call["most"])
    if op == "recompute":
        return await service.recompute(call["asset"], **days("first", "last"))
    if op == "save":
        return service.save_settings(call["body"])
    if op == "settings":
        return {"settings": service.settings(), "digest": service.typing_digest()}
    if op == "finished":
        return service._finished()
    clock[0] += call["seconds"]
    return None


async def played(world: dict, calls: list, folder: str) -> tuple[list, str]:
    config_path = os.path.join(folder, "config.json")
    with open(config_path, "w", encoding="utf-8") as out:
        json.dump(world["config"], out)
    clock = [datetime.fromisoformat(world["now"].replace("Z", "+00:00")).timestamp()]
    positions = world["positions"]

    async def opened(rules, first, last):
        moment = lambda text: datetime.fromisoformat(text.replace("Z", "+00:00"))
        return [dict(p) for p in positions if p["rule_id"] in rules and first <= moment(p["execution_time_open"]) < last]

    service = service_module.MarketDaysService(
        root=os.path.join(folder, "backtests"), config_path=config_path, reader=Reader(world["held"]), backtests=Backtests(world),
        configurations=lambda: {"items": world["items"]}, rules=lambda: world["rules"], positions=opened, clock=lambda: clock[0])
    found = []
    for call in calls:
        try:
            found.append(said(await ask(service, call, clock)))
        except (service_module.InvalidRequest, service_module.NotPossible, service_module.AssetNotFound) as e:
            found.append("refused: " + str(e))
        except service_module.NoSuchSession as e:
            # The service names the day alone; the sentence is what every caller makes of it.
            found.append("refused: No session of the index on " + str(e))
    kept = []
    top = os.path.join(folder, "backtests", "market_days", "features")
    for name in sorted(os.listdir(top)) if os.path.isdir(top) else []:
        with open(os.path.join(top, name), encoding="utf-8") as in_file:
            kept.append(f"{name} {hashlib.sha256(in_file.read().encode()).hexdigest()}")
    return found, " ".join(kept)


@answers(PACKAGE, "service", count=4)
def service(draw: random.Random, count):
    for _ in range(count):
        now = datetime(2026, 12, 1, tzinfo=timezone.utc) + timedelta(days=draw.choice([0, 0, 1, 3, -5, 24]),
                                                                    minutes=draw.randint(0, 1439))
        world = a_world(draw, now)
        calls = [{"op": "catch_up", "most": 1000}]
        calls += [a_call(draw, now.date(), world["items"]) for _ in range(24)]
        with tempfile.TemporaryDirectory() as folder:
            found, files = asyncio.run(played(world, calls, folder))
        yield {"world": json.dumps(world), "calls": json.dumps(calls), "answers": found, "files": files}
