"""
``watadisk`` from outside, by the Python (``src.disk.collect``) and by the Go (``cmd/watadisk``), whatever --runtime says: a
server's folder made up, a ``docker`` that writes down what it is asked and answers from a script, and both run on a folder of
the same path. Compared: what Docker was asked, the files kept, the words and the exit code; the moments, the times taken and
the figures of this machine's own disk aside.
"""

import fcntl
import json
import os
import re
import shutil
import stat
import subprocess
import sys
from datetime import datetime, timedelta, timezone

import pytest

from conformance.harness import ROOT
from conformance.here import held_here
from conformance.words import of_the_image

GB = 1_000_000_000
NOW = datetime.now(timezone.utc)

DF = "\n".join(json.dumps(row) for row in (
    {"Type": "Images", "TotalCount": "10", "Active": "8", "Size": "4.035GB", "Reclaimable": "4.857kB (0%)"},
    {"Type": "Containers", "TotalCount": "16", "Active": "15", "Size": "30.77MB", "Reclaimable": "3.277MB (10%)"},
    {"Type": "Local Volumes", "TotalCount": "12", "Active": "1", "Size": "0B", "Reclaimable": "0B"},
    {"Type": "Build Cache", "TotalCount": "78", "Active": "0", "Size": "5.544GB", "Reclaimable": "902.6MB"},
    {"Type": "Something new", "Size": "1GB", "Reclaimable": "0B"},
)) + "\n\n"
BUILDX = ("ID\t\t\t\t\tRECLAIMABLE\tSIZE\t\tLAST ACCESSED\nabc*\ttrue\t\t933.2MB\t\t23 hours ago\n"
          "Shared:\t\t4.017GB\nPrivate:\t1.527GB\nReclaimable:\t5.544GB\nTotal:\t\t5.544GB\n")
TABLES = "\n".join("\t".join(row) for row in (
    ("price_bar_10s", "price_bar_10s_y2026m10", "462000000"), ("price_bar_10s", "price_bar_10s_y2026m11", "424000000"),
    ("price_recorder_coverage", "price_recorder_coverage", "19000000"), ("capital_bar_10s", "capital_bar_10s_y2026m11", "17000000"),
    ("ta_rule_run", "ta_rule_run", " 23000000 "), ("turbo_data_position", "turbo_data_position", "288000"),
    ("odd", "odd", "-1"), ("short", "1"),
)) + "\n"

FAKE_DOCKER = '''#!__PYTHON__
import json, os, sys, time
here = os.path.dirname(os.path.abspath(__file__))
asked = sys.argv[1:]
with open(os.path.join(here, "calls.jsonl"), "a") as calls:
    calls.write(json.dumps(asked) + "\\n")
for word, answer in json.load(open(os.path.join(here, "answers.json"))):
    if word in " ".join(asked):
        sys.stdout.write(answer.get("out", ""))
        sys.stderr.write(answer.get("err", ""))
        sys.stdout.flush()
        if answer.get("kill"):
            os.kill(os.getpid(), 9)
        sys.exit(answer.get("code", 0))
sys.stderr.write("docker: not answered\\n")
sys.exit(1)
'''


def answers(**changed) -> list:
    given = {"info": {"out": "DOCKER_ROOT\n"}, "system df": {"out": DF}, "buildx du": {"out": BUILDX},
             "pg_total_relation_size": {"out": TABLES}, "pg_database_size": {"out": "990000000\n"}}
    given.update({word.replace("_", " ") if word in ("system_df", "buildx_du") else word: answer for word, answer in changed.items()})
    return list(given.items())


@pytest.fixture(scope="module")
def program(tmp_path_factory):
    folder = tmp_path_factory.mktemp("watadisk")
    subprocess.run(["go", "build", "-buildvcs=false", "-o", f"{folder}/", "./cmd/watadisk"], cwd=ROOT, check=True)
    return str(folder / "watadisk")


def write(path: str, size: int = 0, text: str | None = None) -> None:
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "wb") as file:
        file.write(text.encode() if text is not None else b"x" * size)


