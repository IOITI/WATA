"""
What is given to a signal rule and what a Pine source declares (src/admin/ta_rules.py, src/admin/ta_scripts.py), the TA
engine's settings and tickers (src/ta_engine). Everything is made up. What is JSON in WATA is a text here, whose every
letter counts.
"""

import dataclasses
import json

from conformance.reference import answers, heard, raised

PINE = "internal/pine"


def written(function, *arguments) -> dict:
    """What a call gave, as JSON writes it, or what it raised."""
    found = raised(function, *arguments)
    return found if "error" in found else {"want": json.dumps(found["want"])}


# ── the engine's settings ──


class Configuration:
    def __init__(self, values):
        self._values = values

    def get_config_value(self, path, default=None):
        return self._values.get(path, default)


WHOLE_SETTINGS = {
    "history_days": (0, 30), "max_signal_age_seconds": (5, 3600), "stale_feed_seconds": (20, 3600), "run_timeout_seconds": (5, 600),
    "runner_memory_mb": (128, 4096), "shadow_runner_memory_mb": (128, 4096), "shadow_seconds_per_tick": (1, 8),
    "request_timeout_seconds": (1, 30), "monitoring_days": (1, 30),
}


@answers(PINE, "settings", count=300)
def settings(draw, count):
    from src.ta_engine.settings import SECTION, TaEngineSettings

    def read(values):
        found = TaEngineSettings.from_config(Configuration(values))
        return {**dataclasses.asdict(found), "restart_minute": found.restart_minute}

    def number(low, high):
        return draw.choice((low, high, draw.randint(low, high), draw.randint(low, high), low - 1, high + 1, 10 ** 30, True, None, float(low), str(low)))

    for asked in range(count):
        section = {}
        for name, (low, high) in WHOLE_SETTINGS.items():
            if draw.random() < 0.3:
                section[name] = number(low, high) if draw.random() < 0.25 else draw.randint(low, high)
        if draw.random() < 0.5:
            section["enabled"] = draw.choice((True, False, True, False, 1, None, "yes"))
        if draw.random() < 0.5:
            section["restart_time"] = draw.choice(("21:15", " 07:05 ", "00:00", "23:59", "24:00", "7:05", "", "  ", "21:15\n", "21:60", "2a:15", "+1:15",
                                                   "٢١:١٥", 2115, None, "21-15"))
        if draw.random() < 0.3:
            section["service_url"] = "http://elsewhere"  # no setting: it is the signal polling's
        values = {}
        if asked % 10:
            values[SECTION] = section if asked % 7 else draw.choice((None, [], "", 0, "off", [1], 7, True, {}))
        if draw.random() < 0.5:
            values["trade.config.signal_polling"] = draw.choice(({"service_url": "http://web:81//"}, {"service_url": "/"}, {"service_url": None}, {"service_url": 8.0},
                                                                 {"poll_interval": 1}, None, "web", [1], {"service_url": ["é", True, {"a": "b"}]}))
        yield {"config": json.dumps(values), **written(read, values)}


CLOCKS = ("21:15", "00:00", "23:59", "2115", "21-15", "21:5", "21:60", "23:60", "24:00", "25:00", "99:99", "", "9", "9:15", " 9:15", "9 :15", "21", "21:", "aa:bb", "2a:15",
          "+9:15", "-1:15", "00:-5", "01:-5", "- :15", "1_:15", "21:15:30", "21:15\n", "21:\n5", "٢١:١٥", "𝟐𝟏:𝟏𝟓", "²1:15", "é1:15", "\xa09:15", "\x859:15", "\x1c9:15")


