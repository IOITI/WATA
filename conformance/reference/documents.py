"""What ``internal/pyjson`` and ``internal/pytext`` must answer: JSON read and written, texts cut, quoted and split."""

import json
import os
import re

from conformance.reference import answers, raised

JSON = "internal/pyjson"
TEXT = "internal/pytext"

LETTERS = ("a", "b", "Z", "0", " ", "_", "-", "/", "'", '"', "\\", "\n", "\t", "\r", "\b", "\f", "\x00", "\x1f", "\x7f",
           "é", "€", "ß", "\u0301", "\u00a0", "\u2028", "\u200b", "\ufeff", "\ue000", "\U0001f600", "𝄞", "中")
BLANKS = ("", "", "", " ", "\n", "\t", "\r\n", "  ")
STYLES = {
    "plain": {}, "compact": {"separators": (",", ":")}, "unicode": {"ensure_ascii": False}, "sorted": {"sort_keys": True},
    "indented": {"indent": 2}, "indented_unicode": {"indent": 1, "ensure_ascii": False, "sort_keys": True},
}


def a_text(draw, most: int = 12) -> str:
    return "".join(draw.choice(LETTERS) for _ in range(draw.randint(0, most)))


def a_number(draw) -> str:
    return draw.choice((
        str(draw.randint(-1000, 1000)), str(draw.randint(-10 ** 25, 10 ** 25)), repr(draw.uniform(-1e6, 1e6)),
        f"{draw.randint(0, 99)}.{draw.randint(0, 999)}0", f"{draw.randint(1, 9)}e{draw.randint(-330, 310)}",
        f"-{draw.randint(0, 9)}.{draw.randint(0, 9)}E+{draw.randint(0, 20)}", "-0", "-0.0", "0", "1e400", "NaN", "Infinity",
        "-Infinity", "9223372036854775807", "9223372036854775808", "-9223372036854775808",
    ))


def written(draw, depth: int = 0) -> str:
    """One JSON document as somebody may write it: its spaces, its escapes and its numbers in every shape."""
    def blank():
        return draw.choice(BLANKS)

    kind = draw.randrange(10) if depth < 4 else draw.randrange(6)
    if kind < 2:
        return a_number(draw)
    if kind < 4:
        return quoted(draw)
    if kind < 6:
        return draw.choice(("null", "true", "false"))
    count = draw.choice((0, 1, 2, 3, 5, 20 if depth == 0 else 2))
    if kind < 8:
        return "[" + blank() + ",".join(blank() + written(draw, depth + 1) + blank() for _ in range(count)) + "]"
    keys = [quoted(draw, 3) for _ in range(count)]
    return "{" + blank() + ",".join(f"{blank()}{key}{blank()}:{blank()}{written(draw, depth + 1)}{blank()}" for key in keys) + "}"


def quoted(draw, most: int = 12) -> str:
    text = json.dumps(a_text(draw, most), ensure_ascii=draw.random() < 0.5)
    if draw.random() < 0.15:
        text = f'{text[:-1]}\\u{draw.choice(("0041", "00E9", "d83d\\ude00", "2028", "dc00", "D800", "d83d\\u0041"))}"'
    if draw.random() < 0.1:
        text = f'{text[:-1]}\\/"'
    return text


def halves(value) -> bool:
    """Whether a text of it holds half of a pair, which no file nor answer can be written with as it is."""
    return bool(re.search("[\ud800-\udfff]", json.dumps(value, ensure_ascii=False)))


@answers(JSON, "documents", count=250)
def documents(draw, count):
    for _ in range(count):
        text = written(draw)
        value = json.loads(text)
        yield {"text": text, **{
            name: None if halves(value) and style.get("ensure_ascii") is False else json.dumps(value, **style)
            for name, style in STYLES.items()
        }}


def spoilt(draw, text: str) -> str:
    for _ in range(draw.randint(1, 2)):
        at = draw.randint(0, len(text))
        kind = draw.randrange(4)
        if kind == 0:
            text = text[:at] + text[at + 1:]
        elif kind == 1:
            text = text[:at] + draw.choice('{}[],:"\\ue1-.\n\x01 xNI\'') + text[at:]
        elif kind == 2:
            text = text[:at]
        else:
            text = text[at:]
    return text


