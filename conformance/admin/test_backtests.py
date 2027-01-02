"""
The console's backtests: every page of the runs told, what is refused, what is changed; then runs really made through it, by
WATA's own programs, on a week of made-up prices in the database.

The scripts' runs need Node 22 on the PATH and the runner built.
"""

import collections
import csv
import datetime
import io
import os
import re

import httpx
import pytest

from conformance.admin import runs
from conformance.admin.test_endpoint import call, tokens  # noqa: F401 (the fixture)
from conformance.admin.world import NOW
from conformance.harness import until
from conformance.admin.runs import OTHER_RULE, PAGES, RULE, RUNS

SETTINGS = {
    "trade.config.capital_feed": {"enabled": True, "instruments": [{"epic": "US100", "label": "us100"}]},
    "admin.mcp_enabled": True,
}
WEEK = runs.a_week(NOW.date())
LAST = WEEK + datetime.timedelta(days=4)
PERIOD = {"from": WEEK.isoformat(), "to": LAST.isoformat()}
MARKET_DAYS = "/api/market-days"
NONE = ("20200101-000000-abcdef", "nothing", "20201301-000000-abcdef")


def made(place) -> None:
    runs.files(place)
    runs.recorded(place, WEEK)


@pytest.fixture(scope="module")
def told() -> dict[str, str]:
    """The runs told, by name."""
    return runs.told()


# ── the runs told ──


def test_every_page_of_every_run(bench, told):
    seen = collections.Counter()
    listed = bench.get(RUNS).json()
    assert len(listed["items"]) > 20 and listed["storage"]["runs"]["bytes"]
    for run in listed["items"]:
        runs.pages_of(bench, run["id"], "2026-10-13", seen)
    never = [page for page in PAGES if not seen[page, 200] and page != "/days/{day}/indicator"]
    assert not never, f"no run answers {never}: {seen}"
    assert all(status in (200, 404, 409, 422) for _, status in seen), seen


def test_the_two_that_were_cut_say_so(bench, told):
    """The console found one under way and one that waited, as it started."""
    for name in ("cut", "never begun"):
        status = bench.get(f"{RUNS}/{told[name]}").json()["status"]
        assert status["state"] == "interrupted" and status["error"], (name, status)


def test_the_lists(bench, told):
    everything = bench.get(RUNS).json()["items"]
    for script in (runs.CROSS, "eeeeeeeeeeee", told["crosses"]):
        its = {one["id"] for one in bench.get(f"{RUNS}?script={script}").json()["items"]}
        assert its == {one["id"] for one in everything if (one["source"].get("script") or {}).get("id") == script}, (script, its)
    for query in ("?script=x", "?script="):
        bench.get(f"{RUNS}{query}", status=422)
    listed = bench.get(f"{RUNS}/configurations").json()
    assert any(one["name"] == "Each evening" for one in listed["items"]), listed["items"]
    for one in listed["items"]:
        bench.get(f"{RUNS}/configurations/{one['id']}")
    for unknown, status in (("0123456789ab", 404), ("x", 422), ("0123456789abc", 422)):
        bench.get(f"{RUNS}/configurations/{unknown}", status=status)
    assert bench.get(f"{RUNS}/{told['replaced']}", status=404).json()["replaced"]
    bench.get(f"{RUNS}/paper")
    bench.get(f"{RUNS}/paper/live")
    bench.get(f"{RUNS}/remake")
    bench.get(f"{RUNS}/turbo-model")
    bench.get(f"{RUNS}/options")
    bench.get(f"{RUNS}/research")


def test_what_there_is_to_run_on(bench, told):
    days = f"from={WEEK - datetime.timedelta(days=2)}&to={LAST + datetime.timedelta(days=2)}"

    def found(asked: str) -> list[dict]:
        return bench.get(f"{RUNS}/coverage?{days}&{asked}", status=200).json()["days"]

    assert sum(day["turbos"]["long"] + day["turbos"]["short"] for day in found("")) > 20
    for asset in ("capital/US100", "dukascopy/us100", "saxo/1", "saxo/101"):
        assert any(day["asset_bars"] for day in found(f"asset={asset}")), asset
    # The entries of each day: those WATA dealt with, by indice, and those a rule raised.
    entries = {}
    for row in bench.place.sql("""
            SELECT indice AS whose, (decided_at AT TIME ZONE 'Europe/Paris')::date AS day, count(*) AS many FROM signal_journal WHERE action IN ('long', 'short') GROUP BY 1, 2
            UNION ALL SELECT rule_id, (raised_at AT TIME ZONE 'Europe/Paris')::date, count(*) FROM ta_signal WHERE action IN ('long', 'short') GROUP BY 1, 2"""):
        entries[row["whose"], str(row["day"])] = row["many"]
    for source, whose in (("journal", "us100"), ("journal&indice=dax", "dax"), (f"ta_signals&rule={RULE}", RULE), (f"ta_signals&rule={OTHER_RULE}&asset=capital/US100", OTHER_RULE)):
        counted = {day["day"]: day["signals"] for day in found(f"source={source}")}
        assert any(counted.values()) and counted == {day: entries.get((whose, day), 0) for day in counted}, (source, counted)
    for asked in ("asset=saxo/7777", "asset=saxo/9999999999", "asset=capital/NONE", "asset=dukascopy/none"):
        assert not any(day["asset_bars"] for day in found(asked)), asked
    for asked in ("source=ta_signals", "source=none", "indice=dax", "indice=x"):
        assert all(day["signals"] is None for day in found(asked)), asked  # not counted
    for asked in ("asset=dukascopy/No", "asset=saxo/x", "asset=other/1", "asset=x", "source=ta_signals&rule=x"):
        bench.get(f"{RUNS}/coverage?{days}&{asked}", status=422)
    for period in ("from=2026-01-01&to=2027-01-01", "from=2026-03-02&to=2026-03-01", "from=2026-03-02", "from=x&to=y"):
        bench.get(f"{RUNS}/coverage?{period}", status=422)
    bench.get(f"{RUNS}/coverage?from=2026-01-01&to=2026-12-31")
    # The days on which the clocks change, one side of the ocean and the other.
    for period in ("from=2026-10-24&to=2026-10-26&source=journal", "from=2026-03-28&to=2026-03-30&asset=capital/US100"):
        assert len(bench.get(f"{RUNS}/coverage?{period}").json()["days"]) == 3, period
    for query in (f"?from={LAST}&to={WEEK}", "?from=2024-01-01&to=2026-01-01", "?from=x"):
        bench.get(f"{RUNS}/execution{query}", status=422)
    [sent] = bench.place.sql("SELECT count(*) AS many FROM order_execution")
    for query in ("", f"?{days}", f"?from={WEEK}", f"?to={LAST}"):
        assert bench.get(f"{RUNS}/execution{query}").json()["orders"] == sent["many"] > 30, query
    assert bench.get(f"{RUNS}/execution?from=2020-01-01&to=2020-02-01").json()["orders"] == 0