@answers(PINE, "restart_times", count=200)
def restart_times(draw, count):
    """One typed by hand, which no configuration has checked, up to the days it makes."""
    from src.ta_engine.replay import engine_windows, restart_minute_of

    for asked in range(count):
        clock = CLOCKS[asked] if asked < len(CLOCKS) else "".join(draw.choice("0012345679:::-+ _٣é²\n\xa0\x1c") for _ in range(draw.randrange(7)))
        if asked >= len(CLOCKS) and draw.random() < 0.5:
            clock = f"{draw.randrange(-9, 30):02d}{draw.choice('::-. ٣')}{draw.randrange(-9, 80):02d}"
        try:
            minute = restart_minute_of(clock)
        except ValueError as refused:
            yield {"clock": clock, "refused": str(refused)}
            continue
        try:
            engine_windows(0, 1, minute)
        except ValueError as refused:
            assert str(refused).startswith("hour must be in 0..23")
            yield {"clock": clock, "refused": f"hour must be in 0..23, not {minute // 60}"}  # as 3.14 says it: 3.12 leaves the hour out
            continue
        yield {"clock": clock, "want": minute}


# ── what a script runs on ──

KEYS = {"CAPITAL_": ("US100", "us100", "EURUSD", "Us.100_A", "ı", "A" * 64, "A" * 65, "_A", "", "US100é"),
        "DUKASCOPY_": ("US100", "us100", "a-b_c", "A" * 32, "A" * 33, "-a", "", "ŉ", "İ"), "SAXO_": ("12", "1234567890", "7", "12345678901", "012", "", "1a", "٣")}
VARIANTS = (".ASK", ".ask", ".aſK", ".R60", ".r007", ".R1", ".R0", ".R000000", ".R1234567", ".R٣", ".BID", ".R", ".", "\n")


@heard(PINE, "ticker", "src.ta_engine.tickers:parse_ticker", "tests/test_ta_engine.py")
def ticker_asked(text) -> dict:
    from src.ta_engine.tickers import parse_ticker

    found = parse_ticker(text)
    return {"text": text, "want": None if found is None else [found.ref, found.side, found.range_ticks or 0, found.text()]}


@answers(PINE, "ticker", count=500)
def ticker(draw, count):
    for _ in range(count):
        feed, wild = draw.choice(tuple(KEYS)), draw.random() < 0.3
        name = draw.choice((feed.lower(), feed.title(), "CAPıTAL_", "ſaxo_", feed[:-1], "OANDA_", "")) if wild else feed
        text = draw.choice(("", "", "", " ", "CAPITAL:", "A:B:", "\u00a0")) + name + draw.choice(KEYS[feed][:None if wild else 4])
        text += "".join(draw.choice(VARIANTS[:None if wild else 6]) for _ in range(draw.choice((0, 0, 1, 1, 2, 3)))) + draw.choice(("", "", "", "\n", " ", ":" if wild else ""))
        yield ticker_asked(text)


@answers(PINE, "timeframe", count=300)
def timeframe(draw, count):
    from src.admin.ta_rules import timeframe_name, timeframe_seconds

    given = ["", "1", "0", "10S", "9S", "10s", "1440", "1441", "86400S", "86401S", "01", "1\n", "S", "1M", "60 ", "１", "+5", "999999", "1000000", "10K"]
    given += [f"{draw.randrange(1, 100_000)}{draw.choice(('', 'S', 's'))}" for _ in range(count - len(given))]
    for text in given:
        seconds = timeframe_seconds(text)
        length = draw.randrange(1, 90_000) if seconds is None else seconds
        yield {"text": text, "want": seconds, "length": length, "name": timeframe_name(length)}


# ── what is given to a rule ──

TEXTS = ("Long", "In Long", " Exit ", "", "  ", "é €", "a\nb\tc", "it's", 'say "x"', "\u00a0", "x" * 80, "y" * 81, "z" * 120, "ß" * 121, "\x1f", "\\")
ODD = (None, True, False, 0, 1, -1, 7, 60, 2.5, 60.0, float("nan"), float("inf"), 10 ** 30, "", "60", "bid", [], [1], {}, {"a": 1})


def a_value(draw):
    return draw.choice((draw.randint(-5, 5000), draw.uniform(-3, 3), True, False, draw.choice(TEXTS[:-5])) if draw.random() < 0.9 else ODD)


