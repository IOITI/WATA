"""
What is judged once the market is closed, asked of both admins: Edge Watch and its guard, a rule's live check and
protections, and the forward checks. Everything is made up, once, by the Python's own backtests service, then copied to
each side.
"""

import asyncio
import datetime
import json
import os
import random
import shutil
import sys
import tempfile

from conformance.admin import world
from conformance.fakes.scripted import Answer
from conformance.harness import ROOT, until

RULE_ID = "a1b2c3d4e5f6"
OTHER_RULE = "0f1e2d3c4b5a"
MARKET = "trade.rules.market_hours"
# A market open an hour alone, the night's first, or one of the day for tests that begin in that one: what waits for the close is
# done at once, on both sides alike.
_OPENS = 0 if world.NOW.astimezone(world.PARIS).hour else 12
SETTINGS = {
    f"{MARKET}.trading_start_hour": _OPENS, f"{MARKET}.trading_end_hour": _OPENS + 1,
    f"{MARKET}.risky_trading_start_hour": _OPENS, f"{MARKET}.risky_trading_start_minute": 59,
    "trade.rules.risk_management.pause_when_edge_broken": True,
}

# The edge guard's line and the sign-in's come there in either order.
NOT_ASKED = ("/api/audit",)
TODAY = world.TODAY
_MADE: dict = {}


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


def _finish(root: str, service, run_id: str, days: list, results: dict, *, baseline=None) -> None:
    folder = os.path.join(root, "backtests", "runs", run_id)
    signals, trades, number = [], [], 0
    for day in days:
        for slot, result in enumerate(results.get(day, [])):
            number += 1
            signals.append(_signal(number, day, 9 + slot, trade_id=number))
            trades.append(_trade(number, day, 9 + slot, result, ask=5.0 if number % 7 else 600.0))
    if trades:  # and one the account could not pay
        signals.append(_signal(number + 1, days[-1], 15, fate="refused", rule="funds_refused",
                               candidates=[{"ask": 700.0, "chosen": True}]))
    files = {
        "days.json": [{"day": day.isoformat(), "status": "tested", "day_percent": 0.0} for day in days],
        "signals.json": signals, "trades.json": trades,
        "summary.json": {"made_with": {"code": service.code, "version": "0.99.0"}, "figures": {}},
        "status.json": {"state": "done", "created_at": _text(world.NOW)},
    }
    if baseline is not None:
        files["baseline.json"] = baseline
    for name, content in files.items():
        with open(os.path.join(folder, name), "w", encoding="utf-8") as written:
            json.dump(content, written)
    service._waiting.clear()


def _results(days: list, seed: int, mean: float, spread: float) -> dict:
    draw = random.Random(seed)
    return {day: [round(draw.gauss(mean, spread), 3) for _ in range(draw.choice([1, 2, 2, 3]))] for day in days}


