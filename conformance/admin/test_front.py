"""
The front (``wata-admin --both``) with a stand-in in the Python console's place, which answers and does nothing: whatever
is done then is the Go console's, which must be nothing. And what the front owes its operator whatever is behind it: the
caller said as the Python would know them, the child's end, the stop.
"""

import asyncio
import json
import os
import re
import stat
import sys
import textwrap
import threading
import time
import uuid

import asyncpg
import httpx
import pytest

from conformance.admin import world
from conformance.conftest import needed
from conformance.fakes.scripted import Scripted
from conformance.fakes.telegram import Telegram
from conformance.harness import ROOT, Place, Runtime, until

STAND_IN = textwrap.dedent('''
    import http.server, json, os, signal, sys, threading, time

    class Handler(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            if self.path == "/api/die":
                os._exit(7)
            if self.path == "/api/slow":
                time.sleep(1.5)
            body = json.dumps(dict(self.headers) if self.path == "/api/headers" else {}).encode()
            self.send_response(200)
            self.send_header("content-type", "application/json")
            self.send_header("content-length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def log_message(self, *_):
            pass

    class Server(http.server.ThreadingHTTPServer):
        daemon_threads = False

        def server_bind(self):
            self.socket.bind(self.server_address)

    server = Server(("127.0.0.1", int(sys.argv[1])), Handler)

    def stop(*_):
        def end():
            server.shutdown()
        threading.Thread(target=end).start()

    signal.signal(signal.SIGTERM, stop)
    server.serve_forever()
    server.server_close()
''')


class Front:
    def __init__(self, folder, programs, *, proxies=("127.0.0.1",), read_only=False):
        postgres = needed("WATA_TEST_POSTGRES_DSN")
        self.broker = None
        self.place = Place(Runtime("front", programs), os.path.join(folder, "front_"), postgres, "wata:wata@127.0.0.1:1")
        self.fakes = [Scripted(world.web_server), Scripted(world.watchlist), Telegram(world.BOT, world.CHAT)]
        for fake in self.fakes:
            fake.__enter__()
        self.web_server, self.watchlist, self.telegram = self.fakes
        self.role = None
        self.place.tables()
        world.made(self.place)
        changes = {**world.settings(self), "admin.trusted_proxy_hosts": list(proxies)}
        if read_only:
            self.role = f"wata_front_{uuid.uuid4().hex[:10]}"
            self.place.sql(f'CREATE ROLE "{self.role}" LOGIN')
            self.place.sql(f'GRANT USAGE ON SCHEMA "{self.place.schema}" TO "{self.role}"')
            self.place.sql(f'GRANT SELECT ON ALL TABLES IN SCHEMA "{self.place.schema}" TO "{self.role}"')
            changes["postgresql.dsn"] = re.sub(r"//[^@]*@", f"//{self.role}:@", self.place.config["postgresql"]["dsn"])
        script = os.path.join(folder, "stand_in.py")
        with open(script, "w", encoding="utf-8") as written:
            written.write(STAND_IN)
        self.compared = os.path.join(self.place.folder, "var", "lib", "admin", "compared")
        os.makedirs(self.compared, exist_ok=True)
        if read_only:
            self.writable(False)
        environment = {**self.telegram.environment, "WATA_TEST_ADMIN_PYTHON": f"{sys.executable}\n-u\n{script}\n{{port}}"}
        self.service = self.place.start("admin", changes=changes, environment=environment).listening()
        self.http = httpx.Client(base_url=self.service.url, timeout=30)

    def folders(self):
        for root, folders, files in os.walk(os.path.join(self.place.folder, "var")):
            folders[:] = [name for name in folders if os.path.join(root, name) != self.compared]
            yield root, files

    def writable(self, yes: bool) -> None:
        for root, files in self.folders():
            for path in [root, *(os.path.join(root, name) for name in files)]:
                mode = stat.S_IMODE(os.stat(path).st_mode)
                os.chmod(path, mode | stat.S_IWUSR if yes else mode & ~0o222)

    def snapshot(self) -> dict:
        return {path: (os.stat(path).st_size, os.stat(path).st_mtime_ns)
                for root, files in self.folders() for path in [root, *(os.path.join(root, name) for name in files)]}

    def close(self) -> None:
        self.writable(True)
        self.service.stop()  # killed, it would leave its stand-in behind
        self.place.close()
        if self.role:
            self.place.sql(f'DROP ROLE "{self.role}"')
        for fake in self.fakes:
            fake.__exit__()


