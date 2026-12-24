"""
What the AI agent does with tools of its own, on both whole consoles: its memory, its verdicts, a chart, what it says of a
script, the script and the rules it proposes, and LuxAlgo's Library. What each call is answered is compared, then the
pages of what it changed, once the operator applied what waits for them.
"""

import json
import re
import threading
import time

import pytest

from conformance.admin import test_luxalgo
from conformance.admin.test_agent_subjects import SETTINGS as SUBJECTS
from conformance.admin.test_backtests import CHART, LAST, WEEK, made, their_programs, told  # noqa: F401 (the bench's data)
from conformance.admin.test_endpoint import SCRIPT
from conformance.admin.test_endpoint_agent import NEAR, keep, over, results, same_results, scripted, turn
from conformance.admin.test_endpoint_agent import environment as an_agent
from conformance.admin.test_luxalgo import begun, checked, closed, first_slug, landed  # noqa: F401 (the stand-ins are ended)
from conformance.harness import until
from conformance.reference.console_runs import RULE

SETTINGS = {**SUBJECTS, "admin.luxalgo_enabled": True}
CONVERSATIONS = "/api/agent/conversations"
OWN = ("id", "revision", "sha256", "configuration", "script_id", "rule_id", "file", "size", "conversation", "by", "read_by", "made_by", "from_script_id", "after")


def environment(side) -> dict:
    return {**an_agent(side), **test_luxalgo.environment(side)}


@pytest.fixture(scope="module", autouse=True)
def ready_to_write(bench) -> None:
    bench.ask("PUT", "/api/credentials/anthropic.api", json={"parts": {"key": "sk-ant-of-the-tests-0123456789"}}, status=200)
    for side in bench.sides:
        side.fill = lambda value, side=side: json.loads(re.sub(r"<([a-z_]+)>", lambda found: side.own.get(found[1], found[0]), json.dumps(value)))


def does(bench, name: str, *calls, refused=(), again: bool = False, drew=()) -> None:
    """
    The agent makes those calls, in a conversation or in one more request of it: what each was answered is the same. ``drew``
    names the ids that results gave, by their key and their place.
    """
    scripted(bench, tuple(calls), ("Done.",))
    if again:
        bench.ask("POST", f"{CONVERSATIONS}/<{name}>/requests", json={"prompt": "Go on."}, near=NEAR, own=OWN)
    else:
        keep(bench, name, "POST", CONVERSATIONS, json={"prompt": "Do it."})
    over(bench, name)
    same_results(bench, len(calls), refused=refused)
    for its, key, at in drew:
        for side in bench.sides:
            side.own[its] = json.loads(results(side)[at - len(calls)][1])[key]
    bench.get(f"{CONVERSATIONS}/<{name}>", near=(*NEAR, "output"), own=OWN)


def test_its_memory(bench):
    entry = {"name": "stops-hold", "kind": "finding", "description": "Stops are met où they stand", "body": "Seen on 12 days.\n\nÀ relire."}
    does(bench, "remembers", ("memory_save", entry), ("memory_save", {**entry, "body": "Seen on 13 days."}), ("memory_save", {**entry, "body": "13", "revision": 9}),
         ("memory_save", {**entry, "name": "Not a name"}), ("memory_save", {**entry, "name": "a-key", "body": "sk-ant-api03-" + "a1B2" * 12}), refused=(1, 2, 3, 4))
    does(bench, "remembers", ("memory_read", {"names": ["stops-hold"]}), ("memory_save", {**entry, "body": "Seen on 13 days.", "revision": 1}),
         ("memory_forget", {"name": "stops-hold", "revision": 1, "why": "Old."}), ("memory_forget", {"name": "nothing-here", "revision": 1, "why": "Old."}), refused=(2, 3), again=True)
    bench.get("/api/agent/memory/stops-hold", status=None, own=OWN)
    does(bench, "remembers", ("memory_forget", {"name": "stops-hold", "revision": 2, "why": "No longer so."}), ("memory_list", {}), again=True)
    for page in ("", "/history"):
        bench.get(f"/api/agent/memory{page}", own=OWN)


