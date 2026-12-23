"""What Python says of what each session's trades made, and of how configurations compare over sessions."""
import json
import random
from datetime import datetime, timedelta, timezone

from conformance.reference import answers
from conformance.reference.marketdays import said
from src.admin import day_risk
from src.admin import market_day_results as results

PACKAGE = "internal/admin/dayresults"
START = datetime(2026, 10, 12, 6, tzinfo=timezone.utc)


def a_text(draw, moment: datetime):
    return draw.choice([moment.isoformat(), moment.strftime("%Y-%m-%dT%H:%M:%SZ"), moment.replace(tzinfo=None).isoformat(),
                        moment.isoformat(sep=" ", timespec="milliseconds")])


def a_percent(draw):
    return draw.choice([0.0, 0.5, -0.5, 1.0, round(draw.uniform(-20, 20), 4), round(draw.uniform(-2, 2), 2), 3])


def a_trade(draw, number, day: int):
    bought = START + timedelta(days=day, minutes=draw.randint(-120, 700))
    trade = {"id": f"t{number}", "performance_percent": draw.choice([None] + [a_percent(draw)] * 14),
             "min_performance_percent": draw.choice([None, 0, -1.5, round(draw.uniform(-30, 0), 4)]),
             "profit_loss": draw.choice([None, 0, 1.005, round(draw.uniform(-50, 50), 4)]),
             "entry": {"filled_at": draw.choice([a_text(draw, bought)] * 30 + [None, "x"])},
             "exit": draw.choice([{"filled_at": a_text(draw, bought + timedelta(minutes=draw.choice([1, 5, 5, 300])))}] * 6 + [{}, {"filled_at": None}, None])}
    if draw.random() < 0.2:
        trade["flags"] = draw.choice([["carried"], ["unpriced"], [], None])
    return trade


@answers(PACKAGE, "sessions", count=60)
def sessions(draw: random.Random, count):
    for _ in range(count):
        length = draw.choice([1, 2, 4])
        days = [{"day": (START + timedelta(days=n)).date().isoformat(), "status": draw.choice(["tested"] * 5 + ["no_data", None]),
                 "partial": draw.choice([False, True, None])} for n in range(length) if draw.random() < 0.95]
        spans = {}
        for n in range(length):
            day = (START + timedelta(days=n)).date().isoformat()
            windows = {}
            for name, first, last in (("day", 0, 600), ("us", draw.choice([300, 450]), 600), ("late", 900, 960)):
                if draw.random() < 0.85:
                    windows[name] = [(START + timedelta(days=n, minutes=m)).timestamp() for m in (first, last)]
            spans[day] = {"run_day": day, "windows": windows}
        trades = [a_trade(draw, i, draw.randrange(length)) for i in range(draw.choice([0, 1, 3, 8, 20]))]
        after = draw.choice([[], [30, 60]])
        settings = draw.choice([None, {}, {"max_day_loss": -5.0}, {"max_day_loss": -3}, {"max_day_loss": None}, {"other": 1}])
        cap = day_risk.cap_of(settings)
        answer = results.session_results(days, trades, spans, after=tuple(after), cap=cap)
        yield {"days": json.dumps(days), "trades": json.dumps(trades),
               "sessions": json.dumps([[s, d["run_day"], [[n, *b] for n, b in d["windows"].items()]] for s, d in spans.items()]),
               "after": json.dumps(after), "settings": json.dumps(settings), "answer": said(answer)}


def a_result(draw):
    found = {"percent": draw.choice([0.0, 1.0, 1.04, 1.05, 1.1, -2.0, round(draw.uniform(-9, 9), 2)])}
    if draw.random() < 0.8:
        found.update(lowest=draw.choice([0.0, round(-draw.random() * 9, 2), None]), drawdown=round(-draw.random() * 9, 2))
    if draw.random() < 0.5:
        found.update(to_cap=round(draw.uniform(-2, 6), 2), one_trade=draw.random() < 0.3)
    return found


@answers(PACKAGE, "rankings", count=150)
def rankings(draw: random.Random, count):
    for _ in range(count):
        entries = [{"configuration": f"c{i}", "name": draw.choice(["a", "b", "B", None, "", f"n{i}"]), **a_result(draw)}
                   for i in range(draw.choice([0, 1, 2, 3, 6]))]
        yield {"entries": json.dumps(entries), "ranking": said(results.ranking(entries)), "best": said(results.best_of(entries))}


def day_names(draw, length):
    return sorted({(START + timedelta(days=draw.randint(0, 60))).date().isoformat() for _ in range(length)})


@answers(PACKAGE, "matrices", count=8)
def matrices(draw: random.Random, count):
    for _ in range(count):
        days = day_names(draw, draw.choice([4, 12, 30]))
        columns = draw.choice([["a", "b"], ["a", "b", "c"], ["quiet", "normal", "expansion"]])
        lean = draw.choice(columns)
        labels = {day: draw.choice(columns + [None, "other"] if draw.random() < 0.2 else columns) for day in days}
        rows = []
        for i in range(draw.choice([1, 2, 3])):
            held = {day: draw.choice([0.0, round(draw.uniform(-3, 3) + (4 if labels[day] == lean and i == 0 else 0), 2)])
                    for day in draw.sample(days, draw.randint(0, len(days)))}
            rows.append({"configuration": f"c{i}", "name": draw.choice(["one", None]), "results": held})
        minimum, seed = draw.choice([2, 3, 5]), draw.choice(["market-days", "capital/US100:day:shape", "é:x"])
        answer = results.matrix(rows, labels, columns, minimum=minimum, seed=seed)
        yield {"rows": json.dumps(rows), "labels": json.dumps(labels), "columns": json.dumps(columns),
               "minimum": minimum, "seed": seed, "answer": said(answer)}


@answers(PACKAGE, "tables", count=60)
def tables(draw: random.Random, count):
    for _ in range(count):
        days = day_names(draw, draw.choice([0, 1, 2, 7, 15, 30]))
        rows = []
        for i in range(draw.choice([0, 1, 2, 3, 5])):
            chosen = draw.sample(days, draw.choice([len(days), len(days), len(days) // 2, 0]))
            level = draw.choice([0, 1, 1, 3])
            rows.append({"configuration": f"c{i}", "name": draw.choice(["x", "y", None, f"n{i}"]), "run": f"r{i}",
                         "other_runs": draw.choice([None, [], ["r9"]]), "stale": draw.choice([None, True, False]),
                         "modelled": draw.choice([None, True]), "chart": draw.choice([None, "capital/US100"]),
                         "experiment": draw.choice([None, "ab12"]),
                         "results": {day: {**a_result(draw), "percent": float(level + draw.choice([0, 0, 1, -1]))} for day in sorted(chosen)}})
        given = draw.sample(days, len(days)) + days[:2]
        minimum = draw.choice([2, 3, 5])
        yield {"rows": json.dumps(rows), "days": json.dumps(given), "minimum": minimum,
               "answer": said(results.kind_table(rows, given, minimum=minimum))}
