"""
The console's backtests (src/admin/backtests.py) played: the service over a folder, what is done to it one step after the
other, what each step gives, and the digest of every file after it. Its programs are stand-ins, which end as a step says.
Here, a run asked for, once; the lives of the service are in console_lives.py. Everything is made up.

With CONFORMANCE_WHOLE set, texts and files are written whole instead of by their digest: to see where two of them differ.
"""

import asyncio
import copy
import hashlib
import json
import logging
import os
import re
import tempfile
from datetime import date, datetime, timedelta, timezone
from decimal import Decimal
from pathlib import Path
from unittest import mock

from conformance.reference import answers
from conformance.reference.pine_stores import MONDAY, Hour, Ids

RUNS = "internal/admin/backtests"
NOW = datetime(2026, 10, 19, 20, 0, tzinfo=timezone.utc).timestamp()  # a Monday
RULE, OTHER_RULE = "0123456789ab", "ba9876543210"
CROSS = """//@version=6
indicator("Cross", overlay = true)
import someone/Bands/1 as bands
fast = input.int(9, "Fast")
plot(bands.mid(close, fast), "Mid")
alertcondition(ta.crossover(close, bands.mid(close, fast)), title = "Enter Long", message = '{"action": "long"}')
alertcondition(ta.crossunder(close, bands.mid(close, fast)), title = "Exit", message = '{"action": "close-position"}')
"""
BANDS = """//@version=6
library("Bands")
import someone/Maths/1 as maths

export mid(float source, int length) =>
    maths.half(ta.highest(source, length) + ta.lowest(source, length))
"""
MATHS = """//@version=6
library("Maths")

export half(float value) =>
    value / 2
"""
MATHS_ID, BANDS_ID, CROSS_ID, EDGES_ID = "aaaaaaaaaaaa", "bbbbbbbbbbbb", "cccccccccccc", "eeeeeeeeeeee"


def a_world() -> dict:
    """What every life starts from: the scripts, and the configurations by name."""
    from src.admin import ta_scripts

    with open("etc/config_example.json", encoding="utf-8") as example_file:
        example = json.load(example_file)
    two = copy.deepcopy(example)
    for rule in two["trade"]["rules"]:
        if rule["rule_type"] == "allowed_indices":
            rule["rule_config"]["indice_ids"] = {"us100": "1909050", "ger40": "1909100"}
        if rule["rule_type"] == "market_hours":
            rule["rule_config"]["timezone"] = "America/New_York"
    two["trade"]["config"]["position_management"]["index_between_quotes"] = True
    nothing = copy.deepcopy(example)
    nothing["trade"]["rules"] = [rule for rule in nothing["trade"]["rules"] if rule["rule_type"] != "allowed_indices"]
    with tempfile.TemporaryDirectory() as folder, mock.patch.multiple(ta_scripts, datetime=Hour, secrets=Ids):
        Hour.at = MONDAY
        store = ta_scripts.ScriptStore(folder)
        for Ids.next, name, source in ((MATHS_ID, "Maths", MATHS), (BANDS_ID, "Bands", BANDS), (CROSS_ID, "Cross", CROSS),
                                       (EDGES_ID, "Été à l’Est", CROSS.replace('"Cross"', '"Été"'))):
            store.create(name, source)
        store.save(CROSS_ID, 1, CROSS.replace("input.int(9", "input.int(12"))
        scripts = {str(path.relative_to(folder)): path.read_text(encoding="utf-8")
                   for path in sorted(Path(folder).rglob("*")) if path.is_file()}
    return {"scripts": scripts, "configs": {
        "example": json.dumps(example), "two": json.dumps(two), "nothing": json.dumps(nothing), "broken": "{", "list": "[]",
    }}


@answers(RUNS, "world", count=1)
def worlds(draw, count):
    yield a_world()


# ── what is given and what is answered, as texts ──

WHOLE = bool(os.environ.get("CONFORMANCE_WHOLE"))


def brief(text: str) -> str:
    """A long text by its beginning and its digest."""
    return text if WHOLE or len(text) <= 260 else f"{text[:160]}… {hashlib.sha256(text.encode()).hexdigest()}"


def given_rows(rows):
    """Rows of the database, their moments and days marked so that both languages read them as theirs."""
    def marked(value):
        if isinstance(value, datetime):
            return {"$at": value.isoformat()}
        if isinstance(value, date):
            return {"$on": value.isoformat()}
        return {"$decimal": str(value)} if isinstance(value, Decimal) else value
    return None if rows is None else [{key: marked(value) for key, value in row.items()} for row in rows]


def real_rows(rows):
    def read(value):
        if isinstance(value, dict) and "$at" in value:
            return datetime.fromisoformat(value["$at"])
        if isinstance(value, dict) and "$on" in value:
            return date.fromisoformat(value["$on"])
        return Decimal(value["$decimal"]) if isinstance(value, dict) and "$decimal" in value else value
    return None if rows is None else [{key: read(value) for key, value in row.items()} for row in rows]


