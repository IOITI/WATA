"""
The AI agent's tools (src/admin/agent/tools.py): what the model is given, word for word, and what a session makes of each
call. The MCP endpoint is a scripted stand-in: what it answers is made up, and so is everything else here.

Two of these answers are read by the Go code itself, which embeds them: the endpoint's list of tools
(internal/admin/toolbox) and the agent's own definitions (internal/admin/agent/tools). The list the model is given hashes,
with the prompt, into each conversation: a byte that differs would lose its earlier thinking.
"""

import asyncio
import hashlib
import json
from unittest import mock

from conformance.reference import answers

TOOLS = "internal/admin/agent/tools"


def dumps(value) -> str:
    return json.dumps(value, ensure_ascii=False)


@answers("internal/admin/toolbox", "listed", count=1, image=True)
def listed(rng, count):
    """What the MCP endpoint lists: each tool as a client is given it."""
    async def ask():
        from mcp import Client

        from src.admin.mcp_server.server import build_server

        research = mock.MagicMock()
        research.version = "0.0"
        async with Client(build_server(research)) as client:
            return [tool.model_dump(mode="json", by_alias=True, exclude_none=True)
                    for tool in (await client.list_tools()).tools]

    yield {"json": dumps(asyncio.run(ask()))}


@answers(TOOLS, "pieces", count=1)
def pieces(rng, count):
    """The agent's own definitions, and what it takes of the endpoint's and changes."""
    from src.admin.agent import tools as t

    yield {"json": dumps({
        "agent_tools": list(t.AGENT_TOOLS), "memory_reads": list(t.MEMORY_READS), "dropped": t.DROPPED_ARGUMENTS,
        "descriptions": t.DESCRIPTIONS, "own": list(t.OWN_DEFINITIONS), "action": t.ACTION_DEFINITION,
        "chart": t.CHART_DEFINITION, "verdict": t.VERDICT_DEFINITION, "describe": t.DESCRIBE_DEFINITION,
        "memory": list(t.MEMORY_DEFINITIONS), "ops": [t.OPS_DEFINITIONS[name] for name in t.OPS_TOOLS],
        "luxalgo": list(t.LUXALGO_DEFINITIONS),
    })}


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
