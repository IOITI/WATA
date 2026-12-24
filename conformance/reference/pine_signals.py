"""
What the alerts of one bar become under a signal rule (src/ta_engine/signals.py), and the rules of a folder as the TA
engine reads them (src/ta_engine/rules.py). Everything is made up.
"""

import dataclasses
import hashlib
import json
import tempfile
from pathlib import Path

from conformance.reference import answers, heard
from conformance.reference.pine import GIVEN, ODD, PINE, a_value

RULE = {"asset": {"provider": "capital", "key": "US100"}, "side": "bid", "bars": {"type": "time", "timeframe": "1"}, "alerts": [], "alert_calls": "ignore",
        "confidence_plot": None, "indice": "us100"}


# ── the alerts of a bar ──


def of_a_bar(rule, alerts, *, bar, plots, now, sources=("",), every_alert=False) -> dict:
    """Each alert interpreted, then all of them settled, and what is sent of those that remain."""
    from src.ta_engine import signals
    from src.ta_engine.rules import EngineRule

    rule = {**RULE, **rule}
    engine_rule = EngineRule(rule, sources[0])
    chart = {"bar": bar, "ticker": engine_rule.ticker().text(), "timeframe": engine_rule.timeframe(), "plots": plots, "now": now}
    found = [signals.interpret(rule, alert, **chart) for alert in alerts]
    settled = signals.settled([candidate for candidate in found if candidate is not None])
    return {
        "rule": json.dumps(rule), "alerts": json.dumps(alerts), "bar": json.dumps(bar), "plots": json.dumps(plots), "now": now,
        "sources": list(sources), "every_alert": every_alert,
        "candidates": json.dumps([candidate and dataclasses.astuple(candidate) for candidate in found]),
        "settled": json.dumps([[candidate.action, candidate.detail] for candidate in settled]),
        "sent": json.dumps([signals.payload(rule, candidate, bar_closed_at=bar[6] / 1000, now=now) for candidate in settled if candidate.action]),
        "reads": json.dumps(signals.reads_of(rule, sources, every_alert=every_alert)),
    }


@heard(PINE, "signals", "src.ta_engine.signals:interpret", "tests/test_ta_engine.py")
def signal_asked(rule, alert, *, bar, ticker, timeframe, plots, now) -> dict | None:
    if not alert.get("message") and not rule.get("confidence_plot"):
        return None  # the engine's own tests raise many that say nothing
    kept = {name: rule[name] for name in RULE if name in rule}
    return of_a_bar(kept, [alert], bar=list(bar), plots=plots, now=float(now))


NAMES = ("open", "high", "low", "close", "volume", "time", "timenow", "ticker", "interval", "plot_0", "plot_1", "plot_01", "plot_٢", "plot_7", 'plot("Conf")',
         'plot( "RSI" )', 'plot("é (x)")', 'plot("")', 'plot("Gone")', "plot('Conf')", 'plot("a"b")', "plot(Conf)", 'plot ("Conf")', 'plot("Conf") )', "plot_", "plot_1a",
         "plot_-1", "plot_" + "9" * 30, "Close", "nope", "clo se", "exchange")
TITLES = ("Up", "Down", "Both", "é", "", "None")


def a_message(draw):
    def named():
        blank = draw.choice(("", "", "", " ", "\n", "\u00a0", "  \t"))
        return "{{" + blank + draw.choice(NAMES if draw.random() < 0.7 else NAMES[:13]) + blank + "}}"

    if draw.random() < 0.15:
        return "".join(draw.choice((named(), named(), named(), "{", "}", "{{", "}}", " at ", "é", "{{}}", "{{ }}", "\n")) for _ in range(draw.randint(0, 6)))
    if draw.random() < 0.08:
        return draw.choice(("", "no", '["long"]', "12", "null", "NaN", '{"action": "long"', '{"action": "long",}', "\ufeff{}", "{'action': 'long'}", '"long"', "{}"))
    fields = []
    if draw.random() < 0.95:
        fields.append('"action": ' + (draw.choice(('"long"', '"short"', '"close-position"')) if draw.random() < 0.85 else
                                      draw.choice(('"Long"', '"close-long"', "1", "null", '["long"]', '{"a": 1.0}', '""', "true", '"é\\n\'"'))))
    if draw.random() < 0.7:
        fields.append('"indice": ' + (draw.choice(('"us100"', '"us100"', "null")) if draw.random() < 0.85 else draw.choice(('"de40"', '"US100"', "100", "[]", '"{{ticker}}"'))))
    if draw.random() < 0.7:
        fields.append('"confidence": ' + draw.choice((named(), named(), "0", "2", "2.0", "0.5", "-0.0", "-1", "2.0000001", "1e3", "123456789", "NaN", "-Infinity", "true", "null", '"1"',
                                                      "[1]", "1e400", str(draw.uniform(0, 2.2)))))
    if draw.random() < 0.3:
        fields.append(f'"at": "{named()}", "price": {named()}')
    draw.shuffle(fields)
    return "{" + ", ".join(fields) + "}"


