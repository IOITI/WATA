"""What a backtest's own packages must answer: its settings, the recorded turbos it reads its prices from."""

import asyncio
import dataclasses
import json
import math
from datetime import date, datetime, timedelta, timezone

from conformance.reference import answers
from conformance.reference.entries import differing, some_settings

SETTINGS = "internal/backtest/settings"
RECORDED = "internal/backtest/recorded"


@answers(SETTINGS, "read", count=20)
def read(draw, count):
    from src.backtest.settings import BacktestSettings, options

    for number in range(count):
        settings = some_settings(draw)
        file = json.loads(differing(settings))
        if draw.random() < 0.3:
            file["a_setting_of_later"] = 5
        back = BacktestSettings.from_dict(file)
        news = back.news_rule()
        yield {
            "file": json.dumps(file), "whole": json.dumps(back.to_dict()), "market_zone": back.market_zone(),
            "news": None if news is None else [list(news.events), news.minutes_before, news.minutes_after, news.minutes_after_fomc,
                                               news.flatten_minutes_before],
            "options": json.dumps(options(back)) if number < 2 else None,
        }


@answers(SETTINGS, "changes", count=120)
def changes(draw, count):
    from src.backtest.settings import FIELDS, BacktestSettings, InvalidSettings, with_changes

    def a_value(field):
        if draw.random() < 0.12:
            return draw.choice((None, True, "x", 3, -1.5, "25:00", "07:30\n", [1], {"a": 1}, 1e12, "next"))
        if field.kind == "boolean":
            return draw.random() < 0.5
        if field.kind == "time":
            return f"{draw.randint(0, 24):02d}:{draw.randint(0, 61):02d}"
        if field.kind == "choice":
            return draw.choice(field.choices)
        least, most = field.least, min(field.most, 5000)
        value = draw.choice((least, most, draw.uniform(least, most), draw.randint(int(least), int(most)), least - 1, field.most + 1))
        return draw.choice((value, float(value), int(value)))

    for _ in range(count):
        settings = some_settings(draw) if draw.random() < 0.5 else BacktestSettings()
        asked = {field.name: a_value(field) for field in draw.sample(FIELDS, draw.randint(0, 3))}
        if draw.random() < 0.05:
            asked["no_such_setting"] = 1
        if draw.random() < 0.3:
            name = draw.choice(FIELDS).name
            asked[name] = getattr(settings, name)
        case = {"file": differing(settings), "asked": json.dumps(asked), "refused": None, "whole": None, "kept": None, "before": None}
        try:
            changed, kept, before = with_changes(settings, asked)
            case |= {"whole": differing(changed), "kept": json.dumps(kept), "before": json.dumps(before)}
        except InvalidSettings as e:
            case["refused"] = str(e)
        yield case


def a_series(draw, start, length):
    """A turbo's bars: holes, quotes that stand still, asks missing."""
    from src.backtest.data import TurboRef, TurboSeries

    direction = draw.choice(("long", "short"))
    series = TurboSeries(TurboRef(draw.randint(1, 99), draw.choice((None, 5)), "MiniFuture", draw.choice((None, "A:xpar")), None, "Issuer",
                                  round(draw.uniform(20_000, 30_000), 1), direction, "EUR"))
    digits, bid, at = draw.choice((2, 2, 3, 4, 1)), round(draw.uniform(2, 12), 2), start + 10 * draw.randint(0, 5)
    for _ in range(length):
        opened = bid
        if draw.random() < 0.3:
            bid = max(0.01, round(bid + draw.uniform(-0.2, 0.2), digits))
        high, low = max(opened, bid), min(opened, bid)
        if draw.random() < 0.2:
            high = round(high + 0.02, digits)
        spread = round(draw.choice((0.01, 0.02, 0.03)), 2)
        asks = [None if draw.random() < 0.05 else round(value + spread, digits) for value in (opened, bid)]
        series.append(at, opened, high, low, bid, *asks, draw.choice((0, 0, 0, 0, 0, 15, None)))
        if draw.random() < 0.06:
            at += 10 * draw.randint(1, 40)
            if draw.random() < 0.5:
                bid = round(bid + 0.05, digits)
        at += 10
    return series


def bars_of(series):
    clean = lambda value: None if math.isnan(value) else value  # noqa: E731
    return [[series.ts[i], series.bid_open[i], series.bid_high[i], series.bid_low[i], series.bid_close[i], clean(series.ask_open[i]),
             clean(series.ask_close[i]), series.delayed[i]] for i in range(len(series))]


@answers(RECORDED, "series", count=40)
def series(draw, count):
    start = 1_792_000_000
    for _ in range(count):
        kept = a_series(draw, start, draw.choice((0, 1, 2, 12, 60)))
        asked = []
        for _ in range(12):
            boundary = start + 10 * draw.randint(-3, 150)
            quote, later, change = kept.quote_at(boundary), kept.next_quote(boundary), kept.last_change(boundary)
            price = round(draw.uniform(0, 15), draw.choice((2, 5, 7)))
            asked.append({
                "boundary": boundary, "from": kept.first_from(boundary), "quote": quote, "next": later, "change": change,
                "alive": kept.alive_at(boundary), "price": price, "below": kept.tick_at_or_below(price),
            })
        yield {"bars": bars_of(kept), "decimals": kept.decimals, "high": kept.day_high(), "changed": [kept.changed(i) for i in range(len(kept))],
               "inside": [kept.changed_inside(i) for i in range(len(kept))], "asked": asked}


