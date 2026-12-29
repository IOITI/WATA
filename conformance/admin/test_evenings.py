"""
What is judged once the market is closed: Edge Watch and its guard, a rule's live check and protections, and the forward checks.
The runs they rest on are made up here, as a console of before left them.
"""

import collections
import datetime
import functools
import itertools
import json
import math
import os
import random

import pytest

from conformance.admin import runs, world
from conformance.fakes.scripted import Answer
from conformance.harness import until

RULE_ID = "a1b2c3d4e5f6"
OTHER_RULE = "0f1e2d3c4b5a"
MARKET = "trade.rules.market_hours"
# A market open an hour alone, the night's first, or one of the day for tests that begin in that one: what waits for the close is
# done at once.
_OPENS = 0 if world.NOW.astimezone(world.PARIS).hour else 12
SETTINGS = {
    f"{MARKET}.trading_start_hour": _OPENS, f"{MARKET}.trading_end_hour": _OPENS + 1,
    f"{MARKET}.risky_trading_start_hour": _OPENS, f"{MARKET}.risky_trading_start_minute": 59,
    "trade.rules.risk_management.pause_when_edge_broken": True,
}

# The edge guard's line and the sign-in's come there in either order.
NOT_ASKED = ("/api/audit",)
TODAY = world.TODAY


def _weekdays(end: datetime.date, count: int) -> list[datetime.date]:
    days, day = [], end
    while len(days) < count:
        if day.weekday() < 5:
            days.append(day)
        day -= datetime.timedelta(days=1)
    return days[::-1]


DAYS = _weekdays(TODAY - datetime.timedelta(days=1), 60)
LAST = DAYS[-1]
REFERENCE_DAYS, AFTER = DAYS[:40], DAYS[40:]  # the reference's tested days, and those since
SINCE = REFERENCE_DAYS[-1] + datetime.timedelta(days=1)  # what is judged begins then, were it a Saturday


def _at(day: datetime.date, hour: int, minute: int = 0, second: int = 0) -> datetime.datetime:
    return datetime.datetime(day.year, day.month, day.day, hour, minute, second, tzinfo=datetime.timezone.utc)


def _text(at: datetime.datetime) -> str:
    return at.strftime("%Y-%m-%dT%H:%M:%SZ")


def _signal(number: int, day: datetime.date, hour: int, title="Enter Long", action="long", *, fate="executed", rule=None,
            trade_id=None, candidates=None) -> dict:
    at = _text(_at(day, hour))
    found = {"id": number, "day": day.isoformat(), "source": "pine", "action": action, "arrived_at": at, "decided_at": at,
             "fate": fate, "reason": None, "rule": rule, "trade_id": trade_id, "bar_time": at, "bar_closed_at": at,
             "confidence": None, "alert": {"type": "alertcondition", "title": title}}
    if candidates:
        found["candidates"] = candidates
    return found


def _trade(number: int, day: datetime.date, hour: int, result: float, ask: float = 5.0) -> dict:
    entry = 5.0
    exit_ = round(entry * (1 + result / 100), 4)
    return {"id": number, "day": day.isoformat(), "direction": "long", "signal_id": number,
            "turbo": {"uic": 555, "description": "Turbo"},
            "entry": {"decided_at": _text(_at(day, hour, 0, 13)), "selected_at": _text(_at(day, hour, 0, 12)),
                      "filled_at": _text(_at(day, hour, 0, 14)), "price": entry, "ask": entry, "selected_ask": ask},
            "exit": {"filled_at": _text(_at(day, hour, 30)), "bid": exit_, "reason": "Performance (Daily profit target (3.0%))"},
            "performance_percent": result, "max_performance_percent": max(result, 0.0),
            "min_performance_percent": min(result, 0.0), "units": 3, "flags": []}


