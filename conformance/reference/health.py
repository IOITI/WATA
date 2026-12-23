"""What the admin's health says of each thing WATA rests on, from what that thing says of itself."""

import asyncio
import json
from datetime import datetime, timedelta, timezone
from types import SimpleNamespace

from conformance.reference import answers

HEALTH = "internal/admin/health"
NOW = datetime(2026, 11, 26, 14, 30, tzinfo=timezone.utc)
ZONES = ("Europe/Paris", "America/New_York", "UTC")


def ago(draw, *seconds) -> datetime:
    return NOW - timedelta(seconds=draw.choice(seconds), microseconds=draw.choice((0, 0, 1, 250_000)))


def iso(draw, moment) -> str:
    """A moment as one service or another writes it."""
    return draw.choice((moment.isoformat(), moment.strftime("%Y-%m-%dT%H:%M:%SZ"), moment.isoformat(timespec="seconds")))


def some(draw, **values) -> dict:
    """Some of the keys, each with one of its values."""
    return {key: draw.choice(of) for key, of in values.items() if draw.random() < 0.85}


def text(value) -> str:
    return json.dumps(value, ensure_ascii=False)


@answers(HEALTH, "web_server", count=60)
def web_server(draw, count):
    from src.admin.health import web_server_entry

    for _ in range(count):
        webhook = draw.choice((None, {}, some(
            draw, sources=({}, None, {"us100": "engine"}, {"us100": "engine", "dax": "engine"}, {"us100": "tradingview"}, {"us100": "other", "dax": "engine"}, []),
            ignored=(None, {}, {"us100": {"count": 3}, "dax": {"count": 12}}, {"us100": {}, "cac": {"count": None}}))))
        live, signals = draw.choice(([], ["us100"], ["us100", "dax"], ["dax", "dax"])), draw.choice((0, 1, 2, 7))
        entry = web_server_entry(signals, webhook, live)[0]
        yield {"signals": signals, "webhook": text(webhook), "live": live, "status": entry["status"], "detail": entry["detail"]}


@answers(HEALTH, "watchlist", count=50)
def watchlist(draw, count):
    from src.admin.health import _watchlist

    for _ in range(count):
        snapshot = {"ready": draw.choice((True, True, True, False, 1, 0, None))} | some(
            draw, warm_entries=(0, 1, 4, None), configured_targets=(4, 4, 8), stale_entries=(0, 0, 0, 2, None, True), last_refresh_errors=([], [], None, ["one"], ["one", {"two": 2}]))

        async def health():
            return snapshot

        entry = asyncio.run(_watchlist(SimpleNamespace(services=SimpleNamespace(watchlist_enabled=True, watchlist_health=health))))[0][0]
        yield {"snapshot": text(snapshot), "status": entry["status"], "detail": entry["detail"]}


@answers(HEALTH, "recorder", count=50)
def recorder(draw, count):
    from src.admin.health import recorder_state

    for _ in range(count):
        at, bars, trading = ago(draw, 0, 10, 12, 69, 70, 71, 130, 131, 4000, 90_000), draw.choice((0, 0, 1, 12)), draw.random() < 0.5
        last = None if draw.random() < 0.1 else {"ts": at, "bars": bars}
        status, detail = recorder_state(SimpleNamespace(is_trading_time=lambda _: trading), last, NOW)
        yield {"at": None if last is None else at, "bars": bars, "trading": trading, "now": NOW, "status": status, "detail": detail}


def a_sign(draw, states, figures) -> dict | None:
    """The row a service writes of itself, None when it never did."""
    if draw.random() < 0.1:
        return None
    return {"updated_at": ago(draw, 0, 9, 179, 180, 181, 60, 60, 60, 8000), "state": draw.choice(states),
            "detail": draw.choice(("", None, "3 rules on", "US100 & DAX")), "figures": draw.choice((None, figures(), figures(), figures()))}


def signed(last: dict | None) -> dict:
    return {"last": None if last is None else {**last, "figures": text(last["figures"])}, "now": NOW}


@answers(HEALTH, "feed", count=140)
def feed(draw, count):
    from src.admin.data import capital_provider_state

    def figures():
        return some(draw, quotes_per_minute=(120, 95.5, 0, None, "many"), delay_ms=({"p50": 12.5}, {"p50": 13.5}, {"p50": 40}, {}, None, {"p50": None}),
                    instruments=([{"next_opening": "2026-11-27T00:00:00Z"}, {"next_opening": "2026-11-26T23:00:00Z"}], [{"next_opening": None}, "US100", {}], [], None))

    for _ in range(count):
        on, last = draw.random() < 0.7, a_sign(draw, ("streaming",) * 3 + ("market_closed",) * 2 + ("connecting", "starting", "disabled", "login_refused", None, ""), figures)
        status, detail = capital_provider_state(on, last, NOW)
        yield {"on": on, **signed(last), "status": status, "detail": detail}


