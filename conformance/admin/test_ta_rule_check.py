"""
The rule check of a script and of a rule: what is read in a source, and a run test really run on the Pine runner, on made-up
bars. Needs Node 22 on the PATH, the runner and the checker built.
"""

import os
import signal
import subprocess
import time

from conformance.admin import ta
from conformance.admin.test_luxalgo import begun, environment, first_slug, landed  # noqa: F401 (LuxAlgo's stand-in)
from conformance.harness import until

SETTINGS = {
    "admin.backtests_enabled": False, "admin.luxalgo_enabled": True,
    "trade.config.capital_feed": {"enabled": True, "instruments": [{"epic": "US100", "label": "us100"}]},
    "trade.config.ta_engine": {"enabled": True},
}


def made(place) -> None:
    ta.files(place)
    ta.feed(place)


def scripts(bench) -> dict[str, dict]:
    return {one["name"]: one for one in bench.get("/api/ta/scripts").json()["items"]}


def waited(bench, path: str) -> dict:
    """The report once no run test waits or runs, and no source is being read."""
    end = time.monotonic() + 150
    while time.monotonic() < end:
        answer = bench.get(path).json()
        if not any(answer["state"].get(one) for one in ("queued", "testing", "checking")):
            return answer
        time.sleep(0.5)
    raise AssertionError(f"its checks never ended: {answer['state']}\n{bench.service.output()[-3000:]}")


def test_what_is_read_of_a_source(bench):
    all_three = ["Enter Long", "Enter Short", "Exit"]
    read = {}
    for name, titles in (("Cross", all_three), ("Edited", all_three), ("Spare", all_three), ("Luxe", ["Enter Long"])):
        report = read[name] = waited(bench, f"/api/ta/scripts/{scripts(bench)[name]['id']}/versions/1/rule-check")["report"]
        assert [one["title"] for one in report["alerts"]] == titles and (report["kind"], report["pine_version"], report["verdict"]) == ("indicator", 6, "ready"), report
        assert not report["findings"] and report["tested"] is None, report
    assert bench.get(f"/api/ta/scripts/{scripts(bench)['Maths']['id']}/versions/1/rule-check").json()["report"] is None  # a library is no rule
    for name, script in (("ready", "Cross"), ("edited", "Edited")):  # a rule's is its script's, until it is tested as the rule runs it
        assert bench.get(f"/api/ta/rules/{ta.rule_id(bench, name)}/rule-check").json()["report"] == {**read[script], "as_rule": False}


def checkers(bench) -> list[int]:
    """The programs that read sources for the console."""
    # As macOS and Linux both read it: every program, terminal or not, its line whole.
    listed = subprocess.run(["ps", "-A", "-ww", "-o", "pid=", "-o", "ppid=", "-o", "args="], capture_output=True, text=True, check=True).stdout
    rows = [line.split(None, 2) for line in listed.splitlines()]
    return [int(pid) for pid, parent, words in rows if int(parent) == bench.service.process.pid and words.endswith("check.mjs")]


def test_pages_that_follow_each_other(bench):
    """
    One checker reads for all of them, started for a page as for anything else: a page that is answered does not take it
    along that the next one asks.
    """
    spare = scripts(bench)["Spare"]
    path, first = f"/api/ta/scripts/{spare['id']}", spare["version"] + 1
    for i in range(8):
        source = f'//@version=6\nindicator("Spare")\nplot(close + {i})\nalertcondition(close > open + {i}, "Up {i}")\n'
        bench.ask("PUT", path, json={"source": source, "base_version": first + i - 1}, status=200)
    waited(bench, f"{path}/versions/{first + 7}/rule-check")
    # As a console that has kept nothing of them, whose checker has not started: each page has its own source read.
    until(lambda: checkers(bench), 10, 0.05)
    folder = os.path.join(bench.place.folder, "var", "lib", "admin", "ta", "rule_checks")
    for name in os.listdir(folder):
        os.remove(os.path.join(folder, name))
    for pid in checkers(bench):
        os.kill(pid, signal.SIGKILL)
    until(lambda: not checkers(bench), 10, 0.05)
    began = []
    for i in range(8):
        report = bench.get(f"{path}/versions/{first + i}/rule-check").json()["report"]
        assert [one["title"] for one in report["alerts"]] == [f"Up {i}"], report
        began.append(checkers(bench))
    assert len(began[0]) == 1 and began == began[:1] * 8, f"other programs read them: {began}"
    waited(bench, "/api/ta/rule-checks")  # what the test that follows finds under way is its own


def test_a_run_test_really_run(bench):
    rule = ta.rule_id(bench, "ready")
    path = f"/api/ta/rules/{rule}/rule-check"
    bench.ask("POST", path, status=202)
    report = waited(bench, path)["report"]
    tested = as_live(report)
    assert report["as_rule"] and tested["settings"] == {
        "rule": rule, "asset": "capital/US100", "side": "bid", "bars": {"type": "time", "timeframe": "1"}, "inputs": {"in_0": 12}, "history_days": 1}, tested
    # Two whole engine days, a bar a minute: less the last hour, which the bars made up do not have, when the second ended in it.
    [first, second] = [day["bars"] for day in tested["days"]]
    assert first == 1440 and 1440 - 61 <= second <= 1440, tested
    listed = bench.get("/api/ta/rule-checks").json()
    assert {id for id, one in listed["rules"].items() if one["as_rule"]} == {rule}, listed
    assert {id for id, one in listed["scripts"].items() if one["tested_at"]} == {scripts(bench)["Cross"]["id"]}, listed


def as_live(report: dict) -> dict:
    """The run test of a report, whose alerts were the same live and in a backtest at each bar looked at."""
    tested = report["tested"]
    seen = tested["checkpoints"]
    assert tested["failure"] is None and seen["run"] == seen["planned"] > 0 and seen["with_alerts"] > 0, tested
    assert not (seen["at_the_bar"] or seen["earlier"] or seen["plots_differ"] or tested["history"]["differing"]) and tested["history"]["compared"] > 0, tested
    assert all(day["alerts"] > 0 for day in tested["days"]) and len(tested["days"]) == 2, tested
    assert "same-live-and-backtest" in [one["id"] for one in report["findings"]] and report["verdict"] == "ready", report
    return tested


def test_a_version_asked(bench):
    path = f"/api/ta/scripts/{scripts(bench)['Cross']['id']}/versions/1/rule-check"
    bench.post(path, {"bars": "x"}, status=422)
    bench.post(path, {"asset": "capital/US100", "bars": "R60", "inputs": {"in_0": 5}, "history_days": 1}, status=202)
    report = waited(bench, path)["report"]
    assert as_live(report)["settings"] == {
        "rule": None, "asset": "capital/US100", "side": "bid", "bars": {"type": "range", "ticks": 60}, "inputs": {"in_0": 5}, "history_days": 1}
    assert len(report["tests"]) == 2, report["tests"]  # the rule's, of the test before, is kept beside it


def test_an_indicator_of_luxalgos(bench):
    """Its whole source, read once signed in, then run on what was recorded."""
    path = f"/api/luxalgo/indicators/{first_slug(bench)}/rule-check"
    bench.post(path, {}, status=409)
    landed(bench, begun(bench), code="made-up-code")
    bench.post(path, {"bars": "7x"}, status=422)
    bench.post(path, {"bars": "5"}, status=202)
    report = waited(bench, path)["report"]
    assert as_live(report)["settings"]["bars"] == {"type": "time", "timeframe": "5"} and [one["title"] for one in report["alerts"]] == ["Long", "Short"], report