def _made_once() -> dict:
    if _MADE:
        return _MADE
    sys.path.insert(0, ROOT)
    from src.admin.backtests import BacktestService
    from src.admin.paper import last_finished_day
    from src.admin.ta_rules import RuleStore
    from src.admin.ta_scripts import ScriptStore
    from src.research.experiments import ExperimentJournal
    from tests.test_admin_backtests import BANDS, MATHS, STRATEGY, FakeLauncher, pine

    root = tempfile.mkdtemp(prefix="evenings-")
    # The runs are made under the bench's own market hours: the guard acts only on a reference of the live settings.
    with open(os.path.join(ROOT, "etc", "config_example.json"), encoding="utf-8") as example:
        config = json.load(example)
    for rule in config["trade"]["rules"]:
        if rule["rule_type"] == "market_hours":
            rule["rule_config"].update({path.rpartition(".")[2]: value for path, value in SETTINGS.items() if path.startswith(MARKET)})
    with open(os.path.join(root, "config.json"), "w", encoding="utf-8") as written:
        json.dump(config, written)
    scripts = ScriptStore(os.path.join(root, "admin", "ta"))
    for name, text in (("Maths", MATHS), ("Bands", BANDS), ("Cross", STRATEGY)):
        scripts.create(name, text)
    service = BacktestService(
        root=os.path.join(root, "backtests"), prices_root=os.path.join(root, "prices"),
        config_path=os.path.join(root, "config.json"), scripts=scripts, launcher=FakeLauncher(),
        clock=lambda: world.NOW.timestamp(),
    )
    numbers = iter(range(1, 1000))
    service._new_run_id = lambda: f"20261001-100000-{next(numbers):06x}"

    def run(days, results, *, name, baseline=None, **changes):
        made = service.create(pine(scripts, name=name, **{"from": days[0].isoformat(), "to": days[-1].isoformat()},
                                   **changes))["id"]
        _finish(root, service, made, days, results, baseline=baseline)
        return made

    random_entries = {"totals": [((0.985 ** 60) - 1) * 100] * 20, "trades": [60] * 20, "repetitions": 20, "seed": 1}
    reference = run(REFERENCE_DAYS, _results(REFERENCE_DAYS, 1, 1.5, 3.0), name="Reference", baseline=random_entries)
    linked = run(DAYS, _results(DAYS, 2, 1.0, 3.0), name="Linked", baseline=random_entries,
                 changes={"stoploss_percent": -9})
    other = run(AFTER, {}, name="Other strategy", source={**pine(scripts)["source"], "side": "ask"})
    papers = {}
    for index, day in enumerate(AFTER):
        papers[day] = run([day], _results([day], 100 + index, -3.0, 1.0), name=f"Paper {day}", tags=["paper"])
    # A run of the family up to today: a forward check's days begin after it, so that it asks for none here.
    newest = run(_weekdays(TODAY, 2), {}, name="Newest")
    # Every day has been traded on paper and no report is due: the Python's paper trading, a part of its own, asks nothing.
    everywhere = {(TODAY - datetime.timedelta(days=back)).isoformat(): "" for back in range(90)}
    paper_folder = os.path.join(root, "backtests", "paper")
    os.makedirs(paper_folder, exist_ok=True)
    for name, content in {
        "index.json": {RULE_ID: {**everywhere, **{day.isoformat(): run_id for day, run_id in papers.items()}},
                       OTHER_RULE: everywhere, "live": everywhere},
        "reports.json": {owner: {"runs": [], "nothing_to": last_finished_day(TODAY).isoformat()}
                         for owner in (RULE_ID, OTHER_RULE, "live")},
        "references.json": {RULE_ID: reference},
    }.items():
        with open(os.path.join(paper_folder, name), "w", encoding="utf-8") as written:
            json.dump(content, written)

    ran = service.request_of(linked)["source"]["rule"]
    rule = {key: ran[key] for key in ("asset", "side", "bars", "script", "libraries", "inputs", "alerts", "alert_calls")}
    created = _at(DAYS[0], 8).isoformat()
    rule.update(id=RULE_ID, name="Cross R60", mode="live", indice="us100", created_at=created, mode_changed_at=created,
                run_changed_at=created, history_days=service.settings_of(linked)["history_days"])
    shadow = {**rule, "id": OTHER_RULE, "name": "Quiet", "mode": "shadow", "indice": "dax"}
    with open(RuleStore(scripts).path, "w", encoding="utf-8") as written:
        json.dump({"rules": [rule, shadow]}, written)

    research = os.path.join(root, "backtests", "_research")
    os.makedirs(research, exist_ok=True)
    journal = ExperimentJournal(os.path.join(research, "experiments.jsonl"), os.path.join(research, "lockbox.json"))
    kept = journal.new("Cross holds", "it beats random entries", "cross", made_by="claude", made_via="mac")["experiment"]
    open_one = journal.new("Still looking", "it may", "other-family", made_by="claude")["experiment"]
    journal.record_run(kept, reference, kind="run", trials=1)
    journal.record_run(kept, newest, kind="run", trials=1)
    journal.conclude(kept, "kept", "it does", candidate=reference)
    # A check whose run ended with losses and was never settled: the console judges it as it starts.
    second = journal.new("Cross holds still", "it goes on beating them", "cross-again", made_by="claude",
                         made_via="mac")["experiment"]
    journal.record_run(second, reference, kind="run", trials=1)
    journal.conclude(second, "kept", "it does", candidate=reference)
    ran_forward = service.extend(reference, AFTER[0], AFTER[-1], name="Forward · Cross holds still",
                                 forward={"check": "f0000000a"})["id"]
    _finish(root, service, ran_forward, AFTER, _results(AFTER, 3, -3.0, 1.0))
    os.makedirs(os.path.join(research, "forward"), exist_ok=True)
    with open(os.path.join(research, "forward", "checks.json"), "w", encoding="utf-8") as written:
        json.dump({"checks": {"f0000000a": {
            "id": "f0000000a", "experiment": second, "title": "Cross holds still", "family": "cross-again",
            "made_via": "mac", "candidate": reference, "first_candidate": reference, "start": AFTER[0].isoformat(),
            "state": "active", "started_at": _text(_at(AFTER[0], 8)), "by": None, "ended_at": None, "why": None,
            "last": {"to": AFTER[-1].isoformat(), "run": ran_forward, "asked_at": _text(_at(LAST, 23)), "error": None,
                     "settled": False},
            "judgement": None, "path": [], "days": [], "said": None, "history": [],
        }}}, written, indent=2)
    _MADE.update(root=root, service=service, rule=rule, reference=reference, linked=linked, other=other, papers=papers,
                 configuration=service.configuration_of(linked), elsewhere=service.configuration_of(other),
                 experiment=kept, open_one=open_one)
    return _MADE


