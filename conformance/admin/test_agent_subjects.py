"""
What the AI agent is told of what its conversations are about: runs, a day of one, a script, a signal rule, a position, a
signal, a trading day, an incident, and what is reviewed before it is saved. The console reads each with the agent's own
tools; what it then sends to the Claude API is looked at.

The day of a run is drawn by the runner, which needs Node 22 on the PATH.
"""

import datetime
import json

import pytest

from conformance.admin import runs
from conformance.admin.runs import RULE
from conformance.admin.test_agent_pages import environment  # noqa: F401 (the bench's stand-in of the API)
from conformance.admin.test_backtests import CHART, LAST, PERIOD, WEEK, crosses, made, told  # noqa: F401 (the bench's data)
from conformance.admin.test_endpoint_agent import CONVERSATIONS, keep, over, with_its_key
from conformance.admin.world import NOW

SETTINGS = {
    "admin.ai_agent.enabled": True, "admin.config_edit_enabled": True, "admin.actions_enabled": True, "admin.mcp.min_free_disk_gb": 1,
    "trade.config.capital_feed": {"enabled": True, "instruments": [{"epic": "US100", "label": "us100"}]},
}


@pytest.fixture(scope="module", autouse=True)
def with_a_key(bench) -> None:
    with_its_key(bench)


def asked(bench, path: str, body: dict) -> str:
    """A conversation begun and waited for: what the API was sent of it, a picture by its kind."""
    keep(bench, "asked", path, body)
    assert over(bench, "asked")["status"] == "idle"
    found = []
    for message in bench.anthropic.messages()[-1].json["messages"]:
        for block in [{"type": "text", "text": message["content"]}] if isinstance(message["content"], str) else message["content"]:
            found.append(f"[picture: {block['source']['media_type']}]" if block["type"] == "image" else block["text"])
    return "\n".join(found)


def about(bench, subject: dict, **more) -> str:
    said = asked(bench, CONVERSATIONS, {"prompt": "Why?", "subject": subject, **more})
    assert "The operator shares " in said and "\nWhy?\nThis request may make up to 60 tool calls" in said, said
    return said


def read(said: str, heading: str):
    """What is under a heading of it, by how the heading begins: the JSON of the line below."""
    lines = said.split("\n")
    at = next(at for at, line in enumerate(lines) if line.startswith(heading) and line.endswith(":"))
    return json.loads(next(line for line in lines[at + 1:] if line.strip()))


def test_the_runs(bench, told):  # noqa: F811
    for name in ("idea", "journal", "sweep", "capped", "check", "damaged", "failed", "killed", "of the night"):
        run = told[name]
        page, kept, said = bench.get(f"{runs.RUNS}/{run}").json(), bench.files(f"/app/var/lib/backtests/runs/{run}"), about(bench, {"kind": "run", "id": run})
        summary, settings = read(said, "Its summary"), read(said, "Its settings")
        assert (summary["id"], summary["name"], summary["state"]) == (run, page["request"]["name"], page["status"]["state"]), (name, summary)
        # As its page and its files have it; a damaged one's are not there to be read.
        assert summary["kind"] == "sweep" or (summary["headline"] or {}).get("trades") == ((page["summary"] or {}).get("figures") or {}).get("trades"), (name, summary["headline"])
        assert name == "damaged" and settings == {} or settings["settings"]["capital"] == kept["settings.json"]["settings"]["capital"], (name, settings)
        assert summary["state"] == "done" or summary["error"] == page["status"]["error"] != "", (name, summary)


