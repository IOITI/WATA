"""
What ``internal/admin/routines`` must answer: when made-up routines come back (across clock changes), what a routine
may be made of, and made-up lives of the routines, played on WATA's own with a made-up clock, agent, queue, journal and
teller.
"""

import asyncio
import json
import logging
import os
import tempfile
from datetime import datetime, timezone
from types import SimpleNamespace

from conformance.reference import answers
from conformance.reference.agentmemory import Heard, files_of, outcome

ROUTINES = "internal/admin/routines"
ZONES = ("Europe/Paris", "America/New_York", "Asia/Tokyo", "Australia/Lord_Howe", "UTC")
# Weekends around the clocks changing, and the turns of months.
EDGES = tuple(int(datetime(*at, tzinfo=timezone.utc).timestamp()) for at in (
    (2026, 3, 8, 7), (2026, 3, 29, 1), (2026, 10, 25, 1), (2026, 11, 1, 6), (2026, 12, 31, 22), (2027, 3, 14, 7),
    (2027, 3, 28, 1), (2027, 10, 31, 1), (2026, 4, 4, 15), (2026, 10, 3, 15)))


def a_config(draw, zone=None):
    start = draw.choice((0, 2, 8, 9, 15))
    hours = {"trading_start_hour": start, "trading_end_hour": draw.choice((start + 1, 17, 22, 23, "22", 2.0 + start))}
    if draw.random() < 0.3:
        hours["timezone"] = draw.choice(ZONES)
    elif draw.random() < 0.1:
        hours["timezone"] = ""
    general = {"timezone": zone or draw.choice(ZONES)} if draw.random() < 0.85 else {}
    return {"trade": {"config": {"general": general}, "rules": [{"rule_type": "other"}, {"rule_type": "market_hours", "rule_config": hours}]}}


def a_now(draw):
    if draw.random() < 0.6:
        return draw.choice(EDGES) + draw.randint(-3 * 86400, 3 * 86400) // draw.choice((1, 60, 3600)) * draw.choice((1, 1))
    return 1_790_000_000 + draw.randint(0, 3 * 10**7)


def a_schedule(draw):
    if draw.random() < 0.3:
        return {"every": "trading_day"}
    return {"every": "week", "weekday": draw.randint(0, 6),
            "time": draw.choice(("00:00", "01:30", "02:00", "02:30", "03:00", "09:05", "10:00", "23:59"))}


@answers(ROUTINES, "turns", count=250)
def turns(draw, count):
    from src.admin.agent_routines import due_moment, next_turn
    from src.admin.agent.store import stamp

    for _ in range(count):
        config, schedule, now = a_config(draw), a_schedule(draw), a_now(draw)
        if draw.random() < 0.5 and schedule["every"] == "week":
            # At the turn itself, and a second either side.
            moment = due_moment(schedule, config, now)
            now = int(moment) + draw.choice((-1, 0, 1, 7 * 86400 - 1, 7 * 86400))
        moment = due_moment(schedule, config, now)
        yield {"config": config, "schedule": schedule, "now": now, "due": None if moment is None else stamp(moment),
               "next": next_turn(schedule, config, now)}


def a_value(draw, good, bad):
    return draw.choice(good) if draw.random() < 0.8 else draw.choice(bad)


def a_fields(draw):
    budget = {"usd": a_value(draw, (0.5, 1, 1.005, 2.675, 20.0, 19.999), (0.49, 20.01, "2", None, True)),
              "backtests": a_value(draw, (0, 4, 40), (-1, 41, 1.5, "4", True)),
              "hours": a_value(draw, (0.5, 3, 12.0), (0.4, 12.5, "1", None, False))}
    return {
        "name": a_value(draw, ("Nightly", "  Spaced   out\n name ", "é" * 80), ("", "   ", "n" * 81, None, 7)),
        "goal": a_value(draw, ("Find something.", "  trimmed \n"), ("", " \n ", "g" * 8001, "g" * 8000, None)),
        "schedule": a_value(draw, (a_schedule(draw),), (None, "week", {}, {"every": "month"}, {"every": "week"},
                            {"every": "week", "weekday": 7, "time": "10:00"}, {"every": "week", "weekday": True, "time": "10:00"},
                            {"every": "week", "weekday": 1, "time": "24:00"}, {"every": "week", "weekday": 1, "time": "9:00"},
                            {"every": "week", "weekday": 1, "time": 900}, {"every": "trading_day", "time": "1"})),
        "budget": a_value(draw, (budget,), (None, [], "x")),
        "model": draw.choice((None, "", "claude-sonnet-5-5")), "effort": draw.choice((None, "", "high")),
        "kind": a_value(draw, (None, "", "autopilot"), ("scout",)),
        **({"telegram": draw.choice((True, False, None, 0))} if draw.random() < 0.6 else {}),
        **({"enabled": draw.choice((True, False, None, 1))} if draw.random() < 0.6 else {}),
    }