def made(place) -> None:
    fixture = _made_once()
    for name in ("backtests", os.path.join("admin", "ta")):
        shutil.copytree(os.path.join(fixture["root"], name), os.path.join(place.folder, "var", "lib", name), dirs_exist_ok=True)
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


def _audited(side) -> list[dict]:
    path = os.path.join(side.place.folder, "var", "log", "wata-admin", "audit.jsonl")
    if not os.path.exists(path):
        return []
    with open(path, encoding="utf-8") as lines:
        return [json.loads(line) for line in lines]


def test_the_edge_guard_pauses_what_is_broken(bench):
    until(lambda: all(side.place.sql("SELECT key FROM trade_risk_state") for side in bench.sides), 60)
    rows = bench.same_rows("SELECT key FROM trade_risk_state ORDER BY key")
    assert [row["key"] for row in rows] == ["entries_paused_by_edge_guard", "entries_paused_since"]
    for side in bench.sides:  # the protections say it to the minute, and each paused at its own moment
        since = side.place.sql("SELECT value_time FROM trade_risk_state WHERE key = 'entries_paused_since'")[0]["value_time"]
        side.own["paused"] = since.astimezone(world.PARIS).strftime("%d %b %H:%M")
    until(lambda: all(any("edge guard" in line.get("action", "") for line in _audited(side)) for side in bench.sides), 30)
    python, go = ([{key: line[key] for key in line if key != "at" and key != "ts" and key != "time"}
                   for line in _audited(side) if "edge" in line.get("action", "")] for side in bench.sides)
    assert python == go
    # What is said of the guard and of the check are sent side by side, on either side: in no order.
    said = [[], []]

    def all_said():
        for held, side in zip(said, bench.sides):
            held += side.sent("telegram_channel")
        return min(map(len, said)) >= 3

    until(all_said, 30)
    python, go = (sorted(str(message.get("message")) for message in held) for held in said)
    assert python == go
    bench.same_files("/app/var/lib/backtests/edge_watch", own=("at",))


def test_a_check_left_unsettled_is_judged_at_the_start(bench):
    kept = "var/lib/backtests/_research/forward/checks.json"

    def ended(side):
        with open(os.path.join(side.place.folder, kept), encoding="utf-8") as found:
            return json.load(found)["checks"]["f0000000a"]["state"] == "ended"

    until(lambda: all(ended(side) for side in bench.sides), 60)
    bench.same_files("/app/var/lib/backtests/_research/forward", own=("at", "ended_at"))
    bench.get("/api/research/forward/f0000000a", own=("at", "ended_at"))


