"""config.json as the console describes it and changes it: ``internal/admin/catalog`` and ``internal/admin/editor``."""

import copy
import hashlib
import json

from conformance.reference import answers

CATALOG = "internal/admin/catalog"
VALUES = (True, False, None, 0, 1, 5, 5.0, -3, 2.5, 60, 720, 1440, "", "engine", "22:00", "x", [], {}, ["a"], [1, 2.0], {"us100": "engine"}, {"us100": "tradingview", "dax": "engine"})


def text(value) -> str:
    return json.dumps(value, ensure_ascii=False)


def example() -> dict:
    with open("etc/config_example.json", encoding="utf-8") as file:
        return json.load(file)


def digest(value) -> str:
    return hashlib.sha256(text(value).encode()).hexdigest()[:16]


@answers(CATALOG, "described", count=1)
def described(draw, count):
    """Every entry of the catalog: its digest, for the file the Go holds to be the Python's."""
    from src.admin.config_catalog import CATALOG as catalog

    whole = json.loads(json.dumps(catalog.as_dict()))
    yield {"part": "", "at": 0, "name": "", "digest": digest({part: len(entries) for part, entries in whole.items()})}
    for part, entries in whole.items():
        for at, entry in enumerate(entries):
            yield {"part": part, "at": at, "name": entry if isinstance(entry, str) else entry.get("path") or entry["id"], "digest": digest(entry)}


def _path(draw, known) -> str:
    path = draw.choice(known)
    kind = draw.random()
    if kind < 0.5:
        return path
    if kind < 0.6:
        return f"trade.rules[{draw.choice(('day_trading', 'x', '3', '*'))}].rule_name"
    if kind < 0.8:
        return path + draw.choice((".x", "x", "[0]", ".rule_name", "."))
    at = draw.randrange(len(path))
    return path[:at] + draw.choice(("", "_", path[at] * 2)) + path[at + 1:]


@answers(CATALOG, "links", count=250)
def links(draw, count):
    """Where a key is set, and where the configuration keeps a backtest's setting."""
    from src.admin.config_catalog import CATALOG as catalog, catalog_path
    from src.admin.live_safety import config_link

    known = [param.path for param in catalog.params]
    for _ in range(count):
        path = _path(draw, known)
        source = draw.choice((path, "trade.rules.day_trading.close_position_time", "trade.rules.x", "trade.rules.", "trade.rulesx.y", "trade.config.x"))
        yield {"path": path, "link": text(config_link(path)), "whole": text(config_link(path, whole_block=True)), "source": source, "kept": catalog_path(source)}


@answers(CATALOG, "bounds", count=600)
def bounds(draw, count):
    """Why the configuration would refuse a value."""
    from src.admin.config_catalog import CATALOG as catalog, out_of_bounds

    bounded = [param for param in catalog.params if param.minimum is not None or param.maximum is not None or param.kind in ("int", "number")]
    for _ in range(count):
        param = draw.choice(bounded)
        near = [edge + step for edge in (param.minimum, param.maximum) if edge is not None for step in (-1, 0, 1, 0.5, -0.5)]
        value = draw.choice(near + [0, -1, 1e15, 3.25, True, "7", None, [1]])
        yield {"path": param.path, "value": text(value), "refused": out_of_bounds(param, value) or ""}


