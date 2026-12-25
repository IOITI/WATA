"""
Backtests made up from a seed: a run's folder as the admin's service prepares it, and the recorded prices it is run on.
Each is run by the Python (``src.backtest.run``) and by the Go (``wata-backtest``), and every file they leave must be the
same (``conformance/programs/test_backtest.py``).

    python -m conformance.backtests <folder> --count 40 --seed 7 --go bin/wata-backtest      many more of them, by hand

Nothing here was recorded: the repository is public.
"""

import argparse
import concurrent.futures
import csv
import dataclasses
import gzip
import hashlib
import json
import os
import random
import re
import shutil
import subprocess
import sys
import time
from datetime import date, datetime, timedelta, timezone

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path[:0] = [path for path in (ROOT, os.path.join(ROOT, "src")) if path not in sys.path]

from conformance import calendars, markets  # noqa: E402
from conformance.here import held_here  # noqa: E402
from src.admin.go_beside import without_its_maker  # noqa: E402

EPIC, INDEX = "US100", 1
KINDS = ("journal", "raised", "sweep", "stress", "noise", "modelled", "model_check", "measured", "long", "long_sweep", "pine", "pine_sweep")
# What a run says of itself and not of its days: who made it, and how long the scripts took.

SCRIPT = '''//@version=6
indicator("Crosses", overlay = true)
length = input.int(5, "Length")
source = input.source(close, "Source")
fast = ta.ema(source, length)
slow = ta.sma(source, length * 3)
up = ta.crossover(fast, slow)
down = ta.crossunder(fast, slow)
plot(fast, "Fast")
plot(100 * math.abs(fast - slow) / slow, "Sure", display = display.none)
alertcondition(up, "Enter Long", "up at {{close}}")
alertcondition(down, "Enter Short", "down at {{close}}")
alertcondition(up or down, "Turn", "turned")
alertcondition(ta.rsi(close, length) > 85, "Out", "out")
if up and close > open
    alert("sure of it", alert.freq_once_per_bar_close)
'''


@dataclasses.dataclass
class Backtest:
    """
    A made-up run: ``folder`` holds its ``run`` and what it is run on; ``arguments`` come after ``--run``. ``config`` is
    the config.json it is run with, "" for none.
    """

    kind: str
    folder: str
    arguments: list[str]
    config: str = ""


# ── what was recorded ──


def written(moment: float, digits: int = 0) -> str:
    text = datetime.fromtimestamp(moment, timezone.utc)
    return text.strftime("%Y-%m-%dT%H:%M:%SZ") if not digits else text.strftime("%Y-%m-%dT%H:%M:%S.%f")[:-3] + "Z"


