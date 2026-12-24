"""
``watadeploy`` looked at from outside: the same commands on two copies of a made-up server (``conformance/deployed.py``), one
in Python, one in Go. ``Servers.run`` holds the two to the same words, codes, calls to Docker and files after each command;
what a test asserts besides is what WATA's operator counts on.
"""

import fcntl
import json
import os
import random
import re
import subprocess

import pytest

from conformance import deployed
from conformance.deployed import (BACKUPS, BASE, CHILD, CLOSED, CRASHED, HOLIDAY, IN_GO, NEW, NEXT, OLD, OLDER, OPEN, REQUESTS, RULES, SERVICES,
                                  WITH_THE_RULES, Made, Servers, Watadeploy, config, image_id, pin)
from conformance.harness import ROOT

SEED = int(os.environ.get("WATA_BENCH_SEED") or 26)
DRAWS = int(os.environ.get("WATA_BENCH_DRAWS") or 1)  # how many times as many draws as CI makes

ON_NEW, ON_OLD = f"wata-base:{NEW}", f"wata-base:{OLD}"
BACKTESTS = pin("backtests", "RUNTIME")  # the console's, which it makes in a language of their own
RULE_FILE, CONVERSATIONS = f"{BASE}/var/lib/admin/ta/rules.json", f"{BASE}/var/lib/admin/agent/conversations"


@pytest.fixture(scope="module")
def programs(tmp_path_factory):
    """The command in both languages, and the stand-in for Docker."""
    folder = tmp_path_factory.mktemp("programs")
    subprocess.run(["go", "build", "-buildvcs=false", "-tags", "conformance", "-o", f"{folder}/", "./cmd/watadeploy", "./conformance/drivers/docker"],
                   cwd=ROOT, check=True)
    both = Watadeploy(str(folder / "watadeploy"))
    yield both, str(folder / "docker")
    both.close()


@pytest.fixture
def servers(tmp_path, programs):
    """The made-up server laid down for both languages, once the test has changed it as it likes."""
    made = []

    def lay(server: Made | None = None) -> Servers:
        folder = tmp_path / str(len(made))
        folder.mkdir()
        made.append(Servers(folder, *programs, server or Made()))
        return made[-1]

    yield lay
    for both in made:
        both.close()


def changing(*paths: str) -> Made:
    """The usual server, where the newest release changes these files."""
    made = Made()
    made.changes(*paths)
    return made


def moved(both: Servers) -> dict[str, str]:
    return {step["container"]: step["state"] for step in both.history[-1]["steps"]}


# What goes, and what waits.

def test_a_change_of_the_console_goes_alone_whatever_the_market(servers):
    both = servers(changing("src/admin/__init__.py"))
    both.docker(positions="1")
    done = both.run("apply", at=OPEN)
    assert done.code == 0 and done.made_again == ["admin1"] and both.step("admin1")["state"] == "ready"
    assert both.pins[pin("admin1")] == ON_NEW and both.pins[pin("trader1")] == ON_OLD
    assert both.planned("admin1")["kind"] == "unchanged"
    dumped = [call["words"][-3:] for call in done.calls].index(["sh", "/pg_backup.sh", "now"])
    assert dumped < next(at for at, call in enumerate(done.calls) if "--force-recreate" in call["words"])
    assert both.run("apply").made_again == []


def test_what_shares_the_rules_waits_for_the_close_then_goes_in_order(servers):
    both = servers(changing(RULES))
    assert both.run("apply", at=OPEN).made_again == []
    assert both.planned("trader1")["when"] == "pending" and "the market is open" in both.planned("trader1")["held"]
    assert both.planned("admin1")["held_with"] and both.history == []
    assert both.run("plan", "--services", "admin1").code == 0
    done = both.run("apply", "--no-dump", at=CLOSED)
    assert done.made_again == ["price_recorder1", "ta_engine1", "position_monitor1", "trader1", "admin1"]
    assert set(moved(both).values()) == {"ready"} and not any("/pg_backup.sh" in call["words"] for call in done.calls)


@pytest.mark.parametrize("facts, at, goes", [
    ({}, HOLIDAY, True), ({}, HOLIDAY - 2 * 86400, False), ({"positions": "1"}, HOLIDAY, False), ({"positions": "1"}, CLOSED, False),
    ({}, CLOSED, True), ({"positions": "?"}, CLOSED, False), ({"positions": ""}, CLOSED, False),
])
def test_the_traders_change_goes_only_with_no_position_and_no_trading(servers, facts, at, goes):
    both = servers(changing("src/trader/__init__.py"))
    both.docker(**facts)
    assert (both.run("apply", at=at).made_again == ["trader1"]) is goes


def test_a_database_that_does_not_answer_holds_the_trading_path_and_no_other(servers):
    both = servers(changing(RULES, "src/telegram/__init__.py"))
    both.comes("psql", times=1000, answer=(2, "", "psql: error: the database system is starting up\n"))
    assert both.run("apply", at=CLOSED).made_again == ["telegram1"]
    assert "the open positions cannot be read" in both.planned("trader1")["held"]
    assert both.run("apply", "--force", "--services", "trader1").made_again == ["trader1"]
    assert both.history[-1]["force"] is True and both.step("trader1")["state"] == "not_ready"  # its heartbeat is not read either


def beat(at: float, **figures) -> str:
    return json.dumps({"beat_at": f"{deployed.datetime.fromtimestamp(at, deployed.timezone.utc).isoformat()}", "figures": figures})


@pytest.mark.parametrize("said", [
    beat(CLOSED - 5, positions_listed=2, close_intents=[]), beat(CLOSED - 5, positions_listed=0, close_intents=[{"position_id": 7}, {"position_id": "8"}]),
    beat(CLOSED - 89, close_intents=[{}]), beat(CLOSED - 91, positions_listed=2), beat(CLOSED + 60, positions_listed=1), beat(CLOSED - 5, positions_listed="3"),
    beat(CLOSED - 5, positions_listed=0.5), beat(CLOSED - 5, positions_listed=None, close_intents=None), json.dumps({"beat_at": None, "figures": {"positions_listed": 1}}),
    json.dumps({"beat_at": "2026-01-16T21:59:58.123456+00:00", "figures": None}), json.dumps({"beat_at": "2026-01-16 22:59:58.5+01:00", "figures": {"positions_listed": 4}}),
    "null", "not an answer", "[]", '{"beat_at": 5}',
])
def test_what_the_monitor_says_of_its_positions_is_believed_while_it_beats(servers, said):
    both = servers(changing("src/position_monitor/__init__.py"))
    both.docker(beat=said)
    both.run("plan", at=CLOSED)


def test_the_console_waits_for_its_children_in_both_languages_and_for_the_agent(servers):
    both = servers(changing("src/admin/__init__.py"))
    python, console = "python3 -W ignore", ["python -u /app/src/admin/__init__.py"]
    for child in (f"{python} -m src.backtest.run --run r", f"{python} -m src.backtest.turbo_model calibrate", f"{python} -m src.research.study",
                  "/app/bin/wata-backtest -run r", "/app/bin/wata-study", "nice -n 19 /app/bin/wata-backtest", "/app/bin/wata-turbo-model calibrate"):
        both.docker(top={"admin1": [*console, child, child], BACKUPS: []})
        assert both.run("apply", at=CLOSED).made_again == []
    both.docker(top={BACKUPS: []})
    both.run("plan")
    assert both.planned("admin1")["held"] == "its backtests and studies cannot be read"
    both.docker(top={"admin1": console, BACKUPS: []})
    for number, status in enumerate(("queued", "running", "waiting", "idle", None, 5)):
        both.write(f"{CONVERSATIONS}/c{number}/meta.json", json.dumps({"status": status}))
    both.write(f"{CONVERSATIONS}/odd/meta.json", "[]")
    both.write(f"{CONVERSATIONS}/odder/meta.json", "\ufeff{}")
    both.write(f"{CONVERSATIONS}/a-file", "{}")
    both.run("plan")
    assert "the AI agent is working on 3 requests" in both.planned("admin1")["held"]


def test_the_console_does_not_wait_for_what_it_only_compares(servers):
    both, beside = servers(changing("src/admin/__init__.py")), "/app/var/lib/backtests/_go"
    compared = ["python -u /app/src/admin/__init__.py", f"python3 -W ignore -m src.backtest.run --run {beside}/work/python", f"/app/bin/wata-backtest --run {beside}/work/go",
                f"/app/bin/wata-study view --request {beside}/waiting/study-1-1/request.json", "python3 -m src.research.study check --request /app/var/lib/backtests/_go"]
    both.docker(top={"admin1": [*compared, "/app/bin/wata-backtest --run /app/var/lib/backtests/runs/x/backtests/_go"], BACKUPS: []})
    assert both.run("apply", at=CLOSED).made_again == [] and "2 " not in both.planned("admin1")["held"]
    both.docker(top={"admin1": compared[:-1], BACKUPS: []})
    assert both.run("apply").made_again == ["admin1"]