class Program:
    """Stands for a program of WATA's: it ends when a step says so, or when the service stops it."""

    def __init__(self, life, name):
        self.life, self.name, self.returncode = life, name, None
        self.ended = asyncio.Event()

    def end(self, code):
        self.returncode = code
        self.ended.set()
        del self.life.programs[self.name]

    async def wait(self):
        await self.ended.wait()
        return self.returncode

    def terminate(self):
        self.life.heard.append(f"asked {self.name} to stop")
        self.end(-15)


class Life:
    """The service over a folder, and what may be done to it, by name."""

    LOGS, EVENING = ("src.admin.backtests",), False

    def __init__(self, root: str, world: dict, told: dict):
        self.root, self.told, self.code = root, told, "today"
        self.heard, self.programs, self.numbered = [], {}, 0
        self.now, self.working, self.fails = NOW, None, None
        for path, text in world["scripts"].items():
            file = Path(root, "ta", path)
            file.parent.mkdir(parents=True, exist_ok=True)
            file.write_text(text, encoding="utf-8")
        if told["config"] in world["configs"]:
            Path(root, "config.json").write_text(world["configs"][told["config"]], encoding="utf-8")
        self.kernel({})
        self.service = self.a_service()

    def a_service(self):
        from src.admin.backtests import BacktestService
        from src.admin.ta_scripts import ScriptStore

        told = self.told
        service = BacktestService(
            root=os.path.join(self.root, "backtests"), prices_root=os.path.join(self.root, "prices"),
            config_path=os.path.join(self.root, "config.json"), scripts=ScriptStore(os.path.join(self.root, "ta")),
            launcher=self.launch, publish=self.publish, clock=lambda: self.now, data=told["data"],
            workers=told["workers"], max_queued=told["queued"], max_period_days=told["longest"], signal_cache_bytes=told["kept"],
        )
        service.on_finished(self.finished)
        if told["kinds"] is not None:
            service.provide_day_kinds(self.kinds, lambda: told["kinds"].get("digest"))
        return service

    def finished(self, run_id, state, request):
        self.heard.append(f"told {run_id} {state} {request.get('name')}")
        if self.told["deaf"]:
            raise ValueError("nobody listens")

    async def kinds(self, first, last):
        if self.told["kinds"].get("fails"):
            raise ValueError(self.told["kinds"]["fails"])
        return {"thresholds": self.told["kinds"]["digest"], "first": first.isoformat(), "last": last.isoformat()}

    def kernel(self, files: dict):
        """What the kernel says of the memory: the files of a cgroup."""
        folder = Path(self.root, "cgroup")
        folder.mkdir(exist_ok=True)
        for name, text in files.items():
            Path(folder, name).write_text(text)

    async def launch(self, arguments, log_path):
        folder = self.folder_of(arguments)
        self.heard.append("started " + json.dumps([part.replace(self.root, "<root>") for part in arguments]))
        if self.fails:
            raise OSError(self.fails)
        with open(log_path, "a", encoding="utf-8") as log:
            log.write("started\n")
        self.programs[folder] = Program(self, folder)
        return self.programs[folder]

    @staticmethod
    def folder_of(arguments):
        return os.path.basename(arguments[arguments.index("--run") + 1]) if "--run" in arguments else "measure"

    def publish(self, event, **data):
        self.heard.append(f"published {event} {json.dumps(data)}")

    def token_hex(self, size):
        assert size == 3
        self.numbered += 1
        return f"{self.numbered:06x}"

    # ── its loop ──

    async def start(self):
        self.working = asyncio.get_running_loop().create_task(self.service.run())

    async def stop(self):
        """As the admin stops (its lifespan): its tasks are cancelled, the programs asked to stop, and the loop ends."""
        left = [task for task in (self.working, self.service._measure_task) if task is not None]
        if self.working is not None:
            self.working.cancel()
        await self.service.close()
        for task in left:
            task.cancel()
        await asyncio.gather(*left, return_exceptions=True)
        self.working = None

    async def quiet(self):
        for _ in range(80):
            await asyncio.sleep(0)
        if (thread := self.service._research_thread) is not None:
            thread.join()

    # ── what may be done ──

    def runs(self) -> list[str]:
        folder = Path(self.root, "backtests", "runs")
        return sorted(path.name for path in folder.iterdir()) if folder.is_dir() else []

    def asked(self, given):
        return {key: value for key, value in given["by"].items()} if given.get("by") else {}

    def do_create(self, given):
        return self.service.create(
            given["body"], journal=real_rows(given.get("signals")), positions=real_rows(given.get("positions")),
            capital=given.get("capital"), execution=given.get("orders"), **self.asked(given))

    def do_extend(self, given):
        rows = real_rows(given.get("signals"))
        kind = ((self.service.request_of(given["run"]).get("source") or {}).get("kind")) if self.service.exists(given["run"]) else None
        return self.service.extend(
            given["run"], date.fromisoformat(given["from"]), date.fromisoformat(given["to"]), name=given["name"],
            nightly=given.get("nightly"), forward=given.get("forward"), journal=rows if kind == "journal" else None,
            raised=rows if kind == "ta_signals" else None, positions=real_rows(given.get("positions")))

    def do_calibrate(self, given):
        return self.service.calibrate(given["run"], name=given["name"], changes=given["changes"], execution=given.get("orders"),
                                      calibrated=given["calibrated"])

    def do_cell(self, given):
        return self.service.run_cell(given["run"], given["cell"], **self.asked(given))

    def do_model_check(self, given):
        return self.service.model_check(given["run"], **self.asked(given))

    def do_stress(self, given):
        return self.service.stress(given["run"], kind=given["kind"], **self.asked(given))

    def do_without_caps(self, given):
        return self.service.without_caps(given["run"], **self.asked(given))

    def do_cancel(self, given):
        return self.service.cancel(given["run"])

    def do_delete(self, given):
        return self.service.delete(given["run"])

    def do_delete_many(self, given):
        return self.service.delete_many(given["runs"])

    def do_update(self, given):
        return self.service.update(given["run"], **given["changes"])

    def do_favourites(self, given):
        return self.service.set_favourites(given["runs"], given["favourite"])

    def do_remake(self, given):
        return self.service.remake(given.get("runs"), stale=given.get("stale", False))

    def do_remake_preview(self, given):
        return self.service.remake_preview()

    def do_remaking(self, given):
        return self.service.remaking()

    def do_stop_remaking(self, given):
        return self.service.stop_remaking()

    def do_newest_of(self, given):
        return self.service.newest_of(given["run"])

    def do_no_entry(self, given):
        return self.service.mark_live_paper_without_entry(given["day"])

    def do_keep_since(self, given):
        return self.service.keep_paper_since(given["owner"], given["day"])

    def do_nothing_to(self, given):
        return self.service.mark_nothing_to_report(given["owner"], given["day"])

    def do_report_since(self, given):
        return [self.service.paper_since(given["owner"]), self.service.nothing_to_report(given["owner"])]

    def do_newest_report(self, given):
        return self.service.newest_paper_report(given["owner"])

    def do_settle_reports(self, given):
        return self.service.settle_paper_reports()

    def do_set_reference(self, given):
        return self.service.set_reference(given["run"])

    def do_reference(self, given):
        return self.service.reference_of(given["run"])

    def do_paper(self, given):
        return self.service.paper(with_reports=given["reports"])

    def do_stale_paper(self, given):
        return self.service.stale_paper_days()

    def do_prune_paper(self, given):
        return self.service.prune_paper(given["days"], date.fromisoformat(given["today"]), keep=set(given["keep"]))

    def do_measure(self, given):
        return self.service.measure_turbos(date.fromisoformat(given["from"]), date.fromisoformat(given["to"]))

    def do_turbo_model(self, given):
        return self.service.turbo_model()

    def do_storage(self, given):
        found = self.service.storage()
        # A made-up root is as long as this machine's temporary folder makes it, and a run's files name none.
        return found

    def do_clear_answers(self, given):
        return self.service.clear_signal_cache()

    def do_prune_answers(self, given):
        return self.service.prune_signal_cache()

    def do_delete_former(self, given):
        return self.service.delete_former()

    def do_get(self, given):
        return self.service.get(given["run"])

    def do_state(self, given):
        return self.service.state(given["run"])

    def do_list(self, given):
        return self.service.list_runs(made_by=given.get("made_by"), experiment=given.get("experiment"), script=given.get("script"),
                                      offset=given["offset"], limit=given["limit"])

    def do_line(self, given):
        service = self.service
        return [service.operator_waiting(), service.waiting_of("claude"), service.idle(), service.under_way]

    def do_results(self, given):
        run, day = given["run"], None if given.get("day") is None else date.fromisoformat(given["day"])
        service = self.service
        return {
            "days": service.days(run), "trades": service.trades(run, day), "signals": service.signals(run, day, given.get("fate")),
            "edge": service.edge(run), "baseline": service.baseline(run), "reconciliation": service.reconciliation(run),
            "model_check": service.model_check_result(run),
        }

    def do_sweep(self, given):
        return self.service.sweep(given["run"])

    def do_breakdowns(self, given):
        return self.service.breakdowns(given["run"])

    def do_risks(self, given):
        found = self.service.day_risk(given["run"], held_short=given["short"])
        return [[day, figures] for day, figures in found.items()]

    def do_to_live(self, given):
        return self.service.to_live(given["run"])

    def do_kept(self, given):
        return self.service.kept(given["run"], given["name"])

    def do_keep(self, given):
        return self.service.keep(given["run"], given["name"], given["content"])

    def do_judged(self, given):
        return self.service.judged(given["run"])

    def do_chosen_in(self, given):
        return self.service.chosen_in(given["run"])

    def do_identity(self, given):
        service = self.service
        run = given["run"]
        return [service.configuration_of(run), service.identity(run)[1], service.made_with_version(run), service.rule_of(run)]

    def do_twins(self, given):
        return [self.service.twin_under_way(given["run"]), self.service.twin_of(given["run"])]

    def do_decomposition(self, given):
        return self.service.decomposition(given["run"])

    def do_offered(self, given):
        return self.service.options(given.get("balance"))

    def do_file(self, given):
        """A file changed by another hand: null takes it away."""
        path = Path(self.root, given["path"])
        if given["text"] is None:
            path.unlink(missing_ok=True)
            return None
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(given["text"], encoding="utf-8")
        if given.get("used"):
            os.utime(path, (given["used"], given["used"]))
        return None

    def do_end(self, given):
        """A program ends, what it leaves written first."""
        folder = Path(self.root, "backtests", *(("_turbo_model",) if given["run"] == "measure" else ("runs", given["run"])))
        for name, text in given["files"].items():
            (folder / name).write_text(text, encoding="utf-8")
        if given.get("said"):
            with open(folder / "output.log", "a", encoding="utf-8") as log:
                log.write(given["said"])
        self.kernel(given.get("kernel") or {})
        self.programs[given["run"]].end(given["code"])

    async def do_stop(self, given):
        await self.stop()

    async def do_start(self, given):
        """The admin starts again, on other code maybe."""
        self.code = given["code"]
        self.service = self.a_service()
        await self.start()

    def do_wait(self, given):
        self.now += given["seconds"]

    def do_cannot_start(self, given):
        self.fails = given["why"]

    # ── a step ──

    def tree(self):
        """
        Every file of the backtests' folder: their digest, or their texts. The runner's answers are told by their size alone: read
        here, they would be those read last, on Linux, and others would be taken for the oldest.
        """
        base = Path(self.root, "backtests")
        files = {str(path.relative_to(base)): f"{path.stat().st_size} bytes".encode() if "_signal_cache" in path.parts else path.read_bytes()
                 for path in sorted(base.rglob("*")) if path.is_file()} if base.is_dir() else {}
        if WHOLE:
            return {path: files[path].decode() for path in sorted(files)}
        whole = hashlib.sha256()
        for path in sorted(files):
            whole.update(f"{path} {len(files[path])}\n".encode() + files[path])
        return whole.hexdigest()[:16]

    async def step(self, what: str, given: dict) -> dict:
        from src.admin.backtest_configurations import UnknownConfiguration
        from src.admin.errors import DatabaseUnavailable, InvalidRequest, NotPossible, UnknownRun
        from src.admin.ta_rules import InvalidRule, RuleNotFound

        before, self.heard = set(self.runs()), []
        self.now += 60
        asked = {"do": what, "given": json.dumps(given)}
        made = {}
        try:
            answer = getattr(self, f"do_{what}")(json.loads(asked["given"]))
            if asyncio.iscoroutine(answer):
                answer = await answer
            said = json.dumps(answer)
        except UnknownRun:
            made["error"] = ["not found", "No such backtest"]
        except UnknownConfiguration:
            made["error"] = ["not found", "No such configuration"]
        except RuleNotFound as e:
            made["error"] = ["not found", str(e)]
        except (InvalidRequest, InvalidRule) as e:
            made["error"] = ["invalid", str(e).replace(self.root, "<root>")]
        except NotPossible as e:
            made["error"] = ["not possible", str(e).replace(self.root, "<root>")]
        except DatabaseUnavailable:
            made["error"] = ["database"]
        except Exception as e:
            # Nothing caught it: a page is answered 500. Go refuses what was asked, and leaves the same files.
            made["error"] = ["crash", type(e).__name__]
        else:
            made["want"] = brief(said.replace(self.root, "<root>"))
        await self.quiet()
        return {**asked, **made, "made": [run for run in self.runs() if run not in before],
                "heard": sorted(line.replace(self.root, "<root>") for line in self.heard), "files": self.tree()}


