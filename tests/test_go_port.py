"""
The port to Go keeps its accounts (conformance/ledger.py, docs/go-port/): every file of the Python has its line, and one
changed after it was ported is refused until the change is in Go too.
"""

import pytest

from conformance import ledger
from src.release.manifest import CONTAINERS, ENTRIES


@pytest.fixture
def repository(tmp_path):
    """A repository of its own: each service's entry file, one module the trader alone loads, one test."""
    for module in ("src", *ENTRIES.values()):
        folder = tmp_path / module.replace(".", "/")
        folder.mkdir(parents=True, exist_ok=True)
        (folder / "__init__.py").write_text("")
    (tmp_path / "src/trader/__init__.py").write_text("from src.trader.sizing import size\n")
    (tmp_path / "src/trader/sizing.py").write_text("def size():\n    return 1\n")
    (tmp_path / "tests").mkdir()
    (tmp_path / "tests/test_sizing.py").write_text("")
    (tmp_path / "internal/rules").mkdir(parents=True)
    ledger.update(str(tmp_path))
    return tmp_path


def said(root, *arguments):
    ledger.main(list(arguments), root=str(root))
    return ledger.problems(str(root))


def test_every_file_of_the_python_has_its_line_and_the_containers_that_load_it(repository):
    lines = ledger.read(str(repository))
    assert lines["src/trader/sizing.py"]["containers"] == "trader1"
    assert lines["src/__init__.py"]["containers"] == "every" and len(CONTAINERS) == 11
    assert lines["tests/test_sizing.py"]["state"] == "to do"
    assert ledger.problems(str(repository)) == []


def test_a_file_without_its_line_or_a_line_without_its_file_is_refused(repository):
    (repository / "src/trader/new.py").write_text("")
    (repository / "src/trader/sizing.py").unlink()
    first, second = ledger.problems(str(repository))
    assert first.startswith("src/trader/new.py has no line") and second.startswith("src/trader/sizing.py is gone")
    assert said(repository, "update") == []


def test_python_changed_after_it_was_ported_is_refused_until_the_go_follows(repository):
    assert said(repository, "ported", "src/trader/sizing.py", "--go", "internal/rules") == []
    (repository / "src/trader/sizing.py").write_text("def size():\n    return 2\n")
    assert [problem.split(":")[0] for problem in ledger.problems(str(repository))] == [
        "src/trader/sizing.py changed since it was ported to internal/rules"]
    assert said(repository, "ported", "src/trader/sizing.py") == []
    assert ledger.read(str(repository))["src/trader/sizing.py"]["go"] == "internal/rules"


def test_what_is_ported_in_part_or_skipped_says_what_is_left_or_why(repository):
    assert said(repository, "ported", "src/trader/sizing.py", "--go", "internal/rules", "--left", "the retries") == []
    assert ledger.read(str(repository))["src/trader/sizing.py"]["note"] == "the retries"
    assert said(repository, "skip", "tests/test_sizing.py", "--why", "it tests nothing") == []
    lines = ledger.read(str(repository))
    lines["src/trader/sizing.py"]["note"] = lines["tests/test_sizing.py"]["note"] = ""
    ledger.write(str(repository), lines)
    assert len(ledger.problems(str(repository))) == 2


def test_a_package_that_is_not_there_is_refused(repository):
    assert said(repository, "ported", "src/trader/sizing.py", "--go", "internal/nowhere") == [
        "src/trader/sizing.py is said to be in internal/nowhere, which is not there"]


def test_a_file_that_moves_to_another_container_changes_its_line(repository):
    (repository / "src/scheduler/__init__.py").write_text("import src.trader.sizing\n")
    assert ledger.problems(str(repository))[-1].startswith("src/trader/sizing.py is now part of scheduler1 trader1")
    assert said(repository, "update") == []


def test_the_ledger_of_wata_is_right():
    assert ledger.problems(ledger.ROOT) == []