def an_alert(draw):
    alert = {"type": "alertcondition" if draw.random() < 0.7 else draw.choice(("alert", "alert", "alert", "", None)), "id": f"alertcondition_{draw.randrange(4)}",
             "title": draw.choice(TITLES), "message": a_message(draw), "time": 1_791_808_200_000}
    if draw.random() < 0.05:
        alert["title"] = draw.choice(ODD)
    if draw.random() < 0.05:
        alert["message"] = draw.choice(ODD)
    if draw.random() < 0.05:
        alert["id"] = draw.choice(ODD)
    if draw.random() < 0.05:
        del alert[draw.choice(tuple(alert))]
    return alert


@answers(PINE, "signals", count=115)
def signals(draw, count):
    opened, values = 1_791_808_200_000, (True, False, None, "x", 10 ** 30, float("nan"), float("-inf"), 1e16, -0.0, 7, [1])
    plots = {f"It's {place}": {str(opened): value} for place, value in enumerate(values)}
    chart = {"bar": [opened, 1.0, 2.0, 0.5, 1.5, 0, opened + 60_000], "now": opened / 1000 + 60, "plots": {**plots, 'a"b': {str(opened): 1}}}
    for title in plots:
        yield of_a_bar({"alert_calls": "message", "confidence_plot": title}, [{"type": "alert", "id": "alert_0", "message": message} for message in (
            '{"action": "short", "confidence": 3}', f'{{{{plot( "{title}"\x1c)}}}} {{{{\x1cclose\x1f}}}} {{{{plot("a"b")}}}}')], **chart)
    yield of_a_bar({"alert_calls": "message"}, [{"type": "alert", "message": "".join(f"{{{{plot_{place}}}}} " for place in range(len(plots) + 2))}], **chart)
    for _ in range(count - len(values)):
        opened = 1_791_808_200_000 + draw.randrange(10 ** 6) * draw.choice((1000, 10_000, 1))
        closed = opened + draw.choice((60_000, 10_000, 1, 3_600_000, 1500))
        price = draw.choice((25_000.0, 0.5, 1e16, 1e-5, 25_004.2, round(draw.uniform(10, 30_000), draw.randint(0, 5))))
        bar = [opened, price, price * 1.5, price / 3, round(price + 0.1, 1), draw.randrange(500), closed]
        plots = {}
        for title in draw.sample(("Conf", "RSI", "é (x)", ""), draw.choice((0, 1, 2, 3, 4))):
            value = draw.choice((0.75, 1, 0, 2, 1.5, draw.uniform(-1, 3))) if draw.random() < 0.7 else a_value(draw)
            plots[title] = {str(opened if draw.random() < 0.9 else opened + 1): value, str(opened - 1): 7}
        rule = {
            "asset": draw.choice((RULE["asset"], {"provider": "dukascopy", "key": "us100"})), "side": draw.choice(("bid", "ask")),
            "bars": draw.choice(({"type": "time", "timeframe": "45S"}, {"type": "range", "ticks": 60}, RULE["bars"])),
            "alerts": [{"title": title, "action": draw.choice(("ignore", "long", "short", "close-position", "message", "message", "message"))}
                       for title in draw.sample(TITLES, draw.randint(1, len(TITLES)))],
            "alert_calls": draw.choice(("ignore", "message", "message")), "confidence_plot": draw.choice((None, None, "Conf", "RSI", "Gone", "it's é")),
        }
        if draw.random() < 0.1:
            rule["alerts"].append({"title": "Up", "action": "short"})  # only the first of a title counts
        sources = ["//@version=6\n" + draw.choice(("", "", "", "// {{plot_0}}", "'{{ plot_0}}'", "'{{plot'")) for _ in range(draw.choice((1, 1, 2, 3)))]
        yield of_a_bar(rule, [an_alert(draw) for _ in range(draw.choice((1, 2, 3)))], bar=bar, plots=plots, now=draw.uniform(closed, closed + 20_000) / 1000,
                       sources=sources, every_alert=draw.random() < 0.2)


# ── the rules of a folder ──

SCRIPTS = {"a" * 12: "//@version=6\nindicator('x')\n", "b" * 12: "//@version=6\nlibrary('B')\n", "c" * 12: "//@version=6\nlibrary('C') // é\n"}