def keep_files(draw, days: list[markets.Day], root: str) -> None:
    """The days as files: the recorder's, its account of what it heard, and the Capital.com feed's."""
    from src.price_recorder.export import COLUMNS

    os.makedirs(os.path.join(root, "saxo"))
    os.makedirs(os.path.join(root, "capital", "bars", "us100"))

    def table(path, rows, more=()):
        with gzip.open(path, "wt", newline="", encoding="utf-8", compresslevel=1) as out_file:
            writer = csv.DictWriter(out_file, fieldnames=[*COLUMNS, *more], restval="")
            writer.writeheader()
            writer.writerows(rows)

    def index_row(row):
        names = ("bid_open", "bid_high", "bid_low", "bid_close", "ask_open", "ask_high", "ask_low", "ask_close", "updates")
        values = {name: "" if value is None else value for name, value in zip(names, row[1:])}
        return {"ts": written(row[0]), "asset_type": "StockIndex", "role": "underlying", "indice": "us100", "delayed_minutes": 0, **values}

    for day in days:
        name = day.day.isoformat()
        rows = [{**index_row(row), "uic": 1909050, "symbol": EPIC, "description": "NASDAQ 100", "instrument_id": INDEX} for row in day.index]
        for turbo in day.turbos:
            shared = {"uic": 40_000_000 + turbo.id, "asset_type": "MiniFuture", "symbol": turbo.symbol or "", "issuer": turbo.issuer or "", "role": "turbo",
                      "description": f"Turbo {turbo.direction} {turbo.level:g}", "indice": "us100", "direction": turbo.direction, "barrier": turbo.level,
                      "instrument_id": 100 + turbo.id}
            for ts, opened, high, low, close, ask_open, ask_close, late in turbo.bars:
                asks = [ask for ask in (ask_open, ask_close) if ask is not None]
                rows.append({**shared, "ts": written(ts), "bid_open": opened, "bid_high": high, "bid_low": low, "bid_close": close,
                             "ask_open": "" if ask_open is None else ask_open, "ask_high": max(asks, default=""), "ask_low": min(asks, default=""),
                             "ask_close": "" if ask_close is None else ask_close, "updates": 1, "delayed_minutes": late})
        if draw.random() < 0.3:
            draw.shuffle(rows)  # the files are read whatever their order
        if rows:
            table(os.path.join(root, "saxo", f"{name}.csv.gz"), rows, ("instrument_id",))
        if day.index:
            table(os.path.join(root, "capital", "bars", "us100", f"{name}.csv.gz"), [{**index_row(row), "symbol": EPIC, "uic": ""} for row in day.index])
        if day.listened is not None:
            with open(os.path.join(root, "saxo", f"coverage-{name}.csv"), "w", newline="", encoding="utf-8") as out_file:
                writer = csv.writer(out_file)
                writer.writerow(("ts", "feed_ok"))
                begins = min(day.listened, default=day.start)
                for ts in range(begins, max(day.listened, default=begins) + 1, markets.STEP):
                    writer.writerow((written(ts), "true" if ts in day.listened else "false"))


async def keep_in_tables(connection, root: str) -> None:
    """The same days in a database, read back from their files: the rows of the recorder and of the Capital.com feed."""
    from src.database.postgres import month_partition

    def table(path):
        with gzip.open(path, "rt", newline="", encoding="utf-8") as in_file:
            return list(csv.DictReader(in_file))

    def moment(text: str) -> datetime:
        return datetime.fromisoformat(text.replace("Z", "+00:00"))

    def bar(row: dict, instrument: int) -> tuple:
        prices = (row[f"{side}_{name}"] for side in ("bid", "ask") for name in ("open", "high", "low", "close"))
        return (moment(row["ts"]), instrument, *(float(price) if price else None for price in prices), int(row["updates"]), int(row["delayed_minutes"] or 0))

    columns = ["ts", "instrument_id", *(f"{side}_{name}" for side in ("bid", "ask") for name in ("open", "high", "low", "close")), "updates", "delayed_minutes"]
    folder = os.path.join(root, "saxo")
    saxo = [row for name in sorted(os.listdir(folder)) if name.endswith(".csv.gz") for row in table(os.path.join(folder, name))]
    folder = os.path.join(root, "capital", "bars", "us100")
    capital = [row for name in sorted(os.listdir(folder)) for row in table(os.path.join(folder, name))]
    for name, rows in (("price_bar_10s", saxo), ("capital_bar_10s", capital)):
        for month in {month_partition(name, moment(row["ts"]).date()) for row in rows}:
            await connection.execute(f"CREATE TABLE {month[0]} PARTITION OF {name} FOR VALUES FROM ('{month[1]}') TO ('{month[2]}')")
    seen: dict[int, list] = {}
    for row in saxo:
        seen.setdefault(int(row["instrument_id"]), []).append(row)
    await connection.executemany(
        """INSERT INTO price_instrument (id, uic, asset_type, symbol, description, role, indice, direction, barrier, issuer, first_seen_at, last_seen_at)
           VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)""",
        [(instrument, int(rows[0]["uic"]), rows[0]["asset_type"], rows[0]["symbol"] or None, rows[0]["description"], rows[0]["role"], rows[0]["indice"],
          rows[0]["direction"] or None, float(rows[0]["barrier"]) if rows[0]["barrier"] else None, rows[0]["issuer"] or None,
          min(moment(row["ts"]) for row in rows), max(moment(row["ts"]) for row in rows)) for instrument, rows in seen.items()],
    )
    await connection.copy_records_to_table("price_bar_10s", columns=columns, records=[bar(row, int(row["instrument_id"])) for row in saxo])
    began = datetime(2026, 10, 1, tzinfo=timezone.utc)
    await connection.execute(
        "INSERT INTO capital_instrument (id, epic, label, name, decimals, first_seen_at, last_seen_at) VALUES (1, $1, 'us100', 'US Tech 100', 1, $2, $2)", EPIC, began)
    await connection.copy_records_to_table("capital_bar_10s", columns=columns, records=[bar(row, 1) for row in capital])
    for name in sorted(os.listdir(os.path.join(root, "saxo"))):
        if name.startswith("coverage-"):
            with open(os.path.join(root, "saxo", name), newline="", encoding="utf-8") as in_file:
                heard = [(moment(row["ts"]), row["feed_ok"] == "true", 1, 1) for row in csv.DictReader(in_file)]
            await connection.copy_records_to_table("price_recorder_coverage", columns=["ts", "feed_ok", "instruments", "bars"], records=heard)


