"""
The commands of the TA engine that are run by hand, each by the Python (``python -m src.ta_engine.replay``, ``.bench`` and
``.runner``) and by the Go (``watactl ta-replay``, ``ta-bench``, ``ta-runner``), on the real Pine runner: what they answer, what
they refuse and their exit codes. They compare the two languages, whatever --runtime says. What a run took, and what the
runner held, is each run's own.
"""

import csv
import gzip
import json
import math
import os
import re
import shutil
import subprocess
import sys
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime, timedelta, timezone

import pytest

from conformance import backtests
from conformance.harness import ROOT
from conformance.here import held_here

RUNNER = os.path.join(ROOT, "src", "ta_engine", "runner", "runner.mjs")
pytestmark = pytest.mark.skipif(not (shutil.which("node") and os.path.exists(RUNNER)), reason="Node and the built Pine runner run the scripts")

SHARED = '//@version=6\nlibrary("Shared")\n\nexport half(float value) =>\n    value / 2\n'
CROSS = """//@version=6
indicator("Cross")
import someone/Shared/1 as shared
fast = ta.ema(close, input.int(5, "Fast"))
slow = shared.half(ta.ema(close, 21) * 2)
paris = hour(time, "Europe/Paris")
plot(fast, "Fast")
plot(slow, "Slow é")
bgcolor(fast > slow ? color.new(color.green, 90) : na)
alertcondition(ta.crossover(fast, slow), title = "Up", message = '{"action": "long", "confidence": 0.8}')
alertcondition(ta.crossunder(fast, slow), title = "Down", message = "down on {{ticker}} at {{close}}")
alertcondition(fast > slow, title = "Above", message = "above")
if ta.crossover(close, slow) and paris > 10
    alert("crossed", alert.freq_once_per_bar_close)
"""
CUT = "\n".join(line for line in CROSS.split("\n") if not line.startswith(("plot", "bgcolor", "paris", "if ", "    alert")) and '"Above"' not in line)
OTHER = """//@version=6
indicator("Other")
long = request.security("DUKASCOPY_US100", "5", close)
alertcondition(ta.crossover(close, long), title = "Up", message = "up")
alertcondition(ta.crossunder(close, long), title = "Down", message = "down")
"""
STOPS = '//@version=6\nindicator("Stops")\nx = bar_index > 30 ? array.get(array.new_float(1), 5) : close\nplot(x)\nalertcondition(x > 0, title = "Up")\n'
FIRST = datetime(2026, 10, 12, 21, 15, tzinfo=timezone.utc)


def recorded(folder: str, symbol: str, hours: int) -> None:
    """Ten-second bars of a price that swings, a file for each day of UTC as WATA keeps them."""
    names = ["ts", "role", "indice", "asset_type", "uic", "symbol", "bid_open", "bid_high", "bid_low", "bid_close", "ask_open", "ask_high", "ask_low", "ask_close", "updates", "delayed_minutes"]
    days: dict[str, list] = {}
    for place in range(hours * 360):
        at = FIRST + timedelta(seconds=10 * place)
        price = round(25_000 + 60 * math.sin(place / 200) + 12 * math.sin(place / 37), 1)
        prices = [price, price + 1.5, price - 1.5, price + 0.4]
        days.setdefault(f"{at:%Y-%m-%d}", []).append(
            [f"{at:%Y-%m-%dT%H:%M:%SZ}", "underlying", "us100", "", "0", symbol, *(round(one, 1) for one in prices), *(round(one + 2, 1) for one in prices), 3, 0])
    os.makedirs(folder)
    for day, rows in days.items():
        with gzip.open(os.path.join(folder, f"{day}.csv.gz"), "wt", newline="", encoding="utf-8") as out_file:
            csv.writer(out_file).writerows([names, *rows])