def sample_line(days_ago: float, available: int = 40 * GB, **more) -> str:
    return json.dumps({"v": 1, "at": (NOW - timedelta(days=days_ago)).isoformat(), "note": "é",
                       "filesystems": [{"mount": "/", "total": 96 * GB, "available": available, "wata": True}], **more}) + "\n"


def server(place: str) -> None:
    """A server's folder under ``place``/wata, Docker's own folder and a victim beside it."""
    base = f"{place}/wata"
    write(f"{base}/var/lib/backtests/runs/20261117-070000-abcdef/summary.json", 300_000)
    write(f"{base}/var/lib/backtests/_signal_cache/answer.json", 1_200_000)
    write(f"{base}/var/lib/backtests/paper/index.json", 10_000)
    write(f"{base}/var/lib/backtests/big/deep/deeper/file", 2_000_000)
    write(f"{base}/var/log/wata-trader-async/wata-trader-async.log", 100_000)
    write(f"{base}/var/log/wata-admin/audit.jsonl", 5_000)
    for name, size in (("wata-2026-11-15-full.dump", 60_000), ("wata-2026-11-16.dump", 20_000), ("last.json", 100), ("wata-x.dump", 10)):
        write(f"{base}/var/lib/backups/{name}", size)
    os.symlink(f"{base}/var/lib/backups/last.json", f"{base}/var/lib/backups/wata-2026-11-17.dump")
    for label, day in (("us100", "2026-11-03"), ("us100", "2026-11-05"), ("de40", "2026-10-30")):
        write(f"{base}/var/lib/price_history/dukascopy/bars/{label}/{day}.csv.gz", 10_000)
    write(f"{base}/var/lib/price_history/dukascopy/bars/empty/.keep")
    write(f"{base}/var/lib/price_history/dukascopy/bars/notes.txt")
    write(f"{base}/var/lib/price_history/capital/bars/us100/2026-11-14.csv.gz", 4_000)
    write(f"{base}/0.88.0/deploy/docker-compose.yml", 1_100_000)
    write(f"{base}/1.2.3-rc/notes", 1_100_000)
    write(f"{base}/release/history.jsonl", 2_000)
    os.symlink(f"{base}/var/lib/backtests", f"{base}/var/lib/linked")
    os.mkfifo(f"{base}/var/lib/pipe")
    write(f"{place}/docker/containers/abc/abc-json.log", 40_000)
    write(f"{place}/victim", text="untouched")


def listing(folder: str) -> dict:
    """What a folder holds: each name's kind and mode, a link's aim, a file's text."""
    found = {}
    if os.path.islink(folder) or not os.path.isdir(folder):
        return {"": "no folder"}
    for name in sorted(os.listdir(folder)):
        path = os.path.join(folder, name)
        held = os.lstat(path)
        if stat.S_ISLNK(held.st_mode):
            found[name] = f"link to {os.readlink(path)}"
        elif stat.S_ISREG(held.st_mode):
            with open(path, "rb") as file:
                found[name] = (stat.S_IMODE(held.st_mode), file.read().decode("utf-8", "replace"))
        else:
            found[name] = f"{stat.S_IFMT(held.st_mode):o} {stat.S_IMODE(held.st_mode):o}"
    return found


def steady(sample: dict) -> dict:
    """A sample without what each run reads for itself."""
    sample["at"] = sample["took_seconds"] = "aside" if "took_seconds" in sample else sample.get("at")
    for system in sample.get("filesystems") or []:
        for key in ("used", "free", "available", "inodes_total", "inodes_free"):
            if key in system and "took_seconds" in sample:
                system[key] = type(system[key]).__name__
    if "/var/log" in (sample.get("host_folders") or {}):
        sample["host_folders"]["/var/log"] = "aside"
    trend = sample.get("trend")
    if trend:
        trend["available_per_day"] = trend["available_per_day"] is not None and "a pace"
        trend["over_days"] = round(trend["over_days"], 1)
    return sample