def _left(days: list, results: dict, baseline: dict | None) -> dict[str, object]:
    """What a run of those days left in its folder, by the files' names."""
    signals, trades, number = [], [], 0
    for day in days:
        for slot, result in enumerate(results.get(day, [])):
            number += 1
            signals.append(_signal(number, day, 9 + slot, trade_id=number))
            trades.append(_trade(number, day, 9 + slot, result, ask=5.0 if number % 7 else 600.0))
    if trades:  # and one the account could not pay
        signals.append(_signal(number + 1, days[-1], 15, fate="refused", rule="funds_refused",
                               candidates=[{"ask": 700.0, "chosen": True}]))
    return {
        "days.json": [{"day": day.isoformat(), "status": "tested", "day_percent": 0.0} for day in days],
        "signals.json": signals, "trades.json": trades,
        "summary.json": {"made_with": {"code": runs.CODE, "version": "0.99.0"}, "figures": {}},
        "status.json": {"state": "done", "created_at": _text(world.NOW)},
        **({"baseline.json": baseline} if baseline else {}),
    }


def _results(days: list, seed: int, mean: float, spread: float) -> dict:
    draw = random.Random(seed)
    return {day: [round(draw.gauss(mean, spread), 3) for _ in range(draw.choice([1, 2, 2, 3]))] for day in days}


REFERENCE, LINKED, OTHER_STRATEGY = (f"20261001-100000-{number:06x}" for number in (1, 2, 3))
KEPT, LOOKING, STILL = "e4426d", "8f8a42", "c9d751"  # the experiments
CHECK = "f0000000a"


