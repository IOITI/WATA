"""
Whole plays of the forward checks (``internal/admin/forward``): experiments concluded on made-up runs, a check started
for each, then evening after evening its run asked, made to end one way or another, and settled, while the operator
stops a check, a candidate is made again or removed, a lock box is set and other work waits in the line. What each step
keeps, writes in the journal, says on Telegram, tells the pages and asks of the backtests is Python's answer.
"""

import asyncio
import hashlib
import itertools
import json
import os
import random
import re
import shutil
import tempfile
from datetime import date, datetime, timedelta, timezone
from unittest import mock

from conformance.reference import answers
from conformance.reference.edgeguard import _configs, _read, _run_files, _weekdays, _write

PACKAGE = "internal/admin/forward"
RUN = re.compile(r"\d{8}-\d{6}-[0-9a-f]{6}")
# The days paper trading has of the signals received, and the runs made of them.
PAPER = ("20261102-000000-00000a", "20261102-000000-00000b")


def _template(number: int) -> str:
    return f"20261001-100000-{number:06x}"


def _made_again(number: int) -> str:
    return f"20261002-100000-{number:06x}"


def _pool(live: dict) -> dict:
    """The candidates' results, by kind: what their runs' folders hold but what was asked of them."""
    found = {}
    for kind, (seed, days, mean, spread, per_day) in {
        "good": (1, 45, 1.5, 3.0, (1, 2, 2, 3)), "few": (2, 24, 2.0, 2.0, (1, 2)),
        "too few": (3, 12, 2.0, 2.0, (1, 2)), "no model": (4, 5, 1.5, 3.0, (1, 2)),
        "no edge": (5, 45, -4.0, 2.0, (2, 3)), "running": (6, 45, 1.5, 3.0, (1, 2)),
    }.items():
        files = _run_files(_weekdays(days), seed, mean, spread, per_day, live,
                           state="running" if kind == "running" else "done")
        del files["request.json"]
        found[kind] = {**files, "sources/script.pine": "//@version=6"}
    return found


def _candidate(draw, number: int) -> tuple[str, dict]:
    """What a candidate is made of: its kind and what was asked of it."""
    kind = draw.choice(("good",) * 10 + ("few", "too few", "no model", "no edge", "running"))
    tested = _weekdays({"good": 45, "few": 24, "too few": 12, "no model": 5, "no edge": 45, "running": 45}[kind])
    source = {"kind": "journal", "signals": 3, "entries": 3} if draw.random() < 0.3 else {"kind": "pine", "name": "S"}
    request = {"kind": "run", "name": f"Candidate {number}", "from": tested[0], "to": tested[-1], "source": source,
               "tags": ["a"], "baseline": {"repetitions": 20, "seed": 1}, "favourite": True, "asked_by": "x"}
    other = draw.random()
    if other < 0.04:
        request["kind"] = "sweep"
    elif other < 0.08:
        request[draw.choice(("paper", "forward_of", "stress_of", "noise_of", "model_check_of"))] = _template(99)
    return kind, request


def _plan(draw, number: int) -> dict:
    """What a step does to the folder before the checks catch up."""
    step = {"later": draw.choice((1, 1, 1, 1, 3, 7, 0)) if number else draw.choice((0, 1, 3)),
            "hour": draw.choice((20, 21, 22, 23, 6) * 4 + (10, 14)), "finish": [], "stop": None, "remake": None,
            "remove": None, "busy": draw.random() < 0.05, "nightly": draw.random() < 0.06, "down": draw.random() < 0.06,
            "empty": draw.random() < 0.08, "box": None, "favourite": draw.random() < 0.15, "reference": draw.random() < 0.1}
    if draw.random() < 0.88:
        state = draw.choice(("done",) * 14 + ("failed", "cancelled", "interrupted", "running", "removed"))
        step["finish"] = [state, draw.randrange(10_000), draw.choice((150, 150, 100, 0, -100, -300, -400)),
                          draw.choice((0, 1, 2, 3, 3, 12))]
    if draw.random() < 0.07:  # far enough on for sixty days to be judged, or for a period too long
        step["later"] = draw.choice((95, 95, 95, 420))
        if step["finish"]:
            step["finish"][2:] = [150, draw.choice((0, 1))]
    if draw.random() < 0.05:
        step["stop"] = draw.randrange(3)
    if draw.random() < 0.08:
        step["remake"] = draw.randrange(3)
    if draw.random() < 0.03:
        step["remove"] = draw.randrange(3)
    if draw.random() < 0.06:
        first = date(2026, 11, 1) + timedelta(days=draw.randrange(120))
        last = draw.choice((None, first + timedelta(days=draw.randrange(20))))
        step["box"] = json.dumps({"from": first.isoformat(), "to": last and last.isoformat()})
    return step


