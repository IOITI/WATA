"""
``watadeploy`` looked at from outside: its commands on a made-up server (``conformance/deployed.py``). ``Server.run`` holds each
to the words, the code, the calls to Docker and the files that are kept of it (``conformance/kept.py``); what a test asserts
besides is what WATA's operator counts on.
"""

import fcntl
import json
import os
import random
import subprocess

import pytest

from conformance import deployed
from conformance.deployed import (BACKUPS, BASE, CHILD, CLOSED, HOLIDAY, NEW, NEXT, OLD, OLDER, OPEN, REQUESTS, RULES, SERVICES,
                                  Made, Server, config, image_id, pin, program)
from conformance.fakes.docker_command import HOLDS_PYTHON
from conformance.harness import ROOT

SEED = int(os.environ.get("WATA_BENCH_SEED") or 26)
DRAWS = int(os.environ.get("WATA_BENCH_DRAWS") or 1)  # how many times as many draws as CI makes

ON_NEW, ON_OLD = f"wata-base:{NEW}", f"wata-base:{OLD}"
RULE_FILE, CONVERSATIONS = f"{BASE}/var/lib/admin/ta/rules.json", f"{BASE}/var/lib/admin/agent/conversations"


@pytest.fixture(scope="module")
def programs(tmp_path_factory) -> tuple[str, str]:
    """The command, and the stand-in for Docker."""
    folder = tmp_path_factory.mktemp("programs")
    subprocess.run(["go", "build", "-buildvcs=false", "-tags", "conformance", "-o", f"{folder}/", "./cmd/watadeploy", "./conformance/drivers/docker"],
                   cwd=ROOT, check=True)
    return str(folder / "watadeploy"), str(folder / "docker")


@pytest.fixture
def lay(tmp_path, programs, kept):
    """Lays the made-up server down, once the test has changed it as it likes."""
    laid = []

    def lay_down(made: Made | None = None) -> Server:
        folder = tmp_path / str(len(laid))
        folder.mkdir()
        laid.append(Server(str(folder), *programs, made or Made(), kept))
        return laid[-1]

    yield lay_down
    for server in laid:
        server.close()


def changing(*paths: str) -> Made:
    """The usual server, where the newest release changes these files."""
    made = Made()
    made.changes(*paths)
    return made


def moved(server: Server) -> dict[str, str]:
    return {step["container"]: step["state"] for step in server.history[-1]["steps"]}


# What goes, and what waits.

def test_a_change_of_the_console_goes_alone_whatever_the_market(lay):
    server = lay(changing(program("admin")))
    server.docker(positions="1")
    done = server.run("apply", at=OPEN)
    assert done.code == 0 and done.made_again == ["admin1"] and server.step("admin1")["state"] == "ready"
    assert server.pins[pin("admin1")] == ON_NEW and server.pins[pin("trader1")] == ON_OLD
    assert server.planned("admin1")["kind"] == "unchanged"
    dumped = [call["words"][-3:] for call in done.calls].index(["sh", "/pg_backup.sh", "now"])
    assert dumped < next(at for at, call in enumerate(done.calls) if "--force-recreate" in call["words"])
    assert server.run("apply").made_again == []


def test_what_shares_the_rules_waits_for_the_close_then_goes_in_order(lay):
    server = lay(changing(RULES))
    assert server.run("apply", at=OPEN).made_again == []
    assert server.planned("trader1")["when"] == "pending" and "the market is open" in server.planned("trader1")["held"]
    assert server.planned("admin1")["held_with"] and server.history == []
    assert server.run("plan", "--services", "admin1").code == 0
    done = server.run("apply", "--no-dump", at=CLOSED)
    assert done.made_again == ["price_recorder1", "ta_engine1", "position_monitor1", "trader1", "admin1"]
    assert set(moved(server).values()) == {"ready"} and not any("/pg_backup.sh" in call["words"] for call in done.calls)


@pytest.mark.parametrize("facts, at, goes", [
    ({}, HOLIDAY, True), ({}, HOLIDAY - 2 * 86400, False), ({"positions": "1"}, HOLIDAY, False), ({"positions": "1"}, CLOSED, False),
    ({}, CLOSED, True), ({"positions": "?"}, CLOSED, False), ({"positions": ""}, CLOSED, False),
])
def test_the_traders_change_goes_only_with_no_position_and_no_trading(lay, facts, at, goes):
    server = lay(changing(program("trader")))
    server.docker(**facts)
    assert (server.run("apply", at=at).made_again == ["trader1"]) is goes


def test_a_database_that_does_not_answer_holds_the_trading_path_and_no_other(lay):
    server = lay(changing(RULES, program("telegram")))
    server.comes("psql", times=1000, answer=(2, "", "psql: error: the database system is starting up\n"))
    assert server.run("apply", at=CLOSED).made_again == ["telegram1"]
    assert "the open positions cannot be read" in server.planned("trader1")["held"]
    assert server.run("apply", "--force", "--services", "trader1").made_again == ["trader1"]
    assert server.history[-1]["force"] is True and server.step("trader1")["state"] == "not_ready"  # its heartbeat is not read either


def beat(at: float, **figures) -> str:
    return json.dumps({"beat_at": f"{deployed.datetime.fromtimestamp(at, deployed.timezone.utc).isoformat()}", "figures": figures})


@pytest.mark.parametrize("said", [
    beat(CLOSED - 5, positions_listed=2, close_intents=[]), beat(CLOSED - 5, positions_listed=0, close_intents=[{"position_id": 7}, {"position_id": "8"}]),
    beat(CLOSED - 89, close_intents=[{}]), beat(CLOSED - 91, positions_listed=2), beat(CLOSED + 60, positions_listed=1), beat(CLOSED - 5, positions_listed="3"),
    beat(CLOSED - 5, positions_listed=0.5), beat(CLOSED - 5, positions_listed=None, close_intents=None), json.dumps({"beat_at": None, "figures": {"positions_listed": 1}}),
    json.dumps({"beat_at": "2026-01-16T21:59:58.123456+00:00", "figures": None}), json.dumps({"beat_at": "2026-01-16 22:59:58.5+01:00", "figures": {"positions_listed": 4}}),
    "null", "not an answer", "[]", '{"beat_at": 5}',
])
def test_what_the_monitor_says_of_its_positions_is_believed_while_it_beats(lay, said):
    server = lay(changing(program("position_monitor")))
    server.docker(beat=said)
    server.run("plan", at=CLOSED)


