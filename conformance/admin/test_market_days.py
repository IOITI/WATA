"""
The Market days pages, over an index made up on the weekdays before now: the feed's bars, a longer Dukascopy history
behind them, a lock box and what each side keeps of the sessions. Backtests are off: test_backtests.py reads the same pages
over its runs.
"""

import contextlib
import datetime
import gzip
import json
import math
import os
import time

from conformance.admin.test_endpoint import call, tokens  # noqa: F401 (the fixture)
from conformance.admin.world import NOW
from src.price_recorder.export import COLUMNS

SETTINGS = {"trade.config.capital_feed": {"enabled": True}, "admin.backtests_enabled": False, "admin.mcp_enabled": True}


def weekdays(count: int, before: datetime.date) -> list[datetime.date]:
    found, day = [], before
    while len(found) < count:
        day -= datetime.timedelta(days=1)
        if day.weekday() < 5:
            found.append(day)
    return sorted(found)


CAPITAL_DAYS = weekdays(22, NOW.date())
HISTORY_DAYS = weekdays(16, CAPITAL_DAYS[1])
LOCKED = CAPITAL_DAYS[-3]


def shape(i: int) -> tuple[float, float, float]:
    """The swing, the trend and the gap of the i-th day: ranges, trends and quiet days by turns."""
    return (0.0015 + 0.0011 * ((i * 7) % 5), 0.004 * ((i * 3) % 5 - 2), 0.0012 * ((i * 5) % 7 - 3))


def made(place) -> None:
    place.sql("CREATE TABLE IF NOT EXISTS capital_bar_10s_all PARTITION OF capital_bar_10s DEFAULT")
    place.sql("""INSERT INTO capital_instrument (epic, label, name, instrument_type, currency, decimals, opening_hours, first_seen_at,
                 last_seen_at) VALUES ('US100', 'us100', 'US Tech 100', 'INDICES', 'USD', 1, NULL, $1, $1)""", NOW)
    for i, day in enumerate(CAPITAL_DAYS):
        swing, trend, gap = shape(i)
        start = datetime.datetime(day.year, day.month, day.day, 8, tzinfo=datetime.timezone.utc)
        # One day has a hole that leaves its windows thin, one stops early.
        length = 1500 if i == 6 else 5040
        skip = "n BETWEEN 2200 AND 3600" if i == 9 else "n BETWEEN 300 AND 320"
        place.sql(f"""
            INSERT INTO capital_bar_10s (ts, instrument_id, bid_open, bid_high, bid_low, bid_close, ask_open, ask_high, ask_low, ask_close, updates)
            SELECT $1::timestamptz + n * interval '10 seconds', 1, round(b::numeric, 2), round((b + 2 + (n % 3))::numeric, 2),
                   round((b - 2 - (n % 5))::numeric, 2), round((b + 1)::numeric, 2), round((b + 1.8)::numeric, 2),
                   round((b + 3.8 + (n % 3))::numeric, 2), round((b - 0.2 - (n % 5))::numeric, 2), round((b + 2.8)::numeric, 2), n % 4
            FROM (SELECT n, 20000 * (1 + {gap} + {swing} * sin(n / {90 + 13 * (i % 4)}.0) + {trend} * n / 5040.0
                                     + 0.0004 * sin(n / 7.0)) AS b FROM generate_series(0, {length - 1}) AS n) made
            WHERE NOT ({skip})
            """, start)

    folder = os.path.join(place.folder, "var", "lib", "price_history", "dukascopy", "bars", "us100")
    os.makedirs(folder, exist_ok=True)
    for i, day in enumerate(HISTORY_DAYS):
        swing, trend, gap = shape(i + 3)
        lines = [",".join(COLUMNS)]
        for n in range(0, 5040, 3):
            at = datetime.datetime(day.year, day.month, day.day, 8, tzinfo=datetime.timezone.utc) + datetime.timedelta(seconds=10 * n)
            bid = round(19900 * (1 + gap + swing * math.sin(n / 110) + trend * n / 5040), 3)
            row = {
                "ts": at.strftime("%Y-%m-%dT%H:%M:%SZ"), "symbol": "USATECHIDXUSD", "description": "US Tech 100",
                "asset_type": "Dukascopy", "role": "underlying", "indice": "us100",
                "bid_open": bid, "bid_high": round(bid + 2.5, 3), "bid_low": round(bid - 1.25, 3), "bid_close": round(bid + 0.5, 3),
                "ask_open": round(bid + 1.1, 3), "ask_high": round(bid + 3.6, 3), "ask_low": round(bid, 3), "ask_close": round(bid + 1.6, 3),
                "updates": n % 6, "delayed_minutes": 0,
            }
            lines.append(",".join(str(row.get(name, "")) for name in COLUMNS))
        with open(os.path.join(folder, f"{day.isoformat()}.csv.gz"), "wb") as file:
            file.write(gzip.compress(("\n".join(lines) + "\n").encode(), mtime=0))

    research = os.path.join(place.folder, "var", "lib", "backtests", "_research")
    os.makedirs(research, exist_ok=True)
    with open(os.path.join(research, "lockbox.json"), "w", encoding="utf-8") as file:
        json.dump({"from": LOCKED.isoformat(), "to": LOCKED.isoformat(), "set_at": "2026-01-01T00:00:00Z", "set_by": "operator"}, file)