def settings(draw):
    return SimpleNamespace(max_task_usd=draw.choice((20.0, 1.0, 1.5)), max_task_backtests=draw.choice((40, 0, 3)),
                           max_task_hours=draw.choice((12.0, 1.0, 0.5, 2.25)), max_routines=draw.choice((1, 3, 20)))


def bounds(said):
    return {"usd": said.max_task_usd, "backtests": said.max_task_backtests, "hours": said.max_task_hours}


@answers(ROUTINES, "fields", count=120)
def fields(draw, count):
    from src.admin.agent_routines import checked_fields

    for _ in range(count):
        given, said = a_fields(draw), settings(draw)
        if draw.random() < 0.6:
            said = SimpleNamespace(max_task_usd=20.0, max_task_backtests=40, max_task_hours=12.0)
        yield {"given": given, "settings": bounds(said), **outcome(lambda: checked_fields(given, said))}


@answers(ROUTINES, "templates", count=1)
def templates(draw, count):
    from src.admin.agent_routines import templates_for

    said = []
    for usd, backtests, hours in ((20.0, 40, 12.0), (1.0, 3, 1.0), (1.5, 4, 3.0), (2.0, 0, 1.5)):
        for luxalgo in (True, False):
            kept = SimpleNamespace(max_task_usd=usd, max_task_backtests=backtests, max_task_hours=hours)
            said.append({"settings": bounds(kept), "luxalgo": luxalgo,
                         "want": json.dumps(templates_for(kept, luxalgo=luxalgo), ensure_ascii=False)})
    yield {"said": said}


class Agent:
    """A made-up agent: it keeps the tasks asked, and refuses when told to."""

    ready = True

    def __init__(self):
        self.conversations, self.asked, self.refusing, self.made = {}, [], None, 0

    def conversation(self, identity):
        from src.admin.agent.service import UnknownConversation

        if identity not in self.conversations:
            raise UnknownConversation(identity)
        return self.conversations[identity]

    async def create_task(self, goal, subject, by, budget, model, effort, hypothesis=None):
        from src.admin.errors import NotPossible

        assert subject is None
        self.asked.append({"goal": goal, "by": by, "budget": dict(budget), "model": model, "effort": effort,
                           "hypothesis": hypothesis and hypothesis["id"]})
        if self.refusing == "paused":
            raise NotPossible("The AI agent is paused")
        if self.refusing == "broken":
            raise OSError("The disk is full")
        self.made += 1
        identity = f"c{self.made}"
        self.conversations[identity] = {"status": "running", "task": {"state": "working"}}
        return {"id": identity}


def an_ending(draw, conversation):
    """How a task ended."""
    hypothesis = {"title": draw.choice(("Later entry", "Tighter stop", "Skip Mondays")), "hypothesis": "h",
                  "family": draw.choice(("vwap", "kernel")), "rationale": None, "criteria": [], "motivated_by": []}
    conclusion = draw.choice((None, {}, {"conclusion": "Nothing held."},
                              {"conclusion": "Kept.", "next_hypotheses": [hypothesis, {"title": ""}]},
                              {"by": "claude:laptop", "conclusion": "Seen.", "next_hypotheses": [hypothesis]},
                              {"by": "agent:x", "conclusion": "", "next_hypotheses": [hypothesis] * 4}))
    return {"state": draw.choice(("done", "done", "ended")), "conclusion": conclusion,
            "ended_because": draw.choice((None, "Its hours are spent."))}