def test_the_console_waits_for_its_children_and_for_the_agent(lay):
    """Those of a console of before 1.2.0 may be in Python."""
    server = lay(changing(program("admin")))
    python, console = "python3 -W ignore", ["/app/bin/wata-admin"]
    for child in ("/app/bin/wata-backtest -run r", "/app/bin/wata-study", "nice -n 19 /app/bin/wata-backtest", "/app/bin/wata-turbo-model calibrate",
                  f"{python} -m src.backtest.run --run r", f"{python} -m src.backtest.turbo_model calibrate", f"{python} -m src.research.study"):
        server.docker(top={"admin1": [*console, child, child], BACKUPS: []})
        assert server.run("apply", at=CLOSED).made_again == []
    server.docker(top={BACKUPS: []})
    server.run("plan")
    assert server.planned("admin1")["held"] == "its backtests and studies cannot be read"
    server.docker(top={"admin1": console, BACKUPS: []})
    for number, status in enumerate(("queued", "running", "waiting", "idle", None, 5)):
        server.write(f"{CONVERSATIONS}/c{number}/meta.json", json.dumps({"status": status}))
    server.write(f"{CONVERSATIONS}/odd/meta.json", "[]")
    server.write(f"{CONVERSATIONS}/odder/meta.json", "\ufeff{}")
    server.write(f"{CONVERSATIONS}/a-file", "{}")
    server.run("plan")
    assert "the AI agent is working on 3 requests" in server.planned("admin1")["held"]
    server.write(f"{CONVERSATIONS}/../pause.json", "{}")  # the one queued waits for the operator, not for its turn
    server.run("plan")
    assert "the AI agent is working on 2 requests" in server.planned("admin1")["held"]


def test_the_backups_wait_for_a_dump_being_written(lay):
    made = Made()
    made.files[f"{BASE}/{NEW}/deploy/pg_backup.sh"] = "echo another dump\n"
    server = lay(made)
    for line in ("pg_dump -Fc wata", "gzip", "pg_restore --list x"):
        server.docker(top={"admin1": [], BACKUPS: ["sh /pg_backup.sh", line]})
        assert (server.run("apply", at=OPEN).made_again == [BACKUPS]) is (line == "gzip")
    assert server.pins[pin(BACKUPS)] == f"wata-backup:{NEW}"
    server.docker(top={"admin1": [], BACKUPS: ["sh /pg_backup.sh"]})
    assert server.run("rollback").made_again == [BACKUPS]
    server.docker(top={"admin1": []})
    server.run("plan")


def test_live_rules_and_the_schedulers_hours_hold_what_they_need(lay):
    made = changing(program("ta_engine"), program("scheduler"), program("capital_feed"), program("price_recorder"))
    made.files[RULE_FILE] = json.dumps({"rules": [{"mode": "live"}, {"mode": "shadow"}, {}, None, {"mode": "live"}]})
    server = lay(made)
    for at in (OPEN, OPEN + 13 * 3600, CLOSED, CLOSED + 5 * 3600, CLOSED + 86400):
        server.run("plan", at=at)
    for rules in ('{"rules": {"mode": "live"}}', "[]", '{"rules": null}', "{", '{"rules": "live"}'):
        server.write(RULE_FILE, rules)
        server.run("plan")


UNREAD = "the signal rules cannot be read, with the market open: one may be live"


@pytest.mark.parametrize("rules", ['{"rules": {"mode": "live"}}', "[]", '{"rules": null}', "{", "", '{"rules": [{"mode": "shadow"}, null]}', None])
def test_rules_that_cannot_be_read_hold_the_engine(lay, rules):
    made = changing(program("ta_engine"))
    if rules is None:
        made.pipes = [RULE_FILE]
    else:
        made.files[RULE_FILE] = rules
    server = lay(made)
    of_the_engine = next(line for line in server.run("plan", at=OPEN).out.splitlines() if "ta_engine1:" in line)
    assert of_the_engine.endswith(f"→ pending ({UNREAD})"), of_the_engine
    of_the_engine = next(line for line in server.run("plan", at=CLOSED).out.splitlines() if "ta_engine1:" in line)
    assert of_the_engine.endswith("→ now"), of_the_engine


def test_a_position_opened_while_the_database_is_dumped_holds_it_back(lay):
    server = lay(changing(program("position_monitor")))
    server.comes("pg_backup.sh now", then=lambda docker: docker.known.update(positions="1"))
    assert server.run("apply", at=CLOSED).code == 0 and server.step("position_monitor1")["state"] == "held"


# The configuration, and files that containers write.

@pytest.mark.parametrize("said", [
    None, "{", "[]", "", "{}", '{"trade": null, "admin": null}', '{"trade": {"rules": []}}', b"\xff{}", '{"admin": {"persistant": {"ta_path": "/app/elsewhere", "agent_path": "/a"}}}',
    '{"trade": {"rules": [{"rule_type": "market_hours"}]}}', '{"trade": {"rules": [{"rule_type": "market_hours", "rule_config": {}}], "config": {"general": {"timezone": "Nowhere/Here"}}}}',
    '{"trade": []}', "[" * 200000,
])
def test_a_configuration_that_cannot_be_read_opens_nothing(lay, said):
    made = changing(RULES, program("watchlist_manager"))
    made.config = said
    server = lay(made)
    server.run("plan", at=CLOSED)
    assert "trader1" not in server.run("apply").made_again


@pytest.mark.parametrize("said, held", [
    ('{"admin": 5}', "the market is open by WATA's hours"),
    ('{"trade": {"config": {"general": "x"}, "rules": [{"rule_type": "market_hours", "rule_config": {"trading_start_hour": 8, "trading_end_hour": 22}}]}}',
     "the market is taken for open, WATA's hours being unreadable in the configuration"),
])
def test_an_odd_configuration_holds_back_and_does_not_end_the_command(lay, said, held):
    made = changing(RULES, program("watchlist_manager"))
    made.config = said
    done = lay(made).run("plan", at=CLOSED)
    assert done.code == 0 and done.wrong == "", done.wrong
    of_the_trader = next(line for line in done.out.splitlines() if "trader1:" in line)
    assert "→ pending" in of_the_trader and held in of_the_trader, done.out