@functools.cache
def _kept() -> dict[str, object]:
    """What the console finds under /app/var/lib as it starts, by the files' paths."""
    numbers, files, told = itertools.count(1), {}, runs.told_files("reference")
    asked, settings = told["request.json"], told["settings.json"]
    # Under the bench's own market hours: the guard acts only on a reference of the live settings.
    live = {**settings["settings"], **{setting: SETTINGS[f"{MARKET}.{name}"] for setting, name in (
        ("trading_start_hour", "trading_start_hour"), ("trading_end_hour", "trading_end_hour"), ("risky_start_hour", "risky_trading_start_hour"),
        ("risky_start_minute", "risky_trading_start_minute"))}}
    ran = {**asked["source"]["rule"], "inputs": [{"id": "in_0", "var": "fast", "title": "Fast", "value": 12}],
           "alerts": [{"title": "Enter Long", "action": "long"}, {"title": "Exit", "action": "close-position"}]}

    def run(name: str, days: list, results: dict, *, baseline: dict | None = None, changes: dict | None = None, side: str = "bid", **more) -> str:
        made, changes = f"20261001-100000-{next(numbers):06x}", changes or {}
        folder = {name: content for name, content in told.items() if name.startswith("sources/")}
        folder["request.json"] = {
            **asked, "name": name, "from": days[0].isoformat(), "to": days[-1].isoformat(), "changes": changes, "chart": {**asked["chart"], "side": side},
            "source": {"kind": "pine", "rule": {**ran, "side": side}, "from_rule": None}, "baseline": {"repetitions": 100, "seed": 1}, "asked_at": _text(world.NOW), **more,
        }
        folder["settings.json"] = {"settings": {**live, **changes}, "changed": changes, "live_before": {setting: live[setting] for setting in changes}}
        folder.update(_left(days, results, baseline))
        files.update({f"backtests/runs/{made}/{file}": content for file, content in folder.items()})
        return made

    at_random = {"totals": [((0.985 ** 60) - 1) * 100] * 20, "trades": [60] * 20, "repetitions": 20, "seed": 1}
    assert run("Reference", REFERENCE_DAYS, _results(REFERENCE_DAYS, 1, 1.5, 3.0), baseline=at_random) == REFERENCE
    assert run("Linked", DAYS, _results(DAYS, 2, 1.0, 3.0), baseline=at_random, changes={"stoploss_percent": -9}) == LINKED
    assert run("Other strategy", AFTER, {}, side="ask") == OTHER_STRATEGY
    papers = {day: run(f"Paper {day}", [day], _results([day], 100 + index, -3.0, 1.0), tags=["paper"]) for index, day in enumerate(AFTER)}
    # A run of the family up to today: a forward check's days begin after it, so that it asks for none here.
    newest = run("Newest", _weekdays(TODAY, 2), {})
    # And one that a check asked for, whose trades lost.
    ran_forward = run("Forward · Cross holds still", AFTER, _results(AFTER, 3, -3.0, 1.0), baseline=None, forward={"check": CHECK}, forward_of=REFERENCE)
    files[f"backtests/runs/{ran_forward}/request.json"]["baseline"] = {"repetitions": 0, "seed": 1}

    # Every day has been traded on paper and no report is due: paper trading, a part of its own, asks for nothing.
    last = TODAY - datetime.timedelta(days=1)
    everywhere = {(TODAY - datetime.timedelta(days=back)).isoformat(): "" for back in range(90)}
    files["backtests/paper/index.json"] = {RULE_ID: {**everywhere, **{day.isoformat(): run for day, run in papers.items()}}, OTHER_RULE: everywhere, "live": everywhere}
    files["backtests/paper/reports.json"] = {owner: {"runs": [], "nothing_to": _weekdays(last, 1)[0].isoformat()} for owner in (RULE_ID, OTHER_RULE, "live")}
    files["backtests/paper/references.json"] = {RULE_ID: REFERENCE}

    created = _at(DAYS[0], 8).isoformat()
    rule = {**{key: ran[key] for key in ("asset", "side", "bars", "script", "libraries", "inputs", "alerts", "alert_calls")}, "id": RULE_ID, "name": "Cross R60", "mode": "live",
            "indice": "us100", "created_at": created, "mode_changed_at": created, "run_changed_at": created, "history_days": live["history_days"]}
    files["admin/ta/rules.json"] = {"rules": [rule, {**rule, "id": OTHER_RULE, "name": "Quiet", "mode": "shadow", "indice": "dax"}]}

    lines, now = [], {"at": _text(world.NOW)}
    for experiment, title, hypothesis, family, ran_for in ((KEPT, "Cross holds", "it beats random entries", "cross", (REFERENCE, newest)), (LOOKING, "Still looking", "it may", "other-family", ()),
                                                           (STILL, "Cross holds still", "it goes on beating them", "cross-again", (REFERENCE,))):
        lines.append({"event": "opened", "experiment": experiment, "title": title, "hypothesis": hypothesis, "family": family, "made_by": "claude", "made_via": "mac", **now})
        lines += [{"event": "run", "experiment": experiment, "run": one, "kind": "run", "trials": 1, "lockbox": False, "note": "", **now} for one in ran_for]
        if ran_for:
            lines.append({"event": "concluded", "experiment": experiment, "verdict": "kept", "notes": "it does", "candidate": REFERENCE, **now})
    files["backtests/_research/experiments.jsonl"] = "".join(json.dumps(line) + "\n" for line in lines)
    # A check whose run ended with losses and was never settled: the console judges it as it starts.
    files["backtests/_research/forward/checks.json"] = {"checks": {CHECK: {
        "id": CHECK, "experiment": STILL, "title": "Cross holds still", "family": "cross-again", "made_via": "mac", "candidate": REFERENCE, "first_candidate": REFERENCE,
        "start": AFTER[0].isoformat(), "state": "active", "started_at": _text(_at(AFTER[0], 8)), "by": None, "ended_at": None, "why": None,
        "last": {"to": AFTER[-1].isoformat(), "run": ran_forward, "asked_at": _text(_at(LAST, 23)), "error": None, "settled": False},
        "judgement": None, "path": [], "days": [], "said": None, "history": [],
    }}}
    return files


