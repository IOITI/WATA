"""
Studies made up from a seed, each made by the Python (``src.research.study``) and by the Go (``wata-study``): the answer
file, to the byte but for the times a run took, and the exit code. They compare the two languages, whatever --runtime says.
"""

import base64
import io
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
from conformance.here import held_here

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
    trades = [{"id": number, "direction": direction, "performance_percent": result, "signal_id": "abc",
               "max_performance_percent": 2.0, "min_performance_percent": -1.0,
               "entry": {"filled_at": entry, "asset_price": bought}, "exit": {"filled_at": out, "asset_price": sold, "reason": "Stop"}}
              for number, direction, result, entry, bought, out, sold in (
                  (1, "long", 1.25, "2026-10-14T10:00:05Z", 25200.0, "2026-10-14T10:31:00Z", 25231.5),
                  (2, "short", -0.84, "2026-10-14T10:40:00Z", 25150.0, "2026-10-14T10:52:30Z", 25100.25))]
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
        "rule with no day to take": ("rule", {"source": script(EMA), "asset": "capital/US100", "days": 1,
                                              "avoid": [["2026-12-01", None], ["x", "y"], []]}),
        "view of a run's own parts": ("view", {
            "parts": {"script": {"id": ids["Cross"], "name": "Kept", "version": 1, "source": CROSS},
                      "libraries": [{"id": ids["Bands"], "name": "Bands", "version": 1, "source": BANDS},
                                    {"id": ids["Maths"], "name": "Maths", "version": 1, "source": MATHS}],
                      "inputs": [{"id": "in_0", "value": 21}],
                      "chart": {"asset": {"provider": "capital", "key": "US100"}, "side": "ask", "bars": {"type": "range", "ticks": 200}}},
            "alerts": {"Enter Long": "long", "Exit": "close-position"}, "day": "2026-10-14", "view": bounds(date(2026, 10, 14)),
            "history_days": 0, "regime": {"weekday": "Wednesday", "news": [], "labels": {}, "gap_percent": None, "bars": 3},
            "engine": [bounds(date(2026, 10, 14))[0] - 3600, bounds(date(2026, 10, 14))[1]], "picture": False}),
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
        "picture of a script": ("view", {**cross(made), "day": "2026-10-14", "view": bounds(date(2026, 10, 14)), "trades": trades}),
        "picture zoomed with a pane": ("view", {**cross(made), "day": "2026-10-14", "plots": ["Mid", "Strength"],
                                                "view": [bounds(date(2026, 10, 14))[0] + 3600, bounds(date(2026, 10, 14))[0] + 7200],
                                                "trades": trades}),
        "picture of prices": ("view", {"asset": "capital/US100", "day": "2026-10-14", "view": bounds(date(2026, 10, 14)), "bars": "15"}),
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
        done = subprocess.run(held_here([sys.executable, "-W", "ignore", "-c", program]), input=json.dumps(asked), text=True, cwd=ROOT,
                              capture_output=True, env=around, timeout=300)
        assert done.returncode == 0, done.stderr[-3000:]
        return json.loads(done.stdout.splitlines()[-1])

    def go():
        codes = []
        for arguments in folders.values():
            out = os.path.join(os.path.dirname(arguments[2]), "go.json")
            done = subprocess.run(held_here([str(root / "bin" / "wata-study"), *arguments, "--out", out]), capture_output=True, text=True,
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
    """The answer but for what each run has of its own: its times, and the bytes of its picture (compared apart)."""
    if text is not None:
        text = re.sub(r'"png": "[^"]*"', '"png": ""', text)
    return None if text is None else re.sub(r'"(milliseconds|seconds)": [0-9.]+', r'"\1": 0', text)


@pytest.mark.parametrize("name", list(studies({"ids": dict.fromkeys(("Cross", "Bands", "Maths"), ""), "rule": ""})))
def test_both_languages_answer_alike(answers, name):
    theirs_code, our_code, theirs, ours, said = answers[name]
    theirs, ours = timeless(theirs), timeless(ours)
    if theirs != ours and theirs is not None and ours is not None:
        at = next((place for place, pair in enumerate(zip(theirs, ours)) if pair[0] != pair[1]), min(len(theirs), len(ours)))
        pytest.fail(f"from character {at}:\n  Python …{theirs[max(0, at - 200):at + 120]}…\n  Go     …{ours[max(0, at - 200):at + 120]}…")
    assert theirs is not None, said
    assert theirs == ours, said
    assert theirs_code == our_code, said


# What is drawn in these colours is the same in both pictures, a pixel aside: the grid, the candles, the marks, the plots
# and the trades. Texts are in a font of their own, so their colours are not held.
DRAWN = {"grid": (232, 234, 238), "up": (22, 150, 136), "down": (220, 68, 68), "blue": (0, 114, 178),
         "orange": (230, 159, 0), "won": (0, 128, 96)}


@pytest.mark.parametrize("name", [name for name in studies({"ids": dict.fromkeys(("Cross", "Bands", "Maths"), ""), "rule": ""})
                                  if name.startswith("picture")])
def test_both_pictures_show_the_same(answers, name):
    from PIL import Image, ImageChops, ImageFilter

    pictures = [json.loads(text)["picture"] for text in answers[name][2:4]]
    drawn = [base64.b64decode(one["png"]) for one in pictures]
    theirs, ours = (Image.open(io.BytesIO(png)).convert("RGB") for png in drawn)
    assert theirs.size == ours.size
    assert len(drawn[1]) < 1.5 * len(drawn[0]) + 4096, f"{len(drawn[1])} bytes against {len(drawn[0])}"

    def mask(image, colour):
        # The palettes round a colour, each its own way.
        far = ImageChops.difference(image, Image.new("RGB", image.size, colour))
        red, green, blue = far.split()
        worst = ImageChops.lighter(ImageChops.lighter(red, green), blue)
        return worst.point(lambda value: 255 if value <= 6 else 0)

    for label, colour in DRAWN.items():
        for one, other in ((theirs, ours), (ours, theirs)):
            # Under the legend's line, and left of the prices: what holds no words but the labels.
            box = (12, 50, 1280 - 86, 720 - 30)
            found = mask(one, colour).crop(box)
            near = mask(other, colour).crop(box).filter(ImageFilter.MaxFilter(3))
            total = found.histogram()[255]
            missing = ImageChops.subtract(found, near).histogram()[255]
            assert missing <= max(40, 0.04 * total), f"{label}: {missing} of {total} pixels are in one picture only"


@pytest.fixture(scope="module")
def program(tmp_path_factory) -> str:
    root = tmp_path_factory.mktemp("alone")
    os.symlink(os.path.join(ROOT, "src"), root / "src")
    subprocess.run(["go", "build", "-buildvcs=false", "-o", f"{root}/bin/", "./cmd/wata-study"], cwd=ROOT, check=True)
    return str(root / "bin" / "wata-study")


def both(program: str, arguments: list[str], folder, config: str = "") -> list[tuple]:
    """One study by each program: its exit code and its answer."""
    around = {key: value for key, value in os.environ.items() if key != "WATA_CONFIG_PATH"}
    around.update(TZ="UTC", PYTHONDONTWRITEBYTECODE="1", PYTHONPATH=os.pathsep.join((ROOT, os.path.join(ROOT, "src"))))
    if config:
        around["WATA_CONFIG_PATH"] = config
    found = []
    for name, command in (("python", [sys.executable, "-W", "ignore", "-m", "src.research.study"]), ("go", [program])):
        out = folder / f"{name}.json"
        out.unlink(missing_ok=True)
        done = subprocess.run(held_here([*command, *arguments, "--out", str(out)]), capture_output=True, text=True, cwd=ROOT, env=around, timeout=90)
        found.append((done.returncode, timeless(out.read_text() if out.exists() else None)))
    return found


@pytest.mark.parametrize("arguments, request_, code", (
    (["trade"], "{}", 2),
    (["check", "--memory-mb", "much"], "{}", 2),
    (["check"], None, 1),
    (["check"], "not json", 1),
    (["run", "--data", "nowhere"], "{}", 1),
), ids=("no mode", "no number", "no request", "not JSON", "no data"))
def test_what_is_no_study_ends_alike(program, made, tmp_path, arguments, request_, code):
    if request_ is not None:
        (tmp_path / "request.json").write_text(request_)
    theirs, ours = both(program, [*arguments, "--request", str(tmp_path / "request.json"), "--root", str(made["root"] / "ta")], tmp_path)
    assert ours == theirs
    assert ours[0] == code


def test_the_same_from_a_database(program, made, place, tmp_path):
    place.tables()
    place.on_a_connection(lambda connection: backtests.keep_in_tables(connection, str(made["root"] / "files")))
    config = tmp_path / "config.json"
    config.write_text(json.dumps(place.configured({})))
    for mode, request in (("run", {**cross(made), "from": "2026-10-14", "points": 5}),
                          ("view", {**cross(made), "day": "2026-10-14", "view": bounds(date(2026, 10, 14)), "picture": False}),
                          ("view", {"asset": "saxo/999", "day": "2026-10-14", "view": bounds(date(2026, 10, 14))})):
        (tmp_path / "request.json").write_text(json.dumps(request))
        theirs, ours = both(program, [mode, "--request", str(tmp_path / "request.json"), "--root", str(made["root"] / "ta"),
                                      "--prices", str(tmp_path / "none"), *SMALL], tmp_path, str(config))
        assert ours == theirs, mode
        assert mode != "run" or ours[0] == 0, ours
