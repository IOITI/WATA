"""What ``internal/message`` must answer: the messages of trades and the daily report, asked of WATA's own Python."""

import logging
from datetime import date, datetime, timedelta, timezone

from conformance.reference import a_gauss, answers, heard

MESSAGE = "internal/message"

UUID = "0f8b5c1e-7a39-4d0e-9c55-3b1f6a2d9e70"  # made up, as all that is asked here


class Lines(logging.Handler):
    """What is logged while a question is asked: LEVEL logger message."""

    def __init__(self):
        super().__init__()
        self.said = []

    def emit(self, record):
        self.said.append(f"{record.levelname} {record.name} {record.getMessage()}")

    def __enter__(self):
        logging.getLogger().addHandler(self)
        return self

    def __exit__(self, *_):
        logging.getLogger().removeHandler(self)


def a_moment(draw) -> datetime:
    """Any moment of three years, the hours when the clocks change among them."""
    if draw.random() < 0.2:
        change = draw.choice((datetime(2026, 3, 29, 1), datetime(2026, 10, 25, 1), datetime(2027, 3, 28, 1), datetime(2027, 10, 31, 1)))
        return change.replace(tzinfo=timezone.utc) + timedelta(seconds=draw.choice((-1, 0, 1, draw.randint(-7200, 7200))))
    return datetime(2026, 1, 1, tzinfo=timezone.utc) + timedelta(seconds=draw.randint(0, 3 * 365 * 86400), microseconds=draw.choice((0, 0, draw.randrange(1_000_000))))


def a_time(draw, moment: datetime) -> str:
    """``moment`` as Saxo or a signal writes it."""
    written = draw.choice((
        moment.strftime("%Y-%m-%dT%H:%M:%SZ"), moment.strftime("%Y-%m-%dT%H:%M:%S.%fZ"), moment.isoformat(),
        moment.astimezone(timezone(timedelta(hours=draw.choice((-5, 1, 2)), minutes=draw.choice((0, 30))))).isoformat(),
    ))
    return written


def a_signal(draw) -> dict:
    raised_at = a_moment(draw)
    signal = {"action": draw.choice(("long", "short", "close-position")), "indice": "us100", "signal_uuid": UUID,
              "signal_timestamp": raised_at.strftime("%Y-%m-%dT%H:%M:%SZ")}
    if draw.random() < 0.8:
        signal["alert_timestamp"] = a_time(draw, raised_at + timedelta(seconds=draw.randint(0, 12)))
    for _ in range(draw.choice((0, 0, 0, 1))):
        left_out = draw.choice(("action", "signal_uuid", "signal_timestamp"))
        signal.pop(left_out, None)
    if draw.random() < 0.06:
        signal[draw.choice(("signal_timestamp", "alert_timestamp"))] = draw.choice(("", None, "at noon", "2026-13-01T00:00:00Z", "12:30"))
    return signal


def a_price(draw):
    return draw.choice((round(draw.uniform(0.5, 40), 2), round(draw.uniform(0.5, 40), 4), draw.randint(1, 40), 0.07, 1e-05, None))


WORDS = (
    "Closed existing positions. Initiated: 1, Errors: 0\n", "Closed existing positions. Initiated: 0, Errors: 2\nNot sold: 5012345: InstrumentHasNoQuote",
    "Scale: 50%", "  Two lines,\n    the second further in", "\tA tab\n\t\tand two", " a space\n\tand a tab", "ends with blanks\n   \n", "", "   ",
    "  \n  x\n\n y", "NOT PLACED — only the position monitor protects this position.\nToo close",
)


def some_values(draw) -> dict:
    """Such as the timings of a trade: numbers, some missing, one inside another."""
    values = {name: draw.choice((None, draw.randint(0, 4000), round(draw.uniform(0, 4000), 2), "é", True))
              for name in draw.sample(("signal_to_received", "alert_to_received", "rule_check", "find_turbos_ms", "signal_to_position"), draw.randint(0, 4))}
    if draw.random() < 0.5:
        values["trader"] = {"received_to_handle": draw.randint(0, 90), "execution_details": {}, "steps": [1, 2.5, []]}
    return values


