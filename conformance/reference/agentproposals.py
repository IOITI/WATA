"""
The AI agent's proposals (src/admin/agent/proposals.py) over real stores of scripts and rules in a folder, told as
stories: what is proposed, applied and dismissed one step after the other, with what changes meanwhile. A step names the
scripts, rules and proposals made before it as $S1, $R1 and $P1: their ids are drawn, so each side says them so.
Everything is made up.
"""

import json

import tempfile

from conformance.reference import answers

PACKAGE = "internal/admin/agent/proposals"

# 12 Oct 2026, 08:00:00 UTC.
START = 1_791_792_000


def indicator(word: str, alerts=("Long", "Short"), imports=(), kind="indicator") -> str:
    lines = ["//@version=6"]
    lines.append(f'{kind}("{word}")')
    lines += [f"import wata/{name}/1 as {name.lower()}" for name in imports]
    lines.append("len = input.int(9, \"Length\")")
    lines += [f'alertcondition(close > open, "{title}", "{title}")' for title in alerts]
    lines.append(f"plot(close, \"{word}\")")
    return "\n".join(lines) + "\n"


def library(name: str, word: str) -> str:
    return f'//@version=6\nlibrary("{name}")\nexport f(float x) =>\n    x + {len(word)}\n'


def configuration(rng) -> dict:
    news = rng.random() < 0.3
    config = {"trade": {"config": {"general": {"timezone": "Europe/Paris"}}, "rules": [
        {"rule_type": "market_hours", "rule_config": {"trading_start_hour": 8, "trading_end_hour": 21}},
        {"rule_type": "profit_loss", "rule_config": {}},
    ]}}
    if news:
        config["trade"]["rules"].append({"rule_type": "macro_news", "rule_config": {}})
    return config


class Fake:
    """The backtests and the origins a story is given."""

    def __init__(self, config, runs):
        self.config, self.runs, self.carried = config, runs, []

    def live_settings(self):
        from src.admin.errors import NotPossible
        from src.backtest.settings import from_config

        if self.config is None:
            raise NotPossible("The live configuration cannot be read: gone")
        return from_config(self.config)

    def get(self, run_id):
        from src.admin.errors import UnknownRun

        if run_id not in self.runs:
            raise UnknownRun(f"No run {run_id!r}")
        return self.runs[run_id]

    def carry(self, source, target):
        self.carried.append([source, target])


