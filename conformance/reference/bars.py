"""What ``internal/bars`` must answer: the ten-second bars, those made from them, and what the pages read of prices."""

import json
from datetime import datetime, timedelta, timezone

import pytz

from conformance.reference import answers, heard, raised

BARS = "internal/bars"
T0 = 1_791_792_000  # Monday 12 October 2026, 08:00 UTC: the start of a minute

# A row, or a candle, is a line of words: each figure as Python writes it, "-" for None. A day of them stays readable, and
# not a bit is lost.
COLUMNS = ("open", "high", "low", "close")


def words(values) -> str:
    return " ".join("-" if value is None else str(value) for value in values)


def table(rows) -> str:
    return ";".join(words(row) for row in rows)


# ── ten seconds of quotes ──


def a_quote(draw):
    from src.price_recorder.bars import Quote

    # A few prices only: the same quote comes again, a high equals the one before.
    bid = round(8 + draw.randrange(-4, 5) / draw.choice((100, 100, 1000)), 3)
    ask = None if draw.random() < 0.15 else round(bid + draw.choice((0.0, 0.01, 0.05)), 3)
    return Quote(bid, ask, draw.choice((0, 0, 0, 15)))


def buckets_said(closed) -> dict:
    """A stall leaves hundreds of buckets that all say the same: the first and the last are enough."""
    kept = closed if len(closed) <= 6 else [*closed[:4], *closed[-2:]]
    return {"count": len(closed), "kept": [
        f"{bucket.start} {int(bucket.feed_ok)} {bucket.instruments}|" + table(
            (bar.key, bar.start, *(getattr(bar, f"{side}_{name}") for side in ("bid", "ask") for name in COLUMNS), bar.updates,
             bar.delayed_minutes) for bar in bucket.bars
        ) for bucket in kept
    ]}


