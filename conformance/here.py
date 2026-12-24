"""What is run to compare the two languages stays on this machine."""

import contextlib
import ipaddress
import sys

# What macOS lets a program do that is held here: anything, but to connect beyond this machine.
_HERE_ALONE = """(version 1) (allow default)
(deny network-outbound) (allow network-outbound (remote ip "localhost:*") (remote unix-socket))"""


def held_here(command) -> list[str]:
    """
    The command of a program of WATA, in either language, for a test to start: the system refuses what it asks beyond this
    machine, and what the programs it starts ask, whatever addresses they hold. Only macOS has a way to at hand. The CI's
    machines, which hold nothing of anybody's, run it as it is.
    """
    return ["/usr/bin/sandbox-exec", "-p", _HERE_ALONE, *command] if sys.platform == "darwin" else list(command)


def stay_here() -> list[str]:
    """
    From now on nothing this program does reaches beyond this machine: WATA's code knows where the real services are, and
    what a test leaves running may ask them. Gives the names and addresses refused, a list that grows.
    """
    refused = []

    def allow(host) -> None:
        host = host.decode() if isinstance(host, bytes) else host
        if host in (None, "", "localhost"):
            return
        with contextlib.suppress(ValueError):  # a name, which is that of another machine
            if ipaddress.ip_address(host).is_loopback:
                return
        if not host.endswith((".invalid", ".test", ".example")):  # names that are nobody's, looked up in vain on purpose
            refused.append(host)
        raise OSError(f"{host} is beyond this machine")

    def look(event, what):
        if event in ("socket.connect", "socket.sendto", "socket.sendmsg"):
            allow(what[1][0] if isinstance(what[1], tuple) else None)
        elif event in ("socket.getaddrinfo", "socket.gethostbyname"):
            allow(what[0])

    sys.addaudithook(look)
    with contextlib.suppress(ImportError):
        import uvloop

        # Which looks names up and connects without Python knowing.
        look_up, connect = uvloop.Loop.getaddrinfo, uvloop.Loop.create_connection

        async def getaddrinfo(self, host, port, **settings):
            allow(host)
            return await look_up(self, host, port, **settings)

        async def create_connection(self, protocol_factory, host=None, port=None, **settings):
            allow(host)
            return await connect(self, protocol_factory, host, port, **settings)

        uvloop.Loop.getaddrinfo, uvloop.Loop.create_connection = getaddrinfo, create_connection
    return refused