def on_the_database(one: Backtest, config: str) -> Backtest:
    """The run, its prices read from the database that a config.json names."""
    data = one.arguments[one.arguments.index("--data") + 1]
    prices = one.arguments[one.arguments.index("--prices"):]
    return dataclasses.replace(one, arguments=["--data", data if data.startswith("model:") else "database", *prices], config=config)


# ── what a run is given ──


def journal_of(draw, days: list[markets.Day]) -> list[dict]:
    """Signals as WATA journals them: received with their milliseconds, what the trader did, the scheduler's closes."""
    rows = []
    for day in days:
        moments = day.moments or [day.start + 36_000]
        for _ in range(draw.choice((0, 6, 12, 20))):
            received, action = draw.choice(moments) + draw.random() * 10, draw.choice(("long", "short", "long", "short", "close-position", "close-long"))
            outcome = draw.choice(("executed", "executed", "refused", "failed", "ignored"))
            row = {
                "signal_uuid": f"{draw.getrandbits(48):012x}", "action": action, "indice": draw.choice(("us100", "us100", "us100", "us100", "dax", "n/a", None)),
                "confidence": draw.choice((None, None, 0.4, 0.8, 1)), "signal_timestamp": written(received - draw.choice((1, 40, 61, 900))),
                "received_timestamp": draw.choice((written(received, 3), written(received, 3), written(received), None)),
                "decided_at": written(received + 0.2, 3), "outcome": outcome, "reason": draw.choice((None, "Cooldown", "É: no market")),
            }
            if outcome == "executed" or draw.random() < 0.05:
                row["position_id"] = f"p{draw.getrandbits(32)}"
            rows.append(row)
        rows.append({"signal_uuid": f"{draw.getrandbits(48):012x}", "action": "close-position", "indice": "n/a", "confidence": None,
                     "signal_timestamp": written(day.end - 7500), "received_timestamp": written(day.end - 7499.9, 3), "decided_at": written(day.end - 7499, 3),
                     "outcome": "ignored", "reason": None})
    draw.shuffle(rows)
    return rows


def positions_of(draw, journal: list[dict]) -> list[dict]:
    """What WATA made of the signals it traded."""
    found = []
    for row in journal:
        if not row.get("position_id") or draw.random() < 0.15:
            continue
        opened = datetime.strptime(row["decided_at"], "%Y-%m-%dT%H:%M:%S.%fZ").replace(tzinfo=timezone.utc).timestamp()
        price, result = round(draw.uniform(2, 12), 2), round(draw.uniform(-9, 9), 2)
        closed = draw.random() < 0.95
        found.append({
            "position_id": row["position_id"], "execution_time_open": written(opened + draw.uniform(0.2, 3)),
            "execution_time_close": written(opened + draw.uniform(30, 4000)) if closed else None, "position_open_price": price,
            "position_close_price": round(price * (1 + result / 100), 2) if closed else None, "position_total_performance_percent": result if closed else None,
            "position_close_reason": draw.choice(("Explicit Close (All)", "Performance (Stoploss hit at -7.52%)", "SaxoAPI", None)),
            "instrument_uic": draw.choice((40_000_000 + draw.randint(1, 9), 40_000_000 + draw.randint(1, 9), None)),
        })
    return found


