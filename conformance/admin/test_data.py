"""
The Data pages: the providers of the prices, their assets and what is drawn of them, over made-up rows and files. A console
built for the tests has a downloader that nobody answers.
"""

import collections
import csv
import datetime
import gzip
import json
import os

import pika
import pytest

from conformance.admin.trades import Trades
from conformance.admin.world import NOW
from conformance.harness import until
from src.price_recorder.export import COLUMNS

SETTINGS = {"trade.config.capital_feed": {"enabled": True}}
# A weekday well past, so that nothing is "now": its hours are trading hours of the example's configuration.
DAY = datetime.date(2026, 3, 10)
BEFORE = datetime.date(2026, 3, 9)


def moment(day: datetime.date, hour: int, minute: int = 0) -> datetime.datetime:
    return datetime.datetime(day.year, day.month, day.day, hour, minute, tzinfo=datetime.timezone.utc)


def bars(place, table: str, instrument: int, start, end, base: float, spread, updates="(n % 4)", skip="false") -> None:
    ask = ["NULL"] * 4 if spread is None else [f"round((b + {d} + {spread})::numeric, 2)" for d in (0, 0.02, -0.02, 0.01)]
    place.sql(f"""
        INSERT INTO {table} (ts, instrument_id, bid_open, bid_high, bid_low, bid_close, ask_open, ask_high, ask_low, ask_close, updates)
        SELECT $1::timestamptz + n * interval '10 seconds', {instrument},
               round(b::numeric, 2), round((b + 0.02 + (n % 3) * 0.01)::numeric, 2), round((b - 0.02 - (n % 5) * 0.01)::numeric, 2),
               round((b + 0.01)::numeric, 2), {", ".join(ask)}, {updates}
        FROM (SELECT n, {base} * (1 + 0.004 * sin(n / 41.0) + 0.0015 * sin(n / 7.0)) AS b
              FROM generate_series(0, (extract(epoch FROM $2::timestamptz - $1::timestamptz)::int / 10) - 1) AS n) made
        WHERE NOT ({skip})
        """, start, end)