@answers(ROUTINES, "lives", count=8)
def lives(draw, count):
    from src.admin import agent_routines as module, research_queue
    from src.admin.errors import NotPossible

    for life in range(count):
        with tempfile.TemporaryDirectory() as folder, Heard(module.__name__) as heard:
            zone = draw.choice(ZONES)
            config = a_config(draw, zone)
            path = os.path.join(folder, "config.json")
            clock = [draw.choice(EDGES) - 5 * 86400]
            agent, told, experiments = Agent(), [], []
            queue = research_queue.ResearchQueue(folder, clock=lambda: clock[0])
            store = module.RoutineStore(folder, clock=lambda: clock[0])
            teller = SimpleNamespace(add=lambda conversation, kind, label=None: told.append([conversation, kind, label]))
            journal = SimpleNamespace(experiments=lambda: experiments)
            tired = []
            routines = module.Routines(agent=agent, store=store, config_path=path, teller=teller, clock=lambda: clock[0],
                                       queue=queue if life % 4 != 3 else None, journal=journal if life % 3 else None,
                                       tired=(lambda: set(tired)) if life % 2 else None)
            ids = {"r": 0, "q": 0}

            def hexes(kind):
                def token_hex(size):
                    ids[kind] += 1
                    return f"{ids[kind]:08x}"
                return SimpleNamespace(token_hex=token_hex)

            kept = module.secrets, research_queue.secrets
            module.secrets, research_queue.secrets = hexes("r"), hexes("q")
            keep, module.KEPT_RUNS = module.KEPT_RUNS, 3
            with open(path, "w") as out:
                json.dump(config, out)
            said = SimpleNamespace(max_task_usd=20.0, max_task_backtests=40, max_task_hours=12.0)
            try:
                steps = []
                for _ in range(45):
                    clock[0] += draw.choice((0, 300, 300, 3600, 3600, 20000, 86400, 86400, 3 * 86400))
                    listed = store.load()
                    known = [routine["id"] for routine in listed["routines"]]
                    any_routine = draw.choice(known * 5 + ["r00000000", "x"])
                    revision = listed["revision"] if draw.random() < 0.85 else "0" * 16
                    step = draw.choice(("save",) * 4 + ("remove",) + ("catch_up",) * 9 + ("run_now",) * 3 + ("end",) * 4
                                       + ("file", "file", "take", "forget", "refuse", "ended"))
                    asked = {"step": step}
                    if step == "save":
                        while True:
                            try:
                                checked = module.checked_fields(a_fields(draw), said)
                                break
                            except Exception:
                                continue
                        checked["enabled"] = draw.random() < 0.9
                        asked.update(fields=checked, revision=revision, id=draw.choice((None, None, any_routine)),
                                     most=draw.choice((2, 5)))
                        do = lambda: store.save(checked, revision, "10.0.0.1", asked["id"], asked["most"])
                    elif step == "remove":
                        asked.update(id=any_routine, revision=revision)
                        do = lambda: store.remove(any_routine, revision)
                    elif step == "catch_up":
                        do = lambda: asyncio.run(routines.catch_up())
                    elif step == "run_now":
                        asked["id"] = any_routine
                        do = lambda: asyncio.run(routines.run_now(any_routine))
                    elif step == "end":
                        working = [key for key, value in agent.conversations.items() if value["task"]["state"] == "working"]
                        if not working:
                            continue
                        identity = draw.choice(working)
                        task = an_ending(draw, identity)
                        status = draw.choice(("done", "done", "running", "failed"))
                        agent.conversations[identity] = {"status": status, "task": task}
                        tell = draw.random() < 0.5
                        if draw.random() < 0.6:
                            experiments.append({"id": f"e{len(experiments)}", draw.choice(("made_via", "task", "other")):
                                                draw.choice((f"agent:{identity}", identity))})
                        asked.update(conversation=identity, said=agent.conversations[identity], tell=tell,
                                     experiments=list(experiments))
                        do = (lambda: routines.task_ended(identity, task)) if tell else (lambda: None)
                    elif step == "ended":
                        working = list(agent.conversations)
                        if not working:
                            continue
                        identity = draw.choice(working)
                        task = agent.conversations[identity]["task"]
                        if task["state"] == "working":
                            continue
                        asked.update(conversation=identity, said=task)
                        do = lambda: routines.task_ended(identity, task)
                    elif step == "file":
                        item = {"title": draw.choice(("One", "Two", "Three", "Four")), "hypothesis": "h", "family": draw.choice(("vwap", "kernel")),
                                "rationale": draw.choice((None, "seen")), "criteria": draw.choice(([], [{"figure": "trades", "bound": "at_least", "value": 30}, {"figure": "total_percent", "bound": "at_most", "value": 2.5}])),
                                "motivated_by": draw.choice(([], ["2026-03-02", "2026-03-03"]))}
                        by = draw.choice(("operator", "agent:z"))
                        asked.update(item=item, by=by)
                        day = datetime.fromtimestamp(clock[0], timezone.utc).date()
                        do = lambda: queue.add(item, by, today=day)
                    elif step == "take":
                        do = lambda: queue.take_next()
                    elif step == "forget":
                        if not agent.conversations:
                            continue
                        identity = draw.choice(list(agent.conversations))
                        del agent.conversations[identity]
                        asked["conversation"] = identity
                        do = lambda: None
                    else:
                        agent.refusing = draw.choice((None, None, "paused", "broken"))
                        tired[:] = draw.sample(("vwap", "kernel"), draw.randint(0, 2))
                        asked.update(refusing=agent.refusing, tired=list(tired))
                        do = lambda: None
                    agent.asked.clear()
                    told.clear()
                    steps.append({"at": clock[0], "asked": asked, **outcome(do), "tasks": list(agent.asked), "told": list(told),
                                  "warned": heard.taken(), "files": files_of(folder, (module.FILE, research_queue.FILE), False)})
                yield {"config": config, "queue": routines._queue is not None, "journal": life % 3 != 0, "tired": life % 2 == 1,
                       "steps": steps, "files": files_of(folder, (module.FILE, research_queue.FILE), True)}
            finally:
                module.secrets, research_queue.secrets = kept
                module.KEPT_RUNS = keep
