"""
What ``internal/deploy`` must answer: what holds a restart or a deploy back (src/release/guards.py), and what a release
changes, container by container (src/release/plan.py).
"""

import atexit
import dataclasses
import functools
import json
import os
import re
import shutil
import tempfile
import zlib
from datetime import date, datetime, timedelta, timezone
from zoneinfo import ZoneInfo

from conformance.reference import answers, raised

DEPLOY = "internal/deploy"
HEADER = "date,kind,close_new_york,name,source\n"
# The days the clocks change, in New York and in Paris: between the two, 02:00 in New York is 07:00 in Paris.
CLOCKS = ("2026-03-08", "2026-03-29", "2026-10-25", "2026-11-01", "2027-03-14", "2027-03-28", "2027-10-31", "2027-11-07")
ZONES = ("Europe/Paris", "America/New_York", "UTC", "Asia/Tokyo", "Asia/Kolkata", "America/St_Johns", "Australia/Lord_Howe", "Pacific/Apia")
# What is no zone. Capitals are left out: this Mac's files take europe/paris, the server's do not (guards_test.go).
NO_ZONE = (None, "", "Mars/Olympus", 5, True, ["Europe/Paris"], "Europe", "../etc", " UTC")
# What a configuration has no business holding where an object is expected.
ODD = (None, [], {}, "", 0, False, [1], "abc", 5, 1.5, True)


@functools.cache
def written(content: str) -> str:
    """A file holding ``content``, for a function that reads one."""
    folder = tempfile.mkdtemp(prefix="wata-reference-")
    atexit.register(shutil.rmtree, folder, ignore_errors=True)
    path = os.path.join(folder, "days.csv")
    with open(path, "w", encoding="utf-8") as out:
        out.write(content)
    return path


def the_calendar() -> str:
    from src.release import guards

    with open(guards.CALENDAR_PATH, encoding="utf-8") as days:
        return "".join(line for line in days if not line.startswith("#"))


def a_day(draw) -> date:
    """A day that matters: a holiday, an early close, one near a change of the clocks, or any."""
    picked = draw.random()
    if picked < 0.35:
        lines = the_calendar().splitlines()[1:]
        return date.fromisoformat(draw.choice(lines).split(",")[0]) + timedelta(days=draw.choice((0, 0, 0, 1, -1)))
    if picked < 0.7:
        return date.fromisoformat(draw.choice(CLOCKS)) + timedelta(days=draw.randint(-3, 8))
    return date(2026, 1, 1) + timedelta(days=draw.randint(0, 3 * 366))


def a_calendar(draw, day: date) -> str | None:
    """The calendar of the US market's days: WATA's own ("ours"), one made up around ``day``, or a file that cannot be read."""
    picked = draw.random()
    if picked < 0.5:
        return "ours"
    if picked < 0.6:
        return None
    rows = {}
    for _ in range(draw.randint(0, 3)):
        of = (day + timedelta(days=draw.choice((0, 0, 1, -1)))).isoformat()
        rows[of] = draw.choice((f"{of},closed,,A holiday,x", f"{of},early_close,{draw.choice(('13:00', '13:15', '9:30', '00:00', '23:59'))},A short day,x"))
    return HEADER + "".join(f"{rows[of]}\n" for of in sorted(rows))


def an_hour(draw, usual: int):
    if draw.random() < 0.85:
        return draw.choice((usual, usual, usual, str(usual), usual + 0.9, float(usual)))
    return draw.choice((None, "", "x", "8.5", " 8 ", "+8", "-3", "1_0", "1__0", "_8", True, False, -0.5, 24, 0, [8], {}, 10**30, -(10**30),
                        1e300, float("nan"), float("inf"), float("-inf"), "99999999999999999999"))


def a_close(draw):
    if draw.random() < 0.75:
        return draw.choice(("21:55", "15:55", "21:55:30", "0:00", "23:59", "09:00", "22:01"))
    return draw.choice((None, "", "21", 21, 21.55, "25:00", "21:75", "-1:00", "12:-5", "x:y", " 21 : 55 ", "+9:05", "2_1:5_5", ["a"], {"a": 1}, True, ":", "21:"))


