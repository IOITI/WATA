"""What the Data pages' Go must answer: ``internal/admin/prices`` and ``internal/admin/providers``."""

import gzip
import json
import os
import tempfile
from datetime import date, datetime, timedelta, timezone

import pytz

from conformance.reference import answers, raised
from conformance.reference.bars import T0, table

PRICES = "internal/admin/prices"
PROVIDERS = "internal/admin/providers"
NOW = datetime.fromtimestamp(T0, timezone.utc)
ZONES = ("Europe/Paris", "America/New_York", "UTC", "Asia/Kolkata", "Australia/Lord_Howe")


def said(value) -> str:
    """As json.dumps writes it, with moments as the console's answers have them."""
    return json.dumps(value, default=lambda moment: moment.isoformat())


def some_rows(draw, count: int) -> list:
    """Ten-second rows with pauses of minutes to days, some without an ask."""
    rows, at = [], T0 - draw.randrange(0, 40) * 86_400 + draw.randrange(0, 8640) * 10
    if draw.random() < 0.15:  # the night the clocks go back in Europe
        at = 1_792_882_800 - draw.randrange(0, 200) * 10
    bid = 23_000.0 + draw.randrange(-500, 500) / 10
    for _ in range(count):
        at += draw.choice((10, 10, 10, 20, 90, 900, 3_600, 30_000, 90_000))
        step = lambda: round(bid + draw.randrange(-30, 31) / draw.choice((10, 100, 1000)), 3)  # noqa: E731
        values = [step() for _ in range(4)]
        low, high = min(values), max(values)
        asks = [None] * 4 if draw.random() < 0.2 else [round(value + draw.choice((0.0, 0.5, 1.2)), 3) for value in (values[0], high, low, values[3])]
        rows.append((at, values[0], high, low, values[3], *asks, draw.choice((0, 0, 1, 7))))
        bid = values[3] if draw.random() < 0.98 else 0.0
    return rows


@answers(PRICES, "statistics", count=60)
def statistics(draw, count):
    from src.admin.data import DailyStatistics, SpreadByTime

    for _ in range(count):
        zone = draw.choice(ZONES)
        start, end = draw.choice(((8, 22), (0, 24), (9, 10), (22, 3), (2, 4)))
        weekends = draw.random() < 0.5
        local = pytz.timezone(zone)

        def trading(moment, start=start, end=end, weekends=weekends, local=local):
            here = moment.astimezone(local)
            return (weekends or here.weekday() < 5) and start <= here.hour < end

        spread = draw.random() < 0.8
        rows = some_rows(draw, draw.choice((0, 1, 3, 12, 40)))
        daily, slots = DailyStatistics(zone, trading, spread=spread), SpreadByTime(zone)
        cut = draw.randrange(len(rows) + 1)
        for page in (rows[:cut], rows[cut:]):
            daily.add(page)
            slots.add(page)
        yield {"zone": zone, "start": start, "end": end, "weekends": weekends, "spread": spread, "rows": table(rows), "cut": cut,
               "daily": said(daily.result()), "slots": said(slots.result())}


# ── assets ──


def moment(draw):
    return None if draw.random() < 0.15 else NOW - timedelta(seconds=draw.choice((0, 10, 89, 90, 91, 600, 610, 611, 4_000, -5)))


def an_instrument(draw) -> dict:
    return {
        "id": draw.choice((1, 42, 9_999_999_999)), "symbol": draw.choice(("TURBO1", "US100.I", "é \"x\"")),
        "last_bid": draw.choice((None, 3.5, 3.515, 23000.0)), "last_ask": draw.choice((None, 3.52, 3.5251, 1e-7)),
        "last_seen_at": moment(draw),
    }


def a_capital_row(draw) -> dict:
    row = {"id": draw.randrange(1, 9), "epic": draw.choice(("US100", "DE40", "OIL_CRUDE")), "name": draw.choice((None, "", "US Tech 100")),
           "currency": "USD", "label": draw.choice((None, "us100")), "instrument_type": "INDICES", "decimals": draw.choice((None, 0, 1, 2, 5))}
    if draw.random() < 0.6:
        row.update(first_t=T0 - 86_400, last_t=T0, last_bid=23_000.5, last_ask=None, first_seen_at=NOW - timedelta(days=3), last_seen_at=NOW)
    return row


