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


# ── downloads ──

DOWNLOADS = "internal/admin/downloads"


class Child:
    """A downloader that has ended, or that waits to be asked to stop."""

    def __init__(self, code: int, waits: bool):
        import asyncio

        self.returncode = None
        self.code = code
        self.asked = asyncio.Event()
        if not waits:
            self.asked.set()

    async def wait(self):
        await self.asked.wait()
        self.returncode = self.code
        return self.code

    def terminate(self):
        self.asked.set()

    def kill(self):
        self.asked.set()


def a_report(draw, now: float):
    today = datetime.fromtimestamp(now, timezone.utc).date()
    kind = draw.choice(("none", "good", "good", "good", "empty", "bad"))
    if kind == "none":
        return None
    if kind == "empty":
        return {}
    days = [{"day": (today - timedelta(days=draw.randrange(0, 12))).isoformat(), "status": draw.choice(("written", "partial", "incomplete", "empty", "not tried", "kept")),
             "unpublished_hours": draw.choice((0, 0, 3)), "unanswered_hours": draw.choice((0, 0, 0, 2))} for _ in range(draw.randrange(1, 4))]
    if kind == "bad":
        days.append(draw.choice(({"day": "2026-10-01"}, {"status": "empty"})))
    return {"days": days}


def a_config(draw) -> str:
    zone = draw.choice(("Europe/Paris", "America/New_York", "Asia/Kolkata", "Nowhere/Else", "", None))
    hours = {"trading_start_hour": draw.choice((0, 8, 15, "9", 7.9, None)), "trading_end_hour": draw.choice((10, 18, 22, 24, "22"))}
    if draw.random() < 0.5:
        hours["timezone"] = zone
    config = {"trade": {"rules": [{"rule_type": "other"}, {"rule_type": "market_hours", "rule_config": hours}], "config": {"general": {"timezone": draw.choice(("Europe/Paris", "UTC", None))}}}}
    if draw.random() < 0.1:
        config = draw.choice(({}, {"trade": {}}, {"trade": {"rules": []}}, {"trade": {"rules": [{"rule_type": "market_hours"}], "config": {}}}))
    return "{" if draw.random() < 0.05 else json.dumps(config)


def tree(root: str) -> list:
    found = []
    for folder, folders, names in os.walk(root):
        for name in folders + names:
            found.append(os.path.relpath(os.path.join(folder, name), root).replace(os.sep, "/"))
    return sorted(name for name in found if "/_fetch" not in name and not name.endswith("instruments.json"))


def kept_state(root: str) -> dict:
    found = {}
    for name in ("status.json", "keeper.json", "keep.json"):
        path = os.path.join(root, "dukascopy", "_fetch", name)
        found[name] = ""
        if os.path.exists(path):
            with open(path, encoding="utf-8") as file:
                found[name] = file.read()
    return found


@answers(DOWNLOADS, "scenes", count=28)
def scenes(draw, count):
    import asyncio

    for _ in range(count):
        yield asyncio.run(a_scene(draw))


