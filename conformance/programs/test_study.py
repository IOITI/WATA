"""
Studies made up from a seed, each made by the Python (``src.research.study``) and by the Go (``wata-study``): the answer
file, to the byte but for the times a run took, and the exit code. They compare the two languages, whatever --runtime says.
"""

import json
import os
import random
import re
import shutil
import subprocess
import sys
from concurrent.futures import ThreadPoolExecutor
from datetime import date, datetime, timezone

import pytest

from conformance import backtests, markets
from conformance.harness import ROOT

SEED = int(os.environ.get("WATA_BENCH_SEED") or 26)
RUNNER = os.path.join(ROOT, "src", "ta_engine", "runner", "runner.mjs")
CHECKER = os.path.join(ROOT, "src", "ta_engine", "checker", "check.mjs")
SMALL = ["--memory-mb", "256", "--timeout", "60"]
FIRST, DAYS = date(2026, 10, 13), 2  # a Tuesday: its engine days end on days a run test takes

pytestmark = pytest.mark.skipif(not (shutil.which("node") and os.path.exists(RUNNER) and os.path.exists(CHECKER)),
                                reason="Node and the built Pine runner and checker run the scripts")

MATHS = '//@version=6\nlibrary("Maths")\n\nexport half(float value) =>\n    value / 2\n'
BANDS = ('//@version=6\nlibrary("Bands")\nimport someone/Maths/1 as maths\n\nexport mid(float source, int length) =>\n'
         '    maths.half(ta.highest(source, length) + ta.lowest(source, length))\n')
CROSS = ('//@version=6\nindicator("Cross", overlay = true)\nimport someone/Bands/1 as bands\nfast = input.int(9, "Fast")\n'
         'plot(bands.mid(close, fast), "Mid")\nplot(ta.rsi(close, fast), "Strength")\n'
         'alertcondition(ta.crossover(close, bands.mid(close, fast)), title = "Enter Long", message = \'{"action": "long"}\')\n'
         'alertcondition(ta.crossunder(close, bands.mid(close, fast)), title = "Exit", message = \'{"action": "close-position"}\')\n')
EMA = ('fast = ta.ema(close, 9)\nslow = ta.ema(close, 21)\nalertcondition(ta.crossover(fast, slow), "Long", "Long")\n'
       'alertcondition(ta.crossunder(fast, slow), "Short", "Short")\n')


def script(body: str, name: str = "x") -> str:
    return f'//@version=6\nindicator("{name}")\n{body}'


@pytest.fixture(scope="module")
def made(tmp_path_factory):
    """The scripts, a rule of one, and two days of the index as the Capital.com feed writes its files."""
    from src.admin.ta_rules import RuleStore
    from src.admin.ta_scripts import ScriptStore

    root = tmp_path_factory.mktemp("studies")
    draw = random.Random(f"{SEED}:studies")
    days = markets.some_days(draw, FIRST, "Europe/Paris", DAYS, hour=8, minutes=660, level=25_000.0, turbos=0)
    backtests.keep_files(draw, days, str(root / "files"))
    store = ScriptStore(str(root / "ta"))
    for name, source in (("Maths", MATHS), ("Bands", BANDS), ("Cross", CROSS)):
        store.create(name, source)
    ids = {meta["name"]: meta["id"] for meta in store.scripts()}
    rules = RuleStore(store)
    rules.create({"name": "Crosses", "asset": {"provider": "capital", "key": "US100"}, "side": "bid",
                  "bars": {"type": "time", "timeframe": "1"}, "script": {"id": ids["Cross"], "version": 1},
                  "inputs": [{"id": "in_0", "value": 12}], "alerts": [{"title": "Enter Long", "action": "long"}],
                  "alert_calls": "ignore", "indice": "us100", "history_days": 0}, rules.load()["revision"])
    return {"root": root, "ids": ids, "rule": rules.load()["rules"][0]["id"]}


def cross(made) -> dict:
    return {"script": {"id": made["ids"]["Cross"]}, "asset": "capital/US100", "alerts": {"Enter Long": "long", "Exit": "close-position"}}


def bounds(day: date) -> list[int]:
    start = int(datetime(day.year, day.month, day.day, 9, tzinfo=timezone.utc).timestamp())
    return [start, start + 6 * 3600]


