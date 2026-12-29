"""
The configurations made again each evening: those switched on are asked for by the console itself once the market is closed,
one after the other, each made over its days up to the last one by WATA's own programs; then its page, what is changed of it,
and a configuration brought up to date by hand.
"""

import datetime
import json
import os
import re

import pytest

from conformance.admin import runs
from conformance.admin.runs import RUNS
from conformance.admin.world import NOW, PARIS, TODAY
from conformance.harness import until

SETTINGS = {
    "trade.config.capital_feed": {"enabled": True, "instruments": [{"epic": "US100", "label": "us100"}]},
    "webserver.app_secret": "one of the bench's own", "admin.backtests_max_queued": 100, **runs.CLOSED,
}
FIRST = TODAY - datetime.timedelta(days=5)
# The last weekday whose hours are over: today's are not, or were over before the tests began.
DEBRIEFED = max(day for day in (TODAY - datetime.timedelta(days=back) for back in range(NOW.astimezone(PARIS).hour < runs.OPENS + 4, 5)) if day.weekday() < 5).isoformat()


def _index(place) -> str:
    return os.path.join(place.folder, "var", "lib", "backtests", "configurations", "index.json")


def _switched_on() -> list[str]:
    """The signals WATA received, and a script's where the machine runs one."""
    names = runs.told()
    return [names["configuration of signals"], *([names["configuration"]] if runs.runs_scripts() else [])]


def made(place) -> None:
    runs.files(place)
    runs.recorded(place, FIRST, hour=runs.OPENS)
    agent = os.path.join(place.folder, "var", "lib", "admin", "agent")
    os.makedirs(agent, exist_ok=True)
    judged = {"tone": "mixed", "line": "Too few trades", "at": "2026-10-20T21:00:00Z", "conversation": "20261020-210000-abcdef", "request": 1}
    with open(os.path.join(agent, "verdicts.json"), "w", encoding="utf-8") as file:
        json.dump({f"run:{runs.told()['of the signals']}": judged, "day:2026-10-13": judged}, file)


def _switch_on(place) -> None:
    with open(_index(place), encoding="utf-8") as file:
        index = json.load(file)
    for configuration in _switched_on():
        entry = index[configuration]
        entry["nightly"] = {**(entry.get("nightly") or {}), "on": True, "from": FIRST.isoformat(), "telegram": True}
    with open(_index(place), "w", encoding="utf-8") as file:
        json.dump(index, file, indent=2)


def _last(bench, configuration: str) -> dict:
    """What was asked last of a configuration, as its line of the index keeps it."""
    with open(_index(bench.place), encoding="utf-8") as file:
        return json.load(file)[configuration].get("last") or {}


def _asked_tonight(bench, configuration: str) -> str | None:
    """The run the console asked for by itself, once it is over and settled."""
    last = _last(bench, configuration)
    return last["run"] if last.get("settled") and last["asked_at"] > FIRST.isoformat() else None


@pytest.fixture(scope="module")
def evening(bench) -> dict[str, str]:
    """
    The console starts as the market is closed, two configurations switched on. Once the run of each is over: the
    configurations, by the name their run of the night is asked by.
    """
    runs.kinds_known(bench)
    runs.started_again(bench, SETTINGS, _switch_on)
    found = {}
    for number, configuration in enumerate(_switched_on()):
        name = f"night {number}"
        found[name] = configuration
        bench.own[name] = until(lambda: _asked_tonight(bench, configuration), 120, every=0.2)  # noqa: B023 (asked at once)
    return found


def test_what_an_evening_asked_for(bench, evening):
    traded, told = 0, runs.told()
    for name, configuration in evening.items():
        left = runs.left(bench, name)
        assert left["status.json"]["state"] == "done" and left["request.json"]["nightly"], (name, left["status.json"])
        traded += len(left["trades.json"])
        asked = left["request.json"]
        assert (asked["from"], asked["to"], asked["nightly"]) == (FIRST.isoformat(), DEBRIEFED, {"configuration": configuration}), asked
        # Its line in the configuration's history, the newest first.
        line, figures = runs.folder(bench, "configurations")[f"{configuration}.json"][0], left["summary.json"]["figures"]
        assert (line["run"], line["to"], line["by_hand"], line["trades"], line["total_percent"]) == (bench.own[name], DEBRIEFED, False, len(left["trades.json"]), figures["total_percent"]), line
    assert traded
    # The operator signs in, twice, while the night's runs are made.
    said = [one for one in bench.said(len(evening) + 2) if one.startswith("Nightly backtest")]
    names = {runs.left(bench, name)["request.json"]["name"] for name in evening}
    assert {re.match("Nightly backtest “(.*)” to .*: .* % in [0-9]+ trades over [0-9]+ days", one)[1] for one in said} == names and len(said) == len(evening), said
    # the runs of October each replaced are let go, but for those something rests on
    assert runs.nothing_under_way(bench)
    there = os.listdir(os.path.join(bench.place.folder, "var", "lib", "backtests", "runs"))
    assert told["of the signals"] in there, "the AI agent gave a verdict on it"
    assert (told["of the night"] in there) != runs.runs_scripts(), there