def test_the_backups_wait_for_a_dump_being_written(servers):
    made = Made()
    made.files[f"{BASE}/{NEW}/deploy/pg_backup.sh"] = "echo another dump\n"
    both = servers(made)
    for line in ("pg_dump -Fc wata", "gzip", "pg_restore --list x"):
        both.docker(top={"admin1": [], BACKUPS: ["sh /pg_backup.sh", line]})
        assert (both.run("apply", at=OPEN).made_again == [BACKUPS]) is (line == "gzip")
    assert both.pins[pin(BACKUPS)] == f"wata-backup:{NEW}"
    both.docker(top={"admin1": [], BACKUPS: ["sh /pg_backup.sh"]})
    assert both.run("rollback").made_again == [BACKUPS]
    both.docker(top={"admin1": []})
    both.run("plan")


def test_live_rules_and_the_schedulers_hours_hold_what_they_need(servers):
    made = changing("src/ta_engine/__init__.py", "src/scheduler/__init__.py", "src/capital_feed/__init__.py", "src/price_recorder/__init__.py")
    made.files[RULE_FILE] = json.dumps({"rules": [{"mode": "live"}, {"mode": "shadow"}, {}, None, {"mode": "live"}]})
    both = servers(made)
    for at in (OPEN, OPEN + 13 * 3600, CLOSED, CLOSED + 5 * 3600, CLOSED + 86400):
        both.run("plan", at=at)
    for rules in ('{"rules": {"mode": "live"}}', "[]", '{"rules": null}', "{", '{"rules": "live"}'):
        both.write(RULE_FILE, rules)
        both.run("plan")


UNREAD = "the signal rules cannot be read, with the market open: one may be live"


@pytest.mark.parametrize("rules", ['{"rules": {"mode": "live"}}', "[]", '{"rules": null}', "{", "", '{"rules": [{"mode": "shadow"}, null]}', None])
def test_rules_that_cannot_be_read_hold_the_go_alone(servers, rules):
    """Python takes them for rules of which none is live, and restarts their engine with the market open."""
    made = changing("src/ta_engine/__init__.py")
    if rules is None:
        made.pipes = [RULE_FILE]
    else:
        made.files[RULE_FILE] = rules
    theirs, ours = servers(made).apart("plan", at=OPEN)
    of_the_engine = [next(line for line in done.out.splitlines() if "ta_engine1:" in line) for done in (theirs, ours)]
    assert of_the_engine[0].endswith("→ now") and of_the_engine[1].endswith(f"→ pending ({UNREAD})"), of_the_engine
    theirs, ours = servers(made).apart("plan", at=CLOSED)
    assert (theirs.out, theirs.code) == (ours.out, ours.code)


# The configuration, and files that containers write.

@pytest.mark.parametrize("said", [
    None, "{", "[]", "", "{}", '{"trade": null, "admin": null}', '{"trade": {"rules": []}}', b"\xff{}", '{"admin": {"persistant": {"ta_path": "/app/elsewhere", "agent_path": "/a"}}}',
    '{"trade": {"rules": [{"rule_type": "market_hours"}]}}', '{"trade": {"rules": [{"rule_type": "market_hours", "rule_config": {}}], "config": {"general": {"timezone": "Nowhere/Here"}}}}',
    '{"trade": []}', "[" * 200000,
])
def test_a_configuration_that_cannot_be_read_opens_nothing(servers, said):
    made = changing(RULES, "src/watchlist_manager/__init__.py")
    made.config = said
    both = servers(made)
    both.run("plan", at=CLOSED)
    assert "trader1" not in both.run("apply").made_again


@pytest.mark.parametrize("said, held", [
    ('{"admin": 5}', "the market is open by WATA's hours"),
    ('{"trade": {"config": {"general": "x"}, "rules": [{"rule_type": "market_hours", "rule_config": {"trading_start_hour": 8, "trading_end_hour": 22}}]}}',
     "the market is taken for open, WATA's hours being unreadable in the configuration"),
])
def test_an_odd_configuration_holds_back_and_does_not_end_the_go(servers, said, held):
    """Python ends with a traceback on them, whatever was to be deployed."""
    made = changing(RULES, "src/watchlist_manager/__init__.py")
    made.config = said
    theirs, ours = servers(made).apart("plan", at=CLOSED)
    assert theirs.wrong == CRASHED and ours.code == 0 and ours.wrong == "", ours.wrong
    of_the_trader = next(line for line in ours.out.splitlines() if "trader1:" in line)
    assert "→ pending" in of_the_trader and held in of_the_trader, ours.out


def test_a_pipe_left_where_it_reads_never_holds_it(servers):
    made = changing("src/scheduler/__init__.py", "src/admin/__init__.py", "src/ta_engine/__init__.py")
    made.pipes = [RULE_FILE, f"{CONVERSATIONS}/c/meta.json", f"{BASE}/var/log/wata-scheduler/wata-scheduler.log"]
    both = servers(made)
    assert both.run("apply", at=CLOSED).code == 3
    assert both.step("scheduler1")["state"] == "not_ready"
    # Without a configuration the market is taken for open: the rules that cannot be read would hold the Go's engine alone.
    pipes, made = made.pipes, changing("src/scheduler/__init__.py", "src/admin/__init__.py")
    made.config, made.pipes = None, [*pipes, f"{BASE}/etc/config.json"]
    both = servers(made)
    both.run("plan")
    both.run("check-config")


def test_links_and_folders_where_it_reads(servers):
    made = changing("src/scheduler/__init__.py", "src/admin/__init__.py")
    made.config = None
    made.files[f"{BASE}/etc/kept.json"], made.files[f"{BASE}/kept/rules.json"] = json.dumps(config()), '{"rules": [{"mode": "live"}]}'
    made.links = {f"{BASE}/etc/config.json": "kept.json", RULE_FILE: "<server>/app/wata/kept/rules.json", f"{CONVERSATIONS}/c/meta.json": "/dev/zero"}
    made.folders = [f"{BASE}/var/log/wata-scheduler/wata-scheduler.log"]
    both = servers(made)
    both.run("plan", at=CLOSED)
    both.run("apply", "--services", "admin1")


# What goes wrong with a container.

def test_a_container_that_does_not_stay_up_goes_back_and_the_rest_waits(servers):
    both = servers(changing("src/telegram/__init__.py", "src/web_server/__init__.py", "src/admin/__init__.py"))
    both.docker(crash=[image_id(NEW)])
    done = both.run("apply", at=CLOSED)
    assert done.code == 3 and done.made_again == ["web_server1", "web_server1"]
    assert moved(both) == {"web_server1": "rolled_back", "telegram1": "skipped", "admin1": "skipped"}
    assert both.pins[pin("web_server1")] == ON_OLD and "exit code 1" in both.step("web_server1")["detail"]
    both.docker(crash=[image_id(NEW), image_id(OLD)])
    assert both.run("apply").code == 3
    assert "either" in both.step("web_server1")["detail"]


@pytest.mark.parametrize("role", SERVICES.values())
def test_a_container_is_followed_until_it_is_seen_at_work(servers, role):
    name = f"{role}1"
    both = servers(changing(f"src/{role}/__init__.py", "src/service_control/__init__.py"))
    done = both.run("apply", "--services", name, at=CLOSED)
    assert done.code == 0 and both.step(name)["state"] == "ready"
    both.run("rollback")
    both.docker(mute=[name], queues="name\tconsumers\nodd\ntrading-ops\t0\ntelegram_channel\tx\n")
    done = both.run("apply", "--services", f"{name}, ,service_control1", at=CLOSED)
    assert done.code == 3 and both.pins[pin(name)] == ON_NEW
    assert both.step(name)["state"] == "not_ready" and "not seen at work within 180 s" in both.step(name)["detail"]
    both.docker(**{"mute": [], "without rows": [name]})
    both.comes("rabbitmqctl", times=500, answer=(1, "", "Error: unable to perform an operation on node\n"))
    both.run("rollback", "--force")


@pytest.mark.parametrize("changed", [{"price_recorder": {"enabled": False}}, {"price_recorder": None}, {"watchlist_manager": {"enabled": False}}, {"watchlist_manager": {"enabled": 0}}, None])
def test_what_the_configuration_switched_off_is_at_work_once_it_runs(servers, changed):
    made = changing("src/price_recorder/__init__.py", "src/watchlist_manager/__init__.py")
    made.config["trade"]["config"] = changed and made.config["trade"]["config"] | changed
    both = servers(made)
    both.docker(mute=["price_recorder1", "watchlist_manager1"])
    both.run("apply", at=CLOSED)


@pytest.mark.parametrize("state", [
    {"Restarting": True}, {"Status": "created", "Running": False}, {"StartedAt": ""}, {"StartedAt": "0001-01-01T00:00:00Z"}, {"StartedAt": "2026-01-16T09:00:01Z"},
    {"StartedAt": "never"}, {"Status": "exited", "Running": False, "ExitCode": 137}, {"Status": None, "Running": False},
])
def test_a_container_whose_state_is_odd(servers, state):
    both = servers(changing("src/admin/__init__.py"))
    both.comes("inspect admin1", skip=1, times=300, then=lambda docker: docker.container("admin1")["State"].update(state))
    both.run("apply", at=OPEN)


