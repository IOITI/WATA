"""
Whole evenings of Edge Watch and its guard (``internal/admin/edgeguard``): a made-up WATA, judged step after step while
trades close, entries are paused or resumed, the database goes away and the settings change. What each step asks of the
database, writes, says on Telegram, audits, tells the pages and says in the health is Python's answer.

The pause's one statement is held to Python's on a PostgreSQL by ``internal/postgres``; the database here only keeps
its two conditions.
"""

import asyncio
import copy
import hashlib
import json
import os
import random
import shutil
import tempfile
from datetime import date, datetime, timedelta, timezone

from conformance.reference import ROOT, answers

PACKAGE = "internal/admin/edgeguard"
CODE = "c"  # the code the runs say they were made with: the server's, unless a run says another
FIRST = date(2026, 9, 1)
# Trades close from here on: after every reference's last day.
SINCE = datetime(2026, 11, 16, 9, tzinfo=timezone.utc)
RULES = ("a1b2c3d4e5f6", "0f1e2d3c4b5a", "1234567890ab")
NAMES = ("Cross R60", "Kernel \"VWAP\"", "Quiet's")


def _run(number: int) -> str:
    return f"20261001-100000-{number:06x}"


def _weekdays(count: int) -> list[str]:
    days, day = [], FIRST
    while len(days) < count:
        if day.weekday() < 5:
            days.append(day.isoformat())
        day += timedelta(days=1)
    return days


def _configs() -> dict:
    with open(os.path.join(ROOT, "etc", "config_example.json"), encoding="utf-8") as example:
        base = json.load(example)

    def made(guard, **exits):
        config = copy.deepcopy(base)
        for rule in config["trade"]["rules"]:
            if rule["rule_type"] == "risk_management":
                if guard is None:
                    rule["rule_config"].pop("pause_when_edge_broken", None)
                else:
                    rule["rule_config"]["pause_when_edge_broken"] = guard
            if rule["rule_type"] == "market_hours":
                rule["rule_config"].update(exits)
        return config

    return {"on": made(True), "off": made(False), "unsaid": made(None), "a word": made("true"),
            "changed": made(True, trading_start_hour=9, trading_end_hour=21)}


def _run_files(days: list[str], seed: int, mean: float, spread: float, per_day, settings: dict, *,
               random_entries: bool = True, state: str = "done", code: str = CODE) -> dict:
    draw = random.Random(seed)
    trades, records = [], []
    for day in days:
        for slot in range(draw.choice(per_day)):
            result = round(draw.gauss(mean, spread), 2)
            trades.append({"day": day, "performance_percent": result,
                           "exit": {"filled_at": f"{day}T{9 + slot:02d}:30:00Z"}})
        records.append({"day": day, "status": "tested", "day_percent": 0.0})
    files = {
        "request.json": {"name": f"Run {seed}"}, "status.json": {"state": state}, "days.json": records,
        "trades.json": trades, "summary.json": {"made_with": {"code": code, "version": "0.1"}, "figures": {}},
        "settings.json": {"settings": settings},
    }
    if random_entries:
        count = max(1, len(trades))
        files["baseline.json"] = {"totals": [((0.99 ** count) - 1) * 100] * 20, "trades": [count] * 20}
    return {name: json.dumps(content) for name, content in files.items()}


