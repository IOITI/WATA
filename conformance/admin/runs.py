"""
The runs the benches of the backtests start from: those that WATA made in a made-up October, kept in told.jsonl, which the
console must read as it reads the server's own. And the days real runs are made on: what the price recorder, the Capital.com
feed and WATA's own orders would have left of a week.
"""

import csv
import datetime
import functools
import gzip
import json
import os
import random
import shutil
import tempfile
import time
from zoneinfo import ZoneInfo

from conformance import backtests, markets
from conformance.admin import world
from conformance.admin.world import NOW
from conformance.harness import ROOT

RUNS = "/api/backtests"
# The signal rules of the runs told: one that was in shadow, one that was live; and two of the tests' own.
RULE, OTHER_RULE, THIRD_RULE, FOURTH_RULE = "0123456789ab", "ba9876543210", "c0c0c0c0c0c0", "d1d1d1d1d1d1"
CROSS = "cccccccccccc"  # the script they run
# The code that a console of the tests makes its runs with, and that of the run told as made today.
CODE = "0c0de0c0de0c0de0"
# The pages of a run, and those of one of its days.
PAGES = (
    "", "/days", "/signals", "/signals?day={day}", "/signals?fate=executed", "/signals?fate=refused&day={day}", "/trades", "/trades?day={day}", "/breakdowns",
    "/edge", "/reconciliation", "/baseline", "/sweep", "/autopsy", "/decomposition", "/projection", "/projection?capital=1500.5&days=500", "/propfirms",
    "/to-live", "/days/{day}/indicator",
)
CAPS = {"day_profit_target": 2.5, "max_day_loss": -4, "max_trades_per_day": 2, "cooldown_after_loss_minutes": 30, "max_consecutive_losses": 2}


# ── told ──


@functools.cache
def _told() -> tuple[dict[str, str], list[dict]]:
    with open(os.path.join(os.path.dirname(os.path.abspath(__file__)), "told.jsonl"), encoding="utf-8") as file:
        first, *files = (json.loads(line) for line in file)
    return first["runs"], files


def told() -> dict[str, str]:
    """The runs told, by the name the tests ask for them: how each came to be is its name, or in its request."""
    return _told()[0]


def told_files(name: str) -> dict[str, object]:
    """What one of the runs told left in its folder, by the files' names: JSON as it is read, the rest as text."""
    folder = f"backtests/runs/{told()[name]}/"
    return {kept["path"].removeprefix(folder): kept["text"] if "text" in kept else kept["json"] for kept in _told()[1] if kept["path"].startswith(folder)}


