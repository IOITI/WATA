"""What ``internal/backtest/simulated`` must answer: an account that trades made-up days, signal by signal."""

import dataclasses
import json
from datetime import date, timedelta

from conformance import markets
from conformance.reference import answers
from conformance.reference.entries import differing, some_settings

SIMULATED = "internal/backtest/simulated"
# From a day with releases in its session, an early close, the days around a change of the clocks, or nothing.
FIRST_DAYS = (date(2026, 12, 9), date(2026, 11, 26), date(2026, 10, 23), date(2026, 11, 3), date(2026, 11, 16), date(2027, 1, 4))


def trading_settings(draw):
    """The settings of a run that has something to do: the hours wide, the exits near, everything switched on by turns."""
    settings = some_settings(draw)
    calm = draw.random() < 0.8
    return dataclasses.replace(
        settings,
        **({"trading_start_hour": 0, "trading_end_hour": 24, "risky_start_hour": 23, "risky_start_minute": 50, "closed_dates": (),
            "allowed_indices": ("us100",), "max_signal_age_seconds": 3600, "min_confidence": draw.choice((0.0, 0.0, 0.5)), "max_day_loss": -60, "no_entry_above_day_profit": draw.choice((4, 40)), "max_trades_per_day": 0,
            "cooldown_after_loss_minutes": draw.choice((0, 0, 3)), "max_consecutive_losses": draw.choice((0, 0, 0, 3)),
            "pause_below_balance_eur": draw.choice((0, 0, 0, 40.0)), "pause_after_drawdown_percent": draw.choice((0, 0, 0, 35)),
            "max_drawdown_from_day_best_percent": 0} if calm else {}),
        stoploss_percent=draw.choice((-2, -5, -7.5, -15)), max_profit_percent=draw.choice((3, 8.5, 60)), day_profit_target=draw.choice((2.5, 8, 90)),
        funds_percent=draw.choice((100, 100, 98.5, 40)), reserve_cash_percent=draw.choice((0, 0, 0, 5, 30)),
        wait_for_fresh_quote=draw.random() < 0.6, index_between_quotes=draw.random() < 0.6, index_epic=draw.choice(("US100", "US100", "")),
        close_on_refused_entry=draw.random() < 0.6, turbo_min_price=draw.choice((0, 0, 1, 4)), turbo_max_price=draw.choice((9, 15.0, 30)),
        max_spread_percent=draw.choice((0.0, 0.0, 1, 0.35)), funds_retry_percent=draw.choice((0.0, 4, 1.5)), funds_retries=draw.choice((0, 2, 3)),
        capital=draw.choice((9.5, 21.82, 60.0, 100, 1000.0, 25_000.0)), execution=draw.choice(("fixed", "fixed", "measured")),
        signal_delay_seconds=draw.choice((0.0, 0.3, 3)), order_seconds=draw.choice((0.0, 0.3, 1, 12.5)), close_wait_seconds=draw.choice((0, 0.5, 7.0)),
        stop_fill=draw.choice(("worst", "level")), fill_price=draw.choice(("standing", "next", "next")), slippage=draw.choice((0.0, 0.0, 0.01, 0.024)),
        exit_slippage_percent=draw.choice((0.0, 0.1, 1)), fill_noise_percent=draw.choice((0.0, 0.0, 0.0, 0.5)), fill_noise_seed=draw.randint(1, 4),
        commission_per_order=draw.choice((0.0, 0.0, 1, 0.35)), commission_percent=draw.choice((0.0, 0.0, 0.08)),
    )


