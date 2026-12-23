"""
What ``internal/schema`` must answer, in the words of Python's jsonschema, with what it is made of: a value laid out by
pprint (``internal/pytext``) and the patterns of a schema.
"""

import json
import pprint

from conformance.reference import answers
from conformance.reference.documents import quoted, written

TEXT = "internal/pytext"

WORDS = ("a", "of", "the", "signal", "US100", "2026-10-13T14:03:00Z", "it's", '"long"', "é", "\U0001f600", "x" * 30, "x" * 90,
         "back\\slash", "\u200b")
GAPS = (" ", " ", " ", " ", "  ", "\n", "\t", "\r\n", "\u2028", "\u3000", "", " " * 70)


def prose(draw, most: int) -> str:
    """A text long enough to be cut between two words, or at its ends of line."""
    return "".join(draw.choice(WORDS) + draw.choice(GAPS) for _ in range(draw.randint(0, most)))


def long_value(draw, depth: int = 0):
    """A value that pprint has to lay out: texts longer than a line, lists and objects in one another."""
    kind = draw.randrange(12) if depth < 5 else draw.randrange(6)
    if kind < 3:
        return prose(draw, draw.choice((3, 12, 40)))
    if kind < 6:
        return draw.choice((None, True, False, 0, -7, 10 ** 30, 0.1, 1e300, "", [], {}, float("nan"), "it's", 2 ** 60))
    count = draw.choice((0, 1, 2, 3, 6))
    if kind < 9:
        return [long_value(draw, depth + 1) for _ in range(count)]
    return {prose(draw, draw.choice((1, 1, 2, 8))): long_value(draw, depth + 1) for _ in range(count)}


@answers(TEXT, "pretty", count=220)
def pretty(draw, count):
    for i in range(count):
        value = json.loads(written(draw)) if i % 4 == 0 else long_value(draw)
        width = draw.choice((72, 72, 72, 80, 40, 20, 7, 1, 200))
        said = pprint.pformat(value, width=width, sort_dicts=False)
        if len(said) < 4000:
            yield {"text": json.dumps(value), "width": width, "pretty": said}


@answers(TEXT, "halves", count=80)
def halves(draw, count):
    """Texts with half of a pair of UTF-16, which are characters as the others are; what is cut is told by its repr."""
    for _ in range(count):
        text = json.loads(quoted(draw, 4))
        for _ in range(draw.randint(0, 3)):
            at = draw.randint(0, len(text))
            text = text[:at] + draw.choice(("\ud800", "\udbff", "\udc00", "\udfff", "\ud7ff", "\ue000")) + text[at:]
        text = json.loads(json.dumps(text))  # two halves that met are one character
        n = draw.randint(1, 6)
        yield {"text": json.dumps(text), "n": n, "len": len(text), "repr": repr(text), "head": repr(text[:n]), "tail": repr(text[-n:])}
