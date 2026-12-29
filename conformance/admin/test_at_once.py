"""
The same things asked of the console at one instant, each by a browser of its own: it answers them side by side. Whoever comes
first, as many are taken, and what is kept holds all that it said it took: nothing written over, nothing drawn twice.
"""

import collections
import json
import threading
from concurrent.futures import ThreadPoolExecutor

import httpx

from conformance.admin import ta
from conformance.admin.test_endpoint import SCRIPT, rpc, tokens  # noqa: F401 (the fixture)
from conformance.admin.test_endpoint import call as endpoint

SETTINGS = {
    "admin.ai_agent.enabled": True, "admin.ai_agent.max_routines": 20, "admin.config_edit_enabled": True, "admin.actions_enabled": True,
    "admin.mcp_enabled": True, "admin.mcp.min_free_disk_gb": 1,
    # The market closed, the console asks for its rules' days on paper as it starts: more than a line holds, so that how many
    # it takes would be chance.
    "admin.backtests_enabled": False,
}
MANY = 12
ENTRY = {"kind": "lesson", "description": "What to know é", "body": "It holds.", "locked": False}
IDEA = {"hypothesis": "It holds on later days.", "family": "at once"}
ROUTINE = {
    "name": "Weekly", "goal": "Find something.", "schedule": {"every": "week", "weekday": 5, "time": "10:00"}, "telegram": False,
    "budget": {"usd": 1, "backtests": 1, "hours": 1},
}


def made(place) -> None:
    ta.files(place)


def together(asked: list) -> list:
    """What several calls give, which all begin at one instant."""
    ready = threading.Barrier(len(asked))

    def one(call):
        with httpx.Client(timeout=60) as browser:
            call(browser, None)  # its connection is open by then
            ready.wait()
            return call(browser, True)

    with ThreadPoolExecutor(len(asked)) as pool:
        return list(pool.map(one, asked))


def at_once(bench, asked: list[tuple[str, str, dict]], taken: dict[int, int]) -> list[httpx.Response]:
    """The answers to requests, (method, path, body), that left together; ``taken`` is how many are to be answered with each status."""
    around = {"headers": {**bench.browser.headers, "Content-Type": "application/json"}, "cookies": bench.browser.cookies}

    def request(method: str, path: str, body: dict):
        def call(browser, now):
            if not now:
                return browser.get(bench.service.url + "/api/session", **around)
            return browser.request(method, bench.service.url + bench.its(path), content=json.dumps(body), **around)
        return call

    answers = together([request(*one) for one in asked])
    found = collections.Counter(answer.status_code for answer in answers)
    assert found == taken, f"{dict(found)}, not {taken}: {[answer.text[:200] for answer in answers][:4]}\n{bench.service.output()[-3000:]}"
    return answers


def won(answers: list[httpx.Response], status: int = 200) -> int:
    """Which of them was taken."""
    return next(at for at, answer in enumerate(answers) if answer.status_code == status)


def test_scripts(bench):
    answers = at_once(bench, [("POST", "/api/ta/scripts", {"name": f"Made {i}", "source": SCRIPT}) for i in range(MANY)], {201: MANY})
    ids = {answer.json()["id"] for answer in answers}
    listed = {one["id"]: one["name"] for one in bench.get("/api/ta/scripts").json()["items"]}
    assert {listed[one] for one in ids} == {f"Made {i}" for i in range(MANY)}
    # A name is one script's, whoever asks for it first.
    answers = at_once(bench, [("POST", "/api/ta/scripts", {"name": "One name", "source": f"{SCRIPT}// {i}\n"}) for i in range(MANY)], {201: 1, 409: MANY - 1})
    bench.own["one"] = answers[won(answers, 201)].json()["id"]
    assert [one["name"] for one in bench.get("/api/ta/scripts").json()["items"]].count("One name") == 1


def test_a_script_saved_from_one_version(bench):
    answers = at_once(bench, [("PUT", "/api/ta/scripts/<one>", {"source": f"{SCRIPT}// saved {i}\n", "base_version": 1}) for i in range(MANY)], {200: 1, 409: MANY - 1})
    script = bench.get("/api/ta/scripts/<one>").json()
    assert script["version"] == 2 and script["source"] == f"{SCRIPT}// saved {won(answers)}\n", script


def test_what_is_kept_beside_scripts(bench):
    ids = sorted(one["id"] for one in bench.get("/api/ta/scripts").json()["items"] if one["name"].startswith("Made "))
    at_once(bench, [
        *(("PUT", f"/api/ta/scripts/{one}/family", {"family": f"Family {i % 3}"}) for i, one in enumerate(ids)),
        *(("POST", "/api/ta/scripts/favourites", {"ids": [one], "favourite": True}) for one in ids),
        *(("PUT", f"/api/ta/scripts/{one}/how-it-works", {"text": "It crosses.", "revision": 0}) for one in ids),
    ], {200: 3 * MANY})
    listed = {one["id"]: one for one in bench.get("/api/ta/scripts").json()["items"]}
    for i, one in enumerate(ids):
        assert (listed[one]["favourite"], listed[one]["family"]) == (True, f"Family {i % 3}"), listed[one]
        assert bench.get(f"/api/ta/scripts/{one}/how-it-works").json()["text"] == "It crosses."
    # One text of what a script does is read, then replaced: once.
    at_once(bench, [("PUT", "/api/ta/scripts/<one>/how-it-works", {"text": f"Text {i}", "revision": 0}) for i in range(MANY)], {200: 1, 409: MANY - 1})
    assert len(bench.get("/api/ta/scripts/<one>/how-it-works/history").json()["items"]) == 1


