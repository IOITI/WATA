"""What two answers have of different, in order, but for what each of the two programs makes up by itself."""

import datetime
import json
import re

# A moment both wrote as they were asked is not the same to the millisecond.
CLOSE = 5.0
# The two are made one after the other: what each wrote then is as far apart as making one takes, on a machine at work.
MADE_APART = 30.0


class Written(str):
    """A number, as it was written: 1 and 1.0 are two."""

    @property
    def value(self) -> float:
        return float(self)


def read(text: str | bytes):
    return json.loads(text, parse_int=Written, parse_float=Written, parse_constant=Written)


def _moment(text) -> datetime.datetime | None:
    if not isinstance(text, str) or not re.match(r"\d{4}-\d\d-\d\d[T ]\d\d:\d\d", text):
        return None
    try:
        moment = datetime.datetime.fromisoformat(text)
    except ValueError:
        return None
    return moment if moment.tzinfo else moment.replace(tzinfo=datetime.timezone.utc)


def _made_apart(python: str, go: str) -> datetime.datetime | None:
    """The first of two moments, written alike, no farther apart than the two answers may be."""
    one, other = _moment(python), _moment(go)
    if one is None or other is None or shape(python) != shape(go) or abs((one - other).total_seconds()) > MADE_APART:
        return None
    return one


def _just_now(python: str, go: str) -> bool:
    """Two moments, written alike, of a moment ago."""
    one = _made_apart(python, go)
    return one is not None and abs((datetime.datetime.now(datetime.timezone.utc) - one).total_seconds()) < 120


def _without_now(python: str, go: str) -> tuple[str, str]:
    """Two texts without the moments they hold, each like the other's: an hour that something ends at, as well as now."""
    moment = re.compile(r"\d{4}-\d\d-\d\d[T ]\d\d:\d\d:\d\d(?:\.\d+)?(?:Z|[+-]\d\d:\d\d)?")
    theirs, ours = moment.findall(python), moment.findall(go)
    if len(theirs) != len(ours) or not all(one == other or _made_apart(one, other) for one, other in zip(theirs, ours)):
        return python, go
    return moment.sub("now", python), moment.sub("now", go)


def shape(text: str) -> str:
    """A text without what it says: its length, and what is neither a letter nor a digit, a dash nor a line under."""
    return re.sub(r"[A-Za-z0-9_-]", "a", re.sub(r"\.\d+(?=[+Z])", ".0", text))


def _apart(python: str, go: str) -> float:
    """The seconds between two moments, and no end of them between texts that are none."""
    try:
        return abs((datetime.datetime.fromisoformat(python) - datetime.datetime.fromisoformat(go)).total_seconds())
    except (TypeError, ValueError):
        return float("inf")


def differences(python, go, *, own=(), near=(), at: str = "") -> list[str]:
    """
    ``own`` names what each makes by itself, an id say: only its shape is compared, and of a number, 68 ms here and 112
    there, that it is one. ``near`` names what counts the seconds:
    numbers a few apart are the same, in a text too. A name is a key's, wherever it is.
    """
    name = re.sub(r"\[\d+\]$", "", at).rpartition(".")[2]
    if isinstance(python, dict) and isinstance(go, dict):
        found = [] if list(python) == list(go) else [f"{at or 'the answer'}: its keys are {list(go)}, Python's {list(python)}"]
        for key in python:
            if key in go:
                found += differences(python[key], go[key], own=own, near=near, at=f"{at}.{key}" if at else key)
        return found
    if isinstance(python, list) and isinstance(go, list):
        found = [] if len(python) == len(go) else [f"{at or 'the answer'}: {len(go)} items, Python {len(python)}"]
        for i, (one, other) in enumerate(zip(python, go)):
            found += differences(one, other, own=own, near=near, at=f"{at}[{i}]")
        return found
    if python == go and type(python) is type(go):
        return []
    if isinstance(python, str) and isinstance(go, str) and type(python) is type(go):
        if name in own and (isinstance(python, Written) or shape(python) == shape(go)) or _just_now(python, go):
            return []
        if name in near:
            if _apart(python, go) <= CLOSE:
                return []
            python, go = _without_now(python, go)
            words, others = re.split(r"(\d+(?:\.\d+)?)", python), re.split(r"(\d+(?:\.\d+)?)", go)
            if words[::2] == others[::2] and all(abs(float(a) - float(b)) <= CLOSE for a, b in zip(words[1::2], others[1::2])):
                return []
    return [f"{at or 'the answer'}: Go {go!r}, Python {python!r}"]
