"""
What the AI agent does with tools of its own: its memory, its verdicts, a chart, what it says of a script, the script and the
rules it proposes, and LuxAlgo's Library. What each call is answered, then the pages of what it changed, once the operator
applied what waits for them.
"""

import json
import threading

import pytest

from conformance.admin import test_luxalgo
from conformance.admin.runs import RULE
from conformance.admin.test_agent_subjects import SETTINGS as SUBJECTS
from conformance.admin.test_backtests import LAST, made, told  # noqa: F401 (the bench's data)
from conformance.admin.test_endpoint import SCRIPT
from conformance.admin.test_endpoint_agent import CONVERSATIONS, keep, over, results, scripted, with_its_key
from conformance.admin.test_endpoint_agent import environment as an_agent
from conformance.admin.test_luxalgo import begun, checked, first_slug, landed
from conformance.harness import until

SETTINGS = {**SUBJECTS, "admin.luxalgo_enabled": True}


def environment(bench) -> dict:
    return {**an_agent(bench), **test_luxalgo.environment(bench)}


@pytest.fixture(scope="module", autouse=True)
def with_a_key(bench) -> None:
    with_its_key(bench)


def does(bench, name: str, *calls, refused=(), again: bool = False) -> list:
    """The agent makes those calls, in a conversation or in one more request of it: what each was answered."""
    scripted(bench, calls, ("Done.",))
    if again:
        bench.post(f"{CONVERSATIONS}/<{name}>/requests", {"prompt": "Go on."})
    else:
        keep(bench, name, CONVERSATIONS, {"prompt": "Do it."})
    assert over(bench, name)["status"] == "idle"
    return results(bench, len(calls), refused)


def test_its_memory(bench):
    def held() -> dict:
        return {one["name"]: one for one in bench.get("/api/agent/memory").json()["entries"]}

    entry = {"name": "stops-hold", "kind": "finding", "description": "Stops are met où they stand", "body": "Seen on 12 days.\n\nÀ relire."}
    said = does(bench, "remembers", ("memory_save", entry), ("memory_save", {**entry, "body": "Seen on 13 days."}), ("memory_save", {**entry, "body": "13", "revision": 9}),
                ("memory_save", {**entry, "name": "Not a name"}), ("memory_save", {**entry, "name": "a-key", "body": "sk-ant-api03-" + "a1B2" * 12}), refused=(1, 2, 3, 4))
    assert (said[0]["created"], said[0]["revision"]) == ("stops-hold", 1) and "read it first" in said[1] and "changed since it was read" in said[2] and "a secret" in said[4], said
    kept = held()
    assert list(kept) == ["stops-hold"] and {key: kept["stops-hold"][key] for key in entry} == entry and kept["stops-hold"]["created_in"] == bench.own["remembers"], kept
    said = does(bench, "remembers", ("memory_read", {"names": ["stops-hold"]}), ("memory_save", {**entry, "body": "Seen on 13 days.", "revision": 1}),
                ("memory_forget", {"name": "stops-hold", "revision": 1, "why": "Old."}), ("memory_forget", {"name": "nothing-here", "revision": 1, "why": "Old."}), refused=(2, 3), again=True)
    assert said[0]["entries"][0]["body"] == entry["body"] and said[1]["revision"] == 2 and "No memory entry 'nothing-here'" in said[3], said
    kept = held()["stops-hold"]
    assert (kept["body"], kept["revision"], kept["read_by"]) == ("Seen on 13 days.", 2, f"agent:{bench.own['remembers']}"), kept
    said = does(bench, "remembers", ("memory_forget", {"name": "stops-hold", "revision": 2, "why": "No longer so."}), ("memory_list", {}), again=True)
    assert said[0]["forgotten"] == "stops-hold" and held() == {}, said
    history = [(one["action"], one["by"], one["request"], one.get("why")) for one in bench.get("/api/agent/memory/history").json()["items"]]
    assert history == [("forgotten", "agent", 2, "No longer so."), ("changed", "agent", 1, None), ("created", "agent", 0, None)], history