def written(text: str) -> str:
    """A sample as it stands in a file: the figures aside, whether it is compact and in ASCII kept."""
    try:
        read = json.loads(text)
    except ValueError:
        return text  # what a test put there
    compact = text == json.dumps(read, separators=(",", ":"))
    return f"{compact} {json.dumps(steady(read)) if isinstance(read, dict) else text}"


def kept(folder: str) -> dict:
    found = listing(folder)
    for name, value in found.items():
        if name.endswith(".part"):
            raise AssertionError(f"a partial file was left: {name}")
        if name == "latest.json" and isinstance(value, tuple):
            found[name] = (value[0], written(value[1]))
        elif name == "samples.jsonl" and isinstance(value, tuple):
            found[name] = (value[0], [written(line) for line in value[1].split("\n")])
    return found


def said(text: str) -> str:
    """The words without the figures of this machine's disk, and the name a run gives a partial file."""
    text = re.sub(r"^\S+  (\S+): .*$", r"a time  \1: the free space", text, flags=re.M)
    text = re.sub(r"^Free space: [+-]\S+ MB a day over \S+ days", "Free space: a pace", text, flags=re.M)
    text = re.sub(r"^(  System|    System|  System logs|    System logs|  Logs) .*$", r"\1 aside", text, flags=re.M)
    return re.sub(r"\.[0-9a-f]{16}\.part", ".part", text)


def scene(tmp_path, program, language: str, arrange, arguments, docker: list, env: dict) -> dict:
    place = str(tmp_path / "place")
    shutil.rmtree(place, ignore_errors=True)
    server(place)
    fake = f"{place}/bin"
    write(f"{fake}/docker", text=FAKE_DOCKER.replace("__PYTHON__", sys.executable))
    os.chmod(f"{fake}/docker", 0o755)
    write(f"{fake}/answers.json", text=json.dumps(docker).replace("DOCKER_ROOT", f"{place}/docker"))
    held = arrange(place) if arrange else None
    command = [sys.executable, "-m", "src.disk.collect"] if language == "python" else [program]
    environment = {**os.environ, "PATH": f"{fake}{os.pathsep}{os.environ['PATH']}", "PYTHONPATH": f"{ROOT}{os.pathsep}{ROOT}/src",
                   "PYTHONDONTWRITEBYTECODE": "1", "COLUMNS": "80", **env}
    environment.pop("WATA_DOCKER", None) if "WATA_DOCKER" not in env else None
    done = subprocess.run(held_here([*command, *[a.replace("BASE", f"{place}/wata") for a in arguments]]), cwd=ROOT, env=environment,
                          capture_output=True, text=True, timeout=60)
    try:
        with open(f"{fake}/calls.jsonl") as calls:
            asked = [json.loads(line) for line in calls]
    except OSError:
        asked = []
    if hasattr(held, "close"):
        held.close()
    traceback = "Traceback" in done.stderr
    with open(f"{place}/victim") as victim:
        untouched = victim.read()
    return {"code": done.returncode, "out": said(done.stdout), "err": "an error" if traceback or done.stderr.startswith("watadisk: [") else of_the_image(said(done.stderr)),
            "asked": asked, "own": kept(f"{place}/wata/var/disk"), "readers": kept(f"{place}/wata/var/lib/disk"), "victim": untouched}


def compare(tmp_path, program, arrange=None, arguments=("now", "--base", "BASE"), docker=None, env=None) -> dict:
    both = [scene(tmp_path, program, language, arrange, arguments, docker or answers(), env or {}) for language in ("python", "go")]
    for key in both[0]:
        assert both[1][key] == both[0][key], key
    assert both[0]["victim"] == "untouched"
    return both[1]


def own(place: str) -> str:
    os.makedirs(f"{place}/wata/var/disk", mode=0o700, exist_ok=True)
    return f"{place}/wata/var/disk"


def readers(place: str) -> str:
    os.makedirs(f"{place}/wata/var/lib/disk", exist_ok=True)
    return f"{place}/wata/var/lib/disk"


def history(folder, days=(20, 13.5, 2, 1)) -> None:
    write(f"{folder}/samples.jsonl", text="".join(sample_line(day) for day in days) + '{"at": "cut')


