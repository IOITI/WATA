"""
What ``internal/admin/queue`` and ``internal/admin/brief`` must answer: made-up lives of the research queue, played on
WATA's own with a made-up clock and ids, and briefs of made-up journals.
"""

import tempfile
from datetime import date

from conformance.reference import answers
from conformance.reference.agentmemory import files_of, outcome

QUEUE = "internal/admin/queue"
BRIEF = "internal/admin/brief"
TODAY = date(2026, 12, 10)
FAMILIES = ("vwap", "kernel", "breakout", "é family")


def a_field(draw, name):
    if name == "criteria":
        return draw.choice((None, [], [{"figure": "total_percent", "bound": "at_least", "value": draw.choice((0, 2.5, -1.0))}],
                            [{"figure": "no_such", "bound": "at_least", "value": 1}], [{"figure": "trades", "bound": "over", "value": 1}],
                            "x", [{"figure": "trades", "bound": "at_least", "value": True}],
                            [{"figure": "trades", "bound": "at_least", "value": 30}] * draw.choice((2, 7))))
    if name == "motivated_by":
        return draw.choice((None, [], ["2026-12-09", "2026-12-01", "2026-12-09"], ["2026-12-10"], ["2026-12-11"], ["soon"],
                            "2026-12-01", [f"2026-11-{day:02d}" for day in range(1, draw.choice((21, 22)))]))
    long = {"title": 120, "hypothesis": 2000, "family": 80, "rationale": 2000}[name]
    if draw.random() < 0.85:
        return {"title": draw.choice(("Tighter stop", "Later entry", "Skip Mondays", "é Ω")),
                "hypothesis": "Entries after 10:00 do better.", "family": draw.choice(FAMILIES),
                "rationale": draw.choice((None, "", " from the autopsy "))}[name]
    return draw.choice((None, "", "  ", 0, 7, "x" * long, "x" * (long + 1), "  " + "y" * long))


def fields_of(draw, some):
    names = ("title", "hypothesis", "family", "rationale", "criteria", "motivated_by")
    return {name: a_field(draw, name) for name in names if not some or draw.random() < 0.25}


def a_step(draw, queue, ids, clock):
    loaded = queue.load()
    items = loaded["items"]
    of = lambda state: [item["id"] for item in items if item["state"] == state]
    any_id = lambda: draw.choice([item["id"] for item in items] * 4 + ["q00000000", "nothing", "q123"])
    revision = loaded["revision"] if draw.random() < 0.8 else draw.choice(("", "0" * 16))
    step = draw.choice(("add",) * 9 + ("edit",) * 5 + ("remove", "next", "take", "take_next", "take_next", "started", "put_back",
                                        "settle", "settle", "taken", "stale", "load"))
    asked = {"step": step}
    conversation = lambda: draw.choice(("c1", "c2", "c3", "c4", "c5", "c6", "c7", "c8", "c9"))
    if step == "add":
        by = draw.choice(("operator", "operator", "agent", "agent", "claude"))
        from_ = None if by == "operator" else conversation()
        asked.update(fields=fields_of(draw, False), by="operator" if by == "operator" else f"{by}:{from_}", conversation=from_,
                     revision=draw.choice((None, revision)), source=draw.choice((None, "", "autopsy:r1", "s" * 90)))
    elif step == "edit":
        asked.update(id=any_id(), revision=revision, fields=draw.choice((None, {}, fields_of(draw, True), fields_of(draw, True))),
                     state=draw.choice((None, None, "waiting", "dropped", "dropped", "done")),
                     move=draw.choice((None, None, None, 0, 1, 2, 50, -1)))
    elif step == "remove":
        asked.update(id=any_id(), revision=revision)
    elif step == "next":
        asked["tired"] = sorted(draw.sample(FAMILIES, draw.randint(0, 2)))
    elif step == "take_next":
        asked["tired"] = sorted(draw.sample(FAMILIES, draw.randint(0, 2)))
    elif step == "load":
        asked["tired"] = sorted(draw.sample(FAMILIES, draw.randint(0, 3)))
    elif step == "take":
        asked.update(id=any_id(), conversation=draw.choice((None, conversation())))
    elif step in ("started", "put_back"):
        asked.update(id=draw.choice(of("taken") * 3 + [any_id()]), conversation=conversation())
    elif step == "settle":
        held = [item["conversation"] for item in items if item["state"] == "taken" and item["conversation"]]
        asked.update(conversation=draw.choice(held * 3 + [conversation()]), done=draw.random() < 0.7,
                     experiment=draw.choice((None, "e1")), conclusion=draw.choice((None, "", "nothing held", "z" * 2100)))
    clock[0] += draw.choice((0, 1, 61, 599, 601, 3600, 86400))
    return asked


