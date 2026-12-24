"""
What the console says of a release and of a restart, and what it asks of ``watadeploy``: the saved changes a service does not
run with (src/admin/service_restart.py), and, over the status that ``watadeploy`` writes, what waits, what may be asked, what
is said once and in which words (src/admin/release.py).
"""

import asyncio
import json
import logging
import os
import tempfile
from datetime import datetime, timedelta, timezone

from conformance.reference import answers, raised

RESTARTS, RELEASES = "internal/admin/restarts", "internal/admin/releases"
START = datetime(2026, 10, 30, 7, tzinfo=timezone.utc)
CONTAINERS = {"trader1": "trader", "admin1": "admin", "price_recorder1": "price_recorder", "ta_engine1": "ta_engine", "pg_backup1": "pg_backup"}
CLOSE = "trade.rules[day_trading].rule_config.close_position_time"
HOURS = "trade.rules[market_hours].rule_config.trading_start_hour"


def rule(config: dict, kind: str) -> dict:
    """The settings of a rule of the configuration, which is added when it is not there."""
    rules = config.setdefault("trade", {}).setdefault("rules", [])
    found = next((one for one in rules if one["rule_type"] == kind), None)
    if found is None:
        rules.append(found := {"rule_type": kind, "rule_name": kind, "rule_config": {}})
    return found["rule_config"]


# Parameters that several services read, one, or none; one that nobody knows, and a secret, which the journal keeps masked.
PARAMETERS = {
    CLOSE: lambda config, value: rule(config, "day_trading").update(close_position_time=value),
    HOURS: lambda config, value: rule(config, "market_hours").update(trading_start_hour=value),
    "reporting.signal_silence_minutes": lambda config, value: config.setdefault("reporting", {}).update(signal_silence_minutes=value),
    "logging.level": lambda config, value: config.setdefault("logging", {}).update(level=value),
    "admin.mcp_enabled": lambda config, value: config.setdefault("admin", {}).update(mcp_enabled=value),
    "trade.config.price_recorder.enabled": lambda config, value: config.setdefault("trade", {}).setdefault("config", {}).setdefault("price_recorder", {}).update(enabled=value),
    "nobody.knows": lambda config, value: config.setdefault("nobody", {}).update(knows=value),
    "telegram.bot_token": lambda config, value: config.setdefault("telegram", {}).update(bot_token=value),
}
VALUES = ("21:55", "21:50", 8, 8.0, 9, 1, True, False, None, "", 0, ["a", 1], ["a"], [], "INFO", "a secret of the tests")


@answers(RESTARTS, "pending", count=90)
def pending(draw, count):
    """The changes that a service does not run with, by the saves written down and the file as it is."""
    from src.admin.service_restart import ORDER, pending_changes

    for _ in range(count):
        started = draw.choice((START, START, START, START + timedelta(microseconds=1), None))
        journal, last = [], None
        for _ in range(draw.randint(0, 5)):
            last = at = START + timedelta(seconds=draw.choice((-3600, -5, 0, 0, 1, 60, 60, 600, 7200)), microseconds=draw.choice((0, 0, 1, 500000)))
            changes = [{"path": path, "before": draw.choice(VALUES), "after": draw.choice(VALUES), **draw.choice(({}, {}, {"added": False}, {"added": True}))}
                       for path in draw.sample(list(PARAMETERS), draw.randint(0, 4))]
            journal.append({"at": draw.choice((at.isoformat(), at.isoformat(), at.isoformat().replace("+00:00", "Z"))), "changes": changes})
            if draw.random() < 0.12:
                draw.choice((lambda: journal[-1].pop("at"), lambda: journal[-1].update(at=draw.choice((None, "", "soon", "0001-01-01T00:00:00Z"))),
                             lambda: journal[-1].pop("changes"), lambda: journal[-1].update(changes=None)))()
        config = {}
        for path in draw.sample(list(PARAMETERS), draw.randint(2, len(PARAMETERS))):
            PARAMETERS[path](config, draw.choice(VALUES))
        written = draw.choice((None, START, START + timedelta(microseconds=1), START + timedelta(hours=1), START - timedelta(hours=1),
                               *([last, last + timedelta(seconds=5), last + timedelta(seconds=5, microseconds=1), last + timedelta(seconds=4)] if last else [])))
        yield {
            "started": started and started.isoformat(), "journal": json.dumps(journal), "config": json.dumps(config), "written": written and written.isoformat(),
            "want": {service: pending_changes(service, started, journal, config, written) for service in ORDER},
        }