ANSWERS = (
    None, {}, "", "Bad Gateway", {"ErrorInfo": {"ErrorCode": "InsufficientFunds", "Message": "Not enough cash"}}, {"ErrorCode": "IllegalRequest", "Message": "No such thing"},
    {"ErrorInfo": {"ErrorCode": "PriceNotInTickSizeIncrements"}}, {"ErrorInfo": {"Message": "Refused"}}, {"Message": "The request is invalid.", "ModelState": {"Amount": ["It is 0."]}},
    {"ErrorInfo": None, "what": ["is", 1, 2.5, None, True, {"this": "it's"}]}, ["two", 2],
)


def an_order(draw) -> dict:
    return draw.choice(({}, None, {"Uic": 5}, {
        "AccountKey": "made-up-key", "Uic": draw.randint(1, 99999), "AssetType": "WarrantOpenEndKnockOut", "BuySell": "Buy", "Amount": draw.randint(1, 300),
        "OrderType": "Market", "ManualOrder": False, "OrderDuration": {"DurationType": "DayOrder", "ClientKey": "made-up-too"},
        "Orders": [{"AccountKey": "again", "OrderPrice": 7.05}, []],
    }))


@answers(MESSAGE, "trades", count=140)
def trades(draw, count):
    """A signal, what the trader adds to its message step by step, and the message."""
    from src.message_helper import TelegramMessageComposer
    from src.trade.exceptions import (
        DatabaseOperationException, InsufficientFundsException, NoMarketAvailableException, NoTurbosAvailableException, OrderPlacementError,
        PositionNotFoundException, saxo_error_parts,
    )

    for _ in range(count):
        signal, steps = a_signal(draw), []
        with Lines() as log:
            composer = TelegramMessageComposer(signal)
            for kind in draw.choices(("text", "values", "chosen", "opened", "failed", "refused", "lost", "unwritten"), k=draw.randint(0, 4)):
                step = {"kind": kind}
                if kind == "text":
                    step |= {"title": draw.choice(("Pre-Trade Closure", "Protective Stop", "Refused for funds", "Fermé à la clôture")), "text": draw.choice(WORDS)}
                    composer.add_text_section(step["title"], step["text"])
                elif kind == "values":
                    step |= {"title": "Execution Timing", "values": some_values(draw)}
                    composer.add_text_section(step["title"], step["values"])
                elif kind == "chosen":
                    commissions = draw.choice(({}, {"CostBuy": a_price(draw), "CostSell": a_price(draw)}, {"CostBuy": draw.randint(0, 9)}))
                    # A cost Saxo writes as null is not met, and Go says it as one it left out.
                    commissions = {name: cost for name, cost in commissions.items() if cost is not None}
                    turbo = {"description": "NASDAQ 100 TurboXL Long 29041.6342 Saxo", "symbol": "NL00MADEUP00:xams", "currency": draw.choice(("EUR", "N/A")),
                             "latest_ask": a_price(draw), "quote": {}, "commissions": commissions}
                    asked_at = draw.choice((None, "", a_time(draw, a_moment(draw)), "soon"))
                    if asked_at is not None:
                        turbo["quote"]["AskTime"] = asked_at
                    composer.add_turbo_search_result(founded_turbo={"selected_instrument": turbo})
                    step |= {"turbo": {name: turbo[name] for name in ("description", "symbol", "currency", "latest_ask")} | {
                        "ask_time": asked_at or "", "cost_buy": commissions.get("CostBuy"), "cost_sell": commissions.get("CostSell")}}
                elif kind == "opened":
                    opened_at = a_moment(draw) if draw.random() < 0.3 else None
                    base = signal.get("alert_timestamp") or signal.get("signal_timestamp")
                    try:
                        opened_at = opened_at or datetime.fromisoformat(base.replace("Z", "+00:00")) + timedelta(seconds=draw.choice((-1.5, 0, 0.87, 59.996, 60, 754.321)))
                    except (ValueError, AttributeError):
                        opened_at = a_moment(draw)
                    if opened_at.tzinfo is None:
                        opened_at = opened_at.replace(tzinfo=timezone.utc)
                    position = {
                        "instrument_name": draw.choice(("NASDAQ 100 Turbo Long 24150 SG", None)), "position_open_price": a_price(draw), "instrument_currency": draw.choice(("EUR", None)),
                        "position_amount": draw.choice((3, 120, 12.0, None)), "position_total_open_price": a_price(draw), "position_id": "5012345",
                        "execution_time_open": draw.choice((a_time(draw, opened_at),) * 6 + (None, "", "later")),
                    }
                    order = {"order_id": draw.choice(("5031", 5031)), "order_cost": a_price(draw)}
                    composer.add_position_result(buy_details={"position_details": position, "order_details": order})
                    step |= {"position": position, "order": order}
                elif kind == "failed":
                    error = draw.choice((
                        NoMarketAvailableException("No instruments with Bid data after filtering."), NoTurbosAvailableException("No turbos", search_context={"Keywords": "long"}),
                        InsufficientFundsException("Insufficient funds", available_funds=12.345, required_price=5.1),
                    ))
                    composer.add_generic_error(type(error).__name__, error)
                    step |= {"name": type(error).__name__, "error": str(error)}
                elif kind == "refused":
                    answer, order, status = draw.choice(ANSWERS), an_order(draw), draw.choice((None, 400, 502))
                    error = OrderPlacementError(draw.choice(("Order refused", "Two\n   \nlines")), status_code=status, saxo_error_details=answer, order_details=order)
                    composer.add_position_result(error=error)
                    code, message = saxo_error_parts(answer)
                    step |= {"error": str(error), "status": status or 0, "answer": answer, "code": code or "", "reason": message or "", "sent": order}
                elif kind == "lost":
                    error = PositionNotFoundException("Position not found", order_id="5031", cancellation_attempted=draw.choice((None, True, False)))
                    composer.add_generic_error("PositionNotFoundException", error, is_critical=True)
                    step |= {"error": str(error)}
                else:
                    error = DatabaseOperationException("Failed to record the trade", operation="insert_position", entity_id="5031")
                    composer.add_generic_error("DatabaseOperationException", error, is_critical=True)
                    step |= {"error": str(error), "operation": error.operation, "entity": error.entity_id}
                steps.append(step)
            yield {"signal": signal, "steps": steps, "want": composer.get_message(), "log": log.said}