def a_zone(draw, usual):
    return draw.choice(NO_ZONE) if draw.random() < 0.1 else usual


def a_configuration(draw, day: date) -> tuple[dict, dict]:
    """A configuration as the guards read it, now and then one that nobody would write; and what it means to say."""
    trading = draw.choice(ZONES) if draw.random() < 0.3 else "Europe/Paris"
    own = draw.choice(ZONES) if draw.random() < 0.3 else draw.choice(("America/New_York", None))
    start, end = draw.choice(((8, 22), (2, 16), (0, 24), (9, 17), (22, 8)))
    close = a_close(draw)
    hours = {"trading_start_hour": an_hour(draw, start), "trading_end_hour": an_hour(draw, end)}
    if own is not None or draw.random() < 0.1:
        hours["timezone"] = a_zone(draw, own)
    if draw.random() < 0.04:
        del hours[draw.choice(("trading_start_hour", "trading_end_hour"))]
    rules = []
    if draw.random() < 0.96:
        rules.append({"rule_type": "market_hours", "rule_config": hours if draw.random() < 0.96 else draw.choice(ODD)})
    if draw.random() < 0.6:
        listed = [(day + timedelta(days=draw.choice((0, 0, 1, 7)))).strftime("%d/%m/%Y") for _ in range(draw.randint(0, 2))]
        if draw.random() < 0.1:
            listed = draw.choice((None, day.strftime("%d/%m/%Y"), {day.strftime("%d/%m/%Y"): 1}, [None, 5, day.isoformat()], 7))
        settings = {"market_closed_dates": listed} if draw.random() < 0.95 else draw.choice(ODD)
        rules.append({"rule_type": "market_closed_dates", "rule_config": settings})
    if draw.random() < 0.8:
        rules.append({"rule_type": "day_trading", "rule_config": {"close_position_time": close} if draw.random() < 0.95 else draw.choice(ODD)})
    draw.shuffle(rules)
    if draw.random() < 0.1:
        rules.insert(0, draw.choice((None, "market_hours", 5, {}, {"rule_type": ["market_hours"]}, {"rule_type": "market_hours"})))
    general = {"timezone": a_zone(draw, trading)} if draw.random() < 0.9 else {}
    # Never a zone settings that is null, nor empty otherwise: Python then says nothing, and the Go takes the usual zone.
    odd = [value if value or value == {} else 5 for value in ODD]
    trade = {"config": {"general": general}, "rules": rules}
    config = {"trade": trade}
    if draw.random() < 0.1:
        draw.choice((
            lambda: trade.update(rules=draw.choice(ODD)), lambda: trade.update(config=draw.choice(ODD)), lambda: trade.pop("config"),
            lambda: trade["config"].update(general=draw.choice(odd)), lambda: trade["config"].pop("general"),
            lambda: config.update(trade=draw.choice(ODD)), lambda: config.pop("trade"),
        ))()
    return config, {"trading": trading, "own": own or trading, "start": start, "end": end, "close": close}


def at(day: date, hour: int, minute: int, zone: str) -> float:
    return (datetime(day.year, day.month, day.day, tzinfo=ZoneInfo(zone)).replace(hour=hour % 24, minute=minute)).timestamp()