def test_its_verdicts(bench, told):  # noqa: F811
    position = bench.get("/api/positions?limit=40").json()["items"][0]["position_id"]
    abouts = {f"run:{told['idea']}": "mixed", f"rule:{RULE}": "negative", f"day:{LAST}": "positive", f"position:{position}": "neutral", f"luxalgo:{first_slug(bench)}": "positive"}
    wrong = ("run:20200101-000000-abcdef", "rule:nothing", "luxalgo:nothing-here", "day:2026-13-45")
    line = "It rests on 12 days, pas plus."
    said = does(bench, "judges", *(("set_verdict", {"about": about, "tone": tone, "line": line}) for about, tone in (*abouts.items(), *((one, "mixed") for one in wrong), (f"run:{told['idea']}", "good"))),
                refused=(5, 6, 7, 8, 9))
    assert [one["set"] for one in said[:5]] == list(abouts) and all("Nothing to judge" in one for one in said[5:7]) and "has no indicator nothing-here" in said[7], said
    shown = bench.get("/api/agent/verdicts?" + "&".join(f"about={about}" for about in abouts)).json()["items"]
    assert {about: (one["tone"], one["line"], one["conversation"]) for about, one in shown.items()} == {about: (tone, line, bench.own["judges"]) for about, tone in abouts.items()}, shown


def test_a_chart(bench):
    days = [{"t": f"2026-12-{day:02}", "real": day * 1.5, "paper": None if day == 3 else -day} for day in range(1, 8)]
    chart = {"title": "Real and paper", "kind": "line", "series": [{"key": "real", "label": "Réel"}, {"key": "paper", "label": "Paper"}], "source": "data_trades"}
    bars = {**chart, "kind": "bar", "categories": [{"label": "Mon", "real": 1, "paper": 2.5}, {"label": "Tue", "real": -1, "paper": 0}]}
    said = does(bench, "draws", ("show_chart", {**chart, "points": days, "references": [{"value": 0, "label": "Zero"}], "unit": "%"}),
                ("show_chart", {**bars, "series": bars["series"][:1], "categories": [{"label": "Mon", "real": 1}, {"label": "Tue", "real": -1}], "tone": "sign"}),
                ("show_chart", {**bars, "tone": "sign"}), ("show_chart", {**chart, "points": []}), ("show_chart", {**chart, "points": [{"t": "yesterday", "real": 1}]}),
                refused=(2, 3, 4))
    assert "Bars coloured by their sign are one series" in said[2] and all("A line needs points" in one for one in said[3:]), said
    line, bar = bench.get(f"{CONVERSATIONS}/<draws>").json()["requests"][0]["charts"]
    assert (line["points"], line["unit"], line["references"]) == (days, "%", [{"value": 0, "label": "Zero"}]), line
    assert (bar["kind"], bar["tone"], [one["real"] for one in bar["categories"]]) == ("bar", "sign", [1, -1]), bar


def test_what_it_says_of_a_script(bench, told):  # noqa: F811
    script, how = told["crosses"], "# How\n\nTwo means that cross, à la hausse."
    said = does(bench, "describes", ("describe_script", {"script_id": script, "family": "Crosses", "how_it_works": how, "revision": 0}),
                ("describe_script", {"script_id": script, "how_it_works": "Again.", "revision": 0}), ("describe_script", {"script_id": "abababababab", "family": "x"}),
                ("describe_script", {"script_id": script}), refused=(1, 2, 3))
    assert (said[0]["described"], said[0]["how_it_works_revision"]) == (script, 1) and "was saved meanwhile" in said[1], said
    kept = bench.get(f"/api/ta/scripts/{script}/how-it-works").json()
    assert (kept["text"], kept["revision"], kept["by"]) == (how, 1, f"agent:{bench.own['describes']}"), kept
    assert bench.get(f"/api/ta/scripts/{script}").json()["family"] == "Crosses"


