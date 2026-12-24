"""
What asks the console's backtests for runs by itself once the market is closed: each finished day traded on paper, with its
reports (src/admin/paper.py), and the configurations made again (src/admin/backtest_nightly.py). Their lives, over the
service and its folder: each looks again when a step says so. The player is console_runs.py's, its database that of
console_requests.py. Everything is made up.
"""

import json
import os
from datetime import date, datetime, timedelta, timezone
from pathlib import Path
from zoneinfo import ZoneInfo

from conformance.reference import answers
from conformance.reference.console_lives import AGENT, Teller, from_a_rule
from conformance.reference.console_requests import Asking, Database
from conformance.reference.console_runs import CROSS_ID, OTHER_RULE, RULE, a_told, a_world, given_rows, pick, played

PAPER, NIGHTLY, HOURS = "internal/admin/paper", "internal/admin/nightly", "internal/admin/downloads"
THIRD_RULE, FOURTH_RULE = "c0c0c0c0c0c0", "d1d1d1d1d1d1"
PARIS = ZoneInfo("Europe/Paris")


class Evening(Asking):
    """The service with what asks it for runs by itself."""

    LOGS, EVENING = ("src.admin.backtests", "src.admin.paper", "src.admin.backtest_nightly"), True

    def __init__(self, root, world, told):
        self.database = Database(self, {"down": []})
        self.why_mute, self.judged = None, []
        super().__init__(root, world, told)

    def a_service(self):
        from src.admin.backtest_nightly import NightlyBacktests
        from src.admin.paper import PaperTrading
        from src.admin.ta_rules import RuleStore
        from src.admin.ta_scripts import ScriptStore

        service = super().a_service()
        both = {"backtests": service, "queries": self.database, "config_path": os.path.join(self.root, "config.json"), "clock": lambda: self.now}
        self.paper = PaperTrading(rules=RuleStore(ScriptStore(os.path.join(self.root, "ta"))), **both)
        self.nightly = NightlyBacktests(notify=self.says, verdict_runs=self.verdicts, **both)
        return service

    async def says(self, text):
        self.heard.append(f"said {text}")
        if self.why_mute:
            raise OSError(self.why_mute)

    def verdicts(self):
        if self.judged is None:
            raise ValueError("no verdict can be read")
        return self.judged

    async def step(self, what, given):
        with self.at_its_time():
            return await super().step(what, given)

    def do_holds(self, given):
        self.database.holds = given["database"]

    def do_mute(self, given):
        self.why_mute = given["why"]

    def do_verdicts(self, given):
        self.judged = given["runs"]

    async def do_paper_look(self, given):
        return await self.paper.catch_up()

    async def do_ask_report(self, given):
        await self.paper.ask_report(given["owner"])

    async def do_live_days(self, given):
        return await self.paper.live_days()

    async def do_nightly_look(self, given):
        return bool(await self.nightly.catch_up())

    def do_nightly_due(self, given):
        return bool(self.nightly.due())

    def do_configurations(self, given):
        return self.nightly.configurations(every_run=given["every_run"])

    def do_configuration(self, given):
        return self.nightly.page(given["configuration"])

    def do_change_configuration(self, given):
        return self.nightly.update(given["configuration"], **given["changes"])

    async def do_extend_configuration(self, given):
        await self.nightly.bring_up_to_date(given["configuration"])

    def do_replaced(self, given):
        return self.service.configurations.replaced(given["run"])


# ── what there is to tell ──

def a_rule(rule: str, name: str, mode: str, made: str | None, since: str | None = None, indice: str = "us100", **more) -> dict:
    """A signal rule as rules.json keeps it."""
    return {
        "id": rule, "name": name, "script": {"id": CROSS_ID, "version": 1, "sha256": "0" * 64}, "libraries": [], "inputs": [],
        "alerts": [{"title": "Enter Long", "action": "long"}], "asset": {"provider": "capital", "key": "US100"}, "side": "ask",
        "bars": {"type": "range", "ticks": 60}, "indice": indice, "mode": mode, "created_at": made, "updated_at": made, "mode_changed_at": since, **more,
    }


def signals_on(draw, *days: str, first_action: str | None = "long") -> list[dict]:
    """The signals WATA received on some days, a first one of entry on each."""
    rows = []
    for day in days:
        for number in range(draw.randrange(1, 4)):
            at = datetime.fromisoformat(f"{day}T{7 + 2 * number:02d}:00:00+00:00") + timedelta(seconds=draw.randrange(3000))
            action = first_action if first_action and not number else draw.choice(["long", "short", "close-position"])
            rows.append({"id": len(rows) + 1, "signal_uuid": f"signal-{len(rows)}", "action": action, "indice": "us100", "signal_timestamp": at.isoformat(),
                         "received_timestamp": at, "decided_at": at + timedelta(seconds=1), "outcome": "executed"})
    return rows


def raised_on(draw, *days: str) -> list[dict]:
    """The signals a rule raised on some days."""
    return [{"id": number + 1, "bar_time": at, "raised_at": at + timedelta(seconds=1), "action": draw.choice(["long", "short", "close-position"]),
             "script_version": 1, "price": 25000.5}
            for number, at in enumerate(datetime.fromisoformat(f"{day}T{hour:02d}:30:00+00:00") for day in days for hour in (8, 13))]