def raised_of(draw, days: list[markets.Day]) -> list[dict]:
    """The signals a rule raised, as the engine journals them."""
    rows, number = [], 0
    for day in days:
        moments = day.moments
        for closed in sorted(draw.sample(moments, min(len(moments), draw.choice((0, 6, 12, 20))))):
            number += 1
            action = draw.choice(("long", "short", "long", "short", "close-position", "message"))
            rows.append({
                "id": number, "action": action, "mode": draw.choice(("shadow", "live")), "bar_time": written(closed - 60), "bar_closed_at": draw.choice((written(closed),) * 9 + (None,)),
                "raised_at": written(closed + draw.random(), 3), "alert_title": draw.choice(("Enter Long", "Été", None)), "alert_message": draw.choice(("{}", None)),
                "confidence": draw.choice((None, 0.5, 1.0)),
            })
    draw.shuffle(rows)
    return rows


def types_of(draw, days: list[markets.Day]) -> dict:
    """The types of the days' sessions as the admin hands them to a run."""
    kinds = {
        day.day.isoformat(): {"session": "whole", "why": None, "shape": draw.choice(("trend_up", "range", None, 3)), "size": draw.choice(("small", "wide", None)),
                              "gap": draw.choice(("up", "none", None))}
        for day in days if draw.random() < 0.8
    }
    return {"asset": "capital/US100", "window": {"from": "09:30", "to": "16:00"}, "thresholds": {"range": [0.8, 1.4]}, "made_at": "2026-12-20T21:00:00Z", "days": kinds}


def rule_of(draw) -> dict:
    """A rule on the made-up index that runs the script."""
    from src.ta_engine.replay import REPLAY_RULE_ID

    bars = draw.choice(({"type": "time", "timeframe": "1"}, {"type": "time", "timeframe": "30S"}, {"type": "range", "ticks": 60}))
    return {
        "id": REPLAY_RULE_ID, "name": "Crosses", "asset": {"provider": "capital", "key": EPIC}, "side": draw.choice(("bid", "ask")), "bars": bars,
        "script": {"id": "aaaaaaaaaaaa", "version": 1, "sha256": hashlib.sha256(SCRIPT.encode()).hexdigest()}, "libraries": [],
        "inputs": draw.choice(([], [{"id": "in_0", "var": "length", "title": "Length", "value": draw.choice((3, 8))}])),
        "alerts": [{"title": "Enter Long", "action": "long"}, {"title": "Enter Short", "action": "short"}, {"title": "Out", "action": "close-position"}],
        "alert_calls": "ignore", "confidence_plot": draw.choice((None, None, "Sure")), "indice": "us100", "mode": "shadow",
    }


def axes_of(draw, script: bool) -> list[dict]:
    """The two axes of a sweep, in whole numbers and not, some that move the signals or the day's close."""
    settings = [
        ("stoploss_percent", (-2, -5, -7.5, -15.0)), ("max_profit_percent", (3, 8.5, 60)), ("signal_delay_seconds", (0.5, 3, 120)), ("order_seconds", (0.3, 5)),
        ("close_position_time", ("21:45", "15:10")), ("trailing_enabled", (True, False)), ("trading_end_hour", (22, 16)), ("market_timezone", ("Europe/Paris", "America/New_York")),
        ("day_profit_target", (2.5, 8)), ("max_trades_per_day", (0, 2)),
    ]
    chosen = draw.sample(settings, 1 if script else draw.choice((1, 2, 2)))
    axes = [{"kind": "setting", "name": name, "values": list(values[:draw.randint(2, len(values))])} for name, values in chosen]
    if script:
        axes.insert(draw.choice((0, 1)), {"kind": "input", "name": "in_0", "values": draw.choice(([4, 7], [4, 7, 12], [5, 5.0, 9]))})
    return axes