@answers(MESSAGE, "turbos", count=150)
def turbos(draw, count):
    from src.trade.async_services import parse_saxo_turbo_description

    def a_word():
        return draw.choice(("NASDAQ", "100", "Turbo", "TurboXL", "Long", "Short", "short", "SG", "Saxo", "Société", "29041.6342", "24150", "24150.", ".5", "BNP-P", "a_b", "Ⅷ", "²", "", "\n", "5.5.5"))

    yield from ({"description": known, "want": parse_saxo_turbo_description(known)} for known in (
        "NASDAQ 100 TurboXL Long 29041.6342 Saxo", "NASDAQ 100 Turbo Short 30000 SG", "NASDAQ 100 Turbo Long 24150 SG\n", "NASDAQ 100 Turbo Long 24800", "Turbo Long 1 SG", "",
        "A\nB Turbo Long 24150 SG", " Turbo Long 24150 SG", "x  Turbo Long 24150 SG", "DAX Turbo Long 24150 SG x", "DAX Turbo Long 24150 SG\n\n",
    ))
    for _ in range(count):
        said = " ".join(["DAX"] * draw.randint(0, 2) + [draw.choice(("Turbo", a_word())), draw.choice(("Long", a_word())), draw.choice(("24150.5", a_word())), draw.choice(("SG", a_word()))])
        yield {"description": said, "want": parse_saxo_turbo_description(said)}