class Docker:
    """A control service over containers made up, and what says that each service is at work again: as a scene tells it."""

    def __init__(self, scene: dict):
        self.scene, self.now, self.restarted, self.looks, self.works, self.guards = scene, 0.0, [], {}, {}, 0

    async def sleep(self, seconds: float) -> None:
        self.now += seconds

    def state(self, service: str) -> dict:
        told = self.scene["services"][service]
        if service not in self.restarted:
            return told["before"]
        look = self.looks[service]
        passed = [state for from_look, state in told["after"] if look >= from_look]
        return passed[-1] if passed else told["before"]

    async def services(self, max_age=0) -> list[dict]:
        current = self.restarted[-1] if self.restarted else None
        if current:
            self.looks[current] += 1
            if self.looks[current] in self.scene["services"][current]["silent"]:
                raise RuntimeError("control service: ConnectError")
        return [{"service": service, **self.state(service)} for service in self.scene["services"] if self.state(service) is not None]

    async def restart(self, service: str) -> dict:
        from src.admin.service_control import RestartRefused

        if refused := self.scene["services"][service]["refused"]:
            raise RestartRefused(429, refused, 200)
        self.restarted.append(service)
        self.looks[service] = 0
        return {"service": service, "requested_at": f"2026-10-30T08:{len(self.restarted):02d}:00+00:00"}

    async def before(self, service: str):
        return None

    async def ready(self, service: str, started_at, before) -> tuple[bool, str]:
        told = self.scene["services"][service]["work"]
        self.works[service] = self.works.get(service, -1) + 1
        ready, said = told[min(self.works[service], len(told) - 1)]
        if ready is None:
            raise RuntimeError(said)
        return ready, f"{said} since {started_at.isoformat()}"

    async def situation(self):
        from src.release.guards import Situation

        told = self.scene["guards"][min(self.guards, len(self.scene["guards"]) - 1)]
        self.guards += 1
        if told is None:
            raise RuntimeError("'list' object has no attribute 'get'")
        return Situation(**told)


def a_life(draw, number: int) -> dict:
    """What becomes of a service restarted: when it runs again and works, by the looks at it, or what goes wrong."""
    running = {"state": "running", "running": True, "restarting": False, "started_at": draw.choice(("2026-10-24T07:00:00.123456789Z", "2026-10-24T07:00:00Z")), "last_restart": draw.choice((
        None, None, {"requested_at": "2026-10-23T20:00:00+00:00", "ok": False, "detail": "an old one"}))}
    asked = f"2026-10-30T08:{number:02d}:00+00:00"
    again = {**running, "started_at": draw.choice((f"2026-10-30T08:{number:02d}:01.5Z", f"2026-10-30T08:{number:02d}:01.500000001Z")), "last_restart": {"requested_at": asked, "ok": True, "detail": None}}
    late = draw.choice((1, 1, 2, 5, 89, 90, 91))
    after = [(late, again)]
    if draw.random() < 0.3:
        after.insert(0, (0, draw.choice(({**running, "running": False, "state": "exited"}, {**again, "restarting": True}, {**again, "running": False}))))
    if draw.random() < 0.25:
        after = draw.choice(([], [(0, None)], [(late, {**running, "last_restart": {"requested_at": asked, "ok": False, "detail": draw.choice(("Docker answered 500", None))}})],
                             [(late, {**again, "started_at": draw.choice((None, "soon", "0001-01-01T00:00:00Z"))})]))
    works = [(draw.choice((False, False, None)), draw.choice(("No heartbeat of its new start yet", "web_server: HTTP 500", ""))) for _ in range(draw.choice((0, 0, 1, 3, 89, 90, 91)))]
    return {"before": draw.choice((running,) * 8 + ({"state": "absent"}, None, {**running, "running": False, "state": "exited"})), "after": after, "refused": draw.choice((None,) * 14 + ("lately: again in 200 s",)),
            "silent": draw.sample(range(1, 8), draw.choice((0, 0, 1, 3))), "work": works + [(True, draw.choice(("Beating again", "Running")))]}


