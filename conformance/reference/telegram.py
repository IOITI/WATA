"""What ``internal/telegram`` must answer: what WATA asks of Telegram's Bot API, and how it reads what Telegram says."""

import asyncio
import datetime
import json
import os
import socket
import ssl
import struct
import tempfile
import threading
import time
import types

from conformance.reference import answers

TELEGRAM = "internal/telegram"

TOKEN = "123456789:made-up-for-the-tests-0123456789ab"  # as BotFather's are, and nobody's

TEXTS = (
    "Position sold", "", " ", "🛑 WATA: Disk: 3 % free.", "Été: 1 234,50 €", "Two\nlines\r\n\tand a tab", 'She said "no" \\ then </b>',
    "\x00\x07\x1b[0m\x7f", "\u2028\u2029\ufeff", "👩🏽‍💻 " * 9, "x" * 500, "−0.52 %", "日本", "\ud83d",
)


def a_value(draw, depth=0):
    """Anything a JSON document may hold in the place of a text."""
    kind = draw.random()
    if kind < 0.7 or depth > 2:
        return draw.choice(TEXTS)
    if kind < 0.9:
        return draw.choice((None, True, False, 0, 7, -1, 4242, 1.5, 7.0, 1e-07, 1e22))
    if kind < 0.95:
        return [a_value(draw, depth + 1) for _ in range(draw.randint(0, 3))]
    return {draw.choice(("text", "é", "")): a_value(draw, depth + 1) for _ in range(draw.randint(0, 3))}


class Answer:
    """``requests``' own answer, of a status and of a text."""

    def __new__(cls, status: int, text: str, kind: str = "application/json"):
        import requests

        answer = requests.Response()
        answer.status_code = status
        answer._content = text.encode()
        answer.headers["Content-Type"] = kind
        answer.encoding = requests.utils.get_encoding_from_headers(answer.headers)
        return answer


@answers(TELEGRAM, "asked", count=120)
def asked(draw, count):
    """The request a message makes, sent by the telegram service, by a service itself, and as the queue holds it."""
    from src.mq_telegram import async_tools, send_telegram_message
    from src.mq_telegram.async_tools import AsyncTelegramSender

    class Client:
        """httpx's, which writes the JSON it is given."""

        def __init__(self, timeout):
            self.timeout = timeout

        async def __aenter__(self):
            return self

        async def __aexit__(self, *_):
            return False

        async def post(self, url, json):
            request = async_tools.httpx.Request("POST", url, json=json)
            direct.append([request.url.path, request.headers["content-type"], request.content.decode(), float(self.timeout)])
            return async_tools.httpx.Response(200, request=request)

    class Exchange:
        async def publish(self, message, routing_key):
            queued.append([routing_key, message.body.decode()])

    settings = types.SimpleNamespace(get_config_value=lambda path, default=None: {"telegram.bot_token": TOKEN, "telegram.chat_id": chat}.get(path, default))
    async_tools_httpx, async_tools.httpx = async_tools.httpx, types.SimpleNamespace(**{**vars(async_tools.httpx), "AsyncClient": Client})
    try:
        for _ in range(count):
            chat, posted, direct, queued = draw.choice((4242, -1001234567890, "4242", "@a_channel")), [], [], []

            def post(url, data, headers, timeout):
                posted.append([url.removeprefix("https://api.telegram.org"), headers["Content-Type"], data, float(timeout)])
                return Answer(200, '{"ok": true}')

            value = a_value(draw)
            send_telegram_message(TOKEN, chat, value, post=post)
            if isinstance(value, str):  # the services' own messages are texts
                sender = AsyncTelegramSender(settings)
                sender._channel = types.SimpleNamespace(is_closed=False, default_exchange=Exchange())
                asyncio.run(sender.send(value))
                assert asyncio.run(sender._send_directly(value)) and direct == posted, (direct, posted)
            yield {"chat": json.dumps(chat), "text": json.dumps(value), "path": posted[0][0], "kind": posted[0][1], "body": posted[0][2], "within": posted[0][3],
                   "queue": queued[0][0] if queued else None, "queued": queued[0][1] if queued else None}
    finally:
        async_tools.httpx = async_tools_httpx


SAID = (
    "Bad Request: message is too long", "Unauthorized", "Bad Request: can't parse entities: Unsupported start tag \"b1\" at byte offset 0", "", "é" * 300,
    None, 0, 7, 7.0, False, True, [], ["a", 1.5], {}, {"why": None},
)


@answers(TELEGRAM, "descriptions", count=60)
def descriptions(draw, count):
    """What the log says of Telegram's answer, which may be anything."""
    from src.mq_telegram import _said

    bodies = ["", "<html>502 Bad Gateway</html>", "[]", '"text"', "null", "12", "{", '{"ok": false}', '{"description": "twice", "description": "the last"}']
    for _ in range(count):
        body = bodies.pop() if bodies else json.dumps({"ok": False, "error_code": 400, "description": draw.choice(SAID)}, ensure_ascii=draw.random() < 0.5)
        yield {"answer": body, "want": _said(Answer(draw.choice((400, 403, 429, 502)), body))}