def test_its_verdicts(bench, told):  # noqa: F811
    position = bench.get("/api/positions?limit=40", own=OWN).json()["items"][0]["position_id"]
    slug = first_slug(bench)
    does(bench, "judges", *(("set_verdict", {"about": about, "tone": tone, "line": "It rests on 12 days, pas plus."}) for about, tone in (
        (f"run:{told['idea']}", "mixed"), (f"rule:{RULE}", "negative"), (f"day:{LAST}", "positive"), (f"position:{position}", "neutral"), (f"luxalgo:{slug}", "positive"),
        ("run:20200101-000000-abcdef", "mixed"), ("rule:nothing", "mixed"), ("luxalgo:nothing-here", "mixed"), ("day:2026-13-45", "mixed"), (f"run:{told['idea']}", "good"),
    )), refused=(5, 6, 7, 8, 9))
    bench.get(f"/api/agent/verdicts?about=run:{told['idea']}&about=rule:{RULE}&about=day:{LAST}&about=position:{position}&about=luxalgo:{slug}", own=OWN)


def test_a_chart(bench):
    days = [{"t": f"2026-12-{day:02}", "real": day * 1.5, "paper": None if day == 3 else -day} for day in range(1, 8)]
    chart = {"title": "Real and paper", "kind": "line", "series": [{"key": "real", "label": "Réel"}, {"key": "paper", "label": "Paper"}], "source": "data_trades"}
    bars = {**chart, "kind": "bar", "categories": [{"label": "Mon", "real": 1, "paper": 2.5}, {"label": "Tue", "real": -1, "paper": 0}]}
    does(bench, "draws", ("show_chart", {**chart, "points": days, "references": [{"value": 0, "label": "Zero"}], "unit": "%"}),
         ("show_chart", {**bars, "series": bars["series"][:1], "categories": [{"label": "Mon", "real": 1}, {"label": "Tue", "real": -1}], "tone": "sign"}),
         ("show_chart", {**bars, "tone": "sign"}), ("show_chart", {**chart, "points": []}), ("show_chart", {**chart, "points": [{"t": "yesterday", "real": 1}]}),
         refused=(2, 3, 4))


def test_what_it_says_of_a_script(bench, told):  # noqa: F811
    script = told["crosses"]
    does(bench, "describes", ("describe_script", {"script_id": script, "family": "Crosses", "how_it_works": "# How\n\nTwo means that cross, à la hausse.", "revision": 0}),
         ("describe_script", {"script_id": script, "how_it_works": "Again.", "revision": 0}), ("describe_script", {"script_id": "abababababab", "family": "x"}),
         ("describe_script", {"script_id": script}), refused=(1, 2, 3))
    bench.get(f"/api/ta/scripts/{script}", near=NEAR, own=OWN)


def test_what_it_proposes_is_applied(bench, told):  # noqa: F811
    does(bench, "proposes", ("pine_save", {"source": SCRIPT, "name": "Its cross"}), drew=[("mine", "id", 0)])
    why = {"title": "Try it", "rationale": "It trades less, à peine."}
    script = {"from_script_id": "<mine>", "from_version": 1, "name": "A new cross", **why}
    does(bench, "proposes", ("propose_new_script", script), ("propose_new_script", {**script, "from_version": 9}), ("propose_new_script", {**script, "name": ""}), refused=(1, 2), again=True,
         drew=[("new_script", "proposal", 0)])
    rule = {"name": "A new rule", "after_proposal": "<new_script>", "asset": "capital/US100", "indice": "us100", "bars": "5", "side": "bid",
            "alerts": {"Up": "long", "Down": "short"}, "mode": "shadow", "runs": [told["idea"]], **why}
    does(bench, "proposes", ("propose_new_rule", rule), ("propose_new_rule", {**rule, "asset": "saxo/1"}), ("propose_new_rule", {**rule, "bars": "7x"}),
         ("propose_new_rule", {**rule, "alerts": {"Up": "sideways"}}), ("propose_new_rule", {**rule, "runs": []}), ("propose_rule_change", {"rule_id": RULE, "history_days": 2, **why}),
         ("propose_rule_change", {"rule_id": RULE, "script_version": 99, **why}), ("propose_rule_change", {"rule_id": "nothing", "history_days": 2, **why}),
         ("propose_rule_change", {"rule_id": RULE, **why}), refused=(1, 2, 3, 4, 6, 7, 8), again=True,
         drew=[("new_rule", "proposal", 0), ("changed_rule", "proposal", 5)])
    time.sleep(1.1)  # the scripts are listed by the second of their last change
    # The rule waits for the script it is to run.
    bench.ask("POST", f"{CONVERSATIONS}/<proposes>/proposals/<new_rule>/apply", json={}, near=NEAR, own=OWN)
    for proposal in ("new_script", "new_rule", "changed_rule", "changed_rule"):
        bench.ask("POST", f"{CONVERSATIONS}/<proposes>/proposals/<{proposal}>/apply", json={}, near=NEAR, own=OWN)
    names = [rule["name"] for rule in bench.get("/api/ta/rules", near=NEAR, own=OWN).json()["rules"]]
    assert "A new rule" in names, names
    assert "A new cross" in [one["name"] for one in bench.get("/api/ta/scripts", near=NEAR, own=OWN).json()["items"]]
    bench.get(f"{CONVERSATIONS}/<proposes>", near=NEAR, own=OWN)
    bench.get("/api/agent/artefacts", near=NEAR, own=OWN)


