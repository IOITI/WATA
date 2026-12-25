"""
The configurations made again each evening: those switched on are asked for by the console itself once the market is closed,
one after the other, each made over its days up to the last one by its own language's programs; then its page, what is changed
of it, and a configuration brought up to date by hand.
"""

import datetime
import json
import os
import time

import pytest

from conformance.admin import runs
from conformance.admin.runs import OWN, RUNS
from conformance.admin.world import TODAY

SETTINGS = {
    "trade.config.capital_feed": {"enabled": True, "instruments": [{"epic": "US100", "label": "us100"}]},
    "webserver.app_secret": "one of the bench's own", "admin.backtests_max_queued": 100, **runs.CLOSED,
}
FIRST = TODAY - datetime.timedelta(days=5)


@pytest.fixture(scope="module", autouse=True)
def their_programs(programs) -> None:
    runs.programs_beside(programs)


def _index(place) -> str:
    return os.path.join(place.folder, "var", "lib", "backtests", "configurations", "index.json")


def _switched_on() -> list[str]:
    """The signals WATA received, and a script's where the machine runs one."""
    _, names = runs.told()
    return [names["configuration of signals"], *([names["configuration"]] if runs.runs_scripts() else [])]


def made(place) -> None:
    runs.files(place)
    runs.recorded(place, FIRST, hour=runs.OPENS)
    agent = os.path.join(place.folder, "var", "lib", "admin", "agent")
    os.makedirs(agent, exist_ok=True)
    judged = {"tone": "mixed", "line": "Too few trades", "at": "2026-10-20T21:00:00Z", "conversation": "20261020-210000-abcdef", "request": 1}
    with open(os.path.join(agent, "verdicts.json"), "w", encoding="utf-8") as file:
        json.dump({f"run:{runs.told()[1]['of the signals']}": judged, "day:2026-10-13": judged}, file)


def _switch_on(place) -> None:
    with open(_index(place), encoding="utf-8") as file:
        index = json.load(file)
    for configuration in _switched_on():
        entry = index[configuration]
        entry["nightly"] = {**(entry.get("nightly") or {}), "on": True, "from": FIRST.isoformat(), "telegram": True}
    with open(_index(place), "w", encoding="utf-8") as file:
        json.dump(index, file, indent=2)


def _last(side, configuration: str) -> dict:
    """What was asked last of a configuration, as its line of the index keeps it."""
    with open(_index(side.place), encoding="utf-8") as file:
        return json.load(file)[configuration].get("last") or {}


def _asked_tonight(side, configuration: str) -> str | None:
    """The run the console asked for by itself, once it is over and settled."""
    last = _last(side, configuration)
    return last["run"] if last.get("settled") and last["asked_at"] > FIRST.isoformat() else None


@pytest.fixture(scope="module")
def evening(bench) -> dict[str, str]:
    """
    The consoles start as the market is closed, two configurations switched on. Once the run of each is over on both sides:
    the configurations, by the name their run of the night is asked by.
    """
    runs.kinds_known(bench)
    runs.started_again(bench, SETTINGS, _switch_on)
    end, found = time.monotonic() + 120, {}
    for number, configuration in enumerate(_switched_on()):
        name = f"night {number}"
        found[name] = configuration
        for side in bench.sides:
            while not (run := _asked_tonight(side, configuration)):
                assert time.monotonic() < end, f"{side.name}\n{side.service.output()[-3000:]}"
                time.sleep(0.2)
            side.own[name] = run
    return found


def test_what_an_evening_asked_for(bench, evening):
    traded = 0
    for name in evening:
        left = runs.same_run(bench, name)
        assert left["status.json"]["state"] == "done" and left["request.json"]["nightly"], (name, left["status.json"])
        traded += len(left["trades.json"])
    assert traded
    runs.same_folder(bench, "configurations")
    # The operator signs in while the night's runs are made: which is said first is each machine's.
    said = [one["message"] for one in bench.same_messages("telegram_channel", least=len(evening), sorted_by="message")]
    assert len([one for one in said if one.startswith("Nightly backtest")]) == len(evening), said
    for side in bench.sides:  # the runs of October each replaced are let go, but for those something rests on
        assert runs.nothing_under_way(side)
    there = [sorted(bench._here(side, name) for name in os.listdir(os.path.join(side.place.folder, "var", "lib", "backtests", "runs"))) for side in bench.sides]
    assert there[0] == there[1]
    _, told = runs.told()
    assert told["of the signals"] in there[0], "the AI agent gave a verdict on it"
    assert (told["of the night"] in there[0]) != runs.runs_scripts(), there[0]


def test_the_pages(bench, evening):
    runs.page_of_its_own(bench, f"{RUNS}/configurations", sorted_by="id")
    for configuration in evening.values():
        runs.page_of_its_own(bench, f"{RUNS}/configurations/{configuration}")
    _, names = runs.told()
    for name in ("of the night", "replaced", "evenings'", "of the signals"):
        runs.page_of_its_own(bench, f"{RUNS}/{names[name]}")
    runs.page_of_its_own(bench, RUNS, sorted_by="id")


def test_what_is_changed(bench, evening):
    its = f"{RUNS}/configurations/{evening['night 0']}"
    for body in ({"nightly": {"on": False}}, {"nightly": {"on": False, "from": "2026-11-02"}}, {"name": "Le soir", "nightly": {"on": True, "from": FIRST.isoformat()}},
                 {"nightly": {"telegram": False}}):
        answers = [side.ask("PATCH", its, json=body) for side in bench.sides]
        assert [answer.status_code for answer in answers] == [200, 200], [answer.text[:300] for answer in answers]
        runs.page_of_its_own(bench, its)
    runs.same_folder(bench, "configurations")


def test_one_brought_up_to_date(bench, evening):
    """By hand: refused of one whose runs go to the last day already, and of what cannot be made again."""
    listed = bench.python.ask("GET", f"{RUNS}/configurations").json()["items"]
    asked = {}
    for number, one in enumerate(listed):
        answers = [side.ask("POST", f"{RUNS}/configurations/{one['id']}/extend") for side in bench.sides]
        assert answers[0].status_code == answers[1].status_code, (one["name"], [answer.text[:400] for answer in answers])
        if answers[0].status_code != 202:
            assert answers[0].text == answers[1].text, one["name"]
            continue
        name = asked[one["id"]] = f"by hand {number}"
        for side in bench.sides:
            side.own[name] = _last(side, one["id"])["run"]
    assert len(asked) >= 2 and len(asked) < len(listed), (len(asked), len(listed))
    states = runs.ended(bench, *asked.values())
    assert "done" in states, states
    for name in asked.values():
        runs.same_run(bench, name)
    runs.same_folder(bench, "configurations")
    runs.page_of_its_own(bench, f"{RUNS}/configurations", sorted_by="id")
