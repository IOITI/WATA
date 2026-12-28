"""
The console's backtests: every page of runs told once and copied to both sides, what is refused, what is changed; then runs
really made through both consoles, each by its own language's program, on a week of made-up prices in the database.

The scripts' runs need Node 22 on the PATH and the runner built.
"""

import collections
import datetime
import json
import os

import pytest

from conformance.admin import runs
from conformance.admin.runs import PAGES, RUNS
from conformance.admin.test_endpoint import call, tokens  # noqa: F401 (the fixture)
from conformance.admin.world import NOW
from conformance.harness import until
from conformance.reference.console_runs import OTHER_RULE, RULE

SETTINGS = {
    "trade.config.capital_feed": {"enabled": True, "instruments": [{"epic": "US100", "label": "us100"}]},
    "admin.mcp_enabled": True,
    "webserver.app_secret": "one of the bench's own",  # Python's programs warn of the default one, in what a failed run says
}
WEEK = runs.a_week(NOW.date())
LAST = WEEK + datetime.timedelta(days=4)
PERIOD = {"from": WEEK.isoformat(), "to": LAST.isoformat()}
MARKET_DAYS = "/api/market-days"
NONE = ("20200101-000000-abcdef", "nothing", "20201301-000000-abcdef")

TIMES = runs.OWN


@pytest.fixture(scope="module", autouse=True)
def their_programs(programs) -> None:
    runs.programs_beside(programs)


def made(place) -> None:
    runs.files(place)
    runs.recorded(place, WEEK)


@pytest.fixture(scope="module")
def told() -> dict[str, str]:
    """The runs told, by name."""
    return runs.told()[1]


# ── the runs told ──


def test_every_page_of_every_run(bench, told):
    seen = collections.Counter()
    listed = bench.get(RUNS, own=TIMES).json()
    assert len(listed["items"]) > 20 and listed["storage"]["runs"]["bytes"]
    for run in listed["items"]:
        runs.pages_of(bench, run["id"], "2026-10-13", seen)
    never = [page for page in PAGES if not seen[page, 200] and page != "/days/{day}/indicator"]
    assert not never, f"no run answers {never}: {seen}"
    assert all(status in (200, 404, 409, 422) for _, status in seen), seen


def test_the_two_that_were_cut_say_so(bench, told):
    """The consoles found one under way and one that waited, as they started."""
    for name in ("cut", "never begun"):
        status = bench.get(f"{RUNS}/{told[name]}", own=TIMES).json()["status"]
        assert status["state"] == "interrupted" and status["error"], (name, status)


def test_the_lists(bench, told):
    for query in ("?script=cccccccccccc", "?script=eeeeeeeeeeee", f"?script={told['crosses']}", "?script=x", "?script="):
        bench.get(f"{RUNS}{query}", status=None, own=TIMES)
    listed = bench.get(f"{RUNS}/configurations", own=TIMES).json()
    assert any(one["name"] == "Each evening" for one in listed["items"]), listed["items"]
    for one in listed["items"]:
        bench.get(f"{RUNS}/configurations/{one['id']}", own=TIMES)
    for unknown in ("0123456789ab", "x", "0123456789abc"):
        bench.get(f"{RUNS}/configurations/{unknown}", status=None)
    assert bench.get(f"{RUNS}/{told['replaced']}", status=404).json()["replaced"]
    bench.get(f"{RUNS}/paper", own=TIMES)
    bench.get(f"{RUNS}/paper/live", own=TIMES)
    bench.get(f"{RUNS}/remake", own=TIMES)
    bench.get(f"{RUNS}/turbo-model", own=TIMES)
    bench.get(f"{RUNS}/options", own=TIMES)
    bench.get(f"{RUNS}/research", own=TIMES)