class Heard(logging.Handler):
    """What the service writes in the log, among the rest of what is heard."""

    def __init__(self, life):
        super().__init__(logging.INFO)
        self.life = life

    def emit(self, record):
        self.life.heard.append(f"{record.levelname} {record.getMessage()}")


async def inline(function, *arguments):
    return function(*arguments)


def played(world: dict, told: dict, plan, works=True, player=Life) -> dict:
    """A life lived: ``plan(life)`` gives its steps one by one, each once the one before is over."""
    from src.price_history import process

    async def live(life):
        if works:
            await life.start()
            await life.quiet()
        for what, given in plan(life):
            steps.append(await life.step(what, given))
        await life.stop()

    steps: list[dict] = []
    with tempfile.TemporaryDirectory() as folder:
        root = os.path.realpath(folder)
        with mock.patch("src.admin.backtests.code_digest", lambda: "today"):
            life = player(root, world, told)
        loggers = [logging.getLogger(name) for name in life.LOGS]
        levels = [logger.level for logger in loggers]
        handler = Heard(life)
        for logger in loggers:
            logger.addHandler(handler)
            logger.setLevel(logging.INFO)
        cgroup = os.path.join(root, "cgroup")
        with (mock.patch("src.admin.backtests.secrets.token_hex", life.token_hex), mock.patch("asyncio.to_thread", inline),
              mock.patch("src.admin.backtests.code_digest", lambda: life.code),
              mock.patch("src.admin.backtests.cgroup_memory", lambda: process.cgroup_memory(cgroup)),
              mock.patch("src.admin.backtests.oom_kills", lambda: process.oom_kills(cgroup))):
            try:
                asyncio.run(live(life))
            finally:
                for logger, level in zip(loggers, levels, strict=True):
                    logger.removeHandler(handler)
                    logger.setLevel(level)
    return {**told, "works": works, **({"evening": True} if player.EVENING else {}), "steps": steps}