def calibration_of(draw, days: list[markets.Day]) -> dict:
    """How turbos are made up from the index, as the admin's measure writes it."""
    return {
        "format": 1, "made_at": "2026-12-01T00:00:00Z", "indice": "us100", "days": [day.day.isoformat() for day in days][:draw.choice((1, 9))],
        "underlying": {"provider": "capital", "key": EPIC, "side": draw.choice(("bid", "ask"))}, "few_days": draw.random() < 0.5,
        "directions": {direction: {"factor": round(draw.uniform(0.0082, 0.0092), 6), "offset": draw.choice((0.0, 0.0, 0.03, -0.02)), "spacing": draw.choice((25.0, 50.0, 100.0)),
                                   "turbos": 9, "bars": 4000, "error_percent": draw.choice((1.52, None))} for direction in ("long", "short")},
        "spread_by_hour": {str(hour): draw.choice((0.01, 0.02, 0.035)) for hour in draw.sample(range(24), draw.choice((1, 20)))},
        "quoting": {"first_minute": draw.choice((8 * 60, 0)), "last_minute": draw.choice((22 * 60, 21 * 60 + 30))}, "decimals": draw.choice((2, 2, 3)),
    }


# ── a run ──


def make(draw, folder: str, kind: str) -> Backtest:
    """Draw a run of a kind: its folder, and the prices it is run on."""
    from conformance.reference.accounts import some_samples, trading_settings

    run, files = os.path.join(folder, "run"), os.path.join(folder, "files")
    os.makedirs(os.path.join(run, "sources"))
    script, brief = kind.startswith("pine"), kind.startswith("long")
    settings = trading_settings(draw)
    settings = dataclasses.replace(settings, index_epic=draw.choice((EPIC, EPIC, "")), history_days=draw.choice((0, 1)), restart_time="21:15",
                                   close_position_time=draw.choice(("21:55", "21:45")), execution="measured" if kind == "measured" else "fixed")
    if draw.random() < 0.7:  # the others keep hours, limits and guards that leave little to trade
        settings = dataclasses.replace(settings, trading_start_hour=0, trading_end_hour=24, risky_start_hour=23, risky_start_minute=50, closed_dates=(), allowed_indices=("us100",),
                                       max_signal_age_seconds=3600, min_confidence=0.0, max_trades_per_day=0, turbo_min_price=0, max_spread_percent=0.0, capital=draw.choice((100, 1000.0)),
                                       pause_below_balance_eur=0, pause_after_drawdown_percent=0)
    first, count = draw.choice((date(2026, 11, 23), date(2026, 12, 7), date(2026, 10, 22), date(2026, 11, 2), date(2027, 1, 4))), {"long": 26, "long_sweep": 36}.get(kind) or draw.choice((1, 4, 6))
    # Three hours of session at least, so that the opening in New York falls in some of them.
    days = markets.some_days(draw, first, settings.timezone, count, hour=draw.choice((9, 14, 15)), minutes=20 if brief else draw.choice((60, 100)), level=25_000.0,
                             turbos=6 if brief else draw.choice((6, 9, 24)), troubles=(markets.USUAL,) * 9 + markets.TROUBLES)
    for day in days:
        if draw.random() < 0.12:
            day.turbos = []  # recorded before the recorder had turbos
        if draw.random() < 0.06:
            day.index = []
    keep_files(draw, days, files)

    request = {
        "format": 1, "kind": "sweep" if "sweep" in kind or kind in ("stress", "noise") else "run", "name": "Été", "tags": [], "from": days[0].day.isoformat(),
        "to": (days[-1].day + timedelta(days=draw.choice((0, 0, 2)))).isoformat(), "indice": "us100", "chart": None, "changes": {},
        "baseline": draw.choice(({"repetitions": 7, "seed": 3}, {"repetitions": 7, "seed": 3}, {"repetitions": 0, "seed": 1}, {"repetitions": 4}, None)),
        "sweep": None, "turbos": "recorded", "asked_at": "2026-12-20T10:00:00Z",
    }
    if draw.random() < 0.9:
        request["chart"] = {"asset": {"provider": "capital", "key": EPIC}, "side": draw.choice(("bid", "ask")), "bars": {"type": "time", "timeframe": "1"}}
    arguments = ["--data", f"files:{files}"]
    keep = {}
    if script:
        rule = rule_of(draw)
        request["source"] = {"kind": "pine", "rule": rule}
        request["chart"] = {"asset": rule["asset"], "side": rule["side"], "bars": rule["bars"]}
        with open(os.path.join(run, "sources", "aaaaaaaaaaaa-v1.pine"), "w", encoding="utf-8") as out_file:
            out_file.write(SCRIPT)
    elif kind == "raised" or brief and draw.random() < 0.5:
        keep["ta_signals.json"] = raised_of(draw, days)
        request["source"] = {"kind": "ta_signals", "signals": len(keep["ta_signals.json"]), "rule": {"id": "r00000000001", "name": "EMA"}}
    else:
        keep["journal.json"] = journal_of(draw, days)
        request["source"] = {"kind": "journal", "signals": len(keep["journal.json"])}
        if draw.random() < 0.7:
            keep["positions.json"] = positions_of(draw, keep["journal.json"])
    if "sweep" in kind:
        request["sweep"] = {"axes": axes_of(draw, script), "held_out": draw.choice((0.2, 0.3, 0.5, None)), "trials_before": draw.choice((None, 0, 30)),
                            "walk_forward": draw.choice((None, {"train_days": 2, "test_days": 1}, {"train_days": 1, "test_days": 2}))}
    elif kind == "stress":
        request |= {"stress_of": "20261220-100000-aaaaaa", "baseline": None, "sweep": {"held_out": 0.3, "walk_forward": None, "trials_before": 0, "axes": [
            {"kind": "setting", "name": "order_seconds", "values": [settings.order_seconds, settings.order_seconds + 5, settings.order_seconds + 15]},
            {"kind": "setting", "name": "slippage", "values": [settings.slippage, round(settings.slippage + 0.02, 4)]}]}}
    elif kind == "noise":
        request |= {"noise_of": "20261220-100000-aaaaaa", "baseline": None, "sweep": {"held_out": 0.3, "walk_forward": None, "trials_before": 0, "axes": [
            {"kind": "setting", "name": "fill_noise_percent", "values": [0.25, 1]}, {"kind": "setting", "name": "fill_noise_seed", "values": [1, 2, 3]}]}}
    elif kind in ("modelled", "model_check"):
        request["turbos"] = "modelled"
        model = os.path.join(folder, "calibration.json")
        with open(model, "w", encoding="utf-8") as out_file:
            json.dump(calibration_of(draw, days), out_file)
        arguments = ["--data", f"model:{model}", "--files", files]
        if kind == "model_check":
            request |= {"model_check_of": "20261220-100000-aaaaaa", "baseline": {"repetitions": 0, "seed": 1}}
    if draw.random() < 0.7:
        keep["day_kinds.json"] = draw.choice((types_of(draw, days),) * 6 + ([], {"days": 3}))
    if settings.execution == "measured":
        keep["execution.json"] = {"from": "2026-09-20", "to": "2026-12-20", "samples": some_samples(draw)}
    keep |= {"request.json": request, "settings.json": {"settings": settings.to_dict(), "changed": {}, "live_before": {}}}
    for name, content in keep.items():
        with open(os.path.join(run, name), "w", encoding="utf-8") as out_file:
            json.dump(content, out_file)
    if kind == "model_check":
        recorded = Backtest("journal", os.path.join(folder, "recorded"), ["--data", f"files:{files}"])
        shutil.copytree(run, os.path.join(recorded.folder, "run"))
        by_python([recorded])
        shutil.copy(os.path.join(recorded.folder, "python", "trades.json"), os.path.join(run, "recorded_trades.json"))
        shutil.rmtree(recorded.folder)
    return Backtest(kind, folder, [*arguments, "--prices", os.path.join(folder, "prices")])


