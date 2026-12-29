"""The development console (admin_ui/dev/console.py) as a developer starts it: a whole WATA is behind its pages."""

import os
import re
import signal
import subprocess
import sys
import time

import httpx

from conformance.admin.everywhere import PAGES
from conformance.conftest import needed
from conformance.harness import ROOT, free_port

FLAGS = ("FAKE_AI", "FAKE_LUXALGO", "FAKE_MCP", "FAKE_EVENING")
# No run was chosen there to judge the live trades by; and a question that says no bars.
REFUSED = {"/api/edge-watch/live": 404, "/api/ta/history?epic=US100": 422}


def until(seconds: float, holds) -> None:
    limit = time.monotonic() + seconds
    while not holds():
        assert time.monotonic() < limit, "it never came"
        time.sleep(0.3)


def test_the_development_console_shows_a_whole_wata(tmp_path):
    said, port = tmp_path / "said", free_port()
    environment = {**os.environ, **dict.fromkeys(FLAGS, "1"), "PYTHONPATH": ROOT, "FAKE_PORT": str(port), "FAKE_KEPT": str(tmp_path / "kept"),
                   "WATA_TEST_POSTGRES_DSN": needed("WATA_TEST_POSTGRES_DSN")}
    with open(said, "wb") as written:
        console = subprocess.Popen([sys.executable, "admin_ui/dev/console.py"], cwd=ROOT, env=environment, stdout=written, stderr=subprocess.STDOUT)
    address = f"http://127.0.0.1:{port}"
    try:
        until(150, lambda: "over a made-up WATA on" in said.read_text() or console.poll() is not None)
        assert console.poll() is None, said.read_text()
        with httpx.Client(base_url=address, headers={"Origin": address}, timeout=30) as browser:
            browser.post("/api/session", json={"password": re.search(r"password: ([\w-]+)", said.read_text())[1]}).raise_for_status()
            assert {page: status for page in PAGES if (status := browser.get(page).status_code) != 200} == REFUSED
            services = browser.get("/api/system/health").json()["services"]
            assert not [service for service in services if service["status"] == "down"]

            def held() -> list[str]:
                return [position["position_id"] for position in browser.get("/api/overview").json()["open_positions"]]

            position = held()[0]  # at some hours, one of the day's trades is held besides
            browser.post("/api/actions/close-position", json={"position_id": position}).raise_for_status()
            until(20, lambda: position not in held())

            asked = browser.post("/api/agent/conversations", json={"prompt": "What is worth trying next?"}).json()["id"]
            until(40, lambda: browser.get(f"/api/agent/conversations/{asked}").json()["status"] == "idle")
            assert "What is worth trying" in browser.get(f"/api/agent/conversations/{asked}").json()["requests"][0]["answer"]["text"]
    finally:
        console.send_signal(signal.SIGTERM)
        console.wait(30)
    assert console.returncode == 0, said.read_text()