@answers(DEPLOY, "hours", count=330)
def hours(draw, count):
    """Whether the market is open, whether WATA may trade, the hours both are read from, and the day once they are over."""
    from src.admin.release import Release
    from src.release import guards

    for _ in range(count):
        day = a_day(draw)
        config, meant = a_configuration(draw, day)
        calendar = a_calendar(draw, day)
        hour, zone = draw.choice((
            (meant["start"], meant["own"]), (meant["end"], meant["own"]), (13, "America/New_York"), (0, meant["own"]), (12, "UTC"), (draw.randint(0, 23), "UTC")))
        now = at(day, hour, 0, zone) + draw.choice((0, 0, -1, 1, -0.5, -1e-6, -1e-7, 900, 5400, 24 * 3600 - 1, draw.uniform(-7200, 7200)))
        path = {None: os.path.join(os.sep, "nowhere"), "ours": guards.CALENDAR_PATH}.get(calendar) or written(calendar)
        read = raised(guards.trading_hours, config)
        if "want" in read:
            read["want"] = [str(read["want"][0]), *(max(min(hour, 2**31 - 1), -(2**31)) for hour in read["want"][1:])]
        holds = raised(guards.within_hours, guards.trading_hours(config), now) if "want" in read else None
        if holds and "error" in holds:
            holds["error"] = holds["error"].partition(":")[0]  # its words are not those of every Python
        yield {
            "config": json.dumps(config), "now": now, "calendar": calendar, "hours": read, "holds": holds,
            "open": raised(guards.market_is_open, config, now), "trades": raised(guards.may_trade, config, now, guards.market_days(path)),
            "closed": raised(Release._closed_day, config, now),
        }


@answers(DEPLOY, "jobs", count=300)
def jobs(draw, count):
    """The scheduler's job that is due, within two minutes of a moment."""
    from src.release import guards

    for _ in range(count):
        day = a_day(draw)
        config, meant = a_configuration(draw, day)
        hour, minute, zone = draw.choice(((22, 0, meant["trading"]), (9, 0, meant["trading"]), (21, 55, meant["own"]), (15, 55, meant["own"]), (0, 0, meant["own"]), (23, 59, meant["own"])))
        now = at(day, hour, minute, zone) + draw.choice((0, 119, 120, 120.000001, 121, -119.5, -120, -120.25, -121, 3600, -3600, draw.uniform(-400, 400)))
        near = raised(guards.scheduler_job_near, config, now)
        if "error" in near:
            near["error"] = near["error"].split(", not ")[0]  # which hour it was, only 3.14 says
        yield {"config": json.dumps(config), "now": now, **near}


@answers(DEPLOY, "moments", count=350, image=True)
def moments(draw, count):
    """An instant as Docker, a journal or the database writes it."""
    from src.release import guards

    for _ in range(count):
        day = a_day(draw)
        text = f"{day.isoformat()}{draw.choice('TTTT _')}{draw.randint(0, 24):02d}:{draw.randint(0, 60):02d}:{draw.randint(0, 60):02d}"
        if draw.random() < 0.7:
            text += draw.choice("...,") + "".join(draw.choice("0123456789") for _ in range(draw.choice((0, 1, 3, 6, 7, 9, 12))))
        text += draw.choice(("Z", "Z", "Z", "+00:00", "", "+01:00", "-05:30", "+0000", "ZZ", " UTC", "+25:00"))
        if draw.random() < 0.15:
            text = draw.choice(("", "Z", ".", "..", "x", "0001-01-01T00:00:00Z", "0001-", day.isoformat(), text[:-3], text[2:], "9999-12-31T23:59:59.999999999Z",
                                f"{day.isoformat()}T10:00:00.12é3Z", f"{day.isoformat()}é10:00:00Z", "2026-W48-4T10:00:00.5Z"))
        if re.search(r"[.]\d*[+-](?!00:?00$)", text.replace("Z", "+00:00")):
            continue  # Python loses the offset after a fraction, and the Go does not (its corrected_test.go)
        found = guards.moment(text)
        yield {"text": text, "want": found and found.isoformat()}


ROLES = ("web_server", "telegram", "watchlist_manager", "price_recorder", "capital_feed", "ta_engine", "scheduler", "position_monitor", "trader", "admin",
         "service_control", "pg_backup", "traefik")


