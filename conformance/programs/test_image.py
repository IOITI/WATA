"""
What an image holds, said by itself: ``watactl manifest`` beside src/release/manifest.py, on one made-up release. A release
of before 1.2.0 reads the first where it asked the second: going back to one, it finds in it what the containers run.
"""

import json
import os
import subprocess
import sys

from conformance.harness import ROOT
from src.release.manifest import CHILDREN, CONTAINERS, digest, program_of

# What the Python read beside its service's program and the Go does not: how it was started. Its calendars are the Python's
# alone, and no module of this release reads them.
STARTS = "src/start_python_script.sh"
FILES = {
    "VERSION": "1.2.0\n", STARTS: "#!/bin/bash\n",
    "src/__init__.py": "", "src/admin/app.py": "", "src/research/__init__.py": "", "src/research/study.py": "", "src/ta_engine/runner.py": "",
    "src/admin/__init__.py": "import src.admin.app, src.research.study, src.ta_engine.runner\n",
    "src/ta_engine/__init__.py": "import src.ta_engine.runner\n",
    "src/admin/static/index.html": "<html>é</html>", "src/admin/static/assets/app.js": "app", "src/admin/static/.hidden": "nobody's",
    "src/ta_engine/runner/runner.mjs": "run", "src/ta_engine/checker/check.mjs": "check",
}


def test_the_go_says_of_an_image_what_the_python_said_of_its_go(tmp_path):
    programs = [program_of(role) for role in CONTAINERS.values()] + [name for names in CHILDREN.values() for name in names]
    built = {
        "go": "go1.27.5", "backtests": "c4722d13d251cc35",
        "programs": {name: {"files": sorted([f"cmd/{name}/main.go", "internal/program/program.go"]),
                            "modules": {"golang.org/x/sys": "v0.38.0", f"example.org/{name}": "v1.0.0"}} for name in programs},
        "files": {"internal/program/program.go": "0123456789abcdef", **{f"cmd/{name}/main.go": digest(name.encode()) for name in programs}},
    }
    for name, text in {**FILES, "bin/manifest.json": json.dumps(built)}.items():
        path = tmp_path / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text, encoding="utf-8")

    def said(*command) -> dict:
        return json.loads(subprocess.run(command, cwd=ROOT, capture_output=True, text=True, check=True, timeout=300).stdout)

    theirs = said(sys.executable, os.path.join("src", "release", "manifest.py"), "--root", str(tmp_path))
    ours = said("go", "run", "-tags", "conformance", "./cmd/watactl", "manifest", "--root", str(tmp_path))
    assert (ours["manifest"], ours["version"]) == (theirs["manifest"], theirs["version"])
    assert ours["platform"].items() <= theirs["platform"].items()
    assert set(ours["containers"]) == set(CONTAINERS)
    for name, entry in ours["containers"].items():
        before = theirs["containers"][name]
        files = [path for path in before["go"]["files"] if path != STARTS]
        assert entry["role"] == before["role"] and entry["go"]["files"] == files, name
        assert {path: ours["files"][path] for path in files} == {path: theirs["files"][path] for path in files}
        assert entry["go"]["code"] == digest(*(f"{path}={theirs['files'][path]}".encode() for path in files))
        assert all(entry["go"][key] == before["go"][key] for key in ("distributions", "libraries")), name