def measured_orders() -> dict:
    """Enough of WATA's orders for a run to draw its fills from: twelve purchases and as many sales, with their turbo's bars."""
    orders, quotes, bars = [], [], []
    for number in range(24):
        name, buys = str(9000 + number), number < 12
        sent = datetime(2026, 10, 12, 8, tzinfo=timezone.utc) + timedelta(hours=number, seconds=4)
        orders.append({
            "order_id": name, "purpose": "open" if buys else "close", "position_id": f"p{number}", "sent_at": sent,
            "accepted_at": sent + timedelta(milliseconds=300 + 10 * number), "outcome": "confirmed", "instrument_uic": 100 + number,
            "position_open_price": 5.02, "position_close_price": None if buys else 4.99, "position_close_reason": None if buys else "Explicit Close (All)",
        })
        quotes.append({"order_id": name, "bid_close": 5.0, "ask_close": 5.01})
        begins = int(sent.timestamp()) // 10 * 10
        bars += [{"order_id": name, "instrument_id": 7, "ts": begins + 10 * n, "bid_open": 5.0, "bid_high": 5.0, "bid_low": 5.0, "bid_close": 5.0, "ask_open": 5.01,
                  "ask_close": 5.01} for n in range(2)]
    return {name: given_rows(rows) for name, rows in {"signals": [], "orders": orders, "quotes": quotes, "bars": bars, "requests": []}.items()}


class Evenings(Teller):
    """What there is to tell of an evening."""

    def rules(self, *rules):
        return "file", {"path": "ta/rules.json", "text": json.dumps({"rules": list(rules)})}

    def holds(self, *down, **of):
        """What WATA's database holds from now on, and which of its readings it is down for."""
        return "holds", {"database": {**{name: given_rows(rows) if isinstance(rows, list) else rows for name, rows in of.items()}, "down": list(down)}}

    def until(self, moment: str):
        """Until a time of Paris."""
        at = datetime.fromisoformat(moment).replace(tzinfo=PARIS).timestamp()
        return "wait", {"seconds": int(at - self.life.now) - 60}

    def done(self, run: str, code: str | None = None, **figures):
        """A run ends well, with little to say of it."""
        assert run in self.life.programs, f"{run} is not being made"
        draw, request = self.draw, self.request(run)
        days = (date.fromisoformat(request["to"]) - date.fromisoformat(request["from"])).days + 1
        summary = {
            "made_with": {"code": code or self.life.code, "version": "0.114.2"},
            "figures": {"total_percent": round(draw.uniform(-9, 9), 2), "trades": draw.randrange(0, 40), "win_rate": 55.5, "worst_drawdown": -4.2, "sample": "few", "days": days,
                        **figures},
            "against_random": pick(draw, None, {"beaten": 96.5, "repetitions": 100, "seed": 1}), "days": {"tested": draw.randrange(1, days + 1)},
            "money": {"profit_loss": 12.5}, "edge": None, "rests_on": {},
        }
        return "end", {"run": run, "code": 0, "files": {"summary.json": json.dumps(summary)}}

    def fails(self, run: str, said: str = "no turbo\nto trade\n"):
        assert run in self.life.programs, f"{run} is not being made"
        return "end", {"run": run, "code": 1, "files": {}, "said": said}

    def all_done(self, code: str | None = None):
        """Every run that waits, made in turn."""
        while self.busy():
            yield self.done(self.busy()[0], code)

    def configuration(self, run: str) -> str:
        return self.life.service.configuration_of(run)

    def runs_like(self, kind="pine", by=None, days=("2026-10-13", "2026-10-15"), **more):
        """A run asked for, that has a configuration of its own: the script or the signals, and the changes."""
        body = {"from": days[0], "to": days[1], "indice": "us100", "changes": {}, **more}
        given = {"by": by}
        if kind == "pine":
            body.setdefault("source", from_a_rule())
        else:
            body["chart"] = {"asset": {"provider": "capital", "key": "US100"}, "side": "bid", "bars": {"type": "range", "ticks": 60}}
            body["source"] = {"kind": "journal"} if kind == "journal" else {"kind": "ta_signals", "rule": {"id": RULE, "name": "Cross"}}
            given["signals"] = given_rows(signals_on(self.draw, *days) if kind == "journal" else raised_on(self.draw, *days))
        return "create", {**given, "body": body}

    def evening(self, configuration: str, day: str):
        """A look at a day's end, the run it asks for made."""
        yield self.until(f"{day}T22:05")
        yield "nightly_look", {}
        yield from self.all_done()
        yield "configuration", {"configuration": configuration}


SHADOW = a_rule(RULE, "Cross on R60", "shadow", "2026-10-14T10:00:00Z", "2026-10-14T10:00:00Z")
LIVE = a_rule(OTHER_RULE, "Été d'hiver", "live", "2026-09-28T10:00:00Z", "2026-10-08T21:59:00Z")
OFF = a_rule(THIRD_RULE, "Off", "off", "2026-09-28T10:00:00Z")
OTHERS = a_rule(FOURTH_RULE, "Of another index", "shadow", None, indice="ger40")
WEEK = ("2026-10-14", "2026-10-15", "2026-10-16")

STORIES: dict[str, list] = {PAPER: [], NIGHTLY: []}


