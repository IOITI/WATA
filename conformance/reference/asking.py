"""What the services say of a server that does not answer as it should: ``internal/ask``."""

import asyncio
import re
import socket
import struct
import threading

from conformance.reference import answers

HEAD = b"HTTP/1.1 200 OK\r\nContent-Type: application/json\r\n"
# What the server sends once it is asked, and what it does then: it closes the line, resets it, or says nothing more.
FAULTS = {
    "nothing": (b"", "close"), "reset": (b"", "reset"), "silence": (b"", "silence"), "no HTTP": (b"hello\r\n\r\n", "close"), "half a head": (HEAD, "close"),
    "a body cut short": (HEAD + b"Content-Length: 12\r\n\r\n[1, 2", "close"), "a body cut at once": (HEAD + b"Content-Length: 12\r\n\r\n", "close"),
    "a body that stops": (HEAD + b"Content-Length: 12\r\n\r\n[1, 2", "silence"), "a body reset": (HEAD + b"Content-Length: 12\r\n\r\n[1, 2", "reset"),
    "chunks cut short": (HEAD + b"Transfer-Encoding: chunked\r\n\r\n5\r\n[1, 2\r\n", "close"), "a chunk cut short": (HEAD + b"Transfer-Encoding: chunked\r\n\r\n9\r\n[1, 2", "close"),
    "no gzip": (HEAD + b"Content-Encoding: gzip\r\nContent-Length: 12\r\n\r\n[1, 2, 3, 4]", "close"),
    "whole": (HEAD + b"Content-Length: 12\r\n\r\n[1, 2, 3, 4]", "close"), "until it closes": (HEAD + b"\r\n[1, 2, 3, 4]", "close"),
    "chunks": (HEAD + b"Transfer-Encoding: chunked\r\n\r\n5\r\n[1, 2\r\n1\r\n]\r\n0\r\n\r\n", "close"),
    **{str(status): (f"HTTP/1.1 {status} {reason}\r\n{more}Content-Length: 2\r\n\r\n{{}}".encode(), "close") for status, reason, more in (
        (201, "Created", ""), (302, "Found", "Location: /there\r\n"), (304, "Not Modified", ""), (400, "Bad Request", ""), (401, "Unauthorized", ""), (404, "Not Found", ""),
        (429, "Slow Down", ""), (500, "Internal Server Error", ""), (503, "", ""))},
}


def _play(listener: socket.socket, sent: bytes, then: str, over: threading.Event) -> None:
    line, _ = listener.accept()
    asked = b""
    while b"\r\n\r\n" not in asked:
        asked += line.recv(65536)
    head, _, body = asked.partition(b"\r\n\r\n")
    if length := re.search(rb"(?i)\r\ncontent-length: (\d+)", head):  # a line closed on what is not read is reset
        while len(body) < int(length[1]):
            body += line.recv(65536)
    line.sendall(sent)
    if then == "silence":
        over.wait()
    if then == "reset":
        line.setsockopt(socket.SOL_SOCKET, socket.SO_LINGER, struct.pack("ii", 1, 0))
    line.close()


async def _asked(address: str):
    import httpx

    async with httpx.AsyncClient(timeout=0.2) as client:
        return await client.get(address, params={"a": "b c", "d": 1})


@answers("internal/ask", "faults", count=len(FAULTS))
def faults(draw, count):
    """Each fault, as the client says it: the kind of its error and its words, or the status and what raise_for_status says of it."""
    import httpx

    for name in list(FAULTS)[:count]:
        sent, then = FAULTS[name]
        with socket.create_server(("127.0.0.1", 0)) as listener:
            over = threading.Event()
            playing = threading.Thread(target=_play, args=(listener, sent, then, over))
            playing.start()
            port = listener.getsockname()[1]
            status, body, kind, words = 0, "", "", ""
            try:
                response = asyncio.run(_asked(f"http://127.0.0.1:{port}/asked"))
                status, body = response.status_code, response.text
                response.raise_for_status()
            except httpx.HTTPError as e:
                kind, words = type(e).__name__, str(e).replace(str(port), "PORT")
            finally:
                over.set()
                playing.join()
        yield {"name": name, "sent": sent.decode(), "then": then, "status": status, "body": body, "kind": kind, "words": words}


@answers("internal/ask", "addresses", count=60)
def addresses(draw, count):
    """How the client writes the address of what it asked: a port that is the scheme's own is left out."""
    import httpx

    hosts = ("web_server1", "watchlist1", "127.0.0.1", "[::1]", "[fe80::1]", "localhost", "admin.example.org", "80", "a-443")
    for _ in range(count):
        port = draw.choice(("", "", ":80", ":80", ":443", ":443", ":8081", ":8", ":4430", ":180"))
        address = f"{draw.choice(('http', 'http', 'https'))}://{draw.choice(hosts)}{port}{draw.choice(('/internal/signal', '/trade/v1/prices/', '/a/80:80', '/a:443', ''))}"
        query = draw.choice(({}, {}, {"after": "5", "wait": "25"}, {"FieldGroups": "a,b c"}, {"at": "2026-12-23T10:00:00+01:00"}))
        yield {"address": address, "query": query, "shown": str(httpx.Request("GET", address, params=query or None).url)}
