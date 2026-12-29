"""
Backtests made up from a seed, run by ``wata-backtest``: the files each leaves, its exit code and what it says are kept
(``conformance/kept.py``), and so is a measure of the turbos (``wata-turbo-model``).
"""

import json
import os
import random
import shutil
import subprocess
from concurrent.futures import ThreadPoolExecutor
from datetime import date

import pytest

from conformance import backtests, markets
from conformance.harness import ROOT
from conformance.here import held_here

SEED = 26
SCRIPTS = {"pine", "pine_sweep"}


def runs_scripts() -> bool:
    return bool(shutil.which("node")) and os.path.exists(os.path.join(ROOT, "src", "ta_engine", "runner", "runner.mjs"))


@pytest.fixture(scope="module")
def built(tmp_path_factory) -> str:
    """The folder of the programs, in one that stands for WATA's: they find the Pine runner there."""
    root = tmp_path_factory.mktemp("backtests")
    os.symlink(os.path.join(ROOT, "src"), root / "src")
    subprocess.run(["go", "build", "-buildvcs=false", "-o", f"{root}/bin/", "./cmd/wata-backtest", "./cmd/wata-turbo-model"], cwd=ROOT, check=True)
    return str(root / "bin")


@pytest.fixture(scope="module")
def program(built) -> str:
    return os.path.join(built, "wata-backtest")


@pytest.fixture(scope="module")
def runs(program, tmp_path_factory) -> dict[str, list[str]]:
    """The folders of the runs made, two of each kind."""
    kinds = tuple(kind for kind in backtests.KINDS if kind not in SCRIPTS or runs_scripts())
    drawn = backtests.made(str(tmp_path_factory.mktemp("runs")), SEED, 2 * len(kinds), kinds, program)
    with ThreadPoolExecutor(3) as pool:
        folders = list(pool.map(lambda one: backtests.ran(program, one), drawn))
    return {kind: [folder for one, folder in zip(drawn, folders) if one.kind == kind] for kind in kinds}


@pytest.mark.parametrize("kind", backtests.KINDS)
def test_what_a_run_leaves(runs, kept, kind):
    if kind not in runs:
        pytest.skip("Node and the built Pine runner run the scripts")
    for folder in runs[kind]:
        print(folder)
        kept(backtests.left(folder))


@pytest.mark.parametrize("kind", backtests.RULED)
def test_what_a_run_leaves_with_a_rule_of_its_own(program, tmp_path, kept, kind):
    """The exits in two parts and the entries with a limit, which no run made before has."""
    drawn = [backtests.make(random.Random(f"{SEED}:{number}:{kind}"), str(tmp_path / str(number)), kind, program) for number in range(4)]
    with ThreadPoolExecutor(3) as pool:
        folders = list(pool.map(lambda one: backtests.ran(program, one), drawn))
    acted = 0
    for folder in folders:
        kept(backtests.left(folder))
        if "sweep" not in kind:
            read = lambda name: json.load(open(os.path.join(folder, name), encoding="utf-8"))  # noqa: E731
            acted += sum("parts" in trade for trade in read("trades.json")) if "parts" in kind else sum("limit" in signal for signal in read("signals.json"))
    assert "sweep" in kind or acted, "neither rule ever acted"


@pytest.mark.parametrize("kind", ("journal", "sweep", "modelled", "pine"))
def test_what_a_run_leaves_from_a_database(program, place, tmp_path, kept, kind):
    if kind in SCRIPTS and not runs_scripts():
        pytest.skip("Node and the built Pine runner run the scripts")
    one = backtests.make(random.Random(f"{SEED}:database:{kind}"), str(tmp_path), kind, program)
    place.sql(f'DROP SCHEMA "{place.schema}" CASCADE')
    place.sql(f'CREATE SCHEMA "{place.schema}"')
    place.tables()
    place.on_a_connection(lambda connection: backtests.keep_in_tables(connection, os.path.join(one.folder, "files")))
    config = tmp_path / "config.json"
    config.write_text(json.dumps(place.configured({})))
    end = backtests.left(backtests.ran(program, backtests.on_the_database(one, str(config))))
    assert end["figures"]["days"]["tested"], "nothing was read from the database"
    kept(end)


@pytest.mark.parametrize("arguments, said", (
    (["--data", "nowhere"], "--data is database, files:<folder> or model:<calibration.json>"),
    (["--data", "database"], "No database to read the recorded turbos from (WATA_CONFIG_PATH)"),
    (["--data", "model:/no/such/file"], None),
))
def test_what_is_no_run_is_refused(program, tmp_path, kept, arguments, said):
    one = backtests.make(random.Random(f"{SEED}:refused"), str(tmp_path), "journal", program)
    one.arguments = arguments
    end = backtests.left(backtests.ran(program, one))
    kept(end)
    assert end["code"] == 2 and (said is None or end["err"] == [said])


def test_a_folder_without_a_run_is_refused(program, tmp_path, kept):
    one = backtests.make(random.Random(f"{SEED}:empty"), str(tmp_path), "journal", program)
    os.remove(os.path.join(one.folder, "run", "settings.json"))
    end = backtests.left(backtests.ran(program, one))
    kept(end)
    assert end["code"]


@pytest.mark.parametrize("more", (
    ["--underlying", "capital/US100"], ["--underlying", "capital/US100", "--side", "ask", "--timezone", "America/New_York"],
    ["--underlying", "dukascopy/us100"], ["--underlying", "capital/US100", "--indice", "dax"], ["--underlying", "capital/US100", "--from", "yesterday"],
), ids=("bid", "ask", "nothing of the index", "no turbo", "no day"))
def test_the_turbos_are_measured(built, tmp_path, kept, more):
    """How the recorded turbos follow the index, which turbos are made up from it by: the file and what is said."""
    draw, folder = random.Random(f"{SEED}:measured"), tmp_path / "files"
    days = markets.some_days(draw, date(2026, 11, 23), "Europe/Paris", 5, hour=14, minutes=200, level=25_000.0, turbos=12)
    backtests.keep_files(draw, days, str(folder))
    asked = ["calibrate", "--from", "2026-11-23", "--to", "2026-11-27", "--data", f"files:{folder}", "--prices", str(tmp_path / "none"), *more]
    around, out = {key: value for key, value in os.environ.items() if key != "WATA_CONFIG_PATH"}, tmp_path / "calibration.json"
    done = subprocess.run(held_here([os.path.join(built, "wata-turbo-model"), *asked, "--out", str(out)]), capture_output=True, text=True, cwd=ROOT,
                          timeout=60, env={**around, "TZ": "UTC"})
    measured = json.loads(out.read_text()) if out.exists() else None
    if measured:
        assert measured.pop("made_at")
    kept([done.returncode, done.stdout.replace(str(tmp_path), "<folder>"), done.stderr.strip().replace(str(tmp_path), "<folder>").splitlines()[-1:], measured])
    assert (done.returncode == 0) == ("--from" not in more and "dax" not in more and "dukascopy/us100" not in more)
