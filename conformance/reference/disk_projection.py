"""What each kind of data takes of the server's disk, at what pace, and where that leads."""

import json
import math
from datetime import date, datetime, timedelta, timezone
from fractions import Fraction

from conformance.reference import answers

GB = 1_000_000_000
TABLES = ("price_bar_10s", "price_recorder_coverage", "price_volume", "price_instrument", "capital_bar_10s", "capital_coverage",
          "capital_minute", "capital_instrument", "capital_feed_state", "ta_engine_tick", "ta_rule_run", "turbo_data_position",
          "signal_journal", "order_request")
FOLDERS = ("", "var/lib/price_history/capital", "var/lib/price_history/dukascopy", "var/lib/price_history/research", "var/lib/price_export",
           "var/lib/backtests", "var/lib/backtests/runs", "var/lib/backtests/_signal_cache", "var/lib/backups", "var/log",
           "var/lib/admin", "var/lib/postgresql", "release", "var/log/wata-trader", "var/log/wata-admin", "var/log/other", "var/lib/rabbitmq")
MOMENTS = ("2026-11-20T08:00:00+00:00", "2026-12-01T23:00:00+00:00", "2027-02-28T12:00:00Z", "2027-03-02T00:00:00+00:00",
           "2026-01-03T06:00:00+00:00", "2028-02-29T06:00:00+00:00")


def _size(draw, most=10 * GB):
    return draw.choice((0, draw.randint(1, 4096), draw.randint(1, most), draw.randint(1, most), draw.randint(1, 50_000_000)))


def _month(day: date, back: int) -> str:
    index = day.year * 12 + day.month - 1 - back
    return f"_y{index // 12:04d}m{index % 12 + 1:02d}"


def _sample(draw, at: datetime, scale: float, base: dict) -> dict:
    """One sample of a server whose sizes are ``base`` times ``scale``, with what was not measured left out."""
    def grown(value):
        return max(0, int(value * scale * draw.uniform(0.995, 1.005)))

    sample = {"v": 1, "at": at.isoformat()}
    total, used = base["total"], grown(base["used"])
    ours = {"mount": "/", "total": total, "used": used, "available": max(0, total - used - base["reserved"]), "wata": True}
    sample["filesystems"] = base["filesystems"](ours)
    if base["folders"] is not None:
        sample["folders"] = {path: grown(size) for path, size in base["folders"].items()}
    if base["releases"] is not None:
        sample["releases"] = {version: grown(size) for version, size in base["releases"].items()}
    if base["host"] is not None:
        sample["host_folders"] = {path: grown(size) for path, size in base["host"].items()}
    if base["docker"] is not None:
        sample["docker"] = {key: grown(value) if isinstance(value, int) else value for key, value in base["docker"].items()}
    if base["tables"] is not None:
        sample["tables"] = {name: grown(size) for name, size in base["tables"].items()}
    return sample


