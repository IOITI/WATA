"""
The Claude Desktop skill "WATA backtest optimizer" (skills/wata-backtest-optimizer) held to WATA's code: Claude reads
it far from this repository, with the MCP tools alone, so that a tool renamed, a setting gone or a check moved would
leave it wrong in silence. Its shape is what Claude accepts of a skill, its guardrails are the operator's words, and
its examples go through the checks the server makes.
"""

import asyncio
import json
import re
from datetime import date
from pathlib import Path

import pytest
import yaml

from src.admin import agent_memory, edge_watch, market_day_notes, run_verdict
from src.admin.mcp_server.server import build_server
from src.admin.mcp_server.tools import backtests as backtest_tools
from src.admin.mcp_server.tools import day_map as day_map_tools
from src.admin.research_queue import checked_item
from src.backtest import rules as backtest_rules
from src.backtest.figures import trade_figures
from src.backtest.robustness import ANNUALISED_FROM_DAYS
from src.backtest.settings import FIELDS, BacktestSettings
from src.research.experiments import checked_criteria, checked_days
from src.trade import day_breakers
from tests.test_admin_backtests import config, cross_id, scripts  # noqa: F401 (fixtures)
from tests.test_mcp_tools_read import SUMMARY, TRADES, answer, finished_run, journal, research  # noqa: F401 (fixtures)

SKILL = Path("skills/wata-backtest-optimizer")
MAIN = SKILL / "SKILL.md"
REFERENCES = sorted((SKILL / "references").glob("*.md"))
TODAY = date(2026, 12, 22)

# What the operator asked to be written into the skill, word for word.
GUARDRAILS = (
    "The brief's constraints are hard limits: no other date range, no forbidden data source or modelled turbos, no "
    "change to fixed settings, no forbidden method, no backtest beyond the budget or after the deadline. If a "
    "constraint blocks the goal, say so; never bend it.",
    "Propose, don't apply: no `rule_set_reference`, `rule_shadow_*`, `lockbox_set`, or `lockbox_final` runs without my "
    "explicit yes in the chat.",
    "Never delete anything (`backtest_remove`, `pine_delete`). New Pine versions via `pine_save` are allowed; always "
    "say which version was created and what changed.",
    'Never report a configuration as "working" if it only wins on the days that motivated it, sits on a peak among '
    "worse neighbours, or doesn't beat random entries.",
    '"The goal isn\'t reachable without overfitting" is a valid, reportable outcome.',
    "My own runs have priority: keep parallel runs few, poll with `backtest_wait`.",
    "Day-type map: choosing a configuration per day type is itself a selection that can overfit. A mapping stays a "
    "hypothesis until it rests on enough days of that type and holds on days that weren't used to pick it; always show "
    "the day count.",
    "Memory: never edit or delete an entry I locked; never delete any entry; never write a `preference` on my behalf "
    "unless I stated it in the conversation; a `finding` cites its experiment and the evidence it rests on, never a "
    "hunch.",
)
# What the operator says to start it, in French and in English.
SAID = (
    "analyse ce backtest", "optimise ce backtest", "voici une research task",
    "pourquoi ce jour n'atteint pas l'objectif", "réduis les drawdowns de ce backtest", "itère sur ce backtest",
    "fais le bilan de tes conclusions", "review your conclusions",
)
# Names that begin as a tool's do and are an argument, or a field of an answer.
NOT_TOOLS = {"lockbox_final", "task_id", "day_percent", "day_type", "a_task_may_ask"}
SETTING = {entry.name for entry in FIELDS}
# The caps of the day, by the names a refused signal gives them.
CAPS = {backtest_rules.DAY_PROFIT, backtest_rules.DAY_LOSS, backtest_rules.MAX_TRADES, backtest_rules.COOLDOWN,
        day_breakers.LOSS_STREAK, day_breakers.DAY_DRAWDOWN}
# Settings of a run that no request changes, named as such.
NOT_CHANGED = {"confidence_bands", "time_periods", "closed_dates"}


def text_of(path: Path) -> str:
    return path.read_text(encoding="utf-8")


def frontmatter() -> tuple[dict, str, str]:
    """The skill's frontmatter as Claude reads it, its raw text, and the body under it."""
    _, raw, body = text_of(MAIN).split("---\n", 2)
    return yaml.safe_load(raw), raw, body


def whole() -> dict[str, str]:
    return {path.name: text_of(path) for path in (MAIN, *REFERENCES)}


def table_under(text: str, heading: str) -> list[list[str]]:
    """The rows of the first table under a heading, its cells stripped, without its header."""
    after = text.split(heading, 1)[1].splitlines()
    rows = []
    for line in after:
        if line.startswith("|"):
            rows.append([cell.strip() for cell in line.strip("|").split("|")])
        elif rows:
            break
    return rows[2:]