def story(package, **told):
    def keep(tell):
        STORIES[package].append((tell, told))
        return tell
    return keep


# ── the days on paper ──

@story(PAPER, queued=50)
def the_days_that_are_due(tell):
    """A rule in shadow, one live, one that is off and one of an index the trader does not take; and the signals received."""
    yield tell.rules(SHADOW, LIVE, OFF, OTHERS)
    yield tell.holds(received=signals_on(tell.draw, "2026-10-14", "2026-10-16"), raised=raised_on(tell.draw, *WEEK), balance_before=105.234)
    yield "paper_look", {}
    yield "paper_look", {}  # nothing more is due, and what was asked for waits
    yield "paper", {"reports": True}
    yield from tell.all_done()
    yield "paper_look", {}
    yield "paper", {"reports": True}
    yield "live_days", {}
    yield tell.until("2026-10-20T10:00")
    yield "paper_look", {}  # the market is open
    yield tell.until("2026-10-20T23:00")
    yield tell.holds("balance_before", raised=raised_on(tell.draw, "2026-10-19"), received=signals_on(tell.draw, "2026-10-19", first_action="close-position"))
    yield "paper_look", {}  # the day's signals received: whether one is of entry is left to chance
    yield from tell.all_done()
    yield "paper", {"reports": True}
    for balance in ({"balance": 98.5}, {"balance": 0.0}, {"balance_before": -3}, {"balance": None}):
        yield tell.until(f"{date.fromtimestamp(tell.life.now) + timedelta(days=1)}T23:30")
        yield tell.holds(raised=[], received=[], **balance)
        yield "paper_look", {}
        yield from tell.all_done()
    yield tell.until("2026-10-26T07:00")  # before the market opens: Friday's
    yield tell.holds("raised", "received")
    yield "paper_look", {}
    yield "paper", {"reports": True}


@story(PAPER, queued=2)
def when_the_line_is_full(tell):
    """What is due waits for the next look; a report that failed waits for the next day."""
    yield tell.rules(SHADOW, LIVE)
    yield tell.holds(received=signals_on(tell.draw, *WEEK), raised=[], balance_before=1500)
    yield tell.runs_like()
    for _ in range(9):
        yield "paper_look", {}
        yield tell.done(tell.busy()[0])
        if tell.busy():
            yield tell.fails(tell.busy()[0])
    yield "paper", {"reports": True}
    yield "paper_look", {}
    yield from tell.all_done()
    yield "paper", {"reports": True}
    yield tell.until("2026-10-20T06:30")
    yield "paper_look", {}
    yield "paper", {"reports": True}


@story(PAPER, queued=50)
def reports_asked_for(tell):
    """Each report asked for by hand, and why it is not made."""
    yield "ask_report", {"owner": "live"}
    yield "ask_report", {"owner": RULE}
    yield tell.rules({**SHADOW, "created_at": "2026-10-19T08:00:00Z"}, LIVE, OFF, OTHERS)
    yield tell.holds(raised=raised_on(tell.draw, *WEEK), received=signals_on(tell.draw, "2026-10-16"))
    for owner in (RULE, OTHER_RULE, OTHER_RULE, THIRD_RULE, FOURTH_RULE, "ffffffffffff", "live"):
        yield "ask_report", {"owner": owner}
    yield "no_entry", {"day": "2026-10-15"}
    yield "ask_report", {"owner": "live"}
    yield "ask_report", {"owner": "live"}
    yield from tell.all_done()
    yield tell.holds()
    yield "ask_report", {"owner": "live"}
    yield "report_since", {"owner": "live"}
    yield "ask_report", {"owner": OTHER_RULE}
    yield from tell.all_done()
    yield "paper", {"reports": True}
    yield tell.holds("raised", "received")
    yield "ask_report", {"owner": OTHER_RULE}
    yield "ask_report", {"owner": "live"}
    yield tell.holds(raised={"row": given_rows(raised_on(tell.draw, "2026-10-13"))[0], "times": 20_000, "every": 13})
    yield "ask_report", {"owner": OTHER_RULE}
    yield "get", {"run": tell.newest()}
    yield "file", {"path": "ta/rules.json", "text": "{"}
    yield "ask_report", {"owner": OTHER_RULE}
    yield "file", {"path": "ta/rules.json", "text": "[]"}
    yield "ask_report", {"owner": OTHER_RULE}
    yield "paper_look", {}
    yield "file", {"path": "config.json", "text": "{"}
    yield "ask_report", {"owner": "live"}
    yield "paper_look", {}
    yield "live_days", {}