def made(place) -> None:
    for table in ("price_bar_10s", "capital_bar_10s"):
        place.sql(f"CREATE TABLE IF NOT EXISTS {table}_all PARTITION OF {table} DEFAULT")
    seen = (moment(BEFORE, 7), moment(DAY, 15))
    for uic, kind, symbol, role, indice, under, direction, barrier, issuer in (
        (100, "StockIndex", "US100.I", "underlying", "us100", None, None, None, None),
        (201, "WarrantKnockOut", "TL1", "turbo", "us100", 100, "long", 19000.0, "Citi"),
        (202, "WarrantKnockOut", "TS1", "turbo", "us100", 100, "short", 21000.5, "Société"),
        (203, "WarrantKnockOut", "TL2", "turbo", "us100", 100, "long", 19500.0, "Citi"),
        (204, "WarrantKnockOut", "GONE", "turbo", "us100", 100, "long", 19900.0, "Citi"),
    ):
        place.sql("""INSERT INTO price_instrument (uic, asset_type, symbol, description, currency, role, indice, underlying_uic, direction,
                     barrier, issuer, first_seen_at, last_seen_at) VALUES ($1,$2,$3,$4,'EUR',$5,$6,$7,$8,$9,$10,$11,$12)""",
                  uic, kind, symbol, f"{symbol} é", role, indice, under, direction, barrier, issuer, *seen)
    for day in (BEFORE, DAY):
        bars(place, "price_bar_10s", 1, moment(day, 8), moment(day, 12), 20000, None, skip="n BETWEEN 600 AND 640")
        bars(place, "price_bar_10s", 2, moment(day, 8), moment(day, 12), 10, 0.05, skip="n BETWEEN 100 AND 130 OR n BETWEEN 600 AND 640")
        bars(place, "price_bar_10s", 3, moment(day, 8), moment(day, 10), 8, 0.04, updates="CASE WHEN n BETWEEN 200 AND 260 THEN 0 ELSE 1 END")
        place.sql("""INSERT INTO price_recorder_coverage SELECT $1::timestamptz + n * interval '10 seconds', n NOT BETWEEN 1000 AND 1010, 3, 3
                     FROM generate_series(0, 1439) AS n WHERE n NOT BETWEEN 600 AND 640""", moment(day, 8))
    bars(place, "price_bar_10s", 4, moment(DAY, 8), moment(DAY, 9), 5, 0.02, skip="false")
    place.sql("INSERT INTO price_volume SELECT 2, $1::timestamptz + n * interval '1 minute', n * 1.5 FROM generate_series(0, 50) AS n", moment(DAY, 9))

    place.sql("""INSERT INTO capital_instrument (epic, label, name, instrument_type, currency, decimals, opening_hours, first_seen_at,
                 last_seen_at) VALUES ('US100', 'us100', 'US Tech 100', 'INDICES', 'USD', 1, NULL, $1, $2)""", *seen)
    for day in (BEFORE, DAY):
        bars(place, "capital_bar_10s", 1, moment(day, 7), moment(day, 13), 20000, 1.8, skip="n BETWEEN 300 AND 320")
    place.sql("INSERT INTO capital_minute (instrument_id, ts, bid_open, bid_high, bid_low, bid_close, volume) "
              "SELECT 1, $1::timestamptz + n * interval '1 minute', 1, 1, 1, 1, n % 17 + 0.25 FROM generate_series(0, 300) AS n",
              moment(DAY, 7))
    place.sql("""INSERT INTO capital_feed_state (id, updated_at, started_at, version, environment, state, detail, figures)
                 VALUES (1, $1, $1, '0.1', 'demo', 'streaming', NULL, '{"instruments": [{"epic": "US100", "market": "TRADEABLE"}]}')""",
              NOW)

    for name in ("bars/us100/2026-03-09.csv.gz", "bars/us100/2026-03-10.csv.gz", "bars/us100/notes.txt",
                 "quotes/us100/2026-03-09.csv.gz", "quotes/us100/2026-03-10.csv.gz.part", "quotes/us100/2026-13-01.csv.gz"):
        path = os.path.join(place.folder, "var", "lib", "price_history", "capital", *name.split("/"))
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, "w", encoding="utf-8") as file:
            file.write(name)

    # A few of the made-up positions and signals, moved onto the turbos and the day drawn.
    Trades().put(place)
    place.sql("""UPDATE turbo_data_position p SET instrument_uic = 201 + (n % 2), execution_time_open = $1::timestamptz + n * interval '20 minutes',
                 execution_time_close = CASE WHEN n < 5 THEN $1::timestamptz + n * interval '20 minutes' + interval '90 seconds' END
                 FROM (SELECT position_id, row_number() OVER (ORDER BY position_id) AS n FROM turbo_data_position) m
                 WHERE p.position_id = m.position_id AND m.n <= 6""", moment(DAY, 8))
    place.sql("""UPDATE signal_journal j SET indice = CASE n % 4 WHEN 0 THEN 'n/a' WHEN 1 THEN 'dax' ELSE 'us100' END,
                 decided_at = $1::timestamptz + (12 - n) * interval '7 minutes'
                 FROM (SELECT signal_uuid, row_number() OVER (ORDER BY signal_uuid) AS n FROM signal_journal) m
                 WHERE j.signal_uuid = m.signal_uuid AND m.n <= 12""", moment(DAY, 8))

    for label, days in (("us100", (BEFORE, DAY)), ("empty", ())):
        folder = os.path.join(place.folder, "var", "lib", "price_history", "dukascopy", "bars", label)
        os.makedirs(folder, exist_ok=True)
        for day in days:
            lines = [",".join(COLUMNS)]
            for n in range(2200):
                if 500 <= n < 540:
                    continue
                at = moment(day, 8) + datetime.timedelta(seconds=10 * n)
                bid = round(21000 + (n % 97) * 0.731 - (n % 13) * 1.117 + n * 0.02, 3)
                row = {
                    "ts": at.strftime("%Y-%m-%dT%H:%M:%SZ"), "symbol": "USATECHIDXUSD", "description": "US Tech 100",
                    "asset_type": "Dukascopy", "role": "underlying", "indice": label,
                    "bid_open": bid, "bid_high": round(bid + 2.5, 3), "bid_low": round(bid - 1.25, 3), "bid_close": round(bid + 0.5, 3),
                    "ask_open": round(bid + 1.1, 3), "ask_high": round(bid + 3.6, 3), "ask_low": round(bid, 3), "ask_close": round(bid + 1.6, 3),
                    "updates": n % 6, "delayed_minutes": 0,
                }
                if n % 211 == 0:
                    row.update(ask_open="", ask_high="", ask_low="", ask_close="")
                lines.append(",".join(str(row.get(name, "")) for name in COLUMNS))
            with open(os.path.join(folder, f"{day.isoformat()}.csv.gz"), "wb") as file:
                file.write(gzip.compress(("\n".join(lines) + "\n").encode(), mtime=0))


