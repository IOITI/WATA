"""
What ``internal/research`` must answer: the rule check's comparisons and sentences and a day view's figures, asked of
WATA's own Python. Everything is made up: the repository is public.
"""

import json
from zoneinfo import ZoneInfo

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


# ── a day view ──

VIEW = "internal/research/dayview"
DAY_OPEN = 1_761_782_400  # 30 Oct 2025, 00:00 UTC
ZONES = ("Europe/Paris", "America/New_York", "UTC", "Asia/Kolkata", "Australia/Lord_Howe")


def a_walk(draw, count: int, level: float, decimals: int) -> list[float]:
    step = draw.choice((0.0005, 0.002, 0.01))
    out = []
    for _ in range(count):
        level = round(level * (1 + draw.uniform(-step, step)), decimals)
        out.append(level)
    return out


def candles(draw, count: int, length: int, decimals: int, start: int) -> list[list]:
    """Bars [open ms, open, high, low, close, volume, close ms], with a hole now and then."""
    bars, at, level = [], start, draw.choice((1.2345, 25000.0))
    for close in a_walk(draw, count, level, decimals):
        opened = level
        high, low = max(opened, close) * 1.0001, min(opened, close) * 0.9999
        bars.append([at * 1000, opened, round(high, decimals), round(low, decimals), close, 1, (at + length) * 1000])
        level = close
        at += length * draw.choice((1, 1, 1, 1, 3, 40))
    return bars


def a_plot(draw, count: int, level: float) -> list:
    kind = draw.randrange(4)
    if kind == 0:  # a price
        return [None if draw.random() < 0.2 else round(level * draw.uniform(0.99, 1.01), 6) for _ in range(count)]
    if kind == 1:  # an oscillator
        return [draw.choice((None, round(draw.uniform(-100, 100), 9), 0, 1, True, False)) for _ in range(count)]
    if kind == 2:
        return [None] * count
    return [draw.choice(("red", True, 1e-7, 123456789.0, None)) for _ in range(count)]


@answers(VIEW, "rows", count=45)
def rows(draw, count):
    from src.research import day_view as view

    for _ in range(count):
        length = draw.choice((10, 45, 60, 300))
        decimals = draw.choice((None, 0, 1, 2, 5))
        bars = candles(draw, draw.choice((0, 1, 5, 30, 90)), length, 4 if decimals is None else decimals, DAY_OPEN + draw.randrange(0, 80000, 10))
        names = draw.sample(("Fast", "a,b", 'q"uote', "Sure", "été", "line\nbreak", "Zed"), draw.randint(0, 4))
        plots = {name: a_plot(draw, len(bars), bars[0][1] if bars else 1.0) for name in names}
        asked = draw.choice((20, 40, 180))
        opens = [bar[0] for bar in bars]
        bar_seconds = draw.choice((length, None))
        step = view.step_for(opens, asked, bar_seconds)
        gathered = view.gathered(bars, plots, step)
        alerts = {}
        for _ in range(draw.randint(0, 8) if gathered else 0):
            alerts.setdefault(draw.randrange(len(gathered)), []).append(draw.choice(("Long", "Short", "a,b")))
        trades = []
        for number in range(draw.randint(0, 3)):
            moment = lambda: draw.choice((None, "soon", 12)) if draw.random() < 0.2 or not bars else iso(
                draw.choice(bars)[0] / 1000 + draw.choice((-90000, -1, 0, 5.5, 600, 90000)), draw)
            trade = {"id": draw.choice((number, "x", None)), "direction": draw.choice(("long", "short", None)),
                     "performance_percent": draw.choice((None, 1.234, -0.005, 0, 3, True)), "signal_id": draw.choice((None, 7)),
                     "entry": draw.choice((None, {"filled_at": moment(), "asset_price": 1.5})), "max_performance_percent": 2.5}
            if draw.random() < 0.7:
                trade["exit"] = {"filled_at": moment(), "reason": "Stop", "asset_price": None}
            trades.append(trade)
        zone = draw.choice(ZONES)
        by_row, lines = view.trade_marks(trades, gathered)
        seconds = draw.random() < 0.5
        columns, text = view.table(gathered, names, alerts, by_row, ZoneInfo(zone), decimals, seconds)
        low, high = (min(bar[3] for bar in bars), max(bar[2] for bar in bars)) if bars else (1.0, 2.0)
        yield {
            "bars": json.dumps(bars), "plots": json.dumps(plots), "names": names, "asked": asked, "bar_seconds": bar_seconds or 0,
            "step": step or 0, "said": view.step_said(step), "alerts": json.dumps(alerts), "trades": json.dumps(trades), "zone": zone,
            "seconds": seconds, "decimals": decimals, "columns": columns, "text": text, "lines": json.dumps(lines),
            "panes": json.dumps(view.panes(plots, low, high)), "low": repr(float(low)), "high": repr(float(high)),
        }


