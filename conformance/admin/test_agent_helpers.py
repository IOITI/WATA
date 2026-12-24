"""What stands around the AI agent, as its pages see it: its memory, the research queue and the routines."""

import json
import os

SETTINGS = {"admin.ai_agent.enabled": True}
QUEUE = "/app/var/lib/admin/agent"
# The routes that read the journal need the families tried long: one with nothing that held, one that is not.
AT = "2026-03-02T10:00:00Z"
ROUTINE = "r0000000a"


def a_hypothesis(number: int, by: str, family: str) -> dict:
    return {"id": f"q0000000{number}", "title": f"Idea {number}", "hypothesis": "A later entry helps.", "family": family,
            "rationale": None, "criteria": [], "motivated_by": [], "by": by, "conversation": None, "source": None,
            "state": "waiting", "created_at": f"2026-03-0{number}T10:00:00Z", "updated_at": None}


def made(place) -> None:
    agent = os.path.join(place.folder, "var", "lib", "admin", "agent")
    research = os.path.join(place.folder, "var", "lib", "backtests", "_research")
    os.makedirs(agent, exist_ok=True)
    os.makedirs(research, exist_ok=True)
    events = [
        {"event": "opened", "experiment": "aaaaaa", "title": "Tried long", "hypothesis": "h", "family": "tired", "at": AT},
        {"event": "trials", "experiment": "aaaaaa", "trials": 150, "note": "by hand", "at": AT},
        {"event": "opened", "experiment": "bbbbbb", "title": "Fresh", "hypothesis": "h", "family": "fresh", "at": AT},
    ]
    with open(os.path.join(research, "experiments.jsonl"), "w") as out:
        out.writelines(json.dumps(event) + "\n" for event in events)
    with open(os.path.join(agent, "research_queue.json"), "w") as out:
        json.dump({"items": [a_hypothesis(1, "agent:abc", "tired"), a_hypothesis(2, "agent:abc", "fresh"),
                             a_hypothesis(3, "operator", "tired")]}, out)
    routine = {"id": ROUTINE, "name": "Autopilot", "goal": "Work the queue.", "schedule": {"every": "trading_day"},
               "budget": {"usd": 1.5, "backtests": 4, "hours": 3.0}, "model": None, "effort": None, "telegram": True,
               "enabled": False, "kind": "autopilot", "created_at": AT, "changed_at": AT, "created_by": "10.0.0.1",
               "runs": []}
    with open(os.path.join(agent, "routines.json"), "w") as out:
        json.dump({"routines": [routine]}, out)


def revision(path: str):
    """Each side's own revision, as its page reads it now."""
    return lambda side: side.browser.get(path).json()["revision"]


def with_revision(path: str, body: dict):
    read = revision(path)
    return lambda side: {"json": {**body, "revision": read(side)}}


def as_query(path: str):
    read = revision(path)
    return lambda side: {"params": {"revision": read(side)}}


def test_the_memory(bench):
    bench.get("/api/agent/memory")
    bench.get("/api/agent/memory/history")
    entry = {"name": "stops", "kind": "finding", "description": "Stops hold at 7 %.", "body": "On 40 days.\n"}
    bench.post("/api/agent/memory", entry, status=201)
    bench.post("/api/agent/memory", entry, status=409)
    bench.post("/api/agent/memory", {**entry, "name": "Not a name"}, status=422)
    bench.post("/api/agent/memory", {**entry, "name": "other", "kind": "rumour"}, status=422)
    bench.post("/api/agent/memory", {**entry, "name": "secret", "body": "Bearer abcdefghijklmnop123456"}, status=422)
    bench.ask("POST", "/api/agent/memory", json={"name": "x" * 81}, status=422)
    bench.post("/api/agent/memory", {**entry, "name": "fridays", "locked": False}, status=201)
    bench.ask("PUT", "/api/agent/memory/stops", json={**entry, "body": "On 60 days.", "revision": 1}, status=200)
    bench.ask("PUT", "/api/agent/memory/stops", json={**entry, "revision": 1}, status=409)
    bench.ask("PUT", "/api/agent/memory/stops", json={**entry, "name": "fridays", "revision": 2})
    bench.ask("PUT", "/api/agent/memory/stops", json={**entry, "name": "stops-held", "revision": 2}, status=200)
    bench.ask("PUT", "/api/agent/memory/nothing", json={**entry, "name": "nothing", "revision": 1}, status=404)
    bench.post("/api/agent/memory/fridays/lock", {"locked": True})
    bench.post("/api/agent/memory/nothing/lock", {"locked": True}, status=404)
    bench.ask("DELETE", "/api/agent/memory/fridays?revision=99", status=409)
    bench.ask("DELETE", "/api/agent/memory/fridays", status=422)
    bench.ask("DELETE", "/api/agent/memory/nothing?revision=1", status=404)
    held = bench.get("/api/agent/memory").json()["entries"]
    bench.ask("DELETE", f"/api/agent/memory/fridays?revision={next(e['revision'] for e in held if e['name'] == 'fridays')}", status=204)
    history = bench.get("/api/agent/memory/history").json()["items"]
    bench.get("/api/agent/memory/history?name=fridays")
    bench.post("/api/agent/memory/restore", {"seq": history[0]["seq"]})
    bench.post("/api/agent/memory/restore", {"seq": 1})
    bench.post("/api/agent/memory/restore", {"seq": 999}, status=409)
    bench.post("/api/agent/memory/pause")
    bench.post("/api/agent/memory/pause")
    bench.get("/api/agent/memory")
    bench.post("/api/agent/memory/resume")
    bench.get("/api/agent/memory/history")
    bench.same_files(f"{QUEUE}/memory")