class Story:
    def __init__(self, folder, config, runs, backtests=True):
        from src.admin.agent.proposals import Proposals
        from src.admin.agent.store import ConversationStore
        from src.admin.rule_history import RecordedRuleStore
        from src.admin.ta_scripts import ScriptStore

        self.scripts = ScriptStore(f"{folder}/ta")
        self.rules = RecordedRuleStore(self.scripts)
        self.store = ConversationStore(f"{folder}/agent")
        self.conversation = "20261012-080000-a1b2c3"
        self.store.create({"id": self.conversation, "title": "t", "status": "running", "request": 0})
        self.fake = Fake(config, runs)
        self.now = START
        self.proposals = Proposals(self.store, self.scripts, lambda: self.now,
                                   backtests=self.fake if backtests else None, origins=self.fake)
        self.names = {}

    def real(self, value):
        """The ids a step names put where it names them."""
        if isinstance(value, str):
            return self.names.get(value, value)
        if isinstance(value, list):
            return [self.real(item) for item in value]
        if isinstance(value, dict):
            return {key: self.real(item) for key, item in value.items()}
        return value

    def named(self, text: str) -> str:
        for name, real in self.names.items():
            text = text.replace(real, name)
        return text

    def name(self, kind: str, real: str) -> None:
        if real not in self.names.values():
            count = sum(1 for name in self.names if name.startswith(f"${kind}"))
            self.names[f"${kind}{count + 1}"] = real

    def revision(self):
        return self.rules.load()["revision"]

    def step(self, do: str, given: dict):
        args = self.real(given)
        c, p = self.conversation, self.proposals
        if do == "script":
            made = self.scripts.create(args["name"], args["source"], made_by=args.get("made_by"))
            self.name("S", made["id"])
            return made["version"]
        if do == "save":
            script = self.scripts.script(args["id"])
            return self.scripts.save(args["id"], script["version"], source=args["source"])["version"]
        if do == "rule":
            made = self.rules.create(args["fields"], self.revision(), args["mode"], args.get("made_by"))["rule"]
            self.name("R", made["id"])
            return made["mode"]
        if do == "mode":
            return self.rules.set_mode(args["id"], args["mode"], self.revision())["rule"]["mode"]
        if do == "wait":
            self.now += args["seconds"]
            return None
        if do == "carried":
            return self.fake.carried
        if do == "config":
            return p.settings_config(self.store.proposals(c)[args["id"]], args["config"])
        if do == "testable":
            from src.admin.agent.proposals import testable_settings

            return testable_settings(args["changes"])
        if do in ("script_change", "rule_change", "settings", "new_script", "new_rule"):
            made = getattr(p, {"script_change": "propose_script", "rule_change": "propose_rule",
                               "settings": "propose_settings", "new_script": "propose_new_script",
                               "new_rule": "propose_new_rule"}[do])(c, 1, args)
            self.name("P", made["id"])
            return made
        if do == "action":
            made = p.propose_action(c, 2, args["arguments"], position=args.get("position"))
            self.name("P", made["id"])
            return made
        if do in ("apply", "dismiss", "into_editor"):
            settled = getattr(p, do)(c, args["id"], args.get("by"))
            for kind, key in (("S", "script_id"), ("R", "rule_id")):
                if (settled.get("result") or {}).get(key):
                    self.name(kind, settled["result"][key])
            return settled
        if do == "pending_settings":
            return p.pending_settings(c, args["id"])
        if do == "pending_action":
            return p.pending_action(c, args["id"], args["kind"])
        if do == "settings_saved":
            return p.settings_saved(c, args["id"], args.get("by"), args["saved"])
        if do == "action_applied":
            return p.action_applied(c, args["id"], args.get("by"), args["result"])
        raise AssertionError(do)

    def kept(self) -> str:
        """What the conversation holds: its proposals, its activity and the artefacts, as written."""
        return self.named(json.dumps([self.store.proposals(self.conversation),
                                      self.store.read(self.conversation, "activity"),
                                      self.store.artefacts()], ensure_ascii=False))


def error_kind(e) -> str:
    from src.admin.agent.proposals import ProposalRefused
    from src.admin.errors import InvalidRequest, NotPossible
    from src.admin.ta_scripts import InvalidScript, ScriptConflict, ScriptNotFound

    for kind, types in (("Refused", ProposalRefused), ("Invalid", (InvalidRequest, InvalidScript)),
                        ("NotPossible", (NotPossible, ScriptConflict)), ("NotFound", ScriptNotFound)):
        if isinstance(e, types):
            return kind
    return type(e).__name__


NAMES = ["Kernel", "Breakout", "Été VWAP", "straße", "STRASSE", "  spaced   out ", "x" * 81, "x" * 80, "", " "]
BARS = ["1", "5", "45S", "90S", "R60", "r6", "R0", "R²", "R₁", "R⁰", "R", "1440", "2000", " 5 ", 5, "", None, "R99999999999999"]
ASSETS = ["capital/US100", "capital/GOLD", "saxo/1", "capital/", "US100", "capital/a b", None]
ALERTS = [{"Long": "long", "Short": "short"}, {"Long": "ignore"}, {"Exit": "close-position"}, {}, {"Long": "nope"},
          {"": "long"}, {"Long": "long", "Short": "message"}]


def rule_fields(script, rng, number: int) -> dict:
    return {
        "name": f"Rule {number} {rng.choice(['A', 'B', 'ß'])}", "asset": {"provider": "capital", "key": "US100"},
        "side": "bid", "bars": {"type": "time", "timeframe": "1"}, "script": {"id": script, "version": 1},
        "inputs": rng.choice([[], [{"id": "in_0", "value": 9, "var": "len", "title": "Length"}]]),
        "alerts": [{"title": "Long", "action": "long"}, {"title": "Short", "action": "short"}],
        "alert_calls": "ignore", "confidence_plot": None, "indice": rng.choice(["us100", "us500"]),
        "history_days": rng.choice([None, 0, 3]),
    }


