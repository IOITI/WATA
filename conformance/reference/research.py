"""
What ``internal/research`` must answer: the rule check's comparisons and sentences and a day view's figures, asked of
WATA's own Python. Everything is made up: the repository is public.
"""

import json

from conformance.reference import answers

RULES = "internal/research/rulecheck"

TITLES = ("Long", "Short", "Exit", "Enter Long", "été", "a'b", 'say "go"', "L" * 3, "Out")
CALLS = ("alertcondition_0", "alertcondition_1", "alert_2")
OPEN = 1_761_832_800_000  # 30 Oct 2025, 14:00 UTC


def said(value) -> str:
    return json.dumps(value, ensure_ascii=False)


# ── the rule check ──


@answers(RULES, "plan", count=90)
def plan(draw, count):
    from src.research.rule_check import plan_checkpoints

    for _ in range(count):
        opens = [OPEN + 60_000 * i for i in range(draw.choice((0, 1, 2, 3, 8, 40, 90)))]
        alerted = draw.sample(opens, draw.randint(0, min(len(opens), 30))) if opens else []
        live = draw.sample(opens, draw.randint(0, min(len(opens), 30))) if opens else []
        most = draw.choice((-1, 0, 1, 2, 3, 4, 7, 20, 40, 100))
        yield {"opens": opens, "alerted": alerted, "live": live, "most": most,
               "want": plan_checkpoints([[moment] for moment in opens], set(alerted), most, set(live))}


def alerts_of(draw, opens: list[int]) -> list[list]:
    """Alerts of a run, as [bar open, bar close, id, title, type, message, confidence]."""
    found = []
    for _ in range(draw.randint(0, 12)):
        opened = draw.choice(opens)
        title = draw.choice((*TITLES, None, ""))
        found.append([opened, opened + 60_000, draw.choice((*CALLS, "", None)), title, draw.choice(("alertcondition", "alert", None)),
                      draw.choice(("up", "down", "", "à 1.5", None)), draw.choice((None, 1.0, 0.5, 1 / 3, 2.0))])
    return found


def pairs(rows: list[list]) -> list[tuple]:
    out = []
    for opened, closed, call, title, kind, message, confidence in rows:
        bar = [opened, 0, 0, 0, 0, 0, closed]
        out.append((bar, {"id": call, "title": title, "type": kind, "message": message, "confidence": confidence}))
    return out


@answers(RULES, "compare", count=80)
def compare(draw, count):
    from src.research.rule_check import compare_at, said_difference

    for _ in range(count):
        opens = [OPEN + 60_000 * i for i in range(draw.randint(1, 4))]
        day = alerts_of(draw, opens)
        prefix = [list(row) for row in day if draw.random() < 0.7] + alerts_of(draw, opens)[:draw.choice((0, 0, 1, 3))]
        end = draw.choice(opens) + 60_000
        found = compare_at({"alerts": pairs(day)}, {"alerts": pairs(prefix)}, end)
        texts = {name: [str(entry) for entry in entries] for name, entries in found.items()}
        words = [said_difference(entry, "live") for entry in found["live_only"]] + [
            said_difference(entry, "backtest") for entry in found["backtest_only"]]
        yield {"day": said(day), "prefix": said(prefix), "end": end, "want": texts, "words": words}


@answers(RULES, "stats", count=30)
def stats(draw, count):
    from src.research.rule_check import alert_stats, same_bar

    for _ in range(count):
        days = []
        for _ in range(draw.randint(0, 3)):
            opens = [OPEN + 60_000 * i for i in range(draw.choice((0, 1, 3, 12)))]
            alerts = []
            for _ in range(draw.randint(0, 9) if opens else 0):
                alerts += alerts_of(draw, opens)[:2]
            # One whose bar is not among the day's.
            if draw.random() < 0.1:
                alerts.append([OPEN - 60_000, OPEN, "alert_2", "Before", "alert", "x", None])
            days.append([opens, alerts])
        built = [{"bars": [[moment] for moment in opens], "alerts": pairs(alerts)} for opens, alerts in days]
        yield {"days": said(days), "stats": json.dumps(alert_stats(built)), "same": json.dumps(same_bar(built))}


def a_static(draw) -> dict:
    from src.research.rule_check import SEEN_BY_THE_TEST

    findings = []
    for _ in range(draw.choice((0, 0, 1, 2, 5))):
        name = draw.choice((*sorted(SEEN_BY_THE_TEST), "no-alerts", "alert-messages", "strategy", "version", "clock", "volume"))
        findings.append({"id": name, "area": "repaint", "level": draw.choice(("blocks", "repaints", "risk", "risk", "change", "note")),
                         "message": "m", "fix": None, "places": [{"line": 3}], "count": 1, "excerpt": None, "through": None})
    check = {"findings": findings}
    if draw.random() < 0.8:
        check["alerts"] = [{"title": draw.choice((*TITLES, "", None))} for _ in range(draw.randint(0, 4))]
    if draw.random() < 0.6:
        check["wholeBecause"] = draw.choice((None, "it reads barstate.islast", ""))
    return {"check": check}