def _world(draw) -> dict:
    from src.backtest.settings import from_config
    from src.research.experiments import ExperimentJournal

    config = _configs()["on"]
    live = from_config(config).to_dict()
    count = draw.choice((1, 1, 2, 2, 3))
    files, candidates, kinds = {}, [], {}
    named = itertools.count(1)
    with (tempfile.TemporaryDirectory() as folder, mock.patch("secrets.token_hex", lambda _: f"{next(named):06x}")):
        journal = ExperimentJournal(os.path.join(folder, "experiments.jsonl"), os.path.join(folder, "lockbox.json"),
                                    clock=lambda: datetime(2026, 11, 3, tzinfo=timezone.utc).timestamp())
        experiments = []
        for number in range(1, count + 1):
            title = draw.choice(("Trend", "A title " + "long " * 30, "Cross \"R60\""))
            family = draw.choice(("kernel", "vwap"))
            experiment = journal.new(title, "it holds", family, new_family=True) if False else journal.new(
                title, "it holds", family)
            experiment = experiment["experiment"]
            run = _template(number)
            kinds[run], request = _candidate(draw, number)
            files[f"runs/{run}/request.json"] = json.dumps(request)
            if draw.random() > 0.05:
                journal.record_run(experiment, run, kind="run", trials=1)
            if draw.random() < 0.3:
                # Another run of the family had seen later days.
                later = _template(number + 20)
                files[f"runs/{later}/request.json"] = json.dumps(
                    {"to": (date(2026, 11, 2) + timedelta(days=draw.randrange(1, 9))).isoformat()})
                journal.record_run(experiment, draw.choice((later, _template(98))), kind="sweep", trials=4)
            if draw.random() > 0.05:
                journal.conclude(experiment, draw.choice(("kept", "kept", "rejected")), "because", candidate=run)
            experiments.append(experiment)
            candidates.append(run)
        written = _read(os.path.join(folder, "experiments.jsonl"))
    starts = [[experiments[i], candidates[i]] for i in range(count)]
    if draw.random() < 0.2:
        starts.append([draw.choice((experiments[0], "e-none")), draw.choice((candidates[-1], _template(97)))])
    # Checks there already: nine or ten, so that the limit is met; their candidates are gone.
    filler = draw.choice((0,) * 12 + (9, 10))
    paper = {}
    days = [day for day in (date(2026, 11, 3) + timedelta(days=i) for i in range(80)) if day.weekday() < 5]
    if draw.random() < 0.6:
        for i, run in enumerate(PAPER):
            files[f"runs/{run}/status.json"] = json.dumps({"state": "done"})
            files[f"runs/{run}/days.json"] = json.dumps(
                [{"status": "tested" if i == 0 else "closed", "day_percent": 0.123456, "trades": 1}])
        paper = {"live": {day.isoformat(): draw.choice((PAPER[0], PAPER[0], PAPER[1], "")) for day in days}}
    return {"config": json.dumps(config), "kinds": kinds, "files": files, "journal": written, "starts": starts, "filler": filler,
            "paper": json.dumps(paper), "steps": [_plan(draw, number) for number in range(draw.choice((4, 6, 9, 14)))]}


def _filler(count: int) -> str:
    checks = {}
    for number in range(count):
        check_id = f"f{0xee000000 + number:08x}"
        checks[check_id] = {
            "id": check_id, "experiment": f"old{number}", "title": "Old", "family": "old", "made_via": None,
            "candidate": _template(90), "first_candidate": _template(90), "start": "2026-11-03", "state": "active",
            "started_at": "2026-11-01T00:00:00Z", "by": None, "ended_at": None, "why": None, "last": None,
            "judgement": None, "path": [], "days": [], "said": None, "history": []}
    return json.dumps({"checks": checks})


class _Named:
    """The ids of the runs a play makes, each by the order it appeared in: they are drawn at random."""

    def __init__(self, known):
        self.known, self.names = set(known), {}

    def __call__(self, text: str) -> str:
        def named(found):
            run = found.group(0)
            if run in self.known:
                return run
            return self.names.setdefault(run, f"made-{len(self.names) + 1}")

        return RUN.sub(named, text)


class _Queries:
    def __init__(self):
        self.down = self.empty = False

    async def journal_between(self, first, last):
        from src.admin.errors import DatabaseUnavailable

        if self.down:
            raise DatabaseUnavailable("the database is down")
        return [] if self.empty else [{"action": "long", "signal_uuid": "a"}, {"action": "short", "signal_uuid": "b"}]

    async def closed_positions(self, first, last):
        return []


