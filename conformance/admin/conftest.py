"""The bench of the console's tests: they compare the two languages, so they need both, whatever --runtime says."""

import json
import os
import subprocess

import pytest

from conformance.admin import everywhere
from conformance.admin.bench import Bench
from conformance.conftest import needed
from conformance.harness import ROOT, go_program


@pytest.fixture(scope="session")
def programs(request, tmp_path_factory) -> str:
    """
    The folder of the console's Go program, and of those it starts (a study, a backtest, the turbos' measure, a download),
    built for the tests: one as shipped would ask the world's real services.
    """
    if given := request.config.getoption("--programs"):
        return os.path.abspath(given)
    folder = str(tmp_path_factory.mktemp("console"))
    for name in ("admin", "study", "backtest", "turbo-model", "dukascopy"):
        subprocess.run(["go", "build", "-tags", "conformance", "-buildvcs=false", "-o", os.path.join(folder, go_program(name)), f"./cmd/wata-{name}"], cwd=ROOT, check=True)
    from src.backtest.figures import code_digest

    # What a build writes beside them: the code that a run is made with, here the Python's own word, for both.
    with open(os.path.join(folder, "manifest.json"), "w", encoding="utf-8") as manifest:
        json.dump({"backtests": code_digest()}, manifest)
    return folder


@pytest.fixture(scope="module")
def bench(request, programs, tmp_path_factory):
    """
    Both admins for the module's tests, signed in. SETTINGS there are what its configuration has of its own, by dotted
    path; made(place) there is what it puts in the made-up WATA besides; ready(bench), if it has one, waits for what no page
    may be read before. Every page is asked of that world first, but those NOT_ASKED names, and what differs is said once
    the module's own tests are done.
    """
    one = Bench(str(tmp_path_factory.mktemp("bench")), needed("WATA_TEST_POSTGRES_DSN"), programs, request.module)
    try:
        one.sign_in()
        if ready := getattr(request.module, "ready", None):
            ready(one)
        parted = everywhere.parted(one, without=getattr(request.module, "NOT_ASKED", ()))
        yield one
    finally:
        one.close()
    assert not parted, "pages of this world no test asked for:\n" + "\n".join(parted)
