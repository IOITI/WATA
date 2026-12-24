"""What a day of a paper run or of a Pine run is drawn from: the script, its libraries, inputs and bars, and what is said."""

import hashlib
import itertools
import json
import os
import tempfile
from datetime import date, datetime, timezone
from unittest.mock import patch

from conformance.reference import answers

DAY = date(2026, 10, 14)
BEGIN = int(datetime(2026, 10, 13, 21, 15, tzinfo=timezone.utc).timestamp()) - 7200

MATHS = '//@version=6\nlibrary("Maths")\n\nexport half(float value) =>\n    value / 2\n'
BANDS = '//@version=6\nlibrary("Bands")\nimport someone/Maths/1 as maths\n\nexport mid(float source, int length) =>\n    maths.half(ta.highest(source, length) + ta.lowest(source, length))\n'
STRATEGY = ('//@version=6\nindicator("Cross", overlay = true)\nimport someone/Bands/1 as bands\nfast = input.int(9, "Fast")\n'
            'plot(bands.mid(close, fast), "Mid")\nalertcondition(ta.crossover(close, bands.mid(close, fast)), title = "Enter Long", message = \'{"action": "long"}\')\n')
PLAIN = '//@version=6\nindicator("Plain")\nalertcondition(close > open, title = "Enter Long", message = \'{"action": "long"}\')\n'


def iso(seconds: float) -> str:
    return datetime.fromtimestamp(seconds, timezone.utc).isoformat(timespec="seconds").replace("+00:00", "Z")


def a_store(draw, root: str):
    """A script with its libraries, two later versions, and the record of one rule that runs its first."""
    from src.admin import ta_rules, ta_scripts
    from src.admin.ta_rules import RuleStore

    ids, then = (f"{number:012x}" for number in itertools.count(1)), lambda: "2026-10-01T08:00:00+00:00"
    with (patch("secrets.token_hex", lambda n=None: next(ids)[-2 * (n or 6):]), patch.object(ta_scripts, "_now", then),
          patch.object(ta_rules, "_now", then)):
        scripts = ta_scripts.ScriptStore(root)
        scripts.create("Maths", MATHS)
        bands = scripts.create("Bands", BANDS)
        script = scripts.create("Cross", STRATEGY)
        scripts.save(script["id"], 1, STRATEGY + "// two\n")
        scripts.save(script["id"], 2, draw.choice((PLAIN, STRATEGY + "// three\n")))
        store = RuleStore(scripts)
        rule = store.create({"name": "Cross on US100", "asset": {"provider": "capital", "key": "US100"}, "side": "bid",
                             "bars": {"type": "time", "timeframe": "1"}, "script": {"id": script["id"], "version": 1},
                             "inputs": [{"id": "in_0", "var": "fast", "title": "Fast", "value": 12}], "alerts": [{"title": "Enter Long", "action": "long"}],
                             "indice": "us100"}, store.load()["revision"])["rule"]
    return scripts, store, rule, bands


def a_rule(draw, rule: dict) -> dict:
    """The record as it may be now."""
    now = {**rule, "created_at": draw.choice(("2026-10-01T08:00:00+00:00", "2026-10-14T09:00:00+00:00")), "updated_at": "2026-10-01T08:00:00+00:00",
           "mode_changed_at": "2026-10-01T08:00:00+00:00"}
    now.pop("run_changed_at", None)
    if draw.random() < 0.4:
        now["run_changed_at"] = draw.choice(("2026-10-20T10:00:00+00:00", "2026-10-05T10:00:00+00:00"))
    if draw.random() < 0.3:
        now["history_days"] = draw.choice((0, 3))
    if draw.random() < 0.4:
        now["inputs"] = [{"id": "in_0", "var": "fast", "title": "Fast", "value": 20}]
        now["script"] = {**rule["script"], "version": 2}
    return now


def a_history(draw, rule: dict) -> list:
    from src.admin.rule_history import run_fields

    lines = []
    for _ in range(draw.choice((0, 0, 1, 1, 2, 3))):
        ran = run_fields({**rule, "script": {**rule["script"], "version": draw.choice((1, 1, 2))},
                          "inputs": draw.choice(([], rule["inputs"]))})
        if draw.random() < 0.3:
            ran["history_days"] = draw.choice((0, 2))
        line = {"rule_id": draw.choice((rule["id"],) * 5 + ("other",)),
                "at": iso(BEGIN + draw.choice((-40, -2, -1, 0, 1, 3, 30)) * 3600)}
        kind = draw.choice(("made", "changed", "changed", "deleted"))
        if kind != "deleted":
            line["after"] = ran
        if kind != "made":
            line["before"] = draw.choice((ran, run_fields(rule), None))
            line["before_since"] = draw.choice((iso(BEGIN - 100 * 3600), iso(BEGIN + 3600), None))
        if kind == "deleted":
            line["deleted"] = True
        lines.append(line)
    return lines


