"""The queues of the tests' RabbitMQ, looked at from outside: what is in them, who reads them."""

import contextlib

import pika

# Whoever names a queue must say the same of it, or is refused.
DURABLE = {"telegram_channel": False, "trading-ops": True}


class Queues:
    """``address`` is the variable's, WATA_TEST_RABBITMQ: user:password@host, with a port or not."""

    def __init__(self, address: str):
        login, _, host = address.rpartition("@")
        name, _, port = host.partition(":")
        self._settings = pika.ConnectionParameters(host=name, port=int(port or 5672), credentials=pika.PlainCredentials(*login.split(":", 1)))

    @contextlib.contextmanager
    def _channel(self):
        connection = pika.BlockingConnection(self._settings)
        try:
            yield connection.channel()
        finally:
            connection.close()

    def _declared(self, channel, queue: str):
        return channel.queue_declare(queue=queue, durable=DURABLE[queue]).method

    def put(self, queue: str, *items: bytes) -> None:
        with self._channel() as channel:
            self._declared(channel, queue)
            for item in items:
                channel.basic_publish(exchange="", routing_key=queue, body=item)

    def tell(self, exchange: str, key: str, body: bytes) -> None:
        """Sent to whoever follows a topic exchange, and gone when nobody does."""
        with self._channel() as channel:
            channel.exchange_declare(exchange, "topic", durable=False)
            channel.basic_publish(exchange, key, body)

    def waiting(self, queue: str) -> int:
        """How many are there that nobody was given."""
        with self._channel() as channel:
            return self._declared(channel, queue).message_count

    def readers(self, queue: str) -> int:
        """How many programs read it: what the admin's health looks at."""
        with self._channel() as channel:
            return self._declared(channel, queue).consumer_count

    def taken(self, queue: str) -> list[tuple[bytes, int | None]]:
        """What is there, taken out: each body, and its delivery mode (2: kept over a restart of RabbitMQ)."""
        found = []
        with self._channel() as channel:
            self._declared(channel, queue)
            while True:
                got, properties, body = channel.basic_get(queue=queue, auto_ack=True)
                if got is None:
                    return found
                found.append((body, properties.delivery_mode))
