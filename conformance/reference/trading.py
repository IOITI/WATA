"""What ``internal/rules`` and ``internal/market`` must answer: the pure rules, asked of WATA's own Python."""

import dataclasses
from datetime import date, timedelta

from conformance.reference import answers, heard
from conformance.reference.numbers import a_figure

RULES = "internal/rules"
MARKET = "internal/market"


@heard(RULES, "guard", "src.trade.account_guard:AccountGuard.trip", "tests/test_account_guard.py", "tests/test_backtest_parity.py")
def guard_heard(rule, value, peak):
    if value is None:
        return None  # an account not read yet: the Go asks nothing of the guard then
    return guard_asked({"pause_below_balance_eur": rule.below_eur, "pause_after_drawdown_percent": rule.drawdown_percent}, value, peak)


def guard_asked(settings, value, peak):
    from src.trade.account_guard import AccountGuard

    rule = AccountGuard.from_config(settings)
    return {"settings": settings, "value": float(value), "peak": None if peak is None else float(peak), "on": rule.on, "want": rule.trip(value, peak)}


@answers(RULES, "guard", count=150)
def guard(draw, count):
    for _ in range(count):
        settings = {}
        if draw.random() < 0.7:
            settings["pause_below_balance_eur"] = draw.choice((0, 50, 99.5, 1000, 12345.678))
        if draw.random() < 0.7:
            settings["pause_after_drawdown_percent"] = draw.choice((0, 5, 12.5, 33.333333, 100))
        yield guard_asked(settings, round(draw.uniform(0, 1500), 2), draw.choice((None, round(draw.uniform(0, 1500), 2))))


@heard(RULES, "breakers", "src.trade.day_breakers:DayBreakers.refusal", "tests/test_account_guard.py", "tests/test_backtest_parity.py")
def breakers_heard(rule, results):
    return breakers_asked({"max_consecutive_losses": rule.max_losses, "max_drawdown_from_day_best_percent": rule.max_drawdown}, results)


def breakers_asked(settings, results):
    from src.trade.day_breakers import DayBreakers, best_and_now

    rule = DayBreakers.from_config(settings)
    best, now = best_and_now(results)
    return {"settings": settings, "results": [float(result) for result in results], "best": best, "now": now, "on": rule.on,
            "want": list(rule.refusal(results) or ("", ""))}


@answers(RULES, "breakers", count=200)
def breakers(draw, count):
    for _ in range(count):
        settings = {}
        if draw.random() < 0.7:
            settings["max_consecutive_losses"] = draw.randint(0, 4)
        if draw.random() < 0.7:
            settings["max_drawdown_from_day_best_percent"] = draw.choice((0, 2, 7.5, 12.345678, 20))
        results = [draw.choice((round(draw.uniform(-15, 15), 2), 0.0, a_figure(draw) % 20)) for _ in range(draw.randint(0, 9))]
        yield breakers_asked(settings, results)


@heard(RULES, "funds", "src.trade.funds_retry:next_amount", "tests/test_funds_retry.py", "tests/test_backtest_parity.py")
def funds_heard(previous, sized):
    return funds_asked({}, 5.25, 1, previous, sized)


def funds_asked(buying_power, ask, attempt, previous, sized):
    from src.trade.funds_retry import funds_retry, next_amount, sizing_ask

    retry = funds_retry(buying_power)
    return {
        "buying_power": buying_power, "percent": retry.percent, "retries": retry.retries, "on": retry.on, "ask": ask, "attempt": attempt,
        "sizing_ask": sizing_ask(ask, retry.margin(attempt)), "previous": previous, "sized": sized, "next": next_amount(previous, sized),
    }


@answers(RULES, "funds", count=150)
def funds(draw, count):
    for _ in range(count):
        margins = {}
        if draw.random() < 0.7:
            margins["funds_retry_percent"] = draw.choice((0, 4, 2.5, 25, None))
        if draw.random() < 0.7:
            margins["funds_retries"] = draw.choice((0, 1, 3, 2.0, None))
        buying_power = {"safety_margins": margins} if draw.random() < 0.9 else {}
        yield funds_asked(buying_power, round(draw.uniform(1, 20), 2), draw.randint(0, 3), draw.randint(0, 200), draw.randint(0, 200))


@answers(RULES, "sources", count=60)
def sources(draw, count):
    from src.trade.signal_sources import source_of, sources_from, unattended, unheard

    indices = ("us100", "dax", "us500", "cac")
    for _ in range(count):
        value = draw.choice((None, 5, {index: draw.choice(("tradingview", "engine", "engine", "x", 1)) for index in draw.sample(indices, draw.randint(0, 4))}))
        live = [draw.choice(indices) for _ in range(draw.randint(0, 4))]
        found = sources_from(value)
        yield {"value": value, "live": live, "of": {index: source_of(found, index) for index in indices},
               "unattended": unattended(found, live), "unheard": unheard(found, live)}


