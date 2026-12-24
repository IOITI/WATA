"""
The Data pages: the providers of the prices, their assets and what is drawn of them, over made-up rows and files.

No download is ever started here: the Python's console would start the real downloader.
"""

import datetime
import gzip
import json
import os

import pika

from conformance.admin.trades import Trades
from conformance.admin.world import NOW
from conformance.harness import until
from src.price_recorder.export import COLUMNS

SETTINGS = {"trade.config.capital_feed": {"enabled": True}}



def environment(side) -> dict:
    """Nobody answers a download: the Go's is built so, and the Python's asks by this way."""
    return {"HTTPS_PROXY": "http://127.0.0.1:9"}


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
            # No time in the header: the two sides' files are compared byte for byte.
            with open(os.path.join(folder, f"{day.isoformat()}.csv.gz"), "wb") as file:
                file.write(gzip.compress(("\n".join(lines) + "\n").encode(), mtime=0))


PERIOD = f"from={BEFORE}&to={DAY}"
ASSETS = ("saxo/1", "saxo/2", "saxo/3", "saxo/4", "capital/US100", "dukascopy/us100")
NONE = ("saxo/99", "saxo/999", "saxo/x", "capital/NONE", "capital/a%20b", "dukascopy/empty", "dukascopy/none", "dukascopy/No", "bitmex/1")


def test_the_providers(bench):
    bench.get("/api/data/providers", near=("detail",))
    bench.get("/api/data/providers/saxo", near=("detail", "seconds"))
    bench.get("/api/data/providers/dukascopy")
    bench.get("/api/data/providers/none", status=404)
    bench.get("/api/data/providers/saxo/config", own=("revision",))
    bench.get("/api/data/providers/dukascopy/instruments")


def test_the_assets(bench):
    for query in ("", "?seen=30d", "?seen=7d", "?seen=today", "?seen=all"):
        bench.get(f"/api/data/assets{query}")
    bench.get("/api/data/assets?seen=week", status=422)


def test_each_asset(bench):
    for asset in ASSETS:
        bench.get(f"/api/data/assets/{asset}")
        bench.get(f"/api/data/assets/{asset}?from={BEFORE}")
    for asset in NONE:
        bench.get(f"/api/data/assets/{asset}", status=404)


def test_the_bars(bench):
    for asset in ASSETS:
        for query in (PERIOD, f"{PERIOD}&interval=60", f"{PERIOD}&interval=45", f"{PERIOD}&interval=900", f"from={DAY}",
                      "from=2020-01-01&to=2020-01-02", ""):
            bench.get(f"/api/data/assets/{asset}/bars?{query}", status=None)
        bench.get(f"/api/data/assets/{asset}/bars?from={DAY}&to={BEFORE}", status=422)
        bench.get(f"/api/data/assets/{asset}/bars?{PERIOD}&interval=9", status=422)
        bench.get(f"/api/data/assets/{asset}/bars?from=2024-01-01&to=2026-03-10", status=422)
    for asset in NONE:
        bench.get(f"/api/data/assets/{asset}/bars?{PERIOD}", status=404)
    bench.get(f"/api/data/assets/dukascopy/us100/bars?from=2026-01-01&to=2026-03-10", status=422)


def test_the_range_bars(bench):
    for asset in ASSETS:
        for query in ("", "&ticks=1", "&ticks=7", "&ticks=600", "&size=0.05", "&size=3", "&side=ask", "&newest=true", "&ticks=2&newest=true",
                      f"&after={int(moment(DAY, 9).timestamp())}", f"&ticks=2&after={int(moment(DAY, 9).timestamp())}", "&under=1",
                      "&size=0.0001", "&size=1&ticks=2", "&side=mid", "&size=0", "&ticks=0", "&under=999"):
            bench.get(f"/api/data/assets/{asset}/range-bars?{PERIOD}{query}", status=None)
    bench.get(f"/api/data/assets/saxo/2/range-bars?from=2026-01-01&to=2026-03-10", status=422)


def test_what_goes_beside_the_prices(bench):
    for asset in ASSETS:
        for query in (PERIOD, f"from={DAY}", "from=2026-01-01&to=2026-03-10", ""):
            bench.get(f"/api/data/assets/{asset}/context?{query}", status=None, near=("seconds",))
        for query in (PERIOD, f"from={DAY}", "from=2020-01-01", "from=2026-01-01&to=2026-03-10"):
            bench.get(f"/api/data/assets/{asset}/statistics?{query}", status=None)


