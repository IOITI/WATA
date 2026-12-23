"""What the pages are told of what changed between two looks at WATA: ``internal/admin/events``."""

import asyncio
import json
from types import SimpleNamespace

from conformance.reference import answers

SERVICES = ("saxo", "web_server", "trader", "rabbitmq")


class _World:
    """WATA as the watcher sees it, moved a little between two looks."""

    def __init__(self, draw):
        self.draw, self.positions, self.closed, self.journal, self.paused, self.count = draw, {}, {}, [], False, 0
        self.statuses, self.login = dict.fromkeys(SERVICES, "ok"), {"where": "database", "has_token": True}

    def move(self) -> None:
        draw = self.draw
        if len(self.closed) > 4:
            self.closed = {}
        for position_id in list(self.positions):
            if draw.random() < 0.2:
                position = self.positions.pop(position_id)
                if draw.random() < 0.8:
                    self.closed[position_id] = {**position, "position_profit_loss": draw.choice((1.5, -2.0, None)), "position_total_performance_percent": 3.25, "position_close_reason": "Stop-loss"}
            elif draw.random() < 0.4:
                refusals = self.positions[position_id].get("sell_refusals") or {"count": 0}
                self.positions[position_id]["sell_refusals"] = {**refusals, "count": refusals["count"] + draw.choice((1, 3)), "outcome": "refused", "http_status": 400, "error_code": draw.choice(("NotOwned", None))}
        if draw.random() < 0.3:
            self.count += 1
            self.positions[f"p{self.count}"] = {"position_id": f"p{self.count}", "action": "long", "instrument_name": "a turbo", **draw.choice(({}, {"sell_refusals": None}, {"sell_refusals": {"count": 2}}))}
        for _ in range(draw.choice((0, 0, 0, 1, 2, 25))):
            self.count += 1
            self.journal.insert(0, {"signal_uuid": f"s{self.count}", "action": "short", "indice": "us100", "outcome": "executed", "other": 1})
        if draw.random() < 0.02:
            self.journal = []
        self.paused ^= draw.random() < 0.2
        for service in SERVICES:
            if draw.random() < 0.3:
                self.statuses[service] = draw.choice(("ok", "ok", "down", "warning"))
        if draw.random() < 0.3:
            self.login = draw.choice(({"where": "none"}, {"where": "database", "has_token": True}, {"where": "database", "has_token": False}, {"where": "database", "has_token": True, "refresh_token_expired": True}))

    def seen(self) -> dict:
        return {"positions": json.dumps(list(self.positions.values())), "closed": json.dumps(self.closed), "journal": " ".join(entry["signal_uuid"] for entry in self.journal[:20]), "paused": self.paused, "statuses": dict(self.statuses),
                "login": {"stored": self.login["where"] == "database", "token": bool(self.login.get("has_token")), "expired": bool(self.login.get("refresh_token_expired"))}}


@answers("internal/admin/events", "looks", count=7)
def looks(draw, count):
    """A world that moves, and what each look at it publishes. The moments are in milliseconds."""
    from src.admin import events

    for _ in range(count):
        world, clock, told, steps = _World(draw), [0.0], [], []
        failing = {"what": None}

        def reading(what, give):
            async def read(*args, **options):
                if failing["what"] == what:
                    raise RuntimeError("cannot be read")
                return give(*args, **options)
            return read

        async def collect_health(_):
            return {"services": [{"id": service, "name": service.title(), "status": status, "detail": f"is {status}"} for service, status in world.statuses.items()]}

        context = SimpleNamespace(
            queries=SimpleNamespace(
                open_positions=reading("positions", lambda: [dict(position) for position in world.positions.values()]),
                get_position=reading("closed", lambda position_id: {"position": world.closed[position_id]} if position_id in world.closed else None),
                signal_journal=reading("journal", lambda limit: world.journal[:limit]), entries_paused_since=reading("pause", lambda: 1 if world.paused else None)),
            saxo=SimpleNamespace(status=reading("login", lambda: world.login)))
        before, events.collect_health = events.collect_health, collect_health
        try:
            watcher = events.StateWatcher(context, SimpleNamespace(publish=lambda kind, **data: told.append(json.dumps({"type": kind, **data}))), clock=lambda: clock[0] / 1000)
            for _ in range(draw.choice((5, 15))):
                clock[0] += draw.choice((3000, 3000, 3000, 30_000))
                world.move()
                failing["what"] = draw.choice((None,) * 12 + ("positions", "closed", "journal", "pause", "login"))
                told.clear()
                asyncio.run(watcher.look())
                steps.append({"at": int(clock[0]), "failing": failing["what"] or "", **world.seen(), "told": sorted(told)})
        finally:
            events.collect_health = before
        yield {"steps": steps}
