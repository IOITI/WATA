"""
Where a backtest's time goes: a finished run made again on the same prices, in a copy of its folder that is removed at the
end, with a clock around each of its parts. It writes nothing of WATA's: the prices come through the run's own read-only
connection, the script's answers from those the runner gave before (the runner is never started).

On the server, from the Mac, while no backtest runs (a few minutes at the lowest priority):

    ssh <server> docker exec -i admin1 nice -n 19 python3 - < conformance/backtest_parts.py

A run's id may follow the dash; without one, the longest finished run of one Pine script on the recorded turbos is taken.
What it prints holds durations and counts, and nothing of what was traded.
"""

import contextlib
import functools
import glob
import inspect
import io
import json
import os
import resource
import shutil
import sys
import tempfile
import time

ROOT = os.environ.get("WATA_ROOT") or ("/app" if os.path.isdir("/app/src") else os.getcwd())
os.chdir(ROOT)
sys.path[:0] = [ROOT, os.path.join(ROOT, "src")]

READ, ORDER, ASSETS = "database: rows asked and received", "turbos' bars put in order", "the chart's and the index's bars"
SIGNALS, OWN, RANDOM = "the script's signals read back", "the strategy's own trades", "the random entries"
FIGURES, WRITE, REST = "figures of the report", "files written", "everything else"
PARTS = (SIGNALS, READ, ORDER, ASSETS, OWN, RANDOM, FIGURES, WRITE)


class Clock:
    """Each part's own time: what it calls of another part is that part's."""

    def __init__(self):
        self.spent, self.calls, self.rows, self._stack = dict.fromkeys(PARTS, 0.0), dict.fromkeys(PARTS, 0), 0, []

    def _enter(self, part):
        now = time.perf_counter()
        if self._stack:
            self.spent[self._stack[-1][0]] += now - self._stack[-1][1]
        self._stack.append([part, now])

    def _leave(self):
        now = time.perf_counter()
        part, since = self._stack.pop()
        self.spent[part] += now - since
        self.calls[part] += 1
        if self._stack:
            self._stack[-1][1] = now

    def around(self, owner, name, part):
        function = getattr(owner, name)

        @functools.wraps(function)
        def timed(*args, **kwargs):
            # The random entries are traded by simulators too: theirs.
            if self._stack and self._stack[-1][0] == RANDOM:
                return function(*args, **kwargs)
            self._enter(part)
            try:
                return function(*args, **kwargs)
            finally:
                self._leave()

        @functools.wraps(function)
        async def awaited(*args, **kwargs):
            self._enter(part)
            try:
                answer = await function(*args, **kwargs)
                if part == READ:
                    self.rows += len(answer or ())
                return answer
            finally:
                self._leave()

        setattr(owner, name, awaited if inspect.iscoroutinefunction(function) else timed)


def read(path):
    try:
        with open(path, encoding="utf-8") as in_file:
            return json.load(in_file)
    except (OSError, ValueError):
        return {}


def under_way() -> bool:
    for path in glob.glob("/proc/[0-9]*/cmdline"):
        with contextlib.suppress(OSError), open(path, "rb") as in_file:
            if b"src.backtest.run" in (said := in_file.read()) or b"src.research.study" in said:
                return True
    return False


def longest(runs: str) -> str | None:
    found = []
    for folder in glob.glob(os.path.join(runs, "*")):
        request, status = read(os.path.join(folder, "request.json")), read(os.path.join(folder, "status.json"))
        if (status.get("state") == "done" and (request.get("source") or {}).get("kind") == "pine" and not request.get("sweep")
                and request.get("turbos") != "modelled" and (request.get("baseline") or {}).get("repetitions")):
            days = ((read(os.path.join(folder, "summary.json")).get("days") or {}).get("tested")) or 0
            found.append((days, os.path.basename(folder)))
    return max(found)[1] if found else None