# ── the sample ──


def test_a_first_sample_goes_on_from_the_readers_samples(tmp_path, program):
    done = compare(tmp_path, program, lambda place: history(readers(place)))

    assert done["code"] == 0 and len(done["own"]["samples.jsonl"][1]) == 4 + 1  # the one 20 days old is gone
    assert done["own"]["samples.jsonl"] == done["readers"]["samples.jsonl"]
    assert "a pace" in done["out"]


def test_a_later_sample_reads_its_own_folder_alone(tmp_path, program):
    def arrange(place):
        history(own(place), (3,))
        history(readers(place), (2, 1))

    assert len(compare(tmp_path, program, arrange)["readers"]["samples.jsonl"][1]) == 2 + 1


def test_a_server_without_a_sample_yet(tmp_path, program):
    done = compare(tmp_path, program)

    assert done["code"] == 0 and [c[0] for c in done["asked"]] == ["info", "system", "buildx", "exec", "exec"]
    assert "Free space" not in done["out"]


@pytest.mark.parametrize("changed", [
    {"info": {"err": "Cannot connect\nto the daemon\n", "code": 1}},
    {"info": {"out": "  \n"}},
    {"system_df": {"out": "half {", "code": 0}},
    {"system_df": {"out": "[1]\n"}},
    {"system_df": {"out": "docker says why on its output\n", "code": 3}},
    {"system_df": {"code": 7}},
    {"system_df": {"kill": True}},
    {"system_df": {"out": '{"Type": "Images", "Size": "1.2.3GB"}\n'}},
    {"system_df": {"out": '{"Type": "Build Cache", "Size": 12, "Reclaimable": null}\n{"Type": "Images"}\n'}},
    {"buildx_du": {"err": "buildx: unknown command\n", "code": 1}},
    {"buildx_du": {"out": "Total:\t12MB\n"}},
    {"buildx_du": {"out": "Shared:\tlots\nTotal:\t12MB\n"}},
    {"buildx_du": {"out": "Shared:\t20MB\nTotal:\t12MB\n"}},
    {"pg_total_relation_size": {"err": "Error response from daemon: No such container: postgres\n", "code": 1}},
    {"pg_total_relation_size": {"out": ""}, "pg_database_size": {"out": "none\n"}},
    {"pg_database_size": {"err": "é" * 400, "code": 2}},
], ids=lambda changed: f"{next(iter(changed))} {json.dumps(changed)[-30:]}")
def test_each_source_that_fails_or_answers_oddly_is_said_the_same(tmp_path, program, changed):
    assert compare(tmp_path, program, docker=answers(**changed))["code"] == 0


def test_docker_not_installed(tmp_path, program):
    done = compare(tmp_path, program, env={"WATA_DOCKER": "/nonexistent/docker"})

    assert done["code"] == 0 and "is not installed" in done["out"]


# ── links, pipes and folders left where containers write ──


def linked(folder_of, *names):
    def arrange(place):
        for name in names:
            os.symlink(f"{place}/victim", f"{folder_of(place)}/{name}")
    return arrange


def test_links_left_where_the_readers_read_are_replaced_never_written_through(tmp_path, program):
    done = compare(tmp_path, program, linked(readers, "samples.jsonl", "latest.json", "said.json"))

    assert done["code"] == 0 and isinstance(done["readers"]["latest.json"], tuple)
    assert done["readers"]["said.json"].startswith("link")


def test_the_readers_samples_are_taken_over_only_from_a_plain_file(tmp_path, program):
    def pipe(place):
        os.mkfifo(f"{readers(place)}/samples.jsonl")

    def folder(place):
        os.makedirs(f"{readers(place)}/samples.jsonl")

    def link(place):
        write(f"{place}/elsewhere", text=sample_line(1))
        os.symlink(f"{place}/elsewhere", f"{readers(place)}/samples.jsonl")

    assert compare(tmp_path, program, pipe)["code"] == 0
    assert compare(tmp_path, program, folder)["code"] == 1  # a file cannot be renamed over a folder
    assert len(compare(tmp_path, program, link)["own"]["samples.jsonl"][1]) == 1 + 1


