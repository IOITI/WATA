"""What is judged after the close, on a WATA that has nothing yet."""

import httpx

RULE = "a1b2c3d4e5f6"
RUN = "20261001-100000-000001"


def test_nothing_to_judge(bench):
    nothing = bench.get("/api/edge-watch").json()
    assert (nothing["live"], nothing["rules"], nothing["guard"]["on"]) == (None, {}, False), nothing
    bench.get("/api/edge-watch/live", status=404)
    assert bench.get("/api/research/forward").json()["checks"] == []
    bench.get("/api/research/forward/f00000000", status=404)
    bench.get("/api/research/forward/nothing", status=404)
    bench.post("/api/research/forward/f00000000/stop", status=404)
    bench.post("/api/research/forward", {"experiment": "e00000", "candidate": RUN}, status=409)
    for path in ("protections", "live-check", "live-check/candidates", "live-check/days/2026-01-05"):
        bench.get(f"/api/ta/rules/{RULE}/{path}", status=404)
    bench.ask("PUT", f"/api/ta/rules/{RULE}/live-check/backtest", json={"configuration": "0" * 12}, status=404)
    bench.ask("DELETE", f"/api/ta/rules/{RULE}/live-check/backtest", status=404)
    assert not bench.place.sql("SELECT key FROM trade_risk_state")


def test_without_a_session(bench):
    with httpx.Client(base_url=bench.service.url, headers={"Origin": bench.service.url}) as stranger:
        for method, path in (("GET", "/api/edge-watch"), ("GET", "/api/research/forward"), ("POST", "/api/research/forward"),
                             ("GET", f"/api/ta/rules/{RULE}/protections"), ("GET", f"/api/ta/rules/{RULE}/live-check")):
            answer = stranger.request(method, path)
            assert answer.status_code == 401 and answer.json()["detail"], (path, answer.text)