# ── what is asked for ──

def pick(draw, *values):
    return copy.deepcopy(draw.choice(values))


def a_told(**more) -> dict:
    return {"config": "example", "data": "database", "workers": 1, "queued": 10, "longest": 365, "kept": None, "kinds": None, "deaf": False, **more}


BARS = ({"type": "range", "ticks": 60}, {"type": "time", "timeframe": "5"}, {"type": "time", "timeframe": "120S"}, {"type": "time", "timeframe": "45S"})
ASSETS = ({"provider": "dukascopy", "key": "us100"}, {"provider": "capital", "key": "US100"}, {"provider": "saxo", "key": "12"})


def a_pine(draw, **more) -> dict:
    source = {
        "kind": "pine", "script": {"id": CROSS_ID, "version": draw.choice([1, 2])}, "asset": pick(draw, *ASSETS[:2]),
        "side": draw.choice(["bid", "ask"]), "bars": pick(draw, *BARS),
        "inputs": pick(draw, [], [{"id": "in_0", "var": "fast", "title": "Fast", "value": 12}]),
        "alerts": [{"title": "Enter Long", "action": "long"}, {"title": "Exit", "action": pick(draw, "close-position", "short")}],
    }
    if draw.random() < 0.3:
        source["from_rule"] = {"id": pick(draw, RULE, OTHER_RULE), "name": "Cross on R60"}
    if draw.random() < 0.2:
        source["alert_calls"] = "message"
    if draw.random() < 0.2:
        source["confidence_plot"] = "Mid"
    return {**source, **more}