def examples(text: str) -> list:
    """The JSON blocks of a file."""
    return [json.loads(block) for block in re.findall(r"```json\n(.*?)```", text, re.S)]


@pytest.fixture
def tools(research):  # noqa: F811
    listed = asyncio.run(build_server(research).list_tools())
    return {tool.name: tool for tool in listed}


# ── what Claude accepts of a skill ──


def test_the_frontmatter_is_one_claude_accepts():
    fields, raw, body = frontmatter()

    assert set(fields) == {"name", "description"}
    assert fields["name"] == SKILL.name and re.fullmatch(r"[a-z0-9]+(-[a-z0-9]+)*", fields["name"])
    assert len(fields["name"]) <= 64 and not re.search("anthropic|claude", fields["name"])
    assert 0 < len(fields["description"]) <= 1024 and not re.search(r"[<>]", fields["description"])
    # One line, read whole by the simplest of parsers too.
    assert f"description: {fields['description']}\n" in raw
    assert body.strip()


@pytest.mark.parametrize("words", SAID)
def test_the_description_says_when_to_use_it_in_both_languages(words):
    assert words in frontmatter()[0]["description"]


def test_it_holds_instructions_alone_and_reads_a_part_at_a_time():
    files = [path for path in SKILL.rglob("*") if path.is_file() and path.name != ".DS_Store"]
    body = frontmatter()[2]

    assert sorted(files) == sorted([MAIN, *REFERENCES])
    assert body.count("\n") < 500 and len(body) < 20_000
    for path in REFERENCES:
        text = text_of(path)
        assert len(text) < 12_000, path
        if text.count("\n") > 100:
            assert "## Contents" in text, path


def test_a_file_with_contents_lists_its_parts():
    for path in REFERENCES:
        text = text_of(path)
        if "## Contents" not in text:
            continue
        listed = re.findall(r"^(\d+)\. (.+)$", text.split("## Contents", 1)[1].split("\n## ", 1)[0], re.M)
        written = re.findall(r"^## (\d+)\. (.+)$", text, re.M)
        assert listed == written, path


def test_every_reference_is_told_when_to_be_read_and_every_link_leads_somewhere():
    body = frontmatter()[2]
    told = {re.search(r"\((references/[a-z-]+\.md)\)", row[0]).group(1) for row in table_under(body, "## References")}

    assert told == {f"references/{path.name}" for path in REFERENCES}
    for path in (MAIN, *REFERENCES):
        for link in re.findall(r"\]\(([^)#]+)\)", text_of(path)):
            assert (path.parent / link).is_file(), (path, link)


# ── the operator's words ──


@pytest.mark.parametrize("guardrail", GUARDRAILS, ids=lambda text: text[:30])
def test_the_operators_guardrails_stand_word_for_word(guardrail):
    assert f"\n- {guardrail}\n" in text_of(MAIN)


def test_it_never_asks_for_a_table_a_chat_cannot_hold():
    for name, text in whole().items():
        assert not re.search(r'format\s*=\s*"?csv', text), name


# ── the tools it names ──


def test_every_tool_it_names_is_one_the_endpoint_offers(tools):
    families, named = {name.split("_")[0] for name in tools}, set()
    for name, text in whole().items():
        for said in re.findall(r"`([a-z]+(?:_[a-z]+)*)(?:\(|`)", text):
            if said in tools:
                named.add(said)
            elif "_" in said and said.split("_")[0] in families:
                assert said in NOT_TOOLS | SETTING | CAPS | set(run_verdict.CRITERIA_FIGURES), (name, said)
    # The tools a session of it goes through, from the brief to the report.
    assert len(named) > 40


def test_every_argument_it_gives_a_tool_is_one_of_its_own(tools):
    calls = 0
    for name, text in whole().items():
        for tool, given in re.findall(r"`([a-z_]+)\(([^`]*)\)`", text):
            if tool not in tools:
                continue
            known = set(tools[tool].input_schema.get("properties", {}))
            for argument in re.findall(r"\b([a-z_]+)=", given):
                calls += 1
                assert argument in known, (name, tool, argument)
    assert calls > 15


def test_every_tool_that_writes_has_its_rule(tools):
    ruled = set()
    for row in table_under(text_of(MAIN), "## What each writing tool may do"):
        assert row[1], row
        ruled |= set(re.findall(r"`([a-z_]+)`", row[0]))

    assert ruled == {name for name, tool in tools.items() if not tool.annotations.read_only_hint}