def studies(made) -> dict[str, tuple[str, dict]]:
    ids, both = made["ids"], {"from": "2026-10-13", "to": "2026-10-14"}
    one_day = {"from": "2026-10-14"}
    tested = {"asset": "capital/US100", "from": "2026-10-13", "to": "2026-10-14"}
    trades = [{"id": 1, "direction": "long", "result_percent": 1.25, "in": "2026-10-14T10:00:05Z", "out": "2026-10-14T10:31:00Z",
               "asset_in": 25000.0, "asset_out": 25031.5, "exit_reason": "Take profit", "signal_id": "abc"}]
    return {
        "check a saved script": ("check", {"script": {"id": ids["Cross"]}}),
        "check a library": ("check", {"script": {"id": ids["Bands"]}}),
        "check another series": ("check", {"source": script('h = request.security("CAPITAL_US100", "5", close)\n'
                                                            'alertcondition(close > h, "Up", "Up")\n')}),
        "check that fails to compile": ("check", {"source": script("plot(close +)\n")}),
        "check a ticker WATA has not": ("check", {"source": script('plot(request.security("NASDAQ:AAPL", "5", close))\n')}),
        "check a missing script": ("check", {"script": {"id": "0" * 12}}),
        "check no script": ("check", {}),
        "run": ("run", {**cross(made), **both, "points": 7, "warmup_days": 1, "inputs": {"in_0": 14}}),
        "run a draft in range bars": ("run", {"source": CROSS, "name": "Draft two", "asset": "capital/US100", "side": "ask",
                                              "bars": "R100", "plots": ["Mid"], "alert_titles": ["Exit"], "max_alerts": 3,
                                              "timezone": "America/New_York", **one_day}),
        "run a day without bars": ("run", {**cross(made), "from": "2026-10-18"}),
        "run that fails": ("run", {"source": script('x = array.get(array.new_float(0), 0)\nplot(x)\n'),
                                   "asset": "capital/US100", **one_day}),
        "run too many bars": ("run", {**cross(made), "from": "2026-10-01", "to": "2026-10-31", "bars": "10S"}),
        "run an unknown side": ("run", {**cross(made), **one_day, "side": "mid"}),
        "run without days": ("run", cross(made)),
        "run an input that is none": ("run", {**cross(made), **one_day, "inputs": [1]}),
        "signals": ("signals", {**cross(made), **both, "restart_time": "22:00", "history_days": 0}),
        "signals of a day without bars": ("signals", {**cross(made), "from": "2026-10-24", "to": "2026-10-25"}),
        "signals of no alert": ("signals", {**cross(made), **one_day, "alerts": {"Nowhere": "long"}}),
        "signals of a library": ("signals", {"source": MATHS, "asset": "capital/US100", **one_day}),
        "rule that is ready": ("rule", {"source": script(EMA), **tested}),
        "rule that repaints": ("rule", {"source": script('alertcondition(barstate.isrealtime and close > open, "Now", "Now")\n'), **tested}),
        "rule that only draws": ("rule", {"source": script('up = ta.crossover(ta.ema(close, 9), ta.ema(close, 21))\n'
                                                           'plotshape(up, "Up", shape.triangleup)\nplot(close, "C")\n'), **tested}),
        "rule of a rule": ("rule", {"rule": made["rule"], "from": "2026-10-14"}),
        "rule of a version that fails": ("rule", {"source": script('x = array.get(array.new_float(0), 0)\nplot(x)\n'
                                                                   'alertcondition(x > 0, "A", "A")\n'), **tested}),
        "rule of a missing library": ("rule", {"source": script("import user/Nowhere/1 as n\nplot(close)\n"), **tested}),
        "rule of an older version of Pine": ("rule", {"source": "//@version=4\nstudy(\"old\")\nplot(close)\n", **tested}),
        "view": ("view", {**cross(made), "day": "2026-10-14", "view": bounds(date(2026, 10, 14)), "trades": trades,
                          "signals": [{"at": "2026-10-14T11:00:00Z", "action": "long", "fate": "refused", "rule": "x", "reason": "no"}],
                          "signals_by_fate": {"refused": 1}, "picture": False}),
        "view prices alone": ("view", {"asset": "capital/US100", "day": "2026-10-14", "view": bounds(date(2026, 10, 14)), "rows": 40,
                                       "bars": "5", "picture": False}),
        "view bar by bar": ("view", {**cross(made), "day": "2026-10-14", "view": [bounds(date(2026, 10, 14))[0], bounds(date(2026, 10, 14))[0] + 900],
                                     "plots": ["Strength", "Mid", "none"], "picture": False, "timezone": "America/New_York",
                                     "hours": {"zone": "America/New_York", "start_hour": "9", "end_hour": 16}}),
        "view outside the day": ("view", {"asset": "capital/US100", "day": "2026-10-14", "view": [1, 2], "picture": False}),
        "view a day without bars": ("view", {"asset": "capital/US100", "day": "2026-10-18", "view": bounds(date(2026, 10, 18)),
                                             "picture": False}),
        "view too many rows": ("view", {"rows": 1000}),
    }