def test_a_pipe_left_where_it_reads_never_holds_it(lay):
    made = changing(program("scheduler"), program("admin"), program("ta_engine"))
    made.pipes = [RULE_FILE, f"{CONVERSATIONS}/c/meta.json", f"{BASE}/var/log/wata-scheduler/wata-scheduler.log"]
    server = lay(made)
    assert server.run("apply", at=CLOSED).code == 3
    assert server.step("scheduler1")["state"] == "not_ready"
    # Without a configuration the market is taken for open.
    pipes, made = made.pipes, changing(program("scheduler"), program("admin"))
    made.config, made.pipes = None, [*pipes, f"{BASE}/etc/config.json"]
    server = lay(made)
    server.run("plan")
    server.run("check-config")


def test_links_and_folders_where_it_reads(lay):
    made = changing(program("scheduler"), program("admin"))
    made.config = None
    made.files[f"{BASE}/etc/kept.json"], made.files[f"{BASE}/kept/rules.json"] = json.dumps(config()), '{"rules": [{"mode": "live"}]}'
    made.links = {f"{BASE}/etc/config.json": "kept.json", RULE_FILE: "<server>/app/wata/kept/rules.json", f"{CONVERSATIONS}/c/meta.json": "/dev/zero"}
    made.folders = [f"{BASE}/var/log/wata-scheduler/wata-scheduler.log"]
    server = lay(made)
    server.run("plan", at=CLOSED)
    server.run("apply", "--services", "admin1")


# What goes wrong with a container.

def test_a_container_that_does_not_stay_up_goes_back_and_the_rest_waits(lay):
    server = lay(changing(program("telegram"), program("web_server"), program("admin")))
    server.docker(crash=[image_id(NEW)])
    done = server.run("apply", at=CLOSED)
    assert done.code == 3 and done.made_again == ["web_server1", "web_server1"]
    assert moved(server) == {"web_server1": "rolled_back", "telegram1": "skipped", "admin1": "skipped"}
    assert server.pins[pin("web_server1")] == ON_OLD and "exit code 1" in server.step("web_server1")["detail"]
    server.docker(crash=[image_id(NEW), image_id(OLD)])
    assert server.run("apply").code == 3
    assert "either" in server.step("web_server1")["detail"]


@pytest.mark.parametrize("role", SERVICES.values())
def test_a_container_is_followed_until_it_is_seen_at_work(lay, role):
    name = f"{role}1"
    server = lay(changing(program(role), program("service_control")))
    done = server.run("apply", "--services", name, at=CLOSED)
    assert done.code == 0 and server.step(name)["state"] == "ready"
    server.run("rollback")
    server.docker(mute=[name], queues="name\tconsumers\nodd\ntrading-ops\t0\ntelegram_channel\tx\n")
    done = server.run("apply", "--services", f"{name}, ,service_control1", at=CLOSED)
    assert done.code == 3 and server.pins[pin(name)] == ON_NEW
    assert server.step(name)["state"] == "not_ready" and "not seen at work within 180 s" in server.step(name)["detail"]
    server.docker(**{"mute": [], "without rows": [name]})
    server.comes("rabbitmqctl", times=500, answer=(1, "", "Error: unable to perform an operation on node\n"))
    server.run("rollback", "--force")


@pytest.mark.parametrize("changed", [{"price_recorder": {"enabled": False}}, {"price_recorder": None}, {"watchlist_manager": {"enabled": False}}, {"watchlist_manager": {"enabled": 0}}, None])
def test_what_the_configuration_switched_off_is_at_work_once_it_runs(lay, changed):
    made = changing(program("price_recorder"), program("watchlist_manager"))
    made.config["trade"]["config"] = changed and made.config["trade"]["config"] | changed
    server = lay(made)
    server.docker(mute=["price_recorder1", "watchlist_manager1"])
    server.run("apply", at=CLOSED)


@pytest.mark.parametrize("state", [
    {"Restarting": True}, {"Status": "created", "Running": False}, {"StartedAt": ""}, {"StartedAt": "0001-01-01T00:00:00Z"}, {"StartedAt": "2026-01-16T09:00:01Z"},
    {"StartedAt": "never"}, {"Status": "exited", "Running": False, "ExitCode": 137}, {"Status": None, "Running": False},
])
def test_a_container_whose_state_is_odd(lay, state):
    server = lay(changing(program("admin")))
    server.comes("inspect admin1", skip=1, times=300, then=lambda docker: docker.container("admin1")["State"].update(state))
    server.run("apply", at=OPEN)


@pytest.mark.parametrize("match, answer, code", [
    ("up -d", (1, "", "a first line\nError response from daemon: no space left on device\n"), 3), ("up -d", (17, "", ""), 3), ("pg_backup.sh now", (1, "said on its output\n", ""), 1),
    ("inspect admin1", (1, "[]", "Error: No such object: admin1\n"), 0), ("image inspect wata-base:0.61.0", (1, "", ""), 1), ("ps -a", (1, "", "Cannot connect to the Docker daemon\n"), 1),
    ("config --services", (1, "", "yaml: line 3\n"), 1), ("config --format", (1, "", "yaml: line 3\n"), 0), ("config --format", (0, "not JSON", ""), 0), ("manifest$", (1, "", "watactl: an error\nand its end\n"), 1),
    ("manifest$", (0, "not JSON", ""), 1), ("ps -a", (0, "", ""), 0), ("inspect [0-9a-f]{64}", (0, "[]", ""), 0), ("inspect [0-9a-f]{64}", (0, "", ""), 0),
    ("inspect [0-9a-f]{64}", (0, "{", ""), 1), ("top admin1", (0, "PID COMMAND\n\n  1   \n 12 -m src.backtest.run\n", ""), 0), ("psql", (0, "\n", ""), 0),
])
def test_docker_answers_wrongly_once(lay, match, answer, code):
    server = lay(changing(program("admin")))
    server.comes(match, answer=answer)
    done = server.run("apply", at=CLOSED)
    assert done.code == code
    server.run("status")
    server.run("apply")


def test_a_command_that_answers_what_is_no_text(lay):
    server = lay(changing(program("admin")))
    server.comes("ps -a", answer=(0, b"\xff\xfe\n", ""))
    assert server.run("status").code == 1
    server.comes("ps -a", answer=(0, "", ""))
    server.run("status")


# The way back.

def test_a_rollback_puts_the_last_apply_back(lay):
    server = lay(changing(program("web_server"), program("telegram"), program("admin")))
    assert server.run("rollback").wrong == "watadeploy: No apply to undo\n"
    server.run("apply", at=CLOSED)
    assert server.run("rollback", "telegram1", "trader1", "nobody").wrong == "watadeploy: Not moved by the last apply: nobody, trader1\n"
    assert server.run("rollback", "telegram1").made_again == ["telegram1"]
    done = server.run("rollback")
    assert done.made_again == ["web_server1", "admin1"] and not any("now" in call["words"] for call in done.calls)
    assert server.run("rollback").wrong == "watadeploy: The last apply is undone already: each container is on its image of before\n"
    assert {server.pins[pin(name)] for name in SERVICES} == {ON_OLD}