def test_health_says_what_the_guard_cannot_do(bench):
    found = []
    for side in bench.sides:
        health = side.browser.get("/api/system/health").json()
        entries = health.get("services", health) if isinstance(health, dict) else health
        found.append([entry for entry in (entries.values() if isinstance(entries, dict) else entries)
                      if isinstance(entry, dict) and entry.get("id") == "edge_watch"])
    assert found[0] == found[1] and found[0], found


def test_edge_watch(bench):
    bench.get("/api/edge-watch", own=("judged_at",))
    bench.get(f"/api/edge-watch/{RULE_ID}", own=("judged_at",))
    for unknown in ("live", OTHER_RULE, "nothing"):
        bench.get(f"/api/edge-watch/{unknown}", status=404)


def test_protections(bench):
    for rule in (RULE_ID, OTHER_RULE):
        bench.get(f"/api/ta/rules/{rule}/protections", own=("read_at",))
    bench.get("/api/ta/rules/ffffffffffff/protections", status=404)
    bench.get("/api/ta/rules/nothing/protections", status=404)


def test_a_protection_whose_facts_cannot_be_read_says_so(bench):
    path = f"/api/ta/rules/{RULE_ID}/protections"
    for side in (bench.python, bench.go):
        side.web_server.answers("webhook", Answer(500, {"detail": "broken"}))
    bench.get(path, own=("read_at",))
    tables = ("trade_risk_state", "account_balance_history")
    for table in tables:
        for side in bench.sides:
            side.place.sql(f"ALTER TABLE {table} RENAME TO gone_{table}")
    try:
        said = bench.get(path, own=("read_at",)).json()
    finally:
        for table in tables:
            for side in bench.sides:
                side.place.sql(f"ALTER TABLE gone_{table} RENAME TO {table}")
    unread = [check["id"] for check in said["checks"] if check["detail"].startswith("Not read: ")]
    assert "paused" in unread, said


def test_the_live_check(bench):
    fixture = _MADE
    base = f"/api/ta/rules/{RULE_ID}/live-check"
    bench.get(base)
    bench.get(f"{base}/days/{LAST.isoformat()}")
    bench.get(f"{base}/candidates")
    bench.get(base, params={"from": AFTER[0].isoformat(), "to": AFTER[-1].isoformat()})
    bench.get(base, params={"from": LAST.isoformat(), "to": AFTER[0].isoformat()}, status=422)
    bench.get(base, params={"from": "2020-01-01"}, status=422)
    bench.get(base, params={"from": "yesterday"}, status=422)
    bench.get(f"{base}/days/2000-01-03", status=409)
    bench.get(f"{base}/days/2100-01-04", status=409)
    bench.get(f"{base}/days/soon", status=422)
    for path in ("/api/ta/rules/ffffffffffff/live-check", "/api/ta/rules/ffffffffffff/live-check/candidates",
                 f"/api/ta/rules/ffffffffffff/live-check/days/{LAST.isoformat()}"):
        bench.get(path, status=404)
    link = f"{base}/backtest"
    for body, status in (({}, 422), ({"configuration": 5}, 422), ({"configuration": "nothing"}, 404),
                         ({"configuration": "0" * 12}, 404), ({"configuration": fixture["elsewhere"]}, 409),
                         ({"configuration": fixture["configuration"]}, 200)):
        bench.ask("PUT", link, json=body, status=status, own=("set_at",))
    bench.ask("PUT", "/api/ta/rules/ffffffffffff/live-check/backtest", json={"configuration": "0" * 12}, status=404)
    bench.get(f"/api/ta/rules/{OTHER_RULE}/live-check")
    # The evening's calibration, once linked: nothing measured differs.
    kept = "var/lib/backtests/live_check/calibrated.json"
    until(lambda: all(os.path.exists(os.path.join(side.place.folder, kept)) for side in bench.sides), 30)

    def settled(side):
        with open(os.path.join(side.place.folder, kept), encoding="utf-8") as found:
            return all(entry["settled"] for entry in json.load(found).values())

    until(lambda: all(settled(side) for side in bench.sides), 90)
    bench.same_files("/app/var/lib/backtests/live_check", own=("asked_at", "at", "set_at", "run"))
    bench.get(base, own=("at", "calibrated", "run"))
    bench.get(f"{base}/days/{AFTER[-1].isoformat()}", own=("calibrated", "run"))
    bench.get(f"/api/ta/rules/{RULE_ID}/protections", own=("read_at",))
    bench.ask("DELETE", link, status=200)
    bench.ask("DELETE", link, status=200)
    bench.ask("DELETE", "/api/ta/rules/ffffffffffff/live-check/backtest", status=404)
    bench.get(base, own=("at", "run"))