def world(rng):
    """The scripts and rules a story starts with."""
    steps = [
        ("script", {"name": "Kernel", "source": indicator("Kernel", imports=["Tools"] if rng.random() < 0.5 else [])}),
    ]
    if "import" in steps[0][1]["source"]:
        steps.insert(0, ("script", {"name": "Tools", "source": library("Tools", "a")}))
    have_library = len(steps) == 2
    kernel = "$S2" if have_library else "$S1"
    count = len(steps)
    ids = {"kernel": kernel, "library": "$S1" if have_library else None}
    for key, name, source, made_by in (
            ("mine", "Draft", indicator("Draft", ("Long", "Short", "Exit")), "claude"),
            ("twin", "Twin", indicator("Kernel"), "claude"),
            ("strategy", "Trend", indicator("Trend", kind="strategy"), None),
            ("mylib", "Helpers", library("Helpers", "bb"), "claude")):
        steps.append(("script", {"name": name, "source": source, "made_by": made_by}))
        count += 1
        ids[key] = f"$S{count}"
    modes = ["shadow", "off", "shadow"]
    for number in range(rng.randrange(1, 4)):
        steps.append(("rule", {"fields": rule_fields(kernel, rng, number + 1), "mode": modes[number],
                               "made_by": "claude" if number == 2 else None}))
        if number == 0 and rng.random() < 0.35:
            steps.append(("mode", {"id": "$R1", "mode": "live"}))
    ids["rules"] = [f"$R{n + 1}" for n in range(sum(1 for step in steps if step[0] == "rule"))]
    ids["have_library"] = have_library
    return steps, ids


def maybe(rng, value, *others, odds=0.12):
    return rng.choice(others) if others and rng.random() < odds else value


def words(rng, arguments: dict) -> dict:
    arguments["title"] = maybe(rng, "Tighter", "", "  ", "t" * 200, "é" * 161)
    arguments["rationale"] = maybe(rng, " Runs say so. ", "", "r" * 4100)
    return arguments


