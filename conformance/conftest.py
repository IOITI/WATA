"""
The outside-behaviour tests: ``pytest conformance/ --runtime python``, then ``--runtime go``.

They need a PostgreSQL that can be thrown away (WATA_TEST_POSTGRES_DSN); those of the queue, a RabbitMQ
(WATA_TEST_RABBITMQ, ``user:password@host``). Without one they are skipped, or fail where WATA_TEST_REQUIRE_LIVE is set.
"""

import os
import subprocess

import pytest

from conformance.fakes import clock
from conformance.harness import ROOT, Place, Runtime, go_program
from conformance.kept import kept, pytest_runtest_call  # noqa: F401  for every test


def pytest_addoption(parser):
    parser.addoption("--runtime", choices=("python", "go"), default="python", help="the language the services are run in")
    parser.addoption("--programs", help="the folder of the Go programs (built for the run unless given)")


@pytest.fixture(scope="session")
def runtime(request, tmp_path_factory) -> Runtime:
    name, programs = request.config.getoption("--runtime"), request.config.getoption("--programs")
    if name == "go" and not programs:
        programs = str(tmp_path_factory.mktemp("programs"))
        # The tag leads what talks to Saxo or to Capital.com to a stand-in, or to nowhere: never to the real ones.
        subprocess.run(["go", "build", "-buildvcs=false", "-tags", "conformance", "-o", programs + os.sep, "./cmd/...", "./conformance/drivers/..."], cwd=ROOT, check=True)
    return Runtime(name, os.path.abspath(programs) if programs else "")


@pytest.fixture(scope="module")
def led(request, runtime, tmp_path_factory) -> Runtime:
    """The language, for the module's service on a clock that its tests lead (fakes/clock.py)."""
    if runtime.name == "python":
        return runtime  # its wrapper does it
    folder = str(tmp_path_factory.mktemp("led"))
    clock.build(ROOT, go_program(request.module.ROLE), folder)
    return Runtime(runtime.name, folder)


def needed(name: str) -> str:
    """The address a variable gives, or no test."""
    address = os.environ.get(name, "")
    if not address:
        (pytest.fail if os.environ.get("WATA_TEST_REQUIRE_LIVE") else pytest.skip)(f"{name} names none")
    return address


@pytest.fixture(scope="module")
def place(request, runtime, tmp_path_factory):
    """A made-up WATA server for the module's tests; ROLE there is the service they look at."""
    role = getattr(request.module, "ROLE", None)
    if role and not runtime.has(role):
        pytest.skip(f"{role} is not in Go yet")
    made = Place(runtime, str(tmp_path_factory.mktemp("app")), needed("WATA_TEST_POSTGRES_DSN"), os.environ.get("WATA_TEST_RABBITMQ", ""))
    try:
        yield made
    finally:
        made.close()
