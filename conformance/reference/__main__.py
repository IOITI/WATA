import argparse
import os
import sys

from conformance.reference import SEED, is_the_reference, lines_of, load


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(prog="python -m conformance.reference", description="Python's answers, for the Go tests.")
    parser.add_argument("action", choices=("write", "check", "list"))
    parser.add_argument("names", nargs="*", help="round, internal/pynum... (all of them by default)")
    parser.add_argument("--to", help="a folder, instead of the packages' test data")
    parser.add_argument("--seed", type=int, default=SEED)
    parser.add_argument("--scale", type=float, default=1.0, help="how many times more questions")
    arguments = parser.parse_args(argv)

    subjects = [
        subject for subject in load()
        if not arguments.names or subject.name in arguments.names or subject.package in arguments.names
    ]
    if not subjects:
        parser.error(f"nothing is named {' or '.join(arguments.names)}")
    different = left = 0
    for subject in subjects:
        if arguments.action == "list":
            print(f"{subject.path}{'  (the image only)' if subject.image else ''}")
            continue
        if subject.image and not is_the_reference():
            left += 1
            continue
        lines = lines_of(subject, seed=arguments.seed, scale=arguments.scale)
        path = subject.under(arguments.to)
        if arguments.action == "write":
            os.makedirs(os.path.dirname(path), exist_ok=True)
            with open(path, "w", encoding="ascii") as out:
                out.write("".join(f"{line}\n" for line in lines))
            continue
        try:
            with open(path, encoding="ascii") as kept:
                before = kept.read().splitlines()
        except FileNotFoundError:
            before = []
        if before != lines:
            different += 1
            first = next((i for i, (old, new) in enumerate(zip(before, lines)) if old != new), min(len(before), len(lines)))
            print(f"{subject.path}: {len(before)} answers kept, {len(lines)} given now; the first to differ is line {first + 1}")
            print(f"  kept: {before[first] if first < len(before) else 'none'}\n  now:  {lines[first] if first < len(lines) else 'none'}")
    if left:
        print(f"{left} left alone: this is not the image's Python, which they come from")
    if arguments.action == "check" and not different:
        print("Python still gives the answers kept")
    return 1 if different else 0


if __name__ == "__main__":
    sys.exit(main())