@story(PAPER, queued=50)
def of_older_code(tell):
    """The days made with older code made again, a few at a time and while nothing else waits; those of a rule that is off stay."""
    week = [f"2026-10-{day}" for day in ("12", "13", "14", "15", "16")]
    without_side = {key: value for key, value in SHADOW.items() if key != "side"}
    yield tell.rules({**without_side, "created_at": "2026-09-28T10:00:00Z"}, LIVE)
    yield tell.holds(raised=raised_on(tell.draw, *week), received=signals_on(tell.draw, *week), balance_before=50)
    yield "paper_look", {}
    yield from tell.all_done("older")
    yield "stale_paper", {}
    yield tell.runs_like(by=AGENT)
    yield tell.runs_like(by=AGENT)
    yield "paper_look", {}  # an agent's run waits
    yield from tell.all_done()
    yield "paper_look", {}
    yield "stale_paper", {}
    yield tell.rules({**SHADOW, "mode": "off"}, {**LIVE, "indice": "ger40"})
    yield from tell.all_done()
    yield tell.holds(raised=raised_on(tell.draw, *week), received=[])
    yield "paper_look", {}  # no entry signal any more; and one that cannot be made again
    yield tell.rules(SHADOW, LIVE)
    yield tell.holds("raised")
    yield "paper_look", {}
    yield tell.holds("received", raised=[])
    yield "paper_look", {}
    yield tell.holds(raised=[], received=[])
    for _ in range(3):
        yield from tell.all_done()
        yield "paper_look", {}
    yield from tell.all_done()
    yield "paper", {"reports": True}


@story(PAPER, queued=1)
def of_older_code_with_a_line_that_is_full(tell):
    """Made again one at a time, none of them waiting: the line takes no other."""
    yield tell.rules(SHADOW)
    yield tell.holds(raised=raised_on(tell.draw, *WEEK), received=[])
    for _ in range(8):
        yield "paper_look", {}
        yield from tell.all_done("older")
    yield tell.runs_like()  # it is made while the days wait their turn
    for _ in range(3):
        yield "paper_look", {}
        yield from tell.all_done()
    yield "paper", {"reports": True}
    yield "stale_paper", {}


@story(PAPER, queued=50, longest=20)
def the_oldest_let_go(tell):
    """Two months later: the days are let go, but those of the rule that is live, and the reports hold what a run may cover."""
    yield tell.rules(SHADOW, LIVE)
    yield tell.holds(raised=raised_on(tell.draw, *WEEK), received=signals_on(tell.draw, *WEEK), orders=measured_orders(), performance=[
        {"day_date": date(2026, 10, 14), "trade_count": 3, "performance_percent": 1.25}, {"day_date": date(2026, 10, 15), "trade_count": 0, "performance_percent": 0.0},
        {"day_date": date(2026, 10, 16), "trade_count": 1, "performance_percent": -0.5}, {"day_date": date(2026, 10, 19), "trade_count": 2, "performance_percent": 2.0}])
    yield "paper_look", {}
    yield "get", {"run": tell.busy()[0]}
    yield from tell.all_done()
    yield "live_days", {}
    yield tell.holds("performance", "orders", raised=[], received=[])
    yield "live_days", {}
    yield tell.until("2026-12-15T05:00")
    yield "paper_look", {}
    yield from tell.all_done()
    yield "paper", {"reports": True}
    yield "live_days", {}
    yield tell.until("2026-12-21T05:00")
    yield tell.rules(SHADOW, {**LIVE, "mode": "shadow"})
    yield "paper_look", {}
    yield from tell.all_done()
    yield "paper", {"reports": True}


for name in ("nothing", "two", "list", "absent"):
    @story(PAPER, queued=50, config=name)
    def under_another_configuration(tell):
        """No index to take, New York's hours, or a configuration that cannot be read."""
        yield tell.rules(SHADOW, {**LIVE, "asset": {"provider": "dukascopy", "key": "us100"}}, {**OTHERS, "created_at": "2026-10-16T10:00:00Z"})
        yield tell.holds(raised=raised_on(tell.draw, *WEEK), received=signals_on(tell.draw, *WEEK), balance_before=250000.5)
        yield "paper_look", {}
        yield tell.until("2026-10-20T04:30")
        yield "paper_look", {}
        yield "no_entry", {"day": "2026-10-15"}
        yield "ask_report", {"owner": "live"}
        yield "ask_report", {"owner": OTHER_RULE}
        yield from tell.all_done()
        yield "paper", {"reports": True}
        yield "live_days", {}


# ── the configurations made again each evening ──

@story(NIGHTLY, queued=50)
def evening_after_evening(tell):
    """A configuration made again each evening: the ones before are let go, but for those something rests on."""
    yield "configurations", {"every_run": False}
    yield tell.runs_like(name="Cross on R60 (again)", tags=["a", "b"])
    base = tell.newest()
    its = tell.configuration(base)
    yield "change_configuration", {"configuration": its, "changes": {"nightly": {"on": True}}}
    yield tell.done(base)
    yield "configuration", {"configuration": its}
    yield "change_configuration", {"configuration": its, "changes": {"nightly": {"on": True, "telegram": True}}}
    yield "nightly_due", {}
    yield "nightly_look", {}
    first = tell.newest()
    yield "configuration", {"configuration": its}
    yield "nightly_look", {}
    yield "extend_configuration", {"configuration": its}
    yield tell.done(first)
    yield "configuration", {"configuration": its}
    yield "nightly_look", {}
    yield "extend_configuration", {"configuration": its}
    yield tell.until("2026-10-20T12:00")
    yield "nightly_look", {}
    yield "configurations", {"every_run": True}
    yield from tell.evening(its, "2026-10-20")
    yield "replaced", {"run": first}
    yield "favourites", {"runs": [tell.newest()], "favourite": True}
    yield from tell.evening(its, "2026-10-21")
    yield "set_reference", {"run": tell.newest()}
    yield from tell.evening(its, "2026-10-22")
    yield "stress", {"run": tell.newest(), "kind": "fills"}
    yield tell.done(tell.newest())
    yield "configuration", {"configuration": its}
    yield from tell.evening(its, "2026-10-23")
    yield "verdicts", {"runs": [tell.newest(), "20261019-200000-ffffff"]}
    yield from tell.evening(its, "2026-10-24")  # a Saturday: Friday's is made
    yield from tell.evening(its, "2026-10-26")
    yield "verdicts", {"runs": None}
    yield "mute", {"why": "Telegram is away"}
    yield from tell.evening(its, "2026-10-27")
    yield "change_configuration", {"configuration": its, "changes": {"nightly": {"on": False}}}
    yield from tell.evening(its, "2026-10-28")
    yield "change_configuration", {"configuration": its, "changes": {"nightly": {"on": True, "from": "2026-10-20"}}}
    yield from tell.evening(its, "2026-10-28")
    yield "configurations", {"every_run": False}


