"""
What ``internal/schema`` must answer, in the words of Python's jsonschema, with what it is made of: a value laid out by
pprint (``internal/pytext``) and the patterns of a schema.
"""

import contextlib
import json
import pprint
import urllib.parse
import warnings

import jsonschema
from jsonschema import exceptions, validators
from referencing import Registry

from conformance.reference import answers
from conformance.reference.documents import quoted, written

TEXT = "internal/pytext"
SCHEMA = "internal/schema"

WORDS = ("a", "of", "the", "signal", "US100", "2026-10-13T14:03:00Z", "it's", '"long"', "é", "\U0001f600", "x" * 30, "x" * 90,
         "back\\slash", "\u200b")
GAPS = (" ", " ", " ", " ", "  ", "\n", "\t", "\r\n", "\u2028", "\u3000", "", " " * 70)


def prose(draw, most: int) -> str:
    """A text long enough to be cut between two words, or at its ends of line."""
    return "".join(draw.choice(WORDS) + draw.choice(GAPS) for _ in range(draw.randint(0, most)))


def long_value(draw, depth: int = 0):
    """A value that pprint has to lay out: texts longer than a line, lists and objects in one another."""
    kind = draw.randrange(12) if depth < 5 else draw.randrange(6)
    if kind < 3:
        return prose(draw, draw.choice((3, 12, 40)))
    if kind < 6:
        return draw.choice((None, True, False, 0, -7, 10 ** 30, 0.1, 1e300, "", [], {}, float("nan"), "it's", 2 ** 60))
    count = draw.choice((0, 1, 2, 3, 6))
    if kind < 9:
        return [long_value(draw, depth + 1) for _ in range(count)]
    return {prose(draw, draw.choice((1, 1, 2, 8))): long_value(draw, depth + 1) for _ in range(count)}


@answers(TEXT, "pretty", count=220)
def pretty(draw, count):
    for i in range(count):
        value = json.loads(written(draw)) if i % 4 == 0 else long_value(draw)
        width = draw.choice((72, 72, 72, 80, 40, 20, 7, 1, 200))
        said = pprint.pformat(value, width=width, sort_dicts=False)
        if len(said) < 4000:
            yield {"text": json.dumps(value), "width": width, "pretty": said}


@answers(TEXT, "halves", count=80)
def halves(draw, count):
    """Texts with half of a pair of UTF-16, which are characters as the others are; what is cut is told by its repr."""
    for _ in range(count):
        text = json.loads(quoted(draw, 4))
        for _ in range(draw.randint(0, 3)):
            at = draw.randint(0, len(text))
            text = text[:at] + draw.choice(("\ud800", "\udbff", "\udc00", "\udfff", "\ud7ff", "\ue000")) + text[at:]
        text = json.loads(json.dumps(text))  # two halves that met are one character
        n = draw.randint(1, 6)
        yield {"text": json.dumps(text), "n": n, "len": len(text), "repr": repr(text), "head": repr(text[:n]), "tail": repr(text[-n:])}


DRAFTS = {3: jsonschema.Draft3Validator, 4: jsonschema.Draft4Validator, 6: jsonschema.Draft6Validator, 7: jsonschema.Draft7Validator,
          2019: jsonschema.Draft201909Validator, 2020: jsonschema.Draft202012Validator}

NAMES = ("a", "a", "b", "b", "c", "é", "a b", "2")
EXPRESSIONS = ("^a", "b$", "^[ab]+$", "", "\\d", "é", "a|c", "^.$", "[")
TYPES = ("array", "boolean", "integer", "null", "number", "object", "string")
NUMBERS = (0, 1, 1, 2, 3, -1, 0.5, 1.0, 1.5, 2.0, 0.1, 0.3, 10 ** 20, 1e20, 1e308, 5e-324, 2 ** 53 + 1)
SCALARS = (None, True, False, "", "a", "b", "ab", "abc", "é", "2026", "\U0001f600\u0301", "it's", *NUMBERS, *NUMBERS, float("nan"), float("inf"))


def value(draw, depth: int = 0):
    """A value close enough to the schemas made up here to follow one, or nearly."""
    kind = draw.randrange(10) if depth < 3 else 0
    if kind < 4:
        return draw.choice(SCALARS)
    if kind < 7:
        members = [value(draw, depth + 1) for _ in range(draw.choice((0, 1, 2, 2, 3, 5)))]
        return members + members[:1] if draw.random() < 0.2 else members
    return {draw.choice(NAMES): value(draw, depth + 1) for _ in range(draw.choice((0, 1, 2, 3, 4)))}


def some(draw, one, most: int = 3) -> list:
    return [one() for _ in range(draw.randint(1, most))]


def given(draw, draft: int, word: str, depth: int):
    """What a word of a draft may be given."""
    def part():
        return schema(draw, draft, depth + 1)

    def named(one=part, names=NAMES):
        return {draw.choice(names): one() for _ in range(draw.randint(1, 3))}

    def names():
        return draw.sample(sorted(set(NAMES)), draw.randint(0, 3))

    if word in ("type", "disallow"):
        kinds = (*TYPES, "any") if draft == 3 else TYPES
        if draw.random() < 0.6:
            return draw.choice(kinds)
        return [part() if draft == 3 and draw.random() < 0.4 else kind for kind in draw.sample(kinds, draw.randint(1, 3))]
    if word == "enum":
        return list({json.dumps(one): one for one in some(draw, lambda: value(draw, 2), 4)}.values())
    if word == "const":
        return value(draw, 1)
    if word in ("exclusiveMinimum", "exclusiveMaximum") and draft < 6:
        return draw.random() < 0.7
    if word in ("minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum"):
        return draw.choice(NUMBERS)
    if word in ("multipleOf", "divisibleBy"):
        return draw.choice([number for number in NUMBERS if number > 0])
    if word[:3] in ("min", "max"):
        return draw.choice((0, 1, 1, 2, 3, 1.0, 2.0) if draft > 4 else (0, 1, 1, 2, 3))
    if word == "pattern":
        return draw.choice(EXPRESSIONS)
    if word == "format":
        return draw.choice(("regex", "date", "uuid", "ipv4"))
    if word == "uniqueItems":
        return draw.random() < 0.8
    if word in ("allOf", "anyOf", "oneOf", "prefixItems"):
        return some(draw, part)
    if word == "extends":
        return part() if draw.random() < 0.5 else some(draw, part)
    if word == "items" and draft < 2020 and draw.random() < 0.5:
        return some(draw, part)
    if word == "patternProperties":
        return named(names=EXPRESSIONS[:-1])
    if word in ("properties", "$defs", "definitions", "dependentSchemas"):
        return named()
    if word == "required":
        return names() if draft > 3 else draw.random() < 0.7
    if word == "dependentRequired":
        return named(names)
    if word == "dependencies":
        return named(lambda: part() if draw.random() < 0.5 else draw.choice(NAMES) if draft == 3 and draw.random() < 0.5 else names() or ["a"])
    if word == "$ref":
        return draw.choice(REFERENCES)
    if word == "$dynamicRef":
        return draw.choice(("#meta", "#meta", "#node", "#/$defs/a", "#nowhere", "other"))
    if word == "$recursiveRef":
        return "#"
    if word in ("additionalItems", "additionalProperties") and draw.random() < 0.6:
        return draw.random() < 0.2
    return part()


