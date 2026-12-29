"""The bench of the console's tests."""

import json
import os
import subprocess

import pytest

from conformance.admin import everywhere, runs, world
from conformance.admin.bench import Bench
from conformance.conftest import needed
from conformance.fakes.scripted import Scripted
from conformance.harness import ROOT, go_program


@pytest.fixture(scope="session")
def programs(request, tmp_path_factory) -> str:
    """
    The folder of the console's program, and of those it starts (a study, a backtest, the turbos' measure, a download),
    built for the tests: one as shipped would ask the world's real services.
    """
    if given := request.config.getoption("--programs"):
        folder = os.path.abspath(given)
    else:
        folder = str(tmp_path_factory.mktemp("console"))
        for name in ("admin", "study", "backtest", "turbo-model", "dukascopy"):
            subprocess.run(["go", "build", "-tags", "conformance", "-buildvcs=false", "-o", os.path.join(folder, go_program(name)), f"./cmd/wata-{name}"], cwd=ROOT, check=True)
        # What a build writes beside them: the code that a run is made with, that of a run told as made today.
        with open(os.path.join(folder, "manifest.json"), "w", encoding="utf-8") as manifest:
            json.dump({"backtests": runs.CODE}, manifest)
    with open(os.path.join(folder, go_program("admin")), "rb") as program:
        assert b"WATA_LUXALGO_API" in program.read(), "the console is not built with the tag conformance: it would ask the world's real services"
    return folder


@pytest.fixture(scope="session")
def queues_said():
    """How RabbitMQ says its queues are, on a port that is its own."""
    with Scripted(world.management, port=15672) as management:
        yield management


@pytest.fixture(scope="module")
def bench(request, programs, queues_said, tmp_path_factory):
    """
    The console for the module's tests, signed in. SETTINGS there are what its configuration has of its own, by dotted
    path; made(place) there is what it puts in the made-up WATA besides; ready(bench), if it has one, waits for what no page
    may be read before. Every page is asked in that world first, but those NOT_ASKED names, and those that do not answer as
    they should are said once the module's own tests are done. WORLD, there, is a made-up WATA at a moment of its own, whose
    console is on a clock that the module leads (fakes/clock.py).
    """
    folder = request.getfixturevalue("led").folder if hasattr(request.module, "WORLD") else programs
    one = Bench(str(tmp_path_factory.mktemp("bench")), needed("WATA_TEST_POSTGRES_DSN"), folder, request.module)
    try:
        one.sign_in()
        if ready := getattr(request.module, "ready", None):
            ready(one)
        wrong = everywhere.wrong(one, without=getattr(request.module, "NOT_ASKED", ()))
        yield one
    finally:
        one.close()
    assert not wrong, "pages of this world do not answer:\n" + "\n".join(wrong)
