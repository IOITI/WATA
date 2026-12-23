"""What ``internal/config`` must refuse, and in which words: config.json changed one or two values at a time."""

import copy
import inspect
import json
import logging
import os
import tempfile
from unittest import mock

from conformance.reference import ROOT, answers

PACKAGE = "internal/config"
BASES = ("tests/test_config.json", "etc/config_example.json")

ANYTHING = [None, True, False, 0, 1, -1, 5, 1.5, -25.0, 1e400, float("nan"), "", "text", "5", [], [1], ["long"], {}, {"a": 1}, 10 ** 20]
# What each value is changed to, besides anything at all.
CHANGES = {
    "authentication": [], "authentication.persistant.token_path": [], "authentication.saxo.app_config_object": [{"AppKey": "k"}, {}],
    "authentication.saxo.app_config_object.AppKey": [], "authentication.saxo.app_config_object.AppSecret": [],
    "webserver.app_secret": ["CHANGE_THIS_TO_A_STRONG_SECRET_KEY"], "webserver.persistant.token_path": [], "logging": [{"level": "INFO"}],
    "logging.level": ["debug", "Warning", "LOUD"], "logging.format": ["%(message)s"], "logging.persistant.log_path": [],
    "rabbitmq": [], "rabbitmq.hostname": [], "rabbitmq.authentication.password": [], "duckdb.persistant.db_path": [],
    "telegram": [{"bot_token": "t"}], "reporting": [], "reporting.telegram_commands": [],
    "reporting.disk_warning_free_percent": [50, 51], "reporting.disk_critical_free_percent": [1], "reporting.disk_warning_days_left": [0, 365, 366],
    "trade.rules": [], "trade.rules.0": [], "trade.rules.1": [], "trade.rules.0.rule_type": ["market_hours", "unknown"], "trade.rules.2.rule_name": [],
    "trade.rules.0.rule_config": [], "trade.rules.3.rule_config": [], "trade.config": [], "trade.config.trading_mode": ["day_trading", "swing"],
    "trade.config.general": [], "trade.config.general.timezone": ["Europe/Paris", "america/new_york", "New York", "UTC+1", "utc"],
    "trade.config.turbo_preference.exchange_id": [], "trade.config.turbo_preference.price_range.min": [4.5, 15, 20],
    "trade.config.turbo_preference.price_range.max": [3, 4], "trade.config.turbo_preference.max_spread_percent": [100, 100.5],
    "trade.config.buying_power.max_account_funds_to_use_percentage": [100, 101, 50.5], "trade.config.buying_power.safety_margins": [],
    "trade.config.buying_power.safety_margins.bid_calculation": [], "trade.config.buying_power.safety_margins.funds_retry_percent": [25, 26, 4.5],
    "trade.config.buying_power.safety_margins.funds_retries": [3, 4, 2.0], "trade.config.position_management.performance_thresholds.stoploss_percent": [-15.5, 80],
    "trade.config.position_management.performance_thresholds.max_profit_percent": [-30], "trade.config.position_management.protective_stop": [
        {"enabled": True, "percent": -30}, {"enabled": True, "percent": -10.5}, {"enabled": True, "percent": -100}, {"enabled": True, "percent": True},
        {"enabled": True}, {"enabled": "yes"}, {"order_type": 5}, {"enabled": None}],
    "trade.config.position_management.wait_for_fresh_quote": [], "trade.config.position_management.index_between_quotes": [],
    "trade.config.position_management.close_on_refused_entry": [], "trade.config.saxo_session": [{"full_trading_level": 1}, {"full_trading_level": None}],
    "trade.config.signal_sources": [{"us100": "engine"}, {"us100": "nobody"}, {"dax": "engine"}, {"us100": "tradingview"}, {"us100": 5}],
    "trade.config.general.api_limits.top_instruments": [], "trade.config.general.api_limits.top_positions": [],
    "trade.config.general.retry_config.max_retries": [], "trade.config.general.websocket.refresh_rate_ms": [99, 100],
    "trade.config.watchlist_manager": [], "trade.config.watchlist_manager.api_port": [65535, 65536], "trade.config.watchlist_manager.api_host": [],
    "trade.config.watchlist_manager.service_url": [], "trade.config.watchlist_manager.request_timeout_seconds": [0.5, -0.5],
    "trade.config.watchlist_manager.directions": [["long", "up"], ["short"], ["long", 5], ["a", "b"]],
    "trade.config.watchlist_manager.startup_refresh": [], "trade.config.watchlist_manager.accept_stale": [],
    "trade.config.watchlist_manager.stale_after_seconds": [],
}
# The same of a rule's own settings, by its type.
RULES = {
    "allowed_indices": {"indice_ids": [{"us100": "1"}]},
    "market_closed_dates": {"market_closed_dates": [["04/07/2026"], ["4/7/2026"], ["04/07/2026", 5], ["2026-07-04"], ["04/07/2026\n"]]},
    "day_trading": {"percent_profit_wanted_per_days": [1.5, 100.5, 2], "max_day_loss_percent": [-25, -100.0, -101.0, 0.0],
                    "dont_enter_trade_if_day_profit_is_more_than": [1.5], "close_position_time": ["21:55", "9:05", "24:00", "21:5", "21h55"]},
    "signal_validation": {"max_signal_age_seconds": [60]},
    "market_hours": {"trading_start_hour": [8, 22, 23], "trading_end_hour": [7, 23, 24], "risky_trading_start_hour": [7, 8, 21, 22],
                     "risky_trading_start_minute": [59, 60], "timezone": ["America/New_York", "europe/paris", "New York"]},
    "risk_management": {"pause_below_balance_eur": [100, 0.5], "pause_after_drawdown_percent": [100, 101], "max_consecutive_losses": [3, 2.0],
                        "max_drawdown_from_day_best_percent": [1000, 1001.5], "pause_when_edge_broken": []},
    "macro_news": {"events": [["CPI", "FOMC"], ["CPI", "x"]], "minutes_before": [120, 121], "minutes_after_fomc": [180, 181],
                   "flatten_minutes_before": [10, 5.0], "unknown": [], "other": []},
}