def a_chart(draw) -> dict:
    return {"asset": pick(draw, *ASSETS), "side": draw.choice(["bid", "ask"]), "bars": pick(draw, *BARS)}


def a_period(draw, most=6) -> tuple[date, date]:
    first = date(2026, 10, 5) + timedelta(days=draw.randrange(0, 12))
    return first, min(first + timedelta(days=draw.randrange(0, most)), date(2026, 10, 18))


def received(draw, first: date, last: date) -> list[dict]:
    """Signals WATA received, as the database gives them."""
    rows = []
    for number in range(draw.randrange(1, 5)):
        at = datetime(first.year, first.month, first.day, 7 + number, draw.randrange(60), 1, draw.choice([0, 250000]), tzinfo=timezone.utc)
        rows.append({
            "id": number + 1, "signal_uuid": f"signal-{number}", "action": draw.choice(["long", "short", "long", "close-position"]),
            "indice": "us100", "signal_timestamp": at.isoformat(), "received_timestamp": at, "decided_at": at + timedelta(seconds=1),
            "day": last, "confidence": pick(draw, None, Decimal("0.90"), Decimal("1")), "outcome": "executed",
        })
    return rows


def raised_rows(draw, first: date) -> list[dict]:
    return [{
        "id": number + 1, "bar_time": datetime(first.year, first.month, first.day, 8, number, tzinfo=timezone.utc),
        "raised_at": datetime(first.year, first.month, first.day, 8, number + 1, tzinfo=timezone.utc),
        "action": draw.choice(["long", "short", "close-position"]), "script_version": pick(draw, 1, 2, 2, None, True), "price": Decimal("25000.5"),
    } for number in range(draw.randrange(0, 5))]