ROOT = "/api/market-days"
FILES = "/app/var/lib/backtests/market_days"


def kept_whole(side) -> bool:
    folder, kept = side.place.folder + FILES.removeprefix("/app") + "/features", set()
    for name in os.listdir(folder) if os.path.isdir(folder) else ():
        if name.endswith(".json"):
            with open(os.path.join(folder, name), encoding="utf-8") as file:
                found = json.load(file)["sessions"]
            kept |= set(found) if isinstance(found, dict) else {day.isoformat() for day in HISTORY_DAYS + CAPITAL_DAYS}
    return kept >= {day.isoformat() for day in HISTORY_DAYS + CAPITAL_DAYS}


def computed(bench) -> None:
    """
    Both have computed every session there is to compute: each does so behind its pages, a few at a time. No page is read before
    their files say so: the session under way is kept a minute as it was first read, measured against the last one computed then.
    """
    until = time.monotonic() + 90
    for side in bench.sides:
        while not kept_whole(side):
            assert time.monotonic() < until, f"{side.name}: {side.service.output()[-3000:]}"
            time.sleep(0.2)
        while True:
            answer = side.browser.get(ROOT)
            assert answer.status_code == 200, f"{side.name}: {answer.status_code} {answer.text[:500]}\n{side.service.output()[-3000:]}"
            assets = answer.json()["assets"]
            if all(a["pending"] == 0 and a["sessions"] > 0 for a in assets):
                break
            assert time.monotonic() < until, f"{side.name}: {assets}"
            time.sleep(0.5)