def test_what_there_is_to_run_on(bench, told):
    days = f"from={WEEK - datetime.timedelta(days=2)}&to={LAST + datetime.timedelta(days=2)}"

    def found(asked: str) -> list[dict]:
        return bench.get(f"{RUNS}/coverage?{days}&{asked}", status=200).json()["days"]

    assert sum(day["turbos"]["long"] + day["turbos"]["short"] for day in found("")) > 20
    for asset in ("capital/US100", "dukascopy/us100", "saxo/1", "saxo/101"):
        assert any(day["asset_bars"] for day in found(f"asset={asset}")), asset
    for source in ("journal", f"ta_signals&rule={RULE}", f"ta_signals&rule={OTHER_RULE}&asset=capital/US100"):
        assert any(day["signals"] for day in found(f"source={source}")), source
    for asked in (
        "asset=saxo/7777", "asset=saxo/9999999999", "asset=capital/NONE", "asset=dukascopy/none", "asset=dukascopy/No", "asset=saxo/x", "asset=other/1", "asset=x",
        "source=journal&indice=dax", "source=ta_signals", "source=ta_signals&rule=x", "source=none", "indice=dax", "indice=x",
    ):
        bench.get(f"{RUNS}/coverage?{days}&{asked}", status=None)
    for period in ("from=2026-01-01&to=2026-12-31", "from=2026-01-01&to=2027-01-01", "from=2026-03-02&to=2026-03-01", "from=2026-03-02", "from=x&to=y",
                   # Two days on which the clocks change, one side of the ocean and the other.
                   "from=2026-10-24&to=2026-10-26&source=journal", "from=2026-03-28&to=2026-03-30&asset=capital/US100"):
        bench.get(f"{RUNS}/coverage?{period}", status=None)
    measured = [bench.get(f"{RUNS}/execution{query}", status=None).json() for query in (
        "", f"?{days}", f"?from={WEEK}", f"?to={LAST}", f"?from={LAST}&to={WEEK}", "?from=2024-01-01&to=2026-01-01", "?from=2020-01-01&to=2020-02-01", "?from=x")]
    assert measured[1]["orders"] > 30, measured[1]