@answers(RESTARTS, "plans", count=24)
def plans(draw, count):
    """A plan of restarts as it goes: what is told to the pages, on Telegram and in the log, and how long it takes."""
    from src.admin.service_restart import ORDER, RestartPlans, logger

    class Written(logging.Handler):
        def emit(self, record):
            lines.append(f"{record.levelname} {record.getMessage()}")

    for _ in range(count):
        chosen = draw.sample(ORDER, draw.choice((1, 1, 2, 2, 3, 4)))
        calm = {"positions_open": 0, "market_open": False}
        scene = {"services": {service: a_life(draw, number) for number, service in enumerate(sorted(chosen, key=ORDER.index), 1)},
                 "guards": [calm] * draw.randint(1, 4) + ([] if draw.random() < 0.7 else [draw.choice(({"positions_open": 1}, {"positions_open": None}, {"market_open": True}, None))])}
        docker, events, told, lines = Docker(scene), [], [], []

        class Events:
            @staticmethod
            def publish(kind, plan):
                events.append(json.dumps([kind, {**plan, "started_at": "<now>"}]))

        async def notify(text):
            told.append(text)

        async def live(forced):
            restarts = RestartPlans(docker, docker, docker.situation, Events, notify=notify, clock=lambda: docker.now, sleep=docker.sleep)
            begun = restarts.start(chosen, forced, "10.8.0.2").as_dict()
            await restarts._task
            return json.dumps({**begun, "started_at": "<now>"})

        forced, heard, level = draw.random() < 0.3, Written(), logger.level
        logger.addHandler(heard)
        logger.setLevel(logging.INFO)
        begun = asyncio.run(live(forced))
        logger.removeHandler(heard)
        logger.setLevel(level)
        yield {"chosen": chosen, "forced": forced, "scene": json.dumps(scene), "begun": begun, "events": events, "told": told, "lines": lines,
               "restarted": docker.restarted, "seconds": docker.now}


def a_step(draw) -> dict:
    step = {"container": draw.choice(("trader1", "admin1", "ta_engine1", None)),
            "state": draw.choice(("ready", "ready", "ready", "not_ready", "failed", "rolled_back", "held", "skipped", "waiting", "?", None)),
            "detail": draw.choice((None, "", "answering (200)", "did not stay up; back on wata-base:0.59.1", "Held back: 1 position open"))}
    if draw.random() < 0.5:
        step |= {"before": "wata-base:0.59.1", "after": draw.choice(("wata-base:0.61.0", "host:5000/wata-base:0.61.0", "0.61.0", "", None)),
                 "runtime_before": draw.choice(("python", "go", "ruby", None)), "runtime_after": draw.choice(("python", "go", "", None))}
    if draw.random() < 0.45:
        step |= {"after": draw.choice(("wata-base:0.61.0", "wata-base:0.61.0", "", None)), "backtests_before": draw.choice(("python", "python", "go", "both", "", None)),
                 "backtests_after": draw.choice(("python", "go", "both", "both", "ruby", "", None))}
    if draw.random() < 0.1:
        del step[draw.choice(list(step))]
    return step


def an_apply(draw, now: float, done: bool) -> dict:
    record = {"id": draw.choice(("a1", "a2", "a3", "a4", "", None)), "kind": draw.choice(("apply", "apply", "rollback", "full", "runtime", "runtime", "prune", None)),
              "version": draw.choice(("0.61.0", "0.61.0", None)), "by": draw.choice(("playbook", "the System page, 10.8.0.2", "", None)), "done": done,
              "steps": [a_step(draw) for _ in range(draw.choice((0, 1, 1, 1, 2, 3)))],
              "error": draw.choice((None, None, None, "", "cut short", "the dump failed"))}
    if done:
        record["finished_at"] = ago(now, draw.choice((0, 60, 3599, 3600, 3601, 86400)))
    if draw.random() < 0.1:
        del record[draw.choice([key for key in record if key != "finished_at"])]
    return record


