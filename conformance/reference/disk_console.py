"""The console's Disk page: what it shows of the samples, what it says as the level changes, and its cleanups."""

import asyncio
import json
import os
import tempfile
from datetime import timedelta

from conformance.reference import answers
from conformance.reference.disk_projection import GB, MOMENTS, _asked, _newest, _sample, _server, _size


def _more(draw, sample: dict) -> None:
    """What the page shows of a sample beyond what the projection reads."""
    for key, values in (("took_seconds", (4.2, 0.0, 12, None)), ("errors", ({}, {"docker": "docker is not installed"}, None)),
                        ("trend", (None, {"available_per_day": -5000.5}, {"available_per_day": 0.0})),
                        ("database_bytes", (GB, 0, None))):
        if draw.random() < 0.7:
            sample[key] = draw.choice(values)
    if "docker" in sample and draw.random() < 0.7:
        sample["docker"]["reclaimable"] = draw.choice(({"build_cache": _size(draw, GB)}, {"build_cache": None}, {}, None))


def _settings(draw) -> dict:
    part = lambda **values: {name: draw.choice(of) for name, of in values.items() if draw.random() < 0.4}
    trade = {
        "price_recorder": part(retention_months=(0, 1, 3, True, 2.0, "3", None)),
        "capital_feed": part(retention_months=(0, 6), day_files_retention_days=(0, 30, 3650, "x")),
        "ta_engine": part(monitoring_days=(1, 7, 30, False)),
    }
    for name in list(trade):
        if draw.random() < 0.1:
            trade[name] = draw.choice((None, [], 3))
    return {
        "trade": {"config": trade},
        "admin": part(backtests_signal_cache_mb=(64, 1024, "1024", True)),
        "reporting": part(disk_warning_free_percent=(15, 50, 2.5), disk_critical_free_percent=(5, 30),
                          disk_warning_days_left=(14, 400)),
    }


def _write(path: str, text: str) -> None:
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w", encoding="utf-8") as file:
        file.write(text)


@answers("internal/admin/storage", "watched", count=5)
def watched(draw, count):
    from src.admin.disk import DiskWatch
    from src.disk.trend import moment

    for nr in range(count):
        newest = moment(draw.choice(MOMENTS))
        base = _server(draw, newest.date())
        step = draw.choice((6, 25, 49))
        grows = draw.choice((0.0, 0.01, 0.05, -0.02))
        samples = [_sample(draw, newest - timedelta(hours=back * step), 1 - grows * (back * step) / 24, base)
                   for back in range(draw.choice((0, 1, 2, 4, 6)), -1, -1)]
        if nr % 11 == 3:  # nothing kept
            samples = []
        for sample in samples:
            _more(draw, sample)
        if samples:
            _newest(draw, samples[-1], newest.date())
        latest = draw.choice((None, None, {}, "other")) if draw.random() < 0.35 else "same"
        if latest == "same":
            latest = samples[-1] if samples else None
        elif latest == "other":
            latest = _sample(draw, newest + timedelta(hours=1), 1.01, base)
            _more(draw, latest)
        files = {
            "config.json": draw.choice((json.dumps(_settings(draw)),) * 9 + ("", "[1]", "{broken")),
            "prices/dukascopy/_fetch/keep.json": draw.choice((None, '{"retain_days": 400}', '{"retain_days": "4"}', "{}", "no")),
            "prices/research/settings.json": draw.choice((None, '{"keep_days": 45}', '{"keep_days": true}', "{}", "")),
            "disk/samples.jsonl": None if not samples and draw.random() < 0.5 else "".join(json.dumps(one) + "\n" for one in samples),
            "disk/latest.json": None if latest is None else json.dumps(latest),
            "state/said.json": draw.choice((None, None, '{"level": "ok"}', '{"level": "warning"}', '{"level": "critical"}',
                                            '{"level": "stale"}', '{"level": "none"}', "[]")),
        }
        now = newest + timedelta(hours=draw.choice((0, 1, 1, 2, 3.5, 30)))
        asked = _asked(draw) or {}
        horizons = draw.choice((None, [], [3, 9], [9, 3, 3], [1], [0], [731], list(range(1, 10)), list(range(1, 9)) + [1]))
        with tempfile.TemporaryDirectory() as folder:
            for name, text in files.items():
                if text is not None:
                    _write(os.path.join(folder, name), text)
            told, published = [], []
            broken = draw.random() < 0.1

            async def notify(text):
                told.append(text)
                if broken:
                    raise OSError("no queue")

            watch = DiskWatch(config_path=os.path.join(folder, "config.json"), prices_root=os.path.join(folder, "prices"),
                              state_folder=os.path.join(folder, "state"), root=os.path.join(folder, "disk"), notify=notify,
                              publish=lambda kind, **data: published.append([kind, data]), clock=lambda: now.timestamp())
            overview = watch.overview()
            refused, projection = None, None
            try:
                projection = watch.projection(asked, horizons)
            except ValueError as e:
                refused = str(e)
            asyncio.run(watch.tick())
            said = os.path.join(folder, "state", "said.json")
            after = open(said, encoding="utf-8").read() if os.path.exists(said) else None
        yield {
            "files": files, "now": now.isoformat(), "asked": json.dumps(asked), "horizons": horizons,
            "overview": json.dumps(overview), "refused": refused, "projection": None if projection is None else json.dumps(projection),
            "told": told, "published": json.dumps(published), "said": after,
        }