def test_what_is_refused(bench, told):
    chart = {"asset": {"provider": "capital", "key": "US100"}, "side": "bid", "bars": {"type": "time", "timeframe": "1"}}
    journal = {**PERIOD, "source": {"kind": "journal"}, "indice": "us100", "chart": chart}
    for body in (
        {}, [], "x", None, {"from": "2026-10-13"}, {**PERIOD}, {**PERIOD, "source": {"kind": "none"}}, {**PERIOD, "source": {"kind": "ta_signals"}},
        {**PERIOD, "source": {"kind": "ta_signals", "rule": {"id": "x"}}}, {**PERIOD, "source": {"kind": "ta_signals", "rule": {"id": "0a0a0a0a0a0a"}}},
        {**journal, "from": "2026-13-01"}, {**journal, "to": "2025-01-01"}, {**journal, "to": "2099-01-01"}, {**journal, "from": "2024-01-01"},
        {**journal, "changes": {"none": 1}}, {**journal, "changes": {"capital": -5}}, {**journal, "changes": {"stoploss_percent": "x"}},
        {**journal, "name": 3}, {**journal, "tags": "x"}, {**journal, "baseline": {"repetitions": 9999}}, {**journal, "indice": "none"},
        {**journal, "sweep": {"axes": []}}, {**journal, "sweep": {"axes": [{"kind": "setting", "name": "none", "values": [1, 2]}]}},
        {**journal, "sweep": {"axes": [{"kind": "input", "name": "in_0", "values": [1, 2]}]}}, {**journal, "turbos": "none"},
        {**journal, "from": "2020-01-06", "to": "2020-01-07"},  # no signal of entry was received
        {**PERIOD, "source": {"kind": "pine", "script": {"id": "cccccccccccc", "version": 9}, "asset": chart["asset"], "side": "bid", "bars": chart["bars"], "inputs": [],
                              "alerts": [{"title": "Enter Long", "action": "long"}]}},
        {**PERIOD, "source": {"kind": "pine", "script": {"id": "cccccccccccc", "version": 1}, "asset": chart["asset"], "side": "bid", "bars": chart["bars"], "inputs": [],
                              "alerts": []}},
    ):
        answer = bench.ask("POST", RUNS, json=body)
        assert answer.status_code in (409, 422), (body, answer.status_code, answer.text)
    for run in (*NONE, told["replaced"]):
        for page in PAGES:
            bench.get(f"{RUNS}/{run}{page.format(day='2026-10-13')}", status=None)
        for method, page, body in (
            ("PATCH", "", {"name": "x"}), ("POST", "/cancel", None), ("DELETE", "", None), ("POST", "/caps-off", None), ("POST", "/reference", None),
            ("POST", "/stress", None), ("POST", "/stress?kind=noise", None), ("POST", "/propfirms", {}), ("POST", "/model-check", None),
            ("POST", "/cells/1/run", None), ("POST", "/to-live/preview", {"settings": ["stoploss_percent"]}), ("POST", "/to-live/apply", {"settings": ["stoploss_percent"], "revision": "x"}),
        ):
            answer = bench.ask(method, f"{RUNS}/{run}{page}", **({"json": body} if body is not None else {}))
            assert answer.status_code in (404, 409, 422), (method, run, page, answer.status_code)
    for name, page, body in (
        ("idea", "/cancel", None), ("sweep", "/caps-off", None), ("failed", "/caps-off", None), ("uncapped", "/caps-off", None), ("sweep", "/reference", None),
        ("killed", "/reference", None), ("stress", "/reference", None), ("sweep", "/stress", None), ("killed", "/stress", None), ("idea", "/stress?kind=none", None),
        ("idea", "/model-check", None), ("sweep", "/model-check", None), ("idea", "/cells/1/run", None), ("sweep", "/cells/99/run", None), ("sweep", "/cells/x/run", None),
        ("journal", "/propfirms", {}), ("journal", "/propfirms", {"risk_percent": 0}), ("journal", "/propfirms", {"risk_percent": 1.5, "product_type": "none"}),
        ("sweep", "/to-live/preview", {"settings": []}), ("journal", "/to-live/preview", {"settings": ["none"]}), ("journal", "/to-live/preview", {}),
        ("damaged", "/to-live/preview", {"settings": ["stoploss_percent"]}), ("fixed", "/to-live/apply", {"settings": ["stoploss_percent"], "revision": "0"}),
    ):
        bench.ask("POST", f"{RUNS}/{told[name]}{page}", **({"json": body} if body is not None else {}))
    for method, path, body in (
        ("POST", "/remove", {}), ("POST", "/remove", {"ids": "x"}), ("POST", "/remove", {"ids": ["x"] * 201}), ("POST", "/remove", {"ids": []}), ("POST", "/remove", {"ids": [1]}),
        ("POST", "/favourites", {"ids": ["x"]}), ("POST", "/favourites", {"ids": ["x", *NONE], "favourite": True}), ("POST", "/favourites", {"ids": [], "favourite": "x"}),
        ("PUT", "/research", {"keep_days": 0}), ("PUT", "/research", {"keep_days": "x"}), ("PUT", "/research", []),
        ("POST", "/turbo-model", {}), ("POST", "/turbo-model", {"from": "2026-10-13"}), ("POST", "/turbo-model", {"from": "2026-10-13", "to": "2026-10-12"}),
        ("POST", "/turbo-model", {"from": "2025-01-01", "to": "2026-10-12"}), ("POST", "/turbo-model", {"from": "2099-01-01", "to": "2099-01-02"}),
        ("POST", "/remake", {}), ("POST", "/remake", {"runs": []}), ("POST", "/remake", {"runs": ["x"]}), ("POST", "/remake", {"runs": [told["of today"]]}),
        ("POST", "/remake", {"runs": [told["on paper"]]}), ("POST", "/remake", {"stale": "x"}), ("POST", "/paper/x/report", None), ("POST", "/paper/0a0a0a0a0a0a/report", None),
        ("POST", f"/paper/{RULE}/report", None), ("POST", "/configurations/0123456789ab/extend", None), ("PATCH", "/configurations/0123456789ab", {"name": "x"}),
        ("PATCH", f"/configurations/{told['configuration']}", {"name": "x" * 201}), ("PATCH", f"/configurations/{told['configuration']}", {"nightly": {"on": "x"}}),
        ("PATCH", f"/configurations/{told['configuration']}", {"nightly": {"from": "x"}}), ("PATCH", f"/configurations/{told['configuration']}", {"nightly": {"from": "2099-01-01"}}),
        ("PATCH", f"/{told['idea']}", {"name": "x" * 500}), ("PATCH", f"/{told['idea']}", {"tags": ["x"] * 99}), ("PATCH", f"/{told['idea']}", {"tags": 3}),
        ("PATCH", f"/{told['idea']}", {"favourite": "x"}), ("PATCH", f"/{told['idea']}", {}), ("PATCH", f"/{told['idea']}", []),
    ):
        bench.ask(method, RUNS + path, **({"json": body} if body is not None else {}), own=TIMES)


