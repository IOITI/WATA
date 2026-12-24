"""
The scripts and the signal rules of a folder (src/admin/ta_scripts.py, src/admin/ta_rules.py), told as stories: what is
done to them one step after the other, what each step gives, and the digest of every file after it. Everything is made up.
"""

import hashlib
import json
import tempfile
from datetime import datetime
from pathlib import Path
from unittest import mock

from conformance.reference import answers, raised
from conformance.reference.pine import GIVEN, ODD, PINE, a_source, asset_given, bars_given, written

# 12 Oct 2026, 00:00:00 UTC, a Monday.
MONDAY = 1_791_763_200


class Hour(datetime):
    """The clock of a story: each of its steps takes no time."""

    at = MONDAY

    @classmethod
    def now(cls, tz=None):
        return datetime.fromtimestamp(cls.at, tz)


class Ids:
    """What a step names the script or the rule it makes."""

    next = ""

    @classmethod
    def token_hex(cls, size):
        assert size == 6
        return cls.next


def brief(text: str) -> str:
    """A long text by its beginning and its digest."""
    return text if len(text) <= 240 else f"{text[:200]}… {hashlib.sha256(text.encode()).hexdigest()}"


def tree(folder) -> str:
    """The digest of every file of a folder."""
    whole = hashlib.sha256()
    for path in sorted(str(path.relative_to(folder)) for path in Path(folder).rglob("*") if path.is_file()):
        content = Path(folder, path).read_bytes()
        whole.update(f"{path} {len(content)}\n".encode() + content)
    return whole.hexdigest()[:16]


class Stores:
    """The two stores in a folder, and what may be done to them, by name."""

    def __init__(self, folder):
        from src.admin import ta_rules, ta_scripts

        self.folder = Path(folder)
        self.scripts = ta_scripts.ScriptStore(folder)
        self.rules = ta_rules.RuleStore(self.scripts)

    def do(self, what, given):
        from src.admin.ta_scripts import pine_facts

        scripts, rules = self.scripts, self.rules
        if what in ("create", "save", "duplicate", "scripts", "script", "source", "version", "library", "importers", "count_made_by", "workspace", "save_workspace"):
            return getattr(scripts, what)(**given)
        if what == "delete":
            return scripts.delete(given["script_id"], lambda meta: [f"the rule {name!r}" for name in rules.users_of(meta["id"])])
        if what in ("load", "rule", "users_of"):
            return getattr(rules, what)(**given)
        if what == "libraries_of":
            return rules.libraries_of(pine_facts(given["source"]), given["name"])
        if what == "verify":
            return rules.verify(rules.rule(given["rule_id"]))
        if what.endswith("_rule"):
            return getattr(rules, what.removesuffix("_rule"))(**given)
        assert what == "spoil"
        path = self.folder / given["path"]
        if given["text"] is None:
            return path.unlink(missing_ok=True)
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(given["text"].encode())
        return None

    def stored(self) -> list:
        return raised(lambda: self.rules.load()["rules"]).get("want", [])

    def rules_file(self) -> str:
        path = Path(self.rules.path)
        return path.read_text() if path.exists() else ""

    def revision(self) -> str:
        return hashlib.sha256(self.rules_file().encode()).hexdigest()


# ── a story whose every step has its reason ──


def lib(name, *imports) -> str:
    return f"//@version=6\nlibrary('{name}')\n" + "".join(f"import U/{other}/1\n" for other in imports)