# ── both languages ──


def by_python(runs: list[Backtest]) -> None:
    """Python's run of each, in ``python`` beside it: its files, its exit code and what it said. One program for them all."""
    asked = [{"config": one.config, "arguments": ["--run", copied(one, "python"), *one.arguments]} for one in runs]
    # As in the containers: a clock in UTC, and no configuration but what a run is given.
    around = {key: value for key, value in os.environ.items() if key != "WATA_CONFIG_PATH"}
    subprocess.run(held_here([sys.executable, "-m", "conformance.backtests", "--python"]), input=json.dumps(asked), text=True, cwd=ROOT, check=True,
                   env={**around, "TZ": "UTC", "PYTHONDONTWRITEBYTECODE": "1", "PYTHONPATH": os.pathsep.join((ROOT, os.path.join(ROOT, "src")))})


def _python(asked: list[dict]) -> None:
    import contextlib
    import io

    from src.backtest import run

    calendars.read_the_gos()
    for one in asked:
        os.environ.pop("WATA_CONFIG_PATH", None)
        if one["config"]:
            os.environ["WATA_CONFIG_PATH"] = one["config"]
        out, err = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            code = run.main(one["arguments"])
        _said(one["arguments"][1], code, out.getvalue(), err.getvalue())


def by_go(program: str, runs: list[Backtest]) -> None:
    """The Go's run of each, in ``go`` beside it."""
    for one in runs:
        folder, around = copied(one, "go"), {key: value for key, value in os.environ.items() if key != "WATA_CONFIG_PATH"}
        if one.config:
            around["WATA_CONFIG_PATH"] = one.config
        done = subprocess.run(held_here([program, "--run", folder, *one.arguments]), capture_output=True, text=True, env={**around, "TZ": "UTC"})
        _said(folder, done.returncode, done.stdout, done.stderr)


