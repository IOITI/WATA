"""The files the console writes of each finished day for a research machine: the same rows in the same files."""

import gzip
import hashlib
import json
import os
from datetime import datetime, timedelta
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
        for back in range(1, 30):
            at = world.NOW - timedelta(days=back, hours=3, microseconds=123456 * (back % 3))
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


def _days(side) -> list[str]:
    folder = os.path.join(side.place.folder, "var", "lib", "price_history", "research", "days")
    return sorted(os.listdir(folder))


def _done(side) -> bool:
    days = _days(side)
    return len(days) == KEPT and not any(name.endswith(".part") for name in days)


def _day(side, day: str) -> dict:
    folder = os.path.join(side.place.folder, "var", "lib", "price_history", "research", "days", day)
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
                    # Each says its own files: what packs them differs between the two languages.
                    assert (said.pop("bytes"), said.pop("sha256")) == (len(packed), hashlib.sha256(packed).hexdigest()), (side.name, day, table)
            manifest.pop("exported_at")
            found[name] = manifest
    return found


def test_the_days_written_are_the_same(bench):
    for side in bench.sides:
        until(lambda: _done(side), seconds=60)
    assert _days(bench.python) == _days(bench.go)
    rows = 0
    for day in _days(bench.python):
        python, go = (_day(side, day) for side in bench.sides)
        assert list(python) == list(go), day
        for name in python:
            assert python[name] == go[name], (day, name)
        assert python["manifest.json"]["tables"]["price_volume"] == {"present": False} and "price_volume.csv.gz" not in go
        rows += sum(said.get("lines", 0) for said in python["manifest.json"]["tables"].values())
        assert "request_body" not in python["order_request.csv.gz"].decode().splitlines()[0]
    assert rows > 500
    # Its own lines alone: the sign-in's falls between them, or after, as the files take time to write.
    said = [[line.split(" - ", 1)[1] for line in side.place.log("wata-admin").splitlines() if "src.admin.research_export" in line]
            for side in bench.sides]
    assert said[0] == said[1] and len(said[0]) >= KEPT, said


def test_the_switch(bench):
    research = "/api/backtests/research"
    for body in ({"keep_days": KEPT - 1}, {"keep_days": 0}, {"keep_days": 9999}, {"enabled": "perhaps"}, {}, {"enabled": False}):
        bench.ask("PUT", research, json=body, own=("bytes",))
        bench.get(research, own=("bytes",))