@pytest.mark.parametrize("match, answer, code", [
    ("up -d", (1, "", "a first line\nError response from daemon: no space left on device\n"), 3), ("up -d", (17, "", ""), 3), ("pg_backup.sh now", (1, "said on its output\n", ""), 1),
    ("inspect admin1", (1, "[]", "Error: No such object: admin1\n"), 0), ("image inspect wata-base:0.61.0", (1, "", ""), 1), ("ps -a", (1, "", "Cannot connect to the Docker daemon\n"), 1),
    ("config --services", (1, "", "yaml: line 3\n"), 1), ("config --format", (1, "", "yaml: line 3\n"), 0), ("config --format", (0, "not JSON", ""), 0), ("run --rm -i", (1, "", "Traceback\nImportError: x\n"), 1),
    ("run --rm -i", (0, "not JSON", ""), 1), ("ps -a", (0, "", ""), 0), ("inspect [0-9a-f]{64}", (0, "[]", ""), 0), ("inspect [0-9a-f]{64}", (0, "", ""), 0),
    ("inspect [0-9a-f]{64}", (0, "{", ""), 1), ("top admin1", (0, "PID COMMAND\n\n  1   \n 12 -m src.backtest.run\n", ""), 0), ("psql", (0, "\n", ""), 0),
])
def test_docker_answers_wrongly_once(servers, match, answer, code):
    both = servers(changing("src/admin/__init__.py"))
    both.comes(match, answer=answer)
    done = both.run("apply", at=CLOSED)
    assert done.code == code
    both.run("status")
    both.run("apply")


def test_a_command_that_answers_what_is_no_text(servers):
    both = servers(changing("src/admin/__init__.py"))
    both.comes("ps -a", answer=(0, b"\xff\xfe\n", ""))
    assert both.run("status").code == 1
    both.comes("ps -a", answer=(0, "", ""))
    both.run("status")


# The way back.

def test_a_rollback_puts_the_last_apply_back(servers):
    both = servers(changing("src/web_server/__init__.py", "src/telegram/__init__.py", "src/admin/__init__.py"))
    assert both.run("rollback").wrong == "watadeploy: No apply to undo\n"
    both.run("apply", at=CLOSED)
    assert both.run("rollback", "telegram1", "trader1", "nobody").wrong == "watadeploy: Not moved by the last apply: nobody, trader1\n"
    assert both.run("rollback", "telegram1").made_again == ["telegram1"]
    done = both.run("rollback")
    assert done.made_again == ["web_server1", "admin1"] and not any("now" in call["words"] for call in done.calls)
    assert both.run("rollback").wrong == "watadeploy: The last apply is undone already: each container is on its image of before\n"
    assert {both.pins[pin(name)] for name in SERVICES} == {ON_OLD}


def test_a_rollback_held_back_is_not_said_done(servers):
    both = servers(changing("src/trader/__init__.py", "src/telegram/__init__.py"))
    both.run("apply", at=CLOSED)
    both.docker(positions="1")
    assert both.run("rollback", "trader1").code == 1 and both.step("trader1")["state"] == "held"
    assert both.run("rollback").code == 0 and moved(both) == {"trader1": "held", "telegram1": "ready"}
    assert both.run("rollback", "--force", at=OPEN).made_again == ["trader1"]


def test_a_rollback_after_an_apply_that_moved_nothing_it_can_undo(servers):
    both = servers(changing("src/web_server/__init__.py"))
    both.docker(crash=[image_id(NEW)])
    both.run("apply", at=CLOSED)
    assert both.run("rollback").wrong == "watadeploy: The last apply moved no container: there is nothing to undo\n"
    both.write(f"{BASE}/release/history.jsonl", 'odd\n{"kind": "apply", "steps": null}\n{"kind": "runtime"}\n\n')
    both.run("rollback")
    both.run("status")


def test_a_rollback_undoes_the_last_release_whatever_was_switched_since(servers):
    both = servers(changing("src/telegram/__init__.py", "src/web_server/__init__.py"))
    both.run("apply", at=CLOSED)
    both.run("runtime", "telegram1", "go")
    done = both.run("rollback")
    assert done.made_again == ["web_server1", "telegram1"] and both.pins[pin("telegram1", "RUNTIME")] == "go"
    assert both.pins[pin("telegram1")] == ON_OLD


# The language a service runs in.

def test_a_service_is_run_in_go_then_in_python_again(servers):
    both = servers()
    assert both.run("runtime", "telegram1", "go", at=CLOSED).made_again == ["telegram1"]
    assert both.pins[pin("telegram1", "RUNTIME")] == "go" and both.pins[pin("telegram1")] == ON_NEW
    assert both.step("telegram1") | {"detail": "", "started_at": ""} == {
        "container": "telegram1", "role": "telegram", "before": ON_OLD, "after": ON_NEW, "state": "ready", "detail": "", "started_at": "",
        "runtime_before": "python", "runtime_after": "go"}
    both.run("status")
    both.run("runtime", calls=False)
    assert both.run("runtime", "telegram1", "go").out == "telegram1 runs go already\n"
    assert both.run("runtime", "telegram1", "python", "--no-dump").code == 0 and pin("telegram1", "RUNTIME") not in both.pins
    assert both.run("runtime", "telegram1").wrong == "watadeploy: Which language for telegram1: python or go?\n"
    for container in ("pg_backup1", "traefik", "telegram", ""):
        assert both.run("runtime", container, "go").code == 1


def test_a_change_that_waits_is_applied_before_a_service_goes_to_go_and_never_keeps_it_from_python(servers):
    made = changing("src/telegram/__init__.py", "cmd/wata-web_server/main.go")
    made.runs("web_server1", OLD, "go")
    both = servers(made)
    assert "apply that first" in both.run("runtime", "telegram1", "go", at=CLOSED).wrong
    assert both.run("runtime", "web_server1", "python").code == 0 and both.pins[pin("web_server1")] == ON_OLD
    both.run("apply")
    assert both.run("runtime", "telegram1", "go").code == 0


def test_a_change_of_language_held_back_is_refused_and_written_down_nowhere(servers):
    both = servers()
    both.docker(positions="1")
    assert both.run("runtime", "trader1", "go", at=CLOSED).code == 1 and both.history == []
    assert both.run("runtime", "trader1", "go", "--force").code == 0 and both.history[-1]["force"] is True
    assert both.run("runtime", "trader1", "python").code == 1


def test_a_position_opened_while_the_database_is_dumped_holds_it_back(servers):
    both = servers(changing("src/position_monitor/__init__.py"))
    both.comes("pg_backup.sh now", then=lambda docker: docker.known.update(positions="1"))
    assert both.run("runtime", "trader1", "go", at=CLOSED).code == 1 and both.step("trader1")["state"] == "held"
    both.docker(positions="0")
    both.comes("pg_backup.sh now", then=lambda docker: docker.known.update(positions="1"))
    assert both.run("apply").code == 0 and both.step("position_monitor1")["state"] == "held"


def test_a_change_of_language_asks_first_whether_it_takes_the_configuration(servers):
    both = servers()
    both.docker(refuses={f"{ON_NEW} go": "REFUSED trade.rules: a rule is missing\n", f"{ON_NEW} python": "ImportError\n"})
    assert "would not start on config.json in Go" in both.run("runtime", "admin1", "go", at=CLOSED).wrong
    assert both.run("runtime", "admin1", "go", "--force").code == 0
    assert "could not be checked (exit code 1)" in both.run("runtime", "admin1", "python").wrong


@pytest.mark.parametrize("how", ["crash", "mute", "stubborn"])
def test_a_service_that_does_not_work_in_go_goes_back_to_python(servers, how):
    both = servers()
    both.docker(**{how: ["trader1"] if how == "stubborn" else ["trader1 go"]})
    done = both.run("runtime", "trader1", "go", at=CLOSED)
    assert done.code == 3 and both.step("trader1")["state"] == "rolled_back"
    assert pin("trader1", "RUNTIME") not in both.pins and both.pins[pin("trader1")] == ON_OLD
    both.docker(**{how: ["trader1", "trader1 go", "trader1 python"]})
    both.run("runtime", "trader1", "go")
    both.run("runtime", calls=False)


def test_a_service_that_stopped_goes_back_to_python_and_is_not_put_in_go(servers):
    made = Made()
    made.runs("telegram1", NEW, "go")
    made.runs("web_server1", NEW)
    for name in ("telegram1", "web_server1"):
        made.container(name)["State"].update(Running=False, Status="exited", ExitCode=1)
    made.gone("capital_feed1")
    both = servers(made)
    assert both.run("runtime", "web_server1", "go", at=CLOSED).wrong == "watadeploy: web_server1 does not run here\n"
    assert both.run("runtime", "telegram1", "python").code == 0
    both.run("runtime", "capital_feed1", "go")
    both.run("runtime", "capital_feed1", "python")
    both.run("runtime", calls=False)


def test_no_container_is_put_in_go_on_an_image_that_holds_no_go_version_of_it(servers):
    made = changing("src/telegram/__init__.py")
    del made.image(NEW)["containers"]["trader1"]["go"], made.image(NEW)["containers"]["telegram1"]["go"]
    made.runs("telegram1", OLD, "go")
    both = servers(made)
    assert both.run("runtime", "trader1", "go", at=CLOSED).wrong == f"watadeploy: {ON_NEW} holds no Go version of it\n"
    both.run("apply")
    both.run("apply", "--force", "--services", "telegram1")
    both.run("full", "--force")
    assert both.run("runtime", "telegram1", "python").code == 0
    both.run("full")