def put(config, path: str, value, *, absent: bool) -> bool:
    """``value`` at a dotted path, a list's members by their number; whether there was a place for it."""
    *parents, last = path.split(".")
    node = config
    for key in parents:
        if isinstance(node, list):
            if not key.isdigit() or int(key) >= len(node):
                return False
            node = node[int(key)]
        elif isinstance(node, dict):
            node = node.setdefault(key, {})
        else:
            return False
    if isinstance(node, list):
        if not last.isdigit() or int(last) >= len(node):
            return False
        node[int(last)] = value
    elif not isinstance(node, dict):
        return False
    elif absent:
        node.pop(last, None)
    else:
        node[last] = value
    return True


def outcome(config: dict, folder: str) -> dict:
    from src.configuration import ConfigurationManager

    path = os.path.join(folder, "config.json")
    with open(path, "w", encoding="utf-8") as out:
        json.dump(config, out)
    try:
        manager = ConfigurationManager(path)
    except Exception as e:
        if type(e) is ValueError and not str(e).startswith("cannot convert"):
            return {"error": str(e)}
        return {"refused": True}  # a value of a kind the check could not even look at
    return {name: str(manager.get_config_value(path)) for name, path in (("timezone", "trade.config.general.timezone"), ("format", "logging.format"))}


def one_by_one(config: dict):
    """Each value listed, alone in the example's configuration: every check is met at least once."""
    for path, values in sorted(CHANGES.items()):
        for value in values:
            yield [[path, value, False]]
        yield [[path, "text" if path.endswith((".min", ".max", "percent", "retries", "seconds", "port")) else 5, False]]
        if not path[-1].isdigit():
            yield [[path, None, True]]
    kinds = [rule["rule_type"] for rule in config["trade"]["rules"]]
    for kind, settings in RULES.items():
        for key, values in settings.items():
            for value in [*values, "text", None]:
                if kind in kinds:
                    yield [[f"trade.rules.{kinds.index(kind)}.rule_config.{key}", value, False]]
                else:
                    rule = {"rule_type": kind, "rule_name": f"my {kind}", "rule_config": {key: value}}
                    yield [["trade.rules", [*config["trade"]["rules"], rule], False]]


