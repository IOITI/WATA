"""
What the Go console says otherwise than the Python's on purpose.

The Python goes no further since December 2026. Its console still runs beside the Go's in these tests, and says that a change of
the Go changed what it was to change and nothing else: what it was to change is written here, by what is compared (the path of
a page without its query, a queue, a statement, a file), as the places left out of both answers. A place is a key's, those it is
under before it, ``[]`` for each item of a list:

    "/api/positions": ("[].note", "totals.fees"),        # a note on each position, and what they cost: new in 1.3.0

What the Go gives there is held by a test of its own.

Words that the Go has everywhere in the place of the Python's are in ``WORDS``: its own, then the Python's.
"""

import re

WORDS: tuple[tuple[str, str], ...] = (
    # Where the next days of the calendars go: each language is built with its own.
    ("internal/market/data/us_market_calendar.csv", "src/trade/data/us_market_calendar.csv"),
    ("Add the next ones to internal/market/data/macro_calendar.csv", "Update it (python -m lab calendar check)"),
    ("add the next ones to internal/market/data/macro_calendar.csv", "update it (python -m lab calendar check)"),
    # The command that makes the services' keys: there is no Python where they are made.
    ("watactl vault keygen", "python -m src.vault keygen"),
    # What two settings of before are read by, on the Configuration page.
    ("nothing on the server reads it.", "only the one-time migration (src/database/migration.py) reads it."),
    ("(internal/saxo/login)", "(src/saxo_authen/endpoints.py)"),
)

MEANT: dict[str, tuple[str, ...]] = {
    # The best a day stood at is that of the order in which its trades closed; Python's, of the order its table gives them in.
    "/api/report": ("last_7_days[].best",),
}


def in_pythons_words(go: str) -> str:
    for own, pythons in WORDS:
        go = go.replace(own, pythons)
    return go


def left_out(what: str, *answers) -> tuple:
    """The answers without what is meant to differ between them."""
    for place in MEANT.get(what.partition("?")[0], ()):
        steps = re.findall(r"\[\]|[^.\[\]]+", place)
        for answer in answers:
            _take_out(answer, steps)
    return answers


def _take_out(value, steps: list[str]) -> None:
    step, *after = steps
    if step == "[]":
        for item in value if isinstance(value, list) else ():
            _take_out(item, after)
    elif isinstance(value, dict) and step in value:
        if after:
            _take_out(value[step], after)
        else:
            del value[step]