def test_a_rollback_held_back_is_not_said_done(lay):
    server = lay(changing(program("trader"), program("telegram")))
    server.run("apply", at=CLOSED)
    server.docker(positions="1")
    assert server.run("rollback", "trader1").code == 1 and server.step("trader1")["state"] == "held"
    assert server.run("rollback").code == 0 and moved(server) == {"trader1": "held", "telegram1": "ready"}
    assert server.run("rollback", "--force", at=OPEN).made_again == ["trader1"]


def test_a_rollback_after_an_apply_that_moved_nothing_it_can_undo(lay):
    server = lay(changing(program("web_server")))
    server.docker(crash=[image_id(NEW)])
    server.run("apply", at=CLOSED)
    assert server.run("rollback").wrong == "watadeploy: The last apply moved no container: there is nothing to undo\n"
    server.write(f"{BASE}/release/history.jsonl", 'odd\n{"kind": "apply", "steps": null}\n{"kind": "runtime"}\n\n')
    server.run("rollback")
    server.run("status")


# Commands that are cut short, and beside one another.

def test_one_apply_at_a_time_and_the_status_read_beside_it(lay):
    server = lay(changing(program("admin")))
    server.run("status", at=CLOSED)
    under_way = {"id": "5" * 16, "kind": "apply", "steps": [{"container": "admin1", "state": "starting"}], "started_at": "2026-01-16T20:00:00+00:00"}
    server.write(f"{BASE}/release/status/status.json", json.dumps({**server.status, "applying": under_way}))
    lock = open(server.path(f"{BASE}/release/.lock"), "w")
    fcntl.flock(lock, fcntl.LOCK_EX)
    for words in (("apply",), ("rollback",), ("full",), ("prune",)):
        assert server.run(*words).wrong == "watadeploy: Another apply is under way: one at a time\n"
    server.run("status")
    server.request()
    server.request("1" * 32, action="cleanup", version=..., containers=..., force=...)
    server.run("serve-requests")
    assert server.status["applying"]["kind"] == "apply"
    lock.close()
    server.run("status")
    assert server.status["applying"] is None and server.status["last"]["error"].startswith("cut short") and server.history[-1]["id"] == server.status["last"]["id"]


@pytest.mark.parametrize("words, match, skip, undone", [
    ("apply", "pg_backup.sh now", 0, True), ("full", "pg_backup.sh now", 0, True), ("apply", "up -d", 0, True), ("rollback", "up -d", 0, True), ("full", "up -d", 0, True),
    ("apply", "up -d", 0, False), ("apply", "inspect telegram1$", 3, False), ("full", "down", 0, False), ("apply", "up -d", 1, True), ("apply", "8082", 0, True), ("rollback", "8082", 0, False),
])
def test_a_command_stopped_by_hand_says_what_it_left(lay, words, match, skip, undone):
    words = tuple(words.split())
    server = lay(changing(program("admin"), program("telegram"), program("web_server")))
    if words == ("rollback",):
        server.run("apply", at=CLOSED)
    server.comes(match, skip=skip, signal="SIGINT", undone=undone)
    done = server.run(*words, at=CLOSED)
    if done.wrong:
        assert done.code == 3 and "stopped by hand" in done.wrong
    server.run("status")
    server.run(*words)


def test_a_command_in_the_background_of_a_script_hears_nothing_of_it(lay):
    server = lay(changing(program("admin")))
    server.comes("up -d", signal="SIGINT")
    assert server.run("apply", at=CLOSED, deaf=True).code == 0 and server.step("admin1")["state"] == "ready"


@pytest.mark.parametrize("words, match, skip, then", [
    ("apply", "up -d", 0, "status"), ("apply", "up -d", 0, "rollback"), ("apply", "8082", 0, "rollback"), ("apply", "8082", 0, "apply"), ("apply", "ps -a", 3, "apply"),
    ("full", "up -d", 0, "status"), ("full", "up -d", 0, "rollback"), ("full", "down", 0, "full"), ("full", "8082", 0, "apply"),
])
def test_a_command_that_was_killed_is_seen_and_the_next_puts_right_what_it_left(lay, words, match, skip, then):
    server = lay(changing(program("admin")))
    server.run("status", at=CLOSED)
    server.comes(match, skip=skip, signal="SIGKILL", undone=True)
    assert server.run(*words.split()).code == -9
    server.run(*then.split())
    server.run("status")
    assert server.status["applying"] is None


@pytest.mark.parametrize("words", [("apply",), ("full",), ("prune",)])
def test_a_connection_that_drops_ends_nothing_under_way(lay, words):
    server = lay(changing(program("admin"), program("web_server")))
    for match in ("up -d", "pg_backup.sh now", "image prune", "inspect admin1$"):
        server.comes(match, signal="SIGHUP")
    done = server.run(*words, at=CLOSED, closed=True)
    assert done.code == 0
    server.run("status", closed=True)
    server.comes("ps -a", signal="SIGHUP", undone=True)
    assert server.run("status").code == -1


# Every container stopped and started again.

def test_a_full_restart(lay):
    server = lay(changing(program("trader")))
    assert "Held back: " in server.run("full", at=OPEN).wrong
    done = server.run("full", at=CLOSED)
    assert done.code == 0 and set(moved(server).values()) == {"ready"} and server.pins[pin("telegram1", "RUNTIME")] == "go"
    assert {server.pins[pin(name)] for name in SERVICES} == {ON_NEW}
    assert server.run("rollback", "admin1").code == 0
    server.docker(mute=["trader1"], crash=["web_server1"], positions="2")
    assert server.run("full", "--force").code == 3 and moved(server)["trader1"] == "not_ready" and moved(server)["web_server1"] == "failed"
    server.run("status")


@pytest.mark.parametrize("match", ["pg_backup.sh now", "down", "up -d", "inspect admin1$"])
def test_a_full_restart_that_docker_refuses(lay, match):
    server = lay()
    server.comes(match, answer=(1, "", "Error response from daemon: a mount is denied\n"))
    server.run("full", at=CLOSED)
    server.run("status")
    server.run("full")


# What the console asks.

