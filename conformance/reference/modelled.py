"""
What ``internal/backtest/modelled`` must answer: how the recorded turbos follow an index, and the days of turbos made up from
that index as they did.

The prices are made up. An index is a walk, some characters for each ten seconds: how many units it went, "m" for none, "a" for
12 down, "y" for 12 up, and "." where it was not quoted. A recorded turbo is priced from it in whole numbers, a character
saying how far each bid was from that price.
"""

import asyncio
import contextlib
import hashlib
import io
import json
import math
import os
import tempfile
from datetime import date
from unittest.mock import patch

from conformance.reference import answers, heard
from conformance.reference.edges import DAYS, ZONES
from conformance.reference.figures import written

MODELLED = "internal/backtest/modelled"


def letter(step: int) -> str:
    return chr(ord("m") + max(-12, min(12, step)))


def step_of(character: str) -> int:
    return ord(character.lower()) - ord("m")


# ── the recorded turbos, measured ──


def an_index(draw, bars: int) -> dict:
    """Its closes: how many tenths a unit is, and where it was before. A capital: that bar had no ask."""
    if draw.random() < (0.6 if bars > 200 else 0.1):  # to and fro, as far as a turbo is measured from, or hardly less
        far = draw.choice((10, 10, 9))
        return {"first": 250_000, "unit": 10, "steps": "".join(letter((far, -far)[place % 2]) for place in range(bars))}
    steps, way, swing = [], 0, draw.choice((2, 9, 9, 9))
    for place in range(bars):
        if place == 0 or draw.random() < 0.06:
            way = draw.randint(-swing, swing)
        step = letter(way + draw.randint(-2, 2))
        steps.append("." if draw.random() < 0.01 else step.upper() if draw.random() < 0.05 else step)
    return {"first": draw.choice((250_000, 206_543)), "unit": draw.choice((1, 5, 10, 10, 10)), "steps": "".join(steps)}


def closes_of(index: dict) -> list[int | None]:
    """Its closes, in tenths."""
    found, tenths = [], index["first"]
    for character in index["steps"]:
        tenths += 0 if character == "." else index["unit"] * step_of(character)
        found.append(None if character == "." else tenths)
    return found


