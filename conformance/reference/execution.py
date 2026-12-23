"""
What ``internal/backtest/calibration`` must answer: how long WATA's own orders took and what they cost, from the rows its
services and the price recorder wrote.

The rows are made up, and given as the queries give them, in the text of a file: a table is a list of rows, a row the values
of its columns in the order below, a moment the microseconds since 1970.
"""

from datetime import datetime, timedelta, timezone

from conformance.reference import answers, heard
from conformance.reference.edges import ZONES
from conformance.reference.figures import written

CALIBRATION = "internal/backtest/calibration"

EPOCH = datetime(1970, 1, 1, tzinfo=timezone.utc)
FROM, UNTIL = datetime(2026, 10, 19, tzinfo=timezone.utc), datetime(2026, 11, 2, tzinfo=timezone.utc)

COLUMNS = {
    "signals": ("signal_timestamp", "received_timestamp", "decided_at", "outcome", "position_id"),
    "orders": ("order_id", "purpose", "position_id", "sent_at", "accepted_at", "outcome", "instrument_uic", "position_open_price",
               "position_close_price", "position_close_reason"),
    "quotes": ("order_id", "bid_close", "ask_close"),
    "bars": ("order_id", "instrument_id", "ts", "bid_open", "bid_high", "bid_low", "bid_close", "ask_open", "ask_close"),
    "requests": ("requested_at", "purpose", "outcome", "error_code"),
}

# How the trader's sales say why, then the position monitor's.
TRADERS = ("Explicit Close (All)", "Explicit Close (long)", "Performance (Explicit Close (position 12))")
MONITORS = ("Performance (Stoploss (-7%) hit at -7.3%)", "Performance (End of the trading day)", "SaxoAPI", "", None)


def micros(value):
    """A row's value as the question holds it."""
    return (value - EPOCH) // timedelta(microseconds=1) if isinstance(value, datetime) else value


def at_once(coroutine):
    """What a coroutine that waits for nothing gives."""
    try:
        coroutine.send(None)
    except StopIteration as ended:
        return ended.value
    raise AssertionError("it waited")


def rows_asked(rows: dict, zone: str) -> dict:
    """The rows as the questions of the measure are given them, what each question was asked with, and what they come to."""
    from src.backtest import execution_calibration as measured
    from src.backtest.clock import TradingClock

    asked = []

    async def fetch(sql, *arguments):
        (name,) = [name for name in COLUMNS if getattr(measured, f"{name.upper()}_SQL") == sql]
        asked.append([name, *([micros(item) for item in one] if isinstance(one, list) else micros(one) for one in arguments)])
        return [dict(row) for row in rows.get(name) or []]

    found = at_once(measured.read_rows(fetch, FROM, UNTIL))
    return {
        "zone": zone, "rows": written({name: [[micros(row.get(column)) for column in columns] for row in rows.get(name) or []] for name, columns in COLUMNS.items()}),
        "asked": written(asked), "samples": written(measured.samples(found)), "measure": written(measured.measure(found, TradingClock(zone))),
    }


@heard(CALIBRATION, "samples", "src.backtest.execution_calibration:samples", "tests/test_backtest_execution.py")
def samples_asked(rows):
    return rows_asked(rows, "Europe/Paris")


@heard(CALIBRATION, "measure", "src.backtest.execution_calibration:measure", "tests/test_backtest_execution.py")
def measure_asked(rows, clock):
    return rows_asked(rows, clock.name)


def around(draw, name: str, instrument: int, start: int, thousandths: int, lively: bool) -> list[dict]:
    """The bars of a turbo from a moment on: its bid in thousandths, which a new quote changes now and then."""
    bars, spread, still = [], draw.choice((5, 10, 20)), 0.1 if lively else draw.choice((0.3, 0.8, 1))
    for place in range(draw.choice((1, 5, 7, 9))):
        opened = thousandths
        if draw.random() > still:
            thousandths += draw.choice((-46, -10, 7, 60))
        bar = {"order_id": name, "instrument_id": instrument, "ts": start + 10 * place, "bid_open": opened / 1000, "bid_close": thousandths / 1000,
               "bid_high": max(opened, thousandths) / 1000, "bid_low": min(opened, thousandths) / 1000,
               "ask_open": (opened + spread) / 1000, "ask_close": (thousandths + spread) / 1000}
        odd = draw.random()
        if odd < 0.04:
            thousandths += 30  # the next bar opens on another quote
        elif odd < 0.1:
            bar[draw.choice(("ask_close", "ask_close", "ask_open"))] = None
        elif odd < 0.15:
            continue
        bars.append(bar)
    return bars