def _pool() -> dict:
    """The configurations, the reference runs and the days on paper that the evenings are made of."""
    from src.backtest.settings import from_config

    configs = _configs()
    live = from_config(configs["on"]).to_dict()
    other = {**live, "stoploss_percent": -42, "max_day_loss_percent": -1, "trading_start_hour": 3, "units": 7}
    good = dict(mean=1.5, spread=3.0, per_day=(1, 2, 2, 3))
    references = {
        "good": _run_files(_weekdays(45), 1, settings=live, **good),
        "few": _run_files(_weekdays(24), 2, settings=live, mean=2.0, spread=2.0, per_day=(1, 2)),
        "too few": _run_files(_weekdays(12), 3, settings=live, mean=2.0, spread=2.0, per_day=(1, 2)),
        "no model": _run_files(_weekdays(5), 4, settings=live, **good),
        "no edge": _run_files(_weekdays(45), 5, settings=live, mean=-4.0, spread=2.0, per_day=(2, 3)),
        "other settings": _run_files(_weekdays(45), 6, settings=other, **good),
        "running": _run_files(_weekdays(45), 7, settings=live, state="running", **good),
        "old code": _run_files(_weekdays(45), 8, settings=live, code="old", random_entries=False, **good),
    }
    paper = {}
    for name, (seed, mean, code) in {"bad": (11, -3.0, CODE), "fair": (12, 1.0, CODE), "old": (13, -1.0, "old")}.items():
        paper[name] = _run_files([SINCE.date().isoformat()], seed, mean, 1.0, (3, 4), live, code=code)
    paper["waiting"] = _run_files([SINCE.date().isoformat()], 14, 0.0, 1.0, (3,), live, state="queued")
    ids = {name: _run(number) for number, name in enumerate([*references, *(f"paper {name}" for name in paper)], 1)}
    runs = {ids[name]: files for name, files in references.items()}
    runs.update({ids[f"paper {name}"]: files for name, files in paper.items()})
    return {"configs": configs, "runs": runs, "ids": ids}


@answers(PACKAGE, "pool", count=1)
def pool(draw, count):
    found = _pool()
    yield {"configs": {name: json.dumps(config) for name, config in found["configs"].items()}, "runs": found["runs"]}


def _stamp(moment: datetime) -> str:
    return moment.isoformat()


def _rows(draw, rules: list[str]) -> list[dict]:
    """Positions closed one after the other, each of a rule or of none."""
    rows, at, mean = [], SINCE, draw.choice((-4.0, -3.0, -3.0, -1.0, 1.5))
    for owner in [None, *rules]:
        at = SINCE + timedelta(minutes=draw.randrange(3000))
        for _ in range(draw.choice((0, 3, 9, 19, 20, 21, 24, 40))):
            at += timedelta(minutes=draw.randrange(1, 300))
            rows.append({"rule_id": owner, "at": _stamp(at), "result": round(draw.gauss(mean, 1.5), 2)})
    return sorted(rows, key=lambda row: row["at"])


def _world(draw, found: dict) -> dict:
    ids = found["ids"]
    rules = []
    for number, rule_id in enumerate(RULES[: draw.choice((0, 1, 1, 2, 3))]):
        made = SINCE - timedelta(days=draw.choice((60, 30)))
        rule = {"id": rule_id, "name": NAMES[number], "mode": draw.choice(("live", "live", "live", "shadow", "off")),
                "indice": "us100", "created_at": _stamp(made)}
        if draw.random() < 0.6:
            rule["mode_changed_at"] = _stamp(draw.choice((made, SINCE, SINCE + timedelta(days=1, hours=2))))
        if draw.random() < 0.4:
            rule["run_changed_at"] = _stamp(draw.choice((made, SINCE + timedelta(hours=30))))
        rules.append(rule)
    names = ("good", "good", "good", "few", "too few", "no model", "no edge", "other settings", "running", "old code")
    references = {}
    for owner in [rule["id"] for rule in rules] + ["live", "ffffffffffff"]:
        if draw.random() < {"live": 0.45, "ffffffffffff": 0.1}.get(owner, 0.8):
            references[owner] = draw.choice((ids[draw.choice(names)],) * 12 + (_run(999),))
    index = {}
    for owner in references:
        if draw.random() < 0.7:
            days = {}
            for day in range(draw.choice((1, 3, 8, 12))):
                date_ = (SINCE - timedelta(days=3) + timedelta(days=day)).date().isoformat()
                days[date_] = draw.choice((ids["paper bad"], ids["paper bad"], ids["paper fair"], ids["paper old"],
                                           ids["paper waiting"], "", _run(998)))
            index[owner] = days
    rows = _rows(draw, [rule["id"] for rule in rules])
    config = draw.choice(("on", "on", "on", "on", "off", "unsaid", "a word", "changed"))
    now = SINCE + timedelta(days=draw.choice((1, 3, 9)), hours=draw.choice((0, 8, 14)))
    steps, resumed = [], draw.choice((None, None, None, _stamp(SINCE + timedelta(days=draw.choice((0, 1, 4))))))
    for number in range(draw.choice((2, 3, 4))):
        step = {"now": _stamp(now), "config": config, "rows": len(rows) if number else int(len(rows) * draw.choice((0.3, 1, 1))),
                "down": draw.random() < 0.08, "resumed": resumed, "paused": draw.random() < 0.06,
                "during": None, "later": draw.choice((0, 0, 299, 301, 3600))}
        if draw.random() < 0.08:  # a resume made once the judgement began
            step["during"] = _stamp(now + timedelta(seconds=1))
        steps.append(step)
        now += timedelta(seconds=draw.choice((30, 900, 86400)))
        if draw.random() < 0.2:
            config = draw.choice(("on", "off", "changed"))
        if draw.random() < 0.2:
            resumed = _stamp(now - timedelta(seconds=draw.choice((1, 3600, 86400))))
    return {"rules": rules, "references": references, "index": index, "rows": rows, "steps": steps}