def _finish(root: str, run: str, plan: list) -> None:
    """The check's run made to end as the plan says: a tested day for each weekday it was asked over."""
    state, seed, mean, per_day = plan
    folder = os.path.join(root, "runs", run)
    if state == "removed":
        shutil.rmtree(folder)
        return
    _write(folder, "status.json", json.dumps({"state": state}))
    if state != "done":
        return
    request = json.loads(_read(os.path.join(folder, "request.json")))
    first, last = date.fromisoformat(request["from"]), date.fromisoformat(request["to"])
    days = [(first + timedelta(days=i)).isoformat() for i in range((last - first).days + 1)
            if (first + timedelta(days=i)).weekday() < 5]
    trades, records = [], []
    for number, day in enumerate(days):
        cents = [mean + (seed * 7919 + number * 104729 + slot * 1299709) % 601 - 300 for slot in range(per_day)]
        trades += [{"day": day, "performance_percent": value / 100,
                    "exit": {"filled_at": f"{day}T{9 + slot:02d}:30:00Z"}} for slot, value in enumerate(cents)]
        closed = (seed + number) % 19 == 0
        records.append({"day": day, "status": "closed" if closed else "tested", "day_percent": sum(cents) / 100,
                        "trades": per_day})
    _write(folder, "trades.json", json.dumps(trades))
    _write(folder, "days.json", json.dumps(records))
    _write(folder, "summary.json", json.dumps({"made_with": {"code": "c"}, "figures": {}}))


def _digest(value) -> str:
    return hashlib.sha256(value.encode()).hexdigest()[:16]