CHANGES = (
    {}, {}, {"stoploss_percent": -10}, {"stoploss_percent": -12.5, "max_profit_percent": 20}, {"capital": 500}, {"order_seconds": 2},
    {"slippage": 0.01}, {"max_trades_per_day": 3, "cooldown_after_loss_minutes": 0}, {"fill_price": "standing"}, {"day_profit_target": 3},
)
AXES = (
    [{"kind": "setting", "name": "stoploss_percent", "values": [-5, -10]}],
    [{"kind": "setting", "name": "order_seconds", "values": [1, 3]}, {"kind": "setting", "name": "slippage", "values": [0, 0.01]}],
    [{"kind": "input", "name": "in_0", "values": [9, 12, 15]}],
    [{"kind": "input", "name": "in_0", "values": [9, 12]}, {"kind": "setting", "name": "max_profit_percent", "values": [10, 20.5]}],
)


def a_body(draw, kind: str, first: date, last: date) -> dict:
    """What a form, an agent or paper trading asks."""
    body = {"from": first.isoformat(), "to": last.isoformat(), "indice": "us100"}
    if kind in ("pine", "sweep"):
        body["source"] = a_pine(draw)
    elif kind == "journal":
        body["source"], body["chart"] = {"kind": "journal"}, a_chart(draw)
    else:
        body["source"], body["chart"] = {"kind": "ta_signals", "rule": {"id": RULE, "name": pick(draw, "Cross", "")}}, a_chart(draw)
    if kind == "sweep":
        body["sweep"] = {"axes": pick(draw, *AXES)}
        if draw.random() < 0.5:
            body["sweep"].update(held_out=draw.choice([0.1, 0.25, 0.5]), walk_forward=pick(draw, None, {}, {"train_days": 3, "test_days": 2}),
                                 trials_before=pick(draw, None, 0, 12))
    if draw.random() < 0.7:
        body["changes"] = pick(draw, *CHANGES)
    if draw.random() < 0.5:
        body["name"] = pick(draw, "A run", " Été  ", "", None, "x" * 120)
    if draw.random() < 0.4:
        body["tags"] = pick(draw, [], ["a", " b ", "a", ""], ["night"])
    if draw.random() < 0.4 and kind != "sweep":
        body["baseline"] = pick(draw, {}, {"repetitions": 0}, {"repetitions": 500, "seed": 7})
    return body


def orders_of(draw, enough=True) -> dict:
    names = ("order_seconds", "slippage_buy", "slippage_sell", "slippage_buy_next", "slippage_sell_next", "slippage_exit", "exit_slippage_percent",
             "signal_delay_seconds")
    return {"from": "2026-07-20", "to": "2026-10-19",
            "samples": {name: [round(draw.uniform(-0.02, 0.2), 4) for _ in range(12 if enough else draw.randrange(0, 12))]
                        for name in names}}


def a_by(draw) -> dict:
    return pick(draw, None, None, None, {"made_by": "claude", "made_via": "mac", "experiment": "a1b2c3", "lockbox": {"from": "2026-12-01", "to": None}},
                {"made_by": "claude", "made_via": "agent:20261019-200000-abcdef"})


ODD = (None, "", 0, 1, -1, True, False, 1.5, "x", [], {}, ["x"], {"x": 1}, "2026-13-01", " ", 10**7)


def spoiled(draw, body: dict) -> dict:
    """The same with something wrong, or odd, somewhere."""
    body = copy.deepcopy(body)
    at = body
    path = []
    while isinstance(at, dict) and at:
        key = draw.choice(list(at))
        path.append((at, key))
        if not isinstance(at[key], dict) or draw.random() < 0.3:
            break
        at = at[key]
    holder, key = path[-1]
    if draw.random() < 0.2:
        del holder[key]
    elif isinstance(holder[key], list) and holder[key] and draw.random() < 0.5:
        inner = draw.randrange(len(holder[key]))
        holder[key][inner] = pick(draw, *ODD)
    else:
        holder[key] = pick(draw, *ODD)
    return body


