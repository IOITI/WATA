"""
The made-up WATA of the bench: its settings, the operator's password, what its services wrote, and what those around the
admin answer. Each of the two admins has one of its own, made alike: nothing here may be drawn anew for the second.
"""

import datetime
import json
import os
import random
import time
import zoneinfo

from conformance.fakes.scripted import Answer, Asked

PASSWORD = "a long password of the tests"
TOKEN = "internal-token-of-the-tests"
BOT, CHAT = "123456789:AAabcdefghijklmnopqrstuvwxyz0123456", -100123
# WATA counts its days in Paris, and a day that ends asks both consoles for work the tests foresee by its date: what begins in
# the last quarter of an hour of one begins on the next.
PARIS = zoneinfo.ZoneInfo("Europe/Paris")
LONGEST = datetime.timedelta(minutes=15)


def _one_day_from_here() -> datetime.datetime:
    here = datetime.datetime.now(PARIS)
    left = datetime.datetime.combine(here.date() + datetime.timedelta(days=1), datetime.time(), PARIS) - here
    if left < LONGEST:
        time.sleep(left.total_seconds() + 1)
    return datetime.datetime.now(datetime.timezone.utc)


# The moment the made-up WATA is at: when the tests began, a second whole; and its day.
NOW = _one_day_from_here().replace(microsecond=0)
TODAY = NOW.astimezone(PARIS).date()


def ago(**since) -> datetime.datetime:
    return NOW - datetime.timedelta(**since)


def moment(at: datetime.datetime) -> str:
    return at.strftime("%Y-%m-%dT%H:%M:%SZ")


def settings(side) -> dict:
    """What the example's configuration is changed by, for one side."""
    lib = os.path.join(side.place.folder, "var", "lib")
    return {
        "admin.cookie_secure": False,
        "admin.trusted_proxy_hosts": ["127.0.0.1"],
        **{f"admin.persistant.{name}": os.path.join(lib, *path) for name, path in {
            "credentials_path": ("admin", "credentials.json"), "mcp_tokens_path": ("admin", "mcp_tokens.json"), "ta_path": ("admin", "ta"),
            "agent_path": ("admin", "agent"), "backtests_path": ("backtests",), "price_history_path": ("price_history",), "backups_path": ("backups",),
        }.items()},
        "trade.config.signal_polling.service_url": side.web_server.address,
        "trade.config.watchlist_manager.enabled": True,
        "trade.config.watchlist_manager.service_url": side.watchlist.address,
        "trade.config.watchlist_manager.directions": ["long", "short"],
        "trade.rules.allowed_indices.indice_ids": {"us100": "1909050", "dax": "1909051"},
        "trade.config.signal_sources": {"us100": "engine", "dax": "tradingview"},
        # Its queue refuses nothing here: nobody is to be written to directly.
        "telegram.bot_token": "", "telegram.chat_id": "",
    }


def made(place) -> None:
    """The files and the rows that are there before the admin starts."""
    draw = random.Random("the bench")
    _password(place)
    place.seal("internal.token", {"token": TOKEN})
    _heartbeats(place)
    _logs(place, draw)


def _password(place) -> None:
    from src.admin.auth import CredentialStore

    CredentialStore(os.path.join(place.folder, "var", "lib", "admin", "credentials.json")).set_password(PASSWORD)


def _heartbeats(place) -> None:
    for service, figures in {"trader": {"polled": moment(NOW)}, "position_monitor": {"positions": 1, "stream_at": moment(NOW)}}.items():
        place.sql(
            "INSERT INTO service_heartbeat (service, started_at, beat_at, version, figures) VALUES ($1, $2, $3, '0.0.1', $4::jsonb)",
            service, ago(hours=3), NOW, json.dumps(figures),
        )


def _logs(place, draw) -> None:
    lines = {
        "wata-trader-async": ["INFO - root - Trader startup complete", "WARNING - src.trade.rules - Signal refused: too old", "ERROR - root - It failed\nTraceback:\n  no more"],
        "wata-scheduler": ["INFO - root - WATA scheduler is running"],
        "wata-telegram": ["INFO - root - WATA telegram sender is running"],
    }
    for application, said in lines.items():
        folder = os.path.join(place.folder, "var", "log", application)
        os.makedirs(folder)
        with open(os.path.join(folder, f"{application}.log"), "w", encoding="utf-8") as log:
            for i in range(40):
                at = ago(minutes=200 - 5 * i, seconds=draw.randrange(200))
                log.write(f"{at:%Y-%m-%d %H:%M:%S},{draw.randrange(1000):03d} - {draw.choice(said) if i else said[0]}\n")


# ── what stands around the admin ──

SIGNALS = [
    {"signal_uuid": f"00000000-0000-4000-8000-00000000000{i}", "action": action, "indice": index, "signal_timestamp": moment(ago(minutes=10 * i)),
     "alert_timestamp": moment(ago(minutes=10 * i)), "received_timestamp": moment(ago(minutes=10 * i)), "seq": 10 - i, **more}
    for i, (action, index, more) in enumerate((("long", "us100", {"confidence": 1.5}), ("short", "dax", {}), ("close-position", "n/a", {})), 1)
]


def web_server(request: Asked) -> Answer:
    if request.headers.get("authorization") != f"Bearer {TOKEN}":
        return Answer(401, {"detail": "Invalid token"})
    path = request.path.partition("?")[0]
    if path == "/latest-signals":
        return Answer(200, SIGNALS[::-1])
    if path == "/internal/signal":
        return Answer(200, {"status": "success", "signal_uuid": "11111111-2222-4333-8444-555555555555"})
    if path == "/internal/webhook":
        return Answer(200, {"sources": {"us100": "engine", "dax": "tradingview"}, "ignored": {"us100": {"count": 3, "last_at": moment(ago(hours=1))}}})
    return Answer(404, {"detail": "Not Found"})


def watchlist(request: Asked) -> Answer:
    path, _, query = request.path.partition("?")
    if path == "/healthz":
        return Answer(200, {"ready": True, "status": "ok", "candidates": 12, "streams": {"long": 2, "short": 2}})
    if path == "/watchlist/best":
        if "dax" in query:
            return Answer(404, {"detail": "No candidate"})
        return Answer(200, {
            "selected_instrument": {"description": "Citigroup Long 23000 Turbo", "symbol": "X1", "currency": "EUR", "latest_bid": 5.0, "latest_ask": 5.02},
            "watchlist": {"price_last_updated_at": moment(NOW), "search_refreshed_at": moment(ago(minutes=2)), "stale": False},
        })
    return Answer(404, {"detail": "Not Found"})


def management(request: Asked) -> Answer:
    """RabbitMQ's word on its queues: each read by its service."""
    return Answer(200, {"messages": 0, "consumers": 1})