def a_feed_state(draw):
    if draw.random() < 0.1:
        return None
    figures = {
        "instruments": draw.choice(([], [{"epic": "US100"}], [{"epic": "DE40", "next_opening": "2026-10-13T07:00:00"}, {"epic": "US100"}],
                                    [1, "US100"], None)),
        "quotes_per_minute": draw.choice((None, 0, 125, 90.5, "many")), "delay_ms": draw.choice((None, {}, {"p50": 140.4}, {"p50": None})),
    }
    return {"updated_at": moment(draw) or NOW, "state": draw.choice((None, "streaming", "disabled", "no_credentials", "invalid_config", "market_closed", "connecting", "odd")),
            "detail": draw.choice((None, "", "Said by the feed")), "figures": draw.choice((figures, figures, figures, None, {}))}


@answers(PROVIDERS, "assets", count=110)
def assets(draw, count):
    from src.admin import data

    for _ in range(count):
        instrument, row, state = an_instrument(draw), a_capital_row(draw), a_feed_state(draw)
        refresh = draw.choice((30, 300))
        asset = data.capital_asset(row)
        enabled, running = draw.random() < 0.6, draw.random() < 0.5
        fetched = draw.choice((None, {}, {"state": "running", "from": "2026-10-01", "to": "2026-10-05", "label": draw.choice((None, "", "us500"))}, {"state": "done"}))
        keep = draw.choice((None, {}, {"state": "backing_off"}, {"state": "up_to_date"}, {"state": "fetching"}, {"state": "due", "missing": 3},
                            {"state": "pausing"}, {"state": "waiting_for_close", "missing": 0}, {"state": "off"}))
        history_enabled = draw.random() < 0.8
        yield {
            "instrument": said(instrument), "refresh": refresh, "saxo": said(data.saxo_asset(instrument)), "saxo_status": data.saxo_status(instrument, NOW, refresh),
            "row": said(row), "capital": said(asset), "state": "" if state is None else said(state),
            "capital_status": data.capital_status(asset, state, NOW), "provider": list(data.capital_provider_state(enabled, state, NOW)),
            "enabled": enabled, "running": running, "recorder": list(data.recorder_provider_state(enabled, ("ok", "Recording 3 instruments"), running)),
            "history_enabled": history_enabled, "fetch": said(fetched or {}), "keep": said(keep or {}),
            "history": list(data.history_provider_state(history_enabled, fetched, keep)),
        }


KEYS = ("1", "42", "0", "042", "12345678901", "1234567890", "", "7\n", "-1", "US100", "OIL_CRUDE", "A.B", "_A", "us100", "De40", "a b", "x" * 40,
        "é", "../etc", "de40", "us-1", "saxo", "capital", "dukascopy", "lse", "١")


@answers(PROVIDERS, "keys", count=1)
def keys(draw, count):
    from src.admin import data

    for key in KEYS:
        case = {"key": key}
        for name, check in (("saxo", data.saxo_instrument_id), ("capital", data.capital_epic), ("label", data.history_label), ("provider", data.checked_provider)):
            answer = raised(check, key)
            case[name] = answer.get("error", "").partition(": ")[2] if "error" in answer else str(answer["want"])
            case[name + "_ok"] = "want" in answer
        yield case


# ── what was fetched ──


def a_day_file(draw, day: date, label: str) -> str:
    from src.price_recorder.export import COLUMNS

    symbol = draw.choice(("USATECHIDXUSD", "USA500IDXUSD", "DEUIDXEUR", "OTHER", ""))
    lines = [",".join(COLUMNS)]
    start = datetime(day.year, day.month, day.day, tzinfo=timezone.utc) + timedelta(hours=draw.randrange(0, 20))
    price = 20_000 + draw.randrange(0, 5000)
    for index in range(draw.choice((0, 1, 2, 4))):
        bid = price + draw.randrange(-50, 50) / draw.choice((1, 10, 1000))
        ask = "" if draw.random() < 0.3 else str(bid + 1)
        described = {"ts": (start + timedelta(seconds=10 * index)).strftime("%Y-%m-%dT%H:%M:%SZ"), "symbol": symbol,
                     "description": draw.choice((f"{label} (dukascopy)", "")), "role": "underlying", "indice": label, "updates": str(index),
                     **{f"bid_{name}": str(bid) for name in ("open", "high", "low", "close")},
                     **{f"ask_{name}": ask for name in ("open", "high", "low", "close")}}
        lines.append(",".join(described.get(name, "") for name in COLUMNS))
    return "\r\n".join(lines) + "\r\n"


