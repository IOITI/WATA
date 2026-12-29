"""What stands around the AI agent, as its pages see it: its memory, the research queue and the routines."""

import datetime
import json
import os

from conformance.admin.world import NOW, PARIS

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


def test_the_memory(bench):
    memory = "/api/agent/memory"

    def held() -> dict[str, dict]:
        return {one["name"]: one for one in bench.get(memory).json()["entries"]}

    def history(query: str = "") -> list[tuple]:
        return [(one["action"], one["name"]) for one in bench.get(f"{memory}/history{query}").json()["items"]]

    assert held() == {} and history() == []
    entry = {"name": "stops", "kind": "finding", "description": "Stops hold at 7 %.", "body": "On 40 days.\n"}
    assert bench.post(memory, entry, status=201).json()["locked"] is True, "the operator's own, unless said otherwise"
    assert "is named 'stops' already" in bench.post(memory, entry, status=409).text
    for wrong in ({"name": "Not a name"}, {"name": "other", "kind": "rumour"}, {"name": "x" * 81}):
        bench.post(memory, {**entry, **wrong}, status=422)
    assert "looks like a secret" in bench.post(memory, {**entry, "name": "secret", "body": "Bearer abcdefghijklmnop123456"}, status=422).text
    bench.post(memory, {**entry, "name": "fridays", "locked": False}, status=201)
    assert set(held()) == {"stops", "fridays"}
    # Changed from what was read, or not at all.
    assert bench.ask("PUT", f"{memory}/stops", json={**entry, "body": "On 60 days.", "revision": 1}, status=200).json()["revision"] == 2
    bench.ask("PUT", f"{memory}/stops", json={**entry, "revision": 1}, status=409)
    assert "is named 'fridays' already" in bench.ask("PUT", f"{memory}/stops", json={**entry, "name": "fridays", "revision": 2}, status=409).text
    bench.ask("PUT", f"{memory}/stops", json={**entry, "name": "stops-held", "revision": 2}, status=200)
    bench.ask("PUT", f"{memory}/nothing", json={**entry, "name": "nothing", "revision": 1}, status=404)
    bench.post(f"{memory}/fridays/lock", {"locked": True})
    bench.post(f"{memory}/nothing/lock", {"locked": True}, status=404)
    assert set(held()) == {"stops-held", "fridays"} and held()["fridays"]["locked"] is True
    bench.ask("DELETE", f"{memory}/fridays?revision=99", status=409)
    bench.ask("DELETE", f"{memory}/fridays", status=422)
    bench.ask("DELETE", f"{memory}/nothing?revision=1", status=404)
    bench.ask("DELETE", f"{memory}/fridays?revision={held()['fridays']['revision']}", status=204)
    assert set(held()) == {"stops-held"}
    of_fridays = [("forgotten", "fridays"), ("locked", "fridays"), ("created", "fridays")]
    assert history() == [*of_fridays[:2], ("renamed", "stops-held"), ("changed", "stops"), of_fridays[2], ("created", "stops")] and history("?name=fridays") == of_fridays, history()
    items = bench.get(f"{memory}/history").json()["items"]
    # Any line of what became of an entry brings back what it was.
    bench.post(f"{memory}/restore", {"seq": items[0]["seq"]})
    assert set(held()) == {"stops-held", "fridays"}
    bench.post(f"{memory}/restore", {"seq": 1})
    assert {name: (one["body"], one["revision"], one["locked"]) for name, one in held().items()} == {
        "fridays": ("On 40 days.", 1, True), "stops": ("On 40 days.", 1, True), "stops-held": ("On 40 days.", 3, True)}, held()
    bench.post(f"{memory}/restore", {"seq": 999}, status=409)
    first = bench.post(f"{memory}/pause").json()
    assert bench.post(f"{memory}/pause").json() == first == {"pause": bench.get(memory).json()["pause"]} and first["pause"]["since"]
    assert bench.post(f"{memory}/resume").json() == {"pause": None} == {"pause": bench.get(memory).json()["pause"]}
    kept = bench.files("/app/var/lib/admin/agent/memory")
    done = ["created", "created", "changed", "renamed", "locked", "forgotten", "restored", "restored", "paused", "resumed"]
    assert list(kept) == ["entries.json", "journal.jsonl"] and [(one["seq"], one["action"]) for one in kept["journal.jsonl"]] == list(enumerate(done, 1)), kept