def test_the_parts_it_reads_exist():
    parts = {
        "backtest_result": backtest_tools.PARTS, "day_map": day_map_tools.PARTS,
        "task_get": ("task", "notes", "requests", "brief"), "backtest_derive": backtest_tools.DERIVED,
    }
    read = 0
    for name, text in whole().items():
        for tool, said in re.findall(r"`([a-z_]+)(?:\([^`]*\))?` (?:part|kind) `([a-z_]+)`", text):
            read += 1
            assert said in parts[tool], (name, tool, said)
        for tool, said in re.findall(r"`([a-z_]+)\([^`]*part=\"([a-z_]+)\"", text):
            read += 1
            assert said in parts[tool], (name, tool, said)
    assert read > 15


# ── the words WATA has for things ──


def test_the_settings_it_names_are_a_backtests():
    text = text_of(SKILL / "references" / "trial.md")
    assert NOT_CHANGED <= set(BacktestSettings.__dataclass_fields__) - SETTING
    assert NOT_CHANGED <= set(re.findall(r"`([a-z_]+)`", text))

    levers = set()
    for row in table_under(text_of(SKILL / "references" / "diagnosis.md"), "## 4. Causes"):
        levers |= set(re.findall(r"`([a-z_]+)`", row[2]))
    assert len(levers) > 8 and levers <= SETTING, levers - SETTING


def test_it_knows_every_cap_of_the_day():
    said = text_of(SKILL / "references" / "diagnosis.md").split("**Caps hit.**", 1)[1].split("\n", 1)[0]
    assert set(re.findall(r"`([a-z_]+)`", said.split("in `rule`:", 1)[1])) == CAPS


def test_the_causes_are_the_day_maps():
    rows = table_under(text_of(SKILL / "references" / "diagnosis.md"), "## 4. Causes")
    assert tuple(row[0].strip("`") for row in rows) == market_day_notes.CAUSES == day_map_tools.CAUSES


def test_the_bar_is_the_one_wata_judges_by():
    rows = {row[0].strip("`"): row[1] for row in
            table_under(text_of(SKILL / "references" / "robustness.md"), "## 1. The bar")}
    source = Path("src/admin/run_verdict.py").read_text(encoding="utf-8")
    checks = set(re.findall(r'_check\(\s*"([a-z-]+)"', source))
    sweeps = {"held-out", "plateau", "overfitting", "deflated"}

    assert set(rows) == checks - sweeps
    text = text_of(SKILL / "references" / "robustness.md")
    assert all(f"`{check}`" in text for check in sweeps)
    assert f"{run_verdict.MIN_TRADES} trades and {run_verdict.MIN_DAYS} days" in rows["sample"]
    assert rows["data"].startswith(f"{run_verdict.MAX_PRICED_OFF_QUOTES} %")
    assert f"{run_verdict.MIN_BEATEN} %" in rows["random"]
    assert f"a t of {run_verdict.EDGE_T}" in rows["edge"] and f"{run_verdict.EDGE_BEATEN} %" in rows["edge"]
    assert f"{run_verdict.MIN_DEFLATED_SHARPE:.0%}".replace("%", " %") in rows["family"]
    assert f"a probability of {run_verdict.MAX_OVERFITTING} at most" in text


def test_a_review_covers_every_verdict_and_writes_a_status_the_memory_takes():
    rows = table_under(text_of(SKILL / "references" / "review.md"), "## 4. Classify")
    verdicts = {said for row in rows for said in re.findall(r"`([a-z_]+)`", row[2])}

    assert [row[1].strip("`") for row in rows] == list(agent_memory.REVIEWS)
    assert verdicts == {
        edge_watch.TOO_EARLY, edge_watch.NO_MODEL, edge_watch.NO_EDGE, edge_watch.BROKEN, edge_watch.WATCH,
        edge_watch.BETTER_THAN_EXPECTED, edge_watch.AS_EXPECTED,
    }


def test_the_answers_a_review_reads_hold_what_it_looks_for(tmp_path, research, scripts):  # noqa: F811
    text = text_of(SKILL / "references" / "review.md")
    # Whether a change acted: the exits as a run counts them, its days, and what it changed from the live settings.
    exits = trade_figures(TRADES, [2.0, -0.8], 2)["exits"]
    summary = {**SUMMARY, "figures": {**SUMMARY["figures"], "exits": exits}}
    read = answer(research, "backtest_result", {"run_id": finished_run(tmp_path, research, scripts, {"summary.json": summary})})
    assert read["result"]["figures"]["exits"] == {"Target": 1, "Stop": 1}
    assert [day for day, _, _ in read["curve"]] == ["2026-10-13", "2026-10-14"]
    assert {"settings_changed", "live_before", "curve", "configuration"} <= set(read)
    assert all(f"`{name}`" in text for name in ("settings_changed", "live_before", "curve", "result.figures.exits"))

    # What the journal's list leaves out, an experiment's own answer gives.
    opened = answer(research, "exp_new", {"title": "A", "hypothesis": "B", "family": "c"})["id"]
    answer(research, "exp_conclude", {"experiment_id": opened, "verdict": "rejected", "notes": "C"})
    listed = next(each for each in answer(research, "exp_get")["experiments"] if each["id"] == opened)
    alone = answer(research, "exp_get", {"experiment_id": opened})
    assert not {"hypothesis", "notes", "checks"} & set(listed)
    assert alone["hypothesis"] == "B" and alone["notes"] == "C" and "checks" in alone


