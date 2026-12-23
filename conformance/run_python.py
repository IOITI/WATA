"""
A service's Python entry, run as its container runs it (python -u src/<service>/__init__.py), its HTTP server on the
port the tests give: python -m conformance.run_python src/web_server/__init__.py 40123

What the Python cannot be told by its configuration is arranged around it here, src/ left as it is: where Telegram's Bot
API is (WATA_TELEGRAM_API, which the Go reads itself), where Saxo is (WATA_TEST_SAXO, which the Go reads when it is built
with the tag conformance), and the port of a RabbitMQ named ``host:port``.
"""

import os
import re
import runpy
import sys

import uvicorn

TELEGRAM = "https://api.telegram.org"


def lead_to_telegram(address: str) -> None:
    """Every request to Telegram's Bot API goes to ``address``, whichever library makes it."""
    import httpx
    import requests

    def led(request):
        return lambda self, method, url, *more, **settings: request(self, method, str(url).replace(TELEGRAM, address, 1), *more, **settings)

    for client in (requests.Session, httpx.Client, httpx.AsyncClient):
        client.request = led(client.request)


def lead_to_saxo(address: str) -> None:
    """Saxo's login, its gateway and its streams are at ``address``, each under its own paths."""
    import websockets

    from src.saxo_authen.endpoints import ENDPOINTS
    from src.saxo_openapi.async_client import TRADING_ENVIRONMENTS

    for environment in ENDPOINTS:
        ENDPOINTS[environment].update(authorize=f"{address}/authorize", token=f"{address}/token")
        TRADING_ENVIRONMENTS[environment].update(api=address, stream=address)
    connect = websockets.connect
    websockets.connect = lambda at, **settings: connect(at.replace("http://", "ws://", 1), **settings)


def with_ports_in_names() -> None:
    """
    pika takes a host and a port apart, where aio-pika and the Go read them in one name; and the admin asks RabbitMQ how
    its queues are on another port of that host.
    """
    import httpx
    import pika

    request = httpx.AsyncClient.request
    httpx.AsyncClient.request = lambda self, method, url, *more, **settings: request(
        self, method, re.sub(r"^(http://[^:/]+):\d+(:15672/)", r"\1\2", str(url)), *more, **settings)

    parameters = pika.ConnectionParameters

    def named(host="localhost", **settings):
        name, _, port = str(host).partition(":")
        return parameters(host=name, **({"port": int(port)} if port else {}), **settings)

    pika.ConnectionParameters = named


def main() -> None:
    entry, port = sys.argv[1], int(sys.argv[2])
    serve = uvicorn.run
    uvicorn.run = lambda app, **settings: serve(app, **{**settings, "host": "127.0.0.1", "port": port})
    if os.environ.get("WATA_TELEGRAM_API"):
        lead_to_telegram(os.environ["WATA_TELEGRAM_API"])
    if os.environ.get("WATA_TEST_SAXO"):
        lead_to_saxo(os.environ["WATA_TEST_SAXO"])
    with_ports_in_names()
    sys.argv, sys.path[0] = [entry], os.path.dirname(os.path.abspath(entry))
    runpy.run_path(entry, run_name="__main__")


if __name__ == "__main__":
    main()
