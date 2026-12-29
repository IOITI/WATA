"""
What the conditions of the console's statements are there for, and some weeks drawn at random never hold: two rows for one thing,
two things at one moment, a moment on the very bound of a period, a row that nothing links to another.
"""

import datetime
import json
import math

from conformance.admin.trades import RULES, Trades
from conformance.admin.world import PARIS, World

SECOND, TEN, HOUR, DAY = (datetime.timedelta(seconds=length) for length in (1, 10, 3600, 86400))


def add(drawn: Trades, world: World) -> None:
    traded(drawn, world)
    sold(drawn, midnight(world, 1) + 12 * HOUR)
    raised(drawn, world)
    instruments(drawn, world)
    quoted(drawn, midnight(world, 1) + 9 * HOUR)


def midnight(world: World, back: int) -> datetime.datetime:
    """When a day began in Paris, so many days ago."""
    return datetime.datetime.combine(world.today - back * DAY, datetime.time(), PARIS).astimezone(datetime.timezone.utc)


def received(drawn: Trades, at, decided, *, uuid=None, position=None, order=None, action="long", outcome="executed", reason=None, confidence=1.0) -> None:
    drawn.add("signal_journal", signal_uuid=uuid or drawn.uuid(), action=action, indice="us100", confidence=confidence, signal_timestamp=at, received_timestamp=at, decided_at=decided,
              outcome=outcome, reason=reason, position_id=position, order_id=order)


def bar(drawn: Trades, instrument: int, at, bid: float = 5.0, updates: int = 1, delayed: int = 0) -> None:
    more = [round(bid + cents / 100, 2) for cents in range(-2, 6)]
    drawn.add("price_bar_10s", ts=at, instrument_id=instrument, bid_open=bid, bid_high=more[4], bid_low=more[0], bid_close=bid, ask_open=more[5], ask_high=more[7], ask_low=more[3],
              ask_close=more[5], updates=updates, delayed_minutes=delayed)


def traded(drawn: Trades, world: World) -> None:
    uic, name = drawn.turbos[0]
    for back in (1, 0):  # opened as yesterday began, and as it ended; how they were bought is written nowhere, as of one that WATA lost and took back
        at = midnight(world, back)
        drawn.position(drawn.id(), "long", uic, name, 5.0, drawn.id(), at, at + HOUR, 10.0, "Takeprofit hit at 10%")

    # One purchase and one sale that Saxo is written to have taken twice, for a position with two signals. A turbo's quote stands
    # from the start of its bar until the next one's.
    at, (position, order, sale) = midnight(world, 1) + 10 * HOUR, (drawn.id() for _ in range(3))
    for n, reason in enumerate(("Takeprofit hit at 20%", "Explicit Close (long)")):
        uuid = drawn.uuid()
        drawn.request(at + n * SECOND, "trader", "open", uic=uic, order=order, action="long", price=5.0 + n, reason="Entry")
        drawn.request(at + HOUR + n * SECOND, "position_monitor", "close", uic=uic, position=position, order=sale, price=6.0 + n, reason=reason)
        received(drawn, at - n * SECOND, at + (2 - n) * SECOND, uuid=uuid, position=position, order=order, confidence=0.5 + n)
        drawn.add("signal_alert_time", signal_uuid=uuid, alert_timestamp=at - 5 * SECOND)
        bar(drawn, uic - 99, at + n * TEN, 5.0 + n)
        bar(drawn, uic - 99, at + HOUR + TEN + n * TEN, 6.0 + n)
    drawn.executed(order, "open", position, at, "trader")
    drawn.executed(sale, "close", position, at + HOUR, "position_monitor")
    drawn.ordered(order, "long", "Buy", at, position, uic, 5.0)
    drawn.position(position, "long", uic, name, 5.0, order, at + SECOND, at + HOUR, 20.0, "Takeprofit hit at 20%", sale)

    # Three orders and three requests at one moment for a position, and an order of which nothing else is written.
    ids, uuid = [drawn.id() for _ in range(3)], drawn.uuid()
    for one in (ids[1], ids[2], ids[0]):
        drawn.ordered(one, "long", "Sell", at + 2 * HOUR, position, uic, 5.0)
        drawn.request(at + 2 * HOUR, "trader", "close", uic=uic, position=position, signal=uuid, order=one, reason="Explicit Close (long)")
    received(drawn, at + 3 * HOUR, at + 3 * HOUR + SECOND, uuid=uuid)
    drawn.ordered(drawn.id(), None, "Sell", at + 2 * HOUR, drawn.id(), uic, 5.0)

    # What Saxo refused of a position that is held, and was no sale.
    held = next(row["position_id"] for row in drawn.rows["turbo_data_position"] if row["position_status"] == "Open")
    drawn.request(world.ago(minutes=3), "position_monitor", "stop", uic=uic, position=held, taken=False, reason="A protective stop")

    # The recorder knew a turbo's number under other kinds of instrument: the one seen last is it, the newest of those.
    for i, seen in ((33, world.now), (34, world.ago(days=1))):
        instrument(drawn, i, drawn.turbos[1][0], "underlying", "spx", world.ago(days=50), seen, asset_type=f"Kind{i}")


