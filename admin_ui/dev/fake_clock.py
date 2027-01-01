"""
The hour it is for the made-up WATA: this machine's, or the one that FAKE_NOW names (``2026-12-17T16:42``, in Paris), from where
it goes on. To be imported before whatever reads the time: ``datetime.now`` and ``time.time`` say that hour here, and ``build``
and ``environment`` give it to the programs in Go (conformance/fakes/clock.py). What lasts is left alone: a second that is
waited for lasts a second.
"""

import datetime
import os
import time
from zoneinfo import ZoneInfo

from conformance.fakes import clock

DateTime, machine = datetime.datetime, time.time
# FAKE_PICTURES=1: the day the guide's pictures are taken on (npm run pictures), unless FAKE_NOW names another. Nothing of it is to
# be looked into: no sale refused, no release waiting, every quote fresh, room for another trade. And the index goes as a market
# does (fake_prices.py), recorded for seven weeks: sessions of every kind, and backtests over more than twenty days.
PICTURES = os.environ.get("FAKE_PICTURES") == "1"
ASKED = os.environ.get("FAKE_NOW") or ("2026-12-17T16:42" if PICTURES else "")
# How many seconds ahead of this machine's clock it is, or behind.
AHEAD = round(DateTime.fromisoformat(ASKED).replace(tzinfo=ZoneInfo("Europe/Paris")).timestamp() - machine()) if ASKED else 0


class _Any(type):
    """A datetime of the library's own is one of these as well: those that asyncpg reads."""

    def __instancecheck__(cls, value) -> bool:
        return isinstance(value, DateTime)


class _DateTime(DateTime, metaclass=_Any):
    @classmethod
    def now(cls, tz=None):
        return cls.fromtimestamp(time.time(), tz)


if ASKED:
    datetime.datetime, time.time = _DateTime, lambda: machine() + AHEAD


def build(root: str, programs: list[str], folder: str) -> None:
    """Those programs, from ``root``'s cmd/, on a clock that is led: put in ``folder``."""
    os.makedirs(folder, exist_ok=True)
    for program in programs:
        clock.build(root, program, folder)


def environment(folder: str) -> dict[str, str]:
    """What leads them to this hour: a file of ``folder``."""
    path = os.path.join(folder, "clock")
    with open(path, "w", encoding="ascii") as file:
        file.write(str(AHEAD))
    return {clock.VARIABLE: path}