def test_rules(bench):
    read = bench.get("/api/ta/rules").json()
    pinned = next(one for one in read["rules"] if one["name"] == "ready")["script"]
    fields = {**ta.FIELDS, "alerts": ta.ENTRY, "mode": "shadow", "script": {"id": pinned["id"], "version": pinned["version"]}, "revision": read["revision"]}
    at_once(bench, [("POST", "/api/ta/rules", {**fields, "name": f"At once {i}"}) for i in range(MANY)], {201: 1, 409: MANY - 1})
    assert len(bench.get("/api/ta/rules").json()["rules"]) == len(read["rules"]) + 1


def test_the_agents_memory(bench):
    at_once(bench, [("POST", "/api/agent/memory", {**ENTRY, "name": f"lesson-{i}"}) for i in range(MANY)], {201: MANY})
    assert {one["name"] for one in bench.get("/api/agent/memory").json()["entries"]} == {f"lesson-{i}" for i in range(MANY)}
    numbers = [one["seq"] for one in bench.get("/api/agent/memory/history").json()["items"]]
    assert len(numbers) == len(set(numbers)) == MANY, numbers
    answers = at_once(bench, [("PUT", "/api/agent/memory/lesson-0", {**ENTRY, "name": "lesson-0", "body": f"Body {i}", "revision": 1}) for i in range(MANY)], {200: 1, 409: MANY - 1})
    kept = next(one for one in bench.get("/api/agent/memory").json()["entries"] if one["name"] == "lesson-0")
    assert (kept["revision"], kept["body"]) == (2, f"Body {won(answers)}"), kept


def test_the_research_queue_and_the_routines(bench):
    at_once(bench, [("POST", "/api/agent/queue", {**IDEA, "title": f"Idea {i}"}) for i in range(MANY)], {201: MANY})
    held = bench.get("/api/agent/queue").json()["items"]
    assert {one["title"] for one in held} == {f"Idea {i}" for i in range(MANY)} and len({one["id"] for one in held}) == MANY, held
    revision = bench.get("/api/agent/routines").json()["revision"]
    answers = at_once(bench, [("POST", "/api/agent/routines", {**ROUTINE, "name": f"Weekly {i}", "revision": revision}) for i in range(MANY)], {201: 1, 409: MANY - 1})
    assert [one["name"] for one in bench.get("/api/agent/routines").json()["routines"]] == [f"Weekly {won(answers, 201)}"]


def test_the_configuration(bench):
    """One save of a file read once."""
    read, before = bench.get("/api/config").json(), len(bench.get("/api/config/history").json()["items"])

    def changed(minutes: int) -> dict:
        config = json.loads(json.dumps(read["config"]))
        config["reporting"]["signal_silence_minutes"] = minutes
        return {"config": config, "revision": read["revision"]}

    answers = at_once(bench, [("PUT", "/api/config", changed(40 + i)) for i in range(MANY)], {200: 1, 409: MANY - 1})
    assert bench.get("/api/config").json()["config"]["reporting"]["signal_silence_minutes"] == 40 + won(answers)
    assert len(bench.get("/api/config/history").json()["items"]) == before + 1


def test_the_tokens(bench):
    many = 6  # ten are valid at once, those of the other tests with them
    answers = at_once(bench, [("POST", "/api/mcp/tokens", {"name": f"token-{i}", "days": 30}) for i in range(many)], {200: many})
    assert len({answer.json()["token"] for answer in answers}) == many
    assert {one["name"] for one in bench.get("/api/mcp").json()["tokens"]} >= {f"token-{i}" for i in range(many)}


def test_what_claude_writes(bench):
    """The experiment journal, the memory and the research tasks, through the endpoint."""
    def called(tool: str, all_arguments: list[dict], *, refused: int) -> list[dict]:
        def call(arguments):
            return lambda _, now: rpc(bench, "tools/call", {"name": tool, "arguments": arguments} if now else {"name": "memory_list", "arguments": {}})

        answers = [answer.json()["result"] for answer in together([call(one) for one in all_arguments])]
        assert sum(bool(one.get("isError")) for one in answers) == refused, f"{tool}: {answers[:3]}"
        return [json.loads(one["content"][0]["text"]) for one in answers if not one.get("isError")]

    idea = {"hypothesis": "It holds.", "family": "opened at once", "new_family": True}
    opened = {one["id"] for one in called("exp_new", [{**idea, "title": f"Trial {i}"} for i in range(MANY)], refused=0)}
    assert len(opened) == MANY and opened <= {one["id"] for one in endpoint(bench, "exp_get", {})["experiments"]}, opened
    called("memory_write", [{"name": "claudes", "kind": "lesson", "description": "One.", "body": f"Body {i}"} for i in range(MANY)], refused=MANY - 1)
    tasks = called("task_new", [{"goal": f"Goal {i}", "backtests": 1, "hours": 1} for i in range(4)], refused=0)
    assert len({one["id"] for one in tasks}) == 4, tasks


def test_the_sign_in(bench):
    """Last, since it closes the door: of those who try at one instant, five are heard."""
    at_once(bench, [("POST", "/api/session", {"password": f"not {i}"}) for i in range(MANY)], {401: 5, 429: MANY - 5})
