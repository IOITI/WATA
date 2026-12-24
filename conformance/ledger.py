"""
The ledger of the port to Go, docs/go-port/ledger.csv: a line for each file of the Python (src/, tests/), and what became
of it.

    python -m conformance.ledger check                    what CI refuses: a file without its line, one changed since it
                                                          was ported
    python -m conformance.ledger update                   the lines missing added, those of files gone taken out
    python -m conformance.ledger ported src/trade/day_breakers.py --go internal/rules
    python -m conformance.ledger ported src/vault/keys.py --go internal/vault --left "making the keys"
    python -m conformance.ledger skip src/database/migration.py --why "the move from DuckDB, made once"
    python -m conformance.ledger progress                 how far it is, container by container

Its columns: the file; the containers whose code it is part of (as src/release/manifest.py reads them); its state (to do,
part, done, skipped); the Go packages that hold it now, and for a test the files of conformance/ that do too; the
fingerprint of the Python it was ported from; a note (what is left of a part, why a file is skipped).

A fix goes in both languages: Python changed after it was ported is refused until its line says it again.
"""

import argparse
import csv
import hashlib
import os
import sys

from src.release.manifest import CONTAINERS, Source

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
LEDGER = os.path.join("docs", "go-port", "ledger.csv")
COLUMNS = ("file", "containers", "state", "go", "python", "note")
TO_DO, PART, DONE, SKIPPED = "to do", "part", "done", "skipped"


def fingerprint(root: str, path: str) -> str:
    with open(os.path.join(root, path), "rb") as content:
        return hashlib.sha256(content.read()).hexdigest()[:16]


def python_files(root: str) -> dict[str, str]:
    """Every file to port, with the containers it is part of ("" for a command's, a test's)."""
    source = Source(root)
    files = {path: [] for path in source.modules.values()}
    for container, role in CONTAINERS.items():
        modules, _ = source.closure(role)
        for module in modules:
            files[source.modules[module]].append(container)
    for name in sorted(os.listdir(os.path.join(root, "tests"))):
        if name.endswith(".py") and name != "__init__.py":
            files[f"tests/{name}"] = []
    every = len(CONTAINERS)
    return {path: "every" if len(found) == every else " ".join(found) for path, found in sorted(files.items())}


def read(root: str) -> dict[str, dict]:
    try:
        with open(os.path.join(root, LEDGER), encoding="utf-8", newline="") as ledger:
            return {line["file"]: line for line in csv.DictReader(ledger)}
    except FileNotFoundError:
        return {}


def write(root: str, lines: dict[str, dict]) -> None:
    os.makedirs(os.path.dirname(os.path.join(root, LEDGER)), exist_ok=True)
    with open(os.path.join(root, LEDGER), "w", encoding="utf-8", newline="") as ledger:
        out = csv.DictWriter(ledger, COLUMNS, lineterminator="\n")
        out.writeheader()
        out.writerows(lines[path] for path in sorted(lines))


def problems(root: str) -> list[str]:
    """What is wrong with the ledger, a sentence each."""
    lines, files, found = read(root), python_files(root), []
    for path in sorted(lines.keys() | files.keys()):
        line = lines.get(path)
        if line is None:
            found.append(f"{path} has no line: python -m conformance.ledger update")
        elif path not in files:
            found.append(f"{path} is gone: python -m conformance.ledger update")
        elif line["containers"] != files[path]:
            found.append(f"{path} is now part of {files[path] or 'no container'}: python -m conformance.ledger update")
        elif line["state"] in (DONE, PART):
            missing = [place for place in line["go"].split() if not os.path.exists(os.path.join(root, place))]
            if missing or not line["go"]:
                found.append(f"{path} is said to be in {' '.join(missing) or 'no package'}, which is not there")
            elif line["python"] != fingerprint(root, path):
                found.append(
                    f"{path} changed since it was ported to {line['go']}: bring the change to Go, then "
                    f"python -m conformance.ledger ported {path}"
                )
            elif line["state"] == PART and not line["note"]:
                found.append(f"{path} is ported in part, and its note does not say what is left")
        elif line["state"] == SKIPPED and not line["note"]:
            found.append(f"{path} is skipped, and its note does not say why")
        elif line["state"] not in (TO_DO, SKIPPED):
            found.append(f"{path}: {line['state']!r} is no state")
    return found


def update(root: str) -> None:
    lines, files = read(root), python_files(root)
    write(root, {
        path: {**lines.get(path, {"file": path, "state": TO_DO, "go": "", "python": "", "note": ""}), "containers": containers}
        for path, containers in files.items()
    })


def ported(root: str, path: str, go: str | None, left: str | None) -> None:
    lines = read(root)
    line = lines[path]
    line["go"] = go or line["go"]
    line["state"], line["note"] = (PART, left) if left else (DONE, "")
    line["python"] = fingerprint(root, path)
    write(root, lines)


def skip(root: str, path: str, why: str) -> None:
    lines = read(root)
    lines[path].update(state=SKIPPED, go="", python="", note=why)
    write(root, lines)


def progress(root: str) -> list[tuple[str, int, int]]:
    """The lines of Python of each container that are ported (or skipped), and all of them; the tests' last."""
    counted: dict[str, list[int]] = {name: [0, 0] for name in [*CONTAINERS, "commands", "tests", "all of src"]}
    for path, line in read(root).items():
        with open(os.path.join(root, path), encoding="utf-8") as content:
            size = sum(1 for row in content if row.strip())
        done = size if line["state"] in (DONE, SKIPPED) else size // 2 if line["state"] == PART else 0
        if path.startswith("tests/"):
            groups = ["tests"]
        else:
            groups = [*(CONTAINERS if line["containers"] == "every" else line["containers"].split() or ["commands"]), "all of src"]
        for group in groups:
            counted[group][0] += done
            counted[group][1] += size
    return [(name, done, size) for name, (done, size) in counted.items()]


def main(argv: list[str] | None = None, root: str = ROOT) -> int:
    parser = argparse.ArgumentParser(prog="python -m conformance.ledger", description="The ledger of the port to Go.")
    actions = parser.add_subparsers(dest="action", required=True)
    actions.add_parser("check")
    actions.add_parser("update")
    actions.add_parser("progress")
    said = actions.add_parser("ported")
    said.add_argument("files", nargs="+")
    said.add_argument("--go", help="the Go packages that hold it: internal/rules, or several between quotes")
    said.add_argument("--left", help="what of it is not ported yet")
    left_out = actions.add_parser("skip")
    left_out.add_argument("files", nargs="+")
    left_out.add_argument("--why", required=True)
    arguments = parser.parse_args(argv)

    if arguments.action == "progress":
        for name, done, size in progress(root):
            print(f"{name:20} {done:7,} of {size:7,} lines  {100 * done // max(size, 1):3} %")
        return 0
    if arguments.action in ("ported", "skip"):
        for path in arguments.files:
            if path not in read(root):
                parser.error(f"{path} has no line (python -m conformance.ledger update)")
            if arguments.action == "ported":
                ported(root, path, arguments.go, arguments.left)
            else:
                skip(root, path, arguments.why)
        return 0
    if arguments.action == "update":
        update(root)
    found = problems(root)
    print("\n".join(found) or "The ledger is right")
    return 1 if found else 0


if __name__ == "__main__":
    sys.exit(main())