def a_cleanup(draw, now: float) -> dict:
    size = (0, 1, 49_999, 50_000, 150_000, 933_200_000, 1_527_000_000, 12_345_678_901, 902.6e6, True, None, "902.6MB")
    record = {"id": draw.choice(("c1", "c2", "c3", "", None)), "by": draw.choice(("the Disk page, 10.8.0.2", "watadeploy", "", None)), "finished_at": ago(now, draw.choice((0, 3600, 3601))),
              "removed": draw.choice(([], None, ["0.52.1"], ["0.52.1", "0.58.0"])), "build_cache_bytes": draw.choice(size), "images_bytes": draw.choice(size),
              "errors": draw.choice(([], None, ["the build cache: Docker did not answer"], ["a", "b"])), "error": draw.choice((None, None, "", "An apply is under way"))}
    if draw.random() < 0.15:
        del record[draw.choice([key for key in record if key != "finished_at"])]
    return record


def ago(now: float, seconds: float) -> str:
    return datetime.fromtimestamp(now - seconds, timezone.utc).isoformat(timespec="seconds")


@answers(RELEASES, "messages", count=160)
def messages(draw, count):
    """What is said of an apply, a rollback, a full restart, a change of language or a cleanup that ended."""
    from src.admin.release import cleanup_said, outcome_said

    for _ in range(count):
        now = START.timestamp()
        apply, cleanup = an_apply(draw, now, True), a_cleanup(draw, now)
        yield {"apply": json.dumps(apply), "said": outcome_said(apply), "cleanup": json.dumps(cleanup), "cleaned": cleanup_said(cleanup)}


def a_status(draw, now: float) -> dict:
    status = {"at": ago(now, draw.choice((0, 5, 3599, 3600, 3601, 90000))), "newest": draw.choice(("0.61.0", "0.61.0", "0.61.0", "0.61.0", None, "")), "containers": []}
    for name in draw.sample(list(CONTAINERS), draw.randint(0, 5)):
        status["containers"].append({"container": name, "role": CONTAINERS[name], "kind": draw.choice(("unchanged", "change", "change", "optional", "infrastructure", "absent", None)),
                                     "version": draw.choice(("0.61.0", "0.59.1", None, "")), "held": draw.choice((None, "the market is open by WATA's hours"))})
    status["applying"] = draw.choice((None, None, an_apply(draw, now, False), an_apply(draw, now, draw.random() < 0.5), {}))
    status["last"] = draw.choice((None, an_apply(draw, now, True), an_apply(draw, now, True), an_apply(draw, now, False) | {"finished_at": ago(now, 0)}))
    status["cleanup"] = draw.choice((None, a_cleanup(draw, now)))
    status["requests"] = [{"id": "%032x" % draw.randint(1, 4), "action": draw.choice(("cleanup", "cleanup", "apply", None)), "state": draw.choice(("accepted", "done", "refused", None)), "at": ago(now, 30)}
                          for _ in range(draw.randint(0, 3))]
    status["config"] = draw.choice((None, {}, {"images": None}, {"at": "x", "images": [
        {"image": draw.choice(("wata-base:0.59.1", "wata-base:0.61.0")), "containers": draw.choice(([], None, ["trader1"], ["trader1", "admin1"])), "accepted": draw.choice((False, False, True, None)),
         "detail": draw.choice((None, "", "ValueError: Missing required configuration sections: x"))} for _ in range(draw.randint(0, 3))]}))
    for key in list(status):
        if draw.random() < 0.06:
            del status[key]
    if draw.random() < 0.05:  # what nobody writes there
        status[draw.choice(("applying", "last", "cleanup"))] = draw.choice(([], "x", 5))
    return status