def test_whoever_is_not_signed_in_reads_nothing(bench, told):
    import httpx

    for method, path in (("GET", ""), ("POST", ""), ("GET", "/options"), ("GET", f"/{told['idea']}"), ("DELETE", f"/{told['idea']}"), ("POST", f"/{told['idea']}/to-live/apply")):
        answers = [httpx.request(method, side.service.url + RUNS + path, headers={"Origin": side.service.url}, json={} if method == "POST" else None) for side in bench.sides]
        assert [answer.status_code for answer in answers] == [401, 401] and answers[0].text == answers[1].text, (method, path)


# ── what is changed ──


def kept(bench) -> None:
    """The runs, and what is kept beside them, are the same on both sides."""
    assert len(runs.same_folder(bench, "runs")) > 150
    for folder in ("paper", "configurations"):
        assert runs.same_folder(bench, folder)


def test_what_is_changed(bench, told):
    for name, body in (("idea", {"name": "Une idée"}), ("idea", {"tags": ["z", " b ", "z"]}), ("fixed", {"name": "", "tags": [], "favourite": True}), ("fixed", {"favourite": False}),
                       ("cut", {"name": "x" * 120}), ("journal", {"name": None, "tags": None, "favourite": None})):
        bench.ask("PATCH", f"{RUNS}/{told[name]}", json=body, own=TIMES)
    bench.post(f"{RUNS}/favourites", {"ids": [told["raised"], told["sweep"], *NONE], "favourite": True})
    bench.post(f"{RUNS}/favourites", {"ids": [told["raised"]], "favourite": False})
    for name in ("reference", "fixed", "raised", "journal"):
        bench.ask("POST", f"{RUNS}/{told[name]}/reference", own=TIMES)
    bench.get(f"{RUNS}/paper", own=TIMES)
    its = f"{RUNS}/configurations/{told['configuration']}"
    for body in ({"name": "Otherwise"}, {"name": None}, {"name": " été ", "nightly": {}}, {"nightly": {"telegram": False}}):
        bench.ask("PATCH", its, json=body, own=TIMES)
    kept(bench)


def test_what_is_applied_to_wata(bench, told):
    """A run's settings, in the live configuration: previewed, applied, and what the page says since."""
    for name in ("of today", "capped"):
        offered = bench.get(f"{RUNS}/{told[name]}/to-live", own=("revision",)).json()
        chosen = [row["setting"] for row in offered["differences"] if row["apply"]]
        assert chosen, offered
        bench.post(f"{RUNS}/{told[name]}/to-live/preview", {"settings": chosen}, own=("revision",))
    path = f"{RUNS}/{told['of today']}/to-live"
    reviewed = {side.name: {"settings": ["stoploss_percent"], "revision": side.ask("GET", path).json()["revision"]} for side in bench.sides}
    bench.ask("POST", f"{path}/apply", each=lambda side: {"json": reviewed[side.name]}, own=("revision", "saved_at", "backup"), status=200)
    bench.ask("POST", f"{path}/apply", each=lambda side: {"json": reviewed[side.name]}, status=422)  # it differs no longer
    bench.ask("POST", f"{RUNS}/{told['capped']}/to-live/apply", each=lambda side: {"json": {**reviewed[side.name], "settings": ["day_profit_target"]}},
              status=409)  # config.json moved on since it was reviewed
    bench.get(path, own=("revision",))
    configured = [json.load(open(side.service.config, encoding="utf-8")) for side in bench.sides]
    applied = [one["trade"]["config"]["position_management"]["performance_thresholds"]["stoploss_percent"] for one in configured]
    assert applied == [-12.5, -12.5], applied


