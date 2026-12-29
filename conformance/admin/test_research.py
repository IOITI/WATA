"""The files the console writes of each finished day for a research machine: the rows of its tables, in files that say what they hold."""

import csv
import gzip
import hashlib
import io
import json
import os
from datetime import datetime, time, timedelta
from zoneinfo import ZoneInfo

from conformance.admin import world
from conformance.admin.trades import Trades
from conformance.harness import until

KEPT = 25

# Its hours are not now's: what is due is written as the console starts.
_OPENS = (datetime.now(ZoneInfo("Europe/Paris")).hour + 3) % 23
SETTINGS = {
    "trade.rules.market_hours.trading_start_hour": _OPENS, "trade.rules.market_hours.trading_end_hour": _OPENS + 1,
    "trade.rules.market_hours.risky_trading_start_hour": _OPENS,
}


def made(place) -> None:
    from src.database import postgres

    Trades().put(place)

    async def bars(connection):
        for back in range(3):
            day = (world.NOW - timedelta(days=28 * back)).date()
            await postgres.ensure_month_partitions(connection, "price_bar_10s", day)
            await postgres.ensure_month_partitions(connection, "capital_bar_10s", day)
        for back in range(1, 30):  # one of each day, at noon
            at = datetime.combine(world.TODAY - timedelta(days=back), time(12, 0, 0, 123456 * (back % 3)), world.PARIS)
            for table in ("price_bar_10s", "capital_bar_10s"):
                await connection.execute(
                    f"INSERT INTO {table} VALUES ($1, 1, $2, $3, $4, $5, NULL, $6, $7, $8, 3, 0)",
                    at, 1 / 3, 1e-7 * back, 23000.5, -0.0, 1e22, float("inf"), 12.0,
                )
            await connection.execute("INSERT INTO price_recorder_coverage VALUES ($1, $2, 4, 4)", at, back % 2 == 0)
            await connection.execute("INSERT INTO capital_coverage VALUES ($1, true, 1, 1)", at)
        # A table whose service has not run: said absent, with no file.
        await connection.execute("DROP TABLE price_volume")

    place.on_a_connection(bars)
    place.sql("""INSERT INTO capital_instrument (epic, label, name, opening_hours, first_seen_at, last_seen_at)
                 VALUES ('US100', 'us100', E'A "name", with\nbreaks', '{"mon": ["00:00 - 22:00"]}', $1, $1)""", world.NOW)
    root = os.path.join(place.folder, "var", "lib", "price_history", "research")
    os.makedirs(os.path.join(root, "days", "2000-01-01"))
    with open(os.path.join(root, "days", "2000-01-01", "manifest.json"), "w", encoding="utf-8") as file:
        file.write("{}")
    os.makedirs(os.path.join(root, "days", "2000-01-02.part"))
    with open(os.path.join(root, "settings.json"), "w", encoding="utf-8") as file:
        json.dump({"enabled": True, "keep_days": KEPT}, file)


def _days(bench) -> list[str]:
    folder = os.path.join(bench.place.folder, "var", "lib", "price_history", "research", "days")
    return sorted(os.listdir(folder))


def _done(bench) -> bool:
    days = _days(bench)
    return len(days) == KEPT and not any(name.endswith(".part") for name in days)


def _day(bench, day: str) -> dict:
    folder = os.path.join(bench.place.folder, "var", "lib", "price_history", "research", "days", day)
    found = {}
    for name in sorted(os.listdir(folder)):
        with open(os.path.join(folder, name), "rb") as file:
            raw = file.read()
        found[name] = gzip.decompress(raw) if name.endswith(".gz") else raw
        if name == "manifest.json":
            manifest = json.loads(raw)
            for table, said in manifest["tables"].items():
                if said["present"]:
                    with open(os.path.join(folder, f"{table}.csv.gz"), "rb") as file:
                        packed = file.read()
                    assert (said["bytes"], said["sha256"]) == (len(packed), hashlib.sha256(packed).hexdigest()), (day, table)
            found[name] = manifest
    return found


