"""
What the programs WATA starts are said to have ended for, and the memory they and their container hold
(src/price_history/process.py), read from files as Linux writes them, made up here.
"""

import tempfile
from pathlib import Path

from conformance.reference import answers

PROCESS = "internal/process"


def written(folder, files):
    for name, text in files.items():
        path = Path(folder) / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text)


@answers(PROCESS, "exits", count=1)
def exits(draw, count):
    from src.price_history.process import exit_said

    for code in (None, *range(-31, 4), 15, 127, 128, 137, 143, 255):
        yield {"code": code, "said": exit_said(code)}


@answers(PROCESS, "memory", count=60)
def memory(draw, count):
    from src.price_history.process import process_memory_mb

    for _ in range(count):
        held, most = draw.randrange(0, 3_000_000), draw.randrange(0, 3_000_000)
        status = "Name:\tnode\nVmPeak:\t 900000 kB\nVmSize:\t 800000 kB\n" + draw.choice((
            f"VmHWM:\t{most:>8} kB\nVmRSS:\t{held:>8} kB\nRssAnon:\t 1 kB\n", f"VmHWM:\t{most:>8} kB\nVmRSS:\t{held:>8} kB\n",
            f"VmHWM:\t{most:>8} kB\nVmRSS:\t{held:>8} kB", "", "VmHWM:\t many kB\nVmRSS:\t 12 kB\n", "VmHWM:\nVmRSS:\t 12 kB\n"))
        files = {} if draw.random() < 0.1 else {"42/status": status}
        with tempfile.TemporaryDirectory() as folder:
            written(folder, files)
            found = process_memory_mb(42, folder)
        yield {"files": files, "want": None if found[0] is None else list(found)}


@answers(PROCESS, "container", count=120)
def container(draw, count):
    from src.price_history.process import cgroup_memory, oom_kills

    for _ in range(count):
        size = draw.choice((10 ** 6, 10 ** 9, 3 * 2 ** 30))
        files = {
            "memory.max": draw.choice(("max\n", f"{size}\n", f"{size}\n", f"{size}")),
            "memory.current": draw.choice((f"{draw.randrange(size)}\n", f"{draw.randrange(size)}\n", "\n")),
            "memory.stat": draw.choice((f"anon 12\nfile 40\ninactive_anon 7\ninactive_file {draw.randrange(size)}\nactive_file 3\n", "anon 12\n",
                                        "inactive_file many\n")),
            "memory.events": draw.choice((f"low 0\nhigh 0\nmax 4\noom 1\noom_kill {draw.randrange(5)}\noom_group_kill 0\n", "low 0\n",
                                          "oom_kill none\n")),
        }
        for name in list(files):
            if draw.random() < 0.08:
                del files[name]
        with tempfile.TemporaryDirectory() as folder:
            written(folder, files)
            used, killed = cgroup_memory(folder), oom_kills(folder)
        yield {"files": files, "memory": None if used is None else list(used), "kills": killed}