def made(place) -> None:
    runs.scripts(place)
    for name, content in _kept().items():
        path = os.path.join(place.folder, "var", "lib", name)
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, "w", encoding="utf-8") as file:
            file.write(content if isinstance(content, str) else json.dumps(content))
    place.sql("INSERT INTO account_balance_history (date_day, total_value, recorded_at) VALUES ($1, 1234.56, $2)", LAST, world.NOW)
    # The real trades since the reference's last day: each a signal of the rule, sent, executed, and sold at a loss.
    draw = random.Random("the real trades")
    number = 0
    for day in AFTER:
        for hour in (9, 11):
            number += 1
            position, signal = f"P{number}", f"00000000-0000-4000-9000-{number:012d}"
            result = round(draw.gauss(-3.0, 1.0), 2)
            close = round(5.0 * (1 + result / 100), 4)
            place.sql(
                "INSERT INTO turbo_data_position (action, position_id, position_amount, position_open_price, "
                "position_close_price, position_close_reason, position_total_performance_percent, "
                "position_max_performance_percent, position_status, execution_time_open, "
                "execution_time_close, instrument_name, instrument_uic) VALUES ('long', $1, 3, 5.0, $2, "
                "'Performance (Stop loss (-7%))', $3, 0.5, 'Closed', $4, $5, 'Turbo', 555)",
                position, close, result, _at(day, hour, 0, 16), _at(day, hour, 31),
            )
            place.sql(
                "INSERT INTO ta_signal (rule_id, rule_name, script_id, script_version, asset, side, bars, alert_key, indice, bar_time, bar_closed_at, alert_title, action, mode, raised_at, "
                "outcome, sent_at, signal_uuid) VALUES ($1, 'Cross R60', 'abcdefabcdef', 1, 'dukascopy/us100', 'bid', 'R60', 'Enter Long', 'us100', $2, $3, 'Enter Long', 'long', 'live', $4, 'sent', $5, $6)",
                RULE_ID, _at(day, hour), _at(day, hour, 0, 10), _at(day, hour, 0, 11), _at(day, hour, 0, 12), signal,
            )
            place.sql(
                "INSERT INTO signal_journal (signal_uuid, action, indice, signal_timestamp, received_timestamp, decided_at, "
                "outcome, position_id) VALUES ($1, 'long', 'us100', $2, $3, $4, 'executed', $5)",
                signal, _at(day, hour, 0, 10), _at(day, hour, 0, 12), _at(day, hour, 0, 20), position,
            )
    place.sql("INSERT INTO ta_engine_tick (tick_at, ended_at, milliseconds, figures) VALUES ($1, $1, 5, '{\"first\": true}'::jsonb)", _at(AFTER[0], 6))


def _read(bench, name: str):
    return bench.files(f"/app/var/lib/backtests/{os.path.dirname(name)}")[os.path.basename(name)]


def test_the_edge_guard_pauses_what_is_broken(bench):
    rows = until(lambda: bench.place.sql("SELECT key FROM trade_risk_state ORDER BY key"), 60)
    assert [row["key"] for row in rows] == ["entries_paused_by_edge_guard", "entries_paused_since"]
    real = f"the real trades of rule 'Cross R60' since {SINCE}: 40 trade(s), -68.41 %; its trades look like random entries' rather than its reference's"
    [line] = until(lambda: [line for line in bench.audited() if "edge guard" in line["action"]])
    assert (line["ip"], line["action"]) == ("edge-guard", "new entries paused by the edge guard") and line["detail"].startswith(real), line
    # What is said of the guard, of the rule and of the check left unsettled is sent side by side, in no order; the sign-in's too.
    said = bench.said(6)
    for begins in ("⏸️ WATA: new entries paused by the edge guard. T" + real[1:], "📐 WATA Edge Watch, rule 'Cross R60' on paper: Broken after 42 trade(s), -71.77 %.",
                   "📐 WATA Edge Watch, the real trades of rule 'Cross R60': Broken after 40 trade(s), -68.41 %.",
                   "Forward check of 'Cross holds still': broken after 42 trade(s), -74.91 % — ", "Forward check of 'Cross holds still' ended (judged broken): ", "🛠 WATA Admin: login"):
        assert sum(one.startswith(begins) for one in said) == 1, (begins, said)
    assert len(said) == 6, said