@pytest.fixture(scope="module")
def made(tmp_path_factory) -> dict:
    """Scripts and rules, half a day of an index as the Capital.com feed writes its files, the same as Dukascopy's are kept."""
    from src.admin.ta_rules import RuleStore
    from src.admin.ta_scripts import ScriptStore

    root = tmp_path_factory.mktemp("commands")
    scripts = ScriptStore(str(root / "ta"))
    ids = {name: scripts.create(name, source)["id"] for name, source in (("Shared", SHARED), ("Cross", CROSS), ("Cut", CUT), ("Other", OTHER), ("Stops", STOPS))}
    rules = RuleStore(scripts)

    def rule(name, script, **more):
        alerts = [{"title": "Up", "action": "long"}] if script == "Stops" else [{"title": "Up", "action": "long"}, {"title": "Down", "action": "short"}]
        saved = rules.create({"name": name, "asset": {"provider": "capital", "key": "US100"}, "side": "bid", "bars": {"type": "time", "timeframe": "1"},
                              "script": {"id": ids[script], "version": 1}, "inputs": [], "alerts": alerts, "indice": "us100", "history_days": 0, **more}, rules.load()["revision"])
        return saved["rule"]["id"]

    named = {"Cross": rule("Cross on US100", "Cross", inputs=[{"id": "in_0", "value": 7}]), "Fetched": rule("Fetched", "Cross", alert_calls="message"),
             "Other": rule("Two series", "Other"), "Stops": rule("It stops", "Stops")}
    # A rule runs on Capital.com's prices, which a replay reads in the database. This one was changed by hand to read files.
    kept = root / "ta" / "rules.json"
    content = json.loads(kept.read_text())
    content["rules"][1]["asset"] = {"provider": "dukascopy", "key": "us100"}
    kept.write_text(json.dumps(content))
    os.makedirs(root / "files" / "saxo")
    recorded(str(root / "files" / "capital" / "bars" / "us100"), "US100", 10)
    recorded(str(root / "prices" / "dukascopy" / "bars" / "us100"), "", 10)
    return {"root": root, "ids": ids, "rules": named}


@pytest.fixture(scope="module")
def watactl(tmp_path_factory) -> str:
    folder = tmp_path_factory.mktemp("programs")
    subprocess.run(["go", "build", "-buildvcs=false", "-o", f"{folder}/", "./cmd/watactl"], cwd=ROOT, check=True)
    return str(folder / "watactl")


def both(watactl: str, command: str, arguments: list[str], **around) -> list[tuple[int, str, str]]:
    """What each language ends with, answers and says is wrong."""
    environment = {name: value for name, value in os.environ.items() if name != "WATA_CONFIG_PATH"}
    environment.update(TZ="UTC", PYTHONDONTWRITEBYTECODE="1", PYTHONPATH=os.pathsep.join((ROOT, os.path.join(ROOT, "src"))), **around)

    def run(program):
        done = subprocess.run(held_here([*program, *arguments]), cwd=ROOT, env=environment, capture_output=True, text=True, timeout=120)
        return done.returncode, done.stdout, done.stderr

    with ThreadPoolExecutor(2) as pool:
        return list(pool.map(run, ([sys.executable, "-W", "ignore", "-m", f"src.ta_engine.{command}"], [watactl, f"ta-{command}"])))


def timeless(text: str) -> str:
    """An answer but for what its runs took and held. An answer of the runner says how many milliseconds it took: its size too."""
    text = re.sub(r'"(milliseconds|seconds|answered_bytes)": \{[^}]*\}', r'"\1": {}', text)
    return re.sub(r'"(milliseconds|seconds|answered_bytes|memory_mb|memory_at_start_mb|held_mb)": (null|[-0-9.e]+)', r'"\1": 0', text)


def alike(done: list[tuple[int, str, str]]) -> dict:
    """Both ended the same, with the same answer, which is given."""
    (code, out, wrong), (our_code, ours, our_wrong) = done
    assert code == our_code, wrong + our_wrong
    assert timeless(ours) == timeless(out)
    assert our_wrong == wrong
    return json.loads(ours) if ours else {"refused": wrong}


def test_the_runner_is_tried(watactl):
    done = both(watactl, "runner", [])
    said = alike(done)
    assert said["bars"] == 50 and said["alerts"] > 0 and said["runner"]["pinets"]


def test_a_machine_without_node_says_so(watactl):
    done = both(watactl, "runner", [], PATH="/nowhere")
    assert alike(done) == {"refused": "The Pine runner does not work here: No Node ('node') here\n"}
    assert done[1][0] == 1


