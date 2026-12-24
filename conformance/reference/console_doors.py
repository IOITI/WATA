"""Who may come through to each route of the console: what Python asks of a request before it answers."""

from conformance.reference import answers


@answers("internal/admin", "doors", count=1)
def doors(draw, count):
    """Every route of the API, with the guards in front of it."""
    from fastapi.routing import APIRoute

    from src.admin import app as console

    modules = ("session", "saxo", "trading", "system", "disk", "services", "release", "actions", "config", "credentials", "data",
               "backtests", "edge_watch", "live_check", "live_safety", "market_days", "ta", "research", "agent", "luxalgo")
    routers = [getattr(console, name).router for name in modules] + [console.luxalgo.callback_router]
    names = {"require_session": "session", "require_actions_enabled": "acting", "require_config_edit_enabled": "editing"}

    def guards(dependant):
        for one in dependant.dependencies:
            if (name := getattr(one.call, "__name__", "")) in names:
                yield names[name]
            yield from guards(one)

    for router in routers:
        for route in router.routes:
            assert isinstance(route, APIRoute)
            for method in sorted(route.methods):
                yield {"route": f"{method} {route.path}", "guards": sorted(set(guards(route.dependant)))}
