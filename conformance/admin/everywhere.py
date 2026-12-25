"""
Every page of the console that names nothing, asked in each of the worlds the tests make: what a page says of a service, a
rule or a run is then held wherever there is one, and not only where a test thought of it.
"""

import time

# What the consoles do behind their pages as they start is given this long to be done: the session under way is kept a
# minute as it was first read, whatever was computed since.
SETTLES = 75
# What each side has by itself, and what counts up to now, whatever the page.
OWN = ("revision", "run_id", "paper_run_id", "bytes")
NEAR = ("version", "detail", "seconds", "age_hours", "days_to_critical", "uptime_seconds")
# What the Go says otherwise on purpose (docs/go-port/README.md), by page: the best a day stood at is that of the order in which
# its trades closed, Python's that of the order in which its table gives them. test_trading.py holds it where they are the same.
CORRECTED = {"/api/report": ("best",)}

# Left out: the events, a stream; what asks something of LuxAlgo or of the Claude API; the two addresses a sign-in comes back to.
PAGES = (
    "/api/agent", "/api/agent/artefacts", "/api/agent/conversations", "/api/agent/memory", "/api/agent/memory/history", "/api/agent/queue", "/api/agent/routines",
    "/api/agent/routines/templates", "/api/agent/verdicts", "/api/audit", "/api/backtests", "/api/backtests/configurations", "/api/backtests/execution",
    "/api/backtests/options", "/api/backtests/paper", "/api/backtests/paper/live", "/api/backtests/remake", "/api/backtests/research", "/api/backtests/turbo-model",
    "/api/config", "/api/config/backups", "/api/config/catalog", "/api/config/history", "/api/credentials", "/api/data/assets", "/api/data/providers",
    "/api/data/providers/capital", "/api/data/providers/capital/config", "/api/data/providers/dukascopy", "/api/data/providers/dukascopy/coverage",
    "/api/data/providers/dukascopy/instruments", "/api/data/providers/saxo", "/api/data/providers/saxo/availability", "/api/data/providers/saxo/config", "/api/edge-watch",
    "/api/edge-watch/live", "/api/execution", "/api/execution-timing", "/api/exits", "/api/journal", "/api/logs", "/api/luxalgo/compat", "/api/luxalgo/known",
    "/api/luxalgo/status", "/api/market-calendar", "/api/market-days", "/api/market-days/calibration", "/api/market-days/notes", "/api/market-days/settings",
    "/api/market-days/today", "/api/mcp", "/api/orders", "/api/overview", "/api/performance", "/api/positions", "/api/report", "/api/research/experiments",
    "/api/research/forward", "/api/session", "/api/signals", "/api/system/disk", "/api/system/disk/cleanups", "/api/system/health", "/api/system/release",
    "/api/system/saxo", "/api/system/services", "/api/ta/engine", "/api/ta/history?epic=US100", "/api/ta/monitor", "/api/ta/monitor/now", "/api/ta/rule-checks",
    "/api/ta/rules", "/api/ta/scripts", "/api/ta/signals", "/api/watchlist",
)


def parted(bench, without=()) -> list[str]:
    """The pages that differ, and how, once what may settle has; ``without`` are those a world does not ask."""
    end, left = time.monotonic() + SETTLES, dict.fromkeys((page for page in PAGES if page not in without), "")
    while left and time.monotonic() < end:
        for page in tuple(left):
            try:
                bench.get(page, status=None, own=OWN + CORRECTED.get(page, ()), near=NEAR)
                del left[page]
            except AssertionError as different:
                left[page] = str(different)[:1500]
        time.sleep(0.2 if left else 0)
    return list(left.values())