@story(NIGHTLY, queued=50)
def evenings_that_go_wrong(tell):
    """One that fails, one stopped, one removed, one the admin cut: which are asked for again, and when."""
    yield tell.runs_like("journal", name="The signals", days=("2026-10-14", "2026-10-15"))
    base = tell.newest()
    yield tell.done(base)
    its = tell.configuration(base)
    yield "change_configuration", {"configuration": its, "changes": {"nightly": {"on": True, "telegram": True}}}
    yield tell.holds("received")
    yield "nightly_look", {}  # the database is down
    yield "extend_configuration", {"configuration": its}
    yield tell.holds(received=[])
    yield "nightly_look", {}  # no entry signal: not asked for again that day
    yield "configuration", {"configuration": its}
    yield "nightly_look", {}
    yield "extend_configuration", {"configuration": its}
    yield tell.holds("positions", received=signals_on(tell.draw, *WEEK, "2026-10-19", "2026-10-20", "2026-10-21"))
    yield "extend_configuration", {"configuration": its}
    yield tell.fails(tell.newest(), "Traceback\n\nValueError: " + "é" * 220 + "\n")
    yield "configuration", {"configuration": its}
    yield "nightly_look", {}
    yield tell.until("2026-10-20T22:05")
    yield tell.runs_like(by=AGENT)
    yield tell.runs_like()
    yield "nightly_look", {}  # the operator's run waits
    yield "configuration", {"configuration": its}
    yield tell.done(tell.busy()[0])
    yield "nightly_look", {}
    waiting = tell.newest()
    yield "configuration", {"configuration": its}
    yield "stop", {}
    yield "start", {"code": "tomorrow"}
    yield "configuration", {"configuration": its}
    yield "nightly_look", {}  # the one that was cut is settled, and asked for again
    yield "delete", {"run": waiting}
    yield "delete", {"run": tell.newest()}
    yield "cancel", {"run": tell.newest()}
    yield "configuration", {"configuration": its}
    yield "nightly_look", {}
    yield "delete", {"run": tell.newest()}
    yield "configuration", {"configuration": its}
    yield "nightly_look", {}
    yield tell.done(tell.newest(), total_percent=None)
    yield "configuration", {"configuration": its}
    yield "mute", {"why": "Telegram is away"}
    yield tell.until("2026-10-21T22:05")
    yield "nightly_look", {}
    yield tell.done(tell.newest(), trades=1, days=1)
    yield "configuration", {"configuration": its}


@story(NIGHTLY, queued=50)
def without_a_run_to_make_again(tell):
    """A configuration switched on that has no finished run of its own any more: it waits for one."""
    yield tell.runs_like(name="Cross")
    base = tell.newest()
    yield tell.done(base)
    its = tell.configuration(base)
    yield "change_configuration", {"configuration": its, "changes": {"nightly": {"on": True, "telegram": True}}}
    for ends in ("fails", "stopped", "done"):
        yield tell.runs_like(name="Cross")
        yield ("cancel", {"run": tell.newest()}) if ends == "stopped" else getattr(tell, ends)(tell.newest())
        if ends == "fails":
            yield "delete", {"run": base}
        yield "nightly_look", {}
        yield "configuration", {"configuration": its}
        yield "extend_configuration", {"configuration": its}
    yield from tell.all_done()
    yield "configuration", {"configuration": its}


@story(NIGHTLY, queued=1)
def with_a_line_that_is_full(tell):
    """An agent's run fills the line; the nightly runs wait, and are asked for by hand in vain."""
    for kind in ("raised", "pine"):
        yield tell.runs_like(kind, name=f"Of {kind}")
        yield tell.done(tell.newest())
        yield "change_configuration", {"configuration": tell.configuration(tell.newest()), "changes": {"nightly": {"on": True, "from": "2026-10-13"}}}
    yield tell.holds(raised=raised_on(tell.draw, *WEEK))
    both = [tell.configuration(run) for run in tell.life.runs()]
    yield tell.runs_like(by=AGENT)
    yield tell.runs_like(by=AGENT)
    yield "nightly_look", {}
    yield "extend_configuration", {"configuration": both[0]}
    yield "configurations", {"every_run": False}
    yield from tell.all_done()
    for _ in range(3):  # one at a time, the one asked for the longest ago first
        yield "nightly_look", {}
        yield "nightly_look", {}
        yield from tell.all_done()
    yield tell.until("2026-10-20T22:05")
    for _ in range(3):
        yield "nightly_look", {}
        yield from tell.all_done()
    yield tell.holds("raised")
    yield tell.until("2026-10-21T22:05")
    yield "nightly_look", {}
    yield tell.holds(raised={"row": given_rows(raised_on(tell.draw, "2026-10-13"))[0], "times": 20_000, "every": 31})
    yield "nightly_look", {}
    yield "configurations", {"every_run": False}