def sold(drawn: Trades, at: datetime.datetime) -> None:
    """
    A position sold for the signal that the trader had in hand as it sent the last sale of it that Saxo took. It is not the one
    before, nor the one of the position monitor's sale, of a purchase, of a sale refused.
    """
    uic, name = drawn.turbos[2]
    position, orders = drawn.id(), [drawn.id() for _ in range(4)]
    for begun, ended in ((0, 4), (5, 20), (5, 19), (30, 40)):
        received(drawn, at + begun * SECOND, at + ended * SECOND, action="close-position")
    for after, by, purpose, taken, order in (
        (1, "trader", "close", True, None), (8, "trader", "close", True, orders[0]), (8, "trader", "close", True, orders[1]), (8, "trader", "close", True, orders[2]),
        (32, "position_monitor", "close", True, None), (33, "trader", "open", True, None), (34, "trader", "close", False, None),
    ):
        drawn.request(at + after * SECOND, by, purpose, uic=uic, position=position, taken=taken, order=order, reason="Explicit Close (long)")
    for order, later in ((orders[2], 0), (orders[0], 1), (orders[1], 0)):
        drawn.ordered(order, "long", "Sell", at + (8 + later) * SECOND, position, uic, 5.0)
    drawn.position(position, "long", uic, name, 5.0, orders[3], at - HOUR, at + 9 * SECOND, 1.0, "Explicit Close (long)", orders[0])


def raised(drawn: Trades, world: World) -> None:
    """Live signals of the TA engine, at the bounds of the periods that its monitor is asked for and between them."""
    ago, uic = world.ago, drawn.turbos[3][0]

    def one(n: int, at, outcome: str, uuid=None, detail=None, mode="live") -> None:
        """Of a bar that closed as long before as a signal may wait."""
        rule, name = RULES[n % 2]
        drawn.add("ta_signal", rule_id=rule, rule_name=name, script_id="abcdef012345", script_version=1, asset="capital/US100", side="bid", bars="R60", bar_time=at - 90 * SECOND, bar_closed_at=at - 60 * SECOND,
                  alert_key=drawn.id(), alert_title="Enter long", alert_message="Go", action="long", indice="us100", confidence=1.0, mode=mode, raised_at=at, outcome=outcome,
                  sent_at=at if uuid else None, http_status=200 if uuid else None, signal_uuid=uuid, detail=detail)

    # What became of those it sent: a result, a position that is held, a refusal, nothing written.
    for n, (at, became) in enumerate((
        (ago(hours=1), 2.0), (ago(hours=1), -3.0), (ago(minutes=50), 0.0), (ago(minutes=45), "held"), (ago(minutes=40), "refused"), (ago(minutes=39), "refused"), (ago(minutes=35), None),
        (ago(minutes=30), -1.0), (ago(minutes=29), -2.0), (ago(hours=6), 3.0), (ago(hours=24), 4.0), (world.now, 5.0),
    )):
        uuid = drawn.uuid()
        one(n, at, "sent", uuid)
        if became in ("refused", None):
            received(drawn, at, at + SECOND if became else None, uuid=uuid, outcome=became, reason=f"Breaking trading rule : {n}" if became else None)
            continue
        position, order = drawn.id(), drawn.id()
        received(drawn, at, at + SECOND, uuid=uuid, position=position, order=order)
        drawn.executed(order, "open", position, at, "trader")
        bar(drawn, uic - 99, at + TEN, 99.0)  # the first quote after the ten seconds of the purchase
        over = (at + 60 * SECOND, became, "Stoploss hit at -8.47%") if became != "held" else ()
        drawn.position(position, "long", uic, drawn.turbos[3][1], 100.0, order, at + (1 + n) * SECOND, *over)

    for n, (at, outcome, detail) in enumerate(((ago(minutes=5), "refused", "Too old: b"), (ago(minutes=15), "failed", "The web server answered 503"), (ago(minutes=4), "refused", "Too old: a"))):
        one(n, at, outcome, detail=detail)
    one(0, ago(minutes=20), "shadow", mode="shadow")

    # Another's than the engine's, on two days: three of TradingView's, two of them dated the same.
    for back in (0, 1):
        at = midnight(world, back) + 9 * HOUR
        for minute in (5, 5, 1):
            received(drawn, at + 60 * minute * SECOND, at + 600 * SECOND, outcome="ignored")


