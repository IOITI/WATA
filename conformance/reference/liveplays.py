"""
Whole plays of the signal rules' live check (``internal/admin/livechecks``): configurations linked to rules, or refused,
then evening after evening their calibrated run asked with what the live trades and WATA's orders measure, made to end
one way or another and settled, while a newer run of the configuration appears, runs are kept or removed and the
database goes away. What each step keeps, asks of the backtests and refuses is Python's answer.
"""

import asyncio
import hashlib
import json
import os
import random
import shutil
import tempfile
from datetime import date, datetime, timedelta, timezone

from conformance.reference import answers
from conformance.reference.edgeguard import _configs, _read, _write
from conformance.reference.forwardplays import RUN, _Named

PACKAGE = "internal/admin/livechecks"
RULES = ("a1b2c3d4e5f6", "0f1e2d3c4b5a")


def _run(number: int) -> str:
    return f"20261001-100000-{number:06x}"


def _newer(number: int) -> str:
    return f"20261003-100000-{number:06x}"


def _strategy() -> dict:
    return {"script": {"id": "s1", "version": 3, "sha256": "aaa"}, "libraries": [{"name": "L", "sha256": "bbb", "id": "l1"}],
            "asset": {"provider": "capital", "key": "US100"}, "side": "mid", "bars": {"type": "range", "ticks": 60},
            "alerts": [{"title": "Up", "action": "long"}, {"title": "Down", "action": "short"}],
            "inputs": [{"id": "in_0", "value": 5}, {"id": "in_1", "value": "x"}]}


def _other(draw, strategy: dict) -> dict:
    """The strategy, or one that differs from it in one thing or two."""
    found = json.loads(json.dumps(strategy))
    for _ in range(draw.choice((0,) * 12 + (1, 1, 1, 2))):
        what = draw.choice(("sha", "library", "no library", "another library", "bars", "side", "asset", "alerts",
                            "input", "input gone", "input more", "history"))
        if what == "sha":
            found["script"] = {"id": "s2", "version": 1, "sha256": "ccc"}
        elif what == "library":
            found["libraries"] = [{"name": "L", "sha256": "zzz", "id": "l1"}]
        elif what == "no library":
            found["libraries"] = []
        elif what == "another library":
            found["libraries"] = [*found["libraries"], {"name": "M", "sha256": "mmm", "id": "l2"}]
        elif what == "bars":
            found["bars"] = {"type": "time", "seconds": 60}
        elif what == "side":
            found["side"] = "bid"
        elif what == "asset":
            found["asset"] = {"provider": "dukascopy", "key": "us100"}
        elif what == "alerts":
            found["alerts"] = found["alerts"][:1]
        elif what == "input":
            found["inputs"] = [{"id": "in_0", "value": 8}, *found["inputs"][1:]]
        elif what == "input gone":
            found["inputs"] = found["inputs"][:1]
        elif what == "input more":
            found["inputs"] = [*found["inputs"], {"id": "in_2", "value": True}]
        else:
            found["history_days"] = draw.choice((0, 3))
    return found


def _run_files(request: dict, settings: dict, state: str) -> dict:
    return {
        "request.json": json.dumps(request), "status.json": json.dumps({"state": state}),
        "settings.json": json.dumps({"settings": settings, "changed": {}, "live_before": {}}),
        "summary.json": json.dumps({"made_with": {"code": "c"}, "figures": {}}), "sources/script.pine": "//@version=6",
    }


def _day_files(draw) -> dict:
    """A run's signals, trades and days over the week of the live signals, on their bars or beside them."""
    signals, trades, days = [], [], []
    for offset in draw.choice(((0,), (0, 1), (1,), ())):
        day = date(2026, 11, 2) + timedelta(days=offset)
        days.append({"day": day.isoformat(), "status": draw.choice(("tested",) * 6 + ("no_data",))})
        for number in sorted(draw.sample(range(14), draw.choice((0, 1, 3)))):
            opened = datetime(day.year, day.month, day.day, 9, tzinfo=timezone.utc) + timedelta(minutes=5 * number)
            at, identifier = opened.strftime("%Y-%m-%dT%H:%M:%SZ"), len(signals) + 1
            signals.append({"id": identifier, "day": day.isoformat(), "bar_time": at, "bar_closed_at": at,
                            "action": draw.choice(("long",) * 4 + ("close-position",)), "alert": {"title": "Up"},
                            "fate": "traded", "trade_id": identifier})
            trades.append({"id": identifier, "signal_id": identifier, "day": day.isoformat(), "direction": "long",
                           "entry": {"filled_at": at, "price": 10.0}, "exit": {"filled_at": at, "bid": 10.5},
                           "performance_percent": draw.choice((-4.0, 2.0, 5.0))})
    return {"signals.json": json.dumps(signals), "trades.json": json.dumps(trades), "days.json": json.dumps(days)}


