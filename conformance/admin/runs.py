"""
The runs the benches of the backtests start from: told once by the players that hold the two services to each other
(conformance/reference), and copied to both sides, so that the two have the same files, byte for byte. And the days real
runs are made on: what the price recorder, the Capital.com feed and WATA's own orders would have left of a week.
"""

import csv
import datetime
import functools
import gzip
import json
import os
import random
import shutil
import subprocess
import tempfile
import time

from conformance import backtests, markets
from conformance.admin import compare
from conformance.admin.world import NOW
from conformance.harness import ROOT, go_program
from conformance.reference import console_evenings
from conformance.reference.console_evenings import Evening, Evenings, a_rule, raised_on, signals_on
from conformance.reference.console_lives import AGENT, CGROUP, CLAUDE
from conformance.reference.console_runs import OTHER_RULE, RULE, a_told, a_world, played

RUNS = "/api/backtests"
# The runs' scripts are of October: nothing recorded there, so that what is made again of them tests no day.
OCTOBER = {"from": "2026-10-12", "to": "2026-10-16"}
CAPS = {"day_profit_target": 2.5, "max_day_loss": -4, "max_trades_per_day": 2, "cooldown_after_loss_minutes": 30, "max_consecutive_losses": 2}


# ── told ──


def _the_runs(tell: Evenings, runs: dict[str, str]):
    """A run of each kind, what was asked of them since, and how each ended."""
    from src.admin.paper import last_finished_day
    from src.backtest.figures import code_digest

    def newest(name: str) -> str:
        runs[name] = tell.newest()
        return runs[name]

    yield tell.writes()
    yield from tell.measured()
    runs["idea"] = yield from tell.made("pine", by=CLAUDE, changes={}, baseline={}, turbos="modelled", **OCTOBER)
    yield tell.tried(runs["idea"])
    runs["journal"] = yield from tell.made("journal", baseline={}, tags=["a", "é"], **OCTOBER)
    runs["raised"] = yield from tell.made("raised", **OCTOBER)
    runs["of today"] = yield from tell.made("pine", code=code_digest(), changes={"stoploss_percent": -12.5}, baseline={}, **OCTOBER)
    runs["fixed"] = yield from tell.made("pine", changes={"order_seconds": 2.5, "slippage": 0.02}, baseline={}, **OCTOBER)
    yield "stress", {"run": runs["fixed"], "kind": "fills"}
    yield tell.ends(newest("stress"))
    yield "stress", {"run": runs["fixed"], "kind": "noise"}
    yield tell.ends(newest("noise"))
    axes = [{"kind": "input", "name": "in_0", "values": [9, 12]}, {"kind": "setting", "name": "order_seconds", "values": [1, 3]}]
    runs["sweep"] = yield from tell.made("sweep", by=CLAUDE, sweep={"axes": axes, "held_out": 0.25}, **OCTOBER)
    yield tell.tried(runs["sweep"], trials=4)
    yield "cell", {"run": runs["sweep"], "cell": 3, "by": CLAUDE}
    yield tell.tried(newest("chosen"))
    yield tell.ends(runs["chosen"])
    yield "model_check", {"run": runs["journal"], "by": AGENT}
    yield tell.ends(newest("check"))
    runs["capped"] = yield from tell.made("pine", changes=CAPS, baseline={}, **OCTOBER)
    yield "without_caps", {"run": runs["capped"]}
    yield tell.ends(newest("uncapped"))
    yield "decomposition", {"run": runs["capped"]}
    runs["older"] = yield from tell.made("pine", code="older", name="Made with older code", **OCTOBER)
    yield "remake", {"runs": [runs["older"]]}
    yield tell.ends(newest("made again"))
    runs["damaged"] = yield from tell.made("journal", name="Damaged", **OCTOBER)
    for name in ("settings.json", "trades.json"):
        yield tell.loses(runs["damaged"], name, "{")
    yield tell.loses(runs["damaged"], "days.json")

    yield tell.asks("pine", name="Killed")
    yield "end", {"run": newest("killed"), "code": -9, "said": "a line\n", "kernel": {**CGROUP, "memory.events": "oom 1\noom_kill 1\n"}, "files": {
        "progress.json": json.dumps({"phase": "signals", "day": "2026-10-13", "done": 1, "total": 3, "engine_day": "2026-10-13T03:00:00Z", "bars": 23160,
                                     "runner_peak_mb": 1640.5})}}
    yield tell.asks("journal", name="Failed", by=AGENT)
    yield tell.fails(newest("failed"))
    yield tell.asks("pine", name="Under way")
    under_way = tell.newest()
    yield tell.asks("pine", name="Cancelled")
    yield "cancel", {"run": newest("cancelled")}
    yield tell.ends(under_way)

    yield "update", {"run": runs["journal"], "changes": {"name": "The signals, été", "tags": ["week", "b"], "favourite": True}}
    yield "favourites", {"runs": [runs["idea"], runs["chosen"]], "favourite": True}

    # Days on paper, of a rule in shadow, of one live and of the signals received; and what each is judged against.
    yield tell.rules(console_evenings.SHADOW, console_evenings.LIVE)
    yield tell.holds(received=signals_on(tell.draw, "2026-10-14", "2026-10-16"), raised=raised_on(tell.draw, *console_evenings.WEEK), balance_before=105.234)
    yield "paper_look", {}
    yield from tell.all_done()
    paper = json.loads(open(os.path.join(tell.life.root, "backtests", "paper", "index.json"), encoding="utf-8").read())
    runs["on paper"] = next(iter(paper[RULE].values()))
    yield tell.runs_like(baseline={"repetitions": 0})
    yield tell.done(newest("reference"))
    yield "set_reference", {"run": runs["reference"]}
    yield "set_reference", {"run": runs["journal"]}
    # What comes by itself as a console starts: nothing, every rule off, and the signals of the last days said without an entry.
    yield tell.rules(*({**rule, "mode": "off"} for rule in (console_evenings.SHADOW, console_evenings.LIVE)))
    for back in range(12):
        day = (NOW - datetime.timedelta(days=back)).date()
        yield "no_entry", {"day": day.isoformat()}
    yield "nothing_to", {"owner": "live", "day": last_finished_day(tell.life.paper._today(NOW.timestamp())).isoformat()}

    # A configuration made again of an evening, its runs of before let go.
    yield tell.runs_like(name="Cross on R60 (again)", changes={"stoploss_percent": -11}, tags=["night"])
    its = tell.configuration(newest("evenings'"))
    runs["configuration"] = its
    yield tell.done(runs["evenings'"])
    yield "change_configuration", {"configuration": its, "changes": {"name": "Each evening", "nightly": {"on": True, "telegram": True}}}
    yield "nightly_look", {}
    yield tell.done(newest("replaced"))
    yield from tell.evening(its, "2026-10-20")
    newest("of the night")
    yield "change_configuration", {"configuration": its, "changes": {"nightly": {"on": False}}}

    # The console was stopped while one was made and another waited.
    yield tell.asks("pine", name="Cut")
    newest("cut")
    yield tell.asks("journal", name="Never begun")
    newest("never begun")


