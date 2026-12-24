"""With the operator's actions off, no rule goes live nor is a live one changed; all the rest is as ever."""

import json
import os

from conformance.admin import ta
from conformance.admin.test_ta import OWN, Rules, revision, same_audit

SETTINGS = {
    "admin.actions_enabled": False, "admin.backtests_enabled": False,
    "trade.config.capital_feed": {"enabled": True, "instruments": [{"epic": "US100", "label": "us100"}]},
}


def made(place) -> None:
    ta.files(place)
    # One rule already live, as when actions are switched off later.
    path = os.path.join(place.folder, "var", "lib", "admin", "ta", "rules.json")
    with open(path, encoding="utf-8") as file:
        kept = json.load(file)
    next(rule for rule in kept["rules"] if rule["name"] == "ready")["mode"] = "live"
    with open(path, "w", encoding="utf-8") as file:
        json.dump(kept, file, indent=2)


def test_what_is_refused_and_what_is_not(bench):
    rules = Rules(bench)
    rules.switch("second", "live", status=403, body={"force": True, "licence_checked": True})
    rules.switch("off", "shadow")
    listed = bench.get("/api/ta/rules", own=OWN).json()["rules"]
    live = next(one for one in listed if one["name"] == "ready")
    fields = {key: live[key] for key in ("asset", "side", "bars", "inputs", "alerts", "alert_calls", "confidence_plot", "indice")}
    fields.update(script={"id": live["script"]["id"], "version": 1}, name="other")
    bench.ask("PUT", f"/api/ta/rules/{live['id']}", status=403, each=lambda side: {"json": {**fields, "revision": revision(side)}})
    rules.switch("ready", "shadow")  # leaving live is always allowed, and recorded
    bench.same_messages("telegram_channel")
    assert same_audit(bench)
    bench.same_files("/app/var/lib/admin/ta", own=OWN)
