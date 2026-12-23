"""The console's frame: ``internal/admin``."""

import json

from conformance.reference import answers
from conformance.reference.web import described


@answers("internal/admin", "routes", count=1)
def routes(draw, count):
    """Every route of the console, with what it takes."""
    from fastapi import FastAPI

    from src.admin import app as console

    app = FastAPI()
    for name in ("session", "saxo", "trading", "system", "disk", "services", "release", "actions", "config", "credentials", "data",
                 "backtests", "edge_watch", "live_check", "live_safety", "market_days", "ta", "research", "agent", "luxalgo"):
        app.include_router(getattr(console, name).router)
    for route in described(app):
        yield {"route": f"{route['method']} {route['path']}", "described": json.dumps(route, sort_keys=True, ensure_ascii=False)}
