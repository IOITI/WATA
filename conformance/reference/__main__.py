import argparse
import os
import subprocess
import sys

from conformance.here import stay_here
from conformance.reference import SEED, build, difference, is_the_reference, lines_of, load, unasked, write


def shared_out(arguments, packages: list[str]) -> int:
    """The same, by that many processes at once: each takes whole packages, so that no two write one file."""
    more = ["--seed", str(arguments.seed), "--scale", str(arguments.scale), *(("--to", arguments.to) if arguments.to else ())]
    asking = [subprocess.Popen([sys.executable, "-m", "conformance.reference", arguments.action, *packages[part::arguments.jobs], *more])
              for part in range(min(arguments.jobs, len(packages)))]
    return max([process.wait() for process in asking])


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(prog="python -m conformance.reference", description="Python's answers, for the Go tests.")
    parser.add_argument("action", choices=("write", "check", "list", "build"))
    parser.add_argument("names", nargs="*", help="round, internal/pynum... (all of them by default)")
    parser.add_argument("--to", help="a folder, instead of the packages' test data")
    parser.add_argument("--seed", type=int, default=SEED)
    parser.add_argument("--scale", type=float, default=1.0, help="how many times more questions")
    parser.add_argument("--jobs", type=int, default=1, help="how many processes ask at once, when every package is asked")
    arguments = parser.parse_args(argv)
    if arguments.action == "build":
        build()
        return 0

    subjects = [
        subject for subject in load()
        if not arguments.names or subject.name in arguments.names or subject.package in arguments.names
    ]
    if not subjects:
        parser.error(f"nothing is named {' or '.join(arguments.names)}")
    different = left = 0
    if arguments.action == "check" and not arguments.names:
        for path in unasked():
            different += 1
            print(f"{path}: no question gives these answers any more")
    if arguments.jobs > 1 and not arguments.names and arguments.action != "list":
        return max(shared_out(arguments, sorted({subject.package for subject in subjects})), min(different, 1))
    refused = stay_here()
    try:
        for subject in subjects:
            if arguments.action == "list":
                print(f"{subject.path}{'  (the image only)' if subject.image else ''}")
                continue
            if subject.image and not is_the_reference():
                left += 1
                continue
            lines = lines_of(subject, seed=arguments.seed, scale=arguments.scale)
            if arguments.action == "write":
                write(subject.under(arguments.to), lines)
            elif subject.image and not os.path.exists(subject.under(arguments.to)):
                print(f"{subject.path}: no answer is kept yet, {len(lines)} are given now, to commit")
            elif said := difference(subject.path, subject.under(arguments.to), lines):
                different += 1
                print(said)
    finally:  # one that failed may have tried as well
        if refused:
            different += 1
            print(f"A question tried to reach {', '.join(sorted(set(refused)))}: none leaves this machine")
    if left:
        print(f"{left} left alone: this is not the image's Python, which they come from")
    if arguments.action == "check" and not different:
        print("Python still gives the answers kept")
    return 1 if different else 0


if __name__ == "__main__":
    sys.exit(main())
