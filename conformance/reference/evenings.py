"""
What is judged after the close that ``internal/admin/edgewatch`` and ``internal/admin/livecheck`` do not already answer:
each protection of a live rule and what the account buys (``internal/admin/protections``), and what a forward check says,
draws and waits for (``internal/admin/forward``). Made-up facts only; the values of odd kinds are on purpose.
"""

import json
from datetime import date, datetime, timedelta, timezone

from conformance.reference import answers

ZONES = ("Europe/Paris", "America/New_York", "UTC")
PERCENTS = (None, 0, -5, -5.5, -99.99, -100, -250, 3.25, "")
AMOUNTS = (None, 0, 1, 250, 999.999, 1234.56, 100000, 2.5)


def _text(value) -> str:
    return json.dumps(value)


def _moment(draw) -> str:
    at = datetime(2026, 1, 1, tzinfo=timezone.utc) + timedelta(seconds=draw.randrange(3 * 366 * 86400))
    return at.strftime("%Y-%m-%dT%H:%M:%S") + draw.choice(("Z", "+00:00", ""))


def _some(draw, **values) -> dict:
    """Some of the keys, each with one of its values."""
    return {key: draw.choice(found) for key, found in values.items() if draw.random() < 0.7}


def _config(draw) -> dict:
    rules = []
    if draw.random() < 0.8:
        rules.append({"rule_type": "day_trading", "rule_config": _some(
            draw, max_day_loss_percent=PERCENTS[:-1])})
    if draw.random() < 0.8:
        rules.append({"rule_type": "risk_management", "rule_config": _some(
            draw, max_trades_per_day=(None, 0, 1, 6, 2.7), cooldown_after_loss_minutes=(None, 0, 1, 15, 90),
            max_consecutive_losses=(None, 0, 1, 4), max_drawdown_from_day_best_percent=(None, 0, 0.5, 1, 2, 7.5),
            pause_below_balance_eur=(None, 0, 100, 5000.5), pause_after_drawdown_percent=(None, 0, 10, 33.3),
            pause_when_edge_broken=(True, False, None))})
    if draw.random() < 0.6:
        rules.append({"rule_type": "macro_news", "rule_config": _some(
            draw, minutes_before=(0, 5, 30), minutes_after=(0, 10, 45), minutes_after_fomc=(0, 60),
            flatten_minutes_before=(0, 2), events=(["FOMC"], ["PCE", "CPI"], ["NFP", "FOMC", "CPI", "PCE"], ["PPI", "GDP"],
                                                   [], ["nothing"]))})
    draw.shuffle(rules)
    return {"trade": {"rules": rules}}


def _track(draw) -> dict | None:
    if draw.random() < 0.15:
        return None
    return {"verdict": draw.choice(("broken", "watch", "as_expected", "too_early", "no_model", "no_edge_over_random")),
            **_some(draw, reasons=([], ["too few days", "more"]), sample=("few", "too_few", "ok", None),
                    settings_differ=([], ["stoploss_percent"], ["a", "b", "c", "d", "e"]), tested=(0, 7, 31), n=(0, 12))}


def _entry(draw) -> dict | None:
    if draw.random() < 0.2:
        return None
    if draw.random() < 0.3:  # one the guard could act on, which says how far it has got
        real = {"verdict": "as_expected", **_some(draw, tested=(0, 7, 31), n=(0, 12))}
        return {"tracks": {"real": real}, "reference": {"run_id": "20261001-100000-000001"}}
    tracks = {name: track for name in ("real", "paper") if (track := _track(draw)) is not None and draw.random() < 0.7}
    return {"tracks": tracks, **_some(
        draw, model=(None, {}, {"reference": {"sample": "too_few"}}, {"reference": {"sample": "ok"}}),
        reference=(None, {}, {"name": "A run"}, {"name": "", "run_id": "20261001-100000-000001"},
                   {"name": "Another", "run_id": "20261001-100000-000002"}))}


