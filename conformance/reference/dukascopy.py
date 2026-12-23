"""What ``internal/history/fetch`` must answer: the hourly files of ticks, and the command that fetches them."""

import base64
import contextlib
import gzip
import io
import lzma
import os
import struct
import tempfile
from datetime import date, datetime, timedelta, timezone

from conformance.reference import answers

FETCH = "internal/history/fetch"
BASE = "https://datafeed.dukascopy.com/datafeed/"


def b64(data: bytes) -> str:
    return base64.b64encode(data).decode("ascii")


def a_plain(draw) -> bytes:
    """Bytes with something to say twice: what an LZMA stream matches against."""
    pieces = [bytes(draw.randrange(256) for _ in range(draw.choice((1, 3, 20)))) for _ in range(draw.choice((1, 4, 12)))]
    pieces += [b"\x00\x00", b"\x00" * draw.choice((1, 40, 600))]
    out = bytearray()
    for _ in range(draw.choice((0, 1, 5, 40, 150))):
        out += draw.choice(pieces)
        if draw.random() < 0.2:
            out.append(draw.randrange(256))
    return bytes(out[:3000])


def a_stream(draw) -> bytes:
    filters = {"id": lzma.FILTER_LZMA1, "dict_size": draw.choice((4096, 1 << 16, 1 << 23, 6144, 3 << 20))}
    if draw.random() < 0.6:
        lc = draw.randrange(5)
        filters.update(lc=lc, lp=draw.randrange(5 - lc), pb=draw.randrange(5))
    if draw.random() < 0.3:
        filters.update(mode=lzma.MODE_FAST, nice_len=draw.choice((8, 64, 273)), mf=lzma.MF_HC3)
    return lzma.compress(a_plain(draw), format=lzma.FORMAT_ALONE, filters=[filters])


def unmarked(draw) -> bytes:
    """
    A stream that says its size and has no marker at its end, as some compressors write them: an LZMA2 chunk is one.
    """
    while True:
        dictionary = 1 << draw.choice((12, 16, 23))
        chunked = lzma.compress(a_plain(draw) * 3, format=lzma.FORMAT_RAW, filters=[{"id": lzma.FILTER_LZMA2, "dict_size": dictionary}])
        if chunked and chunked[0] >= 0xE0:
            held = ((chunked[0] & 0x1F) << 16 | int.from_bytes(chunked[1:3], "big")) + 1
            packed = int.from_bytes(chunked[3:5], "big") + 1
            return chunked[5:6] + struct.pack("<IQ", dictionary, held) + chunked[6:6 + packed]


