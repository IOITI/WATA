"""
Backtests made up from a seed: a run's folder as the console prepares it, and the recorded prices it is run on, which
``wata-backtest`` then runs.

Nothing here was recorded: the repository is public.
"""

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
from datetime import date, datetime, timedelta, timezone

from conformance import markets
from conformance.here import held_here
from conformance.kept import fingerprint

EPIC, INDEX = "US100", 1
KINDS = ("journal", "raised", "sweep", "stress", "noise", "modelled", "model_check", "measured", "long", "long_sweep", "pine", "pine_sweep")
#: The two rules that only a backtest has, each alone, together and swept: apart, so that what the others draw stays as it was.
RULED = ("parts", "limit", "parts_limit", "parts_sweep", "limit_sweep")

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


# ── its settings ──


def a_percent(draw, low, high):
    """A percentage as the configuration has them: whole, or not."""
    return draw.choice((draw.randint(int(low), int(high)), float(draw.randint(int(low), int(high))), round(draw.uniform(low, high), 2)))


def some_settings(draw):
    """The settings of a run, those the rules read drawn, their kinds as config.json writes them."""
    from src.backtest.settings import BacktestSettings, ConfidenceBand, TimePeriod

    minutes = sorted(draw.sample(range(0, 1441, 15), 4))
    return dataclasses.replace(
        BacktestSettings(),
        timezone=draw.choice(("Europe/Paris", "Europe/Paris", "America/New_York", "UTC")),
        market_timezone=draw.choice(("trading", "trading", "America/New_York", "Europe/Paris")),
        max_signal_age_seconds=draw.choice((1, 60, 3600)),
        trading_start_hour=draw.randint(0, 9), trading_end_hour=draw.randint(15, 24),
        risky_start_hour=draw.randint(14, 23), risky_start_minute=draw.randint(0, 59),
        closed_dates=tuple(draw.sample(("26/11/2026", "24/12/2026", "05/11/2026", "2026-12-24"), draw.randint(0, 2))),
        allowed_indices=draw.choice((("us100",), ("us100", "dax"), ())),
        cooldown_after_loss_minutes=draw.choice((0, 0, 15, 30, 12.5)), max_trades_per_day=draw.choice((0, 0, 3, 5, 4.0)),
        max_consecutive_losses=draw.choice((0, 0, 2, 3)), max_drawdown_from_day_best_percent=draw.choice((0, 0.0, 5, 7.5)),
        pause_below_balance_eur=draw.choice((0, 0.0, 500, 812.55)), pause_after_drawdown_percent=draw.choice((0, 0.0, 20, 33.3)),
        min_confidence=draw.choice((0.0, 0.5, 0.75, 1)),
        news_window=draw.random() < 0.5, news_minutes_before=draw.randint(0, 60), news_minutes_after=draw.randint(1, 60),
        news_minutes_after_fomc=draw.randint(1, 90), news_flatten_minutes_before=draw.choice((0, 0, 5, 45)),
        news_fomc=draw.random() < 0.8, news_cpi=draw.random() < 0.8, news_nfp=draw.random() < 0.5, news_pce=draw.random() < 0.5,
        news_ppi=draw.random() < 0.3, news_retail=draw.random() < 0.3, news_gdp=draw.random() < 0.3, news_jolts=draw.random() < 0.3,
        no_entry_above_day_profit=a_percent(draw, 0, 5), max_day_loss=a_percent(draw, -30, -1), day_profit_target=a_percent(draw, 0, 6),
        stoploss_percent=a_percent(draw, -20, -3), max_profit_percent=a_percent(draw, 5, 60),
        trailing_enabled=draw.random() < 0.6, trailing_activation_percent=a_percent(draw, 1, 10), trailing_drawdown_percent=a_percent(draw, 1, 10),
        funds_percent=a_percent(draw, 0, 100), reserve_cash_percent=draw.choice((0, 0, 0.0, 10, 33.3)), safety_units=draw.choice((0, 1, 2, 1.0, 0.5)),
        time_scaling_enabled=draw.random() < 0.6,
        time_periods=tuple(TimePeriod(first, last, a_percent(draw, 0, 100), "a period") for first, last in zip(minutes, minutes[1:])),
        confidence_enabled=draw.random() < 0.6, default_confidence=draw.choice((1.0, 0.7, 0)),
        confidence_bands=tuple(draw.sample((ConfidenceBand(0.0, 0.5, 50, "low"), ConfidenceBand(0.5, 0.8, 75.5, "fair"),
                                            ConfidenceBand(0.8, 1.01, 100, "high")), draw.randint(0, 3))),
    )