def _world(draw) -> dict:
    from src.backtest.settings import from_config

    config = _configs()["on"]
    live = from_config(config).to_dict()
    strategy = _strategy()
    files = {}
    for number in range(1, draw.choice((1, 2, 3, 4)) + 1):
        kind = draw.choice(("pine",) * 10 + ("journal",))
        ran = _other(draw, strategy)
        history = ran.pop("history_days", None)
        source = {"kind": "pine", "rule": ran} if kind == "pine" else {"kind": "journal", "signals": 2, "entries": 2}
        request = {"kind": draw.choice(("run",) * 10 + ("sweep",)), "name": f"Run {number}" + " long" * draw.choice((0, 0, 30)),
                   "from": "2026-10-01", "to": "2026-11-02", "source": source, "changes": {},
                   "baseline": {"repetitions": 20, "seed": 1}, "favourite": draw.random() < 0.3}
        if draw.random() < 0.08:  # its turbo model is not there: the calibrated run is refused, and said
            request["turbos"] = "modelled"
        if draw.random() < 0.05:
            request["paper"] = {"rule": "x"}
        if draw.random() < 0.05:
            request["stress_of"] = _run(1)
        settings = {**live, "capital": draw.choice((1000.0, 1000.0, 1000.0, 100.0))}
        if history is not None:
            settings["history_days"] = history
        state = draw.choice(("done",) * 12 + ("failed", "running"))
        for name, content in {**_run_files(request, settings, state), **_day_files(draw)}.items():
            files[f"runs/{_run(number)}/{name}"] = content
    rules = []
    for number, rule_id in enumerate(RULES[: draw.choice((1, 1, 2))]):
        rule = {"id": rule_id, "name": ("Cross \"R60\"", "Quiet's")[number], "mode": "live", "indice": "us100",
                "created_at": "2026-10-01T00:00:00+00:00", **strategy}
        if draw.random() < 0.15:
            rule["history_days"] = draw.choice((1, 3))
        rules.append(rule)
    runs = sorted({name.split("/")[1] for name in files})
    files["paper/index.json"] = json.dumps({rule["id"]: {f"2026-11-0{day}": draw.choice(runs) for day in draw.choice(((2,), (2, 3), ()))}
                                            for rule in rules})

    def look() -> list:
        rule = draw.choice((rules[0]["id"],) * 8 + (rules[-1]["id"], "ffffffffffff"))
        if draw.random() < 0.5:
            return ["day", rule, draw.choice(("2026-11-02",) * 6 + ("2026-11-03", "2026-11-03", "2026-10-30", "2027-01-05"))]
        return ["summary", rule, *draw.choice((("", ""),) * 6 + (("2026-11-02", ""), ("", "2026-11-02"),
                                                                 ("2026-11-03", "2026-11-02"), ("2025-01-01", "")))]

    def link() -> list:
        return ["link", draw.choice((*[rule["id"] for rule in rules] * 6, "ffffffffffff", "no")),
                draw.choice((*runs * 8, "0123456789ab", "bad"))]

    steps = [[{"op": link()}, {}] for _ in range(1)][0:0]
    for number in range(draw.choice((5, 7, 10, 14))):
        step = {"later": draw.choice((1, 1, 1, 0, 3)), "hour": draw.choice((20, 21, 22, 23, 6) * 3 + (10, 14)), "ops": [],
                "rows": draw.choice((0, 3, 9, 14, 14, 20, 30)), "seed": draw.choice((1, 2, 3)),
                "samples": draw.choice(("standing", "fill", "fill", "short", "none")),
                "balance": draw.choice((None, 0.0, 1000.0, 1000.0, 1234.567, 100.0)), "down": draw.random() < 0.06,
                "nightly": draw.random() < 0.05, "busy": draw.random() < 0.05, "finish": None}
        if number == 0 or draw.random() < 0.3:
            step["ops"].append(link())
        if number == 0 and draw.random() < 0.6:
            step["ops"].append(link())
        if draw.random() < 0.05:
            step["ops"].append(["unlink", draw.choice((rules[0]["id"], "ffffffffffff"))])
        if draw.random() < 0.15:
            step["ops"].append(["candidates", draw.choice((rules[-1]["id"], rules[0]["id"], "ffffffffffff"))])
        if draw.random() < 0.8:
            step["finish"] = draw.choice(("done",) * 12 + ("failed", "cancelled", "interrupted", "running", "removed"))
        step["files"] = _day_files(draw)
        if draw.random() < 0.4:
            step["ops"].append(look())
        if draw.random() < 0.1:
            step["ops"].append(["newer", draw.choice(runs)])
        if draw.random() < 0.1:
            step["ops"].append([draw.choice(("favourite", "reference", "cut")), ""])
        steps.append(step)
    return {"config": json.dumps(config), "files": files, "rules": json.dumps({"rules": rules}), "steps": steps}