def requests(draw, now: float) -> dict[str, str]:
    """The files left in the folder of the requests."""
    left = {}
    for number in draw.sample(range(1, 5), draw.choice((0, 0, 1, 1, 2))):
        request = {"id": "%032x" % number, "action": "cleanup", "asked_by": "x", "asked_at": ago(now, draw.choice((0, 60, 599, 600, 601, 5000)))}
        if draw.random() < 0.3:
            draw.choice((lambda: request.pop("action"), lambda: request.pop("asked_at"), lambda: request.update(asked_at=None), lambda: request.update(action="apply")))()
        left["%032x" % number + draw.choice((".json", ".json", ".json", ".json", ".json.part", ""))] = draw.choice((json.dumps(request),) * 6 + ("", "{", "[]", "null"))
    if len([name for name in left if name.endswith(".json")]) > 1:  # of two, which comes first is the disk's
        left.popitem()
    return left


@answers(RELEASES, "releases", count=72)
def releases(draw, count):
    """What the console makes of a status: what waits, in short, what is under way, what may be asked, and what is news."""
    from src.admin.release import Release

    hours = {"trade": {"rules": [{"rule_type": "market_hours", "rule_config": {"trading_start_hour": 2, "trading_end_hour": 16, "timezone": "America/New_York"}}]}}
    for _ in range(count):
        # Around the close of the day in New York, on a Friday, a Saturday and a Monday.
        now = datetime(2026, 10, draw.choice((26, 30, 30, 31)), 20, tzinfo=timezone.utc).timestamp() + draw.choice((-1, 0, 0.5, 600, 3600, -3600, -90000))
        status, left = a_status(draw, now), requests(draw, now)
        # Never one that is no object: Python then says nothing of the deploy either, and the Go does.
        config = draw.choice((json.dumps(hours),) * 8 + ("{}", "{", "{}", "{", "{}"))
        announced = draw.choice((None, None, {}, {"applies": draw.sample(("a1", "a2", "a3"), draw.randint(0, 3)), "config": draw.sample(("wata-base:0.59.1|None", "wata-base:0.61.0|"), draw.randint(0, 2)),
                                                  "cleanups": draw.sample(("c1", "c2"), draw.randint(0, 2)), "reminded_on": draw.choice((None, "2026-10-30", "2026-10-26"))},
                                 {"applies": [f"x{number}" for number in range(draw.choice((49, 50, 51)))]}, []))
        with tempfile.TemporaryDirectory(prefix="wata-reference-") as folder:
            paths = [os.path.join(folder, name) for name in ("status.json", "requests", "announced.json")]
            os.mkdir(paths[1])
            for name, text in left.items():
                with open(os.path.join(paths[1], name), "w", encoding="utf-8") as out:
                    out.write(text)
            for path, value in ((paths[0], status), (paths[2], announced)):
                if value is not None:
                    with open(path, "w", encoding="utf-8") as out:
                        json.dump(value, out)
            release = Release(*paths, clock=lambda: now)
            containers, force = [draw.choice((*CONTAINERS, "nobody1")) for _ in range(draw.randint(0, 3))], draw.random() < 0.5
            asked = {}
            if draw.random() < 0.5:
                asked = raised(release.ask, containers, force, "x" * draw.choice((3, 80, 81)))
            else:
                containers = None
                asked = raised(release.ask_cleanup, "é" * draw.choice((3, 80, 81)))
            if "want" in asked:  # written as it is said, under a name of its own
                name = asked["want"].pop("id")
                with open(os.path.join(paths[1], f"{name}.json"), encoding="utf-8") as request:
                    asked["written"] = request.read().replace(name, "<id>")
                os.remove(os.path.join(paths[1], f"{name}.json"))
            made = {"summary": raised(release.summary), "applying": raised(release.applying, status), "waiting": raised(lambda: list(release.waiting(status))),
                    "cleanup": raised(release.cleanup_waiting, status)}
            try:
                read = json.loads(config)
            except ValueError:
                read = {}
            news = raised(release.news, release.status(), read, now)
            after = None
            if os.path.exists(paths[2]):
                with open(paths[2], encoding="utf-8") as text:
                    after = text.read()
        yield {"now": now, "status": json.dumps(status), "requests": left, "config": config, "announced": None if announced is None else json.dumps(announced),
               "containers": containers, "force": force, "asked": json.dumps(asked), "made": json.dumps(made), "news": json.dumps(news), "after": after}