def test_a_day_of_a_run(bench, told):  # noqa: F811
    alive = {"capital": 1000, "trading_start_hour": 0, "trading_end_hour": 24, "max_signal_age_seconds": 3600, "turbo_min_price": 0.5, "min_confidence": 0, "max_trades_per_day": 0}
    source = crosses(told) if runs.runs_scripts() else {"kind": "journal"}
    runs.asked(bench, "made", runs.RUNS, {**PERIOD, "source": source, "indice": "us100", "chart": CHART, "baseline": {"repetitions": 0}, "changes": alive, "name": "Crosses, été"})
    assert runs.ended(bench, "made") == ["done"]
    traded, losing = runs.left(bench, "made")["trades.json"], 0
    for shown in bench.get(f"{runs.RUNS}/<made>/days").json()["items"][:3]:
        day, said = shown["day"], about(bench, {"kind": "run", "id": "<made>", "day": shown["day"]})
        [line] = read(said, "The day among its days")["items"]
        assert (line["day"], line["trades"], line["day_percent"]) == (day, shown["trades"], shown["day_percent"]), (line, shown)
        view = read(said, "The day as the run ran it")
        assert view["ok"] and view["view"]["day"] == day and "[picture: image/png]" in said, view["view"]
        assert read(said, "The session that day was")["day"] == day
        lost = [trade for trade in traded if trade["day"] == day and trade["performance_percent"] < 0]
        assert said.count(": zoom with start ") == len(lost), (len(lost), said)
        losing += len(lost)
    assert losing, "no day of these lost"


def test_a_script_and_a_rule(bench, told):  # noqa: F811
    for script, version, more in ((told["crosses"], 1, {}), (told["crosses"], 1, {"version": 1}), ("cccccccccccc", 2, {})):
        said = read(about(bench, {"kind": "script", "id": script, **more}), "The operator shares the Pine script")
        stored = bench.get(f"/api/ta/scripts/{script}").json()
        assert (said["id"], said["name"], said["version"], said["source"]) == (script, stored["name"], version, stored["source"]), said
    said = read(about(bench, {"kind": "rule", "id": RULE}), "The operator shares the signal rule")
    rule = next(one for one in bench.get("/api/ta/rules").json()["rules"] if one["id"] == RULE)
    assert (said["id"], said["name"], said["mode"], said["script"]["id"]) == (RULE, rule["name"], rule["mode"], rule["script"]["id"]) and said["readiness"], said


def test_what_was_traded(bench):
    positions = bench.get("/api/positions?limit=40").json()["items"]
    for status in ("Open", "Closed"):
        position = next(one for one in positions if one["position_status"] == status)
        said = read(about(bench, {"kind": "position", "id": position["position_id"]}), "The operator shares the position")
        assert {key: said["position"][key] for key in ("position_id", "position_status", "position_close_reason")} == {
            key: position[key] for key in ("position_id", "position_status", "position_close_reason")}, said["position"]
        assert {one["position_id"] for one in said["requests"]} == {position["position_id"]}, said["requests"]
    signals = bench.get(f"/api/journal?from={WEEK}&to={LAST}&limit=500").json()["items"]
    for outcome in ("executed", "refused"):
        signal = next(one for one in signals if one["outcome"] == outcome and one["received_timestamp"])
        said = about(bench, {"kind": "signal", "id": signal["signal_uuid"], "day": signal["received_timestamp"][:10]})
        row = read(said, "Its row of the journal")
        assert (row["signal_uuid"], row["outcome"], row["reason"]) == (signal["signal_uuid"], outcome, signal["reason"]), row
        assert outcome == "refused" or read(said, "The position it opened")["position"]["position_id"] == signal["position_id"], said
    traded = 0
    for day in (WEEK, LAST, WEEK - datetime.timedelta(days=30), NOW.date()):
        said, that = about(bench, {"kind": "day", "id": day.isoformat()}), {"at": day.isoformat()}
        trades, received, refused = (read(said, heading) for heading in ("Its trades", "The signals it received", "What Saxo refused"))
        [rows] = bench.place.sql(f"""SELECT
            (SELECT count(*) FROM turbo_data_position WHERE (execution_time_close AT TIME ZONE 'Europe/Paris')::date = '{that['at']}') AS closed,
            (SELECT count(*) FROM signal_journal WHERE (decided_at AT TIME ZONE 'Europe/Paris')::date = '{that['at']}') AS signals,
            (SELECT count(*) FROM order_request WHERE (requested_at AT TIME ZONE 'Europe/Paris')::date = '{that['at']}' AND operation = 'place') AS orders""")
        assert (trades["total"], received["total"], refused["summary"]["orders_placed"]) == (rows["closed"], rows["signals"], rows["orders"]), (day, trades["summary"], rows)
        traded += trades["total"]
    assert traded > 10