@answers(MESSAGE, "sections", count=120, image=True)
def sections(draw, count):
    """Lines of blanks other than spaces and tabs: Python takes them for empty since 3.14 alone."""
    from src.message_helper import TelegramMessageComposer

    for _ in range(count):
        text = "".join(draw.choice(("a", "é", "\n", "\n", "\n", " ", "  ", "\t", "\r", "\r\n", "\x0b", "\x0c", "\x1c", "\x85", "\u00a0", "\u2003", "\u2028", "\u200b")) for _ in range(draw.randint(0, 14)))
        composer = TelegramMessageComposer({})
        composer.sections = []
        composer.add_text_section("x", text)
        yield {"text": text, "want": composer.sections[0]}


def a_percent(draw):
    return draw.choice((None, 0.0, -0.0, -100.0, -130.5) + (round(draw.uniform(-15, 15), 2), a_gauss(draw, 0.5, 6), round(draw.uniform(-3, 3), 4), draw.randint(-9, 9)) * 9)


def a_history(draw) -> dict:
    """What the services hand the report of a day: the rows of the database, the account's value, the configuration's milestones."""
    day = draw.choice((date(2026, 12, 23), date(2027, 1, 1), date(2027, 1, 4), date(2026, 3, 1), date(2028, 2, 29), date(2026, 1, 1) + timedelta(days=draw.randint(0, 1100))))
    last = datetime(day.year, day.month, day.day, 23, 59, 59, tzinfo=timezone.utc)
    reach = draw.choice((0.5, 0.5, 3, 40, 400, 1700))  # how many days back its trades go
    trades = []
    for _ in range(draw.choice((0, 1, 2, draw.randint(0, 12), draw.randint(0, 30)))):
        closed = max(last - timedelta(seconds=int(draw.random() ** 2 * reach * 86400)), datetime(day.year - 4, 1, 1, tzinfo=timezone.utc))
        if trades and draw.random() < 0.15:
            closed = trades[-1]["execution_time_close"]
        percent = a_percent(draw)
        trades.append({
            "action": draw.choice(("long", "short", "long", "short", "LONG", None)), "position_id": str(draw.randint(5010000, 5010000 + 40)), "performance_percent": percent,
            "max_performance_percent": None, "profit_loss": None if percent is None else round(percent * draw.uniform(0.5, 9), 2), "execution_time_close": closed,
        })
    trades.sort(key=lambda trade: (trade["execution_time_close"], trade["position_id"]))  # as the query gives them
    if draw.random() < 0.1:
        draw.shuffle(trades)
    if draw.random() < 0.05:
        trades = [trade | {"execution_time_close": trade["execution_time_close"] + timedelta(days=9)} for trade in trades]
    days = {}
    for trade in trades:
        days.setdefault(trade["execution_time_close"].date(), []).append(trade["profit_loss"] or 0.0)
    keys = [(day - timedelta(days=ago)).strftime("%Y/%m/%d") for ago in range(7)]
    return {
        "report_date": day, "closed_trades": trades,
        "daily_profit_history": [{"day_date": one, "sum_profit": draw.choice((sum(made), sum(made), None)), "trade_count": len(made)} for one, made in sorted(days.items())],
        "daily_real": {key: draw.choice((0.0, round(draw.gauss(0, 4), 2))) for key in keys if draw.random() < 0.95},
        "daily_best": {key: draw.choice((0.0, round(abs(draw.gauss(0, 4)), 2))) for key in keys},
        "daily_max": {key: draw.choice((0.0, round(abs(draw.gauss(3, 4)), 2))) for key in keys},
        "current_balance": draw.choice((None, 0.0, -3.5, 21.82, 1000.0, round(draw.uniform(700, 200_000), 2), round(draw.uniform(700, 9_000_000), 2))),
        "milestones_eur": draw.choice((None, [], [100_000, 500_000, 1_000_000, 5_000_000, 10_000_000], [1500, 2500.5, 20_000.0, 999, 123_456_789])),
    }


def too_far_ahead() -> dict:
    """A gain so small that ten millions are past the calendar's end: Python has no date for it, and no report."""
    day = date(2026, 12, 23)
    closed = datetime(2026, 12, 23, 15, tzinfo=timezone.utc)
    return {
        "report_date": day, "daily_real": {}, "daily_best": {}, "daily_max": {}, "current_balance": 100.0, "milestones_eur": None,
        "closed_trades": [{"action": "long", "position_id": "5010001", "performance_percent": 0.01, "profit_loss": 0.01, "execution_time_close": closed}],
        "daily_profit_history": [{"day_date": day, "sum_profit": 0.01, "trade_count": 1}],
    }


