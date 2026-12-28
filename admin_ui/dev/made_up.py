"""
What the made-up WATA of the development console (console.py) leaves in its database, where WATA's services leave it: the
trades, the signals, the prices and an engine's work of the last weeks, as the modules beside this one make them up
(fake_api.py, fake_prices.py, fake_capital.py, fake_ta.py). Then what goes on while the console runs: quotes, live values,
ticks, a position sold as the pages ask.
"""

import asyncio
import json
import random
from datetime import datetime, timedelta, timezone

import asyncpg
import pika

import fake_api
import fake_capital
import fake_prices
import fake_recorded
import fake_ta
from src.admin.ta_rules import LIVE
from src.price_recorder.export import COLUMNS

UTC = timezone.utc
STARTED = datetime.now(UTC) - timedelta(hours=3)
PRICES = [f"{side}_{name}" for side in ("bid", "ask") for name in ("open", "high", "low", "close")]
assert set(PRICES) < set(COLUMNS)
BARS = ["ts", "instrument_id", *PRICES, "updates"]
# An engine's tick begins this long after the ten seconds it reads.
TICK_AFTER = timedelta(milliseconds=40)
MONITORED_DAYS = 7


def moment(seconds: float) -> datetime:
    return datetime.fromtimestamp(seconds, UTC)


class Tables:
    """WATA's tables, over one connection taken in turns: rows are given by the names of the columns, those of no column left out."""

    def __init__(self, connection):
        self._connection = connection
        self._turn = asyncio.Lock()
        self._columns: dict[str, list[str]] = {}
        self._written: dict[str, dict] = {}

    @classmethod
    async def at(cls, dsn: str) -> "Tables":
        connection = await asyncpg.connect(dsn)
        # As COPY takes it: a byte that says its version, then the text.
        await connection.set_type_codec("jsonb", encoder=lambda value: b"\x01" + json.dumps(value).encode(), decoder=lambda value: json.loads(value[1:]),
                                        schema="pg_catalog", format="binary")
        return cls(connection)

    async def close(self) -> None:
        await self._connection.close()

    async def ask(self, statement: str, *arguments) -> list:
        async with self._turn:
            return await self._connection.fetch(statement, *arguments)

    async def _named(self, table: str, row: dict) -> list[str]:
        if table not in self._columns:
            found = await self.ask("SELECT attname FROM pg_attribute WHERE attrelid = $1::regclass AND attnum > 0 AND NOT attisdropped", table)
            self._columns[table] = [one["attname"] for one in found]
        return [name for name in self._columns[table] if name in row]

    async def put(self, table: str, key: str, rows: list[dict]) -> None:
        """Each row written, over the one of the same key if there is one."""
        if not rows:
            return
        names = await self._named(table, rows[0])
        keys = key.split()
        values = ", ".join(f"${i}" for i in range(1, len(names) + 1))
        changed = ", ".join(f"{name} = EXCLUDED.{name}" for name in names if name not in keys)
        async with self._turn:
            await self._connection.executemany(
                f"INSERT INTO {table} ({', '.join(names)}) VALUES ({values}) ON CONFLICT ({', '.join(keys)}) DO UPDATE SET {changed}",
                [[row.get(name) for name in names] for row in rows])

    async def copy(self, table: str, columns: list[str], rows) -> None:
        async with self._turn:
            await self._connection.copy_records_to_table(table, columns=columns, records=rows)

    async def keep(self, table: str, key: str, rows: list[dict]) -> None:
        """Those of the rows that changed since they were last given here, written."""
        known = self._written.setdefault(table, {})
        new = [row for row in rows if known.get(row[key]) != row]
        await self.put(table, key, new)
        known.update({row[key]: dict(row) for row in new})


# ── the trades and the signals ──


