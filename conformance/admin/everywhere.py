"""
Every page of the console that names nothing, asked in each of the worlds the tests make: that a page can be read is then held
wherever there is a service, a rule or a run to say something of, and not only where a test thought of it.
"""

# Left out: the events, a stream; what asks something of LuxAlgo or of the Claude API; the two addresses a sign-in comes back to.
PAGES = (
    "/api/agent", "/api/agent/artefacts", "/api/agent/conversations", "/api/agent/memory", "/api/agent/memory/history", "/api/agent/queue", "/api/agent/routines",
    "/api/agent/routines/templates", "/api/agent/verdicts", "/api/audit", "/api/backtests", "/api/backtests/configurations", "/api/backtests/execution",
    "/api/backtests/options", "/api/backtests/paper", "/api/backtests/paper/live", "/api/backtests/remake", "/api/backtests/research", "/api/backtests/turbo-model",
    "/api/config", "/api/config/backups", "/api/config/catalog", "/api/config/history", "/api/credentials", "/api/data/assets", "/api/data/providers",
    "/api/data/providers/capital", "/api/data/providers/capital/config", "/api/data/providers/dukascopy", "/api/data/providers/dukascopy/coverage",
    "/api/data/providers/dukascopy/instruments", "/api/data/providers/saxo", "/api/data/providers/saxo/availability", "/api/data/providers/saxo/config", "/api/docs", "/api/docs/search?q=exits", "/api/edge-watch",
    "/api/edge-watch/live", "/api/execution", "/api/execution-timing", "/api/exits", "/api/journal", "/api/logs", "/api/luxalgo/compat", "/api/luxalgo/known",
    "/api/luxalgo/status", "/api/market-calendar", "/api/market-days", "/api/market-days/calibration", "/api/market-days/causes",
    "/api/market-days/notes", "/api/market-days/settings", "/api/market-days/today", "/api/mcp", "/api/orders", "/api/overview", "/api/performance", "/api/positions", "/api/report", "/api/research/experiments",
    "/api/research/forward", "/api/session", "/api/signals", "/api/system/disk", "/api/system/disk/cleanups", "/api/system/health", "/api/system/release",
    "/api/system/saxo", "/api/system/services", "/api/ta/engine", "/api/ta/history?epic=US100", "/api/ta/monitor", "/api/ta/monitor/now", "/api/ta/rule-checks",
    "/api/ta/rules", "/api/ta/scripts", "/api/ta/signals", "/api/watchlist",
)


def wrong(bench, without=()) -> list[str]:
    """The pages that do not answer as they should, and how; ``without`` are those a world does not ask."""
    found = []
    for page in PAGES:
        if page not in without:
            try:
                bench.get(page, status=None)
            except AssertionError as different:
                found.append(str(different)[:1500])
    return found