class _Database:
    """What Edge Watch asks of the database, written down; the pause keeps the statement's two conditions."""

    def __init__(self):
        self.calls, self.rows, self.step, self.paused, self.resumed = [], [], {}, False, None

    def _asked(self, *call):
        from src.admin.errors import DatabaseUnavailable

        self.calls.append(list(call))
        if self.step["down"]:
            raise DatabaseUnavailable("the database is down")

    async def entries_resumed_at(self):
        self._asked("resumed_at")
        return self.resumed

    async def closed_results_since(self, moment, leaving_out=()):
        self._asked("closed_since", _stamp(moment), list(leaving_out))
        return [{"execution_time_close": datetime.fromisoformat(row["at"]), "position_total_performance_percent": row["result"]}
                for row in self.rows if datetime.fromisoformat(row["at"]) >= moment and row["rule_id"] not in leaving_out]

    async def rule_closed_results_since(self, rule_ids, moment):
        self._asked("rules_closed_since", list(rule_ids), _stamp(moment))
        return [{"rule_id": row["rule_id"], "execution_time_close": datetime.fromisoformat(row["at"]),
                 "position_total_performance_percent": row["result"]}
                for row in self.rows if row["rule_id"] in rule_ids and datetime.fromisoformat(row["at"]) >= moment]

    async def pause_entries_by_edge_guard(self, ts, judged_after):
        if self.step["during"]:
            self.resumed = datetime.fromisoformat(self.step["during"])
        self._asked("pause", _stamp(judged_after))
        if self.paused or (self.resumed is not None and self.resumed > judged_after):
            return False
        self.paused = True
        return True


def _write(folder: str, name: str, content: str) -> None:
    path = os.path.join(folder, name)
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w", encoding="utf-8") as written:
        written.write(content)


def _read(path: str) -> str:
    if not os.path.exists(path):
        return ""
    with open(path, encoding="utf-8") as found:
        return found.read()


def _short(judgements: dict) -> dict:
    """The judgements without their cones, each path by its length and its end: the model's own answers hold them."""
    def entry(found):
        if found is None:
            return None
        tracks = {name: {**track, "path": track["path"][-2:], "path_length": len(track["path"])}
                  for name, track in found["tracks"].items()}
        return {**{key: value for key, value in found.items() if key != "cone"}, "tracks": tracks}

    return {**judgements, "live": entry(judgements["live"]),
            "rules": {owner: entry(found) for owner, found in judgements["rules"].items()}}


def _verdicts(judgements: dict) -> list:
    entries = [judgements["live"], *judgements["rules"].values()]
    return [[entry["owner"], name, track["verdict"], track["n"]]
            for entry in entries if entry is not None for name, track in entry["tracks"].items()]


