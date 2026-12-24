"""What ``internal/saxo/stream`` must answer: the frames of Saxo's stream, what they change, and whole streams, on good days and bad ones."""

import asyncio
import base64
import contextlib
import hashlib
import json
import struct

from conformance.reference import answers
from conformance.reference.saxo import ACCOUNT, CLIENT, PIECES, Hurried, lines_of, replaced

STREAM = "internal/saxo/stream"


def message(number, reference, payload, how=0, size=None, between=b"\0\0"):
    """One thing Saxo says, as a frame holds it."""
    return (struct.pack("<Q", number) + between + bytes([len(reference)]) + reference + bytes([how])
            + struct.pack("<i", len(payload) if size is None else size) + payload)


NUMBERS = (0, 1, 7, 255, 256, 2 ** 31, 2 ** 53 + 1, 2 ** 63, 2 ** 64 - 1)
REFERENCES = (b"", b"_heartbeat", b"pos-0a1b2c3d4e5f", b"wl-us100-l-1", "é😀".encode(), b"r" * 50, b"r" * 255, b"\xff", b"a\xc3")
PAYLOADS = (
    b"{}", b"[]", b"null", b"true", b"17", b"1.50", b'"text"', b"", b" ", b"{", b"hello", b'{"a": }', b'{"a" 1}', b"[1 2]", b"\xef\xbb\xbf{}", b'"\xff"', b"\xe2\x82",
    '{"Data": [{"PositionId": "7001", "PositionView": {"Bid": 5.07, "Ask": null}}], "Name": "é"}'.encode(), b'{"a": 1, "a": 2, "big": 123456789012345678901234567890, "e": 1e400}',
    b'{"Heartbeats": [{"OriginatingReferenceId": "x", "Reason": "NoNewData"}]}', b'"\\ud83d\\ude00 \\u00e9"',
)


@answers(STREAM, "frames", count=260)
def frames(draw, count):
    """Frames, whole and damaged: the messages read of each, and why no more."""
    from src.saxo_openapi.contrib.ws.stream import decode_ws_msg

    def read(data):
        messages = []
        try:
            for said in decode_ws_msg(data):
                payload, raw = said["msg"], isinstance(said["msg"], bytes)
                messages.append({"id": str(said["msgId"]), "reference": said["refid"], "raw": raw, "payload": payload.hex() if raw else json.dumps(payload)})
        except Exception as e:
            return messages, str(e)
        return messages, ""

    for _ in range(count):
        data = b"".join(message(
            draw.choice(NUMBERS), draw.choice(REFERENCES[:7] if draw.random() < 0.95 else REFERENCES), draw.choice(PAYLOADS),
            how=0 if draw.random() < 0.85 else draw.choice((1, 2, 255)),
            size=None if draw.random() < 0.93 else draw.choice((-1, -2 ** 31, 0, 1, 2, 1000, 2 ** 31 - 1)),
            between=draw.choice((b"\0\0", b"\xff\x01")),
        ) for _ in range(draw.choice((0, 1, 1, 2, 3))))
        if draw.random() < 0.3:
            data = data[:draw.randint(0, len(data))]
        if draw.random() < 0.05:
            data += draw.choice(PIECES)
        messages, error = read(data)
        yield {"frame": data.hex(), "messages": messages, "error": error}


NAMES = ("a", "b", "c", "Data", "__count", "Data__count", "é")


def a_value(draw, deep=3):
    kind = draw.randrange(10 if deep else 6)
    if kind < 6:
        return draw.choice((None, None, 0, 1, 5.07, -0.0, 1.0, True, False, "", "text", "é"))
    if kind < 8:
        return an_object(draw, deep - 1)
    return [a_value(draw, deep - 1) for _ in range(draw.randint(0, 3))]


def an_object(draw, deep=3):
    return {name: a_value(draw, deep) for name in draw.sample(NAMES, draw.randint(0, 5))}


@answers(STREAM, "merges", count=300)
def merges(draw, count):
    """What was told of a thing, and a change of it: what it is then."""
    from src.saxo_streaming.client import _deep_merge

    for _ in range(count):
        told, change = json.dumps(an_object(draw)), json.dumps(an_object(draw))
        yield {"told": told, "change": change, "want": json.dumps(_deep_merge(json.loads(told), json.loads(change)))}


