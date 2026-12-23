"""config.json as the console describes it and changes it: ``internal/admin/catalog`` and ``internal/admin/editor``."""

import copy
import hashlib
import json
import logging
import os
import re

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


# ── the configuration's editor ──


def edits(draw, config, times: int) -> list:
    """Changes made by hand to ``config``, and what they were: [where, key, value], or [where, key] for one taken off."""
    made = []
    for _ in range(times):
        where, node = draw.choice(places(config))
        value = copy.deepcopy(draw.choice((*VALUES, "********")))
        if isinstance(node, dict):
            key = draw.choice([*node, "added", "Password", "a_token_path", "day_trade"])
            if draw.random() < 0.2:
                node.pop(key, None)
                made.append([where, key])
                continue
        elif node:
            key = draw.randrange(len(node))
        else:
            continue
        node[key] = value
        made.append([where, key, copy.deepcopy(value)])
    return made


def places(node, where=()) -> list:
    """Each object and each list of a configuration, and the way to it."""
    found = [(list(where), node)] if isinstance(node, (dict, list)) else []
    for key, one in node.items() if isinstance(node, dict) else enumerate(node) if isinstance(node, list) else ():
        found += places(one, (*where, key))
    return found


def by_the_browser(node):
    """A configuration as a browser sends it back: it knows no difference between 25.0 and 25."""
    if isinstance(node, dict):
        return {key: by_the_browser(value) for key, value in node.items()}
    if isinstance(node, list):
        return [by_the_browser(value) for value in node]
    return int(node) if isinstance(node, float) and node.is_integer() else node


def likely(draw, config) -> list:
    """Changes such as an operator makes: values of the catalog's parameters, most of them right."""
    from src.admin.config_catalog import CATALOG as catalog, place

    made = []
    for _ in range(draw.randint(1, 4)):
        param = draw.choice([param for param in catalog.params if param.access == "editable" and "*" not in param.path])
        if param.kind == "bool":
            value = draw.choice((True, False, False, 1))
        elif param.choices:
            value = draw.choice([*[choice[0] if isinstance(choice, (list, tuple)) else choice for choice in param.choices], "none"])
        elif param.minimum is not None or param.maximum is not None:
            low, high = param.minimum if param.minimum is not None else 0, param.maximum if param.maximum is not None else 100
            value = draw.choice((low, high, (low + high) / 2, int((low + high) / 2), low - 1, high + 1, float(low)))
        else:
            value = copy.deepcopy(draw.choice((param.default, param.default, *VALUES)))
        try:
            place(config, param.path, copy.deepcopy(value))
        except (AttributeError, TypeError, KeyError):
            continue
        made.append([param.path, value])
    return made


@answers("internal/admin", "edited", count=130)
def edited(draw, count):
    """
    What the Configuration page does with what a browser sends: the changes of a save said before it is made, the file it writes,
    what it writes down, and each refusal; an older version put back; a section saved alone.
    """
    import tempfile

    from src.admin import config_editor

    whole = example()
    for _ in range(count):
        file, kind = copy.deepcopy(whole), draw.choice(("save", "save", "save", "restore", "section"))
        around = edits(draw, file, draw.choice((0, 0, 0, 1)))  # what was done on the server
        sent, path = by_the_browser(config_editor.mask_secrets(file)) if kind != "restore" else copy.deepcopy(file), ""
        chosen = likely(draw, sent) if draw.random() < 0.7 else []
        done = edits(draw, sent, draw.choice((0, 1, 1, 2)) if chosen else draw.randint(0, 2))
        case = {"kind": kind, "around": text(around), "chosen": text(chosen), "done": text(done), "stale": draw.random() < 0.05, "live": draw.choice(([], ["us100"], ["dax"]))}
        with tempfile.TemporaryDirectory() as folder:
            place, note = os.path.join(folder, "config.json"), os.path.join(folder, "config.json.bak-20261201-080000")
            with open(place, "w", encoding="utf-8") as written:
                json.dump(file, written)
            with open(note, "w", encoding="utf-8") as written:
                json.dump(sent, written)
            editor = config_editor.ConfigEditor(place)
            loaded = editor.load()
            case["masked"], revision = digest(loaded["config"]), "another" if case["stale"] else loaded["revision"]
            said = None
            try:
                if kind == "save":
                    said = editor.preview(sent, case["live"])
                    saved = editor.save(sent, revision, by="10.0.0.2")
                elif kind == "restore":
                    saved = editor.restore_backup(os.path.basename(note), revision)
                else:
                    case["path"] = path = draw.choice(("trade.config.price_recorder", "trade.config.capital_feed", "trade.config.price_recorder", "trade.rules"))
                    section = editor.load_section(path)["section"] if path != "trade.rules" else None
                    case["section"] = text(section)
                    case["value"] = text(value := draw.choice((section, {"enabled": True}, {"enabled": 1}, {**(section or {}), draw.choice(("max_instruments", "enabled", "retention_months", "environment", "instruments")): draw.choice(VALUES)}, None)))
                    saved = editor.save_section(path, value, revision, by=None)
            except (config_editor.ConfigInvalid, config_editor.ConfigConflict) as refused:
                yield {**case, "refused": [type(refused).__name__, str(refused)], "said": text(said)}
                continue
            except (AttributeError, TypeError):
                continue  # a file no hand would write: the page says "Internal Server Error"
            backup = saved.pop("backup")
            assert re.fullmatch(r"config\.json\.bak-\d{8}-\d{6}", backup) and backup != os.path.basename(note)
            with open(place, encoding="utf-8") as written:
                assert json.loads(written.read()) is not None
            journal = editor.history(5)[0]
            yield {**case, "said": text(said), "saved": text(saved), "written": text({key: value for key, value in journal.items() if key != "at"})}


