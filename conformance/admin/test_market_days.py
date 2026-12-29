"""
The Market days pages, over an index made up on the weekdays before now: the feed's bars, a longer Dukascopy history
behind them, a lock box and what is kept of the sessions. Backtests are off: test_backtests.py reads the same pages over its
runs.
"""

import contextlib
import datetime
import gzip
import json
import math
import os
import time
import zoneinfo

from conformance.admin.test_endpoint import call, tokens  # noqa: F401 (the fixture)
from conformance.admin.world import NOW
from src.price_recorder.export import COLUMNS

PARIS = zoneinfo.ZoneInfo("Europe/Paris")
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
        start = datetime.datetime(day.year, day.month, day.day, 8, tzinfo=PARIS)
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
            at = datetime.datetime(day.year, day.month, day.day, 8, tzinfo=PARIS).astimezone(datetime.timezone.utc) + datetime.timedelta(seconds=10 * n)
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


def kept_whole(bench) -> bool:
    folder, kept = bench.place.folder + FILES.removeprefix("/app") + "/features", set()
    for name in os.listdir(folder) if os.path.isdir(folder) else ():
        if name.endswith(".json"):
            with open(os.path.join(folder, name), encoding="utf-8") as file:
                found = json.load(file)["sessions"]
            kept |= set(found) if isinstance(found, dict) else {day.isoformat() for day in HISTORY_DAYS + CAPITAL_DAYS}
    return kept >= {day.isoformat() for day in HISTORY_DAYS + CAPITAL_DAYS}


def ready(bench) -> None:
    """
    Every session there is to compute is computed: the console does so behind its pages, a few at a time. No page is read before
    its files say so: the session under way is kept a minute as it was first read, measured against the last one computed then.
    """
    until = time.monotonic() + 90
    while not kept_whole(bench):
        assert time.monotonic() < until, bench.service.output()[-3000:]
        time.sleep(0.2)
    while True:
        assets = bench.get(ROOT).json()["assets"]
        if all(a["pending"] == 0 and a["sessions"] > 0 for a in assets):
            break
        assert time.monotonic() < until, assets
        time.sleep(0.5)


def over(overview: dict) -> list[dict]:
    """The sessions that are over: once today's has begun, it is there too, without a price here."""
    return [one for one in overview["sessions"] if one["day"] <= str(CAPITAL_DAYS[-1])]


def test_the_pages(bench):
    ready(bench)
    assert list(bench.files(FILES)) == ["features/capital-US100.json", "features/dukascopy-us100.json"]
    overview = bench.get(ROOT).json()
    assert [(one["ref"], one["sessions"], one["first"], one["last"]) for one in overview["assets"]] == [
        ("capital/US100", len(CAPITAL_DAYS), str(CAPITAL_DAYS[0]), str(CAPITAL_DAYS[-1])), ("dukascopy/us100", len(HISTORY_DAYS), str(HISTORY_DAYS[0]), str(HISTORY_DAYS[-1]))]
    sessions = {one["day"]: one for one in over(overview)}
    assert list(sessions) == [str(day) for day in CAPITAL_DAYS] and overview["asset"] == "capital/US100", list(sessions)
    # The one that stops early and the one with a hole are too thin to be typed; the others are, those of a holiday aside.
    assert {sessions[str(CAPITAL_DAYS[i])]["status"] for i in (6, 9)} <= {"thin", "closed"}, sessions
    typed = [one for one in sessions.values() if one["status"] == "typed"]
    assert len(typed) == overview["frequencies"]["typed"] == sum(overview["frequencies"]["shapes"].values()) == sum(overview["frequencies"]["sizes"].values()) > 15, overview["frequencies"]
    assert all(one["shape"] and one["size"] for one in typed)

    windows = [w["name"] for w in overview["windows"]]
    assert windows == ["day", "before_us", "us"]
    for by in overview["views"]:
        bench.get(f"{ROOT}?by={by}")
    for window in windows:
        assert bench.get(f"{ROOT}?window={window}&by=gap").json()["window"] == window
        bench.get(f"{ROOT}/calibration?window={window}")
    for asset in ("capital/US100", "dukascopy/us100"):
        assert bench.get(f"{ROOT}?asset={asset}&by=before").json()["asset"] == asset
        assert bench.get(f"{ROOT}/today?asset={asset}").json()["asset"] == asset
        bench.get(f"{ROOT}/calibration?asset={asset}")
    for query, days in ((f"from={CAPITAL_DAYS[3]}&to={CAPITAL_DAYS[12]}", CAPITAL_DAYS[3:13]), (f"from={CAPITAL_DAYS[5]}", CAPITAL_DAYS[5:]), ("from=2020-01-01&to=2020-01-31", [])):
        assert [one["day"] for one in over(bench.get(f"{ROOT}?{query}").json())] == [str(day) for day in days], query
    for query, matches in (
        ("shapes=trend_up&shapes=range", lambda one: one["shape"] in ("trend_up", "range")), ("sizes=quiet&sizes=expansion&by=size", lambda one: one["size"] in ("quiet", "expansion")),
        ("releases=with&by=release", lambda one: one["release"] == "with"), ("releases=without&by=release_kind", lambda one: one["release"] == "without"),
    ):
        for one in bench.get(f"{ROOT}?{query}").json()["sessions"]:
            assert one["matches"] is (one["status"] == "typed" and matches(one)), (query, one)
    for query in ("shapes=trend", "kinds=PPI&kinds=FOMC&by=release_kind", "real=false", "configurations=0123456789ab"):
        bench.get(f"{ROOT}?{query}")


