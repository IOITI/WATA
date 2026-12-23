"""What the console reads of WATA's database before a run is asked for: ``internal/admin/backtests``."""

import os
from datetime import date, datetime, timedelta, timezone
from unittest import mock

from conformance.reference import answers
from conformance.reference.console_runs import (
    RULE,
    RUNS,
    Life,
    a_body,
    a_by,
    a_period,
    a_told,
    a_world,
    given_rows,
    pick,
    played,
    raised_rows,
    real_rows,
    received,
)

READINGS = ("balance", "received", "positions", "raised", "turbos", "listened", "bars", "orders")


class Database:
    """WATA's database, as a step fills it: what each reading finds, or that it is down for it. What it is asked is heard."""

    def __init__(self, life, holds):
        self.life, self.holds = life, holds

    def read(self, name, *asked):
        from src.admin.errors import DatabaseUnavailable

        self.life.heard.append(" ".join(["read", name, *map(str, asked)]))
        if name in self.holds["down"]:
            raise DatabaseUnavailable("down")
        found = self.holds.get(name)
        if isinstance(found, dict) and "times" in found:  # so many of a row, one after the other
            row = real_rows([found["row"]])[0]
            return [{**row, "id": i + 1, "raised_at": row["raised_at"] + timedelta(seconds=i * found["every"])} for i in range(found["times"])]
        return real_rows(found) if isinstance(found, list) else found

    async def last_balance(self):
        return self.read("balance")

    async def balance_before(self, day):
        return self.read("balance_before", day)

    async def performance(self, start=None, end=None):
        return {"daily": self.read("performance", start) or []}

    async def journal_between(self, first, last):
        return self.read("received", first, last) or []

    async def closed_positions(self, first, last):
        return self.read("positions", first, last) or []

    async def rule_signals(self, rule, first, last, limit):
        return self.read("raised", rule, first, last, limit) or []

    async def backtest_turbo_days(self, indice, first, last):
        return self.read("turbos", indice, first, last) or []

    async def backtest_recorder_days(self, first, last):
        return self.read("listened", first, last) or []

    async def capital_instrument(self, epic):
        return {"id": epic}

    async def backtest_asset_days(self, provider, instrument, first, last):
        return self.read("bars", provider, instrument, first, last) or []

    async def execution_rows(self, start, end):
        orders = self.read("orders", start.isoformat(), end.isoformat())
        return {name: real_rows(rows) for name, rows in (orders or {}).items()}


class Asking(Life):
    """The service with a database beside it."""

    def at_its_time(self):
        """What is read now is read at the time it is in this life."""
        from src.admin import backtest_requests

        life = self

        class Clock(datetime):
            @classmethod
            def now(cls, tz=None):
                return datetime.fromtimestamp(life.now, tz)

        return mock.patch.object(backtest_requests, "datetime", Clock)

    async def reads(self, given, of, *arguments, **named):
        from src.admin import backtest_requests

        with self.at_its_time():
            return await getattr(backtest_requests, of)(Database(self, given["database"]), *arguments, **named)

    async def do_ask(self, given):
        return await self.reads(given, "ask_backtest", self.service, given["body"], **self.asked(given))

    async def do_balance(self, given):
        return await self.reads(given, "last_balance")

    async def do_measured_orders(self, given):
        return await self.reads(given, "measured_orders", self.service)

    async def do_newest_raised(self, given):
        from zoneinfo import ZoneInfo

        first, rows = await self.reads(given, "newest_raised", RULE, given["name"], date.fromisoformat(given["from"]), date.fromisoformat(given["to"]),
                                       ZoneInfo(given["zone"]), 20_000)
        return [first.isoformat(), len(rows), [row["id"] for row in rows[:2] + rows[-2:]]]

    async def do_coverage(self, given):
        from src.admin.data import PriceHistory

        return await self.reads(given, "coverage", PriceHistory(os.path.join(self.root, "prices")), given["zone"], self.told["longest"],
                                date.fromisoformat(given["from"]), date.fromisoformat(given["to"]), indice=given["indice"], asset=given["asset"],
                                source=given["source"], rule=given["rule"])

    async def do_execution(self, given):
        days = [date.fromisoformat(given[end]) if given[end] else None for end in ("from", "to")]
        found = await self.reads(given, "execution", given["zone"], *days)
        return {"from": found["from"], "to": found["to"]}  # what is measured has questions of its own


