"""
The AI agent's tools (src/admin/agent/tools.py): what the model is given, word for word, and what a session makes of each
call. The MCP endpoint is a scripted stand-in: what it answers is made up, and so is everything else here.
"""

import asyncio
import hashlib
import json
from unittest import mock

from conformance.reference import answers

TOOLS = "internal/admin/agent/tools"


def dumps(value) -> str:
    return json.dumps(value, ensure_ascii=False)


async def _nothing(*arguments):
    return {}


def _agent_tools(state: dict, research=None, **more):
    """An AgentTools with what the state gives it, its reads made of nothing."""
    from src.admin.agent import tools as t

    if research is None:
        research = mock.MagicMock()
        research.version = "0.0"
        if not state["details"]:
            research.details = None
    reads = {name: (_nothing if state.get(name) else None) for name in ("logs", "trading", "changes", "engine", "release")}
    ops = t.OpsReads(health=_nothing, **reads) if state["ops"] else None
    luxalgo = None
    if state["luxalgo"]:
        luxalgo = t.LuxAlgoReads(tools=_nothing, call=_nothing, source=_nothing, keep=_nothing, indicator=_nothing,
                                 known=_nothing if state["known"] else None)
    return t.AgentTools(research, None, ops=ops, luxalgo=luxalgo, memory=object() if state["memory"] else None,
                        verdicts=object() if state["verdicts"] else None, actions=state["actions"], **more)


FLAGS = ("memory", "verdicts", "details", "actions", "ops", "logs", "trading", "changes", "engine", "release", "luxalgo",
         "known")


@answers(TOOLS, "definitions", count=24, image=True)
def definitions(rng, count):
    """The list of each state the admin may be in: the digest of its bytes, its names, what reads and what a review may."""
    states = [{flag: True for flag in FLAGS}, {flag: False for flag in FLAGS}]
    states += [{flag: rng.random() < 0.5 for flag in FLAGS} for _ in range(max(0, count - 2))]
    for state in states:
        tools = _agent_tools(state)
        asyncio.run(tools.start())
        given = tools.definitions()
        names = [definition["name"] for definition in given]
        yield {"state": state, "names": names, "digest": hashlib.sha256(dumps(given).encode()).hexdigest(),
               "read": [name for name in names if tools.is_read(name)],
               "review": [name for name in names if tools.reviews_may(name)]}