def test_each_day(bench):
    ready(bench)
    windows = [w["name"] for w in bench.get(ROOT).json()["windows"]]
    for day in (CAPITAL_DAYS[0], CAPITAL_DAYS[6], CAPITAL_DAYS[9], CAPITAL_DAYS[14], LOCKED, CAPITAL_DAYS[-1]):
        said = bench.get(f"{ROOT}/days/{day}").json()
        assert (said["day"], said["asset"], [one["name"] for one in said["windows"]]) == (str(day), "capital/US100", windows), said
        for window in windows:
            assert bench.get(f"{ROOT}/days/{day}/alike?window={window}").json()["window"] == window
        known = day in HISTORY_DAYS
        bench.get(f"{ROOT}/days/{day}?every=true&asset=dukascopy/us100&real=false", status=200 if known else 404)
        bench.get(f"{ROOT}/days/{day}/alike?asset=dukascopy/us100", status=200 if known else 404)
    # The middle of the bid and the ask is what a session is measured on.
    whole = bench.place.sql("""SELECT round(min((bid_low + ask_low) / 2)::numeric, 2)::float8 AS low, round(max((bid_high + ask_high) / 2)::numeric, 2)::float8 AS high FROM capital_bar_10s
                               WHERE ts >= $1 AND ts < $1::timestamptz + interval '14 hours'""", datetime.datetime.combine(CAPITAL_DAYS[14], datetime.time(8), PARIS))
    drawn = bench.get(f"{ROOT}/days/{CAPITAL_DAYS[14]}").json()["windows"][0]
    if drawn["status"] == "typed":  # one of a holiday ends early
        assert {"low": drawn["features"]["low"], "high": drawn["features"]["high"]} == whole[0], drawn["features"]
    assert bench.get(f"{ROOT}/notes").json()["total"] == 0