def some_samples(draw):
    """What WATA's own orders would have taken and cost: with and without the measures against the quote at the fill."""
    prices = lambda low, high, count: [draw.choice((0, 0.0, round(draw.uniform(low, high), 4))) for _ in range(count)]  # noqa: E731
    samples = {"order_seconds": prices(-0.2, 9, draw.randint(10, 30)), "slippage_buy": prices(-0.1, 0.2, 12), "slippage_sell": prices(-0.1, 0.2, 11)}
    if draw.random() < 0.7:
        few = draw.choice((0, 3, 12))
        samples |= {"slippage_buy_next": prices(-0.02, 0.04, 14), "slippage_sell_next": prices(-0.02, 0.05, 12 - few + 10), "slippage_exit": prices(-0.01, 0.03, few)}
    return samples


def some_events(draw, day, settings, first_id, held):
    """
    Signals through a day: entries, closes, some that come together, some old, some of another index, one of no kind.
    ``held``: a few entries alone, whose positions are left to the monitor.
    """
    from src.backtest.simulator import SignalEvent

    moments = day.moments
    # While an order is on its way, or the moment it is over.
    near = (0.0, draw.uniform(0, 4), settings.order_seconds, settings.order_seconds + settings.close_wait_seconds, 2 * settings.order_seconds)
    events, at = [], 0.0
    for number in range(draw.choice((1, 2, 3) if held else (0, 2, 8, 20)) if moments else 0):
        at = at + draw.choice(near) if at and draw.random() < 0.3 else draw.choice(moments) + draw.choice((0.0, draw.uniform(0, 10)))
        action = draw.choice(("long", "short", "long", "short", "long", "short", "close-position", "close-long", "close-short"))
        if held:
            action, at = action if action in ("long", "short") else "long", draw.choice(moments[:len(moments) // 2 + 1])
        elif draw.random() < 0.01:
            action = "buy"
        alert = at - settings.signal_delay_seconds
        if events and draw.random() < 0.3:
            alert = events[-1].alert_at  # of the same bar as the one before
        elif draw.random() < 0.04:
            alert -= 4000
        events.append(SignalEvent(
            id=first_id + number, source="pine", action=action, arrived_at=at, alert_at=alert, indice="us100" if held or draw.random() < 0.95 else "dax",
            confidence=draw.choice((None, None, 0.3, 0.6, 0.9, 1.0)), detail={"bar_time": "2026-12-09T10:00:00Z", "note": None} if draw.random() < 0.3 else {},
        ))
    draw.shuffle(events)
    return events


def short(rows):
    """Many numbers in one text: Python writes each so that the same one is read back."""
    return json.dumps(rows, separators=(",", ":"))


def recorded_day(day, with_index, with_asset):
    """A made-up day as a run reads it."""
    from src.backtest.data import AssetSeries, DayData, TurboRef, TurboSeries, index_series, sort_turbos

    turbos = {}
    for one in day.turbos:
        series = TurboSeries(TurboRef(one.id, 1000 + one.id, "MiniFuture", one.symbol, None, one.issuer, one.level, one.direction, "EUR"))
        for bar in one.bars:
            series.append(*bar)
        turbos.setdefault(one.direction, []).append(series)
    asset = AssetSeries()
    for row in day.index:
        asset.ts.append(row[0])
        asset.close.append(row[4])
    return DayData(day=day.day, start=day.start, end=day.end, indice="us100", turbos=sort_turbos(turbos), covered=day.listened,
                   asset=asset if with_asset else None, index=index_series(day.index) if with_index else None)


def turbos_asked(day):
    return [{"id": one.id, "direction": one.direction, "level": float(one.level), "symbol": one.symbol, "issuer": one.issuer, "bars": short(one.bars)}
            for one in day.turbos]


def traded(draw, settings, days, samples, seed, held):
    from src.backtest.clock import TradingClock
    from src.backtest.execution import fills_for
    from src.backtest.simulator import Simulator

    account = Simulator(settings, TradingClock(settings.timezone), fills=fills_for(settings, samples, seed))
    asked, first_id = [], 1
    for day in days:
        with_index, with_asset = draw.random() < (0.6 if held else 0.85), draw.random() < 0.8
        recorded = recorded_day(day, with_index, with_asset)
        events = some_events(draw, day, settings, first_id, held)
        first_id += len(events)
        account.run_day(recorded, events)
        asked.append({
            "day": day.day.isoformat(), "start": day.start, "end": day.end, "index": short(day.index), "with_index": with_index, "with_asset": with_asset,
            "listened": None if day.listened is None else short(sorted(day.listened)),
            "turbos": turbos_asked(day),
            "events": [{"id": one.id, "action": one.action, "arrived": float(one.arrived_at), "alert": float(one.alert_at), "indice": one.indice,
                        "confidence": one.confidence, "detail": json.dumps(one.detail)} for one in events],
        })
    account.finish()
    return account, asked


def gap_day(zone, *, until=1800, moves=(), quotes=(), holes=(), unheard=()):
    """
    A day from 14:00 by the run's clock: the index at 25,000 and one long turbo of level 24,000 quoted 8.70, each changed
    at the seconds said. ``holes``: from and until, the turbo not quoted. ``unheard``: the recorder not listening.
    """
    day = date(2026, 12, 10)  # the CPI is at 14:30 in Paris
    start, end = markets.day_bounds(day, zone)
    opens = start + 14 * 3600
    index, bars, level, bid = [], [], 25_000.0, 8.7
    moves, quotes = dict(moves), dict(quotes)
    for second in range(0, until, markets.STEP):
        level = moves.get(second, level)
        standing, bid = bid, quotes.get(second, bid)
        ts = opens + second
        index.append((ts, level, level, level, level, level + 1.4, level + 1.4, level + 1.4, level + 1.4, 9))
        if not any(begins <= second < ends for begins, ends in holes):
            opened = standing if second not in quotes else bid
            bars.append((ts, opened, max(opened, bid), min(opened, bid), bid, round(opened + 0.02, 3), round(bid + 0.02, 3), 0))
    listened = {opens + second for second in range(0, until, markets.STEP) if not any(begins <= second < ends for begins, ends in unheard)}
    turbo = markets.Turbo(1, "long", 24_000.0, "T1:xpar", "Issuer A", bars)
    return markets.Day(day, start, end, index, [turbo], listened, [opens + second for second in range(0, until, markets.STEP)])


def gap_cases():
    """What the made-up days seldom do, one at a time: each with its settings, its day, its signals and WATA's measures."""
    from src.backtest.settings import BacktestSettings

    base = BacktestSettings(
        trading_start_hour=0, trading_end_hour=24, risky_start_hour=23, risky_start_minute=50, max_signal_age_seconds=3600, stoploss_percent=-5,
        max_profit_percent=60, day_profit_target=90, max_day_loss=-99, turbo_min_price=0, turbo_max_price=30, capital=1000.0, order_seconds=1,
        close_position_time="21:55", index_epic="US100", stop_fill="worst", fill_price="next",
    )
    between = dataclasses.replace(base, index_between_quotes=True)
    changed = {100: 8.71}  # the last quote before the holes below
    long = ((15, "long"),)
    zone = base.timezone
    for dropped in (150, 250):  # within 90 s of the last quote, and past it
        yield between, gap_day(zone, quotes=changed, holes=((110, 600),), moves={dropped: 24_900.0}), long, None
    flat = dataclasses.replace(base, news_window=True, news_flatten_minutes_before=5)
    yield flat, gap_day(zone, until=2400, holes=((1200, 2100),)), long, None
    yield dataclasses.replace(base, trading_start_hour=14, trading_end_hour=15), gap_day(zone, until=3600, unheard=((600, 900),)), long, None
    waiting = dataclasses.replace(between, wait_for_fresh_quote=True)
    yield waiting, gap_day(zone, moves={30: 24_900.0}, quotes={400: 8.71}), long, None
    guarded = dataclasses.replace(base, capital=100.0, stoploss_percent=-99, pause_after_drawdown_percent=35)
    yield guarded, gap_day(zone, quotes={200: 3.0}), long + ((300, "short"),), None
    # Measures from before those against the quote at the fill: an order is drawn against the quote standing when it left.
    samples = {"order_seconds": [12.0] * 10, "slippage_buy": [0.01] * 12, "slippage_sell": [0.02] * 11}
    measured = dataclasses.replace(base, execution="measured", stoploss_percent=-99)
    rising = {second: round(8.7 + second / 1000, 3) for second in range(0, 600, 10)}
    yield measured, gap_day(zone, quotes=rising), long + ((300, "close-long"),), samples
    short_of = dataclasses.replace(measured, capital=100.0, funds_retry_percent=4.0, funds_retries=2)
    yield short_of, gap_day(zone, quotes={30: 9.0}), long, samples | {"slippage_buy": [1.5] * 12}


def gap_account(settings, day, signals, samples):
    from src.backtest.clock import TradingClock
    from src.backtest.execution import fills_for
    from src.backtest.simulator import SignalEvent, Simulator

    account = Simulator(settings, TradingClock(settings.timezone), fills=fills_for(settings, samples, "1:run"))
    events = [SignalEvent(id=number + 1, source="pine", action=action, arrived_at=float(day.moments[0] + second), alert_at=float(day.moments[0] + second),
                          indice="us100", confidence=None, detail={}) for number, (second, action) in enumerate(signals)]
    account.run_day(recorded_day(day, True, True), events)
    account.finish()
    return account, {
        "day": day.day.isoformat(), "start": day.start, "end": day.end, "index": short(day.index), "with_index": True, "with_asset": True,
        "listened": short(sorted(day.listened)), "turbos": turbos_asked(day),
        "events": [{"id": one.id, "action": one.action, "arrived": one.arrived_at, "alert": one.alert_at, "indice": one.indice,
                    "confidence": one.confidence, "detail": json.dumps(one.detail)} for one in events],
    }


def answered(settings, samples, seed, asked, account):
    for trade in account.trades:
        trade |= {"minutes_after_open": 0, "session_part": ""}  # the run's to say
    for record in account.days:
        record |= {"strategy_bars": None, "regime": None}
    measured = {name: [float(one) for one in values] for name, values in (samples or {}).items()}
    return {"settings": differing(settings), "samples": measured, "seed": seed, "days": asked,
            "signals": [json.dumps(one) for one in account.signals], "trades": [json.dumps(one) for one in account.trades],
            "kept": [json.dumps(one) for one in account.days]}


@answers(SIMULATED, "gaps", count=1)
def gaps(draw, count):
    """Holes, a release, a part of a day, measures of before: the cases of WATA's own tests, whatever the seed."""
    for settings, day, signals, samples in gap_cases():
        account, asked = gap_account(settings, day, signals, samples)
        yield answered(settings, samples, "1:run", [asked], account)


@answers(SIMULATED, "account", count=5)
def account(draw, count):
    for number in range(count):
        settings, first = trading_settings(draw), draw.choice(FIRST_DAYS)
        level, hour = round(draw.uniform(24_000, 26_000), 1), draw.choice((8, 13, 14, 15, 20))
        # Five kinds by turns: anything, the day of a release, turbos knocked out or no longer recorded, a few euros and
        # prices that leap, quotes that stand still.
        turn = number % 5
        if turn == 1:
            # A day of the CPI, at 8:30 in New York, half an hour or so after the first signal can come.
            first, hour = date(2026, 12, 10), {"Europe/Paris": 14, "America/New_York": 8, "UTC": 13}[settings.timezone]
            settings = dataclasses.replace(settings, news_window=True, news_cpi=True, news_flatten_minutes_before=draw.choice((0, 5, 12, 25)),
                                           news_minutes_before=draw.choice((2, 5)), day_profit_target=90, stoploss_percent=-15)
        lost, leaps, still = turn == 2, turn == 3, turn == 4
        held = lost or not leaps and not still and draw.random() < 0.5
        if held:
            settings = dataclasses.replace(settings, stoploss_percent=draw.choice((-7.5, -30, -99, -99.9)), max_profit_percent=60, max_spread_percent=0.0,
                                           day_profit_target=draw.choice((8, 90)), turbo_min_price=0, min_confidence=0.0, closed_dates=())
        if lost:
            settings = dataclasses.replace(settings, stoploss_percent=-99.9, day_profit_target=90, capital=1000.0, news_window=False, index_epic=draw.choice(("", "US100")))
        if leaps:
            settings = dataclasses.replace(settings, capital=draw.choice((5, 7.5, 9.5, 14.0)), funds_retry_percent=draw.choice((4, 10)), funds_retries=draw.choice((2, 3)),
                                           order_seconds=draw.choice((12.5, 20)), turbo_min_price=0, max_spread_percent=0.0, funds_percent=100, reserve_cash_percent=0)
        if still:
            settings = dataclasses.replace(settings, index_epic="US100", max_spread_percent=0.0, turbo_min_price=0, capital=1000.0)
        troubles = {2: (markets.FALLS, markets.LOST), 3: (markets.LEAPS,), 4: (markets.STILL, markets.AWAY)}
        days = markets.some_days(
            draw, first, settings.timezone, draw.choice((1, 2, 3)), hour=hour, minutes=draw.choice((10, 25, 60) if count < 10 else (15, 60, 120)),
            level=level, turbos=6 if lost else draw.choice((0, 2, 6, 6, 9, 9, 24)),
            troubles=troubles.get(turn) or (markets.TROUBLES if held else (markets.USUAL, *markets.TROUBLES)),
        )
        samples = some_samples(draw) if settings.execution == "measured" else None
        seed = f"{draw.randint(1, 5)}:run"
        kept, asked = traded(draw, settings, days, samples, seed, held)
        yield answered(settings, samples, seed, asked, kept)


@answers(SIMULATED, "store", count=60)
def store(draw, count):
    """What a busy trader reads of the signals that came meanwhile."""
    from src.backtest.simulator import SignalEvent, stored

    for _ in range(count):
        events, moment = [], 1_797_000_000.0
        for number in range(draw.choice((1, 2, 3, 5, 9))):
            moment += draw.choice((0.0, 0.0, 0.4, 3.0))
            events.append(SignalEvent(
                id=number + 1, source="journal", arrived_at=moment, alert_at=float(draw.choice((1_796_999_940, 1_796_999_940, 1_796_999_880, 1_797_000_000))),
                action=draw.choice(("long", "short", "close-position", "close-position", "close-long")), indice=draw.choice(("us100", "us100", "us100", "dax")),
                confidence=None, detail={},
            ))
        yield {"events": [{"id": one.id, "action": one.action, "arrived": one.arrived_at, "alert": one.alert_at, "indice": one.indice} for one in events],
               "kept": [one.id for one in stored(events)]}


@answers(SIMULATED, "choice", count=36)
def choice(draw, count):
    """The turbo an entry buys among more than the trader looks at, some without a quote, an ask or a market."""
    from src.backtest.selection import select_turbo

    day = date(2026, 12, 9)
    boundary = markets.day_bounds(day, "Europe/Paris")[0] + 15 * 3600
    for _ in range(count):
        level, late = 25_000.0, draw.choice((0.0, 0.0, 0.2, 1.0))
        turbos = []
        for number in range(draw.choice((0, 1, 3, 20, 45))):
            direction = draw.choice(("long", "long", "long", "short"))
            away = draw.choice((60, 150, 400, 700, 700.5, 1500))
            one = markets.a_turbo(draw, number + 1, direction, level - away if direction == "long" else level + away)
            first = round(away * markets.EUROS_A_POINT + draw.choice((0, 0, 0.01)), 2)
            for at in range(boundary - 20, boundary + 20, 10):
                bid = draw.choice((first, first, first, 0, 0.0)) if draw.random() < 0.1 else first
                ask = draw.choice((None, 0.0, 0)) if draw.random() < 0.1 else round(bid + draw.choice((0.01, 0.02, 0.3)), 3)
                if draw.random() < 0.9:
                    one.bars.append((at, bid, bid, bid, bid, ask, ask, 15 if draw.random() < late else 0))
            if one.bars:
                turbos.append(one)
        listened = draw.choice((None, {boundary}, {boundary}, {boundary}, set()))
        made = markets.Day(day, *markets.day_bounds(day, "Europe/Paris"), [], turbos, listened)
        (low, high), spread = draw.choice(((0, 30), (4, 15.0), (5.5, 6.5), (4.0, 7))), draw.choice((None, 0.0, 1.5, 0.05))
        wanted = draw.choice(("long", "long", "short"))
        found = select_turbo(recorded_day(made, False, False), wanted, boundary, low, high, spread)
        asked = {"day": {"day": day.isoformat(), "start": made.start, "end": made.end, "index": "[]", "with_index": False, "with_asset": False,
                         "listened": None if listened is None else short(sorted(listened)), "turbos": turbos_asked(made)},
                 "direction": wanted, "boundary": boundary, "range": json.dumps([low, high]), "spread": None if spread is None else float(spread)}
        if hasattr(found, "series"):
            answer = {"chosen": found.series.ref.instrument_id, "bid": float(found.bid), "ask": float(found.ask), "failed": None}
        else:
            answer = {"chosen": None, "bid": 0.0, "ask": 0.0, "failed": [found.fate, found.rule, found.reason]}
        yield {**asked, **answer, "candidates": json.dumps(found.candidates)}


@answers(SIMULATED, "fills", count=60)
def fills(draw, count):
    """The orders' times and prices, one after the other, of a run's settings or of a stressed combination of them."""
    from src.backtest.execution import fills_for

    for _ in range(count):
        base = dataclasses.replace(trading_settings(draw), execution=draw.choice(("fixed", "measured", "measured")))
        settings = dataclasses.replace(base, order_seconds=base.order_seconds + draw.choice((0, 5, 15)), slippage=base.slippage + draw.choice((0, 0.02)))
        samples = {name: values[:draw.choice((0, 3, 9, 10, 40, 40, 40, 40, 40))] for name, values in some_samples(draw).items()}
        given = draw.choice((samples, samples, samples, None))
        case = {"settings": differing(settings), "base": None, "seed": f"{draw.randint(1, 3)}:run", "refused": None,
                "samples": {name: [float(one) for one in values] for name, values in (given or {}).items()}, "asked": [], "at_fill": None}
        stressed = draw.random() < 0.8
        case["base"] = differing(base if stressed else settings)
        try:
            kept = fills_for(settings, given, case["seed"], base=base if stressed else None)
        except ValueError as e:
            case["refused"] = str(e)
        else:
            case["at_fill"] = kept.at_fill
            for day in ("2026-12-01", "2026-12-02"):
                kept.start_day(day)
                case["asked"].append({"what": "day", "day": day})
                for _ in range(6):
                    left, filled = round(draw.uniform(3, 9), 2), round(draw.uniform(3, 9), 2)
                    what = draw.choice(("order", "exit", "buy", "sell", "sell_decided"))
                    answer = {"order": lambda: kept.order_seconds(), "exit": lambda: kept.exit_seconds(), "buy": lambda: kept.purchase(left, filled),
                              "sell": lambda: kept.sale(left, filled), "sell_decided": lambda: kept.sale(left, filled, decided=True)}[what]()
                    case["asked"].append({"what": what, "left": left, "filled": filled, "answer": float(answer)})
        yield case