@answers("internal/admin/protections", "checks", count=1200)
def checks(draw, count):
    from src.admin import live_safety as safety
    from src.trade.macro_calendar import NewsRule, read_calendar

    calendar = read_calendar()
    for number in range(count):
        which = ("signal_source", "saxo", "paused", "day_limits", "breakers", "account_guard", "edge_guard",
                 "release_window", "telegram")[number % 9]
        if which == "signal_source":
            given = {"rule": _some(draw, indice=("us100", "dax", "", None)),
                     "webhook": draw.choice((None, {}, {"sources": {}}, {"sources": {"us100": "engine"}},
                                             {"sources": {"us100": "tradingview", "dax": "other"}}))}
            said = safety.signal_source(given["rule"], given["webhook"])
        elif which == "saxo":
            status = None if draw.random() < 0.15 else _some(
                draw, where=("none", "database", "file"), has_token=(True, False), refresh_token_expired=(True, False, None))
            given = {"status": status, "session": draw.choice((None, {}, *(_some(
                draw, trade_level=(None, "", "FullTradingAndChat", "OrdersOnly"),
                wanted=("FullTradingAndChat", None), request_error=(None, "", "429 Too Many Requests")) for _ in range(6)))),
                "full": draw.random() < 0.5}
            said = safety.saxo(given["status"], given["session"], given["full"])
        elif which == "paused":
            given = {"since": None if draw.random() < 0.2 else _moment(draw).rstrip("Z").replace("+00:00", "") + "+00:00",
                     "account": draw.random() < 0.4, "edge": draw.random() < 0.4, "zone": draw.choice(ZONES)}
            import pytz

            since = given["since"] and datetime.fromisoformat(given["since"])
            said = safety.paused(since, given["account"], given["edge"], pytz.timezone(given["zone"]))
        elif which in ("day_limits", "breakers"):
            given = {"config": _config(draw)}
            said = getattr(safety, which)(given["config"])
        elif which == "account_guard":
            given = {"config": _config(draw), "value": draw.choice(AMOUNTS)}
            said = safety.account_guard(given["config"], given["value"])
        elif which == "edge_guard":
            given = {"rule": _some(draw, id=("a1b2c3d4e5f6",), mode=("live", "shadow")) | {"id": "a1b2c3d4e5f6"},
                     "enabled": draw.random() < 0.9, "guard_on": draw.random() < 0.6, "entry": _entry(draw),
                     "live_reference": draw.random() < 0.5, "least_trades": draw.choice((20, 5)),
                     "risk_rule": draw.random() < 0.7}
            said = safety.edge_guard(
                given["rule"], enabled=given["enabled"], guard_on=given["guard_on"], entry=given["entry"],
                live_reference=given["live_reference"], least_trades=given["least_trades"], risk_rule=given["risk_rule"])
        elif which == "release_window":
            config = _config(draw)
            found = safety.rule_config(config, safety.MACRO)
            until = None
            if found is not None:
                try:
                    until = calendar.known_until(NewsRule.from_config(found).events)
                except ValueError:
                    pass
            # Days on both sides of the calendar's end.
            last = until or date(2027, 12, 31)
            today = last + timedelta(days=draw.choice((-400, -31, -30, -29, -1, 0, 1, 90)))
            given = {"config": config, "today": today.isoformat()}
            said = safety.release_window(config, until, True, today)
        else:
            given = {"set": draw.choice((True, False, None))}
            said = safety.telegram(given["set"])
        yield {"which": which, "given": _text(given), "said": _text(said)}


def _trade(draw) -> dict:
    entry = _some(draw, ask=(0, -1, 0.5, 5.25, 40.0, None, "5"), selected_ask=(3.3, 0, None, 12.75),
                  selected_at=(None, "", _moment(draw)), decided_at=(None, _moment(draw)), filled_at=(_moment(draw),))
    return {**_some(draw, confidence=(None, 0.0, 0.3, 0.55, 0.9, 1.0)), "entry": draw.choice((entry, entry, entry, None))}


def _signal(draw) -> dict:
    candidates = draw.choice((None, [], [{"ask": 7.0}], [{"ask": 8.0, "chosen": False}, {"ask": 900.0, "chosen": True}],
                              [{"chosen": True}], [{"ask": 0, "chosen": True}]))
    return {**_some(draw, confidence=(None, 0.2, 0.8)), "rule": draw.choice(("funds_refused", "insufficient_funds", "cooldown", None)),
            "decided_at": draw.choice((None, _moment(draw), _moment(draw))), "candidates": candidates}


@answers("internal/admin/protections", "funds", count=300)
def funds(draw, count):
    from src.admin import live_safety as safety
    from src.backtest.settings import BacktestSettings

    for _ in range(count):
        trades = [_trade(draw) for _ in range(draw.choice((0, 1, 3, 12, 25)))]
        signals = [_signal(draw) for _ in range(draw.choice((0, 0, 2, 5)))]
        made = _some(
            draw, funds_percent=(0, 50.0, 90, 100), reserve_cash_percent=(0, 10, 100), safety_units=(0, 1, 2),
            timezone=ZONES, position_scaling=(True, False), confidence_scaling=(True, False))
        settings = BacktestSettings.from_dict(made)
        value = draw.choice((None, 0.0, 3.0, 25.5, 250.0, 1000.0, 123456.78))
        source = draw.choice((None, {"kind": "paper"}, {"kind": "backtest", "name": "A run"}, {"kind": "backtest", "name": ""}))
        entries = safety.entries_of(trades, signals)
        what_if = safety.funds_what_if(settings, value, entries, source)
        yield {"trades": _text(trades), "signals": _text(signals), "settings": _text(made), "value": _text(value),
               "source": _text(source), "entries": _text(entries), "what_if": _text(what_if), "check": _text(safety.funds(what_if))}


