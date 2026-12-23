"""What ``internal/rules`` and ``internal/market`` must answer: the pure rules, asked of WATA's own Python."""

from datetime import date, timedelta

from conformance.reference import answers
from conformance.reference.numbers import a_figure

RULES = "internal/rules"
MARKET = "internal/market"


@answers(RULES, "guard", count=150)
def guard(draw, count):
    from src.trade.account_guard import AccountGuard

    for _ in range(count):
        settings = {}
        if draw.random() < 0.7:
            settings["pause_below_balance_eur"] = draw.choice((0, 50, 99.5, 1000, 12345.678))
        if draw.random() < 0.7:
            settings["pause_after_drawdown_percent"] = draw.choice((0, 5, 12.5, 33.333333, 100))
        value, peak = round(draw.uniform(0, 1500), 2), draw.choice((None, round(draw.uniform(0, 1500), 2)))
        rule = AccountGuard.from_config(settings)
        yield {"settings": settings, "value": value, "peak": peak, "on": rule.on, "want": rule.trip(value, peak)}


@answers(RULES, "breakers", count=200)
def breakers(draw, count):
    from src.trade.day_breakers import DayBreakers, best_and_now

    for _ in range(count):
        settings = {}
        if draw.random() < 0.7:
            settings["max_consecutive_losses"] = draw.randint(0, 4)
        if draw.random() < 0.7:
            settings["max_drawdown_from_day_best_percent"] = draw.choice((0, 2, 7.5, 12.345678, 20))
        results = [draw.choice((round(draw.uniform(-15, 15), 2), 0.0, a_figure(draw) % 20)) for _ in range(draw.randint(0, 9))]
        rule = DayBreakers.from_config(settings)
        best, now = best_and_now(results)
        yield {"settings": settings, "results": results, "best": best, "now": now, "on": rule.on, "want": list(rule.refusal(results) or ("", ""))}


@answers(RULES, "funds", count=150)
def funds(draw, count):
    from src.trade.funds_retry import funds_retry, next_amount, sizing_ask

    for _ in range(count):
        margins = {}
        if draw.random() < 0.7:
            margins["funds_retry_percent"] = draw.choice((0, 4, 2.5, 25, None))
        if draw.random() < 0.7:
            margins["funds_retries"] = draw.choice((0, 1, 3, 2.0, None))
        buying_power = {"safety_margins": margins} if draw.random() < 0.9 else {}
        retry = funds_retry(buying_power)
        ask, attempt = round(draw.uniform(1, 20), 2), draw.randint(0, 3)
        previous, sized = draw.randint(0, 200), draw.randint(0, 200)
        yield {
            "buying_power": buying_power, "percent": retry.percent, "retries": retry.retries, "on": retry.on, "ask": ask, "attempt": attempt,
            "sizing_ask": sizing_ask(ask, retry.margin(attempt)), "previous": previous, "sized": sized, "next": next_amount(previous, sized),
        }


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


@answers(MARKET, "news", count=300)
def news(draw, count):
    from src.trade.macro_calendar import (
        MACRO_EVENTS, NewsRule, flat_reason, flat_window_at, next_window, read_calendar, refusal_text, upkeep, window_at,
    )

    calendar = read_calendar()
    releases = [event for day in sorted(calendar.by_day) for event in calendar.by_day[day]]

    def said(window, zone):
        if window is None:
            return None
        return {"kind": window.event.event, "day": window.event.day, "released": window.event.moment(), "start": window.start, "end": window.end,
                "refusal": refusal_text(window, zone), "flat": flat_reason(window, zone)}

    for _ in range(count):
        settings = {}
        if draw.random() < 0.6:
            settings["events"] = draw.sample(MACRO_EVENTS, draw.randint(1, 8))
        for key, most in (("minutes_before", 120), ("minutes_after", 120), ("minutes_after_fomc", 180), ("flatten_minutes_before", 120)):
            if draw.random() < 0.6:
                settings[key] = draw.choice((0, 10, 30, most, None))
        rule = NewsRule.from_config(settings)
        near = draw.choice(releases)
        moment = near.moment() + draw.choice((0, 60, -60, 900, draw.uniform(-9000, 12000)))
        zone = draw.choice(("Europe/Paris", "America/New_York"))
        today = date(2027, 11, 1) + timedelta(days=draw.randint(-60, 90))
        yield {
            "settings": settings, "moment": moment, "zone": zone, "at": said(window_at(calendar, rule, moment), zone),
            "to_sell": said(flat_window_at(calendar, rule, moment), zone), "next": said(next_window(calendar, rule, moment), zone),
            "today": today, "upkeep": upkeep(calendar, today, rule.events), "until": calendar.known_until(rule.events), "since": calendar.known_from(rule.events),
            "digest": calendar.digest,
        }


@answers(MARKET, "days", count=250)
def market_days(draw, count):
    from src.trade.market_calendar import closed_text, early_close_text, entries_end_moment, read_market_calendar, sale_moment, upkeep

    calendar = read_market_calendar()
    known = sorted(calendar.by_day)
    for _ in range(count):
        day = draw.choice(known) + timedelta(days=draw.choice((0, 0, 0, 1, -1, 200, 400)))
        zone, end_hour = draw.choice((("Europe/Paris", 22), ("America/New_York", 16)))
        sale, risky = f"{end_hour - 1}:{draw.randint(0, 59):02d}", (end_hour - 1, draw.randint(0, 59))
        closed, early = calendar.closed_on(day), calendar.early_close_on(day)
        end = entries_end_moment(early, end_hour, risky) if early else None
        yield {
            "day": day, "zone": zone, "end_hour": end_hour, "sale": sale, "risky": list(risky), "closed": closed and closed_text(closed),
            "early_close": early and early.close_moment(), "entries_end": end, "early_text": early and early_close_text(early, end, zone),
            "sale_moment": sale_moment(day, sale, zone, calendar, end_hour), "upkeep": upkeep(calendar, day), "digest": calendar.digest,
        }
