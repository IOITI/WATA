"""
The made-up scripts, rules and measures the benches of the Technical Analysis section start from.
"""

import contextlib
import datetime
import json
import os
import random
import shutil
import tempfile
from unittest import mock

from conformance.admin.world import HERE, World

LONG = '{"action": "long"}'
CROSS = f"""//@version=6
indicator("Cross", overlay = true)
import someone/Maths/1 as maths
fast = input.int(9, "Fast")
slow = ta.sma(close, maths.half(fast * 4))
plot(slow, "Mid")
alertcondition(ta.crossover(close, slow), title = "Enter Long", message = '{LONG}')
alertcondition(ta.crossunder(close, slow), title = "Enter Short", message = '{{"action": "short"}}')
alertcondition(ta.crossunder(close, slow), title = "Exit", message = '{{"action": "close-position"}}')
"""
MATHS = """//@version=6
library("Maths")

export half(int value) =>
    math.floor(value / 2)
"""
LUXE = f"""// This work is licensed under a Attribution-NonCommercial-ShareAlike 4.0 International (CC BY-NC-SA 4.0)
// © LuxAlgo

//@version=6
indicator("Smart Levels [LuxAlgo]", overlay = true)
plot(close, "Close")
alertcondition(ta.crossover(close, open), title = "Enter Long", message = '{LONG}')
"""

FIELDS = {
    "asset": {"provider": "capital", "key": "US100"}, "side": "bid", "bars": {"type": "time", "timeframe": "1"},
    "inputs": [{"id": "in_0", "var": "fast", "title": "Fast", "value": 12}], "alert_calls": "ignore", "confidence_plot": None,
    "indice": "us100",
}
ENTRY = [{"title": "Enter Long", "action": "long"}, {"title": "Exit", "action": "close-position"}]

# Every rule, by the name the tests ask for it: what it changes, and how it is kept.
RULES = (
    ("ready", {}), ("second", {"bars": {"type": "range", "ticks": 60}}), ("dax", {"indice": "dax"}),
    ("luxe", {"script": "Luxe", "inputs": []}), ("mute", {"alerts": [{"title": "Enter Long", "action": "ignore"}]}),
    ("edited", {"script": "Edited", "inputs": []}), ("elsewhere", {"asset": {"provider": "capital", "key": "US500"}}),
    ("foreign", {"indice": "spx"}), ("off", {"mode": "off"}), ("failing", {}), ("young", {"young": True}),
    ("own days", {"history_days": 3}),
)

_templates: dict[datetime.datetime, str] = {}


def rule_id(bench, name: str) -> str:
    with open(os.path.join(bench.place.folder, "var", "lib", "admin", "ta", "rules.json"), encoding="utf-8") as file:
        return next(rule["id"] for rule in json.load(file)["rules"] if rule["name"] == name)


def ids(world: World = HERE) -> list[str]:
    """Those of the rules, in the order in which they were made."""
    with open(os.path.join(template(world), "rules.json"), encoding="utf-8") as file:
        return [rule["id"] for rule in json.load(file)["rules"]]


def template(world: World = HERE) -> str:
    """The folder of the scripts and of the rules as they are at that moment, made once: the ids drawn are the same each time."""
    if world.now not in _templates:
        draw, folder = random.Random("ta"), tempfile.mkdtemp(prefix="wata-ta-")

        class Now(datetime.datetime):
            @classmethod
            def now(cls, tz=None):
                return world.now

        with contextlib.ExitStack() as led:
            led.enter_context(mock.patch("secrets.token_hex", lambda size: f"{draw.getrandbits(8 * size):0{2 * size}x}"))
            for module in ("ta_scripts", "ta_rules", "rule_history"):
                led.enter_context(mock.patch(f"src.admin.{module}.datetime", Now))
            _make(folder, world)
        _templates[world.now] = folder
    return _templates[world.now]


def _make(folder: str, world: World) -> None:
    from src.admin.rule_history import RecordedRuleStore
    from src.admin.ta_scripts import ScriptStore

    scripts = ScriptStore(folder)
    scripts.create("Maths", MATHS)
    made = {name: scripts.create(name, source, description) for name, source, description in (
        ("Cross", CROSS, "Crosses its mean é"), ("Luxe", LUXE, ""), ("Edited", CROSS.replace('"Cross"', '"Edited"'), ""),
        ("Spare", CROSS.replace('"Cross"', '"Spare"'), "Never a rule"),
    )}
    scripts.save(made["Spare"]["id"], 1, source=CROSS.replace('"Cross"', '"Spare two"'))
    store = RecordedRuleStore(scripts)
    for name, changes in RULES:
        changes = dict(changes)
        mode = changes.pop("mode", "shadow")
        changes.pop("young", None)
        script = made[changes.pop("script", "Cross")]
        fields = {**FIELDS, "alerts": ENTRY, **changes, "name": name, "script": {"id": script["id"], "version": 1}}
        store.create(fields, store.load()["revision"], mode=mode)
    path = os.path.join(folder, "rules.json")
    with open(path, encoding="utf-8") as file:
        kept = json.load(file)
    long_ago = world.ago(days=30).strftime("%Y-%m-%dT%H:%M:%SZ")
    for rule in kept["rules"]:
        if rule["name"] != "young":
            rule.update({key: long_ago for key in ("created_at", "updated_at", "mode_changed_at", "run_changed_at") if key in rule})
    with open(path, "w", encoding="utf-8") as file:
        json.dump(kept, file, indent=2)
    # A source changed under the pin of the rule that runs it.
    with open(os.path.join(folder, "scripts", made["Edited"]["id"], "v0001.pine"), "a", encoding="utf-8") as file:
        file.write("// changed by hand\n")