def an_input(draw):
    if draw.random() < 0.02:
        return draw.choice(ODD)
    place = draw.randrange(10_000)
    if draw.random() < 0.15:
        place = draw.choice((0, 1, 2, 3, 10, 21, 9999, "01", "1", "٣", "10000", "", "3 ", "\n", "4\n"))
    given = {"id": f"in_{place}"}
    if draw.random() < 0.02:
        given["id"] = draw.choice(ODD)
    if draw.random() < 0.6:
        given["var"] = draw.choice(("length", "_x9", "Tenkan", None, "ab" * 40)) if draw.random() < 0.95 else draw.choice(("9x", "a b", "a" * 81, "é", 3, ""))
    if draw.random() < 0.6:
        given["title"] = draw.choice(TEXTS[:-3] if draw.random() < 0.95 else (*TEXTS, *ODD))
    if draw.random() < 0.97:
        given["value"] = a_value(draw) if draw.random() < 0.3 else draw.choice((14, 2.0, True, "close"))
    return given


def an_alert(draw):
    if draw.random() < 0.02:
        return draw.choice(ODD)
    given = {"title": draw.choice(TEXTS if draw.random() < 0.05 else TEXTS[:3]) if draw.random() < 0.3 else f"Alert {draw.randrange(40)}", "action": draw.choice(("ignore", "long", "short", "close-position", "message"))}
    if draw.random() < 0.04:
        given[draw.choice(("title", "action"))] = draw.choice((*ODD, "buy", "Long"))
    return given


def bars_given(draw):
    if draw.random() < 0.5:
        return {"type": "time", "timeframe": draw.choice(("1", "5", "60", "120S", "45S", "10s", "90S", "1440", "9S", "0", "", "1M", 5, None))}
    return {"type": "range", "ticks": draw.choice((1, 60, 100_000, 100_001, 0, -5, 60.0, True, "60", None, 10 ** 30)) if draw.random() < 0.6 else draw.randint(1, 100_000)}


def asset_given(draw):
    return {"provider": draw.choice(("capital", "capital", "capital", "dukascopy", "", None, 7)),
            "key": draw.choice(("US100", "EURUSD", "us100", "A.B_1", "", "_A", "A" * 64, "A" * 65, "US100\n", None, 100))}


GIVEN = {
    "asset": asset_given, "bars": bars_given,
    "history_days": lambda draw: draw.choice((None, 0, 1, 30, 31, -1, True, 2.0, "3", 10 ** 30, [])),
    "inputs": lambda draw: [an_input(draw) for _ in range(draw.choice((0, 1, 2, 3, 5, 8)))],
    "alerts": lambda draw: [an_alert(draw) for _ in range(draw.choice((0, 1, 2, 3, 5, 8)))],
}


@answers(PINE, "checked", count=440)
def checked(draw, count):
    from src.admin import ta_rules

    asked = [("inputs", [1] * 201), ("inputs", [{"id": f"in_{i}", "value": i} for i in reversed(range(200))]), ("alerts", [1] * 101),
             ("alerts", [{"title": str(i), "action": "long"} for i in range(100)])]
    asked += [("inputs", [{"id": "in_7", "value": value}]) for value in (float("nan"), float("-inf"), "é" * 1000, "é" * 1001, None, [])]
    asked += [("inputs", [{"id": name, "value": 1} for name in named]) for named in (("in_5", "in_4\n", "in_3"), ("in_1", "in_2", "in_1"), ("in_1", "in_01"))]
    asked += [("inputs", [{"id": "in_7", "value": 1, "title": title}]) for title in ("é  " * 60, "é " * 61, "é " * 60 + "é")]
    asked += [("alerts", [{"title": "é" * length, "action": "long"}]) for length in (120, 121)]
    asked += [("bars", {"type": "range", "ticks": ticks}) for ticks in (0, 1, 100_000, 100_001)]
    for place in range(count):
        what = draw.choice(tuple(GIVEN)) if place % 3 == 0 else draw.choice(("inputs", "alerts"))
        asked.append((what, GIVEN[what](draw) if draw.random() < 0.96 else draw.choice(ODD)))
    for what, given in asked:
        yield {"what": what, "given": json.dumps(given), **written(getattr(ta_rules, f"checked_{what}"), given)}


