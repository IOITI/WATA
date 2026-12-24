"""
An image of WATA checked before any container runs on it: what CI checks of
the image it builds, on the server's own config.json. The install runs it in
the new image, without network, before it names the release the newest
(``watadeploy check-image <version>``):

    docker run --rm --network none -v /app/wata/etc/config.json:/app/etc/config.json:ro \
        --entrypoint python wata-base:<version> -m src.release.check

CI runs it on the image it builds, with tests/test_config.json. It never
prints a value of the configuration: a refusal is said by its kind, its
message cleaned as a log line is.

The Go programs beside the Python (bin/) are checked too. While no container
runs Go, what is wrong with them is said and refuses nothing: ``--go-used``,
with the containers that do, makes it refuse the image. The Pine runner run through
the Go refuses it once the TA engine runs Go, or the backtests are made in Go
(``--backtests-in-go``).
"""

import argparse
import json
import logging
import os
import platform
import re
import subprocess
import sys

from src.release.manifest import CONTAINERS, GO_MANIFEST, program_of

# Every service and tool loaded as it starts; the scheduler is left out: it runs its loop at import.
IMPORTS = (
    "src.web_server", "src.trader", "src.position_monitor", "src.watchlist_manager", "src.price_recorder",
    "src.capital_feed", "src.admin", "src.admin.app", "src.admin.agent", "src.mq_telegram", "src.saxo_authen",
    "src.price_history.dukascopy", "src.backtest.run", "src.ta_engine", "src.ta_engine.engine",
    "src.ta_engine.replay", "src.vault.migrate", "src.admin.vault", "src.service_control.app", "src.release.host",
    # The pictures of the admin's Pine studies: Pillow, which only the study's child loads.
    "src.research.chart_picture",
    "schedule", "duckdb", "uvloop", "httptools", "anthropic",
)
_REQUIREMENT = re.compile(r"^([A-Za-z0-9][A-Za-z0-9_.\-]*)(\[[^\]]+\])?==([^\s;#]+)$")


def _normalised(name: str) -> str:
    return re.sub(r"[-_.]+", "-", name).lower()


def pins(lines) -> dict:
    """{name: version} of a requirements file or of ``pip freeze``, as tests/requirements_lock.py reads them."""
    found = {}
    for line in lines:
        line = line.strip()
        if not line or line.startswith("#"):
            continue
        match = _REQUIREMENT.match(line)
        if match is None:
            raise ValueError(f"Not a package at one exact version: {line!r}")
        found[_normalised(match.group(1))] = match.group(3)
    return found


def differences(wanted: dict, installed: dict) -> list[str]:
    """What sets an environment apart from the file it was installed from (tests/requirements_lock.py's words)."""
    found = [f"{name}=={installed[name]} is installed and not listed" for name in sorted(set(installed) - set(wanted))]
    found += [f"{name}=={wanted[name]} is listed and not installed" for name in sorted(set(wanted) - set(installed))]
    found += [f"{name} is listed at {wanted[name]} and installed at {installed[name]}"
              for name in sorted(set(wanted) & set(installed)) if wanted[name] != installed[name]]
    return found


def _run(command: list[str], timeout: float = 300) -> subprocess.CompletedProcess:
    return subprocess.run(command, capture_output=True, text=True, timeout=timeout, check=False)


def _cleaned(text: str) -> str:
    """The last line of what a check said, cleaned as a log line is."""
    lines = [line for line in (text or "").splitlines() if line.strip()]
    last = lines[-1] if lines else ""
    try:
        from src.logging_helper.redaction import redact

        last = redact(last)
    except Exception:
        pass
    return last[:300]