def test_a_run_that_cannot_be_made(bench, told):
    chart = {"asset": {"provider": "capital", "key": "US100"}, "side": "bid", "bars": {"type": "time", "timeframe": "1"}}
    journal = {**PERIOD, "source": {"kind": "journal"}, "indice": "us100", "chart": chart}
    of_a_rule = {**PERIOD, "indice": "us100", "chart": chart}
    script = {**PERIOD, "indice": "us100", "source": {"kind": "pine", "script": {"id": runs.CROSS, "version": 1}, **chart, "inputs": [], "alerts": [{"title": "Enter Long", "action": "long"}]}}
    for body, why in (
        ([], "Input should be a"), ("x", "Input should be a"), (None, "Field required"),
        ({}, "The first day is a day, YYYY-MM-DD"), ({"from": "2026-10-13"}, "The last day is a day, YYYY-MM-DD"), ({**PERIOD}, "The indice is one the trader takes: us100, dax"),
        ({**journal, "from": "2026-13-01"}, "The period is two days"), ({**journal, "to": "2025-01-01"}, "The period ends before it starts"),
        ({**journal, "to": "2099-01-01"}, "A period of 365 days at most"), ({**journal, "from": "2024-01-01"}, "A period of 365 days at most"),
        ({**journal, "indice": "none"}, "The indice is one the trader takes"), ({**journal, "turbos": "none"}, "The turbos are the recorded ones or made up from the index"),
        ({**of_a_rule, "source": {"kind": "none"}}, "The signals are a Pine script's, those WATA received, or those a rule raised"), ({**of_a_rule, "source": {"kind": "ta_signals"}}, "The signals a rule raised are named by the rule"),
        ({**of_a_rule, "source": {"kind": "ta_signals", "rule": {"id": "x"}}}, "The signals a rule raised are named by the rule"),
        ({**journal, "changes": {"none": 1}}, "'none' is not a setting a backtest can change"), ({**journal, "changes": {"capital": -5}}, "'Account at the start' must be between 1 and"),
        ({**journal, "changes": {"stoploss_percent": "x"}}, "'Stop-loss' needs a number"), ({**journal, "name": 3}, "The name is a text"), ({**journal, "tags": "x"}, "Tags are texts"),
        ({**journal, "baseline": {"repetitions": 9999}}, "0 to 500 repetitions"), ({**journal, "sweep": {"axes": []}}, "A sweep tries one or two settings"),
        ({**journal, "sweep": {"axes": [{"kind": "setting", "name": "none", "values": [1, 2]}]}}, "'none' is not a setting a backtest can change"),
        ({**journal, "sweep": {"axes": [{"kind": "input", "name": "in_0", "values": [1, 2]}]}}, "'in_0' is not an input of the script"),
        ({**script, "source": {**script["source"], "script": {"id": runs.CROSS, "version": 9}}}, "'Cross' has no version 9"),
        ({**script, "source": {**script["source"], "alerts": []}}, "No alert of the script is made a signal: map one to an action"),
    ):
        said = bench.post(RUNS, body, status=422).text
        assert why in said, (body, said)
    said = bench.post(RUNS, {**journal, "from": "2020-01-06", "to": "2020-01-07"}, status=409).json()
    assert said["detail"] == "WATA received no signal of entry in that period"


def test_a_run_that_is_not_there(bench, told):
    for run in (*NONE, told["replaced"]):
        for page in PAGES:
            bench.get(f"{RUNS}/{run}{page.format(day='2026-10-13')}", status=404)
        for method, page, body in (
            ("PATCH", "", {"name": "x"}), ("POST", "/cancel", None), ("DELETE", "", None), ("POST", "/caps-off", None), ("POST", "/reference", None),
            ("POST", "/stress", None), ("POST", "/stress?kind=noise", None), ("POST", "/model-check", None),
            ("POST", "/cells/1/run", None), ("POST", "/to-live/preview", {"settings": ["stoploss_percent"]}), ("POST", "/to-live/apply", {"settings": ["stoploss_percent"], "revision": "x"}),
        ):
            bench.ask(method, f"{RUNS}/{run}{page}", status=404, **({"json": body} if body is not None else {}))
        bench.post(f"{RUNS}/{run}/propfirms", {}, status=409)  # LuxAlgo's tools are off, whichever the run


