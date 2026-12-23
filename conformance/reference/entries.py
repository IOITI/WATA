"""What ``internal/rules`` must answer of an entry, its size, a position's exits and a sale tried again."""

import dataclasses
import json
from datetime import datetime

import pytz

from conformance.reference import answers

RULES = "internal/rules"
# Days with something of their own: a US holiday, an early close, an FOMC, a CPI, the clocks changing in Europe and in New
# York, and ordinary ones.
DAYS = ((2026, 11, 26), (2026, 11, 27), (2026, 12, 24), (2026, 12, 9), (2026, 12, 10), (2026, 10, 25), (2026, 10, 26), (2026, 11, 1),
        (2027, 3, 15), (2026, 10, 14), (2026, 11, 4), (2026, 11, 13), (2026, 12, 25), (2027, 1, 4))


def a_percent(draw, low, high):
    """A percentage as the configuration has them: whole, or not."""
    return draw.choice((draw.randint(int(low), int(high)), float(draw.randint(int(low), int(high))), round(draw.uniform(low, high), 2)))


def some_settings(draw):
    """The settings of a run, those the rules read drawn, their kinds as config.json writes them."""
    from src.backtest.settings import BacktestSettings, ConfidenceBand, TimePeriod

    minutes = sorted(draw.sample(range(0, 1441, 15), 4))
    return dataclasses.replace(
        BacktestSettings(),
        timezone=draw.choice(("Europe/Paris", "Europe/Paris", "America/New_York", "UTC")),
        market_timezone=draw.choice(("trading", "trading", "America/New_York", "Europe/Paris")),
        max_signal_age_seconds=draw.choice((1, 60, 3600)),
        trading_start_hour=draw.randint(0, 9), trading_end_hour=draw.randint(15, 24),
        risky_start_hour=draw.randint(14, 23), risky_start_minute=draw.randint(0, 59),
        closed_dates=tuple(draw.sample(("26/11/2026", "24/12/2026", "05/11/2026", "2026-12-24"), draw.randint(0, 2))),
        allowed_indices=draw.choice((("us100",), ("us100", "dax"), ())),
        cooldown_after_loss_minutes=draw.choice((0, 0, 15, 30, 12.5)), max_trades_per_day=draw.choice((0, 0, 3, 5, 4.0)),
        max_consecutive_losses=draw.choice((0, 0, 2, 3)), max_drawdown_from_day_best_percent=draw.choice((0, 0.0, 5, 7.5)),
        pause_below_balance_eur=draw.choice((0, 0.0, 500, 812.55)), pause_after_drawdown_percent=draw.choice((0, 0.0, 20, 33.3)),
        min_confidence=draw.choice((0.0, 0.5, 0.75, 1)),
        news_window=draw.random() < 0.5, news_minutes_before=draw.randint(0, 60), news_minutes_after=draw.randint(1, 60),
        news_minutes_after_fomc=draw.randint(1, 90), news_flatten_minutes_before=draw.choice((0, 0, 5, 45)),
        news_fomc=draw.random() < 0.8, news_cpi=draw.random() < 0.8, news_nfp=draw.random() < 0.5, news_pce=draw.random() < 0.5,
        news_ppi=draw.random() < 0.3, news_retail=draw.random() < 0.3, news_gdp=draw.random() < 0.3, news_jolts=draw.random() < 0.3,
        no_entry_above_day_profit=a_percent(draw, 0, 5), max_day_loss=a_percent(draw, -30, -1), day_profit_target=a_percent(draw, 0, 6),
        stoploss_percent=a_percent(draw, -20, -3), max_profit_percent=a_percent(draw, 5, 60),
        trailing_enabled=draw.random() < 0.6, trailing_activation_percent=a_percent(draw, 1, 10), trailing_drawdown_percent=a_percent(draw, 1, 10),
        funds_percent=a_percent(draw, 0, 100), reserve_cash_percent=draw.choice((0, 0, 0.0, 10, 33.3)), safety_units=draw.choice((0, 1, 2, 1.0, 0.5)),
        time_scaling_enabled=draw.random() < 0.6,
        time_periods=tuple(TimePeriod(first, last, a_percent(draw, 0, 100), "a period") for first, last in zip(minutes, minutes[1:])),
        confidence_enabled=draw.random() < 0.6, default_confidence=draw.choice((1.0, 0.7, 0)),
        confidence_bands=tuple(draw.sample((ConfidenceBand(0.0, 0.5, 50, "low"), ConfidenceBand(0.5, 0.8, 75.5, "fair"),
                                            ConfidenceBand(0.8, 1.01, 100, "high")), draw.randint(0, 3))),
    )


def differing(settings):
    """Those of the settings a run's file must say, as it says them: the others are what a run that says nothing has."""
    from src.backtest.settings import BacktestSettings

    default = BacktestSettings().to_dict()
    return json.dumps({name: value for name, value in settings.to_dict().items() if repr(value) != repr(default[name])})


def a_moment(draw):
    zone = pytz.timezone("Europe/Paris")
    moment = zone.localize(datetime(*draw.choice(DAYS))).timestamp() + draw.randrange(0, 86_400, draw.choice((1, 60, 1800)))
    return moment + draw.choice((0.0, 0.0, round(draw.random(), 3)))


