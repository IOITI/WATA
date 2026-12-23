"""
The ten-second bars read back from WATA's files (src/price_history/files.py, the days of src/admin/data.py, the assets of
src/ta_engine/replay.py). A question holds the files' own text, which Go packs as Python did here. Prices are made up.
"""

import asyncio
import csv
import gzip
import io
import tempfile
from datetime import datetime, timedelta, timezone
from pathlib import Path

from conformance.reference import answers, raised

HISTORY = "internal/history"
# 12 Oct 2026, 00:00:00 UTC, a Monday.
MONDAY = 1_791_763_200
HOUR, DAY = 3600, 86_400


def table(rows) -> str:
    return ";".join(" ".join("-" if value is None else str(value) for value in row) for row in rows)


def moment(seconds):
    return datetime.fromtimestamp(seconds, timezone.utc)


def zulu(seconds):
    return moment(seconds).strftime("%Y-%m-%dT%H:%M:%SZ")


def text_of(rows, more=(), cut=()) -> str:
    """The text of a file of bars, as wataprices writes it; the rows ``cut`` have not their last two cells."""
    from src.price_recorder.export import COLUMNS

    out = io.StringIO(newline="")
    writer = csv.writer(out)
    writer.writerow([*COLUMNS, *more])
    for place, row in enumerate(rows):
        cells = [row.get(name, "") for name in (*COLUMNS, *more)]
        writer.writerow(cells[:-2] if place in cut else cells)
    return out.getvalue()


def prices(draw, asks=True) -> dict:
    opened = draw.randrange(200_000, 300_000)
    figures = [opened, opened + draw.randrange(50), opened - draw.randrange(50), opened + draw.randrange(-20, 20)]
    scale = draw.choice((10, 10, 100, 1000))
    row = {f"bid_{name}": figure / scale for name, figure in zip(("open", "high", "low", "close"), figures)}
    if asks:
        row.update({f"ask_{name}": (figure + 10) / scale for name, figure in zip(("open", "high", "low", "close"), figures)
                    if draw.random() < 0.95})
    row["updates"] = draw.choice(("", 0, draw.randrange(90)))
    return row


def bars(draw, start, count, step=10, **about) -> list:
    asks = draw.random() < 0.8
    return [{"ts": zulu(start + step * i), "role": "underlying", "indice": "us100", "asset_type": "CfdOnIndex", "uic": 4912, "symbol": "US100.I",
             "description": 'US "Tech" 100, cash', "delayed_minutes": 0, **about, **prices(draw, asks)} for i in range(count)]


def packed(folder, files):
    for name, text in files.items():
        path = Path(folder) / name
        path.parent.mkdir(parents=True, exist_ok=True)
        if name.endswith(".csv.gz"):
            path.write_bytes(gzip.compress(text.encode(), mtime=0))
        else:
            path.write_text(text)


def said(folder, asked) -> dict:
    """What a call gave, or what it raised, the folder's own name taken out."""
    found = raised(asked)
    if "error" in found:
        return {"error": found["error"].replace(str(folder), "<folder>")}
    return found


def index_asked(files, location, asset_type, start, end) -> dict:
    from src.price_history.files import FileBars

    def fields(bar):
        return (bar.start, bar.bid_open, bar.bid_high, bar.bid_low, bar.bid_close, bar.ask_open, bar.ask_high, bar.ask_low, bar.ask_close, bar.updates)

    with tempfile.TemporaryDirectory() as folder:
        packed(folder, files)
        read = FileBars(str(Path(folder) / location), "us100", asset_type)
        found = said(folder, lambda: table(fields(bar) for bar in read.bars(moment(start), moment(end))))
    if "FileNotFoundError" in found.get("error", ""):
        found = {"error": "missing"}  # each language's own words
    return {"files": files, "location": location, "asset_type": asset_type, "start": start, "end": end, **found}


@answers(HISTORY, "index", count=60)
def index(draw, count):
    some = bars(draw, MONDAY, 3)
    for rows in ([some[0], some[0]], some[::-1], [some[0], some[2], some[1]]):  # twice at one time, or out of order
        yield index_asked({"2026-10-12.csv.gz": text_of(rows)}, "", None, MONDAY, MONDAY + DAY)
    yield index_asked({"2026-10-12.csv.gz": text_of(some[:2]), "2026-10-13.csv.gz": text_of([{**some[2], "uic": 5}])}, "", None, MONDAY, MONDAY + 2 * DAY)
    yield index_asked({"2026-10-12.csv.gz": text_of(some[:2]), "a.csv.gz": text_of([{**some[2], "uic": 5}])}, "", None, MONDAY, MONDAY + 2 * DAY)
    for _ in range(count):
        files = {}
        for day in draw.sample(range(5), draw.randint(1, 3)):
            at = MONDAY + DAY * day + draw.choice((0, 8 * HOUR, DAY - 40))
            rows = bars(draw, at, draw.randint(0, 6))
            for _ in range(draw.randint(0, 3)):
                other = draw.choice(({"role": "turbo", "uic": 1}, {"indice": "de40"}, {"asset_type": "CapitalCom", "uic": 0} if draw.random() < 0.3 else
                                     {"role": "turbo"}))
                rows[draw.randint(0, len(rows)):0] = bars(draw, at, 1, **other)
            if draw.random() < 0.08:
                rows.reverse()
            name = zulu(at)[:10] if draw.random() < 0.8 else draw.choice(("prices", zulu(at)[:10].replace("-", "")))
            files[f"{name}.csv.gz"] = text_of(rows, cut=draw.choice(((), (1,))))
        files.update(draw.choice(({}, {"notes.txt": "ignored"}, {"2026-10-12.csv.gz.part": "half"})))
        location = draw.choice(("", "", "", next(iter(files)), "none.csv.gz"))
        start = MONDAY + draw.choice((0, 0, DAY, 8 * HOUR + 10))
        yield index_asked(files, location, draw.choice((None, None, "CfdOnIndex", "CapitalCom")), start, start + draw.choice((DAY, 5 * DAY, 20, HOUR)))