def iso(at: float, draw) -> str:
    from datetime import datetime, timedelta, timezone

    zone = timezone(timedelta(hours=draw.choice((0, 0, 1, -5))))
    text = datetime.fromtimestamp(at, zone).isoformat()
    return draw.choice((text, text.replace("+00:00", "Z"), text[:19]))


@answers(VIEW, "moves", count=14)
def moves(draw, count):
    from src.research import day_view as view

    for _ in range(count):
        ten_seconds, at = [], DAY_OPEN + 30000
        for close in a_walk(draw, draw.choice((0, 3, 60, 260)), draw.choice((1.2345, 25000.0)), 4):
            ask = draw.choice((close + 0.5, None))
            bid = draw.choice((close,) * 9 + (None,))
            ten_seconds.append([at, bid, bid, bid, bid, ask, ask, ask, ask, 1])
            at += draw.choice((10,) * 40 + (60, 900))
        side = draw.choice(("bid", "ask"))
        series = view.asset_series(ten_seconds, side)
        alerts = []
        for _ in range(draw.randint(0, 7) if ten_seconds else 2):
            moment = (draw.choice(ten_seconds)[0] if ten_seconds else DAY_OPEN) + draw.choice((-100, 0, 10, 10.5, 200))
            action = draw.choice(("long", "short", "close-position", None))
            alerts.append({"title": draw.choice(("A", "B")), "action": action, "at": moment, "moves": view.moved(series, moment, action)})
        yield {"rows": json.dumps(ten_seconds), "side": side, "alerts": json.dumps(alerts), "by_title": json.dumps(view.alert_moves(series, alerts))}


@answers(VIEW, "day", count=45)
def day(draw, count):
    from src.research import day_view as view

    for _ in range(count):
        step = draw.choice((10, 600))
        times = [DAY_OPEN + step * i for i in range(draw.choice((0, 1, 2, 50, 140)))]
        decimals = draw.choice((None, 1, 4))
        closes = a_walk(draw, len(times), 25000.0, 1)
        if draw.random() < 0.2:  # long swings, so that the threshold is raised
            closes = [25000.0 + (600.0 if i % 2 else 0.0) * draw.choice((1, 1, 4, 30)) for i in range(len(times))]
        series = view.AssetSeries()
        series.ts.extend(times)
        series.close.extend(closes)
        zone = draw.choice(ZONES)
        span = lambda: DAY_OPEN + draw.randrange(-600, step * 150, 10)
        begin, end = DAY_OPEN - 10, DAY_OPEN + step * 141
        if draw.random() < 0.4:
            begin, end = sorted((span(), span()))
        opening = span() + draw.choice((0, 0.5))
        yield {
            "times": times, "closes": [value.hex() for value in closes], "begin": begin, "end": end, "open": float(opening).hex(),
            "zone": zone, "decimals": decimals,
            "prices": json.dumps(view.day_prices(series, begin, end, ZoneInfo(zone), decimals)),
            "levels": json.dumps(view.levels(series, begin, end, opening, ZoneInfo(zone), decimals)),
            "swings": json.dumps(view.swings(series, begin, end, ZoneInfo(zone), decimals)),
        }


@answers(VIEW, "moment", count=90)
def moment(draw, count):
    from src.research.day_view import clock_text, epoch

    for _ in range(count):
        at = draw.randint(1_700_000_000, 1_900_000_000) + draw.choice((0, 0.0000005, 0.9999996, 0.5))
        text = draw.choice((iso(at, draw), "2025-10-30", "20251030T1200", "2025-10-30 14:00:00.123456", "never", "", "2025-13-01"))
        zone, seconds = draw.choice(ZONES), draw.random() < 0.5
        yield {"text": text, "epoch": epoch(text), "millis": float(at * 1000).hex(), "zone": zone, "seconds": seconds,
               "clock": clock_text(at * 1000, ZoneInfo(zone), seconds)}