# ── Whole streams ─────────────────────────────────────────────────

CLIENT_SAYS = "src.saxo_streaming.client"
ENDINGS = ((1000, ""), (1001, "restarting"), (1005, ""), (1011, "Internal error"), (4001, "Token expired"), (3000, "é"))
FAILURES = ("Saxo API Error (503): Service Unavailable", "Failed to renew token", "")


def upgraded(head):
    """The answer that opens a WebSocket, to the request ``head``."""
    key = next(line.split(b": ", 1)[1] for line in head.split(b"\r\n") if line.lower().startswith(b"sec-websocket-key: "))
    accept = base64.b64encode(hashlib.sha1(key + b"258EAFA5-E914-47DA-95CA-C5AB0DC85B11").digest())
    return b"HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + accept + b"\r\n\r\n"


REFUSALS = {
    "401": b"HTTP/1.1 401 Unauthorized\r\nContent-Length: 0\r\n\r\n",
    "503": b"HTTP/1.1 503 Service Unavailable\r\nContent-Length: 4\r\n\r\nbusy",
    "garbage": b"hello\r\n\r\n",
    "closed": b"",
}


def ws_frame(kind, data, last=True):
    """A frame of a WebSocket's server."""
    size = bytes([len(data)]) if len(data) < 126 else b"\x7e" + struct.pack(">H", len(data)) if len(data) < 65536 else b"\x7f" + struct.pack(">Q", len(data))
    return bytes([(0x80 if last else 0) | kind]) + size + data


def ws_end(code, reason):
    return ws_frame(8, b"" if code == 1005 else struct.pack(">H", code) + reason.encode())


async def ws_heard(reader):
    """The next frame of a WebSocket's client: what kind it is, and what it holds."""
    kind, size = await reader.readexactly(2)
    size &= 0x7F
    if size > 125:
        size = int.from_bytes(await reader.readexactly(2 if size == 126 else 8))
    mask = await reader.readexactly(4)
    data = await reader.readexactly(size)
    return kind & 0x0F, bytes(byte ^ mask[i % 4] for i, byte in enumerate(data))


class Crowded(Exception):
    """Two things happened at one moment: which came first is not said by the scenario."""


class Clock(Hurried):
    """A clock that tells when two waits end together."""

    crowded = False

    def _run_once(self):
        super()._run_once()
        soon = sorted(timer.when() for timer in self._scheduled if not timer.cancelled())[:2]
        self.crowded |= len(soon) == 2 and soon[1] - soon[0] < 0.0005