def a_registry(draw):
    entry = lambda: draw.choice((  # noqa: E731
        {"symbol": "USA500IDXUSD", "label": "us500"}, {"symbol": "DEUIDXEUR", "label": "de40"}, {"symbol": "DEUIDXEUR", "label": "us500"},
        {"symbol": "USATECHIDXUSD", "label": "again"}, {"symbol": "USA500IDXUSD", "label": "us100"}, {"symbol": "NO", "label": "no"},
        {"symbol": "USA500IDXUSD", "label": "Bad"}, {"symbol": "USA500IDXUSD"}, {"symbol": None, "label": "x"}, "text", 3,
    ))
    kind = draw.choice(("none", "none", "list", "list", "list", "broken", "other"))
    if kind == "list":
        return json.dumps({"instruments": [entry() for _ in range(draw.randrange(0, 5))]})
    return {"none": "", "broken": "{", "other": draw.choice(("[]", "{}", '{"instruments": null}', '{"instruments": "x"}', "3"))}.get(kind, "")


@answers(PROVIDERS, "history", count=50)
def histories(draw, count):
    from src.admin import data

    for _ in range(count):
        with tempfile.TemporaryDirectory() as root:
            files = {}
            for label in draw.sample(("us100", "us500", "de40", "Other", "extra"), draw.randrange(0, 4)):
                for _ in range(draw.choice((0, 1, 2))):
                    day = date(2026, 10, 1) + timedelta(days=draw.randrange(0, 9))
                    files[f"dukascopy/bars/{label}/{day.isoformat()}.csv.gz"] = a_day_file(draw, day, label)
                files[f"dukascopy/bars/{label}/{draw.choice(('notes.txt', 'data.csv'))}"] = "x"
            registry = a_registry(draw)
            if registry:
                files["dukascopy/instruments.json"] = registry
            for name, text in files.items():
                path = os.path.join(root, name)
                os.makedirs(os.path.dirname(path), exist_ok=True)
                with (gzip.open(path, "wt", newline="", encoding="utf-8") if name.endswith(".csv.gz") else open(path, "w", encoding="utf-8")) as file:
                    file.write(text)
            history = data.PriceHistory(root)
            steps = []
            for _ in range(draw.randrange(1, 9)):
                op = draw.choice(("instruments", "offered", "add", "add", "remove", "labels", "symbol", "asset", "asset", "rows"))
                label = draw.choice(("us100", "us500", "de40", "extra", "Other", "new", "BAD label"))
                symbol = draw.choice(("USA500IDXUSD", "DEUIDXEUR", "USATECHIDXUSD", "NOPE"))
                step = {"op": op, "label": label, "symbol": symbol, "want": "", "error": "", "status": 0}
                try:
                    if op == "instruments":
                        step["want"] = said(history.instruments())
                    elif op == "offered":
                        step["want"] = said(history.offered())
                    elif op == "add":
                        step["want"] = said(history.add_instrument(symbol, label))
                    elif op == "remove":
                        history.remove_instrument(label)
                    elif op == "labels":
                        step["want"] = said([[name, [day.isoformat() for day in history.days(name)]] for name in history.labels()])
                    elif op == "symbol":
                        step["want"] = said(history.symbol_of(label))
                    elif op == "asset":
                        step["want"] = said(history.asset(label))
                    else:
                        rows = history.rows(label, datetime(2026, 10, 3, 5, tzinfo=timezone.utc), datetime(2026, 10, 7, 12, tzinfo=timezone.utc))
                        step["want"] = table(rows)
                except data.InvalidAsset as e:
                    step["error"], step["status"] = str(e), 422
                except data.AssetNotFound as e:
                    step["error"], step["status"] = str(e), 404
                registry_path = os.path.join(root, "dukascopy", "instruments.json")
                step["registry"] = ""
                if os.path.exists(registry_path):
                    with open(registry_path, encoding="utf-8") as file:
                        step["registry"] = file.read()
                steps.append(step)
            yield {"files": files, "steps": steps}