# ── the sections read whole ──


def read_whole(file: dict):
    """A configuration as a service holds it."""
    import tempfile

    from src.configuration import ConfigurationManager

    logging.disable(logging.CRITICAL)  # it writes what it refuses as well as it raises it
    try:
        with tempfile.NamedTemporaryFile("w", suffix=".json", encoding="utf-8") as written:
            json.dump(file, written)
            written.flush()
            return ConfigurationManager(written.name)
    finally:
        logging.disable(logging.NOTSET)


def one_of(draw, param):
    """A value for a parameter: most of the time a right one, often at the edge."""
    if param.kind == "bool":
        return draw.choice((True, False, True, False, 0, "yes", None) if draw.random() < 0.3 else (True, False))
    if param.choices:
        return draw.choice([*[choice[0] if isinstance(choice, (list, tuple)) else choice for choice in param.choices]] * 3 + ["none", None, 1])
    low, high = param.minimum if param.minimum is not None else 0, param.maximum if param.maximum is not None else 5000
    inside = draw.choice((low, high, int((low + high) / 2), (low + high) / 2))
    return inside if draw.random() < 0.8 else draw.choice((low - 1, high + 1, float(low), low - 0.25, "7", None, True))


def section_of(draw, prefix: str) -> dict:
    from src.admin.config_catalog import CATALOG as catalog

    params = [param for param in catalog.params if param.path.startswith(prefix)]
    kept = draw.sample(params, draw.choice((0, 1, 2, 5, len(params) // 2, len(params))))
    section = {param.path.removeprefix(prefix): one_of(draw, param) for param in kept}
    if draw.random() < 0.6:  # one mistake at the most: the first is all that is said
        for param in kept:
            if (name := param.path.removeprefix(prefix)) in section and draw.random() < 0.97:
                section[name] = copy.deepcopy(param.default)
    if draw.random() < 0.1:
        section[draw.choice(("mdoel", "Enabled", "zz", "aa"))] = 1
    return section


@answers("internal/admin", "own", count=260)
def own(draw, count):
    """What Claude's endpoint and the AI agent may use and spend, and the console's own limits."""
    import dataclasses

    from src.admin.agent.settings import AgentSettings
    from src.admin.mcp_server.limits import McpLimits

    for _ in range(count):
        path = draw.choice(("admin.mcp", "admin.ai_agent", "admin.ai_agent"))
        section = section_of(draw, path + ".") if draw.random() < 0.95 else draw.choice((None, [], 5, "x", {}))
        read = McpLimits if path == "admin.mcp" else AgentSettings
        case = {"path": path, "section": text(section)}
        try:
            yield {**case, "refused": "", "read": text(dataclasses.asdict(read.from_config(section)))}
        except ValueError as refused:
            yield {**case, "refused": str(refused), "read": ""}


@answers("internal/history", "recorder", count=300)
def recorder(draw, count):
    """The price recorder's settings, and whether the turbos should be quoted at a moment."""
    import datetime

    from src.price_recorder.settings import RecorderSettings

    whole = example()
    for _ in range(count):
        section = section_of(draw, "trade.config.price_recorder.")
        instruments = [{"label": "us100", "uic": 4912, "asset_type": "CfdOnIndex"} for _ in range(draw.randint(0, 2))]
        if instruments and draw.random() < 0.3:
            instruments[-1][draw.choice(("label", "uic", "asset_type"))] = draw.choice(("", None, 5, 5.0, True, "x"))
        elif draw.random() < 0.1:
            instruments = draw.choice(([5], [[]], {}, "x", None))
        if draw.random() < 0.7:
            section["instruments"] = instruments
        else:
            section.pop("instruments", None)
        section = draw.choice((section,) * 30 + (None, [], "x", 5))
        hours = {"trading_start_hour": draw.choice((8, 2, 0)), "trading_end_hour": draw.choice((22, 23)), "timezone": draw.choice((None, None, "", "America/New_York", "UTC"))}
        file = copy.deepcopy(whole)
        file["trade"]["config"]["price_recorder"] = section
        for rule in file["trade"]["rules"]:
            if rule["rule_type"] == "market_hours":
                rule["rule_config"].update(hours)
            if rule["rule_type"] == "market_closed_dates":
                rule["rule_config"]["market_closed_dates"] = ["24/12/2026", "01/01/2027"]
        case, held = {"section": text(section), "hours": text(hours)}, read_whole(file)
        try:
            settings = RecorderSettings.from_config(held)
        except ValueError as refused:
            yield {**case, "refused": str(refused)}
            continue
        moments = [datetime.datetime(2026, 12, 18, tzinfo=datetime.timezone.utc) + datetime.timedelta(minutes=draw.randrange(21 * 1440)) for _ in range(6)]
        yield {
            **case, "refused": "",
            "read": text([
                settings.enabled, settings.refresh_interval_seconds, settings.max_instruments, settings.refresh_rate_ms,
                [[one.label, one.uic, one.asset_type] for one in settings.instruments], settings.retention_months, settings.alert_after_seconds, settings.record_volume,
            ]),
            "quoted": {moment.isoformat(): settings.is_trading_time(moment) for moment in moments},
        }