def test_what_claude_reads_of_them(bench):
    """The same sessions through the two tools of the MCP endpoint. Its lock box is not known here: the journal goes with the backtests."""
    ready(bench)
    overview = bench.get(ROOT).json()
    windows, assets = [w["name"] for w in overview["windows"]], [a["ref"] for a in overview["assets"]]
    kinds = {name: next(one[name] for one in overview["sessions"] if one["status"] == "typed" and one[name]) for name in ("shape", "size", "gap", "before")}
    period = {"start_day": str(CAPITAL_DAYS[3]), "end_day": str(CAPITAL_DAYS[12])}
    typed = str(next(day for day in CAPITAL_DAYS if day not in HISTORY_DAYS))
    for more in ({}, period, {"releases": "with"}, {"releases": "without", "kinds": ["PPI", "FOMC"]}, {"real": False}, {"start_day": "2020-01-01", "end_day": "2020-01-31"}):
        call(bench, "market_days", more)
    for more in ({"releases": "some"}, {"kinds": ["ABC"]}, {"asset": "saxo/1"}):
        call(bench, "market_days", more, refused=True)
    for by in overview["views"]:
        assert call(bench, "market_days", {"part": "table", "by": by})["by"] == by
    call(bench, "market_days", {"part": "table", "by": "day"}, refused=True)
    for asset in assets:
        assert call(bench, "market_days", {"asset": asset})["asset"] == call(bench, "market_days", {"part": "today", "asset": asset})["asset"] == asset
    call(bench, "market_days", {"asset": "capital/NONE"}, refused=True)
    call(bench, "market_days", {"part": "today", "asset": "capital/NONE"}, refused=True)
    for window in (*windows, "none_such"):  # one that is not kept is read as the first
        call(bench, "market_days", {"window": window, **period})
        call(bench, "market_days", {"part": "table", "by": "gap", "window": window})
        call(bench, "market_days", {"part": "session", "day": typed, "window": window})
        call(bench, "day_map", {"day": typed, "window": window})
        call(bench, "day_map", {"part": "similar", "day": typed, "window": window})
        call(bench, "day_map", {"part": "kind", "shape": kinds["shape"], "window": window, **period})
    for day in (CAPITAL_DAYS[6], CAPITAL_DAYS[9], CAPITAL_DAYS[14], LOCKED, HISTORY_DAYS[2], datetime.date(2020, 1, 6)):
        of_the_feed, asked = day in CAPITAL_DAYS, {"day": str(day)}
        call(bench, "market_days", {"part": "session", **asked}, refused=not of_the_feed)
        call(bench, "market_days", {"part": "session", **asked, "asset": "dukascopy/us100"}, refused=day not in HISTORY_DAYS)
        call(bench, "day_map", asked, refused=not of_the_feed)
        call(bench, "day_map", {"part": "similar", **asked}, refused=not of_the_feed)
    for name, value in kinds.items():
        call(bench, "day_map", {"part": "kind", name: value})
    call(bench, "day_map", {"part": "kind", "shape": kinds["shape"], "size": kinds["size"]})
    for kind in ({}, {"shape": "square"}, {"gap": "up"}, {"before": "trend"}):
        call(bench, "day_map", {"part": "kind", **kind}, refused=True)
    for part in ("session", "nothing"):
        call(bench, "market_days", {"part": part}, refused=True)
    for part in ("day", "similar", "nothing"):
        call(bench, "day_map", {"part": part}, refused=True)


def test_what_is_refused(bench):
    ready(bench)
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
    for query, status in (("cause=a%20b", 422), ("cause=luck", 422), ("cause=release&to=2026-01-01", 200)):
        bench.get(f"{ROOT}/notes?{query}", status=status)
    bench.ask("POST", f"{ROOT}/notes", json={}, status=422)  # what it takes: test_causes.py
    for query in ("window=Day%20One", "asset=../etc", "configurations=nobody", "real=perhaps"):
        bench.get(f"{ROOT}/days/{HISTORY_DAYS[2]}/alike?{query}", status=422)
    bench.get(f"{ROOT}/today?asset=../etc", status=422)


def test_a_settings_file_that_cannot_be_read(bench):
    """Said to every page that reads it, and left as it is."""
    ready(bench)
    kept = []
    path = os.path.join(bench.place.folder, FILES.removeprefix("/app/"), "settings.json")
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
    ready(bench)
    before = bench.get(f"{ROOT}/settings").json()
    assert (before["revision"], before["custom_windows"]) == (0, False), before
    for body in (
        [], "no", {"revision": 0, "minimum_days": 1}, {"revision": 0, "minimum_days": True},
        {"revision": 0, "minimum_days": 5.5}, {"revision": 0, "min_coverage": 0.4}, {"revision": 0, "min_coverage": "1"},
        {"revision": 0, "thresholds": {"nothing": 1}}, {"revision": 0, "windows": []}, {"revision": 0, "windows": [{"name": "A"}]},
    ):
        bench.ask("PUT", f"{ROOT}/settings", json=body, status=422)
    bench.ask("PUT", f"{ROOT}/settings", json={"revision": 1}, status=409)
    windows = [{**w, "label": w["label"] + " é"} for w in before["windows"]]
    windows.append({"name": "early", "label": "Early", "start": "09:30", "end": "11:00", "timezone": "America/New_York"})
    body = {"revision": 0, "windows": windows, "thresholds": {"trend_body": 0.5}, "minimum_days": 2, "min_coverage": 1}
    bench.ask("PUT", f"{ROOT}/settings", json=body, status=200)
    bench.ask("PUT", f"{ROOT}/settings", json=body, status=409)
    after = bench.get(f"{ROOT}/settings").json()
    assert (after["revision"], after["custom_windows"], [w["label"] for w in after["windows"]]) == (1, True, [w["label"] for w in windows]), after
    assert [one["name"] for one in after["thresholds"] if one["changed"]] == ["trend_body"], after["thresholds"]
    ready(bench)
    time.sleep(1.5)
    ready(bench)
    early = bench.get(f"{ROOT}?window=early&by=size").json()
    assert early["window"] == "early" and len(over(early)) == len(CAPITAL_DAYS), early
    assert list(bench.files(FILES)) == ["features/capital-US100.json", "features/dukascopy-us100.json", "settings.json"]

    for body, status in (({"asset": "saxo/1"}, 404), ({"asset": 1}, 422), ({"asset": "x"}, 422), ({"from": "no"}, 422), ({"to": 1}, 422)):
        bench.post(f"{ROOT}/recompute", body, status=status)
    bench.post(f"{ROOT}/recompute", {"asset": "capital/US100", "from": str(CAPITAL_DAYS[8]), "to": str(CAPITAL_DAYS[10])}, status=202)
    ready(bench)  # all of them asked for behind these few, nothing is said to be pending once the few are made
    bench.ask("POST", f"{ROOT}/recompute", status=202)
    ready(bench)
    assert over(bench.get(f"{ROOT}?window=early&by=size").json()) == over(early)  # made again, they are what they were