@story(NIGHTLY, queued=50)
def configurations_beside_each_other(tell):
    """Configurations of one strategy told apart by their settings, a sweep's, and one of runs made from another alone."""
    from conformance.reference.console_lives import CLAUDE

    runs = []
    for changes, by in (({}, None), ({"capital": 500}, CLAUDE), ({"stoploss_percent": -10, "capital": 100}, AGENT), ({"capital": 500.0}, None)):
        yield tell.runs_like(changes=changes, by=by, name=f"Cross {len(runs)}", tags=[f"t{len(runs) % 2}", "x"])
        runs.append(tell.newest())
        if len(runs) < 3:  # then one is being made, and one waits
            yield tell.done(runs[-1])
    yield "configurations", {"every_run": False}
    for run in runs:
        yield "configuration", {"configuration": tell.configuration(run)}
    yield from tell.all_done()
    yield tell.runs_like(sweep={"axes": [{"kind": "setting", "name": "stoploss_percent", "values": [-5, -10]}]}, name="Swept")
    sweep = tell.newest()
    yield "change_configuration", {"configuration": tell.configuration(sweep), "changes": {"nightly": {"on": True}}}
    yield tell.ends(sweep)
    yield "change_configuration", {"configuration": tell.configuration(sweep), "changes": {"nightly": {"on": True}}}
    yield "extend_configuration", {"configuration": tell.configuration(sweep)}
    for kind in ("fills", "noise"):
        yield "stress", {"run": runs[0], "kind": kind}
        yield tell.ends(tell.newest())
    yield "configuration", {"configuration": tell.configuration(runs[0])}
    yield "favourites", {"runs": [runs[1]], "favourite": True}
    yield "delete", {"run": runs[0]}
    # The stress's run is of its base's configuration while the base is there: alone, it has one of its own.
    yield "configurations", {"every_run": True}
    alone = tell.configuration(tell.newest())
    yield "change_configuration", {"configuration": alone, "changes": {"nightly": {"on": True}}}
    yield "change_configuration", {"configuration": alone, "changes": {"nightly": {"telegram": True}, "name": "Alone"}}
    yield "configuration", {"configuration": alone}
    yield tell.loses(runs[1], "settings.json")
    yield "configurations", {"every_run": False}
    yield "configuration", {"configuration": tell.configuration(runs[2])}


@story(NIGHTLY, queued=50)
def named_by_the_operator(tell):
    """A configuration's name and its first day, taken or refused."""
    yield tell.runs_like(name="Cross (again) (again)")
    base = tell.newest()
    yield tell.done(base)
    its = tell.configuration(base)
    for name in ("  My   cross ", "", "   ", "é" * 120, "é" * 121, None, "Mine"):
        yield "change_configuration", {"configuration": its, "changes": {"name": name}}
    for nightly in ({"from": "2026-10-20"}, {"from": "2026-10-19"}, {}, {"on": False}, {"telegram": False}, {"on": True, "from": "2025-10-01"}, {"on": True, "telegram": True}):
        yield "change_configuration", {"configuration": its, "changes": {"nightly": nightly}}
    for unknown in ("0a1b2c3d4e5f", "nothing", "../index"):
        yield "change_configuration", {"configuration": unknown, "changes": {"name": "x"}}
        yield "configuration", {"configuration": unknown}
        yield "extend_configuration", {"configuration": unknown}
    yield "nightly_look", {}  # a year of days at most
    yield from tell.all_done()
    yield "configuration", {"configuration": its}
    yield "file", {"path": "config.json", "text": "{"}
    for what in ("configuration", "extend_configuration"):
        yield what, {"configuration": its}
    yield "change_configuration", {"configuration": its, "changes": {"nightly": {"from": "2026-10-13"}}}
    yield "configurations", {"every_run": False}
    yield "nightly_look", {}
    yield "nightly_due", {}


