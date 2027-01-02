"""
A made-up strategy whose sessions somebody noted, for Research › Recurring failures (FAKE_NOTES=1): a run of the EMA cross over
the sessions of the index made up, which its stop costs most of its losing ones; notes on two losing sessions in three, by
Claude, by the AI agent and by the operator; a second version of the script on the way, after which it goes on; and an
experiment that did not hold. Every figure here is drawn.
"""

import json
import os
import random
from datetime import datetime, timedelta

import fake_capital
from conformance.admin import runs

RUN, NEWER = "20261201-080000-fa11ed", "20261202-080000-fa11ee"
TEXTS = {
    "stop_tight": "Two longs stopped within a point of the low, then a straight rise to the close without a position.",
    "whipsaw": "Long, short, long inside forty points: each entry at the far side of the range.",
    "late_entry": "The cross came after two thirds of the move; what was left did not pay the spread.",
    "release": "Both losses in the quarter hour around the release.",
    "worked": "One trend, one entry, held to the target.",
}


def _sessions(now: datetime) -> list:
    first = (now - timedelta(days=fake_capital.HISTORY_DAYS)).date()
    days = [first + timedelta(days=one) for one in range((now.date() - first).days)]
    return [day for day in days if day.weekday() < 5 and (day.month, day.day) not in ((11, 26), (12, 25), (1, 1))]


def results(now: datetime) -> dict:
    """What it made of each session: a win one time in three, else its stops."""
    draw = random.Random(16)
    return {day: [round(draw.uniform(1.5, 4.5), 2)] if draw.random() < 0.36 else [] if draw.random() < 0.06
            else [round(draw.uniform(-2.6, -0.6), 2) for _ in range(draw.choice((1, 2, 3)))] for day in _sessions(now)}


def _note(number: int, day, causes: list[str], by: str, about: str, run: str = RUN, **more) -> dict:
    return {"id": f"n{number:08x}", "at": f"{day}T21:{10 + number % 40}:00Z", "by": by, "day": str(day), "window": "day", "causes": causes, "text": TEXTS.get(causes[0], ""),
            "runs": [run], "experiment": None, "task": None, "about": about, **more}


def notes(made: dict, about: str, saved) -> list[dict]:
    draw, kept = random.Random(4), []
    for place, (day, results_of) in enumerate(made.items()):
        if not results_of or place % 3 == 2:
            continue
        causes = ["worked"] if sum(results_of) > 0 else ["stop_tight"] if draw.random() < 0.5 else draw.choice((["whipsaw"], ["late_entry", "whipsaw"], ["release"]))
        kept.append(_note(len(kept) + 1, day, causes, draw.choice(("claude:mac", "claude:mac", "agent:20261201-210000-abcdef", "operator")), about, RUN if day <= saved else NEWER))
    first = kept[0]
    kept.append({**_note(len(kept) + 1, first["day"], ["late_entry"], "operator", about, answers=first["id"]), "text": "Not the stop: it entered after the move."})
    # As those written before a note said whose day it was: read, and counted for nobody.
    old = {**_note(len(kept) + 1, first["day"], ["spread"], "claude:mac", about), "text": "Two setups on one day.", "runs": [RUN, "20261130-080000-0ther1"]}
    kept.append({name: value for name, value in old.items() if name != "about"})
    return kept


def keep(backtests: str, scripts, now: datetime) -> None:
    script = next(one for one in scripts.scripts() if one["name"] == "EMA cross")
    about, made = f"script:{script['id']}", results(now)
    days = list(made)
    # A second version of the script, two thirds of the way.
    scripts.save(script["id"], 1, scripts.source(script["id"], 1) + "\n// a stop under the last swing\n")
    path = os.path.join(scripts.root, "scripts", script["id"], "script.json")
    with open(path, encoding="utf-8") as file:
        meta = json.load(file)
    meta["created_at"] = meta["versions"][0]["saved_at"] = f"{days[0] - timedelta(days=9)}T09:00:00Z"
    meta["versions"][1]["saved_at"] = f"{days[len(days) * 2 // 3]}T07:30:00Z"
    with open(path, "w", encoding="utf-8") as file:
        json.dump(meta, file)

    saved = days[len(days) * 2 // 3]
    for run, version, of in ((RUN, 1, [day for day in days if day <= saved]), (NEWER, 2, [day for day in days if day > saved])):
        runs.keep(backtests, run, runs.traded({day: made[day] for day in of}, f"EMA cross, 1 minute, version {version}", script=(script["id"], script["name"], version)))
    folder = os.path.join(backtests, "market_days")
    os.makedirs(folder, exist_ok=True)
    with open(os.path.join(folder, "notes.jsonl"), "w", encoding="utf-8") as file:
        file.writelines(json.dumps(note) + "\n" for note in notes(made, about, saved))
    os.makedirs(os.path.join(backtests, "_research"), exist_ok=True)
    opened, ended = f"{days[len(days) // 2]}T18:00:00Z", f"{days[len(days) * 2 // 3]}T18:00:00Z"
    with open(os.path.join(backtests, "_research", "experiments.jsonl"), "w", encoding="utf-8") as file:
        file.writelines(json.dumps(event) + "\n" for event in (
            {"event": "opened", "experiment": "fa11ed", "at": opened, "title": "A stop under the last swing", "hypothesis": "It loses less on the sessions its stop cost.",
             "family": "ema-cross-stop", "plan": "", "made_by": "operator", "cause": "stop_tight", "about": about, "motivated_by": [str(day) for day in days[:3]]},
            {"event": "concluded", "experiment": "fa11ed", "at": ended, "verdict": "rejected", "notes": "It moved the losses, it did not make fewer."}))
