"""
The backtests and the studies made again by the Go beside the Python
(src/admin/go_beside.py): what is started, when, what counts as a difference
and what is written of it. Both commands are stand-ins.
"""

import asyncio
import json
import os
import re

import pytest

from src.admin import go_beside
from src.admin.go_beside import BOTH, COMPARED_FILE, DIFFERENT_FOLDER, GO, PYTHON, GoBeside, compared, kind_of, language, report
from src.admin.processes import DONE, FAILED, launch
from src.admin.studies import StudyService
from tests.test_admin_backtests import FakeProcess, config, finished, folder_of, pine, scripts, service  # noqa: F401

SUMMARY = {"made_with": {"version": "1.0", "code": "x", "engine": {"milliseconds": 12, "alerts": 3}}, "figures": {"trades": 3}}


class Maker:
    """Stands for a language's command: writes the files it is told in the folder it is given, or its answer."""

    def __init__(self, files=None, answer=None, code=0, wait=False):
        self.files = {"summary.json": SUMMARY, "trades.json": []} if files is None else files
        self.answer, self.code, self.wait = answer, code, wait
        self.commands: list[list[str]] = []
        self.given: list[list[str]] = []
        self.processes: list[FakeProcess] = []

    async def __call__(self, arguments, log_path):
        self.commands.append(arguments)
        process = FakeProcess()
        self.processes.append(process)
        if "--run" in arguments:
            folder = arguments[arguments.index("--run") + 1]
            self.given.append(sorted(os.listdir(folder)))
            for name, content in self.files.items():
                with open(os.path.join(folder, name), "w", encoding="utf-8") as out_file:
                    json.dump(content, out_file)
        elif self.answer is not None:
            with open(arguments[arguments.index("--out") + 1], "w", encoding="utf-8") as out_file:
                json.dump(self.answer, out_file)
        if not self.wait:
            process.end(self.code)
        return process


@pytest.fixture
def studies(tmp_path):
    return StudyService(root=str(tmp_path / "studies"), ta_root=str(tmp_path / "ta"), prices_root=str(tmp_path / "prices"),
                        signal_cache=str(tmp_path / "cache"), memory_mb=512, timeout_seconds=60, minutes_per_hour=20,
                        memory=lambda: None, launcher=Maker(answer={"rows": [1, 2], "seconds": 3.5}))


def played(beside: GoBeside, until, seconds: float = 5) -> None:
    """The comparison's task running until ``until()`` holds."""
    async def scenario():
        task = asyncio.create_task(beside.keep())
        try:
            async with asyncio.timeout(seconds):
                while not until():
                    await asyncio.sleep(0.005)
        finally:
            task.cancel()
            await asyncio.gather(task, return_exceptions=True)
    asyncio.run(scenario())


def made(backtests, studies, python=None, go=None, closed=False) -> GoBeside:
    return GoBeside(backtests=backtests, studies=studies, closed=lambda: closed, python=python or Maker(), go=go or Maker(),
                    look_seconds=0.005)


def test_the_language_is_python_unless_it_is_said(caplog):
    assert [language({go_beside.VARIABLE: said}) for said in ("", "python", "go", " Both ")] == [PYTHON, PYTHON, GO, BOTH]
    assert language({}) == PYTHON and not caplog.records
    assert language({go_beside.VARIABLE: "rust"}) == PYTHON
    assert "the backtests stay in Python" in caplog.text
    assert go_beside.launcher(PYTHON) is launch and go_beside.launcher(BOTH) is launch
    assert go_beside.launcher(GO) is go_beside.launch_go