def test_what_it_proposes_is_dismissed(bench):
    does(bench, "dismissed", ("propose_rule_change", {"rule_id": RULE, "history_days": 3, "title": "Longer", "rationale": "Its warm-up is short."}), drew=[("let_be", "proposal", 0)])
    for _ in range(2):
        bench.ask("POST", f"{CONVERSATIONS}/<dismissed>/proposals/<let_be>/dismiss", near=NEAR, own=OWN)
    bench.get(f"{CONVERSATIONS}/<dismissed>", near=NEAR, own=OWN)


def test_a_request_stopped_and_one_taken_up_again(bench):
    look = (("ops_health", {}),)
    for side in bench.sides:
        side.anthropic.says([{**turn(side, *look), "after": 1.5}, turn(side, "It looks well.")])
        side.asked_before = len(side.anthropic.messages())
    keep(bench, "stopped", "POST", CONVERSATIONS, json={"prompt": "How is it?"})
    for side in bench.sides:
        until(lambda: len(side.anthropic.messages()) > side.asked_before)
    bench.ask("POST", f"{CONVERSATIONS}/<stopped>/stop", status=200, near=NEAR, own=OWN)
    over(bench, "stopped")
    assert bench.get(f"{CONVERSATIONS}/<stopped>", near=(*NEAR, "output"), own=OWN).json()["status"] == "idle"
    bench.ask("POST", f"{CONVERSATIONS}/<stopped>/stop", status=409)
    bench.ask("POST", f"{CONVERSATIONS}/<stopped>/retry", status=409)
    for side in bench.sides:
        side.anthropic.says([{"status": 400, "body": {"type": "error", "error": {"type": "invalid_request_error", "message": "Not so"}}}, turn(side, "It does now.")])
    bench.ask("POST", f"{CONVERSATIONS}/<stopped>/requests", json={"prompt": "And now?"}, near=NEAR, own=OWN)
    over(bench, "stopped")
    assert bench.get(f"{CONVERSATIONS}/<stopped>", near=(*NEAR, "output"), own=OWN).json()["status"] == "failed"
    bench.ask("POST", f"{CONVERSATIONS}/<stopped>/retry", status=200, near=NEAR, own=OWN)
    over(bench, "stopped")
    bench.get(f"{CONVERSATIONS}/<stopped>", near=(*NEAR, "output"), own=OWN)
    assert [message.json["messages"] for message in bench.python.anthropic.messages()[-2:]][-1], "nothing was asked again"


def test_the_stream_of_a_conversation(bench):
    said = "A long answer, à lire. " * 40
    scripted(bench, ("First.",))
    keep(bench, "told", "POST", CONVERSATIONS, json={"prompt": "Tell me."})
    over(bench, "told")
    heard, texts = {side.name: [] for side in bench.sides}, {}

    def listens(side) -> None:
        with side.browser.stream("GET", f"{CONVERSATIONS}/{side.own['told']}/stream", timeout=30) as stream:
            kind = None
            for line in stream.iter_lines():
                if line.startswith("event: "):
                    kind = line[7:]
                elif line.startswith("data: "):
                    heard[side.name].append((kind, json.loads(line[6:])))
                    if kind == "changed" and any(one == "delta" for one, _ in heard[side.name]):
                        return

    listeners = [threading.Thread(target=listens, args=(side,), daemon=True) for side in bench.sides]
    for listener in listeners:
        listener.start()
    for side in bench.sides:
        until(lambda: heard[side.name])
    scripted(bench, (said,))
    bench.ask("POST", f"{CONVERSATIONS}/<told>/requests", json={"prompt": "At length."}, near=NEAR, own=OWN)
    for listener in listeners:
        listener.join(30)
    over(bench, "told")
    for side in bench.sides:
        texts[side.name] = [(sorted(data), data) for kind, data in heard[side.name] if kind == "delta"]
        assert heard[side.name][0] == ("connected", {}) and texts[side.name], heard[side.name][:5]
    (python_keys, python), (go_keys, go) = texts["python"][0], texts["go"][0]
    assert python_keys == go_keys and {key: value for key, value in python.items() if key != "text"} == {key: value for key, value in go.items() if key != "text"}
    assert {kind for kind, _ in heard["python"]} == {kind for kind, _ in heard["go"]}, heard
    whole = ["".join(data["text"] for _, data in texts[name]) for name in ("python", "go")]
    assert whole[0] == whole[1] == said, whole