class Checks:
    def __init__(self, root: str = "/app", config_path: str | None = None, out=print, go_used: list[str] | None = None,
                 backtests_in_go: bool = False):
        self.root = root
        self.config_path = config_path or os.environ.get("WATA_CONFIG_PATH", "/app/etc/config.json")
        self.failed: list[str] = []
        self._out = out
        # The containers that run Go, None where none does.
        self._go_used = go_used
        # Whether the Go runs the Pine runner here: for the TA engine, or for the admin's backtests.
        self._go_runner = backtests_in_go or "ta_engine1" in (go_used or ())
        # What ConfigurationManager said of config.json: "" when it took it, its words when it refused it.
        self._refusal: str | None = None

    def said(self, ok: bool, what: str, detail: str = "") -> None:
        self._out(("ok      " if ok else "FAILED  ") + what + (f": {detail}" if detail else ""))
        if not ok:
            self.failed.append(what)

    def said_of_go(self, ok: bool, what: str, detail: str = "") -> None:
        """What is wrong with the Go refuses the image where a container runs it, and is only said elsewhere."""
        if ok or self._go_used is not None:
            self.said(ok, what, detail)
        else:
            self._out(f"note    not so, and no container runs Go: {what}" + (f": {detail}" if detail else ""))

    def versions(self) -> None:
        node = _run(["node", "--version"])
        try:
            with open(os.path.join(self.root, "VERSION"), encoding="utf-8") as version_file:
                version = version_file.read().strip()
        except OSError:
            version = "unknown"
        self.said(node.returncode == 0, f"WATA {version}, Python {platform.python_version()}, Node "
                  f"{node.stdout.strip() if node.returncode == 0 else '(none)'}")

    def libraries(self) -> None:
        checked = _run([sys.executable, "-m", "pip", "check"])
        self.said(checked.returncode == 0, "pip check", _cleaned(checked.stdout + checked.stderr)
                  if checked.returncode else "")
        frozen = _run([sys.executable, "-m", "pip", "freeze"])
        try:
            with open(os.path.join(self.root, "requirements.txt"), encoding="utf-8") as wanted_file:
                found = differences(pins(wanted_file), pins(frozen.stdout.splitlines()))
        except (OSError, ValueError) as e:
            found = [str(e)]
        self.said(not found, "the libraries are requirements.txt's and no other", "; ".join(found[:5]))

    def compiles(self) -> None:
        done = _run([sys.executable, "-W", "error::SyntaxWarning", "-m", "compileall", "-q",
                     os.path.join(self.root, "src")])
        self.said(done.returncode == 0, "every file compiles", _cleaned(done.stdout + done.stderr))

    def imports(self) -> None:
        program = "import importlib, sys\nfor name in sys.argv[1:]:\n    importlib.import_module(name)\n"
        done = _run([sys.executable, "-c", program, *IMPORTS])
        self.said(done.returncode == 0, f"every service loads ({len(IMPORTS)} modules)",
                  _cleaned(done.stderr) if done.returncode else "")

    def configuration(self) -> None:
        """The services' own validators, on the configuration as it is: the core one, and each section present."""
        logging.disable(logging.CRITICAL)
        try:
            from src.configuration import ConfigurationManager

            manager = ConfigurationManager(self.config_path)
        except Exception as e:
            self._refusal = _cleaned(str(e).replace("\n", " "))
            self.said(False, "config.json is accepted by ConfigurationManager", f"{type(e).__name__}: {_cleaned(str(e))}")
            return
        self._refusal = ""
        self.said(True, "config.json is accepted by ConfigurationManager")
        sections = (
            ("src.admin.context", "AdminSettings", "admin"),
            ("src.price_recorder.settings", "RecorderSettings", "trade.config.price_recorder"),
            ("src.capital_feed.settings", "CapitalSettings", "trade.config.capital_feed"),
            ("src.ta_engine.settings", "TaEngineSettings", "trade.config.ta_engine"),
        )
        for module, name, section in sections:
            if manager.get_config_value(section) is None:
                continue
            try:
                getattr(__import__(module, fromlist=[name]), name).from_config(manager)
            except Exception as e:
                self.said(False, f"{section} is accepted by {name}", f"{type(e).__name__}: {_cleaned(str(e))}")
            else:
                self.said(True, f"{section} is accepted by {name}")

    def runner(self) -> None:
        if not os.path.isfile(os.path.join(self.root, "src", "ta_engine", "runner", "runner.mjs")):
            self.said(False, "the Pine runner is in the image", "src/ta_engine/runner/runner.mjs is missing")
            return
        done = _run([sys.executable, "-m", "src.ta_engine.runner"], timeout=120)
        self.said(done.returncode == 0, "the Pine runner runs, confined", _cleaned(done.stdout + done.stderr))
        self.go_runner()

    def go_runner(self) -> None:
        """The same run made through the Go (cmd/watactl), which starts the runner its own way."""
        what = "the Pine runner runs through the Go, confined"
        try:
            done = _run([os.path.join(self.root, "bin", "watactl"), "ta-runner"], timeout=120)
            ok, detail = done.returncode == 0, _cleaned(done.stdout + done.stderr)
        except (OSError, subprocess.SubprocessError) as e:
            ok, detail = False, f"{type(e).__name__}: {_cleaned(str(e))}"
        if ok or self._go_runner:
            self.said(ok, what, detail)
        else:
            self._out(f"note    not so, and nothing here runs it in Go: {what}: {detail}")

    def go(self) -> None:
        """The Go programs are in the image, those of the containers that run Go among them, and take config.json as Python does."""
        try:
            with open(os.path.join(self.root, GO_MANIFEST), encoding="utf-8") as manifest:
                built = json.load(manifest)
            programs = built["programs"]
        except (OSError, ValueError, KeyError) as e:
            self.said_of_go(False, "the Go programs are in the image", f"{GO_MANIFEST}: {type(e).__name__}")
            return
        needed = {*programs, *(program_of(CONTAINERS[container]) for container in self._go_used or ())}
        missing = sorted(name for name in needed if not os.access(os.path.join(self.root, "bin", name), os.X_OK))
        self.said_of_go(not missing, f"the Go programs are in the image ({len(programs)}, built by {built.get('go')})",
                        f"missing: {', '.join(missing)}" if missing else "")
        if "watactl" in missing or self._refusal is None:
            return
        done = _run([os.path.join(self.root, "bin", "watactl"), "check-config", self.config_path])
        answer = done.stdout.strip()
        wanted = f"REFUSED {self._refusal}" if self._refusal else "ACCEPTED"
        self.said_of_go(answer == wanted, "the Go takes config.json as Python does",
                        "" if answer == wanted else f"it said {_cleaned(answer or done.stderr) or 'nothing'!r}")

    def digests(self) -> None:
        try:
            from src.backtest.figures import code_digest

            self.said(True, f"backtests' code digest {code_digest(self.root)}")
        except Exception as e:
            self.said(False, "backtests' code digest", f"{type(e).__name__}: {_cleaned(str(e))}")

    def all(self) -> int:
        for check in (self.versions, self.libraries, self.compiles, self.imports, self.configuration, self.go, self.runner,
                      self.digests):
            try:
                check()
            except Exception as e:
                self.said(False, check.__name__, f"{type(e).__name__}: {_cleaned(str(e))}")
        self._out(f"{len(self.failed)} check(s) failed" if self.failed else "Every check passed")
        return 1 if self.failed else 0


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description="An image of WATA checked before any container runs on it.")
    parser.add_argument("--go-used", nargs="*", choices=sorted(CONTAINERS), metavar="CONTAINER",
                        help="the containers that run Go: what is wrong with the Go refuses the image")
    parser.add_argument("--backtests-in-go", action="store_true", help="the admin makes its backtests in Go")
    arguments = parser.parse_args()
    sys.exit(Checks(go_used=arguments.go_used, backtests_in_go=arguments.backtests_in_go).all())