@answers(RULES, "entry", count=120)
def entry(draw, count):
    from src.backtest.clock import TradingClock
    from src.backtest.rules import entry_refusal, signal_stands
    from src.trade.macro_calendar import read_calendar
    from src.trade.market_calendar import read_market_calendar

    news, days = read_calendar(), read_market_calendar()
    for number in range(count):
        settings = some_settings(draw)
        if number % 3:
            # Most of them get past the hours, to be refused by what comes after.
            settings = dataclasses.replace(settings, trading_start_hour=0, trading_end_hour=24, risky_start_hour=23, risky_start_minute=59,
                                           closed_dates=(), allowed_indices=("us100",), news_window=number % 9 == 1)
        now = a_moment(draw)
        asked = {
            "action": draw.choice(("long", "short")), "indice": draw.choice(("us100", "us100", "us100", "dax", "it's")), "decided_at": now,
            "alert_at": now - draw.choice((0.0, 0.4, 3.0, 59.9, 60.5, 3700.2)),
            "open_directions": draw.choice(([], [], ["long"], ["short", "long"])),
            "day_percent": draw.choice((0.0, 0.0, round(draw.uniform(-30, 5), 2))),
            "last_loss_at": draw.choice((None, now - draw.choice((10, 600.5, 1000, 5000)))),
            "entries_today": draw.randint(0, 6), "confidence": draw.choice((None, 0.4, 0.75, 0.499999, 1.0)),
            "account_value": draw.choice((None, round(draw.uniform(300, 1500), 2))), "account_peak": round(draw.uniform(800, 1600), 2),
            "guard_paused_at": draw.choice((None, None, None, now - 3600.25)),
            "day_results": [round(draw.uniform(-9, 6), 2) for _ in range(draw.randint(0, 5))],
        }
        refused = entry_refusal(settings, TradingClock(settings.timezone), calendar=news, market_calendar=days, **asked)
        stands = signal_stands(settings, indice=asked["indice"], decided_at=now, alert_at=asked["alert_at"], confidence=asked["confidence"])
        yield {"settings": differing(settings), **asked, "want": None if refused is None else [refused.rule, refused.reason], "stands": stands}


@answers(RULES, "size", count=80)
def size(draw, count):
    from src.backtest.rules import available_funds, position_scale, units_for

    for _ in range(count):
        settings, minute = some_settings(draw), draw.choice((0, 1439, draw.randrange(1440), 15 * draw.randrange(96)))
        confidence = draw.choice((None, 0.0, 0.5, 0.8, 1.0, 1.2, round(draw.random(), 3)))
        power, ask = round(draw.uniform(0, 3000), 2), round(draw.uniform(0.5, 25), 2)
        scale = position_scale(settings, minute, confidence)
        funds = available_funds(settings, power, scale)
        if draw.random() < 0.2:
            ask = funds / draw.randint(1, 9) or ask  # on the edge
        yield {"settings": differing(settings), "minute": minute, "confidence": confidence, "power": power, "ask": ask,
               "scale": scale, "funds": funds, "units": units_for(settings, power, ask, scale)}


@answers(RULES, "exit", count=90)
def exits(draw, count):
    from src.backtest.rules import exit_decision, performance

    for _ in range(count):
        settings, opened = some_settings(draw), round(draw.uniform(1, 20), draw.choice((2, 3, 4)))
        if draw.random() < 0.4:
            settings = dataclasses.replace(settings, day_profit_target=80, max_profit_percent=60)
        aimed = draw.choice((settings.stoploss_percent, settings.max_profit_percent, draw.uniform(-25, 40), draw.uniform(-6, 6)))
        bid = round(opened * (1 + aimed / 100), draw.choice((2, 4, 6)))
        result, best, day = performance(opened, bid), max(0.0, round(draw.uniform(-5, 25), 2)), round(draw.uniform(-20, 5), 2)
        exit_ = exit_decision(settings, open_price=opened, perf=result, best_before=best, day_percent=day)
        yield {"settings": differing(settings), "opened": opened, "bid": bid, "result": result, "best": best, "day": day,
               "want": None if exit_ is None else {"kind": exit_.kind, "reason": exit_.reason, "level": exit_.level}}


@answers(RULES, "compounded", count=60)
def compounded(draw, count):
    from src.backtest.rules import compounded as of

    for _ in range(count):
        results = [draw.choice((0.0, round(draw.uniform(-100, 100), 2))) for _ in range(draw.randint(0, 12))]
        yield {"results": results, "want": of(results)}


@answers(RULES, "refused", count=60)
def refused(draw, count):
    from src.trade.refused_entry import close_on_refused_entry, not_sold, said

    for _ in range(count):
        config = draw.choice((None, {}, *({"close_on_refused_entry": value} for value in (True, False, None, 1, "no"))))
        reason = draw.choice(("Signal is outside of market hours.", "Duplicate signal: long position already open", "Stopped...", ""))
        side, closed, unsold = draw.choice(("long", "short")), draw.randint(1, 3), draw.choice((None, "1 could not be sold: no quote"))
        yield {"config": config, "closes": close_on_refused_entry(config), "reason": reason, "side": side, "closed": closed, "unsold": unsold,
               "said": said(reason, side, closed, unsold), "not_sold": not_sold(reason, side, "Saxo's answer: 503")}


@answers(RULES, "retry", count=60)
def retry(draw, count):
    from src.trade.close_intents import retry_after

    for _ in range(count):
        attempts, age = draw.randint(0, 40), draw.choice((0, 599.9, 600, 3599.99, 3600, round(draw.uniform(0, 5000), 2)))
        yield {"attempts": attempts, "age": float(age), "want": float(retry_after(attempts, age))}
