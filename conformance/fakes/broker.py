"""
A stand-in for RabbitMQ, where there is none (the Mac): what WATA asks of it, over the real protocol (AMQP 0-9-1), so
that aio-pika, pika and Go's client are all taken in.

    python -m conformance.fakes.broker [--port 5672]        # says its address: wata:wata@127.0.0.1:5672

Queues, durable or not, exclusive or not, kept to a length; the default exchange and topic ones; one message at a time
for a consumer that asks so, acknowledgements, messages given again once their consumer is lost, confirmations. CI runs
the same tests against a real RabbitMQ.
"""

import argparse
import asyncio
import collections
import itertools
import re
import time

import pamqp.body
import pamqp.commands as amqp
import pamqp.exceptions
import pamqp.frame
import pamqp.header
import pamqp.heartbeat

FRAME_MAX = 131072


class Message:
    def __init__(self, exchange: str, key: str, properties, body: bytes):
        self.exchange, self.key, self.properties, self.body = exchange, key, properties, body
        self.redelivered = False
        self.expires_at = time.monotonic() + int(properties.expiration) / 1000 if properties.expiration else None

    @property
    def expired(self) -> bool:
        return self.expires_at is not None and time.monotonic() >= self.expires_at


class Queue:
    def __init__(self, name: str, durable: bool, auto_delete: bool, owner, arguments: dict):
        self.name, self.durable, self.auto_delete, self.owner = name, durable, auto_delete, owner
        self.longest = arguments.get("x-max-length")
        self.messages: collections.deque[Message] = collections.deque()
        self.consumers: list[Consumer] = []

    def put(self, message: Message) -> None:
        self.messages.append(message)
        while self.longest is not None and len(self.messages) > self.longest:
            self.messages.popleft()
        self.serve()

    def serve(self) -> None:
        """Hands the messages to the consumers that can take one, each in its turn."""
        while self.messages:
            if self.messages[0].expired:
                self.messages.popleft()
                continue
            ready = next((consumer for consumer in self.consumers if consumer.ready), None)
            if ready is None:
                return
            self.consumers.remove(ready)
            self.consumers.append(ready)
            ready.deliver(self.messages.popleft())


class Consumer:
    def __init__(self, tag: str, queue: Queue, channel: "Channel", no_ack: bool):
        self.tag, self.queue, self.channel, self.no_ack = tag, queue, channel, no_ack

    @property
    def ready(self) -> bool:
        return self.no_ack or not self.channel.prefetch or len(self.channel.unacked) < self.channel.prefetch

    def deliver(self, message: Message) -> None:
        tag = next(self.channel.tags)
        if not self.no_ack:
            self.channel.unacked[tag] = (self.queue, message)
        self.channel.send_content(
            amqp.Basic.Deliver(self.tag, tag, message.redelivered, message.exchange, message.key), message,
        )


class Channel:
    def __init__(self, number: int, connection: "Connection"):
        self.number, self.connection = number, connection
        self.tags = itertools.count(1)
        self.unacked: dict[int, tuple[Queue, Message]] = {}
        self.consumers: dict[str, Consumer] = {}
        self.prefetch = 0
        self.confirming: itertools.count | None = None
        self.publishing = self.properties = None
        self.body = b""
        self.size = 0

    def send(self, frame) -> None:
        self.connection.send(frame, self.number)

    def send_content(self, method, message: Message) -> None:
        self.send(method)
        self.send(pamqp.header.ContentHeader(0, len(message.body), message.properties))
        for at in range(0, len(message.body), FRAME_MAX - 8):
            self.send(pamqp.body.ContentBody(message.body[at:at + FRAME_MAX - 8]))

    def close(self) -> None:
        """Its consumers go, and what they had not acknowledged is given again, first."""
        for consumer in self.consumers.values():
            consumer.queue.consumers.remove(consumer)
        given_back = list(self.unacked.values())
        self.unacked.clear()
        for queue, message in reversed(given_back):
            message.redelivered = True
            queue.messages.appendleft(message)
        for queue in {consumer.queue for consumer in self.consumers.values()}:
            if queue.auto_delete and not queue.consumers:
                self.connection.broker.queues.pop(queue.name, None)
        for queue in {queue for queue, _ in given_back}:
            queue.serve()
        self.consumers.clear()