def test_what_a_run_is_not_for(bench, told):
    once, reference, stressed, checked = "Only a finished run of one combination", "Only a finished run can be a reference", "Only a finished run can be stressed", "Only a finished run on the recorded turbos"
    for name, page, body, status, why in (
        ("idea", "/cancel", None, 409, "Only a backtest that is waiting or running can be stopped"), ("sweep", "/caps-off", None, 409, once), ("failed", "/caps-off", None, 409, once),
        ("uncapped", "/caps-off", None, 409, once), ("sweep", "/reference", None, 409, reference), ("killed", "/reference", None, 409, reference), ("stress", "/reference", None, 409, reference),
        ("sweep", "/stress", None, 409, stressed), ("killed", "/stress", None, 409, stressed), ("idea", "/stress?kind=none", None, 409, "A stress is one of fills, noise"),
        ("idea", "/model-check", None, 409, checked), ("sweep", "/model-check", None, 409, checked), ("idea", "/cells/1/run", None, 409, "Only a finished sweep has combinations to run"),
        ("sweep", "/cells/99/run", None, 422, "No such combination"), ("sweep", "/cells/x/run", None, 422, "int_parsing"), ("journal", "/propfirms", {}, 409, "LuxAlgo's tools are switched off"),
        ("journal", "/propfirms", {"risk_percent": 0}, 422, "risk_percent"), ("journal", "/propfirms", {"risk_percent": 1.5, "product_type": "none"}, 422, "product_type"),
        ("sweep", "/to-live/preview", {"settings": []}, 422, "settings"), ("journal", "/to-live/preview", {"settings": ["none"]}, 422, "or not a setting"),
        ("journal", "/to-live/preview", {}, 422, "Field required"), ("damaged", "/to-live/preview", {"settings": ["stoploss_percent"]}, 409, "The settings this run was made with cannot be read"),
        ("fixed", "/to-live/apply", {"settings": ["stoploss_percent"], "revision": "0"}, 422, "No longer different from WATA's settings"),
    ):
        said = bench.post(f"{RUNS}/{told[name]}{page}", body, status=status).text
        assert why in said, (name, page, said)


def test_what_is_refused(bench, told):
    its, idea = f"/configurations/{told['configuration']}", f"/{told['idea']}"
    for method, path, body, status in (
        ("POST", "/remove", {}, 422), ("POST", "/remove", {"ids": "x"}, 422), ("POST", "/remove", {"ids": ["x"] * 201}, 422), ("POST", "/remove", {"ids": [1]}, 422),
        ("POST", "/favourites", {"ids": ["x"]}, 422), ("POST", "/favourites", {"ids": [], "favourite": "x"}, 422),
        ("PUT", "/research", {"keep_days": 0}, 422), ("PUT", "/research", {"keep_days": "x"}, 422), ("PUT", "/research", [], 422),
        ("POST", "/turbo-model", {}, 422), ("POST", "/turbo-model", {"from": "2026-10-13"}, 422), ("POST", "/turbo-model", {"from": "2026-10-13", "to": "2026-10-12"}, 422),
        ("POST", "/turbo-model", {"from": "2025-01-01", "to": "2026-10-12"}, 422), ("POST", "/turbo-model", {"from": "2099-01-01", "to": "2099-01-02"}, 422),
        ("POST", "/remake", {}, 422), ("POST", "/remake", {"runs": []}, 422), ("POST", "/remake", {"stale": "x"}, 422), ("POST", "/remake", {"runs": ["x"]}, 404),
        ("POST", "/remake", {"runs": [told["of today"]]}, 409),
        ("POST", "/paper/x/report", None, 422), ("POST", "/paper/0a0a0a0a0a0a/report", None, 404), ("POST", f"/paper/{RULE}/report", None, 409),
        ("POST", "/configurations/0123456789ab/extend", None, 404), ("PATCH", "/configurations/0123456789ab", {"name": "x"}, 404), ("PATCH", its, {"name": "x" * 201}, 422),
        ("PATCH", its, {"nightly": {"on": "x"}}, 422), ("PATCH", its, {"nightly": {"from": "x"}}, 422), ("PATCH", its, {"nightly": {"from": "2099-01-01"}}, 422),
        ("PATCH", idea, {"name": "x" * 500}, 422), ("PATCH", idea, {"tags": ["x"] * 99}, 422), ("PATCH", idea, {"tags": 3}, 422), ("PATCH", idea, {"favourite": "x"}, 422), ("PATCH", idea, [], 422),
    ):
        bench.ask(method, RUNS + path, status=status, **({"json": body} if body is not None else {}))
    # And what is asked of none, which is taken.
    before = bench.get(RUNS + idea).json()
    bench.post(f"{RUNS}/remove", {"ids": []})
    bench.post(f"{RUNS}/favourites", {"ids": ["x", *NONE], "favourite": True})
    bench.ask("PATCH", RUNS + idea, json={}, status=200)
    assert bench.get(RUNS + idea).json() == before


