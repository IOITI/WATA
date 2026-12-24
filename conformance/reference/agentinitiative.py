"""
What ``internal/admin/initiative`` must answer: made-up lives of what starts the AI agent by itself (the daily debrief,
the morning briefing, an alert's triage, the go-live dossiers and the skeptic's reviews), played on WATA's own with a
made-up clock, agent, queries, rules, journal and teller.
"""

import asyncio
import hashlib
import json
import os
import tempfile
from datetime import datetime, timezone
from types import SimpleNamespace

from conformance.reference import answers
from conformance.reference.agentmemory import Heard, files_of, outcome
from conformance.reference.agentroutines import EDGES, ZONES, a_config

INITIATIVE = "internal/admin/initiative"
FILES = ("debriefs.json", "briefings.json", "triage.json", "dossiers.json", "skeptic.json")
# The days the US market is closed or closes early, and days it does not: a moment of each morning.
HOLIDAYS = tuple(int(datetime(*at, tzinfo=timezone.utc).timestamp()) for at in (
    (2026, 11, 26, 8), (2026, 11, 27, 8), (2026, 12, 25, 8), (2027, 1, 1, 8), (2027, 1, 18, 8), (2027, 4, 2, 8)))


def hashed(text):
    return hashlib.sha256(text.encode()).hexdigest()[:16]


class Agent:
    """A made-up agent: it keeps what is asked, and refuses when told to."""

    ready = True

    def __init__(self, settings):
        self.settings, self.conversations, self.asked, self.refusing, self.made = settings, {}, [], None, 0

    def conversation(self, identity):
        from src.admin.agent.service import UnknownConversation

        if identity not in self.conversations:
            raise UnknownConversation(identity)
        return self.conversations[identity]

    async def create(self, subject, prompt, by, model=None, effort=None, job=None, debrief=None):
        from src.admin.errors import InvalidRequest, NotPossible, UnknownRun

        self.asked.append({"subject": subject, "prompt": prompt, "by": by, "model": model, "effort": effort,
                           "job": job, "debrief": debrief})
        if self.refusing == "paused":
            raise NotPossible("The AI agent is paused")
        if self.refusing == "invalid":
            raise InvalidRequest("Nothing is there: it's gone")
        if self.refusing == "gone" and subject["kind"] == "run":
            raise UnknownRun(subject["id"])
        self.made += 1
        identity = f"c{self.made}"
        self.conversations[identity] = {"status": "queued"}
        return {"id": identity}


class Queries:
    def __init__(self):
        self.said = [0, 0, 0]

    async def _answer(self, which):
        if self.said[which] is None:
            raise OSError("the database is away")
        return [{}] * self.said[which]

    async def journal_between(self, first, last):
        return await self._answer(0)

    async def closed_positions(self, first, last):
        return await self._answer(1)

    async def order_attempts(self, first, last):
        return await self._answer(2)


def settings(draw):
    on = lambda: draw.random() < 0.92  # noqa: E731
    return {
        "debrief_enabled": on(), "debrief_model": "claude-sonnet-5-5", "debrief_effort": "medium", "debrief_max_usd": 0.5,
        "debrief_telegram": on(),
        "briefing_enabled": on(), "briefing_model": "claude-haiku-5-5", "briefing_effort": "low",
        "briefing_max_usd": draw.choice((0.3, 1.0)), "briefing_minutes_before": draw.choice((5, 30, 240)),
        "briefing_telegram": on(),
        "triage_enabled": on(), "triage_model": "claude-sonnet-5-5", "triage_effort": "medium", "triage_max_usd": 0.5,
        "triage_max_per_day": draw.choice((1, 2, 6)), "triage_telegram": on(),
        "dossier_when_ready": on(), "max_request_usd": 5.0, "max_backtests": 8,
        "skeptic_review": on(), "skeptic_model": "claude-sonnet-5-5", "skeptic_effort": "medium", "skeptic_max_usd": 0.5,
    }


