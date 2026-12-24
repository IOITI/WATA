"""With the operator's actions off, and nothing said yet by watadeploy nor a control service: the pages are read, and nothing is asked."""

from conformance.admin.test_release import offered

SETTINGS = {"admin.actions_enabled": False}


def test_the_pages_say_so(bench):
    services = bench.get("/api/system/services").json()
    assert not services["actions_enabled"] and not services["available"] and not services["starts_known"]
    release = bench.get("/api/system/release").json()
    assert not release["actions_enabled"] and not release["available"]
    bench.get("/api/session", near=("version",))
    assert not offered(bench)["available"]


def test_nothing_is_asked(bench):
    bench.post("/api/system/services/restart", {"services": ["telegram"]}, status=403)
    bench.post("/api/system/services/telegram/restart", {}, status=403)
    bench.post("/api/system/services/postgres/restart", {}, status=403)
    bench.post("/api/system/release/apply", {"containers": ["telegram1"]}, status=403)
    bench.post("/api/system/release/apply", {}, status=403)
    bench.post("/api/system/disk/cleanups/server", status=403)
