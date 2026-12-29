"""
The made-up trading of the bench: some weeks of signals, orders, refusals and positions, as WATA's services write them, with
the holes that a service killed at the wrong moment leaves. Drawn from a seed of its own, so that each run has the same.
"""

import datetime
import itertools
import json
import os
import random

from conformance.admin.world import HERE, World

DAYS = 75
TURBOS = 9
REASONS = (
    "Stoploss hit at -8.47%", "Takeprofit hit at 12.1%", "Trailing Stop: 4.2% under its best", "Daily profit target met: 7.1%",
    "Stoploss hit at -7.9%; US100 between quotes: 4.12 from 4.38, 21 s", "Trailing Stop: 3.0% under its best; US100 between quotes: 6.5 from 6.61, 8 s",
    "Flat before CPI (14:30)", "Explicit Close (position 7)", "Explicit Close (long)", "Explicit Close (short)", "Explicit Close (All)", "SaxoAPI",
    "Closed for a reason of its own", "", None,
)
REFUSALS = (
    ("refused", 400, "InsufficientFunds", "Insufficient cash balance"), ("refused", 409, "SellOrdersAlreadyExistForOwnedContracts", "Sell orders already exist"),
    ("no_answer", None, None, "The server disconnected"), ("error", 500, None, None), ("refused", 400, "NotOwned", "You do not own it"),
)
RULES = (("a1b2c3d4e5f6", "Kernel VWAP R60"), ("0f1e2d3c4b5a", "Ranges, été"))


def in_fours(milliseconds: int) -> int:
    """
    A duration made a multiple of four. The 95th percentile of whole milliseconds often stands halfway between two tenths, and is
    then rounded by the last bit of it, which PostgreSQL works out otherwise on a Mac than on GitHub's machine: of these, never.
    """
    return milliseconds // 4 * 4