def test_a_request_of_the_console_is_taken_out_of_its_reach_then_applied(lay):
    server = lay(changing(program("admin"), program("telegram"), program("trader")))
    server.at = OPEN
    first, second = server.request("a" * 32, at=100), server.request("b" * 32, containers=["telegram1", "trader1"], asked_by="x" * 100, at=50)
    done = server.run("serve-requests")
    assert done.made_again == ["telegram1", "admin1"] and done.out.endswith("2 request(s) served\n")
    assert os.listdir(server.path(REQUESTS)) == [] and f"{BASE}/release/requests/{first}.json" in server.files
    assert [(one["id"], one["state"]) for one in server.status["requests"]] == [(first, "done"), (second, "done")]
    assert server.history[-1]["request"] == first and server.history[-1]["by"] == "admin (operator)"
    server.request("c" * 32, containers=["trader1"], force=True)
    assert server.run("serve-requests").made_again == ["trader1"]
    assert server.run("serve-requests").out == "0 request(s) served\n"


OUT_OF_BOUNDS = [
    {"version": OLD}, {"version": None}, {"version": 5}, {"version": ...}, {"id": "b" * 32}, {"id": ...}, {"asked_at": "2026-01-16T20:00:00+00:00"}, {"asked_at": ...}, {"asked_at": 5},
    {"asked_at": "now"}, {"asked_at": "2026-01-16T21:50:00Z"}, {"asked_at": "2026-01-16T21:49:59Z"}, {"asked_at": "2026-01-16T22:10:00.000001"}, {"containers": []}, {"containers": ["trader1"]},
    {"containers": ["nobody", "admin1", "trader1"]}, {"containers": "admin1"}, {"containers": ["admin1"] * 21}, {"containers": ["admin1"] * 20}, {"containers": ["admin1", 5]}, {"containers": ...},
    {"force": "yes"}, {"force": 1}, {"force": None}, {"force": ...}, {"action": "restart"}, {"action": None}, {"action": "apply"}, {"image": "wata-base:latest"}, {"asked_by": None}, {"asked_by": 5},
    {"asked_by": ["x", None, 1.5]}, {"asked_by": "é\n\u2028"}, {"action": "cleanup"}, {"action": "cleanup", "version": ..., "containers": ..., "force": ...},
    {"action": "cleanup", "version": ..., "containers": ..., "force": ..., "asked_at": "2026-01-15T20:00:00Z"}, {"action": "cleanup", "version": ..., "containers": ..., "force": ..., "asked_by": ...},
]


@pytest.mark.parametrize("some", range(6))
def test_a_request_out_of_bounds_is_refused_and_said(lay, some):
    server = lay(changing(program("admin")))
    for number, changes in enumerate(OUT_OF_BOUNDS[some::6]):
        name = f"{number:032x}"
        server.request(name, **{"id": name, **changes})
        server.run("serve-requests")
        assert server.status["requests"][0]["id"] == name


def test_what_is_no_request_is_never_followed(lay):
    made = changing(program("admin"))
    made.files[f"{BASE}/outside/secret.json"] = '{"id": "x"}'
    made.files |= {f"{REQUESTS}/{name}": text for name, text in {
        "notes.txt": "mine", f"{'A' * 32}.json": "{}", f"{'a' * 31}.json": "{}", f"{'1' * 32}.json": "[]", f"{'2' * 32}.json": "{", f"{'3' * 32}.json": b"\xff", f"{'4' * 32}.json": " " * 4097,
        f"{'5' * 32}.json": "\ufeff{}", f"{'6' * 32}.json": '{"id": NaN}', f"{'7' * 32}.json": "null", f"{'8' * 32}.json": '{"id": "' + "8" * 32 + '", "id": 5}', f"{'9' * 32}.JSON": "{}"}.items()}
    made.links = {f"{REQUESTS}/{'c' * 32}.json": "<server>/app/wata/outside/secret.json", f"{REQUESTS}/a-link": "<server>/app/wata/outside/secret.json", f"{REQUESTS}/{'d' * 32}.json": "nowhere"}
    made.folders, made.pipes = [f"{REQUESTS}/{'e' * 32}.json", f"{REQUESTS}/a-folder"], [f"{REQUESTS}/{'f' * 32}.json", f"{REQUESTS}/a-pipe"]
    server = lay(made)
    for number, name in enumerate(sorted(os.listdir(server.path(REQUESTS)))):
        os.utime(server.path(f"{REQUESTS}/{name}"), (1000 + number, 1000 + number), follow_symlinks=False)
    server.run("serve-requests", at=CLOSED)
    assert f"{BASE}/outside/secret.json" in server.files and f"{REQUESTS}/{'e' * 32}.json" in server.files and f"{REQUESTS}/notes.txt" not in server.files
    assert {one["detail"] for one in server.status["requests"]} == {"not a request", "its id is not its file's name"}
    server.run("serve-requests")


@pytest.mark.parametrize("replaced", ["requests", "deploy", "admin", "lib", "var"])
@pytest.mark.parametrize("how", ["link", "file", "pipe", "absent"])
def test_a_requests_folder_that_is_no_plain_folder_is_never_entered(lay, replaced, how):
    made = Made()
    path = REQUESTS[:REQUESTS.index(f"/{replaced}") + len(replaced) + 1]
    made.files[f"{BASE}/other{REQUESTS.removeprefix(path)}/{'0' * 32}.json"] = "{}"
    if how == "link":
        made.links[path] = "<server>/app/wata/other"
    elif how == "file":
        made.files[path] = ""
    elif how == "pipe":
        made.pipes = [path]
    done = lay(made).run("serve-requests")
    assert done.code == 0 and done.out.endswith("0 request(s) served\n") and done.calls == []


def test_the_requests_kept_are_the_last_fifty(lay):
    made = Made()
    made.files |= {f"{BASE}/release/requests/{number:032x}.json": "{}" for number in range(60)}
    server = lay(made)
    for number in range(60):
        at = 1000 + number * 7 % 60  # each its own moment, in another order than their names'
        os.utime(server.path(f"{BASE}/release/requests/{number:032x}.json"), (at, at))
    server.write(f"{REQUESTS}/x", "")
    server.run("serve-requests")
    assert sum(name.startswith(f"{BASE}/release/requests/") for name in server.files) == 50