def planned(stores: Stores):
    """Its steps, each with the id it names what it makes, if any."""
    script = "//@version=5\nindicator('x')\nimport U/A/1 as a\nimport U/C/1\n"
    fields = {"name": "Trend", "asset": {"provider": "capital", "key": "US100"}, "bars": {"type": "range", "ticks": 60}, "script": {"id": "d" * 12, "version": 1},
              "alerts": [{"title": "Long", "action": "long"}], "indice": "us100"}

    def rule(**changed):
        return {"fields": {**fields, **changed}, "revision": stores.revision()}

    yield "a", "create", {"name": "A", "source": lib("A", "B", "C")}
    yield "d", "create", {"name": "Uses A", "source": script}
    yield "e", "create_rule", rule()  # no library B
    yield "b", "create", {"name": "B", "source": lib("B", "C")}
    yield "c", "create", {"name": "C", "source": lib("C")}
    yield "e", "create_rule", rule()  # C, B, A: each after those it imports, once
    yield "e", "create_rule", rule(name="Library", script={"id": "a" * 12, "version": 1})
    yield "", "version", {"script_id": "d" * 12, "number": 7}
    yield "", "verify", {"rule_id": "e" * 12}
    yield "", "save", {"script_id": "c" * 12, "base_version": 1, "source": lib("C", "A")}
    yield "", "update_rule", {"rule_id": "e" * 12, **rule(name="Same libraries")}
    yield "", "update_rule", {"rule_id": "e" * 12, **rule(), "refresh_libraries": True}  # A → B → C → A
    yield "", "delete", {"script_id": "c" * 12}
    yield "", "save", {"script_id": "c" * 12, "base_version": 2, "source": lib("C") + "// again\n"}
    yield "", "update_rule", {"rule_id": "e" * 12, **rule(), "refresh_libraries": True}
    for text in ("//@version=5\nindicator('changed\rby hand')\n", script.replace("\n", "\r\n"), None, script):
        yield "", "spoil", {"path": f"scripts/{'d' * 12}/v0001.pine", "text": text}
        yield "", "source", {"script_id": "d" * 12, "number": 1}
        yield "", "verify", {"rule_id": "e" * 12}
        yield "", "set_mode_rule", {"rule_id": "e" * 12, "mode": "live", "revision": stores.revision()}
    yield "", "delete_rule", {"rule_id": "e" * 12, "revision": stores.revision()}
    # Not with Windows line ends: Python never finds the fingerprint of such a one again, and the Go does (its corrected_test.go).
    yield "f", "create", {"name": "Of its own", "source": script}
    yield "1", "create_rule", rule(name="On them", script={"id": "f" * 12, "version": 1})
    yield "", "verify", {"rule_id": "1" * 12}
    yield "", "save", {"script_id": "f" * 12, "base_version": 1, "source": script + "// more\n"}
    yield "", "set_mode_rule", {"rule_id": "1" * 12, "mode": "live", "revision": stores.revision()}  # one is live already on its indice
    yield "", "set_mode_rule", {"rule_id": "1" * 12, "mode": "on", "revision": stores.revision()}
    yield "2", "create_rule", rule(name="Elsewhere", indice="de40")
    yield "", "set_mode_rule", {"rule_id": "2" * 12, "mode": "live", "revision": stores.revision()}
    yield "", "update_rule", {"rule_id": "2" * 12, **rule(name="Elsewhere")}  # where another is live
    yield "", "update_rule", {"rule_id": "2" * 12, **rule(name="Elsewhere", indice="de40", history_days=2)}
    yield "4", "create", {"name": "Of two", "source": script, "made_by": "agent:1", "written_by": "claude"}
    yield "", "save", {"script_id": "4" * 12, "base_version": 1, "name": " Of two", "description": "", "source": script}  # nothing new
    for rule_id in ("nope", "0" * 12):
        yield "", "rule", {"rule_id": rule_id}
    for given in ({"name": " \t"}, {"name": "x" * 81}, {"description": "d" * 501}, {"name": "uses a"}, {"source": lib("A")}, {"base_version": 1}):
        yield "", "save", {"script_id": "f" * 12, "base_version": 2, **given}
    for changed in ({"name": ""}, {"name": "x" * 81}, {"name": "TREND"}, {"name": "2", "script": {"id": "0" * 12, "version": 1}}):
        yield "3", "create_rule", rule(**changed)
    yield "", "source", {"script_id": "f" * 12, "number": 0}
    yield "", "duplicate", {"script_id": "a" * 12, "name": "Another A"}
    yield "3", "duplicate", {"script_id": "d" * 12, "name": "Another"}
    kept = stores.rules_file()
    for text in ("{", '{"rules": 1}', "[]", "", None, kept):
        yield "", "spoil", {"path": "rules.json", "text": text}
        yield "", "load", {}
        yield "", "users_of", {"script_id": "c" * 12}


# ── stories drawn at random ──

NAMES = ("Tenkan", "tenkan ", "Straße", "STRASSE", "  Kernel   VWAP ", "Ünï", "x" * 80, "RSI", "Cross", "Lib A", "Lib B", "Lib C", "Ribbon", "Pivots")
WRONG_NAMES = ("", " \t", "x" * 81)
# What may be done, the more often the more times it is here.
DEEDS = ("create create create save save save rename duplicate delete scripts script source version library importers count_made_by workspace save_workspace "
         "load rule users_of libraries_of verify spoil " + "create_rule " * 8 + "update_rule " * 10 + "set_mode_rule " * 8 + "delete_rule " * 2).split()