@functools.cache
def told() -> tuple[str, dict[str, str]]:
    """The folder of the runs and of the scripts, and the runs by the name the tests ask for them."""
    from src.admin.ta_scripts import ScriptStore

    folder, runs = tempfile.mkdtemp(prefix="wata-runs-"), {}

    def plan(life):
        yield from _the_runs(Evenings(random.Random("the runs of the bench"), life), runs)
        for name in ("backtests", "ta"):
            shutil.copytree(os.path.join(life.root, name), os.path.join(folder, name))

    steps = played(a_world(), a_told(queued=50), plan, player=Evening)["steps"]
    wrong = [(step["do"], step["given"][:200], step["error"]) for step in steps if "error" in step]
    assert not wrong, wrong
    runs["crosses"] = ScriptStore(os.path.join(folder, "ta")).create("Crosses", backtests.SCRIPT)["id"]
    return folder, runs


def files(place) -> None:
    folder, _ = told()
    lib = os.path.join(place.folder, "var", "lib")
    shutil.copytree(os.path.join(folder, "backtests"), os.path.join(lib, "backtests"), dirs_exist_ok=True)
    shutil.copytree(os.path.join(folder, "ta"), os.path.join(lib, "admin", "ta"), dirs_exist_ok=True)


# ── recorded ──