@answers("internal/admin/storage", "picked", count=40)
def picked(draw, count):
    from src.admin.disk import _thinned

    for nr in range(count):
        length = draw.choice((0, 1, 2, 7, 335, 336, 337, 338, 672, 1000, draw.randint(337, 2000)))
        most = draw.choice((336, 336, 2, 7))
        yield {"length": length, "most": most, "picked": _thinned(list(range(length)), most)}


VERSIONS = ("0.89.0", "0.88.0", "0.87.0", "0.85.0", "0.84.0", "0.61.1", "0.9.0", "0.100.0", "1.0.0", "0.59.1", "latest", "../etc",
            "0.88", "v0.88.0", 7, None)


def _status(draw):
    if draw.random() < 0.12:
        return {}
    some = lambda most=6: [draw.choice(VERSIONS) for _ in range(draw.randint(0, most))]
    image = lambda: draw.choice(("", None, "wata-base", f"wata-base:{draw.choice(VERSIONS[:10])}",
                                 f"wata-base:{draw.choice(VERSIONS[:10])}-arm", "host:5000/wata-base:0.61.1"))
    status = {}
    for key, value, share in (
        ("newest", draw.choice(("0.89.0", "", None)), 0.85),
        ("installed", some(8), 0.8),
        ("containers", [draw.choice(({"container": "admin1", "version": draw.choice(VERSIONS), "image": image()}, {}, "admin1"))
                        for _ in range(draw.randint(0, 3))], 0.8),
        ("last", draw.choice((None, {}, {"steps": [{"before": image(), "after": image()} for _ in range(draw.randint(0, 2))]})), 0.5),
        ("prunable", draw.choice((some(3), [], None, "0.84.0")), 0.3),
        ("kept", draw.choice(([{"version": draw.choice(VERSIONS), "why": draw.choice((["newest"], ["created", "unknown", 3], [], None)),
                                "containers": draw.choice((["admin1"], ["a", 2], [], None))} for _ in range(draw.randint(0, 4))]
                              + draw.choice(([], ["x"])), None, {})), 0.5),
        ("cleanup", {"id": "c1", "removed": ["0.85.0"]}, 0.3),
    ):
        if draw.random() < share:
            status[key] = value
    return status


class _Releases:
    def __init__(self, given):
        self.given = given

    def status(self):
        return self.given["status"]

    def applying(self, status):
        return self.given["applying"]

    def cleanup_waiting(self, status):
        return self.given["waiting"]

    def ask_cleanup(self, by):
        from src.admin.release import ReleaseRefused

        if self.given["refusing"]:
            raise ReleaseRefused(self.given["refusing"])
        return {"id": "c2", "action": "cleanup", "asked_by": by}


class _Backtests:
    def __init__(self, given):
        self.given = given

    @property
    def under_way(self):
        return self.given["under_way"]

    def storage(self):
        return self.given["storage"]

    def clear_signal_cache(self):
        return {"removed": 3, "bytes": 1234}

    def delete_former(self):
        return {"removed": 2}


class _Studies:
    def __init__(self, busy):
        self.busy = busy


@answers("internal/admin/storage", "offered", count=150)
def offered(draw, count):
    from src.admin.disk_cleanups import DiskCleanups
    from src.admin.errors import InvalidRequest, NotPossible

    for _ in range(count):
        releases = {version: _size(draw, 50_000_000) for version in draw.sample(VERSIONS[:10], draw.randint(0, 7))}
        latest = None if draw.random() < 0.15 else {key: value for key, value, share in (
            ("docker", draw.choice((None, {}, {"reclaimable": {}}, {"reclaimable": {"build_cache": draw.choice((None, 0, GB))}})), 0.8),
            ("releases", draw.choice((releases, releases, {}, None)), 0.85),
        ) if draw.random() < share}
        given = {
            "status": _status(draw),
            "applying": draw.choice((None, None, None, {"id": "a1"})),
            "waiting": draw.choice((None, None, None, {"id": "c1", "state": "asked"})),
            "refusing": draw.choice((None, None, "A cleanup was asked already: wait for it to end")),
            "under_way": draw.choice((0, 0, 0, 1, 2)),
            "studying": draw.random() < 0.2,
            "storage": {"signal_cache": {"count": draw.choice((0, 120)), "bytes": _size(draw, GB), "limit": draw.choice((None, GB))},
                        "former": {"count": draw.randint(0, 3), "bytes": draw.choice((0, 2_000_000))}},
            "releases": draw.random() < 0.85,
            "backtests": draw.random() < 0.85,
            "latest": latest,
        }
        action = draw.choice(("server", "server", "signal_cache", "signal_cache", "former", "everything"))

        class Disk:
            def latest(self):
                return given["latest"]

        cleanups = DiskCleanups(disk=Disk(), release=_Releases(given) if given["releases"] else None,
                                backtests=_Backtests(given) if given["backtests"] else None, studies=_Studies(given["studying"]))
        offers = cleanups.offers()
        done, refused, kind = None, None, None
        try:
            done = cleanups.run(action, "the Disk page, 10.0.0.1")
        except (InvalidRequest, NotPossible) as e:
            refused, kind = str(e), type(e).__name__
        yield {"given": json.dumps(given), "action": action, "offers": json.dumps(offers),
               "done": None if done is None else json.dumps(done), "refused": refused, "kind": kind}