def test_a_go_program_is_asked_what_the_python_is(tmp_path, monkeypatch):
    monkeypatch.setattr(go_beside, "program", lambda name: str(tmp_path / name))
    for name in go_beside.PROGRAMS.values():
        (tmp_path / name).write_text('#!/bin/sh\necho "$(basename "$0") $*"\n')
        (tmp_path / name).chmod(0o755)

    async def said(*arguments) -> str:
        log = tmp_path / f"{len(os.listdir(tmp_path))}.log"
        assert await (await go_beside.launch_go(list(arguments), str(log))).wait() == 0
        return log.read_text().strip()

    digest = go_beside.code_digest()
    assert asyncio.run(said("src.backtest.run", "--run", "x")) == f"wata-backtest --run x --code {digest}"
    assert asyncio.run(said("src.backtest.turbo_model", "calibrate", "--from", "a")) == "wata-turbo-model calibrate --from a"
    assert asyncio.run(said("src.research.study", "signals", "--out", "b")) == "wata-study signals --out b"
    # The downloads have no Go program yet: Python's, as before.
    assert "usage" in asyncio.run(said("src.price_history.dukascopy", "--help"))


def test_each_program_named_is_one_the_go_has():
    for command, name in go_beside.PROGRAMS.items():
        assert os.path.exists(os.path.join("cmd", name, "main.go"))
        assert os.path.exists(command.replace(".", "/") + ".py")


def test_a_finished_run_is_made_again_by_the_go_from_what_it_was_made_of(tmp_path, scripts, config, studies):  # noqa: F811
    backtests = service(tmp_path, scripts, config)
    go = Maker(files={"summary.json": {**SUMMARY, "made_with": {"version": "1.1", "code": "y", "engine": {"milliseconds": 900, "alerts": 3}}},
                      "trades.json": []})
    beside = made(backtests, studies, go=go)
    run_id = finished(tmp_path, backtests, scripts, {"summary.json": SUMMARY, "trades.json": []})
    beside._finished(run_id, FAILED, {})
    beside._finished(run_id, DONE, {})
    played(beside, lambda: compared(beside.root))

    [line] = compared(beside.root)
    assert (line["what"], line["id"], line["kind"], line["same"], line["again"]) == ("run", run_id, "run, pine", True, False)
    # Its version, its code and its time are the maker's; nothing the Python found was given to the Go.
    assert line["differences"] == [] and set(line["seconds"]) == {PYTHON, GO}
    assert go.given == [["request.json", "settings.json", "sources"]]
    [command] = go.commands
    assert command[command.index("--run") + 1] == os.path.join(beside.root, "work", GO)
    assert "--signal-cache" in command and str(folder_of(tmp_path, run_id)) not in " ".join(command)
    assert not os.path.exists(os.path.join(beside.root, "work"))


def test_what_differs_is_checked_again_with_the_python_then_kept(tmp_path, scripts, config, studies, caplog):  # noqa: F811
    backtests = service(tmp_path, scripts, config)
    python = Maker()
    beside = made(backtests, studies, python=python, go=Maker(files={"summary.json": SUMMARY, "trades.json": [{"id": 1}], "edge.json": {}}))
    run_id = finished(tmp_path, backtests, scripts, {"summary.json": SUMMARY, "trades.json": []})
    beside._finished(run_id, DONE, {})
    played(beside, lambda: compared(beside.root))

    [line] = compared(beside.root)
    assert (line["same"], line["again"], len(python.commands)) == (False, True, 1)
    assert line["differences"] == ['trades.json, from character 1: Python …[]… Go …[{"id": 1}]…', "edge.json is only Go's"]
    kept = os.path.join(beside.root, DIFFERENT_FOLDER, run_id)
    assert sorted(os.listdir(kept)) == [GO, PYTHON]
    assert json.load(open(os.path.join(kept, GO, "trades.json"))) == [{"id": 1}]
    # The log says that it differs, never what: it is the operator's trading.
    said = next(record.message for record in caplog.records if run_id in record.message)
    assert "differs from the Python's in 2 place(s)" in said and "[{" not in said


def test_a_run_whose_day_went_on_since_is_the_same_once_both_read_it_again(tmp_path, scripts, config, studies):  # noqa: F811
    backtests = service(tmp_path, scripts, config)
    today = {"summary.json": SUMMARY, "trades.json": [{"id": 1}]}
    beside = made(backtests, studies, python=Maker(files=today), go=Maker(files=today))
    run_id = finished(tmp_path, backtests, scripts, {"summary.json": SUMMARY, "trades.json": []})
    beside._finished(run_id, DONE, {})
    played(beside, lambda: compared(beside.root))
    [line] = compared(beside.root)
    assert line["same"] is True and line["again"] is True