def test_a_check_left_unsettled_is_judged_at_the_start(bench):
    kept = until(lambda: (one := _read(bench, "_research/forward/checks.json")["checks"][CHECK])["state"] == "ended" and one, 60)
    assert (kept["why"], kept["last"]["settled"], kept["said"]) == ("broken", True, "broken"), kept
    judged = kept["judgement"]
    assert [judged[key] for key in ("verdict", "n", "cumulative", "streak", "run_id", "settings_differ")] == ["broken", 42, -74.91, 42, REFERENCE, []], judged
    # The trades of its run, one after the other, and what they come to.
    trades = _kept()[f"backtests/runs/{kept['last']['run']}/trades.json"]
    assert [step["result"] for step in kept["path"]] == [trade["performance_percent"] for trade in trades]
    held = math.prod(1 + trade["performance_percent"] / 100 for trade in trades)
    assert kept["path"][-1]["cumulative"] == round((held - 1) * 100, 2) == judged["cumulative"]
    assert sorted(day for day, *_ in kept["days"]) == [day.isoformat() for day in AFTER], kept["days"]
    shown = bench.get(f"/api/research/forward/{CHECK}").json()
    assert shown.items() >= {key: kept[key] for key in ("id", "state", "why", "judgement", "path", "days")}.items(), shown


def test_health_says_what_the_guard_acted_on(bench):
    [entry] = [one for one in bench.get("/api/system/health").json()["services"] if one["id"] == "edge_watch"]
    assert entry["status"] == "warning" and entry["detail"].startswith("The real trades of rule 'Cross R60': broken after 40 trades: "), entry


def test_edge_watch(bench):
    everything = bench.get("/api/edge-watch").json()
    assert everything["live"] is None and list(everything["rules"]) == [RULE_ID], everything
    for shown in (everything["rules"][RULE_ID], bench.get(f"/api/edge-watch/{RULE_ID}").json()):
        assert (shown["verdict"], shown["main"], shown["since"]) == ("broken", "real", SINCE.isoformat()), shown
        assert shown["reference"].items() >= {"run_id": REFERENCE, "days": 40, "first_day": REFERENCE_DAYS[0].isoformat(), "last_day": REFERENCE_DAYS[-1].isoformat(), "stale": False}.items()
        assert {name: (track["verdict"], track["n"], track["cumulative"]) for name, track in shown["tracks"].items()} == {"paper": ("broken", 42, -71.77), "real": ("broken", 40, -68.41)}
        trades = _kept()[f"backtests/runs/{REFERENCE}/trades.json"]
        assert shown["model"]["reference"]["trades"] == len(trades) == 85 and shown["model"]["usable"], shown["model"]
    # The cone the page draws: at each trade, the levels of the results it could have come to, from the worst to the best.
    cone = shown["cone"]
    assert len(cone["n"]) == len(cone["cumulative"]) and all(row == sorted(row) and len(row) == len(cone["levels"]) for row in cone["cumulative"]), cone
    for unknown in ("live", OTHER_RULE, "nothing"):
        bench.get(f"/api/edge-watch/{unknown}", status=404)


def _checked(bench, rule: str) -> dict[str, dict]:
    said = bench.get(f"/api/ta/rules/{rule}/protections").json()
    assert said["rule"] == rule
    return {check["id"]: check for check in said["checks"]}


def test_protections(bench):
    """What protects the account from a rule: each said to be on, off, or to see to, with why and where it is set."""
    its, others = _checked(bench, RULE_ID), _checked(bench, OTHER_RULE)
    assert {name: check["state"] for name, check in its.items()} == {
        "signal_source": "pass", "saxo": "pass", "paused": "fail", "funds": "fail", "day_limits": "pass", "breakers": "open", "account_guard": "open", "edge_guard": "pass",
        "release_window": "open", "telegram": "fail"}, its
    assert {name: check["state"] for name, check in others.items() if check["state"] != its[name]["state"]} == {"signal_source": "fail", "funds": "open", "edge_guard": "fail"}, others
    for check, begins in (
        (its["signal_source"], "The web server takes us100's signals from WATA's engine"), (others["signal_source"], "The web server takes dax's signals from TradingView's alerts: going live is refused"),
        (its["paused"], "Paused by the edge guard since "), (its["day_limits"], "No new entry once the day is at -25 %; 8 trades a day at most; 10 min without an entry after a stop-loss."),
        (its["funds"], "At 1,234.56 €, an order at full scale buys a turbo of 617.28 € at most: 42 of the 62 entries"), (others["funds"], "At 1,234.56 €, an order at full scale buys a turbo of 617.28 € at most. No entry"),
        (its["edge_guard"], "On: a broken verdict on its real trades against Reference, with 20 real trades or more, pauses new entries. 40 of the 20"), (others["edge_guard"], "No reference run of the rule"),
        (its["release_window"], "Off: entries are taken through FOMC, CPI, NFP and PCE releases"), (its["telegram"], "No Telegram bot"),
    ):
        assert check["detail"].startswith(begins) and check["link"], check
    bench.get("/api/ta/rules/ffffffffffff/protections", status=404)
    bench.get("/api/ta/rules/nothing/protections", status=404)