def traded(results: dict[datetime.date, list[float]], name: str, *, script: tuple[str, str, int] | None = None, hour: int = 15,
           changes: dict | None = None) -> dict[str, object]:
    """
    What a finished run left in its folder, by the files' names, that made these results of its days: a trade each, bought an hour
    after the one before from ``hour`` UTC on, a day without one having none. ``script``: its id, its name and its version.
    """
    files, days, changes = told_files("reference"), sorted(results), changes or {}
    left = {file: content for file, content in files.items() if file.startswith("sources/")}
    asked, settings, trades, signals = files["request.json"], files["settings.json"], [], []
    rule = dict(asked["source"]["rule"])
    if script:
        rule["script"] = {**rule["script"], "id": script[0], "name": script[1], "version": script[2]}
    for day in days:
        for place, result in enumerate(results[day]):
            number, at = len(trades) + 1, f"{day}T{hour + place:02d}:"
            sold = round(5 * (1 + result / 100), 4)
            signals.append({"id": number, "day": str(day), "source": "pine", "action": "long", "arrived_at": f"{at}00:10Z", "decided_at": f"{at}00:10Z", "fate": "executed",
                            "reason": None, "rule": None, "trade_id": number, "bar_time": f"{at}00:00Z", "bar_closed_at": f"{at}00:10Z", "confidence": None,
                            "alert": {"type": "alertcondition", "title": "Enter Long"}})
            trades.append({"id": number, "day": str(day), "direction": "long", "signal_id": number, "turbo": {"uic": 555, "description": "Turbo"},
                           "entry": {"decided_at": f"{at}00:10Z", "selected_at": f"{at}00:10Z", "filled_at": f"{at}00:12Z", "price": 5.0, "ask": 5.0, "selected_ask": 5.0,
                                     "selected_bid": 4.97},
                           "exit": {"filled_at": f"{at}20:00Z", "bid": sold, "kind": "stop_loss" if result < 0 else "take_profit", "reason": "Stoploss" if result < 0 else "Take profit"},
                           "performance_percent": result, "max_performance_percent": max(result, 0.0), "min_performance_percent": min(result, 0.0),
                           "profit_loss": round(result * 10, 2), "units": 200, "flags": []})
    total = 100 * (functools.reduce(lambda made, one: made * (1 + one / 100), (one for day in days for one in results[day]), 1.0) - 1)
    return {
        **left,
        "request.json": {**asked, "name": name, "from": str(days[0]), "to": str(days[-1]), "changes": changes, "tags": [], "source": {**asked["source"], "rule": rule, "from_rule": None}},
        "settings.json": {**settings, "settings": {**settings["settings"], **changes}, "changed": changes},
        "days.json": [{"day": str(day), "status": "tested", "trades": len(results[day]), "partial": False} for day in days],
        "trades.json": trades, "signals.json": signals,
        "summary.json": {"made_with": {"code": CODE, "version": "1.6.0"}, "figures": {"total_percent": round(total, 2), "trades": len(trades), "days": len(days)}},
        "status.json": {"state": "done", "created_at": f"{days[-1]}T21:00:00Z", "finished_at": f"{days[-1]}T21:05:00Z"},
    }


def keep(backtests: str, run: str, files: dict[str, object]) -> None:
    """A run's folder under that of the backtests; its request last, as the console writes it."""
    folder = os.path.join(backtests, "runs", run)
    for name, content in sorted(files.items(), key=lambda file: file[0] == "request.json"):
        os.makedirs(os.path.dirname(os.path.join(folder, name)), exist_ok=True)
        with open(os.path.join(folder, name), "w", encoding="utf-8") as file:
            file.write(content if isinstance(content, str) else json.dumps(content, ensure_ascii=False, indent=2))


def _put(place, *theirs: str, under: str) -> None:
    """What was kept under a folder of told.jsonl, in the place of a server's."""
    for kept in _told()[1]:
        if not kept["path"].startswith(under + "/"):
            continue
        path = os.path.join(place.folder, "var", "lib", *theirs, *kept["path"].split("/")[1:])
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, "w", encoding="utf-8") as file:
            file.write(kept["text"] if "text" in kept else json.dumps(kept["json"], ensure_ascii=False, indent=2))


def files(place) -> None:
    _put(place, "backtests", under="backtests")
    top = os.path.join(place.folder, "var", "lib", "backtests", "runs")
    for run in os.listdir(top):
        os.makedirs(os.path.join(top, run, "sources"), exist_ok=True)  # each has one, if only empty
    nothing_due(place)
    scripts(place)


def scripts(place, *rules: dict) -> None:
    """The scripts of the runs told, and the signal rules: those told, all of them off, unless some are given."""
    _put(place, "admin", "ta", under="ta")
    if rules:
        with open(os.path.join(place.folder, "var", "lib", "admin", "ta", "rules.json"), "w", encoding="utf-8") as file:
            json.dump({"rules": rules}, file)


def a_rule(rule: str, name: str, mode: str, made: str | None, since: str | None = None, indice: str = "us100") -> dict:
    """A signal rule as rules.json keeps it."""
    return {
        "id": rule, "name": name, "script": {"id": CROSS, "version": 1, "sha256": "0" * 64}, "libraries": [], "inputs": [],
        "alerts": [{"title": "Enter Long", "action": "long"}], "asset": {"provider": "capital", "key": "US100"}, "side": "ask",
        "bars": {"type": "range", "ticks": 60}, "indice": indice, "mode": mode, "created_at": made, "updated_at": made, "mode_changed_at": since,
    }