def test_a_container_is_compared_in_the_language_it_runs(servers):
    made = changing("src/telegram/__init__.py", "cmd/wata-web_server/main.go")
    made.runs("telegram1", OLD, "go")
    made.runs("web_server1", OLD, "go")
    both = servers(made)
    both.run("plan", at=CLOSED)
    assert both.planned("telegram1")["kind"] == "unchanged" and both.planned("web_server1")["kind"] == "change"
    assert "[Go]" in both.run("status").out
    assert both.run("apply").made_again == ["web_server1"]
    assert both.run("rollback").code == 0 and both.pins[pin("web_server1", "RUNTIME")] == "go"


def test_a_fix_made_in_both_languages_moves_the_containers_of_both_together(servers):
    made = changing(RULES, IN_GO)
    made.runs("trader1", OLD, "go")
    both = servers(made)
    both.run("apply", at=OPEN)
    assert both.planned("price_recorder1")["when"] == both.planned("trader1")["when"] == "pending"
    assert both.run("apply", at=CLOSED).code == 0 and len(both.history[-1]["steps"]) == len(WITH_THE_RULES)


# The language that the console makes its backtests in.

def test_the_backtests_have_a_language_of_their_own(servers):
    both = servers(changing("src/admin/__init__.py", "src/telegram/__init__.py"))
    assert both.run("runtime", "backtests", "python", at=CLOSED).out == "The backtests are made in python already\n"
    done = both.run("runtime", "backtests", "both")
    assert done.made_again == ["admin1"] and both.pins[BACKTESTS] == "both" and both.pins[pin("admin1")] == ON_OLD
    assert any(call["words"][-3:] == ["sh", "/pg_backup.sh", "now"] for call in done.calls)
    assert both.step("admin1") | {"detail": "", "started_at": ""} == {
        "container": "admin1", "role": "admin", "before": ON_OLD, "after": ON_OLD, "state": "ready", "detail": "", "started_at": "",
        "backtests_before": "python", "backtests_after": "both"}
    for side in both.sides:
        assert "WATA_RUNTIME_BACKTESTS=both" in side.docker.container("admin1")["Config"]["Env"]
    assert both.run("runtime", calls=False).out.endswith("\nbacktests: both\ntools: python\n")
    assert both.run("runtime", "backtests", "both").made_again == []
    assert both.run("runtime", "backtests").wrong == "watadeploy: Which language for backtests: python or go?\n"
    # What moves the console otherwise leaves it: an apply, a rollback, its own language, everything stopped and started again.
    both.run("apply")
    both.run("rollback")
    both.run("apply", "--services", "admin1")
    both.run("runtime", "admin1", "go")
    assert both.run("runtime", "backtests", "go", "--no-dump").code == 0 and both.pins[pin("admin1", "RUNTIME")] == "go"
    both.run("full")
    assert both.pins[BACKTESTS] == "go" and both.pins[pin("admin1")] == ON_NEW
    assert both.run("runtime", "backtests", "python").code == 0 and BACKTESTS not in both.pins
    both.run("status")


def test_the_backtests_are_made_in_go_only_by_an_image_that_can(servers):
    made = changing("src/telegram/__init__.py")
    made.image(OLD)["containers"]["admin1"]["files"].remove(CHILD)
    both = servers(made)
    for language in ("go", "both"):
        assert both.run("runtime", "backtests", language, "--force", at=CLOSED).wrong == f"watadeploy: {ON_OLD} holds no Go program to make backtests with\n"
    assert both.history == [] and both.run("apply", "--force", "--services", "admin1").code == 0
    assert both.run("runtime", "backtests", "go").code == (0 if both.pins[pin("admin1")] == ON_NEW else 1)


@pytest.mark.parametrize("state", ["gone", "exited", "of no image", "restarting"])
def test_the_backtests_of_a_console_that_does_not_run(servers, state):
    made = Made()
    match state:
        case "gone":
            made.gone("admin1")
        case "exited":
            made.container("admin1")["State"].update(Running=False, Status="exited", ExitCode=1)
        case "restarting":
            made.container("admin1")["State"].update(Restarting=True, Status="restarting")
        case _:
            made.container("admin1")["Config"]["Image"] = ""
    both = servers(made)
    for language in ("both", "python"):
        both.run("runtime", "backtests", language, at=CLOSED)
    both.run("runtime", "backtests", "go", "--force")


def test_the_backtests_change_of_language_is_held_back_as_an_apply_is(servers):
    both = servers()
    both.docker(top={"admin1": ["/app/bin/wata-admin", "/app/bin/wata-turbo-model calibrate"], BACKUPS: []})
    assert both.run("runtime", "backtests", "go", at=OPEN).wrong == "watadeploy: admin1 is held back: 1 backtest running\n" and both.history == []
    both.comes("pg_backup.sh now", then=lambda docker: docker.known["top"].update(admin1=["/app/bin/wata-study"]))
    both.docker(top={"admin1": [], BACKUPS: []}, positions="3")
    assert both.run("runtime", "backtests", "go").code == 1 and both.step("admin1")["state"] == "held" and BACKTESTS not in both.pins
    assert both.run("runtime", "backtests", "go", "--force").code == 0 and both.history[-1]["force"] is True
    both.docker(top={"admin1": ["python3 -m src.backtest.run --run r"], BACKUPS: []})
    assert both.run("runtime", "backtests", "python").code == 1 and both.pins[BACKTESTS] == "go"


def crashes_once(both: Servers) -> None:
    """The next console made again exits at once, and the one after it stays up."""
    both.comes("up -d", then=lambda docker: docker.known.update(crash=["admin1 python"]))
    both.comes("up -d", then=lambda docker: docker.known.update(crash=[]))


def test_a_console_that_does_not_stay_up_goes_back_to_what_made_its_backtests(servers):
    both = servers()
    both.run("runtime", "backtests", "both", at=CLOSED)
    pins = dict(both.pins)
    crashes_once(both)
    done = both.run("runtime", "backtests", "go")
    assert done.code == 3 and done.made_again == ["admin1", "admin1"] and both.step("admin1")["state"] == "rolled_back" and both.pins == pins
    both.comes("up -d", answer=(1, "", "Error response from daemon: no space left on device\n"))
    assert both.run("runtime", "backtests", "python").code == 3 and both.pins == pins
    # One that runs without being seen at work stays: its service is in the language that it was in.
    both.docker(mute=["admin1"])
    assert both.run("runtime", "backtests", "python").code == 3
    assert both.step("admin1")["state"] == "not_ready" and BACKTESTS not in both.pins
    # Nor does the one that it goes back to stay up: the pins are those of before all the same, and it is asked in vain.
    both.docker(mute=[], crash=["admin1 python"])
    assert both.run("runtime", "backtests", "go").code == 3 and BACKTESTS not in both.pins
    assert both.run("runtime", "backtests", "go", "--force").wrong == "watadeploy: admin1, which makes the backtests, does not run here\n"
    both.run("rollback")


def test_a_language_that_is_written_empty_is_pythons(servers):
    """Python says that the backtests have none, and a console that is put back does not get it back."""
    made = Made()
    made.pins[BACKTESTS] = ""
    theirs, ours = servers(made).apart("runtime", at=CLOSED)
    assert "backtests: python\n" in ours.out and theirs.out == ours.out.replace("backtests: python", "backtests: ")


@pytest.mark.parametrize("written", ["go", "both", "Go", "rust", "python", " go "])
def test_the_backtests_language_that_somebody_wrote_by_hand(servers, written):
    made = Made()
    made.pins[BACKTESTS] = written
    both = servers(made)
    both.run("runtime", calls=False, at=CLOSED)
    crashes_once(both)
    both.run("runtime", "backtests", "both")
    both.docker_is_well()
    both.docker(crash=[])
    both.run("runtime", "backtests", "go", "--force")
    both.run("runtime", "backtests", "python", "--force")
    both.run("runtime", calls=False)


# Commands that are cut short, and beside one another.

def test_one_apply_at_a_time_and_the_status_read_beside_it(servers):
    both = servers(changing("src/admin/__init__.py"))
    both.run("status", at=CLOSED)
    under_way = {"id": "5" * 16, "kind": "apply", "steps": [{"container": "admin1", "state": "starting"}], "started_at": "2026-01-16T20:00:00+00:00"}
    both.write(f"{BASE}/release/status/status.json", json.dumps({**both.status, "applying": under_way}))
    held = [open(side.path(f"{BASE}/release/.lock"), "w") for side in both.sides]
    for lock in held:
        fcntl.flock(lock, fcntl.LOCK_EX)
    for words in (("apply",), ("rollback",), ("runtime", "admin1", "go"), ("runtime", "backtests", "both"), ("full",), ("prune",)):
        assert both.run(*words).wrong == "watadeploy: Another apply is under way: one at a time\n"
    both.run("status")
    both.request()
    both.request("1" * 32, action="cleanup", version=..., containers=..., force=...)
    both.run("serve-requests")
    assert both.status["applying"]["kind"] == "apply"
    for lock in held:
        lock.close()
    both.run("status")
    assert both.status["applying"] is None and both.status["last"]["error"].startswith("cut short") and both.history[-1]["id"] == both.status["last"]["id"]


