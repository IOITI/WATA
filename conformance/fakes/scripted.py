"""
An HTTP server of this machine in the place of one of the world's: it notes what it is asked, in order, and answers as
the test says.
"""

import collections
import dataclasses
import http.server
import json
import socket
import socketserver
import threading
import time


@dataclasses.dataclass(frozen=True)
class Asked:
    """A request, as it came."""

    method: str
    path: str
    headers: dict[str, str]  # their names in lower case
    body: bytes
    at: float  # time.monotonic()
    by: object = None  # the connection it came by

    @property
    def name(self) -> str:
        """The end of its path."""
        return self.path.partition("?")[0].rpartition("/")[2]

    @property
    def json(self):
        return json.loads(self.body)


@dataclasses.dataclass(frozen=True)
class Answer:
    status: int = 200
    body: object = ""  # written as JSON, but for a text
    after: float = 0.0  # seconds
    headers: dict[str, str] = dataclasses.field(default_factory=dict)  # besides those of its body
    whole: bool = True  # or the connection closes in the middle of its body


CUT = "the connection closed without a word"


class _OnASocket(http.server.ThreadingHTTPServer):
    address_family = socket.AF_UNIX

    def server_bind(self):  # an HTTP server's own looks its host up
        socketserver.TCPServer.server_bind(self)


class Scripted:
    """
    The server, from ``with Scripted(...) as server`` on, at a port of this machine or at a Unix socket.
    ``usual(request)`` answers what the test has no answer for.
    """

    HOST = "127.0.0.1"

    def __init__(self, usual=lambda request: Answer(), port: int = 0, socket_path: str = ""):
        self.asked: list[Asked] = []
        self.closing = threading.Event()
        self._usual, self._next = usual, collections.defaultdict(collections.deque)
        if socket_path:
            self._server, self.address = _OnASocket(socket_path, self._handler(on_tcp=False)), socket_path
        else:
            self._server = http.server.ThreadingHTTPServer((self.HOST, port), self._handler())
            self.address = f"http://{self.HOST}:{self._server.server_port}"

    def __enter__(self):
        threading.Thread(target=self._server.serve_forever, args=(0.05,), daemon=True).start()
        return self

    def __exit__(self, *_):
        self.closing.set()
        self._server.shutdown()
        self._server.server_close()

    def answers(self, name: str, *answers) -> None:
        """What the next requests are answered whose path ends with ``name``: each an Answer, or CUT."""
        self._next[name].extend(answers)

    def of(self, name: str) -> list[Asked]:
        """The requests whose path ends with ``name``."""
        return [request for request in self.asked if request.name == name]

    def _answer(self, request: Asked):
        waiting = self._next[request.name]
        self.asked.append(request)
        return waiting.popleft() if waiting else self._usual(request)

    def _carry(self, request: Asked, connection: socket.socket, read) -> None:
        """A connection asked for by ``request`` to go on as another protocol's (Upgrade): it is this method's until it returns."""

    def _handler(self, on_tcp: bool = True):
        scripted = self

        class Handler(http.server.BaseHTTPRequestHandler):
            protocol_version = "HTTP/1.1"
            disable_nagle_algorithm = on_tcp  # an answer's head does not wait for its body to leave

            def do_POST(self):
                body = self.rfile.read(int(self.headers.get("Content-Length") or 0))
                headers = {name.lower(): value for name, value in self.headers.items()}
                request = Asked(self.command, self.path, headers, body, time.monotonic(), self.client_address)
                answer = scripted._answer(request)
                if answer is None:
                    self.close_connection = True
                    scripted._carry(request, self.connection, self.rfile)
                    return
                if answer is CUT:
                    self.close_connection = True
                    self.connection.shutdown(socket.SHUT_RDWR)
                    return
                scripted.closing.wait(answer.after)
                written = (answer.body if isinstance(answer.body, str) else json.dumps(answer.body)).encode()
                try:
                    self.send_response(answer.status)
                    if "Content-Type" not in answer.headers:
                        self.send_header("Content-Type", "application/json")
                    self.send_header("Content-Length", str(len(written)))
                    for name, value in answer.headers.items():
                        self.send_header(name, value)
                    self.end_headers()
                    self.wfile.write(written if answer.whole else written[:len(written) // 2])
                except OSError:  # whoever asked is gone
                    self.close_connection = True
                self.close_connection |= not answer.whole

            do_GET = do_PUT = do_PATCH = do_DELETE = do_POST

            def log_message(self, *_):
                pass

        return Handler
