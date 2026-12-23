"""What the console reads of the services' logs, and what it writes there."""

import json
import logging
import os
import tempfile
from datetime import date

from conformance.reference import answers

LOGS = "internal/admin/logs"
LEVELS = ("DEBUG", "INFO", "INFO", "WARNING", "ERROR", "CRITICAL", "NOTICE")
SAID = ("Trader startup complete", "Starting WATA Async Trader", "Shutting down WATA Async Trader", "Order Straße 12 refused", "token=abcdefghijklmnop0123 taken", "ÉTÉ été", "", "a - b - c - d", "ends  ")


def a_log(draw, most: int) -> str:
    lines = []
    for number in range(draw.randint(0, most)):
        moment = f"2026-11-{number % 28 + 1:02} 14:{number % 60:02}:00" + draw.choice((",123", ",000", "", ".5"))
        lines.append(f"{moment} - {draw.choice(LEVELS)} - {draw.choice(('src.trader', 'root', 'STRASSE', 'uvicorn.error'))} - {draw.choice(SAID)}")
        if draw.random() < 0.2:
            lines += draw.sample(("Traceback (most recent call last):", "  File \"x.py\", line 1", "", "Trader startup complete", "ValueError: été\x0c", "\u2028"), draw.randint(1, 3))
    if draw.random() < 0.3:
        lines = draw.sample(("   ", "a line of before", "another"), draw.randint(1, 3)) + lines
    return draw.choice(("\n", "\n", "\n", "\r\n")).join(lines) + draw.choice(("", "\n"))


def written(folder: str, service: str, content: str) -> None:
    os.makedirs(os.path.join(folder, service), exist_ok=True)
    with open(os.path.join(folder, service, f"{service}.log"), "w", encoding="utf-8", newline="") as log:
        log.write(content)


@answers(LOGS, "entries", count=60)
def entries(draw, count):
    from src.admin.logs import read_log

    with tempfile.TemporaryDirectory() as folder:
        for _ in range(count):
            content = a_log(draw, 12)
            written(folder, "wata-admin", content)
            lines, level, words = draw.choice((-1, 0, 1, 5, 200, 9999)), draw.choice((None, None, *LEVELS)), draw.choice((None, None, "", "strasse", "TRADER", "ÉTÉ", "file", "abcdefgh"))
            found = read_log(folder, "wata-admin", lines, level, words)
            yield {"content": content, "lines": lines, "level": level or "", "words": words or "", "entries": json.dumps(found["entries"], ensure_ascii=False), "keys": list(found)}


@answers(LOGS, "last", count=60)
def last(draw, count):
    """The last line that marks a moment of a service's life, and its time."""
    from src.admin.logs import last_lifecycle_event

    with tempfile.TemporaryDirectory() as folder:
        for _ in range(count):
            content, markers = a_log(draw, 8), {str(number): text for number, text in enumerate(SAID[:3])}
            written(folder, "wata-trader-async", content)
            found = last_lifecycle_event(folder, "wata-trader-async", markers)
            yield {"content": content, "texts": list(markers.values()), "which": int(found["event"]) if found else -1, "at": found["timestamp"] if found else ""}


@answers(LOGS, "timings", count=25)
def timings(draw, count):
    from src.admin.timing import STEPS, read_execution_timings

    for _ in range(count):
        files = {}
        for name in draw.sample(("execution_timing_2026-11-26.jsonl", "execution_timing_2026-11-25.jsonl", "execution_timing_2026-11-20.jsonl", "execution_timing_2026-13-01.jsonl", "execution_timing_2026-11-24.json",
                                 "wata.log"), draw.randint(0, 5)):
            lines = []
            for _ in range(draw.choice((0, 1, 4, 9))):
                steps = {step: draw.choice((round(draw.uniform(0, 900), 2), draw.randint(0, 900), None, "late")) for step in draw.sample(STEPS, draw.randint(0, 7))}
                lines.append(draw.choice((json.dumps({"timestamp": "2026-11-26T14:30:00Z", "action": "long", "confidence": 0.5, "position_scale": 1.0, "steps": steps, "more": 1}),) * 6 + (
                    json.dumps({"steps": [1]}), json.dumps({"action": "x"}), "{", "")))
            files[name] = "\n".join(lines)
        days = draw.choice((1, 2, 7, 365))
        with tempfile.TemporaryDirectory() as folder:
            for name, content in files.items():
                with open(os.path.join(folder, name), "w", encoding="utf-8") as out:
                    out.write(content)
            found = read_execution_timings(folder, days, date(2026, 11, 26))
        yield {"files": files, "days": days, "found": json.dumps(found)}


@answers(LOGS, "failures", count=50)
def failures(draw, count):
    from src.admin.client_errors import ClientError, describe

    texts = ("", " ", "Error", "TypeError", "a  text\nof lines", "x is\tundefined", "é" * 30)
    for _ in range(count):
        stack = draw.choice((None, "", " \n ", "one", "\n".join(f"  at f{number} (a.js:{number})  " for number in range(draw.choice((3, 12, 13, 40)))), "a\r\n\r\nb\x0bc"))
        failure = {"source": draw.choice(("boundary", "route")), "path": draw.choice(("/", "/signals/a b", "/x\ny")), "name": draw.choice(texts), "message": draw.choice(texts), "stack": stack,
                   "component_stack": draw.choice((None, None, "at Panel\n at App", ""))}
        yield {"failure": failure, "said": describe(ClientError(**failure))}


@answers(LOGS, "failing", count=30)
def failing(draw, count):
    """The lines written of failures at some moments, in milliseconds."""
    from src.admin import client_errors

    logger = logging.getLogger("src.admin.client_errors")
    for _ in range(count):
        clock, moments, lines = 0, [], []
        now = [0.0]
        log = client_errors.ClientErrorLog(clock=lambda: now[0])
        handler = logging.Handler()
        handler.emit = lambda record: lines.append(record.getMessage())
        logger.addHandler(handler)
        logger.propagate = False
        try:
            for _ in range(draw.choice((5, 12, 40))):
                clock += draw.choice((0, 0, 125, 500, 4000, 59_875, 60_000))
                now[0] = clock / 1000
                moments.append(clock)
                log.record(client_errors.ClientError(source="route", path=f"/{len(moments)}"))
        finally:
            logger.removeHandler(handler)
            logger.propagate = True
        yield {"moments": moments, "lines": lines}
