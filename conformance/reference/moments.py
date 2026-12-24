"""What ``internal/pytime`` must answer: days and moments read, written, and placed on the clocks of a city."""

import re
from datetime import date, datetime, time, timedelta, timezone
from zoneinfo import ZoneInfo

from conformance.reference import answers, raised

PACKAGE = "internal/pytime"
ZONES = ("Europe/Paris", "America/New_York", "UTC", "Europe/London", "Asia/Tokyo", "Australia/Sydney")
CHANGES = (date(2026, 3, 8), date(2026, 3, 29), date(2026, 10, 25), date(2026, 11, 1), date(2027, 3, 14), date(2027, 3, 28),
           date(2026, 4, 5), date(2026, 10, 4))
FORMATS = ("%Y-%m-%dT%H:%M:%SZ", "%Y-%m-%d %H:%M:%S", "%Y%m%d-%H%M%S", "%d/%m/%Y", "%H:%M", "%Y-%m-%d", "%Y-%m-%d %H:%M",
           "%Y-%m-%dT%H:%M:%S.%f")


# A moment as somebody writes one. CPython reads a few more (+05:90), not the same ones from one version to the next:
# those are asked of the image's alone (odd_moments).
WRITTEN = re.compile(r".{7,10}(.\d\d(:?\d\d(:?\d\d([.,]\d+)?)?)?(Z|[+-]\d\d(:?[0-5]\d(:?[0-5]\d)?)?)?)?", re.DOTALL)


def a_moment(draw) -> datetime:
    return datetime(2026, 1, 1) + timedelta(microseconds=draw.randrange(3 * 365 * 86400) * 10 ** 6 + draw.choice((0, 0, 1, 500000, 123456, 999999)))


def judged(function, *arguments):
    """The answer, or Python's refusal: whole when it names the text, its kind alone when it names a number out of its
    range, which 3.14 says otherwise than 3.12."""
    given = raised(function, *arguments)
    if "error" in given and not given["error"].startswith(("ValueError: Invalid iso", "ValueError: time data", "ValueError: unconv")):
        return {"refused": True}
    return given


def spoilt(draw, text: str) -> str:
    at = draw.randrange(len(text) + 1)
    return draw.choice((
        text, text, text[:at], text[:at] + draw.choice("0123456789-:TZ+W. ,é") + text[at:], text[:at] + text[at + 1:],
        text[:at] + draw.choice("0123456789") + text[at + 1:],
    ))


def a_day_said(draw) -> str:
    day = date(2026, 1, 1) + timedelta(days=draw.randrange(-900, 900))
    year, week, weekday = day.isocalendar()
    return draw.choice((day.isoformat(), day.isoformat(), day.strftime("%Y%m%d"), f"{year}-W{week:02d}-{weekday}",
                        f"{year}W{week:02d}{weekday}", f"{year}-W{week:02d}", f"{year}W{week:02d}", f"{year}-W53-1"))


@answers(PACKAGE, "days", count=300)
def days(draw, count):
    """What is written after a day of eight figures is passed over by 3.12, and refused by the image's (``odd_days``)."""
    for _ in range(count):
        text = spoilt(draw, a_day_said(draw))
        given = judged(date.fromisoformat, text)
        if "want" not in given or re.fullmatch(r"\d{4}(-\d\d-|\d\d)\d\d|\d{4}-?W\d\d(-?\d)?", text):
            yield {"text": text, **given}


@answers(PACKAGE, "moments", count=500)
def moments(draw, count):
    def read(text):
        moment = datetime.fromisoformat(text)
        return [moment.isoformat(), moment.tzinfo is not None, (moment if moment.tzinfo else moment.replace(tzinfo=timezone.utc)).timestamp()]

    asked = 0
    while asked < count:
        said = a_moment(draw).time().isoformat()
        said = draw.choice((said, said, said, said.replace(":", ""), said[:5], said[:2], said[:-1], said.replace(".", ","), said + "4", ""))
        zone = draw.choice(("", "Z", "+00:00", "+02:00", "-05:00", "+0530", "-00:00", "+01", "+02:00:30"))
        text = spoilt(draw, f"{a_day_said(draw)}{draw.choice('TTTT t_é')}{said}{zone}")
        given = judged(read, text)
        if "want" in given and (not WRITTEN.fullmatch(text) or text[:2] not in ("19", "20", "21")):
            continue
        asked += 1
        yield {"text": text, **given}