class Trades:
    """What is drawn, by table."""

    def __init__(self, at: World = HERE):
        self.now, self.ago = at.now, at.ago
        self.draw = random.Random(os.environ.get("WATA_BENCH_SEED", "trades"))  # others are tried by hand
        self.rows: dict[str, list[dict]] = {}
        self.number = 5_000_000
        turbos = [(100 + i, f"{('Citigroup', 'BNP Paribas', 'Société Générale')[i % 3]} {('Long', 'Short')[i % 2]} {23000 + 150 * i} NASDAQ 100 Turbo") for i in range(TURBOS)]
        self.turbos = turbos
        for i, (uic, name) in enumerate(turbos):
            self.add("price_instrument", id=i + 1, uic=uic, asset_type="WarrantOpenEndKnockOut", symbol=f"S{uic}:xpar", description=name, currency="EUR",
                     role="turbo", indice="us100", underlying_uic=1909050, direction=("long", "short")[i % 2], barrier=23000.0 + 150 * i,
                     issuer=name.split()[0], first_seen_at=self.ago(days=DAYS), last_seen_at=self.now)
        for back in range(DAYS, -1, -1):
            self.day((self.now - datetime.timedelta(days=back)).replace(hour=0, minute=0, second=0))
        self.held()

    def add(self, table: str, **row) -> None:
        self.rows.setdefault(table, []).append(row)

    def id(self) -> str:
        self.number += self.draw.randint(1, 9)
        return str(self.number)

    def uuid(self) -> str:
        hexa = f"{self.draw.getrandbits(128):032x}"
        return "-".join((hexa[:8], hexa[8:12], "4" + hexa[13:16], "8" + hexa[17:20], hexa[20:]))

    def later(self, at: datetime.datetime, most: float, least: float = 0.0) -> datetime.datetime:
        """A moment after another, to the microsecond, as a clock gives it."""
        return at + datetime.timedelta(seconds=round(self.draw.uniform(least, most), 6))

    def maybe(self, chance: float) -> bool:
        return self.draw.random() < chance

    def day(self, midnight: datetime.datetime) -> None:
        if midnight.weekday() < 5 or self.maybe(0.1):
            at = midnight + datetime.timedelta(hours=7)
            for _ in range(self.draw.randint(0, 7)):
                at = self.later(at, 5400, 60)
                if at < self.now - datetime.timedelta(minutes=30):
                    at = self.signal(at)
        if midnight.weekday() < 5 and self.maybe(0.9):
            self.add("account_balance_history", date_day=midnight.date(), total_value=None if self.maybe(0.05) else round(self.draw.uniform(20, 400), 2),
                     recorded_at=midnight + datetime.timedelta(hours=21))

    # ── a signal ──

    def signal(self, at: datetime.datetime) -> datetime.datetime:
        draw, uuid = self.draw, self.uuid()
        direction, indice = draw.choice(("long", "short")), "us100"
        action = draw.choice((direction, direction, direction, "close-position", "close-long"))
        engine, received = self.maybe(0.6), self.later(at, 2.0, 0.05)
        if engine:
            self.raised(at, uuid, action, indice, received)
        if self.maybe(0.5):
            self.add("signal_alert_time", signal_uuid=uuid, alert_timestamp=self.later(at, 1.0))
        decided = self.later(received, 0.3, 0.01)
        outcome, reason, position, order = draw.choice(("refused", "failed", "ignored", "executed")), None, None, None
        if action in ("long", "short"):
            if self.maybe(0.65):
                position, order, decided = self.trade(received, uuid, action)
                outcome, reason = "executed", draw.choice((None, "Bought 3 turbos"))
            elif self.maybe(0.5):
                decided = self.refused(received, uuid, action)
                outcome, reason = "failed", "[InsufficientFunds] Insufficient cash balance"
            else:
                outcome, reason = "refused", draw.choice(("Breaking trading rule : too many trades", "Signal too old (12.0 s)", "La règle l'a refusé"))
        elif self.maybe(0.5):
            sale = self.later(received, 0.1)
            self.request(sale, "trader", "close", uic=self.turbos[0][0], position=self.id(), taken=self.maybe(0.7), reason="Explicit Close (long)")
            decided = self.later(sale, 2)
        if self.maybe(0.97):  # else the trader died before it wrote it
            self.add("signal_journal", signal_uuid=uuid, action=action, indice=indice if action in ("long", "short") else "n/a",
                     confidence=draw.choice((None, 0.2, 0.5, 0.75, 1.0, 1.5, 2.0)), signal_timestamp=at if self.maybe(0.97) else None,
                     received_timestamp=received if self.maybe(0.97) else None, decided_at=decided, outcome=outcome, reason=reason, position_id=position, order_id=order)
        return decided

    def raised(self, at, uuid, action, indice, received) -> None:
        draw, (rule, name) = self.draw, self.draw.choice(RULES)
        raised, mode = self.later(at, 0.4, 0.03), draw.choice(("live", "live", "shadow"))
        outcome = "sent" if mode == "live" and self.maybe(0.85) else draw.choice(("shadow", "refused", "failed")) if mode == "live" else "shadow"
        detail = {
            "sent": draw.choice((None, "Sent at attempt 3: the web server gave no answer before", "Sent at attempt 2")), "shadow": None,
            "refused": draw.choice(("Too old: its bar closed 14 s before", "The bar also raised an entry", "Another rule is live on us100")), "failed": "The web server answered 503",
        }[outcome]
        self.add("ta_signal", rule_id=rule, rule_name=name, script_id="abcdef012345", script_version=draw.randint(1, 5), asset="capital/US100", side="bid", bars="R60",
                 bar_time=at - datetime.timedelta(seconds=draw.randint(10, 400)), bar_closed_at=at, alert_key=f"{self.id()}", alert_title=draw.choice(("Enter long", "Enter short", None)),
                 alert_message=draw.choice(("Go", '{"a": 1}', None)), action=draw.choice((action, action, action, None)), indice=indice, confidence=draw.choice((None, 1.0)), mode=mode, raised_at=raised, outcome=outcome,
                 sent_at=received if outcome == "sent" else None, http_status={"sent": 200, "failed": 503}.get(outcome), signal_uuid=uuid if outcome == "sent" else None, detail=detail)
        if self.maybe(0.6) and at > self.ago(days=7):
            self.add("ta_rule_run", rule_id=rule, tick_at=raised, mode=mode, runner=mode, kind=draw.choice(("append", "load")), started_at=raised, ended_at=self.later(raised, 0.1),
                     done_at=self.later(raised, 0.2, 0.1), milliseconds=in_fours(draw.randint(4, 3003)), pinets_ms=draw.choice((None, 2)), bars_given=draw.randint(1, 9000), bars_held=draw.choice((None, 9001)),
                     bar_closed_at=at, alerts=draw.randint(0, 9), signals=1, outcome="ok", figures=json.dumps({"continued": True, "heap_mb": 12.5}))

    # ── an order ──

    def request(self, at, by, purpose, *, uic, position=None, signal=None, action=None, taken=True, order=None, price=None, reason=None, operation="place"):
        draw = self.draw
        name = dict(self.turbos)[uic]
        outcome, status, code, message = ("accepted", 200, None, None) if taken else draw.choice(REFUSALS)
        order = order or (self.id() if taken else None)
        self.add("order_request", request_id=self.uuid(), requested_at=at, answered_at=self.later(at, 0.6, 0.02), recorded_by=by, operation=operation, purpose=purpose,
                 position_id=position, signal_uuid=signal, action=action, reason=reason, instrument_uic=uic, asset_type="WarrantOpenEndKnockOut", instrument_name=name,
                 instrument_symbol=f"S{uic}:xpar", instrument_currency="EUR", buy_sell="Buy" if purpose == "open" else "Sell", amount=draw.choice((3.0, 5.0, None)), order_type="Market",
                 price_seen=price if price is not None else draw.choice((None, 4.5)), outcome=outcome, order_id=order, http_status=status, error_code=code, error_message=message,
                 request_body='{"Amount": 3, "BuySell": "Buy"}', response_body=draw.choice((None, '{"OrderId": "1"}', "<html>not JSON")))
        return order

    def executed(self, order, purpose, position, sent, by) -> datetime.datetime:
        accepted = self.later(sent, 0.6, 0.1)
        confirmed = self.later(accepted, 4)
        outcome = self.draw.choice(("filled", "filled", "filled", "working", "cancelled", None))
        self.add("order_execution", order_id=order, purpose=purpose, position_id=position, sent_at=sent, accepted_at=accepted if self.maybe(0.97) else None, confirmed_at=confirmed if outcome == "filled" else None,
                 gave_up_at=None if outcome == "filled" else confirmed, lookups=self.draw.randint(1, 6), outcome=outcome, cancel_accepted=self.draw.choice((None, None, True, False)), detail=self.draw.choice((None, "Found at the 2nd look")), recorded_by=by)
        return confirmed

    def ordered(self, order, action, side, at, position, uic, price, related=()) -> None:
        self.add("turbo_data_order", action=action, buy_sell=side, order_id=order, order_amount=3, order_type="Market", order_kind="main", order_time=at, related_order_id=list(related),
                 position_id=position, instrument_name=dict(self.turbos)[uic], instrument_symbol=f"S{uic}:xpar", instrument_uic=uic, instrument_price=price, instrument_currency="EUR",
                 order_cost=self.draw.choice((None, 2.5)))

    def refused(self, at, uuid, action) -> datetime.datetime:
        uic, _ = self.draw.choice(self.turbos)
        for _ in range(self.draw.randint(1, 3)):
            at = self.later(at, 1.5, 0.3)
            self.request(at, "trader", "open", uic=uic, signal=uuid, action=action, taken=False, price=5.0, reason="Entry")
        return at

    def trade(self, at, uuid, action, *, open_still=False):
        """A turbo bought for a signal, and sold; its ids, and when the trader was done with it."""
        draw, (uic, name) = self.draw, self.draw.choice(self.turbos)
        position, price = self.id(), round(draw.uniform(3, 17), 2)
        if self.maybe(0.2):  # the other side sold before it
            self.request(self.later(at, 0.05), "trader", "close", uic=uic, position=self.id(), reason="Explicit Close (short)")
        if self.maybe(0.25):
            at = self.refused(at, uuid, action)
        sent = self.later(at, 0.3, 0.04)
        order = self.request(sent, "trader", "open", uic=uic, signal=uuid, action=action, price=round(price * draw.uniform(0.97, 1.01), 2), reason="Entry")
        done = self.executed(order, "open", position, sent, "trader")
        opened = self.later(sent, 0.5, 0.2)
        self.ordered(order, action, "Buy", sent, position, uic, price)
        self.quotes(uic, at, price)
        self.quotes(uic, sent, price)
        if open_still:
            self.position(position, action, uic, name, price, order, opened)
            return position, order, done
        ended = self.later(opened, draw.choice((200, 800, 3000, 9000, 20000)), 20)
        ended = min(ended, self.now - datetime.timedelta(minutes=1))
        result = round(draw.gauss(0.5, 6), 2)
        reason = draw.choice(REASONS)
        asked = ended
        for _ in range(draw.choice((0, 0, 0, 1, 4))):
            asked = self.later(asked, 9, 0.5)
            self.request(asked, "position_monitor", "close", uic=uic, position=position, action=action, taken=False, price=price, reason=reason)
        if self.maybe(0.1):
            self.request(self.later(ended, 0.1), "position_monitor", "stop", uic=uic, position=position, order=self.id(), operation="cancel", reason="Before the sale")
        sold = None
        if self.maybe(0.93):
            asked = self.later(asked, 2, 0.01)
            sold = self.request(asked, "position_monitor", "close", uic=uic, position=position, action=action, price=draw.choice((None, round(price * (1 + result / 100) * 1.003, 2))), reason=reason)
            self.executed(sold, "close", position, asked, "position_monitor")
            self.ordered(sold, action, "Sell", asked, position, uic, round(price * (1 + result / 100), 2))
        self.position(position, action, uic, name, price, order, opened, self.later(asked, 0.6, 0.1), result, reason, sold)
        if self.maybe(0.7):
            worst = round(min(result, 0) - draw.uniform(0, 8), 2) if self.maybe(0.8) else round(draw.uniform(0, 2), 2)
            self.add("position_worst", position_id=position, worst_percent=worst, updated_at=ended)
        return position, order, done

    def position(self, position, action, uic, name, price, order, opened, closed=None, result=None, reason=None, sold=None) -> None:
        hole, over = self.maybe(0.03), closed is not None
        at_close = round(price * (1 + (result or 0) / 100), 2)
        best = round(max(result or 0, 0) + self.draw.uniform(0, 5), 2)
        self.add("turbo_data_position", action=None if hole else action, position_id=position, position_amount=3, position_open_price=price, position_close_price=at_close if over else None,
                 position_close_reason=reason, position_profit_loss=None if hole or not over else round(3 * (at_close - price), 2), position_total_open_price=round(3 * price, 2),
                 position_total_close_price=round(3 * at_close, 2) if over else None, position_total_performance_percent=None if hole else result, position_max_performance_percent=self.draw.choice((best, best, None)),
                 position_status="Closed" if over else "Open", position_kind="main", execution_time_open=opened, execution_time_close=closed, order_id=order,
                 related_order_id=[sold] if sold else None, instrument_name=None if hole else name, instrument_symbol=f"S{uic}:xpar", instrument_uic=uic, instrument_currency="EUR")

    def quotes(self, uic, at, price) -> None:
        """The turbo's bars around a moment, one in five missing."""
        begins = at.replace(second=at.second // 10 * 10, microsecond=0)
        for i in range(-2, 4):
            if self.maybe(0.8):
                bid = round(price * self.draw.uniform(0.985, 1.0), 2)
                ask = round(bid * 1.004 + 0.01, 2)
                self.add("price_bar_10s", ts=begins + datetime.timedelta(seconds=10 * i), instrument_id=uic - 99, bid_open=bid, bid_high=round(bid + 0.02, 2), bid_low=round(bid - 0.02, 2), bid_close=bid,
                         ask_open=ask if self.maybe(0.95) else None, ask_high=ask, ask_low=ask, ask_close=ask, updates=self.draw.randint(0, 3), delayed_minutes=0)

    # ── what is held now ──

    def held(self) -> None:
        for i in range(3):
            at = self.ago(minutes=20 - 5 * i, seconds=self.draw.randint(0, 50))
            uuid, action = self.uuid(), ("long", "short")[i % 2]
            position, order, done = self.trade(at, uuid, action, open_still=True)
            self.add("signal_journal", signal_uuid=uuid, action=action, indice="us100", confidence=1.0, signal_timestamp=at, received_timestamp=self.later(at, 0.2), decided_at=done, outcome="executed",
                     reason=None, position_id=position, order_id=order)
            if i != 2:
                self.add("position_live_value", position_id=position, bid=4.4 + i, performance_percent=round(self.draw.gauss(0, 4), 2), observed_at=self.ago(seconds=2))
            if i == 1:
                for tried in range(4):
                    self.request(self.ago(seconds=90 - 20 * tried), "position_monitor", "close", uic=self.turbos[0][0], position=position, action=action, taken=False, price=4.4, reason="Stoploss hit at -8.0%")
                self.add("position_worst", position_id=position, worst_percent=-8.0, updated_at=self.now)

    # ── into the database ──

    def put(self, place) -> None:
        from src.database import postgres

        async def write(connection):
            for back in range(DAYS // 28 + 2):
                await postgres.ensure_month_partitions(connection, "price_bar_10s", (self.now - datetime.timedelta(days=28 * back)).date())
            for table, rows in self.rows.items():
                for names, same in itertools.groupby(rows, key=tuple):  # those that say the same things
                    marks = ", ".join(f"${i}" for i in range(1, len(names) + 1))
                    await connection.executemany(f"INSERT INTO {table} ({', '.join(names)}) VALUES ({marks}) ON CONFLICT DO NOTHING", [list(row.values()) for row in same])

        place.on_a_connection(write)
        place.sql("INSERT INTO trade_risk_state (key, value_time) VALUES ('last_loss', $1)", self.ago(minutes=12))