@pytest.mark.parametrize("words, match, skip, undone", [
    ("apply", "pg_backup.sh now", 0, True), ("full", "pg_backup.sh now", 0, True), ("apply", "up -d", 0, True), ("runtime telegram1 go", "up -d", 0, True),
    ("rollback", "up -d", 0, True), ("full", "up -d", 0, True), ("apply", "up -d", 0, False), ("runtime telegram1 go", "up -d", 0, False),
    ("apply", "inspect telegram1$", 3, False), ("runtime telegram1 go", "inspect telegram1$", 3, False), ("full", "down", 0, False),
    ("runtime telegram1 go", "up -d", 1, True), ("apply", "up -d", 1, True), ("runtime backtests go", "up -d", 0, True), ("runtime backtests both", "8082", 0, True),
])
def test_a_command_stopped_by_hand_says_what_it_left(servers, words, match, skip, undone):
    words = tuple(words.split())
    both = servers(changing("src/admin/__init__.py", "src/telegram/__init__.py", "src/web_server/__init__.py"))
    if words == ("rollback",):
        both.run("apply", at=CLOSED)
    elif words[0] == "runtime":
        both.run("apply", "--services", "telegram1", at=CLOSED)
    both.comes(match, skip=skip, signal="SIGINT", undone=undone)
    done = both.run(*words, at=CLOSED)
    if done.wrong:
        assert done.code == 3 and "stopped by hand" in done.wrong
    both.run("status")
    both.run(*words)


def test_a_command_in_the_background_of_a_script_hears_nothing_of_it(servers):
    both = servers(changing("src/admin/__init__.py"))
    both.comes("up -d", signal="SIGINT")
    assert both.run("apply", at=CLOSED, deaf=True).code == 0 and both.step("admin1")["state"] == "ready"


@pytest.mark.parametrize("words, match, skip, then", [
    ("runtime telegram1 go", "up -d", 0, "status"), ("runtime telegram1 go", "up -d", 0, "apply"), ("runtime telegram1 go", "rabbitmqctl", 0, "apply"),
    ("runtime telegram1 go", "rabbitmqctl", 0, "runtime telegram1 go"), ("runtime telegram1 go", "rabbitmqctl", 0, "runtime telegram1 python"),
    ("runtime telegram1 go", "inspect telegram1$", 4, "rollback"), ("runtime telegram1 go", "ps -a", 3, "runtime telegram1 go"),
    ("apply", "up -d", 0, "status"), ("apply", "up -d", 0, "rollback"), ("apply", "8082", 0, "rollback"), ("apply", "8082", 0, "apply"), ("apply", "ps -a", 3, "apply"),
    ("runtime backtests go", "up -d", 0, "runtime backtests go"), ("runtime backtests go", "8082", 0, "runtime backtests python"), ("runtime backtests both", "8082", 0, "apply"),
])
def test_a_command_that_was_killed_is_seen_and_the_next_puts_right_what_it_left(servers, words, match, skip, then):
    both = servers(changing("src/admin/__init__.py"))
    both.run("status", at=CLOSED)
    both.comes(match, skip=skip, signal="SIGKILL", undone=True)
    assert both.run(*words.split()).code == -9
    both.run("runtime", calls=False)
    both.run(*then.split())
    both.run("status")
    assert both.status["applying"] is None


@pytest.mark.parametrize("words", [("apply",), ("runtime", "telegram1", "go"), ("full",), ("prune",)])
def test_a_connection_that_drops_ends_nothing_under_way(servers, words):
    both = servers(changing("src/admin/__init__.py", "src/web_server/__init__.py"))
    for match in ("up -d", "pg_backup.sh now", "image prune", "inspect admin1$"):
        both.comes(match, signal="SIGHUP")
    done = both.run(*words, at=CLOSED, closed=True)
    assert done.code == 0
    both.run("status", closed=True)
    both.comes("ps -a", signal="SIGHUP", undone=True)
    assert both.run("status").code == -1


# Every container stopped and started again.

def test_a_full_restart(servers):
    made = changing("src/trader/__init__.py")
    made.runs("telegram1", OLD, "go")
    both = servers(made)
    assert "Held back: " in both.run("full", at=OPEN).wrong
    done = both.run("full", at=CLOSED)
    assert done.code == 0 and set(moved(both).values()) == {"ready"} and both.pins[pin("telegram1", "RUNTIME")] == "go"
    assert {both.pins[pin(name)] for name in SERVICES} == {ON_NEW}
    assert both.run("rollback", "admin1").code == 0
    both.docker(mute=["trader1"], crash=["web_server1 python"], positions="2")
    assert both.run("full", "--force").code == 3 and moved(both)["trader1"] == "not_ready" and moved(both)["web_server1"] == "failed"
    both.run("status")


@pytest.mark.parametrize("match", ["pg_backup.sh now", "down", "up -d", "inspect admin1$"])
def test_a_full_restart_that_docker_refuses(servers, match):
    both = servers()
    both.comes(match, answer=(1, "", "Error response from daemon: a mount is denied\n"))
    both.run("full", at=CLOSED)
    both.run("status")
    both.run("full")


# What the console asks.

def test_a_request_of_the_console_is_taken_out_of_its_reach_then_applied(servers):
    both = servers(changing("src/admin/__init__.py", "src/telegram/__init__.py", "src/trader/__init__.py"))
    both.at = OPEN
    first, second = both.request("a" * 32, at=100), both.request("b" * 32, containers=["telegram1", "trader1"], asked_by="x" * 100, at=50)
    done = both.run("serve-requests")
    assert done.made_again == ["telegram1", "admin1"] and done.out.endswith("2 request(s) served\n")
    assert os.listdir(both.sides[1].path(REQUESTS)) == [] and f"{BASE}/release/requests/{first}.json" in both.files
    assert [(one["id"], one["state"]) for one in both.status["requests"]] == [(first, "done"), (second, "done")]
    assert both.history[-1]["request"] == first and both.history[-1]["by"] == "admin (operator)"
    both.request("c" * 32, containers=["trader1"], force=True)
    assert both.run("serve-requests").made_again == ["trader1"]
    assert both.run("serve-requests").out == "0 request(s) served\n"


OUT_OF_BOUNDS = [
    {"version": OLD}, {"version": None}, {"version": 5}, {"version": ...}, {"id": "b" * 32}, {"id": ...}, {"asked_at": "2026-01-16T20:00:00+00:00"}, {"asked_at": ...}, {"asked_at": 5},
    {"asked_at": "now"}, {"asked_at": "2026-01-16T21:50:00Z"}, {"asked_at": "2026-01-16T21:49:59Z"}, {"asked_at": "2026-01-16T22:10:00.000001"}, {"containers": []}, {"containers": ["trader1"]},
    {"containers": ["nobody", "admin1", "trader1"]}, {"containers": "admin1"}, {"containers": ["admin1"] * 21}, {"containers": ["admin1"] * 20}, {"containers": ["admin1", 5]}, {"containers": ...},
    {"force": "yes"}, {"force": 1}, {"force": None}, {"force": ...}, {"action": "restart"}, {"action": None}, {"action": "apply"}, {"image": "wata-base:latest"}, {"asked_by": None}, {"asked_by": 5},
    {"asked_by": ["x", None, 1.5]}, {"asked_by": "é\n\u2028"}, {"action": "cleanup"}, {"action": "cleanup", "version": ..., "containers": ..., "force": ...},
    {"action": "cleanup", "version": ..., "containers": ..., "force": ..., "asked_at": "2026-01-15T20:00:00Z"}, {"action": "cleanup", "version": ..., "containers": ..., "force": ..., "asked_by": ...},
]


@pytest.mark.parametrize("some", range(6))
def test_a_request_out_of_bounds_is_refused_and_said(servers, some):
    both = servers(changing("src/admin/__init__.py"))
    for number, changes in enumerate(OUT_OF_BOUNDS[some::6]):
        name = f"{number:032x}"
        both.request(name, **{"id": name, **changes})
        both.run("serve-requests")
        assert both.status["requests"][0]["id"] == name