def an_order(draw, number: int, rows: dict, bent: bool, exits: bool) -> None:
    """An order, with its quote and its turbo's bars, into the rows. ``exits``: mostly the monitor's, on quotes just sent."""
    name, purpose = str(9000 + number), "close" if exits and draw.random() < 0.8 else draw.choice(("open", "close"))
    begins = FROM + timedelta(days=draw.randrange(14), seconds=10 * draw.randrange(8640))
    sent = begins + timedelta(microseconds=draw.choice((0, 1, 9_999_999, draw.randrange(10_000_000), draw.randrange(10_000_000))))
    accepted = sent + timedelta(microseconds=draw.choice((300_000, 812_345, draw.randrange(4_000_000), draw.randrange(4_000_000), 30_000_000, 30_000_001, 61_000_000)))
    bid = draw.choice((4600, 5083, 9950, draw.randrange(4000, 15_000)))
    paid = [(bid + draw.choice((-30, -5, 0, 5, 12, 20, 33))) / 1000 if draw.random() < 0.95 else None for _ in range(2)]
    rows["orders"].append({
        "order_id": name, "purpose": purpose, "position_id": f"p{draw.choice((number, number, number // 2))}" if draw.random() < 0.9 else None,
        "sent_at": None if bent and draw.random() < 0.3 else sent, "accepted_at": accepted if draw.random() < 0.93 else None, "outcome": "confirmed" if draw.random() < 0.9 else draw.choice(("gave_up", "error", None)),
        "instrument_uic": None if draw.random() < 0.05 else 100 + number, "position_open_price": paid[0],
        "position_close_price": paid[1] if purpose == "close" else None, "position_close_reason": draw.choice(TRADERS if draw.random() < (0.1 if exits else 0.4) else MONITORS) if purpose == "close" else None,
    })
    if rows["orders"][-1]["instrument_uic"] is None:
        return
    for _ in range(draw.choice((0, 1, 1, 1, 1, 1, 1, 2))):
        worth = draw.choice((bid, bid, bid + 20, 0))
        rows["quotes"].append({"order_id": name, "bid_close": None if bent and draw.random() < 0.3 else worth / 1000, "ask_close": None if draw.random() < 0.06 else (worth + 10) / 1000})
    if draw.random() < 0.9:
        first = int(begins.timestamp()) - draw.choice((10, 10, 20, 0))
        bars = around(draw, name, 7, first, bid, exits)
        for bar in bars if bent else ():
            if draw.random() < 0.2:
                bar[draw.choice(("bid_open", "ts"))] = None
        rows["bars"] += bars
        if draw.random() < 0.1:  # its UIC named under another instrument too
            rows["bars"] += around(draw, name, 8 if not bent else None, first, bid + 900, False)


def some_rows(draw, orders: int, exits: bool, bent: bool) -> dict:
    """The rows of a period: as many orders as asked, and about as many signals and requests. ``bent``: what no table holds too."""
    rows = {name: [] for name in COLUMNS}
    for number in range(orders):
        an_order(draw, number, rows, bent, exits)
    for number in range(draw.choice((0, orders, orders + 3))):
        came = FROM + timedelta(seconds=draw.randrange(1_000_000), microseconds=draw.choice((0, 0, 250_000, draw.randrange(1_000_000))))
        received = came + timedelta(microseconds=draw.randrange(2_000_000))
        order = draw.choice(rows["orders"]) if rows["orders"] and draw.random() < 0.5 else None
        if order and order["sent_at"] and draw.random() < 0.9:  # which gave a position, a little after
            came = order["sent_at"] - timedelta(microseconds=draw.randrange(5_000_000))
            received = came + timedelta(milliseconds=draw.randrange(600))
        rows["signals"].append({
            "signal_timestamp": came if draw.random() < 0.95 else None, "received_timestamp": received if draw.random() < 0.95 else None,
            "decided_at": received + timedelta(microseconds=draw.choice((90_000, draw.randrange(3_000_000), -draw.randrange(9_000_000), 62_000_000))),
            "outcome": draw.choice(("executed", "refused")), "position_id": order["position_id"] if order else draw.choice((None, "p-other")),
        })
    codes = draw.sample(("InsufficientFunds", "NotOwned", "OtherError", "", None), draw.choice((1, 3, 5)))
    for _ in range(draw.choice((0, orders, 2 * orders))):
        outcome = draw.choice(("accepted", "accepted", "refused", "no_answer"))
        rows["requests"].append({
            "requested_at": None if bent and draw.random() < 0.3 else FROM + timedelta(microseconds=draw.randrange(14 * 86_400_000_000)),
            "purpose": draw.choice(("open", "close", None)), "outcome": outcome, "error_code": draw.choice(codes) if outcome == "refused" else None,
        })
    return rows


@answers(CALIBRATION, "samples", count=40)
def samples(draw, count):
    for _ in range(count):
        yield rows_asked(some_rows(draw, draw.choice((0, 1, 2, 4)), exits=draw.random() < 0.5, bent=draw.random() < 0.5), draw.choice(ZONES))


def rounded_twice() -> dict:
    """Ten purchases 0.01246 € over the quote they are priced at: said to be 0.0125, from which 0.013 is suggested."""
    rows = {name: [] for name in COLUMNS}
    for number in range(10):
        sent = FROM + timedelta(hours=number)
        rows["orders"].append({"order_id": str(number), "purpose": "open", "sent_at": sent, "accepted_at": sent, "outcome": "confirmed", "instrument_uic": 7, "position_open_price": 5.01246})
        rows["bars"].append({"order_id": str(number), "instrument_id": 7, "ts": int(sent.timestamp()), "ask_open": 5.0, "ask_close": 5.0,
                             "bid_open": 4.99, "bid_high": 4.99, "bid_low": 4.99, "bid_close": 4.99})
    return rows


@answers(CALIBRATION, "measure", count=8)
def measure(draw, count):
    yield rows_asked(rounded_twice(), "UTC")
    for place in range(count):
        yield rows_asked(some_rows(draw, draw.choice((12, 24, 48)), exits=place % 2 == 1, bent=draw.random() < 0.2), draw.choice(ZONES))


@answers(CALIBRATION, "statements", count=1)
def statements(draw, count):
    from src.backtest import execution_calibration as measured

    yield {name: getattr(measured, f"{name.upper()}_SQL") for name in COLUMNS}