def test_what_is_removed(bench, told):
    bench.ask("DELETE", f"{RUNS}/{told['cancelled']}", status=204)
    bench.ask("DELETE", f"{RUNS}/{told['cancelled']}", status=404)
    bench.post(f"{RUNS}/remove", {"ids": [told["killed"], told["failed"], told["stress"], *NONE, told["killed"]]})
    bench.ask("DELETE", f"{RUNS}/{told['chosen']}", status=204)
    for side in bench.sides:
        for left in ("20250101-120000-abcdef/summary.json", "_live/old.json"):
            path = os.path.join(side.place.folder, "var", "lib", "backtests", left)
            os.makedirs(os.path.dirname(path), exist_ok=True)
            with open(path, "w", encoding="utf-8") as file:
                file.write("{}")
    assert bench.get(RUNS, own=TIMES).json()["storage"]["former"]
    bench.ask("DELETE", f"{RUNS}/former", status=200)
    bench.get(RUNS, own=TIMES)
    kept(bench)


# ── runs really made ──

CHART = {"asset": {"provider": "capital", "key": "US100"}, "side": "bid", "bars": {"type": "time", "timeframe": "1"}}


def crosses(told, **more) -> dict:
    return {"kind": "pine", "script": {"id": told["crosses"], "version": 1}, **CHART, "inputs": [{"id": "in_0", "var": "length", "title": "Length", "value": 4}], "history_days": 0,
            "alerts": [{"title": "Enter Long", "action": "long"}, {"title": "Enter Short", "action": "short"}, {"title": "Out", "action": "close-position"}], **more}


@pytest.fixture(scope="module")
def really(bench, told) -> list[str]:
    """Runs asked of both consoles one after the other, made by each with its own programs: their names, once all are over."""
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
        runs.asked(bench, "scripts swept", RUNS, {**PERIOD, "source": crosses(told), "indice": "us100", "changes": alive,
                                                  "sweep": {"axes": [{"kind": "input", "name": "in_0", "values": [4, 7]}]}})
        names += ["scripted", "scripts swept"]
    assert set(runs.ended(bench, *names)) == {"done"}

    bench.ask("POST", f"{RUNS}/turbo-model", json=PERIOD, status=202, own=TIMES)
    until = datetime.datetime.now() + datetime.timedelta(seconds=90)
    for side in bench.sides:
        while side.ask("GET", f"{RUNS}/turbo-model").json()["state"] == "running":
            assert datetime.datetime.now() < until, side.name
    for name, path in (("worse fills", "<signals>/stress"), ("noisy fills", "<signals>/stress?kind=noise"), ("without caps", "<with caps>/caps-off"),
                       ("made up", "<signals>/model-check"), ("a cell", "<swept>/cells/1/run")):
        runs.asked(bench, name, f"{RUNS}/{path}")
        names.append(name)
    assert set(runs.ended(bench, *names)) == {"done"}
    return names


def test_the_runs_made_are_the_same(bench, really):
    traded = {}
    for name in really:
        left = runs.same_run(bench, name)
        assert "summary.json" in left, name
        traded[name] = len(left.get("trades.json") or [])
    # How many is the calendar's: a week with a holiday has fewer than another.
    assert traded["signals"] and traded["of a rule"], traded
    assert runs.same_run(bench, "drawn fills")["summary.json"]["made_with"]["execution"]["kind"] == "measured"
    assert runs.same_run(bench, "signals").keys() >= {"baseline.json", "edge.json", "reconciliation.json", "day_kinds.json"}
    # One console's runs are not older code to the other: both name the same digest of it.
    codes = {json.dumps(side.ask("GET", f"{RUNS}/<signals>").json()["summary"]["made_with"]["code"]) for side in bench.sides}
    assert len(codes) == 1, codes
    assert not bench.get(f"{RUNS}/<signals>", own=TIMES).json()["stale"]