def test_what_it_proposes_is_applied(bench, told):  # noqa: F811
    bench.own["mine"] = does(bench, "proposes", ("pine_save", {"source": SCRIPT, "name": "Its cross"}))[0]["id"]
    why = {"title": "Try it", "rationale": "It trades less, à peine."}
    script = {"from_script_id": "<mine>", "from_version": 1, "name": "A new cross", **why}
    said = does(bench, "proposes", ("propose_new_script", script), ("propose_new_script", {**script, "from_version": 9}), ("propose_new_script", {**script, "name": ""}), refused=(1, 2), again=True)
    assert "No version 9 of script" in said[1] and "A name is needed" in said[2], said
    bench.own["new_script"] = said[0]["proposal"]
    rule = {"name": "A new rule", "after_proposal": "<new_script>", "asset": "capital/US100", "indice": "us100", "bars": "5", "side": "bid",
            "alerts": {"Up": "long", "Down": "short"}, "mode": "shadow", "runs": [told["idea"]], **why}
    said = does(bench, "proposes", ("propose_new_rule", rule), ("propose_new_rule", {**rule, "asset": "saxo/1"}), ("propose_new_rule", {**rule, "bars": "7x"}),
                ("propose_new_rule", {**rule, "alerts": {"Up": "sideways"}}), ("propose_new_rule", {**rule, "runs": []}), ("propose_rule_change", {"rule_id": RULE, "history_days": 2, **why}),
                ("propose_rule_change", {"rule_id": RULE, "script_version": 99, **why}), ("propose_rule_change", {"rule_id": "nothing", "history_days": 2, **why}),
                ("propose_rule_change", {"rule_id": RULE, **why}), refused=(1, 2, 3, 4, 6, 7, 8), again=True)
    for at, words in ((1, "asset is capital/<EPIC>"), (2, "Bars of time are"), (3, "The action of 'Up' must be one of"), (4, "Name the finished runs"), (6, "has no version 99"), (7, "No rule 'nothing'"), (8, "Nothing to change")):
        assert words in said[at], said[at]
    bench.own["new_rule"], bench.own["changed_rule"] = said[0]["proposal"], said[5]["proposal"]

    def applied(proposal: str, status: int = 200) -> dict:
        return bench.post(f"{CONVERSATIONS}/<proposes>/proposals/<{proposal}>/apply", {}, status=status).json()

    assert "Create the new script first" in applied("new_rule", 409)["detail"]
    script, rule = applied("new_script")["result"]["script_id"], applied("new_rule")["result"]["rule_id"]
    assert applied("changed_rule")["changes"] == {"history_days": {"before": None, "after": 2}}
    assert "was applied already" in applied("changed_rule", 409)["detail"]
    rules = {one["id"]: one for one in bench.get("/api/ta/rules").json()["rules"]}
    assert (rules[rule]["name"], rules[rule]["mode"], rules[rule]["script"]["id"], rules[RULE]["history_days"]) == ("A new rule", "shadow", script, 2), rules
    names = {one["name"]: one.get("made_by") for one in bench.get("/api/ta/scripts").json()["items"]}
    assert (names["A new cross"], names["Its cross"]) == (None, "claude"), "what is applied is the operator's"
    assert {one["status"] for one in bench.get(f"{CONVERSATIONS}/<proposes>").json()["proposals"]} == {"applied"}
    made_here = [(one["kind"], one["id"]) for one in bench.get("/api/agent/artefacts").json()["items"] if one["conversation"] == bench.own["proposes"]]
    three = [bench.own[name] for name in ("changed_rule", "new_rule", "new_script")]
    assert made_here == [*(("applied", one) for one in three), *(("proposal", one) for one in three), ("script", bench.own["mine"])], made_here


def test_what_it_proposes_is_dismissed(bench):
    [said] = does(bench, "dismissed", ("propose_rule_change", {"rule_id": RULE, "history_days": 3, "title": "Longer", "rationale": "Its warm-up is short."}))
    bench.own["let_be"] = said["proposal"]
    dismiss = f"{CONVERSATIONS}/<dismissed>/proposals/<let_be>/dismiss"
    assert bench.post(dismiss).json()["status"] == "dismissed"
    assert "was dismissed already" in bench.post(dismiss, status=409).text
    assert next(one["history_days"] for one in bench.get("/api/ta/rules").json()["rules"] if one["id"] == RULE) != 3