@story(NIGHTLY, queued=50, longest=30)
def forgotten(tell):
    """What is kept of a configuration goes with its runs; what another hand left of it is read as far as it says something."""
    yield from tell.measured()
    runs = []
    for number, more in enumerate(({}, {"turbos": "modelled"}, {"changes": {"capital": 77}})):
        yield tell.runs_like(name=f"One {number}", **more)
        runs.append(tell.newest())
        yield tell.done(runs[-1])
        yield "change_configuration", {"configuration": tell.configuration(runs[-1]), "changes": {"nightly": {"on": True, "from": "2026-08-03"}}}
    ids = [tell.configuration(run) for run in runs]
    for _ in range(4):
        yield "nightly_look", {}
        yield from tell.all_done()
    yield "configurations", {"every_run": True}
    yield "delete_many", {"runs": [run for run in tell.life.runs() if tell.configuration(run) == ids[0]]}
    yield "nightly_look", {}
    yield "configurations", {"every_run": False}
    text = json.loads(Path(tell.life.root, "backtests", "configurations", "index.json").read_text())
    run = tell.newest()
    for last in ({"day": "2026-10-19", "run": run, "settled": False}, {"day": "2026-10-19", "run": "20261019-200000-ffffff"}, {"run": 5}, {}):
        for nightly in ({"on": True}, {"on": 1, "from": "soon", "telegram": 1}, {}):
            text[ids[1]].update(last=last, nightly=nightly)
            yield "file", {"path": "backtests/configurations/index.json", "text": json.dumps(text)}
            yield "configuration", {"configuration": ids[1]}
            yield "nightly_look", {}
            yield from tell.all_done()
    text["0a1b2c3d4e5f"] = {"nightly": {"on": True}, "last": {"run": run}}
    for whole in (json.dumps(text), "[]", "{"):
        yield "file", {"path": "backtests/configurations/index.json", "text": whole}
        yield "nightly_look", {}
        yield "configurations", {"every_run": False}
    yield "delete_many", {"runs": tell.life.runs()}
    yield "nightly_look", {}  # no run is left: nothing is forgotten


@story(NIGHTLY, queued=50, config="two")
def on_new_yorks_clocks(tell):
    """The hours of New York: what the next nightly run waits for, before and after they are over."""
    yield tell.runs_like(days=("2026-10-13", "2026-10-16"))
    base = tell.newest()
    yield tell.done(base)
    its = tell.configuration(base)
    yield "change_configuration", {"configuration": its, "changes": {"nightly": {"on": True}}}
    yield "nightly_look", {}  # 16:00 there
    yield "extend_configuration", {"configuration": its}
    yield tell.until("2026-10-20T04:30")  # 22:30 there
    yield "configuration", {"configuration": its}
    yield "nightly_look", {}
    yield from tell.all_done()
    yield "configuration", {"configuration": its}
    yield tell.until("2026-10-25T12:00")
    yield "configuration", {"configuration": its}
    yield "nightly_look", {}
    yield from tell.all_done()


def told(package):
    @answers(package, "world", count=1)
    def worlds(draw, count):
        yield a_world()

    @answers(package, "stories", count=len(STORIES[package]))
    def stories(draw, count):
        """Evenings told on purpose, each once (or as many times as asked, with other results)."""
        world = a_world()
        for number in range(count):
            tell, how = STORIES[package][number % len(STORIES[package])]
            yield played(world, a_told(**how), lambda life, tell=tell: tell(Evenings(draw, life)), player=Evening)


for package in STORIES:
    told(package)


# ── made up as they go ──