def test_the_research_queue(bench):
    queue = "/api/agent/queue"

    def titles() -> list[tuple[str, str]]:
        """In the order they are tried."""
        return [(one["title"], one["state"]) for one in bench.get(queue).json()["items"]]

    def revision() -> str:
        return bench.get(queue).json()["revision"]

    def change(item: str, status: int = 200, **what) -> None:
        bench.ask("PATCH", f"{queue}/{item}", json={**what, "revision": revision()}, status=status)

    # The operator's first, then the agent's, a family tried long with nothing that held last.
    assert titles() == [("Idea 3", "waiting"), ("Idea 2", "waiting"), ("Idea 1", "waiting")] and bench.get(queue).json()["tired"] == ["tired"], titles()
    fields = {"title": "  A  new idea ", "hypothesis": "It helps.", "family": "fresh",
              "criteria": [{"figure": "trades", "bound": "at_least", "value": 30}], "motivated_by": ["2026-03-02"]}
    assert bench.post(queue, fields, status=201).json()["item"]["title"] == "A  new idea"
    bench.post(queue, fields, status=201)
    for wrong in ({"title": ""}, {"motivated_by": ["2999-01-01"]}, {"criteria": [{"figure": "luck", "bound": "at_least", "value": 1}]}):
        bench.post(queue, {**fields, **wrong}, status=422)
    bench.post(queue, {**fields, "revision": "0" * 16}, status=409)
    assert bench.post(queue, {**fields, "source": "autopsy:abc", "title": "From a run"}, status=201).json()["item"]["source"] == "autopsy:abc"
    bench.post(queue, {}, status=422)
    new, agents = [("A  new idea", "waiting"), ("A  new idea", "waiting"), ("From a run", "waiting")], [("Idea 2", "waiting"), ("Idea 1", "waiting")]
    assert titles() == [("Idea 3", "waiting"), *new, *agents], titles()
    change("q00000003", move=0)
    change("q00000003", title="Renamed", state="dropped")
    assert titles() == [*new, *agents, ("Renamed", "dropped")], titles()
    change("q00000003", state="waiting")
    change("q00000003", move=10_000)  # the last of the operator's
    assert titles() == [*new, ("Renamed", "waiting"), *agents], titles()
    bench.ask("PATCH", f"{queue}/q00000003", json={"revision": "0" * 16, "move": 0}, status=409)
    change("q99999999", 422, move=0)
    change("q00000001", 422, state="taken")
    change("q00000001", move=0)  # one of the agent's, which becomes the operator's
    assert titles() == [agents[1], *new, ("Renamed", "waiting"), agents[0]], titles()
    bench.ask("DELETE", f"{queue}/q00000002?revision={'0' * 16}", status=409)
    bench.ask("DELETE", f"{queue}/q00000002?revision={revision()}", status=200)
    bench.ask("DELETE", f"{queue}/q00000002?revision={revision()}", status=422)
    assert titles() == [agents[1], *new, ("Renamed", "waiting")], titles()


def test_the_routines(bench):
    routines = "/api/agent/routines"

    def listed() -> dict[str, dict]:
        return {one["name"]: one for one in bench.get(routines).json()["routines"]}

    def revised(body: dict) -> dict:
        return {**body, "revision": bench.get(routines).json()["revision"]}

    assert list(listed()) == ["Autopilot"] and bench.get(f"{routines}/templates").json()["templates"][0]["kind"] == "autopilot"
    fields = {"name": "Weekly", "goal": "Find something.", "schedule": {"every": "week", "weekday": 5, "time": "10:00"},
              "budget": {"usd": 2, "backtests": 2, "hours": 1.5}}
    bench.post(routines, revised(fields), status=201)
    for wrong in ({"name": " "}, {"goal": ""}, {"schedule": {"every": "month"}}, {"budget": {"usd": 999, "backtests": 1, "hours": 1}}, {"budget": {"usd": 1}}, {"kind": "scout"}):
        bench.post(routines, revised({**fields, **wrong}), status=422)
    bench.post(routines, {**fields, "revision": "0" * 16}, status=409)
    weekly = listed()["Weekly"]
    # Its next turn: a Saturday, at ten in Paris.
    turn = datetime.datetime.fromisoformat(weekly["next"]).astimezone(PARIS)
    assert (turn.isoweekday(), turn.hour, turn.minute, turn > NOW, weekly["enabled"]) == (6, 10, 0, True, True), weekly
    bench.ask("PUT", f"{routines}/{ROUTINE}", json=revised({**fields, "name": "Autopilot", "kind": "autopilot", "telegram": False}), status=200)
    assert (listed()["Autopilot"]["telegram"], listed()["Autopilot"]["schedule"]["every"]) == (False, "week"), listed()
    bench.ask("PUT", f"{routines}/r99999999", json=revised(fields), status=422)
    bench.post(f"{routines}/r99999999/run", status=422)
    bench.ask("DELETE", f"{routines}/{ROUTINE}?revision={'0' * 16}", status=409)
    bench.ask("DELETE", f"{routines}/{ROUTINE}?revision={revised({})['revision']}", status=200)
    bench.ask("DELETE", f"{routines}/{ROUTINE}?revision={revised({})['revision']}", status=422)
    assert list(listed()) == ["Weekly"] and bench.get("/api/agent/queue").json()["autopilot"] is None