def test_the_pages(bench, evening):
    told = runs.told()
    listed = {one["id"]: one for one in bench.get(f"{RUNS}/configurations").json()["items"]}
    for name, configuration in evening.items():
        shown = bench.get(f"{RUNS}/configurations/{configuration}").json()
        assert shown["configuration"]["latest"]["id"] == listed[configuration]["latest"]["id"] == bench.own[name], shown["configuration"]["latest"]
        assert shown["history"] == runs.folder(bench, "configurations")[f"{configuration}.json"] and (shown["day"], shown["market_open"]) == (DEBRIEFED, False), shown
    # A run that a newer one replaced leads to its configuration.
    for name in ("replaced", *(["of the night"] if runs.runs_scripts() else [])):
        said = bench.get(f"{RUNS}/{told[name]}", status=404).json()
        assert said["replaced"]["configuration"] == told["configuration"] and said["replaced"]["name"] == "Each evening", said
    for name in ("evenings'", "of the signals"):
        bench.get(f"{RUNS}/{told[name]}")


def test_what_is_changed(bench, evening):
    its, first = f"{RUNS}/configurations/{evening['night 0']}", FIRST.isoformat()
    for body, since, up_to_date in (({"nightly": {"on": False}}, {"on": False, "from": first, "telegram": True}, True), ({"nightly": {"on": False, "from": "2026-11-02"}}, {"on": False, "from": "2026-11-02", "telegram": True}, False),
                                    ({"name": "Le soir", "nightly": {"on": True, "from": first}}, {"on": True, "from": first, "telegram": True}, True), ({"nightly": {"telegram": False}}, {"on": True, "from": first, "telegram": False}, True)):
        bench.ask("PATCH", its, json=body, status=200)
        shown, kept = bench.get(its).json()["configuration"], runs.folder(bench, "configurations")["index.json"][evening["night 0"]]
        assert shown["nightly"].items() >= since.items() and kept["nightly"].items() >= since.items() and shown["nightly"]["up_to_date"] is up_to_date, (body, shown["nightly"], kept)
    assert shown["name"] == kept["name"] == "Le soir", shown


def test_one_brought_up_to_date(bench, evening):
    """By hand: refused of one whose runs go to the last day already, and of what cannot be made again."""
    asked, refused = {}, {}
    for number, one in enumerate(bench.get(f"{RUNS}/configurations").json()["items"]):
        said = bench.post(f"{RUNS}/configurations/{one['id']}/extend", status=(202, 409))
        if said.status_code == 409:
            refused[one["id"]] = said.json()["detail"]
            continue
        asked[one["id"]] = f"by hand {number}"
        bench.own[asked[one["id"]]] = _last(bench, one["id"])["run"]
        assert one["latest"]["status"]["state"] == "done" or any(run["state"] == "done" for run in one["runs"]), one
    for configuration in evening.values():
        assert refused.pop(configuration) == f"A run of it covers {FIRST} to {DEBRIEFED} already"
    assert set(refused.values()) == {"It has no finished run to make again yet", "A sweep is not made again each evening: run one of its combinations as a run of its own"}, refused
    assert len(asked) >= 2, asked
    for state, (configuration, name) in zip(runs.ended(bench, *asked.values()), asked.items()):
        left = runs.left(bench, name)
        assert left["request.json"]["to"] == DEBRIEFED and left["request.json"]["nightly"] == {"configuration": configuration}, left["request.json"]
        shown = bench.get(f"{RUNS}/configurations/{configuration}").json()
        # Its newest run since, or, when that one failed, which it says why, the one before.
        assert (shown["configuration"]["latest"]["id"] == bench.own[name]) is (state == "done"), (state, shown["configuration"]["latest"])
        assert state == "done" and shown["history"][0]["by_hand"] or left["status.json"]["error"], (state, left["status.json"])
