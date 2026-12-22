"""
The AI agent's memory (src/admin/agent_memory.py): what it, the operator and
Claude kept between conversations. ``memory_list`` and ``memory_read`` change
nothing of what the entries say (a read is noted on them: when, by whom);
``memory_write`` keeps Claude's own entries, through the store's own checks:
created, or changed from the revision read, never in an entry the operator
locked nor while the operator paused the memory's changes, and never
forgotten, locked or renamed here (the agent forgets with a tool of its own,
the operator from the admin's Memory page).
"""

from starlette.concurrency import run_in_threadpool

from src.admin.agent_memory import KINDS, REVIEWS, Author, UnknownEntry, listed
from src.admin.mcp_server.budget import Refused, research_tool
from src.admin.mcp_server.gate import current_caller
from src.admin.mcp_server.shape import compacted

# Entries read in one call, at most.
MAX_READ = 10
WRITE_DESCRIPTION = f"""Keep an entry in WATA's memory, which WATA's AI agent is shown at the start of each conversation
and the operator reads on AI agent › Memory: one thing each. name: 2 to 60 lowercase letters, digits and dashes. kind:
preference (only what the operator said, in this conversation, they want or refuse), lesson (how WATA, its data and
its tools behave), finding (what an experiment concluded: its id, its candidate run, the days it rests on, never a
hunch) or reference (where something worth going back to is). description: one line that says when it matters. body:
the text, 4,000 characters at most. revision 0 creates it; to change one, memory_read it first and give the revision
read (a stale one is refused). review, a finding's only: how it held when checked again on days after its conclusion,
{{status: {' | '.join(REVIEWS)}, new_days: how many such days}}, dated today; left out, the last review stays. Refused
for an entry the operator locked, while the operator paused the memory's changes, and for text that looks like a
secret (the memory goes to Anthropic with every conversation of the agent). Nothing is forgotten, locked or renamed
here: say what should go, the operator does it. Each change is kept in the memory's journal under your token's name."""


def _memory(research):
    if research.memory is None:
        raise Refused("The AI agent's memory is not kept on this server")
    return research.memory


def register(server, research) -> None:
    calls = research.calls

    @research_tool(server, calls, name="memory_list", title="The AI agent's memory", read_only=True)
    async def memory_list(kind: str = "") -> dict:
        """What WATA's AI agent, the operator and Claude kept between conversations: each entry's name, kind
        (preference: what the operator wants or refuses; lesson: how WATA, its data and its tools behave; finding:
        what a study concluded and what it rests on; reference: where something worth going back to is), its line,
        who wrote it (Claude with the name of its token), whether the operator locked it, and a finding's last review
        (how it held on later days, and when). Read the entries that bear on the work with memory_read before relying
        on them. The agent and the operator change it in WATA (AI agent › Memory); memory_write keeps Claude's."""
        if kind and kind not in KINDS:
            raise Refused(f"A kind is one of {', '.join(KINDS)}")
        memory = _memory(research)
        entries = await run_in_threadpool(memory.entries, kind or None)
        paused = await run_in_threadpool(memory.pause)
        # Since when, never by whom: the record keeps the operator's address, which leaves the server here.
        return compacted({"entries": [listed(entry) for entry in entries], "count": len(entries),
                          "paused": {"since": paused.get("since")} if isinstance(paused, dict) else paused})

    @research_tool(server, calls, name="memory_read", title="Entries of the AI agent's memory", read_only=True)
    async def memory_read(names: list[str]) -> dict:
        """Entries of the memory whole (names as memory_list gives them, ten at most): its text, who wrote and
        changed it and when, from which conversation or token, its revision (which memory_write needs to change it),
        whether the operator locked it, a finding's last review."""
        if not isinstance(names, list) or not 1 <= len(names) <= MAX_READ:
            raise Refused(f"Read 1 to {MAX_READ} entries at once")
        memory = _memory(research)
        wanted = list(dict.fromkeys(name for name in names if isinstance(name, str)))
        found = {entry["name"]: entry for entry in await run_in_threadpool(memory.entries)}
        read = [found[name] for name in wanted if name in found]
        caller = current_caller()
        if read:
            await run_in_threadpool(memory.mark_read, [entry["name"] for entry in read],
                                    caller.name if caller else "claude")
        return compacted({
            "entries": [{key: entry.get(key) for key in (
                "name", "kind", "description", "body", "locked", "revision", "created_at", "created_by", "created_in",
                "created_via", "updated_at", "updated_by", "updated_in", "updated_via", "review",
            )} for entry in read],
            "unknown": [name for name in wanted if name not in found],
        })

    @research_tool(server, calls, name="memory_write", title="Keep an entry in WATA's memory", read_only=False,
                   description=WRITE_DESCRIPTION)
    async def memory_write(name: str, kind: str, description: str, body: str, revision: int = 0,
                           review: dict | None = None) -> dict:
        if isinstance(revision, bool) or not isinstance(revision, int) or revision < 0:
            raise Refused("revision is 0 for a new entry, else the revision memory_read gave")
        memory = _memory(research)
        caller = current_caller()
        author = Author.claude(caller.name if caller else None)
        try:
            entry, action = await run_in_threadpool(lambda: memory.save(
                author, name, kind=kind, description=description, body=body, revision=revision or None,
                create=revision == 0, **({} if review is None else {"review": review})))
        except UnknownEntry as e:
            raise Refused(str(e)) from None
        if action is None:
            return compacted({"unchanged": entry["name"], "revision": entry["revision"]})
        return compacted({action: entry["name"], "revision": entry["revision"], "review": entry.get("review"),
                          "next": "Say in your answer what you kept, and under which name."})