def shaken(draw, config, least: int = 2) -> dict:
    """A part of a configuration, with what a hand may have done to it."""
    config = copy.deepcopy(config)
    trade = config.get("trade") or {}
    rules = trade.get("rules") or []
    for section in draw.sample(sorted(config), draw.randint(0, max(0, len(config) - least))):
        if section != "trade" or draw.random() < 0.3:
            del config[section]
    kept = trade.get("config") or {}
    for section in draw.sample(sorted(kept), draw.randint(len(kept) // 2, len(kept))):
        del kept[section]
    for _ in range(draw.randint(0, 3)):
        if rules:
            rules.pop(draw.randrange(len(rules)))
    changed(draw, config, draw.randint(0, 6))
    if draw.random() < 0.3 and rules:
        rules.insert(draw.randrange(len(rules) + 1), draw.choice((copy.deepcopy(draw.choice(rules)), {"rule_name": "none"}, {"rule_type": 5, "a": {"b": 1}}, "a text", {"rule_type": "made up", "rule_config": {"x": []}}, {})))
    return config


def nodes(node, found=None) -> list:
    """Each object and each list of a configuration."""
    found = [] if found is None else found
    if isinstance(node, (dict, list)):
        found.append(node)
        for one in node.values() if isinstance(node, dict) else node:
            nodes(one, found)
    return found


def changed(draw, config, times: int) -> None:
    for _ in range(times):
        node = draw.choice(nodes(config))
        value = copy.deepcopy(draw.choice(VALUES))
        if isinstance(node, dict):
            key = draw.choice([*node, "added", "Password", "a_token_path", "day_trade"])
            if draw.random() < 0.2:
                node.pop(key, None)
            else:
                node[key] = value
        elif node:
            node[draw.randrange(len(node))] = value


@answers(CATALOG, "changes", count=25)
def changes_between(draw, count):
    """Two versions of the file: each read as a flat list, what differs, what it reaches, and the keys nobody knows."""
    from src.admin.config_catalog import changes, flatten, impact, unknown_paths

    whole = example()
    for _ in range(count):
        before = shaken(draw, whole)
        after = copy.deepcopy(before)
        changed(draw, after, draw.randint(0, 5))
        found = changes(before, after)
        yield {
            "before": text(before), "after": text(after), "flat": digest(flatten(after)), "changes": text(found), "impact": text(impact(found)),
            "unknown": text(unknown_paths(after)),
        }


@answers(CATALOG, "placed", count=60)
def placed(draw, count):
    """A value put where the catalog says, in a file that may not have the place yet."""
    from src.admin.config_catalog import place

    for _ in range(count):
        config = draw.choice((
            {}, {"trade": {}}, {"trade": {"rules": []}}, {"trade": {"rules": [{"rule_type": "day_trading", "rule_name": "a", "rule_config": {"x": 1}}, "a text", {"rule_type": "macro_news"}]}},
            {"trade": {"config": {"position_management": {"x": 2}}}}, {"reporting": {}},
        ))
        path = draw.choice((
            "trade.rules[day_trading].rule_config.close_position_time", "trade.rules[macro_news].rule_config.events", "trade.rules[macro_news].rule_name", "trade.config.trading_mode",
            "trade.config.position_management.x", "trade.config.position_management.performance_thresholds.trailing_stop.enabled", "reporting", "reporting.milestones_eur",
        ))
        value = copy.deepcopy(draw.choice(VALUES))
        after = copy.deepcopy(config)
        place(after, path, value)
        yield {"config": text(config), "path": path, "value": text(value), "after": text(after)}


@answers(CATALOG, "warnings", count=120)
def warned(draw, count):
    """What works against what in a configuration the checks accept."""
    from src.admin.config_catalog.checks import warnings

    for _ in range(count):
        held = {}
        for name in ("index_between_quotes", "wait_for_fresh_quote", "close_on_refused_entry"):
            if draw.random() < 0.6:
                held[name] = draw.choice((True, False, False, None, 1, 0))
        thresholds = {name: draw.choice((5, 5.0, 8, 12.5, None, "8", True)) for name in ("max_profit_percent",) if draw.random() < 0.9}
        if draw.random() < 0.8:
            thresholds["trailing_stop"] = {name: value for name, value in (("enabled", draw.choice((True, True, False, 1))), ("activation_percent", draw.choice((4, 5.0, 8, 30, "x")))) if draw.random() < 0.75}
        config = {
            "trade": {
                "rules": [
                    {"rule_type": "allowed_indices", "rule_config": {"indice_ids": draw.choice(({"us100": "1"}, {"us100": "1", "dax": "2"}, {}))}},
                    {"rule_type": "market_hours", "rule_config": {"trading_end_hour": draw.choice((22, 21, 21.5, "22", None, True))}},
                    {"rule_type": "day_trading", "rule_config": {"close_position_time": draw.choice(("21:55", "22:00", "22:05", " 22 : 05 ", "22", "22:0:5", "x:y", None))}},
                ],
                "config": {
                    "position_management": {**held, "performance_thresholds": thresholds},
                    "signal_sources": draw.choice(({}, {"us100": "engine"}, {"us100": "engine", "dax": "engine"}, {"us100": "tradingview"}, {"dax": "nobody"}, None, "x")),
                    "ta_engine": {"enabled": draw.choice((True, True, False, None))},
                    "capital_feed": draw.choice(({"enabled": True}, {"enabled": False}, {}, {"enabled": True, "instruments": [{"epic": "US100", "label": "us100"}]}, {"enabled": True, "instruments": [{"epic": "DE40", "label": "dax"}]})),
                },
            },
            "admin": {name: value for name, value in (("session_idle_minutes", draw.choice((60, 30, 800, 90.0))), ("session_max_age_minutes", draw.choice((720, 45, 15.0, None)))) if draw.random() < 0.7},
        }
        live = draw.choice(([], ["us100"], ["dax", "us100"], ["dax", "dax", "fr40"]))
        yield {"config": text(config), "live": live, "warnings": text(warnings(config, live))}