def instrument(drawn: Trades, i: int, uic: int, role: str, indice: str, first, last, *, asset_type="CfdOnIndex") -> None:
    drawn.add("price_instrument", id=i, uic=uic, asset_type=asset_type, symbol=f"I{uic}", description=f"Instrument {i}", currency="EUR", role=role, indice=indice, underlying_uic=1909050 if role == "turbo" else None,
              direction="long" if role == "turbo" else None, barrier=20000.0 + i if role == "turbo" else None, issuer=None, first_seen_at=first, last_seen_at=last)


def instruments(drawn: Trades, world: World) -> None:
    """Those whose days, or bars, end where a page begins to ask or stops."""
    now, long_ago = world.now, world.ago(days=60)
    begins, ends = midnight(world, 9), midnight(world, 4)  # the days that the index of a turbo is asked for
    seen = midnight(world, 6) + 12 * HOUR
    for i, role, indice, first, last, bars in (
        # An index of a turbo: the one with the last bar, then the first of them.
        (20, "underlying", "us100", long_ago, now, (now - HOUR,)), (21, "underlying", "us100", long_ago, now, (now - 2 * HOUR, now - 600 * SECOND)), (22, "underlying", "us100", long_ago, now, (now - 600 * SECOND,)),
        (23, "underlying", "dax", long_ago, now, (now - 300 * SECOND,)),
        (24, "underlying", "us100", long_ago, begins, (begins,)), (25, "underlying", "us100", long_ago, now, (ends,)), (26, "underlying", "us100", ends, now, (begins + HOUR,)),
        # The bars of an asset are looked for from a day before it was first seen to a day after it was last.
        (27, "turbo", "us100", seen, seen + HOUR, (seen - DAY - TEN, seen - DAY, seen + HOUR + DAY - TEN, seen + HOUR + DAY)),
        (28, "turbo", "us100", seen, seen + HOUR, (seen - DAY,)), (29, "turbo", "us100", seen, seen + HOUR, (seen - DAY - TEN,)),
        (30, "turbo", "us100", long_ago, midnight(world, 7), (midnight(world, 7) - HOUR,)),
        # Yesterday's: one last seen as it began, one first seen as it ended.
        (31, "turbo", "us100", long_ago, midnight(world, 1), ()), (32, "turbo", "us100", midnight(world, 0), now, ()),
    ):
        instrument(drawn, i, 2000 + i, role, indice, first, last)
        for at in bars:
            bar(drawn, i, at)
    # Two others of Capital.com's, one of them with its last bar where the index has its own.
    last = world.ago(hours=1).replace(second=0) - TEN
    for i, epic, bars in ((2, "DE40", (last - HOUR,)), (3, "FR40", (last - 2 * HOUR, last))):
        drawn.add("capital_instrument", id=i, epic=epic, label=epic.lower(), name=None, instrument_type="INDICES", currency="EUR", decimals=1, opening_hours=json.dumps({"zone": "UTC", "mon": ["00:00 - 21:00"]}),
                  first_seen_at=long_ago, last_seen_at=now)
        for at in bars:
            drawn.add("capital_bar_10s", ts=at, instrument_id=i, bid_open=10.0 * i, bid_high=10.0 * i, bid_low=10.0 * i, bid_close=10.0 * i, updates=1)
    # What was recorded and traded as a day began and as another ended.
    for back in (8, 4, 3, 1, 0):
        bar(drawn, 1, midnight(world, back))
        drawn.add("price_recorder_coverage", ts=midnight(world, back), feed_ok=True, instruments=1, bars=1)
        drawn.add("price_volume", instrument_id=1, ts=midnight(world, back), day_volume=100.0 + back)
        drawn.add("capital_minute", instrument_id=1, ts=midnight(world, back), volume=10.0 + back)


def quoted(drawn: Trades, opens: datetime.datetime) -> None:
    """
    Two hours that the recorder followed without a break. One turbo is quoted all along; one has holes and is frozen, just long
    enough to be told of and just not; one falls to next to nothing and stops; three others stop.
    """
    for n in range(720):
        at = opens + n * TEN
        drawn.add("price_recorder_coverage", ts=at, feed_ok=True, instruments=6, bars=6)
        price = round(5 + 0.5 * math.sin(n / 40) + 0.1 * math.sin(n / 7), 2)
        bar(drawn, 1, at, price, updates=1 + n % 3)
        if n not in (100, 101, 102, 200, 201):
            bar(drawn, 2, at, price, updates=0 if 300 <= n < 312 or 400 <= n < 411 or 500 <= n < 530 else 1)
        if n < 360:
            bar(drawn, 3, at, round(12 - n / 32, 2), delayed=15 if n == 50 else 0)
            for i in (4, 31, 32):
                bar(drawn, i, at, price)