def test_an_incident(bench):
    moment = f"{NOW - datetime.timedelta(minutes=50):%Y-%m-%d %H:%M}"
    for entry, log in (("saxo", "wata-trader-async"), ("trader", "wata-trader-async"), ("rabbitmq", None)):
        said = about(bench, {"kind": "incident", "id": entry, "at": moment})
        assert f"the incident {entry} at {moment} UTC" in said and entry in {one["id"] for one in read(said, "The admin's health now")["services"]}, said
        assert read(said, "What changed in the 2 hours before it")["to"].startswith(moment.replace(" ", "T")), said
        assert ("The lines of" in said) is bool(log) and (not log or read(said, f"The lines of {log} around {moment}")["entries"]), said


def test_a_page_of_the_documentation(bench):
    page = bench.get("/api/docs/pages/trading/exits").json()
    said = about(bench, {"kind": "doc", "id": "trading/exits"})
    assert f"The operator shares a page of WATA's documentation, {page['title']} (trading/exits), as your tools read it:" in said, said
    assert f"\n# {page['title']}\n\n{page['summary']}\n\nIts address in the console: /docs/trading/exits." in said, said
    bench.post(CONVERSATIONS, {"prompt": "Why?", "subject": {"kind": "doc", "id": "trading/nowhere"}}, status=404)


def test_several_at_once(bench, told):  # noqa: F811
    attach = [{"kind": "run", "id": told["journal"]}, {"kind": "script", "id": told["crosses"]}, {"kind": "day", "id": LAST.isoformat()}]
    said = about(bench, {"kind": "rule", "id": RULE}, attach=attach)
    shared = [line for line in said.split("\n") if line.startswith("The operator shares ")]
    assert [name in line for name, line in zip((RULE, told["journal"], told["crosses"], LAST.isoformat()), shared, strict=True)] == [True] * 4, shared
    for refused, status, why in (([*attach, attach[0]], 422, "is attached already"), ([*attach, *attach], 422, "at most 5 items"), ([{"kind": "run", "id": "20200101-000000-abcdef"}], 404, "No such backtest"),
                                 ([{"kind": "briefing", "id": "2026-12-02"}], 422, "Attach a run, a script")):
        assert why in bench.post(CONVERSATIONS, {"prompt": "x", "attach": refused}, status=status).text


# ── reviewed before it is saved ──


def test_a_change_of_config(bench):
    def changed(*changes) -> dict:
        config = bench.get("/api/config").json()["config"]
        for change in changes:
            change(config)
        return {"config": config}

    def the_stop(config):
        next(rule for rule in config["trade"]["rules"] if rule["rule_type"] == "day_trading")["rule_config"]["percent_profit_wanted_per_days"] = 2.25
        config["trade"]["config"]["position_management"]["performance_thresholds"]["stoploss_percent"] = -9.5

    def a_level(config):
        config["logging"]["level"] = "DEBUG"

    def a_wrong_one(config):
        config["trade"]["config"]["position_management"] = 5

    path, before = "/api/agent/reviews/config", bench.get("/api/config").json()
    said = read(asked(bench, path, changed(the_stop, a_level)), "The operator shares a change")
    assert {one["path"].rpartition(".")[2]: one["after"] for one in said["changes"]} == {"level": "DEBUG", "stoploss_percent": -9.5, "percent_profit_wanted_per_days": 2.25}, said
    assert set(said["testable"].values()) == {"stoploss_percent", "day_profit_target"} and "trader" in said["services"], said["testable"]
    said = asked(bench, path, {**changed(a_level), "prompt": "Is it wise é?", "effort": "low"})
    assert read(said, "The operator shares a change")["testable"] == {} and "\nIs it wise é?\n" in said, said
    for refused, why in ((changed(), "Nothing changed"), (changed(a_wrong_one), "Invalid configuration structure"), ({"config": {}}, "Nothing changed"), ({"config": 5}, "a valid dictionary")):
        assert why in bench.post(path, refused, status=422).text
    assert bench.get("/api/config").json() == before, "a review saves nothing"


