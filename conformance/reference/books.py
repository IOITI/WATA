"""What the console says of WATA's trades: ``internal/admin/book``, ``ledger``, ``calendar`` and ``trading``."""

import datetime
import json

from conformance.reference import answers

UTC = datetime.timezone.utc
START = datetime.datetime(2026, 11, 2, 8, 0, tzinfo=UTC)
FIGURES = (None, 0.0, -0.0, 1.5, -2.25, 0.1, 0.2, 7.005, -7.005, 12.345, -3.3333333333, 1e-9)


def text(value) -> str:
    return json.dumps(value, default=lambda one: one.isoformat(), ensure_ascii=False)


def after(draw, at, most: float) -> datetime.datetime:
    return at + datetime.timedelta(seconds=draw.choice((0, 1, 29.9, 30, 30.5, 299, 300, 300.000001, 301)) if draw.random() < 0.4 else round(draw.uniform(0, most), 6))


def _request(draw, i: int, at) -> dict:
    kind = draw.choice(("place",) * 5 + ("cancel", "cancel", "other"))
    outcome = draw.choice(("accepted", "refused", "refused", "refused", "no_answer", "error"))
    order = draw.choice((None, "o1", "o2", "o3", "")) if kind == "place" else draw.choice((None, "o1", "o1, o2", " o3 ,o9", ",", "o9"))
    status = {"accepted": 200, "refused": draw.choice((400, 409)), "error": 500}.get(outcome)
    return {
        "request_id": draw.choice((f"r{i}", f"r{i}", f"q{i % 3}{i}", None)), "requested_at": None if draw.random() < 0.03 else at, "answered_at": draw.choice((None, at + datetime.timedelta(seconds=0.25))),
        "recorded_by": draw.choice(("trader", "position_monitor", None, "")), "operation": kind, "purpose": draw.choice(("close", "close", "close", "open", "stop", None)),
        "position_id": draw.choice(("p1", "p1", "p2", None, "")), "signal_uuid": draw.choice((None, "s1", "s2", "")), "action": draw.choice(("long", None)), "reason": draw.choice((None, "Stoploss hit at -8 %", f"n°{i}")),
        "instrument_uic": draw.choice((101, None)), "asset_type": "W", "instrument_name": "A turbo", "instrument_symbol": "S", "instrument_currency": "EUR", "buy_sell": draw.choice(("Buy", "Sell")), "amount": draw.choice((3.0, 2.5, None)),
        "order_type": "Market", "price_seen": draw.choice((None, 4.5, 5.0)), "outcome": outcome, "order_id": order, "http_status": status, "error_code": draw.choice((None, "NotOwned", "InsufficientFunds")), "error_message": draw.choice((None, "No")),
    }


@answers("internal/admin/book", "refusals", count=8)
def refusals(draw, count):
    """The requests to Saxo's order endpoint: the runs of those it did not take, and those that belong to each order."""
    from src.admin.order_requests import refusal_runs, requests_by_order

    for i in range(count):
        at, rows = START, []
        for j in range(draw.choice((0, 1, 4, 12, 20)) if i % 20 else 130):  # a run longer than what a page is given of it
            at = after(draw, at, 40 if i % 20 else 2)
            rows.append(_request(draw, j, at))
            if not i % 20:
                rows[-1].update(operation="place", purpose="close", position_id="p1", outcome=rows[-1]["outcome"] if j % 40 == 39 else "refused")
        draw.shuffle(rows)
        orders = draw.sample(("o1", "o2", "o3", "o9", None, ""), draw.randint(0, 4))
        yield {"rows": text(rows), "orders": [order or "" for order in orders], "runs": text(refusal_runs(rows)), "by_order": text(requests_by_order(rows, orders))}


ENGINE = {"id": 7, "rule_id": "a1b2c3d4e5f6", "rule_name": "R60", "signal_uuid": None, "action": "long", "indice": "us100", "mode": "live", "outcome": "sent", "http_status": None, "detail": None, "raised_at": START}
JOURNAL = {"signal_uuid": "00000000-0000-4000-8000-000000000001", "action": "long", "indice": "us100", "outcome": "executed", "reason": None, "decided_at": START}