TRAILING = re.compile(r",[ \t\n\r]*[\]}]")  # Python 3.13 found words of its own for it


@answers(JSON, "refusals", count=500, image=True)  # 3.12 has other words for a text cut after \u0041
def refusals(draw, count):
    asked = 0
    while asked < count:
        text = spoilt(draw, written(draw))
        if len(text) > 200 or TRAILING.search(text):
            continue
        asked += 1
        yield {"text": text, **raised(lambda: json.dumps(json.loads(text)))}


@answers(JSON, "trailing_commas", count=60, image=True)
def trailing_commas(draw, count):
    for text in ("[1,]", "[1 , \n]", '{"a":1,}', '{"a":1 ,\t}', "[[1],\n[2,]]", "[,]", "{,}", "[1,,2]"):
        yield {"text": text, **raised(lambda: json.dumps(json.loads(text)))}
    for _ in range(count):
        text = written(draw)
        ends = [match.start() for match in re.finditer(r"[\]}]", text)]
        if ends and len(text) < 200:
            at = draw.choice(ends)
            text = f"{text[:at]},{draw.choice(BLANKS)}{text[at:]}"
            yield {"text": text, **raised(lambda: json.dumps(json.loads(text)))}


def nearly(draw, value):
    """The same value, or one close to it."""
    if draw.random() < 0.06:
        return draw.choice((None, True, False, 0, 1, 1.0, "", "1", [], {}, float("nan"), 2 ** 63, 2.0 ** 63))
    if isinstance(value, dict):
        keys = list(value)
        draw.shuffle(keys)
        return {key: nearly(draw, value[key]) for key in keys if draw.random() < 0.98}
    if isinstance(value, list):
        return [nearly(draw, item) for item in value if draw.random() < 0.98]
    if isinstance(value, bool):
        return draw.choice((value, int(value), float(value)))
    if isinstance(value, float) and value.is_integer():
        return draw.choice((value, int(value)))
    if isinstance(value, int) and abs(value) < 10 ** 30:
        return draw.choice((value, value, float(value)))
    return value


@answers(JSON, "equal", count=500)
def equal(draw, count):
    for asked in range(count):
        first = json.loads(written(draw, 2 if asked % 3 else 1))
        second = nearly(draw, first)
        first, second = json.dumps(first), json.dumps(second)
        if len(first) < 1000:
            yield {"a": first, "b": second, "want": json.loads(first) == json.loads(second)}


@answers(TEXT, "texts", count=300)
def texts(draw, count):
    ends = LETTERS + ("\v", "\x1c", "\x1d", "\x1e", "\x85", "\u2029", "\u3000", "\r\n", "\n", "\n")
    for _ in range(count):
        text = "".join(draw.choice(ends) for _ in range(draw.randint(0, 14)))
        n = draw.randint(1, 10)
        yield {
            "text": text, "n": n, "repr": repr(text), "len": len(text), "head": text[:n], "tail": text[-n:],
            "strip": text.strip(), "split": text.split(), "lines": text.splitlines(),
        }


@answers(TEXT, "bytes", count=300)
def read(draw, count):
    """Bytes read as UTF-8 whatever they are, and a text whose escapes are taken away."""
    from urllib.parse import unquote

    pieces = [text.encode() for text in LETTERS] + [bytes([byte]) for byte in (0x80, 0xBF, 0xC0, 0xC3, 0xE0, 0xE2, 0xED, 0xF0, 0xF4, 0xF5, 0xFF)]
    pieces += [b"\xe2\x82", b"\xf0\x9f\x98", b"\xf0\x9f", b"\xed\xa0\x80", b"\xf4\x90\x80\x80", b"\xe0\x80", b"\xef\xbf\xbd", b"%"]
    for _ in range(count):
        data = b"".join(draw.choice(pieces) for _ in range(draw.randint(0, 8)))
        quoted = "".join(
            draw.choice((f"%{byte:02X}", f"%{byte:02x}", chr(byte) if byte < 0x80 else f"%{byte:02X}", "%", f"%{byte:X}", "é%", "%%", "%zz"))
            if draw.random() < 0.8 else draw.choice(LETTERS) for byte in data
        )
        yield {"hex": data.hex(), "read": data.decode("utf-8", "replace"), "quoted": quoted, "unquoted": unquote(quoted)}


