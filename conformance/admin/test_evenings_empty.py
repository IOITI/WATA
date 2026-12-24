"""What is judged after the close, on a WATA that has nothing yet."""

import httpx

RULE = "a1b2c3d4e5f6"
RUN = "20261001-100000-000001"


def test_nothing_to_judge(bench):
    bench.get("/api/edge-watch", own=("judged_at",))
    bench.get("/api/edge-watch/live", status=404)
    bench.get("/api/research/forward")
    bench.get("/api/research/forward/f00000000", status=404)
    bench.get("/api/research/forward/nothing", status=404)
    bench.post("/api/research/forward/f00000000/stop", status=404)
    bench.post("/api/research/forward", {"experiment": "e00000", "candidate": RUN}, status=409)
    for path in ("protections", "live-check", "live-check/candidates", "live-check/days/2026-01-05"):
        bench.get(f"/api/ta/rules/{RULE}/{path}", status=404)
    bench.ask("PUT", f"/api/ta/rules/{RULE}/live-check/backtest", json={"configuration": "0" * 12}, status=404)
    bench.ask("DELETE", f"/api/ta/rules/{RULE}/live-check/backtest", status=404)
    for side in bench.sides:
        assert not side.place.sql("SELECT key FROM trade_risk_state")


def test_without_a_session(bench):
    for method, path in (("GET", "/api/edge-watch"), ("GET", "/api/research/forward"), ("POST", "/api/research/forward"),
                         ("GET", f"/api/ta/rules/{RULE}/protections"), ("GET", f"/api/ta/rules/{RULE}/live-check")):
        answers = []
        for side in bench.sides:
            with httpx.Client(base_url=side.service.url, headers={"Origin": side.service.url}) as stranger:
                answer = stranger.request(method, path)
            answers.append((answer.status_code, answer.json()))
        assert answers[0] == answers[1] and answers[0][0] == 401, (path, answers)