def copied(one: Backtest, name: str) -> str:
    folder = os.path.join(one.folder, name)
    shutil.rmtree(folder, ignore_errors=True)
    shutil.copytree(os.path.join(one.folder, "run"), folder)
    return folder


def _said(folder: str, code: int, out: str, err: str) -> None:
    with open(os.path.join(folder, "said.json"), "w", encoding="utf-8") as out_file:
        json.dump({"code": code, "out": out, "err": err}, out_file)


#: How a run of the journal ends in Python when none of the positions it is set beside says what it made, at the last moment and
#: with all its work lost, and what the Go says of them instead (docs/go-port/README.md).
NOTHING_MADE, SAID_OF_IT = "unsupported format string passed to NoneType.__format__", "none of these positions says what it made"


def differences(one: Backtest) -> list[str]:
    """Where the two runs of a backtest differ, but for the fault that the Go does not have."""
    found = _differences(one)
    if not _holds(one, "python/said.json", NOTHING_MADE):
        return found
    return [line for line in found if not line.startswith(("summary.json is only Go's", "progress.json,", "said.json,"))] + (
        [] if _holds(one, "go/summary.json", SAID_OF_IT) else ["the Go does not say that no position says what it made"])


def _holds(one: Backtest, name: str, words: str) -> bool:
    path = os.path.join(one.folder, name)
    if not os.path.exists(path):
        return False
    with open(path, encoding="utf-8") as in_file:
        return words in in_file.read()