def a_situation(draw):
    from src.release.guards import Situation

    quiet = draw.random() < 0.3
    some = lambda *these: 0 if quiet and draw.random() < 0.8 else draw.choice(these)
    return Situation(
        positions_open=None if draw.random() < 0.15 else some(0, 0, 1, 2, 3), positions_listed=some(0, 0, 1, 2, 4),
        close_intents=tuple(str(draw.randint(7_000_000_000, 7_999_999_999)) for _ in range(some(0, 0, 1, 2))),
        market_open=not quiet and draw.random() < 0.5, live_rules=some(0, 1, 2), backtests_running=some(0, 0, 1, 2), study_running=bool(some(0, 0, 1)),
        scheduler_job_near=draw.choice((None, None, "the close of the day at 15:55 (America/New_York)")), agent_requests=some(0, 0, 1, 3))


@answers(DEPLOY, "monitored", count=120)
def monitored(draw, count):
    """What the position monitor's heartbeat says of the positions, which the deploy and the console read alike."""
    from src.admin.service_restart import _intents
    from src.release.host import Host

    for _ in range(count):
        tried = [{"position_id": draw.choice((str(draw.randint(7_000_000_000, 7_999_999_999)), 7829220002, None, 1.0, True, "é"))} for _ in range(draw.randint(0, 3))]
        if draw.random() < 0.15:
            tried = draw.choice(([*tried, {}], [*tried, None], [None], [["position_id"]], "tried", "", {"position_id": 1}, {}, 5, 0, True, None))
        listed = draw.choice((0, 1, 2, 5)) if draw.random() < 0.5 else draw.choice((
            None, "3", " 3 ", "", "0", "x", "1.5", "-2", 1.9, -0.5, 0.0, True, False, [], [2], {}, {"a": 1}, 10**30, float("nan"), float("inf"), float("-inf")))
        figures = {"close_intents": tried, "positions_listed": listed}
        for name in ("close_intents", "positions_listed"):
            if draw.random() < 0.08:
                del figures[name]
        beat = {"beat_at": datetime.now(timezone.utc).isoformat(), "figures": figures}
        host = Host.__new__(Host)
        host.docker = type("Database", (), {"psql": lambda self, sql: json.dumps(beat)})()
        found = raised(host._monitor_beat, datetime.now(timezone.utc).timestamp())
        assert repr(found) == repr(raised(_intents, beat))
        if "want" in found:
            intents, positions = found["want"]
            found["want"] = {"intents": intents, "listed": max(min(positions, 2**31 - 1), -(2**31))}
        yield {"figures": json.dumps(figures), **found}


@answers(DEPLOY, "guards", count=140)
def held(draw, count):
    """What holds each service back, for a restart and for a deploy."""
    from src.release.guards import deploy_refusal, refusal

    for _ in range(count):
        situation = a_situation(draw)
        found = {role: [refusal(role, situation), deploy_refusal(role, situation)] for role in ROLES}
        yield {**dataclasses.asdict(situation), "written": json.dumps(dataclasses.asdict(situation)),
               "want": {role: said for role, said in found.items() if said != [None, None]}}


@answers(DEPLOY, "order", count=60)
def order(draw, count):
    from src.release.guards import ordered

    for _ in range(count):
        names = [draw.choice(ROLES[:10]) for _ in range(draw.randint(0, 7))]
        if draw.random() < 0.2:
            names += draw.choices(("postgres", "admin1", "", "Trader"), k=draw.randint(1, 4))
        yield {"names": names, **raised(ordered, names)}


CONTAINERS = (
    ("web_server1", "web_server"), ("telegram1", "telegram"), ("scheduler1", "scheduler"), ("trader1", "trader"), ("position_monitor1", "position_monitor"),
    ("watchlist_manager1", "watchlist_manager"), ("admin1", "admin"), ("service_control1", "service_control"), ("price_recorder1", "price_recorder"),
    ("capital_feed1", "capital_feed"), ("ta_engine1", "ta_engine"), ("pg_backup1", "pg_backup"), ("traefik", "traefik"), ("postgres1", "postgres1"),
    ("rabbitmq1", "rabbitmq1"),
)
FILES = tuple(f"src/{name}.py" for name in ("a", "b", "c", "d", "trade/rules", "admin/ta_rules", "admin/app", "vault/keys", "é", "Z")) + tuple(f"src/m{n}.py" for n in range(12))
LIBRARIES = ("fastapi", "numpy", "asyncpg", "uvloop")