@answers(TEXT, "values", count=200)
def values(draw, count):
    for _ in range(count):
        text = written(draw)
        value = json.loads(text)
        if not halves(value):
            yield {"text": text, "repr": repr(value), "str": str(value)}


# The letters with a capital or a small form that came after 3.12's Unicode, 15.0: the draws are the same whichever asks.
LATER = {*range(0x10D50, 0x10D86), 0x1C89, 0x1C8A, 0xA7CB, 0xA7CC, 0xA7CD, 0xA7DA, 0xA7DB, 0xA7DC, 0x019B, 0x0264}
# Every other letter that has one.
CASED = [chr(c) for c in range(0x20000) if c not in LATER and not chr(c) == chr(c).lower() == chr(c).upper() == chr(c).casefold()]
AROUND_SIGMA = ("Σ", "Σ", "Σ", "Α", "α", "σ", "ς", " ", "1", ".", "'", "\u0301", "-", "I", "İ", "\u00ad", ":", "_")


@answers(TEXT, "cased", count=60)
def cased(draw, count):
    """Every letter that has a capital or a small form, some at a time, and the Greek sigma, which ends a word otherwise."""
    for _ in range(count):
        if draw.random() < 0.6:
            text = "".join(draw.choice(CASED) for _ in range(40))
        else:
            text = "".join(draw.choice(AROUND_SIGMA) for _ in range(draw.randint(1, 9)))
        yield {"text": text, "lower": text.lower(), "casefold": text.casefold()}


@answers(TEXT, "alike", count=220)
def alike(draw, count):
    """How much two texts are alike, and which of a few names one looks like."""
    import difflib

    for _ in range(count):
        letters = draw.choice(("ab", "abcdé", "abcdefghijk._[]"))
        base = "".join(draw.choice(letters) for _ in range(draw.choice((0, 3, 12, 60) if draw.random() < 0.97 else (260,))))
        texts = []
        for _ in range(draw.randint(1, 6)):
            one = list(base)
            for _ in range(draw.choice((0, 1, 2, 9))):
                if one and draw.random() < 0.6:
                    one.pop(draw.randrange(len(one)))
                else:
                    one.insert(draw.randint(0, len(one)), draw.choice(letters))
            texts.append("".join(one))
        least = draw.choice((0.6, 0.8, 0.0, 1.0))
        nearest = difflib.get_close_matches(base, texts, n=1, cutoff=least)
        yield {"text": base, "names": texts, "least": least, "ratios": [difflib.SequenceMatcher(None, base, one).ratio() for one in texts], "closest": nearest[0] if nearest else None}


@answers(TEXT, "diffs", count=90)
def diffs(draw, count):
    """What changed between two versions of some lines."""
    import difflib

    for _ in range(count):
        lines = [draw.choice(("", "", "a = 1", "plot(a)", "if b", "    c", "é")) if draw.random() < 0.6 else f"line {draw.randint(0, 40)}" for _ in range(draw.choice((0, 1, 5, 30, 30, 230) if draw.random() < 0.5 else (4, 12)))]
        after = list(lines)
        for _ in range(draw.choice((0, 1, 2, 6))):
            at = draw.randint(0, len(after))
            if draw.random() < 0.5:
                del after[at:at + draw.choice((1, 3))]
            else:
                after[at:at] = [draw.choice(("", "new", "plot(a)", "line 3"))] * draw.choice((1, 2))
        around = draw.choice((0, 1, 3, 3))
        yield {"before": lines, "after": after, "around": around, "diff": list(difflib.unified_diff(lines, after, "version 1", "the draft", n=around, lineterm=""))}


@answers(TEXT, "oserrors", count=26)
def oserrors(draw, count):
    """An error of the system's: those that have one number and the same words on Linux and on a Mac."""
    numbers = (1, 2, 5, 12, 13, 17, 20, 21, 22, 24, 28, 30, 32)
    for asked in range(count):
        number = numbers[asked % len(numbers)]
        path = None if asked < len(numbers) else draw.choice(("/run/secrets/service_control_token", "it's here", "\u00e9t\u00e9", ""))
        yield {"number": number, "path": path, "want": str(OSError(number, os.strerror(number), *([] if path is None else [path])))}