def a_week(before: datetime.date) -> datetime.date:
    """The Monday of the last week that ended six days before a day: none of its days is due on paper any more."""
    ends = before - datetime.timedelta(days=6)
    return ends - datetime.timedelta(days=(ends.weekday() - 4) % 7 + 4)


@functools.cache
def _recorded(first: datetime.date, count: int) -> tuple[str, list[markets.Day]]:
    draw, folder = random.Random("a week"), tempfile.mkdtemp(prefix="wata-week-")
    days = markets.some_days(draw, first, "Europe/Paris", count, hour=14, minutes=200, level=25_000.0, turbos=12)
    backtests.keep_files(draw, days, folder)
    return folder, days


def recorded(place, first: datetime.date, count: int = 5) -> None:
    """The prices of some days in a side's database, the index's as Dukascopy's files too, and what WATA did on them."""
    folder, days = _recorded(first, count)
    place.on_a_connection(lambda connection: backtests.keep_in_tables(connection, folder))
    theirs = os.path.join(place.folder, "var", "lib", "price_history", "dukascopy", "bars", "us100")
    os.makedirs(theirs)
    for day in days:
        with gzip.open(os.path.join(folder, "capital", "bars", "us100", f"{day.day.isoformat()}.csv.gz"), "rt", newline="", encoding="utf-8") as in_file:
            rows = list(csv.DictReader(in_file))
        with gzip.open(os.path.join(theirs, f"{day.day.isoformat()}.csv.gz"), "wt", newline="", encoding="utf-8") as out_file:
            writer = csv.DictWriter(out_file, fieldnames=rows[0].keys())
            writer.writeheader()
            writer.writerows({**row, "asset_type": "Dukascopy", "symbol": "USATECHIDXUSD"} for row in rows)
    _traded(place, days)


def _moment(text: str | None) -> datetime.datetime | None:
    return datetime.datetime.fromisoformat(text.replace("Z", "+00:00")) if text else None


