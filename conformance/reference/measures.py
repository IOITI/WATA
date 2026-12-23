"""
What ``internal/backtest/reconciliation`` must answer: a run's trades beside those others made of the same signals, WATA's own
or a recorded run's.

What a run reads in its folder (the journal, WATA's positions, the recorded trades) is given as the text of the file: the kind
of a number there shows in what is written of it.
"""

import json
from datetime import datetime, timedelta, timezone

from conformance.reference import answers, heard, raised
from conformance.reference.figures import REASONS, a_result, written

RECONCILIATION = "internal/backtest/reconciliation"

FATES = ("executed", "refused", "failed", "unpriced")
# Reasons whose groups differ and whose texts nearly do.
SOLD = (*REASONS[:10], "Performance (Stoploss (-15%) hit at -15.4%)")


def a_moment(draw, hour: int) -> datetime:
    return datetime(2026, 10, 14, hour, tzinfo=timezone.utc) + timedelta(seconds=draw.choice((0, 5, 7, 60, 1800)), microseconds=draw.choice((0, 50_000, draw.randrange(1_000_000), draw.randrange(1_000_000))))


def a_position(draw, number, odd: float, silent: bool) -> dict:
    """A position as the admin's files have it; ``odd`` is how often a part of it is not there, or is written in its own way."""
    def kept(usual, *others):
        return usual if draw.random() > odd else draw.choice(others)

    def at(hour: int):
        moment = a_moment(draw, hour)
        return kept(moment.isoformat(), str(moment), moment.isoformat().replace("+00:00", "Z"), moment.replace(tzinfo=None).isoformat(),
                    moment.astimezone(timezone(timedelta(hours=2))).isoformat(), moment.timestamp(), int(moment.timestamp()), None, "yesterday", "")

    return {
        "position_id": number, "execution_time_open": at(7), "execution_time_close": at(8),
        "position_open_price": kept(draw.choice((5.0, 5.03, 4.98)), None, 0, 0.0, 5), "position_close_price": kept(draw.choice((5.0, 5.18, 4.4)), None, 0, 0.0, 5),
        "position_total_performance_percent": None if silent else kept(a_result(draw), None, 3, 0),
        "position_close_reason": kept(draw.choice(SOLD), None), "instrument_uic": kept(draw.choice((7, 7, 8)), None, 7.0),
    }


def a_trade(draw, number: int, signal: int | None) -> dict:
    return {
        "id": number, "signal_id": signal, "day": "2026-10-14", "direction": draw.choice(("long", "short")), "performance_percent": a_result(draw),
        "turbo": {"uic": draw.choice((None, 7, 7, 8))},
        "entry": {"filled_at": a_moment(draw, 7).strftime("%Y-%m-%dT%H:%M:%SZ"), "price": draw.choice((5.0, round(draw.uniform(4, 6), 2), round(draw.uniform(4, 6), 2)))},
        "exit": {"filled_at": a_moment(draw, 8).strftime("%Y-%m-%dT%H:%M:%SZ"), "bid": draw.choice((0.0, 5.0, round(draw.uniform(4, 6), 2), round(draw.uniform(4, 6), 2))),
                 "reason": draw.choice(SOLD)},
    }


def told(trades: list[dict]) -> str:
    """The trades as rows of what is read of them; the Go's have every part."""
    return written([[trade["id"], trade["signal_id"], trade["day"], trade["direction"], trade["performance_percent"], trade["turbo"]["uic"],
                     trade["entry"]["filled_at"], trade["entry"]["price"], trade["exit"]["filled_at"], trade["exit"]["bid"], trade["exit"]["reason"]]
                    for trade in trades])


# ── beside WATA's own ──


@heard(RECONCILIATION, "real", "src.backtest.reconciliation:reconcile", "tests/test_backtest_reconciliation.py", "tests/test_backtest_gaps.py")
def real_asked(trades, signals, journal, positions):
    from src.backtest.reconciliation import reconcile, sentence

    rows = [[signal["id"], signal["source"], signal.get("signal_uuid"), signal.get("fate")] for signal in signals]
    files = [json.dumps(rows, default=str) for rows in (journal, positions)]
    found = reconcile(trades, signals, *map(json.loads, files))
    headline = raised(lambda: written({**found["summary"], "sentence": sentence(found["summary"])}))
    return {"trades": told(trades), "signals": rows, "journal": files[0], "positions": files[1], "want": written(found), "headline": headline}


@answers(RECONCILIATION, "real", count=40)
def real(draw, count):
    for _ in range(count):
        odd = draw.choice((0.03, 0.15, 0.5))  # how often a row lacks something, or says it in its own way
        signals, journal, positions, trades = [], [], [], []
        silent = draw.random() < 0.1  # none of WATA's positions says what it made
        for number in range(1, 1 + draw.choice((0, 1, 3, 6, 9))):
            uuid = f"s-{number}" if draw.random() > odd else draw.choice((f"s-{max(1, number - 1)}", None))
            signals.append({"id": number, "source": "journal" if draw.random() > odd else "schedule", "signal_uuid": uuid, "fate": draw.choice(FATES)})
            if draw.random() < 0.9:
                held = f"p-{number}" if draw.random() > odd else draw.choice((5000 + number, None, ""))
                journal.append({"signal_uuid": uuid, "outcome": draw.choice((*FATES, None)), "position_id": held})
                if held is not None and draw.random() < 0.9:
                    positions.append(a_position(draw, held, odd, silent))
        if draw.random() < 0.5:
            journal.append({"signal_uuid": "s-before", "outcome": "executed", "position_id": "p-before"})
            positions.append({"position_id": "p-before"})
        for signal in signals:
            for _ in range(draw.choice((0, 1, 1, 1, 1, 2))):
                trades.append(a_trade(draw, len(trades) + 1, signal["id"] if draw.random() > odd else draw.choice((None, 99))))
        yield real_asked(trades, signals, journal, positions)


# ── beside a recorded run's ──


@heard(RECONCILIATION, "model", "src.backtest.turbo_model:compare_trades", "tests/test_backtest_turbo_model.py", "tests/test_lab.py")
def model_asked(recorded, modelled):
    from src.backtest.turbo_model import compare_trades

    kept = json.dumps(recorded)
    return {"recorded": kept, "modelled": written([[trade["signal_id"], trade["performance_percent"], trade["entry"]["price"], trade["exit"]["reason"]] for trade in modelled]),
            "want": written(compare_trades(json.loads(kept), modelled))}


@answers(RECONCILIATION, "model", count=50)
def model(draw, count):
    for _ in range(count):
        known = [None, *range(1, draw.choice((2, 3, 5, 9, 30)))]
        same = draw.random() < 0.15  # every trade made the same
        runs = []
        for _ in range(2):
            most, result = draw.choice((0, 1, 3, 9, 30)), a_result(draw)
            runs.append([a_trade(draw, number, draw.choice(known)) for number in range(1, most + 1)])
            for trade in runs[-1] if same else ():
                trade["performance_percent"] = result
        recorded = [{"signal_id": trade["signal_id"], "performance_percent": trade["performance_percent"], "entry": {"price": trade["entry"]["price"]},
                     "exit": {"reason": trade["exit"]["reason"]}} for trade in runs[0]]
        yield model_asked(recorded, runs[1])