# When a row of each table is, by which it is of a day; the two of the instruments are whole each day.
MOMENTS = {
    "price_bar_10s": "ts", "price_recorder_coverage": "ts", "capital_bar_10s": "ts", "capital_coverage": "ts", "signal_journal": "decided_at",
    "turbo_data_order": "order_time", "order_execution": "sent_at", "order_request": "requested_at",
}


def test_the_days_written(bench):
    until(lambda: _done(bench), seconds=60)
    days, today = _days(bench), datetime.now(ZoneInfo("Europe/Paris")).date()
    assert days == [str(today - timedelta(days=back)) for back in range(KEPT, 0, -1)]  # the older one is let go, and what was left half written
    rows = {table: {row["day"]: row["rows"] for row in bench.place.sql(
        f"SELECT ({moment} AT TIME ZONE 'Europe/Paris')::date::text AS day, count(*) AS rows FROM {table} GROUP BY 1")} for table, moment in MOMENTS.items()}
    total = 0
    for day in days:
        found = _day(bench, day)
        manifest = found["manifest.json"]
        assert (manifest["day"], manifest["timezone"]) == (day, "Europe/Paris") and manifest["tables"]["price_volume"] == {"present": False}, manifest
        assert set(found) == {"manifest.json", "settings.json", *(f"{table}.csv.gz" for table, said in manifest["tables"].items() if said["present"])}, (day, list(found))
        # The settings of the day: none that says where a service connects, nor a secret.
        settings = json.loads(found["settings.json"])["config"]
        assert manifest["settings_sha256"] == hashlib.sha256(found["settings.json"]).hexdigest() and "http" not in str(settings), (day, settings)
        assert list(settings) == ["trade"] and list(settings["trade"]) == ["rules", "config"], (day, settings)
        assert {"service_url", "api_host", "api_port"}.isdisjoint({*settings["trade"]["config"]["watchlist_manager"], *settings["trade"]["config"]["signal_polling"]}), (day, settings)
        for table, said in manifest["tables"].items():
            if said["present"]:
                named, *lines = csv.reader(io.StringIO(found[f"{table}.csv.gz"].decode()))
                total += len(lines)
                assert named and all(len(line) == len(named) for line in lines), (day, table)
                assert table not in rows or len(lines) == said["lines"] == rows[table].get(day, 0), (day, table, len(lines), said)
        assert {"request_body", "response_body"}.isdisjoint(found["order_request.csv.gz"].decode().splitlines()[0].split(","))
        # A name with quotes and a line break comes back as it is.
        assert [row["name"] for row in csv.DictReader(io.StringIO(found["capital_instrument.csv.gz"].decode()))] == ['A "name", with\nbreaks']
        [bar] = csv.DictReader(io.StringIO(found["capital_bar_10s.csv.gz"].decode()))
        assert (float(bar["bid_open"]), bar["ask_open"], float(bar["ask_low"]), bar["updates"]) == (1 / 3, "", float("inf"), "3"), bar
    assert total > 500
    said = [line.partition("Research files of ")[2] for line in bench.log_lines() if "src.admin.research_export" in line]
    assert [line[:10] for line in said if "written" in line] == days, said


def test_the_switch(bench):
    research = "/api/backtests/research"
    for body, status, enabled, keep_days in (
        ({"keep_days": KEPT - 1}, 200, True, KEPT - 1), ({"keep_days": 0}, 422, True, KEPT - 1), ({"keep_days": 9999}, 422, True, KEPT - 1),
        ({"enabled": "perhaps"}, 422, True, KEPT - 1), ({}, 200, True, KEPT - 1), ({"enabled": False}, 200, False, KEPT - 1),
    ):
        bench.ask("PUT", research, json=body, status=status)
        said = bench.get(research).json()
        assert (said["enabled"], said["keep_days"], said["state"]) == (enabled, keep_days, "up_to_date" if enabled else "off"), (body, said)