@pytest.mark.parametrize("name, arguments, holds", (
    ("a rule", ["--rule", "@Fetched", "--from", "2026-10-13"], {"history_days": 0}),
    ("the days before each day", ["--rule", "@Fetched", "--from", "2026-10-12", "--to", "2026-10-14", "--history-days", "1", "--restart-time", "03:00"], {"history_days": 1}),
    ("a script", ["--script", "@Cross", "--asset", "dukascopy/us100", "--bars", "R600", "--side", "ask", "--from", "2026-10-13", "--inputs", '{"in_0": 9}',
                  "--map", "Up=long", "--map", "Down = close-position", "--indice", "dax"], {"history_days": 1}),
    ("every alert as a message", ["--script", "@Cross", "--asset", "dukascopy/us100", "--bars", "5", "--from", "2026-10-13", "--messages"], {"history_days": 1}),
    ("another series", ["--script", "@Other", "--asset", "dukascopy/us100", "--from", "2026-10-13", "--map", "Up=long"], {"history_days": 1}),
))
def test_a_replay_answers_alike(watactl, made, name, arguments, holds):
    said = alike(both(watactl, "replay", [*with_ids(made, arguments, "@Fetched"), "--root", str(made["root"] / "ta"), "--prices", str(made["root"] / "prices")]))
    assert holds.items() <= said["engine"].items() and any(day["bars"] for day in said["days"]) and said["alerts"]


def with_ids(made: dict, arguments: list[str], *rules: str) -> list[str]:
    """The arguments with the ids of what they name: a rule after --rule, a script otherwise."""
    return [one if one[0] != "@" else (made["rules"] if place and arguments[place - 1] == "--rule" else made["ids"])[one[1:]] for place, one in enumerate(arguments)]


SMALL = ["--day", "2026-10-13", "--repeat", "2", "--appends", "30", "--memory-mb", "256"]


@pytest.mark.parametrize("name, arguments", (
    ("a rule", ["--rule", "@Cross", *SMALL]),
    ("everything kept", ["--rule", "@Cross", *SMALL, "--full"]),
    ("a copy cut down", ["--rule", "@Cross", *SMALL, "--against", "@Cut", "--profile"]),
    ("another script", ["--rule", "@Cross", *SMALL, "--against", "@Other", "--prices", "@prices"]),
    ("a script", ["--script", "@Cross", "--asset", "capital/US100", "--bars", "R60", "--messages", "--map", "Up=long", *SMALL, "--history-days", "1", "--restart-time", "21:15"]),
    ("all of a day one at a time", ["--rule", "@Cross", "--day", "2026-10-13", "--repeat", "0", "--appends", "0", "--memory-mb", "256"]),
))
def test_a_benchmark_measures_the_same_runs(watactl, made, name, arguments):
    arguments = with_ids({**made, "ids": {**made["ids"], "prices": str(made["root"] / "prices")}}, arguments)
    done = both(watactl, "bench", [*arguments, "--root", str(made["root"] / "ta"), "--files", str(made["root"] / "files")])
    answers = [json.loads(out) for _, out, _ in done]
    profiles = [one.pop("profile", None) for one in answers]
    assert timeless(json.dumps(answers[0])) == timeless(json.dumps(answers[1]))
    assert [code for code, _, _ in done] == [0, 0] and done[0][2] == done[1][2]
    theirs, ours = (one["measured"] for one in answers)
    assert ours["whole"]["signals"] > 0
    # As long as the digits of what each run took.
    for one, other in zip(theirs["whole"]["runs"] + [theirs["continued"]["load"]], ours["whole"]["runs"] + [ours["continued"]["load"]]):
        assert abs(one["answered_bytes"] - other["answered_bytes"]) < 4
    # What a runner holds is of the same size, and what each run took is there. A Mac that holds them here lets neither ask
    # `ps` for the first.
    sizes = [theirs["memory_at_start_mb"], ours["memory_at_start_mb"]]
    assert sizes == [None, None] if sys.platform == "darwin" else 0.5 < sizes[1] / sizes[0] < 2
    held = [run["memory_mb"] for run in [*ours["whole"]["runs"], ours["continued"]["check"]]]
    assert all(one is None if sizes[1] is None else one > 10 for one in held)
    assert all(run["seconds"] > 0 for run in ours["whole"]["runs"])
    assert (ours["continued"]["held_mb"] is None) == (sizes[1] is None)
    if "--profile" in arguments:
        for profile in profiles:
            assert {"the script's compiled code", "PineTS and the runner"} <= profile["groups"].keys() and profile["milliseconds"] > 0
            assert any(one["code"] for one in profile["functions"]) and list(profile["functions"][0]) == ["group", "function", "milliseconds", "share_percent", "code"]
            assert 99 < sum(group["share_percent"] for group in profile["groups"].values()) < 101