@answers(VIEW, "fit", count=30)
def fit(draw, count):
    from src.research.day_view import FITTING, fitted

    for _ in range(count):
        fits_at, limit = draw.choice((0, 1, 2, 3, 4, 9, 15, 16, 99)), 1000
        built = []

        def build(listed, plots, coarser, swings):
            built.append([-1 if part is None else part for part in (listed, plots, coarser, swings)])
            said = [name for name, done in zip(FITTING, (listed is not None, plots is not None, coarser > 0, swings is not None)) if done]
            return {"at": len(built) - 1, "cut": said or None}

        answer = fitted(build, limit, lambda found: limit if found["at"] >= fits_at else limit + 1)
        yield {"fits_at": fits_at, "built": built, "answer": json.dumps(answer)}


# ── a backtest's request as the research method handles it ──


REQUESTS = "internal/research/requests"


@answers(REQUESTS, "trials", count=40)
def trials(draw, count):
    from src.research.requests import trials_of

    for _ in range(count):
        axes = [{"name": f"in_{i}", "values": draw.sample(range(20), draw.randint(0, 5))} for i in range(draw.randint(0, 3))]
        body = {"name": "x", "sweep": draw.choice((None, {}, {"axes": axes}, {"axes": []}, {"other": 1}))}
        if draw.random() < 0.2:
            del body["sweep"]
        yield {"body": said(body), "want": trials_of(body)}


def run_of(draw) -> dict:
    kind = draw.choice(("pine", "ta_signals", "journal"))
    request: dict = {key: value for key, value in (("name", "Run é"), ("tags", ["a"]), ("from", "2026-10-13"), ("to", "2026-10-14"),
                                                   ("indice", "us100")) if draw.random() < 0.7}
    if draw.random() < 0.7:
        request["changes"] = draw.choice(({}, None, {"stoploss_percent": -5, "capital": 1000.5}))
    source: dict = {"kind": kind}
    if kind == "pine":
        rule = {"script": {"id": "abc123abc123", "version": draw.randint(1, 9), "sha256": "x"}, "id": "r", "name": "n"}
        for key, value in (("asset", {"provider": "capital", "key": "US100"}), ("side", "bid"), ("bars", {"type": "time", "timeframe": "1"}),
                           ("inputs", [{"id": "in_0", "value": draw.choice((9, 1.5, "a", True))}]), ("alerts", []),
                           ("alert_calls", "ignore"), ("confidence_plot", None)):
            if draw.random() < 0.7:
                rule[key] = value
        source["rule"] = rule
    else:
        if kind == "ta_signals" and draw.random() < 0.8:
            source["rule"] = draw.choice(("f13986be5e9b", None, {"id": "x"}))
        request["chart"] = {"asset": "capital/US100", "side": "bid"}
    request["source"] = source
    run = {"request": request}
    if draw.random() < 0.8:
        run["settings"] = draw.choice(({"settings": {"capital": 1000, "stoploss_percent": -7.5, "on": True, "none": None}}, {}, None))
    return run


@answers(REQUESTS, "body", count=60)
def body(draw, count):
    from src.research.requests import body_of, value_of

    for _ in range(count):
        run = run_of(draw)
        parameter = draw.choice(("in_0", "in_1", "capital", "stoploss_percent", "on", "none", "nothing"))
        if isinstance(run["request"]["source"].get("rule"), str):
            parameter = "capital"  # a rule named by its id alone has no inputs to read
        try:
            value, refused = said(value_of(run, parameter)), ""
        except ValueError as error:
            value, refused = "", str(error)
        yield {"run": said(run), "parameter": parameter, "want": said(body_of(run)), "value": value, "refused": refused}


@answers(REQUESTS, "neighbours", count=200)
def neighbours(draw, count):
    from src.research.requests import neighbour_values

    numbers = (0, 1, 2, 3, -7, 5, 15, 25, 100, 1000, 0.0, 0.5, 1.5, 2.5, -7.5, 0.05, 1e-07, 12.345678, 2.675, True, False, None, "a", [1])
    for _ in range(count):
        value = draw.choice((*numbers, draw.randint(-200, 200), round(draw.uniform(-50, 50), draw.randint(0, 8))))
        given = {"step": draw.choice((None, None, 1, 2, 3, 0.5, 2.0, 0.0001, 0)), "count": draw.choice((0, 1, 2, 3, 5)),
                 "least": draw.choice((None, None, 0, 1, -5.5, 100)), "most": draw.choice((None, None, 0, 10, 20.5, 1000))}
        try:
            want, refused = said(neighbour_values(value, **given)), ""
        except ValueError as error:
            want, refused = "", str(error)
        yield {"value": said(value), "given": said(given), "want": want, "refused": refused}