def nothing_due(place) -> None:
    """The signals of the last days said without an entry: a console has nothing to trade on paper as it starts."""
    last = world.TODAY - datetime.timedelta(days=1)
    while last.weekday() >= 5:
        last -= datetime.timedelta(days=1)
    folder = os.path.join(place.folder, "var", "lib", "backtests", "paper")
    os.makedirs(folder, exist_ok=True)
    for name, of_live in (("index.json", {(world.TODAY - datetime.timedelta(days=back)).isoformat(): "" for back in range(12)}),
                          ("reports.json", {"nothing_to": last.isoformat()})):
        path, kept = os.path.join(folder, name), {}
        if os.path.exists(path):
            with open(path, encoding="utf-8") as file:
                kept = json.load(file)
        kept["live"] = {**kept.get("live", {}), **of_live}
        with open(path, "w", encoding="utf-8") as file:
            json.dump(kept, file)


# ── recorded ──

# The hours of a market that is closed as the bench runs, and for two hours: what is made of an evening is asked as the
# console starts. Those of the days recorded, too: their signals are traded, which none of the small hours' are.
_HOUR = NOW.astimezone(ZoneInfo("Europe/Paris")).hour
OPENS = _HOUR + 2 if 6 <= _HOUR < 18 else 8
CLOSED = {f"trade.rules.market_hours.{name}": hour for name, hour in (
    ("trading_start_hour", OPENS), ("trading_end_hour", OPENS + 4), ("risky_trading_start_hour", OPENS + 3))}


def a_week(before: datetime.date) -> datetime.date:
    """The Monday of the last week that ended six days before a day: none of its days is due on paper any more."""
    ends = before - datetime.timedelta(days=6)
    return ends - datetime.timedelta(days=(ends.weekday() - 4) % 7 + 4)


@functools.cache
def _recorded(first: datetime.date, count: int, hour: int) -> tuple[str, list[markets.Day]]:
    draw, folder = random.Random("a week"), tempfile.mkdtemp(prefix="wata-week-")
    days = markets.some_days(draw, first, "Europe/Paris", count, hour=hour, minutes=200, level=25_000.0, turbos=12)
    backtests.keep_files(draw, days, folder)
    return folder, days


def recorded(place, first: datetime.date, count: int = 5, hour: int = 14) -> None:
    """The prices of some days in the place's database, the index's as Dukascopy's files too, and what WATA did on them."""
    folder, days = _recorded(first, count, hour)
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
    # As they came.
    journal = sorted(backtests.journal_of(draw, days), key=lambda row: (row["decided_at"], row["signal_uuid"]))
    for number, row in enumerate(journal):
        row["position_id"] = f"p{number}" if row["outcome"] == "executed" else None
    place.sql("""INSERT INTO account_balance_history (date_day, total_value, recorded_at)
                 SELECT $1::date + n, 100 + n * 1.25, $1::timestamptz + n * interval '1 day' FROM generate_series(-3, 6) AS n""", days[0].day)
    rows = []
    for row in journal:
        rows.append((row["signal_uuid"], row["action"], row["indice"], row["confidence"], _moment(row["signal_timestamp"]), _moment(row["received_timestamp"]),
                     _moment(row["decided_at"]), row["outcome"], row["reason"], row["position_id"]))
    _insert(place, "signal_journal", "signal_uuid action indice confidence signal_timestamp received_timestamp decided_at outcome reason position_id", rows)
    rows, received = [], iter(journal)
    for mode, rule in (("shadow", RULE), ("live", OTHER_RULE)):
        for row in backtests.raised_of(draw, days):
            raised, action = _moment(row["raised_at"]), row["action"] if row["action"] != "message" else None
            # A live rule's are sent, and the trader made something of them, while there are some of the journal's left.
            sent = next(received, None) if mode == "live" and action else None
            rows.append((rule, "Cross on R60", CROSS, 1, "capital/US100", "ask", "R60", _moment(row["bar_time"]), _moment(row["bar_closed_at"]) or raised,
                         f"k{row['id']}", row["alert_title"], row["alert_message"], action, "us100", row["confidence"], mode, raised,
                         "sent" if sent else "shadow", sent and raised + datetime.timedelta(milliseconds=180), sent and 200, sent and sent["signal_uuid"]))
    _insert(place, "ta_signal", "rule_id rule_name script_id script_version asset side bars bar_time bar_closed_at alert_key alert_title alert_message action "
                                "indice confidence mode raised_at outcome sent_at http_status signal_uuid", rows)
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
    _insert(place, "order_execution", "order_id purpose position_id sent_at accepted_at confirmed_at outcome recorded_by",
            sorted(orders, key=lambda order: (order[3], order[0])))
    _insert(place, "order_request", "request_id requested_at answered_at recorded_by operation purpose position_id outcome error_code", requests)
    place.sql("VACUUM ANALYZE")  # as a server's, whose tables were filled long ago