def _differences(one: Backtest) -> list[str]:
    """A file missing, or the first place where the contents part."""
    folders = [os.path.join(one.folder, name) for name in ("python", "go")]
    names = [set(os.listdir(folder)) for folder in folders]
    found = [f"{name} is only {'Python' if name in names[0] else 'Go'}'s" for name in sorted(names[0] ^ names[1])]
    for name in sorted(names[0] & names[1]):
        paths = [os.path.join(folder, name) for folder in folders]
        if os.path.isdir(paths[0]):
            continue
        texts = []
        for path in paths:
            with open(path, encoding="utf-8") as in_file:
                texts.append(in_file.read())
        if name == "summary.json":
            texts = [without_its_maker(text) for text in texts]
        if name == "progress.json":  # what the runner held, which Linux alone says, is its own at each run
            texts = [re.sub(r'"runner_peak_mb":[0-9.]+', '"runner_peak_mb":<some>', text) for text in texts]
        if name == "said.json":
            texts = [_as_said(text).replace(folder, "/run") for text, folder in zip(texts, folders)]
        if texts[0] != texts[1]:
            at = next((place for place, pair in enumerate(zip(*texts)) if pair[0] != pair[1]), min(map(len, texts)))
            theirs, ours = (text[max(0, at - 160):at + 60] for text in texts)
            found.append(f"{name}, from character {at}:\n  Python …{theirs}…\n  Go     …{ours}…")
    return found


def _as_said(text: str) -> str:
    """A run's end as its caller reads it: its code, and the last line it said when it failed."""
    said = json.loads(text)
    return json.dumps([said["code"], said["out"], said["err"].strip().splitlines()[-1:] if said["code"] else []], ensure_ascii=False)


def _numbered(folder: str, seed: int, number: int, kind: str) -> Backtest:
    return make(random.Random(f"{seed}:{number}:{kind}"), os.path.join(folder, f"{number:03d}-{kind}"), kind)


def made(folder: str, seed: int, count: int, kinds: tuple[str, ...] = KINDS, at_once: int = 3) -> list[Backtest]:
    with concurrent.futures.ProcessPoolExecutor(at_once) as pool:
        return list(pool.map(_numbered, *zip(*((folder, seed, number, kinds[number % len(kinds)]) for number in range(count)))))


def compared(program: str, runs: list[Backtest], at_once: int = 3) -> dict[str, list[str]]:
    """Both languages' runs of each, by their folder: where they differ."""
    shares = [runs[place::at_once] for place in range(at_once) if runs[place::at_once]]
    with concurrent.futures.ThreadPoolExecutor(at_once) as pool:
        list(pool.map(by_python, shares))
        list(pool.map(lambda share: by_go(program, share), shares))
    return {one.folder: differences(one) for one in runs}


def main() -> int:
    parser = argparse.ArgumentParser(prog="python -m conformance.backtests")
    parser.add_argument("folder", nargs="?")
    parser.add_argument("--python", action="store_true", help=argparse.SUPPRESS)
    parser.add_argument("--go", help="the program wata-backtest; without it, the runs are only made, and run by Python")
    parser.add_argument("--count", type=int, default=len(KINDS))
    parser.add_argument("--seed", type=int, default=1)
    parser.add_argument("--kinds", nargs="+", choices=KINDS, default=KINDS)
    asked = parser.parse_args()
    if asked.python:
        _python(json.load(sys.stdin))
        return 0
    began = time.monotonic()
    runs = made(asked.folder, asked.seed, asked.count, tuple(asked.kinds))
    print(f"{len(runs)} runs made in {time.monotonic() - began:.0f} s")
    if not asked.go:
        with concurrent.futures.ThreadPoolExecutor(3) as pool:
            list(pool.map(by_python, [runs[place::3] for place in range(3)]))
        for one in runs:
            with open(os.path.join(one.folder, "python", "said.json"), encoding="utf-8") as in_file:
                said = json.load(in_file)
            print(one.folder, said["code"], said["err"].strip().splitlines()[-1:])
        return 0
    different = 0
    for folder, found in compared(asked.go, runs).items():
        if found:
            different += 1
            print(folder, *found, sep="\n")
    print(f"{different} of {len(runs)} differ, in {time.monotonic() - began:.0f} s")
    return 1 if different else 0


if __name__ == "__main__":
    sys.exit(main())