@answers("internal/admin/book", "ways", count=110)
def ways(draw, count):
    """One signal's way, from what was recorded of it."""
    from src.admin.signal_trace import ref_of, trace_answer

    uuid = JOURNAL["signal_uuid"]
    for _ in range(count):
        engine = None if draw.random() < 0.2 else {
            **ENGINE, "id": draw.choice((7, 123456)), "rule_name": draw.choice(("R60", "", None, "Été")), "signal_uuid": draw.choice((uuid, None, "not one", "")), "action": draw.choice(("long", None, "")), "mode": draw.choice(("live", "live", "live", "shadow", None)),
            "outcome": draw.choice(("sent", "sent", "refused", "failed", "shadow", "other", None)), "http_status": draw.choice((None, 503, 0)),
            "detail": draw.choice((None, "", "Sent at attempt 3: no answer before", "So: Sent at attempt 12", "Sent at attempt x", "é" * 301, "The web server answered 503")),
        }
        journal = None if draw.random() < 0.3 else {
            **JOURNAL, "signal_uuid": draw.choice((uuid, uuid, "", None, "NOT-ONE")), "action": draw.choice(("close-long", None, "")), "indice": draw.choice(("us100", "n/a", None)), "outcome": draw.choice(("executed", "refused", None, "")), "reason": draw.choice((None, "Too late", "")),
        }
        parts = {"engine": engine, "journal": journal, "run": draw.choice((None, {"tick_at": START, "outcome": "done", "milliseconds": 3})), "orders": draw.choice(([], [{"order_id": "o1"}])), "requests": draw.choice(([], [{"request_id": "r1"}])), "sold_for_it": draw.choice(([], [{"request_id": "r2"}]))}
        yield {"parts": text(parts), "answer": text(trace_answer(parts))}
    # None ends with a line break, which the Go refuses: its own test holds it (docs/go-port/README.md).
    for address in (uuid, "engine-1", "engine-0", "engine-01", "engine-999999999999999999", "engine-1000000000000000000", uuid.upper(), "", "engine-", "engine-+1", "engine-１"):
        yield {"address": address, "of": text(ref_of(address))}


@answers("internal/admin/book", "performances", count=60)
def performances(draw, count):
    """What the trades closed on some days made."""
    from src.admin.queries import summarise_trades

    for _ in range(count):
        day, trades = datetime.date(2026, 11, 2), []
        for i in range(draw.choice((0, 1, 5, 25))):
            day += datetime.timedelta(days=draw.choice((0, 0, 0, 1, 3)))
            trades.append({"position_id": str(i), "day_date": day, "action": draw.choice(("long", "short", None, "")), "instrument_name": draw.choice(("A turbo", "Un autre", "", None)),
                           "performance_percent": draw.choice(FIGURES) if draw.random() < 0.3 else round(draw.gauss(0, 5), 2), "profit_loss": draw.choice(FIGURES) if draw.random() < 0.3 else round(draw.gauss(0, 5), 3)})
        before = draw.choice((0.0, 12.345, -100.1))
        given = [{"day": trade["day_date"].isoformat(), "direction": trade["action"], "name": trade["instrument_name"], "percent": trade["performance_percent"], "euros": trade["profit_loss"]} for trade in trades]
        yield {"trades": text(given), "before": before, "answer": text(summarise_trades(trades, before))}


@answers("internal/admin/book", "exits", count=16)
def exits(draw, count):
    """How the trades closed on some days ended."""
    from src.admin.analysis import summarise_exits
    from src.admin.live_breakdowns import live_breakdowns
    from src.admin.weekday_hour import opened_weekday_hour, stats_by_weekday_hour

    reasons = (None, "", "Stoploss hit at -8 %", "Takeprofit", "Trailing Stop", "Daily profit target", "Flat before CPI", "Explicit Close (position 7)", "Explicit Close (long)", "SaxoAPI", "stoploss", "Trailing Stop; US100 between quotes: 4 from 5, 2 s",
               "Explicit Close; US100 between quotes: 4 from 5, 2 s")
    figure = lambda least, most: draw.choice(FIGURES) if draw.random() < 0.3 else round(draw.uniform(least, most), 2)  # noqa: E731
    for _ in range(count):
        trades = []
        for _ in range(draw.choice((0, 1, 6, 40))):
            journaled, hole = draw.random() < 0.8, draw.random() < 0.05
            trades.append({
                "close_reason": draw.choice(reasons), "performance_percent": figure(-12, 12), "max_performance_percent": figure(-1, 14), "profit_loss": figure(-9, 9), "open_price": draw.choice((None, 4.999, 5.0, 7.0, 9.99, 10.0, 15.0, 0.0, 3.5, 20.25)),
                "open_hour": None if hole else draw.randint(7, 21), "open_weekday": None if hole else draw.randint(1, 5), "holding_seconds": draw.choice((None, -1.0, 0.0, 299.999, 300.0, 899.0, 900.0, 3600.0, 14399.9, 14400.0, 90000.0)),
                "journaled": journaled, "confidence": draw.choice((None, 0.0, 0.49, 0.5, 0.75, 1.0, 1.5, 2.0)) if journaled else None, "signal_delay_seconds": draw.choice((None, -1.0, 0.2, 4.999, 5.0, 15.0, 29.9, 30.0, 400.0)) if journaled else None,
                "rule_name": draw.choice((None, "R60", "", "Autre règle")) if journaled else None, "min_performance_percent": draw.choice((None, 1.0, 0.0, -0.01, -2.0, -2.5, -5.0, -9.0, -10.0, -10.5)),
            })
        yield {"trades": text(trades), "answer": text({**summarise_exits(trades), "by_weekday_hour": stats_by_weekday_hour(trades, opened_weekday_hour), "breakdowns": live_breakdowns(trades)})}