class Refused(Exception):
    """What RabbitMQ closes a channel for."""


class Connection:
    def __init__(self, broker: "Broker", reader: asyncio.StreamReader, writer: asyncio.StreamWriter):
        self.broker, self.reader, self.writer = broker, reader, writer
        self.channels: dict[int, Channel] = {}

    def send(self, frame, channel: int = 0) -> None:
        if not self.writer.is_closing():
            self.writer.write(pamqp.frame.marshal(frame, channel))

    async def run(self) -> None:
        beat = asyncio.create_task(self._beat())
        try:
            if await self.reader.readexactly(8) != b"AMQP\x00\x00\x09\x01":
                return
            capabilities = {"publisher_confirms": True, "basic.nack": True, "consumer_cancel_notify": True, "exchange_exchange_bindings": True}
            self.send(amqp.Connection.Start(0, 9, {"product": "WATA's stand-in for RabbitMQ", "capabilities": capabilities}, "PLAIN", "en_US"))
            while True:
                head = await self.reader.readexactly(7)
                size = int.from_bytes(head[3:7], "big")
                _, number, frame = pamqp.frame.unmarshal(head + await self.reader.readexactly(size + 1))
                if not self._take(number, frame):
                    return
                await self.writer.drain()
        except (asyncio.IncompleteReadError, ConnectionError):
            pass
        finally:
            beat.cancel()
            self.gone()
            self.writer.close()

    async def _beat(self) -> None:
        while True:
            await asyncio.sleep(5)
            self.send(pamqp.heartbeat.Heartbeat())

    def gone(self) -> None:
        for channel in self.channels.values():
            channel.close()
        self.channels.clear()
        for queue in [queue for queue in self.broker.queues.values() if queue.owner is self]:
            del self.broker.queues[queue.name]
        self.broker.connections.discard(self)

    def _take(self, number: int, frame) -> bool:
        """One frame; False when it is the last."""
        if isinstance(frame, pamqp.heartbeat.Heartbeat):
            return True
        if number == 0:
            return self._of_connection(frame)
        if isinstance(frame, amqp.Channel.Open):
            self.channels[number] = Channel(number, self)
            self.send(amqp.Channel.OpenOk(), number)
            return True
        channel = self.channels.get(number)
        if channel is None:  # closed for a refusal: what its client had sent meanwhile
            return True
        try:
            self._of_channel(channel, frame)
        except Refused as e:
            code, text = e.args
            self.channels.pop(number).close()
            self.send(amqp.Channel.Close(code, text, 0, 0), number)
        return True

    def _of_connection(self, frame) -> bool:
        match frame:
            case amqp.Connection.StartOk():
                given = frame.response.encode() if isinstance(frame.response, str) else frame.response
                if given == self.broker.login:
                    self.send(amqp.Connection.Tune(2047, FRAME_MAX, 60))
                elif (frame.client_properties or {}).get("capabilities", {}).get("authentication_failure_close"):
                    self.send(amqp.Connection.Close(403, "ACCESS_REFUSED - Login was refused using authentication mechanism PLAIN.", 0, 0))
                else:
                    return False  # hung up without a word, as RabbitMQ does (after 3 s) to who did not ask to be told
            case amqp.Connection.Open():
                self.send(amqp.Connection.OpenOk())
            case amqp.Connection.Close():
                self.send(amqp.Connection.CloseOk())
                return False
            case amqp.Connection.CloseOk():
                return False
        return True

    def _of_channel(self, channel: Channel, frame) -> None:
        queues = self.broker.queues
        match frame:
            case amqp.Channel.Close():
                self.channels.pop(channel.number).close()
                channel.send(amqp.Channel.CloseOk())
            case amqp.Confirm.Select():
                channel.confirming = itertools.count(1)
                if not frame.nowait:
                    channel.send(amqp.Confirm.SelectOk())
            case amqp.Exchange.Declare():
                self.broker.exchanges.setdefault(frame.exchange, [])
                if not frame.nowait:
                    channel.send(amqp.Exchange.DeclareOk())
            case amqp.Queue.Declare():
                queue = self._declared(frame)
                if not frame.nowait:
                    channel.send(amqp.Queue.DeclareOk(queue.name, len(queue.messages), len(queue.consumers)))
            case amqp.Queue.Bind():
                self.broker.exchanges[frame.exchange].append((frame.routing_key, frame.queue))
                if not frame.nowait:
                    channel.send(amqp.Queue.BindOk())
            case amqp.Queue.Purge():
                count = len(queues[frame.queue].messages)
                queues[frame.queue].messages.clear()
                channel.send(amqp.Queue.PurgeOk(count))
            case amqp.Queue.Delete():
                queue = queues.pop(frame.queue, None)
                for consumer in queue.consumers if queue else ():
                    del consumer.channel.consumers[consumer.tag]
                    consumer.channel.send(amqp.Basic.Cancel(consumer.tag, True))
                channel.send(amqp.Queue.DeleteOk(len(queue.messages) if queue else 0))
            case amqp.Basic.Qos():
                channel.prefetch = frame.prefetch_count
                channel.send(amqp.Basic.QosOk())
            case amqp.Basic.Consume():
                queue = queues.get(frame.queue)
                if queue is None:
                    raise Refused(404, f"NOT_FOUND - no queue '{frame.queue}' in vhost '/'")
                consumer = Consumer(frame.consumer_tag or self.broker.new_name("amq.ctag-"), queue, channel, frame.no_ack)
                channel.consumers[consumer.tag] = consumer
                queue.consumers.append(consumer)
                if not frame.nowait:
                    channel.send(amqp.Basic.ConsumeOk(consumer.tag))
                queue.serve()
            case amqp.Basic.Cancel():
                consumer = channel.consumers.pop(frame.consumer_tag, None)
                if consumer is not None:
                    consumer.queue.consumers.remove(consumer)
                    if consumer.queue.auto_delete and not consumer.queue.consumers:
                        queues.pop(consumer.queue.name, None)
                channel.send(amqp.Basic.CancelOk(frame.consumer_tag))
            case amqp.Basic.Ack() | amqp.Basic.Nack() | amqp.Basic.Reject():
                self._settled(channel, frame)
            case amqp.Basic.Get():
                queue = queues[frame.queue]
                if not queue.messages:
                    channel.send(amqp.Basic.GetEmpty())
                    return
                message, tag = queue.messages.popleft(), next(channel.tags)
                if not frame.no_ack:
                    channel.unacked[tag] = (queue, message)
                channel.send_content(amqp.Basic.GetOk(tag, message.redelivered, message.exchange, message.key, len(queue.messages)), message)
            case amqp.Basic.Publish():
                channel.publishing, channel.body = frame, b""
            case pamqp.header.ContentHeader():
                channel.properties, channel.size = frame.properties, frame.body_size
                if not channel.size:
                    self._published(channel)
            case pamqp.body.ContentBody():
                channel.body += frame.value
                if len(channel.body) >= channel.size:
                    self._published(channel)

    def _declared(self, frame) -> Queue:
        queues, arguments = self.broker.queues, frame.arguments or {}
        queue = queues.get(frame.queue)
        if queue is None:
            if frame.passive:
                raise Refused(404, f"NOT_FOUND - no queue '{frame.queue}' in vhost '/'")
            name = frame.queue or self.broker.new_name("amq.gen-")
            queue = queues[name] = Queue(name, frame.durable, frame.auto_delete, self if frame.exclusive else None, arguments)
        elif not frame.passive and queue.durable != frame.durable:
            raise Refused(406, f"PRECONDITION_FAILED - inequivalent arg 'durable' for queue '{frame.queue}' in vhost '/': "
                               f"received '{str(frame.durable).lower()}' but current is '{str(queue.durable).lower()}'")
        elif queue.owner not in (None, self):
            raise Refused(405, f"RESOURCE_LOCKED - cannot obtain exclusive access to locked queue '{frame.queue}' in vhost '/'")
        return queue

    def _settled(self, channel: Channel, frame) -> None:
        tags = [tag for tag in channel.unacked if tag <= frame.delivery_tag] if getattr(frame, "multiple", False) else [frame.delivery_tag]
        given_back = not isinstance(frame, amqp.Basic.Ack) and frame.requeue
        for tag in reversed(tags):
            queue, message = channel.unacked.pop(tag)
            if given_back:
                message.redelivered = True
                queue.messages.appendleft(message)
            queue.serve()
        for consumer in channel.consumers.values():
            consumer.queue.serve()

    def _published(self, channel: Channel) -> None:
        method = channel.publishing
        message = Message(method.exchange, method.routing_key, channel.properties, channel.body)
        channel.publishing, channel.body = None, b""
        taken = self.broker.route(message)
        if not taken and method.mandatory:
            channel.send_content(amqp.Basic.Return(312, "NO_ROUTE", method.exchange, method.routing_key), message)
        if channel.confirming is not None:
            channel.send(amqp.Basic.Ack(next(channel.confirming)))