def files(place, world: World = HERE) -> None:
    shutil.copytree(template(world), os.path.join(place.folder, "var", "lib", "admin", "ta"), dirs_exist_ok=True)


def feed(place, world: World = HERE) -> None:
    """Ten days of the Capital.com feed's bars, up to an hour before now."""
    end = world.ago(hours=1).replace(second=0)
    start = end - datetime.timedelta(days=10)
    place.sql("CREATE TABLE IF NOT EXISTS capital_bar_10s_all PARTITION OF capital_bar_10s DEFAULT")
    place.sql("""INSERT INTO capital_instrument (epic, label, name, instrument_type, currency, decimals, opening_hours, first_seen_at,
                 last_seen_at) VALUES ('US100', 'us100', 'US Tech 100', 'INDICES', 'USD', 1, NULL, $1, $2)""", start, end)
    place.sql("""
        INSERT INTO capital_bar_10s (ts, instrument_id, bid_open, bid_high, bid_low, bid_close, ask_open, ask_high, ask_low, ask_close, updates)
        SELECT $1::timestamptz + n * interval '10 seconds', 1, round(b::numeric, 1), round((b + 1.2)::numeric, 1),
               round((b - 1.4)::numeric, 1), round((b + 0.3)::numeric, 1), round((b + 1.8)::numeric, 1), round((b + 3)::numeric, 1),
               round((b + 0.4)::numeric, 1), round((b + 2.1)::numeric, 1), n % 5
        FROM (SELECT n, 20000 + 60 * sin(n / 213.0) + 9 * sin(n / 17.0) AS b
              FROM generate_series(0, (extract(epoch FROM $2::timestamptz - $1::timestamptz)::int / 10) - 1) AS n) made
        WHERE n NOT BETWEEN 30000 AND 30500""", start, end)