def a_signal(draw, rule: dict) -> dict:
    at = BEGIN + draw.choice((-7200, -1, 0, 1, 3600, 3600, 54000, 54000, 86399, 86400, 86401, 90000))
    row = {"rule_id": rule["id"], "script_id": rule["script"]["id"], "script_version": draw.choice((1, 1, 1, 2, 2, 3, None)),
           "asset": draw.choice(("capital/US100",) * 8 + ("dukascopy/us100", "nonsense", None)), "side": draw.choice(("bid", "bid", "ask")),
           "bars": draw.choice(("1", "1", "5", "R60", "10S", "7S", "", None)), "bar_closed_at": iso(at), "raised_at": iso(at + 1)}
    if draw.random() < 0.15:
        del row[draw.choice(("bar_closed_at", "asset", "side", "bars", "script_version"))]
    return row


def written(root: str, name: str, content) -> None:
    path = os.path.join(root, name)
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w", encoding="utf-8") as out:
        out.write(content if isinstance(content, str) else json.dumps(content))


def tree(root: str) -> dict:
    found = {}
    for folder, _, names in sorted(os.walk(root)):
        for name in sorted(names):
            path = os.path.join(folder, name)
            with open(path, encoding="utf-8") as source:
                found[os.path.relpath(path, root)] = source.read()
    return dict(sorted(found.items()))


@answers("internal/admin/dayindicator", "parts", count=28)
def parts(draw, count):
    """The parts of a day of a run: of the signals a rule raised, or of a Pine script kept by the run."""
    from src.admin import backtest_indicator
    from src.admin.errors import InvalidRequest, NotPossible
    from src.admin.ta_scripts import ScriptStore

    for _ in range(count):
        with tempfile.TemporaryDirectory() as root:
            ta = os.path.join(root, "ta")
            scripts, store, rule, bands = a_store(draw, ta)
            run = os.path.join(root, "run")
            kind = draw.choice(("ta_signals",) * 6 + ("pine",) * 2 + ("journal", "other"))
            source = {"kind": kind, "rule": {"id": rule["id"], "name": rule["name"]}}
            chart = draw.choice((None, {"asset": {"provider": "capital", "key": "US100"}, "side": "bid", "bars": {"type": "time", "timeframe": "5"}}))
            if kind == "pine":
                pin = {"id": rule["script"]["id"], "version": 1, "sha256": hashlib.sha256(STRATEGY.encode()).hexdigest()}
                source["rule"] = {"name": "Cross", "script": pin, "asset": {"provider": "dukascopy", "key": "us100"}, "side": "bid",
                                  "bars": {"type": "range", "ticks": 60}, "inputs": draw.choice(([], [{"id": "in_0", "value": 12}])),
                                  "alerts": [{"title": "Enter Long", "action": "long"}],
                                  "libraries": [{"name": "Bands", "id": bands["id"], "version": 1, "sha256": hashlib.sha256(BANDS.encode()).hexdigest()}]}
                for identifier, text in ((pin["id"], STRATEGY), (bands["id"], BANDS)):
                    if draw.random() < 0.85:
                        written(run, f"sources/{identifier}-v1.pine", text.replace("\n", draw.choice(("\n", "\n", "\r\n"))) + draw.choice(("", "", "// edited\n")))
            days = draw.choice(([DAY.isoformat()],) * 8 + ([], ["2026-10-13"]))
            written(run, "request.json", {"kind": draw.choice(("run",) * 9 + ("sweep",)), "from": "2026-10-13", "to": "2026-10-16",
                                          "source": source, **({"chart": chart} if chart else {})})
            written(run, "status.json", {"state": draw.choice(("done",) * 9 + ("running",))})
            written(run, "days.json", [{"day": day} for day in days])
            settings = draw.choice(({}, {"history_days": 3}, {"history_days": 0, "timezone": "America/New_York"}, {"restart_time": "05:00"}))
            written(run, "settings.json", {"settings": settings})
            signals = [a_signal(draw, rule) for _ in range(draw.choice((0, 1, 1, 2, 3, 4)))]
            if draw.random() < 0.08:  # none says which script raised it; a signal without one among others fails Python
                signals = [{key: value for key, value in row.items() if key != "script_id"} for row in signals]
            written(run, "ta_signals.json", signals)
            now = a_rule(draw, rule)
            rules = json.loads(open(store.path, encoding="utf-8").read())
            rules["rules"] = draw.choice(([now],) * 4 + ([],))
            written(ta, os.path.basename(store.path), rules)
            written(ta, "rules.history.jsonl", "".join(json.dumps(line) + "\n" for line in a_history(draw, rule)))
            if draw.random() < 0.08:  # a script whose version, or itself, is gone
                gone = os.path.join(ta, "scripts") if os.path.isdir(os.path.join(ta, "scripts")) else ta
                for folder, _, names in sorted(os.walk(gone)):
                    for name in sorted(names):
                        if name.endswith(".pine") and rule["script"]["id"] in folder and draw.random() < 0.7:
                            os.remove(os.path.join(folder, name))
            files = tree(root)
            try:
                found = backtest_indicator.day_parts(run, DAY, scripts=ScriptStore(ta))
                del found["settings"]
                answer = {"parts": json.dumps(found, sort_keys=True, ensure_ascii=False)}
            except (InvalidRequest, NotPossible) as refusal:
                answer = {"refused": type(refusal).__name__, "said": str(refusal)}
            yield {"files": files, "day": DAY.isoformat(), **answer}