def test_a_protection_whose_facts_cannot_be_read_says_so(bench):
    before = _checked(bench, RULE_ID)
    bench.web_server.answers("webhook", Answer(500, {"detail": "broken"}))
    since = _checked(bench, RULE_ID)
    assert since["signal_source"]["detail"].startswith("Not read: web_server: ") and since["signal_source"]["state"] == "open", since["signal_source"]
    tables = ("trade_risk_state", "account_balance_history")
    for table in tables:
        bench.place.sql(f"ALTER TABLE {table} RENAME TO gone_{table}")
    try:
        since = _checked(bench, RULE_ID)
    finally:
        for table in tables:
            bench.place.sql(f"ALTER TABLE gone_{table} RENAME TO {table}")
    assert [name for name, check in since.items() if check["detail"].startswith("Not read: ")] == ["paused"], since
    assert since["funds"]["detail"] == "The account's value is not known yet: no daily report recorded it.", since["funds"]
    assert _checked(bench, RULE_ID) == before


def _sum(results) -> dict:
    results = list(results)
    return {"trades": len(results), "sum": pytest.approx(sum(results), abs=0.002)}


def _holds_together(day: dict) -> None:
    """The bridge from one track to the next adds up: from the result of the one, through each reason, to the other's."""
    for bridge in filter(None, day["bridge"].values()):
        start, end = bridge["start"]["sum"], bridge["end"]["sum"]
        assert (start, end) == (day["figures"][bridge["from"]]["sum"], day["figures"][bridge["to"]]["sum"]), day
        assert sum(one["points"] for one in bridge["buckets"]) == pytest.approx(end - start, abs=0.01), bridge


def test_the_live_check(bench):
    base = f"/api/ta/rules/{RULE_ID}/live-check"
    whole = bench.get(base).json()
    assert (whole["link"], whole["rule"]["mode"], [day["day"] for day in whole["days"]]) == (None, "live", [day.isoformat() for day in reversed(AFTER)]), whole
    papers = {day: run for day, run in _kept()["backtests/paper/index.json"][RULE_ID].items() if run}
    real = {str(row["day"]): row["results"] for row in bench.place.sql(
        "SELECT (execution_time_open AT TIME ZONE 'Europe/Paris')::date AS day, array_agg(position_total_performance_percent) AS results FROM turbo_data_position GROUP BY 1")}
    for day in whole["days"]:
        assert day["present"] == ["paper", "live"] and day["runs"]["paper"] == papers[day["day"]], day
        traded = [trade["performance_percent"] for trade in _kept()[f"backtests/runs/{papers[day['day']]}/trades.json"]]
        assert day["figures"]["paper"].items() >= _sum(traded).items() and day["figures"]["live"].items() >= _sum(real[day["day"]]).items(), day
        _holds_together(day)
    shown = bench.get(f"{base}/days/{LAST}").json()
    assert shown["figures"] == whole["days"][0]["figures"] and [one["at"][11:16] for one in shown["signals"]] == ["09:00", "10:00", "11:00", "15:00"], shown
    assert [(bool(one["paper"]), bool(one["live"])) for one in shown["signals"]] == [(True, True), (True, False), (False, True), (True, False)], shown["signals"]
    assert [day["day"] for day in bench.get(base, params={"from": AFTER[3].isoformat(), "to": AFTER[5].isoformat()}).json()["days"]] == [day.isoformat() for day in (AFTER[5], AFTER[4], AFTER[3])]
    for period in ({"from": LAST.isoformat(), "to": AFTER[0].isoformat()}, {"from": "2020-01-01"}, {"from": "yesterday"}):
        bench.get(base, params=period, status=422)
    for day, status in (("2000-01-03", 409), ("2100-01-04", 409), ("soon", 422)):
        bench.get(f"{base}/days/{day}", status=status)
    for path in ("", "/candidates", f"/days/{LAST}"):
        bench.get(f"/api/ta/rules/ffffffffffff/live-check{path}", status=404)
    assert bench.get(f"/api/ta/rules/{OTHER_RULE}/live-check").json()["days"] == []


