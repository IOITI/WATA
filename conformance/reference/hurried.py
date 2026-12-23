"""
A clock that goes straight to the next thing to do: hours of a service's waits asked about in no time, and the connections
it makes meanwhile, in memory.
"""

import asyncio
from concurrent.futures import Future, ThreadPoolExecutor


class Inline(ThreadPoolExecutor):
    """What it is given is done at once, by whoever gives it: no thread the clock would not wait for."""

    def submit(self, do, /, *arguments, **named):
        done = Future()
        try:
            done.set_result(do(*arguments, **named))
        except Exception as e:
            done.set_exception(e)
        return done


class Hurried(asyncio.SelectorEventLoop):
    """
    An event loop whose time() is only ever that of its next timer, or a little after when timers are to be ``late``, as
    they are. What is to be asked of must take its clock from it.
    """

    def __init__(self, late: float = 0.0):
        super().__init__()
        self.set_default_executor(Inline())
        self._now, self._late = 0.0, late
        self.connects = None  # what makes a connection of a protocol's factory: nothing reaches the network

    def time(self) -> float:
        return self._now

    def _run_once(self):
        waiting = [timer.when() for timer in self._scheduled if not timer.cancelled()]
        if waiting and not self._ready:
            self._now = max(self._now, min(waiting) + self._late)
        super()._run_once()

    async def create_connection(self, factory, host=None, port=None, **_):
        return self.connects(factory)


def hurried(main, *, late: float = 0.0):
    """What ``main(loop)`` gives, run on such a loop."""
    loop = Hurried(late)
    try:
        return loop.run_until_complete(main(loop))
    finally:
        loop.run_until_complete(loop.shutdown_asyncgens())
        loop.close()


class Line(asyncio.Transport):
    """The client's end of a connection in memory. What it writes is given to ``heard``, None once it has hung up."""

    def __init__(self, loop, protocol, heard):
        super().__init__()
        self._loop, self._protocol, self._heard, self._over = loop, protocol, heard, False
        protocol.connection_made(self)

    def write(self, data):
        self._loop.call_soon(self._heard, bytes(data))

    def close(self):
        if not self._over:
            self._over = True
            self._loop.call_soon(self._heard, None)
            self._loop.call_soon(self._protocol.connection_lost, None)

    abort = close

    def can_write_eof(self):
        return False  # as one that is encrypted

    def is_closing(self):
        return self._over

    def set_write_buffer_limits(self, high=None, low=None):
        pass

    def gives(self, data: bytes):
        """What the other end says; nothing at all when it hangs up."""
        def given():
            if self._over:
                return
            if data:
                self._protocol.data_received(data)
            elif not self._protocol.eof_received():
                self.close()
        self._loop.call_soon(given)
