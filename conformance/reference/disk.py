"""How the server's disk is judged by its newest sample, and what is said of it each morning."""

import json
from datetime import datetime, timedelta, timezone

from conformance.reference import answers

NOW = datetime(2026, 11, 20, 8, 0, tzinfo=timezone.utc)
GB = 1_000_000_000
# How old a sample is: three hours are still no delay, a microsecond more is.
AGES = (timedelta(minutes=2), timedelta(minutes=59, seconds=31, microseconds=250_000), timedelta(hours=3), timedelta(hours=3, microseconds=1),
        timedelta(hours=26, minutes=30), timedelta(days=9), timedelta(minutes=-4))
NO_MOMENTS = (None, "", "yesterday", 12, "2026-13-01T00:00:00+00:00")


def _levels(draw) -> dict:
    """The reporting section: some of the alarms' levels, whole or not, and what is none."""
    given = {
        "disk_warning_free_percent": (15, 20, 30.0, 12.5, 50, 4, None, "15", True),
        "disk_critical_free_percent": (5, 5.0, 2.5, 10, 20, 1, None, False),
        "disk_warning_days_left": (14, 0, 1, 30, 7.9, 365, None),
    }
    return {key: draw.choice(values) for key, values in given.items() if draw.random() < 0.4}


def _available(draw, total: int, reporting: dict) -> int | float:
    """The free space: anywhere, or at an alarm's level and a byte beside it."""
    if draw.random() < 0.4:
        return draw.randint(0, total)
    percent = reporting.get(draw.choice(("disk_warning_free_percent", "disk_critical_free_percent")))
    level = percent if type(percent) in (int, float) else draw.choice((15, 5))
    return max(0, int(total * level / 100) + draw.choice((-1, 0, 1, 1, -GB, GB, 5 * GB)))


def _pace(draw, total: int, available: float, reporting: dict):
    """How fast the free space moves in a day: not known, growing, or falling, some at the edge of the days that warn."""
    chance = draw.random()
    if chance < 0.3:
        return draw.choice((None, 0, 0.0, 35_000_000.5, 12))
    critical, days = reporting.get("disk_critical_free_percent"), reporting.get("disk_warning_days_left")
    left = available - total * (critical if type(critical) in (int, float) else 5) / 100
    days = draw.choice((int(days) if type(days) in (int, float) and days else 14, 14, 13.9999, 14.0001, 0.4, 2.5, 90, 800))
    return -left / days if left > 0 else -draw.uniform(1, GB)


@answers("internal/disk", "judged", count=200)
def judged(draw, count):
    from src.disk.levels import Thresholds, judge, morning_line

    for asked in range(count):
        reporting = _levels(draw)
        config = draw.choice(({"reporting": reporting},) * 9 + ({}, None, {"reporting": None}))
        total = draw.choice((96 * GB, 103_079_215_104, 20 * GB, 1_953_514_584))
        available = _available(draw, total, reporting)
        ours = {"mount": "/", "total": total, "available": available, "wata": True}
        other = {"mount": "/srv", "total": 7 * GB, "available": GB, "wata": False}
        at = (NOW - draw.choice(AGES + AGES[:1] * 6)).isoformat()  # most samples are fresh
        latest = {
            "v": 1, "at": draw.choice((at, at.replace("+00:00", "Z"))),
            "filesystems": draw.choice(([ours], [ours, other], [other, ours], [{**ours, "wata": False}, other], [{**ours, "total": float(total)}])),
            "trend": {"available_per_day": _pace(draw, total, available, reporting), "days": 14},
        }
        if asked % 13 == 0:
            latest.update(draw.choice((
                {"at": draw.choice(NO_MOMENTS)}, {"filesystems": []}, {"filesystems": None}, {"filesystems": [{**ours, "total": 0}]}, {"trend": None}, {"trend": {}},
                {"filesystems": [{"mount": "/", "total": total}]}, {"filesystems": [{**ours, "available": None}]})))
        if asked % 40 == 1:
            latest = draw.choice((None, {}))
        if asked == 0:  # at the critical level to the byte, which is not under it, and no day of warning asked
            config = {"reporting": {"disk_warning_free_percent": 5, "disk_critical_free_percent": 5, "disk_warning_days_left": 0}}
            latest = {"at": NOW.isoformat(), "filesystems": [{"total": 100 * GB, "available": 5 * GB}]}
        said = judge(latest, Thresholds.from_config(config), NOW)
        levels = said.pop("thresholds", {})
        yield {
            "latest": json.dumps(latest), "config": json.dumps(config), "now": NOW.isoformat(), "level": said.pop("level"), "reason": said.pop("reason"),
            "morning": morning_line(latest, config, NOW), "levels": json.dumps(list(levels.values())), "figures": json.dumps(said),
        }