@answers(PACKAGE, "written", count=200)
def moments_written(draw, count):
    for _ in range(count):
        seconds = draw.choice((
            draw.uniform(1.7e9, 1.9e9), float(draw.randrange(1_700_000_000, 1_900_000_000)), draw.randrange(10 ** 9) + 0.5,
            draw.randrange(1_700_000_000_000_000, 1_900_000_000_000_000) / 2 / 1e6, -draw.uniform(0, 1e9),
        ))
        zone = draw.choice(ZONES)
        moment = datetime.fromtimestamp(seconds, ZoneInfo(zone))
        yield {
            "seconds": seconds, "zone": zone, "iso": moment.isoformat(), "iso_seconds": moment.isoformat(timespec="seconds"),
            "naive": moment.replace(tzinfo=None).isoformat(), "text": str(moment), "timestamp": moment.timestamp(),
            "day": moment.date(), "weekday": moment.weekday(), "zulu": moment.astimezone(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
        }


@answers(PACKAGE, "clocks", count=300)
def clocks(draw, count):
    import pytz

    for _ in range(count):
        day = draw.choice(CHANGES) + timedelta(days=draw.choice((-1, 0, 0, 0, 1))) if draw.random() < 0.8 else a_moment(draw).date()
        at = time(draw.choice((0, 1, 1, 2, 2, 2, 3, 3, 9, 15, 23)), draw.choice((0, 30, 59)), draw.choice((0, 0, 7)))
        zone = draw.choice(ZONES)
        yield {
            "day": day, "hour": at.hour, "minute": at.minute, "second": at.second, "zone": zone,
            "zoneinfo": int(datetime.combine(day, at, ZoneInfo(zone)).timestamp()),
            "pytz": int(pytz.timezone(zone).localize(datetime.combine(day, at)).timestamp()),
        }


@answers(PACKAGE, "formats", count=400)
def formats(draw, count):
    for _ in range(count):
        wanted = draw.choice(FORMATS)
        text = a_moment(draw).strftime(wanted)
        if draw.random() < 0.2:
            text = text.replace("-0", "-").replace(":0", ":").replace("T0", "T").lower()
        text = spoilt(draw, text)
        yield {"text": text, "format": wanted, **judged(lambda: datetime.strptime(text, wanted).isoformat())}


@answers(PACKAGE, "out_of_range", count=80, image=True)
def out_of_range(draw, count):
    for text in ("2026-13-01", "2026-02-29", "2026-00-10", "2026-01-00", "0000-01-01", "2026-04-31"):
        yield {"text": text, **raised(lambda: datetime.fromisoformat(text).isoformat())}
    for text in ("2026-01-31T24:00:00", "2026-01-31T24:00:01", "2026-01-31T25:00", "2026-01-31T12:60", "2026-01-31T12:00:60",
                 "2026-12-31T24:00", "2026-01-31T12:00+25:00", "2026-01-31T12:00+23:60"):
        yield {"text": text, **raised(lambda: datetime.fromisoformat(text).isoformat())}
    for _ in range(count):
        text = f"2026-{draw.randint(0, 14):02d}-{draw.randint(0, 33):02d}T{draw.randint(0, 25):02d}:{draw.randint(50, 61):02d}:{draw.randint(50, 61):02d}"
        yield {"text": text, **raised(lambda: datetime.fromisoformat(text).isoformat())}


def a_clock(draw) -> str:
    """Hours, minutes and seconds as no clock shows them, their marks now and then out of their place."""
    mark = draw.choice((":", ":", ""))
    said = mark.join(f"{draw.randint(0, 99) if draw.random() < 0.1 else draw.randint(0, 24)}".zfill(2) for _ in range(draw.randint(1, 3)))
    if draw.random() < 0.1:
        said = said.replace(":", draw.choice(".,"), 1)
    return said + draw.choice(("", "", "", ".5", ",123", ".123456", ".1234567", "4", "."))


@answers(PACKAGE, "odd_moments", count=600, image=True)
def odd_moments(draw, count):
    """Dates and times written anyhow, and Python's whole words for those it refuses."""
    asked = 0
    while asked < count:
        zone = draw.choice(("", "Z", f"+{a_clock(draw)}", f"-{a_clock(draw)}"))
        text = f"{a_day_said(draw)}{draw.choice('TT -5é')}{a_clock(draw)}{zone}"
        if draw.random() < 0.3:
            text = spoilt(draw, text)
        given = raised(datetime.fromisoformat, text)
        if "want" in given:
            if given["want"].tzinfo and given["want"].utcoffset().microseconds:
                continue  # Go's offsets are of whole seconds
            given = {"want": given["want"].isoformat()}
        asked += 1
        yield {"text": text, **given}


@answers(PACKAGE, "odd_days", count=300, image=True)
def odd_days(draw, count):
    for text in ("20261019xx", "2026101912", "2026W43-1", "2026-W431", "2026W431xx", "2026-W43-1", "2026-10-1 ", "2026W531", "2025W531", "9999W527"):
        yield {"text": text, **raised(date.fromisoformat, text)}
    for _ in range(count):
        text = spoilt(draw, spoilt(draw, a_day_said(draw)))
        yield {"text": text, **raised(date.fromisoformat, text)}


@answers(PACKAGE, "odd_formats", count=300, image=True)
def odd_formats(draw, count):
    """Moments whose noughts are spaces, or are not there: 3.14 reads an hour so (T 9:05), where 3.12 did not."""
    for _ in range(count):
        wanted = draw.choice(FORMATS)
        text = re.sub(r"(?<!\d)0", lambda _: draw.choice("0  ") if draw.random() < 0.8 else "", a_moment(draw).strftime(wanted))
        if draw.random() < 0.2:
            text = spoilt(draw, text)
        yield {"text": text, "format": wanted, **raised(lambda: datetime.strptime(text, wanted).isoformat())}


@answers(PACKAGE, "zones")
def zones(draw, count):
    """Every name pytz takes, and some it does not."""
    import pytz

    for name in [*pytz.all_timezones, "europe/paris", "utc", "AMERICA/new_york", "New York", "UTC+1", "", " Europe/Paris", "Europe/Paris "]:
        try:
            pytz.timezone(name)
            taken = True
        except pytz.UnknownTimeZoneError:
            taken = False
        yield {"name": name, "is": taken}