def test_a_request_that_fails_on_the_way_is_said_and_the_next_served(lay):
    server = lay(changing(program("admin")))
    server.at = CLOSED
    for number, (match, answer) in enumerate([("inspect [0-9a-f]{64}", (0, "{", "")), ("up -d", (1, "", "no space left\n")), ("ps -a", (1, "", "no daemon\n")), ("pg_backup.sh now", (1, "", "disk full\n"))]):
        server.comes(match, answer=answer)
        server.request(f"{number:032x}")
        server.request(f"{number + 100:032x}")
        server.run("serve-requests")


# Keeping the server in order.

def test_the_first_pins_are_what_runs_so_that_nothing_is_made_again(lay):
    made = Made()
    made.pins, images = None, made.docker["images"]
    del images[ON_OLD]
    images["wata-base:latest"] = {"Id": image_id(OLD), "Config": images[ON_NEW]["Config"]}
    images["wata-wata-backup"] = images.pop(f"wata-backup:{OLD}")
    made.container("telegram1")["Image"], made.container("web_server1")["Image"] = "sha256:" + "a" * 64, "sha256:" + "b" * 64
    made.docker["manifests"] |= {"sha256:" + "a" * 64: made.image(NEW), "sha256:" + "b" * 64: {**made.image(OLD), "version": None}}
    images |= {"one": {"Id": "sha256:" + "a" * 64}, "other": {"Id": "sha256:" + "b" * 64}}
    made.gone("price_recorder1")
    server = lay(made)
    server.run("bootstrap", at=OPEN)
    assert server.pins[pin("trader1")] == ON_OLD and server.pins[pin("telegram1")] == f"{ON_NEW}-{'a' * 12}" and server.pins[pin("web_server1")] == "wata-base:unknown"
    assert server.pins[pin("price_recorder1")] == ON_NEW and server.pins[pin(BACKUPS)].startswith("wata-backup:before-")
    before = server.pins
    server.run("bootstrap")
    assert server.pins == before
    server.run("plan")
    server.run("apply", at=CLOSED)
    server.run("prune")


def test_every_image_in_use_is_asked_whether_it_takes_the_configuration(lay):
    made = Made()
    made.runs("telegram1", NEW)
    made.runs("trader1", "0.58.0")
    made.container("admin1")["Config"]["Image"], made.container("scheduler1")["Config"]["Image"] = "by-hand", None
    server = lay(made)
    assert server.run("check-config").code == 0
    server.docker(refuses={ON_NEW: "REFUSED trade.rules: " + "é" * 400, "wata-base:0.58.0": "  \n", ON_OLD: "REFUSED \n\n"})
    assert server.run("check-config").code == 1
    server.comes("run --rm --network", times=2, answer=(0, "REFUSED but gone well\n", ""))
    server.comes("run --rm --network", answer=(137, "ACCEPTED\n", ""))
    server.run("check-config")


def test_the_checks_of_an_image(lay):
    server = lay()
    assert server.run("check-image", NEW).code == 0
    server.docker(fails=[f"wata-base:{NEXT}"])
    assert server.run("check-image", NEXT).code == 1
    for name in ("latest", "0.61", "../0.61.0", "", "0.61.0-x"):
        server.run("check-image", name)


def test_older_releases_go_but_those_still_named(lay):
    made = Made()
    for version in ("0.52.2", "0.9.10", "0.10.0"):
        made._release(version)
        made.docker["images"] |= {f"wata-base:{version}": {"Id": image_id(version)}, f"wata-backup:{version}": {"Id": image_id(version)}}
    made.container("postgres1")["Config"]["Labels"]["com.docker.compose.project.config_files"] = "<server>/app/wata/0.10.0/deploy/docker-compose.yml,<server>/app/wata/0.10.0/deploy/other.yml"
    made.files[f"{BASE}/0.1.0/no-release"], made.files[f"{BASE}/0.52.1/deep/er/file"] = "", ""
    made.files |= {f"tmp/{name}": "" for name in ("wata_app_v0.60.0.zip", "wata_app_v1.zip", "other")}
    made.folders = ["tmp/wata_app_v0.61.0.zip"]
    server = lay(made)
    server.run("status")
    assert server.status["prunable"] == ["0.52.2", "0.52.1", "0.9.10"]
    done = server.run("prune")
    assert done.out.startswith("Removed: 0.52.2, 0.52.1, 0.9.10\n") and server.status["prunable"] == [] and server.files["tmp"] == "other wata_app_v0.61.0.zip wata_app_v1.zip"
    assert done.out.endswith("untagged images: 0.0 MB\nGiven back, build cache: 902.6 MB\n")
    for keep in ("1", "0", "-1", "99"):
        server.run("prune", "--keep", keep)


def test_a_release_that_a_rollback_needs_is_kept_while_its_image_is_there(lay):
    server = lay(changing(program("admin"), program("telegram")))
    server.run("apply", at=CLOSED)
    # A change of language, which the releases before 1.2.0 wrote there, takes no apply's place among the last five.
    switched = json.dumps({"kind": "runtime", "steps": [{"container": "web_server1", "before": f"wata-base:{OLDER[1]}", "after": f"wata-base:{OLDER[1]}", "state": "ready"}]})
    server.write(f"{BASE}/release/history.jsonl", server.text("release/history.jsonl") + f"{switched}\n" * 6)
    server.run("prune", "--keep", "1")
    assert {one["version"]: one["why"] for one in server.status["kept"]}[OLD] == ["newest", "pinned", "created", "rollback"]
    server.stand_in.known["images"].pop(ON_OLD)
    server.run("status")


@pytest.mark.parametrize("match, answer", [
    ("image prune", (1, "", "a prune operation is already running\n")), ("builder prune", (1, "", "")), ("builder prune", (0, "nothing said", "")), ("image prune", (0, "Total reclaimed space: 1.5GiB\n", "")),
    ("builder prune", (0, "Total:\t0B\n", "")), ("ps -a", (1, "", "no daemon\n")), ("image rm", (1, "", "conflict: unable to delete\n")),
])
def test_one_part_of_a_cleanup_that_fails_leaves_the_others_done(lay, match, answer):
    server = lay()
    server.comes(match, answer=answer)
    server.run("prune")
    server.request("1" * 32, action="cleanup", version=..., containers=..., force=...)
    server.comes(match, answer=answer)
    server.run("serve-requests")


# What a release changes besides its code.