def test_whoever_is_not_signed_in_reads_nothing(bench, told):
    for method, path in (("GET", ""), ("POST", ""), ("GET", "/options"), ("GET", f"/{told['idea']}"), ("DELETE", f"/{told['idea']}"), ("POST", f"/{told['idea']}/to-live/apply")):
        answer = httpx.request(method, bench.service.url + RUNS + path, headers={"Origin": bench.service.url}, json={} if method == "POST" else None)
        assert answer.status_code == 401 and set(answer.json()) == {"detail"}, (method, path, answer.text)


# ── what is changed ──


def test_what_is_changed(bench, told):
    named = ("name", "tags", "favourite")

    def now(name: str) -> dict:
        """What the run is called, as its page and its own file say it."""
        shown = bench.get(f"{RUNS}/{told[name]}").json()
        asked = runs.left(bench, told[name])["request.json"]
        assert (shown["name"], shown["tags"], shown["favourite"]) == (asked["name"], asked["tags"], asked.get("favourite", False)), (shown, asked)
        return {key: shown[key] for key in named}

    for name, body, changed in (("idea", {"name": "Une idée"}, {"name": "Une idée"}), ("idea", {"tags": ["z", " b ", "z"]}, {"tags": ["z", "b"]}),
                                ("fixed", {"tags": [], "favourite": True}, {"tags": [], "favourite": True}), ("fixed", {"favourite": False}, {"favourite": False}),
                                ("cut", {"name": "x" * 120}, {"name": "x" * 120}), ("journal", {"name": None, "tags": None, "favourite": None}, {})):
        before = now(name)
        bench.ask("PATCH", f"{RUNS}/{told[name]}", json=body, status=200)
        assert now(name) == {**before, **changed}, (name, body)
    before = now("fixed")
    assert bench.ask("PATCH", f"{RUNS}/{told['fixed']}", json={"name": "", "tags": ["y"]}, status=422).json()["detail"] == "The name is needed"
    assert now("fixed") == before
    bench.post(f"{RUNS}/favourites", {"ids": [told["raised"], told["sweep"], *NONE], "favourite": True})
    bench.post(f"{RUNS}/favourites", {"ids": [told["raised"]], "favourite": False})
    assert (now("raised")["favourite"], now("sweep")["favourite"]) == (False, True)


def test_the_references(bench, told):
    """What the paper days of a rule are judged against, and what WATA's own trades are."""
    for name in ("fixed", "raised"):
        said = bench.post(f"{RUNS}/{told[name]}/reference", status=409).json()["detail"]
        assert said.startswith("This run was not made from a signal rule nor of the signals"), said
    for name in ("reference", "journal"):
        bench.post(f"{RUNS}/{told[name]}/reference")
    assert runs.folder(bench, "paper")["references.json"] == {RULE: told["reference"], "live": told["journal"]}
    paper = bench.get(f"{RUNS}/paper").json()
    assert (paper["rules"][RULE]["reference"]["run_id"], paper["live"]["reference"]["run_id"]) == (told["reference"], told["journal"]), paper
    assert paper["rules"][OTHER_RULE]["reference"] is None, paper


def test_a_configuration_is_named(bench, told):
    its = f"{RUNS}/configurations/{told['configuration']}"
    # Named by nobody, it goes by the name of its runs.
    for body, name, given in (({"name": "Otherwise"}, "Otherwise", True), ({"name": None}, "Cross each minute", False), ({"name": " été ", "nightly": {}}, "été", True), ({"nightly": {"telegram": False}}, "été", True)):
        for said in (bench.ask("PATCH", its, json=body, status=200), bench.get(its)):
            assert [said.json()["configuration"][key] for key in ("name", "named")] == [name, given], (body, said.text[:500])
        assert runs.folder(bench, "configurations")["index.json"][told["configuration"]].get("name") == (name if given else None), body
    nightly = runs.folder(bench, "configurations")["index.json"][told["configuration"]]["nightly"]
    assert (nightly["on"], nightly["telegram"]) == (False, False), nightly


def test_what_is_applied_to_wata(bench, told):
    """A run's settings, in the live configuration: previewed, applied, and what the page says since."""
    for name in ("of today", "capped"):
        offered = bench.get(f"{RUNS}/{told[name]}/to-live").json()
        chosen = [row["setting"] for row in offered["differences"] if row["apply"]]
        assert chosen, offered
        bench.post(f"{RUNS}/{told[name]}/to-live/preview", {"settings": chosen})
    path = f"{RUNS}/{told['of today']}/to-live"
    reviewed = {"settings": ["stoploss_percent"], "revision": bench.get(path).json()["revision"]}
    bench.post(f"{path}/apply", reviewed)
    bench.post(f"{path}/apply", reviewed, status=422)  # it differs no longer
    bench.post(f"{RUNS}/{told['capped']}/to-live/apply", {**reviewed, "settings": ["day_profit_target"]}, status=409)  # config.json moved on since it was reviewed
    since = bench.get(path).json()
    assert since["differences"] == [] and since["revision"] != reviewed["revision"], since
    configured = bench.files("/app/etc")["config-0.json"]["trade"]["config"]["position_management"]["performance_thresholds"]
    assert configured["stoploss_percent"] == -12.5, configured