def a_step(rng, ids, made: list):
    """One thing asked of the proposals, mostly sensible."""
    kernel = ids["kernel"]
    scripts = [value for key, value in ids.items() if key not in ("rules", "have_library") and value]
    rules = ids["rules"] + ["$R9"]
    proposals = [f"$P{n + 1}" for n in range(len(made))]
    some = lambda: rng.choice(proposals) if proposals else "p00000000"  # noqa: E731
    any_script = lambda right: maybe(rng, right, *scripts, "000000000000", "bad")  # noqa: E731
    of = lambda kind: [f"$P{n + 1}" for n, one in enumerate(made) if one == kind]  # noqa: E731
    runs = lambda: maybe(rng, rng.choice([["run1"], ["run1", "run2", "run1"], ["run1", "run1", "run2"]]), [], ["none"], ["queued"], ["bare"])  # noqa: E731
    kind = rng.choice(["script_change", "rule_change", "settings", "new_script", "new_rule", "action",
                       "apply", "apply", "apply", "dismiss", "into_editor", "pending_settings", "pending_action",
                       "settings_saved", "action_applied", "config", "save", "mode", "wait", "carried", "testable"])
    if kind == "script_change":
        return kind, words(rng, {"script_id": any_script(kernel), "from_script_id": any_script(rng.choice([ids["mine"], ids["twin"]])),
                                 "from_version": maybe(rng, 1, 2, 0, -1, 1.0), "base_version": maybe(rng, 1, 2, 1.0, 7)})
    if kind == "rule_change":
        arguments = {"rule_id": rng.choice(rules)}
        if rng.random() < 0.5:
            arguments["script_version"] = maybe(rng, rng.choice([1, 2]), 3, 0, 1.0, None)
        if rng.random() < 0.3 and of("script"):
            arguments["after_proposal"] = maybe(rng, rng.choice(of("script")), some(), "", "p00000000")
        if rng.random() < 0.5:
            arguments["inputs"] = maybe(rng, [{"id": "in_0", "value": 14}], [], [{"id": "in_3", "value": "x"}],
                                        [{"id": "in_0", "value": True}, {"id": "in_1", "value": 2.5}])
        if rng.random() < 0.3:
            arguments["history_days"] = rng.choice([None, 0, 5, 30])
        return kind, words(rng, arguments)
    if kind == "settings":
        settings = [("stoploss_percent", -7), ("stoploss_percent", -5.0), ("takeprofit_percent", 9), ("capital", 500),
                    ("trading_start_hour", 9), ("trading_start_hour", 22), ("max_trades_per_day", 3),
                    ("max_trades_per_day", 3.5), ("news_minutes_before", 10), ("news_window", True),
                    ("history_days", 2), ("close_position_time", "20:30"), ("close_position_time", "25:00"),
                    ("nothing", 1), ("cooldown_minutes", 0), ("stoploss_percent", "x"), ("stoploss_percent", -900)]
        changes = [{"setting": name, "value": value}
                   for name, value in rng.sample(settings, rng.choice([1, 1, 2, 3, 0]))]
        if rng.random() < 0.4:
            # The ends of what a run takes, which config.json may not; and what the live value may be.
            from src.backtest.settings import FIELDS

            changes = [{"setting": field.name, "value": rng.choice([field.least, field.most, 1, 8, 21, True, False])}
                       for field in rng.sample([field for field in FIELDS if field.source], rng.choice([1, 2]))]
        if rng.random() < 0.1:
            changes = [{"setting": "trading_start_hour", "value": 8}] * rng.choice([1, 2])
        return kind, words(rng, {"changes": changes, "runs": runs()})
    if kind == "new_script":
        arguments = {"from_script_id": any_script(ids["mine"]), "from_version": maybe(rng, 1, 2, "1", 0),
                     "name": maybe(rng, rng.choice(["Fresh", "Another one"]), *NAMES, "Kernel", "KERNEL", odds=0.4)}
        if rng.random() < 0.6:
            arguments["description"] = rng.choice(["What it does.", "  ", "d" * 600])
        return kind, words(rng, arguments)
    if kind == "new_rule":
        arguments = {"name": maybe(rng, rng.choice(["New rule", "Other"]), *NAMES, "Rule 1 A", "rule 1 ss", odds=0.3),
                     "asset": maybe(rng, "capital/US100", *ASSETS), "indice": maybe(rng, "us100", None, "us500"),
                     "alerts": maybe(rng, {"Long": "long"}, *ALERTS, odds=0.3)}
        if of("new_script") and rng.random() < 0.3:
            arguments["after_proposal"] = maybe(rng, rng.choice(of("new_script")), some(), "p00000000")
        else:
            arguments["script_id"] = maybe(rng, rng.choice([kernel, ids["strategy"]]), *scripts, "nope")
            if rng.random() < 0.3:
                arguments["script_version"] = rng.choice([1, 2, 0, 9])
        for key, values in (("bars", BARS), ("mode", ["shadow", "off", "live", None]), ("side", ["ask", "mid", None]),
                            ("inputs", [{"in_0": 9}, {"in_0": "a"}, {"bad": 1}, {}, None, {"in_1": 1, "in_0": False}]),
                            ("alert_calls", ["message", "ignore", "x"]), ("history_days", [0, 30, 31, None, 2.5])):
            if rng.random() < 0.2:
                arguments[key] = rng.choice(values)
        if rng.random() < 0.8:
            arguments["runs"] = runs()
        return kind, words(rng, arguments)
    if kind == "action":
        action = rng.choice(["pause_entries", "resume_entries", "close_position", "restart", "rule_live",
                             "rule_out_of_live", "delete_all", None])
        arguments = {"action": action}
        position = None
        if action == "close_position":
            arguments["position_id"] = "7"
            position = rng.choice([None, {"position_id": "7", "position_status": "Open", "action": "long",
                                          "instrument_name": "Turbo", "execution_time_open": "2026-10-12 09:00:00"},
                                   {"position_id": "7", "position_status": "Closed"}])
        if action == "restart":
            arguments["services"] = rng.choice([["trader"], ["admin", "trader", "admin"], ["postgres"], [], None])
        if action in ("rule_live", "rule_out_of_live"):
            arguments["rule_id"] = rng.choice(rules)
        return kind, {"arguments": words(rng, arguments), "position": position}
    if kind in ("apply", "dismiss", "into_editor"):
        return kind, {"id": maybe(rng, some(), "p00000000", "nope"), "by": rng.choice(["203.0.113.7", None])}
    if kind == "pending_settings":
        return kind, {"id": rng.choice(of("settings") or [some()])}
    if kind == "pending_action":
        return kind, {"id": rng.choice(of("action") or [some()]),
                      "kind": rng.choice(["pause_entries", "resume_entries", "restart", "close_position", "rule_live"])}
    if kind == "settings_saved":
        if not of("settings"):
            return "wait", {"seconds": 30}
        return kind, {"id": rng.choice(of("settings") or [some()]), "by": "203.0.113.7", "saved": rng.choice([
            {"revision": "abc", "backup": "config.1.bak", "impact": {"services": ["trader"]}},
            {"revision": "abc"}, {"impact": None}])}
    if kind == "action_applied":
        if not of("action"):
            return "wait", {"seconds": 30}
        return kind, {"id": rng.choice(of("action")), "by": None, "result": {"ok": True, "n": 1.5}}
    if kind == "config":
        if not of("settings"):
            return "wait", {"seconds": 60}
        config = configuration(rng)
        if rng.random() < 0.3:
            config["trade"]["rules"] = []
        return kind, {"id": rng.choice(of("settings")), "config": config}
    if kind == "save":
        return kind, {"id": rng.choice(scripts), "source": rng.choice(
            [indicator("Changed"), indicator("Kernel", ("Long",)), library("Tools", "ccc"), library("Helpers", "d")])}
    if kind == "mode":
        return kind, {"id": rng.choice(ids["rules"]), "mode": rng.choice(["live", "shadow", "off"])}
    if kind == "wait":
        return kind, {"seconds": rng.choice([60, 1799, 1800, 1801, 7200])}
    if kind == "testable":
        return kind, {"changes": [{"path": path} for path in rng.sample(
            ["trade.config.general.timezone", "trade.rules[market_hours].rule_config.trading_start_hour",
             "trade.rules[profit_loss].rule_config.stoploss_percent", "logging.level", "trade.config.nothing"], 3)]}
    return kind, {}