def _server(draw, today: date) -> dict:
    total = draw.choice((96 * GB, 103_079_215_104, 20 * GB))
    used = draw.randint(total // 20, total)
    share = used / 12
    return {
        "total": total, "used": used, "reserved": draw.choice((0, 0, GB, total // 20)),
        "filesystems": draw.choice((
            lambda ours: [ours], lambda ours: [ours], lambda ours: [ours], lambda ours: [ours, {"mount": "/srv", "total": GB, "used": 1, "available": 1}],
            lambda ours: [], lambda ours: [{**ours, "wata": False}])),
        "folders": None if draw.random() < 0.06 else {} if draw.random() < 0.06 else _whole(
            draw, {path: _size(draw, int(share)) for path in FOLDERS if draw.random() < 0.85}),
        "releases": None if draw.random() < 0.15 else {f"0.{n}.0": _size(draw, 3_000_000) for n in range(draw.randint(0, 4))},
        "host": None if draw.random() < 0.1 else {path: _size(draw, int(share)) for path in ("/var/log", "/var/lib/docker/containers") if draw.random() < 0.8},
        "docker": None if draw.random() < 0.15 else {
            key: draw.choice((_size(draw, int(share)), None)) if draw.random() < 0.2 else _size(draw, int(share))
            for key in ("images", "containers", "volumes", "build_cache") if draw.random() < 0.9},
        "tables": draw.choice((None, {})) if draw.random() < 0.12 else {name: _size(draw, int(share)) for name in TABLES if draw.random() < 0.75},
    }


def _whole(draw, folders: dict) -> dict:
    """The WATA folder holds what is in it, most of the time: what is left of it is then a figure of its own."""
    if "" in folders and draw.random() < 0.7:
        folders[""] = sum(size for path, size in folders.items() if path) + _size(draw, GB)
    return folders


def _newest(draw, latest: dict, today: date) -> None:
    """What only the newest sample is read for: the partitions, the days kept as files and the dumps."""
    partitions = {}
    for table in ("price_bar_10s", "capital_bar_10s"):
        if draw.random() < 0.8:
            partitions[table] = {f"{table}{_month(today, back)}": _size(draw, 2 * GB) for back in range(draw.randint(0, 5)) if draw.random() < 0.85}
            if draw.random() < 0.1:
                partitions[table][f"{table}_default"] = 8192
    if partitions or draw.random() < 0.3:
        latest["partitions"] = partitions
    held = {}
    for kind in ("dukascopy", "capital_day_files", "research_export"):
        if draw.random() < 0.6:
            first = today - timedelta(days=draw.choice((0, 1, 7, 45, 400, 900)))
            held[kind] = draw.choice(({"days": 3, "first": first.isoformat(), "last": today.isoformat()},) * 6
                                     + ({}, {"first": None, "last": today.isoformat()}, {"first": "soon", "last": "later"}))
    if held:
        latest["day_files"] = held
    if draw.random() < 0.8:
        latest["dumps"] = [{"file": f"wata-2026-11-{day:02d}{'-full' if full else ''}.dump", "full": full, "bytes": _size(draw, 2 * GB)}
                           for day, full in ((n, draw.random() < 0.3) for n in draw.sample(range(1, 29), draw.randint(0, 6)))]


def _asked(draw):
    """The retentions a projection is asked with: within their bounds, past them, or none of them."""
    bounds = {"saxo_retention_months": (0, 120), "capital_retention_months": (0, 120), "capital_day_files_days": (0, 3650),
              "dukascopy_retain_days": (0, 3650), "signal_cache_mb": (64, 8192), "research_keep_days": (1, 365), "ta_monitoring_days": (1, 30)}
    asked = {}
    for name, (low, high) in bounds.items():
        if draw.random() < 0.3:
            asked[name] = draw.choice((low, low + 1, draw.randint(low, high), draw.randint(low, high), high) + ((low - 1, high + 1) if draw.random() < 0.15 else ()))
    if draw.random() < 0.05:
        asked["nothing_by_this_name"] = 3
    return draw.choice((asked,) * 8 + ({}, None))


@answers("internal/disk", "projected", count=16)
def projected(draw, count):
    from src.disk.kinds import families, log_cap, sizes
    from src.disk.levels import Thresholds
    from src.disk.projection import checked_retentions, paces, project
    from src.disk.trend import moment

    for asked_nr in range(count):
        newest = moment(draw.choice(MOMENTS))
        today = newest.date()
        base = _server(draw, today)
        hours = draw.choice((0, 1, 30, 80, 100, 24 * 14))
        step = draw.choice((1, 6, 25))
        grows = draw.choice((0.0, 0.002, 0.01, 0.05, -0.02))
        samples = [_sample(draw, newest - timedelta(hours=back * step), 1 - grows * (back * step) / 24, base)
                   for back in range(min(hours // step, 6), -1, -1)]
        _newest(draw, samples[-1], today)
        latest = samples[-1]
        current = {name: draw.choice(values) for name, values in (
            ("saxo_retention_months", (0, 0, 1, 3, 12)), ("capital_retention_months", (0, 1, 6)), ("capital_day_files_days", (0, 30, 400)),
            ("dukascopy_retain_days", (0, 90)), ("signal_cache_mb", (0, 64, 1024)), ("research_keep_days", (30, 1)), ("ta_monitoring_days", (7, 30)),
            ("something_else", (4,))) if draw.random() < 0.7}
        asked = _asked(draw)
        if asked_nr in (0, 1):  # refused: no whole number, and past a bound
            asked = [{"research_keep_days": 1.5}, {"ta_monitoring_days": 31}][asked_nr]
        if asked_nr == 2:  # what meets an edge: a cache that grows into its cap, tables that shrink, free space right at a level
            samples = [{
                "at": (newest - timedelta(days=back)).isoformat(),
                "folders": {"": 5 * GB, "var/lib/backtests/_signal_cache": (9 - back) * 10_000_000, "var/lib/price_history/dukascopy": (20 - back) * 1_000_000},
                "tables": {"price_bar_10s": (40 + back) * 1_000_000},
                "filesystems": [{"total": 96 * GB, "used": 9 * GB, "available": 48 * GB, "wata": True}],
                "day_files": {"dukascopy": {"first": "2025-01-01", "last": "2026-01-01"}},
            } for back in range(5, -1, -1)]
            latest, asked, current = samples[-1], {"signal_cache_mb": 64, "saxo_retention_months": 1}, {}
        refused, set_to = None, {}
        try:
            set_to = checked_retentions(asked, current)
        except ValueError as e:
            refused = str(e)
        reporting = {"disk_warning_free_percent": 50} if asked_nr == 2 else {key: draw.choice(values) for key, values in (("disk_warning_free_percent", (15, 50, 2.5)), ("disk_critical_free_percent", (5, 30))) if draw.random() < 0.4}
        levels = Thresholds.from_config({"reporting": reporting})
        # The series runs to the farthest horizon: short ones for most, so that the answers stay small.
        horizons = draw.choice(((3, 9),) * 5 + ((30, 14), (1,), (45, 2)))
        if asked_nr % 30 == 29:  # met in the scaled runs: their answers are large
            horizons = draw.choice(((30, 90, 180, 365), (730,), (7, 900)))
        found = sizes(latest)
        yield {
            "samples": json.dumps(samples), "current": json.dumps(current), "asked": json.dumps(asked), "reporting": json.dumps(reporting),
            "horizons": list(horizons), "sizes": json.dumps(found), "families": json.dumps(families(found)), "log_cap": log_cap(latest),
            "paces": json.dumps(paces(samples, latest, today)), "refused": refused, "retentions": json.dumps(set_to),
            "projection": None if refused is not None else json.dumps(project(samples, set_to, levels, horizons)),
        }


def _same_everywhere(points) -> bool:
    """Whether every square that the slope takes is rounded the same by any C library: none lies near half way."""
    if not points:
        return True
    first = min(at for at, _ in points)
    xs = [(at - first).total_seconds() / 86_400 for at, _ in points]
    mean = sum(xs) / len(xs)
    return all(d == 0 or abs(Fraction(d) ** 2 - Fraction(d * d)) / Fraction(math.ulp(d * d)) < Fraction(48, 100) for d in (x - mean for x in xs))


@answers("internal/disk", "slopes", count=300)
def slopes(draw, count):
    from src.disk.trend import moment, per_day

    start = datetime(2026, 11, 1, tzinfo=timezone.utc)
    for _ in range(count):
        points = []
        at = start
        for _ in range(draw.choice((0, 2, 3, 3, 4, 9, 40))):
            at = draw.choice((at, at + timedelta(seconds=draw.uniform(1, 200_000)), start + timedelta(days=draw.uniform(0, 20))))
            points.append((at, draw.choice((5.0, float(draw.randint(0, 90 * GB)), draw.uniform(-1e6, 1e6)))))
        if not _same_everywhere(points):
            points = points[:2]
        least = draw.choice((1.0, 3, 0.0, 14.5))
        if draw.random() < 0.1:  # a span of exactly the least that is believed
            least = float(draw.choice((1, 3)))
            points = [(start + timedelta(days=least * part / 2), float(draw.randint(0, GB))) for part in range(3)]
            at = points[-1][0]
        written = draw.choice((at.isoformat(), at.isoformat().replace("+00:00", "Z"), at.replace(tzinfo=None).isoformat(), "", "no", "2026-11-31T00:00:00"))
        read = moment(written)
        yield {
            "at": [point[0].isoformat() for point in points], "values": [float(point[1]) for point in points], "least": float(least),
            "slope": per_day(points, least),
            "written": written, "moment": None if read is None else [read.replace(tzinfo=read.tzinfo or timezone.utc).isoformat(), read.tzinfo is not None],
        }
