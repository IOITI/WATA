"""
A stand-in for the Claude API: it answers POST /v1/messages with what a test scripts, a stream as the API sends it,
counts tokens and describes a model, all made up. It asks nothing of anyone and checks no key.

A program is led to it by ``WATA_ANTHROPIC_API`` (``environment``) when it is built with the tag ``conformance``: as it is
shipped, it does not read it.
"""

import collections
import json

from conformance.fakes.scripted import Answer, Asked, Scripted

MODEL = {"type": "model", "id": "claude-sonnet-5-5", "display_name": "Claude Sonnet 5.5", "created_at": "2026-09-01T00:00:00Z",
         "max_input_tokens": 1_000_000, "max_tokens": 128_000,
         "capabilities": {"effort": {"supported": True, "low": {"supported": True}, "high": {"supported": True}},
                          "image_input": {"supported": True}, "pdf_input": {"supported": True}}}


class Anthropic(Scripted):
    """
    The API, from ``with Anthropic() as api`` on. ``says`` gives the answers of the messages to come, each
    ``{"status": 200, "body": <the stream's text>}`` (``after`` some seconds), as ``turn`` makes them; the last one is said
    again once the others are spent.
    """

    def __init__(self, port: int = 0):
        super().__init__(self._usual_answer, port)
        self._replies: collections.deque = collections.deque()
        self.count = 1000  # what a count of tokens answers
        self._drawn = 0

    @property
    def environment(self) -> dict[str, str]:
        return {"WATA_ANTHROPIC_API": self.address}

    def says(self, replies) -> None:
        self._replies = collections.deque(replies)

    def turn(self, *blocks, **more) -> dict:
        """An answer of the model's: texts, and calls of tools as (name, arguments)."""
        self._drawn += 1
        answer = {"id": f"msg_{self._drawn}", "type": "message", "role": "assistant", "model": MODEL["id"], "content": [],
                  "stop_reason": None, "stop_sequence": None, "usage": {"input_tokens": 100, "output_tokens": 1}}
        events = [{"type": "message_start", "message": answer}]
        for index, block in enumerate(blocks):
            if isinstance(block, str):
                start, delta = {"type": "text", "text": ""}, {"type": "text_delta", "text": block}
            else:
                name, arguments = block
                start = {"type": "tool_use", "id": f"toolu_{self._drawn}_{index}", "name": name, "input": {}}
                delta = {"type": "input_json_delta", "partial_json": json.dumps(arguments)}
            events += [{"type": "content_block_start", "index": index, "content_block": start},
                       {"type": "content_block_delta", "index": index, "delta": delta}, {"type": "content_block_stop", "index": index}]
        stop = "end_turn" if all(isinstance(block, str) for block in blocks) else "tool_use"
        events += [{"type": "message_delta", "delta": {"stop_reason": stop, "stop_sequence": None}, "usage": {"output_tokens": 20}}, {"type": "message_stop"}]
        return {"status": 200, "body": "".join(f"event: {event['type']}\ndata: {json.dumps(event)}\n\n" for event in events), **more}

    def messages(self) -> list[Asked]:
        """The requests for an answer, in order."""
        return [request for request in self.asked if request.path.partition("?")[0] == "/v1/messages"]

    def _usual_answer(self, request: Asked) -> Answer:
        path = request.path.partition("?")[0]
        if path == "/v1/messages/count_tokens":
            return Answer(body={"input_tokens": self.count})
        if path.startswith("/v1/models/"):
            return Answer(body={**MODEL, "id": path.rpartition("/")[2]})
        if path != "/v1/messages" or not self._replies:
            return Answer(404, {"type": "error", "error": {"type": "not_found_error", "message": "Not found"}})
        reply = self._replies.popleft() if len(self._replies) > 1 else self._replies[0]
        kind = "text/event-stream" if reply["status"] == 200 else "application/json"
        return Answer(reply["status"], reply["body"], reply.get("after", 0.0), {"Content-Type": kind, "x-should-retry": "false"})