def test_what_is_removed(bench, told):
    bench.ask("DELETE", f"{RUNS}/{told['cancelled']}", status=204)
    bench.ask("DELETE", f"{RUNS}/{told['cancelled']}", status=404)
    said = bench.post(f"{RUNS}/remove", {"ids": [told["killed"], told["failed"], told["stress"], *NONE, told["killed"]]}).json()
    assert said["removed"] == [told["killed"], told["failed"], told["stress"]], said
    assert said["kept"] == [{"id": run, "reason": "No such backtest"} for run in (*NONE, told["killed"])], said
    bench.ask("DELETE", f"{RUNS}/{told['chosen']}", status=204)
    for name in ("cancelled", "killed", "failed", "stress", "chosen"):
        bench.get(f"{RUNS}/{told[name]}", status=404)
        assert not runs.left(bench, told[name]), name
    # The runs of the backtester of before, whose folders stand beside: its own alone go.
    for left in ("20250101-120000-abcdef/summary.json", "_another/kept.json"):
        path = os.path.join(bench.place.folder, "var", "lib", "backtests", left)
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, "w", encoding="utf-8") as file:
            file.write("{}")
    former = bench.get(RUNS).json()["storage"]["former"]
    assert former == {"bytes": 2, "count": 1}, former
    assert bench.ask("DELETE", f"{RUNS}/former", status=200).json() == {"removed": 1}
    former = bench.get(RUNS).json()["storage"]["former"]
    assert former == {"bytes": 0, "count": 0}, former
    left = {name.partition("/")[0] for name in bench.files("/app/var/lib/backtests")}
    assert {"runs", "paper", "configurations", "_another"} <= left and "20250101-120000-abcdef" not in left, left
    assert runs.left(bench, told["idea"]), "a run nobody removed"


# ── runs really made ──

CHART = {"asset": {"provider": "capital", "key": "US100"}, "side": "bid", "bars": {"type": "time", "timeframe": "1"}}


def crosses(told, **more) -> dict:
    return {"kind": "pine", "script": {"id": told["crosses"], "version": 1}, **CHART, "inputs": [{"id": "in_0", "var": "length", "title": "Length", "value": 4}], "history_days": 0,
            "alerts": [{"title": "Enter Long", "action": "long"}, {"title": "Enter Short", "action": "short"}, {"title": "Out", "action": "close-position"}], **more}


@pytest.fixture(scope="module")
def really(bench, told) -> list[str]:
    """Runs asked one after the other: their names, once all are over."""
    few = {"repetitions": 5, "seed": 3}
    alive = {"capital": 1000, "trading_start_hour": 0, "trading_end_hour": 24, "max_signal_age_seconds": 3600, "turbo_min_price": 0.5, "min_confidence": 0, "max_trades_per_day": 0}
    journal = {**PERIOD, "source": {"kind": "journal"}, "indice": "us100", "chart": CHART, "baseline": few, "changes": alive}
    runs.asked(bench, "signals", RUNS, {**journal, "name": "The signals", "tags": ["real"]})
    runs.asked(bench, "of a rule", RUNS, {**journal, "source": {"kind": "ta_signals", "rule": {"id": RULE, "name": "Cross on R60"}}})
    runs.asked(bench, "with caps", RUNS, {**journal, "changes": {**alive, **runs.CAPS}, "name": ""})
    runs.asked(bench, "drawn fills", RUNS, {**journal, "changes": {**alive, "execution": "measured"}})
    runs.asked(bench, "swept", RUNS, {**journal, "baseline": None, "sweep": {
        "axes": [{"kind": "setting", "name": "stoploss_percent", "values": [-4, -8]}, {"kind": "setting", "name": "order_seconds", "values": [1, 20]}],
        "held_out": 0.4, "walk_forward": {"train_days": 2, "test_days": 1}}})
    names = ["signals", "of a rule", "with caps", "drawn fills", "swept"]
    if runs.runs_scripts():
        runs.asked(bench, "scripted", RUNS, {**PERIOD, "source": crosses(told), "indice": "us100", "baseline": few, "changes": alive, "name": "Crosses, été"})
        runs.asked(bench, "scripts swept", RUNS, {**PERIOD, "source": crosses(told, inputs=[]), "indice": "us100", "changes": alive, "name": "Lengths",
                                                  "sweep": {"axes": [{"kind": "input", "name": "in_0", "values": [4, 7]}]}})
        names += ["scripted", "scripts swept"]
    assert set(runs.ended(bench, *names)) == {"done"}

    bench.ask("POST", f"{RUNS}/turbo-model", json=PERIOD, status=202)
    until(lambda: bench.get(f"{RUNS}/turbo-model").json()["state"] != "running", 90, every=0.2)
    for name, path in (("worse fills", "<signals>/stress"), ("noisy fills", "<signals>/stress?kind=noise"), ("without caps", "<with caps>/caps-off"),
                       ("made up", "<signals>/model-check"), ("a cell", "<swept>/cells/1/run")):
        runs.asked(bench, name, f"{RUNS}/{path}")
        names.append(name)
    if "scripts swept" in names:
        runs.asked(bench, "a cell of scripts", f"{RUNS}/<scripts swept>/cells/1/run", {"titles": {"in_0": "Length"}})
        names.append("a cell of scripts")
    assert set(runs.ended(bench, *names)) == {"done"}
    return names


def test_the_runs_made(bench, really):
    traded = {}
    for name in really:
        left = runs.left(bench, name)
        assert "summary.json" in left, name
        traded[name] = len(left.get("trades.json") or [])
    # How many is the calendar's: a week with a holiday has fewer than another.
    assert traded["signals"] and traded["of a rule"], traded
    assert runs.left(bench, "drawn fills")["summary.json"]["made_with"]["execution"]["kind"] == "measured"
    assert runs.left(bench, "signals").keys() >= {"baseline.json", "edge.json", "reconciliation.json", "day_kinds.json"}
    made = bench.get(f"{RUNS}/<signals>").json()
    assert (made["summary"]["made_with"]["code"], made["stale"]) == (runs.CODE, False), made["summary"]["made_with"]