@answers("internal/admin/ledger", "ledgers", count=17)
def ledgers(draw, count):
    """What some trades lost between their signals and their fills."""
    from src.admin.execution_ledger import ledger

    reasons = (None, "Stoploss hit at -8 %", "Stoploss hit at -8 %; US100 between quotes: 4.12 from 4.38, 21 s", "Trailing Stop; US100 between quotes: -1 from 2, 3 s", "US100 between quotes: 1.2.3 from 4, 1 s", "US100 between quotes: x", "Explicit Close (long)", "SaxoAPI")
    price = lambda: draw.choice((None, 0.0, 5.0, 4.0)) if draw.random() < 0.15 else round(draw.uniform(3, 12), 2)  # noqa: E731
    for _ in range(count):
        rows = {"positions": [], "alerts": [], "engine": [], "quotes": []}
        for i in range(draw.choice((0, 1, 3, 12))):
            at = START + datetime.timedelta(hours=i)
            step = lambda least=0.0: None if draw.random() < 0.12 else after(draw, at + datetime.timedelta(seconds=least), 9)  # noqa: E731
            uuid = draw.choice((f"s{i}", f"s{i}", f"s{i}", None, ""))
            row = {
                "position_id": f"p{i}", "action": draw.choice(("long", "short", None)), "instrument_uic": draw.choice((101, None)), "instrument_name": draw.choice(("A turbo", None)), "position_open_price": price(), "position_close_price": price(),
                "position_total_performance_percent": draw.choice((None, -8.0, 3.25)), "position_close_reason": draw.choice(reasons), "execution_time_open": step(2) or at, "execution_time_close": step(60), "buy_sent_at": step(1), "buy_accepted_at": step(1),
                "buy_price_seen": price(), "signal_uuid": uuid, "signal_timestamp": at, "received_timestamp": step(), "first_sale_at": step(50), "sale_requested_at": step(55), "sale_price_seen": price(), "sale_reason": draw.choice(reasons), "sale_accepted_at": step(56),
            }
            rows["positions"].append(row)
            for _ in range(draw.choice((0, 1, 1, 2)) if uuid else 0):
                rows[draw.choice(("alerts", "engine"))].append({"signal_uuid": uuid, "alert_timestamp": step(), "bar_closed_at": step()})
            for kind in ("signal", "buy"):
                if draw.random() < 0.8:
                    bid = price()
                    rows["quotes"].append({"order_id": f"p{i}|{kind}", "bid_close": bid, "ask_close": draw.choice((None, bid and round(bid + 0.03, 2)))})
        yield {"rows": text(rows), "answer": text(ledger(rows))}


def _rules(draw, mode: str = "day_trading") -> list[dict]:
    """A configuration's rules, as the services' validator lets them be."""
    end = draw.choice((22, 22, 17, 21))
    hours = {"trading_start_hour": 8, "trading_end_hour": end, "risky_trading_start_hour": end - draw.choice((1, 1, 2, 5)), "risky_trading_start_minute": draw.choice((0, 30, 54))}
    if draw.random() < 0.4:
        hours["timezone"] = draw.choice(("America/New_York", "Europe/Paris", "Asia/Tokyo", ""))
    rules = [
        {"rule_type": "market_closed_dates", "rule_config": {"market_closed_dates": draw.choice(([], ["25/12/2026"], ["01/01/2027", "31/02/2026", "24/12/2026", "24/12/2026"], ["27/11/2026", "09/11/2026"]))}},
        {"rule_type": "market_hours", "rule_config": hours},
    ]
    if mode == "day_trading":
        rules.append({"rule_type": "day_trading", "rule_config": {
            "percent_profit_wanted_per_days": draw.choice((7.0, 0.5)), "dont_enter_trade_if_day_profit_is_more_than": 5.0, "max_day_loss_percent": -25.0, "close_position_time": draw.choice(("21:55", "15:45")),
        }})
    if draw.random() < 0.7:
        rules.append({"rule_type": "risk_management", "rule_config": draw.choice((
            {"max_trades_per_day": 5, "cooldown_after_loss_minutes": 30}, {"max_consecutive_losses": 3, "max_drawdown_from_day_best_percent": 4.5, "cooldown_after_loss_minutes": 0}, {"pause_below_balance_eur": 10, "pause_after_drawdown_percent": 20.5, "max_trades_per_day": 0},
            {"max_consecutive_losses": 0, "cooldown_after_loss_minutes": 1},
        ))})
    if draw.random() < 0.7:
        rules.append({"rule_type": "macro_news", "rule_config": draw.choice(({"minutes_before": 5}, {"minutes_before": 10, "minutes_after": 0}, {"events": ["CPI"], "minutes_after": None}, {"events": ["JOLTS", "FOMC"], "flatten_minutes_before": 15}, {"events": ["GDP", "PPI", "RETAIL"], "minutes_after_fomc": 90}))})
    for rule in rules:
        rule["rule_name"] = rule["rule_type"]
    return rules