REFERENCES = ("#", "#/definitions/a", "#/definitions/a", "#/definitions/b", "#/definitions/%C3%A9", "#/definitions/a%20b", "#/$defs/a", "#/$defs/a", "#/$defs/b",
              "#/properties/a", "#/allOf/0", "#/anyOf/1", "#/items", "#/items/0", "#/not", "#/nowhere", "#nowhere", "#node", "other", "#/unknown/a", "#/unknown/b/0")

BESIDE = {  # what a word goes with
    "if": ("then", "else"), "contains": ("minContains", "maxContains"), "minimum": ("exclusiveMinimum",), "maximum": ("exclusiveMaximum",),
    "additionalProperties": ("properties", "patternProperties"), "additionalItems": ("items",), "items": ("prefixItems", "additionalItems"),
    "unevaluatedItems": ("prefixItems", "contains", "allOf", "if", "then", "else", "items", "anyOf", "$ref"),
    "unevaluatedProperties": ("properties", "patternProperties", "additionalProperties", "allOf", "oneOf", "anyOf", "if", "then", "else", "dependentSchemas", "$ref"),
}


def schema(draw, draft: int, depth: int = 0):
    """A schema of a draft: some of its words, with what they go with."""
    if draft > 4 and depth and draw.random() < 0.12:
        return draw.random() < 0.6
    if draw.random() < 0.015:
        return value(draw, 1)
    known = sorted(DRAFTS[draft].VALIDATORS)
    if depth > 2:
        known = [word for word in known if word in ("type", "enum", "const", "minimum", "maximum", "pattern", "minLength", "required", "uniqueItems", "$ref")]
    words = []
    for word in draw.sample(known, draw.choice((0, 1, 1, 2, 2, 3))):
        words += [word, *(beside for beside in BESIDE.get(word, ()) if draw.random() < 0.4)]
    if draw.random() < 0.05:
        words.append(draw.choice(("title", "unknown", "$comment", "default")))
    draw.shuffle(words)
    whole = {word: given(draw, draft, word, depth) for word in dict.fromkeys(words)}
    if whole and draw.random() < 0.02:
        whole[draw.choice(list(whole))] = value(draw, 1)
    return whole


def whole(draw, draft: int):
    """A schema that names its draft, or not, with the parts it may refer to."""
    made = schema(draw, draft)
    if not isinstance(made, dict):
        return made
    if "$ref" in str(made) or draw.random() < 0.1:
        for word in ("definitions", "$defs"):
            made.setdefault(word, {name: schema(draw, draft, 1) for name in ("a", "b", "é", "a b")})
        made["unknown"] = {"a": schema(draw, draft, 1), "b": [value(draw, 1)]}
    if draft < 2020 or draw.random() < 0.3:
        address = DRAFTS[draft].ID_OF(DRAFTS[draft].META_SCHEMA)
        made = {"$schema": draw.choice((address, address, address.rstrip("#"), address.rstrip("#") + "#")), **made}
    return made


@contextlib.contextmanager
def in_order():
    """jsonschema goes through the properties it does not know in the order of a set, which changes with each start."""
    words = jsonschema._keywords
    words.set = lambda names: list(dict.fromkeys(names))
    try:
        with warnings.catch_warnings():
            warnings.simplefilter("ignore")
            yield
    finally:
        del words.set


def kind(error: Exception) -> str:
    return "PatternError" if type(error).__name__ == "error" else type(error).__name__


def read(document: str):
    """The validator of a schema, or why there is none."""
    given = json.loads(document)
    try:
        cls = validators.validator_for(given)
        cls.check_schema(given)
        return cls(given, registry=Registry()), {}
    except Exception as error:
        return None, {"kind": kind(error), "why": str(error) if isinstance(error, exceptions.SchemaError) else ""}


def checked(validator, document: str) -> dict:
    """What is wrong with a value."""
    try:
        wrong = exceptions.best_match(validator.iter_errors(json.loads(document)))
    except Exception as error:
        return {"value": document, "kind": kind(error)}
    return {"value": document} if wrong is None else {"value": document, "message": wrong.message, "text": str(wrong)}


@answers(SCHEMA, "checks", count=230)
def checks(draw, count):
    """
    Schemas of every draft, and what is wrong with values by them. Items that are to be unique hold no NaN: jsonschema sorts
    them and compares neighbours, and where a sort leaves a number that has no order depends on how it goes about it.
    """
    with in_order():
        for _ in range(count):
            document = json.dumps(whole(draw, draw.choice(tuple(DRAFTS))))
            validator, refused = read(document)
            values = [] if refused else [checked(validator, json.dumps(value(draw))) for _ in range(draw.randint(2, 5))]
            if "uniqueItems" in document:
                values = [one for one in values if "NaN" not in one["value"]]
            if len(document) < 1500:
                yield {"schema": document, **refused, "values": [one for one in values if len(one.get("text", "")) < 1500]}