def _traded(place, days: list[markets.Day]) -> None:
    """The signals received and raised on those days, the positions, and the orders with what became of them."""
    draw = random.Random("what WATA did")
    journal = backtests.journal_of(draw, days)
    for number, row in enumerate(journal):
        row["position_id"] = f"p{number}" if row["outcome"] == "executed" else None
    place.sql("""INSERT INTO account_balance_history (date_day, total_value, recorded_at)
                 SELECT $1::date + n, 100 + n * 1.25, $1::timestamptz + n * interval '1 day' FROM generate_series(-3, 6) AS n""", days[0].day)
    rows = []
    for row in journal:
        rows.append((row["signal_uuid"], row["action"], row["indice"], row["confidence"], _moment(row["signal_timestamp"]), _moment(row["received_timestamp"]),
                     _moment(row["decided_at"]), row["outcome"], row["reason"], row["position_id"]))
    _insert(place, "signal_journal", "signal_uuid action indice confidence signal_timestamp received_timestamp decided_at outcome reason position_id", rows)
    rows = []
    for mode, rule in (("shadow", RULE), ("live", OTHER_RULE)):
        for row in backtests.raised_of(draw, days):
            raised = _moment(row["raised_at"])
            rows.append((rule, "Cross on R60", "cccccccccccc", 1, "capital/US100", "ask", "R60", _moment(row["bar_time"]), _moment(row["bar_closed_at"]) or raised,
                         f"k{row['id']}", row["alert_title"], row["alert_message"], row["action"] if row["action"] != "message" else None, "us100", row["confidence"],
                         mode, raised, "shadow"))
    _insert(place, "ta_signal", "rule_id rule_name script_id script_version asset side bars bar_time bar_closed_at alert_key alert_title alert_message action "
                                "indice confidence mode raised_at outcome", rows)
    positions, orders, requests = [], [], []
    at = datetime.timezone.utc
    for number, row in enumerate([row for row in journal if row["position_id"]] + [None] * 20):
        day = draw.choice([one for one in days if one.turbos])
        turbo = draw.choice([one for one in day.turbos if len(one.bars) > 60])
        bought, sold = sorted(draw.sample(turbo.bars[5:-5], 2))
        opened, closed = (datetime.datetime.fromtimestamp(bar[0] + draw.uniform(0, 9), at) for bar in (bought, sold))
        price, kept = round((bought[5] or bought[1]) + draw.uniform(-0.01, 0.05), 2), round(sold[1] - draw.uniform(-0.01, 0.04), 2)
        name = row["position_id"] if row else f"q{number}"
        closes = draw.random() < 0.9
        positions.append((
            draw.choice(("long", "short")), name, 10, price, kept if closes else None,
            draw.choice(("Explicit Close (All)", "Performance (Stoploss hit at -7.52%)", "Performance (Takeprofit hit at 12.1%)", "SaxoAPI")) if closes else None,
            round((kept / price - 1) * 100, 2) if closes else None, round(draw.uniform(0, 9), 2), "Closed" if closes else "Open", opened,
            closed if closes else None, f"o{number}", f"Turbo {turbo.id}", 40_000_000 + turbo.id,
        ))
        for purpose, moment in (("open", opened), ("close", closed)) if closes else (("open", opened),):
            took = datetime.timedelta(milliseconds=draw.choice((260, 310, 480, 2200, 61_000)))
            orders.append((f"{'o' if purpose == 'open' else 'c'}{number}", purpose, name, moment, moment + took, moment + took, "confirmed", "trader"))
            requests.append((f"r{number}{purpose}", moment, moment + took, "trader", "place", purpose, name, "accepted", None))
        if draw.random() < 0.2:
            requests.append((f"x{number}", opened, opened, "trader", "place", "open", None, "refused", draw.choice(("InsufficientFunds", "MarketClosed"))))
    _insert(place, "turbo_data_position", "action position_id position_amount position_open_price position_close_price position_close_reason "
                                          "position_total_performance_percent position_max_performance_percent position_status execution_time_open "
                                          "execution_time_close order_id instrument_name instrument_uic", positions)
    _insert(place, "order_execution", "order_id purpose position_id sent_at accepted_at confirmed_at outcome recorded_by", orders)
    _insert(place, "order_request", "request_id requested_at answered_at recorded_by operation purpose position_id outcome error_code", requests)
    # The orders are measured in the order the database gives them, which is the same on both once both know their tables.
    place.sql("ANALYZE")


def _insert(place, table: str, columns: str, rows: list[tuple]) -> None:
    async def put(connection):
        await connection.copy_records_to_table(table, columns=columns.split(), records=rows)

    place.on_a_connection(put)


# ── made ──

# What each times by itself; and what a program says of itself.
OWN = ("asked_at", "started_at", "finished_at", "made_at", "kept_at", "at", "seconds", "took_seconds")
TIMED = (("summary.json", ("made_with", "engine", "milliseconds")), ("progress.json", ("runner_peak_mb",)), ("summary.json", ("made_with", "runner_peak_mb")))


def programs_beside(programs: str) -> None:
    """The console starts the programs that stand beside it for a run and for the turbos' measure."""
    missing = [f"./cmd/{name}" for name in (go_program("backtest"), go_program("turbo_model")) if not os.path.exists(os.path.join(programs, name))]
    if missing:
        subprocess.run(["go", "build", "-buildvcs=false", "-o", programs + os.sep, *missing], cwd=ROOT, check=True)