def test_what_differs_besides_the_code(lay):
    made = Made()
    manifest = made.image(NEW)
    manifest["platform"] |= {"go_digest": "another", "node": None}
    manifest["containers"]["admin1"]["go"] |= {"libraries": "others", "distributions": {"golang.org/x/net": "v0.41.0", "golang.org/x/text": "v0.30.0"}}
    manifest["containers"]["trader1"] = None
    del manifest["containers"]["scheduler1"]
    made.docker["definitions"][NEW]["telegram1"]["environment"] = {"A": "2"}
    made.docker["definitions"][NEW]["telegram1"] |= {"mem_limit": "512M", "image": "y", "depends_on": {}}
    made.docker["definitions"][NEW]["postgres1"] |= {"image": "postgres:17", "depends_on": {}}
    del made.docker["definitions"][NEW]["web_server1"]
    made.container("ta_engine1")["Config"]["Labels"]["com.docker.compose.project.config_files"] = "/gone/docker-compose.yml"
    made.container("capital_feed1")["Config"]["Labels"]["com.docker.compose.project.config_files"] = ""
    server = lay(made)
    server.run("plan", at=CLOSED)
    assert server.planned("telegram1")["kind"] == "change" and server.planned("postgres1")["kind"] == "infrastructure"
    server.run("plan", "--platform")
    server.run("apply")
    server.run("apply", "--platform", "--services", "web_server1,service_control1,nobody")
    server.run("full", at=CLOSED)


def test_an_images_own_settings_and_an_image_that_is_gone(lay):
    made = Made()
    made.docker["images"][ON_NEW]["Config"]["Env"] = ["PATH=/usr/bin", "TZ=UTC"]
    server = lay(made)
    server.run("plan", at=CLOSED)
    server.run("apply", "--services", "admin1")
    server.stand_in.known["images"].pop(ON_OLD)
    server.run("plan")


def test_containers_of_a_profile_that_is_off_and_ones_that_are_not_there(lay):
    made = changing(program("capital_feed"), program("telegram"))
    made.docker["services"] = [name for name in made.docker["services"] if name not in ("capital_feed1", "ta_engine1")]
    for name in ("capital_feed1", "ta_engine1", "telegram1", BACKUPS):
        made.gone(name)
    made.container("web_server1")["Config"]["Labels"]["com.docker.compose.oneoff"] = "True"
    made.container("admin1")["Config"]["Labels"] = None
    made.container("trader1")["Config"]["Env"] = None
    server = lay(made)
    server.run("status", at=CLOSED)
    server.run("apply")
    made.docker["containers"] = []
    server = lay(made)
    server.run("status")
    server.run("apply")


def test_the_projects_name_is_the_one_of_the_env_file(lay):
    made = changing(program("admin"))
    made.docker["project"] = "wata"
    made.files[f"{BASE}/.env"] = "  COMPOSE_PROJECT_NAME = 'other' \nCOMPOSE_PROJECT_NAME=\"wata\"\n1X=2\nADMIN = \n"
    server = lay(made)
    assert "admin1" in server.run("plan").out
    made.files[f"{BASE}/.env"] = None
    server = lay(made)
    server.run("plan")


@pytest.mark.parametrize("named", [None, "0.61", "0.99.0", "", "0.61.0 0.62.0", "\t0.61.0 \n\n"])
def test_a_server_whose_newest_release_is_not_clear(lay, named):
    made = changing(program("admin"))
    made.newest = named
    server = lay(made)
    for words in (("status",), ("apply",), ("rollback",), ("full",), ("check-config",), ("bootstrap",), ("prune",),
                  ("serve-requests",)):
        server.run(*words, at=CLOSED)


def test_pins_that_somebody_wrote_by_hand(lay):
    made = changing(program("admin"))
    made.pins |= {pin("admin1"): "wata-base:0.58.0-abc", pin("trader1"): "", pin("scheduler1"): "elsewhere/wata-base", "  WATA_IMAGE_X ": " y=z ", "": "nothing", "WATA_RUNTIME_BACKTESTS": "rust"}
    del made.pins[pin("telegram1")]
    server = lay(made)
    server.run("status", at=CLOSED)
    server.run("apply")
    server.run("rollback")
    server.run("prune", "--keep", "1")


def test_a_manifest_kept_is_read_and_one_that_is_spoilt_is_made_again(lay):
    server = lay(changing(program("admin")))

    def asked(done) -> list[str]:
        """The images that were asked what they run."""
        return [call["words"][-2] for call in done.calls if call["words"][-1] == "manifest"]

    assert sorted(asked(server.run("plan", at=CLOSED))) == sorted(map(image_id, (OLD, NEW))) and asked(server.run("plan")) == []
    server.write(f"{BASE}/release/manifests/{image_id(NEW)[7:]}.json", "{")
    assert asked(server.run("plan")) == [image_id(NEW)]
    server.write(f"{BASE}/release/status/status.json", "[")
    server.run("status")
    server.write(f"{BASE}/release/status/status.json", "")
    server.run("check-config")


# The command's own words.

def test_every_command_says_how_it_is_used(lay):
    server, commands = lay(), ("status", "plan", "apply", "rollback", "full", "check-config", "check-image", "serve-requests", "bootstrap", "prune")
    for words in ([], ["-h"], ["--help"], ["nothing"], ["--json"], ["--nothing", "status"], ["status", "--json"], ["plan", "--services"], ["plan", "--json"], ["apply", "--by"], ["rollback", "--no-dump"],
                  ["full", "x"], ["check-image"], ["check-image", "1", "2"], ["prune", "--keep", "x"], ["prune", "--keep"], ["prune", "3"], ["--js"], ["stat"]):
        assert server.run(*words).code in (0, 2)
    for command in commands:
        assert server.run(command, "--help").out.startswith(f"usage: watadeploy {command}")
        assert server.run(command, "--nothing").code == 2


@pytest.mark.parametrize("words", [
    ("--json", "plan"), ("--json", "status"), ("--json", "apply"), ("--js", "apply", "--serv", "admin1", "--by", "a person"), ("apply", "--services=admin1,telegram1", "--by="), ("apply", "--services", ""),
    ("plan", "--force", "--services", "nobody"), ("plan", "--services", " , "), ("--json", "apply", "--services", "nobody"), ("--json", "rollback"), ("prune", "--keep=2"), ("prune", "--ke", "02"),
])
def test_how_a_command_may_be_written(lay, words):
    server = lay(changing(program("admin"), program("telegram")))
    server.run(*words, at=CLOSED)


def test_a_server_without_docker(lay):
    server = lay()
    server.stand_in.environment["WATA_DOCKER"] = "/nonexistent/docker"
    for words in (("status",), ("apply",), ("full",), ("check-config",), ("prune",), ("bootstrap",)):
        server.run(*words)


# The releases before 1.2.0, whose images hold each service in Python too.

