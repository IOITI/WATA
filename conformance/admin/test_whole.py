"""The last of the console's tests, which counts what the others asked."""

import glob
import json
import os
import re

import pytest

from conformance.admin.bench import ASKED
from conformance.harness import ROOT

HERE = os.path.dirname(os.path.abspath(__file__))
# Answered by nothing here, each with why.
LEFT: dict[str, str] = {}


def routes() -> dict[str, re.Pattern]:
    """
    Each route of the console, and the paths it answers, in the order they are tried: those that internal/admin/doors_test.go
    asks, its answers' and the newer ones that it lists itself.
    """
    console = os.path.join(ROOT, "internal", "admin")
    with open(os.path.join(console, "testdata", "python", "doors.jsonl"), encoding="utf-8") as doors, open(os.path.join(console, "doors_test.go"), encoding="utf-8") as test:
        listed = [json.loads(line)["route"] for line in doors] + re.findall(r'^\t"([A-Z]+ /api/[^"]+)": +\{', test.read(), re.MULTILINE)
    return {route: re.compile(re.sub(r"\{[^}]+\}", "[^/]+", route)) for route in listed}


def test_every_route_was_asked_and_answered(request):
    ran = {os.path.basename(str(item.path)) for item in request.session.items}
    if missing := {os.path.basename(path) for path in glob.glob(os.path.join(HERE, "test_*.py"))} - ran:
        pytest.skip(f"only with every other: {len(missing)} are left out")
    answered, known = set(), routes()
    for method, path, status in ASKED:
        if status < 400:
            answered.add(next((route for route, paths in known.items() if paths.fullmatch(f"{method} {path}")), None))
    never = [route for route in known if route not in answered and route not in LEFT]
    assert not never, "asked by no test, or only refused:\n" + "\n".join(never)
    assert not set(LEFT) & answered, "answered now"