def _settled(draw) -> dict:
    """A play that goes all the way, whatever the draws of the others: waiting for the nightly runs, a calibrated run
    asked, made and read beside the days it covers, a newer one the next evening and the older let go unless kept."""
    world = _world(draw)
    strategy = _strategy()
    request = {"kind": "run", "name": "Run 1", "from": "2026-10-01", "to": "2026-11-02", "changes": {},
               "source": {"kind": "pine", "rule": strategy}, "baseline": {"repetitions": 20, "seed": 1}}
    settings = json.loads(next(v for k, v in world["files"].items() if k.endswith("settings.json")))["settings"]
    settings = {**settings, "capital": 1000.0}
    settings.pop("history_days", None)
    day = {"signals.json": [], "trades.json": [], "days.json": [{"day": "2026-11-02", "status": "tested"}]}
    for number, at in enumerate(("2026-11-02T09:00:00Z", "2026-11-02T09:05:00Z"), start=1):
        day["signals.json"].append({"id": number, "day": "2026-11-02", "bar_time": at, "bar_closed_at": at,
                                    "action": "long", "alert": {"title": "Up"}, "fate": "traded", "trade_id": number})
        day["trades.json"].append({"id": number, "signal_id": number, "day": "2026-11-02", "direction": "long",
                                   "entry": {"filled_at": at, "price": 10.0}, "exit": {"filled_at": at, "bid": 10.5},
                                   "performance_percent": 5.0})
    day = {name: json.dumps(rows) for name, rows in day.items()}
    world["files"] = {f"runs/{_run(1)}/{name}": content
                      for name, content in {**_run_files(request, settings, "done"), **day}.items()}
    rule = {"id": RULES[0], "name": "Cross", "mode": "live", "indice": "us100", "created_at": "2025-01-01T00:00:00+00:00",
            **strategy}
    world["rules"] = json.dumps({"rules": [rule]})
    # A day on paper the calibrated run does not cover.
    world["files"]["paper/index.json"] = json.dumps({RULES[0]: {"2026-11-03": _run(1)}})
    looks = [["summary", RULES[0], "", ""], ["day", RULES[0], "2026-11-02"],
             ["summary", RULES[0], "2026-08-06", "2026-11-03"], ["summary", RULES[0], "2026-08-05", "2026-11-03"]]

    def step(**changed) -> dict:
        return {"later": 1, "hour": 22, "ops": [], "rows": 14, "seed": 1, "samples": "fill", "balance": 1000.0,
                "down": False, "nightly": False, "busy": False, "finish": "done", "files": day, **changed}

    world["steps"] = [
        step(ops=[["link", RULES[0], _run(1)]], nightly=True, finish=None), step(), step(ops=looks, later=3),
        step(ops=[*looks, ["favourite", ""]], balance=1234.0), step(ops=looks, balance=1500.0),
        step(ops=looks, balance=1700.0), step(ops=looks, balance=1700.0),
    ]
    return world