def test_what_claude_notes_of_a_day(bench):
    ready(bench)
    first, day = CAPITAL_DAYS[0].isoformat(), CAPITAL_DAYS[14].isoformat()
    for note in ({"day": first, "text": "It went back and forth."}, {"day": day, "text": "Its first half hour gave it all.", "window": "us"},
                 {"day": day, "text": "And nothing after.", "causes": ["other", "whipsaw"]}):
        call(bench, "day_map_note", {"causes": ["other"], **note})
    for note in ({"day": "2020-01-06"}, {"day": CAPITAL_DAYS[4].isoformat(), "window": "early late"}, {"day": first, "causes": ["none such"]}, {"day": first, "causes": []},
                 {"day": first, "text": ""}, {"day": first, "window": "none_such"}):
        call(bench, "day_map_note", {"causes": ["other"], "text": "Never kept.", **note}, refused=True)
    for more, texts in (({}, 3), ({"offset": 2}, 1), ({"offset": 9}, 0), ({"cause": "other"}, 3), ({"cause": "whipsaw"}, 1), ({"day": day}, 2), ({"start_day": first, "end_day": first}, 1)):
        assert len(call(bench, "day_map", {"part": "notes", **more})["notes"]) == texts, more
    call(bench, "day_map", {"part": "notes", "cause": "none such"}, refused=True)
    assert len(call(bench, "day_map", {"day": day})["notes"]) == 2
    call(bench, "day_map", {"part": "similar", "day": first})
    noted = bench.get(f"{ROOT}/notes?from={day}&to={day}").json()["notes"]
    assert {(one["text"], one["window"], tuple(one["causes"]), one["by"]) for one in noted} == {
        ("Its first half hour gave it all.", "us", ("other",), "claude:claude-bench"), ("And nothing after.", "day", ("other", "whipsaw"), "claude:claude-bench")}, noted


def test_files_that_cannot_be_read(bench):
    ready(bench)
    features = bench.place.folder + FILES.removeprefix("/app") + "/features"
    for name in os.listdir(features):
        if name.startswith("capital"):
            with open(os.path.join(features, name), "w", encoding="utf-8") as file:
                file.write('{"sessions": []}')
    bench.get(ROOT, status=503)
    bench.get(f"{ROOT}/today", status=(200, 503))  # read from that file while a session is under way
    bench.get(f"{ROOT}?asset=dukascopy/us100")
    with open(bench.place.folder + FILES.removeprefix("/app") + "/settings.json", "w", encoding="utf-8") as file:
        file.write("{")
    bench.get(f"{ROOT}/settings", status=503)
    bench.get(ROOT, status=503)
    bench.get(f"{ROOT}?asset=dukascopy/us100", status=503)
    bench.ask("PUT", f"{ROOT}/settings", json={"revision": 0}, status=503)
    with open(bench.place.folder + FILES.removeprefix("/app") + "/settings.json", encoding="utf-8") as file:
        assert file.read() == "{"  # left as it is