def test_a_backtest_set_beside_the_real_trades(bench):
    """A configuration linked to the rule: only one that plays it. Its newest run is made again in the evening with what WATA measured."""
    base = f"/api/ta/rules/{RULE_ID}/live-check"
    link, its = f"{base}/backtest", {run: bench.get(f"{runs.RUNS}/{run}").json()["configuration"] for run in (LINKED, OTHER_STRATEGY)}
    offered = {one["configuration"]: one["run"] for one in bench.get(f"{base}/candidates").json()["items"]}
    assert offered[its[LINKED]] == LINKED and its[OTHER_STRATEGY] not in offered, offered
    for body, status in (({}, 422), ({"configuration": 5}, 422), ({"configuration": "nothing"}, 404), ({"configuration": "0" * 12}, 404), ({"configuration": its[OTHER_STRATEGY]}, 409)):
        bench.ask("PUT", link, json=body, status=status)
    bench.ask("PUT", "/api/ta/rules/ffffffffffff/live-check/backtest", json={"configuration": "0" * 12}, status=404)
    said = bench.ask("PUT", link, json={"configuration": its[LINKED]}, status=200).json()
    assert said["strategy"]["same"] and {check["state"] for check in said["strategy"]["checks"]} == {"pass"}, said
    asked = until(lambda: (one := runs.folder(bench, "live_check").get("calibrated.json", {}).get(RULE_ID)) and one["settled"] and one, 90)
    assert (asked["template"], asked["values"], asked["error"]) == (LINKED, {"capital": 1234.56}, None), asked  # nothing else could be measured
    made = runs.left(bench, asked["run"])
    assert made["status.json"]["state"] == "done" and made["request.json"]["calibrated_of"] == LINKED and made["settings.json"]["settings"]["capital"] == 1234.56, made["request.json"]
    [line] = runs.folder(bench, "live_check")[f"{RULE_ID}/calibration.jsonl"]
    assert line["run"] == asked["run"] and line["said"][0] == "The signal's delay keeps the backtest's 3.0 s: 0 of 10 live entries measured", line

    whole = bench.get(base).json()
    assert (whole["link"]["configuration"], whole["template"]["id"], whole["calibrated"]["run"]) == (its[LINKED], LINKED, asked["run"]), whole
    traded = collections.defaultdict(list)
    for trade in _kept()[f"backtests/runs/{LINKED}/trades.json"]:
        traded[trade["day"]].append(trade["performance_percent"])
    for day in whole["days"]:
        assert day["figures"].get("backtest", {}).items() >= (_sum(traded[day["day"]]).items() if day["day"] in traded else set()), day
        _holds_together(day)
    assert bench.get(f"{base}/days/{AFTER[-1]}").json()["present"][:1] == ["backtest"]
    assert _checked(bench, RULE_ID)["funds"]["state"] == "fail"
    for _ in range(2):
        bench.ask("DELETE", link, status=200)
    bench.ask("DELETE", "/api/ta/rules/ffffffffffff/live-check/backtest", status=404)
    assert bench.get(base).json()["link"] is None and not runs.folder(bench, "live_check")["links.json"]