@heard(MARKET, "news", "src.trade.macro_calendar:window_at", "tests/test_macro_calendar.py", "tests/test_backtest_parity.py",
       "tests/test_backtest_simulator.py")
def news_heard(calendar, rule, moment):
    from src.trade.macro_calendar import read_calendar

    if calendar.digest != read_calendar().digest:
        return None  # a calendar of the test's own, which the Go does not carry
    return news_asked(dataclasses.asdict(rule) | {"events": list(rule.events)}, float(moment), "Europe/Paris", date(2027, 11, 1))


def news_asked(settings, moment, zone, today):
    from src.trade.macro_calendar import (
        NewsRule, flat_reason, flat_window_at, next_window, read_calendar, refusal_text, upkeep, window_at,
    )

    def said(window):
        if window is None:
            return None
        return {"kind": window.event.event, "day": window.event.day, "released": window.event.moment(), "start": window.start, "end": window.end,
                "refusal": refusal_text(window, zone), "flat": flat_reason(window, zone)}

    calendar, rule = read_calendar(), NewsRule.from_config(settings)
    return {
        "settings": settings, "moment": moment, "zone": zone, "at": said(window_at(calendar, rule, moment)),
        "to_sell": said(flat_window_at(calendar, rule, moment)), "next": said(next_window(calendar, rule, moment)),
        "today": today, "upkeep": upkeep(calendar, today, rule.events), "until": calendar.known_until(rule.events),
        "since": calendar.known_from(rule.events), "digest": calendar.digest,
    }


@answers(MARKET, "news", count=300)
def news(draw, count):
    from src.trade.macro_calendar import MACRO_EVENTS, read_calendar

    calendar = read_calendar()
    releases = [event for day in sorted(calendar.by_day) for event in calendar.by_day[day]]
    for _ in range(count):
        settings = {}
        if draw.random() < 0.6:
            settings["events"] = draw.sample(MACRO_EVENTS, draw.randint(1, 8))
        for key, most in (("minutes_before", 120), ("minutes_after", 120), ("minutes_after_fomc", 180), ("flatten_minutes_before", 120)):
            if draw.random() < 0.6:
                settings[key] = draw.choice((0, 10, 30, most, None))
        near = draw.choice(releases)
        moment = near.moment() + draw.choice((0, 60, -60, 900, draw.uniform(-9000, 12000)))
        yield news_asked(settings, moment, draw.choice(("Europe/Paris", "America/New_York")), date(2027, 11, 1) + timedelta(days=draw.randint(-60, 90)))


@heard(MARKET, "days", "src.trade.market_calendar:sale_moment", "tests/test_market_calendar.py", "tests/test_backtest_parity.py")
def days_heard(day, close_position_time, timezone_name, calendar, end_hour):
    from src.trade.market_calendar import read_market_calendar

    if calendar is None or calendar.digest != read_market_calendar().digest:
        return None
    return days_asked(day, timezone_name, end_hour, close_position_time, (end_hour - 1, 55), 0)


def days_asked(day, zone, end_hour, sale, risky, beside):
    from src.trade.market_calendar import (
        closed_text, early_close_text, entries_end_moment, new_york_day, read_market_calendar, sale_moment, upkeep,
    )

    calendar = read_market_calendar()
    closed, early = calendar.closed_on(day), calendar.early_close_on(day)
    end = entries_end_moment(early, end_hour, risky) if early else None
    sold = sale_moment(day, sale, zone, calendar, end_hour)
    return {
        "day": day, "zone": zone, "end_hour": end_hour, "sale": sale, "risky": list(risky), "closed": closed and closed_text(closed),
        "early_close": early and early.close_moment(), "entries_end": end, "early_text": early and early_close_text(early, end, zone),
        "sale_moment": sold, "upkeep": upkeep(calendar, day), "digest": calendar.digest,
        "moment": sold + beside, "new_york_day": new_york_day(sold + beside),
    }


@answers(MARKET, "days", count=250)
def market_days(draw, count):
    from src.trade.market_calendar import read_market_calendar

    known = sorted(read_market_calendar().by_day)
    for _ in range(count):
        day = draw.choice(known) + timedelta(days=draw.choice((0, 0, 0, 1, -1, 200, 400)))
        zone, end_hour = draw.choice((("Europe/Paris", 22), ("America/New_York", 16)))
        sale, risky = f"{end_hour - 1}:{draw.randint(0, 59):02d}", (end_hour - 1, draw.randint(0, 59))
        yield days_asked(day, zone, end_hour, sale, risky, draw.uniform(-40_000, 40_000))