def test_a_combination_is_named_by_the_title_of_its_input(bench, really):
    if "a cell of scripts" not in really:
        pytest.skip("No script is run here")
    made = bench.get(f"{RUNS}/<a cell of scripts>").json()
    assert made["name"] == "Lengths (Length 7)", made["name"]
    assert made["request"]["source"]["rule"]["inputs"] == [{"id": "in_0", "var": None, "title": "Length", "value": 7}]


def test_the_turbos_measured(bench, really):
    model = bench.get(f"{RUNS}/turbo-model").json()
    assert model["state"] == "done" and model["measure"], model
    assert runs.folder(bench, "_turbo_model")["calibration.json"]["directions"]


def test_every_page_of_the_runs_made(bench, really):
    seen = collections.Counter()
    for name in really:
        for day in (WEEK, WEEK + datetime.timedelta(days=3)):
            runs.pages_of(bench, f"<{name}>", day.isoformat(), seen)
    never = [page for page in PAGES if not seen[page, 200]]
    assert not never or never == ["/days/{day}/indicator"] and not runs.runs_scripts(), f"no run answers {never}: {seen}"
    # The list, the newest first, and the configurations they belong to.
    listed = [one["id"] for one in bench.get(RUNS).json()["items"]]
    assert listed == sorted(listed, reverse=True) and {bench.own[name] for name in really} <= set(listed), listed
    its = {name: bench.get(f"{RUNS}/<{name}>").json()["configuration"] for name in ("signals", "with caps", "swept", "worse fills", "made up")}
    assert len({its["signals"], its["with caps"], its["swept"]}) == 3 and its["worse fills"] == its["made up"] == its["signals"], its
    shown = {one["id"]: one for one in bench.get(f"{RUNS}/configurations").json()["items"]}
    assert shown[its["signals"]]["name"] == "The signals" and shown[its["signals"]]["latest"]["id"] == bench.own["signals"], shown[its["signals"]]


def test_what_other_pages_read_of_the_runs(bench, really):
    """What each configuration made on each kind of day, on the Market days' pages; the runner's answers, which the Disk page cleans."""
    runs.kinds_known(bench)
    for page in ("", "?by=gap", "?by=before", f"/days/{WEEK}", f"/days/{WEEK}?every=true", f"/days/{LAST}?every=true&real=false", "/calibration", "/today"):
        bench.get(f"{MARKET_DAYS}{page}")
    made = [f"configurations={one['id']}" for one in bench.ask("GET", f"{RUNS}/configurations").json()["items"][:3]]
    for query in ("window=us&by=before", f"{made[0]}&real=false", "&".join(made)):
        for page in ("?", f"/days/{WEEK}?", f"/days/{LAST}/alike?", f"/days/{WEEK}/alike?every=true&"):
            bench.get(f"{MARKET_DAYS}{page}{query}")
    shown = bench.ask("GET", f"{MARKET_DAYS}/days/{WEEK}?every=true").text
    assert any(run in shown for run in bench.own.values()), shown[:2000]
    # And what Claude reads of them, through its endpoint.
    chosen = [one.removeprefix("configurations=") for one in made]
    for more in ({"configurations": chosen[:1]}, {"configurations": chosen, "window": "us"}, {"configurations": chosen, "real": False}):
        call(bench, "market_days", more)
        call(bench, "market_days", {"part": "table", "by": "before", **more})
        for day in (WEEK, LAST):
            call(bench, "market_days", {"part": "session", "day": day.isoformat(), **more})
    for more in ({}, {"window": "us"}):
        call(bench, "day_map", {"part": "kind", **more}, refused=True)  # which kind?
        for day in (WEEK, LAST):
            call(bench, "day_map", {"day": day.isoformat(), **more})
            call(bench, "day_map", {"part": "similar", "day": day.isoformat(), **more})

    def answers() -> dict:
        return next(one for one in bench.get("/api/system/disk/cleanups").json()["items"] if one["id"] == "signal_cache")

    before = answers()
    assert bool(before["files"]) is bool(before["bytes"]) is before["available"] is runs.runs_scripts(), before
    taken = bench.post("/api/system/disk/cleanups/signal_cache").json()
    assert taken == {"action": "signal_cache", "removed": before["files"], "bytes": before["bytes"]}, taken
    after = answers()
    assert (after["files"], after["available"]) == (0, False), after


PARTS = ("summary", "edge", "breakdowns", "baseline", "sweep", "reconciliation", "model_check", "settings", "r_series", "autopsy", "decomposition")


