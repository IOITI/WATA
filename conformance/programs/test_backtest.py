"""
Backtests made up from a seed, each run by the Python (``src.backtest.run``) and by the Go (``wata-backtest``): its files,
its exit code and what it says must be the same. They compare the two languages, whatever --runtime says.
"""

import json
import os
import random
import re
import shutil
import subprocess
import sys
from datetime import date

import pytest

from conformance import backtests, markets
from conformance.harness import ROOT
from conformance.here import held_here

SEED = int(os.environ.get("WATA_BENCH_SEED") or 26)
SCRIPTS = {"pine", "pine_sweep"}


def runs_scripts() -> bool:
    return bool(shutil.which("node")) and os.path.exists(os.path.join(ROOT, "src", "ta_engine", "runner", "runner.mjs"))


@pytest.fixture(scope="session")
def programs(request, tmp_path_factory) -> str:
    """The folder of the Go programs, in one that stands for WATA's: they find the Pine runner there."""
    if given := request.config.getoption("--programs"):
        return os.path.abspath(given)
    root = tmp_path_factory.mktemp("backtests")
    os.symlink(os.path.join(ROOT, "src"), root / "src")
    subprocess.run(["go", "build", "-buildvcs=false", "-o", f"{root}/bin/", "./cmd/wata-backtest", "./cmd/wata-turbo-model"], cwd=ROOT, check=True)
    return str(root / "bin")


@pytest.fixture(scope="session")
def program(programs) -> str:
    return os.path.join(programs, "wata-backtest")


@pytest.fixture(scope="module")
def compared(program, tmp_path_factory) -> dict[str, list[str]]:
    """Where the two languages' runs differ, by their kind."""
    kinds = tuple(kind for kind in backtests.KINDS if kind not in SCRIPTS or runs_scripts())
    runs = backtests.made(str(tmp_path_factory.mktemp("runs")), SEED, 2 * len(kinds), kinds)
    found = backtests.compared(program, runs)
    return {kind: [line for one in runs if one.kind == kind for line in found[one.folder]] for kind in kinds}


@pytest.mark.parametrize("kind", backtests.KINDS)
def test_both_languages_leave_the_same_files(compared, kind):
    if kind not in compared:
        pytest.skip("Node and the built Pine runner run the scripts")
    assert not compared[kind], "\n".join(compared[kind])


@pytest.mark.parametrize("kind", ("journal", "sweep", "modelled", "pine"))
def test_the_same_from_a_database(program, place, tmp_path, kind):
    if kind in SCRIPTS and not runs_scripts():
        pytest.skip("Node and the built Pine runner run the scripts")
    one = backtests.make(random.Random(f"{SEED}:database:{kind}"), str(tmp_path), kind)
    place.sql(f'DROP SCHEMA "{place.schema}" CASCADE')
    place.sql(f'CREATE SCHEMA "{place.schema}"')
    place.tables()
    place.on_a_connection(lambda connection: backtests.keep_in_tables(connection, os.path.join(one.folder, "files")))
    config = tmp_path / "config.json"
    config.write_text(json.dumps(place.configured({})))
    one = backtests.on_the_database(one, str(config))
    found = backtests.compared(program, [one])[one.folder]
    assert not found, "\n".join(found)
    with open(os.path.join(one.folder, "go", "summary.json"), encoding="utf-8") as summary:
        assert json.load(summary)["days"]["tested"], "nothing was read from the database"


@pytest.mark.parametrize("arguments, said", (
    (["--data", "nowhere"], "--data is database, files:<folder> or model:<calibration.json>"),
    (["--data", "database"], "No database to read the recorded turbos from (WATA_CONFIG_PATH)"),
    (["--data", "model:/no/such/file"], None),
))
def test_what_is_no_run_is_refused_alike(program, tmp_path, arguments, said):
    one = backtests.make(random.Random(f"{SEED}:refused"), str(tmp_path), "journal")
    one.arguments = arguments
    assert not backtests.compared(program, [one])[one.folder]
    with open(os.path.join(one.folder, "go", "said.json"), encoding="utf-8") as in_file:
        end = json.load(in_file)
    assert end["code"] == 2 and (said is None or end["err"].strip() == said)


def test_a_folder_without_a_run_is_refused_alike(program, tmp_path):
    one = backtests.make(random.Random(f"{SEED}:empty"), str(tmp_path), "journal")
    os.remove(os.path.join(one.folder, "run", "settings.json"))
    assert not backtests.compared(program, [one])[one.folder]


@pytest.mark.parametrize("more", (
    ["--underlying", "capital/US100"], ["--underlying", "capital/US100", "--side", "ask", "--timezone", "America/New_York"],
    ["--underlying", "dukascopy/us100"], ["--underlying", "capital/US100", "--indice", "dax"], ["--underlying", "capital/US100", "--from", "yesterday"],
), ids=("bid", "ask", "nothing of the index", "no turbo", "no day"))
def test_the_turbos_are_measured_alike(programs, tmp_path, more):
    """How the recorded turbos follow the index, which turbos are made up from it by: the file and what is said."""
    draw, folder = random.Random(f"{SEED}:measured"), tmp_path / "files"
    days = markets.some_days(draw, date(2026, 11, 23), "Europe/Paris", 5, hour=14, minutes=200, level=25_000.0, turbos=12)
    backtests.keep_files(draw, days, str(folder))
    asked = ["calibrate", "--from", "2026-11-23", "--to", "2026-11-27", "--data", f"files:{folder}", "--prices", str(tmp_path / "none"), *more]
    around, found = {key: value for key, value in os.environ.items() if key != "WATA_CONFIG_PATH"}, []
    for name, command in (("python", [sys.executable, "-m", "src.backtest.turbo_model"]), ("go", [os.path.join(programs, "wata-turbo-model")])):
        out = tmp_path / name / "calibration.json"
        done = subprocess.run(held_here([*command, *asked, "--out", str(out)]), capture_output=True, text=True, cwd=ROOT, timeout=60,
                              env={**around, "TZ": "UTC", "PYTHONPATH": os.pathsep.join((ROOT, os.path.join(ROOT, "src")))})
        content = re.sub(r'"made_at": "[^"]*"', "", out.read_text()) if out.exists() else None
        found.append((done.returncode, done.stdout, done.stderr.strip().splitlines()[-1:], content))
    assert found[0] == found[1]
    assert (found[0][0] == 0) == ("--from" not in more and "dax" not in more and "dukascopy/us100" not in more)