def a_tested(draw) -> dict:
    some = lambda make, most=3: [make() for _ in range(draw.choice((0, 0, 1, 2, most, 5)))]
    many = lambda: draw.choice((0, 1, 2, 4, 5, 9, 10, 1234))
    bars = lambda: draw.choice((0, 1, 90, 1440, 23160))
    checkpoint = lambda: {"bar_time": "2025-10-30T14:00:00Z", "said": draw.choice(("“Long” only live", "x; y"))}
    run = draw.choice((0, 1, 4, 40, 1200))
    tested = {
        "format": 1, "settings": {"rule": None, "asset": "capital/US100", "history_days": draw.choice((0, 2))},
        "days": some(lambda: {"from": "2025-10-29T21:15:00Z", "to": "2025-10-30T21:15:00Z", "bars": bars(), "alerts": many(),
                              "milliseconds": draw.choice((None, 0, 35, 1999, 2000, 2001, 8000, 8001, 123456))}),
        "alerts": some(lambda: {"title": draw.choice(TITLES), "count": (count := many()), "repeats": draw.choice((0, count // 2, count)),
                                "longest": many(), "share": draw.choice((None, 0.0, 0.1234))}),
        "same_bar": some(lambda: {"titles": [draw.choice(TITLES), draw.choice(TITLES)], "bars": many()}),
        "candidates": some(lambda: {"title": draw.choice(TITLES), "marked": many()}),
        "checkpoints": {
            "planned": run, "run": run, "skipped": draw.choice((0, 1)), "stopped": draw.random() < 0.2,
            "with_alerts": draw.choice((0, 0, 1, run)), "probed": many(),
            "at_the_bar": some(checkpoint), "earlier": some(lambda: {"bar_time": "2025-10-30T14:00:00Z", "count": many() or 1, "said": "Ended"}),
            "plots_differ": some(lambda: draw.choice(TITLES)), "live_titles": some(lambda: draw.choice(TITLES)),
        },
        "history": draw.choice((None, {"history_days": draw.choice((1, 2, 3)), "compared": many(), "differing": draw.choice((0, 1, 2000))})),
        "na_plots": some(lambda: draw.choice(TITLES)),
        "runtime_warnings": some(lambda: {"message": draw.choice(("slow loop", "é", 12, 1.5))}),
        "failure": None,
    }
    if draw.random() < 0.1:
        tested["failure"] = {"message": draw.choice(("Undeclared identifier", None)), "file": draw.choice((None, "script", "lib")),
                             "line": draw.choice((None, 0, 12))}
    if draw.random() < 0.9:
        tested["spoken"] = draw.choice(("29 and 30 Oct", "30 Oct", ""))
        if not tested["spoken"]:
            del tested["spoken"]
    if draw.random() < 0.3:  # alerts compared, and found the same
        tested["checkpoints"].update(at_the_bar=[], earlier=[], with_alerts=3, run=run or 3)
        tested["failure"] = None
        tested["days"] = tested["days"] or [{"from": "a", "to": "b", "bars": 90, "alerts": 1, "milliseconds": 9000}]
    tested["seconds"] = round(draw.uniform(0, 90), 1)
    return tested


@answers(RULES, "findings", count=65)
def findings(draw, count):
    from src.research.rule_check import combined

    for _ in range(count):
        static = a_static(draw)
        tested = None if draw.random() < 0.1 else a_tested(draw)
        yield {"static": said(static), "tested": None if tested is None else said(tested),
               "want": json.dumps(combined(static, tested))}


@answers(RULES, "digest", count=30)
def digest(draw, count):
    from src.research.rule_check import digest_of

    for _ in range(count):
        libraries = [{"id": "x", "name": draw.choice(("Tools", "Tools", "é", "", "B")), "version": draw.choice((0, 1, 2, 10)),
                      "source": draw.choice(("", "a", "b", "//@version=6\n// é \U0001F600"))} for _ in range(draw.randint(0, 4))]
        source = draw.choice(("plot(close)", "", 'indicator("é")\n\t\x01'))
        yield {"source": source, "libraries": libraries, "want": digest_of(source, libraries)}


@answers(RULES, "marked", count=60)
def marked_bars(draw, count):
    from src.research.rule_check import marked

    for _ in range(count):
        values = [draw.choice((None, True, False, 0, 1.5, -2, "x", float("nan"))) for _ in range(draw.randint(0, 6))]
        yield {"values": json.dumps(values), "want": marked(values)}


@answers(RULES, "days", count=60)
def days(draw, count):
    from src.research.rule_check import moment_text, spoken_days

    for _ in range(count):
        start = draw.randint(1_700_000_000, 1_900_000_000)
        ends = [start + 86400 * i * draw.choice((1, 1, 3, 40, 366)) for i in range(draw.randint(0, 4))]
        moment = draw.randint(0, 2_000_000_000_000)
        yield {"ends": ends, "spoken": spoken_days(ends), "moment": moment, "text": moment_text(moment)}