def answered(function, *arguments, **named) -> dict:
    """What a call gives, or that it fails: the words of a day that does not exist changed after 3.12."""
    try:
        return {"want": function(*arguments, **named), "fails": False}
    except (ValueError, OverflowError):
        return {"want": None, "fails": True}


def told(history: dict) -> dict:
    """The history as the question writes it: a trade is a row, a day its own name."""
    from src.message_helper import _as_float, _coerce_date, _coerce_datetime

    return {
        "day": _coerce_date(history["report_date"]),
        "trades": [[trade["position_id"], trade["action"] or "", _coerce_datetime(trade["execution_time_close"]).isoformat(),
                    _as_float(trade["performance_percent"]), _as_float(trade["profit_loss"])] for trade in history["closed_trades"]],
        "days": {str(_coerce_date(row["day_date"])): _as_float(row["sum_profit"]) for row in history["daily_profit_history"]},
        **{name: {key.replace("/", "-"): float(value) for key, value in history[f"daily_{name}"].items()} for name in ("real", "best", "max")},
        "balance": history["current_balance"], "milestones": history["milestones_eur"],
    }


@heard(MESSAGE, "reports", "src.message_helper:build_daily_trading_report_message", "tests/test_message_helper.py")
def report_asked(**history):
    from src.message_helper import build_daily_trading_report_message

    return told(history) | answered(build_daily_trading_report_message, **history)


@answers(MESSAGE, "reports", count=45)
def reports(draw, count):
    yield report_asked(**too_far_ahead())
    for _ in range(count - 1):
        yield report_asked(**a_history(draw))


@answers(MESSAGE, "report_objects", count=14)
def report_objects(draw, count):
    """The figures one by one, as the admin gives them: what is no number JSON knows is null."""
    from src.message_helper import build_daily_trading_report_payload

    def safe(value):
        if isinstance(value, dict):
            return {key: safe(item) for key, item in value.items()}
        if isinstance(value, list):
            return [safe(item) for item in value]
        return None if value == float("inf") else value

    for _ in range(count):
        history = a_history(draw)
        answer = answered(build_daily_trading_report_payload, **history)
        yield told(history) | answer | {"want": safe(answer["want"])}


@heard(MESSAGE, "milestones", "src.message_helper:calculate_milestone_projections", "tests/test_message_helper.py")
def milestones_asked(current_balance, avg_period_percent, milestones, period_kind, report_date, horizon_periods):
    from src.message_helper import calculate_milestone_projections

    if horizon_periods != {"week": 260, "month": 60}[period_kind]:
        return None  # a horizon the report does not have
    return {"balance": None if current_balance is None else float(current_balance), "average": float(avg_period_percent), "milestones": milestones, "kind": period_kind, "day": report_date,
            **answered(calculate_milestone_projections, current_balance, avg_period_percent, milestones, period_kind, report_date, horizon_periods)}


@answers(MESSAGE, "milestones", count=200)
def milestones(draw, count):
    """When a balance is reached. Never an exact power of the growth: the last digit of a logarithm would decide it."""
    for _ in range(count):
        average = draw.choice((0.0, -1.0, 0.01, 0.02, 1.0, 5.0, 10.0, 25.0, 50.0, 100.0, round(draw.uniform(0, 30), 2)))
        balance = draw.choice((0.0, -10.0, 0.01, 500.0, 1000.0, 1024.0, round(draw.uniform(1, 2_000_000), 2)))
        aims = draw.choice(([10_000_000], [100_000, 500_000, 1_000_000], [round(draw.uniform(1, 9e6), 2), 777_777, 3e6]))
        yield milestones_asked(balance, average, aims, *draw.choice((("week", date(2026, 1, 1) + timedelta(days=draw.randint(0, 900)), 260),
                                                                    ("month", date(2026, 1, 1) + timedelta(days=draw.randint(0, 900)), 60))))