@pytest.fixture(scope="module")
def answers(made, tmp_path_factory) -> dict[str, list]:
    """Each study by both programs: its exit code and its answer."""
    root = tmp_path_factory.mktemp("programs")
    os.symlink(os.path.join(ROOT, "src"), root / "src")
    subprocess.run(["go", "build", "-buildvcs=false", "-o", f"{root}/bin/", "./cmd/wata-study"], cwd=ROOT, check=True)
    cases, folders = studies(made), {}
    for number, (name, (mode, request)) in enumerate(cases.items()):
        folder = root / f"{number:02d}"
        folder.mkdir()
        (folder / "request.json").write_text(json.dumps(request))
        folders[name] = [mode, "--request", str(folder / "request.json"), "--root", str(made["root"] / "ta"),
                         "--data", f"files:{made['root'] / 'files'}", "--prices", str(made["root"] / "none"), *SMALL]
    around = {key: value for key, value in os.environ.items() if key != "WATA_CONFIG_PATH"}
    around.update(TZ="UTC", PYTHONDONTWRITEBYTECODE="1", PYTHONPATH=os.pathsep.join((ROOT, os.path.join(ROOT, "src"))))

    def python():
        asked = [[*arguments, "--out", os.path.join(os.path.dirname(arguments[2]), "python.json")] for arguments in folders.values()]
        program = ("import json, sys\nfrom src.research import study\n"
                   "print(json.dumps([study.main(one) for one in json.load(sys.stdin)]))")
        done = subprocess.run([sys.executable, "-W", "ignore", "-c", program], input=json.dumps(asked), text=True, cwd=ROOT,
                              capture_output=True, env=around, timeout=300)
        assert done.returncode == 0, done.stderr[-3000:]
        return json.loads(done.stdout.splitlines()[-1])

    def go():
        codes = []
        for arguments in folders.values():
            out = os.path.join(os.path.dirname(arguments[2]), "go.json")
            done = subprocess.run([str(root / "bin" / "wata-study"), *arguments, "--out", out], capture_output=True, text=True,
                                  cwd=ROOT, env=around, timeout=120)
            codes.append((done.returncode, done.stderr))
        return codes

    with ThreadPoolExecutor(2) as pool:
        theirs, ours = pool.submit(python), pool.submit(go)
        theirs, ours = theirs.result(), ours.result()
    found = {}
    for (name, arguments), their, (our, said) in zip(folders.items(), theirs, ours):
        texts = []
        for side in ("python", "go"):
            path = os.path.join(os.path.dirname(arguments[2]), f"{side}.json")
            texts.append(open(path, encoding="utf-8").read() if os.path.exists(path) else None)
        found[name] = [their, our, *texts, said]
    return found


def timeless(text: str | None) -> str | None:
    return None if text is None else re.sub(r'"(milliseconds|seconds)": [0-9.]+', r'"\1": 0', text)


@pytest.mark.parametrize("name", list(studies({"ids": dict.fromkeys(("Cross", "Bands", "Maths"), ""), "rule": ""})))
def test_both_languages_answer_alike(answers, name):
    theirs_code, our_code, theirs, ours, said = answers[name]
    theirs, ours = timeless(theirs), timeless(ours)
    if theirs != ours and theirs is not None and ours is not None:
        at = next((place for place, pair in enumerate(zip(theirs, ours)) if pair[0] != pair[1]), min(len(theirs), len(ours)))
        pytest.fail(f"from character {at}:\n  Python …{theirs[max(0, at - 200):at + 120]}…\n  Go     …{ours[max(0, at - 200):at + 120]}…")
    assert theirs == ours, said
    assert theirs_code == our_code, said
