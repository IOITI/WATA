"""
What the AI agent reads of the admin itself (src/admin/agent_ops.py): a log line with no address nor a credential's
last characters, trading now out of the dashboard's overview, what changed in a window, and what waits to be deployed.
Everything is made up; the addresses are of the ranges kept for documentation.
"""

import json
from datetime import datetime, timedelta, timezone

from conformance.reference import answers

PACKAGE = "internal/admin/agentreads"

PIECES = [
    "192.0.2.7", "192.0.2.7:8082", "203.0.113.255.", "1.2.3.4.5", "v1.2.3.4", "1.2.3", "999.999.999.999", "2001:db8::1",
    "2001:DB8:0:0:0:0:2:1", "::1", "::", "fe80::1%eth0", "::ffff:192.0.2.1", "2001:db8::192.0.2.1", "14:30:00", "09:05",
    "a:b:c:d:e:f:a:b", "a:b:c:d:e:f:a:b:c", "dead::beef", "std::vector", "é::", "::é", "١٢٣.١.١.١", "_1.2.3.4", "1.2.3.4_",
    "ip=", "from ", "AUDIT ", " ", " ", " ", ":", ".", "..", "-", ",", ", ", ";", "(", ")", "[", "]", "/", "é", "x", "1",
    "0", "ff", "ending …a1b2", ", ending …Zz9", " ending …", "ending …a b", "key ending …ab12; next", "…",
]


def line(rng) -> str:
    return "".join(rng.choice(PIECES) for _ in range(rng.randrange(1, 9)))


@answers(PACKAGE, "masked", count=400)
def masked(rng, count):
    from src.admin.agent_ops import masked_line, masked_log

    for _ in range(count):
        text = line(rng)
        yield {"text": text, "want": masked_line(text)}
    log = {"service": "trader", "exists": True, "entries": [{"message": "from 192.0.2.7", "level": "INFO"}, {"é": 1},
                                                           {"message": None}, {"message": ""}]}
    yield {"log": log, "want_log": json.dumps(masked_log(log), ensure_ascii=False)}
    yield {"log": {"exists": False}, "want_log": json.dumps(masked_log({"exists": False}), ensure_ascii=False)}


def some(rng, value):
    return rng.choice([value, value, value, None]) if rng.random() < 0.5 else value


def overview(rng) -> dict:
    limits = {key: some(rng, value) for key, value in {
        "trading_start_hour": 8, "trading_end_hour": 21, "risky_trading_start_hour": 20,
        "risky_trading_start_minute": 45, "close_position_time": "21:30",
        "market_timezone": rng.choice(["America/New_York", "Europe/Paris", "", None]), "max_trades_per_day": 5,
        "stoploss_percent": -5.5,
    }.items() if rng.random() < 0.85}
    position = {key: some(rng, value) for key, value in {
        "position_id": "7", "action": "long", "instrument_name": "Turbo é", "execution_time_open": "2026-10-12 09:00:00",
        "position_amount": 3.0, "position_open_price": 4.25, "position_max_performance_percent": 1.5,
        "position_min_performance_percent": -2, "live_bid": 4.3, "live_performance_percent": 1.2,
        "live_observed_at": "2026-10-12T09:01:00", "sell_refusals": 0, "secret": "no",
    }.items() if rng.random() < 0.7}
    value = {
        "timezone": rng.choice(["Europe/Paris", "UTC", None]), "trading_mode": "day_trading",
        "market_closed_today": rng.choice([True, False, None]), "market_day": some(rng, {"name": "Christmas"}),
        "news": some(rng, {"event": "CPI"}), "entries_paused_since": some(rng, "2026-10-12T07:00:00"),
        "entries_paused_by_account_guard": rng.choice([True, False]), "saxo_login": some(rng, {"ok": True}),
        "day": some(rng, {"trade_count": 2, "closed_count": 1, "performance_percent": 1.5, "other": 1}),
        "limits": some(rng, limits), "cooldown": some(rng, {"until": "10:00"}), "breakers": some(rng, {"losses": 1}),
        "open_positions": rng.choice([None, [], [position], [position, {}]]), "month": [1, 2],
    }
    return {key: item for key, item in value.items() if rng.random() < 0.92}


BASE = datetime(2026, 10, 12, 8, 0, tzinfo=timezone.utc)