def _signals(rule_id: str, count: int, seed: int) -> tuple[list, list, list]:
    """The signals a rule raised, the positions they opened and what the ledger measured, drawn by arithmetic."""
    rows, positions, ledger = [], [], []
    start = datetime(2026, 11, 2, 9, tzinfo=timezone.utc)
    for number in range(count):
        opened = start + timedelta(minutes=5 * number)
        at = opened.strftime("%Y-%m-%dT%H:%M:%SZ")
        position = None if number % 9 == 8 else number + 1
        # Two signals of one bar and alert once in thirteen: the first alone counts.
        bar = number - 1 if number % 13 == 12 else number
        rows.append({
            "id": count - number, "rule_id": rule_id, "mode": "shadow" if number % 7 == 6 else "live",
            "bar_time": (start + timedelta(minutes=5 * bar)).strftime("%Y-%m-%dT%H:%M:%SZ"), "alert_title": "Up",
            "bar_closed_at": at, "raised_at": at, "sent_at": at, "action": "close-position" if number % 11 == 10 else "long",
            "outcome": "sent", "signal_uuid": f"u{number}",
            "trader": {"outcome": "executed", "position_id": position, "decided_at": at},
        })
        if position is None:
            continue
        positions.append({"position_id": position, "action": "long", "execution_time_open": at, "execution_time_close": at,
                          "position_open_price": 10.0, "position_close_price": 10.5, "position_close_reason": "Stop Loss",
                          "position_total_performance_percent": (seed + number) % 7 - 3})
        if number % 8 != 7:
            ledger.append({
                "position_id": str(position), "signal_to_received": (seed * 3 + number * 7) % 23 / 10,
                "received_to_order": None if number % 10 == 9 else (seed + number * 3) % 11 / 20,
                "price_decided": 10.4, "ask_decided": 10.0, "decided_on": "bid",
                "entry_slippage_percent": (seed + number) % 5 / 10, "exit_slippage_percent": (number % 3) / 10,
                "delay_percent": 0.1,
            })
    return rows, positions, ledger


def _samples(kind: str) -> dict:
    # WATA's own names and order, every one there.
    from src.backtest.execution_calibration import samples

    found = samples({})
    found = {name: [] for name in found}
    if kind == "none":
        return found
    count = 3 if kind == "short" else 12
    names = ["order_seconds", "slippage_buy", "slippage_sell"]
    if kind == "fill":
        names += ["slippage_buy_next", "slippage_sell_next", "slippage_exit"]
    return {**found, **{name: [round(0.01 * (number + 1), 2) for number in range(count)] for name in names}}


def _digest(value: str) -> str:
    return hashlib.sha256(value.encode()).hexdigest()[:16]