def pine_source(draw, library=None) -> str:
    """A short script that may import libraries, and is one of them at times."""
    others = "ABC" if draw.random() < 0.1 else "ABC"["ABC".find(library or "C") + 1:] or "C"  # each imports those after it, but at times
    imports = "".join(f"import User/{name}/{draw.randint(1, 3)}\n" for name in draw.sample(others, draw.randint(0, min(2, len(others)))) if name != library or draw.random() < 0.05)
    declared = f"library('{library}')" if draw.random() < 0.5 else f'library("{library}")'
    if library is None or draw.random() < 0.05:
        declared = draw.choice(("indicator('x')", "indicator('x')", "strategy('s')", "library('D')"))
    return f"//@version={draw.choice((5, 6, 6))}\n{declared}\n{imports}plot(close * {draw.randrange(50)}) // é\n"


class Drawn:
    """The steps of one of them. Most are done to something that is there, with what it can take."""

    def __init__(self, draw, stores: Stores):
        self.draw, self.stores = draw, stores
        self.next = ["create"] * 6 + ["create_rule"] * 3
        self.libraries = [None, None, "C", "B", "A"]  # the first scripts made, the last one first
        self.before = None  # what rules.json held before it was spoilt

    def often(self, usual, else_, share=0.97):
        return self.draw.choice(usual if self.draw.random() < share else else_)

    def a_script(self, library=None) -> str:
        """One of them, whatever it is, or one that is a library or is none."""
        ids = [meta["id"] for meta in self.stores.scripts.scripts() if library is None or (meta["kind"] == "library") == library]
        return self.often(ids or ("nope",), ("0" * 12, "nope", "", "../../etc", "A" * 12))

    def version_of(self, script_id) -> int:
        newest = raised(self.stores.scripts._meta, script_id).get("want", {}).get("version", 1)
        return self.often((newest,), (newest + 1, 0, -1, 1), 0.85)

    def another_source(self, script_id) -> str:
        """Another source for a script, which stays the library it is."""
        named = next((meta["library_name"] for meta in self.stores.scripts.scripts() if meta["id"] == script_id), None)
        return pine_source(self.draw, named)

    def fields(self, rule=None) -> dict:
        """What is given to a new rule, or to one that changes: a little of it differs."""
        draw, often = self.draw, self.often
        script_id = self.a_script(None if draw.random() < 0.05 else False)
        fresh = {
            "name": often(NAMES, (*WRONG_NAMES, None, 7)),
            "asset": often(({"provider": "capital", "key": "US100"}, {"provider": "capital", "key": "EURUSD"}), (asset_given(draw),)),
            "side": often(("bid", "ask"), ODD),
            "bars": often(({"type": "range", "ticks": 60}, {"type": "time", "timeframe": "120S"}, {"type": "time", "timeframe": "45S"}), (bars_given(draw),)),
            "script": often(({"id": script_id, "version": self.version_of(script_id)},), (*ODD, {"id": script_id, "version": True})),
            "inputs": often(([], None, [{"id": "in_1", "value": 2.0}, {"id": "in_0", "var": "n", "title": " A  title ", "value": 14}]), (GIVEN["inputs"](draw),)),
            "alerts": often(([{"title": "Long", "action": "long"}, {"title": "Out", "action": "close-position"}], [{"title": "Long", "action": "ignore"}], None),
                            (GIVEN["alerts"](draw),)),
            "alert_calls": often(("ignore", "ignore", "message"), ODD),
            "confidence_plot": often((None, None, "Trust"), ("", "z" * 121, 3)),
            "indice": often(("us100", "us100", "de40"), ("US100", "", None, 3)),
            "history_days": often((None, None, 0, 3), (31, True, 2.0)),
        }
        if rule is None:
            return {name: value for name, value in fresh.items() if draw.random() < 0.97 or name in ("name", "script", "indice")}
        changed = draw.sample(tuple(fresh), draw.choice((0, 0, 1, 1, 2)))
        return {name: fresh[name] if name in changed else rule.get(name) for name in fresh}

    def step(self):
        """One of them: what is done, and what it is given."""
        draw, often = self.draw, self.often
        what = self.next.pop(0) if self.next else draw.choice(DEEDS)
        if not self.stores.stored() and what in ("update_rule", "set_mode_rule", "delete_rule") and draw.random() < 0.9:
            what = "create_rule"
        name, description = often(NAMES, WRONG_NAMES), draw.choice(("", " What it does: é ", "d" * 500, "d" * 501 if draw.random() < 0.1 else "d"))
        source = pine_source(draw, self.libraries.pop() if self.libraries else None) if draw.random() < 0.96 else a_source(draw).replace("\r", "")  # its line ends: the Go's test
        who = draw.choice((None, None, "claude", "agent:1"))
        if what == "create":
            return what, {"name": name, "source": source, "description": description, "made_by": who, "written_by": draw.choice((None, None, "claude"))}
        script_id = self.a_script()
        version = self.version_of(script_id)
        if what in ("save", "rename"):
            given = {"script_id": script_id, "base_version": version, "made_by": who}
            if what == "save":
                kept = raised(self.stores.scripts.source, script_id).get("want", "")
                given["source"] = often((self.another_source(script_id),), (kept,), 0.85)
            if what == "rename" or draw.random() < 0.2:
                given["name"] = name
            if draw.random() < 0.3:
                given["description"] = description
            return "save", given
        if what in ("duplicate", "delete", "script", "users_of"):
            return what, {"script_id": script_id, **({"name": name} if what == "duplicate" else {})}
        if what in ("source", "version"):
            return what, {"script_id": script_id, "number": version}
        if what in ("scripts", "load"):
            return what, {}
        if what in ("library", "importers"):
            return what, {"name" if what == "library" else "library_name": draw.choice("ABCD")}
        if what == "count_made_by":
            return what, {"made_by": who}
        if what in ("workspace", "save_workspace"):
            return what, {"key": draw.choice(("main", "main", "a-1_b", "Main", "", "a" * 65)), **({"value": draw.choice(("{}", "", "é" * 9))} if what != "workspace" else {})}
        if what == "libraries_of":
            return what, {"name": name, "source": source}
        if what in ("spoil", "mend"):
            return "spoil", self.spoilt()
        rule_id = often([rule["id"] for rule in self.stores.stored()] or ("nope",), ("0" * 12, "nope", ""), 0.96)
        if what in ("rule", "verify"):
            return what, {"rule_id": rule_id}
        revision = often((self.stores.revision(),), ("0" * 64,))
        if what == "create_rule":
            return what, {"fields": self.fields(), "revision": revision, "mode": often(("shadow", "shadow", "off"), ("live",)), "made_by": who}
        if what == "update_rule":
            rule = next((rule for rule in self.stores.stored() if rule["id"] == rule_id), None)
            return what, {"rule_id": rule_id, "fields": self.fields(rule), "revision": revision, "refresh_libraries": draw.random() < 0.2}
        if what == "set_mode_rule":
            return what, {"rule_id": rule_id, "mode": often(("live", "live", "live", "shadow", "off"), ("on",)), "revision": revision}
        return what, {"rule_id": rule_id, "revision": revision}

    def spoilt(self) -> dict:
        """A file changed or taken away by hand; that of the rules is put back a little later."""
        draw, script_id = self.draw, self.a_script()
        if self.before is not None:
            text, self.before = self.before, None
            return {"path": "rules.json", "text": text}
        of_script = f"scripts/{script_id}/" if script_id in self.stores.scripts._ids() else "elsewhere/"
        path = self.often((f"{of_script}v{max(self.version_of(script_id), 1):04d}.pine",), (f"{of_script}script.json", "workspaces/main.json", "rules.json"), 0.7)
        text = draw.choice((None, "{") if path.endswith("script.json") else
                           (None, "//@version=6\nindicator('by hand')\n", "//@version=6\r\nindicator('by hand')\rplot(close)", "{", "[]", "", '{"rules": 1}'))
        if path == "rules.json" and self.stores.rules_file():
            text, self.before = draw.choice((text, json.dumps({"rules": self.stores.stored()}))), self.stores.rules_file()
            self.next = ["update_rule", "load", "rule", "users_of", "delete"][:draw.randint(1, 5)] + ["mend"]
        return {"path": path, "text": text}


