"""
A service's Python entry, run as its container runs it (python -u src/<service>/__init__.py), its HTTP server on the
port the tests give: python -m conformance.run_python src/web_server/__init__.py 40123

What the Python cannot be told by its configuration is arranged around it here, src/ left as it is: where Telegram's Bot
API is (WATA_TELEGRAM_API), where the control service finds Docker and writes its log (WATA_CONTROL_DOCKER_SOCKET and
WATA_CONTROL_LOG_FILE); where Capital.com, Saxo and LuxAlgo are (WATA_CAPITAL_API, WATA_TEST_SAXO and WATA_LUXALGO_API,
which the Go reads when it is built with the tag conformance), and likewise the admin's control service, the file of its
token, and the folder that the admin shares with watadeploy (WATA_TEST_CONTROL, WATA_TEST_CONTROL_TOKEN and
WATA_TEST_RELEASES); where the admin keeps the signal rules (WATA_TA_DIR, which the Go reads too); then the port of a RabbitMQ named ``host:port``, the folder that the image's /app is, the
calendars, and the moment it is. Whatever it asks beyond this machine is refused. A command is run the same way, on a port it does not use, its
arguments after it.
"""

import os
import re
import runpy
import sys
import urllib.parse

import uvicorn

from conformance import calendars
from conformance.fakes import clock
from conformance.here import stay_here

TELEGRAM = "https://api.telegram.org"


def lead_to_telegram(address: str) -> None:
    """Every request to Telegram's Bot API goes to ``address``, whichever library makes it."""
    import httpx
    import requests

    def led(request):
        return lambda self, method, url, *more, **settings: request(self, method, str(url).replace(TELEGRAM, address, 1), *more, **settings)

    for client in (requests.Session, httpx.Client, httpx.AsyncClient):
        client.request = led(client.request)


def lead_to_capital(address: str) -> None:
    """Both kinds of accounts of Capital.com are at ``address``."""
    from src.capital_feed import settings

    settings.REST_URLS.update(dict.fromkeys(settings.REST_URLS, address))


def lead_to_luxalgo(address: str) -> None:
    """Every request to one of LuxAlgo's hosts goes to ``address``, its path kept, whichever library makes it."""
    import httpx
    import httpx2

    at = urllib.parse.urlsplit(address)

    def led(send):
        async def sent(transport, request):
            if request.url.host.endswith(".luxalgo.com"):
                request.url = request.url.copy_with(scheme=at.scheme, host=at.hostname, port=at.port)
                request.headers["host"] = at.netloc
            return await send(transport, request)

        return sent

    for library in (httpx, httpx2):
        library.AsyncHTTPTransport.handle_async_request = led(library.AsyncHTTPTransport.handle_async_request)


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


def with_the_disk_sampled_here() -> None:
    """The scheduler and the admin read the newest sample of the disk in /app/var/lib/disk: in the folder they are run from."""
    if os.environ.get("WATA_DISK_PATH"):  # the admin of a test that says where its samples are
        return
    from src.disk import files

    files.LATEST = os.path.join(os.getcwd(), "var", "lib", "disk", files.LATEST)  # whole: what it is joined to is dropped


def lead_to_docker(socket: str, log: str) -> None:
    """The control service, which reads no configuration, asks the Docker at ``socket`` and writes its log in ``log``."""
    import logging.handlers

    from src.service_control import LOG_FILE, docker

    docker.Docker.__init__.__defaults__ = (None, socket)
    handler, makedirs = logging.handlers.RotatingFileHandler, os.makedirs
    logging.handlers.RotatingFileHandler = lambda path, **settings: handler(log if path == LOG_FILE else path, **settings)
    os.makedirs = lambda path, *more, **settings: makedirs(os.path.dirname(log) if path == os.path.dirname(LOG_FILE) else path, *more, **settings)


def with_the_rules_of(folder: str) -> None:
    """The TA engine reads the signal rules in /app/var/lib/ta, which no setting names: they are in ``folder``."""
    import dataclasses

    from src.ta_engine.settings import TaEngineSettings

    read = TaEngineSettings.from_config
    TaEngineSettings.from_config = lambda config: dataclasses.replace(read(config), rules_path=folder)


def lead_to_control(address: str, token: str) -> None:
    """The admin asks the control service at ``address``, with the token that the file ``token`` holds."""
    from src.admin.service_control import ServiceControl

    ServiceControl.__init__.__defaults__ = (address, token, *ServiceControl.__init__.__defaults__[2:])


def with_the_releases_of(folder: str) -> None:
    """The admin reads what watadeploy says, and leaves its requests, in /app/var/lib, which no setting names: in ``folder``."""
    from src.admin.release import Release

    Release.__init__.__defaults__ = tuple(path.replace("/app/var/lib", folder, 1) for path in Release.__init__.__defaults__)


def main() -> None:
    entry, port = sys.argv[1], int(sys.argv[2])
    stay_here()
    if os.environ.get(clock.VARIABLE):
        clock.lead(os.environ[clock.VARIABLE])
    serve = uvicorn.run
    uvicorn.run = lambda app, **settings: serve(app, **{**settings, "host": "127.0.0.1", "port": port})
    if os.environ.get("WATA_TELEGRAM_API"):
        lead_to_telegram(os.environ["WATA_TELEGRAM_API"])
    if os.environ.get("WATA_CAPITAL_API"):
        lead_to_capital(os.environ["WATA_CAPITAL_API"])
    if os.environ.get("WATA_CONTROL_DOCKER_SOCKET"):
        lead_to_docker(os.environ["WATA_CONTROL_DOCKER_SOCKET"], os.environ["WATA_CONTROL_LOG_FILE"])
    if os.environ.get("WATA_TEST_SAXO"):
        lead_to_saxo(os.environ["WATA_TEST_SAXO"])
    if os.environ.get("WATA_TA_DIR"):
        with_the_rules_of(os.environ["WATA_TA_DIR"])
    if os.environ.get("WATA_LUXALGO_API"):
        lead_to_luxalgo(os.environ["WATA_LUXALGO_API"])
    if os.environ.get("WATA_TEST_CONTROL"):
        lead_to_control(os.environ["WATA_TEST_CONTROL"], os.environ["WATA_TEST_CONTROL_TOKEN"])
    if os.environ.get("WATA_TEST_RELEASES"):
        with_the_releases_of(os.environ["WATA_TEST_RELEASES"])
    with_ports_in_names()
    with_the_disk_sampled_here()
    calendars.read_the_gos()
    sys.argv, sys.path[0] = [entry, *sys.argv[3:]], os.path.dirname(os.path.abspath(entry))
    runpy.run_path(entry, run_name="__main__")


if __name__ == "__main__":
    main()