INTEGER, STRING = {"type": "integer"}, {"type": "string"}
EACH = (  # what a word is given, with what it goes with, and values on both sides of it
    ({"contains": INTEGER, "minContains": 2, "maxContains": 3}, ([], ["a"], [1, "a"], [1, 2], [1, 2, 3, "a"], [1, 2, 3, 4, 5], {"a": 1})),
    ({"contains": INTEGER, "minContains": 0}, ([], ["a"], [1])),
    ({"contains": INTEGER, "maxContains": 1}, ([], ["a"], [1], [1, "a", 2])),
    ({"contains": False}, ([], [1])),
    *(({word: by}, (0, 1, -1, 0.5, 1e308, float("nan"), float("inf"), 5e-324, 7, 7.5, True, "a", *((10 ** 309,) if by == 0.1 else ()))) for word in ("multipleOf", "divisibleBy") for by in (3, 0.1, 5e-324, 10 ** 30)),
    *(({word: 1, f"exclusive{word.capitalize()}": alone}, (0, 1, 1.0, 2, 0.5, True, "a", float("nan"))) for word in ("minimum", "maximum") for alone in (True, False)),
    *(({word: by}, (0, 1, 1.5, 2, 10 ** 30, 1e30, "a")) for word in ("minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum") for by in (1, 1.5, 1e30)),
    *(({word: by}, ("", "a", "ab", "\U0001f600", [], [1], [1, 2], [1, 2, 3], {}, {"a": 1}, {"a": 1, "b": 2}, 1)) for word in ("minLength", "maxLength", "minItems", "maxItems", "minProperties", "maxProperties") for by in (0, 1)),
    ({"uniqueItems": True}, ([float("nan"), float("nan")], [1, float("nan")], [1, 1, float("nan")], [[float("nan")], [float("nan")]])),  # no sort moves these
    ({"pattern": "^a+$"}, ("a", "ba", "", 1)),
    ({"format": "date"}, ("2026-13-13", 1)),
    ({"const": 1}, (1, 1.0, True, "1", None)), ({"const": [0, {"a": False}]}, ([0, {"a": False}], [False, {"a": 0}], [0.0, {"a": False}])), ({"const": None}, (None, 0)),
    ({"enum": [0, "a", [True]]}, (0, False, "a", [True], [1], 0.0)), ({"enum": [False]}, (0, False)), ({"enum": []}, (1,)),
    ({"type": "integer"}, (1, 1.0, 1.5, True, 1e30, float("inf"), "1")), ({"type": "number"}, (1, 1.5, True, "1")), ({"type": ["string", "null"]}, ("a", None, 1)), ({"type": "any"}, (1,)),
    *(({"type": word}, (None, True, 1, "a", [], {})) for word in ("array", "boolean", "null", "object", "string")),
    ({"type": [{"type": "integer", "minimum": 2}, "string"]}, (1, 2, "a", None)), ({"type": [{"properties": {"a": INTEGER}}]}, ({"a": "b"}, {"a": 1})), ({"type": INTEGER}, (1, "a")), ({"type": {"minimum": 2}}, (1, 2)),
    ({"disallow": ["integer", {"type": "string", "minLength": 2}]}, (1, "a", "ab", None)), ({"disallow": "integer"}, (1, "a")),
    ({"extends": {"minimum": 2}}, (1, 2)), ({"extends": [{"minimum": 2}, INTEGER]}, (1, 2.5, 2)),
    ({"required": ["a", "b"]}, ({}, {"a": 1}, {"a": 1, "b": 2}, [])), ({"required": True}, ({}, 1)),
    ({"properties": {"a": INTEGER, "b": {"required": True}}}, ({}, {"a": "a"}, {"a": 1}, {"b": 1}, [1])), ({"properties": {"a": {"required": True, "type": "string"}}}, ({}, {"a": 1}, {"a": "a"})),
    ({"patternProperties": {"^a": INTEGER, "b$": STRING}}, ({"a": 1}, {"ab": 1}, {"ab": "a"}, {"c": None}, [1])),
    ({"properties": {"a": {}}, "patternProperties": {"^b": {}, "^c": {}}, "additionalProperties": False}, ({"a": 1}, {"a": 1, "b": 1, "cc": 1}, {"d": 1}, {"e": 1, "d": 1, "a": 1}, [1])),
    ({"properties": {"a": {}}, "additionalProperties": False}, ({"a": 1}, {"b": 1}, {"b": 1, "c": 1})), ({"additionalProperties": INTEGER}, ({"a": 1}, {"a": "a", "b": None})), ({"patternProperties": {"a": {}}, "additionalProperties": False}, ({"b": 1},)),
    ({"propertyNames": {"maxLength": 1}}, ({"a": 1}, {"ab": 1}, {}, 1)), ({"propertyNames": False}, ({"a": 1}, {})),
    ({"dependencies": {"a": "b", "c": ["a", "b"], "b": INTEGER}}, ({"a": 1}, {"c": 1}, {"b": 1}, {"a": 1, "b": 1}, {}, 1)), ({"dependencies": {"a": ["b"], "c": True}}, ({"a": 1}, {"c": 1}, {"a": 1, "b": 2}, 1)), ({"dependencies": {"a": "b"}}, ({"a": 1}, {"a": 1, "b": 2})),
    ({"dependentRequired": {"a": ["b", "c"], "d": []}}, ({"a": 1}, {"a": 1, "b": 1}, {"d": 1}, {}, 1)), ({"dependentSchemas": {"a": {"required": ["b"]}, "c": False}}, ({"a": 1}, {"c": 1}, {"a": 1, "b": 1}, {}, 1)),
    ({"items": INTEGER}, ([], [1], [1, "a", None], {"a": 1})), ({"items": [INTEGER, STRING]}, ([], [1], ["a", 1], [1, "a", None])), ({"items": False}, ([], [1])), ({"items": True}, ([], [1])), ({"items": []}, ([], [1])),
    ({"items": [INTEGER], "additionalItems": False}, ([1], [1, 2], [1, 2, 3])), ({"items": [INTEGER], "additionalItems": STRING}, ([1], [1, 2], [1, "a"])), ({"items": INTEGER, "additionalItems": False}, ([1, 2],)), ({"additionalItems": False}, ([1, 2],)),
    ({"prefixItems": [INTEGER, STRING]}, ([], ["a"], [1, 1], [1, "a", 2], 1)), ({"prefixItems": [INTEGER], "items": False}, ([1], [1, 2], [1, 2, 3])), ({"prefixItems": [INTEGER], "items": STRING}, ([1, "a"], [1, 2])),
    ({"uniqueItems": True}, ([], [1, 1.0], [1, True], [0, False], ["a", "a"], [[1], [True], [1]], [{"a": 1}, {"a": 1.0}], [None, "a", None], [1, 2], "aa")), ({"uniqueItems": False}, ([1, 1],)),
    ({"allOf": [INTEGER, {"minimum": 2}]}, (1, 1.5, "a", 2)), ({"anyOf": [INTEGER, {"minLength": 2}]}, (1, "a", "ab", 1.5)), ({"anyOf": [INTEGER, STRING]}, (None, 1)), ({"anyOf": [{"properties": {"a": INTEGER}}, {"properties": {"a": {"minLength": 2}}}]}, ({"a": "a"}, {"a": None})),
    ({"oneOf": [INTEGER, {"minimum": 2}, {"multipleOf": 2}]}, (1, 2, 4, "a", 1.5, 3)), ({"oneOf": [INTEGER, STRING]}, (None, 1)), ({"oneOf": [{"required": ["a"]}, {"required": ["b"]}]}, ({}, {"a": 1}, {"a": 1, "b": 1})),
    ({"not": INTEGER}, (1, "a")), ({"not": {"not": INTEGER}}, (1, "a")), ({"not": {}}, (1,)), ({"not": True}, (1,)),
    ({"if": INTEGER, "then": {"minimum": 2}, "else": {"minLength": 2}}, (1, 2, "a", "ab")), ({"if": INTEGER, "else": False}, (1, "a")), ({"if": INTEGER, "then": False}, (1, "a")), ({"then": False, "else": False}, (1,)),
    ({"unevaluatedItems": False, "items": True}, ([1],)), ({"unevaluatedProperties": False}, ({"a": 1, "b": 2}, {}, 1)), ({"unevaluatedProperties": STRING}, ({"a": 1, "b": "b"},)), ({"unevaluatedItems": STRING}, ([1, "a"],)),
)