class Trading(fake_api.FakeQueries):
    """The made-up trades, orders, requests and signals, in memory; ``keep`` writes in the tables what changed of them."""

    def __init__(self, scripts, now: datetime):
        super().__init__()
        self.ta_engine = Engine(scripts, STARTED)
        self._draw = random.Random(5)
        for trade in fake_prices.trades(fake_prices.INDEX, now - timedelta(days=12), now, now):
            self._traded(trade, next((entry for entry in self.journal if entry["outcome"] == "executed" and not entry["position_id"]
                                      and abs(entry["decided_at"] - trade["execution_time_open"]) < timedelta(seconds=5)), None))
        self._raised(now)

    def _traded(self, position: dict, signal: dict | None) -> None:
        """A position with its orders, the requests they were, and the signal it came from."""
        self.positions.append(position)
        reason = position["position_close_reason"]
        for purpose, side, at, price in (("open", "Buy", position["execution_time_open"], position["position_open_price"]),
                                         ("close", "Sell", position["execution_time_close"], position["position_close_price"])):
            if at is None:
                continue
            marks = fake_api.order_marks(self._draw, purpose, at)
            order = {
                **{name: position[name] for name in ("action", "position_id", "instrument_name", "instrument_symbol", "instrument_uic", "instrument_currency")},
                "buy_sell": side, "order_id": f"{8 if side == 'Buy' else 9}{position['position_id']}", "order_amount": position["position_amount"],
                "order_type": "Market", "order_kind": "main" if side == "Buy" else "close", "order_time": marks["sent_at"], "related_order_id": [],
                "instrument_price": price, "order_cost": None, **marks,
            }
            self.orders.append(order)
            self.requests.append(fake_api.fake_request(
                marks["sent_at"], order, answered_ms=int((marks["accepted_at"] - marks["sent_at"]).total_seconds() * 1000),
                reason=reason if side == "Sell" else None, signal_uuid=signal["signal_uuid"] if signal and side == "Buy" else None))
            if side == "Buy":
                position["order_id"] = order["order_id"]
                if signal:
                    signal.update(position_id=position["position_id"], order_id=order["order_id"])

    def _raised(self, now: datetime) -> None:
        """What the trader made of the signals that the made-up engine sent, and TradingView's near them."""
        decisions = {}
        for signal in self.ta_engine.signals(limit=10**9):
            if decision := signal["trader"]:
                decisions[decision["position_id"]] = entry = {
                    "signal_uuid": signal["signal_uuid"], "action": signal["action"], "indice": signal["indice"], "confidence": None,
                    "signal_timestamp": signal["bar_closed_at"], "received_timestamp": signal["sent_at"], "order_id": None, **decision,
                }
                self.journal.append(entry)
        for position in self.live_rule_positions():
            signal = decisions[position["position_id"]]
            amount, held = 40, position["execution_time_close"] - position["execution_time_open"]
            opened = signal["received_timestamp"] + timedelta(seconds=self._draw.uniform(0.4, 1.1))
            paid, sold = position["position_open_price"], position["position_close_price"]
            self._traded({
                **position, "position_amount": amount, "position_total_open_price": round(paid * amount, 2), "position_total_close_price": round(sold * amount, 2),
                "position_profit_loss": round((sold - paid) * amount, 2), "position_kind": "main", "related_order_id": [], "instrument_symbol": "SG-NDX-L9",
                "instrument_currency": "EUR", "execution_time_open": opened, "execution_time_close": min(opened + held, now - timedelta(minutes=1)),
            }, signal)
        for back in range(10):
            self.journal += self.ta_engine.others("us100", (now - timedelta(days=back)).date())

    async def keep(self, tables: Tables) -> None:
        def least(position):
            found = position.get("position_min_performance_percent")
            return found if found is not None else min(position["position_total_performance_percent"] or 0, 0) - 1.1

        await tables.keep("turbo_data_position", "position_id", self.positions)
        await tables.keep("position_worst", "position_id", [
            {"position_id": one["position_id"], "worst_percent": least(one), "updated_at": fake_api.activity_time(one)} for one in self.positions])
        await tables.keep("turbo_data_order", "order_id", self.orders)
        await tables.keep("order_execution", "order_id", [order for order in self.orders if order["sent_at"]])
        await tables.keep("order_request", "request_id", self.requests)
        await tables.keep("signal_journal", "signal_uuid", self.journal)
        await tables.keep("signal_alert_time", "signal_uuid", [
            {"signal_uuid": one["signal_uuid"], "alert_timestamp": one["received_timestamp"] - timedelta(seconds=0.4)}
            for one in self.journal if one["received_timestamp"]])

    async def balances(self, tables: Tables, now: datetime) -> None:
        """What the account was worth each day, up to what it is said to be worth today."""
        today, worth = now.date(), await self.last_balance()
        gained = {}
        for position in self.positions:
            if position["execution_time_close"]:
                day = position["execution_time_close"].date()
                gained[day] = gained.get(day, 0.0) + (position["position_profit_loss"] or 0.0)
        rows = []
        for back in range(120):
            day = today - timedelta(days=back)
            if day.weekday() < 5:
                rows.append({"date_day": day, "total_value": round(worth, 2), "recorded_at": min(datetime(day.year, day.month, day.day, 20, 5, tzinfo=UTC), now)})
                worth = max(worth - gained.get(day, 0.0), 1.0)
        await tables.put("account_balance_history", "date_day", rows)