class Life:
    """
    A stream's life: a service that follows it, and Saxo on the other side, over a real connection. What happens is drawn as
    it goes, and written down as it was, for another client to live it again.
    """

    def __init__(self, draw, loop):
        self.draw, self.loop = draw, loop
        self.kind = draw.choice(("positions", "positions", "prices", "prices", "both"))
        self.calm = draw.random() < 0.3  # nothing fails
        self.number = draw.choice((0, 41, 2 ** 40))
        self.named = 0
        self.tokens = [{"token": "first", "since": 0}]
        while draw.random() < 0.6:
            since = self.tokens[-1]["since"] + draw.choice((1009, 20_011, 60_013))
            if self.fails(0.3):
                self.tokens.append({"token": "!Failed to renew token", "since": since})
                since += draw.choice((409, 3001, 20_021))
            self.tokens.append({"token": draw.choice(("second+/=", "third", "a.b-c_d")), "since": since})
        self.positions_as, self.wanted, self.known, self.held = "", [], [], []
        self.connections, self.told, self.asked, self.steps = [], [], [], []
        self.stream, self.under_way, self.telling, self.over = None, 0, False, False
        # It showed what the Go does right and the Python wrong, which the Go's own tests hold (docs/go-port/README.md).
        self.corrected = False

    def now(self):
        return round((self.loop.time() - Hurried.BEGUN) * 1000)

    def fails(self, share):
        return not self.calm and self.draw.random() < share

    # ── what the service gives and is told ──

    def token(self):
        given = [one["token"] for one in self.tokens if one["since"] <= self.now()][-1]
        if given.startswith("!"):
            raise Exception(given[1:])
        return given

    def name(self, prefix):
        self.named += 1
        return f"{prefix}-{self.named}"

    async def told_of(self, about, rows, at_once):
        """What the service does once told: nothing, or something that takes a while, or fails."""
        takes = 0 if at_once or self.draw.random() < 0.6 else self.draw.choice((23, 211, 1709, 6011))
        error = "a bad day" if takes and self.fails(0.2) else ""
        self.told.append({"at": self.now(), "of": about, "rows": json.dumps(rows), "takes": takes, "error": error})
        if takes:
            await asyncio.sleep(takes / 1000)
        if error:
            raise Exception(error)

    async def on_positions(self, positions):
        await self.told_of("positions", list(positions.values()), False)

    async def on_prices(self, definition, rows, context_id):
        about = f"{definition['reference_id']} {definition['asset_type']} {definition['uics']} {definition['field_groups']} {context_id}"
        self.loop.crowded |= self.telling  # Python tells the prices of two subscriptions at once, Go one after the other
        self.telling = True
        try:
            # Both told by one stream: which is told first when the prices take a while is not said.
            await self.told_of(about, rows, self.kind == "both")
        finally:
            self.telling = False

    # ── Saxo's REST API ──

    async def answered(self, asked, body="{}", status=0):
        """What Saxo answers to a request, and when."""
        given = {"at": self.now(), "asked": asked, "takes": self.draw.choice((31, 47, 113, 407, 1301)) + self.draw.randrange(20), "error": "", "body": body, "status": status}
        if self.fails(0.02):
            given["takes"] = 60_007
        if self.fails(0.06):
            given["error"] = self.draw.choice(FAILURES) or "no answer"
        self.asked.append(given)
        await asyncio.sleep(given["takes"] / 1000)
        if given["error"]:
            raise Exception(given["error"])
        return given

    async def request(self, endpoint):
        """What the stream asks through the REST client."""
        kind, data = type(endpoint).__name__, getattr(endpoint, "data", None)
        if kind == "PositionListSubscription":
            self.positions_as = data["ReferenceId"]
            asked, body = "subscribe positions " + json.dumps(data), self.a_snapshot([self.a_position(full=True) for _ in range(self.draw.randint(0, 3))])
        elif kind == "CreateInfoPriceSubscription":
            self.known.append(data["ReferenceId"])
            self.of[data["ReferenceId"]] = [int(uic) for uic in data["Arguments"]["Uics"].split(",")]
            asked, body = "subscribe prices " + json.dumps(data), self.a_snapshot([self.a_price(uic, full=True) for uic in self.of[data["ReferenceId"]] if self.draw.random() < 0.9])
        else:
            feed = "positions" if kind.startswith("Position") else "prices"
            asked, body = f"unsubscribe {feed} {' '.join(str(endpoint).split('/subscriptions/')[1].strip('/').split('/'))}", "{}"
        return json.loads((await self.answered(asked, body))["body"])

    of = {}

    def a_snapshot(self, rows):
        odd = ('{}', '{"Snapshot": {}}', '{"Snapshot": {"Data": []}}', '{"Snapshot": {"Data": null}}', '{"Snapshot": null}', '{"Snapshot": {"Data": [null]}}')
        if self.fails(0.08):
            return self.draw.choice(odd)
        return json.dumps({"ContextId": "x", "Snapshot": {"MaxRows": 1000, "Data": rows}, "State": "Active"})

    async def authorised(self, request):
        """What the stream asks by itself."""
        import httpx

        status = 202 if not self.fails(0.3) else self.draw.choice((200, 401, 500))
        given = await self.answered(f"authorise {request.url} {request.headers['authorization']}", "" if status == 202 else self.draw.choice(("", "no", "é" * 210)), status)
        return httpx.Response(status, text=given["body"])

    # ── what Saxo tells ──

    def a_position(self, full=False):
        draw, told = self.draw, {}
        told["PositionId"] = draw.choice(("7001", "7002", "7003", "7004", 7005))
        if self.fails(0.04):
            told["PositionId"] = draw.choice((None, "", 0, 7001.0, True))
        if full or draw.random() < 0.3:
            told["PositionBase"] = {"Amount": draw.choice((10, 25.0)), "Status": draw.choice(("Open", "Open", "Open", "Closed", "Closing", None)), "RelatedOpenOrders": draw.choice(([], [{"OrderId": "5"}]))}
        if full or draw.random() < 0.8:
            told["PositionView"] = {"Bid": round(draw.uniform(4, 6), 2), "Ask": draw.choice((None, 5.1)), "Count": draw.choice((1, 2))}
        if not full and draw.random() < 0.1:
            told["__meta_deleted"] = draw.choice((True, True, True, False))
        if self.fails(0.03):
            told["PositionBase"] = draw.choice((None, "Open", []))
        return told

    def a_price(self, uic, full=False):
        draw, told = self.draw, {}
        if draw.random() < 0.97:
            told["Uic"] = uic if not self.fails(0.05) else draw.choice((None, float(uic), 0))
        if full or draw.random() < 0.8:
            told["Quote"] = {"Bid": round(draw.uniform(4, 6), 2), "Ask": draw.choice((None, 5.1)), "PriceTypeAsk": draw.choice(("Tradable", "NoMarket"))}
        if full:
            told["DisplayAndFormat"] = {"Description": f"Turbo {uic}"}
        return told

    def wrapped(self, things):
        """Some things in the shapes Saxo sends them in, and in others."""
        if self.fails(0.06):
            return self.draw.choice((None, 17, "text", True, {"Data": None}, {"Data": 5}, {"Data": "text"}, {"Data": {"a": 1}}, {"Data": {}}, {"Data": ""}, [None], ["a"], {}, things[:1] + [3]))
        if len(things) == 1 and self.draw.random() < 0.5:
            return things[0]
        return things if self.draw.random() < 0.5 else {"Data": things, "__count": len(things)}

    def a_message(self):
        draw = self.draw
        about = [self.positions_as] * 6 if self.kind != "prices" else []
        about += self.known[-6:] * 2 + ["_heartbeat"] + ["_resetsubscriptions"] * draw.choice((0, 0, 1, 6)) + ["wl-unknown"] * (draw.random() < 0.1)
        reference = draw.choice(about)
        if self.fails(0.02):
            reference = draw.choice(("", "_disconnect", "_other", "wl-unknown"))
        if reference == self.positions_as:
            payload = self.wrapped([self.a_position() for _ in range(draw.choice((1, 1, 2, 3)))])
        elif reference in self.known:
            payload = self.wrapped([self.a_price(draw.choice(self.of[reference] + [999])) for _ in range(draw.choice((1, 1, 2)))])
        elif reference == "_heartbeat":
            beats = [{"OriginatingReferenceId": draw.choice(self.known + [self.positions_as or "wl-unknown"]), "Reason": draw.choice(("NoNewData", "SubscriptionTemporarilyDisabled", "SubscriptionPermanentlyDisabled"))} for _ in range(draw.randint(0, 2))]
            payload = {"ReferenceId": reference, "Heartbeats": beats}
            if self.fails(0.2):
                payload = draw.choice(({}, [payload], None, {"Heartbeats": None}, {"Heartbeats": [{}]}, {"Heartbeats": [{"Reason": None, "OriginatingReferenceId": 5}]}, {"Heartbeats": ["a"]}))
        elif reference == "_resetsubscriptions":
            named = draw.sample(self.known + [self.positions_as or "another", "wl-unknown"], draw.randint(0, min(3, len(self.known) + 2)))
            payload = {"ReferenceId": reference, "TargetReferenceIds": named}
            if self.fails(0.2):
                payload = draw.choice(({}, {"TargetReferenceIds": None}, [payload], None, {"TargetReferenceIds": self.positions_as + " and others"}, {"TargetReferenceIds": {named[0]: 1} if named else 0}))
        else:
            payload = {"a": 1}
        self.number += draw.choice((1, 1, 1, 2, 40))
        if self.fails(0.02):
            return message(self.number, reference.encode(), b"\x01\x02", how=1)
        if self.fails(0.02):
            return message(self.number, reference.encode(), draw.choice((b"{", b"", b"hello", b'"\xff"')))
        return message(self.number, reference.encode(), json.dumps(payload, ensure_ascii=draw.random() < 0.5).encode())

    # ── Saxo's stream ──

    async def connect(self, address, **options):
        """In the place of websockets.connect: a connection to Saxo's side."""
        import socket

        assert options == {"ping_interval": 20, "ping_timeout": 20, "close_timeout": 5, "max_size": 2 ** 22, "proxy": None}
        life = {"at": self.now(), "opens": "yes", "after": 0, "address": "", "then": [], "pongs": [], "heard": []}
        if self.fails(0.15):
            life["opens"] = self.draw.choice(("refused", "silent", *REFUSALS))
        life["after"] = self.draw.choice((59, 203, 1901)) + self.draw.randrange(20)
        self.connections.append(life)
        if life["opens"] == "refused":
            await asyncio.sleep(life["after"] / 1000)
            raise ConnectionRefusedError(111, "Connection refused")
        ours, theirs = socket.socketpair()
        serving = asyncio.create_task(self.serve(theirs, life, len(self.connections)))
        life["serving"] = serving  # nothing else holds it
        return await self.opened(address, sock=ours, **options)

    async def serve(self, connection, life, nth):
        reader, writer = await asyncio.open_connection(sock=connection)
        speaking = None
        with contextlib.suppress(asyncio.IncompleteReadError, ConnectionError):
            head = await reader.readuntil(b"\r\n\r\n")
            life["address"] = head.split(b"\r\n")[0].decode()
            await asyncio.sleep(life["after"] / 1000)
            if life["opens"] == "silent":
                await reader.read()
                return
            # What was told since the subscriptions is lost, no message of theirs having been read.
            self.corrected |= life["opens"] == "yes" and self.stream._last_message_id is None and bool(
                self.stream._subscription_ready or self.stream._active_info_price_subscriptions)
            writer.write(upgraded(head) if life["opens"] == "yes" else REFUSALS[life["opens"]])
            if life["opens"] == "yes":
                speaking = asyncio.create_task(self.speak(writer, life, nth))
                await self.hear(reader, writer, life)
        writer.close()
        if speaking:
            speaking.cancel()

    async def hear(self, reader, writer, life):
        """What the client says on its side: Saxo gives it signs of life, and ends when it does."""
        ended = False
        while True:
            try:
                kind, data = await ws_heard(reader)
            except asyncio.IncompleteReadError:
                if not ended and not life.get("dropped"):
                    life["heard"].append([self.now(), "gone"])
                return
            if kind == 8:
                code, reason = (int.from_bytes(data[:2]), data[2:].decode()) if data else (1005, "")
                life["heard"].append([self.now(), f"close {code} {reason}"])
                if life.get("deaf"):
                    ended = True
                    continue
                if not life.get("closed"):
                    writer.write(ws_end(code, reason))
                return
            life["heard"].append([self.now(), "ping" if kind == 9 else "pong " + data.decode()])
            if kind == 9 and not life.get("deaf"):
                life["pongs"].append(self.draw.choice((0, 0, 307, 2017)))
                self.loop.call_later(life["pongs"][-1] / 1000, writer.write, ws_frame(10, data))

    async def speak(self, writer, life, nth):
        draw = self.draw

        def does(what, data=""):
            life["then"].append([self.now(), what, data])

        for _ in range(draw.choice((2, 5, 9, 14))):
            await asyncio.sleep((draw.choice((17, 330, 1100, 2900, 9000)) + draw.randrange(97)) / 1000)
            if nth != len(self.connections) or self.over:
                return  # another connection took its place
            luck = draw.random()
            if luck < 0.75 or self.calm:
                if len(self.stream._ws.recv_messages.frames) > 10:
                    continue
                data = b"".join(self.a_message() for _ in range(draw.choice((1, 1, 1, 2, 3))))
                if draw.random() < 0.15:
                    cut = draw.randint(0, len(data))
                    does("part", data[:cut].hex())
                    writer.write(ws_frame(2, data[:cut], last=False))
                    await asyncio.sleep(draw.choice((41, 1213)) / 1000)
                    does("rest", data[cut:].hex())
                    writer.write(ws_frame(0, data[cut:]))
                else:
                    does("frame", data.hex())
                    writer.write(ws_frame(2, data))
            elif luck < 0.79:
                data = self.a_message() + self.a_message()
                data = data[:draw.randint(0, len(data))]
                does("frame", data.hex())
                writer.write(ws_frame(2, data))
            elif luck < 0.82:
                text = draw.choice(("hello", "é" * 210, ""))
                does("text", text.encode().hex())
                writer.write(ws_frame(1, text.encode()))
            elif luck < 0.85:
                does("ping", b"are you there".hex())
                writer.write(ws_frame(9, b"are you there"))
            elif luck < 0.90:
                code, reason = draw.choice(ENDINGS)
                life["closed"] = True
                does("close", ws_end(code, reason)[2:].hex())
                writer.write(ws_end(code, reason))
                return
            elif luck < 0.95:
                life["dropped"] = True
                does("drop")
                writer.close()
                return
            else:
                life["deaf"] = True
                does("deaf")
                return

    # ── the service ──

    def a_choice(self):
        """Subscriptions to prices."""
        draw = self.draw
        return [{"reference_id": f"wl-{name}", "asset_type": draw.choice(("MiniFuture", "WarrantKnockOut")), "uics": sorted(draw.sample((211, 212, 213, 214), draw.choice((0, 1, 2, 2, 3)))),
                 "field_groups": ["Quote"] if draw.random() < 0.7 else ["Quote", "DisplayAndFormat"]} for name in draw.sample(("long", "short", "other"), draw.randint(0, 3))]

    async def step(self, what, given):
        step = {"at": self.now(), "what": what, "given": given, "gave": "", "over": 0}
        self.steps.append(step)
        self.under_way += what == "follow"
        try:
            if what == "follow":
                await self.stream.set_subscriptions(given)
            elif what == "forget":
                step["gave"] = " ".join(self.stream.forget_positions(given))
            else:
                await self.stream.stop()
        except Exception as error:
            step["gave"] = str(error)
        finally:
            self.under_way -= what == "follow"
        step["over"] = self.now()

    def listening(self):
        """The stream, whose faults are noted: positions no longer followed once a reset is refused, a list that empties untold."""
        reset, subscribe = self.stream._handle_reset, self.stream._create_position_subscription

        async def its_reset(payload):
            try:
                await reset(payload)
            except Exception:
                self.corrected |= not self.stream._subscription_ready
                raise

        async def its_subscription():
            before = len(self.stream._positions)
            await subscribe()
            self.corrected |= before > 0 and not self.stream._positions

        self.stream._handle_reset, self.stream._create_position_subscription = its_reset, its_subscription

    def watched(self, function):
        """``function``, during which the service is not stopped: what is under way then goes on in one client, not in the other."""
        async def watched(*arguments):
            self.under_way += 1
            try:
                return await function(*arguments)
            finally:
                self.under_way -= 1
        return watched

    async def live(self, said):
        from src.saxo_streaming import client

        draw = self.draw
        settings = {"refresh": draw.choice((1000, 500)), "retry": draw.choice((1000, 350)), "retry_at_most": draw.choice((30_000, 1400)), "authorise": draw.choice((900_000, 47_051, 47_051))}
        environment = draw.choice(("live", "simulation"))
        self.of = {}
        stream = self.stream = client.SaxoStreamClient(
            self, ACCOUNT, CLIENT, self.on_positions if self.kind != "prices" else None, environment, self.token, settings["refresh"], settings["retry"] / 1000,
            settings["retry_at_most"] / 1000, settings["authorise"] / 1000, self.on_prices if self.kind != "positions" else None,
        )
        self.listening()
        for name in ("_connect_and_subscribe", "_handle_control_message", "_handle_info_price_subscription_update"):
            setattr(stream, name, self.watched(getattr(stream, name)))
        cleaned, asked_again, told, began = stream._cleanup_subscriptions, stream._ask_info_price_resets, stream._handle_info_price_subscription_update, [-1]

        async def cleaning():
            there = stream.connected
            await cleaned()
            self.loop.crowded |= there != stream.connected  # Python says at once that the connection is lost, Go after it asked

        def asking_again(named):
            task = stream._reset_task
            asked_again(named)
            if stream._reset_task is not task:
                began[0] = self.now()

        async def telling(reference, payload):
            # A subscription's last words, as what makes it again begins: Python's task had not yet, Go's may have, and drops them.
            self.loop.crowded |= began[0] == self.now() and reference in stream._resets_asked
            await told(reference, payload)

        stream._cleanup_subscriptions, stream._ask_info_price_resets, stream._handle_info_price_subscription_update = cleaning, asking_again, telling
        tasks = []
        if self.kind != "positions":
            await self.step("follow", self.a_choice())
        running = asyncio.create_task(stream.start())
        for _ in range(draw.choice((0, 1, 3, 5))):
            await asyncio.sleep((draw.choice((210, 5000, 21_000)) + draw.randrange(997)) / 1000)
            if self.kind != "positions" and draw.random() < 0.7:
                tasks.append(asyncio.create_task(self.step("follow", self.a_choice())))
            elif self.kind != "prices":
                await self.step("forget", draw.sample(("7001", "7002", "7003", "7005", "nothing"), draw.randint(0, 4)))
        await asyncio.sleep((draw.choice((3000, 20_000, 60_000, 120_000)) + draw.randrange(997)) / 1000)
        while self.under_way:
            await asyncio.sleep(0.137)
        self.over = True
        await self.step("stop", None)
        if draw.random() < 0.2:
            await asyncio.sleep(0.0501)
            await self.step("stop", None)
        await asyncio.gather(running, *tasks)
        ended = {"connected": stream.connected, "active": stream.active_subscription_count, "wanted": stream.desired_subscription_count,
                 "heard": 0 if stream.last_message_at is None else round((stream.last_message_at - Hurried.BEGUN) * 1000)}
        left = asyncio.all_tasks() - {asyncio.current_task()}
        for task in left:
            task.cancel()
        await asyncio.gather(*left, return_exceptions=True)
        if self.loop.crowded:
            raise Crowded
        for life in self.connections:
            for note in ("deaf", "closed", "dropped", "serving"):
                life.pop(note, None)
            life["heard"] = [one for one in life["heard"] if one[0] <= self.steps[-1]["over"]]  # a connection given up lives on
        return {
            "kind": self.kind, "environment": environment, "settings": settings, "tokens": self.tokens, "connections": self.connections,
            "steps": self.steps, "asked": self.asked, "told": self.told, "said": [[at, text.replace(f" {CLIENT_SAYS} ", " ")] for at, text in said], "ended": ended,
        }

    # What the stream does with the REST client's token.
    access_token = "first"

    def update_token(self, token):
        self.access_token = token


