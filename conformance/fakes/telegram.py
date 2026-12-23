"""
A stand-in for Telegram's Bot API, as WATA uses it: messages sent to a chat, and what is written to the bot.

A program is led to it by ``WATA_TELEGRAM_API`` (``environment``), which the Go takes for an address of this machine
alone, and which conformance/run_python.py reads for the Python.
"""

import itertools
import threading
import time

from conformance.fakes.scripted import Answer, Asked, Scripted

LONGEST = 4096


def refused(status: int, description: str, **parameters) -> Answer:
    """A refusal, in Telegram's words."""
    return Answer(status, {"ok": False, "error_code": status, "description": description, **({"parameters": parameters} if parameters else {})})


class Telegram(Scripted):
    """
    One bot and the chat it writes to. Unless the test says otherwise (``answers``), a message is taken, and getUpdates
    gives what was written to the bot: at once, or when it comes, until an offset past it says that it was read.
    """

    def __init__(self, token: str, chat: int):
        super().__init__(self._as_telegram_does)
        self.token, self.chat = token, chat
        self.sent: list[str] = []  # the texts taken, in order
        self._updates: list[dict] = []
        self._wrote, self._numbers = threading.Condition(), itertools.count(700_000_001)

    @property
    def environment(self) -> dict[str, str]:
        return {"WATA_TELEGRAM_API": self.address}

    def writes(self, text: str, *, chat: int | None = None, ago: float = 0.0) -> None:
        """Somebody writes to the bot: its own chat, or another."""
        message = {
            "message_id": 7, "from": {"id": 5, "is_bot": False, "first_name": "Somebody"}, "chat": {"id": chat or self.chat, "type": "private"},
            "date": int(time.time() - ago), "text": text,
        }
        with self._wrote:
            self._updates.append({"update_id": next(self._numbers), "message": message})
            self._wrote.notify_all()

    def _as_telegram_does(self, request: Asked) -> Answer:
        bot, method = request.path.strip("/").split("/")
        if bot != f"bot{self.token}":
            return refused(401, "Unauthorized")
        asked = request.json
        if method == "getUpdates":
            return Answer(200, {"ok": True, "result": self._read(asked.get("offset", 0), asked.get("timeout", 0))})
        if method != "sendMessage":
            return refused(404, "Not Found")
        text = asked.get("text")
        if str(asked.get("chat_id")) != str(self.chat):
            return refused(400, "Bad Request: chat not found")
        if not text or not isinstance(text, str):
            return refused(400, "Bad Request: message text is empty")
        if len(text) > LONGEST:
            return refused(400, "Bad Request: message is too long")
        self.sent.append(text)
        return Answer(200, {"ok": True, "result": {"message_id": len(self.sent), "chat": {"id": self.chat, "type": "private"}, "text": text}})

    def _read(self, offset: int, timeout: float) -> list[dict]:
        end = time.monotonic() + timeout
        with self._wrote:
            self._updates = [update for update in self._updates if update["update_id"] >= offset]
            while not self._updates and time.monotonic() < end and not self.closing.is_set():
                self._wrote.wait(0.1)
            return self._updates[:100]