def a_database(draw, **holds) -> dict:
    return {**{name: given_rows(rows) if isinstance(rows, list) else rows for name, rows in holds.items()},
            "down": [name for name in READINGS if draw.random() < 0.08]}


def many(draw, day: date) -> dict:
    """As many signals as a run of them takes, or one less, over some hours or some days."""
    [row] = given_rows([{"id": 0, "rule_id": RULE, "action": "long", "script_version": 1,
                         "raised_at": datetime(day.year, day.month, day.day, draw.randrange(24), draw.randrange(60), tzinfo=timezone.utc)}])
    return {"row": row, "times": draw.choice((20_000, 20_000, 19_999)), "every": draw.choice((1, 3, 30))}


def asks(draw, first, last):
    """A run asked for, of signals that are in the database or of a script's."""
    kind = draw.choice(["journal", "journal", "raised", "raised", "pine", "sweep"])
    body = a_body(draw, kind, first, last)
    if draw.random() < 0.3:
        if draw.random() < 0.5 and isinstance(body.get("sweep"), dict):
            body["sweep"] = {"axes": [{"name": "execution", "values": ["fixed", "measured"]}]}
        else:
            body["changes"] = {**(body.get("changes") or {}), "execution": draw.choice(["measured", "measured", "fixed"])}
    way = draw.random()
    if way < 0.1:
        body.update(pick(draw, {"from": None}, {"to": "soon"}, {"to": 7}, {"from": "20261013"}))
    elif way < 0.2 and kind == "raised":
        body["source"]["rule"] = pick(draw, None, "a1", {"id": "a1"}, {"id": RULE.upper()}, {"id": 12}, {})
    elif way < 0.23:
        body = pick(draw, {}, {"source": "journal"}, {"source": {"kind": "ta_signals"}})
    raised = many(draw, first) if draw.random() < 0.1 else pick(draw, raised_rows(draw, first), raised_rows(draw, first), [])
    return "ask", {"body": body, "by": a_by(draw), "database": a_database(
        draw, received=pick(draw, received(draw, first, last), received(draw, first, last), []), raised=raised,
        positions=pick(draw, [], [{"position_id": "1", "opened": datetime(2026, 10, 13, 7, tzinfo=timezone.utc), "x": 1.5}]))}


def covers(draw, first, last):
    """What was recorded over some days."""
    days = [first + timedelta(days=n) for n in range(-1, (last - first).days + 2)]
    inside = [day for day in days if first <= day <= last]

    def moment(day, hour):
        return datetime(day.year, day.month, day.day, hour, draw.randrange(60), draw.choice((0, 10)), tzinfo=timezone.utc)

    turbos = [{"day": day, "direction": way, "turbos": draw.randrange(1, 90), "first_ts": moment(day, draw.randrange(0, 9)), "last_ts": moment(day, draw.randrange(10, 23))}
              for day in inside for way in ("long", "short") if draw.random() < 0.7]
    counted = lambda name, most: [{"day": day, name: draw.randrange(most)} for day in inside if draw.random() < 0.7]  # noqa: E731
    signals = received(draw, first - timedelta(days=1), last + timedelta(days=1))
    return "coverage", {
        "from": first.isoformat(), "to": last.isoformat(), "indice": draw.choice(("us100", "us100", "ger40")), "zone": draw.choice(("Europe/Paris", "UTC", "America/New_York")),
        "asset": draw.choice((None, "", "capital/US100", "capital/us100", "dukascopy/us100", "dukascopy/US100", "dukascopy/other", "saxo/12", "saxo/012", "saxo", "yahoo/x", "us100")),
        "source": draw.choice(("pine", "journal", "ta_signals")), "rule": draw.choice((None, RULE, RULE)),
        "database": a_database(draw, turbos=turbos, listened=counted("listened", 8640), bars=counted("bars", 8640), received=signals, raised=raised_rows(draw, first)),
    }