@answers(SCHEMA, "words", count=1)
def words(draw, count):
    """Each word of each draft, with values on both sides of what it says."""
    with in_order():
        for draft, by in DRAFTS.items():
            for made, values in EACH:
                document = json.dumps({"$schema": by.META_SCHEMA["$schema"], **made})
                if not set(made) & set(by.VALIDATORS):
                    continue
                validator, refused = read(document)
                refused.pop("why", None) if len(refused.get("why", "")) > 700 else None
                yield {"schema": document, **refused, "values": [] if refused else [said(checked(validator, json.dumps(one))) for one in values]}


HOLDERS = ("$defs", "additionalItems", "additionalProperties", "allOf", "anyOf", "contains", "contentSchema", "definitions", "dependencies", "dependentSchemas", "else", "extends", "if", "items", "not", "oneOf",
           "patternProperties", "prefixItems", "properties", "propertyNames", "then", "type", "unevaluatedItems", "unevaluatedProperties", "unknown")
STEPS = ("0", "2", "3", "-0", "-1", "-3", "-4", " 1 ", "+1", "+-1", "0_1", "1_", "_1", "0__1", "a", "1a", "", "1.0", "99999999999999999999", "-99999999999999999999")
LONG = {"minLength": 3}


def corners():
    """Where two rules meet, which a schema made up seldom comes to: a draft, a schema of it, values."""
    for draft in DRAFTS:
        word = "id" if draft < 6 else "$id"
        one, other = {word: "one.json", "enum": [1]}, {word: "other.json", "enum": [2]}
        for holder in HOLDERS:  # which words have schemas in them, that an address leads to
            for held in (one, [{}, one], {"a": {}, "b": one}):
                yield draft, {"$ref": "one.json", holder: held}, (2,)
        for beside in ({"additionalItems": False, "additionalProperties": False}, {"dependencies": {}}, {"dependencies": {"b": ["c"], "a": other}}, {"dependencies": {"a": other, "b": ["c"]}}, {"items": True}, {"items": []}):
            yield draft, {"$ref": "one.json", **beside, "definitions": {"a": one}}, (2,)
            yield draft, {"$ref": "other.json", **beside, "definitions": {"a": one}}, (3,)
        for name, thing in (("title", "ab"), ("minimum", 5), ("required", ["a"]), ("uniqueItems", True), ("default", None), ("properties", {"a": {"enum": [1]}}), ("enum", [5, "a", None, True, ["a"], {"enum": [2]}])):
            for step in ("", "/0", "/a", "/3", "/5") if name == "enum" else ("", "/0", "/a"):
                yield draft, {"$ref": f"#/{name}{step}", name: thing}, (2,)
        for step in STEPS if draft in (7, 2020) else ():
            yield draft, {"$ref": f"#/enum/{step}", "enum": [{"enum": [1]}, {"enum": [2]}, {"enum": [3]}]}, ({"enum": [3]},)
        yield draft, {"$ref": "one.json", "additionalItems": False, "additionalProperties": one}, (2,)
        yield draft, {"$ref": "one.json", "dependencies": {"a": one}}, (2,)
        for thing in (5, None, "ab", ["a"], {"type": 5}, {"type": [None]}, {"type": {"a": 1}}, {"type": [["a"]]}, {"type": [{"a": 1}]}):  # no draft looks at what is under a word it has not
            yield draft, {"$ref": "#/unknown/a", "unknown": {"a": {"properties": {"a": thing}}}}, ({"a": 1}, {"b": 1})
        for named in ({word: "#x"}, {"$anchor": "x"}):  # what a name leads to refers from where it is
            yield draft, {word: "http://example.com/root.json", "$ref": "two/one.json#x", "definitions": {
                "a": {word: "two/one.json", "definitions": {"b": {**named, "properties": {"a": {"$ref": "three.json"}}}, "c": {word: "three.json", "enum": [1]}}}, "d": {word: "three.json", "enum": [2]}}}, ({"a": 3},)
        for choice in ("anyOf", "oneOf"):  # of the causes of a choice, the one about a value of the type asked
            yield draft, {choice: [{"type": "string", **LONG}, {"type": "integer", "minimum": 5}, {"type": ["array", "null"]}]}, (3, "a", None, [], 1.5, {})
            yield draft, {choice: [{"type": "integer", "minimum": 5}, {"type": "string", **LONG}]}, (3, "a", None)
            yield draft, {choice: [{"type": "integer", "minimum": 5}, {"type": "integer", "maximum": 1}]}, (3, "a")
            yield draft, {choice: [{"minimum": 5}, {"type": "integer", "maximum": 1}]}, (3,)
            yield draft, {choice: [{"type": ["string", "integer"], "minimum": 5}, {"type": ["boolean"], **LONG}]}, (3, "a")
            yield draft, {"properties": {"a": {choice: [{"type": "string"}, {"properties": {"b": {"type": "string"}, "c": {"enum": [1]}}}]}}}, ({"a": {"b": 1}}, {"a": {"b": 1, "c": 2}}, {"a": 1})
        yield draft, {"enum": [{"a": 1}, {"b": None}]}, ({"a": 1}, {"a": 2}, {"a": None}, {"b": None}, {"b": 1}, {"a": 1, "b": None})
        yield draft, {"const": {"a": [1, {"b": None}]}}, ({"a": [1, {"b": None}]}, {"a": [1, {"c": None}]}, {"a": [1, {"b": 1}]}, {"b": [1, {"b": None}]})
        yield draft, {"uniqueItems": True}, ([{"a": 1}, {"a": 2}], [{"a": None}, {"b": None}], [{"a": 1, "b": 2}, {"b": 2, "a": 1}], [[1, 2], [1, 2]], [[2], [1], [2]], [3, 1, 2, 1.0])
        for by in (2, 0.5, 2.0):
            yield draft, {"multipleOf" if draft > 3 else "divisibleBy": by}, (4.0, 3.0, 4.5, 4, 3, 1e400, -1e400)
        yield draft, {"type": "integer"}, (-1e400, -1.0, -1.5, -7)
        yield draft, {"type": ["string", "integer"]}, (True, 1.0, "a")
        yield draft, {"properties": {"a": {"type": "string", "required": True}, "b": {"type": "string", "required": True}} if draft == 3 else {"a": STRING, "b": STRING}}, ({}, {"b": 1}, {"a": 1}, {"a": 1, "b": 1}, {"a": "a", "b": 1})
    root = "http://example.com/root.json"
    inner = {"$id": "one.json", "type": "object", "properties": {"a": {"$recursiveRef": "#"}}}
    for anchored in (True, False):
        for within in ({"$recursiveAnchor": True}, {"$recursiveAnchor": False}, {}):
            yield 2019, {"$id": root, "$recursiveAnchor": anchored, "$ref": "one.json", "required": ["a"], "$defs": {"a": {**inner, **within}}}, ({"a": {}}, {"a": {"a": 1}}, {"a": 1})
            yield 2019, {"$id": root, "$recursiveAnchor": anchored, "$ref": "two.json", "required": ["a"], "$defs": {
                "a": {**inner, **within}, "b": {"$id": "two.json", "$ref": "one.json", "maxProperties": 1}}}, ({"a": {}}, {"a": {"a": {}}}, {"a": {"b": 1, "a": {}}})
    for first, second in (("$dynamicAnchor", "$dynamicAnchor"), ("$anchor", "$dynamicAnchor"), ("$dynamicAnchor", "$anchor"), ("title", "$dynamicAnchor"), ("$dynamicAnchor", "title")):
        yield 2020, {"$id": root, "$ref": "two.json", "$defs": {
            "leaf": {first: "leaf", "enum": [1]}, "b": {"$id": "two.json", "$ref": "one.json", "$defs": {"leaf": {second: "leaf", "enum": [2]}}},
            "a": {"$id": "one.json", "properties": {"a": {"$dynamicRef": "#leaf"}}, "$defs": {"leaf": {"$dynamicAnchor": "leaf", "enum": [3]}}}}}, ({"a": 1}, {"a": 2}, {"a": 3})
    for word in ("$ref", "$dynamicRef"):  # a schema that takes an address of the drafts' own
        for address in ("https://json-schema.org/draft/2020-12/meta/core", "https://json-schema.org/draft/2020-12/schema", root):
            for named in ("$anchor", "$dynamicAnchor"):
                yield 2020, {"$id": address, word: "#meta", "$defs": {"a": {named: "meta", "enum": [1]}}}, (1, 2, {"$id": 5})
                yield 2020, {"$id": address, word: "https://json-schema.org/draft/2020-12/meta/core#meta", "$defs": {"a": {named: "meta", "enum": [1]}, "b": {"$ref": "nowhere.json"}}}, (1, 2, {"$id": 5})
    core = "https://json-schema.org/draft/2020-12/meta/core"
    for named, reference in (("$anchor", "#x"), ("$dynamicAnchor", "#x"), ("$id", "one.json"), ("title", "#/$defs/a")):  # the drafts' own is found first, until the whole schema was gone through
        yield 2020, {"$id": root, "$ref": reference, "$defs": {"a": {named: reference.lstrip("#"), "$ref": core}, "b": {"$id": core, "enum": [1]}}}, (1, 2, {"$id": 5})
    for draft in (2019, 2020):
        some = {"b": {"properties": {"b": True}}, "a": {"properties": {"a": True, "c": True}}}
        yield draft, {"dependentSchemas": some, "unevaluatedProperties": False}, ({"a": 1}, {"b": 1}, {"a": 1, "c": 1}, {"c": 1})
        yield draft, {"anyOf": [{"type": "string"}, {"properties": {"a": INTEGER}}, {"properties": {"b": True}}], "unevaluatedProperties": False}, ({"a": 1}, {"a": "a", "b": 1}, {"a": 1, "b": 1})
        yield draft, {"if": {"properties": {"a": INTEGER}, "required": ["a"]}, "then": {"properties": {"b": True}}, "else": {"properties": {"c": True}}, "unevaluatedProperties": False}, ({"a": 1, "b": 1}, {"a": 1, "c": 1}, {"b": 1}, {"c": 1})
        yield draft, {"if": {"properties": {"a": INTEGER}}, "else": {"properties": {"c": True}}, "unevaluatedProperties": False}, ({"a": 1}, {"a": "a", "c": 1}, {"c": 1})
        yield draft, {"additionalProperties": {"type": "integer"}, "unevaluatedProperties": False}, ({"a": 1}, {"type": 1}, {"a": "a"})
        yield draft, {"allOf": [{"additionalProperties": True}], "unevaluatedProperties": False}, ({"a": 1},)
        yield draft, {"allOf": [{"unevaluatedProperties": {"type": "integer"}, "properties": {"b": True}}], "unevaluatedProperties": False}, ({"a": 1}, {"b": "b", "a": 1}, {"type": 1})
    # A part with an address of its own refers to a name of the draft's own schema: whether that address is known by then.
    for own in ({}, {"$id": "http://a.b/r"}):
        for word in ("$ref", "$dynamicRef"):
            part = {"$id": "/four", word: "https://json-schema.org/draft/2020-12/meta/core#meta"}
            for before in ({}, {"$ref": "#here", "$defs": {"a": {"$anchor": "here"}}}, {"$ref": "/four"}):
                yield 2020, {**own, **before, "properties": {"a": part}}, ({"a": {"b": 1}}, {"a": {"$id": 1}})
            yield 2020, {**own, "properties": {"a": {"$id": "/four", "$ref": "#x", "$defs": {"x": {**part, "$id": "five", "$anchor": "x"}, "y": {**part, "$id": "four", "$anchor": "x"}}}}}, ({"a": {"b": 1}}, {"a": {"$id": 1}})