def test_a_program_that_fails_is_a_difference(tmp_path, scripts, config, studies):  # noqa: F811
    backtests = service(tmp_path, scripts, config)
    beside = made(backtests, studies, go=Maker(files={}, code=1))
    run_id = finished(tmp_path, backtests, scripts, {"summary.json": SUMMARY})
    beside._finished(run_id, DONE, {})
    played(beside, lambda: compared(beside.root))
    [line] = compared(beside.root)
    assert line["same"] is False and line["differences"][0] == "the Go ended with 1"


def test_a_run_asked_meanwhile_goes_first(tmp_path, scripts, config, studies):  # noqa: F811
    backtests = service(tmp_path, scripts, config)
    go = Maker(wait=True)
    beside = made(backtests, studies, go=go)
    run_id = finished(tmp_path, backtests, scripts, {"summary.json": SUMMARY, "trades.json": []})
    beside._finished(run_id, DONE, {})

    async def scenario():
        task = asyncio.create_task(beside.keep())
        async with asyncio.timeout(5):
            while not go.processes:
                await asyncio.sleep(0.005)
            backtests._waiting.append("asked")
            while go.processes[0].returncode is None:
                await asyncio.sleep(0.005)
            await asyncio.sleep(0.05)
            assert len(go.processes) == 1 and compared(beside.root) == []
            # Taken up again once nothing else runs.
            go.wait = False
            backtests._waiting.clear()
            while not compared(beside.root):
                await asyncio.sleep(0.005)
        task.cancel()
        await asyncio.gather(task, return_exceptions=True)

    asyncio.run(scenario())
    assert go.processes[0].returncode == -9 and [line["same"] for line in compared(beside.root)] == [True]


def test_the_admin_that_stops_leaves_no_program_behind(tmp_path, scripts, config, studies):  # noqa: F811
    backtests = service(tmp_path, scripts, config)
    go = Maker(wait=True)
    beside = made(backtests, studies, go=go)
    beside._finished(finished(tmp_path, backtests, scripts, {"summary.json": SUMMARY}), DONE, {})
    played(beside, lambda: go.processes)
    assert go.processes[0].returncode == -9


def test_a_removed_run_is_passed_over(tmp_path, scripts, config, studies):  # noqa: F811
    backtests = service(tmp_path, scripts, config)
    beside = made(backtests, studies)
    beside._finished("20261019-200000-abcdef", DONE, {})
    run_id = finished(tmp_path, backtests, scripts, {"summary.json": SUMMARY, "trades.json": []})
    beside._finished(run_id, DONE, {})
    played(beside, lambda: compared(beside.root))
    assert [line["id"] for line in compared(beside.root)] == [run_id]


def test_older_runs_of_each_kind_are_made_by_both_once_the_market_is_closed(tmp_path, scripts, config, studies):  # noqa: F811
    backtests = service(tmp_path, scripts, config)
    runs = [finished(tmp_path, backtests, scripts, {"summary.json": SUMMARY}) for _ in range(4)]
    stressed = finished(tmp_path, backtests, scripts, {"summary.json": SUMMARY})
    request = folder_of(tmp_path, stressed) / "request.json"
    request.write_text(json.dumps({**json.loads(request.read_text()), "stress_of": runs[0], "kind": "sweep"}))
    python = Maker()
    beside = made(backtests, studies, python=python, closed=True)
    played(beside, lambda: len(compared(beside.root)) == 4)
    lines = compared(beside.root)
    expected = sorted(runs, reverse=True)[:3]
    assert sorted(line["id"] for line in lines) == sorted([*expected, stressed])
    assert {line["kind"] for line in lines} == {"run, pine", "stress, pine"}
    assert all(line["older"] and line["same"] for line in lines) and len(python.commands) == 4

    # Those this version compared are not made again, nor the ones after them in their place.
    again = made(backtests, studies, closed=True)
    assert again._older_runs() == []
    opened = made(backtests, studies, closed=False)
    assert asyncio.run(opened._next()) is None