def others(draw, first, last):
    """What is read beside a run: the account's value, WATA's orders, the signals of a run kept up to date."""
    what = draw.choice(("balance", "measured_orders", "newest_raised", "execution", "execution"))
    if what == "balance":
        return what, {"database": a_database(draw, balance=draw.choice((None, 21.82, 1500.0, 0.0)))}
    if what == "measured_orders":
        return what, {"database": a_database(draw)}
    if what == "newest_raised":
        rows = many(draw, first) if draw.random() < 0.7 else raised_rows(draw, first)
        return what, {"name": draw.choice(("R60", "Été d'hiver")), "from": first.isoformat(), "to": last.isoformat(), "zone": draw.choice(("Europe/Paris", "America/New_York")),
                      "database": a_database(draw, raised=rows)}
    ends = draw.choice(((None, None), (first, None), (None, last), (first, last), (last, first - timedelta(days=1)), (last - timedelta(days=365), last), (last - timedelta(days=366), last)))
    return what, {"from": ends[0] and ends[0].isoformat(), "to": ends[1] and ends[1].isoformat(), "zone": draw.choice(("Europe/Paris", "UTC", "America/New_York")),
                  "database": a_database(draw)}


def every_way(draw):
    """Each way of a reading, once: what it finds, that there is too much, that the database is down for it, that it is not asked well."""
    first, last = date(2026, 10, 13), date(2026, 10, 15)
    days = {"from": first.isoformat(), "to": last.isoformat()}
    row = given_rows([{"id": 1, "raised_at": datetime(2026, 10, 13, 6, 30, tzinfo=timezone.utc), "action": "long", "script_version": 1}])[0]

    def holds(*down, **of):
        return {"database": {**{name: given_rows(rows) if isinstance(rows, list) else rows for name, rows in of.items()}, "down": list(down)}}

    for given in (holds(balance=1500.0), holds(balance=None), holds("balance")):
        yield "balance", given
    for down in ((), ("orders",)):
        yield "measured_orders", holds(*down)
        yield "execution", {"from": None, "to": None, "zone": "Europe/Paris", **holds(*down)}
    for ends in ((last, first), (date(2025, 10, 14), last), (date(2025, 10, 15), last)):
        yield "execution", {"from": ends[0].isoformat(), "to": ends[1].isoformat(), "zone": "Europe/Paris", **holds()}
    for times, every in ((20_000, 12), (20_000, 1), (19_999, 12)):
        yield "newest_raised", {"name": "Été d'hiver", **days, "zone": "Europe/Paris", **holds(raised={"row": row, "times": times, "every": every})}
    yield "newest_raised", {"name": "R60", "from": first.isoformat(), "to": first.isoformat(), "zone": "Europe/Paris", **holds(raised={"row": row, "times": 20_000, "every": 1})}

    chart = {"asset": {"provider": "capital", "key": "US100"}, "side": "bid", "bars": {"type": "range", "ticks": 60}}
    rule = {"kind": "ta_signals", "rule": {"id": RULE, "name": "Cross"}}
    plain, replayed = {**days, "indice": "us100", "chart": chart, "source": rule}, {**days, "indice": "us100", "chart": chart, "source": {"kind": "journal"}}
    signals = [{"id": 1, "signal_uuid": "one", "action": "long", "indice": "us100", "received_timestamp": None,
                "decided_at": datetime(2026, 10, 14, 7, tzinfo=timezone.utc)},
               {"id": 2, "signal_uuid": "two", "action": "short", "indice": "ger40", "received_timestamp": datetime(2026, 10, 14, 8, tzinfo=timezone.utc)}]
    asked = [
        (plain, holds(raised=raised_rows(draw, first))), (plain, holds(raised={"row": row, "times": 20_000, "every": 1})), (plain, holds("raised")),
        (replayed, holds(received=signals, positions=[{"position_id": "1"}])), (replayed, holds("positions", received=signals)),
        (replayed, holds("received")), (replayed, holds(received=[])), ({**replayed, "to": "soon"}, holds()), ({**plain, "from": None}, holds()),
        ({**replayed, "changes": {"execution": "measured"}}, holds(received=signals)),
        ({**replayed, "sweep": {"axes": [{"name": "execution", "values": ["fixed", "measured"]}]}}, holds("orders", received=signals)),
        *(({**plain, "source": source}, holds()) for source in ({"kind": "ta_signals"}, {"kind": "ta_signals", "rule": "a1"}, {"kind": "ta_signals", "rule": {"id": "a1"}}, "journal", None)),
        ({}, holds()),
    ]
    for body, given in asked:
        yield "ask", {"body": body, "by": None, **given}

    period = {**days, "indice": "us100", "zone": "Europe/Paris", "asset": None, "source": "pine", "rule": None}
    counted = {"listened": [{"day": first, "listened": 47}], "bars": [{"day": last, "bars": 9}],
               "turbos": [{"day": first, "direction": way, "turbos": 3, "first_ts": datetime(2026, 10, 13, hour, tzinfo=timezone.utc), "last_ts": datetime(2026, 10, 13, 20 - hour, tzinfo=timezone.utc)}
                          for way, hour in (("long", 7), ("short", 6))]}
    for asset in ("capital/US100", "saxo/012", "dukascopy/us100", "dukascopy/US 100", "saxo/one", "capital/", "yahoo/x", "us100"):
        yield "coverage", {**period, "asset": asset, **holds(**counted)}
    for asset, down in (("capital/US100", "turbos"), ("capital/US100", "listened"), ("saxo/12", "bars"), ("dukascopy/us100", "turbos"), ("saxo/one", "turbos")):
        yield "coverage", {**period, "asset": asset, "source": "journal", **holds(down, **counted, received=signals)}
    for source, of, down in (("journal", None, ()), ("journal", None, ("received",)), ("ta_signals", RULE, ()), ("ta_signals", RULE, ("raised",)), ("ta_signals", None, ()), ("ta_signals", "a1", ())):
        yield "coverage", {**period, "source": source, "rule": of, **holds(*down, received=signals, raised=raised_rows(draw, first))}
    yield "coverage", {**period, "from": "2025-10-14", **holds()}
    yield "coverage", {**period, "to": "2026-10-12", **holds()}