@pytest.mark.parametrize("command, arguments, code", (
    ("replay", ["--rule", "0" * 12, "--from", "2026-10-13"], 1),
    ("replay", ["--script", "@Cross", "--from", "2026-10-13"], 1),
    ("replay", ["--rule", "@Cross", "--from", "2026-10-13"], 1),
    ("replay", ["--rule", "@Fetched", "--from", "2026-10-13", "--node", "no-such-node"], 1),
    ("replay", ["--script", "@Stops", "--asset", "dukascopy/us100", "--from", "2026-10-13"], 1),
    ("replay", ["--rule", "@Cross", "--from", "2026-10-13", "--map", "Up=buy"], 2),
    ("bench", ["--rule", "@Stops", *SMALL, "--files", "@files"], 1),
    ("bench", ["--rule", "@Cross", "--day", "2026-10-15", "--files", "@files"], 1),
    ("bench", ["--rule", "@Cross", *SMALL, "--files", "@files", "--against", "0" * 12], 1),
    ("bench", ["--rule", "@Cross", *SMALL], 1),
))
def test_what_cannot_be_done_is_said_alike(watactl, made, command, arguments, code):
    arguments = with_ids({**made, "ids": {**made["ids"], "files": str(made["root"] / "files")}}, arguments)
    done = both(watactl, command, [*arguments, "--root", str(made["root"] / "ta"), "--prices", str(made["root"] / "prices")])
    alike(done)
    assert done[1][0] == code


def test_a_restart_time_that_is_none_is_refused(watactl, made):
    """In the words of the settings, where Python says what its int() makes of it (docs/go-port/README.md)."""
    asked = [*with_ids(made, ["--rule", "@Cross", *SMALL]), "--files", str(made["root"] / "files"), "--root", str(made["root"] / "ta"), "--restart-time", "noon"]
    (theirs, _, said), (ours, _, refused) = both(watactl, "bench", asked)
    assert theirs == ours == 1 and "invalid literal for int()" in said
    assert json.loads(refused) == {"error": "A restart time is a time of day, HH:MM (UTC), not 'noon'"}


@pytest.mark.parametrize("command, arguments", (
    ("replay", []),
    ("replay", ["--rule", "a", "--script", "b", "--from", "2026-10-13"]),
    ("replay", ["--rule", "a", "--from", "13/10/2026"]),
    ("replay", ["--rule", "a", "--from", "2026-10-13", "--side", "mid"]),
    ("bench", ["--rule", "a"]),
    ("bench", ["--rule", "a", "--day", "2026-10-13", "--repeat", "often"]),
    ("bench", ["--rule", "a", "--day", "2026-10-13", "more"]),
))
def test_what_is_not_asked_as_it_should_be_is_no_command(watactl, command, arguments):
    assert [code for code, _, _ in both(watactl, command, arguments)] == [2, 2]


def test_the_same_from_a_database(watactl, made, place, tmp_path):
    place.tables()
    place.on_a_connection(lambda connection: backtests.keep_in_tables(connection, str(made["root"] / "files")))
    settings = {"trade.config.ta_engine.history_days": 1, "trade.config.ta_engine.restart_time": "21:15", "admin.persistant.ta_path": str(made["root"] / "ta")}
    config = tmp_path / "config.json"
    config.write_text(json.dumps(place.configured(settings)))
    said = alike(both(watactl, "replay", ["--script", made["ids"]["Cross"], "--asset", "capital/US100", "--from", "2026-10-13", "--map", "Up=long"], WATA_CONFIG_PATH=str(config)))
    assert said["days"][0]["bars"] > 0 and said["signals"] > 0
    said = alike(both(watactl, "bench", ["--rule", made["rules"]["Cross"], *SMALL], WATA_CONFIG_PATH=str(config)))
    assert said["measured"]["whole"]["signals"] > 0