def a_fingerprint(draw, before: dict | None = None) -> dict:
    """What a container runs, or what it would once a few things of ``before`` have changed."""
    files = {path: draw.choice(("1", "2", None)) if draw.random() < 0.1 else "1" for path in draw.sample(FILES, draw.randint(1, 8))}
    libraries = {name: "1.0" for name in draw.sample(LIBRARIES, draw.randint(0, 4))}
    platform = "p1"
    if before is not None:
        files, libraries = dict(before["files"]), dict(before["distributions"])
        if draw.random() < 0.5:
            for path in draw.sample(FILES, draw.choice((1, 1, 2, 2, 12, 15))):
                files[path] = draw.choice(("2", "3"))
            if draw.random() < 0.3:
                files.pop(draw.choice(sorted(files)))
        if draw.random() < 0.2:
            libraries[draw.choice(LIBRARIES)] = draw.choice(("1.0", "2.0"))
            if draw.random() < 0.5:
                libraries.pop(draw.choice(sorted(libraries)))
        platform = draw.choice(("p1", "p1", "p2"))
    digest = lambda of: f"{zlib.crc32(repr(sorted((name, str(value)) for name, value in of.items())).encode()):08x}"
    found = {"code": digest(files), "files": files, "libraries": digest(libraries), "distributions": libraries, "platform": platform}
    if draw.random() < 0.03:
        found["code"] += "!"  # it differs, and no file says so
    if draw.random() < 0.03:
        found["libraries"] += "!"
    if draw.random() < 0.7:
        found["platform_said"] = "Python 3.14.11, Node v24.1.0"
    return found


def a_container(draw, name: str, role: str):
    from src.release.plan import BACKUP, INFRA, WATA, Container

    kind = BACKUP if role == "pg_backup" else INFRA if role in ("traefik", "postgres1", "rabbitmq1") else WATA
    current = a_fingerprint(draw)
    language = draw.choice(("python", "python", "python", "go"))
    return Container(
        name=name, role=role, kind=kind, running=draw.random() < 0.95, image="wata-base:0.59.1", version=draw.choice(("0.59.1", "0.59.1", None)),
        current=None if draw.random() < 0.04 else current, target=None if draw.random() < 0.04 else a_fingerprint(draw, current),
        compose=draw.choice(([], [], [], [], ["environment"], ["environment", "image"], None)), image_settings=draw.random() < 0.05,
        runtime=language, pinned=draw.choice(("python", "go", "rust")) if draw.random() < 0.08 else language,
        linked=draw.sample(FILES, draw.randint(0, 2)) if language == "go" else [])


@answers(DEPLOY, "plans", count=40)
def plans(draw, count):
    """A step for each container: what changes, when it goes, with whom, and how all of it is said."""
    from src.release.plan import make_plan, said, summary

    for _ in range(count):
        containers = [a_container(draw, name, role) for name, role in draw.sample(CONTAINERS, draw.choice((0, 1, 3, 5, 5, 6, 7)))]
        situation = a_situation(draw)
        names = [container.name for container in containers]
        wanted = draw.choice((None, draw.sample(names, draw.randint(0, len(names)))))
        if wanted and draw.random() < 0.15:
            wanted += ["postgres", "nobody1", "nobody1"]
        holds = {name: "a dump is being written or checked" for name in names if draw.random() < 0.1}
        asked = {"wanted": wanted, "target": "0.61.0", "holds": holds, "force": draw.random() < 0.2, "platform": draw.random() < 0.3}
        found = raised(lambda: make_plan(containers, situation, **asked))
        if "want" in found:
            steps = found["want"]
            found["want"] = {"steps": json.dumps([step.as_dict() for step in steps]), "summary": json.dumps(summary(steps)), "said": [said(step) for step in steps]}
        yield {"containers": [dataclasses.asdict(container) for container in containers], "situation": dataclasses.asdict(situation), **asked, **found}