def test_the_turbos_measured_are_the_same(bench, really):
    model = bench.get(f"{RUNS}/turbo-model", own=TIMES).json()
    assert model["state"] == "done" and model["measure"], model
    assert runs.same_folder(bench, "_turbo_model")["calibration.json"]["directions"]


def test_every_page_of_the_runs_made(bench, really):
    seen = collections.Counter()
    for name in really:
        for day in (WEEK, WEEK + datetime.timedelta(days=3)):
            runs.pages_of(bench, f"<{name}>", day.isoformat(), seen)
    never = [page for page in PAGES if not seen[page, 200]]
    assert not never or never == ["/days/{day}/indicator"] and not runs.runs_scripts(), f"no run answers {never}: {seen}"
    runs.page_of_its_own(bench, RUNS)
    runs.page_of_its_own(bench, f"{RUNS}/configurations", sorted_by="id")
    runs.same_folder(bench, "configurations")


def test_what_other_pages_read_of_the_runs(bench, really):
    """What each configuration made on each kind of day, on the Market days' pages; the runner's answers, which the Disk page cleans."""
    runs.kinds_known(bench)
    for page in ("", "?by=gap", "?by=before", f"/days/{WEEK}", f"/days/{WEEK}?every=true", f"/days/{LAST}?every=true&real=false", "/calibration", "/today"):
        runs.page_of_its_own(bench, f"{MARKET_DAYS}{page}")
    made = [f"configurations={one['id']}" for one in bench.python.ask("GET", f"{RUNS}/configurations").json()["items"][:3]]
    for query in ("window=us&by=before", f"{made[0]}&real=false", "&".join(made)):
        for page in ("?", f"/days/{WEEK}?", f"/days/{LAST}/alike?", f"/days/{WEEK}/alike?every=true&"):
            runs.page_of_its_own(bench, f"{MARKET_DAYS}{page}{query}")
    shown = bench.python.ask("GET", f"{MARKET_DAYS}/days/{WEEK}?every=true").text
    assert any(run in shown for run in bench.python.own.values()), shown[:2000]
    # And what Claude reads of them, through its endpoint.
    chosen = [one.removeprefix("configurations=") for one in made]
    for more in ({"configurations": chosen[:1]}, {"configurations": chosen, "window": "us"}, {"configurations": chosen, "real": False}):
        call(bench, "market_days", more)
        call(bench, "market_days", {"part": "table", "by": "before", **more})
        for day in (WEEK, LAST):
            call(bench, "market_days", {"part": "session", "day": day.isoformat(), **more})
    for more in ({}, {"window": "us"}):
        call(bench, "day_map", {"part": "kind", **more})
        for day in (WEEK, LAST):
            call(bench, "day_map", {"day": day.isoformat(), **more})
            call(bench, "day_map", {"part": "similar", "day": day.isoformat(), **more})

    def answers() -> list[tuple]:
        found = []
        for side in bench.sides:
            item = next(one for one in side.ask("GET", "/api/system/disk/cleanups").json()["items"] if one["id"] == "signal_cache")
            found.append((list(item), item["files"], bool(item["bytes"]), item["available"], item["why_not"]))
        return found

    before = answers()
    assert before[0] == before[1] and bool(before[0][1]) == runs.runs_scripts(), before
    done = [side.ask("POST", "/api/system/disk/cleanups/signal_cache") for side in bench.sides]
    assert done[0].status_code == done[1].status_code and list(done[0].json()) == list(done[1].json()), [one.text for one in done]
    after = answers()
    assert after[0] == after[1] and not after[0][1], after