def a_rule(draw, number):
    changed = draw.choice((None, "", "2026-03-02T10:00:00Z", "2026-03-09T10:00:00Z"))
    return {"id": f"r{number % 3}", "name": draw.choice(("Kernel", "É " * 3)), "mode": draw.choice(("shadow",) * 5 + ("live", "off")),
            "made_by": draw.choice((None, None, "claude", "operator")),
            **({"run_changed_at": changed} if draw.random() < 0.5 else {}),
            **({"mode_changed_at": draw.choice((None, "2026-02-02T10:00:00Z"))} if draw.random() < 0.7 else {}),
            "unmet": draw.choice(([], [], [], ["a week in shadow"]))}


def an_event(draw):
    kind = draw.choice(("order_refused", "service_status", "service_status", "service_status", "saxo_authorisation_required",
                        "entries_paused", "other"))
    event = {"type": kind}
    if kind == "order_refused":
        if draw.random() < 0.3:
            event["purpose"] = draw.choice(("close", "open", None))
        event["position_id"] = draw.choice((None, "", 7001, "7002", 7003, 7004))
        if draw.random() < 0.6:
            event["instrument_name"] = draw.choice(("", "Turbo Long US100", None))
        for key, values in (("count", (1, 3)), ("total", (4, None)), ("outcome", ("refused", None)), ("http_status", (400, 429)),
                            ("error_code", ("X",)), ("error_message", ("No", None)), ("last_at", ("2026-03-02T10:00:00Z",))):
            if draw.random() < 0.7:
                event[key] = draw.choice(values)
    elif kind == "service_status":
        event["id"] = draw.choice(("trader", "trader", "web_server", "postgres", "ta_engine", "capital_feed", "edge_watch", "admin", None))
        event["status"] = draw.choice(("down", "down", "down", "warning", "ok"))
        if draw.random() < 0.7:
            event["name"] = draw.choice(("Trader", "", None))
        event["previous"] = draw.choice(("ok", None))
        event["detail"] = draw.choice(("silent for 2 min", None))
    return event


@answers(INITIATIVE, "lives", count=4)
def lives(draw, count):
    yield from played(draw, count, weekday=False)


@answers(INITIATIVE, "days", count=2)
def days(draw, count):
    """Lives in the trading hours of one week, with much to do at once: what waits, what is left out, the day's counts."""
    yield from played(draw, count, weekday=True)


