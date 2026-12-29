"""What the tests start stays on this machine."""

import sys

# What macOS lets a program do that is held here: anything, but to connect beyond this machine.
_HERE_ALONE = """(version 1) (allow default)
(deny network-outbound) (allow network-outbound (remote ip "localhost:*") (remote unix-socket))"""


def held_here(command) -> list[str]:
    """
    The command of a program of WATA, for a test to start: the system refuses what it asks beyond this machine, and what the
    programs it starts ask, whatever addresses they hold. Only macOS has a way to at hand. The CI's machines, which hold nothing
    of anybody's, run it as it is.
    """
    return ["/usr/bin/sandbox-exec", "-p", _HERE_ALONE, *command] if sys.platform == "darwin" else list(command)