REFUSED = (
    {"turbos": "modelled"}, {"turbos": "made up"}, {"turbos": "recorded"}, {"from": "2026-10-20", "to": "2026-10-21"}, {"to": "2026-10-01"},
    {"from": "2025-10-19", "to": "2026-10-18"}, {"from": "2025-10-18", "to": "2026-10-18"}, {"indice": "ger40"}, {"indice": "spx"},
    {"name": "x" * 121}, {"tags": ["x"] * 7}, {"tags": ["x" * 25]}, {"changes": {"stoploss_percent": 5}}, {"changes": {"unknown": 1}},
    {"changes": {"execution": "measured"}}, {"sweep": {"axes": []}}, {"sweep": {"axes": [{"kind": "input", "name": "fast", "values": [1]}]}},
    {"sweep": {"axes": [{"kind": "setting", "name": "stoploss_percent", "values": [5, -5]}]}}, {"sweep": {"axes": AXES[0], "held_out": 0.05}},
    {"sweep": {"axes": AXES[0], "held_out": 0.51}}, {"sweep": {"axes": AXES[0], "held_out": True}}, {"sweep": {"axes": AXES[0], "walk_forward": [1]}},
    {"sweep": {"axes": AXES[0], "walk_forward": {"train_days": 0, "test_days": 1}}}, {"sweep": {"axes": AXES[0], "walk_forward": {"train_days": 2}}},
    {"sweep": {"axes": AXES[0], "trials_before": -1}}, {"sweep": {"axes": AXES[0], "trials_before": 1000001}}, {"sweep": "yes"},
    {"sweep": {"axes": [{"kind": "setting", "name": "execution", "values": ["fixed", "measured"]}]}},
    {"baseline": {"repetitions": 501}}, {"baseline": {"repetitions": 1.0}}, {"baseline": {"seed": -1}}, {"baseline": {"seed": True}},
    {"paper": {"rule": RULE, "day": "2026-10-13"}}, {"paper": {"rule": RULE, "report": True}}, {"paper": {"rule": "live", "report": True}},
    {"paper": {}}, {"paper": "yes"}, {"paper": {"rule": OTHER_RULE, "report": True}},
)
SOURCES = (
    {"script": None}, {"script": {}}, {"script": {"id": CROSS_ID, "version": 3}}, {"script": {"id": "ffffffffffff", "version": 1}},
    {"script": {"id": BANDS_ID, "version": 1}}, {"script": {"id": CROSS_ID, "version": "1"}}, {"script": {"id": EDGES_ID, "version": 1}},
    {"asset": None}, {"asset": {"provider": "saxo", "key": "0"}}, {"asset": {"provider": "saxo", "key": "7"}}, {"asset": {"provider": "capital", "key": "us100"}},
    {"asset": {"provider": "dukascopy", "key": "US100"}}, {"asset": {"provider": "yahoo", "key": "x"}}, {"asset": {"provider": "capital", "key": 5}},
    {"side": "mid"}, {"side": None}, {"bars": None}, {"bars": {"type": "range", "ticks": 0}}, {"bars": {"type": "time", "timeframe": "7S"}},
    {"alerts": []}, {"alerts": [{"title": "Exit", "action": "ignore"}]}, {"alerts": [{"title": "Exit", "action": "message"}]},
    {"alert_calls": "long"}, {"confidence_plot": "x" * 121}, {"confidence_plot": 5}, {"confidence_plot": ""}, {"from_rule": {"id": 5, "name": None}},
    {"from_rule": {"name": "x" * 81}}, {"from_rule": {"id": "x" * 20, "name": "Y"}}, {"from_rule": []}, {"kind": "other"}, {"inputs": [{"id": "fast", "value": 1}]},
)


def calibration_file(draw, indice="us100") -> str:
    return json.dumps({
        "made_at": "2026-10-19T06:00:00Z", "underlying": "dukascopy/us100", "indice": indice, "days": pick(draw, [], ["2026-10-13"], ["2026-10-13", "2026-10-14"]),
        "few_days": draw.random() < 0.5, "directions": {"long": {"euros_per_point": 0.0086}, "short": {"euros_per_point": 0.0085}},
        "quoting": {"first": "08:00"}, "issuer": pick(draw, None, "SG"),
    })


def a_plain(kind: str) -> dict:
    """A request with nothing to refuse."""
    body = {"from": "2026-10-13", "to": "2026-10-15", "indice": "us100", "source": {"kind": kind}}
    if kind != "pine":
        body["chart"] = {"asset": {"provider": "capital", "key": "US100"}, "side": "bid", "bars": {"type": "range", "ticks": 60}}
        if kind == "ta_signals":
            body["source"]["rule"] = {"id": RULE, "name": "Cross"}
        return body
    body["source"].update(script={"id": CROSS_ID, "version": 1}, asset={"provider": "dukascopy", "key": "us100"}, side="bid",
                          bars={"type": "time", "timeframe": "5"}, inputs=[], alerts=[{"title": "Enter Long", "action": "long"}])
    return body


def each_refusal():
    """Every request that is refused, or odd, for one reason alone."""
    for change in REFUSED:
        kind = "journal" if "live" in str(change.get("paper")) else "ta_signals" if "paper" in change else "pine"
        yield {**a_plain(kind), **change}
    for change in SOURCES:
        yield {**a_plain("pine"), "source": {**a_plain("pine")["source"], **change}}
    for chart in (None, [], {}, {"side": "mid"}, {"bars": None}, {"asset": {"provider": "saxo", "key": "x"}}):
        for kind in ("journal", "ta_signals"):
            whole = a_plain(kind)
            yield {**whole, "chart": {**whole["chart"], **chart} if chart else chart}
    for rule in (None, {}, {"id": RULE}, {"id": "x"}, {"name": "Cross"}, {"id": RULE, "name": ""}, {"id": RULE, "name": "y" * 200}, "x"):
        yield {**a_plain("ta_signals"), "source": {"kind": "ta_signals", "rule": rule}}
    yield from (None, [], "a run", {})


