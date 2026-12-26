"""
The same things asked of a console at one instant, each by a browser of its own. Whoever comes first, the two consoles take as
many of them, and what each has kept holds all that it said it took: nothing written over, nothing drawn twice. One thread
keeps them apart in the Python; the Go answers them side by side.
"""

import collections
import json
import threading
from concurrent.futures import ThreadPoolExecutor

import httpx

from conformance.admin import ta
from conformance.admin.test_endpoint import SCRIPT, rpc, tokens  # noqa: F401 (the fixture)

SETTINGS = {
    "admin.ai_agent.enabled": True, "admin.ai_agent.max_routines": 20, "admin.config_edit_enabled": True, "admin.actions_enabled": True,
    "admin.mcp_enabled": True, "admin.mcp.min_free_disk_gb": 1,
    # The market closed, each console asks for its rules' days on paper as it starts: more than a line holds, so that how many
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


def at_once(bench, asked, taken: dict[int, int], sides=None):
    """
    Each side with its answers to the requests of ``asked(side)``, (method, path, body), that left together; ``taken`` is how
    many are to be answered with each status.
    """
    for side in sides or bench.sides:
        def request(method, path, body):
            def call(browser, now):
                around = {"headers": side.browser.headers, "cookies": side.browser.cookies}
                if not now:
                    return browser.get(side.service.url + "/api/session", **around)
                return browser.request(method, side.service.url + path, content=json.dumps(body), **{
                    **around, "headers": {**side.browser.headers, "Content-Type": "application/json"}})
            return call

        answers = together([request(*one) for one in asked(side)])
        found = collections.Counter(answer.status_code for answer in answers)
        assert found == taken, f"{side.name}: {dict(found)}, not {taken}: {[answer.text[:200] for answer in answers][:4]}\n{side.service.output()[-3000:]}"
        yield side, answers


def of(side, path: str):
    answer = side.browser.get(path)
    assert answer.status_code == 200, f"{side.name} {path}: {answer.text[:500]}"
    return answer.json()


def test_scripts(bench):
    for side, answers in at_once(bench, lambda side: [("POST", "/api/ta/scripts", {"name": f"Made {i}", "source": SCRIPT}) for i in range(MANY)], {201: MANY}):
        ids = {answer.json()["id"] for answer in answers}
        listed = {one["id"]: one["name"] for one in of(side, "/api/ta/scripts")["items"]}
        assert {listed[one] for one in ids} == {f"Made {i}" for i in range(MANY)}, side.name
        side.identity = ids
    # A name is one script's, whoever asks for it first.
    for side, answers in at_once(bench, lambda side: [("POST", "/api/ta/scripts", {"name": "One name", "source": f"{SCRIPT}// {i}\n"}) for i in range(MANY)],
                                 {201: 1, 409: MANY - 1}):
        side.own["one"] = next(answer.json()["id"] for answer in answers if answer.status_code == 201)
        assert [one["name"] for one in of(side, "/api/ta/scripts")["items"]].count("One name") == 1, side.name


def test_a_script_saved_from_one_version(bench):
    for side, answers in at_once(bench, lambda side: [("PUT", f"/api/ta/scripts/{side.own['one']}", {"source": f"{SCRIPT}// saved {i}\n", "base_version": 1})
                                                      for i in range(MANY)], {200: 1, 409: MANY - 1}):
        won = next(i for i, answer in enumerate(answers) if answer.status_code == 200)
        script = of(side, f"/api/ta/scripts/{side.own['one']}")
        assert script["version"] == 2 and script["source"] == f"{SCRIPT}// saved {won}\n", f"{side.name}: {script}"


def test_what_is_kept_beside_scripts(bench):
    def asked(side):
        ids = sorted(side.identity)
        return [
            *(("PUT", f"/api/ta/scripts/{one}/family", {"family": f"Family {i % 3}"}) for i, one in enumerate(ids)),
            *(("POST", "/api/ta/scripts/favourites", {"ids": [one], "favourite": True}) for one in ids),
            *(("PUT", f"/api/ta/scripts/{one}/how-it-works", {"text": "It crosses.", "revision": 0}) for one in ids),
        ]

    for side, _ in at_once(bench, asked, {200: 3 * MANY}):
        listed = {one["id"]: one for one in of(side, "/api/ta/scripts")["items"]}
        for i, one in enumerate(sorted(side.identity)):
            assert (listed[one]["favourite"], listed[one]["family"]) == (True, f"Family {i % 3}"), f"{side.name}: {listed[one]}"
            assert of(side, f"/api/ta/scripts/{one}/how-it-works")["text"] == "It crosses.", side.name
    # One text of what a script does is read, then replaced: once.
    for side, _ in at_once(bench, lambda side: [("PUT", f"/api/ta/scripts/{side.own['one']}/how-it-works", {"text": f"Text {i}", "revision": 0}) for i in range(MANY)],
                           {200: 1, 409: MANY - 1}):
        assert len(of(side, f"/api/ta/scripts/{side.own['one']}/how-it-works/history")["items"]) == 1, side.name


def test_rules(bench):
    fields = {**ta.FIELDS, "alerts": ta.ENTRY, "mode": "shadow", "script": None}

    def asked(side):
        read = of(side, "/api/ta/rules")
        pinned = next(one for one in read["rules"] if one["name"] == "ready")["script"]
        before[side.name] = len(read["rules"])
        return [("POST", "/api/ta/rules", {**fields, "script": {"id": pinned["id"], "version": pinned["version"]}, "name": f"At once {i}", "revision": read["revision"]})
                for i in range(MANY)]

    before = {}
    for side, _ in at_once(bench, asked, {201: 1, 409: MANY - 1}):
        assert len(of(side, "/api/ta/rules")["rules"]) == before[side.name] + 1, side.name


def test_the_agents_memory(bench):
    for side, _ in at_once(bench, lambda side: [("POST", "/api/agent/memory", {**ENTRY, "name": f"lesson-{i}"}) for i in range(MANY)], {201: MANY}):
        assert {one["name"] for one in of(side, "/api/agent/memory")["entries"]} >= {f"lesson-{i}" for i in range(MANY)}, side.name
        numbers = [one["seq"] for one in of(side, "/api/agent/memory/history")["items"]]
        assert len(numbers) == len(set(numbers)) == MANY, f"{side.name}: {numbers}"
    for side, _ in at_once(bench, lambda side: [("PUT", "/api/agent/memory/lesson-0", {**ENTRY, "name": "lesson-0", "body": f"Body {i}", "revision": 1}) for i in range(MANY)],
                           {200: 1, 409: MANY - 1}):
        assert next(one["revision"] for one in of(side, "/api/agent/memory")["entries"] if one["name"] == "lesson-0") == 2, side.name


def test_the_research_queue_and_the_routines(bench):
    for side, _ in at_once(bench, lambda side: [("POST", "/api/agent/queue", {**IDEA, "title": f"Idea {i}"}) for i in range(MANY)], {201: MANY}):
        held = of(side, "/api/agent/queue")["items"]
        assert {one["title"] for one in held} == {f"Idea {i}" for i in range(MANY)} and len({one["id"] for one in held}) == MANY, f"{side.name}: {held}"
    for side, _ in at_once(bench, lambda side: [("POST", "/api/agent/routines", {**ROUTINE, "name": f"Weekly {i}", "revision": of(side, "/api/agent/routines")["revision"]})
                                                for i in range(MANY)], {201: 1, 409: MANY - 1}):
        assert len(of(side, "/api/agent/routines")["routines"]) == 1, side.name


def test_the_configuration(bench):
    """One save of a file read once. The Python writes over the others' (docs/go-port/README.md): only the Go is asked."""
    def asked(side):
        read = of(side, "/api/config")
        before[side.name] = len(of(side, "/api/config/history")["items"])
        found = []
        for i in range(MANY):
            config = json.loads(json.dumps(read["config"]))
            config["reporting"]["signal_silence_minutes"] = 40 + i
            found.append(("PUT", "/api/config", {"config": config, "revision": read["revision"]}))
        return found

    before = {}
    for side, answers in at_once(bench, asked, {200: 1, 409: MANY - 1}, sides=[bench.go]):
        won = next(i for i, answer in enumerate(answers) if answer.status_code == 200)
        assert of(side, "/api/config")["config"]["reporting"]["signal_silence_minutes"] == 40 + won, side.name
        assert len(of(side, "/api/config/history")["items"]) == before[side.name] + 1, side.name


def test_the_tokens(bench):
    many = 6  # ten are valid at once, those of the other tests with them
    for side, answers in at_once(bench, lambda side: [("POST", "/api/mcp/tokens", {"name": f"token-{i}", "days": 30}) for i in range(many)], {200: many}):
        assert len({answer.json()["token"] for answer in answers}) == many, side.name
        assert {one["name"] for one in of(side, "/api/mcp")["tokens"]} >= {f"token-{i}" for i in range(many)}, side.name


def test_what_claude_writes(bench):
    """The experiment journal, the memory and the research tasks, through the endpoint."""
    def called(side, tool, all_arguments, *, refused):
        def call(arguments):
            return lambda _, now: rpc(side, "tools/call", {"name": tool, "arguments": arguments} if now else {"name": "memory_list", "arguments": {}})

        answers = [answer.json()["result"] for answer in together([call(one) for one in all_arguments])]
        assert sum(bool(one.get("isError")) for one in answers) == refused, f"{side.name} {tool}: {answers[:3]}"
        return [json.loads(one["content"][0]["text"]) for one in answers if not one.get("isError")]

    for side in bench.sides:
        idea = {"hypothesis": "It holds.", "family": "opened at once", "new_family": True}
        opened = called(side, "exp_new", [{**idea, "title": f"Trial {i}"} for i in range(MANY)], refused=0)
        assert len({one["id"] for one in opened}) == MANY, f"{side.name}: {opened}"
        kept = json.loads(rpc(side, "tools/call", {"name": "exp_get", "arguments": {}}).json()["result"]["content"][0]["text"])
        assert {one["id"] for one in opened} <= {one["id"] for one in kept["experiments"]}, side.name
        called(side, "memory_write", [{"name": "claudes", "kind": "lesson", "description": "One.", "body": f"Body {i}"} for i in range(MANY)], refused=MANY - 1)
        tasks = called(side, "task_new", [{"goal": f"Goal {i}", "backtests": 1, "hours": 1} for i in range(4)], refused=0)
        assert len({one["id"] for one in tasks}) == 4, f"{side.name}: {tasks}"


def test_the_sign_in(bench):
    """Last, since it closes the door: of those who try at one instant, five are heard."""
    for _ in at_once(bench, lambda side: [("POST", "/api/session", {"password": f"not {i}"}) for i in range(MANY)], {401: 5, 429: MANY - 5}):
        pass