def play(queue, asked):
    step = asked["step"]
    if step == "add":
        return queue.add(asked["fields"], asked["by"], today=TODAY, conversation=asked["conversation"], revision=asked["revision"],
                         source=asked["source"])
    if step == "edit":
        return queue.edit(asked["id"], asked["revision"], fields=asked["fields"], state=asked["state"], move=asked["move"], today=TODAY)
    if step == "remove":
        return queue.remove(asked["id"], asked["revision"])
    if step == "next":
        return queue.next(set(asked["tired"]))
    if step == "take":
        return queue.take(asked["id"], asked["conversation"])
    if step == "take_next":
        return queue.take_next(set(asked["tired"]))
    if step == "started":
        return queue.started(asked["id"], asked["conversation"])
    if step == "put_back":
        return queue.put_back(asked["id"])
    if step == "settle":
        return queue.settle(asked["conversation"], done=asked["done"], experiment=asked["experiment"], conclusion=asked["conclusion"])
    if step == "taken":
        return queue.taken()
    if step == "stale":
        return queue.stale_starts()
    return queue.load(set(asked["tired"]))


@answers(QUEUE, "lives", count=4)
def lives(draw, count):  # noqa: D103
    from src.admin import research_queue as module

    for life in range(count):
        with tempfile.TemporaryDirectory() as folder:
            clock = [1_796_000_000 + draw.randint(0, 10**6)]
            queue = module.ResearchQueue(folder, clock=lambda: clock[0])
            ids = [0]

            def token_hex(size):
                ids[0] += 1
                return f"{ids[0]:08x}"

            kept, module.secrets.token_hex = module.secrets.token_hex, token_hex
            # A small cap of settled ones, so that the oldest are seen to go.
            keep, module.KEPT_SETTLED = module.KEPT_SETTLED, 3 if life % 2 else 100
            try:
                steps = []
                for _ in range(60):
                    asked = a_step(draw, queue, ids, clock)
                    at = clock[0]
                    steps.append({"at": at, "asked": asked, **outcome(lambda: play(queue, asked)),
                                  "files": files_of(folder, (module.FILE,), False)})
                yield {"kept": module.KEPT_SETTLED, "steps": steps, "files": files_of(folder, (module.FILE,), True)}
            finally:
                module.secrets.token_hex = kept
                module.KEPT_SETTLED = keep


@answers(QUEUE, "caps", count=1)
def caps(draw, count):
    """What the agent and Claude may keep waiting, in all and from one conversation; the operator is not held to it."""
    from src.admin.research_queue import AGENT_WAITING, ResearchQueue

    with tempfile.TemporaryDirectory() as folder:
        queue = ResearchQueue(folder, clock=lambda: 1_796_000_000)

        def add(by, conversation, title):
            return outcome(lambda: queue.add({"title": title, "hypothesis": "h", "family": "f"}, by, today=TODAY,
                                             conversation=conversation)["item"]["title"])

        said = [add("agent:c", "c", f"one {number}") for number in range(5)]
        said += [add(f"agent:{number}", str(number), f"two {number}") for number in range(AGENT_WAITING)]
        said += [add("claude:x", None, "three"), add("operator", None, "four")]
        yield {"said": said}