@answers(PACKAGE, "evenings", count=34)
def evenings(draw, count):
    from src.admin import edge_watch as ew
    from src.admin.audit import AuditLog
    from src.admin.backtests import BacktestService
    from src.admin.edge_watch_service import EdgeWatch
    from src.admin.health import edge_watch_entry
    from src.admin.ta_rules import RuleStore
    from src.admin.ta_scripts import ScriptStore

    found = _pool()
    build, built = ew.build_model, {}

    def once(blocks, baseline, *, run_id):
        key = json.dumps([blocks, baseline, run_id])
        if key not in built:
            built[key] = build(blocks, baseline, run_id=run_id)
        return copy.deepcopy(built[key])

    ew.build_model = once
    try:
        for _ in range(count):
            world = _world(draw, found)
            with tempfile.TemporaryDirectory() as folder:
                yield from _play(folder, world, found, (AuditLog, BacktestService, EdgeWatch, RuleStore, ScriptStore,
                                                        edge_watch_entry))
    finally:
        ew.build_model = build


def _play(folder, world, found, classes):
    AuditLog, BacktestService, EdgeWatch, RuleStore, ScriptStore, edge_watch_entry = classes
    config = os.path.join(folder, "config.json")
    root = os.path.join(folder, "backtests")
    for run_id, files in found["runs"].items():
        for name, content in files.items():
            _write(root, f"runs/{run_id}/{name}", content)
    _write(root, "paper/references.json", json.dumps(world["references"]))
    _write(root, "paper/index.json", json.dumps(world["index"]))
    scripts = ScriptStore(os.path.join(folder, "ta"))
    _write(folder, "ta/rules.json", json.dumps({"rules": world["rules"]}))
    _write(folder, "config.json", json.dumps(found["configs"][world["steps"][0]["config"]]))
    service = BacktestService(root=root, prices_root=os.path.join(folder, "prices"), config_path=config, scripts=scripts)
    service._code = CODE
    database, said, clock = _Database(), [], [0.0]

    async def notify(text):
        said.append(["telegram", text])

    watch = EdgeWatch(
        root=root, backtests=service, queries=database, rules=RuleStore(scripts), risk_state=database,
        config_path=config, clock=lambda: clock[0], notify=notify,
        publish=lambda kind, **data: said.append(["publish", kind, data]),
        audit_log=AuditLog(os.path.join(folder, "audit.jsonl")),
    )
    answered = []
    for step in world["steps"]:
        _write(folder, "config.json", json.dumps(found["configs"][step["config"]]))
        clock[0] = datetime.fromisoformat(step["now"]).timestamp()
        database.step, database.rows = step, world["rows"][: step["rows"]]
        database.paused = database.paused or step["paused"]
        database.resumed = step["resumed"] and datetime.fromisoformat(step["resumed"])
        database.calls, said[:] = [], []
        judgements = asyncio.run(watch.tick())
        clock[0] += step["later"]
        health = edge_watch_entry(watch.state(), watch.guard_on())
        audited = [{key: value for key, value in json.loads(line).items() if key != "at"}
                   for line in _read(os.path.join(folder, "audit.jsonl")).splitlines()]
        models = os.path.join(root, "edge_watch", "models")
        answered.append(json.dumps({
            "calls": database.calls, "said": said[:], "verdicts": _verdicts(judgements),
            # The judgements are long: their every figure is held by the digest of them as json.dumps writes them.
            "judged": hashlib.sha256(json.dumps(_short(judgements)).encode()).hexdigest(),
            "kept": _read(os.path.join(root, "edge_watch", "said.json")), "audit": audited,
            "health": [[entry["status"], entry["detail"]] for entry in health],
            "models": sorted(os.listdir(models)) if os.path.isdir(models) else [],
        }))
    yield {"rules": json.dumps({"rules": world["rules"]}), "references": json.dumps(world["references"]),
           "index": json.dumps(world["index"]), "rows": [f"{row['rule_id'] or ''} {row['at']} {row['result']}" for row in world["rows"]], "steps": world["steps"], "answers": answered}