@answers(SCHEMA, "followed", count=1)
def followed(draw, count):
    """Through which words a pointer comes to a part that refers from its own address."""
    with in_order():
        for draft in DRAFTS:
            word = "id" if draft < 6 else "$id"
            part = {word: "t/1", "properties": {"a": {"$ref": "3"}}}
            for holder in HOLDERS:
                for pointer, held in (("", part), ("/1", [{}, part]), ("/b", {"a": {}, "b": part})):
                    document = json.dumps({"$schema": DRAFTS[draft].META_SCHEMA["$schema"], word: "http://a.b/r", "$ref": f"#/{holder}{pointer}", holder: held,
                                           "definitions" if holder != "definitions" else "$defs": {"2": {word: "3", "enum": [2]}, "3": {word: "http://a.b/t/3", "enum": [3]}}})
                    validator, refused = read(document)
                    if not refused:
                        yield {"schema": document, "values": [said(checked(validator, '{"a": 1}'))]}


@answers(SCHEMA, "corners", count=1)
def cornered(draw, count):
    """Where two rules of a draft meet."""
    with in_order():
        for draft, made, values in corners():
            document = json.dumps({"$schema": DRAFTS[draft].META_SCHEMA["$schema"], **made})
            validator, refused = read(document)
            if not refused:
                yield {"schema": document, "values": [said(checked(validator, json.dumps(one))) for one in values]}


