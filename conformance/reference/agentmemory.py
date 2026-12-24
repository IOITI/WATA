"""
What ``internal/admin/memory`` must answer: made-up lives of the AI agent's memory, played on WATA's own store with a
made-up clock. Each step says what it gave or why it was refused, what the store warned, and its files as they then are.
"""

import hashlib
import json
import logging
import os
import tempfile

from conformance.reference import answers

MEMORY = "internal/admin/memory"
FILES = ("entries.json", "journal.jsonl", "pause.json")
NAMES = ("a-note", "b-note", "c-note", "stop-hours", "z9")
BAD_NAMES = ("A-note", "x", "-ab", "a_b", "../etc", "a" * 61)


class Heard(logging.Handler):
    """The warnings of one logger, for the length of a life."""

    def __init__(self, name):
        super().__init__(logging.INFO)
        self.lines, self._logger = [], logging.getLogger(name)

    def __enter__(self):
        self._before = self._logger.level, self._logger.propagate
        self._logger.addHandler(self)
        self._logger.setLevel(logging.INFO)
        self._logger.propagate = False
        return self

    def __exit__(self, *_):
        self._logger.removeHandler(self)
        self._logger.setLevel(self._before[0])
        self._logger.propagate = self._before[1]

    def emit(self, record):
        self.lines.append([record.levelname, record.getMessage()])

    def taken(self):
        lines, self.lines = self.lines, []
        return lines


def outcome(call):
    try:
        return {"gave": json.dumps(call(), ensure_ascii=False)}
    except Exception as e:  # its type and words are the answer
        return {"refused": [type(e).__name__, str(e)]}


def files_of(root, names, whole):
    found = {}
    for name in names:
        try:
            with open(os.path.join(root, name), "rb") as file:
                content = file.read()
        except OSError:
            continue
        found[name] = content.decode() if whole else hashlib.sha256(content).hexdigest()[:16]
    return found


def a_text(draw, long):
    return draw.choice((
        "", "   ", "Stops hold at 7 %.", "  spaced out \t", "é Ω 漢 \U0001f600", "two\nlines", "sep\u2028arated", "nel\x85here",
        "x" * long, "é" * (long + 1), "y" * (long - 1) + "  ", "key sk-ant-REDACTED", "password=hunter2hunter2",
        "Bearer abcdefghijklmnop123456", "trail\n\n", "\u3000ideographic\u3000", 'quo"ted \\ back',
    ) if draw.random() < 0.3 else ("Stops hold at 7 %.", "Never trade on Fridays", "é Ω 漢", "A second finding"))


def a_review(draw):
    return draw.choice((
        None, {"status": draw.choice(("holds", "weakening", "doubtful", "too_few_days", "sure")), "new_days": draw.choice((0, 1, 7, 10000, 10001, -1, 1.0, True))},
        {"status": "holds", "new_days": 3, "at": "1999-01-01"}, {"status": "doubtful", "new_days": 0, "why": "x", "also": 1},
        "holds", {"new_days": 1}, {"status": "too_few_days"},
    ))


def an_author(draw):
    who = draw.choice(("operator", "operator", "agent", "agent", "claude"))
    if who == "operator":
        return [who, draw.choice(("10.1.2.3", "", "192.168.0.9"))]
    if who == "agent":
        return [who, draw.choice(("20261201-090000-aaaaaa", "20261201-090000-bbbbbb")), draw.choice((None, 0, 3))]
    return [who, draw.choice(("laptop", None, "", "é" * 90))]


