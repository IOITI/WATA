"""
One conversation of the AI agent played by both languages on the made-up Claude API, over HTTP: the Python's loop here,
Go's in a test built with the tag ``conformance``; what each asked of the API and left in its files is the same.
"""

import asyncio
import hashlib
import json
import logging
import os
import random
import subprocess
import tempfile
import warnings

from conformance.fakes.anthropic import Anthropic
from conformance.harness import ROOT
from conformance.here import held_here, stay_here
from conformance.reference import agent_core, plain

# Seeds whose conversations hold tool calls, a refusal, a stop, a cut and a failure between them.
CONVERSATIONS = 6


def asked(api: Anthropic) -> list[str]:
    said = (f"{request.headers.get('anthropic-beta')} {request.body.decode()}" for request in api.messages())
    return [hashlib.sha256(one.encode()).hexdigest()[:24] for one in said]


def test_a_conversation_is_played_alike_over_http(monkeypatch, tmp_path):
    from src.admin.agent import loop

    refused = stay_here()  # the Python's SDK knows where the real API is: nothing here may reach it
    logging.getLogger("src.admin.agent").setLevel(logging.CRITICAL + 1)
    warnings.filterwarnings("ignore", message="Pydantic serializer warnings")
    monkeypatch.setattr(loop, "time", loop.time)
    draw = random.Random("agent over http")
    played, asked_by_python, served = [], [], []
    for _ in range(CONVERSATIONS):
        script = agent_core.a_conversation(draw)
        with Anthropic() as api, tempfile.TemporaryDirectory() as root:
            monkeypatch.setenv("ANTHROPIC_BASE_URL", api.address)
            one = agent_core.normalized(asyncio.run(agent_core.play(script, root, over=api)))
            one["bodies"] = []
            played.append(json.dumps(plain({"script": json.dumps(script), **one}), ensure_ascii=True))
            asked_by_python.append(asked(api))
            served.append(api.served)

    folder = tmp_path / "internal" / "admin" / "agent" / "loop"
    folder.mkdir(parents=True)
    asked_by_go = []
    for index, line in enumerate(played):
        (folder / "conversations.jsonl").write_text(f"{line}\n", encoding="ascii")
        with Anthropic() as api:
            api.says(served[index])
            done = subprocess.run(
                held_here(["go", "test", "-buildvcs=false", "-tags", "conformance", "-count=1",
                           "-run", "OverHTTP", "./internal/admin/agent/loop"]),
                cwd=ROOT, env={**os.environ, **api.environment, "WATA_REFERENCE": str(tmp_path), "GOPROXY": "off"},
                capture_output=True, text=True, timeout=100)
            assert done.returncode == 0, f"conversation {index}: {done.stdout[-3000:]}{done.stderr[-2000:]}"
            asked_by_go.append(asked(api))
    assert all(asked_by_python) and sum(map(len, asked_by_python)) > CONVERSATIONS
    assert asked_by_go == asked_by_python
    assert not refused