def test_what_claude_reads_of_the_runs(bench, told, really):
    """Claude's tools on finished runs, on a sweep, and on runs that did not finish: the parts, the pages of rows, what is refused."""
    for more in ({}, {"limit": 3, "offset": 2}, {"made_by": "claude"}, {"made_by": "operator", "limit": 2}, {"limit": 0}):
        call(bench, "backtest_list", more)
    call(bench, "backtest_options", {})
    parts = ("summary", "edge", "breakdowns", "baseline", "sweep", "reconciliation", "model_check", "settings", "r_series",
             "autopsy", "decomposition", "everything")
    names = ["<signals>", "<swept>", "<with caps>", "<made up>",
             *(told[name] for name in ("capped", "failed", "killed", "cancelled", "journal", "sweep"))]
    for run in names:
        for part in parts:
            # Its tail is drawn from the run's id, which each side gave its own run.
            if part == "decomposition" and run.startswith("<"):
                continue
            call(bench, "backtest_result", {"run_id": run, "part": part})
    for group in ("direction", "nothing"):
        call(bench, "backtest_result", {"run_id": "<signals>", "part": "breakdowns", "group": group})
    for more in ({"order": "best"}, {"order": "worst", "limit": 3}, {"order": "luck"}, {"candidates": True, "limit": 2}, {"format": "csv"},
                 {"format": "csv", "candidates": True}, {"format": "xml"}, {"direction": "long", "day": WEEK.isoformat()},
                 {"exit_group": "Stop-loss"}, {"offset": 1000}, {"offset": 1000, "format": "csv"}):
        call(bench, "backtest_trades", {"run_id": "<signals>", **more})
    for more in ({}, {"format": "csv"}, {"day": WEEK.isoformat()}, {"limit": 1, "offset": 1}):
        call(bench, "backtest_days", {"run_id": "<signals>", **more})
    for more in ({}, {"format": "csv"}, {"day": WEEK.isoformat()}, {"fate": "refused"}, {"fate": "luck"}, {"limit": 2, "offset": 1}):
        call(bench, "backtest_signals", {"run_id": "<signals>", **more})
    call(bench, "backtest_trades", {"run_id": "<swept>"})
    call(bench, "backtest_compare", {"run_ids": ["<signals>", "<with caps>", told["journal"]]})
    call(bench, "backtest_compare", {"run_ids": ["<signals>", "<swept>"]})
    call(bench, "backtest_compare", {"run_ids": ["<signals>", NONE[0]]})
    for more in ({"day": WEEK.isoformat()}, {"day": WEEK.isoformat(), "bars": "R60", "inputs": {"in_0": 7}, "rows": 20},
                 {"day": LAST.isoformat(), "asset": "capital/US100", "side": "ask", "picture": False}):
        call(bench, "chart_view", {"run_id": "<signals>", **more})
        if runs.runs_scripts():
            call(bench, "chart_view", {"run_id": "<scripted>", **more})
    for side in bench.sides:  # each judges by its own clock, up to 30 s after a change of config.json
        changed = os.path.getmtime(side.service.config)
        until(lambda: datetime.datetime.fromisoformat(side.ask("GET", "/api/edge-watch").json()["judged_at"]).timestamp() > changed, 60)
    call(bench, "rule_list", {})
    for owner in ({}, {"owner": "live"}, {"owner": RULE}, {"owner": "nothing"}):
        call(bench, "edge_watch", owner)
    for more in ({}, {"part": "calibration"}, {"part": "day", "day": WEEK.isoformat()}, {"part": "day"}, {"part": "nothing"}):
        call(bench, "rule_live_check", {"rule_id": RULE, **more})
    for more in ({}, {"tolerance_seconds": 3600}):
        call(bench, "rule_compare", {"rule_id": RULE, "day": WEEK.isoformat(), **more})