async def a_scene(draw) -> dict:
    import asyncio

    from src.admin import data, downloads
    from src.admin.errors import InvalidRequest, NotPossible
    from src.price_history import dukascopy

    with tempfile.TemporaryDirectory() as folder:
        root, legacy, config_path = os.path.join(folder, "prices"), os.path.join(folder, "legacy"), os.path.join(folder, "config.json")
        clock = [draw.choice((T0, T0 + 86_400 * 4 + 3600 * 23, 1_792_882_800.25)) + draw.randrange(0, 86_400) + draw.choice((0.0, 0.5, 0.123456))]
        config = a_config(draw)
        with open(config_path, "w", encoding="utf-8") as file:
            file.write(config)
        today = datetime.fromtimestamp(clock[0], timezone.utc).date()

        files = {}
        if draw.random() < 0.5:
            files["dukascopy/instruments.json"] = json.dumps({"instruments": [{"symbol": "USA500IDXUSD", "label": "us500"}]})
        for label, symbol in (("us100", "USATECHIDXUSD"), ("us500", "USA500IDXUSD")):
            for _ in range(draw.randrange(0, 7)):
                day = today - timedelta(days=draw.choice((0, 1, 2, 3, 4, 5, 9, 20, 40, 130, 400)))
                whole = draw.random() < 0.2
                if draw.random() < 0.6:
                    files[f"dukascopy/bars/{label}/{day.isoformat()}.csv.gz"] = "x"
                hours = [hour for hour in dukascopy.day_hours(day) if not dukascopy.market_is_closed(hour)]
                for hour in (hours[:24] if whole and day.weekday() != 2 else hours[: draw.choice((0, 1, 2))]):
                    files[dukascopy.raw_path("", symbol, hour).replace(os.sep, "/")] = "x"
        if draw.random() < 0.2:
            files["dukascopy/bars/us100/notes.txt"] = "x"
            files["dukascopy/raw/USATECHIDXUSD/notes/x"] = "x"
            files["dukascopy/raw/USATECHIDXUSD/2020/13/01/x"] = "x"
            files["dukascopy/raw/USATECHIDXUSD/2020/02/01/x"] = "x"
            files["dukascopy/bars/us100/2020-02-30.csv.gz"] = "x"
        for name, text in files.items():
            path = os.path.join(root, name)
            os.makedirs(os.path.dirname(path), exist_ok=True)
            with open(path, "w", encoding="utf-8") as file:
                file.write(text)
        former = {}
        for name in ("keep.json", "keeper.json"):
            if draw.random() < 0.3:
                former[name] = json.dumps(draw.choice((
                    {"enabled": True, "days": draw.choice((5, 30, "7", 10.5)), "retain_days": draw.choice((0, 30, 200))},
                    {"next_at": clock[0] + 100, "failures": 2, "settled": {(today - timedelta(days=4)).isoformat(): "empty"}},
                    {}, {"enabled": 0},
                )))
                os.makedirs(legacy, exist_ok=True)
                with open(os.path.join(legacy, name), "w", encoding="utf-8") as file:
                    file.write(former[name])

        events, launched, plan = [], [], {}

        async def launcher(arguments, log_path):
            launched.append([part.replace(root, "ROOT") for part in arguments[1:]])
            if plan.get("fails"):
                raise OSError("no such program")
            with open(log_path, "a", encoding="utf-8", newline="") as log:
                log.write(plan.get("output", ""))
            if plan.get("report") is not None:
                with open(arguments[arguments.index("--report") + 1], "w", encoding="utf-8") as file:
                    json.dump(plan["report"], file)
            return Child(plan.get("code", 0), plan.get("waits", False))

        service = downloads.HistoryDownloads(
            prices_root=root, hours=downloads.config_hours(config_path), launcher=launcher,
            publish=lambda kind, **said_of: events.append({"kind": kind, **said_of}), clock=lambda: clock[0], legacy_state=legacy,
        )
        steps = []
        for _ in range(draw.randrange(3, 12)):
            op = draw.choice(("coverage", "storage", "start", "start", "stop", "status", "set_keep", "set_keep", "keep_status", "keep_once", "keep_once", "retain", "retain", "wait", "busy", "orphan"))
            label = draw.choice(("", "", "us100", "us500", "nope"))
            first = today - timedelta(days=draw.choice((-1, 0, 1, 3, 8, 30, 45, 400)))
            last = first + timedelta(days=draw.choice((-1, 0, 2, 5, 40, 91, 92, 365, 366)))
            step = {"op": op, "label": label, "from": first.isoformat(), "to": last.isoformat(), "want": "", "error": "", "status": 0,
                    "enabled": draw.random() < 0.7, "days": draw.choice((0, 1, 5, 14, 120, 730, 731)), "retain": draw.choice((None, 0, 3, 14, 200, 3650, 3651)),
                    "seconds": 0.0, "code": draw.choice((0, 1, 1, 2, -9)), "fails": draw.random() < 0.1, "waits": False, "automatic": draw.random() < 0.3,
                    "report": "", "output": draw.choice(("", "one\ntwo\r\nthree\rfour", "".join(f"line {i}\n" for i in range(45)), "a\n\nb é\n"))}
            report = a_report(draw, clock[0])
            step["report"] = "" if report is None else json.dumps(report)
            plan.clear()
            plan.update(code=step["code"], fails=step["fails"], output=step["output"], report=report)
            try:
                if op == "coverage":
                    step["want"] = said(service.coverage(first, last, label or None))
                elif op == "storage":
                    step["want"] = said(service.storage())
                elif op in ("start", "stop"):
                    step["waits"] = op == "stop"
                    plan["waits"] = step["waits"]
                    if op == "start":
                        service.start_fetch(first, last, automatic=step["automatic"], label=label or None)
                    else:
                        first = last = today - timedelta(days=2)
                        step["from"], step["to"] = first.isoformat(), last.isoformat()
                        service.start_fetch(first, last, automatic=step["automatic"], label=label or None)
                        await asyncio.sleep(0)
                        if not plan["fails"]:
                            service.stop_fetch()
                    await service._fetch_task
                    step["want"] = said(service.fetch_status())
                elif op == "busy":
                    plan["waits"], plan["fails"], step["fails"] = True, False, False
                    service.start_fetch(first - timedelta(days=60), first - timedelta(days=60), automatic=step["automatic"])
                    await asyncio.sleep(0)
                    seen = [service.fetch_status(), service.keep_status(), service.keep_once(), service.retain_once()]
                    try:
                        service.start_fetch(first - timedelta(days=60), first - timedelta(days=60))
                    except (InvalidRequest, NotPossible) as e:
                        seen.append(str(e))
                    service.stop_fetch()
                    await service._fetch_task
                    step["want"] = said(seen)
                elif op == "orphan":
                    os.makedirs(os.path.join(root, "dukascopy", "_fetch"), exist_ok=True)
                    with open(os.path.join(root, "dukascopy", "_fetch", "status.json"), "w", encoding="utf-8") as file:
                        file.write('{"state": "running", "label": "us100"}')
                    step["want"] = said(service.fetch_status())
                elif op == "status":
                    step["want"] = said(service.fetch_status())
                elif op == "set_keep":
                    step["want"] = said(service.set_keep(step["enabled"], step["days"], step["retain"]))
                elif op == "keep_status":
                    step["want"] = said(service.keep_status())
                elif op == "keep_once":
                    step["want"] = service.keep_once()
                    if service._fetch_task is not None:
                        await service._fetch_task
                elif op == "retain":
                    step["want"] = str(service.retain_once())
                else:
                    step["seconds"] = float(draw.choice((60, 299.5, 1800, 3600, 43_200, 90_000)))
                    clock[0] += step["seconds"]
                    today = datetime.fromtimestamp(clock[0], timezone.utc).date()
            except InvalidRequest as e:
                step["error"], step["status"] = str(e), 422
            except NotPossible as e:
                step["error"], step["status"] = str(e), 409
            step["state"] = kept_state(root)
            step["tree"] = tree(root) if op == "retain" else []
            step["events"] = said(events)
            step["launched"] = said(launched)
            events.clear()
            launched.clear()
            steps.append(step)
        return {"config": config, "now": clock[0] - sum(step["seconds"] for step in steps), "files": files, "legacy": former, "steps": steps}