def a_turbo(draw, direction: str, closes: list[int | None], spacing: int, digits: int, spread: str) -> dict:
    """
    A turbo priced at so many millionths of a euro a tenth of a point of the index from a level, in tenths, for some bars from
    one on: how many of its units each bid is away from that price ("." for no bid), and its ask over it ("-" for none, "<" for
    one under). Those two are said again from their start once they are over.
    """
    sign, near = (1, -1)[direction == "short"], next(tenths for tenths in [*closes, 250_000] if tenths is not None)
    away = draw.choice((0, 0, 1, 2, 5)) * spacing + draw.choice((0, 0, 0, 37))
    level = (near // spacing - away // spacing - 1 if sign > 0 else near // spacing + away // spacing + 1) * spacing + away % spacing
    first = draw.choice((0, 0, 3, 25)) if len(closes) > 90 else 0
    bars = min(draw.choice((59, 60, 61)) if draw.random() < (0.5 if len(closes) > 200 else 0.15) else len(closes), len(closes) - first)
    euros, nothing = 850 + draw.randrange(20), level + draw.choice((0, 200, -200, 13)) * sign
    if draw.random() < 0.06:  # its bids go against its direction
        euros, nothing = -860, near + 1500 * sign
    bids, asks = "m", spread
    if draw.random() < 0.3:
        noise = draw.choice((0, 1, 3))
        bids = "".join("." if draw.random() < 0.02 else letter(draw.randint(-noise, noise)) for _ in range(bars))
    if draw.random() < 0.2:
        asks = draw.choice(("<", "-", "0", "".join(draw.choice("111112359-<") for _ in range(bars))))
    return {
        "direction": direction, "level": level, "nothing": nothing, "euros": euros, "digits": digits,
        "issuer": draw.choice((None, "", "SG", "SG", "BNP", "Vontobel")), "first": first, "bars": bars, "bids": bids, "asks": asks,
    }


def bars_of(turbo: dict, start: int, closes: list[int | None]) -> list[tuple]:
    """Its bars: ts, bid, ask (None for none)."""
    found, unit, before = [], 10 ** turbo["digits"], next((tenths for tenths in closes if tenths is not None), 0)
    for place, tenths in enumerate(closes):
        before, bar = before if tenths is None else tenths, place - turbo["first"]
        if not 0 <= bar < turbo["bars"] or turbo["bids"][bar % len(turbo["bids"])] == ".":
            continue
        way = turbo["nothing"] - before if turbo["direction"] == "short" else before - turbo["nothing"]
        bid = max(0, turbo["euros"] * way * unit // 1_000_000 + step_of(turbo["bids"][bar % len(turbo["bids"])]))
        spread = turbo["asks"][bar % len(turbo["asks"])]
        ask = None if spread == "-" else bid - 1 if spread == "<" else bid + int(spread)
        found.append((start + place * 10, bid / unit, None if ask is None else ask / unit))
    return found


def commanded(calibration) -> dict:
    """What the command says and writes of a measure: ``calibration`` gives it, or says why there is none."""
    from src.backtest import turbo_model

    async def measured(_arguments):
        return calibration()

    said, refused = io.StringIO(), io.StringIO()
    with tempfile.TemporaryDirectory() as folder, patch.object(turbo_model, "_calibrate", measured), \
            contextlib.redirect_stdout(said), contextlib.redirect_stderr(refused):
        out = os.path.join(folder, "made", "calibration.json")
        if turbo_model.main(["calibrate", "--from", DAYS[0], "--to", DAYS[0], "--out", out]) == 2:
            return {"error": refused.getvalue()}
        with open(out, encoding="utf-8") as kept:
            return {"file": kept.read(), "said": said.getvalue()}


def standing_still(direction: str, sign: int) -> list[dict]:
    """
    A turbo beside an index that goes to and fro: every other one of its bids, those the model is judged on, is the same, and
    half its spreads are of one unit, half of two. Then one whose bids never move.
    """
    turbo = {"direction": direction, "level": 250_000 - 4_000 * sign, "nothing": 250_000 - 4_000 * sign, "euros": 860, "digits": 4,
             "issuer": None, "first": 0, "bars": 410, "bids": "m", "asks": "12"}
    return [turbo, {**turbo, "level": 250_000 - 5_000 * sign, "euros": 0, "digits": 2, "bars": 64, "bids": "y", "asks": "-"}]


def some_days(draw, clock) -> list[dict]:
    """The recorded days of a measure: what the index did, and the turbos beside it."""
    days, long = [], draw.random() < 0.15
    digits, spread = draw.choice(((2,), (2,), (3,), (4,), (2, 3), (4, 3))), draw.choice(("1", "2", "12", "112"))
    for day in draw.sample(DAYS, 1 if long else draw.choice((1, 1, 1, 2, 5, 6))):
        begins, _ = clock.day_bounds(date.fromisoformat(day))
        index = an_index(draw, 0 if draw.random() < 0.03 else draw.choice((410, 640)) if long else draw.choice((60, 61, 64, 66, 100)))
        closes, spacing = closes_of(index), draw.choice((250, 500, 500, 333))
        days.append({
            "day": day, "start": begins + 60 * draw.choice((0, 7 * 60 + 55, 8 * 60, 15 * 60 + 53, 21 * 60 + 40)), "index": index,
            "turbos": [a_turbo(draw, direction, closes, spacing, digits[number % len(digits)], spread)
                       for direction in ("long", "short") for number in range(2 if draw.random() < 0.9 else draw.choice((0, 1, 3)))],
        })
    return days


@answers(MODELLED, "measure", count=60)
def measure(draw, count):
    from src.backtest.clock import TradingClock
    from src.backtest.data import DayData, TurboRef, TurboSeries, sort_turbos
    from src.backtest.turbo_model import Measure, index_closes

    for place in range(count):
        clock, side = TradingClock(draw.choice(ZONES)), draw.choice(("bid", "ask"))
        days = some_days(draw, clock) if place else [{
            "day": DAYS[0], "start": clock.day_bounds(date.fromisoformat(DAYS[0]))[0], "index": {"first": 250_000, "unit": 10, "steps": "wc" * 205},
            "turbos": [*standing_still("long", 1), *standing_still("short", -1)],
        }]
        measured = Measure(clock)
        for day in days:
            recorded, closes, on = {}, closes_of(day["index"]), date.fromisoformat(day["day"])
            for number, turbo in enumerate(day["turbos"]):
                series = TurboSeries(TurboRef(number, None, "MiniFuture", None, None, turbo["issuer"], turbo["level"] / 10, turbo["direction"]))
                for at, bid, ask in bars_of(turbo, day["start"], closes):
                    series.append(at, bid, bid, bid, bid, ask, ask)
                recorded.setdefault(turbo["direction"], []).append(series)
            rows = [(day["start"] + bar * 10, None, None, None, tenths / 10, None, None, None, None if step.isupper() else (tenths + 14) / 10)
                    for bar, (step, tenths) in enumerate(zip(day["index"]["steps"], closes)) if tenths is not None]
            begins, ends = clock.day_bounds(on)
            measured.add_day(DayData(day=on, start=begins, end=ends, indice="us100", turbos=sort_turbos(recorded)), index_closes(rows, side))
        yield {"zone": clock.name, "side": side, "days": days, **commanded(lambda: measured.calibration(
            indice="us100", underlying={"provider": "dukascopy", "key": "us100", "side": side}, made_at="2026-10-20T01:00:00Z"))}


# ── turbos made up ──


@heard(MODELLED, "ladder", "src.backtest.turbo_model:ladder", "tests/test_backtest_turbo_model.py")
def ladder_asked(open_price, direction, spacing, levels=40):
    from src.backtest.turbo_model import ladder

    return {"index": float(open_price), "direction": direction, "spacing": float(spacing), "want": written(ladder(open_price, direction, spacing, levels))}


@answers(MODELLED, "ladder", count=80)
def ladder_drawn(draw, count):
    for _ in range(count):
        spacing = draw.choice((25.0, 50.0, 100.0, 33.3, 12.5, 7.77, 0.1, round(draw.uniform(1, 200), 2)))
        on = round(draw.uniform(20_000, 30_000) / spacing) * spacing
        index = draw.choice((on, math.nextafter(on, 0), math.nextafter(on, math.inf), round(on + draw.uniform(-spacing, spacing), 1)))
        yield ladder_asked(index, draw.choice(("long", "short")), spacing)


def a_calibration(draw) -> dict:
    """A measure as the command writes it."""
    return {
        "format": 1, "made_at": "2026-10-20T01:00:00Z", "indice": "us100",
        "underlying": {**draw.choice(({"provider": "dukascopy", "key": "us100"}, {"provider": "capital", "key": "US100"})), "side": draw.choice(("bid", "ask"))},
        "timezone": "Europe/Paris",
        "days": draw.sample(sorted(DAYS), draw.choice((1, 6))),
        "directions": {direction: {
            "factor": round(draw.uniform(0.0082, 0.0092), 8), "offset": draw.choice((-0.0, 0.0, -20.13, round(draw.uniform(-30, 30), 2))),
            "spacing": draw.choice((25.0, 50.0, 100.0, 33.33)), "turbos": draw.randint(1, 90), "bars": draw.randint(60, 90_000),
            "r2": draw.choice((None, 0.9987)), "error_eur": 0.0042, "error_percent": draw.choice((1.52, 0.0)),
        } for direction in ("long", "short")},
        "spread_by_hour": {str(hour): draw.choice((0.01, 0.02, 0.0150, 0.005)) for hour in sorted(draw.sample(range(24), draw.choice((0, 1, 2, 14))))},
        "quoting": {"first_minute": draw.choice((0, 480, 481)), "last_minute": draw.choice((1440, 1320, 1318))},
        "decimals": draw.choice((2, 2, 3)), "issuer": draw.choice(("SG", "Unknown")), "few_days": draw.random() < 0.5,
    }


def some_bars(draw, bars: int) -> dict:
    """
    The index's bars: five characters each, or "." for none. How far it opened from the last close, and closed from there; how
    far over the two it went, and under them, "a" for not at all ("`" for a high or a low that is none); and what is missing:
    "w" for nothing, "n" for the ask, a letter of open, high, low and close for that bid, its capital for that ask.
    """
    calm, way, text = draw.choice((1, 3, 8)), 0, []
    for _ in range(bars):
        if draw.random() < 0.1:
            way = draw.randint(-calm, calm)
        if draw.random() < 0.03:
            text.append(".")
            continue
        text += letter(draw.choice((0, 0, draw.randint(-calm, calm)))), letter(way + draw.randint(-2, 2)), *(chr(ord("a") + (draw.randint(0, calm) if draw.random() < 0.97 else -1)) for _ in range(2))
        text.append("w" if draw.random() < 0.95 else draw.choice("nohlcOHLC"))
    return {"first": draw.choice((250_000, 206_543)), "unit": draw.choice((1, 5, 20)), "bars": "".join(text)}


def rows_of(index: dict, start: int) -> list[list]:
    """The same as rows: ts, bid open, high, low, close, ask open, high, low, close, updates."""
    rows, tenths, at, text = [], index["first"], start, iter(index["bars"])
    for character in text:
        if character != ".":
            opened = tenths + index["unit"] * step_of(character)
            tenths = opened + index["unit"] * step_of(next(text))
            high = max(opened, tenths) + index["unit"] * (ord(next(text)) - ord("a"))
            low = min(opened, tenths) - index["unit"] * (ord(next(text)) - ord("a"))
            bid, missing = [opened / 10, high / 10, low / 10, tenths / 10], next(text)
            ask = [None if missing in ("n", name) else (price + 14) / 10 for name, price in zip("OHLC", (opened, high, low, tenths))]
            rows.append([at, *(None if missing == name else price for name, price in zip("ohlc", bid)), *ask, 5])
        at += 10
    return rows


@answers(MODELLED, "day", count=36)
def day_made_up(draw, count):
    """A day's turbos and all their bars, said by a digest: there are eighty of them."""
    from src.backtest.clock import TradingClock
    from src.backtest.turbo_model import ModelData

    class Rows:
        def __init__(self, rows):
            self.kept, self.asked = rows, None

        async def rows(self, *asked):
            self.asked = asked
            if self.kept is None:
                raise draw.choice((ValueError, OSError))("No bars")
            return self.kept, None

    for _ in range(count):
        clock, calibration = TradingClock(draw.choice(ZONES)), a_calibration(draw)
        for name in ("decimals", "underlying", "spread_by_hour"):
            if draw.random() < 0.1:
                del calibration[name]
        day = draw.choice(DAYS)
        start, end = clock.day_bounds(date.fromisoformat(day))
        begins, ends = (start + 60 * calibration["quoting"][name] for name in ("first_minute", "last_minute"))
        edge = draw.choice((begins, begins, begins + 3600, ends))
        first, index = edge - 10 * draw.choice((0, 7, 60)), None if draw.random() < 0.05 else some_bars(draw, draw.choice((8, 90, 140, 140)))
        if draw.random() < 0.2:
            start, end = draw.choice(((edge + 50, end), (start, edge + 200)))
        source = Rows(None if index is None else rows_of(index, first))
        made = asyncio.run(ModelData(calibration, source, clock).day("us100", date.fromisoformat(day), start, end))
        turbos = [[series.ref.to_dict(), [[ts, *bid, *(None if math.isnan(ask) else ask for ask in asks), late] for ts, *bid, asks, late in zip(
            series.ts, series.bid_open, series.bid_high, series.bid_low, series.bid_close, zip(series.ask_open, series.ask_close), series.delayed)]]
            for series in made.all_turbos()]
        yield {
            "calibration": written(calibration), "zone": clock.name, "day": day, "start": start, "end": end, "first": first, "index": index,
            "asked": written(source.asked), "bars": " ".join(str(len(bars)) for _, bars in turbos), "listened": written(sorted(made.covered)[:1] + sorted(made.covered)[-1:] + [len(made.covered)]),
            "digest": hashlib.sha256(written(turbos).encode()).hexdigest(),
        }


# ── the file of a measure ──


@answers(MODELLED, "file", count=40)
def file_read(draw, count):
    """One written by the command and read again, or one that is not a measure."""
    from src.backtest.turbo_model import ModelData, NoCalibration, read_calibration

    for _ in range(count):
        calibration, text = a_calibration(draw), None
        odd = draw.randrange(8)
        if odd == 0:
            calibration["format"] = draw.choice((0, 2, 1.0, "1", None, True, False))
        elif odd == 1:
            calibration["directions"] = draw.choice(({}, None, []))
        elif odd == 2:
            del calibration[draw.choice(("format", "directions"))]
        elif odd == 3:
            text = draw.choice(("", "{", "nothing", written(calibration)[:-1], written(calibration) + "}", "{}"))
        text = written(calibration) if text is None else text
        with tempfile.TemporaryDirectory() as folder:
            path = os.path.join(folder, "calibration.json")
            if draw.random() < 0.95:
                with open(path, "w", encoding="utf-8") as out:
                    out.write(text)
            else:
                text = None
            try:
                ModelData(read_calibration(path), None, None)
                yield {"text": text, "error": None}
            except NoCalibration as e:
                yield {"text": text, "error": str(e).replace(path, "PATH")}