def test_a_request_stopped_and_one_taken_up_again(bench):
    api = bench.anthropic
    api.says([api.turn(("ops_health", {}), after=1.5), api.turn("It looks well.")])
    before = len(api.messages())
    keep(bench, "stopped", CONVERSATIONS, {"prompt": "How is it?"})
    until(lambda: len(api.messages()) > before)
    bench.post(f"{CONVERSATIONS}/<stopped>/stop")
    stopped = over(bench, "stopped")
    [asked] = stopped["requests"]
    assert (stopped["status"], asked["status"], asked["detail"], asked["steps"]) == ("idle", "stopped", "Stopped by the operator", []), stopped
    bench.post(f"{CONVERSATIONS}/<stopped>/stop", status=409)
    bench.post(f"{CONVERSATIONS}/<stopped>/retry", status=409)
    refused = {"status": 400, "body": {"type": "error", "error": {"type": "invalid_request_error", "message": "Not so"}}}
    api.says([refused, api.turn("It does now.")])
    bench.post(f"{CONVERSATIONS}/<stopped>/requests", {"prompt": "And now?"})
    failed = over(bench, "stopped")
    assert (failed["status"], failed["requests"][-1]["status"]) == ("failed", "failed") and "The Claude API refused the request: Error code: 400" in failed["error"], failed
    bench.post(f"{CONVERSATIONS}/<stopped>/retry")
    again = over(bench, "stopped")
    assert (again["status"], again["error"], len(again["requests"]), again["requests"][-1]["answer"]["text"]) == ("idle", None, 2, "It does now."), again


def test_the_stream_of_a_conversation(bench):
    said = "A long answer, à lire. " * 40
    scripted(bench, ("First.",))
    keep(bench, "told", CONVERSATIONS, {"prompt": "Tell me."})
    over(bench, "told")
    heard = []

    def listens() -> None:
        with bench.browser.stream("GET", bench.its(f"{CONVERSATIONS}/<told>/stream"), timeout=30) as stream:
            kind = None
            for line in stream.iter_lines():
                if line.startswith("event: "):
                    kind = line[7:]
                elif line.startswith("data: "):
                    heard.append((kind, json.loads(line[6:])))
                    if kind == "changed" and any(one == "delta" for one, _ in heard):
                        return

    listener = threading.Thread(target=listens, daemon=True)
    listener.start()
    until(lambda: heard)
    scripted(bench, (said,))
    bench.post(f"{CONVERSATIONS}/<told>/requests", {"prompt": "At length."})
    listener.join(30)
    over(bench, "told")
    pieces = [data for kind, data in heard if kind == "delta"]
    assert heard[0] == ("connected", {}) and {kind for kind, _ in heard} == {"connected", "changed", "delta"}, heard[:5]
    whole = ""
    for piece in pieces:  # each says where it goes
        assert (piece["request"], piece["part"], piece["offset"]) == (1, "text", len(whole)), piece
        whole += piece["text"]
    assert whole == said, whole


def test_a_task_that_waits_is_stopped(bench):
    scripted(bench, (("ask_operator", {"question": "Long or short?", "choices": ["long", "short"], "why": "Budget."}),), ("I wait.",))
    keep(bench, "waits", "/api/agent/tasks", {"goal": "Find one.", "budget": {"usd": 1, "backtests": 2, "hours": 1}})
    until(lambda: bench.get(f"{CONVERSATIONS}/<waits>").json()["task"].get("question"), 90)
    over(bench, "waits")
    bench.post(f"{CONVERSATIONS}/<waits>/task/stop")
    bench.post(f"{CONVERSATIONS}/<waits>/task/stop", status=409)
    bench.post(f"{CONVERSATIONS}/<waits>/task/answer", {"answer": "long"}, status=409)
    task = bench.get(f"{CONVERSATIONS}/<waits>").json()["task"]
    assert (task["state"], task["ended_because"], task["question"]) == ("ended", "stopped by the operator", None), task