@answers("internal/admin/forward", "said", count=400)
def said(draw, count):
    from src.admin.forward_checks import said_line

    for _ in range(count):
        def judged():
            return draw.choice((None, {}, _some(
                draw, verdict=("broken", "watch", "as_expected", "too_early", "better_than_expected", None),
                n=(0, 1, 42, None), cumulative=(None, 0.0, -71.77, 3.456, 1234.5),
                reasons=([], ["its test passed its threshold", "another"]))))

        entry = _some(draw, title=("Cross holds", "é" * 90, "", None), experiment=("abc123", None), judgement=(None, judged()))
        judgement, ended = judged(), draw.choice((None, None, "stopped", "broken", "horizon", "days", "gone", "other"))
        yield {"entry": _text(entry), "judgement": _text(judgement), "ended": ended or "",
               "said": said_line(entry, judgement, ended=ended) or ""}


@answers("internal/admin/forward", "results", count=300)
def results(draw, count):
    from src.admin.forward_checks import next_weekday, results_of

    for _ in range(count):
        moments = [_moment(draw) for _ in range(4)]
        trades = [{**_some(draw, performance_percent=(None, 0, -100, -250.0, 1.5, -7.0, 33.333, 0.005),
                           exit=(None, {}, {"filled_at": draw.choice(moments)}, {"filled_at": draw.choice(moments)}))}
                  for _ in range(draw.choice((0, 1, 4, 9)))]
        found, path = results_of(trades)
        day = date(2026, 1, 1) + timedelta(days=draw.randrange(800))
        yield {"trades": _text(trades), "results": _text(found), "path": _text(path), "day": day.isoformat(),
               "next": next_weekday(day).isoformat()}


@answers("internal/admin/forward", "due", count=220)
def due(draw, count):
    """Which checks ask for their run tonight: their days, the lock box, what became of the run of before."""
    import os
    import tempfile
    from types import SimpleNamespace

    from src.admin.forward_checks import ForwardChecks

    hours = {"trade": {"rules": [{"rule_type": "market_hours", "rule_config": {
        "trading_start_hour": 8, "trading_end_hour": 22, "risky_trading_start_hour": 21, "risky_trading_start_minute": 54}}]}}
    with tempfile.TemporaryDirectory() as folder:
        config = os.path.join(folder, "config.json")
        with open(config, "w", encoding="utf-8") as written:
            json.dump(hours, written)
        for _ in range(count):
            now = datetime(2026, 12, 14, tzinfo=timezone.utc) + timedelta(seconds=draw.randrange(20 * 86400))

            def day():
                return (date(2026, 12, 1) + timedelta(days=draw.randrange(35))).isoformat()

            box = None if draw.random() < 0.6 else {"from": day(), "to": draw.choice((None, day()))}
            if box and box["to"] and box["to"] < box["from"]:
                box["from"], box["to"] = box["to"], box["from"]
            states, checks = {}, {}
            for number in range(draw.choice((0, 1, 3, 6))):
                run = f"20261201-100000-{number:06x}"
                state = draw.choice((None, "queued", "running", "failed", "cancelled", "done", "interrupted"))
                if state:
                    states[run] = state
                last = draw.choice((None, {}, {
                    "to": draw.choice((day(), (now.date() - timedelta(days=draw.choice((0, 1, 2, 3)))).isoformat())),
                    "run": draw.choice((run, run, None)), "asked_at": draw.choice((None, _moment(draw)))}))
                checks[f"f{number:08x}"] = {"id": f"f{number:08x}", "start": day(),
                                            "state": draw.choice(("active", "active", "active", "ended")), "last": last}
            backtests = SimpleNamespace(
                journal=SimpleNamespace(lockbox=lambda: box and {
                    "from": date.fromisoformat(box["from"]), "to": box["to"] and date.fromisoformat(box["to"])}),
                on_finished=lambda hook: None,
                # As the service answers: a run said to be running that none runs was cut.
                state=lambda run: {"state": "interrupted" if states[run] == "running" else states[run]}
                if run in states else _unknown(run))
            service = ForwardChecks(root=folder, backtests=backtests, queries=None, config_path=config,
                                    clock=lambda: now.timestamp())
            os.makedirs(os.path.dirname(service._path()), exist_ok=True)
            with open(service._path(), "w", encoding="utf-8") as written:
                json.dump({"checks": checks}, written)
            yield {"now": now.strftime("%Y-%m-%dT%H:%M:%SZ"), "config": _text(hours), "box": _text(box),
                   "states": _text(states), "checks": _text({"checks": checks}),
                   "due": [entry["id"] for entry in service.due()]}


def _unknown(run):
    from src.admin.backtests import UnknownRun

    raise UnknownRun(run)