BEGUN = b'HTTP/1.1 200 OK\r\nContent-Length: 100\r\n\r\n{"ok": true'  # an answer that has 100 characters, or should


class Wire:
    """A server that does the same to each connection, once it has read what is asked of it."""

    def __init__(self, does):
        self._does = does
        self._socket = socket.create_server(("127.0.0.1", 0))
        self.address = f"http://127.0.0.1:{self._socket.getsockname()[1]}"
        threading.Thread(target=self._serve, daemon=True).start()

    def _serve(self):
        while True:
            try:
                connection, _ = self._socket.accept()
            except OSError:
                return
            threading.Thread(target=self._answer, args=(connection,), daemon=True).start()

    def _answer(self, connection):
        try:
            connection.settimeout(0.1)
            try:
                while self._does is not untrusted and connection.recv(65536):  # what is left unread makes of a hanging up a reset
                    pass
            except TimeoutError:
                pass
            connection.settimeout(None)
            self._does(connection)
        except OSError:
            pass
        finally:
            connection.close()

    def close(self):
        self._socket.close()


def saying(words: bytes, then=lambda connection: None):
    def does(connection):
        connection.sendall(words)
        then(connection)
    return does


def reset(connection):
    time.sleep(0.05)  # what was said before is read before
    connection.setsockopt(socket.SOL_SOCKET, socket.SO_LINGER, struct.pack("ii", 1, 0))


def silent(connection):
    time.sleep(2)


def nobodys_certificate(folder: str) -> str:
    """A certificate of its own making, with its key."""
    from cryptography import x509
    from cryptography.hazmat.primitives import hashes, serialization
    from cryptography.hazmat.primitives.asymmetric import ec

    key, name = ec.generate_private_key(ec.SECP256R1()), x509.Name([x509.NameAttribute(x509.NameOID.COMMON_NAME, "nobody")])
    now = datetime.datetime.now(datetime.timezone.utc)
    certificate = (x509.CertificateBuilder().subject_name(name).issuer_name(name).public_key(key.public_key()).serial_number(1)
                   .not_valid_before(now - datetime.timedelta(days=1)).not_valid_after(now + datetime.timedelta(days=1)).sign(key, hashes.SHA256()))
    path = os.path.join(folder, "nobody.pem")
    with open(path, "wb") as out:
        out.write(key.private_bytes(serialization.Encoding.PEM, serialization.PrivateFormat.PKCS8, serialization.NoEncryption()))
        out.write(certificate.public_bytes(serialization.Encoding.PEM))
    return path


def untrusted(connection):
    with tempfile.TemporaryDirectory() as folder:
        context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        context.load_cert_chain(nobodys_certificate(folder))
    context.wrap_socket(connection, server_side=True)


FAILURES = {
    "nobody listens": None, "no such name": None,
    "a handshake with no answer": ("https", silent), "hung up in the handshake": ("https", lambda connection: None),
    "no TLS where it is expected": ("https", saying(b"HTTP/1.1 400 Bad Request\r\n\r\n")), "nor anything known": ("https", saying(b"+OK POP3 ready\r\n")),
    "a certificate of nobody's": ("https", untrusted), "a handshake refused": ("https", saying(b"\x15\x03\x03\x00\x02\x02\x28")),
    "hung up before an answer": ("http", lambda connection: None), "reset before an answer": ("http", reset), "no answer in time": ("http", silent),
    "what is no HTTP": ("http", saying(b"+OK POP3 ready\r\n")), "half an answer": ("http", saying(BEGUN)),
    "half an answer, then reset": ("http", saying(BEGUN, reset)), "an answer that stops": ("http", saying(BEGUN, silent)),
}


@answers(TELEGRAM, "failures", count=1)
def failures(draw, count):
    """The name of each failure, in the library of the telegram service and in that of the others: the logs say it."""
    import httpx
    import requests

    async def direct(url):
        async with httpx.AsyncClient(timeout=0.5) as client:
            await client.post(url, json={})

    def name(ask) -> str:
        try:
            ask()
        except (requests.RequestException, httpx.HTTPError) as e:
            return type(e).__name__
        raise AssertionError("it had an answer")

    for case, server in FAILURES.items():
        wire = Wire(server[1]) if server else None
        address = {"nobody listens": "http://127.0.0.1:1", "no such name": "http://telegram.invalid"}.get(case) or wire.address.replace("http", server[0])
        url = f"{address}/bot{TOKEN}/sendMessage"
        yield {"case": case, "requests": name(lambda: requests.post(url, data="{}", timeout=0.5)), "httpx": name(lambda: asyncio.run(direct(url)))}
        if wire:
            wire.close()


@answers("internal/postgres", "glance", count=1)
def glance(draw, count):
    """What the bot's commands ask of the database, and how long that may take."""
    from src.mq_telegram import commands

    yield {
        "statements": list(commands.STATEMENTS), "connects": commands.CONNECT_TIMEOUT_SECONDS,
        "reads": commands.STATEMENT_TIMEOUT_SECONDS,
    }