def _moment(draw) -> datetime.datetime:
    day = draw.choice(((2026, 11, 26), (2026, 11, 27), (2026, 12, 24), (2026, 12, 25), (2026, 11, 9), (2026, 12, 9), (2027, 12, 20), (2026, 10, 14)))
    return datetime.datetime(*day, draw.randint(0, 23), draw.randint(0, 59), draw.randint(0, 59), tzinfo=UTC)


@answers("internal/admin/calendar", "blocked", count=12)
def blocked(draw, count):
    """Every day blocked, by some rules."""
    from src.admin.blocked_days import blocked_days

    for i in range(count):
        rules, now = _rules(draw, draw.choice(("day_trading", "day_trading", "other"))), _moment(draw)
        if i == count - 1:  # a Sunday closed, no date that cannot be read, and what is held sold a minute before a release
            rules = [{"rule_type": "market_closed_dates", "rule_config": {"market_closed_dates": ["27/12/2026"]}},
                     {"rule_type": "macro_news", "rule_config": {"events": ["FOMC"], "flatten_minutes_before": 1}}]
        answer = blocked_days(rules, draw.choice(("Europe/Paris", "UTC")) if i else "Europe/Paris", now)
        answer["closed_dates"]["link"] = answer["news"]["link"] = None  # the catalog's own answers hold them
        if i == count - 1:
            answer["days"] = [day for day in answer["days"] if day["day"] >= "2026-12-01" and (day["weekday"] == 7 or "FOMC" in str(day))]
        elif i % 6:  # the whole list is long: these days say enough of it
            answer["days"] = [day for j, day in enumerate(answer["days"]) if j % 23 == i % 23]
        yield {"rules": text(rules), "zone": answer["timezone"], "now": now.timestamp(), "answer": text(answer)}


@answers("internal/admin/trading", "days", count=100)
def days(draw, count):
    """The limits of a configuration, and what a moment is by its rules."""
    from types import SimpleNamespace

    from src.admin.routers import trading

    for _ in range(count):
        rules, now, zone = _rules(draw), _moment(draw), draw.choice(("Europe/Paris", "UTC"))
        manager = SimpleNamespace(get_config_value=lambda path, default=None, rules=rules: rules if path == "trade.rules" else default)
        lost = draw.choice((None, now - datetime.timedelta(minutes=draw.choice((0, 1, 29, 30, 31)), seconds=draw.randint(0, 59))))
        limits, before = trading._limits(manager), trading.datetime
        beat = {"beat_at": now - datetime.timedelta(seconds=draw.choice((0, 90, 91))), "figures": draw.choice((None, {}, {"saxo_login": None}, {"saxo_login": {"renewal_failing_since": "2026-11-02T08:00:00Z", "error": "refused"}}))}
        beats = draw.choice(({}, {"trader": beat}, {"trader": beat}))
        trading.datetime = type("Then", (datetime.datetime,), {"now": classmethod(lambda cls, zone=None, now=now: now.astimezone(zone))})
        try:
            market_day = trading._market_day(manager, zone, now)
            answer = {
                "limits": limits, "market_closed_today": trading._market_closed_on(manager, now.astimezone(trading.pytz.timezone(zone)).date()) or (market_day or {}).get("kind") == "closed", "market_day": market_day,
                "cooldown": trading._cooldown(lost, limits["cooldown_after_loss_minutes"]), "news": trading._news(manager, now), "saxo_login": trading._saxo_login(beats),
            }
        finally:
            trading.datetime = before
        yield {"rules": text(rules), "zone": zone, "now": now.timestamp(), "lost": lost.timestamp() if lost else None, "beats": text(beats), "answer": text(answer)}
