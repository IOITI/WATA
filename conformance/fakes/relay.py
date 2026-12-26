"""A way through to a server that a test may close and open again: a database lost, and back."""

import socket
import threading


class Relay:
    """
    ``127.0.0.1:<port>`` led to a server, itself on a port or behind a socket of this machine's files.
    ``with Relay("127.0.0.1", 5432) as way``; ``way.close()``: every connection is lost and the next ones are refused;
    ``way.open()``: as before, on the same port.
    """

    def __init__(self, host: str, port: int):
        self._to = f"{host}/.s.PGSQL.{port}" if host.startswith("/") else (host, port)
        self._listening: socket.socket | None = None
        self._through: list[socket.socket] = []
        self.port, self.taken = 0, 0  # and how many times it was taken

    def __enter__(self) -> "Relay":
        self.open()
        return self

    def __exit__(self, *_) -> None:
        self.close()

    def open(self) -> None:
        self._listening = socket.create_server(("127.0.0.1", self.port))
        self._listening.settimeout(0.05)  # closed, it does not wake whoever waits on it
        self.port = self._listening.getsockname()[1]
        threading.Thread(target=self._accept, args=(self._listening,), daemon=True).start()

    def close(self) -> None:
        for one in (self._listening, *self._through):
            if one is not None:
                _hang_up(one)
        self._listening, self._through = None, []

    def _accept(self, listening: socket.socket) -> None:
        while True:
            try:
                here, _ = listening.accept()
            except TimeoutError:
                continue
            except OSError:
                return
            here.settimeout(None)
            self.taken += 1
            there = socket.socket(socket.AF_UNIX if isinstance(self._to, str) else socket.AF_INET)
            there.connect(self._to)
            self._through += [here, there]
            for ends in ((here, there), (there, here)):
                threading.Thread(target=_carry, args=ends, daemon=True).start()


def _carry(source: socket.socket, target: socket.socket) -> None:
    try:
        while carried := source.recv(65536):
            target.sendall(carried)
    except OSError:
        pass
    _hang_up(source)
    _hang_up(target)


def _hang_up(one: socket.socket) -> None:
    try:
        one.shutdown(socket.SHUT_RDWR)
    except OSError:
        pass  # it was already
    one.close()