PERIOD = f"from={BEFORE}&to={DAY}"
ASSETS = ("saxo/1", "saxo/2", "saxo/3", "saxo/4", "capital/US100", "dukascopy/us100")
NONE = ("saxo/99", "saxo/999", "saxo/x", "capital/NONE", "capital/a%20b", "dukascopy/empty", "dukascopy/none", "dukascopy/No", "bitmex/1")
OF_A_BAR = ("bid_open", "bid_high", "bid_low", "bid_close", "ask_open", "ask_high", "ask_low", "ask_close", "updates")


def kept(place, asset: str) -> list[list]:
    """The ten-second bars of an asset over the period, as they are in its table or its files: the moment, then OF_A_BAR."""
    provider, key = asset.split("/")
    if provider == "dukascopy":
        rows = []
        for day in (BEFORE, DAY):
            with gzip.open(os.path.join(place.folder, "var", "lib", "price_history", "dukascopy", "bars", key, f"{day}.csv.gz"), "rt", encoding="utf-8") as file:
                for row in csv.DictReader(file):
                    at = int(datetime.datetime.fromisoformat(row["ts"]).timestamp())
                    # One quoted at a single price has it for its ask too.
                    rows.append([at, *(float(row[name] or row[name.replace("ask", "bid")]) for name in OF_A_BAR[:-1]), int(row["updates"])])
        return rows
    table, instrument = ("price_bar_10s", int(key)) if provider == "saxo" else ("capital_bar_10s", 1)
    found = place.sql(f"SELECT extract(epoch FROM ts)::bigint AS t, {', '.join(OF_A_BAR)} FROM {table} WHERE instrument_id = $1 AND ts BETWEEN $2 AND $3 ORDER BY ts",
                      instrument, moment(BEFORE, 0), moment(DAY, 23))
    return [[row["t"], *(None if row[name] is None else float(row[name]) for name in OF_A_BAR[:-1]), row["updates"]] for row in found]