def at_random(draw, config: dict):
    """One or two changes, among the values listed or any other, and at times a rule of its own."""
    kinds = [rule["rule_type"] for rule in config["trade"]["rules"]]
    changes = []
    if draw.random() < 0.15:  # wherever in the list
        kind = draw.choice(("macro_news", "risk_management", "day_trading"))
        rule = {"rule_type": kind, "rule_name": f"my {kind}", "rule_config": {}}
        if kind == "day_trading":
            rule["rule_config"] = {"percent_profit_wanted_per_days": 2.0, "max_day_loss_percent": -20.0,
                                   "dont_enter_trade_if_day_profit_is_more_than": 1.5, "close_position_time": "21:50"}
        else:
            settings = RULES[kind]
            for key in draw.sample(sorted(settings), draw.randint(1, 2)):
                rule["rule_config"][key] = draw.choice(settings[key] + ANYTHING if draw.random() < 0.7 else settings[key] or [5])
        changes.append(["trade.rules", [rule] + config["trade"]["rules"], False])
        kinds.insert(0, kind)
    for _ in range(draw.choice((0, 1, 1, 1, 2)) if changes else draw.choice((1, 1, 1, 2))):
        if draw.random() < 0.45:
            kind = draw.choice([kind for kind in kinds if kind in RULES])
            key = draw.choice(sorted(RULES[kind]))
            path, usual = f"trade.rules.{kinds.index(kind)}.rule_config.{key}", RULES[kind][key]
        else:
            path = draw.choice(sorted(CHANGES))
            usual = CHANGES[path]
        value = draw.choice(usual) if usual and draw.random() < 0.5 else draw.choice(ANYTHING)
        changes.append([path, value, not path[-1].isdigit() and draw.random() < 0.15])
    return changes


@answers("internal/postgres", "addresses", count=200)
def addresses(draw, count):
    """What asyncpg reads of postgresql.dsn, whose password is written there as it is, or escaped."""
    from asyncpg import connect_utils

    letters = ("a", "B", "7", "%", "%4", "%41", "%zz", "%40", "%2F", "%C3%A9", "%E2%82", " ", "^", "|", "{", "}", "+", "$", "&", "=", ";", ",", "!", "'", '"', "\\", ":", "é", "~")
    for _ in range(count):
        user, password = ("".join(draw.choice(letters) for _ in range(draw.randint(0, most))) for most in (3, 9))
        login = draw.choice((f"wata:{password}@", f"wata:{password}@", f"{user.replace(':', '')}:{password}@", "wata@", "wata:@", ""))
        dsn = f"postgres{draw.choice(('', 'ql'))}://{login}{draw.choice(('postgres', '10.0.0.7'))}{draw.choice(('', ':5432', ':6432'))}{draw.choice(('/wata', '/w%20ata', '/'))}"
        dsn += draw.choice(("", "", "?sslmode=disable", "?application_name=a@b"))
        asked = dict.fromkeys(inspect.signature(connect_utils._parse_connect_dsn_and_args).parameters)
        with mock.patch.dict(os.environ, {"PGUSER": "of-the-system", "PGPASSFILE": "/no/such/file"}):
            found, params = connect_utils._parse_connect_dsn_and_args(**{**asked, "dsn": dsn})
        (host, port), = found
        yield {"dsn": dsn, "host": host, "port": port, "user": params.user, "password": params.password or "", "database": params.database}


@answers(PACKAGE, "refusals", count=300)
def refusals(draw, count):
    before = logging.root.manager.disable
    logging.disable(logging.CRITICAL)
    bases = {}
    for name in BASES:
        with open(os.path.join(ROOT, name), encoding="utf-8") as source:
            bases[name] = json.load(source)

    def asked():
        for changes in one_by_one(bases[BASES[1]]):
            yield BASES[1], changes
        while True:
            name = draw.choice(BASES)
            yield name, at_random(draw, bases[name])

    try:
        with tempfile.TemporaryDirectory() as folder:
            left = count + sum(1 for _ in one_by_one(bases[BASES[1]]))
            for name, changes in asked():
                config = copy.deepcopy(bases[name])
                if not all(put(config, path, copy.deepcopy(value), absent=absent) for path, value, absent in changes):
                    continue
                yield {"base": name, "changes": [[path, None if absent else json.dumps(value)] for path, value, absent in changes], **outcome(config, folder)}
                left -= 1
                if not left:
                    return
    finally:
        logging.disable(before)
