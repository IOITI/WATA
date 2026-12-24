"""What Python says of the notes on days: what is written, what is refused and what a reading gives."""
import json
import os
import random
import re
import tempfile
from datetime import date

from conformance.reference import answers
from conformance.reference.marketdays import said
from src.admin import market_day_notes as notes

PACKAGE = "internal/admin/daynotes"


def anonymous(text: str) -> str:
    return re.sub(r'"id": "n[0-9a-f]{8}"', '"id": "n"', text)


def a_note(draw: random.Random) -> dict:
    run = draw.choice(["20261112-101010-abcdef", "20261113-090000-012345", "2026-x", "20261112-101010-ABCDEF"])
    return {
        "by": draw.choice(["claude:mac", "agent:20261112-101010-abcdef"] * 6 + ["claude:", "operator", "claude:Mac", "agent:x", "", "claude:mac\n"]),
        "day": f"2026-11-{draw.randint(2, 9):02d}",
        "window": draw.choice(["day", "us", "before_us"] * 5 + ["", "Day", "a b", "w" * 24, "w" * 25]),
        "causes": draw.choice([["gap"], ["gap", "gap", "other"], ["worked", "release"]] * 5 + [[], ["nothing"], list(notes.CAUSES[:6]), list(notes.CAUSES[:5])]),
        "text": draw.choice(["a note", "  padded é\U0001F600  "] * 6 + ["", "   ", "x" * 2000, "é" * 2001, "Bearer abcdefgh12345678abcdefgh", "line\nbreak   ", "?token=abcdefgh1234567890"]),
        "runs": draw.choice([None, [], [run], [run, run], [f"20261112-101010-{i:06x}" for i in range(draw.choice([10, 11]))]]),
        "experiment": draw.choice([None, None, "", "abc123", "abc12", "ABC123"]),
        "task": draw.choice([None, None, "", "20261112-101010-abcdef", "task"]),
    }


def a_query(draw: random.Random) -> dict:
    day = lambda: draw.choice([None, None, f"2026-11-{draw.randint(1, 10):02d}"])
    return {"first": day(), "last": day(), "days": draw.choice([None, None, None, [], ["2026-11-03", "2026-11-05"]]),
            "cause": draw.choice([None, None, "gap", "other", "no"]), "offset": draw.choice([0, 0, 1, 3, 50, -2]),
            "limit": draw.choice([100, 1, 2, 0, 500, -1])}


def tried(ask):
    try:
        return anonymous(json.dumps(ask()))
    except Exception as e:
        return f"refused: {e}"


@answers(PACKAGE, "notes", count=25)
def written(draw: random.Random, count):
    for _ in range(count):
        with tempfile.TemporaryDirectory() as folder:
            kept = notes.DayNotes(folder, now=lambda: "2026-12-01T10:00:00Z")
            steps = []
            for _ in range(draw.choice([3, 8, 14])):
                if draw.random() < 0.65:
                    note = a_note(draw)
                    answer = tried(lambda: kept.add(**{**note, "day": date.fromisoformat(note["day"])}))
                    steps.append({"add": note, "answer": answer})
                elif draw.random() < 0.1:
                    line = draw.choice(["not json", "[]", '{"id": "n1"}', '{"id": "nffffffff", "day": "2026-11-04", "causes": ["gap"]}', ""])
                    with open(os.path.join(folder, notes.FILE), "a", encoding="utf-8") as file:
                        file.write(line + "\n")
                    steps.append({"line": line})
                else:
                    query = a_query(draw)
                    answer = tried(lambda: kept.read(**{**query, **{k: date.fromisoformat(query[k]) for k in ("first", "last") if query[k]}}))
                    steps.append({"read": query, "answer": anonymous(answer)})
            try:
                with open(os.path.join(folder, notes.FILE), encoding="utf-8") as file:
                    content = re.sub(r'"id":"n[0-9a-f]{8}"', '"id":"n"', file.read())
            except FileNotFoundError:
                content = ""
            yield {"steps": json.dumps(steps), "file": content,
                   "days": said({day: len(found) for day, found in sorted(kept.of_days(["2026-11-03", "2026-11-04"]).items())})}
