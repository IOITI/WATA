"""The research export: its switch, when a day is due, what is kept of the configuration."""

import json
import os
import tempfile
from datetime import datetime, timedelta, timezone

from conformance.reference import answers


def _configuration(draw, hours_of=((8, 22), (9, 16), ("9", "16"), (0, 24), (9.9, 16.5), (22, 8))) -> dict:
    """A configuration as the services read it, with what a snapshot must leave out or mask."""
    with open(os.path.join(os.path.dirname(__file__), "..", "..", "etc", "config_example.json"), encoding="utf-8") as file:
        config = json.load(file)
    trade = config["trade"]
    some = draw.choice
    trade["config"]["general"]["timezone"] = some(("Europe/Paris", "Europe/London", "America/New_York"))
    if draw.random() < 0.6:
        trade["config"]["signal_polling"] = some(({"service_url": "http://web_server1:80", "poll": 3, "api_token": "abc"}, {}, None, "x"))
    if draw.random() < 0.6:
        trade["config"]["watchlist_manager"] = some(({"service_url": "u", "api_host": "0.0.0.0", "api_port": 8081, "enabled": True},
                                                     {"enabled": False, "secret_path": "/x", "token": ""}))
    if draw.random() < 0.5:
        trade["config"]["extra"] = some(({"password": "hunter2", "token": 5, "secret": "", "app_secret": "s", "list": [{"api_key": "k"}]},
                                         {"client_key": "made up", "a_token_file": "/a/b"}))
    hours = next(rule for rule in trade["rules"] if rule["rule_type"] == "market_hours")["rule_config"]
    if draw.random() < 0.5:
        hours["timezone"] = some(("America/New_York", "", None, "Europe/Paris"))
    hours["trading_start_hour"], hours["trading_end_hour"] = some(hours_of)
    return config


def _broken(draw, config: dict) -> dict:
    """The same, its market hours not to be read: the market is then taken for open."""
    hours = next(rule for rule in config["trade"]["rules"] if rule["rule_type"] == "market_hours")["rule_config"]
    what = draw.choice(("no rule", "zone", "hour", "missing"))
    if what == "no rule":
        config["trade"]["rules"] = [rule for rule in config["trade"]["rules"] if rule["rule_type"] != "market_hours"]
    elif what == "zone":
        hours["timezone"] = "Nowhere/Town"
    elif what == "hour":
        hours["trading_end_hour"] = draw.choice(("late", None, []))
    else:
        del hours["trading_start_hour"]
    return config


@answers("internal/admin/export", "snapshot", count=8)
def snapshot(draw, count):
    from src.admin.research_export import settings_snapshot

    for _ in range(count):
        # Hours the checks of the configuration would refuse are not met here: a snapshot is of a configuration in use.
        config = _configuration(draw, ((8, 22), (9, 16), (0, 24), (22, 8)))
        yield {"config": json.dumps(config), "snapshot": json.dumps(settings_snapshot(config))}


@answers("internal/admin/export", "status", count=60)
def status(draw, count):
    from src.admin.errors import InvalidRequest
    from src.admin.research_export import ResearchExport

    for _ in range(count):
        config = _configuration(draw)
        if draw.random() < 0.15:
            config = _broken(draw, config)
        # Only what the status reads of the configuration: the zone and the market's hours.
        config = {"trade": {"config": {"general": config["trade"]["config"]["general"]},
                            "rules": [rule for rule in config["trade"]["rules"] if rule["rule_type"] == "market_hours"]}}
        written = draw.choice(("", None, "{broken", json.dumps(config))) if draw.random() < 0.08 else json.dumps(config)
        # Around the changes of the clocks, the ends of the hours and the week's end.
        base = datetime.fromisoformat(draw.choice(("2026-10-25T00:30:00+00:00", "2026-11-01T06:00:00+00:00",
                                                   "2027-03-28T01:00:00+00:00", "2026-12-23T12:00:00+00:00")))
        now = base + timedelta(minutes=draw.choice((0, draw.randint(-10_000, 10_000), 60 * 7, 60 * 8, 60 * 21)))
        saved = draw.choice((None, "{}", "no", '{"enabled": true}', '{"enabled": true, "keep_days": 3}', '{"enabled": 1, "keep_days": 0}',
                             '{"enabled": true, "keep_days": 366}', '{"enabled": true, "keep_days": 2.0}', '{"enabled": false, "keep_days": 7}'))
        days = {}
        for back in draw.sample(range(0, 40), draw.randint(0, 5)):
            name = (now - timedelta(days=back)).date().isoformat()
            days[name] = draw.choice((("manifest.json", "price_bar_10s.csv.gz"),) * 4 + (("price_bar_10s.csv.gz",),))
        if draw.random() < 0.3:
            days[f"{now.date().isoformat()}.part"] = ("manifest.json",)
        if draw.random() < 0.2:
            days["elsewhere"] = ("manifest.json",)
        enabled = draw.choice((None, None, True, False))
        keep_days = draw.choice((None, None, 1, 2, 30, 365, 0, 366, -1))
        with tempfile.TemporaryDirectory() as folder:
            config_path = os.path.join(folder, "config.json")
            if written is not None:
                with open(config_path, "w", encoding="utf-8") as file:
                    file.write(written)
            root = os.path.join(folder, "research")
            os.makedirs(root)
            if saved is not None:
                with open(os.path.join(root, "settings.json"), "w", encoding="utf-8") as file:
                    file.write(saved)
            for name, files in days.items():
                os.makedirs(os.path.join(root, "days", name))
                for one in files:
                    with open(os.path.join(root, "days", name, one), "w", encoding="utf-8") as file:
                        file.write("x" * len(one))
            export = ResearchExport(prices_root=folder, queries=None, config_path=config_path, clock=lambda: now.timestamp())
            before = export.status()
            due = [day.isoformat() for day in export.due_days()]
            refused, after = None, None
            try:
                after = export.update(enabled=enabled, keep_days=keep_days)
            except InvalidRequest as e:
                refused = str(e)
            path = os.path.join(root, "settings.json")
            kept = open(path, encoding="utf-8").read() if os.path.exists(path) else None
            export.prune()
            left = sorted(os.listdir(os.path.join(root, "days"))) if os.path.isdir(os.path.join(root, "days")) else []
        yield {
            "config": written, "now": now.isoformat(), "saved": saved, "days": {name: list(files) for name, files in days.items()},
            "enabled": enabled, "keep_days": keep_days, "status": json.dumps(before), "due": due, "refused": refused,
            "after": None if after is None else json.dumps(after), "kept": kept, "left": left,
        }