def main(arguments: list[str]) -> int:
    from src.admin.context import AdminSettings
    from src.backtest import figures, regimes, robustness, run as backtest
    from src.backtest.baseline import Baseline
    from src.backtest.data import DatabaseData, FileData
    from src.backtest.edge import EdgeMeter
    from src.backtest.simulator import Simulator
    from src.database.postgres import PostgresConnectionManager
    from src.ta_engine.replay import ReplaySession
    from src.ta_engine.runner import NodeRunner, RunnerFailed

    async def not_started(*_arguments):
        return None

    async def not_kept(*_arguments):
        raise RunnerFailed("this day's answer is not kept, and the runner is not started here")

    ReplaySession.start = ReplaySession.stop = not_started
    NodeRunner.request = not_kept
    root = os.environ.get("WATA_BACKTESTS") or AdminSettings.from_config(backtest._config()).backtests_path
    data = os.environ.get("WATA_BACKTEST_DATA", "database")
    runs = os.path.join(root, "runs")
    if under_way():
        print("A backtest or a study is running: try again once it is over.")
        return 1
    run_id = arguments[0] if arguments else longest(runs)
    kept = os.path.join(runs, os.path.basename(run_id or ""))
    if not run_id or not os.path.isfile(os.path.join(kept, "request.json")):
        print("No finished run of one Pine script on the recorded turbos was found.")
        return 1

    clock = Clock()
    for owner, names, part in (
        (PostgresConnectionManager, ("fetch",), READ), (DatabaseData, ("day",), ORDER), (FileData, ("day",), ORDER),
        (backtest, ("_asset_series", "_index_series"), ASSETS), (backtest, ("pine_signals",), SIGNALS),
        (Simulator, ("run_day",), OWN), (Baseline, ("run_day", "finish"), RANDOM),
        (EdgeMeter, ("add_day", "report"), FIGURES), (regimes, ("day_features", "label_days"), FIGURES),
        (backtest, ("_report",), FIGURES), (figures, ("against_random", "rests_on", "code_digest"), FIGURES),
        (robustness, ("monte_carlo_drawdown", "without_best_days"), FIGURES), (backtest, ("_write",), WRITE),
    ):
        for name in names:
            clock.around(owner, name, part)

    copy = tempfile.mkdtemp(prefix="wata-timing-")
    try:
        folder = os.path.join(copy, "run")
        shutil.copytree(kept, folder)
        said = io.StringIO()
        began, cpu = time.perf_counter(), time.process_time()
        stand_in = os.environ.get("WATA_RUNNER")  # a trial's, never the server's
        with contextlib.redirect_stdout(said), contextlib.redirect_stderr(said):
            code = backtest.main(["--run", folder, "--data", data, "--signal-cache", os.path.join(root, "_signal_cache"),
                                  *(["--runner", stand_in] if stand_in else [])])
        wall, cpu = time.perf_counter() - began, time.process_time() - cpu
        if code:
            print(f"The run could not be made again (exit {code}): the script's answers may no longer all be kept. "
                  "Name a newer run.\n" + "\n".join(said.getvalue().splitlines()[-4:]))
            return 1
        summary, before = read(os.path.join(folder, "summary.json")), read(os.path.join(kept, "summary.json"))
        peak = resource.getrusage(resource.RUSAGE_SELF).ru_maxrss / (1024 if sys.platform == "linux" else 1024 * 1024)
        same = [name for name in ("trades.json", "signals.json", "days.json", "edge.json", "baseline.json", "sweep.json")
                if os.path.exists(os.path.join(kept, name))]
        differ = [name for name in same if open(os.path.join(kept, name), "rb").read() != open(os.path.join(folder, name), "rb").read()]
        code_same = (summary.get("made_with") or {}).get("code") == (before.get("made_with") or {}).get("code")
        print(f"{(summary.get('days') or {}).get('tested')} days, {clock.rows:,} rows read, "
              f"{(summary.get('against_random') or {}).get('repetitions') or 'no'} random repetitions, "
              f"WATA {(summary.get('made_with') or {}).get('version')}")
        print(f"{wall:8.1f} s in all, {cpu:.1f} s of processor, {peak:.0f} MB at most")
        for part in PARTS:
            print(f"{clock.spent[part]:8.1f} s  {100 * clock.spent[part] / wall:4.0f} %  {part}")
        rest = wall - sum(clock.spent.values())
        print(f"{rest:8.1f} s  {100 * rest / wall:4.0f} %  {REST}")
        print("Its files are those of the run kept, byte for byte." if not differ else
              f"Files that differ from the run kept: {', '.join(differ)}"
              + ("" if code_same else " (it was made with other code)"))
        return 0
    finally:
        shutil.rmtree(copy, ignore_errors=True)


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
