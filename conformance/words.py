"""
What argparse says of a line of arguments, whichever Python runs it.

Two things of it changed from one version to another, and the Go says them as the image's Python (3.14) and the server's own
(3.10) do: the choices of a word that is none of them are told between quotes, which the last of 3.12 leaves out; and where the
lines of a usage are cut, which is compared nowhere.
"""

import re

_CHOICES = re.compile(r"\(choose from ([^'\"()][^()]*)\)")
_USAGE = re.compile(r"^usage: .*(?:\n +.*)*", re.MULTILINE)


def on_one_line(text: str) -> str:
    """The words, wherever their lines are cut."""
    return " ".join(text.split())


def of_the_image(said: str) -> str:
    said = _CHOICES.sub(lambda found: f"(choose from {', '.join(repr(one) for one in found[1].split(', '))})", said)
    return _USAGE.sub(lambda found: on_one_line(found[0]), said)