@answers(STREAM, "streams", count=16)
def streams(draw, count):
    """
    Streams followed for some minutes: what is asked of Saxo and when, what the service is told, and what the log says, while
    connections open or not, tell things in every shape, and end in every way. Moments are in milliseconds.
    """
    import random
    import time

    import httpx
    import websockets
    from src.saxo_streaming import client

    async def aside(function):
        await asyncio.sleep(0)  # as a thread does, it lets the others go on meanwhile
        return function()

    client_of, opened = httpx.AsyncClient, websockets.connect
    while count:
        loop = Clock()
        life = Life(random.Random(draw.random()), loop)
        life.opened = opened
        changed = (
            (asyncio, "to_thread", aside), (client, "_short_id", life.name), (websockets, "connect", life.connect), (time, "time", loop.time),
            (httpx, "AsyncClient", lambda timeout: client_of(transport=httpx.MockTransport(life.authorised))),
            (client, "TRADING_ENVIRONMENTS", {"live": {"stream": "ws://saxo"}, "simulation": {"stream": "ws://saxo", "prefix": "sim"}}),
        )
        try:
            with replaced(*changed), lines_of(CLIENT_SAYS, at=life.now) as said:
                lived = loop.run_until_complete(life.live(said))
        except Crowded:
            continue
        finally:
            loop.close()
        if life.corrected:
            continue
        yield lived
        count -= 1