def pin(letter, **more) -> dict:
    return {**more, "id": letter * 12, "version": 1, "sha256": hashlib.sha256(SCRIPTS[letter * 12].encode()).hexdigest()}


def a_rule(draw) -> dict:
    rule = {**RULE, "id": draw.choice("0123") * 12, "name": draw.choice(("Trend", "It's", "é")), "asset": {"provider": "capital", "key": draw.choice(("US100", "DE40"))},
            "side": draw.choice(("bid", "ask")), "bars": draw.choice(({"type": "time", "timeframe": "120S"}, {"timeframe": "10S", "type": "time"}, {"type": "range", "ticks": 60})),
            "script": pin("a"), "libraries": [pin(letter, name=letter.upper()) for letter in draw.choice(("", "", "b", "bc", "cb"))],
            "inputs": [{"id": f"in_{place}", "value": draw.choice((14, 2.0, "close", True))} for place in draw.sample(range(12), draw.randint(0, 3))],
            "alerts": [{"title": "Up", "action": "long"}], "indice": draw.choice(("us100", "us100", "de40")), "mode": draw.choice(("live", "live", "live", "shadow", "off"))}
    if draw.random() < 0.5:
        rule["history_days"] = draw.choice((None, 0, 3))
    if draw.random() > 0.45:
        return rule
    changed = draw.choice(("id", "mode", "indice", "asset", "bars", "inputs", "alerts", "history_days", "side", "alert_calls", "script", "libraries", "libraries", "pin", "pin", "gone"))
    if changed == "gone":
        del rule[draw.choice(("id", "mode", "indice", "asset", "bars", "side", "alert_calls", "script", "libraries"))]
    elif changed == "pin":
        given = draw.choice((rule["script"], *rule["libraries"]))
        if draw.random() < 0.4:
            del given[draw.choice(tuple(given))]
        else:
            given.update(draw.choice(({"sha256": "0" * 64}, {"version": 2}, {"id": "d" * 12}, {"version": 0})))
    elif changed == "libraries":
        rule["libraries"] = draw.choice((None, [None], [{}], ["b"], [pin("b")], [{"name": "B"}]))
    elif changed == "script":
        rule["script"] = draw.choice((None, "a" * 12, {}, [], {**pin("a"), "more": 1}))
    elif changed in GIVEN and draw.random() < 0.8:
        rule[changed] = GIVEN[changed](draw)
    else:
        rule[changed] = draw.choice(("0" * 12 + "\n", "ABCDEFABCDEF", "us 100", "US100", "Live", "x" * 40, *ODD))
        if changed in ("id", "indice") and isinstance(rule[changed], str):
            rule[changed] = rule[changed].removesuffix("\n")  # which Python takes after it, and Go does not
    if rule["inputs"] is None:
        rule["inputs"] = []  # which passes the checks, and stops the engine when it loads the rule
    return rule


@answers(PINE, "programs", count=105)
def programs(draw, count):
    from src.ta_engine.rules import read_rules

    def digest(text):
        return hashlib.sha256(text.encode()).hexdigest()[:8]

    asked = [None, "", "no", "[]", "{}", '{"rules": {}}', '{"rules": null}', '{"rules": []}', '{"rules": [1, null, "x"]}', "\ufeff{}"]
    whole = {**RULE, "name": "Trend", "script": pin("a"), "libraries": [], "inputs": [], "mode": "live"}
    asked.append(json.dumps({"rules": [{key: value for key, value in {**whole, "id": str(place) * 12}.items() if key != left_out} for place, left_out in enumerate(
        ("asset", "side", "bars", "alerts", "alert_calls", "confidence_plot", "indice", "script", "libraries", "mode"))]}))
    asked += [json.dumps({"rules": [a_rule(draw) for _ in range(draw.choice((1, 2, 3)))]}) for _ in range(count - len(asked))]
    for rules in asked:
        with tempfile.TemporaryDirectory() as folder:
            for script, source in SCRIPTS.items():
                path = Path(folder, "scripts", script, "v0001.pine")
                path.parent.mkdir(parents=True)
                path.write_text(source)
            if rules is not None:
                Path(folder, "rules.json").write_text(rules)
            found = read_rules(folder)
            yield {"rules": rules, "scripts": SCRIPTS, "want": json.dumps({
                "rules": [[rule.id, rule.name, rule.mode, rule.epic, rule.ticker().text(), rule.timeframe(), rule.history_days, rule.inputs(),
                           [digest(source) for source in (rule.source, *(library["source"] for library in rule.libraries))], digest("\n".join(rule.run_key))] for rule in found.rules],
                "errors": {rule: why.replace(folder, "<folder>") for rule, why in found.errors.items()}, "contested": sorted(found.contested),
            })}