# ── what a source declares ──

BLANKS = ("", "", " ", "\t", "\u00a0", "\x1c", "\u3000", "\x0b")


def a_source(draw):
    def blank():
        return draw.choice(BLANKS) if draw.random() < 0.99 else "\u200b"  # which is no blank

    def text():
        return draw.choice(('"Lib"', "'Lib'", '"My // lib"', "'it\\'s'", '" Spaced "', '""', '"unclosed', '"a\\"b"', "'é'", "name", '"L"'))

    version = f"{blank()}//{blank()}@version{blank()}={blank()}{draw.choice(('6', '6', '6', '5') if draw.random() < 0.8 else ('4', '006', '٦', '𝟞', '६', '66', '٠'))}{blank()}"
    if draw.random() < 0.05:
        version = draw.choice(("", "//@version 6", "// @Version=6", "//@version=", "//@version=6 x", "/@version=6"))
    kind = draw.choice(("indicator", "indicator", "strategy", "library", "library"))
    declared = f"{kind}{blank()}({blank()}{draw.choice(('', '', 'title = ', 'title=', chr(10)))}{text()}{draw.choice(('', ', overlay=true'))})"
    if draw.random() < 0.06:
        declared = draw.choice((" " + declared, "x = 1\n" + declared, "Indicator('x')", "study('x')", "indicator 'x'", "", "\t" + declared))
    lines = [declared]
    for _ in range(draw.choice((0, 1, 2, 3, 6))):
        names = f"{draw.choice(('User', 'a_1', 'ü'))}{blank()}/{blank()}{draw.choice(('Lib', 'Other', 'B2'))}{blank()}/{blank()}{draw.choice(('1', '12', '٣', '03', 'x', '9' * 18))}"
        lines.append(draw.choice((
            f"import {names}", f"import {names} as {draw.choice(('L', '_m2', '2x', 'é'))}{blank()}", f"import{blank()}{names}{draw.choice((' // used', ' x', ''))}", f" import {names}",
            'x = "a // b" // gone', "y = 'it\\'s // x' // gone", 'z = "unclosed // kept', "// a comment // of two", "plot(close)", "// import A/B/1", "/ / no", "a = 1 / 2",
            '"\\', "//", "é = 'ü' // ü", "\r", "import A/Lib/2 as\n  W",
        )))
    if draw.random() < 0.06:
        lines.insert(draw.randint(0, len(lines)), draw.choice(("//@PineTS", " // @PineTS strict", "//@PineTSx", "//@PineTS_", "x //@PineTS", "//@PineTS\u0301", "//@PineTS²", "//@pinets")))
    comments = ["", "// first", "/* no */", " ", "// @version of what"]
    head = [version, *(draw.choice(comments[:4 if draw.random() < 0.1 else 2]) for _ in range(draw.choice((0, 0, 1, 2))))]
    if draw.random() < 0.3:
        draw.shuffle(head)
    if draw.random() < 0.1:
        head.append("//@version=5")
    return "\n".join([*head, *lines]) + draw.choice(("", "\n", "\n\n", "\\", "//"))


@heard(PINE, "facts", "src.admin.ta_scripts:pine_facts", "tests/test_admin_ta.py", "tests/test_admin_ta_rules.py")
def facts_asked(source) -> dict | None:
    from src.admin.ta_scripts import MAX_SOURCE_BYTES, pine_facts, strip_comments

    if MAX_SOURCE_BYTES != 256 * 1024:
        return None  # a test's own limit

    def read():
        found = pine_facts(source)
        return {"kind": found.kind, "pine_version": found.pine_version, "library_name": found.library_name, "imports": list(found.imports)}

    return {"source": source, "code": strip_comments(source), **written(read)}


@answers(PINE, "facts", count=400)
def facts(draw, count):
    for source in ("", " \n\t", "\\", "'\\", *(a_source(draw) for _ in range(count))):
        yield facts_asked(source)