def a_plan(draw, life: Evening, steps: int):
    """Evenings made up as they go: what is due is asked for, and the operator goes on with their own runs beside it."""
    tell = Evenings(draw, life)
    rules = [dict(SHADOW), dict(LIVE), dict(OTHERS)]

    def some(*, done=False):
        runs = [run for run in life.runs() if not done or tell.state(run) == "done"]
        return draw.choice(runs) if runs and draw.random() > 0.03 else "20261019-200000-ffffff"

    def some_configuration():
        found = tell.configuration(some())
        return found if found and draw.random() > 0.03 else "0a1b2c3d4e5f"

    def today() -> date:
        return datetime.fromtimestamp(life.now, PARIS).date()

    def later():
        """This evening, the next morning, a few hours later, or some days."""
        day = today()
        at = pick(draw, f"{day}T22:{draw.randrange(1, 60):02d}", f"{day + timedelta(days=1)}T0{draw.randrange(5, 8)}:15", f"{day + timedelta(days=1)}T11:00",
                  f"{day + timedelta(days=draw.randrange(1, 5))}T23:00")
        what, given = tell.until(at)
        return what, {"seconds": max(1, given["seconds"])}

    def fills():
        days = [str(today() - timedelta(days=back)) for back in range(0, 8) if draw.random() < 0.7]
        down = [name for name in ("received", "raised", "positions", "orders", "balance", "balance_before", "performance") if draw.random() < 0.08]
        return tell.holds(*down, received=signals_on(draw, *days, first_action=pick(draw, "long", None)), raised=raised_on(draw, *days), balance=pick(draw, None, 21.82),
                          balance_before=pick(draw, None, 105.2, 1500), positions=pick(draw, None, [{"position_id": "1", "action": "long"}]),
                          performance=[{"day_date": date.fromisoformat(day), "trade_count": draw.randrange(3), "performance_percent": pick(draw, 1.25, -0.5)} for day in days])

    def a_run():
        first = today() - timedelta(days=draw.randrange(3, 12))
        last = min(first + timedelta(days=draw.randrange(0, 6)), today() - timedelta(days=1))
        return tell.runs_like(draw.choice(["pine", "pine", "journal", "raised"]), pick(draw, None, None, AGENT), (str(first), str(last)),
                              changes=pick(draw, {}, {}, {"capital": 500}, {"stoploss_percent": -10}), **pick(draw, {}, {"name": "Its own"}, {"tags": ["x"]}))

    def ends():
        if not life.programs:
            return pick(draw, ("paper_look", {}), ("nightly_look", {}))
        run = draw.choice(sorted(life.programs))
        return tell.done(run, pick(draw, life.code, life.code, "older")) if draw.random() < 0.85 else tell.fails(run, pick(draw, "", "no turbo\nto trade\n"))

    def switches():
        nightly = pick(draw, {"on": True}, {"on": True, "telegram": True}, {"on": True}, {"on": False}, {"telegram": True}, {"from": str(today() - timedelta(days=draw.randrange(0, 40)))})
        return "change_configuration", {"configuration": some_configuration(), "changes": pick(draw, {"nightly": nightly}, {"nightly": nightly}, {"nightly": nightly}, {"name": "Mine"}, {"name": None})}

    def by_hand():
        return pick(draw, ("extend_configuration", {"configuration": some_configuration()}), ("ask_report", {"owner": pick(draw, "live", RULE, OTHER_RULE, FOURTH_RULE)}),
                    ("cancel", {"run": some()}), ("delete", {"run": some()}), ("favourites", {"runs": [some()], "favourite": True}), ("set_reference", {"run": some(done=True)}),
                    ("stress", {"run": some(done=True), "kind": "fills"}), ("verdicts", {"runs": pick(draw, None, [some()])}), ("mute", {"why": pick(draw, None, "Telegram is away")}))

    def rules_change():
        rule = draw.choice(rules)
        rule.update(mode=draw.choice(["shadow", "shadow", "live", "off"]), mode_changed_at=datetime.fromtimestamp(life.now, timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"))
        return tell.rules(*rules)

    def reads():
        return pick(draw, ("configurations", {"every_run": draw.random() < 0.3}), ("configuration", {"configuration": some_configuration()}), ("paper", {"reports": True}),
                    ("live_days", {}), ("nightly_due", {}), ("line", {}))

    yield tell.rules(*rules)
    yield fills()
    yield a_run()
    for _ in range(steps):
        if draw.random() < 0.04:
            yield "stop", {}
            yield "start", {"code": pick(draw, life.code, "tomorrow")}
        looks = pick(draw, ("paper_look", {}), ("nightly_look", {}), ("nightly_look", {}))
        yield draw.choices([lambda: looks, later, fills, a_run, ends, switches, by_hand, rules_change, reads], weights=[8, 4, 2, 2, 12, 3, 4, 1, 3])[0]()
    yield "configurations", {"every_run": True}
    yield "paper", {"reports": True}
    yield "live_days", {}


@answers(NIGHTLY, "lives", count=6)
def lives(draw, count):
    """Evenings made up as they go, of the days on paper and of the configurations together."""
    world = a_world()
    for _ in range(count):
        how = a_told(workers=draw.choice([1, 1, 2]), queued=100, config=draw.choice(["example", "example", "example", "two"]), longest=draw.choice([365, 365, 10]))
        yield played(world, how, lambda life: a_plan(draw, life, 45), player=Evening)


# ── the hours they wait for ──

def a_configuration(draw) -> dict:
    """What config.json says of WATA's hours: well most often, and wrongly in the ways a hand edit can."""
    own = {"trading_start_hour": pick(draw, 8, 8, 2, 0, "9", 7.9, None, "soon"), "trading_end_hour": pick(draw, 22, 22, 16, 24, "18", True)}
    if draw.random() < 0.6:
        own["timezone"] = pick(draw, "America/New_York", "America/New_York", "Asia/Kolkata", "", None, "Nowhere/Else")
    if draw.random() < 0.05:
        del own[draw.choice(list(own))]
    general = pick(draw, {"timezone": "Europe/Paris"}, {"timezone": "Europe/Paris"}, {"timezone": "UTC"}, {}, {"timezone": "Nowhere/Else"})
    rules = [{"rule_type": "day_trading", "rule_config": {}}, {"rule_type": "market_hours", "rule_config": own}, {"rule_type": "market_hours", "rule_config": {}}]
    whole = {"trade": {"rules": rules, "config": {"general": general}}}
    return whole if draw.random() < 0.95 else pick(draw, {}, {"trade": {}}, {"trade": {"rules": rules[:1]}}, {"trade": {"rules": rules, "config": {}}})


@answers(HOURS, "hours", count=250)
def hours(draw, count):
    """Whether the market is open at a moment, and the newest day whose hours are over."""
    from src.admin.downloads import market_is_open, trading_hours, trading_timezone
    from src.admin.paper import debriefed_day, last_finished_day

    def read(what, *given):
        try:
            return what(*given)
        except (KeyError, ValueError, TypeError):
            return None  # what asks says it in the log, in words of its own

    for _ in range(count):
        config = a_configuration(draw)
        moments = []
        for _ in range(4):
            # Around the clocks' changes of 2026 (25 October in Europe, 1 November in New York), whole hours above all.
            now = datetime(2026, 10, 19, tzinfo=timezone.utc).timestamp() + 3600 * draw.randrange(24 * 21) + pick(draw, 0, 0, 1800, 3599.999)
            day = read(debriefed_day, config, now)
            moments.append({"now": now, "open": market_is_open(config, now), "day": day and day.isoformat()})
        today = date(2026, 10, 19) + timedelta(days=draw.randrange(21))
        found = read(trading_hours, config)
        yield {"config": json.dumps(config), "hours": found and [str(part) for part in found], "zone": read(trading_timezone, config), "moments": moments,
               "today": today.isoformat(), "before": last_finished_day(today).isoformat()}