def a_step(draw, store, clock):
    """A step and what it is asked: mostly what the memory holds, so that changes meet the revisions they read."""
    kept = {entry["name"]: entry for entry in store.entries()}
    name = draw.choice(list(kept) * 3 + list(NAMES) + [draw.choice(BAD_NAMES)])
    revision = (kept[name]["revision"] if name in kept else None)
    if draw.random() < 0.2:
        revision = draw.choice((None, 1, 2, 99, "1", True, 1.0))
    step = draw.choice(("save",) * 8 + ("forget", "forget", "restore", "restore", "lock", "pause", "read", "prune",
                                        "history", "since", "entry", "entries", "export", "cut"))
    asked = {"step": step, "name": name, "author": an_author(draw)}
    if step == "save":
        change = {
            "kind": draw.choice(("lesson", "finding", "finding", "preference", "reference") + (("other", 3) if draw.random() < 0.2 else ())),
            "description": a_text(draw, 200), "body": a_text(draw, 4000 if draw.random() < 0.4 else 60), "revision": revision,
            "locked": draw.choice((None, None, True, False)), "create": draw.random() < 0.15,
            "new_name": draw.choice((None,) * 6 + NAMES + (BAD_NAMES[0],)),
        }
        if draw.random() < 0.3:
            change["review"] = a_review(draw)
        if name in kept and draw.random() < 0.35:
            # Saved as it is, or renamed onto another: what the drawn words seldom meet.
            entry = kept[name]
            change.update(kind=entry["kind"], description=entry["description"], body=entry["body"], revision=entry["revision"],
                          locked=draw.choice((None, entry["locked"])), create=False, new_name=draw.choice((None, None, draw.choice(list(kept)))))
            change.pop("review", None)
            if entry["kind"] == "finding" and draw.random() < 0.5:
                change["review"] = draw.choice((
                    {"status": "holds", "new_days": 0}, {"status": "doubtful", "new_days": 0, "why": 1, "also": 2},
                    {"status": "holds", "new_days": 4}, entry.get("review")))
        asked["change"] = change
    elif step == "forget":
        asked.update(revision=revision, why=draw.choice((None, "", "  ", " wrong since ", "w" * 600)))
    elif step == "restore":
        gone = [line["seq"] for line in store.history() if line["action"] == "forgotten" and line["name"] not in kept]
        asked["seq"] = draw.choice(gone) if gone and draw.random() < 0.6 else draw.randint(0, store.seq() + 1)
    elif step == "lock":
        asked["locked"] = draw.random() < 0.5
    elif step == "pause":
        asked["paused"] = draw.random() < 0.55
    elif step == "read":
        asked.update(names=[draw.choice(NAMES) for _ in range(draw.randint(0, 3))], reader=draw.choice(("laptop", "agent:x", "é" * 90)))
    elif step == "prune":
        asked["days"] = draw.choice((0, 1, 30, 365))
    elif step == "history":
        asked["name"] = draw.choice((None, name))
    elif step == "since":
        asked.update(seq=draw.randint(-1, store.seq()), conversation=draw.choice((None, "20261201-090000-aaaaaa")))
    elif step == "entries":
        asked["kind"] = draw.choice((None, "lesson", "finding"))
    elif step == "cut":
        asked["cut"] = draw.choice(('{"seq": 99, "act', "\n", "nothing", '{"seq":1000,"at":"2020-01-01T00:00:00Z","action":"x","name":"a-note"}\n'))
    clock[0] += draw.choice((0, 1, 61, 3600, 86400, 40 * 86400))
    return asked


def author_of(said):
    from src.admin.agent_memory import Author

    if said[0] == "operator":
        return Author.operator(said[1] or None)
    if said[0] == "agent":
        return Author.agent(said[1], said[2])
    return Author.claude(said[1])


def play(store, asked):
    step, name = asked["step"], asked["name"]
    author = author_of(asked["author"])
    if step == "save":
        change = dict(asked["change"])
        kind, description, body = change.pop("kind"), change.pop("description"), change.pop("body")
        return store.save(author, name, kind=kind, description=description, body=body, **change)
    if step == "forget":
        return store.forget(author, name, revision=asked["revision"], why=asked["why"])
    if step == "restore":
        return store.restore(author, asked["seq"])
    if step == "lock":
        return store.set_lock(author, name, asked["locked"])
    if step == "pause":
        return store.set_pause(author, asked["paused"])
    if step == "read":
        return store.mark_read(asked["names"], asked["reader"])
    if step == "prune":
        return store.prune(asked["days"])
    if step == "history":
        return store.history(name)
    if step == "since":
        return store.changes_since(asked["seq"], asked["conversation"])
    if step == "entry":
        return store.entry(name)
    if step == "entries":
        return store.entries(asked["kind"])
    if step == "export":
        from src.admin.agent_memory import listed

        exported = store.export()
        return [exported, [listed(entry) for entry in exported["entries"]]]
    with open(os.path.join(store.root, "journal.jsonl"), "a", encoding="utf-8") as file:
        file.write(asked["cut"])
    return None


@answers(MEMORY, "lives", count=6)
def lives(draw, count):
    from src.admin.agent_memory import MemoryStore

    for life in range(count):
        with tempfile.TemporaryDirectory() as folder, Heard("src.admin.agent_memory") as heard:
            root = os.path.join(folder, "memory")
            clock = [1_796_000_000 + draw.randint(0, 10**6)]
            store = MemoryStore(root, clock=lambda: clock[0])
            steps = []
            for _ in range(40):
                asked = a_step(draw, store, clock)
                if asked["step"] == "cut" and not os.path.isdir(root):
                    continue
                at = clock[0]
                heard.taken()  # what reading the store to draw the step warned
                said = outcome(lambda: play(store, asked))
                steps.append({"at": at, "asked": asked, **said, "warned": heard.taken(), "files": files_of(root, FILES, False)})
            yield {"steps": steps, "files": files_of(root, FILES, True)}


@answers(MEMORY, "full", count=1)
def full(draw, count):
    """The memory full: no entry more, but changes and a forgotten one that cannot come back."""
    from src.admin.agent_memory import MAX_ENTRIES, Author, MemoryStore

    with tempfile.TemporaryDirectory() as folder:
        store = MemoryStore(folder, clock=lambda: 1_796_000_000)
        me = Author.operator("10.0.0.1")
        for number in range(MAX_ENTRIES):
            store.save(me, f"note-{number}", kind="lesson", description="d", body="b")
        said = [outcome(lambda: store.save(me, "one-more", kind="lesson", description="d", body="b"))]
        store.forget(me, "note-3", revision=1)
        seq = store.seq()
        store.save(me, "one-more", kind="lesson", description="d", body="b")
        said.append(outcome(lambda: store.restore(me, seq)))
        yield {"refused": [answer["refused"] for answer in said]}
