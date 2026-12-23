"""
Backtests made up from a seed, each run by the Python (``src.backtest.run``) and by the Go (``wata-backtest``): its files,
its exit code and what it says must be the same. They compare the two languages, whatever --runtime says.
"""

import json
import os
import random
import shutil
import subprocess

import pytest

from conformance import backtests
from conformance.harness import ROOT

SEED = int(os.environ.get("WATA_BENCH_SEED") or 26)
SCRIPTS = {"pine", "pine_sweep"}


def runs_scripts() -> bool:
    return bool(shutil.which("node")) and os.path.exists(os.path.join(ROOT, "src", "ta_engine", "runner", "runner.mjs"))


@pytest.fixture(scope="session")
def program(request, tmp_path_factory) -> str:
    """The Go program, in a folder that stands for WATA's: it finds the Pine runner there."""
    if given := request.config.getoption("--programs"):
        return os.path.join(os.path.abspath(given), "wata-backtest")
    root = tmp_path_factory.mktemp("backtests")
    os.symlink(os.path.join(ROOT, "src"), root / "src")
    subprocess.run(["go", "build", "-buildvcs=false", "-o", str(root / "bin" / "wata-backtest"), "./cmd/wata-backtest"], cwd=ROOT, check=True)
    return str(root / "bin" / "wata-backtest")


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