@answers(PACKAGE, "trading_now", count=60)
def trading(rng, count):
    from src.admin.agent_ops import trading_now

    for _ in range(count):
        given = overview(rng)
        now = BASE + timedelta(hours=rng.randrange(-60, 3000), microseconds=rng.choice([0, 250_000]))
        yield {"overview": json.dumps(given, ensure_ascii=False), "now": now.isoformat(),
               "want": json.dumps(trading_now(given, now), ensure_ascii=False)}


def moment(rng):
    at = BASE + timedelta(minutes=rng.randrange(-200, 200))
    return rng.choice([
        at.isoformat(), at.isoformat().replace("+00:00", "Z"), at.replace(tzinfo=None).isoformat(),
        at.strftime("%Y-%m-%d %H:%M:%S"), at.astimezone(timezone(timedelta(hours=2))).isoformat(),
        at.isoformat(timespec="milliseconds"), "yesterday", "", None, 5,
    ])


def step(rng):
    return {key: value for key, value in {"container": "admin1", "state": "done", "detail": some(rng, "é"),
                                          "other": 1}.items() if rng.random() < 0.8}


def deploy(rng):
    value = {"kind": "apply", "version": "0.1.0", "force": rng.choice([True, False, None]),
             "started_at": moment(rng), "finished_at": moment(rng), "error": some(rng, "é failed"),
             "steps": rng.choice([None, [], [step(rng), step(rng)]])}
    return {key: item for key, item in value.items() if rng.random() < 0.85}


@answers(PACKAGE, "changes", count=60)
def changes(rng, count):
    from src.admin.agent_ops import changes_between

    for number in range(count):
        many = 230 if number == 0 else rng.randrange(0, 7)
        history = [{key: value for key, value in {
            "at": moment(rng), "action": rng.choice(["saved", "restored", None]), "by": "192.0.2.7",
            "changes": rng.choice([None, [], [{"path": "a.b", "before": 1, "after": 2.5}, {"path": "c", "added": "é"},
                                              {"removed": None, "other": 1}]]),
        }.items() if rng.random() < 0.85} for _ in range(rng.randrange(0, 5))]
        audit = [{key: value for key, value in {
            "at": moment(rng), "ip": "192.0.2.7",
            "action": rng.choice(["pause", "configuration saved", "login", "credential set", "daily stats requested",
                                  "", None]),
            "detail": rng.choice(["telegram.bot, ending …a1b2", "ending …a1b2", " é ", "", None, "x ending …ab; y"]),
        }.items() if rng.random() < 0.85} for _ in range(many)]
        last = rng.choice([None, {}, deploy(rng), deploy(rng)])
        since = BASE - timedelta(minutes=rng.choice([0, 60, 180, 10_000]))
        until = BASE + timedelta(minutes=rng.choice([0, 60, 10_000]))
        yield {"history": json.dumps(history, ensure_ascii=False), "audit": json.dumps(audit, ensure_ascii=False),
               "deploy": json.dumps(last, ensure_ascii=False), "since": since.isoformat(), "until": until.isoformat(),
               "want": json.dumps(changes_between(history, audit, last, since, until), ensure_ascii=False)}


@answers(PACKAGE, "release", count=40)
def release(rng, count):
    from src.admin.agent_ops import release_now

    for _ in range(count):
        status = {} if rng.random() < 0.1 else {key: value for key, value in {
            "newest": "0.2.0", "at": "2026-10-12T08:00:00Z", "last": rng.choice([None, {}, deploy(rng), deploy(rng)]),
        }.items() if rng.random() < 0.85}
        waiting = {name: {key: value for key, value in {
            "version": "0.2.0", "kind": "change", "when": some(rng, "now"), "said": "é", "held": some(rng, "open"),
        }.items() if rng.random() < 0.8} for name in rng.sample(["admin1", "trader1", "web_server1"], rng.randrange(3))}
        held = {name: rng.choice(["a position is open", ""]) for name in rng.sample(["admin1", "trader1"], rng.randrange(3))}
        applying = rng.choice([None, {}, deploy(rng)])
        yield {"status": json.dumps(status), "held": held, "waiting": json.dumps(waiting, ensure_ascii=False),
               "applying": json.dumps(applying, ensure_ascii=False),
               "want": json.dumps(release_now(status, held, waiting, applying), ensure_ascii=False)}