def trading_settings(draw):
    """The settings of a run that has something to do: the hours wide, the exits near, everything switched on by turns."""
    settings = some_settings(draw)
    calm = draw.random() < 0.8
    return dataclasses.replace(
        settings,
        **({"trading_start_hour": 0, "trading_end_hour": 24, "risky_start_hour": 23, "risky_start_minute": 50, "closed_dates": (),
            "allowed_indices": ("us100",), "max_signal_age_seconds": 3600, "min_confidence": draw.choice((0.0, 0.0, 0.5)), "max_day_loss": -60, "no_entry_above_day_profit": draw.choice((4, 40)), "max_trades_per_day": 0,
            "cooldown_after_loss_minutes": draw.choice((0, 0, 3)), "max_consecutive_losses": draw.choice((0, 0, 0, 3)),
            "pause_below_balance_eur": draw.choice((0, 0, 0, 40.0)), "pause_after_drawdown_percent": draw.choice((0, 0, 0, 35)),
            "max_drawdown_from_day_best_percent": 0} if calm else {}),
        stoploss_percent=draw.choice((-2, -5, -7.5, -15)), max_profit_percent=draw.choice((3, 8.5, 60)), day_profit_target=draw.choice((2.5, 8, 90)),
        funds_percent=draw.choice((100, 100, 98.5, 40)), reserve_cash_percent=draw.choice((0, 0, 0, 5, 30)),
        wait_for_fresh_quote=draw.random() < 0.6, index_between_quotes=draw.random() < 0.6, index_epic=draw.choice(("US100", "US100", "")),
        close_on_refused_entry=draw.random() < 0.6, turbo_min_price=draw.choice((0, 0, 1, 4)), turbo_max_price=draw.choice((9, 15.0, 30)),
        max_spread_percent=draw.choice((0.0, 0.0, 1, 0.35)), funds_retry_percent=draw.choice((0.0, 4, 1.5)), funds_retries=draw.choice((0, 2, 3)),
        capital=draw.choice((9.5, 21.82, 60.0, 100, 1000.0, 25_000.0)), execution=draw.choice(("fixed", "fixed", "measured")),
        signal_delay_seconds=draw.choice((0.0, 0.3, 3)), order_seconds=draw.choice((0.0, 0.3, 1, 12.5)), close_wait_seconds=draw.choice((0, 0.5, 7.0)),
        stop_fill=draw.choice(("worst", "level")), fill_price=draw.choice(("standing", "next", "next")), slippage=draw.choice((0.0, 0.0, 0.01, 0.024)),
        exit_slippage_percent=draw.choice((0.0, 0.1, 1)), fill_noise_percent=draw.choice((0.0, 0.0, 0.0, 0.5)), fill_noise_seed=draw.randint(1, 4),
        commission_per_order=draw.choice((0.0, 0.0, 1, 0.35)), commission_percent=draw.choice((0.0, 0.0, 0.08)),
    )


def some_samples(draw):
    """What WATA's own orders would have taken and cost: with and without the measures against the quote at the fill."""
    prices = lambda low, high, count: [draw.choice((0, 0.0, round(draw.uniform(low, high), 4))) for _ in range(count)]  # noqa: E731
    samples = {"order_seconds": prices(-0.2, 9, draw.randint(10, 30)), "slippage_buy": prices(-0.1, 0.2, 12), "slippage_sell": prices(-0.1, 0.2, 11)}
    if draw.random() < 0.7:
        few = draw.choice((0, 3, 12))
        samples |= {"slippage_buy_next": prices(-0.02, 0.04, 14), "slippage_sell_next": prices(-0.02, 0.05, 12 - few + 10), "slippage_exit": prices(-0.01, 0.03, few)}
    return samples


def rules_of(draw, kind: str) -> dict:
    """The settings of the exits in two parts, and of the entries with a limit, that a run of this kind has on."""
    settings = {}
    if "parts" in kind:
        settings |= {"first_target_percent": draw.choice((0.4, 1.0, 2.5)), "first_share_percent": draw.choice((50, 25, 90)), "rest_stop": draw.choice(("price_paid", "unchanged", "result"))}
        if settings["rest_stop"] == "result":
            settings["rest_stop_percent"] = draw.choice((-1.0, 0.3))
    if "limit" in kind:
        settings |= {"limit_reference": draw.choice(("ask", "ask", "index")), "limit_percent": draw.choice((0.0, 0.2, -0.4)), "limit_wait_seconds": draw.choice((0, 30, 120)),
                     "limit_unfilled": draw.choice(("nothing", "market")), "limit_paid": draw.choice(("live", "limit"))}
    return settings


