"""
A stand-in for the agent of a server that is one of several (watacluster): the console asks it by a socket, in the folder
that ``WATA_CLUSTER_SOCKETS`` names. It tells one story of a cluster, and does to it what it is asked.
"""

import contextlib
import os
import tempfile
from datetime import datetime, timedelta, timezone

from conformance.fakes.scripted import Answer, Asked, Scripted

KEYS = {name: f"{digit}" * 60 + "beef" for name, digit in (("srv1", 1), ("srv2", 2), ("vote", 3), ("srv3", 4))}
CONTAINERS = ("admin1", "position_monitor1", "postgres", "price_recorder1", "rabbitmq", "scheduler1", "ta_engine1", "telegram1", "trader1", "traefik",
              "watchlist_manager1", "web_server1")
STORIES = ("ready", "behind", "no-vote", "no-leader", "alone", "coming", "three")


def _iso(at: datetime) -> str:
    return at.astimezone(timezone.utc).isoformat().replace("+00:00", "Z")


class Agent:
    """``said(server)`` is the state as a server sees it. ``asked`` are the orders taken, in order."""

    def __init__(self, story: str = "ready", server: str = "srv1", release: str = "1.3.0"):
        assert story in STORIES, story
        self.server, self.release, self.story = server, release, story
        self.asked: list[tuple[str, dict]] = []
        self.refuses: str | None = None
        self.leader, self.hold, self.coming = "srv1", False, story == "coming"
        self.members = [] if story == "alone" else ["srv1", "srv2"] + (["vote"] if story == "three" else [])
        self.beginning = None
        self.copied: dict[str, str] = {}  # the sets of files copied at once
        now = datetime.now(timezone.utc)
        self.history = [
            {"at": _iso(now - timedelta(days=12)), "term": 1, "to": "srv1", "how": "created"},
            {"at": _iso(now - timedelta(days=5, hours=3)), "term": 2, "from": "srv1", "to": "srv2", "how": "took"},
            {"at": _iso(now - timedelta(days=4, hours=9)), "term": 3, "from": "srv2", "to": "srv1", "how": "given"},
        ]

    # ── what it says ──

    def _vote(self, now: datetime) -> dict:
        by = {"by": "servers", "voters": 3} if self.story == "three" else {"by": "bucket"}
        if self.story == "no-vote":
            return {**by, "at": _iso(now - timedelta(minutes=4)), "milliseconds": 5000, "error": "The bucket does not answer: timeout."}
        return {**by, "at": _iso(now - timedelta(seconds=1)), "milliseconds": 48 if by["by"] == "bucket" else 11}

    def _machine(self, name: str) -> dict:
        waits = name != self.leader
        return {"disk_free_percent": 74 if waits else 71, "memory_free_percent": 48 if waits else 39,
                "containers": [{"name": one, "state": "running", "release": "16-alpine" if one == "postgres" else self.release,
                                "since": f"Up {'5 days' if waits else '4 days'}"} for one in CONTAINERS]}

    def said(self) -> dict:
        now = datetime.now(timezone.utc)
        if not self.members:
            return {"alone": True, "at": _iso(now), "server": "", "release": self.release, "leads": False, "online": False, "vote": {"by": "", "milliseconds": 0},
                    "members": None, "database": {"primary": False}, "saxo": False, "beginning": self.beginning}
        behind, silent = self.story == "behind", self.story == "no-leader"
        files = {"settings": {"at": _iso(now - timedelta(seconds=2))}, "history": {"at": _iso(now - timedelta(seconds=40))}}
        files = {name: {"at": self.copied.get(name, one["at"])} for name, one in files.items()}
        ready = "" if behind or silent else next((one for one in self.members if one not in (self.leader, "vote")), "")
        refusal = "This server's copy is not known to hold every confirmed write." if behind or silent else ""
        reached = {}
        for name in self.members:
            if name == self.server:
                continue
            if silent and name == self.leader:
                reached[name] = {"at": _iso(now - timedelta(minutes=6)), "milliseconds": 5000, "release": self.release, "saxo": True, "ahead_milliseconds": 3,
                                 "error": "dial tcp 192.0.2.1:7443: connect: no route to host"}
                continue
            own = {"at": _iso(now), "leads": name == self.leader, "online": True, "saxo": True, "vote": self._vote(now),
                   "machine": None if name == "vote" else self._machine(name)}
            if name != self.leader and name != "vote":
                own |= {"files": files, "refusal": refusal, "doing": "copying the leader's database" if behind else ""}
            reached[name] = {"at": _iso(now - timedelta(seconds=2)), "milliseconds": 9, "release": self.release, "saxo": True, "ahead_milliseconds": 3, "own": own}
        leads = self.server == self.leader
        return {
            "at": _iso(now), "server": self.server, "release": self.release, "leads": leads, "online": True, "leader": self.leader, "term": self.history[-1]["term"],
            "ready": ready, "hold": self.hold, "refusal": "This server is the leader." if leads else refusal, "vote": self._vote(now),
            "members": [{"name": one, "address": f"192.0.2.{i + 1}:7443", "key": KEYS[one], **({"vote_only": True} if one == "vote" else {})}
                        for i, one in enumerate(self.members)],
            "reached": reached, "history": self.history, "saxo": True, "machine": self._machine(self.server), "beginning": self.beginning,
            "database": {"primary": leads, "behind": {ready: 0} if ready else {"srv2": 1_340_000_000} if behind else {}}, "files": None if leads else files,
            "coming": {"name": "srv3", "address": "192.0.2.3:7443", "key": KEYS["srv3"], "seen_from": "192.0.2.3", "at": _iso(now)} if self.coming else None,
        }

    # ── what it does ──

    def does(self, order: str, body: dict) -> dict:
        self.asked.append((order, body))
        if self.refuses:
            raise ValueError(self.refuses)
        now = _iso(datetime.now(timezone.utc))
        match order:
            case "/invite":
                return {"code": "wata-eyJhIjoiMTkyLjAuMi4xOjc0NDMiLCJrIjoiMTEx"}
            case "/hold":
                self.hold = body["on"]
            case "/copy":
                self.copied[body["name"]] = now
                return {"at": now}
            case "/turn-away":
                self.coming = False
            case "/let-in":
                assert body["key"] == KEYS["srv3"]
                self.coming, self.members = False, [*self.members, "srv3"]
            case "/remove":
                self.members.remove(body["name"])
            case "/give" | "/lead":
                before, self.leader = self.leader, body.get("name") or self.server
                self.history = [*self.history, {"at": now, "term": self.history[-1]["term"] + 1, "from": before, "to": self.leader, "how": "given" if order == "/give" else "forced"}]
            case "/create":
                self.members, self.leader, self.server = [body["name"]], body["name"], body["name"]
                KEYS.setdefault(body["name"], "5" * 64)
                self.history = [{"at": now, "term": 1, "to": body["name"], "how": "created"}]
                self.beginning = {"lines": ["WATA's containers are made again, so that they ask who leads…"], "done": False, "at": now}
            case "/start":
                self.beginning = {"lines": ["This server leads."], "done": True, "at": now}
        return {}

    @contextlib.contextmanager
    def __call__(self):
        """The environment of a console that reaches it."""
        with tempfile.TemporaryDirectory(prefix="wk-") as folder:  # a socket's path is a hundred characters long at most
            for one in ("agent", "own"):
                os.mkdir(os.path.join(folder, one))
            with Scripted(self.answered, socket_path=os.path.join(folder, "agent", "agent.sock")):
                yield {"WATA_CLUSTER_SOCKETS": folder}

    def answered(self, request: Asked) -> Answer:
        try:
            return Answer(200, self.said() if request.path == "/state" else self.does(request.path, request.json))
        except ValueError as error:
            return Answer(409, {"error": str(error)})
