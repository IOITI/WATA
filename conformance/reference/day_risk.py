"""What Python says that a day of trades risked on its way (src/admin/day_risk.py)."""

import json
import random

from conformance.reference import answers
from src.admin import day_risk

PACKAGE = "internal/admin/dayrisk"


def a_trade(draw: random.Random) -> dict:
    result = draw.choice([None, 0, 0.0, -0.0, 1, -1, 0.5, -0.5, round(draw.uniform(-3, 3), 2), round(draw.uniform(-30, 30), 4), draw.uniform(-100, 40)])
    trade = {"day": draw.choice(["2026-10-13"] * 4 + ["2026-10-14", "2026-10-15", None, "", 3]), "performance_percent": result,
             "exit": draw.choice([{"filled_at": f"2026-10-13T{draw.randint(8, 12):02d}:{draw.choice([0, 30]):02d}:00Z"}] * 9 + [{}, {"filled_at": None}, None])}
    if draw.random() < 0.9:
        trade["min_performance_percent"] = draw.choice([None, 0, -0.0, result, -5, round(draw.uniform(-40, 1), 4)])
    return trade


@answers(PACKAGE, "days", count=250)
def days(draw: random.Random, count):
    for _ in range(count):
        trades = [a_trade(draw) for _ in range(draw.choice([0, 1, 1, 2, 2, 3, 5, 12]))]
        settings = draw.choice([None, {}, {"max_day_loss": -5.0}, {"max_day_loss": -3}, {"max_day_loss": None}, {"max_day_loss": "x"}, {"other": 1}])
        cap = day_risk.cap_of(settings)
        yield {"trades": json.dumps(trades), "settings": json.dumps(settings),
               "whole": json.dumps(day_risk.by_day(trades, cap)), "short": json.dumps(day_risk.by_day(trades, cap, held_short=True))}
