"""
One calendar of the US releases and one of the US market's days for the two languages that a test compares: the Go's
(internal/market/data), which are the ones kept ahead. The Python's own files are left as they were, and the reference
answers rest on them (internal/market/markettest).
"""

import os

FOLDER = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "internal", "market", "data")


def path(name: str) -> str:
    """The file of a calendar: ``macro_calendar`` or ``us_market_calendar``."""
    return os.path.join(FOLDER, f"{name}.csv")


def read_the_gos() -> None:
    """From now on the Python that runs this reads them too, wherever it names no file of its own."""
    from src.release import guards
    from src.trade import macro_calendar, market_calendar

    macro_calendar.read_calendar.__defaults__ = (path("macro_calendar"),)
    for read in (market_calendar.read_market_calendar, guards.market_days):
        read.__defaults__ = (path("us_market_calendar"),)