LIVE = "internal/admin/liveprices"


@answers(LIVE, "watched", count=60)
def watched(draw, count):
    """A console's charts coming and going while the feed speaks: what each queue holds."""
    from src.admin.live_prices import LivePrices

    for _ in range(count):
        live = LivePrices(None)
        queues: list = []
        ops: list = []
        said_back: list = []

        def message():
            kind = draw.choice(["quote", "quote", "bar", "state", "live", "other"])
            made = {"type": kind, "ref": draw.choice(["capital/A", "capital/B", "capital/C", 5, None]), "n": len(ops)}
            if draw.random() < 0.05:
                del made[draw.choice(["type", "ref"])]
            return made

        for _ in range(draw.randint(5, 40)):
            op = draw.choice(["subscribe", "unsubscribe", "dispatch", "dispatch", "dispatch", "dispatch", "flood", "drain", "snapshot", "tell"])
            ref = draw.choice(["capital/A", "capital/B"])
            if op == "subscribe":
                queues.append((ref, live.subscribe(ref)))
                ops.append([op, ref])
            elif op == "unsubscribe" and queues:
                i = draw.randrange(len(queues))
                live.unsubscribe(*queues[i])
                ops.append([op, i])
            elif op == "dispatch":
                sent = message()
                ops.append([op, sent])
                live.dispatch(sent)
            elif op == "flood":
                sent = {"type": draw.choice(["quote", "bar", "state"]), "ref": ref}
                times = draw.choice([255, 256, 257, 300])
                ops.append([op, sent, times])
                for _ in range(times):
                    live.dispatch(sent)
            elif op == "drain" and queues:
                i = draw.randrange(len(queues))
                held = []
                while not queues[i][1].empty():
                    held.append(queues[i][1].get_nowait())
                # A flood's messages are all alike: each run of one is said once, with how long it is.
                runs: list = []
                for one in held:
                    if runs and runs[-1][0] == one:
                        runs[-1][1] += 1
                    else:
                        runs.append([one, 1])
                ops.append([op, i])
                said_back.append(runs)
            elif op == "snapshot":
                ops.append([op, ref])
                said_back.append(live.snapshot(ref))
            elif op == "tell":
                on = draw.random() < 0.5
                detail = None if on else "no broker"
                ops.append([op, on, detail])
                live.connected, live.last_error = on, detail
                live._tell_everyone(on, detail)
        yield {"ops": json.dumps(ops), "said": json.dumps(said_back)}