def said(one: dict) -> dict:
    """The answer without its long text."""
    return {key: text for key, text in one.items() if key != "text"}


def looked_at(draw, draft: int, of: str, depth: int = 0) -> dict:
    """A schema that looks at some items, or some properties, itself or by those it is made of."""
    inside = ("allOf", "anyOf", "oneOf", "if", "$ref", "$recursiveRef" if draft == 2019 else "$dynamicRef")
    own = (("items", "items", "additionalItems", "contains", "prefixItems", "prefixItems") if of == "items" else
           ("properties", "properties", "patternProperties", "additionalProperties", *(("dependentSchemas",) * 2 if depth < 4 else ())))
    around = {"$recursiveRef": "#"} if draft == 2019 else {"$dynamicRef": "#node"}  # of a member: of the whole itself, it never ends
    members = (True, {}, {"type": "integer"}, {"type": "string"}, False, around, {**around, "unevaluated" + of.capitalize(): False})
    made = {}
    for word in draw.sample((*own, *(inside if depth < 3 else ())), draw.randint(1, 3)):
        if word in ("allOf", "anyOf", "oneOf"):
            made[word] = [draw.random() < 0.5 if draw.random() < 0.1 else looked_at(draw, draft, of, depth + 1) for _ in range(draw.randint(1, 3))]
        elif word == "if":
            made["if"] = looked_at(draw, draft, of, depth + 1)
            made |= {branch: looked_at(draw, draft, of, depth + 1) for branch in ("then", "else") if draw.random() < 0.8}
        elif word == "$ref":
            made[word] = draw.choice(("#/$defs/a", "#/$defs/b", "#/$defs/a", "#/$defs/true", "#/$defs/other", "#/$defs/none"))
        elif word == "$dynamicRef":
            made[word] = draw.choice(("#/$defs/a", "#/$defs/b", "#leaf", "#leaf", "#leaf", "#node" if draw.random() < 0.2 else "#leaf"))
        elif word == "$recursiveRef":
            if draw.random() < 0.1:
                made[word] = "#"
        elif word == "dependentSchemas":
            made[word] = {draw.choice("abc"): looked_at(draw, draft, of, depth + 1) for _ in range(draw.randint(1, 2))}
        elif word in ("properties", "patternProperties"):
            made[word] = {draw.choice("abc"): draw.choice(members) for _ in range(draw.randint(1, 2))}
        elif word == "prefixItems" or word == "items" and draft == 2019 and draw.random() < 0.7:
            made[word] = [draw.choice((*members[:4], *members[5:])) for _ in range(draw.randint(1, 3))]
        else:
            made[word] = draw.choice((True, {"type": "integer"}, {"type": "string"}, {"enum": ["a", 1]}, {"required": ["a"]}, False))
    if draw.random() < (0.15 if depth else 1):
        made["unevaluated" + of.capitalize()] = draw.choice((False, False, False, True, {"type": "string"}, {"minimum": 2}, {"allOf": [{"type": "string"}, {"maxLength": 0}]}))
    return made


@answers(SCHEMA, "evaluated", count=90)
def evaluated(draw, count):
    """What no word of a schema looked at, by the two drafts that ask it."""
    with in_order():
        for _ in range(count):
            draft, of = draw.choice((2019, 2020)), draw.choice(("items", "properties"))
            made = {"$schema": f"https://json-schema.org/draft/{'2019-09' if draft == 2019 else '2020-12'}/schema", **looked_at(draw, draft, of)}
            made["$defs"] = {name: looked_at(draw, draft, of, 3) for name in "ab"} | {"true": True, "other": {
                "$schema": f"https://json-schema.org/draft/{'2019-09' if draft == 2020 else '2020-12'}/schema", **looked_at(draw, draft, of, 3)}, "none": {}}
            if draft == 2020:
                made["$defs"]["b"]["$dynamicAnchor"] = "leaf"
            if draw.random() < 0.8:
                made |= {"$recursiveAnchor": True} if draft == 2019 else {"$dynamicAnchor": "node"}
            document = json.dumps(made)
            validator, refused = read(document)
            members = [1, 2, "a", "b", None, [1], [1, "a"], {"a": 1}, {"a": 1, "b": "a"}]
            values = [[draw.choice(members) for _ in range(draw.randint(1, 4))] if of == "items" else
                      {name: draw.choice(members) for name in draw.sample("abcd", draw.randint(1, 4))} for _ in range(5)]
            yield {"schema": document, **refused, "values": [] if refused else [said(checked(validator, json.dumps(value))) for value in values]}


ROOTS = ("http://example.com/root.json", "http://example.com/a/b/", "urn:example:root", "root.json", "http://example.com", "http://example.com/root#", "")
IDS = ("one.json", "two/", "http://other.example/three", "/four", "../five", "six#", "?seven", "http://example.com/a/eight.json", "urn:example:nine", "./ten/../ten")
PLACES = ("definitions", "properties", "allOf", "items", "additionalProperties", "not", "dependencies", "unknown", "$defs", "prefixItems", "contains", "extends",
          "patternProperties", "additionalItems", "if", "anyOf")