def _play(folder: str, world: dict) -> list[str]:
    from src.admin import live_check_service as module
    from src.admin.backtests import BacktestService
    from src.admin.errors import DatabaseUnavailable, InvalidRequest, NotPossible, UnknownRun
    from src.admin.backtest_configurations import UnknownConfiguration
    from src.admin.ta_rules import RuleNotFound, RuleStore
    from src.admin.ta_scripts import ScriptStore

    config = os.path.join(folder, "config.json")
    root = os.path.join(folder, "backtests")
    _write(folder, "config.json", world["config"])
    _write(folder, "ta/rules.json", world["rules"])
    for name, content in world["files"].items():
        _write(root, name, content)
    named = _Named([*(_run(n) for n in range(10)), *(_newer(n) for n in range(100))])
    now = [datetime(2026, 11, 4, 21, tzinfo=timezone.utc)]
    step: dict = {}

    def gone_away():
        if step["down"]:
            raise DatabaseUnavailable("the database is down")

    class _Queries:
        async def rule_signals(self, rule_id, first, last, limit):
            gone_away()
            return _signals(rule_id, step["rows"], step["seed"])[0]

        async def closed_positions(self, first, last):
            return _signals("", step["rows"], step["seed"])[1]

        async def last_balance(self):
            return step["balance"]

        async def engine_starts(self, first, last):
            return {"starts": [], "kept_since": None}

    async def measured(queries, service):
        return {"from": "2026-08-01", "to": "2026-11-01", "samples": _samples(step["samples"])}

    async def period(queries, zone, first, last):
        return {"trades": _signals("", step["rows"], step["seed"])[2]}

    class _Nightly:
        def due(self, moment):
            return [1] if step["nightly"] else []

    real = module.measured_orders, module.period_ledger
    module.measured_orders, module.period_ledger = measured, period

    def made():
        service = BacktestService(root=root, prices_root=os.path.join(folder, "prices"), config_path=config,
                                  scripts=ScriptStore(os.path.join(folder, "ta")), clock=lambda: now[0].timestamp())
        service._code = "c"
        checks = module.LiveCheck(root=root, backtests=service, queries=_Queries(),
                                  rules=RuleStore(ScriptStore(os.path.join(folder, "ta"))), config_path=config,
                                  nightly=_Nightly(), clock=lambda: now[0].timestamp())
        return service, checks

    def listed() -> set:
        return set(os.listdir(os.path.join(root, "runs")))

    def kept(name: str) -> str:
        return _read(os.path.join(root, "live_check", name))

    def asked_runs() -> list:
        text = kept("calibrated.json")
        return [entry["run"] for entry in json.loads(text).values() if entry.get("run")] if text else []

    async def play() -> list[str]:
        answered = []
        for planned in world["steps"]:
            step.clear()
            step.update(planned)
            now[0] = (now[0] + timedelta(days=step["later"])).replace(hour=step["hour"])
            if step["finish"]:
                for run in asked_runs():
                    path = os.path.join(root, "runs", run)
                    if not os.path.isdir(path) or json.loads(_read(os.path.join(path, "status.json")))["state"] != "queued":
                        continue
                    if step["finish"] == "removed":
                        shutil.rmtree(path)
                    else:
                        _write(path, "status.json", json.dumps({"state": step["finish"]}))
                        _write(path, "summary.json", json.dumps({"made_with": {"code": "c"}, "figures": {}}))
                        for name, content in step["files"].items():
                            _write(path, name, content)
            service, checks = made()
            said = []
            for op, first, *rest in step["ops"]:
                try:
                    if op == "link":
                        of = rest[0]
                        configuration = service.configuration_of(of) if RUN.fullmatch(of) else of
                        said.append(["linked", checks.link(first, configuration or "none")])
                    elif op == "unlink":
                        checks.unlink(first)
                        said.append(["unlinked"])
                    elif op == "candidates":
                        said.append(["candidates", checks.candidates(first)])
                    elif op == "summary":
                        period = [date.fromisoformat(of) if of else None for of in rest]
                        said.append(["summary", await checks.summary(first, *period)])
                    elif op == "day":
                        said.append(["day", await checks.day(first, date.fromisoformat(rest[0]))])
                    elif op == "newer":
                        new = _newer(len(answered))
                        source = os.path.join(root, "runs", first)
                        if os.path.isdir(source):
                            shutil.copytree(source, os.path.join(root, "runs", new), dirs_exist_ok=True)
                    else:
                        for run in asked_runs():
                            path = os.path.join(root, "runs", run)
                            if not os.path.isdir(path):
                                continue
                            if op == "favourite":
                                request = json.loads(_read(os.path.join(path, "request.json")))
                                _write(path, "request.json", json.dumps({**request, "favourite": True}))
                            elif op == "reference":
                                _write(root, "paper/references.json", json.dumps({"live": run}))
                            else:  # cut by a restart
                                _write(path, "status.json", json.dumps({"state": "interrupted"}))
                except (NotPossible, InvalidRequest, UnknownRun, UnknownConfiguration, RuleNotFound, ValueError) as e:
                    said.append(["refused", op, str(e) if isinstance(e, (NotPossible, InvalidRequest)) else ""])
            before = listed()
            if step["busy"]:
                try:
                    service.extend(_run(1), date(2026, 9, 1), date(2026, 9, 2), name="Busy",
                                   nightly={"configuration": "x"}, journal=[{"action": "long"}], positions=[])
                except Exception:
                    pass
                before = listed()
            asked = await checks.catch_up()
            after = listed()
            new = []
            for run in sorted(after - before):
                texts = [_read(os.path.join(root, "runs", run, name))
                         for name in ("request.json", "settings.json", "execution.json")]
                new.append([named(run), *(_digest(named(text)) for text in texts)])
            gone = sorted(named(run) for run in before - after)
            histories = [_digest(named(kept(f"{rule}/calibration.jsonl"))) for rule in RULES]
            answered.append(named(json.dumps({
                "said": _digest(named(json.dumps(said))),
                "refused": [found for found in said if found[0] == "refused"], "asked": asked, "new": new, "gone": gone,
                "calibrated": kept("calibrated.json"), "links": _digest(kept("links.json")), "history": histories})))
        return answered

    try:
        return asyncio.run(play())
    finally:
        module.measured_orders, module.period_ledger = real


@answers(PACKAGE, "plays", count=5)
def plays(draw, count):
    for number in range(count):
        world = _settled(draw) if number == 0 else _world(draw)
        with tempfile.TemporaryDirectory() as folder:
            answered = _play(folder, world)
        yield {**world, "answers": answered}