def test_a_change_of_a_rule(bench, told):  # noqa: F811
    listed = bench.get("/api/ta/rules").json()
    fields = {**CHART, "indice": "us100", "alerts": [{"title": "Enter Long", "action": "long"}], "name": "A new one é", "revision": listed["revision"],
              "script": {"id": told["crosses"], "version": 1}, "inputs": [{"id": "in_0", "var": "length", "title": "Length", "value": 4}]}
    path = "/api/agent/reviews/rule"
    bench.post("/api/ta/rules", fields, status=201)
    said = read(asked(bench, path, {"fields": {**fields, "name": "Another é"}}), "The operator shares a change")
    assert said["rule"] is None and all(one["before"] in (None, []) for one in said["changes"]) and (said["after"]["name"], said["after"]["script"]) == ("Another é", fields["script"]), said
    rules = bench.get("/api/ta/rules").json()
    bench.own["rule"] = next(one["id"] for one in rules["rules"] if one["name"] == "A new one é")
    for change in ({"name": "Renamed"}, {"side": "ask", "history_days": 3}, {"inputs": [], "alerts": [{"title": "Out", "action": "close-position"}], "bars": {"type": "range", "ticks": 60}}):
        said = read(asked(bench, path, {"rule_id": "<rule>", "fields": {**fields, **change}, "prompt": "Better?"}), "The operator shares a change")
        assert {one["part"]: one["after"] for one in said["changes"]} == change and said["rule"]["name"] == "A new one é", said
    bench.post(path, {"rule_id": "<rule>", "fields": fields}, status=422)  # nothing changes
    bench.post(path, {"rule_id": "000000000000", "fields": fields}, status=404)
    for wrong, why in (({"script": {"id": "000000000000", "version": 1}}, "No script '000000000000'"), ({"script": {"id": told["crosses"], "version": 9}}, "has no version 9"),
                       ({"side": "neither"}, "at most 4 characters"), ({"indice": "x" * 40}, "at most 32 characters")):
        assert why in bench.post(path, {"fields": {**fields, **wrong}}, status=422).text
    assert bench.get("/api/ta/rules").json()["revision"] == rules["revision"], "a review saves nothing"


def test_a_draft(bench, told):  # noqa: F811
    source = bench.get(f"/api/ta/scripts/{told['crosses']}/versions/1").json()["source"]
    path, draft = "/api/agent/reviews/script", {"script_id": told["crosses"], "base_version": 1}
    said = asked(bench, path, {**draft, "source": source.replace("Enter Long", "Enter long é")})
    assert '\n-alertcondition(up, "Enter Long"' in said and '\n+alertcondition(up, "Enter long é"' in said and read(said, "Its check")["ok"] is True, said
    assert source.replace("Enter Long", "Enter long é").strip() in said, "the whole of it"
    assert "(nothing: the draft is that version)" in asked(bench, path, {**draft, "source": source, "prompt": "The same?"})
    check = read(asked(bench, path, {**draft, "source": "//@version=6\nindicator('x')\nplot(clos)\n"}), "Its check")
    assert (check["ok"], check["error"]["message"]) == (False, 'Undeclared identifier "clos"'), check
    said = asked(bench, path, {**draft, "source": source + "".join(f"// line {number}\n" for number in range(4000))})
    assert "\n// line 3999\n" in said and "\n+// line 3999\n" not in said, "a long draft is told whole, its changes cut"
    bench.post(path, {**draft, "base_version": 9, "source": source}, status=422)
    bench.post(path, {**draft, "base_version": 0, "source": source}, status=422)
    bench.post(path, {**draft, "script_id": "000000000000", "source": source}, status=404)
    assert bench.get(f"/api/ta/scripts/{told['crosses']}").json()["version"] == 1, "a review saves nothing"
