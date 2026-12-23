"""What ``internal/backtest`` and its sweeps must answer: where a run's signals come from, the entries at random it is set against."""

import json
from datetime import date, datetime, timedelta, timezone

from conformance import markets
from conformance.reference import answers
from conformance.reference.accounts import FIRST_DAYS, recorded_day, short, some_samples, trading_settings, turbos_asked
from conformance.reference.entries import differing, some_settings

BACKTEST = "internal/backtest"
SWEEP = "internal/backtest/sweep"

START = 1_792_540_800  # a midnight of October 2026, UTC


def said(events):
    """Signals on their way to the trader, as a question holds them."""
    return [[one.id, one.source, one.action, float(one.arrived_at), float(one.alert_at), one.indice,
             None if one.confidence is None else float(one.confidence), json.dumps(one.detail)] for one in events]


def a_time(draw, seconds):
    """A moment as a row may hold it: a text with or without its zone, a number, nothing, or no date at all."""
    if draw.random() < 0.08:
        return draw.choice((None, "", "yesterday", 0, 0.0, "2026-13-01T00:00:00Z"))
    at = datetime.fromtimestamp(seconds, timezone.utc)
    return draw.choice((
        at.strftime("%Y-%m-%dT%H:%M:%SZ"), at.isoformat(), at.isoformat(" "), at.replace(tzinfo=None).isoformat(), int(seconds), round(seconds, 3),
        at.astimezone(timezone(timedelta(hours=2))).isoformat(), at.strftime("%Y-%m-%dT%H:%M:%S.%f+00:00"),
    ))


def an_action(draw):
    return draw.choice(("long", "short", "close-position", "close-long", "close-short", "daily_stats", None))


@answers(BACKTEST, "received", count=40)
def received(draw, count):
    from src.backtest.settings import BacktestSettings
    from src.backtest.signals import journal_signals

    for _ in range(count):
        rows = []
        for number in range(draw.randint(0, 9)):
            at = START + draw.choice((draw.randint(-4000, 90_000), round(draw.uniform(0, 86_400), 6)))
            row = {"signal_uuid": f"u{number}", "action": an_action(draw), "indice": draw.choice(("us100", "us100", "us100", "dax", None, "", "n/a")),
                   "signal_timestamp": a_time(draw, at - 60), "received_timestamp": a_time(draw, at), "decided_at": a_time(draw, at + 1),
                   "confidence": draw.choice((None, 0.5, 1, "0.4", True)), "outcome": draw.choice(("executed", "refused", None)), "reason": "é 'x'"}
            for name in draw.sample(sorted(row), draw.choice((0, 0, 1, 3))):
                del row[name]
            rows.append(row)
        delay = draw.choice((0.0, 0.3, 2))
        events = journal_signals(rows, "us100", BacktestSettings(signal_delay_seconds=delay), START, START + 86_400)
        yield {"rows": json.dumps(rows), "delay": float(delay), "start": START, "end": START + 86_400, "events": said(events)}


@answers(BACKTEST, "raised", count=40)
def raised(draw, count):
    from src.backtest.settings import BacktestSettings
    from src.backtest.signals import raised_signals

    for _ in range(count):
        rows = []
        for number in range(draw.randint(0, 9)):
            at = START + draw.choice((draw.randint(-4000, 90_000), round(draw.uniform(0, 86_400), 6), 3600))
            row = {"id": draw.randint(1, 9), "action": an_action(draw), "raised_at": a_time(draw, at), "bar_time": a_time(draw, at - 60),
                   "bar_closed_at": a_time(draw, at - 1), "alert_title": "Croisé ↑", "alert_message": draw.choice((None, "{}")),
                   "mode": draw.choice(("live", "shadow")), "confidence": draw.choice((None, 0.5, 1, "0.4", False))}
            for name in draw.sample(sorted(row), draw.choice((0, 0, 1, 3))):
                del row[name]
            rows.append(row)
        delay = draw.choice((0.0, 0.3, 2))
        events = raised_signals(rows, "us100", BacktestSettings(signal_delay_seconds=delay), START, START + 86_400)
        yield {"rows": json.dumps(rows), "delay": float(delay), "start": START, "end": START + 86_400, "events": said(events)}


@answers(BACKTEST, "closes", count=30)
def closes(draw, count):
    from src.backtest.clock import TradingClock, days_between
    from src.backtest.signals import by_day, closing_signals
    from src.backtest.simulator import us_market_calendar

    for _ in range(count):
        settings, first = some_settings(draw), draw.choice(FIRST_DAYS) + timedelta(days=draw.randint(-5, 5))
        days = days_between(first, first + timedelta(days=draw.randint(0, 9)))
        clock = TradingClock(settings.timezone)
        try:
            events = closing_signals(days, settings, clock, first_id=7, market_calendar=us_market_calendar())
        except ValueError:
            continue  # an hour of close that is none, which the settings refuse
        yield {"settings": differing(settings), "days": [day.isoformat() for day in days], "events": said(events),
               "by_day": {day: [event.id for event in found] for day, found in by_day(events, clock).items()}}