@answers(HISTORY, "dukascopy", count=40)
def dukascopy(draw, count):
    from src.admin.data import PriceHistory

    for _ in range(count):
        files = {}
        for day in range(draw.randint(1, 4)):
            start = MONDAY + DAY * day
            rows = bars(draw, start + draw.choice((0, 13 * HOUR)), draw.randint(1, 5)) + bars(draw, start + DAY - 30, draw.randint(0, 3))
            # A bar of the day after, or before, that a file of a day has no business with.
            rows += bars(draw, start + DAY, draw.choice((0, 0, 1)))
            files[f"dukascopy/bars/us100/{zulu(start)[:10]}.csv.gz"] = text_of(rows)
        if draw.random() < 0.1:
            files["dukascopy/bars/us100/export.csv.gz"] = text_of([])
        asks = []
        with tempfile.TemporaryDirectory() as folder:
            packed(folder, files)
            history = PriceHistory(folder, cache_days=2)
            for _ in range(5):
                label = draw.choice(("us100", "us100", "us100", "us500"))
                start = MONDAY + draw.choice((0, 13 * HOUR + 10, DAY - 20, DAY, 2 * DAY + 20))
                end = start + draw.choice((20, HOUR, DAY, DAY + 10, 3 * DAY))
                asks.append({"label": label, "start": start, "end": end,
                             **said(folder, lambda: table(history.rows(label, moment(start), moment(end))))})
        yield {"files": files, "asks": asks}


@answers(HISTORY, "assets", count=36)
def assets(draw, count):
    from src.ta_engine.replay import AssetRows, _decimals

    for _ in range(count):
        files = {}
        for label, epic in (("us100", "US100"), ("de40", "DE40"), ("both", "US100")):
            if draw.random() < 0.6:
                day = MONDAY + DAY * draw.randrange(2)
                rows = bars(draw, day + draw.choice((0, HOUR)), draw.randint(0, 5), symbol=epic, indice=label, asset_type="Capital.com", uic="")
                rows += bars(draw, day, draw.choice((0, 0, 2)), symbol="GOLD")
                files[f"capital/bars/{label}/{zulu(day)[:10]}.csv.gz"] = text_of(rows)
        for name in draw.sample(("a", "b", ".hidden"), draw.randint(0, 3)):
            rows = [{**row, "instrument_id": draw.choice((7, 7, 8, "")), "role": "turbo", "ask_open": draw.choice(("", 3.5)),
                     "updates": draw.choice(("", 3, "4.0"))} for row in bars(draw, MONDAY + draw.choice((0, 40, 80)), draw.randint(1, 8))]
            files[f"saxo/{name}.csv.gz"] = text_of(rows, more=("instrument_id",))
        files["dukascopy/bars/us100/2026-10-12.csv.gz"] = text_of(bars(draw, MONDAY, 3))
        files.update({"capital/bars/README.md": "not a folder"} if draw.random() < 0.2 else {})
        asks = []
        with tempfile.TemporaryDirectory() as folder:
            packed(folder, files)
            read = AssetRows(folder, None, files_root=folder)
            nowhere = AssetRows(folder)
            for _ in range(6):
                provider, key = draw.choice((("capital", "US100"), ("capital", "US100"), ("capital", "DE40"), ("saxo", "7"), ("saxo", "7"), ("saxo", "9"),
                                             ("saxo", "US100"), ("saxo", ""), ("saxo", "-7"), ("dukascopy", "us100"), ("dukascopy", "us500"),
                                             ("nasdaq", "us100")))
                start = MONDAY + draw.choice((0, 0, 20, HOUR, DAY))
                end = start + draw.choice((30, HOUR, 2 * DAY))
                for kept, source in ((True, read), (False, nowhere)):
                    if not kept and draw.random() < 0.6:
                        continue
                    found = said(folder, lambda: asyncio.run(source.rows(provider, key, start, end)))
                    if "want" in found:
                        rows, decimals = found["want"]
                        found = {"want": {"rows": table(rows), "said": decimals, "decimals": _decimals(rows, decimals)}}
                    asks.append({"kept": kept, "provider": provider, "key": key, "start": start, "end": end, **found})
        yield {"files": files, "asks": asks}