def test_the_pages(bench):
    computed(bench)
    kept = bench.same_files(FILES)
    assert len(kept) == 2, kept
    overview = bench.get(ROOT).json()
    assert overview["sessions"] and overview["lockbox"] is None or overview["lockbox"]
    assets = [a["ref"] for a in overview["assets"]]
    windows = [w["name"] for w in overview["windows"]]
    for by in overview["views"]:
        bench.get(f"{ROOT}?by={by}")
    for window in windows:
        bench.get(f"{ROOT}?window={window}&by=gap")
        bench.get(f"{ROOT}/today")
        bench.get(f"{ROOT}/calibration?window={window}")
    for asset in assets:
        bench.get(f"{ROOT}?asset={asset}&by=before")
        bench.get(f"{ROOT}/today?asset={asset}")
        bench.get(f"{ROOT}/calibration?asset={asset}")
    for query in (
        f"from={CAPITAL_DAYS[3]}&to={CAPITAL_DAYS[12]}", f"from={CAPITAL_DAYS[5]}", "from=2020-01-01&to=2020-01-31",
        "shapes=trend&shapes=range", "sizes=quiet&sizes=expansion&by=size", "releases=with&by=release",
        "releases=without&by=release_kind", "kinds=PPI&kinds=FOMC&by=release_kind", "real=false",
        "configurations=0123456789ab",
    ):
        bench.get(f"{ROOT}?{query}")
    days = [s["day"] for s in overview["sessions"]]
    for day in (days[0], days[1], days[len(days) // 2], CAPITAL_DAYS[6].isoformat(), CAPITAL_DAYS[9].isoformat(),
                LOCKED.isoformat(), days[-1]):
        bench.ask("GET", f"{ROOT}/days/{day}")
        bench.ask("GET", f"{ROOT}/days/{day}?every=true&asset={assets[-1]}&real=false")
        for window in windows:
            bench.ask("GET", f"{ROOT}/days/{day}/alike?window={window}")
        bench.ask("GET", f"{ROOT}/days/{day}/alike?asset={assets[-1]}")
    bench.get(f"{ROOT}/notes")


def test_what_claude_reads_of_them(bench):
    """The same sessions through the two tools of the MCP endpoint. Its lock box is not known here: the journal goes with the backtests."""
    computed(bench)
    overview = bench.get(ROOT).json()
    days = [CAPITAL_DAYS[0], CAPITAL_DAYS[6], CAPITAL_DAYS[9], CAPITAL_DAYS[14], LOCKED, CAPITAL_DAYS[-1]]
    days = [day.isoformat() for day in days] + [HISTORY_DAYS[2].isoformat()]
    windows, assets = [w["name"] for w in overview["windows"]], [a["ref"] for a in overview["assets"]]
    period = {"start_day": CAPITAL_DAYS[3].isoformat(), "end_day": CAPITAL_DAYS[12].isoformat()}
    for more in ({}, period, {"releases": "with"}, {"releases": "without", "kinds": ["PPI", "FOMC"]}, {"real": False},
                 {"releases": "some"}, {"kinds": ["ABC"]}, {"asset": "saxo/1"}, {"start_day": "2020-01-01", "end_day": "2020-01-31"}):
        call(bench, "market_days", more)
    for by in (*overview["views"], "day"):
        call(bench, "market_days", {"part": "table", "by": by})
    for asset in (*assets, "capital/NONE"):
        call(bench, "market_days", {"asset": asset})
        call(bench, "market_days", {"part": "today", "asset": asset})
        call(bench, "day_map", {"part": "kind", "asset": asset})
    for window in (*windows, "none_such"):
        call(bench, "market_days", {"window": window, **period})
        call(bench, "market_days", {"part": "table", "by": "gap", "window": window})
        call(bench, "market_days", {"part": "session", "day": days[3], "window": window})
        call(bench, "day_map", {"day": days[3], "window": window})
        call(bench, "day_map", {"part": "similar", "day": days[3], "window": window})
        call(bench, "day_map", {"part": "kind", "window": window, **period})
    for day in (*days, "2020-01-06"):
        call(bench, "market_days", {"part": "session", "day": day})
        call(bench, "market_days", {"part": "session", "day": day, "asset": assets[-1]})
        call(bench, "day_map", {"day": day})
        call(bench, "day_map", {"part": "similar", "day": day})
    for kind in ({"shape": "trend"}, {"shape": "range", "size": "quiet"}, {"gap": "up"}, {"before": "trend"}, {"shape": "square"}):
        call(bench, "day_map", {"part": "kind", **kind})
    for part in ("session", "nothing"):
        call(bench, "market_days", {"part": part}, refused=True)
    for part in ("day", "similar", "nothing"):
        call(bench, "day_map", {"part": part}, refused=True)


def test_what_is_refused(bench):
    computed(bench)
    for query, status in (
        ("by=day", 422), ("releases=some", 422), ("window=A", 422), ("asset=saxo", 422), ("asset=saxo/1", 404),
        ("from=2026-02-02&to=2026-01-01", 422), ("from=yesterday", 422), ("shapes=A", 422), ("kinds=fomc", 422),
        ("kinds=ABC", 422), ("configurations=abc", 422), ("real=perhaps", 422), ("window=none_such", 200),
    ):
        bench.get(f"{ROOT}?{query}", status=status)
    bench.get(f"{ROOT}/days/2020-01-06", status=404)
    bench.get(f"{ROOT}/days/2020-01-06/alike", status=404)
    bench.get(f"{ROOT}/days/{CAPITAL_DAYS[4] + datetime.timedelta(days=7 - CAPITAL_DAYS[4].weekday() + 5)}", status=404)
    bench.get(f"{ROOT}/days/nope", status=422)
    bench.get(f"{ROOT}/today?asset=dukascopy/none", status=404)
    bench.get(f"{ROOT}/calibration?asset=capital/NONE", status=404)
    bench.get(f"{ROOT}/notes?limit=0", status=422)
    bench.get(f"{ROOT}/notes?offset=-1", status=422)
    bench.get(f"{ROOT}/notes?cause=A", status=422)
    for query in ("cause=a%20b", "cause=luck", "cause=release&to=2026-01-01"):
        bench.get(f"{ROOT}/notes?{query}", status=(200, 422))
    bench.ask("POST", f"{ROOT}/notes", json={}, status=405)
    for query in ("window=Day%20One", "asset=../etc", "configurations=nobody", "real=perhaps"):
        bench.get(f"{ROOT}/days/{HISTORY_DAYS[2]}/alike?{query}", status=422)
    bench.get(f"{ROOT}/today?asset=../etc", status=422)


def test_a_settings_file_that_cannot_be_read(bench):
    """Said to every page that reads it, and left as it is."""
    computed(bench)
    kept = []
    for side in bench.sides:
        path = os.path.join(side.place.folder, FILES.removeprefix("/app/"), "settings.json")
        with open(path, "rb") if os.path.exists(path) else contextlib.nullcontext() as found:
            kept.append((path, found.read() if found else None))
        with open(path, "w", encoding="utf-8") as written:
            written.write("{ not json")
    try:
        for path in ("", "/settings", "/calibration", f"/days/{HISTORY_DAYS[2]}", f"/days/{HISTORY_DAYS[2]}/alike", "/today"):
            bench.get(f"{ROOT}{path}", status=503)
    finally:
        for path, content in kept:
            if content is None:
                os.remove(path)
            else:
                with open(path, "wb") as written:
                    written.write(content)


def test_settings_and_recompute(bench):
    computed(bench)
    before = bench.get(f"{ROOT}/settings").json()
    for body in (
        [], "no", {"revision": 1}, {"revision": 0, "minimum_days": 1}, {"revision": 0, "minimum_days": True},
        {"revision": 0, "minimum_days": 5.5}, {"revision": 0, "min_coverage": 0.4}, {"revision": 0, "min_coverage": "1"},
        {"revision": 0, "thresholds": {"nothing": 1}}, {"revision": 0, "thresholds": []}, {"revision": 0, "windows": []},
        {"revision": 0, "windows": [{"name": "A"}]},
    ):
        bench.ask("PUT", f"{ROOT}/settings", json=body)
    windows = [{**w, "label": w["label"] + " é"} for w in before["windows"]]
    windows.append({"name": "early", "label": "Early", "start": "09:30", "end": "11:00", "timezone": "America/New_York"})
    revision = bench.get(f"{ROOT}/settings").json()["revision"]
    body = {"revision": revision, "windows": windows, "thresholds": {"trend_body": 0.5}, "minimum_days": 2, "min_coverage": 1}
    bench.ask("PUT", f"{ROOT}/settings", json=body, status=200)
    bench.ask("PUT", f"{ROOT}/settings", json=body, status=409)
    bench.get(f"{ROOT}/settings")
    computed(bench)
    time.sleep(1.5)
    computed(bench)
    bench.same_files(FILES)
    bench.get(f"{ROOT}?window=early&by=size")

    for body in ({"asset": "saxo/1"}, {"asset": 1}, {"asset": "x"}, {"from": "no"}, {"to": 1}):
        bench.ask("POST", f"{ROOT}/recompute", json=body)
    asset = bench.get(ROOT).json()["assets"][0]["ref"]
    bench.ask("POST", f"{ROOT}/recompute", json={"asset": asset, "from": CAPITAL_DAYS[8].isoformat(), "to": CAPITAL_DAYS[10].isoformat()},
              status=202)
    computed(bench)  # all of them asked for behind these few, nothing is said to be pending once the few are made
    bench.ask("POST", f"{ROOT}/recompute", status=202)
    computed(bench)
    bench.same_files(FILES)


def test_what_claude_notes_of_a_day(bench):
    computed(bench)
    first, day = CAPITAL_DAYS[0].isoformat(), CAPITAL_DAYS[14].isoformat()
    for number, note in enumerate(({"day": first, "text": "It went back and forth."},
                                   {"day": day, "text": "Its first half hour gave it all.", "window": "us"},
                                   {"day": day, "text": "And nothing after.", "causes": ["other", "whipsaw"]})):
        call(bench, "day_map_note", {"causes": ["other"], **note}, takes=f"note{number}", key="kept.id", refused=False)
    for note in ({"day": "2020-01-06"}, {"day": CAPITAL_DAYS[4].isoformat(), "window": "early late"}, {"day": first, "causes": ["none such"]}, {"day": first, "causes": []},
                 {"day": first, "text": ""}, {"day": first, "window": "none_such"}):
        call(bench, "day_map_note", {"causes": ["other"], "text": "Never kept.", **note}, refused=True)
    for more in ({}, {"offset": 2}, {"offset": 9}, {"cause": "other"}, {"day": day}, {"start_day": first, "end_day": first}, {"cause": "none such"}):
        call(bench, "day_map", {"part": "notes", **more})
    call(bench, "day_map", {"day": day})
    call(bench, "day_map", {"part": "similar", "day": first})
    bench.get(f"{ROOT}/notes?day={day}")


def test_files_that_cannot_be_read(bench):
    computed(bench)
    for side in bench.sides:
        features = side.place.folder + FILES.removeprefix("/app") + "/features"
        for name in os.listdir(features):
            if name.startswith("capital"):
                with open(os.path.join(features, name), "w", encoding="utf-8") as file:
                    file.write('{"sessions": []}')
    bench.get(ROOT, status=503)
    bench.ask("GET", f"{ROOT}/today")  # read from that file while a session is under way
    bench.get(f"{ROOT}?asset=dukascopy/us100")
    for side in bench.sides:
        with open(side.place.folder + FILES.removeprefix("/app") + "/settings.json", "w", encoding="utf-8") as file:
            file.write("{")
    bench.get(f"{ROOT}/settings", status=503)
    bench.get(ROOT, status=503)
    bench.ask("GET", f"{ROOT}?asset=dukascopy/us100")
    bench.ask("PUT", f"{ROOT}/settings", json={"revision": 0}, status=503)