def test_what_is_no_request_is_never_followed(servers):
    made = changing("src/admin/__init__.py")
    made.files[f"{BASE}/outside/secret.json"] = '{"id": "x"}'
    made.files |= {f"{REQUESTS}/{name}": text for name, text in {
        "notes.txt": "mine", f"{'A' * 32}.json": "{}", f"{'a' * 31}.json": "{}", f"{'1' * 32}.json": "[]", f"{'2' * 32}.json": "{", f"{'3' * 32}.json": b"\xff", f"{'4' * 32}.json": " " * 4097,
        f"{'5' * 32}.json": "\ufeff{}", f"{'6' * 32}.json": '{"id": NaN}', f"{'7' * 32}.json": "null", f"{'8' * 32}.json": '{"id": "' + "8" * 32 + '", "id": 5}', f"{'9' * 32}.JSON": "{}"}.items()}
    made.links = {f"{REQUESTS}/{'c' * 32}.json": "<server>/app/wata/outside/secret.json", f"{REQUESTS}/a-link": "<server>/app/wata/outside/secret.json", f"{REQUESTS}/{'d' * 32}.json": "nowhere"}
    made.folders, made.pipes = [f"{REQUESTS}/{'e' * 32}.json", f"{REQUESTS}/a-folder"], [f"{REQUESTS}/{'f' * 32}.json", f"{REQUESTS}/a-pipe"]
    both = servers(made)
    for side in both.sides:
        for number, name in enumerate(sorted(os.listdir(side.path(REQUESTS)))):
            os.utime(side.path(f"{REQUESTS}/{name}"), (1000 + number, 1000 + number), follow_symlinks=False)
    both.run("serve-requests", at=CLOSED)
    assert f"{BASE}/outside/secret.json" in both.files and f"{REQUESTS}/{'e' * 32}.json" in both.files and f"{REQUESTS}/notes.txt" not in both.files
    assert {one["detail"] for one in both.status["requests"]} == {"not a request", "its id is not its file's name"}
    both.run("serve-requests")


@pytest.mark.parametrize("replaced", ["requests", "deploy", "admin", "lib", "var"])
@pytest.mark.parametrize("how", ["link", "file", "pipe", "absent"])
def test_a_requests_folder_that_is_no_plain_folder_is_never_entered(servers, replaced, how):
    made = Made()
    path = REQUESTS[:REQUESTS.index(f"/{replaced}") + len(replaced) + 1]
    made.files[f"{BASE}/other{REQUESTS.removeprefix(path)}/{'0' * 32}.json"] = "{}"
    if how == "link":
        made.links[path] = "<server>/app/wata/other"
    elif how == "file":
        made.files[path] = ""
    elif how == "pipe":
        made.pipes = [path]
    done = servers(made).run("serve-requests")
    assert done.code == 0 and done.out.endswith("0 request(s) served\n") and done.calls == []


def test_the_requests_kept_are_the_last_fifty(servers):
    made = Made()
    made.files |= {f"{BASE}/release/requests/{number:032x}.json": "{}" for number in range(60)}
    both = servers(made)
    for side in both.sides:
        for number in range(60):
            os.utime(side.path(f"{BASE}/release/requests/{number:032x}.json"), (1000 + number % 7, 1000 + number % 7))
    both.write(f"{REQUESTS}/x", "")
    both.run("serve-requests")
    assert sum(name.startswith(f"{BASE}/release/requests/") for name in both.files) == 50


def test_a_request_that_fails_on_the_way_is_said_and_the_next_served(servers):
    both = servers(changing("src/admin/__init__.py"))
    both.at = CLOSED
    for number, (match, answer) in enumerate([("inspect [0-9a-f]{64}", (0, "{", "")), ("up -d", (1, "", "no space left\n")), ("ps -a", (1, "", "no daemon\n")), ("pg_backup.sh now", (1, "", "disk full\n"))]):
        both.comes(match, answer=answer)
        both.request(f"{number:032x}")
        both.request(f"{number + 100:032x}")
        both.run("serve-requests")


# Keeping the server in order.

def test_the_first_pins_are_what_runs_so_that_nothing_is_made_again(servers):
    made = Made()
    made.pins, images = None, made.docker["images"]
    del images[ON_OLD]
    images["wata-base:latest"] = {"Id": image_id(OLD), "Config": images[ON_NEW]["Config"]}
    images["wata-wata-backup"] = images.pop(f"wata-backup:{OLD}")
    made.container("telegram1")["Image"], made.container("web_server1")["Image"] = "sha256:" + "a" * 64, "sha256:" + "b" * 64
    made.docker["manifests"] |= {"sha256:" + "a" * 64: made.image(NEW), "sha256:" + "b" * 64: {**made.image(OLD), "version": None}}
    images |= {"one": {"Id": "sha256:" + "a" * 64}, "other": {"Id": "sha256:" + "b" * 64}}
    made.gone("price_recorder1")
    both = servers(made)
    both.run("bootstrap", at=OPEN)
    assert both.pins[pin("trader1")] == ON_OLD and both.pins[pin("telegram1")] == f"{ON_NEW}-{'a' * 12}" and both.pins[pin("web_server1")] == "wata-base:unknown"
    assert both.pins[pin("price_recorder1")] == ON_NEW and both.pins[pin(BACKUPS)].startswith("wata-backup:before-")
    before = both.pins
    both.run("bootstrap")
    assert both.pins == before
    both.run("plan")
    both.run("apply", at=CLOSED)
    both.run("prune")


def test_every_image_in_use_is_asked_whether_it_takes_the_configuration(servers):
    made = Made()
    made.runs("telegram1", NEW, "go")
    made.runs("trader1", "0.58.0")
    made.container("admin1")["Config"]["Image"], made.container("scheduler1")["Config"]["Image"] = "by-hand", None
    made.container("web_server1")["Config"]["Env"].append("WATA_RUNTIME=go")
    both = servers(made)
    assert both.run("check-config").code == 0
    both.docker(refuses={f"{ON_NEW} go": "REFUSED trade.rules: " + "é" * 400, "wata-base:0.58.0 python": "  \n", f"{ON_OLD} python": "REFUSED \n\n"})
    assert both.run("check-config").code == 1
    both.comes("run --rm --network", times=2, answer=(0, "REFUSED but gone well\n", ""))
    both.comes("run --rm --network", answer=(137, "ACCEPTED\n", ""))
    both.run("check-config")


def test_the_checks_of_an_image(servers):
    made = Made()
    made.runs("telegram1", OLD, "go")
    made.pins[pin("trader1", "RUNTIME")] = "go"
    both = servers(made)
    assert both.run("check-image", NEW).code == 0
    both.docker(fails=[f"wata-base:{NEXT}"])
    assert both.run("check-image", NEXT).code == 1
    for name in ("latest", "0.61", "../0.61.0", "", "0.61.0-x"):
        both.run("check-image", name)


def test_older_releases_go_but_those_still_named(servers):
    made = Made()
    for version in ("0.52.2", "0.9.10", "0.10.0"):
        made._release(version)
        made.docker["images"] |= {f"wata-base:{version}": {"Id": image_id(version)}, f"wata-backup:{version}": {"Id": image_id(version)}}
    made.container("postgres1")["Config"]["Labels"]["com.docker.compose.project.config_files"] = "<server>/app/wata/0.10.0/deploy/docker-compose.yml,<server>/app/wata/0.10.0/deploy/other.yml"
    made.files[f"{BASE}/0.1.0/no-release"], made.files[f"{BASE}/0.52.1/deep/er/file"] = "", ""
    made.files |= {f"tmp/{name}": "" for name in ("wata_app_v0.60.0.zip", "wata_app_v1.zip", "other")}
    made.folders = ["tmp/wata_app_v0.61.0.zip"]
    both = servers(made)
    both.run("status")
    assert both.status["prunable"] == ["0.52.2", "0.52.1", "0.9.10"]
    done = both.run("prune")
    assert done.out.startswith("Removed: 0.52.2, 0.52.1, 0.9.10\n") and both.status["prunable"] == [] and both.files["tmp"] == "other wata_app_v0.61.0.zip wata_app_v1.zip"
    assert done.out.endswith("untagged images: 0.0 MB\nGiven back, build cache: 902.6 MB\n")
    for keep in ("1", "0", "-1", "99"):
        both.run("prune", "--keep", keep)


def test_a_release_that_a_rollback_needs_is_kept_while_its_image_is_there(servers):
    both = servers(changing("src/admin/__init__.py", "src/telegram/__init__.py"))
    both.run("apply", at=CLOSED)
    for number in range(6):
        both.run("runtime", "web_server1", "go" if number % 2 == 0 else "python", "--no-dump")
    both.run("prune", "--keep", "1")
    assert {one["version"]: one["why"] for one in both.status["kept"]}[OLD] == ["newest", "pinned", "created", "rollback"]
    for side in both.sides:
        side.docker.known["images"].pop(ON_OLD)
    both.run("status")


@pytest.mark.parametrize("match, answer", [
    ("image prune", (1, "", "a prune operation is already running\n")), ("builder prune", (1, "", "")), ("builder prune", (0, "nothing said", "")), ("image prune", (0, "Total reclaimed space: 1.5GiB\n", "")),
    ("builder prune", (0, "Total:\t0B\n", "")), ("ps -a", (1, "", "no daemon\n")), ("image rm", (1, "", "conflict: unable to delete\n")),
])
def test_one_part_of_a_cleanup_that_fails_leaves_the_others_done(servers, match, answer):
    both = servers()
    both.comes(match, answer=answer)
    both.run("prune")
    both.request("1" * 32, action="cleanup", version=..., containers=..., force=...)
    both.comes(match, answer=answer)
    both.run("serve-requests")


# What a release changes besides its code.