def test_what_claude_reads_of_the_runs(bench, told, really):
    """Claude's tools on finished runs, on a sweep, and on runs that did not finish: what they say is what the pages do."""
    listed = [one["id"] for one in bench.get(RUNS).json()["items"]]
    said = call(bench, "backtest_list", {})
    assert [one["id"] for one in said["items"]] == listed[:len(said["items"])] and said["total"] == len(listed), said
    assert [one["id"] for one in call(bench, "backtest_list", {"limit": 3, "offset": 2})["items"]] == listed[2:5]
    for maker in ("claude", "operator"):
        assert all(one["made_by"] == maker for one in call(bench, "backtest_list", {"made_by": maker, "limit": 2})["items"]), maker
    call(bench, "backtest_list", {"limit": 0}, refused=True)
    assert call(bench, "backtest_options", {})["fields"] == bench.get(f"{RUNS}/options").json()["fields"]
    # What each has nothing to say of. LuxAlgo's simulator takes ten trades, which a week has or not.
    unfinished = {"breakdowns", "sweep", "r_series", "autopsy"}
    for run, nothing in (("<signals>", {"sweep"}), ("<swept>", {"breakdowns", "r_series", "autopsy"}), ("<with caps>", {"sweep"}), ("<made up>", {"sweep"}),
                         (told["capped"], {"sweep", "r_series"}), (told["journal"], {"sweep", "r_series"}), (told["sweep"], {"r_series", "autopsy"}), (told["check"], {"sweep", "r_series"}),
                         (told["cut"], unfinished), (told["never begun"], unfinished), (told["damaged"], unfinished)):
        for part in PARTS:
            call(bench, "backtest_result", {"run_id": run, "part": part}, refused=None if part == "r_series" and run.startswith("<") else part in nothing)
        call(bench, "backtest_result", {"run_id": run, "part": "everything"}, refused=True)
    for gone in (told["killed"], *NONE):
        call(bench, "backtest_result", {"run_id": gone, "part": "summary"}, refused=True)
    made = bench.get(f"{RUNS}/<signals>").json()
    said = call(bench, "backtest_result", {"run_id": "<signals>", "part": "summary"})
    assert (said["id"], said["name"], said["state"]) == (made["id"], made["name"], "done"), said
    assert list(call(bench, "backtest_result", {"run_id": "<signals>", "part": "breakdowns", "group": "direction"})["groups"]) == ["direction"]
    call(bench, "backtest_result", {"run_id": "<signals>", "part": "breakdowns", "group": "nothing"}, refused=True)

    its = {"run_id": "<signals>"}
    traded = bench.get(f"{RUNS}/<signals>/trades").json()
    traded = traded["items"] if isinstance(traded, dict) else traded
    grouped = {one["id"]: one["exit_group"] for one in call(bench, "backtest_trades", its)["items"]}
    assert list(grouped) == [one["id"] for one in traded], grouped
    by_result = [one["id"] for one in sorted(traded, key=lambda one: one["performance_percent"])]
    assert [one["id"] for one in call(bench, "backtest_trades", {**its, "order": "best"})["items"]] == by_result[::-1]
    assert [one["id"] for one in call(bench, "backtest_trades", {**its, "order": "worst", "limit": 3})["items"]] == by_result[:3]
    assert "candidates" in call(bench, "backtest_trades", {**its, "candidates": True, "limit": 2})["items"][0]
    for more in ({}, {"candidates": True}, {"offset": 1000}):  # a file is whole, wherever a page would begin
        assert len(list(csv.DictReader(io.StringIO(call(bench, "backtest_trades", {**its, "format": "csv", **more}))))) == len(traded)
    for more, wanted in (({"direction": "long", "day": WEEK.isoformat()}, [one["id"] for one in traded if one["direction"] == "long" and one["day"] == WEEK.isoformat()]),
                         ({"exit_group": "Stop-loss"}, [number for number, group in grouped.items() if group == "Stop-loss"]), ({"offset": 1000}, [])):
        assert [one["id"] for one in call(bench, "backtest_trades", {**its, **more})["items"]] == wanted, more
    for more in ({"order": "luck"}, {"format": "xml"}, {"run_id": "<swept>"}):
        call(bench, "backtest_trades", {**its, **more}, refused=True)

    days = [(WEEK + datetime.timedelta(days=more)).isoformat() for more in range(5)]
    for more, wanted in (({}, days), ({"day": WEEK.isoformat()}, days[:1]), ({"limit": 1, "offset": 1}, days[1:2])):
        assert [one["day"] for one in call(bench, "backtest_days", {**its, **more})["items"]] == wanted, more
    assert [row["day"] for row in csv.DictReader(io.StringIO(call(bench, "backtest_days", {**its, "format": "csv"})))] == days
    signals = runs.left(bench, "signals")["signals.json"]
    for more, wanted in (({}, len(signals)), ({"day": WEEK.isoformat()}, sum(one["day"] == WEEK.isoformat() for one in signals)), ({"fate": "refused"}, sum(one["fate"] == "refused" for one in signals)),
                         ({"limit": 2, "offset": 1}, len(signals))):
        assert call(bench, "backtest_signals", {**its, **more})["total"] == wanted, more
    call(bench, "backtest_signals", {**its, "format": "csv"})
    call(bench, "backtest_signals", {**its, "fate": "luck"}, refused=True)
    for others in (["<with caps>", told["journal"]], ["<swept>"]):
        assert len(call(bench, "backtest_compare", {"run_ids": ["<signals>", *others]})["runs"]) == 1 + len(others)
    call(bench, "backtest_compare", {"run_ids": ["<signals>", NONE[0]]}, refused=True)
    for more in ({"day": WEEK.isoformat()}, {"day": WEEK.isoformat(), "bars": "R60", "inputs": {"in_0": 7}, "rows": 20},
                 {"day": LAST.isoformat(), "asset": "capital/US100", "side": "ask", "picture": False}):
        call(bench, "chart_view", {"run_id": "<signals>", **more})
        if runs.runs_scripts():
            call(bench, "chart_view", {"run_id": "<scripted>", **more})


