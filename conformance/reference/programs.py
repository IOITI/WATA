"""What ``internal/program`` must answer: how often a service says that it is alive, and how long it may say nothing."""

from conformance.reference import answers


@answers("internal/program", "heartbeat", count=1)
def heartbeat(draw, count):
    from src import heartbeat as kept

    yield {"every": kept.HEARTBEAT_INTERVAL_SECONDS, "within": kept.HEARTBEAT_DB_TIMEOUT_SECONDS, "silent": kept.HEARTBEAT_STALE_SECONDS}