def test_what_differs_besides_the_code(servers):
    made = Made()
    manifest = made.image(NEW)
    manifest["platform"] |= {"digest": "another", "python": None}
    manifest["containers"]["admin1"] |= {"libraries": "others", "distributions": {"fastapi": "1.1", "pillow": "12"}}
    manifest["containers"]["trader1"] = None
    del manifest["containers"]["scheduler1"]
    made.docker["definitions"][NEW]["telegram1"]["environment"] = {"A": "2"}
    made.docker["definitions"][NEW]["telegram1"] |= {"mem_limit": "512M", "image": "y", "depends_on": {}}
    made.docker["definitions"][NEW]["postgres1"] |= {"image": "postgres:17", "depends_on": {}}
    del made.docker["definitions"][NEW]["web_server1"]
    made.container("ta_engine1")["Config"]["Labels"]["com.docker.compose.project.config_files"] = "/gone/docker-compose.yml"
    made.container("capital_feed1")["Config"]["Labels"]["com.docker.compose.project.config_files"] = ""
    both = servers(made)
    both.run("plan", at=CLOSED)
    assert both.planned("telegram1")["kind"] == "change" and both.planned("postgres1")["kind"] == "infrastructure"
    both.run("plan", "--platform")
    both.run("apply")
    both.run("apply", "--platform", "--services", "web_server1,service_control1,nobody")
    both.run("full", at=CLOSED)


def test_an_images_own_settings_and_an_image_that_is_gone(servers):
    made = Made()
    made.docker["images"][ON_NEW]["Config"]["Env"] = ["PATH=/usr/bin", "TZ=UTC"]
    both = servers(made)
    both.run("plan", at=CLOSED)
    both.run("apply", "--services", "admin1")
    for side in both.sides:
        side.docker.known["images"].pop(ON_OLD)
    both.run("plan")
    both.run("runtime", "admin1", "go")


def test_containers_of_a_profile_that_is_off_and_ones_that_are_not_there(servers):
    made = changing("src/capital_feed/__init__.py", "src/telegram/__init__.py")
    made.docker["services"] = [name for name in made.docker["services"] if name not in ("capital_feed1", "ta_engine1")]
    for name in ("capital_feed1", "ta_engine1", "telegram1", BACKUPS):
        made.gone(name)
    made.container("web_server1")["Config"]["Labels"]["com.docker.compose.oneoff"] = "True"
    made.container("admin1")["Config"]["Labels"] = None
    made.container("trader1")["Config"]["Env"] = None
    both = servers(made)
    both.run("status", at=CLOSED)
    both.run("apply")
    both.run("runtime", calls=False)
    made.docker["containers"] = []
    both = servers(made)
    both.run("status")
    both.run("apply")


def test_the_projects_name_is_the_one_of_the_env_file(servers):
    made = changing("src/admin/__init__.py")
    made.docker["project"] = "wata"
    made.files[f"{BASE}/.env"] = "  COMPOSE_PROJECT_NAME = 'other' \nCOMPOSE_PROJECT_NAME=\"wata\"\n1X=2\nADMIN = \n"
    both = servers(made)
    assert "admin1" in both.run("plan").out
    made.files[f"{BASE}/.env"] = None
    both = servers(made)
    both.run("plan")
    both.run("runtime", calls=False)


@pytest.mark.parametrize("named", [None, "0.61", "0.99.0", "", "0.61.0 0.62.0", "\t0.61.0 \n\n"])
def test_a_server_whose_newest_release_is_not_clear(servers, named):
    made = changing("src/admin/__init__.py")
    made.newest = named
    both = servers(made)
    for words in (("status",), ("apply",), ("rollback",), ("runtime", "admin1", "go"), ("runtime", "backtests", "go"), ("full",), ("check-config",), ("bootstrap",), ("prune",),
                  ("serve-requests",)):
        both.run(*words, at=CLOSED)


def test_pins_that_somebody_wrote_by_hand(servers):
    made = changing("src/admin/__init__.py")
    made.pins |= {pin("admin1"): "wata-base:0.58.0-abc", pin("trader1"): "", pin("scheduler1"): "elsewhere/wata-base", "  WATA_IMAGE_X ": " y=z ", "": "nothing", pin("web_server1", "RUNTIME"): "rust"}
    del made.pins[pin("telegram1")]
    both = servers(made)
    both.run("status", at=CLOSED)
    both.run("apply")
    both.run("rollback")
    both.run("prune", "--keep", "1")


def test_a_manifest_kept_is_read_and_one_that_is_spoilt_is_made_again(servers):
    both = servers(changing("src/admin/__init__.py"))
    first = both.run("plan", at=CLOSED).calls
    assert sum("-i" in call["words"] for call in first) == 2 and all(call["read"] for call in first if "-i" in call["words"])
    assert not any("-i" in call["words"] for call in both.run("plan").calls)
    both.write(f"{BASE}/release/manifests/{image_id(NEW)[7:]}.json", "{")
    assert sum("-i" in call["words"] for call in both.run("plan").calls) == 1
    both.write(f"{BASE}/release/status/status.json", "[")
    both.run("status")
    both.write(f"{BASE}/release/status/status.json", "")
    both.run("check-config")


# The command's own words.

def test_every_command_says_how_it_is_used(servers):
    both, commands = servers(), ("status", "plan", "apply", "rollback", "runtime", "full", "check-config", "check-image", "serve-requests", "bootstrap", "prune")
    for words in ([], ["-h"], ["--help"], ["nothing"], ["--json"], ["--nothing", "status"], ["status", "--json"], ["plan", "--services"], ["plan", "--json"], ["apply", "--by"], ["rollback", "--no-dump"],
                  ["runtime", "admin1", "rust"], ["runtime", "backtests", "rust"], ["runtime", "admin1", "go", "more"], ["full", "x"], ["check-image"], ["check-image", "1", "2"], ["prune", "--keep", "x"], ["prune", "--keep"], ["prune", "3"], ["--js"], ["stat"]):
        assert both.run(*words).code in (0, 2)
    for command in commands:
        assert both.run(command, "--help").out.startswith(f"usage: watadeploy {command}")
        assert both.run(command, "--nothing").code == 2


@pytest.mark.parametrize("words", [
    ("--json", "plan"), ("--json", "status"), ("--json", "apply"), ("--js", "apply", "--serv", "admin1", "--by", "a person"), ("apply", "--services=admin1,telegram1", "--by="), ("apply", "--services", ""),
    ("plan", "--force", "--services", "nobody"), ("plan", "--services", " , "), ("--json", "apply", "--services", "nobody"), ("--json", "rollback"), ("prune", "--keep=2"), ("prune", "--ke", "02"),
])
def test_how_a_command_may_be_written(servers, words):
    both = servers(changing("src/admin/__init__.py", "src/telegram/__init__.py"))
    both.run(*words, at=CLOSED)


def test_a_server_without_docker(servers):
    both = servers()
    for side in both.sides:
        side.docker.environment["WATA_DOCKER"] = "/nonexistent/docker"
    for words in (("status",), ("apply",), ("full",), ("check-config",), ("prune",), ("bootstrap",)):
        both.run(*words)


# The language of the server's own commands: a pin alone, which the wrappers read.

TOOLS = pin("tools", "RUNTIME")
PROGRAMS = ("watadeploy", "watadisk", "watactl")
ANSWERS = "#!/bin/sh\nexit 0\n"


def with_programs(servers, made: Made | None = None, **others) -> Servers:
    """The server whose newest release holds these programs (one that answers unless it is said otherwise, None for none)."""
    made = made or Made()
    bodies = {name: others.get(name, ANSWERS) for name in PROGRAMS}
    for name, body in bodies.items():
        if body is not None:
            made.files[f"{BASE}/{NEW}/bin/{name}"] = body
    both = servers(made)
    for side in both.sides:
        for name, body in bodies.items():
            if body is not None:
                os.chmod(side.path(f"{BASE}/{NEW}/bin/{name}"), 0o644 if name in others.get("closed", ()) else 0o755)
    both.files = both.sides[0].left()
    return both


def test_the_servers_commands_are_put_in_go_and_back(servers):
    both = with_programs(servers)
    assert both.run("status").code == 0 and "tools" not in both.status
    assert both.run("runtime", calls=False).out.endswith("\ntools: python\n")
    assert both.run("runtime", "tools", "python").out == "The server's commands are in python already\n" and both.history == []
    done = both.run("runtime", "tools", "go", at=OPEN)
    assert done.code == 0 and done.made_again == [] and not any("pg_backup" in " ".join(call["words"]) for call in done.calls)
    assert done.out == (f"  tools: ready: the server's commands are in Go from their next call "
                        "(back: WATA_TOOLS=python watadeploy runtime tools python)\n")
    assert both.pins[TOOLS] == "go" and both.status["tools"] == "go" and both.history[-1]["kind"] == "runtime"
    assert both.run("runtime", calls=False).out.endswith("\ntools: go\n")
    assert both.run("runtime", "tools", "go").out == "The server's commands are in go already\n"
    # What moves containers leaves it.
    for words in (("apply",), ("rollback",), ("runtime", "admin1", "go"), ("prune",), ("bootstrap",), ("check-image", NEW), ("status",)):
        both.run(*words, at=CLOSED)
    assert both.pins[TOOLS] == "go" and both.status["tools"] == "go"
    assert both.run("runtime", "tools", "python").code == 0
    assert TOOLS not in both.pins and "tools" not in both.status