# ── the engine ──


class Engine(fake_ta.FakeEngine):
    """The made-up engine, whose signals are raised at a tick of its own, and what it measured of itself tick by tick."""

    def __init__(self, scripts, started_at: datetime):
        super().__init__(scripts, started_at)
        self._left: dict[str, datetime | None] = {}

    def _let_go(self, rule: dict, now: datetime) -> datetime | None:
        """The same moment whenever it is asked: its ticks say it too."""
        if rule["id"] not in self._left:
            self._left[rule["id"]] = super()._let_go(rule, now)
        return self._left[rule["id"]]

    def signals(self, *asked, **more) -> list[dict]:
        found = super().signals(*asked, **more)
        for signal in found:
            closed = signal["bar_closed_at"]
            signal["raised_at"] = closed + TICK_AFTER
            if signal["sent_at"]:
                signal["sent_at"] = closed + timedelta(milliseconds=60 + signal["id"] % 70)
        return found

    def measured(self, start: int, end: int) -> tuple[list[dict], list[dict]]:
        """The ticks that began in a period and the runs of their rules: rows of ta_engine_tick and of ta_rule_run."""
        on, ticks, runs, about = self._on(), [], [], None
        left = {rule["id"]: self._let_go(rule, datetime.now(UTC)) for rule in on}
        raised = {(one["rule_id"], one["bar_closed_at"]) for one in self.signals(moment(start).date(), moment(end).date(), limit=10**9)}
        for second in range(start - start % 10, end, 10):
            at = moment(second)
            began, draw = at + TICK_AFTER, random.Random(second)
            if about is None or second % 600 == 0:
                about, took = self._tick(at), {rule["id"]: self._run_ms(rule, at) for rule in on}
                slowest = second + 10 * draw.randrange(1, 59)
            restarted = (at.hour, at.minute, at.second) == (21, 15, 0)
            milliseconds = round(about["tick_max_ms"] if second == slowest else max(draw.gauss(about["tick_p50_ms"], 9), 12))
            due = [rule for rule in on if restarted or second % self._seconds_of(rule) == 0]
            checked = [rule for rule in on if (second // 10) % 60 == 7 + on.index(rule)]
            ticks.append({
                "tick_at": began, "ended_at": began + timedelta(milliseconds=3800 if restarted else milliseconds), "milliseconds": 3800 if restarted else milliseconds,
                "read_ms": 4, "rows_read": 1, "write_ms": 3, "covered_until": at, "rules_on": len(on), "runs": len(due), "loads": len(on) if restarted else 0,
                "failed": 0, "deferred_rules": [], "skipped": 0, "restarted": restarted, "error": None, "runner_starts": 1, "shadow_runner_starts": 1,
                "live_rss_mb": about["live_rss_mb"], "live_peak_mb": about["live_rss_mb"] + 18, "shadow_rss_mb": about["shadow_rss_mb"],
                "shadow_peak_mb": about["shadow_rss_mb"] and about["shadow_rss_mb"] + 12, "engine_rss_mb": about["engine_rss_mb"],
                "memory_used_mb": about["memory_used_mb"], "memory_limit_mb": about["memory_limit_mb"], "oom_kills": 0,
                "figures": {
                    **({"first": True} if at - timedelta(seconds=10) < self._started_at <= at else {}),
                    **({"checks": [{
                        "rule_id": rule["id"], "mode": rule["mode"], "runner": self._runner(rule), "outcome": "ok", "same": True, "ms": round(took[rule["id"]][2] * 12),
                    } for rule in checked]} if checked else {}),
                },
            })
            for rule in due:
                median, late, longest = took[rule["id"]]
                gone = left[rule["id"]] is not None and at >= left[rule["id"]]  # its run no longer continued, so whole each time
                spent = round(draw.gauss(4400, 60) if gone else longest if second == slowest else max(draw.gauss(median, (late - median) / 2), 3))
                ended = began + timedelta(milliseconds=2 + spent)
                runs.append({
                    "rule_id": rule["id"], "tick_at": began, "mode": rule["mode"], "runner": self._runner(rule), "kind": "load" if restarted else "append",
                    "started_at": began + timedelta(milliseconds=2), "ended_at": ended, "done_at": ended, "milliseconds": spent, "pinets_ms": max(spent - 4, 1),
                    "bars_given": 1380 if restarted else 1, "bars_held": 1380 + second % 86_400 // self._seconds_of(rule), "bar_closed_at": at, "asks": 0, "asks_ms": 0,
                    "alerts": int((rule["id"], at) in raised), "signals": int((rule["id"], at) in raised), "outcome": "ok", "detail": None,
                    "figures": {} if restarted else {"continued": not gone, **(
                        {"left_continued": fake_ta.LET_GO, "cause": "heap"} if gone and at - timedelta(seconds=10) < left[rule["id"]] else {})},
                })
        return ticks, runs

    @staticmethod
    def _runner(rule: dict) -> str:
        return "live" if rule["mode"] == LIVE else "shadow"

    async def says(self, tables: Tables) -> None:
        """Its state, and each rule's."""
        await tables.put("ta_engine_state", "id", [{"id": 1, **self.state()}])
        await tables.put("ta_rule_state", "rule_id", [{"rule_id": rule, **state} for rule, state in self.rule_states().items()])


# ── the prices ──


def turbo_bars(start: datetime, end: datetime, now: datetime) -> list[tuple]:
    """The recorder's ten seconds of every made-up instrument: a frozen quote is the last one written again, received from nobody."""
    rows = []
    for instrument in fake_prices.INSTRUMENTS:
        last = None
        for second, *quotes, updates in fake_prices.bars(instrument["id"], start, end, 10, 10**9, now):
            if last and fake_prices.frozen_at(instrument["id"], second):
                quotes, updates = [last[3]] * 4 + [last[7]] * 4, 0
            last = quotes
            rows.append((moment(second), instrument["id"], *quotes, updates))
    return rows


async def recorded(tables: Tables, now: datetime) -> None:
    """What the price recorder and the Capital.com feed kept of the last weeks."""
    for table in ("price_bar_10s", "capital_bar_10s"):
        await tables.ask(f"CREATE TABLE IF NOT EXISTS {table}_all PARTITION OF {table} DEFAULT")
    days = fake_recorded.recorded_days(now)
    first = now - timedelta(days=fake_prices.RECORDED_DAYS)
    await tables.put("price_instrument", "id", [{**one, "first_seen_at": first, "last_seen_at": now} for one in fake_prices.INSTRUMENTS])
    await tables.put("capital_instrument", "id", [{
        **fake_capital.INSTRUMENT, "opening_hours": fake_capital.HOURS, "first_seen_at": now - timedelta(days=fake_capital.HISTORY_DAYS), "last_seen_at": now}])
    counted = []
    for day in days:
        start, end = fake_recorded.day_bounds(day)
        await tables.copy("price_bar_10s", BARS, turbo_bars(start, end, now))
        await tables.copy("price_recorder_coverage", ["ts", "feed_ok", "instruments", "bars"],
                          [(row["ts"], row["feed_ok"], 7, 7 if row["feed_ok"] else 0) for row in fake_prices.coverage(start, end, now)])
        for instrument, volume in fake_prices.DAILY_VOLUMES.items():
            counted += [(instrument, start + timedelta(hours=8 + quarter), round(volume * quarter / 14)) for quarter in range(1, 15)
                        if start + timedelta(hours=8 + quarter) < now]
    await tables.copy("price_volume", ["instrument_id", "ts", "day_volume"], counted)
    # The recorder says that it runs at a weekend too, whose days are none of those recorded.
    await tables.put("price_recorder_coverage", "ts", [{**row, "instruments": 7, "bars": 7 if row["feed_ok"] else 0}
                                                       for row in fake_prices.coverage(now - timedelta(minutes=1), now, now)])
    first = now - timedelta(days=fake_capital.HISTORY_DAYS)
    await index_kept(tables, fake_capital.ten_second_bars(first, now, now))
    await tables.ask("""INSERT INTO capital_coverage (ts, feed_ok, instruments, bars)
                        SELECT every, bar.ts IS NOT NULL, 1, (bar.ts IS NOT NULL)::int FROM generate_series(
                            (SELECT min(ts) FROM capital_bar_10s), (SELECT max(ts) FROM capital_bar_10s), interval '10 seconds') AS every
                        LEFT JOIN capital_bar_10s bar ON bar.ts = every""")
    await tables.ask("""INSERT INTO capital_minute (instrument_id, ts, bid_open, bid_high, bid_low, bid_close, ask_open, ask_high, ask_low, ask_close, volume)
                        SELECT instrument_id, date_trunc('minute', ts), min(bid_open), max(bid_high), min(bid_low), max(bid_close), min(ask_open), max(ask_high),
                               min(ask_low), max(ask_close), sum(updates * 3 + 4) FROM capital_bar_10s GROUP BY 1, 2""")
    await tables.ask("ANALYZE")


async def index_kept(tables: Tables, rows: list[list]) -> None:
    """The index's ten seconds, as the Capital.com feed writes them."""
    await tables.copy("capital_bar_10s", BARS, [(moment(row[0]), fake_capital.INSTRUMENT["id"], *row[1:]) for row in rows])


# ── what goes on ──


class Life:
    """What WATA's services do while the console runs, and what they make of what the pages ask."""

    def __init__(self, trading: Trading, tables: Tables, rabbitmq: str, lost: float = 0):
        self.trading, self.services = trading, fake_api.FakeServices(trading)
        self._tables, self._lost = tables, lost  # percent of the account, today; 0 where orders are not sized to it
        login, _, host = rabbitmq.rpartition("@")
        name, _, port = host.partition(":")
        self._broker = pika.BlockingConnection(pika.ConnectionParameters(name, int(port), credentials=pika.PlainCredentials(*login.split(":", 1))))
        self._channel = self._broker.channel()
        self._channel.exchange_declare("wata.prices", "topic", durable=False)
        for queue, durable in (("trading-ops", True), ("telegram_channel", False)):
            self._channel.queue_declare(queue, durable=durable)

    async def go_on(self) -> None:
        """Until it is cancelled."""
        async with asyncio.TaskGroup() as group:
            group.create_task(self._quotes())
            group.create_task(self._each_second())
            group.create_task(self._each_ten_seconds())

    async def _quotes(self) -> None:
        """The index's quotes on RabbitMQ and its bars in the database, through the feed's own code (fake_capital.py)."""
        bars = asyncio.Queue()

        def said(message: dict) -> None:
            self._channel.basic_publish("wata.prices", f"capital.{message['type']}.{fake_capital.EPIC}", json.dumps(message).encode())
            if message["type"] == "bar":
                bars.put_nowait(message["bar"])

        running = await fake_capital.source(said)
        try:
            while True:
                await index_kept(self._tables, [await bars.get()])
        finally:
            await running.close()

    async def _each_second(self) -> None:
        while True:
            for queue in ("trading-ops", "telegram_channel"):
                while (got := self._channel.basic_get(queue, auto_ack=True))[0]:
                    if queue == "telegram_channel":
                        print(f"[made up] Telegram: {got[2].decode(errors='replace')}", flush=True)
                    else:
                        await self.services.publish_ops(json.loads(got[2]))
            paused = await self._tables.ask("SELECT value_time FROM trade_risk_state WHERE key = 'entries_paused_since'")
            self.trading.paused_since = paused[0]["value_time"] if paused else None
            held = await self.trading.open_positions()
            await self._tables.put("position_live_value", "position_id", [{
                "position_id": one["position_id"], "bid": one["live_bid"], "performance_percent": one["live_performance_percent"], "observed_at": one["live_observed_at"],
            } for one in held])
            await self.trading.keep(self._tables)
            await self._logged_in()
            await asyncio.sleep(1)

    async def _logged_in(self) -> None:
        """A code that Saxo's page gave, handed over from the console: exchanged at once."""
        now = datetime.now(UTC)
        given = await self._tables.ask("UPDATE saxo_auth_code SET consumed_at = $1, consumed_by = 'trader' WHERE sealed IS NOT NULL AND consumed_at IS NULL RETURNING environment", now)
        for one in given:
            await self._tables.put("saxo_token", "environment", [saxo_token(now, environment=one["environment"])])

    async def _each_ten_seconds(self) -> None:
        engine, until = self.trading.ta_engine, int(datetime.now(UTC).timestamp()) // 10 * 10
        while True:
            now = datetime.now(UTC)
            bucket = int(now.timestamp()) // 10 * 10
            beats = await self.trading.service_heartbeats()
            if self._lost:
                beats["trader"]["figures"]["day_limit"] = day_limit(self._lost)
            await self._tables.put("service_heartbeat", "service", [{"service": service, **beat} for service, beat in beats.items()])
            await self._tables.put("capital_feed_state", "id", [{"id": 1, **fake_capital.feed_state(now)}])
            await engine.says(self._tables)
            if bucket > until:
                ticks, runs = engine.measured(until + 10, bucket + 1)
                await self._tables.put("ta_engine_tick", "tick_at", ticks)
                await self._tables.put("ta_rule_run", "rule_id tick_at", runs)
                await self._tables.put("ta_signal", "id", [one for one in engine.signals(now.date(), now.date()) if one["raised_at"] > moment(until)])
                start, end = moment(until - 10), moment(bucket)
                await self._tables.put("price_bar_10s", "instrument_id ts", [dict(zip(BARS, row)) for row in turbo_bars(start, end, end + timedelta(seconds=10))])
                await self._tables.put("price_recorder_coverage", "ts", [
                    {**row, "instruments": 7, "bars": 7 if row["feed_ok"] else 0} for row in fake_prices.coverage(start, end, end + timedelta(seconds=10))])
                until = bucket
            await asyncio.sleep(10 - datetime.now(UTC).timestamp() % 10 + 0.1)


def day_limit(lost: float) -> dict:
    """What the trader says of a day the account has lost so much of, by the example's limit of 25 %, its stop and its allowance."""
    room = max(0, 25 - lost)
    return {"day": datetime.now(UTC).date().isoformat(), "result_percent": -lost, "room_percent": room,
            "next_order_percent": round(min(100, 100 * room / ((100 - lost) * 0.17)), 1)}


def saxo_token(now: datetime, *, lapsed: bool = False, environment: str = "live") -> dict:
    """WATA's login to Saxo as its row says it, its tokens left out."""
    saved = now - timedelta(minutes=11)
    return {
        "environment": environment, "sealed": {}, "generation": 7, "saved_at": saved, "access_expires_at": saved + timedelta(minutes=20),
        "refresh_expires_at": saved + timedelta(minutes=-5 if lapsed else 60), "saved_by": "position_monitor", "needs_authorization_since": saved if lapsed else None,
        "last_refusal": "invalid_grant" if lapsed else None,
    }


async def begin(tables: Tables, scripts, now: datetime) -> Trading:
    """Everything there is before the console starts."""
    trading = Trading(scripts, now)
    engine = trading.ta_engine
    await recorded(tables, now)
    await trading.keep(tables)
    await trading.balances(tables, now)
    ticks, runs = engine.measured(int((now - timedelta(days=MONITORED_DAYS)).timestamp()), int(now.timestamp()))
    for table, rows in (("ta_engine_tick", ticks), ("ta_rule_run", runs)):
        names = list(rows[0])
        await tables.copy(table, names, [[row[name] for name in names] for row in rows])
    await tables.put("ta_signal", "id", engine.signals(limit=10**9))
    return trading