class Broker:
    """The stand-in: ``queues`` and ``published`` say what it holds and what it was sent."""

    def __init__(self, user: str = "wata", password: str = "wata"):
        self.user, self.password = user, password
        self.login = f"\0{user}\0{password}".encode()
        self.queues: dict[str, Queue] = {}
        self.exchanges: dict[str, list[tuple[str, str]]] = {}
        self.published: list[Message] = []
        self.connections: set[Connection] = set()
        self._names = itertools.count(1)
        self._server: asyncio.Server | None = None

    def new_name(self, prefix: str) -> str:
        return f"{prefix}{next(self._names)}"

    async def start(self, port: int = 0) -> int:
        self._server = await asyncio.start_server(self._connected, "127.0.0.1", port)
        return self._server.sockets[0].getsockname()[1]

    async def _connected(self, reader, writer) -> None:
        connection = Connection(self, reader, writer)
        self.connections.add(connection)
        await connection.run()

    def cut(self) -> None:
        """Every connection lost at once, the queues kept."""
        for connection in list(self.connections):
            connection.gone()
            connection.writer.transport.abort()

    async def stop(self) -> None:
        self._server.close()
        self.cut()

    def route(self, message: Message) -> bool:
        """Puts a message in the queues it is for; whether there was one."""
        self.published.append(message)
        if not message.exchange:
            names = {message.key} & set(self.queues)
        else:
            names = {name for pattern, name in self.exchanges[message.exchange] if name in self.queues and _matches(pattern, message.key)}
        for name in names:
            self.queues[name].put(message)
        return bool(names)


def _matches(pattern: str, key: str) -> bool:
    """A topic's pattern: * is one word, # any number of them."""
    words = [r"[^.]+" if word == "*" else r".*" if word == "#" else re.escape(word) for word in pattern.split(".")]
    return re.fullmatch(r"\.".join(words).replace(r"\..*", r"(\..*)?").replace(r".*\.", r"(.*\.)?"), key) is not None


async def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    parser.add_argument("--port", type=int, default=0)
    broker = Broker()
    port = await broker.start(parser.parse_args().port)
    print(f"{broker.user}:{broker.password}@127.0.0.1:{port}", flush=True)
    await asyncio.Event().wait()


if __name__ == "__main__":
    asyncio.run(main())