def test_forward_checks(bench):
    base = "/api/research/forward"
    before = bench.get(base).json()
    assert [(check["id"], check["state"], check["days_tested"]) for check in before["checks"]] == [(CHECK, "ended", 20)] and (before["active"], before["most"]) == (0, 10), before
    bench.get(f"{base}/f00000000", status=404)
    bench.post(f"{base}/f00000000/stop", status=404)
    paper = next(run for run in _kept()["backtests/paper/index.json"][RULE_ID].values() if run)
    for body in ({}, {"experiment": "", "candidate": ""}, {"experiment": "x" * 41, "candidate": "y"}):
        bench.post(base, body, status=422)
    for experiment, candidate, why in (("e999999", REFERENCE, "No experiment e999999"), (LOOKING, REFERENCE, "Only a concluded experiment's candidate is judged"),
                                       (KEPT, "20261001-100000-ffffff", "No backtest 20261001-100000-ffffff"), (KEPT, LINKED, "is not one of experiment"), (KEPT, paper, "is not one of experiment")):
        said = bench.post(base, {"experiment": experiment, "candidate": candidate}, status=409).json()["detail"]
        assert why in said, (why, said)
    asked = {"experiment": KEPT, "candidate": REFERENCE}
    made = bench.post(base, asked).json()
    assert (made["state"], made["by"], made["candidate"]) == ("active", "operator", REFERENCE), made
    assert datetime.date.fromisoformat(made["start"]) > TODAY, made  # after the newest day a run of its family had
    assert bench.post(base, asked, status=409).json()["detail"] == f"Experiment {KEPT}'s candidate is being judged already"
    assert bench.get(base).json()["active"] == 1
    shown = bench.get(f"{base}/{made['id']}").json()
    assert shown.items() >= made.items() and shown["model"]["usable"], shown
    bench.post(f"{base}/{made['id']}/stop")
    assert bench.post(f"{base}/{made['id']}/stop", status=409).json()["detail"] == "This forward check has ended already"
    kept = _read(bench, "_research/forward/checks.json")["checks"][made["id"]]
    assert (kept["state"], kept["why"], kept["by"]) == ("ended", "stopped", "operator"), kept


def test_the_experiments_and_the_lock_box(bench):
    """The journal after its forward checks: each experiment, the families, how the conclusions kept held on later days."""
    page, box = "/api/research/experiments", "/api/research/lockbox"
    said = bench.get(page).json()
    assert {one["id"]: (one["title"], one["verdict"], one["trials"]) for one in said["experiments"]} == {
        KEPT: ("Cross holds", "kept", 2), LOOKING: ("Still looking", None, 0), STILL: ("Cross holds still", "kept", 1)}, said["experiments"]
    [judged] = [one for one in said["experiments"] if one["id"] == STILL]
    assert [judged["forward_check"][key] for key in ("id", "verdict", "trades", "cumulative", "days_tested")] == [CHECK, "broken", 42, -74.91, 20], judged
    assert said["families"] == {"cross": 2, "cross-again": 1, "other-family": 0}, said["families"]
    # Of the families whose conclusions were kept, how they held on the days after.
    assert {one["family"]: one["forward"] for one in said["track_record"]["families"]}["cross-again"]["broken"] == 1, said["track_record"]
    for body in ({"end": "2027-01-05"}, {"start": "2027-01-10", "end": "2027-01-05"}, {"start": "soon"}):
        bench.ask("PUT", box, json=body, status=422)
        assert bench.get(page).json()["lockbox"] is None
    for body, ends in (({"start": "2027-01-10", "end": "2027-01-20"}, "2027-01-20"), ({"start": "2027-01-10"}, None)):
        said = bench.ask("PUT", box, json=body, status=200).json()["lockbox"]
        assert (said["from"], said["to"], said["set_by"]) == ("2027-01-10", ends, "operator"), said
        assert _read(bench, "_research/lockbox.json") == bench.get(page).json()["lockbox"] == said
    assert bench.ask("PUT", box, json={}, status=200).json() == {"lockbox": None} and bench.get(page).json()["lockbox"] is None