@pytest.mark.parametrize("name, body", [
    *((name, None) for name in PROGRAMS),
    ("watadeploy", "#!/bin/sh\nexit 1\n"), ("watadisk", "no program at all\n"), ("watactl", "#!/nonexistent/sh\n"),
])
def test_the_commands_stay_in_python_while_a_program_does_not_run(servers, name, body):
    both = with_programs(servers, **{name: body})
    for force in ((), ("--force",)):
        done = both.run("runtime", "tools", "go", *force)
        assert done.code == 1 and f"bin/{name}" in done.wrong and done.wrong.endswith("the server's commands stay in Python\n")
    assert TOOLS not in both.pins and both.history == []


def test_the_commands_stay_in_python_for_a_program_that_may_not_be_run_or_hangs(servers):
    both = with_programs(servers, closed=("watadisk",))
    assert "may not be run" in both.run("runtime", "tools", "go").wrong
    both = with_programs(servers, watadeploy="#!/bin/sh\nexec sleep 30\n")
    assert "--help does not run here" in both.run("runtime", "tools", "go").wrong and both.history == []


def test_the_commands_stay_in_python_on_an_image_without_watactl(servers):
    both = with_programs(servers)
    both.docker(**{"no watactl": [ON_NEW]})
    assert both.run("runtime", "tools", "go").wrong == f"watadeploy: {ON_NEW} holds no watactl that runs: the server's commands stay in Python\n"
    assert TOOLS not in both.pins


def test_the_way_back_asks_nothing_of_the_go_nor_of_docker(servers):
    made = Made()
    made.pins[TOOLS] = "go"
    both = servers(made)
    for side in both.sides:
        side.docker.environment["WATA_DOCKER"] = "/nonexistent/docker"
    assert both.run("runtime", "tools", "python").code == 0 and TOOLS not in both.pins


@pytest.mark.parametrize("written, said", [("go", "go"), (" go ", "go"), ("Go", "python"), ("both", "python"), ("", "python"), ("rust", "python")])
def test_a_pin_of_the_tools_written_by_hand(servers, written, said):
    made = Made()
    made.pins[TOOLS] = written
    both = with_programs(servers, made)
    both.run("status")
    assert both.status.get("tools", "python") == said
    assert both.run("runtime", calls=False).out.endswith(f"\ntools: {said}\n")
    for language in ("python", "go", "python"):
        assert both.run("runtime", "tools", language).code == 0
    assert TOOLS not in both.pins


@pytest.mark.parametrize("words", [("tools",), ("tools", "both"), ("tools", "rust"), ("tool", "go")])
def test_how_the_tools_may_not_be_asked(servers, words):
    both = with_programs(servers)
    assert both.run("runtime", *words).code in (1, 2) and both.history == []


@pytest.mark.parametrize("language", ["go", "both"])
def test_the_checks_of_an_image_know_of_backtests_made_in_go(servers, language):
    made = Made()
    made.pins[BACKTESTS] = language
    both = servers(made)
    assert both.run("check-image", NEW).out == f"{ON_NEW}: Go is used: --backtests-in-go\n"


# Any server, any commands.

def drawn(rng: random.Random) -> Made:
    made = Made()
    releases, files = (OLD, OLD, NEW, *OLDER), [RULES, IN_GO, "src/start_python_script.sh", *(f"src/{role}/__init__.py" for role in SERVICES.values()), *(f"cmd/wata-{role}/main.go" for role in SERVICES.values())]
    made.changes(*rng.sample(files, rng.randint(0, 6)))
    if rng.random() < 0.3:
        made.newer(*rng.sample(files, rng.randint(0, 3)))
    for name in SERVICES:
        if rng.random() < 0.3:
            made.runs(name, rng.choice(releases), rng.choice(("python", "python", "go")))
        if rng.random() < 0.04:
            made.gone(name)
        elif rng.random() < 0.05:
            made.container(name)["State"].update(Running=False, Status="exited", ExitCode=rng.randint(0, 255))
        if rng.random() < 0.03:
            made.image(made.newest)["containers"][name].pop("go", None)
        if rng.random() < 0.05:
            made.docker["definitions"][made.newest][name][rng.choice(("command", "environment", "image", "volumes"))] = "changed"
        if rng.random() < 0.05:
            made.pins[pin(name, "RUNTIME")] = rng.choice(("go", "python"))
    if rng.random() < 0.3:
        made.pins[BACKTESTS] = rng.choice(("go", "both", "both", "python"))
    if rng.random() < 0.15:
        made.image(rng.choice((OLD, NEW)))["containers"]["admin1"]["files"].remove(CHILD)
    if rng.random() < 0.2:
        made.files[RULE_FILE] = json.dumps({"rules": [{"mode": rng.choice(("live", "shadow"))}]})
    if rng.random() < 0.2:
        made.files[f"{CONVERSATIONS}/c/meta.json"] = json.dumps({"status": rng.choice(("running", "idle"))})
    if rng.random() < 0.3:
        made.config = config(trading_start_hour=rng.randint(0, 9), trading_end_hour=rng.randint(10, 24), **rng.choice(({}, {"timezone": "Europe/Paris"}, {"close_position_time": "15:55"})))
    known, everyone = made.docker, [*SERVICES, BACKUPS]
    known["crash"] = rng.sample([*(f"{name} {language}" for name in everyone for language in ("go", "python")), image_id(NEW), image_id(OLD)], rng.choice((0, 0, 0, 1, 3)))
    known["mute"] = rng.sample([*everyone, *(f"{name} go" for name in SERVICES)], rng.choice((0, 0, 1, 3)))
    known["positions"] = rng.choice(("0", "0", "0", "2", ""))
    known["top"]["admin1"] += rng.choice(([], [], [], ["/app/bin/wata-backtest"], ["-m src.research.study"], ["/app/bin/wata-turbo-model calibrate"],
                                          ["-m src.backtest.run --run /app/var/lib/backtests/_go/work/python"], ["/app/bin/wata-study check /backtests/_go/x", "/app/bin/wata-backtest"]))
    return made


def commands(rng: random.Random, both: Servers):
    """A command, and what it is given."""
    some = rng.sample([*SERVICES, BACKUPS], rng.randint(1, 4))
    kind = rng.choice(("apply", "apply", "apply", "rollback", "runtime", "runtime", "full", "prune", "status", "serve-requests", "check-config"))
    force = ["--force"] if rng.random() < 0.4 else []
    match kind:
        case "apply":
            return [kind, *force, *(["--services", ",".join(some)] if rng.random() < 0.3 else []), *(["--platform"] if rng.random() < 0.2 else []), *(["--no-dump"] if rng.random() < 0.3 else [])]
        case "rollback":
            return [kind, *force, *(some if rng.random() < 0.3 else [])]
        case "runtime" if rng.random() < 0.15:
            return [kind, "tools", rng.choice(("go", "go", "python", "both")), *force]
        case "runtime" if rng.random() < 0.35:
            return [kind, "backtests", rng.choice(("go", "both", "both", "python")), *force]
        case "runtime":
            return [kind, rng.choice([*SERVICES]), rng.choice(("go", "go", "go", "python", "python", "both")), *force]
        case "full":
            return [kind, *force]
        case "serve-requests":
            both.request(f"{rng.getrandbits(128):032x}", containers=some, force=bool(force), version=both.status.get("newest", NEW) if f"{BASE}/release/status/status.json" in both.files else NEW)
    return [kind]


@pytest.mark.parametrize("draw", range(12 * DRAWS))
def test_any_commands_on_any_server(servers, draw):
    rng = random.Random(f"{SEED} {draw}")
    both = servers(drawn(rng))
    for _ in range(rng.randint(2, 5)):
        at = rng.choice((OPEN, CLOSED, CLOSED, CLOSED, HOLIDAY, rng.randint(OPEN, OPEN + 7 * 86400)))
        both.at = at
        words = commands(rng, both)
        if rng.random() < 0.4:
            match = rng.choice(("", "", "", "inspect", "compose", "up -d", "psql", "image inspect", "pg_backup.sh now"))
            wrong = rng.choice(({"signal": "SIGINT", "undone": True}, {"signal": "SIGINT"}, {"signal": "SIGKILL", "undone": True}, {"answer": (1, "", "Error: one of Docker's\n")}, {"answer": (1, "", "")}, {"answer": (0, "", "")}))
            both.comes(match, skip=rng.choice((0, 1, 3, 10, 20, 35, 50, 80)), times=rng.choice((1, 1, 1, 2)), **wrong)
        both.run(*words, at=at)
        both.docker_is_well()
    both.run("status")
    both.run("runtime", calls=False)


def test_the_admin_is_run_in_both_languages_then_in_python_again(servers):
    both = servers()
    both.run("apply", at=CLOSED)
    assert both.run("runtime", "admin1", "both", at=CLOSED).made_again == ["admin1"]
    assert both.pins[pin("admin1", "RUNTIME")] == "both" and both.step("admin1")["runtime_after"] == "both"
    both.run("status")
    both.run("plan")
    both.run("runtime", calls=False)
    both.run("check-config")
    assert both.run("runtime", "admin1", "both").out == "admin1 runs both already\n"
    assert both.run("runtime", "admin1", "python", "--no-dump").code == 0 and pin("admin1", "RUNTIME") not in both.pins
    assert both.run("runtime", "trader1", "both", at=CLOSED).code == 1