TOLD = ({"type": "string"}, {"type": "integer"}, {"enum": ["a", 1]}, {"minimum": 2}, {"required": ["a"]}, {"maxLength": 1}, {})


def addressed(draw, draft: int) -> dict:
    """A schema whose parts have addresses and names of their own, and refer to one another."""
    word = "id" if draft < 6 else "$id"
    ids, names = draw.sample(IDS, len(IDS)), ["w", "x", "y", "z"]
    odd = ("#", "#/", "#nowhere", "one.json#x", "http://example.com/nowhere", "#/definitions/%61", "#/definitions/~01", "#/unknown/~1b", "#/items/0", "#/items/-1", "#/items/ 1_0 ",
           "#/items/9", "#/items/a", "#/title/0", "#/title/9", "#/$schema/1/0", "#/minimum/0", "#/allOf/0/not", "#a/b", "root.json", "root.json#x",
           "http://example.com/root.json#/definitions/a", DRAFTS[draw.choice(tuple(DRAFTS))].ID_OF(DRAFTS[draft].META_SCHEMA) or "#",
           "https://json-schema.org/draft/2020-12/meta/core", "https://json-schema.org/draft/2020-12/meta/core#meta", "https://json-schema.org/draft/2020-12/schema#/$defs/a")
    references = ["#node"] if draft == 2020 else []

    def part(depth: int, base: bool = False) -> dict:
        made = dict(draw.choice(TOLD))
        if base or ids and draw.random() < 0.4:
            made[word] = ids.pop()
            references.extend((made[word], made[word] + "#x", made[word] + "#/not", made[word] + "#/definitions/a"))
            if draw.random() < 0.6:
                made |= {"$dynamicAnchor": "node"} if draft == 2020 else {"$recursiveAnchor": draw.random() < 0.8} if draft == 2019 else {}
        elif names and draw.random() < 0.3:
            references.append("#" + names[-1])
            made |= {word: "#" + names.pop()} if draft < 2019 else {draw.choice(("$anchor", "$dynamicAnchor") if draft == 2020 else ("$anchor",)): names.pop()}
        if draw.random() < 0.5:
            made["$dynamicRef" if draft == 2020 and draw.random() < 0.5 else "$recursiveRef" if draft == 2019 and draw.random() < 0.4 else "$ref"] = ""
        if draw.random() < 0.06:
            made["$schema"] = DRAFTS[draw.choice(tuple(DRAFTS))].META_SCHEMA["$schema"]
        if depth < 2:
            for place in draw.sample(PLACES, draw.choice((0, 1, 1, 2))):
                made[place] = held(place, depth + 1)
        return made

    def held(place: str, depth: int):
        if place in ("allOf", "prefixItems", "anyOf") or place in ("items", "extends") and draft < 2020 and draw.random() < 0.6:
            return [part(depth) for _ in range(draw.randint(1, 2))]
        if place in ("definitions", "$defs", "properties", "dependencies", "unknown", "patternProperties"):
            return {name: part(depth) for name in ("a", *draw.sample(("b", "~1", "/b", "c d"), draw.randint(0, 2)))}
        return part(depth)

    def places(at, path: str = "#"):
        """The pointer of each part."""
        for key, member in at.items() if isinstance(at, dict) else enumerate(at):
            if isinstance(member, (dict, list)) and key != "required":
                here = f"{path}/{str(key).replace('~', '~0').replace('/', '~1')}"
                if isinstance(member, dict):
                    yield here
                yield from places(member, here)

    def refer(at, pointers):
        """Each reference is chosen once every address is known."""
        for key, member in at.items() if isinstance(at, dict) else enumerate(at) if isinstance(at, list) else ():
            if key in ("$ref", "$dynamicRef"):
                at[key] = draw.choice(odd if draw.random() < 0.12 else references if references and draw.random() < 0.6 else pointers)
            elif key == "$recursiveRef":
                at[key] = "#"
            else:
                refer(member, pointers)

    root = {"$schema": DRAFTS[draft].META_SCHEMA["$schema"], "title": "ab", **({word: draw.choice(ROOTS)} if draw.random() < 0.7 else {}), "definitions": held("definitions", 1)}
    if draw.random() < 0.5:
        root |= {"$dynamicAnchor": "node"} if draft == 2020 else {"$recursiveAnchor": True} if draft == 2019 else {}
    if ids and draw.random() < 0.6:
        root["definitions"]["tree"] = part(1, base=True)
    root |= {place: held(place, 1) for place in draw.sample(PLACES[1:], draw.randint(1, 3))}
    if draft > 7 or draw.random() < 0.3:
        root["$ref"] = ""
    pointers = list(places(root))
    refer(root, pointers + [root[word].rstrip("#") + pointer for pointer in pointers for _ in range(3) if root.get(word)])
    return root


@answers(SCHEMA, "references", count=140)
def references(draw, count):
    """Where references lead, in schemas whose parts have addresses and names."""
    with in_order():
        for _ in range(count):
            document = json.dumps(addressed(draw, draw.choice(tuple(DRAFTS))))
            validator, refused = read(document)
            values = [] if refused else ["1", '"ab"', '{"a": {"b": 1}}', '[1, "a", [3]]']
            yield {"schema": document, **refused, "values": [said(checked(validator, value)) for value in values]}


STARTS = ("http://example.com", "https://example.com/a/b", "HTTP://EXAMPLE.com/a/", "http://example.com:80/a//b/c", "urn:example:root", "file://host/a/b", "a", "a/b/c", "/a/b", "",
          "http://user@example.com/x", "http://example.com/a?q=1", "http://\u00e9.example/a", "x+y:/a/b", " http://example.com/a", "mailto:a", "http://example.com/a/../b/./c")
ENDS = ("", "b", "b/c", "/b", "../b", "../../../b", "./b", ".", "..", "b/..", "b/.", "//other.example/b", "//other.example", "http://other.example/b", "HTTP:b", "urn:example:b", "b//c", "b?q=/x/../y", "?q",
        "b/../c/./d", " b", "b\tc", "b:c", "1b:c", "\u00e9", "%2E%2E/b", "b\\c")
FRAGMENTS = ("", "", "#x", "#/a/b", "#x#y", "#x?y")


