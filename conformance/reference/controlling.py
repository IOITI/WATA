"""
What the control service must answer (``internal/control``): how a container is said, whether it is WATA's, how long one
waits for its next restart, and what is answered to restarts asked one after the other.
"""

import asyncio
from collections import deque

from conformance.reference import answers

CONTROL = "internal/control"
SERVICES = (
    "web_server", "trader", "position_monitor", "scheduler", "telegram", "watchlist_manager", "admin", "price_recorder", "capital_feed", "ta_engine",
)


def an_inspected(draw) -> dict:
    """What Docker says of a container, and what it might: a part that is not there, or is null."""
    def some(**parts) -> dict:
        return {key: draw.choice(values) for key, values in parts.items() if draw.random() < 0.8}

    named = draw.choice(("trader1", "trader1", "trader1", "postgres", "Trader1", "", None, 5))
    config = some(
        Image=("wata-base:0.114.2", "wata-base:0.114.2", "wata-base:", "wata-base", "postgres:16", "WATA-BASE:1", "docker.io/wata-base:1", "", None, 5, ["wata-base:1"]),
        Labels=({"com.docker.compose.service": named}, {"com.docker.compose.service": named}, {"com.docker.compose.service": named}, {"another": "trader1"}, {}, None),
    )
    state = some(
        Status=("running", "exited", "restarting", "", None), Running=(True, False, None, 0, 1, "", "no"), StartedAt=("2026-12-23T07:00:00.123456789Z", None), FinishedAt=("0001-01-01T00:00:00Z", None),
        ExitCode=(0, 137, 143, None, 1.5), OOMKilled=(True, False, None, []),
    )
    return {"Id": "5f1c", **some(State=(state, state, state, {}, None), RestartCount=(0, 3, None), Config=(config, config, config, config, {}, None))}


@answers(CONTROL, "states", count=300)
def states(draw, count):
    """A container as it is said, and whether it is the one of WATA's compose file that has its name."""
    from src.service_control.docker import is_watas, state_of

    for asked in range(count):
        inspected = an_inspected(draw) if asked else None
        yield {"inspected": inspected, "said": state_of("trader", "trader1", inspected), "is_watas": inspected is not None and is_watas("trader1", inspected)}


@answers(CONTROL, "waits", count=400)
def waits(draw, count):
    """The seconds until a service may be restarted again; its last restarts are said as so many seconds ago."""
    from src.service_control.app import restart_wait

    for _ in range(count):
        gaps = [draw.choice((0, 1, 60, 299, 299.5, 300, 300.25, 301, 900, 1199.75, 1200, 3300, 3599, 3600, 3601, draw.randrange(400 * 1024) / 1024)) for _ in range(draw.choice((0, 1, 1, 2, 3, 4, 11, 12)))]
        ago = [sum(gaps[at:]) for at in range(len(gaps))]
        now = 1_000_000.0
        service = draw.choice(SERVICES)
        yield {"service": service, "ago": [float(one) for one in ago], "wait": restart_wait(service, deque((now - one for one in ago), maxlen=12), now)}


@answers(CONTROL, "restarts", count=30)
def restarts(draw, count):
    """
    Restarts asked one after the other, on a clock of their own and of a made-up Docker: which are taken, how long the
    others wait, and how the last one of each service went.
    """
    import httpx

    from src.service_control.app import create_app
    from src.service_control.docker import Docker

    async def asked(steps) -> dict:
        now, how = 0.0, ""

        def as_docker(request: httpx.Request) -> httpx.Response:
            if request.url.path == "/_ping":
                return httpx.Response(200, headers={"Api-Version": "1.51"})
            name, what = request.url.path.split("/")[3:]
            if what == "restart":
                return httpx.Response(500, text="no space left") if how == "refused" else httpx.Response(204)
            if how in ("absent", "unsaid"):
                return httpx.Response(404 if how == "absent" else 500, text=f"nothing of {name}")
            return httpx.Response(200, json={"Config": {"Image": "wata-base:1", "Labels": {"com.docker.compose.service": "another1" if how == "another's" else name}}})

        app = create_app(Docker(httpx.MockTransport(as_docker)), "made-up", clock=lambda: now)
        async with httpx.AsyncClient(transport=httpx.ASGITransport(app), base_url="http://control", headers={"Authorization": "Bearer made-up"}) as admin:
            for step in steps:
                now, how = now + step["later"], step["docker"]
                answer = await admin.post(f"/services/{step['service']}/restart")
                step |= {"status": answer.status_code, "retry_after": answer.headers.get("retry-after", ""), "detail": answer.json().get("detail", "")}
                while any(said["restarting"] for said in (await admin.get("/services")).json()["services"]):
                    pass
            ended = [(said["service"], said["last_restart"]) for said in (await admin.get("/services")).json()["services"]]
            return {"steps": steps, "last": {service: last and [last["ok"], last["detail"]] for service, last in ended}}

    for _ in range(count):
        few = draw.sample(SERVICES, draw.choice((1, 1, 2, 3)))
        often = draw.choice(((0, 1, 30), (60, 299, 300, 301), (300, 900, 1200, 3600), (0, 250, 300, 3300)))
        yield asyncio.run(asked([
            {"later": float(draw.choice(often)), "service": draw.choice(few) if draw.random() < 0.95 else "postgres", "docker": draw.choice(("", "", "", "", "", "refused", "absent", "unsaid", "another's"))}
            for _ in range(draw.randint(4, 24))
        ]))