def test_a_routine_run_now(bench):
    routines = "/api/agent/routines"
    fields = {"name": "Weekly", "goal": "Find something.", "schedule": {"every": "week", "weekday": 5, "time": "10:00"}, "telegram": False,
              "budget": {"usd": 1, "backtests": 1, "hours": 1}}
    bench.own["routine"] = bench.post(routines, {**fields, "revision": bench.get(routines).json()["revision"]}, status=201).json()["routine"]["id"]
    scripted(bench, (("task_done", {"conclusion": "Nothing found.", "next_hypotheses": []}),), ("Concluded.",))
    keep(bench, "ran", f"{routines}/<routine>/run", key="conversation")
    until(lambda: bench.get(f"{CONVERSATIONS}/<ran>").json()["task"]["state"] != "working", 90)
    ran = over(bench, "ran")
    assert (ran["task"]["by"], ran["task"]["state"], ran["task"]["conclusion"]["conclusion"]) == (f"routine:{bench.own['routine']}", "done", "Nothing found."), ran["task"]
    [routine] = bench.get(routines).json()["routines"]
    assert [one["conversation"] for one in routine["runs"]] == [bench.own["ran"]] and routine["next"] > ran["created_at"], routine


def test_luxalgos_library(bench):
    slug = first_slug(bench)
    said = does(bench, "library", ("luxalgo_tools", {}), ("luxalgo_tools", {"group": "library"}), ("luxalgo_tools", {"tool": "library_search"}), ("luxalgo_tools", {"tool": "journal_add_trade"}),
                ("luxalgo_call", {"tool": "library_search", "arguments": {"query": "trend"}}), ("luxalgo_call", {"tool": "library_search", "arguments": {}}),
                ("luxalgo_call", {"tool": "library_nothing"}), ("luxalgo_known", {"slugs": [slug, "nothing-here"]}), ("luxalgo_save_script", {"slug": slug}),
                ("luxalgo_save_script", {"slug": "nothing-here"}), refused=(3, 5, 6, 8, 9))
    every, library, search, *_ = said
    assert {tool["group"] for tool in library["tools"]} == {"library"} and len(every["tools"]) > len(library["tools"]) and not [tool for tool in every["tools"] if "journal" in tool["name"]], every
    assert search["input_schema"]["required"] == ["query"] and slug in [one["slug"] for one in said[4]["results"]] and said[7][slug]["scripts"] == [], said
    assert all("is not one of the LuxAlgo tools WATA calls" in said[at] for at in (3, 6)) and "'query' is a required property" in said[5], said
    assert "sign in to LuxAlgo" in said[8] and "Unknown indicator slug 'nothing-here'" in said[9], said
    assert landed(bench, begun(bench), code="made-up-code")["signed_in"] is True
    view = {"slug": slug, "day": LAST.isoformat(), "asset": "capital/US100", "bars": "5"}
    seen, unseen, taken = does(bench, "library", ("luxalgo_view", view), ("luxalgo_view", {**view, "day": "2020-01-06"}),
                               ("luxalgo_save_script", {"slug": slug, "name": "Taken from the Library"}), again=True)
    assert (seen["ok"], seen["view"]["day"], seen["view"]["bars"]) == (True, view["day"], "5 min") and "No bar of capital/US100" in unseen["error"]["message"], (seen["view"], unseen)
    assert (taken["saved"], taken["origin"]["slug"], taken["origin"]["licence"]) == (True, slug, seen["indicator"]["licence"]), taken
    checked(bench, slug)  # in the console's own time
    [known] = does(bench, "knows", ("luxalgo_known", {"slugs": [slug]}))
    assert ([one["id"] for one in known[slug]["scripts"]], known[slug]["compat"]["state"], known[slug]["verdict"]["tone"]) == ([taken["id"]], "runs", "positive"), known
    assert [one["slug"] for one in bench.get("/api/luxalgo/known").json()["items"]] == [slug]
    script = next(one for one in bench.get("/api/ta/scripts").json()["items"] if one["id"] == taken["id"])
    assert (script["name"], script["made_by"], script["origin"]["slug"]) == ("Taken from the Library", "claude", slug), script