@pytest.fixture
def front(programs, tmp_path):
    made = []

    def make(**options):
        made.append(Front(str(tmp_path), programs, **options))
        return made[-1]

    yield make
    for one in made:
        one.close()


def reads() -> list[str]:
    """Every read the front compares, with a made-up name where the path has one."""
    with open(os.path.join(ROOT, "internal", "admin", "front", "reads.go"), encoding="utf-8") as source:
        listed = re.findall(r'\{path: "(/api/[^"]+)"(?!, not)', source.read())
    return [re.sub(r"\{[^}]+\}", "x", path) for path in listed]


def test_the_console_behind_acts_on_nothing(front):
    one = front(read_only=True)
    with pytest.raises(asyncpg.InsufficientPrivilegeError):
        async def write():
            connection = await asyncpg.connect(needed("WATA_TEST_POSTGRES_DSN"), server_settings={"search_path": one.place.schema})
            try:
                await connection.execute(f'SET ROLE "{one.role}"')
                await connection.execute("DELETE FROM service_heartbeat")
            finally:
                await connection.close()

        asyncio.run(write())
    before, asked = one.snapshot(), reads()
    assert len(asked) > 60, asked
    for path in asked:
        assert one.http.get(path).status_code == 200, path
        time.sleep(0.05)
    time.sleep(2)
    one.service.stop()
    with open(os.path.join(one.compared, "reads.json"), encoding="utf-8") as written:
        found = json.load(written)
    counted = sum(route["asked"] + route["dropped"] for route in found.values())
    assert counted >= len(asked) - 2, (counted, len(asked))
    assert one.snapshot() == before
    assert [fake.asked for fake in (one.web_server, one.watchlist, one.telegram)] == [[], [], []], "a service was asked"
    out = one.service.output()
    assert not re.search("permission denied|read-only|read only", out), out[-3000:]


@pytest.mark.parametrize("proxies, sent, known", [
    (["127.0.0.1"], {"X-Forwarded-For": "203.0.113.9"}, "203.0.113.9"),
    (["127.0.0.1"], {"X-Forwarded-For": "198.51.100.1, 203.0.113.9"}, "203.0.113.9"),
    (["127.0.0.1"], {}, "127.0.0.1"),
    (["traefik"], {"X-Forwarded-For": "203.0.113.9"}, "127.0.0.1"),
])
def test_the_caller_is_who_the_python_would_know(front, proxies, sent, known):
    one = front(proxies=proxies)
    got = one.http.get("/api/headers", headers=sent).json()
    assert {name.lower(): value for name, value in got.items()}["x-forwarded-for"] == known


def test_the_childs_end_is_the_fronts(front):
    one = front()
    with pytest.raises(httpx.HTTPError):
        one.http.get("/api/die").raise_for_status()
    assert one.service.process.wait(15) == 7
    with pytest.raises(httpx.TransportError):
        one.http.get("/api/headers")


def test_a_stop_waits_for_what_the_python_is_answering(front):
    one, got = front(), []
    asking = threading.Thread(target=lambda: got.append(one.http.get("/api/slow").status_code))
    asking.start()
    time.sleep(0.4)
    code, took = one.service.stop()
    asking.join(10)
    assert (code, got) == (0, [200]) and 0.5 < took < 6, (code, got, took)