@answers(RUNS, "asked", count=110)
def asked(draw, count):
    """A run asked for, once: what is made of the request, or why it is refused. Nothing runs."""
    world = a_world()
    rows = given_rows([{"action": "long", "indice": "us100", "received_timestamp": datetime(2026, 10, 13, 8, 0, 1, tzinfo=timezone.utc)}])
    for body in each_refusal():
        given = {"body": body, "by": None, "signals": rows}
        yield played(world, a_told(), lambda life, given=given: iter([("create", given)]), works=False)
    for number in range(count):
        kind = draw.choice(["pine", "pine", "sweep", "journal", "raised"])
        first, last = a_period(draw)
        body = a_body(draw, kind, first, last)
        more = {}
        way = number % 5
        if way == 1:
            body.update(pick(draw, *REFUSED))
        elif way == 2 and kind in ("pine", "sweep"):
            body["source"].update(pick(draw, *SOURCES))
        elif way == 3:
            body = spoiled(draw, body)
        elif way == 4 and kind in ("journal", "raised"):
            day = first.isoformat()
            body["to"] = pick(draw, day, day, body["to"])
            owner = "live" if kind == "journal" else RULE
            body["paper"] = pick(draw, {"rule": owner, "day": day}, {"rule": owner, "report": True}, {"rule": owner, "day": "2026-10-01"})
        given = {"body": body, "by": a_by(draw)}
        if kind == "journal":
            given["signals"] = pick(draw, received(draw, first, last), received(draw, first, last), received(draw, first, last), [], None)
            given["positions"] = pick(draw, None, [], [{"position_id": "1", "opened": datetime(2026, 10, 13, 7, tzinfo=timezone.utc), "x": Decimal("1.5")}])
        elif kind == "raised":
            given["signals"] = pick(draw, raised_rows(draw, first), raised_rows(draw, first), None)
        for name in ("signals", "positions"):
            if name in given:
                given[name] = given_rows(given[name])
        if draw.random() < 0.3:
            given["capital"] = pick(draw, 21.82, 1500)
        if draw.random() < 0.25:
            body.setdefault("changes", {})
            if isinstance(body["changes"], dict):
                body["changes"]["execution"] = "measured"
            given["orders"] = pick(draw, None, orders_of(draw), orders_of(draw), orders_of(draw, enough=False))
        more["config"] = draw.choice(["example"] * 12 + ["two", "two", "nothing", "broken", "list", "absent"])
        more["queued"] = draw.choice([10, 10, 10, 10, 10, 10, 10, 0])
        steps = []
        if draw.random() < 0.35:
            body["turbos"] = pick(draw, "modelled", "modelled", body.get("turbos"))
            steps.append(("file", {"path": "backtests/_turbo_model/calibration.json",
                                   "text": pick(draw, calibration_file(draw), calibration_file(draw), calibration_file(draw, "ger40"), "{}", "[")}))
        steps.append(("create", given))
        yield played(world, a_told(**more), lambda life, steps=steps: iter(steps), works=False)


@answers(RUNS, "digests", count=8)
def digests(draw, count):
    """The digest of the code that decides a run's result, over folders that hold some of it and some of the rest."""
    from src.backtest import figures

    counted = [part for part in figures._CODE if part.endswith(".py")] + [figures._RUNNER]
    folders = [part for part in figures._CODE if not part.endswith(".py")]
    others = ["src/admin/backtests.py", "src/trade/rules.py", "src/ta_engine/engine.py", "README.md", "src/ta_engine/runner/check.mjs"]
    for i in range(count):
        # Whole once; then with some of it missing, as an image without the runner built has.
        files = [name for name in counted if not i or draw.random() < 0.9]
        for folder in folders:
            files += [f"{folder}/{name}" for name in ("run.py", "figures.py", "Z.py", "a/b.py", "a.py", "a-b.py", "notes.txt", "__pycache__/run.cpython-314.pyc", "é.py")
                      if not i or draw.random() < 0.8]
        files += [name for name in others if draw.random() < 0.5]
        tree = {name: draw.choice(("", "x = 1\n", "# é\n", name)) for name in files}
        with tempfile.TemporaryDirectory() as root:
            for name, content in tree.items():
                os.makedirs(os.path.dirname(os.path.join(root, name)), exist_ok=True)
                with open(os.path.join(root, name), "w", encoding="utf-8") as out:
                    out.write(content)
            yield {"tree": tree, "digest": figures.code_digest(root)}