def _play(folder: str, world: dict, pool: dict) -> list[str]:
    from src.admin import forward_checks
    from src.admin.backtests import BacktestService
    from src.admin.errors import NotPossible
    from src.admin.ta_scripts import ScriptStore

    config = os.path.join(folder, "config.json")
    root = os.path.join(folder, "backtests")
    _write(folder, "config.json", world["config"])
    for name, content in world["files"].items():
        _write(root, name, content)
    for run, kind in world["kinds"].items():
        for name, content in pool[kind].items():
            _write(root, f"runs/{run}/{name}", content)
    _write(root, "_research/experiments.jsonl", world["journal"])
    _write(root, "paper/index.json", world["paper"])
    if world["filler"]:
        _write(root, "_research/forward/checks.json", _filler(world["filler"]))
    named = _Named([*PAPER,
                    *(_template(n) for n in range(100)), *(_made_again(n) for n in range(100))])
    now = [datetime(2026, 11, 4, 21, tzinfo=timezone.utc)]
    said, queries, counted = [], _Queries(), [0]

    class _Counted:
        def token_hex(self, size):
            counted[0] += 1
            return f"{counted[0]:0{size * 2}x}"

    real = forward_checks.secrets
    forward_checks.secrets = _Counted()

    async def notify(text):
        said.append(["telegram", text])

    def made(nightly):
        service = BacktestService(root=root, prices_root=os.path.join(folder, "prices"), config_path=config,
                                  scripts=ScriptStore(os.path.join(folder, "ta")), clock=lambda: now[0].timestamp())
        service._code = "c"
        service.journal._clock = lambda: now[0].timestamp()
        checks = forward_checks.ForwardChecks(
            root=root, backtests=service, queries=queries, config_path=config, nightly=nightly, notify=notify,
            publish=lambda kind, **data: said.append(["publish", kind, data]), clock=lambda: now[0].timestamp())
        return service, checks

    class _Nightly:
        due_now = False

        def due(self, moment):
            return [1] if self.due_now else []

    nightly = _Nightly()

    def kept() -> dict:
        text = _read(os.path.join(root, "_research", "forward", "checks.json"))
        return json.loads(text)["checks"] if text else {}

    def listed() -> set:
        return set(os.listdir(os.path.join(root, "runs")))

    lines, seen = [world["journal"].count("\n")], [listed()]

    def told(extra: dict) -> str:
        """Everything a step left: what changed, and a digest of all the checks file holds."""
        events = _read(os.path.join(root, "_research", "experiments.jsonl")).splitlines()
        journal = [{key: value for key, value in json.loads(line).items() if key not in ("at", "id")}
                   for line in events[lines[0]:]]
        lines[0] = len(events)
        runs = listed()
        asked = []
        for run in sorted(runs - seen[0]):
            files = [_read(os.path.join(root, "runs", run, name)) for name in ("request.json", "settings.json")]
            asked.append([named(run), _digest(named(files[0])), _digest(files[1]),
                          _read(os.path.join(root, "runs", run, "journal.json")) != ""])
        gone = sorted(named(run) for run in seen[0] - runs)
        seen[0] = runs
        checks = kept()
        short = [[check_id[-2:], entry["state"], entry["why"], named(entry["candidate"]),
                  entry["last"] and [entry["last"]["to"], entry["last"]["run"] and named(entry["last"]["run"]),
                                     entry["last"]["error"], entry["last"]["settled"]],
                  entry["judgement"] and [entry["judgement"]["verdict"], entry["judgement"]["n"]],
                  len(entry["days"]), entry["said"], len(entry["history"]), len(entry.get("champion") or {})]
                 for check_id, entry in checks.items() if not check_id.startswith("fee")]
        models = os.path.join(root, "_research", "forward", "models")
        out = json.loads(named(json.dumps({
            "said": sorted(said, key=json.dumps), "journal": journal, "checks": short, "new": asked, "gone": gone,
            "models": sorted(os.listdir(models)) if os.path.isdir(models) else [], **extra})))
        out["file"] = _digest(named(json.dumps(checks)))
        said.clear()
        return json.dumps(out)

    async def play() -> list[str]:
        answered, started = [], []
        service, checks = made(nightly)
        for experiment, candidate in world["starts"]:
            try:
                started.append(checks.start(experiment, candidate, by="operator")["id"])
                refused = None
            except NotPossible as e:
                refused = str(e)
            await asyncio.gather(*checks._telling)
            answered.append(told({"refused": refused}))
        for step in world["steps"]:
            now[0] = (now[0] + timedelta(days=step["later"])).replace(hour=step["hour"])
            queries.down, queries.empty, nightly.due_now = step["down"], step["empty"], step["nightly"]
            entries = [kept().get(check_id) for check_id in started]
            if step["finish"]:
                for entry in entries:
                    last = (entry or {}).get("last") or {}
                    if last.get("run") and not last.get("settled") and os.path.isdir(os.path.join(root, "runs", last["run"])):
                        _finish(root, last["run"], step["finish"])
            chosen = lambda i: entries[i % len(entries)] if entries else None  # noqa: E731
            if step["remake"] is not None and (entry := chosen(step["remake"])):
                old = entry["candidate"]
                new = _made_again(len(answered))
                source = os.path.join(root, "runs", old)
                if os.path.isdir(source) and not os.path.isdir(os.path.join(root, "runs", new)):
                    shutil.copytree(source, os.path.join(root, "runs", new))
                    _write(root, f"runs/{old}/remade.json", json.dumps({"by": new}))
            if step["remove"] is not None and (entry := chosen(step["remove"])):
                shutil.rmtree(os.path.join(root, "runs", entry["candidate"]), ignore_errors=True)
            if step["favourite"] or step["reference"]:
                for entry in entries:
                    run = (entry or {}).get("last_run_settled")
                    if run and os.path.isdir(os.path.join(root, "runs", run)):
                        if step["favourite"]:
                            request = json.loads(_read(os.path.join(root, "runs", run, "request.json")))
                            _write(root, f"runs/{run}/request.json", json.dumps({**request, "favourite": True}))
                        else:
                            _write(root, "paper/references.json", json.dumps({"live": run}))
            if step["box"]:
                _write(root, "_research/lockbox.json", step["box"])
            seen[0] = listed()
            service, checks = made(nightly)
            if step["busy"]:
                try:
                    service.extend(world["starts"][0][1], date(2026, 9, 1), date(2026, 9, 2), name="Busy",
                                   nightly={"configuration": "x"}, journal=[{"action": "long"}], positions=[])
                except Exception:
                    pass
                seen[0] = listed()
            stopped = None
            if step["stop"] is not None and started:
                try:
                    checks.stop(started[step["stop"] % len(started)])
                except NotPossible as e:
                    stopped = str(e)
            asked = await checks.catch_up()
            await asyncio.gather(*checks._telling)
            answered.append(told({"asked": asked, "stopped": stopped}))
        whole = [checks.checks(), [checks.check(check_id) for check_id in started], checks.board(),
                 checks.of_experiments()]
        answered.append(json.dumps([checks.active(), *(_digest(named(json.dumps(part))) for part in whole)]))
        return answered

    try:
        return asyncio.run(play())
    finally:
        forward_checks.secrets = real


@answers(PACKAGE, "pool", count=1)
def pool(draw, count):
    from src.backtest.settings import from_config

    yield {"runs": _pool(from_config(_configs()["on"]).to_dict())}


@answers(PACKAGE, "plays", count=10)
def plays(draw, count):
    from src.admin import edge_watch as ew

    build, built = ew.build_model, {}

    def once(blocks, baseline, *, run_id):
        key = json.dumps([blocks, baseline, run_id])
        if key not in built:
            built[key] = json.dumps(build(blocks, baseline, run_id=run_id))
        return json.loads(built[key])

    ew.build_model = once
    from src.backtest.settings import from_config

    results = _pool(from_config(_configs()["on"]).to_dict())
    try:
        for _ in range(count):
            world = _world(draw)
            with tempfile.TemporaryDirectory() as folder:
                answered = _play(folder, world, results)
            yield {**world, "answers": answered}
    finally:
        ew.build_model = build
