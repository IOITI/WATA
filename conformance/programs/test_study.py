"""
Studies (``wata-study``) of days made up from a seed: what each answers and its exit code are kept (``conformance/kept.py``), but
for the times a run took. A picture is kept as what it shows, square by square.
"""

import base64
import io
import json
import os
import random
import re
import shutil
import subprocess
from collections import Counter
from datetime import date, datetime, timezone

import pytest

from conformance import backtests, markets
from conformance.harness import ROOT
from conformance.here import held_here
from conformance.kept import fingerprint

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
def program(tmp_path_factory) -> str:
    root = tmp_path_factory.mktemp("programs")
    os.symlink(os.path.join(ROOT, "src"), root / "src")  # where it finds the Pine runner, as in the image
    subprocess.run(["go", "build", "-buildvcs=false", "-o", f"{root}/bin/", "./cmd/wata-study"], cwd=ROOT, check=True)
    return str(root / "bin" / "wata-study")


@pytest.fixture
def study(program, made, tmp_path, kept):
    """Makes a study: its exit code and its answer, which are held to those that are kept."""
    names = {made["rule"]: "<Crosses>", **{one: f"<{name}>" for name, one in made["ids"].items()}}

    def make(arguments: list[str], request: str | None, config: str = "") -> tuple[int, dict | None]:
        around = {key: value for key, value in os.environ.items() if key != "WATA_CONFIG_PATH"} | ({"WATA_CONFIG_PATH": config} if config else {})
        asked, out = tmp_path / "request.json", tmp_path / "answer.json"
        out.unlink(missing_ok=True)
        if request is not None:
            asked.write_text(request)
        done = subprocess.run(held_here([program, *arguments, "--request", str(asked), "--root", str(made["root"] / "ta"), "--out", str(out)]),
                              capture_output=True, text=True, cwd=ROOT, env={**around, "TZ": "UTC"}, timeout=120)
        text = out.read_text(encoding="utf-8") if out.exists() else None
        print(done.stderr, text)  # shown when a test fails
        answer = text and json.loads(text)
        named = text and re.sub(r'"(milliseconds|seconds)": [0-9.]+', r'"\1": 0', text)
        named = named and re.sub(r'"(pinets|node)": "[^"]*"', r'"\1": "its own"', named)
        for one, name in names.items():
            named = named and named.replace(one, name)
        kept([done.returncode, named and in_short(json.loads(named))])
        return done.returncode, answer

    return make


def in_short(answer: dict) -> dict:
    """An answer, its longest lists and texts by their fingerprints, and a picture as it is seen."""
    def short(name, value):
        if name == "picture" and value:
            return {**value, "png": shown(value["png"])}
        if len(json.dumps(value)) <= 1500:
            return value
        return {key: short(key, one) for key, one in value.items()} if isinstance(value, dict) else fingerprint(value)

    return short("", answer)


# The colours of what is drawn: the grid, the candles, the plots, the marks and the trades. Texts are in none of them.
DRAWN = {"grid": (232, 234, 238), "up": (22, 150, 136), "down": (220, 68, 68), "blue": (0, 114, 178), "orange": (230, 159, 0), "won": (0, 128, 96)}
SQUARE = 16


def shown(png: str) -> list[str]:
    """A picture in letters: of each of its squares, the first letter of the colour that is drawn the most there."""
    from PIL import Image

    image = Image.open(io.BytesIO(base64.b64decode(png))).convert("RGB")
    letters, pixels = {colour: name[0] for name, colour in DRAWN.items()}, image.load()
    lines = []
    for top in range(0, image.height, SQUARE):
        line = ""
        for left in range(0, image.width, SQUARE):
            seen = Counter(letters.get(pixels[x, y]) for x in range(left, min(left + SQUARE, image.width)) for y in range(top, min(top + SQUARE, image.height)))
            del seen[None]
            line += max(sorted(seen), key=seen.get) if seen else "."
        lines.append(line)
    return lines


NO_ID = {"ids": dict.fromkeys(("Cross", "Bands", "Maths"), ""), "rule": ""}


@pytest.mark.parametrize("name", list(studies(NO_ID)))
def test_what_a_study_answers(study, made, name):
    mode, request = studies(made)[name]
    _, answer = study([mode, "--data", f"files:{made['root'] / 'files'}", "--prices", str(made["root"] / "none"), *SMALL], json.dumps(request))
    if name.startswith("picture"):
        drawn = "".join(shown(answer["picture"]["png"]))
        assert all(name[0] in drawn for name in ("grid", "up", "down")), drawn


@pytest.mark.parametrize("arguments, request_, code", (
    (["trade"], "{}", 2),
    (["check", "--memory-mb", "much"], "{}", 2),
    (["check"], None, 1),
    (["check"], "not json", 1),
    (["run", "--data", "nowhere"], "{}", 1),
), ids=("no mode", "no number", "no request", "not JSON", "no data"))
def test_what_is_no_study(study, arguments, request_, code):
    assert study(arguments, request_)[0] == code


def test_the_same_from_a_database(study, made, place, tmp_path):
    place.tables()
    place.on_a_connection(lambda connection: backtests.keep_in_tables(connection, str(made["root"] / "files")))
    config = tmp_path / "config.json"
    config.write_text(json.dumps(place.configured({})))
    for mode, request in (("run", {**cross(made), "from": "2026-10-14", "points": 5}),
                          ("view", {**cross(made), "day": "2026-10-14", "view": bounds(date(2026, 10, 14)), "picture": False}),
                          ("view", {"asset": "saxo/999", "day": "2026-10-14", "view": bounds(date(2026, 10, 14))})):
        code, answer = study([mode, "--prices", str(tmp_path / "none"), *SMALL], json.dumps(request), str(config))
        assert mode != "run" or code == 0, answer