def test_a_release_without_python_moves_every_container_and_a_rollback_brings_each_back(lay):
    made = Made()
    made.held_python(OLD, *OLDER)
    server = lay(made)
    assert server.run("check-image", NEW, at=OPEN).code == 0
    server.run("plan")
    assert {server.planned(name)["when"] for name in SERVICES} == {"pending"}  # each was started by one script, which is no more
    done = server.run("apply", at=CLOSED)
    assert done.code == 0 and sorted(done.made_again) == sorted(SERVICES) and done.made_again[-1] == "admin1"
    assert {server.pins[pin(name, "RUNTIME")] for name in SERVICES} == {"go"}
    assert server.run("rollback").code == 0 and {server.pins[pin(name)] for name in SERVICES} == {ON_OLD}
    assert all(server.stand_in.container(name)["Config"]["Env"][1:] == [HOLDS_PYTHON, "WATA_RUNTIME=go"] for name in SERVICES)
    server.docker(crash=["trader1"])
    assert server.run("apply").code == 3 and server.step("trader1")["state"] == "rolled_back" and server.pins[pin("admin1")] == ON_OLD


def test_the_last_release_that_holds_python_stays_when_the_others_go(lay):
    made = Made()
    made.held_python(*OLDER)
    server = lay(made)
    server.run("prune", "--keep", "1")
    kept = {one["version"]: one["why"] for one in server.status["kept"]}
    assert kept[OLDER[0]] == ["newest", "python"] and OLDER[1] not in server.status["installed"]


def test_a_container_that_runs_python_keeps_a_release_without_it_from_being_the_newest(lay):
    """The install stops there, before it changes anything. The Python would go on, and the container come back in Go."""
    made = Made()
    made.held_python(OLD)
    made.container("trader1")["Config"]["Env"][-1] = "WATA_RUNTIME=python"
    done = lay(made).run("check-image", NEW)
    assert done.code == 1 and "trader1 still runs Python" in done.wrong and "watadeploy runtime trader1 go" in done.wrong
    assert not any("check-image" in call["words"] for call in done.calls)


# Any server, any commands.

def drawn(rng: random.Random) -> Made:
    made = Made()
    releases, files = (OLD, OLD, NEW, *OLDER), [RULES, CHILD, *map(program, SERVICES.values())]
    if rng.random() < 0.3:
        made.held_python(OLD, *OLDER)
    made.changes(*rng.sample(files, rng.randint(0, 6)))
    if rng.random() < 0.3:
        made.newer(*rng.sample(files, rng.randint(0, 3)))
    for name in SERVICES:
        if rng.random() < 0.3:
            made.runs(name, rng.choice(releases))
        if rng.random() < 0.04:
            made.gone(name)
        elif rng.random() < 0.05:
            made.container(name)["State"].update(Running=False, Status="exited", ExitCode=rng.randint(0, 255))
        if rng.random() < 0.05:
            made.docker["definitions"][made.newest][name][rng.choice(("command", "environment", "image", "volumes"))] = "changed"
        if rng.random() < 0.05:
            del made.pins[pin(name, "RUNTIME")]
    if rng.random() < 0.2:
        made.files[RULE_FILE] = json.dumps({"rules": [{"mode": rng.choice(("live", "shadow"))}]})
    if rng.random() < 0.2:
        made.files[f"{CONVERSATIONS}/c/meta.json"] = json.dumps({"status": rng.choice(("running", "idle"))})
    if rng.random() < 0.3:
        made.config = config(trading_start_hour=rng.randint(0, 9), trading_end_hour=rng.randint(10, 24), **rng.choice(({}, {"timezone": "Europe/Paris"}, {"close_position_time": "15:55"})))
    known, everyone = made.docker, [*SERVICES, BACKUPS]
    known["crash"] = rng.sample([*everyone, image_id(NEW), image_id(OLD)], rng.choice((0, 0, 0, 1, 3)))
    known["mute"] = rng.sample(everyone, rng.choice((0, 0, 1, 3)))
    known["positions"] = rng.choice(("0", "0", "0", "2", ""))
    known["top"]["admin1"] += rng.choice(([], [], [], ["/app/bin/wata-backtest"], ["-m src.research.study"], ["/app/bin/wata-turbo-model calibrate"]))
    return made


def commands(rng: random.Random, server: Server):
    """A command, and what it is given."""
    some = rng.sample([*SERVICES, BACKUPS], rng.randint(1, 4))
    kind = rng.choice(("apply", "apply", "apply", "rollback", "rollback", "full", "prune", "status", "serve-requests", "check-config", "check-image"))
    force = ["--force"] if rng.random() < 0.4 else []
    match kind:
        case "apply":
            return [kind, *force, *(["--services", ",".join(some)] if rng.random() < 0.3 else []), *(["--platform"] if rng.random() < 0.2 else []), *(["--no-dump"] if rng.random() < 0.3 else [])]
        case "rollback":
            return [kind, *force, *(some if rng.random() < 0.3 else [])]
        case "full":
            return [kind, *force]
        case "check-image":
            return [kind, rng.choice((OLD, NEW, NEXT))]
        case "serve-requests":
            server.request(f"{rng.getrandbits(128):032x}", containers=some, force=bool(force), version=server.status.get("newest", NEW) if f"{BASE}/release/status/status.json" in server.files else NEW)
    return [kind]


@pytest.mark.parametrize("draw", range(12 * DRAWS))
def test_any_commands_on_any_server(lay, draw):
    rng = random.Random(f"{SEED} {draw}")
    server = lay(drawn(rng))
    for _ in range(rng.randint(2, 5)):
        at = rng.choice((OPEN, CLOSED, CLOSED, CLOSED, HOLIDAY, rng.randint(OPEN, OPEN + 7 * 86400)))
        server.at = at
        words = commands(rng, server)
        if rng.random() < 0.4:
            match = rng.choice(("", "", "", "inspect", "compose", "up -d", "psql", "image inspect", "pg_backup.sh now"))
            wrong = rng.choice(({"signal": "SIGINT", "undone": True}, {"signal": "SIGINT"}, {"signal": "SIGKILL", "undone": True}, {"answer": (1, "", "Error: one of Docker's\n")}, {"answer": (1, "", "")}, {"answer": (0, "", "")}))
            server.comes(match, skip=rng.choice((0, 1, 3, 10, 20, 35, 50, 80)), times=rng.choice((1, 1, 1, 2)), **wrong)
        server.run(*words, at=at)
        server.docker_is_well()
    server.run("status")
