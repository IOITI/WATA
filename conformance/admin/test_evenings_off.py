"""What is judged after the close, with the backtests switched off."""

RULE = "a1b2c3d4e5f6"
SETTINGS = {"admin.backtests_enabled": False}


def test_it_says_the_backtests_are_off(bench):
    bench.get("/api/edge-watch", status=403)
    bench.get("/api/edge-watch/live", status=403)
    bench.get("/api/research/forward", status=409)
    bench.get("/api/research/forward/f00000000", status=409)
    bench.post("/api/research/forward/f00000000/stop", status=409)
    bench.post("/api/research/forward", {"experiment": "e00000", "candidate": "x"}, status=409)
    for path in ("live-check", "live-check/candidates", "live-check/days/2026-01-05"):
        bench.get(f"/api/ta/rules/{RULE}/{path}", status=403)
    bench.ask("PUT", f"/api/ta/rules/{RULE}/live-check/backtest", json={"configuration": "0" * 12}, status=403)
    bench.ask("DELETE", f"/api/ta/rules/{RULE}/live-check/backtest", status=403)
    bench.get(f"/api/ta/rules/{RULE}/protections", status=404)