def played(draw, count, weekday):
    from src.admin import agent_briefing, agent_debrief, agent_dossier, agent_skeptic, agent_triage
    from src.research import experiments as journals

    for life in range(count):
        with tempfile.TemporaryDirectory() as folder, Heard("src.admin") as heard:
            config = a_config(draw, draw.choice(ZONES))
            if draw.random() < 0.5:
                closed = [datetime.fromtimestamp(draw.choice(EDGES + HOLIDAYS), timezone.utc).strftime("%d/%m/%Y") for _ in range(4)]
                config["trade"]["rules"].append({"rule_type": "market_closed_dates", "rule_config": {"market_closed_dates": closed}})
            if weekday:
                config["trade"]["config"]["general"] = {"timezone": "UTC"}
                config["trade"]["rules"][1]["rule_config"] = {"trading_start_hour": 1, "trading_end_hour": draw.choice((12, 23))}
            path = os.path.join(folder, "config.json")
            with open(path, "w") as out:
                json.dump(config, out)
            clock = [draw.choice(EDGES + HOLIDAYS) - 2 * 86400]
            given = settings(draw)
            if weekday:
                # A Monday's morning, the market open, for the triage; a Saturday's, closed, for what waits for that.
                closed_market = life % 2 == 1
                clock[0] = int(datetime(2026, 3, 7 if closed_market else 2, 0 if closed_market else 10, tzinfo=timezone.utc).timestamp())
                given.update({key: True for key, value in given.items() if value is False}, triage_max_per_day=draw.choice((2, 6)))
            agent, told, queries = Agent(SimpleNamespace(**given)), [], Queries()
            teller = SimpleNamespace(add=lambda conversation, kind, **more: told.append([conversation, kind, more.get("label", ""), more.get("text", ""), more.get("request")]))
            journal = journals.server_journal(os.path.join(folder, "backtests"))
            journal._clock = lambda: clock[0]
            rules, busy, live, paused = [], [False], [False], [True]

            async def states():
                return {}

            async def edges():
                return None

            async def paused_by_guard():
                return paused[0]

            clocked = lambda: clock[0]  # noqa: E731
            debrief = agent_debrief.DailyDebrief(agent=agent, queries=queries, config_path=path, path=os.path.join(folder, "debriefs.json"), clock=clocked, teller=teller)
            briefing = agent_briefing.MorningBriefing(agent=agent, config_path=path, path=os.path.join(folder, "briefings.json"), teller=teller, clock=clocked)
            dossiers = agent_dossier.RuleDossiers(agent=agent, config_path=path, path=os.path.join(folder, "dossiers.json"), rules=lambda: rules, states=states, edges=edges, timezone_name="UTC", teller=teller, clock=clocked)
            triage = agent_triage.AlertTriage(agent=agent, events=None, config_path=path, path=os.path.join(folder, "triage.json"), teller=teller, paused_by_guard=paused_by_guard, busy=lambda: busy[0], live_rules=lambda: live[0], clock=clocked)

            class Verdicts:
                kept = {}

                def all(self):
                    return self.kept

            verdicts = Verdicts()
            verdicts.kept = {}
            skeptic = agent_skeptic.SkepticReviews(agent=agent, journal=journal, verdicts=verdicts, config_path=path, path=os.path.join(folder, "skeptic.json"), clock=clocked)

            kept = agent_dossier.unmet_readiness, agent_skeptic.skeptic_prompt, agent_triage.triage_prompt, journals.secrets
            agent_dossier.unmet_readiness = lambda rule, *given, **more: rule["unmet"]
            agent_skeptic.skeptic_prompt = lambda experiment: "skeptic " + hashed(json.dumps(experiment, ensure_ascii=False))
            agent_triage.triage_prompt = lambda what, facts, seen: "triage " + json.dumps([what, facts, seen], ensure_ascii=False)
            made = [0]

            def token_hex(size):
                made[0] += 1
                return f"{made[0]:06x}"

            journals.secrets = SimpleNamespace(token_hex=token_hex)
            names = {agent_debrief.DEBRIEF_PROMPT: "debrief", agent_briefing.BRIEFING_PROMPT: "briefing", agent_dossier.DOSSIER_PROMPT: "dossier"}
            focus = draw.choice((None, "debrief", "briefing", "triage", "dossier", "skeptic"))
            try:
                steps = []
                for index in range((90 if life % 2 else 60) if weekday else 60):
                    clock[0] += draw.choice((0, 30, 30, 60, 600, 900, 3601) if weekday else
                                            (0, 30, 60, 60, 600, 900, 1800, 3600, 3601, 3 * 3600, 8 * 3600, 86400))
                    kinds = ("debrief",) * 4 + ("briefing",) * 6 + ("triage",) * 10 + ("dossier",) * 3 + ("skeptic",) * 4
                    if weekday:
                        kinds += (("skeptic",) * 4 + ("journal", "dossier", "end", "world") * 3 + ("skeptic",) * 8 if closed_market else
                                  ("triage",) * 30)
                    elif focus:
                        kinds += (focus,) * 20
                    step = draw.choice(kinds + ("end",) * 5 + ("journal",) * 3 + ("refuse",) * 2 + ("world",) * 3)
                    if index == 0:
                        step = "world"
                    elif weekday and life % 2 and index <= 12:
                        step = "journal"  # several conclusions kept, to be reviewed on one day
                    asked = {"step": step}
                    do = lambda: None  # noqa: E731
                    if step == "debrief":
                        queries.said = [draw.choice((0, 0, 1, None)) for _ in range(3)]
                        asked["queries"] = list(queries.said)
                        do = lambda: asyncio.run(debrief.catch_up())
                    elif step == "briefing":
                        if draw.random() < 0.6:
                            zone, start, _ = agent_briefing.trading_hours(config)
                            local = datetime.fromtimestamp(clock[0], agent_briefing.ZoneInfo(zone)).replace(hour=start, minute=0, second=0)
                            clock[0] = max(clock[0], int(local.timestamp()) + draw.choice((-14401, -14400, -1800, -300, -1, 0, 3599, 3600)))
                        do = lambda: asyncio.run(briefing.catch_up())
                    elif step == "triage":
                        event = an_event(draw) if draw.random() < 0.85 else None
                        asked["event"] = event
                        do = lambda: asyncio.run(triage.look(event))
                    elif step == "dossier":
                        do = lambda: asyncio.run(dossiers.catch_up())
                    elif step == "skeptic":
                        do = lambda: asyncio.run(skeptic.catch_up())
                    elif step == "end":
                        if not agent.conversations:
                            continue
                        identity = draw.choice(list(agent.conversations)[-3:])
                        reviewing = [entry["conversation"] for entry in skeptic.asked().values() if entry.get("conversation") in agent.conversations]
                        if reviewing and draw.random() < 0.6:
                            identity = draw.choice(reviewing[-2:])
                        status = draw.choice((None, "done", "done", "failed", "running", "waiting"))
                        if status is None:
                            del agent.conversations[identity]
                        else:
                            agent.conversations[identity] = {"status": status}
                        asked.update(conversation=identity, status=status)
                        reviewed = [entry for entry in skeptic.asked().values() if entry.get("conversation") == identity]
                        if reviewed and draw.random() < 0.7:
                            verdict = {"conversation": draw.choice((identity, identity, "other")), "tone": draw.choice(("positive", "mixed", "negative", None)), "line": draw.choice(("  It   holds. ", "No.", "", None))}
                            verdicts.kept[f"run:{reviewed[0]['candidate']}"] = verdict
                        asked["verdicts"] = dict(verdicts.kept)
                    elif step == "journal":
                        known = journal.experiments()
                        open_ones = [found["id"] for found in known if not found.get("verdict")]
                        if open_ones and draw.random() < 0.6:
                            verdict = draw.choice(("kept", "kept", "kept", "rejected"))
                            journal.conclude(draw.choice(open_ones), verdict, "notes", candidate=f"run{draw.randint(1, 5)}")
                        elif len(known) < 12:
                            journal.new(draw.choice(("Later entry", "É" * 90)), "It helps.", f"family{len(known)}", made_by="claude")
                        asked["journal"] = True
                    elif step == "refuse":
                        agent.refusing = draw.choice((None, None, None, "paused", "invalid", "gone"))
                        asked["refusing"] = agent.refusing
                    else:
                        rules[:] = [a_rule(draw, number) for number in range(draw.randint(0 if index else 2, 3))]
                        busy[0], live[0], paused[0] = draw.random() < (0.05 if weekday else 0.15), draw.random() < 0.5, draw.random() < 0.7
                        agent.ready = weekday or draw.random() < 0.93
                        asked.update(rules=rules[:], busy=busy[0], live=live[0], paused=paused[0], ready=agent.ready)
                    agent.asked.clear()
                    told.clear()
                    said = outcome(do)
                    for one in agent.asked:
                        one["prompt"] = names.get(one["prompt"], one["prompt"])
                    record = {"at": clock[0], "asked": asked, **said, "conversations": list(agent.asked), "told": list(told),
                              "logged": heard.taken(), "files": files_of(folder, FILES, False)}
                    if step in ("journal", "skeptic"):
                        try:
                            with open(journal.journal_path, encoding="utf-8") as written:
                                content = written.read()
                        except OSError:
                            content = ""
                        record["journal"] = content if step == "journal" else hashed(content)
                    steps.append(record)
                yield {"config": config, "settings": given, "steps": steps, "files": files_of(folder, FILES, False)}
            finally:
                agent_dossier.unmet_readiness, agent_skeptic.skeptic_prompt, agent_triage.triage_prompt, journals.secrets = kept