def asked(bench, name: str, path: str, body=None, status: int = 202) -> None:
    """Something asked of both that makes a run: its id is known by ``<name>`` from then on."""
    time.sleep(max(0.0, 1.02 - time.time() % 1))  # two runs of one second are sorted by what each side drew
    answers = [side.ask("POST", path, **({"json": body} if body is not None else {})) for side in bench.sides]
    for side, answer in zip(bench.sides, answers):
        assert answer.status_code == status, f"{side.name}: {name}: {answer.status_code} {answer.text[:500]}"
        side.own[name] = answer.json()["id"]


def ended(bench, *names: str, seconds: float = 150) -> list[str]:
    """Once those runs are over on both sides: their states."""
    end, states = time.monotonic() + seconds, []
    for name in names:
        found = []
        for side in bench.sides:
            while True:
                answer = side.ask("GET", f"{RUNS}/<{name}>")
                assert answer.status_code == 200, f"{side.name}: {name}: {answer.status_code} {answer.text[:300]}"
                if (state := (status := answer.json()["status"])["state"]) not in ("queued", "running"):
                    break
                assert time.monotonic() < end, f"{side.name}: {name} is still {state}\n{side.service.output()[-3000:]}"
                time.sleep(0.1)
            found.append((state, status.get("error")))
        assert found[0] == found[1], f"{name}: Go {found[1]}, Python {found[0]}"
        states.append(found[0][0])
    return states


def page_of_its_own(bench, path: str) -> int:
    """
    A page of what each side made by itself, ``<name>`` in its path: the same, but for how long it took (and the bytes that
    says it in), what is drawn from a run's id, and the revision of a config.json that holds a side's own addresses.
    """
    def kept(value):
        if isinstance(value, dict):
            return {key: kept(one) for key, one in value.items() if key not in ("seed", "tail", "milliseconds", "runner_peak_mb", "revision", "bytes")}
        return [kept(one) for one in value] if isinstance(value, list) else value

    python, go = (side.ask("GET", path) for side in bench.sides)
    assert python.status_code == go.status_code, f"{path}: Go {go.status_code} {go.text[:300]}, Python {python.status_code} {python.text[:300]}"
    both = (kept(compare.read(bench._here(side, answer.text))) for side, answer in zip(bench.sides, (python, go)))
    wrong = compare.differences(*both, own=OWN)
    assert not wrong, f"{path}:\n  " + "\n  ".join(wrong[:30])
    return python.status_code


def _read(text: str):
    """A file's JSON, or its text where a test damaged it."""
    try:
        return compare.read(text)
    except ValueError:
        return text


def same_folder(bench, folder: str) -> dict:
    """
    What is under a folder of the backtests on each side is the same, but for what each times by itself: Python's files, by
    name. ``<name>`` in the folder's is the run each side made by that name.
    """
    kept = []
    for side in bench.sides:
        top, found = os.path.join(side.place.folder, "var", "lib", "backtests", side.its(folder)), {}
        for at, _, names in os.walk(top):
            for one in names:
                with open(os.path.join(at, one), encoding="utf-8") as file:
                    found[bench._here(side, os.path.relpath(os.path.join(at, one), top))] = bench._here(side, file.read())
        kept.append(found)
    python, go = kept
    assert sorted(python) == sorted(go), f"{folder}: only in Go's {sorted(go.keys() - python)}, only in Python's {sorted(python.keys() - go)}"
    wrong, read = [], {}
    for file in sorted(python):
        if not file.endswith(".json"):
            if os.path.basename(file) != "output.log" and python[file] != go[file]:
                wrong.append(f"{file} is not the same")
            continue
        both = [_read(one[file]) for one in kept]
        for which, path in TIMED:
            for whole in both if which == os.path.basename(file) else ():
                for key in path[:-1]:
                    whole = (whole or {}).get(key) if isinstance(whole, dict) else None
                if whole and path[-1] in whole:
                    whole[path[-1]] = None
        read[file] = both[0]
        wrong += [f"{file}: {line}" for line in compare.differences(*both, own=OWN)]
    assert not wrong, f"{folder}:\n  " + "\n  ".join(wrong[:30])
    return read


def same_run(bench, name: str) -> dict:
    return same_folder(bench, f"runs/<{name}>")