@answers(QUEUE, "tired", count=30)
def tired(draw, count):
    from src.admin.research_queue import tired_families

    for _ in range(count):
        record = draw.choice((None, {}, {"families": [a_group(draw, name) for name in draw.sample(FAMILIES, draw.randint(0, 4))]}))
        yield {"record": record, "want": sorted(tired_families(record))}


def a_word(draw):
    return draw.choice(("vwap", "kernel", "Tighter stop", "é Ω 漢", "say \u201cthis\u201d  and\n\nthat", "w" * 130, "", "a" * 700, "z" * 119))


def a_group(draw, family):
    group = {"family": family}
    for key in ("trials", "kept", "experiments", "kept_against_bar"):
        if draw.random() < 0.85:
            group[key] = draw.choice((0, 1, 7, 99, 100, 250))
    if draw.random() < 0.8:
        group["forward"] = {key: draw.choice((0, 0, 1, 3)) for key in ("held", "watch", "broken", "too_early") if draw.random() < 0.85}
    return group


@answers(BRIEF, "briefs", count=30)
def briefs(draw, count):
    from src.admin.research_brief import brief

    for _ in range(count):
        big = draw.random() < 0.4
        families = draw.sample((*FAMILIES, "a", "b", "c"), draw.randint(0, 6))
        family = draw.choice((None, "", "new one", *families, *families))
        experiments, checks = [], {}
        for number in range(14 if big else draw.choice((0, 1, 3, 9))):
            identity = f"e{number}"
            experiments.append({"id": identity, "title": "t" * 119 if big else a_word(draw),
                                "family": family if big and family else draw.choice(families or ["x"]),
                                "verdict": draw.choice((None, "kept", "rejected", "")),
                                "review": draw.choice((None, {"tone": None}, {"tone": "negative"}))})
            if draw.random() < 0.6:
                checks[identity] = {"verdict": draw.choice((None, "as_expected", "too_early", "broken")),
                                    "state": draw.choice(("active", "ended"))}
                if draw.random() < 0.7:
                    checks[identity]["trades"] = draw.randint(0, 40)
        queue = [{"state": draw.choice(("waiting", "waiting", "taken", "done")), "title": "q" * 119 if big else a_word(draw),
                  "family": "f" * 80 if big else a_word(draw), "by": draw.choice(("operator", "agent:c1"))}
                 for _ in range(draw.choice((0, 2, 8)))]
        board = [{"title": a_word(draw), "days": draw.choice((0, 3, 12)), "verdict": draw.choice(("ahead", "behind", "even", "too_few", "other")),
                  **({"better_days": draw.randint(0, 9), "worse_days": draw.randint(0, 9)} if draw.random() < 0.8 else {})}
                 for _ in range(draw.choice((0, 1, 7)))]
        last = draw.choice((None, {}, {"conclusion": a_word(draw), "next_steps": None},
                            {"conclusion": None, "next_steps": "n" * 500}, {"conclusion": "c" * 700, "next_steps": "try again"}))
        lockbox = draw.choice((None, {"from": "2026-12-01", "to": None}, {"from": "2026-11-02", "to": "2026-11-06"}))
        if draw.random() < 0.15:
            # Past what a brief holds: the cuts.
            family = families[0] if families else None
            checks = {entry["id"]: {"verdict": "broken", "state": "active", "trades": 3} for entry in experiments}
            last = {"conclusion": "c" * 700, "next_steps": "n" * 500}
            queue = [{"state": "waiting", "title": "q" * 119, "family": "f" * 119, "by": "operator"}] * 6
            board = [{"title": "b" * 119, "days": 9, "verdict": "ahead"}] * 6
        said = {"experiments": experiments, "checks": checks, "record": {"families": [a_group(draw, name) for name in families]},
                "queue": queue, "family": family, "last_task": last, "lockbox": lockbox, "board": board}
        yield {**said, "want": brief(**said)}
