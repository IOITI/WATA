"""What the tests start stays on this machine (conformance/here.py), and what it starts in its turn."""

import socket
import subprocess
import sys

import pytest

from conformance.here import held_here

ASKS = """
import socket, subprocess, sys
try:
    socket.create_connection((sys.argv[1], int(sys.argv[2])), 2).close()
    print("answered", flush=True)
except OSError as why:
    print(why.strerror or why, flush=True)
if len(sys.argv) > 3:
    subprocess.run([sys.executable, "-c", *sys.argv[3:]])
"""


@pytest.mark.skipif(sys.platform != "darwin", reason="only macOS has a way to hold a program here")
def test_a_program_reaches_this_machine_and_no_other():
    beyond = ("192.0.2.1", "443")  # an address that is nobody's
    with socket.create_server(("127.0.0.1", 0)) as here:
        port = str(here.getsockname()[1])
        for asked in (("127.0.0.1", port), beyond):
            command = [sys.executable, "-c", ASKS, *asked, ASKS, *beyond]
            said = subprocess.run(held_here(command), capture_output=True, text=True, timeout=30).stdout.splitlines()
            assert said == ["answered" if asked != beyond else "Operation not permitted", "Operation not permitted"]