def told(draw, plan) -> list:
    """A story: ``plan`` gives, of the stores, its steps one after the other."""
    from src.admin import ta_rules, ta_scripts

    done = []
    with (tempfile.TemporaryDirectory() as folder, mock.patch.multiple(ta_scripts, datetime=Hour, secrets=Ids),
          mock.patch.multiple(ta_rules, datetime=Hour, secrets=Ids)):
        stores = Stores(folder)
        Hour.at = MONDAY
        for letter, what, given in plan(stores):
            Hour.at += draw.choice((0, 1, 61, 86_400))
            Ids.next = letter * 12 or f"{draw.getrandbits(48):012x}"
            found = written(stores.do, what, given)
            if found.get("error", "").startswith(("KeyError", "TypeError", "AttributeError", "UnicodeDecodeError")):
                continue  # a file spoilt by hand past what WATA says a word of
            for name, text in found.items():
                found[name] = brief(text.replace(folder, "<folder>"))
            done.append({"do": what, "given": json.dumps(given), "at": Hour.at, "id": Ids.next, **found, "tree": tree(folder)})
    return done


@answers(PINE, "stores", count=4)
def stores(draw, count):
    def drawn(of):
        story = Drawn(draw, of)
        for _ in range(60):
            yield "", *story.step()

    yield {"steps": told(draw, planned)}
    for _ in range(count):
        yield {"steps": told(draw, drawn)}
