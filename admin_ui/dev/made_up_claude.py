"""
The Claude API of the development console (console.py with FAKE_AI=1): the answers that fake_ai.py makes up, streamed
over HTTP as Anthropic streams them. It asks nothing of anyone.
"""

import asyncio
import contextlib
import json
import os
import threading
import time

import uvicorn

import fake_ai
from conformance.fakes.anthropic import MODEL
from src.admin.agent.settings import AgentSettings
from src.admin.agent.store import ConversationStore
from src.admin.agent_memory import memory_of
from src.admin.agent_routines import RoutineStore
from src.backtest.settings import BacktestSettings

KEY = fake_ai.KEY


class Runs:
    """The backtests as their folders say them, and the settings a run is made with: what the made-up answers look up."""

    def __init__(self, folder: str):
        self._folder = os.path.join(folder, "runs")

    def live_settings(self):
        return BacktestSettings()

    def list_runs(self, limit: int) -> list[dict]:
        found = []
        for run in sorted(os.listdir(self._folder) if os.path.isdir(self._folder) else (), reverse=True)[:limit]:
            with contextlib.suppress(FileNotFoundError):
                request, status = (json.load(open(os.path.join(self._folder, run, f"{name}.json"), encoding="utf-8")) for name in ("request", "status"))
                found.append({**request, "id": run, "status": status})
        return found

    def read(self, run: str) -> dict:
        """What a finished run found."""
        return {name: json.load(open(os.path.join(self._folder, run, f"{name}.json"), encoding="utf-8")) for name in ("request", "summary", "days", "trades")}


class Api:
    """The API as an ASGI application."""

    def __init__(self, claude: fake_ai.FakeClaude):
        self._claude = claude

    async def __call__(self, scope, receive, send) -> None:
        if scope["type"] != "http":
            return
        body, more = b"", True
        while more:
            part = await receive()
            body, more = body + part.get("body", b""), part.get("more_body", False)
        path, _, name = scope["path"].rpartition("/")
        if path == "/v1/models":
            told = await self._claude.model_info(name)
            answer = {**MODEL, "id": name, "display_name": told["label"], "capabilities": {
                **MODEL["capabilities"], "effort": {"supported": True, **{effort: {"supported": True} for effort in told["efforts"]}}}}
        elif name == "count_tokens":
            answer = await self._claude.count_tokens(json.loads(body))
        else:
            await self._stream(json.loads(body), send)
            return
        await send({"type": "http.response.start", "status": 200, "headers": [(b"content-type", b"application/json")]})
        await send({"type": "http.response.body", "body": json.dumps(answer).encode()})

    async def _stream(self, params: dict, send) -> None:
        async def say(event: str, **data) -> None:
            await send({"type": "http.response.body", "body": f"event: {event}\ndata: {json.dumps({'type': event, **data})}\n\n".encode(), "more_body": True})

        async def ends(index: int) -> None:
            await say("content_block_stop", index=index)

        said = asyncio.Queue()
        answering = asyncio.create_task(self._claude.stream(params, said.put_nowait))
        answering.add_done_callback(lambda _: said.put_nowait(None))
        await send({"type": "http.response.start", "status": 200, "headers": [(b"content-type", b"text/event-stream; charset=utf-8")]})
        await say("message_start", message={"id": "msg_made_up", "type": "message", "role": "assistant", "model": params["model"], "content": [], "stop_reason": None,
                                            "stop_sequence": None, "usage": {"input_tokens": 0, "output_tokens": 0}})
        begun = -1
        while (piece := await said.get()) is not None:
            if piece["kind"] == "block" and piece["type"] != "tool_use":
                if begun >= 0:
                    await ends(begun)
                begun = piece["index"]
                await say("content_block_start", index=begun, content_block={"type": piece["type"], piece["type"]: ""})
            elif piece["kind"] in ("thinking", "text"):
                await say("content_block_delta", index=begun, delta={"type": f"{piece['kind']}_delta", piece["kind"]: piece["text"]})
        message = answering.result()
        if begun >= 0:
            await ends(begun)
        for index, block in enumerate(message["content"][begun + 1:], begun + 1):  # the tools it calls
            await say("content_block_start", index=index, content_block={**block, "input": {}})
            await say("content_block_delta", index=index, delta={"type": "input_json_delta", "partial_json": json.dumps(block["input"])})
            await ends(index)
        await say("message_delta", delta={"stop_reason": message["stop_reason"], "stop_sequence": None}, usage=message["usage"])
        await say("message_stop")
        await send({"type": "http.response.body", "body": b""})


@contextlib.contextmanager
def api(scripts, agent_path: str, backtests_path: str):
    """The API's address, once the agent's memory and routines are seeded."""
    fake_ai.seed_memory(memory_of(agent_path))
    fake_ai.seed_routines(RoutineStore(agent_path), AgentSettings())
    claude = fake_ai.FakeClaude(scripts, Runs(backtests_path))
    claude.store = ConversationStore(agent_path)
    server = uvicorn.Server(uvicorn.Config(Api(claude), host="127.0.0.1", port=0, log_level="error", lifespan="off", interface="asgi3"))
    thread = threading.Thread(target=server.run, daemon=True)
    thread.start()
    while not server.started:
        time.sleep(0.02)
    try:
        yield "http://127.0.0.1:%d" % server.servers[0].sockets[0].getsockname()[1]
    finally:
        server.should_exit = True
        thread.join(5)