def test_the_availability(bench):
    for query in (PERIOD, f"from={DAY}", "from=2026-03-01&to=2026-03-10", "from=2020-01-01", ""):
        bench.get(f"/api/data/providers/saxo/availability?{query}", near=("seconds",))


def test_the_volume(bench):
    for query in (PERIOD, f"{PERIOD}&interval=300", f"{PERIOD}&interval=3600", f"{PERIOD}&interval=30", f"{PERIOD}&interval=90", "from=2020-01-01"):
        bench.get(f"/api/data/assets/capital/US100/volume?{query}", status=None)
    bench.get(f"/api/data/assets/saxo/1/volume?{PERIOD}", status=404)
    bench.get("/api/data/assets/saxo/1/live", status=404)
    bench.get("/api/data/assets/capital/a%20b/live", status=404)


def test_the_instruments_offered(bench):
    for symbol, label in (("USA500IDXUSD", "us500"), ("USA500IDXUSD", "other"), ("USATECHIDXUSD", "us100"), ("NONE", "x"), ("USA30IDXUSD", "Bad Label"), ("USA30IDXUSD", "us100")):
        bench.ask("POST", "/api/data/providers/dukascopy/instruments", json={"symbol": symbol, "label": label})
    bench.ask("POST", "/api/data/providers/dukascopy/instruments", json={"symbol": 1})
    bench.get("/api/data/providers/dukascopy/instruments")
    for label in ("us500", "us100", "none", "No"):
        # A removal answers nothing under the type of JSON, which the bench would read as an answer.
        path = f"/api/data/providers/dukascopy/instruments/{label}"
        python, go = (side.browser.delete(path) for side in bench.sides)
        assert (python.status_code, python.headers.get("content-type")) == (go.status_code, go.headers.get("content-type")), path
        if python.content:
            assert python.json() == go.json(), path
    bench.same_files("/app/var/lib/price_history")


def test_the_downloads_that_are_refused(bench):
    bench.get(f"/api/data/providers/dukascopy/coverage?{PERIOD}")
    bench.get(f"/api/data/providers/dukascopy/coverage?{PERIOD}&label=us100")
    bench.get("/api/data/providers/dukascopy/coverage?label=none", status=None)
    bench.get("/api/data/providers/dukascopy/coverage", status=None)
    for body in ({}, {"from": "2026-03-10"}, {"from": "2026-03-10", "to": "2026-03-09"}, {"from": "2026-03-09", "to": "2026-03-10", "label": "none"},
                 {"from": "x", "to": "2026-03-10"}, {"from": "2030-01-01", "to": "2030-01-02"}):
        bench.ask("POST", "/api/data/providers/dukascopy/fetch", json=body)
    bench.ask("POST", "/api/data/providers/dukascopy/fetch/stop")
    for body in ({}, {"enabled": "perhaps"}, {"enabled": False, "days": 0}, {"enabled": False, "retain_days": -1}, {"enabled": False, "retain_days": 3}):
        bench.ask("PUT", "/api/data/providers/dukascopy/keep", json=body)
    bench.ask("PUT", "/api/data/providers/dukascopy/keep", json={"enabled": False, "days": 30, "retain_days": 0})


def test_a_download_asked_and_stopped(bench):
    """Nothing answers the downloader here: it is stopped as it tries again."""
    fetch = "/api/data/providers/dukascopy/fetch"
    bench.ask("POST", fetch, json={"from": "2026-02-02", "to": "2026-02-03"}, status=202, near=("started_at", "pid"), own=("lines",))
    bench.ask("POST", fetch, json={"from": "2026-02-02", "to": "2026-02-03"}, status=409)
    bench.ask("POST", f"{fetch}/stop", status=200, near=("started_at",), own=("lines",))
    for side in bench.sides:
        until(lambda: side.ask("GET", "/api/data/providers/dukascopy").json()["fetch"]["state"] != "running")
    bench.get("/api/data/providers/dukascopy", near=("seconds",), own=("lines",))


def test_the_feed_page(bench):
    bench.get("/api/data/providers/capital", near=("detail", "seconds"))
    bench.get("/api/data/providers/capital/config", own=("revision",))


