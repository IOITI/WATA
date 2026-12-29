"""The Disk page: the samples of the server's disk, what is said as it fills, where it goes."""

import os

from conformance.admin import world

GB, MB = 1_000_000_000, 1_000_000


def _sample(at, available: int, bars: int) -> dict:
    return {
        "v": 1, "at": at.isoformat(), "took_seconds": 4.2, "errors": {},
        "filesystems": [{"mount": "/", "total": 96 * GB, "used": 96 * GB - available, "available": available, "wata": True}],
        "folders": {"": 2 * GB, "var/lib/backtests/_signal_cache": 300 * MB, "var/log": 40 * MB, "var/log/wata-trader": 30 * MB,
                    "var/log/wata-admin": 10 * MB},
        "releases": {"0.88.0": 16 * MB, "0.87.0": 16 * MB, "0.100.0": 17 * MB},
        "docker": {"images": 3 * GB, "containers": 20 * MB, "build_cache": GB, "reclaimable": {"build_cache": 900 * MB}},
        "tables": {"price_bar_10s": bars, "order_request": 4 * MB},
        "partitions": {"price_bar_10s": {"price_bar_10s_y2026m11": bars}},
        "database_bytes": bars + GB,
        "dumps": [{"file": "wata-2026-11-15.dump", "full": True, "bytes": 200 * MB}],
    }


def made(place) -> None:
    from datetime import timedelta

    from src.disk.collect import keep

    folder = os.path.join(place.folder, "var", "lib", "disk_made")
    # Low: it is said as the console starts.
    for back in range(9, -1, -1):
        keep(folder, _sample(world.NOW - timedelta(days=back), 12 * GB + back * 35 * MB, 700 * MB + (9 - back) * 35 * MB))


def environment(bench) -> dict:
    return {"WATA_DISK_PATH": os.path.join(bench.place.folder, "var", "lib", "disk_made")}


def test_a_low_disk_is_said_on_telegram(bench):
    said = bench.said(2)
    assert any("disk" in one.lower() for one in said), said


def test_the_page(bench):
    page = bench.get("/api/system/disk").json()
    assert page["judged"]["level"] == "warning" and page["judged"]["free_percent"] == 12.5 and page["kinds"], page["judged"]
    [disk] = [one for one in bench.get("/api/system/health").json()["services"] if one["id"] == "disk"]
    assert disk["status"] == "warning", disk


def test_where_it_goes(bench):
    for body in ({}, {"retentions": {"saxo_retention_months": 1}, "horizons": [30, 90]}, {"retentions": {}, "horizons": None},
                 {"horizons": []}):
        bench.post("/api/system/disk/projection", body)
    for body in ({"retentions": {"saxo_retention_months": 999}}, {"horizons": [0]}, {"horizons": [731]}, {"retentions": {"no": 1}},
                 {"horizons": list(range(1, 10))}):
        bench.post("/api/system/disk/projection", body, status=422)
    for body in ({"retentions": {"saxo_retention_months": 1.5}}, {"retentions": []}, {"horizons": ["x"]}):
        bench.post("/api/system/disk/projection", body, status=422)


def test_what_is_refused(bench):
    bench.get("/api/system/disk", status=401, headers={"Cookie": ""})
    bench.post("/api/system/disk/cleanups/nothing", status=422)