@answers(BARS, "builder", count=42)
def builder(draw, count):
    from src.price_recorder.bars import BarBuilder

    for _ in range(count):
        made, moment, told = BarBuilder(), T0 + draw.choice((0.0, 3.25, 9.999)), []
        keys = "ABCDE"[:draw.randint(1, 5)]
        for _ in range(draw.randint(3, 40)):
            moment += draw.choice((0.0, 0.25, 0.5, 1.0, 3.0, 9.5, 10.0, 12.75, 29.0, 31.0, 45.5) if draw.random() < 0.97
                                  else (-5.0, -25.0, 3600.0, 3610.0, 3625.5, 7200.0))
            if draw.random() < 0.1:
                moment = float(moment // 10 * 10)  # the very start of ten seconds
            key, kind = draw.choice(keys), draw.random()
            if kind < 0.65:
                quote = a_quote(draw)
                made.update(key, quote, moment)
                told.append({"do": "quote", "key": key, "at": moment, "quote": words((quote.bid, quote.ask, quote.delayed_minutes))})
            elif kind < 0.73:
                made.update(key, None, moment)
                told.append({"do": "unquoted", "key": key, "at": moment})
            elif kind < 0.77:
                made.forget(key)
                told.append({"do": "forget", "key": key})
            elif kind < 0.8:
                kept = "".join(draw.sample(keys, draw.randint(0, len(keys))))
                made.retain(kept)
                told.append({"do": "retain", "key": kept})
            else:
                told.append({"do": "close", "at": moment, "closed": buckets_said(made.close_until(moment)),
                             "quoted": "".join(key for key in keys if made.has_quote(key)), "skipped": made.skipped_buckets})
        yield {"events": told, "until": moment + 60, "last": buckets_said(made.close_until(moment + 60))}


@answers(BARS, "quotes", count=250)
def quotes(draw, count):
    from src.price_recorder.bars import read_quote

    figures = (8.45, 8, 0, 23011.5, None, "8.45", True, -1.5)
    for _ in range(count):
        quote = {}
        for name in ("Bid", "Ask", "Mid"):
            if draw.random() < 0.7:
                quote[name] = draw.choice(figures[:4] if draw.random() < 0.7 else figures[4:])
        for name in ("PriceTypeBid", "PriceTypeAsk"):
            if draw.random() < 0.6:
                quote[name] = draw.choice(("Tradable", "Indicative", "OldIndicative", "Tradable", "NoMarket", "NoAccess", None))
        if draw.random() < 0.5:
            quote["MarketState"] = draw.choice(("Open", "Open", "Closed", None))
        if draw.random() < 0.6:
            quote["DelayedByMinutes"] = draw.choice((0, 15, 15.7, -1, True, None, "15"))
        row = draw.choice(({"Quote": quote}, {"Quote": quote, "Uic": 7}, {"Quote": quote}, {"Quote": quote}, {"Quote": None}, {"Quote": {}}, {}))
        read = read_quote(row)
        yield {"row": json.dumps(row), "want": None if read is None else words((read.bid, read.ask, read.delayed_minutes))}


# ── what is made of ten-second bars ──


def a_walk(draw, count: int, decimals: int, *, start: int = T0, missing: float = 0.05, jump: int = 12):
    """Ten-second rows as the recorders keep them, of prices in whole ticks: holes, pauses, asks that are not all there."""
    scale, at = 10 ** decimals, start - start % 10 + 10 * draw.randrange(0, 9)
    price = draw.randrange(200, 30_000) if draw.random() < 0.7 else draw.randrange(100, 400)
    rows = []
    for _ in range(count):
        opened = price
        reach = draw.choice((0, 0, 1, 2, jump))
        points = [opened] + [opened + draw.randint(-reach, reach) for _ in range(3)]
        price = points[-1]
        bid = [max(point, 1) for point in (opened, max(points), min(points), price)]
        spread = draw.choice((0, 1, 1, 5))
        ask = [point + spread for point in bid]
        if draw.random() < missing:
            ask = [None] * 4
        elif draw.random() < missing / 2:
            ask[draw.randrange(4)] = None
        rows.append((at, *(round(point / scale, decimals) for point in bid),
                     *(None if point is None else round(point / scale, decimals) for point in ask), draw.choice((0, 0, 1, 3, 40))))
        at += 10 * draw.choice((1, 1, 1, 1, 1, 1, 1, 2, 6, 7, 30)) if draw.random() < 0.3 else 10
        if draw.random() < 0.02:
            price = max(price + draw.randint(-300, 300), 1)
    return rows


def in_pages(draw, rows):
    """The rows as they come to whoever makes bars: a few at a time, none now and then."""
    pages, at = [], 0
    while at < len(rows):
        size = draw.choice((0, 1, 1, 2, 5, 20, 64))
        pages.append(rows[at:at + size])
        at += size
    return pages


def candles_asked(draw, series, made, rows, seconds: int = 10):
    pages = []
    for page in in_pages(draw, rows):
        until = None
        if draw.random() < 0.5:
            until = (page[-1][0] if page else rows[0][0]) + draw.choice((0, 10, 20, seconds - 10, seconds, 86_400))
        pages.append({"rows": table(page), "until": until, "want": table(made.add(page, until))})
    return {**series, "pages": pages}


@answers(BARS, "candles", count=60)
def candles(draw, count):
    from src.ta_engine.bars import RangeBars, TimeBars

    for i in range(count):
        side = draw.choice(("bid", "ask"))
        decimals = draw.randint(0, 5)
        rows = a_walk(draw, draw.randint(1, 40), decimals)
        if i % 2:
            seconds = draw.choice((10, 20, 30, 45, 60, 75, 90, 300, 3600, 86_400, draw.randint(10, 400)))
            yield candles_asked(draw, {"seconds": seconds, "ticks": 0, "decimals": 0, "side": side}, TimeBars(seconds, side), rows, seconds)
        else:
            ticks = draw.choice((1, 2, 5, 10, 25, 60))
            yield candles_asked(draw, {"seconds": 0, "ticks": ticks, "decimals": decimals, "side": side}, RangeBars(ticks, decimals, side), rows)


@answers(BARS, "refused", count=1)
def refused(draw, count):
    from src.price_recorder.range_bars import RangeBarBuilder
    from src.ta_engine.bars import RangeBars, TimeBars

    for side in ("bid", "ask", "mid", "", "it's"):
        for ticks in (-1, 0, 1):
            yield {"side": side, "ticks": ticks, "time": raised(lambda: TimeBars(60, side) and None),
                   "range": raised(lambda: RangeBars(ticks, 2, side) and None), "builder": raised(lambda: RangeBarBuilder(ticks) and None)}


def long_walk(count: int, seed: int):
    """More rows than any question can hold, that both languages count for themselves."""
    price, state = 230_000, seed
    for i in range(count):
        state = (state * 1_103_515_245 + 12_345) % 2_147_483_648
        opened, price = price, price + (state >> 8) % 9 - 4
        yield (T0 + 10 * i, opened / 10, (max(opened, price) + state % 3) / 10, (min(opened, price) - state % 2) / 10, price / 10,
               None, None, None, None, state % 5)


@answers(BARS, "long", count=3)
def long(draw, count):
    from hashlib import sha256

    from src.ta_engine.bars import RangeBars, TimeBars

    for i in range(count):
        rows, seed, ticks = draw.choice((12_000, 25_000)), draw.randrange(1, 1 << 30), draw.choice((3, 12, 400))
        found = {}
        for name, made in (("range", RangeBars(ticks, 1, "bid")), ("time", TimeBars(45, "bid"))):
            walked, bars = list(long_walk(rows, seed)), []
            for at in range(0, rows, 500):
                bars += made.add(walked[at:at + 500], None)
            found[name] = {"count": len(bars), "last": words(bars[-1]) if bars else "", "digest": sha256(table(bars).encode()).hexdigest()}
        yield {"rows": rows, "seed": seed, "ticks": ticks, "page": 500, **found}


def ranges_asked(ticks, bars):
    from src.price_recorder.range_bars import RangeBarBuilder

    made = RangeBarBuilder(ticks)
    ended = [table(made.add(*bar)) for bar in bars]
    growing = made.in_progress()
    return {"ticks": ticks, "bars": table(bars), "ended": ended, "growing": None if growing is None else words(growing)}


@answers(BARS, "ranges", count=95)
def ranges(draw, count):
    yield ranges_asked(10, [])
    for _ in range(count):
        ticks, at, last, bars = draw.choice((2, 5, 5, 10, 10, 40)) if draw.random() < 0.95 else 1, T0, draw.randrange(-20, 200), []
        for _ in range(draw.randint(1, 14)):
            # Prices in any order: a file may hold a high under its open.
            prices = [last + draw.randint(-12, 12) for _ in range(4)] if draw.random() < 0.8 else [last] * 4
            bars.append((at, *prices))
            last = prices[-1] if draw.random() < 0.95 else last + draw.randint(-60, 60)
            at += draw.choice((10, 10, 10, 60, 70, 3600))
        yield ranges_asked(ticks, bars)


@answers(BARS, "joined", count=70)
def joined(draw, count):
    from src.admin.data import aggregate

    for _ in range(count):
        rows = a_walk(draw, draw.randint(0, 50), draw.randint(1, 3), missing=0.3)
        interval = draw.choice((10, 20, 30, 45, 60, 300, 900, 3600, 86_400, draw.randint(10, 500), 9, 0, -60, 86_401))
        limit = draw.choice((0, 1, 3, 12_000))
        found = raised(aggregate, rows, interval, limit)
        yield {"rows": table(rows), "interval": interval, "limit": limit, **({"want": table(found["want"])} if "want" in found else found)}


@answers(BARS, "served", count=1)
def served(draw, count):
    from src.admin import prices
    from src.admin.prices import BAR_COLUMNS, INTERVALS, RANGE_COLUMNS, interval_served

    yield {"intervals": list(INTERVALS), "columns": list(BAR_COLUMNS), "range_columns": list(RANGE_COLUMNS),
           "limits": [prices.MAX_BUCKETS, prices.MAX_PERIOD_DAYS, prices.GAPS_MAX_DAYS, prices.RANGE_MAX_DAYS, prices.RANGE_MAX_ROWS,
                      prices.AVAILABILITY_MAX_DAYS, prices.MAX_RUNS, prices.FROZEN_BARS, prices.MAX_INTERVAL, prices.MIN_DECIMALS,
                      prices.MAX_DECIMALS],
           "served": [n for n in range(-20, 40) if interval_served(n)] + [n for n in range(86_390, 86_410) if interval_served(n)]}


# ── what the pages make of prices ──


def decimals_asked(series, minimum):
    from src.admin.prices import price_decimals, range_points, tick_of

    found = price_decimals(*series, minimum=minimum)
    return {"series": [words(float(value) for value in values) for values in series], "minimum": minimum, "want": found,
            "tick": tick_of(found), "points": [range_points(ticks, found) for ticks in (1, 7, 60, 6000, 12345)]}


@heard(BARS, "decimals", "src.admin.prices:price_decimals", "tests/test_admin_prices.py")
def decimals_heard(*series, minimum):
    held = [list(values) for values in series]
    return decimals_asked(held, minimum) if sum(map(len, held)) < 60 else None


@answers(BARS, "decimals", count=250)
def decimals(draw, count):
    odd = (float("nan"), float("inf"), -0.0, 0.0, 1e-07, 1.5e-07, 0.00005, 1e16, 1.5e300, 0.1 + 0.2, 123456789.12, 5e-324, 1e15, 0.0001)
    for value in odd:
        for minimum in (0, 1, 2):
            yield decimals_asked([[value], [8.5]], minimum)
    for _ in range(count):
        series = []
        for _ in range(draw.randint(0, 4)):
            places = draw.choice((0, 0, 1, 1, 2, 3, 4, 5, 7))
            series.append([round(draw.uniform(-5 if draw.random() < 0.1 else 0.5, 30_000), places) if draw.random() < 0.95
                           else draw.choice(odd) for _ in range(draw.randint(0, 8))])
        yield decimals_asked(series, draw.choice((0, 1, 2, 2, 3, 5)))


@heard(BARS, "automatic", "src.admin.prices:auto_range_ticks", "tests/test_admin_prices.py")
def automatic_heard(low, high):
    return automatic_asked(low, high)


def automatic_asked(low, high):
    from src.admin.prices import auto_range_ticks

    return {"low": low, "high": high, "want": auto_range_ticks(low, high)}


@answers(BARS, "automatic", count=300)
def automatic(draw, count):
    for magnitude in range(1, 8):
        for factor in (1, 2, 5):  # what the price covered makes the range itself, and what lies beside
            covered = 25 * factor * 10 ** magnitude
            for beside in (-1, 0, 1):
                yield automatic_asked(0, covered + beside)
    for _ in range(count):
        low = draw.randrange(0, 10 ** draw.randint(1, 7))
        yield automatic_asked(low, low + draw.randrange(-3, 10 ** draw.randint(1, 9)))


def chart_asked(times, opens, highs, lows, closes, *, ticks, decimals, limit, updates=None, values=None):
    from src.admin.prices import range_bars, range_rows, range_volumes, sample_at

    asked = {"bars": table(zip(times, opens, highs, lows, closes)), "ticks": ticks, "decimals": decimals, "limit": limit,
             "updates": None, "values": None, "index": None}
    found = raised(lambda: range_bars(times, opens, highs, lows, closes, ticks=ticks, decimals=decimals, limit=limit))
    if "error" in found:
        return {**asked, **found}
    bars = found["want"]
    volumes = index = None
    if updates is not None:
        # Ten seconds before the first bar and long after the last are in none.
        volumes = range_volumes(bars, [T0 - 100, *times, T0 + 10 ** 7], [9, *updates, 9])
        index = sample_at(times[2:], values[2:], [bar.ended - 1 for bar in bars])
        asked |= {"updates": list(updates), "values": words(values)}
    return {**asked, "want": table(range_rows(bars, decimals, index, volumes))}


@heard(BARS, "charts", "src.admin.prices:range_bars", "tests/test_admin_prices.py")
def charts_heard(times, opens, highs, lows, closes, *, ticks, decimals, limit, bar_seconds, pause_seconds):
    return chart_asked(times, opens, highs, lows, closes, ticks=ticks, decimals=decimals, limit=limit) if len(times) <= 100 else None


@answers(BARS, "charts", count=50)
def charts(draw, count):
    for _ in range(count):
        decimals = draw.randint(0, 4)
        rows = a_walk(draw, draw.randint(0, 40), decimals, missing=0)
        times, opens, highs, lows, closes = ([row[column] for row in rows] for column in range(5))
        yield chart_asked(times, opens, highs, lows, closes, ticks=draw.choice((0, 1, 2, 5, 10, 25)), decimals=decimals,
                          limit=draw.choice((0, 1, 5, 40, 10_000, 10_000)), updates=[row[9] for row in rows],
                          values=[round(draw.uniform(20_000, 30_000), 1) for _ in rows])


@heard(BARS, "samples", "src.admin.prices:sample_at", "tests/test_admin_prices.py")
def samples_asked(times, values, moments):
    from src.admin.prices import sample_at

    return {"times": list(times), "values": words(values), "moments": list(moments), "want": words(sample_at(times, values, moments))}


@answers(BARS, "samples", count=60)
def samples(draw, count):
    for _ in range(count):
        times = sorted(draw.sample(range(100, 400, 10), draw.randint(0, 12)))
        yield samples_asked(times, [round(draw.uniform(1, 9), 1) for _ in times], [draw.randrange(90, 410) for _ in range(6)] + times[:4])


# ── what was not recorded, and what Saxo did not quote ──

ZONES = ("Europe/Paris", "America/New_York", "UTC", "Asia/Kolkata", "Asia/Kathmandu")
# Days whose week has a change of the clocks, in Paris or in New York, among ordinary ones.
MONDAYS = tuple(datetime(*day, tzinfo=timezone.utc) for day in ((2026, 10, 12), (2026, 10, 23), (2026, 10, 30), (2027, 3, 12), (2027, 3, 26)))


def trading_hours(hours):
    """Whether a moment is trading time: a weekday, from one hour to another of a timezone."""
    name, first, last = hours
    zone = pytz.timezone(name)

    def trading(moment):
        local = moment.astimezone(zone)
        return local.weekday() < 5 and first <= local.hour < last

    return trading


def seconds_of(moment) -> float:
    return moment.timestamp()


def spans(stretches) -> str:
    return table((seconds_of(s["start"]), seconds_of(s["end"]), s["seconds"], s["reason"]) for s in stretches)


def gaps_asked(coverage, start, end, now, hours):
    """``coverage``: [first, last, feed_ok] of rows ten seconds apart, in seconds after ``start``."""
    from src.admin.prices import recording_gaps

    rows = [{"ts": start + timedelta(seconds=at), "feed_ok": ok} for first, last, ok in coverage for at in range(first, last + 1, 10)]
    found = recording_gaps(rows, start, end, trading_hours(hours), now)
    return {"coverage": table((first, last, int(ok)) for first, last, ok in coverage), "start": seconds_of(start), "end": seconds_of(end),
            "now": seconds_of(now), "hours": list(hours), "want": spans(found)}


def hours_of(is_trading_time):
    settings = is_trading_time.__self__
    return settings.market_timezone or settings.timezone, settings.trading_start_hour, settings.trading_end_hour


@heard(BARS, "gaps", "src.admin.prices:recording_gaps", "tests/test_admin_prices.py")
def gaps_heard(coverage, start, end, is_trading_time, now):
    held = []
    for row in coverage:
        at = int((row["ts"] - start).total_seconds())
        if held and held[-1][1] + 10 == at and held[-1][2] == row["feed_ok"]:
            held[-1][1] = at
        else:
            held.append([at, at, row["feed_ok"]])
    return gaps_asked(held, start, end, now, hours_of(is_trading_time))


@answers(BARS, "gaps", count=130)
def gaps(draw, count):
    for _ in range(count):
        start = draw.choice(MONDAYS) + timedelta(seconds=draw.choice((0, 3600 * draw.randrange(48), draw.randrange(200_000))))
        length = draw.choice((60, 900, 7200, 86_400, 172_800))
        coverage, at = [], draw.choice((0, 0, 10, 47, 7200, -30))
        while at < length + 60 and len(coverage) < 12:
            last = at + 10 * draw.choice((0, 1, 5, 90, 1000, 4000))
            coverage.append((at, last, draw.random() < 0.7))
            at = last + 10 * draw.choice((1, 1, 1, 2, 6, 100, 2000))
        end = start + timedelta(seconds=length)
        now = draw.choice((end + timedelta(days=3), end + timedelta(seconds=draw.choice((0, 5, 20, 20.5, 60))),
                           start + timedelta(seconds=draw.uniform(-100, length)), start + timedelta(seconds=20)))
        first = draw.choice((0, 7, 8, 15))
        yield gaps_asked(coverage, start, end, now, (draw.choice(ZONES), first, draw.choice((first, 16, 22, 24))))


def availability_asked(runs, turbos, gaps, silent, hours, zone):
    from src.admin.prices import availability

    found = availability(runs, turbos, gaps, trading_hours(hours), pytz.timezone(zone), silent)
    return {
        "runs": table(runs), "turbos": [[instrument, indice or ""] for instrument, indice in turbos.items()], "gaps": spans(gaps),
        "silent": table(silent), "hours": list(hours), "zone": zone,
        "want": [
            {
                "instrument": instrument, "figures": words(
                    one[name] for name in ("bars", "updates", "quoted_seconds", "missing_seconds", "holes", "hole_seconds", "stretch_count",
                                           "without_ask", "delayed_minutes", "frozen", "frozen_seconds")),
                "first": seconds_of(one["first_bar"]), "last": seconds_of(one["last_bar"]),
                "knocked_out": None if one["knocked_out_at"] is None else seconds_of(one["knocked_out_at"]),
                "stops": words(seconds_of(stop) for stop in one["stops"]), "stretches": spans(one["stretches"]),
                "frozen": spans(one["frozen_stretches"]), "issues": one["issues"],
            } for instrument, one in found.items()
        ],
    }


@heard(BARS, "availability", "src.admin.prices:availability", "tests/test_admin_prices.py")
def availability_heard(runs, turbos, gaps, is_trading_time, trading_timezone, silent):
    return availability_asked(runs, turbos, gaps, silent, hours_of(is_trading_time), trading_timezone.zone)


@answers(BARS, "availability", count=35)
def availabilities(draw, count):
    from src.admin.prices import Run, Silent, recording_gaps

    for _ in range(count):
        monday, days = draw.choice(MONDAYS), draw.randint(1, 3)
        hours = (draw.choice(ZONES[:3]), 8, draw.choice((12, 22)))
        turbos = {number: draw.choice(("us100", "us100", "dax", None)) for number in range(2, 2 + draw.randint(0, 5))}
        runs, silent = [], []
        for number in [1, *turbos]:
            at = 0
            for day in range(days):
                # In time order, as the database gives them: the bars of a long day may run into the next.
                at = max(at, int(monday.timestamp()) + 86_400 * day + draw.choice((21_600, 23_000, 36_000)))
                for _ in range(draw.choice((0, 1, 1, 2, 5, 30))):
                    last = at + 10 * draw.choice((0, 5, 60, 600, 690, 1500))
                    high = draw.choice((None, 8.0, 8.0, round(draw.uniform(1, 12), 2)))
                    runs.append(Run(number, at, last, (last - at) // 10 + 1, draw.randrange(500), draw.randrange(3), draw.choice((0, 0, 15)), high,
                                    draw.choice((None, 0.2, 0.0, 1.995, 2.0, 2.005, round(draw.uniform(0.1, 9), 2)))))
                    if draw.random() < 0.3:
                        silent.append(Silent(number, at, min(last, at + 10 * draw.choice((11, 12, 40))), 12))
                    at = last + 10 * draw.choice((1, 3, 4, 7, 60, 95, 800))
        start = monday
        rows = [{"ts": start + timedelta(seconds=at), "feed_ok": True} for at in range(0, 86_400 * days, 10)]
        for _ in range(draw.randint(0, 3)):  # the recorder's own gaps
            at = draw.randrange(0, len(rows) - 2)
            del rows[at:at + draw.choice((3, 40, 900))]
        found = recording_gaps(rows, start, start + timedelta(days=days), trading_hours(hours), start + timedelta(days=9))
        yield availability_asked(runs, turbos, found, silent, hours, draw.choice((hours[0], "Europe/Paris")))
        # One turbo ends its day about a quarter of an hour before another, the least that is a stop.
        noon = int(monday.timestamp()) + 43_200
        ends = [noon + 3000, noon + 3000 + draw.choice((890, 900, 910, 1000)), noon + 3000 - draw.choice((0, 900))]
        early = [Run(number, noon, end, (end - noon) // 10 + 1, 9, 0, 0, 8.0, 7.0) for number, end in enumerate(ends)]
        # The recorder may have heard nothing for a while in the middle of that quarter of an hour.
        deaf = recording_gaps(rows[:4_640 + draw.randrange(9)] + rows[4_650 + draw.randrange(9):], start, start + timedelta(days=days),
                              trading_hours(hours), start + timedelta(days=9))
        yield availability_asked(early, {0: "us100", 1: "us100", 2: draw.choice(("us100", "dax", None))}, draw.choice(([], deaf)), [], hours, "UTC")