RUNS = {
    "run1": {"name": "One", "kind": "run", "from": "2026-10-01", "to": "2026-10-09", "changes": {"capital": 100},
             "headline": {"total": 1.5, "trades": 40}, "status": {"state": "done"}},
    "run2": {"status": {"state": "done"}},
    "queued": {"status": {"state": "queued"}},
    "bare": {},
}


@answers(PACKAGE, "stories", count=7)
def stories(rng, count):
    for number in range(count):
        steps, ids = world(rng)
        if number == 0:
            # Every way of writing bars, one after the other.
            steps += [("new_rule", {"name": f"Bars {index}", "asset": "capital/US100", "indice": "us100",
                                    "script_id": ids["kernel"], "bars": bars, "alerts": {"Long": "long"},
                                    "title": "t", "rationale": "r", "runs": ["run1"]})
                      for index, bars in enumerate(BARS)]
            # A run named twice is looked at once, and those after it still are.
            steps.append(("new_rule", {"name": "Twice", "asset": "capital/US100", "indice": "us100",
                                       "script_id": ids["kernel"], "alerts": {"Long": "long"}, "title": "t",
                                       "rationale": "r", "runs": ["run1", "run1", "run2"]}))
        config = None if rng.random() < 0.05 else configuration(rng)
        backtests = rng.random() > 0.08
        with tempfile.TemporaryDirectory() as folder:
            story = Story(folder, config, RUNS, backtests)
            made: list = []
            wanted, asked = [], []
            for index in range(len(steps) + 30):
                do, given = steps[index] if index < len(steps) else a_step(rng, ids, made)
                try:
                    want = {"ok": story.step(do, given)}
                    if isinstance(want["ok"], dict) and "kind" in want["ok"] and do not in ("config",) and \
                            do in ("script_change", "rule_change", "settings", "new_script", "new_rule", "action"):
                        made.append(want["ok"]["kind"])
                except Exception as e:
                    if type(e) in (KeyError, ValueError):
                        # Range bars written R², and a rule's change after a script's put in the editor: failures of
                        # Python's, which the Go refuses in words (internal/admin/agent/proposals/corrected_test.go).
                        continue
                    want = {"error": f"{error_kind(e)}: {e}"}
                asked.append({"do": do, "args": json.dumps(given, ensure_ascii=False)})
                wanted.append(story.named(json.dumps(want, ensure_ascii=False)))
            yield {"config": json.dumps(config), "backtests": backtests, "runs": json.dumps(RUNS), "steps": asked,
                   "want": wanted, "kept": story.kept()}