@answers(HEALTH, "engine", count=100)
def engine(draw, count):
    from src.admin.health import ta_engine_status

    for _ in range(count):
        on, last = draw.random() < 0.7, a_sign(draw, ("running",) * 3 + ("idle", "stale_feed", "disabled", "failed", None, ""), dict)
        status, detail = ta_engine_status(on, last, NOW)
        yield {"on": on, **signed(last), "status": status, "detail": detail}


@answers(HEALTH, "calendars", count=60)
def calendars(draw, count):
    from src.admin.health import macro_calendar_entry, market_calendar_entry
    from src.trade.macro_calendar import read_calendar
    from src.trade.market_calendar import read_market_calendar

    news, days = read_calendar(), read_market_calendar()
    for _ in range(count):
        read, kinds = draw.random() < 0.9, draw.sample(("FOMC", "CPI", "NFP", "PCE", "PPI", "GDP"), draw.randint(1, 4))
        known = news.known_until(kinds)
        today = draw.choice((known, days.until)) - timedelta(days=draw.choice((-1, 0, 1, 29, 30, 31, 200)))
        said = [macro_calendar_entry(True, news if read else None, today, kinds)[0], market_calendar_entry(days if read else None, today)[0]]
        yield {"read": read, "kinds": kinds, "today": today, "said": [{"status": one["status"], "detail": one["detail"]} for one in said]}


@answers(HEALTH, "backups", count=120)
def backups(draw, count):
    from src.admin.health import backups_entry

    hours = (1, 12, 29.99, 30, 30.01, 47, 48, 49, 200)
    for _ in range(count):
        def moment():
            return draw.choice((iso(draw, NOW - timedelta(hours=draw.choice(hours))),) * 9 + ("yesterday", None, 12))

        last = draw.choice((None, {}) + (None,) * 0 + tuple({"at": moment(), **some(
            draw, ok=(True, True, True, False, None), detail=("pg_dump: no room left", None), bytes=(0, 12_500_000, 13_500_000, 123_456_789, None, 1e8), file=("wata-2026-11-26.dump", None),
            offsite=(None, "off", {"last_ok_at": moment(), "ok": True, "detail": "sent"}, {"last_ok_at": moment(), "ok": False, "detail": "403"}, {"ok": False, "detail": "no bucket"}, {"last_ok_at": moment()}))} for _ in range(12)))
        zone = draw.choice(ZONES)
        entry = backups_entry(last, NOW, zone)[0]
        yield {"last": text(last), "now": NOW, "zone": zone, "status": entry["status"], "detail": entry["detail"]}


def judged(draw, count, judge, figures):
    for _ in range(count):
        at = ago(draw, 0, 14, 89, 90, 91, 15, 15, 15, 15, 15, 700)
        said, zone = draw.choice((None, figures(at), figures(at), figures(at), figures(at), figures(at), figures(at))), draw.choice(ZONES)
        status, detail = judge({"beat_at": at, "figures": said}, NOW, zone)
        yield {"at": at, "figures": text(said), "now": NOW, "zone": zone, "status": status, "detail": detail}


@answers(HEALTH, "trader", count=160)
def trader(draw, count):
    from src.admin.health import trader_health

    def figures(at):
        def rarely(value):
            return value if draw.random() < 0.15 else None
        return some(
            draw, saxo_login=({"renewal_failing_since": rarely(iso(draw, at)), "error": draw.choice(("invalid_grant", None))}, {}, None), poll_failing_since=(rarely(iso(draw, at)), None),
            poll_error=("timed out", None), signals_silent=(False, False, False, True), last_signal_at=(iso(draw, at), None, "never", 12),
            saxo_session=(None, {}, {"trade_level": "FullTradingAndChat"}, {"trade_level": "FullTradingAndChat", "wanted": "FullTradingAndChat"}, {"trade_level": "OrdersOnly"},
                          {"trade_level": "OrdersOnly", "wanted": "FullTradingAndChat", "request_error": draw.choice((None, "", "403 Forbidden"))}, {"wanted": "FullTradingAndChat"}))

    yield from judged(draw, count, trader_health, figures)


@answers(HEALTH, "position_monitor", count=160)
def position_monitor(draw, count):
    from src.admin.health import position_monitor_health

    def figures(at):
        intent = {"position_id": draw.choice(("5012", 5012)), "since": iso(draw, at), "attempts": draw.choice((None, 0, 1, 4)), "last_error": draw.choice((None, "NotOwned", "not quoted"))}
        return some(
            draw, close_intents=([], [], [], None, [intent], [intent, {}], [intent, {}, {}]), stream_connected=(True, True, True, True, False, None), rest_fallback_since=(None, None, None, iso(draw, at)),
            positions_listed=(0, None, 1, 3), index_between_quotes=(None, None, "off", {}) + tuple(some(
                draw, epic=("US100", "US100", "US100", None, ""), in_trading_hours=(True, True, False),
                quote_at=(iso(draw, at - timedelta(seconds=draw.choice((0, 2, 15, 16, 300, -3)))), None, "?", 12)) for _ in range(8)))

    yield from judged(draw, count, position_monitor_health, figures)