# ── its examples, through the server's own checks ──


def test_its_experiment_is_one_the_journal_takes(research):  # noqa: F811
    asked = next(found for found in examples(text_of(SKILL / "references" / "trial.md")) if "hypothesis" in found)

    assert checked_days(asked["motivated_by"], TODAY) == asked["motivated_by"]
    assert len(checked_criteria(asked["criteria"])) == 3
    # The fixture's journal is of October: the days come from it, everything else is the example's.
    made = answer(research, "exp_new", {**asked, "motivated_by": ["2026-10-13"], "task_id": ""})
    assert made["family"] == asked["family"]


def test_its_request_is_one_the_server_takes_and_changes_one_thing(research, scripts):  # noqa: F811
    request = next(found for found in examples(text_of(SKILL / "references" / "trial.md")) if "source" in found)
    request["source"]["script"] = {"id": cross_id(scripts), "version": 1}
    experiment = answer(research, "exp_new", {"title": "A", "hypothesis": "B", "family": "c"})["id"]

    made = answer(research, "backtest_start", {"experiment_id": experiment, "request": request, "idempotency_key": "one"})
    again = answer(research, "backtest_start", {"experiment_id": experiment, "request": request, "idempotency_key": "one"})
    settings = answer(research, "backtest_result", {"run_id": made["id"], "part": "settings"})

    assert again["id"] == made["id"]
    assert {name: settings["settings"][name] for name in request["changes"]} == request["changes"]


def test_a_baselines_answer_asks_again_as_the_skill_says(tmp_path, research, scripts):  # noqa: F811
    baseline = finished_run(tmp_path, research, scripts, {"summary.json": SUMMARY})
    asked = answer(research, "backtest_result", {"run_id": baseline})["asked"]
    live = {field["name"]: field["value"] for field in answer(research, "backtest_options")["fields"]}
    had = answer(research, "backtest_result", {"run_id": baseline, "part": "settings"})["settings"]
    source = {
        "kind": "pine", "script": {key: asked["source"]["script"][key] for key in ("id", "version")},
        **{key: asked["source"][key] for key in ("asset", "side", "bars", "alert_calls")},
        "inputs": [{"id": name, "value": value} for name, value in asked["source"]["inputs"].items()],
        "alerts": [{"title": title, "action": action} for title, action in asked["source"]["alerts"].items()],
    }
    changes = {name: value for name, value in had.items() if name in live and value != live[name]}
    experiment = answer(research, "exp_new", {"title": "A", "hypothesis": "B", "family": "c"})["id"]

    made = answer(research, "backtest_start", {"experiment_id": experiment, "request": {
        "from": "2026-10-13", "to": "2026-10-16", "indice": asked["indice"], "source": source,
        "changes": {**changes, "stoploss_percent": -7}}})
    now = answer(research, "backtest_result", {"run_id": made["id"], "part": "settings"})["settings"]

    assert {name for name in had if had[name] != now[name]} == {"stoploss_percent"}


def test_the_figures_it_counts_on_are_measured_on_a_run():
    # A figure the candidate does not have leaves its criterion open for good: which run has which is held, on runs
    # really made, by tests/test_experiment_criteria.py.
    text = text_of(SKILL / "references" / "trial.md")

    def names(sentence: str) -> list[str]:
        return re.findall(r"`([a-z_]+)`", re.search(sentence, text).group(1))

    said = names(r"On a run, these are measured: (.*)\.\n")
    of_a_sweep = names(r"A candidate taken from a sweep \(section 6\) has four more: (.*)\n")

    assert sorted(said) == sorted(set(run_verdict.CRITERIA_FIGURES) - set(run_verdict.CHOICE_FIGURES))
    assert sorted(of_a_sweep) == sorted(run_verdict.CHOICE_FIGURES)
    assert f"`sharpe` is a year's, measured from {ANNUALISED_FROM_DAYS} days only" in text
    for name, text in whole().items():
        for example in examples(text):
            for asked in [example, *(example if isinstance(example, list) else [])]:
                for criterion in (asked.get("criteria") or []) if isinstance(asked, dict) else []:
                    assert criterion["figure"] in said, (name, criterion)


def test_its_next_hypotheses_are_ones_the_queue_takes():
    given = next(found for found in examples(text_of(SKILL / "references" / "report.md")) if isinstance(found, list))

    for hypothesis in given:
        kept = checked_item(hypothesis, TODAY)
        assert kept["criteria"] and kept["motivated_by"] == hypothesis["motivated_by"] and kept["rationale"]