def damaged(draw) -> bytes:
    """A stream as it may come: whole, cut, changed, with its size said, followed by anything, or nothing like one."""
    stream = bytearray(a_stream(draw))
    kind = draw.choice(("cut", "flip", "size", "size", "tail", "head", "junk", "sizecut", "sizeflip", "dictionary", "unmarked", "unmarked", "end"))
    if kind == "unmarked":
        stream = bytearray(unmarked(draw))
        how = draw.choice(("whole", "whole", "cut", "flip", "tail", "shorter", "longer"))
        if how == "cut":
            del stream[len(stream) - draw.randrange(1, 8):]
        elif how == "flip":
            stream[draw.randrange(13, len(stream))] ^= 1 << draw.randrange(8)
        elif how == "tail":
            stream += bytes(draw.randrange(256) for _ in range(draw.choice((1, 40))))
        elif how in ("shorter", "longer"):
            held = int.from_bytes(stream[5:13], "little")
            stream[5:13] = struct.pack("<Q", max(0, held + draw.choice((1, 2, 100)) * (1 if how == "longer" else -1)))
        return bytes(stream)
    if kind.startswith("size"):
        held = len(lzma.decompress(bytes(stream)))
        said = draw.choice((held, held, held, held + 1, held - 1, held // 2, 0, 1 << 38, (1 << 38) - 1, held + 300))
        stream[5:13] = struct.pack("<Q", max(0, said))
    if kind.endswith("cut"):
        del stream[draw.choice((draw.randrange(len(stream)), len(stream) - 1, len(stream) - draw.randrange(1, 8), draw.randrange(20))):]
    elif kind.endswith("flip"):
        for _ in range(draw.choice((1, 1, 3))):
            at = draw.choice((draw.randrange(len(stream)), draw.randrange(min(20, len(stream)))))
            stream[at] ^= 1 << draw.randrange(8)
    elif kind == "end":
        stream[-draw.randrange(1, 3)] ^= 1 << draw.randrange(8)
    elif kind == "tail":
        stream += bytes(draw.randrange(256) for _ in range(draw.choice((1, 4, 100))))
    elif kind == "head":
        stream[0] = draw.choice((0, 0x4C, 224, 225, 255, 9 * 5 + 4, 9 + 4, 93))
    elif kind == "dictionary":
        stream[1:5] = struct.pack("<I", draw.choice((0, 1, 2, 3, 100, 4097, 0xFFFFFFFF, 0xFFFFFFFE, 3 << 10, 16, 48)))
    elif kind == "junk":
        stream = bytearray(draw.choice((b"", b"<html><body>503</body></html>", b"x", b"\x0d\x00\x00\x80\x00" + b"\x00" * 20, bytes(draw.randrange(256) for _ in range(40)),
                                        b"]\x00\x00\x80\x00" + bytes(draw.randrange(256) for _ in range(30)),
                                        b"]\x00\x00\x80\x00" + b"\xff" * 8 + b"\x00" + b"\xff" * draw.randrange(4, 8))))
    return bytes(stream)


@answers(FETCH, "kept", count=320)
def kept(draw, count):
    from src.price_history import dukascopy

    hour = datetime(2026, 10, 12, 14, tzinfo=timezone.utc)
    most = dukascopy.MAX_HOUR_TICK_BYTES
    for index in range(count):
        if index % 9 == 0:  # ticks, whole numbers of them or not
            records = b"".join(struct.pack(">IIIff", draw.randrange(3_600_000), draw.randrange(1, 40_000_000), draw.randrange(1, 40_000_000), 1.0, 2.5)
                               for _ in range(draw.choice((0, 1, 7, 40))))
            if draw.random() < 0.3:
                records += b"seven.."
            raw = lzma.compress(records, format=lzma.FORMAT_ALONE) + (b"tail" if draw.random() < 0.3 else b"")
        else:
            raw = damaged(draw) if index % 6 else a_stream(draw)
        limit = draw.choice((most, most, most, 0, 10, 100, 1000))
        dukascopy.MAX_HOUR_TICK_BYTES = limit
        try:
            case = {"raw": b64(raw), "most": limit, "data": "", "used": 0, "kept": -1, "error": "", "refused": "", "unread": "", "ticks": []}
            if raw:
                try:
                    data, case["used"] = dukascopy._decompressed(raw)
                    case["data"] = b64(data)
                except dukascopy.CorruptHour as e:
                    case["error"] = str(e)
            try:
                case["kept"] = len(dukascopy.kept_bytes(raw, hour))
            except dukascopy.CorruptHour as e:
                case["refused"] = str(e)
            try:
                case["ticks"] = [[t.at.hex(), t.bid.hex(), t.ask.hex()] for t in dukascopy.decode_hour(raw, hour)[:40]]
            except dukascopy.CorruptHour as e:
                case["unread"] = str(e)
            yield case
        finally:
            dukascopy.MAX_HOUR_TICK_BYTES = most


def an_hour(draw, hour: int) -> bytes:
    """A small hourly file, its ticks a few seconds apart."""
    records, at = b"", draw.randrange(0, 60_000)
    bid = 30_000_000 + hour * 1000
    for _ in range(draw.choice((1, 1, 2, 4))):
        records += struct.pack(">IIIff", at, bid + draw.choice((500, 1000, 1250)), bid, 1.0, 1.0)
        at += draw.choice((0, 1, 9_999, 10_000, 29_000, 31_000, 45_123))
        bid += draw.choice((0, 0, 1, -1, 250, 1001))
    return lzma.compress(records, format=lzma.FORMAT_ALONE)


def a_server(draw, first: date, last: date, symbol: str) -> dict:
    """
    What each hour asked answers: a file in base64, "none" for no such file, or so many refusals before one of those
    ("!2:none"). An hour not listed has no file.
    """
    served = {}
    day = first
    while day <= last:
        kind = draw.choice(("whole", "whole", "holes", "open", "silent", "nothing", "junk"))
        noon = draw.randrange(1, 23)
        # One file for the day's hours, but a few: small answers, and the days still differ.
        files = [b64(an_hour(draw, hour)) for hour in range(3)]
        for hour in range(24):
            answer = files[hour % 3]
            if kind == "holes" and draw.random() < 0.15:
                answer = draw.choice(("none", "!9:none", "!1:" + answer, "!2:" + answer))
            elif kind == "open" and hour >= noon:
                answer = "none"
            elif kind == "silent":
                answer = "!9:none"
            elif kind == "nothing":
                answer = draw.choice(("none", "none", "!9:none")) if draw.random() < 0.1 else "none"
            elif kind == "junk" and draw.random() < 0.2:
                answer = draw.choice((b64(b"<html>503</html>"), "", b64(lzma.compress(b"seven..", format=lzma.FORMAT_ALONE))))
            elif draw.random() < 0.05:
                answer = draw.choice(("", "!1:" + answer))
            served[f"{symbol}/{day.year}/{day.month - 1:02d}/{day.day:02d}/{hour:02d}h_ticks.bi5"] = answer
        day += timedelta(days=1)
    return served


def answered(served: dict, asked: list):
    """The fetch of a test: the answers above, and what was asked of it."""
    times: dict = {}

    def fetch(url: str):
        key = url.removeprefix(BASE)
        asked.append(key)
        times[key] = times.get(key, 0) + 1
        answer = served.get(key, "none")
        if answer.startswith("!"):
            count, _, answer = answer[1:].partition(":")
            if times[key] <= int(count):
                raise RuntimeError("503")
        return None if answer == "none" else base64.b64decode(answer)

    return fetch


def files_under(root: str) -> dict:
    """What was left in the folder: each hour's size and each day's rows."""
    found = {}
    for folder, _, names in os.walk(root):
        for name in names:
            path = os.path.join(folder, name)
            with open(path, "rb") as file:
                content = file.read()
            relative = os.path.relpath(path, root).replace(os.sep, "/")
            found[relative] = gzip.decompress(content).decode("utf-8") if name.endswith(".csv.gz") else str(len(content))
    return dict(sorted(found.items()))


def ran(dukascopy, line: list, served: dict, root: str) -> dict:
    """The command run once on a folder: what it said, asked, left and answered."""
    asked, waits, out, err = [], [], io.StringIO(), io.StringIO()
    # fetch_hour's sleep is bound as a default when the module is made: patching time.sleep would not reach it.
    fetch, defaults = dukascopy.http_fetch, dukascopy.fetch_hour.__kwdefaults__
    dukascopy.http_fetch = lambda: answered(served, asked)
    dukascopy.fetch_hour.__kwdefaults__ = {**defaults, "sleep": waits.append}
    try:
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            try:
                code, crashed = dukascopy.main([word.replace("{root}", root) for word in line]), False
            except SystemExit as e:
                code, crashed = e.code, False
            except Exception:
                code, crashed = 1, True
    finally:
        dukascopy.http_fetch, dukascopy.fetch_hour.__kwdefaults__ = fetch, defaults
    report = os.path.join(root, "out", "report.json")
    said = ""
    if os.path.exists(report):
        with open(report, encoding="utf-8") as file:
            said = file.read()
        os.remove(report)
    return {
        "line": line, "code": code, "out": out.getvalue().replace(root, "{root}"), "err": "" if crashed else err.getvalue().replace(root, "{root}"),
        "crashed": crashed, "asked": sorted(asked), "waits": sorted(waits), "report": said,
        "files": files_under(os.path.join(root, "dukascopy")),
    }


# What argparse refuses, and the ways it lets a line be written. Those that run name the folder they write in.
LINES = (
    [], ["-h"], ["--help"], ["--he"], ["--from"], ["--from", "2026-13-01"], ["--from=yesterday"], ["--to", "2026-10-10"],
    ["--from", "2026-10-10", "--l", "x"], ["--from", "2026-10-10", "--to", "2026-10-09"], ["--from", "2026-10-10", "extra", "--what"],
    ["--low-priority=1"], ["--from", "--to"], ["--from", "2026-10-10", "--workers", "x"], ["--from", "2026-10-10", "--attempts", "2.5"],
    ["--from", "2026-10-10", "--root", "-x"], ["--from", "x", "--help"], ["--help", "--from", "x"], ["extra"], ["--from", "2026-10-10", "-x"],
    ["--from=2026-10-10", "--root={root}"], ["--fr", "20261010", "--ro", "{root}"],
    ["--from", "2026-10-12", "--root", "{root}", "--labe", "us 100, \"x\""], ["--from", "2026-10-12", "--root", "{root}", "--workers", "0"],
    ["--from", "2026-10-10", "--root", "{root}", "--workers", "-1"], ["--from", "2026-10-12", "--root", "{root}", "--attempts", " 0 "],
)


def day_of(day: date, hours: dict, otherwise: str) -> dict:
    """What a day's hours answer: the ones named, and ``otherwise`` for the others."""
    return {f"USATECHIDXUSD/{day.year}/{day.month - 1:02d}/{day.day:02d}/{hour:02d}h_ticks.bi5": hours.get(hour, otherwise) for hour in range(24)}


def scenes(draw) -> list:
    """Days made to fall on one side and the other of each rule: (the command's days, what each run's server answers)."""
    sunday, monday = date(2026, 10, 11), date(2026, 10, 12)
    hour = b64(an_hour(draw, 1))
    refused = "!9:none"
    return [
        # One hour of Sunday evening kept, then three that are never answered: the second run stops there.
        ((sunday, monday), [{**day_of(sunday, {20: hour}, refused), **day_of(monday, {}, hour)}] * 2),
        # Three hours never answered and the others said not to exist: the server answers, the run goes on.
        ((monday, monday + timedelta(days=1)), [{**day_of(monday, {3: refused, 4: refused, 5: refused}, "none"), **day_of(monday + timedelta(days=1), {}, hour)}]),
        # Three of them and nothing else: it stops.
        ((monday, monday + timedelta(days=1)), [day_of(monday, {}, refused)]),
        # An hour in the middle of a day the server says it has not: a hole.
        ((monday, monday), [day_of(monday, {12: "none"}, hour)]),
    ]


def command_case(draw, dukascopy, root: str, index: int) -> dict:
    if index < len(LINES):
        return {"served": [{}], "runs": [ran(dukascopy, list(LINES[index]), {}, root)], "spoilt": ""}
    made = scenes(draw)
    if index - len(LINES) < len(made):
        (first, last), answers_of = made[index - len(LINES)]
        line = ["--from", first.isoformat(), "--to", last.isoformat(), "--root", "{root}", "--attempts", "1", "--report", "{root}/out/report.json"]
        if index - len(LINES) == 1:  # a label a cell has to be quoted for
            line += ["--label", 'say "x"']
        return {"served": answers_of, "runs": [ran(dukascopy, line, served, root) for served in answers_of], "spoilt": ""}
    first = date(2026, 10, 9) + timedelta(days=draw.randrange(0, 90))
    last = first + timedelta(days=draw.choice((0, 0, 1, 2)))
    symbol = draw.choice(("USATECHIDXUSD", "USATECHIDXUSD", "USA500IDXUSD"))
    served = a_server(draw, first, last, symbol)
    line = ["--from", first.isoformat(), "--to", last.isoformat(), "--root", "{root}", "--symbol", symbol,
            "--attempts", str(draw.choice((1, 2, 3))), "--workers", str(draw.choice((1, 2, 4)))]
    if draw.random() < 0.7:
        line += ["--report", "{root}/out/report.json"]
    case = {"served": [served], "runs": [ran(dukascopy, line, served, root)], "spoilt": ""}
    if draw.random() < 0.5:  # the same command again, the server answering better: what was kept is not asked for
        if draw.random() < 0.7:
            served = {key: answer if answer != "none" and not answer.startswith("!") else b64(an_hour(draw, 3)) for key, answer in served.items()}
        raws = [name for name in case["runs"][0]["files"] if name.startswith("raw/")]
        if raws and draw.random() < 0.2:  # an hour kept and spoilt since, its day not yet written
            case["spoilt"] = draw.choice(raws)
            with open(os.path.join(root, "dukascopy", case["spoilt"]), "wb") as file:
                file.write(b"spoilt")
        case["served"].append(served)
        case["runs"].append(ran(dukascopy, line, served, root))
    return case


@answers(FETCH, "command", count=32)
def command(draw, count):
    from src.price_history import dukascopy

    columns = os.environ.get("COLUMNS")
    os.environ["COLUMNS"] = "80"
    try:
        for index in range(max(count, len(LINES))):
            with tempfile.TemporaryDirectory() as root:
                yield command_case(draw, dukascopy, root, index)
    finally:
        if columns is None:
            del os.environ["COLUMNS"]
        else:
            os.environ["COLUMNS"] = columns