def test_forward_checks(bench):
    fixture = _MADE
    base = "/api/research/forward"
    own = ("started_at", "id", "ended_at", "at", "asked_at", "run")
    bench.get(base, own=own)
    bench.get(f"{base}/f00000000", status=404)
    bench.post(f"{base}/f00000000/stop", status=404)
    for body, status in (({}, 422), ({"experiment": "", "candidate": ""}, 422),
                         ({"experiment": "x" * 41, "candidate": "y"}, 422),
                         ({"experiment": "e999999", "candidate": fixture["reference"]}, 409),
                         ({"experiment": fixture["open_one"], "candidate": fixture["reference"]}, 409),
                         ({"experiment": fixture["experiment"], "candidate": "20261001-100000-ffffff"}, 409),
                         ({"experiment": fixture["experiment"], "candidate": fixture["linked"]}, 409),
                         ({"experiment": fixture["experiment"], "candidate": next(iter(fixture["papers"].values()))}, 409)):
        bench.post(base, body, status=status)
    made_of = {side.name: None for side in bench.sides}
    bench.post(base, {"experiment": fixture["experiment"], "candidate": fixture["reference"]}, own=own)
    for side in bench.sides:
        made_of[side.name] = side.browser.get(base).json()["checks"][0]["id"]
    bench.post(base, {"experiment": fixture["experiment"], "candidate": fixture["reference"]}, status=409)
    bench.get(base, own=own)
    for verb, path in (("GET", ""), ("POST", "/stop"), ("POST", "/stop")):
        answers = [side.browser.request(verb, f"{base}/{made_of[side.name]}{path}") for side in bench.sides]
        assert answers[0].status_code == answers[1].status_code, [answer.text for answer in answers]
        from conformance.admin import compare

        found = compare.differences(*(compare.read(answer.text) for answer in answers), own=own)
        assert not found, found[:30]
    bench.get(base, own=own)



def test_the_experiments_and_the_lock_box(bench):
    """The journal after its forward checks: each experiment, the families, how the conclusions kept held on later days."""
    page, box, own = "/api/research/experiments", "/api/research/lockbox", ("id", "check", "at", "started_at", "ended_at", "set_at")
    bench.get(page, own=own)
    for body, status in (({"end": "2027-01-05"}, 422), ({"start": "2027-01-10", "end": "2027-01-05"}, 422), ({"start": "soon"}, 422),
                         ({"start": "2027-01-10", "end": "2027-01-20"}, 200), ({"start": "2027-01-10"}, 200)):
        bench.ask("PUT", box, json=body, status=status, own=own)
        bench.get(page, own=own)
    kept = []
    for side in bench.sides:
        with open(os.path.join(side.place.folder, "var/lib/backtests/_research/lockbox.json"), encoding="utf-8") as file:
            kept.append({**json.load(file), "set_at": None})
    assert kept[0] == kept[1] and kept[0]["set_by"] == "operator", kept
    bench.ask("PUT", box, json={}, status=200)
    bench.get(page, own=own)
