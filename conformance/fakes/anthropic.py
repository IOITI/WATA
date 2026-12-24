"""
A stand-in for the Claude API: it answers POST /v1/messages with what a test scripts, a stream as the API sends it,
counts tokens and describes a model, all made up. It asks nothing of anyone and checks no key.

A program is led to it by ``WATA_ANTHROPIC_API`` (the Go, built with the tag ``conformance``; a Go program as it is
shipped does not read it) and by ``ANTHROPIC_BASE_URL``, which the Python's SDK reads: ``environment`` gives both.
"""

import collections

from conformance.fakes.scripted import Answer, Asked, Scripted

MODEL = {"type": "model", "id": "claude-sonnet-5-5", "display_name": "Claude Sonnet 5.5", "created_at": "2026-09-01T00:00:00Z",
         "max_input_tokens": 1_000_000, "max_tokens": 128_000,
         "capabilities": {"effort": {"supported": True, "low": {"supported": True}, "high": {"supported": True}},
                          "image_input": {"supported": True}, "pdf_input": {"supported": True}}}


class Anthropic(Scripted):
    """
    The API, from ``with Anthropic() as api`` on. ``says`` gives the answers of the messages to come, each
    ``{"status": 200, "body": <the stream's text>}`` (``after`` some seconds), the last one said again once the others are spent.
    """

    def __init__(self, port: int = 0):
        super().__init__(self._usual_answer, port)
        self._replies: collections.deque = collections.deque()
        self.count = 1000  # what a count of tokens answers
        self.served: list[dict] = []  # the answers given, in order: another stand-in may be told to say the same

    @property
    def environment(self) -> dict[str, str]:
        return {"WATA_ANTHROPIC_API": self.address, "ANTHROPIC_BASE_URL": self.address}

    def says(self, replies) -> None:
        self._replies = collections.deque(replies)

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
        self.served.append(reply)
        kind = "text/event-stream" if reply["status"] == 200 else "application/json"
        return Answer(reply["status"], reply["body"], reply.get("after", 0.0), {"Content-Type": kind, "x-should-retry": "false"})