def test_the_recorder_saved(bench):
    # Each side's file is its own, and so its revision.
    def revision(side) -> str:
        answer = side.browser.get("/api/data/providers/saxo/config")
        assert answer.status_code == 200, f"{side.name} {answer.status_code} {answer.text!r} {side.service.output()[-1500:]}"
        return answer.json()["revision"]

    before = {side.name: revision(side) for side in bench.sides}
    one = {"label": "a", "uic": 1, "asset_type": "StockIndex"}
    for section in ({"enabled": True, "instruments": [one, one]}, {"instruments": [one, {**one, "label": "b"}]}, {"enabled": "yes"},
                    {"enabled": True, "max_instruments": -1}, {"enabled": True, "record_volume": True, "instruments": [one]}):
        bench.ask("PUT", "/api/data/providers/saxo/config", own=("backup", "revision"),
                  each=lambda side, section=section: {"json": {"section": section, "revision": revision(side)}})
    bench.ask("PUT", "/api/data/providers/saxo/config", status=409, each=lambda side: {"json": {"section": {}, "revision": before[side.name]}})
    bench.get("/api/data/providers/saxo/config", own=("revision",))


def test_the_feed_saved(bench):
    def revision(side) -> str:
        return side.browser.get("/api/data/providers/capital/config").json()["revision"]

    one = {"epic": "US100", "label": "us100"}
    for section in ({"enabled": True, "instruments": [one, one]}, {"instruments": [one, {**one, "epic": "DE40"}]}, {"enabled": "yes"},
                    {"environment": "real"}, {"instruments": []}, {"alert_after_seconds": 3}, {"enabled": True, "instruments": [one]}):
        bench.ask("PUT", "/api/data/providers/capital/config", own=("backup", "revision"),
                  each=lambda side, section=section: {"json": {"section": section, "revision": revision(side)}})
    bench.get("/api/data/providers/capital", near=("detail", "seconds"))


def test_what_is_drawn_is_not_empty(bench):
    drawn = bench.get(f"/api/data/assets/saxo/2/context?{PERIOD}", near=("seconds",)).json()
    assert drawn["trades"] and drawn["signals"] and drawn["gaps"] and drawn["volume"]
    assert bench.get(f"/api/data/assets/capital/US100/context?{PERIOD}", near=("seconds",)).json()["trades"]
    assert bench.get(f"/api/data/providers/saxo/availability?{PERIOD}", near=("seconds",)).json()["items"]
    assert bench.get(f"/api/data/assets/saxo/2/range-bars?{PERIOD}&under=1&ticks=5").json()["bars"]


def test_the_live_stream(bench):
    def publish(side, body: bytes) -> None:
        with side.queues._channel() as channel:
            channel.exchange_declare("wata.prices", exchange_type="topic", durable=False)
            channel.basic_publish("wata.prices", "capital.quote.US100", body, pika.BasicProperties())

    def events(lines):
        kind = None
        for line in lines:
            if line.startswith("event: "):
                kind = line[7:]
            elif line.startswith("data: "):
                said = json.loads(line[6:])
                said.pop("sx", None)
                said.pop("server_ms", None)
                yield kind, list(said.items())

    sent = [
        {"type": "quote", "ref": "capital/US100", "t": 1, "bid": 20000.5, "ask": 20002.0, "note": "é"},
        {"type": "quote", "ref": "capital/DE40", "t": 2, "bid": 1.0},
        {"type": "other", "ref": "capital/US100"},
        {"type": "bar", "ref": "capital/US100", "t": 3, "bar": [10, 1.0, 2.0, None]},
        {"type": "state", "ref": "capital/US100", "market": "CLOSED"},
    ]
    seen, heads = [], []
    for side in bench.sides:
        with side.browser.stream("GET", "/api/data/assets/capital/US100/live") as answer:
            heads.append((answer.status_code, answer.headers["content-type"], answer.headers.get("x-accel-buffering")))
            lines = answer.iter_lines()
            assert next(lines) == "retry: 2000"
            stream = events(lines)
            got = [next(stream), next(stream)]  # the snapshot, then "live" once the queue is read
            publish(side, b"not json")
            for message in sent:
                publish(side, json.dumps(message).encode())
            got += [next(stream) for _ in range(3)]
        seen.append(got)
    assert heads[0] == heads[1], heads
    assert seen[0] == seen[1], seen
