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


# A moment as somebody writes one. CPython has read a few more (17,0554 for an hour, +05:90), not the same ones from one
# version to the next: those are not asked.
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
    for _ in range(count):
        text = spoilt(draw, a_day_said(draw))
        yield {"text": text, **judged(date.fromisoformat, text)}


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