def together(rows: list[list], seconds: int) -> list[list]:
    """Those of each stretch of that many seconds as one bar: its first price, its highest, its lowest, its last, each of those known."""
    stretches = collections.defaultdict(list)
    for row in rows:
        stretches[row[0] // seconds * seconds].append(row[1:])
    first, last = (lambda known: known[0] if known else None), (lambda known: known[-1] if known else None)
    highest, lowest = (lambda known: max(known, default=None)), (lambda known: min(known, default=None))
    made = (first, highest, lowest, last, first, highest, lowest, last, sum)
    return [[at, *(does([value for value in values if value is not None]) for does, values in zip(made, zip(*some, strict=True), strict=True))] for at, some in sorted(stretches.items())]


def test_the_providers(bench):
    bench.get("/api/data/providers")
    bench.get("/api/data/providers/saxo")
    bench.get("/api/data/providers/dukascopy")
    bench.get("/api/data/providers/none", status=404)
    bench.get("/api/data/providers/saxo/config")
    bench.get("/api/data/providers/dukascopy/instruments")


def test_the_assets(bench):
    for query in ("", "?seen=30d", "?seen=7d", "?seen=today"):
        bench.get(f"/api/data/assets{query}")
    listed = {one["ref"]: one for one in bench.get("/api/data/assets?seen=all").json()["items"]}
    assert set(ASSETS) <= set(listed), set(listed)
    for asset in ASSETS:
        rows = kept(bench.place, asset)
        assert (listed[asset]["first_t"], listed[asset]["last_t"]) == (rows[0][0], rows[-1][0]), listed[asset]
    bench.get("/api/data/assets?seen=week", status=422)


def test_each_asset(bench):
    for asset in ASSETS:
        said = bench.get(f"/api/data/assets/{asset}").json()
        rows = kept(bench.place, asset)
        assert (said["asset"]["ref"], said["asset"]["last_bid"], said["asset"]["last_t"]) == (asset, rows[-1][4], rows[-1][0]), said["asset"]
        bench.get(f"/api/data/assets/{asset}?from={BEFORE}")
    for asset in NONE:
        bench.get(f"/api/data/assets/{asset}", status=404)


def test_the_bars(bench):
    for asset in ASSETS:
        rows = kept(bench.place, asset)
        for seconds in (10, 45, 60, 900):
            drawn = bench.get(f"/api/data/assets/{asset}/bars?{PERIOD}&interval={seconds}").json()
            assert drawn["columns"] == ["t", *OF_A_BAR] and drawn["interval"] == seconds and drawn["bars"] == together(rows, seconds), (asset, seconds)
            # From a moment on, the bar that holds it whole: what a position still open is drawn with.
            after = rows[len(rows) // 2][0] + 3
            since = bench.get(f"/api/data/assets/{asset}/bars?{PERIOD}&interval={seconds}&after={after}").json()
            assert since["bars"] == [bar for bar in drawn["bars"] if bar[0] + seconds > after], (asset, seconds)
            assert (since["from"], since["to"], since["through"]) == (drawn["from"], drawn["to"], drawn["through"]), (asset, seconds)
        assert bench.get(f"/api/data/assets/{asset}/bars?{PERIOD}&after={rows[-1][0] + 10}").json()["bars"] == []
        for query in (PERIOD, f"from={DAY}", ""):
            bench.get(f"/api/data/assets/{asset}/bars?{query}")
        assert bench.get(f"/api/data/assets/{asset}/bars?from=2020-01-01&to=2020-01-02").json()["bars"] == []
        for query in (f"from={DAY}&to={BEFORE}", f"{PERIOD}&interval=9", f"{PERIOD}&after=-1", "from=2024-01-01&to=2026-03-10"):
            bench.get(f"/api/data/assets/{asset}/bars?{query}", status=422)
    for asset in NONE:
        bench.get(f"/api/data/assets/{asset}/bars?{PERIOD}", status=404)
    bench.get("/api/data/assets/dukascopy/us100/bars?from=2026-01-01&to=2026-03-10", status=422)


INDICES = ("saxo/1", "capital/US100", "dukascopy/us100")
AFTER = int(moment(DAY, 9).timestamp())


@pytest.mark.parametrize("query, too_many", (
    ("", ("saxo/2", "saxo/3")), ("&ticks=1", (*INDICES, "saxo/2", "saxo/3")), ("&ticks=7", INDICES), ("&ticks=600", ("dukascopy/us100",)), ("&size=0.05", INDICES), ("&size=3", ()),
    ("&side=ask", ("saxo/2",)), ("&newest=true", ()), ("&ticks=2&newest=true", ("saxo/1", "dukascopy/us100")), (f"&after={AFTER}", ()),
    (f"&ticks=2&after={AFTER}", ("saxo/1", "dukascopy/us100")),
))
def test_the_range_bars(bench, query, too_many):
    """Each closed one is its range to the tick, they follow each other, and what each counted is what its prices were made of."""
    for asset in ASSETS:
        answer = bench.get(f"/api/data/assets/{asset}/range-bars?{PERIOD}{query}", status=422 if asset in too_many else 200).json()
        if asset in too_many:
            assert "range bars in this period: choose a larger range or a shorter period" in answer["detail"], answer
            continue
        named = ["t", "open", "high", "low", "close", "began", "ended", "complete", "after_pause", "index", "volume"]
        assert answer["columns"] == named, answer["columns"]
        bars = [dict(zip(named, bar, strict=True)) for bar in answer["bars"]]
        places, moments = [bar["t"] for bar in bars], [bar["began"] for bar in bars]
        nothing = (asset, query) in (("saxo/1", "&side=ask"), ("saxo/4", f"&ticks=2&after={AFTER}"))  # an index has no ask, and the fourth was quoted an hour
        assert bool(bars) is not nothing, (asset, query)
        assert places == sorted(set(places)) and moments == sorted(moments) and all(bar["began"] <= bar["ended"] for bar in bars), (asset, query)
        assert {round(bar["high"] - bar["low"], 4) for bar in bars if bar["complete"]} <= {round(answer["size"], 4)}, (asset, query)
        assert all(bar["high"] - bar["low"] <= answer["size"] + 1e-6 and bar["low"] <= min(bar["open"], bar["close"]) and max(bar["open"], bar["close"]) <= bar["high"] for bar in bars)
        if "after" not in query and "newest" not in query and not nothing:
            assert sum(bar["volume"] for bar in bars) == sum(row[-1] for row in kept(bench.place, asset)), (asset, query)


def test_the_range_bars_from_a_moment_on(bench):
    """What a page that follows the prices asks: the last of those of the whole period."""
    for asset, size in (("saxo/3", 0.05), ("capital/US100", 3), ("dukascopy/us100", 3)):
        whole = bench.get(f"/api/data/assets/{asset}/range-bars?{PERIOD}&size={size}").json()["bars"]
        since = bench.get(f"/api/data/assets/{asset}/range-bars?{PERIOD}&size={size}&after={AFTER}").json()["bars"]
        assert since and since == whole[-len(since):], asset


@pytest.mark.parametrize("query, why", (
    ("&size=0.0001", "smaller than one step of these prices"), ("&size=1&ticks=2", "as a size or as ticks, not both"), ("&side=mid", "must be one of bid, ask"),
    ("&size=0", "greater than 0"), ("&ticks=0", "greater than or equal to 1"),
))
def test_what_is_no_range(bench, query, why):
    for asset in ASSETS:
        said = bench.get(f"/api/data/assets/{asset}/range-bars?{PERIOD}{query}", status=422).text
        assert why in said, said
    bench.get("/api/data/assets/saxo/2/range-bars?from=2026-01-01&to=2026-03-10", status=422)


def test_the_index_under_a_turbo(bench):
    bars = bench.get(f"/api/data/assets/saxo/2/range-bars?{PERIOD}&ticks=7&under=1").json()
    index = {row[0]: row[4] for row in kept(bench.place, "saxo/1")}
    assert bars["under"]["ref"] == "saxo/1" and all(bar[9] == index[bar[6] - 10] for bar in bars["bars"] if bar[6] - 10 in index), bars["bars"][:3]
    bench.get(f"/api/data/assets/saxo/1/range-bars?{PERIOD}&under=999", status=404)
    bench.get(f"/api/data/assets/capital/US100/range-bars?{PERIOD}&under=999")  # only one of Saxo's has an index under it


def test_what_goes_beside_the_prices(bench):
    for asset in ASSETS:
        for query in (PERIOD, f"from={DAY}", "from=2026-01-01&to=2026-03-10", ""):
            bench.get(f"/api/data/assets/{asset}/context?{query}")
        bench.get(f"/api/data/assets/{asset}/statistics?from=2026-01-01&to=2026-03-10", status=422)
        assert bench.get(f"/api/data/assets/{asset}/statistics?from=2020-01-01").json()["days"] == []
        for query, days in ((PERIOD, (BEFORE, DAY)), (f"from={DAY}", (DAY,))):
            said = {one["day"]: one for one in bench.get(f"/api/data/assets/{asset}/statistics?{query}").json()["days"]}
            made = {str(day): one[0][1:] for day in days if (one := together([row for row in kept(bench.place, asset) if row[0] // 86400 == moment(day, 0).timestamp() // 86400], 86400))}
            assert {day: [one[name] for name in ("open", "high", "low", "close", "updates")] for day, one in said.items()} == {
                day: [*one[:4], one[-1]] for day, one in made.items()}, (asset, query)


def test_the_availability(bench):
    for query in (f"from={DAY}", "from=2026-03-01&to=2026-03-10", "from=2020-01-01", ""):
        bench.get(f"/api/data/providers/saxo/availability?{query}")
    items = bench.get(f"/api/data/providers/saxo/availability?{PERIOD}").json()["items"]
    for key in ("1", "2", "3", "4"):
        rows = kept(bench.place, f"saxo/{key}")
        assert (items[key]["bars"], items[key]["updates"]) == (len(rows), sum(row[-1] for row in rows)), items[key]
    assert (items["1"]["holes"], items["2"]["holes"], items["2"]["hole_seconds"]) == (0, 2, 2 * 310)  # the recorder's own hole is nobody's
    # The third falls silent at ten each day while others are quoted, and its quote stands still for a while before; the fourth is quoted an hour.
    assert items["3"]["stops"] == [moment(day, 10).isoformat() for day in (BEFORE, DAY)] and items["3"]["issues"] == ["stopped", "frozen"], items["3"]
    assert (items["3"]["frozen"], items["3"]["frozen_seconds"]) == (2, 2 * 610) and items["4"]["stops"] == [moment(DAY, 9).isoformat()], (items["3"], items["4"])


def test_the_volume(bench):
    minutes = {row["t"]: float(row["volume"]) for row in bench.place.sql("SELECT extract(epoch FROM ts)::bigint AS t, volume FROM capital_minute")}
    for seconds in (300, 3600):
        summed = collections.defaultdict(float)
        for at, volume in minutes.items():
            summed[at // seconds * seconds] += volume
        said = bench.get(f"/api/data/assets/capital/US100/volume?{PERIOD}&interval={seconds}").json()["volume"]
        assert said == [[at, volume] for at, volume in sorted(summed.items())], seconds
    bench.get(f"/api/data/assets/capital/US100/volume?{PERIOD}")
    assert bench.get("/api/data/assets/capital/US100/volume?from=2020-01-01").json()["volume"] == []
    for seconds in (30, 90):
        bench.get(f"/api/data/assets/capital/US100/volume?{PERIOD}&interval={seconds}", status=422)
    bench.get(f"/api/data/assets/saxo/1/volume?{PERIOD}", status=404)
    bench.get("/api/data/assets/saxo/1/live", status=404)
    bench.get("/api/data/assets/capital/a%20b/live", status=404)


OFFERED = "/api/data/providers/dukascopy/instruments"


def test_the_instruments_offered(bench):
    before = bench.get(OFFERED).json()
    for symbol, label, why in (
        ("USA500IDXUSD", "us500", None), ("USA500IDXUSD", "other", "already fetched"), ("USATECHIDXUSD", "us100", "already fetched"), ("NONE", "x", "not one of the Dukascopy instruments"),
        ("USA30IDXUSD", "Bad Label", "not one of the Dukascopy instruments"), ("USA30IDXUSD", "us100", "not one of the Dukascopy instruments"),
    ):
        answer = bench.post(OFFERED, {"symbol": symbol, "label": label}, status=422 if why else 201)
        assert not why or why in answer.json()["detail"], answer.text
    bench.post(OFFERED, {"symbol": 1}, status=422)
    assert [one["label"] for one in bench.get(OFFERED).json()["items"]] == ["us100", "us500"]
    for label, status in (("us500", 204), ("us100", 422), ("none", 404), ("No", 404)):
        bench.ask("DELETE", f"{OFFERED}/{label}", status=status)
    assert bench.get(OFFERED).json() == before
    # Taken from the list, its days would stay: here nothing was fetched, and those of the history are all there.
    assert [name for name in bench.files("/app/var/lib/price_history") if "dukascopy" in name] == [
        *(f"dukascopy/bars/us100/{day}.csv.gz" for day in (BEFORE, DAY)), "dukascopy/instruments.json"]


def test_the_downloads_that_are_refused(bench):
    bench.get(f"/api/data/providers/dukascopy/coverage?{PERIOD}")
    bench.get(f"/api/data/providers/dukascopy/coverage?{PERIOD}&label=us100")
    bench.get("/api/data/providers/dukascopy/coverage?label=none", status=422)
    bench.get("/api/data/providers/dukascopy/coverage")
    for body in ({}, {"from": "2026-03-10"}, {"from": "2026-03-10", "to": "2026-03-09"}, {"from": "2026-03-09", "to": "2026-03-10", "label": "none"},
                 {"from": "x", "to": "2026-03-10"}, {"from": "2030-01-01", "to": "2030-01-02"}):
        bench.post("/api/data/providers/dukascopy/fetch", body, status=422)
    bench.post("/api/data/providers/dukascopy/fetch/stop", status=409)
    for body in ({}, {"enabled": "perhaps"}, {"enabled": False, "days": 0}, {"enabled": False, "retain_days": -1}, {"enabled": False, "retain_days": 3}):
        bench.ask("PUT", "/api/data/providers/dukascopy/keep", json=body, status=422)
    bench.ask("PUT", "/api/data/providers/dukascopy/keep", json={"enabled": False, "days": 30, "retain_days": 0}, status=200)


def test_a_download_asked_and_stopped(bench):
    """Nothing answers the downloader here: it is stopped as it tries again."""
    fetch = "/api/data/providers/dukascopy/fetch"
    bench.post(fetch, {"from": "2026-02-02", "to": "2026-02-03"}, status=202)
    bench.post(fetch, {"from": "2026-02-02", "to": "2026-02-03"}, status=409)
    bench.post(f"{fetch}/stop")
    until(lambda: bench.get("/api/data/providers/dukascopy").json()["fetch"]["state"] != "running")
    said = bench.get("/api/data/providers/dukascopy").json()["fetch"]
    assert [said[key] for key in ("state", "from", "to", "label", "automatic")] == ["stopped", "2026-02-02", "2026-02-03", "us100", False], said


def test_the_feed_page(bench):
    bench.get("/api/data/providers/capital")
    bench.get("/api/data/providers/capital/config")


def saved(bench, provider: str, section: dict, *, status: int = 200, revision: str = ""):
    """A provider's own section of config.json, saved from its page."""
    path = f"/api/data/providers/{provider}/config"
    return bench.ask("PUT", path, json={"section": section, "revision": revision or bench.get(path).json()["revision"]}, status=status)


def test_the_recorder_saved(bench):
    before = bench.get("/api/data/providers/saxo/config").json()["revision"]
    one = {"label": "a", "uic": 1, "asset_type": "StockIndex"}
    for section, why in (
        ({"enabled": True, "instruments": [one, one]}, "Two instruments are labelled 'a'"), ({"instruments": [one, {**one, "label": "b"}]}, "UIC 1 as StockIndex is listed twice"),
        ({"enabled": "yes"}, "price_recorder.enabled' must be true or false"), ({"enabled": True, "max_instruments": -1}, "price_recorder.max_instruments' must be a whole number"),
    ):
        said = saved(bench, "saxo", section, status=422).json()["detail"]
        assert why in said, said
    section = {"enabled": True, "record_volume": True, "instruments": [one]}
    bench.queues.taken("telegram_channel")
    saved(bench, "saxo", section)
    assert "configuration saved" in bench.said()[0]
    saved(bench, "saxo", {}, status=409, revision=before)
    assert bench.get("/api/data/providers/saxo/config").json()["section"] == bench.files("/app/etc")["config-0.json"]["trade"]["config"]["price_recorder"] == section


def test_the_feed_saved(bench):
    one = {"epic": "US100", "label": "us100"}
    for section, why in (
        ({"enabled": True, "instruments": [one, one]}, "US100 is listed twice"), ({"instruments": [one, {**one, "epic": "DE40"}]}, "Two instruments are labelled 'us100'"),
        ({"enabled": "yes"}, "capital_feed.enabled' must be true or false"), ({"environment": "real"}, "must be one of demo, live"),
        ({"instruments": []}, "a list of at least one instr"), ({"alert_after_seconds": 3}, "capital_feed.alert_after_seconds' must be a whole number"),
    ):
        said = saved(bench, "capital", section, status=422).json()["detail"]
        assert why in said, said
    saved(bench, "capital", {"enabled": True, "instruments": [one]})
    page = bench.get("/api/data/providers/capital").json()
    assert page["settings"]["instruments"] == [one] and page["restart_required"], page
    # Its days and its quotes, by the files that are named as one.
    assert [(one["days"], one["first_day"], one["last_day"]) for one in page["day_files"]] == [(2, str(BEFORE), str(DAY))], page["day_files"]
    assert [(one["days"], one["writing"]) for one in page["quote_files"]] == [(2, str(DAY))], page["quote_files"]


def test_what_is_drawn_is_not_empty(bench):
    drawn = bench.get(f"/api/data/assets/saxo/2/context?{PERIOD}").json()
    assert drawn["trades"] and drawn["signals"] and drawn["gaps"] and drawn["volume"]
    assert bench.get(f"/api/data/assets/capital/US100/context?{PERIOD}").json()["trades"]
    assert bench.get(f"/api/data/providers/saxo/availability?{PERIOD}").json()["items"]
    assert bench.get(f"/api/data/assets/saxo/2/range-bars?{PERIOD}&under=1&ticks=5").json()["bars"]


def test_the_live_stream(bench):
    def publish(body: bytes) -> None:
        with bench.queues._channel() as channel:
            channel.exchange_declare("wata.prices", exchange_type="topic", durable=False)
            channel.basic_publish("wata.prices", "capital.quote.US100", body, pika.BasicProperties())

    def events(lines):
        kind = None
        for line in lines:
            if line.startswith("event: "):
                kind = line[7:]
            elif line.startswith("data: "):
                yield kind, json.loads(line[6:])

    sent = [
        {"type": "quote", "ref": "capital/US100", "t": 1, "bid": 20000.5, "ask": 20002.0, "note": "é"},
        {"type": "quote", "ref": "capital/DE40", "t": 2, "bid": 1.0},
        {"type": "other", "ref": "capital/US100"},
        {"type": "bar", "ref": "capital/US100", "t": 3, "bar": [10, 1.0, 2.0, None]},
        {"type": "state", "ref": "capital/US100", "market": "CLOSED"},
    ]
    with bench.browser.stream("GET", "/api/data/assets/capital/US100/live") as answer:
        assert (answer.status_code, answer.headers["content-type"], answer.headers["x-accel-buffering"]) == (200, "text/event-stream; charset=utf-8", "no")
        lines = answer.iter_lines()
        assert next(lines) == "retry: 2000"
        stream = events(lines)
        kind, snapshot = next(stream)
        assert (kind, snapshot["live"], snapshot["quote"]) == ("snapshot", False, None) and snapshot["server_ms"] > 0, snapshot
        kind, live = next(stream)  # once the queue is read
        assert (kind, live["live"], live["ref"]) == ("live", True, "capital/US100"), live
        publish(b"not json")
        for message in sent:
            publish(json.dumps(message).encode())
        got = [next(stream) for _ in range(3)]
    assert all(said.pop("sx") > 0 for _, said in got)  # when the console sent it
    assert got == [("quote", sent[0]), ("bar", sent[3]), ("state", sent[4])]  # its own alone, as they came