def axes_of_rules(kind: str) -> list[dict]:
    """The axes that sweep one of the two rules."""
    if "parts" in kind:
        return [{"kind": "setting", "name": "first_target_percent", "values": [0, 0.4, 1.5]}, {"kind": "setting", "name": "first_share_percent", "values": [30, 60]}]
    return [{"kind": "setting", "name": "limit_percent", "values": [-0.3, 0, 0.5]}, {"kind": "setting", "name": "limit_wait_seconds", "values": [0, 60]}]


# ── a run ──


def make(draw, folder: str, kind: str, program: str) -> Backtest:
    """Draw a run of a kind: its folder, and the prices it is run on. A check of a model needs ``program``, for the run it judges."""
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
    ruled = kind in RULED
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
        request["sweep"] = {"axes": axes_of_rules(kind) if ruled else axes_of(draw, script), "held_out": draw.choice((0.2, 0.3, 0.5, None)), "trials_before": draw.choice((None, 0, 30)),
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
    chosen = settings.to_dict()
    if ruled:
        chosen |= rules_of(draw, kind)
    keep |= {"request.json": request, "settings.json": {"settings": chosen, "changed": {}, "live_before": {}}}
    for name, content in keep.items():
        with open(os.path.join(run, name), "w", encoding="utf-8") as out_file:
            json.dump(content, out_file)
    if kind == "model_check":
        recorded = Backtest("journal", os.path.join(folder, "recorded"), ["--data", f"files:{files}"])
        shutil.copytree(run, os.path.join(recorded.folder, "run"))
        shutil.copy(os.path.join(ran(program, recorded), "trades.json"), os.path.join(run, "recorded_trades.json"))
        shutil.rmtree(recorded.folder)
    return Backtest(kind, folder, [*arguments, "--prices", os.path.join(folder, "prices")])


# ── run ──


def ran(program: str, one: Backtest) -> str:
    """The run made, in ``made`` beside it: its files, and how it ended in ``said.json``."""
    folder = os.path.join(one.folder, "made")
    shutil.rmtree(folder, ignore_errors=True)
    shutil.copytree(os.path.join(one.folder, "run"), folder)
    around = {key: value for key, value in os.environ.items() if key != "WATA_CONFIG_PATH"} | ({"WATA_CONFIG_PATH": one.config} if one.config else {})
    done = subprocess.run(held_here([program, "--run", folder, *one.arguments]), capture_output=True, text=True, env={**around, "TZ": "UTC"})
    with open(os.path.join(folder, "said.json"), "w", encoding="utf-8") as out_file:
        json.dump({"code": done.returncode, "out": done.stdout, "err": done.stderr}, out_file)
    return folder


#: What a run says of who made it, with which calendars, and of how long that took, in the files that say it: its own at each making.
#: What the runner took of memory is known on Linux alone.
ITS_OWN = {"summary.json": r'"(version|code|milliseconds|pinets|node|digest|until)":\s*("[^"]*"|[0-9.]+)', "progress.json": r'"(runner_peak_mb)":\s*(null|[0-9.]+)'}


def left(folder: str) -> dict:
    """What a run left, to be kept: how it ended, the figures of its summary, and each of its files by its fingerprint."""
    files = {}
    for name in sorted(os.listdir(folder)):
        if os.path.isfile(path := os.path.join(folder, name)):
            with open(path, encoding="utf-8") as in_file:
                text = in_file.read().replace(folder, "<run>")
            files[name] = re.sub(ITS_OWN[name], r'"\1":"its own"', text) if name in ITS_OWN else text
    said, summary = json.loads(files.pop("said.json")), json.loads(files.get("summary.json", "{}"))
    return {
        "code": said["code"], "out": said["out"].splitlines(), "err": said["err"].strip().splitlines()[-1:] if said["code"] else [],
        "figures": {name: value for name, value in summary.items() if len(json.dumps(value)) < 700}, "files": {name: fingerprint(text) for name, text in files.items()},
    }


def _made(folder: str, seed: int, number: int, kind: str, program: str) -> Backtest:
    return make(random.Random(f"{seed}:{number}:{kind}"), os.path.join(folder, f"{number:03d}-{kind}"), kind, program)


def made(folder: str, seed: int, count: int, kinds: tuple[str, ...], program: str, at_once: int = 3) -> list[Backtest]:
    with concurrent.futures.ProcessPoolExecutor(at_once) as pool:
        return list(pool.map(_made, *zip(*((folder, seed, number, kinds[number % len(kinds)], program) for number in range(count)))))