@answers(BACKTEST, "random", count=4)
def random(draw, count):
    """The days traded again with entries at random."""
    from src.backtest.baseline import Baseline, entry_hours, entry_moments, random_entries
    from src.backtest.clock import TradingClock
    from src.backtest.simulator import SignalEvent

    for number in range(count):
        settings = trading_settings(draw)
        clock, first = TradingClock(settings.timezone), draw.choice((*FIRST_DAYS, date(2026, 10, 25), date(2027, 3, 28)))
        days, level, hour = [], round(draw.uniform(24_000, 26_000), 1), draw.choice((1, 8, 14, 20))
        for later in range(draw.choice((1, 2))):
            days.append(markets.a_day(draw, first + timedelta(days=later), settings.timezone, hour=hour, minutes=draw.choice((20, 60)), level=level,
                                      turbos=draw.choice((0, 2, 6)), trouble=draw.choice((1, 5))))
        opened = days[0].index[0][0] if days[0].index else days[0].start
        events = [SignalEvent(id=place, source="pine", action=an_action(draw) or "long", arrived_at=opened + draw.uniform(0, 3500), alert_at=0.0, indice="us100")
                  for place in range(draw.randint(0, 6))]
        hours, seed, repetitions = entry_hours(events, clock), draw.randint(1, 3), draw.choice((0, 3, 5))
        samples = some_samples(draw) if settings.execution == "measured" else None
        asked, baseline = [], Baseline(settings, clock, repetitions, seed, hours, samples=samples)
        for day in days:
            recorded, entries = recorded_day(day, True, True), draw.choice((0, 1, 3, 9))
            moments = entry_moments(recorded, hours, clock) if hours else []
            baseline.run_day(recorded, entries, [])
            asked.append({
                "day": day.day.isoformat(), "start": day.start, "end": day.end, "index": short(day.index), "with_index": True, "with_asset": True,
                "listened": None if day.listened is None else short(sorted(day.listened)), "turbos": turbos_asked(day), "events": [],
                "entries": entries, "moments": short(moments), "drawn": said(random_entries(recorded, moments, entries, seed, 2, first_id=1_000_000)),
            })
        baseline.finish()
        kept = draw.sample([day.day.isoformat() for day in days], draw.randint(0, len(days)))
        yield {
            "settings": differing(settings), "samples": {name: [float(one) for one in values] for name, values in (samples or {}).items()},
            "events": said(events), "hours": None if hours is None else list(hours), "seed": seed, "repetitions": repetitions, "days": asked,
            "tested": kept, "totals": [float(total) for total in baseline.totals(set(kept))], "trades": baseline.trades(),
            "entries": baseline.entries if baseline.simulators else 0,
        }


@answers(SWEEP, "axes", count=250)
def axes(draw, count):
    from src.backtest.sweep import InvalidSweep, cell_inputs, cells_of, checked_axes

    values = (1, 1.0, 2, 0.5, True, "a", "it's", None, "é", 10, 3)
    for _ in range(count):
        asked = []
        for _ in range(draw.choice((0, 1, 1, 2, 2, 2, 3))):
            kind = draw.choice(("setting", "input", "input", "setting", "other"))
            name = draw.choice(("stoploss_percent", "order_seconds", "slippage")) if kind == "setting" else draw.choice(("in_0", "in_1", "in_2"))
            if draw.random() < 0.05:
                name = draw.choice((None, 5, "no_such"))
            tried = draw.sample(values, draw.choice((0, 1, 2, 3, 4, 9)))
            if draw.random() < 0.2:
                tried = [draw.randint(1, 40) for _ in range(draw.choice((2, 8, 12, 13)))]
            if draw.random() < 0.05:
                tried = draw.choice((None, "ab"))
            asked.append({"kind": kind, "name": name, "values": tried})
        whole = asked if draw.random() < 0.97 else draw.choice((None, {}, "axes"))
        known = draw.choice((None, {"in_0", "in_1"}, {"in_0", "in_1", "in_2"}, {"in_0", "in_1", "in_2"}))
        case = {"asked": json.dumps(whole), "known": None if known is None else sorted(known), "refused": None, "cells": None, "input_sets": None}
        try:
            checked = checked_axes(whole, inputs_known=known)
        except InvalidSweep as e:
            case["refused"] = str(e)
        else:
            cells = cells_of(checked)
            case |= {"cells": json.dumps(cells), "input_sets": json.dumps(sorted({cell_inputs(checked, cell) for cell in cells}, key=repr))}
        yield case


@answers(SWEEP, "cells", count=60)
def cells(draw, count):
    """What a combination makes of a run's settings."""
    from src.backtest.sweep import Axis, InvalidSweep, cell_settings

    for _ in range(count):
        settings = some_settings(draw)
        axis = [Axis("setting", name, ()) for name in draw.sample(("stoploss_percent", "order_seconds", "turbo_min_price", "trading_start_hour"), 2)]
        axis[draw.randrange(2)] = draw.choice((Axis("input", "in_0", ()), axis[0]))
        if axis[0].name == axis[1].name:
            axis = axis[:1]
        values = tuple(draw.choice((-7, 3, 5.5, 12, "x")) for _ in axis)
        case = {"settings": differing(settings), "axes": [[one.kind, one.name] for one in axis], "values": json.dumps(values), "changed": None, "refused": None}
        try:
            case["changed"] = differing(cell_settings(settings, axis, values))
        except InvalidSweep as e:
            case["refused"] = str(e)
        yield case


@answers(SWEEP, "held_out", count=60)
def held_out(draw, count):
    from src.backtest.sweep import held_out_from

    for number in range(count):
        days = [(date(2026, 10, 1) + timedelta(days=place)).isoformat() for place in range(number // 2)]
        share = draw.choice((0.1, 0.3, 0.5, round(draw.uniform(0.1, 0.5), 2)))
        yield {"days": days, "share": share, "from": held_out_from(days, share)}
