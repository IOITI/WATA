"""
What an image's own checks say of its Go programs (src/release/check.py):
said while no container runs Go, a refusal of the image once one does.
"""

import json

import pytest

from src.release.check import Checks

REFUSAL = "Missing required configuration sections: trade"


@pytest.fixture
def image(tmp_path):
    """An image's /app with two Go programs, one of which reads config.json; the words it answers with."""
    (tmp_path / "bin").mkdir()

    def made(answer="ACCEPTED", programs=("watactl", "wata-trader"), left_out=()):
        (tmp_path / "bin" / "manifest.json").write_text(json.dumps(
            {"go": "go1.27.5", "files": {}, "programs": {name: {"files": [], "modules": {}} for name in programs}}))
        for name in programs:
            path = tmp_path / "bin" / name
            path.unlink(missing_ok=True)
            if name not in left_out:
                path.write_text(f'#!/bin/bash\n[ "$1 $2" = "check-config config.json" ] && echo "{answer}"\n')
                path.chmod(0o755)
        return tmp_path

    return made


def checked(root, go_used=None, refusal=""):
    """What the check of the Go said, and what it refused the image for; ``refusal``: what Python said of config.json."""
    lines = []
    checks = Checks(str(root), "config.json", out=lines.append, go_used=go_used)
    checks._refusal = refusal
    checks.go()
    return lines, checks.failed


def test_the_go_programs_are_there_and_read_the_configuration_as_python_does(image):
    for go_used in (None, [], ["trader1"]):
        lines, failed = checked(image(), go_used)
        assert failed == [] and all(line.startswith("ok ") for line in lines), lines
        assert "(2, built by go1.27.5)" in lines[0]
    lines, failed = checked(image(f"REFUSED {REFUSAL}"), ["trader1"], refusal=REFUSAL)
    assert failed == [] and lines[1].startswith("ok ")


@pytest.mark.parametrize("answer, refusal, said", [
    (f"REFUSED {REFUSAL}", "", "Missing required configuration sections"),  # it refuses what Python takes
    ("ACCEPTED", REFUSAL, "ACCEPTED"),  # and the other way round
    ("REFUSED for another reason", REFUSAL, "another reason"),
])
def test_a_configuration_read_otherwise_refuses_the_image_once_a_container_runs_go(image, answer, refusal, said):
    lines, failed = checked(image(answer), None, refusal)
    assert failed == [] and lines[1].startswith("note ") and said in lines[1]
    lines, failed = checked(image(answer), ["trader1"], refusal)
    assert failed == ["the Go takes config.json as Python does"] and lines[1].startswith("FAILED ") and said in lines[1]


def test_a_program_a_container_runs_and_the_image_lacks_refuses_it(image):
    lines, failed = checked(image(left_out=("wata-trader",)))
    assert failed == [] and "missing: wata-trader" in lines[0]
    _, failed = checked(image(left_out=("wata-trader",)), ["trader1"])
    assert len(failed) == 1
    # A service that runs Go here and has no program in the new release at all.
    lines, failed = checked(image(), ["trader1", "ta_engine1"])
    assert len(failed) == 1 and "missing: wata-ta-engine" in lines[0]


def test_an_image_built_without_go_says_so(tmp_path):
    lines, failed = checked(tmp_path)
    assert failed == [] and lines[0].startswith("note ") and "bin/manifest.json: FileNotFoundError" in lines[0]
    assert len(checked(tmp_path, ["trader1"])[1]) == 1


@pytest.mark.parametrize("go_used, backtests_in_go, refuses", [
    (None, False, False), (["trader1"], False, False), (["trader1", "ta_engine1"], False, True), (None, True, True),
])
def test_the_runner_run_through_the_go_refuses_the_image_once_the_go_runs_it(image, go_used, backtests_in_go, refuses):
    for body in ("#!/bin/bash\necho 'The Pine runner does not work here: no' >&2\nexit 1\n", None):
        root = image()
        if body is None:
            (root / "bin" / "watactl").unlink()
        else:
            (root / "bin" / "watactl").write_text(body)
        lines = []
        checks = Checks(str(root), "config.json", out=lines.append, go_used=go_used, backtests_in_go=backtests_in_go)
        checks.go_runner()
        assert checks.failed == (["the Pine runner runs through the Go, confined"] if refuses else [])
        assert lines[0].startswith("FAILED " if refuses else "note ") and "through the Go" in lines[0]


def test_the_runner_run_through_the_go_says_that_it_ran(image):
    root = image()
    (root / "bin" / "watactl").write_text('#!/bin/bash\n[ "$1" = ta-runner ] && echo "{}"\n')
    lines = []
    Checks(str(root), "config.json", out=lines.append, backtests_in_go=True).go_runner()
    assert lines == ["ok      the Pine runner runs through the Go, confined: {}"]