@answers(SCHEMA, "addresses", count=1)
def addresses(draw, count):
    """An address told from another, and without its fragment: those that every Python reads alike."""
    for start in STARTS:
        for end in ENDS:
            yield {"base": start, "ref": end, **parsed(start, end + draw.choice(FRAGMENTS) if end and not end.endswith(" ") else end)}
    for start in ("http://example.com/a?q=1", "urn:example:root"):
        for end in HOSTS:
            yield {"base": start, "ref": end, **parsed(start, end)}


HOSTS = ("//[::1]/b", "//[::1]:80", "//a@[::1]/b", "//[fe80::1%en0]/b", "//[fe80::1%a%b]/b", "//[v1.a]/b", "//[v1.]/b", "//[vg.a]/b", "//[w1.a]/b", "//[v.a]/b", "//[a1.a]/b", "//[1v.a]/b", "//[::1/b", "//::1]/b",
         "//a[::1]/b", "//[::1]a/b", "//[1.2.3.4]/b", "//[::ffff:1.2.3.4]/b", "//]a[/b", "//[]/b", "//[a]/b", "///b", "///", "//?q", "http:/b", "http:///b", "http:b", "file:/b", "HTTP:/b", "Ab:c", "A0:c", "z9+:c",
         "http:?q", "http:", "x:/b", "x:///b", "//\u2100/b", "//a\uff0fb/c", "//a/\u2100", "git+ssh:/b", "Zz:b")

PIECES = ("http:", "https:", "HTTP:", "urn:", "mailto:", "file:", "x-y.z+1:", "1a:", ":", "", "", "//", "//example.com", "//user@example.com:80", "//EXAMPLE.com", "//[::1]", "//[::1]:80", "//[fe80::1%en0]",
          "//[v1.a]", "//[v1.]", "//[vx.a]", "//[V1f.a]:1", "//a@[::1]", "//[::1", "//::1]", "//a[::1]", "//[::1]a", "//[1.2.3.4]", "//[::ffff:1.2.3.4]", "//]a[", "//[]", "//\u00e9.example", "//\u2100", "//a\uff0fb", "///",
          "/", "/a", "/a/b", "a", "a/b/", "./", "../", ".", "..", "/..", "/../x", "a//b", "//", ";p", "a;p/b;q", "?", "?q", "?q=1&b=/x", "#", "#f", "#/a/b", "#a#b", " ", "\t", "\n", "\x00", "%41", "\u00e9", "\\")


@answers(SCHEMA, "newer_addresses", count=1500, image=True)
def newer_addresses(draw, count):
    """Addresses of any kind. Since 3.14 a part that is empty is told from one that is not there."""
    for _ in range(count):
        start, end = ("".join(draw.choice(PIECES) for _ in range(draw.randint(1, 4))) for _ in range(2))
        yield {"base": start, "ref": end, **parsed(start, end)}


def parsed(base: str, ref: str) -> dict:
    """What urllib makes of an address: told from another, the fragment taken off, and written again."""
    def said(function, *given):
        try:
            return {"is": function(*given)}
        except ValueError as error:
            return {"kind": type(error).__name__}
    return {"ref": ref, "joined": said(urllib.parse.urljoin, base, ref), "whole": said(lambda: list(urllib.parse.urldefrag(ref))), "again": said(lambda: [urllib.parse.urlsplit(ref).geturl(), ""])}


REFUSED = (  # one fault, then several at once: the one said is the one that tells the most
    {}, {"action": "buy"}, {"action": None}, {"indice": 100}, {"signal_timestamp": "25/11/2026 11:25"}, {"alert_timestamp": 1764069950}, {"confidence": 2.5}, {"confidence": "high"},
    {"action": "buy", "indice": 7, "signal_timestamp": "now"}, {"action": "check_positions_on_saxo_api"}, {"confidence": 1.5},
    {"signal_uuid": "f7991931-f7d9-4f84-908a-3ddc1c5ee42a", "received_timestamp": "2026-11-25T11:25:50.197Z"},
)
SIGNAL = {"action": "long", "indice": "us100", "signal_timestamp": "2026-10-13T14:03:00Z", "alert_timestamp": "2026-10-13T14:03:01Z"}
STAMPS = ("2026-10-13T14:03:00Z", "2026-10-13T14:03:00.123Z", "2026-10-13 14:03:00", "2026-10-13T14:03:00", "x2026-10-13T14:03:00Zx", "\u0662026-10-13T14:03:00Z", "", None, 1760364180, "2026-13-45T99:99:99Z")
BODY = {
    "action": ("long", "short", "close-long", "close-short", "close-position", "daily_stats", "ping_saxo_api", "check_positions_on_saxo_api", "Long", "long ", "", None, 1, ["long"], {"long": 1}, True),
    "indice": ("us100", "", None, 100, "\u00e9", ["us100"]), "signal_timestamp": STAMPS, "alert_timestamp": STAMPS, "mqsend_timestamp": STAMPS, "received_timestamp": STAMPS,
    "confidence": (0, 1, 1.0, 2, 2.0, 2.0000000000000004, 2.1, -0.0, -1, -0.5, 1e400, float("nan"), None, True, "1", [1], 10 ** 30), "signal_uuid": ("5f2c", "", None, 5, "not a uuid"),
    "strategy": ("x", None, {"a": [1, 2, 3]}),
}


@answers(SCHEMA, "signals", count=160)
def signals(draw, count):
    """A signal as the web server takes one, and as the trader handles one."""
    from src.schema.validators import _TRADING_ACTION, _WEBHOOK
    for body in ("long", None, [SIGNAL], {}, REFUSED[8], *({**SIGNAL, **changed} for changed in REFUSED)):
        yield {"by": "webhook", **checked(_WEBHOOK, json.dumps(body))}
        yield {"by": "trading_action", **checked(_TRADING_ACTION, json.dumps(body))}
    for i in range(count):
        body = dict(SIGNAL)
        for word in draw.sample(tuple(BODY), draw.choice((0, 1, 1, 2, 3))):
            body[word] = draw.choice(BODY[word])
        for word in draw.sample(tuple(body), draw.choice((0, 0, 0, 1, 2))):
            del body[word]
        if i % 20 == 0:
            body = draw.choice((None, [], [SIGNAL], "long", 5, 1.5, True, {}))
        yield {"by": "webhook" if i % 2 else "trading_action", **checked(_WEBHOOK if i % 2 else _TRADING_ACTION, json.dumps(body))}