@answers(RUNS, "requests", count=20)
def requests(draw, count):
    """What is read before a run is asked for, and what there is to ask for."""
    world = a_world()
    fetched = [("file", {"path": f"prices/dukascopy/bars/us100/{name}.csv.gz", "text": "fetched"}) for name in ("2026-10-13", "soon")]
    yield played(world, a_told(), lambda life: iter([*fetched, *every_way(draw)]), works=False, player=Asking)
    for number in range(count - 1):
        first, last = a_period(draw)
        steps = [("file", {"path": f"prices/dukascopy/bars/us100/{name}", "text": "fetched"})
                 for name in (f"{first}.csv.gz", f"{last}.csv.gz", "notes.txt", "soon.csv.gz", "20261014.csv.gz") if draw.random() < 0.6]
        if draw.random() < 0.3:  # the day changes at Paris, or in New York
            steps.append(("wait", {"seconds": draw.choice((2, 5, 8)) * 3600}))
        for _ in range(draw.choice((1, 2, 3))):
            steps.append((asks, asks, covers, covers, others)[draw.randrange(5)](draw, first, last))
        told = a_told(config=draw.choice(["example"] * 8 + ["two", "absent"]), longest=draw.choice((365, 365, 365, 3)))
        yield played(world, told, lambda life, steps=steps: iter(steps), works=False, player=Asking)