def test_a_task_that_waits_is_stopped(bench):
    scripted(bench, (("ask_operator", {"question": "Long or short?", "choices": ["long", "short"], "why": "Budget."}),), ("I wait.",))
    keep(bench, "waits", "POST", "/api/agent/tasks", json={"goal": "Find one.", "budget": {"usd": 1, "backtests": 2, "hours": 1}})
    for side in bench.sides:
        until(lambda: side.ask("GET", f"{CONVERSATIONS}/<waits>").json()["task"].get("question"), 90)
    over(bench, "waits")
    bench.ask("POST", f"{CONVERSATIONS}/<waits>/task/stop", status=200, near=NEAR, own=(*OWN, "deadline"))
    bench.ask("POST", f"{CONVERSATIONS}/<waits>/task/stop", status=409)
    bench.ask("POST", f"{CONVERSATIONS}/<waits>/task/answer", json={"answer": "long"}, status=409)
    bench.get(f"{CONVERSATIONS}/<waits>", near=NEAR, own=(*OWN, "deadline"))


def test_a_routine_run_now(bench):
    read = "/api/agent/routines"
    fields = {"name": "Weekly", "goal": "Find something.", "schedule": {"every": "week", "weekday": 5, "time": "10:00"}, "telegram": False,
              "budget": {"usd": 1, "backtests": 1, "hours": 1}}
    for side in bench.sides:
        answer = side.ask("POST", read, json={**fields, "revision": side.ask("GET", read).json()["revision"]})
        assert answer.status_code == 201, answer.text
        side.own["routine"] = answer.json()["routine"]["id"]
    scripted(bench, (("task_done", {"conclusion": "Nothing found.", "next_hypotheses": []}),), ("Concluded.",))
    keep(bench, "ran", "POST", f"{read}/<routine>/run", key="conversation")
    for side in bench.sides:
        until(lambda: side.ask("GET", f"{CONVERSATIONS}/<ran>").json()["task"]["state"] != "working", 90)
    over(bench, "ran")
    bench.get(f"{CONVERSATIONS}/<ran>", near=NEAR, own=(*OWN, "deadline"))
    bench.get(read, near=NEAR, own=(*OWN, "started_at", "last_started_at", "next_at"))


def test_luxalgos_library(bench):
    slug = first_slug(bench)
    does(bench, "library", ("luxalgo_tools", {}), ("luxalgo_tools", {"group": "library"}), ("luxalgo_tools", {"tool": "library_search"}), ("luxalgo_tools", {"tool": "journal_add_trade"}),
         ("luxalgo_call", {"tool": "library_search", "arguments": {"query": "trend"}}), ("luxalgo_call", {"tool": "library_search", "arguments": {}}),
         ("luxalgo_call", {"tool": "library_nothing"}), ("luxalgo_known", {"slugs": [slug, "nothing-here"]}), ("luxalgo_save_script", {"slug": slug}),
         ("luxalgo_save_script", {"slug": "nothing-here"}), refused=(3, 5, 6, 8, 9))
    assert landed(bench, begun(bench), code="made-up-code").json()["signed_in"] is True
    view = {"slug": slug, "day": LAST.isoformat(), "asset": "capital/US100", "bars": "5"}
    does(bench, "library", ("luxalgo_view", view), ("luxalgo_view", {**view, "day": "2020-01-06"}), ("luxalgo_save_script", {"slug": slug, "name": "Taken from the Library"}),
         again=True, drew=[("taken", "id", 2)])
    checked(bench, slug)  # each console checks what was taken in its own time
    does(bench, "knows", ("luxalgo_known", {"slugs": [slug]}))
    bench.get("/api/luxalgo/known", near=NEAR, own=(*OWN, "taken_at", "checked_at", "at"))
    listed = bench.get("/api/ta/scripts", near=NEAR, own=(*OWN, "picture_url")).json()["items"]
    assert any(one["name"] == "Taken from the Library" for one in listed), listed