def measures(place, world: World = HERE) -> None:
    """What the TA engine wrote: its state, its ticks and runs, its signals, and what the trader made of them."""
    ago = world.ago
    with open(os.path.join(place.folder, "var", "lib", "admin", "ta", "rules.json"), encoding="utf-8") as file:
        rules = {rule["name"]: rule for rule in json.load(file)["rules"]}
    for name, state, detail, last in (
        ("ready", "ok", None, ago(hours=2)), ("second", "ok", None, ago(hours=3)), ("dax", "ok", None, ago(hours=2)),
        ("luxe", "ok", None, ago(hours=2)), ("mute", "ok", None, ago(hours=2)), ("edited", "ok", None, ago(hours=2)),
        ("elsewhere", "ok", None, ago(hours=2)), ("foreign", "ok", None, ago(hours=2)), ("off", "off", None, None),
        ("failing", "error", "Undeclared identifier 'x'", ago(hours=4)), ("young", "waiting", None, None),
    ):
        place.sql("""INSERT INTO ta_rule_state (rule_id, updated_at, state, detail, mode, script_version, bars, last_bar_time, last_alert_at,
                     figures) VALUES ($1, $2, $3, $4, $5, 1, 1440, $6, $7, '{"run_ms": 3.5, "whole": false}'::jsonb)""",
                  rules[name]["id"], world.now, state, detail, rules[name]["mode"], ago(minutes=1), last)
    place.sql("""INSERT INTO ta_engine_state (id, updated_at, started_at, version, state, detail, figures)
                 VALUES (1, $1, $2, '0.0.1', 'running', NULL, '{"rules": 2, "memory_mb": 412.5}'::jsonb)""", world.now, ago(hours=5))
    for minute in range(90):
        at = ago(minutes=minute, seconds=20)
        place.sql("""INSERT INTO ta_engine_tick (tick_at, ended_at, milliseconds, read_ms, rows_read, write_ms, covered_until, rules_on, runs,
                     loads, failed, deferred_rules, skipped, restarted, error, runner_starts, shadow_runner_starts, live_rss_mb, live_peak_mb,
                     shadow_rss_mb, shadow_peak_mb, engine_rss_mb, memory_used_mb, memory_limit_mb, oom_kills, figures)
                     VALUES ($1, $2, $3, $4, 6, 3, $1, 2, 2, $5, $6, $7, $8, $9, $10, $11, $11, 210.5, 250.25, $12, 300.0, 90.5, $13, 1536, $14, $15::jsonb)""",
                  at, at + datetime.timedelta(milliseconds=40 + minute % 7 * 90), 40 + minute % 7 * 90, 3 + minute % 4,
                  int(minute % 30 == 5), int(minute == 10), ["x"] if minute == 44 else [], int(minute % 40 == 7), minute == 89,
                  "The database did not answer" if minute == 33 else None, 1 + (minute < 20), 240.0 + minute, 700.0 + minute * 2,
                  int(minute == 50), json.dumps({"first": minute == 89, "settle_ms": 40,
                                                 "checks": [{"rule_id": rules["ready"]["id"], "outcome": "ok", "same": minute != 25, "ms": 800}]
                                                 if minute % 10 == 5 else []}))
        for i, name in enumerate(("ready", "second")):
            if minute % (2 + i):
                continue
            ms = 24 + minute % 11 * 36  # in fours, for their 95th percentile (``trades.in_fours``)
            place.sql("""INSERT INTO ta_rule_run (rule_id, tick_at, mode, runner, kind, started_at, ended_at, done_at, milliseconds, pinets_ms,
                         bars_given, bars_held, bar_closed_at, asks, asks_ms, alerts, signals, outcome, detail, figures)
                         VALUES ($1, $2, 'shadow', 'shadow', $3, $2, $4, $4, $5, $6, 1, $7, $8, $9, $10, $11, $12, $13, $14, $15::jsonb)""",
                      rules[name]["id"], at, "load" if minute % 30 == 0 else "append", at + datetime.timedelta(milliseconds=ms), ms,
                      None if minute == 12 else ms - 5, 1400 + minute, at - datetime.timedelta(seconds=1), int(minute % 13 == 0),
                      int(minute % 13 == 0) * 7, minute % 5, int(minute % 9 == 0), "error" if minute == 10 else "ok",
                      "Undeclared é" if minute == 10 else None,
                      json.dumps({"continued": minute % 3 != 0, **({"left_continued": True, "cause": "heap"} if minute == 24 else {})}))
    for i in range(14):
        rule, at = rules["ready"], ago(minutes=7 * i + 2)
        uuid = f"aaaaaaaa-bbbb-4ccc-8ddd-{i:012d}" if i % 3 == 0 else None
        action = ("long", "close-position", "short", None)[i % 4]
        place.sql("""INSERT INTO ta_signal (rule_id, rule_name, script_id, script_version, asset, side, bars, bar_time, bar_closed_at,
                     alert_key, alert_title, alert_message, action, indice, confidence, mode, raised_at, outcome, sent_at, http_status,
                     signal_uuid, detail)
                     VALUES ($1, 'ready', $2, 1, 'capital/US100', 'bid', '1', $3, $4, $5, $6, '{}', $7, 'us100', $8, $9, $10, $11, $12, $13, $14, $15)""",
                  rule["id"], rule["script"]["id"], at, at + datetime.timedelta(minutes=1), f"k{i}", ("Enter Long", "Exit", "Enter Short", "Note")[i % 4],
                  action, 0.5 * (i % 3) if i % 2 else None, "live" if uuid else "shadow", at + datetime.timedelta(seconds=61),
                  "sent" if uuid else ("refused" if i % 4 == 1 else "shadow"), at + datetime.timedelta(seconds=62) if uuid else None,
                  200 if uuid else None, uuid,
                  ("Another rule trades us100", "The bar closed 41 s ago, more than 30", None)[i % 3] if not uuid else None)
        if uuid:
            place.sql("""INSERT INTO signal_journal (signal_uuid, action, indice, signal_timestamp, received_timestamp, decided_at, outcome, reason)
                         VALUES ($1, $2, 'us100', $3, $3, $4, $5, $6)""",
                      uuid, action or "long", at, at + datetime.timedelta(seconds=62), "executed" if i % 6 == 0 else "refused",
                      None if i % 6 == 0 else "Outside trading hours")
    for i in range(6):
        at = ago(minutes=7 * i * 2 + 2, seconds=i * 20)
        place.sql("""INSERT INTO signal_journal (signal_uuid, action, indice, signal_timestamp, received_timestamp, decided_at, outcome, reason)
                     VALUES ($1, $2, 'us100', $3, $3, $3, 'refused', 'Paused')""",
                  f"ffffffff-bbbb-4ccc-8ddd-{i:012d}", ("long", "short")[i % 2], at)