def test_what_claude_reads_of_the_rules(bench, told, really):
    assert {one["id"] for one in call(bench, "rule_list", {})["rules"]} == {one["id"] for one in bench.get("/api/ta/rules").json()["rules"]}
    for owner, refused in (({}, False), ({"owner": "live"}, False), ({"owner": RULE}, False), ({"owner": "nothing"}, True)):
        call(bench, "edge_watch", owner, refused=refused)
    for more, refused in (({}, False), ({"part": "calibration"}, False), ({"part": "day", "day": WEEK.isoformat()}, True), ({"part": "day"}, True), ({"part": "nothing"}, True)):
        call(bench, "rule_live_check", {"rule_id": RULE, **more}, refused=refused)
    for more in ({}, {"tolerance_seconds": 3600}):
        call(bench, "rule_compare", {"rule_id": RULE, "day": WEEK.isoformat(), **more})


def test_what_claude_reads_of_what_was_recorded(bench):
    """The data tools over days that have trades, orders and refusals: held to the rows they were drawn from."""
    since = {"start_day": PERIOD["from"], "end_day": PERIOD["to"]}
    [closed] = bench.place.sql("SELECT count(*) AS many FROM turbo_data_position WHERE position_status = 'Closed'")
    said = call(bench, "data_trades", since)
    assert said["total"] == closed["many"] > 20, (said["total"], closed)
    assert [row["position_id"] for row in call(bench, "data_trades", {**since, "limit": 2, "offset": 1})["items"]] == [row["position_id"] for row in said["items"][1:3]]
    assert len(list(csv.DictReader(io.StringIO(call(bench, "data_trades", {**since, "format": "csv"}))))) == closed["many"]
    for row in said["items"][:3]:
        whole = call(bench, "data_position", {"position_id": str(row["position_id"])})
        assert str(whole["position"]["position_id"]) == str(row["position_id"]), whole
    for tool, more in (("data_orders", {}), ("data_execution", {}), ("data_execution", {"part": "ledger"}), ("data_execution", {"part": "trades", "limit": 3}),
                       ("data_signals", {}), ("data_signals", {"kind": "engine", "rule_id": RULE})):
        call(bench, tool, {**since, **more})
    for tool, more in (("data_trades", {"format": "xml"}), ("data_signals", {"kind": "nothing"})):
        call(bench, tool, {**since, **more}, refused=True)


def test_what_is_made_again(bench, told, really):
    """A run made with older code, whose days nobody recorded: made again, and folded under the new one."""
    names = ("fixed", "raised") if runs.runs_scripts() else ("raised",)
    answer = bench.post(f"{RUNS}/remake", {"runs": [told[name] for name in names]}, status=202).json()
    assert answer["remaking"], answer
    assert (answer["remaking"]["total"], answer["remaking"]["failed"]) == (len(names), []), answer
    for name in names:
        by = until(lambda: bench.get(f"{RUNS}/{told[name]}").json().get("remade_by"), 90, every=0.2)  # noqa: B023 (asked at once)
        bench.own[f"{name} again"] = by
        before, again = runs.left(bench, told[name]), bench.get(f"{RUNS}/<{name} again>").json()
        assert before["remade.json"]["by"] == by == again["id"] and (again["status"]["state"], again["stale"], again["remade_from"]) == ("done", False, told[name]), again
        # The same run, on today's code: what was asked, and the settings.
        since = runs.left(bench, f"{name} again")
        assert since["settings.json"] == before["settings.json"]
        for key in ("name", "tags", "from", "to", "source", "chart", "changes", "baseline"):
            assert since["request.json"][key] == before["request.json"][key], key


def test_what_was_to_be_made_again_is_let_go(bench, told, really):
    before = bench.get(f"{RUNS}/remake").json()
    assert before["runs"] >= before["claude"] > 0 and before["seconds"] > 0, before  # those made with older code
    bench.ask("DELETE", f"{RUNS}/remake", status=200)
    assert bench.get(f"{RUNS}/remake").json() == before


# A run that takes its time.
LONG = {**PERIOD, "source": {"kind": "journal"}, "indice": "us100", "chart": CHART, "baseline": {"repetitions": 500, "seed": 1}}


def test_one_under_way_holds_back_the_consoles_restart(bench, told, really):
    """What a restart of the console would stop is said beside it on the System page, as long as it lasts."""
    def refused() -> str | None:
        return next(one["refusal"] for one in bench.get("/api/system/services").json()["services"] if one["id"] == "admin")

    assert refused() is None
    names = ("held by", "then by", "and by")  # one after the other: a quick machine makes the first between two looks
    for name in names:
        bench.own[name] = bench.post(RUNS, LONG, status=202).json()["id"]
    now = until(refused, every=0.05)
    for name in names:
        bench.ask("POST", f"{RUNS}/<{name}>/cancel", status=(200, 409))  # a quick one is over
    assert re.fullmatch("[123] backtests? running", now), now


def test_one_that_waits_is_stopped(bench, told, really):
    """One stopped while another is being made: nothing of it is made."""
    names = ("the first", "the second", "stopped")
    # at once, so that the last is stopped before its turn on a quick machine too
    for name in names:
        bench.own[name] = bench.post(RUNS, LONG, status=202).json()["id"]
    bench.post(f"{RUNS}/<stopped>/cancel")
    assert runs.ended(bench, "stopped") == ["cancelled"]
    left = runs.left(bench, "stopped")
    assert left["status.json"]["state"] == "cancelled" and not left.keys() & {"summary.json", "trades.json", "output.log"}, list(left)
    for name in names[:2]:
        bench.ask("POST", f"{RUNS}/<{name}>/cancel", status=(200, 409))  # refused of one that is over
    bench.post(f"{RUNS}/<stopped>/cancel", status=409)