def test_a_study_answered_is_asked_of_the_go(tmp_path, scripts, config, studies):  # noqa: F811
    backtests = service(tmp_path, scripts, config)
    go = Maker(answer={"rows": [1, 2], "seconds": 0.4})
    beside = made(backtests, studies, go=go)

    async def scenario():
        task = asyncio.create_task(beside.keep())
        await asyncio.sleep(0.02)
        async with asyncio.timeout(5):
            assert (await studies.study("signals", {"script": "x"}))["rows"] == [1, 2]
            while not compared(beside.root):
                await asyncio.sleep(0.005)
            # A number written otherwise is a difference.
            go.answer = {"rows": [1, 2.0], "seconds": 0.4}
            await studies.study("view", {"script": "y"})
            while len(compared(beside.root)) < 2:
                await asyncio.sleep(0.005)
        task.cancel()
        await asyncio.gather(task, return_exceptions=True)

    asyncio.run(scenario())
    first, second = compared(beside.root)
    assert (first["what"], first["kind"], first["same"]) == ("study", "signals", True)
    assert (second["kind"], second["same"]) == ("view", False)
    assert second["differences"][0].startswith("answer, from character")
    assert os.listdir(os.path.join(beside.root, "waiting")) == []
    kept = os.path.join(beside.root, DIFFERENT_FOLDER, second["id"])
    assert {"request.json", "python.json", "go.json"} <= set(os.listdir(kept))


def test_what_sets_a_run_apart():
    assert kind_of({"kind": "run", "source": {"kind": "pine"}}) == "run, pine"
    assert kind_of({"kind": "sweep", "source": {"kind": "journal"}}) == "sweep, journal"
    assert kind_of({"kind": "sweep", "noise_of": "x", "source": {"kind": "pine"}}) == "noise, pine"
    assert kind_of({"kind": "run", "source": {"kind": "ta_signals"}, "paper": {"rule": "x"}, "turbos": "modelled",
                    "changes": {"execution": "measured"}}) == "run, ta_signals, paper, made-up turbos, measured fills"


def test_every_file_a_run_leaves_is_compared_or_given():
    """What the service copies from one run to another is given; what the command writes is compared."""
    with open("src/backtest/run.py", encoding="utf-8") as source:
        written = set(re.findall(r'"([a-z_]+\.json)"', source.read()))
    known = {*go_beside.GIVEN, *go_beside.LEFT}
    assert written - known == {"progress.json"}, "a file a run reads or leaves, unknown to the comparison"


def test_what_was_compared_is_said_in_a_screen(tmp_path, capsys):
    assert report([]) == "Nothing was compared yet."
    lines = [
        {"at": "2027-01-04T18:00:00Z", "what": "run", "id": "a", "kind": "run, pine", "same": True, "seconds": {PYTHON: 160.0, GO: 21.0},
         "differences": []},
        {"at": "2027-01-05T18:00:00Z", "what": "study", "id": "b", "kind": "view", "same": False, "seconds": {PYTHON: None, GO: 2.0},
         "differences": ["answer, from character 3"]},
    ]
    folder = tmp_path / go_beside.FOLDER
    folder.mkdir()
    (folder / COMPARED_FILE).write_text("".join(json.dumps(line) + "\n" for line in lines) + '{"at": "cut')
    assert go_beside.main(["--root", str(tmp_path)]) == 0
    said = capsys.readouterr().out
    assert re.search(r"run: run, pine +1 +1 +160.0 s +21.0 s", said) and re.search(r"study: view +1 +0 +— +2.0 s", said)
    assert "1 of 2 differ." in said and "  answer, from character 3" in said
    go_beside.main(["--root", str(tmp_path), "--since", "2027-01-05"])
    assert "1 of 1 differ." in capsys.readouterr().out