def test_what_claude_reads_of_what_was_recorded(bench):
    """The data tools over days that have trades, orders and refusals."""
    since = {"start_day": PERIOD["from"], "end_day": PERIOD["to"]}
    for tool, more in (("data_trades", {}), ("data_trades", {"format": "csv"}), ("data_trades", {"format": "xml"}),
                       ("data_trades", {"limit": 2, "offset": 1}), ("data_orders", {}), ("data_execution", {}),
                       ("data_execution", {"part": "ledger"}), ("data_execution", {"part": "trades", "limit": 3}),
                       ("data_signals", {}), ("data_signals", {"kind": "engine", "rule_id": RULE}), ("data_signals", {"kind": "nothing"})):
        call(bench, tool, {**since, **more})
    orders = call(bench, "data_trades", since)
    for row in (orders.get("items") or [])[:3] if isinstance(orders, dict) else []:
        call(bench, "data_position", {"position_id": str(row["position_id"])})


def test_what_is_made_again(bench, told, really):
    """A run made with older code, whose days nobody recorded: made again, and folded under the new one."""
    names = ("fixed", "raised") if runs.runs_scripts() else ("raised",)
    answer = bench.post(f"{RUNS}/remake", {"runs": [told[name] for name in names]}, status=202, own=TIMES).json()
    assert answer["remaking"], answer
    until = datetime.datetime.now() + datetime.timedelta(seconds=90)
    for side in bench.sides:
        while (found := side.ask("GET", RUNS).json()["remaking"]) and found.get("left", found.get("waiting")):
            assert datetime.datetime.now() < until, (side.name, found)
    for name in names:
        for side in bench.sides:
            while not (by := side.ask("GET", f"{RUNS}/{told[name]}").json().get("remade_by")):
                assert datetime.datetime.now() < until, side.name
            side.own[f"{name} again"] = by if isinstance(by, str) else by["id"]
        runs.same_run(bench, f"{name} again")
        bench.get(f"{RUNS}/{told[name]}", own=TIMES)
        bench.get(f"{RUNS}/<{name} again>", own=TIMES)


def test_what_was_to_be_made_again_is_let_go(bench, told, really):
    bench.get(f"{RUNS}/remake", own=TIMES)
    bench.ask("DELETE", f"{RUNS}/remake", status=200, own=TIMES)
    bench.get(f"{RUNS}/remake", own=TIMES)


# A run that takes its time.
LONG = {**PERIOD, "source": {"kind": "journal"}, "indice": "us100", "chart": CHART, "baseline": {"repetitions": 500, "seed": 1}}


def test_one_under_way_holds_back_the_consoles_restart(bench, told, really):
    """What a restart of the console would stop is said beside it on the System page, as long as it lasts."""
    def refused(side) -> str | None:
        return next(one["refusal"] for one in side.ask("GET", "/api/system/services").json()["services"] if one["id"] == "admin")

    said = []
    for side in bench.sides:
        before = refused(side)
        names = ("held by", "then by", "and by")  # one after the other: a quick machine makes the first between two looks
        for name in names:
            side.own[name] = side.ask("POST", RUNS, json=LONG).json()["id"]
        until = datetime.datetime.now() + datetime.timedelta(seconds=30)
        while (now := refused(side)) == before:
            assert datetime.datetime.now() < until, side.name
        for name in names:
            side.ask("POST", f"{RUNS}/<{name}>/cancel")
        said.append((before, now))
    assert said[0] == said[1] and "1 backtest running" in said[0][1], said


def test_one_that_waits_is_stopped(bench, told, really):
    """One stopped while another is being made: nothing of it is made."""
    names = ("the first", "the second", "stopped")
    for side in bench.sides:  # at once, so that the last is stopped before its turn on a quick machine too
        for name in names:
            side.own[name] = side.ask("POST", RUNS, json=LONG).json()["id"]
        assert side.ask("POST", f"{RUNS}/<stopped>/cancel").status_code == 200, side.name
    assert runs.ended(bench, "stopped") == ["cancelled"]
    bench.get(f"{RUNS}/<stopped>", own=TIMES)
    runs.same_run(bench, "stopped")
    for side in bench.sides:
        for name in names[:2]:
            side.ask("POST", f"{RUNS}/<{name}>/cancel")  # refused of one that is over
    bench.ask("POST", f"{RUNS}/<stopped>/cancel")