@answers(RECORDED, "day", count=10)
def days(draw, count):
    """A day of a few turbos: what the recorder listened to, by its own account or by the bars."""
    from src.backtest.data import DayData, sort_turbos

    for _ in range(count):
        start = 1_792_000_000 - 1_792_000_000 % 86_400
        turbos = {}
        for number in range(draw.randint(0, 5)):
            one = a_series(draw, start + 10 * draw.randint(0, 30), draw.choice((0, 1, 40)))
            one.ref = dataclasses.replace(one.ref, instrument_id=number, barrier=draw.choice((one.ref.barrier, 25_000.0)))
            turbos.setdefault(one.ref.direction, []).append(one)
        listened = None if draw.random() < 0.5 else {start + 10 * place for place in range(200) if draw.random() < 0.7}
        given = [series for side in turbos.values() for series in side]
        day = DayData(day=date(2026, 10, 14), start=start, end=start + 3000, indice="us100", turbos=sort_turbos(turbos), covered=listened)
        first, last = day.span()
        spans = [(start + 10 * draw.randint(0, 100), start + 10 * draw.randint(50, 290)) for _ in range(4)]
        yield {
            "start": start, "end": start + 3000,
            "turbos": [{"id": one.ref.instrument_id, "level": one.ref.barrier, "direction": one.ref.direction, "bars": bars_of(one)} for one in given],
            "listened": None if listened is None else sorted(listened),
            "long": [one.ref.instrument_id for one in day.turbos.get("long", [])], "short": [one.ref.instrument_id for one in day.turbos.get("short", [])],
            "minutes": day.recorded_minutes(), "first": first, "last": last,
            "heard": [day.is_covered(boundary) for boundary in range(start - 10, start + 3010, 10)],
            "shares": [[low, high, day.covered_share(low, high)] for low, high in spans],
        }


class OneAsset:
    """The rows of an asset, whatever it is asked for."""

    def __init__(self, rows):
        self._rows = rows

    async def rows(self, provider, key, start, end):
        return self._rows, None


@answers(RECORDED, "index", count=30)
def index(draw, count):
    from src.backtest.data import index_series
    from src.backtest.run import _asset_series

    for _ in range(count):
        start, rows, level = 1_792_000_000, [], 25_000.0
        for place in range(draw.choice((0, 1, 40))):
            if draw.random() < 0.15:
                continue
            level = round(level + draw.uniform(-30, 30), 1)
            bids = [level, level + 5, level - 5, round(level + draw.uniform(-5, 5), 1)]
            asks = [None if draw.random() < 0.05 else bid + 1.4 for bid in bids]
            if draw.random() < 0.05:
                bids[1] = None
            if draw.random() < 0.05:
                bids[3] = None
            rows.append([start + 10 * place, *bids, *asks, draw.choice((0, 3, 9))])
        chart = {"asset": {"provider": "saxo", "key": "1"}, "side": draw.choice(("bid", "ask"))}
        asset = asyncio.run(_asset_series(OneAsset(rows), chart, start, start + 400))
        kept = index_series(rows)
        asked = []
        for _ in range(10):
            moment = start + draw.choice((draw.randint(-20, 500), round(draw.uniform(-20, 500), 3)))
            boundary, until, knock = start + 10 * draw.randint(0, 42), moment + draw.choice((0, 50, 400)), round(level + draw.uniform(-90, 90), 1)
            place = kept.bar_at(boundary)
            asked.append({
                "moment": float(moment), "level": kept.level_at(moment), "asset": asset.at(moment), "boundary": boundary,
                "middle": None if place is None else kept.middle(place), "until": float(until), "knock": knock,
                "long": kept.crossing(moment, until, knock, "long"), "short": kept.crossing(moment, until, knock, "short"),
            })
        yield {"rows": rows, "side": chart["side"], "closes": len(asset.ts), "bars": len(kept), "asked": asked}


@answers(RECORDED, "moments", count=60)
def moments(draw, count):
    from src.backtest.clock import TradingClock, ceil10, utc_iso

    for _ in range(count):
        moment = draw.choice((1_792_000_000, 1_792_000_000.0, 1_792_000_000 + round(draw.uniform(0, 1e6), draw.choice((0, 1, 3, 7)))))
        zone = draw.choice(("Europe/Paris", "America/New_York", "UTC"))
        day = date(2026, 10, 20) + timedelta(days=draw.randint(0, 200))
        yield {"moment": float(moment), "boundary": ceil10(moment), "utc": utc_iso(moment), "zone": zone, "day": day.isoformat(),
               "bounds": list(TradingClock(zone).day_bounds(day))}