def test_samples_of_its_own_that_are_no_plain_file_are_not_read_nor_replaced_by_the_readers(tmp_path, program):
    def arrange(place):
        os.symlink(f"{place}/victim", f"{own(place)}/samples.jsonl")
        history(readers(place))

    done = compare(tmp_path, program, arrange)
    assert done["code"] == 0 and len(done["own"]["samples.jsonl"][1]) == 1 + 1


@pytest.mark.parametrize("what", ["a link", "a file", "a link to nothing"])
def test_a_readers_folder_that_is_none_is_said_and_the_sample_kept(tmp_path, program, what):
    def arrange(place):
        os.makedirs(f"{place}/elsewhere")
        if what == "a file":
            write(f"{place}/wata/var/lib/disk", text="")
        else:
            os.symlink(f"{place}/elsewhere" if what == "a link" else f"{place}/nothing", f"{place}/wata/var/lib/disk")

    done = compare(tmp_path, program, arrange)
    assert done["code"] == 1 and "not copied to" in done["err"]
    assert os.listdir(tmp_path / "place" / "elsewhere") == []


@pytest.mark.parametrize("what", ["own is a link", "own is a file", "the lock is a link", "latest is a folder"])
def test_a_folder_of_its_own_that_cannot_be_written_stops_it(tmp_path, program, what):
    def arrange(place):
        if what == "own is a link":
            os.makedirs(f"{place}/elsewhere")
            os.makedirs(f"{place}/wata/var", exist_ok=True)
            os.symlink(f"{place}/elsewhere", f"{place}/wata/var/disk")
        elif what == "own is a file":
            write(f"{place}/wata/var/disk", text="")
        elif what == "the lock is a link":
            os.symlink(f"{place}/victim", f"{own(place)}/.lock")
        else:
            os.makedirs(f"{own(place)}/latest.json/inside")

    assert compare(tmp_path, program, arrange)["code"] == 1


def test_one_sample_at_a_time(tmp_path, program):
    def arrange(place):
        lock = open(f"{own(place)}/.lock", "w")
        fcntl.flock(lock, fcntl.LOCK_EX)
        return lock

    done = compare(tmp_path, program, arrange)
    assert done["code"] == 0 and done["err"] == "A sample is being taken already\n" and done["asked"] == []


# ── show, and the command line ──


def latest_line(**more) -> str:
    return sample_line(0.1, took_seconds=1.25, trend={"available_per_day": -1234567, "over_days": 14.0, "samples": 9},
                       folders={"": 5 * GB, "var/lib/backups": GB, "var/log": 7}, tables={"price_bar_10s": 3 * GB, "other": 5},
                       errors={"docker": "it failed", "database": "so did this"}, **more)


@pytest.mark.parametrize("where", ["own", "readers", "none", "own is a link", "own is cut"])
def test_show_says_the_newest_sample(tmp_path, program, where):
    def arrange(place):
        if where == "own":
            write(f"{own(place)}/latest.json", text=latest_line())
            write(f"{readers(place)}/latest.json", text="{}")
        elif where == "readers":
            write(f"{readers(place)}/latest.json", text=latest_line())
        elif where != "none":
            if where == "own is a link":
                os.symlink(f"{place}/victim", f"{own(place)}/latest.json")
            else:
                write(f"{own(place)}/latest.json", text='{"at": ')
            write(f"{readers(place)}/latest.json", text=latest_line())

    done = compare(tmp_path, program, arrange, ("show", "--base=BASE"))
    assert done["code"] == (1 if where == "none" else 0) and done["asked"] == []


@pytest.mark.parametrize("arguments", [
    (), ("what",), ("now", "again"), ("--base",), ("-h",), ("--help", "x"), ("show", "--nope", "--base", "BASE"), ("--ba", "BASE", "show"),
    ("--base", "--nope"),
], ids=" ".join)
def test_the_command_line_is_read_the_same(tmp_path, program, arguments):
    compare(tmp_path, program, arguments=arguments)