def test_the_research_queue(bench):
    read = "/api/agent/queue"
    bench.get(read, own=("revision",))
    fields = {"title": "  A  new idea ", "hypothesis": "It helps.", "family": "fresh",
              "criteria": [{"figure": "trades", "bound": "at_least", "value": 30}], "motivated_by": ["2026-03-02"]}
    added = bench.post(read, fields, status=201, own=("revision", "id")).json()
    bench.post(read, fields, status=201, own=("revision", "id"))
    bench.post(read, {**fields, "title": ""}, status=422)
    bench.post(read, {**fields, "motivated_by": ["2999-01-01"]}, status=422)
    bench.post(read, {**fields, "criteria": [{"figure": "luck", "bound": "at_least", "value": 1}]}, status=422)
    bench.post(read, {**fields, "revision": "0" * 16}, status=409)
    bench.post(read, {**fields, "source": "autopsy:abc", "title": "From a run"}, status=201, own=("revision", "id"))
    bench.ask("POST", read, json={}, status=422)
    assert added["item"]["title"] == "A  new idea"
    for change in ({"move": 0}, {"title": "Renamed", "state": "dropped"}, {"state": "waiting"}, {"move": 10_000}):
        bench.ask("PATCH", f"{read}/q00000003", each=with_revision(read, change), own=("revision",), status=200)
    bench.ask("PATCH", f"{read}/q00000003", json={"revision": "0" * 16, "move": 0}, status=409)
    bench.ask("PATCH", f"{read}/q99999999", each=with_revision(read, {"move": 0}), status=422)
    bench.ask("PATCH", f"{read}/q00000001", each=with_revision(read, {"state": "taken"}), status=422)
    bench.ask("PATCH", f"{read}/q00000001", each=with_revision(read, {"move": 0}), own=("revision",))
    bench.ask("DELETE", f"{read}/q00000002?revision={'0' * 16}", status=409)
    bench.ask("DELETE", f"{read}/q00000002", each=as_query(read), own=("revision",), status=200)
    bench.ask("DELETE", f"{read}/q00000002", each=as_query(read), status=422)
    bench.get(read, own=("revision", "id"))
    bench.same_files(QUEUE, own=("id",))


def test_the_routines(bench):
    read = "/api/agent/routines"
    bench.get(read, own=("revision",))
    bench.get(f"{read}/templates")
    fields = {"name": "Weekly", "goal": "Find something.", "schedule": {"every": "week", "weekday": 5, "time": "10:00"},
              "budget": {"usd": 2, "backtests": 2, "hours": 1.5}}
    bench.ask("POST", read, each=with_revision(read, fields), own=("revision", "id"), status=201)
    for wrong in ({"name": " "}, {"goal": ""}, {"schedule": {"every": "month"}}, {"budget": {"usd": 999, "backtests": 1, "hours": 1}},
                  {"budget": {"usd": 1}}, {"kind": "scout"}):
        bench.ask("POST", read, each=with_revision(read, {**fields, **wrong}), status=422)
    bench.ask("POST", read, json={**fields, "revision": "0" * 16}, status=409)
    bench.ask("PUT", f"{read}/{ROUTINE}", each=with_revision(read, {**fields, "kind": "autopilot", "telegram": False}),
              own=("revision",), status=200)
    bench.ask("PUT", f"{read}/r99999999", each=with_revision(read, fields), status=422)
    bench.ask("POST", f"{read}/r99999999/run", status=422)
    bench.get("/api/agent/queue", own=("revision", "id"))
    bench.ask("DELETE", f"{read}/{ROUTINE}?revision={'0' * 16}", status=409)
    bench.ask("DELETE", f"{read}/{ROUTINE}", each=as_query(read), own=("revision",), status=200)
    bench.ask("DELETE", f"{read}/{ROUTINE}", each=as_query(read), status=422)
    bench.get(read, own=("revision", "id"))