def _insert(place, table: str, columns: str, rows: list[tuple]) -> None:
    async def put(connection):
        await connection.copy_records_to_table(table, columns=columns.split(), records=rows)

    place.on_a_connection(put)


# ── made ──


def runs_scripts() -> bool:
    """Whether this machine runs the scripts: node there, and WATA's runner built."""
    return bool(shutil.which("node")) and os.path.exists(os.path.join(ROOT, "src", "ta_engine", "runner", "runner.mjs"))


def asked(bench, name: str, path: str, body=None, status: int = 202) -> None:
    """Something asked that makes a run: its id is known by ``<name>`` from then on."""
    time.sleep(max(0.0, 1.02 - time.time() % 1))  # the runs of one second are in no order
    bench.own[name] = bench.post(path, body, status=status).json()["id"]


def kinds_known(bench) -> None:
    """The console has worked out the kinds of the days recorded, which it does behind its pages: a run asked for before is told of none."""
    end = time.monotonic() + 90
    while any(asset["pending"] or not asset["sessions"] for asset in bench.get("/api/market-days").json()["assets"]):
        assert time.monotonic() < end, bench.service.output()[-3000:]
        time.sleep(0.2)


def started_again(bench, settings: dict, before=None) -> None:
    """The console stopped, and started on what it left; ``before`` is told its place in between."""
    bench.browser.close()
    bench.service.stop()
    if before:
        before(bench.place)
    bench.service = bench.place.start("admin", changes={**world.settings(bench), **settings}, environment=bench.telegram.environment).listening()
    bench.browse()
    bench.sign_in()


def nothing_under_way(bench) -> bool:
    """No run waits nor is being made."""
    top = os.path.join(bench.place.folder, "var", "lib", "backtests", "runs")
    for run in os.listdir(top):
        try:
            with open(os.path.join(top, run, "status.json"), encoding="utf-8") as file:
                if json.load(file)["state"] in ("queued", "running"):
                    return False
        except FileNotFoundError:  # being asked for, or let go
            return False
    return True


def ended(bench, *names: str, seconds: float = 150) -> list[str]:
    """Once those runs are over: their states."""
    end, states = time.monotonic() + seconds, []
    for name in names:
        while (state := bench.get(f"{RUNS}/<{name}>").json()["status"]["state"]) in ("queued", "running"):
            assert time.monotonic() < end, f"{name} is still {state}\n{bench.service.output()[-3000:]}"
            time.sleep(0.1)
        states.append(state)
    return states


def pages_of(bench, run: str, day: str, seen, pages=PAGES) -> None:
    """The pages of a run, each counted in ``seen`` by its status. ``<name>`` is one that the console made for the tests."""
    for page in pages:
        seen[page, bench.get(f"{RUNS}/{run}{page.format(day=day)}", status=None).status_code] += 1


def folder(bench, name: str) -> dict:
    """What the backtests keep under one of their folders, by the files' names."""
    return bench.files(f"/app/var/lib/backtests/{name}")


def left(bench, name: str) -> dict:
    """What a run left in its folder: one asked of the console, by its name, or one told, by its id."""
    return folder(bench, f"runs/{bench.own.get(name, name)}")
