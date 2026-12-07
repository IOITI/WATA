"""
How each backtest did on each session (src/admin/market_day_results.py): a run's trades put in the windows they
were bought in, a day's ranking, and the strategies set against the kinds of day.
"""

import random
from datetime import datetime

from src.admin import trade_autopsy
from src.admin.market_day_results import best_of, fdr, matrix, moment_of, ranking, session_results


def at(text: str) -> float:
    return datetime.fromisoformat(text.replace("Z", "+00:00")).timestamp()


# Two sessions of November: New York is five hours behind UTC.
SESSIONS = {
    "2026-11-04": {"run_day": "2026-11-04", "windows": {
        "day": (at("2026-11-04T07:00:00Z"), at("2026-11-04T21:00:00Z")),
        "before_us": (at("2026-11-04T07:00:00Z"), at("2026-11-04T14:30:00Z")),
        "us": (at("2026-11-04T14:30:00Z"), at("2026-11-04T21:00:00Z")),
    }},
    "2026-11-05": {"run_day": "2026-11-05", "windows": {
        "day": (at("2026-11-05T07:00:00Z"), at("2026-11-05T21:00:00Z")),
        "before_us": (at("2026-11-05T07:00:00Z"), at("2026-11-05T14:30:00Z")),
        "us": (at("2026-11-05T14:30:00Z"), at("2026-11-05T21:00:00Z")),
    }},
    "2026-11-06": {"run_day": "2026-11-06", "windows": {
        "day": (at("2026-11-06T07:00:00Z"), at("2026-11-06T21:00:00Z")),
    }},
    # A session the run never had a day for.
    "2026-11-09": {"run_day": "2026-11-09", "windows": {"day": (at("2026-11-09T07:00:00Z"), at("2026-11-09T21:00:00Z"))}},
}
DAYS = [
    {"day": "2026-11-04", "status": "tested"},
    {"day": "2026-11-05", "status": "tested", "partial": True},
    {"day": "2026-11-06", "status": "no_recorded_turbos"},
]


def trade(number: int, bought: str, sold: str, percent: float, **more) -> dict:
    return {"id": number, "day": bought[:10], "performance_percent": percent, "profit_loss": percent * 10,
            "entry": {"filled_at": bought}, "exit": {"filled_at": sold}, **more}


TRADES = [
    # Bought before the US open, sold after it: it is the morning's.
    trade(1, "2026-11-04T09:00:07Z", "2026-11-04T15:10:00Z", 4.0, min_performance_percent=-2.5),
    # Bought in the US session; sold before the first one was, so it closed first.
    trade(2, "2026-11-04T14:45:00Z", "2026-11-04T15:00:00Z", -10.0, min_performance_percent=-11.0),
    trade(3, "2026-11-04T16:00:00Z", "2026-11-04T16:30:00Z", 5.0, flags=["carried"]),
    # After the trading hours: bought in no window.
    trade(4, "2026-11-04T22:15:00Z", "2026-11-04T22:20:00Z", 1.0),
    # A day the run could not test: its trade, if any, is not a result.
    trade(5, "2026-11-06T10:00:00Z", "2026-11-06T11:00:00Z", 9.0),
    # Still open at the end of the run: no result.
    {"id": 6, "day": "2026-11-05", "performance_percent": None, "entry": {"filled_at": "2026-11-05T10:00:00Z"}, "exit": {}},
]


def test_a_moment_of_a_runs_files_is_read_in_utc():
    assert moment_of("2026-11-04T07:00:00Z") == at("2026-11-04T07:00:00Z")
    assert moment_of("2026-11-04T07:00:00") == at("2026-11-04T07:00:00Z")
    assert moment_of(None) is None and moment_of("soon") is None


def test_a_trade_belongs_to_the_windows_its_purchase_was_filled_in():
    found = session_results(DAYS, TRADES, SESSIONS)
    assert set(found["sessions"]) == {"2026-11-04", "2026-11-05", "2026-11-06"}
    first = found["sessions"]["2026-11-04"]["windows"]
    assert first["before_us"]["trade_ids"] == [1]
    # In the order they closed: the second trade was sold first.
    assert first["us"]["trade_ids"] == [2, 3]
    assert first["day"]["trade_ids"] == [2, 1, 3]
    assert found["outside"] == 1


def test_a_sessions_result_is_its_trades_compounded_in_the_order_they_closed():
    first = session_results(DAYS, TRADES, SESSIONS)["sessions"]["2026-11-04"]["windows"]
    # 0.90 × 1.04 × 1.05
    assert first["day"]["percent"] == -1.72
    assert first["day"]["trades"] == 3 and first["day"]["wins"] == 2
    assert first["day"]["profit_loss"] == -10.0
    # The deepest fall of the closed results on the way, and the worst reached inside a trade.
    assert first["day"]["drawdown"] == -10.0 and first["day"]["worst_within"] == -11.0
    assert first["us"]["percent"] == -5.5 and first["before_us"]["percent"] == 4.0
    assert first["day"]["carried"] is True and first["before_us"]["carried"] is False


def test_the_trades_bought_after_a_windows_first_minutes_are_counted_apart():
    found = session_results(DAYS, TRADES, SESSIONS, after=(30, 60))["sessions"]
    first = found["2026-11-04"]["windows"]
    # The US session began at 14:30 UTC: one trade bought 15 minutes in, one 90 minutes in.
    assert first["us"]["trades"] == 2
    assert first["us"]["after"] == {"30": {"percent": 5.0, "trades": 1, "wins": 1}, "60": {"percent": 5.0, "trades": 1, "wins": 1}}
    # The morning's trade was bought two hours into its window: it counts from either minute.
    assert first["before_us"]["after"]["60"] == {"percent": 4.0, "trades": 1, "wins": 1}
    assert first["day"]["after"]["60"]["trades"] == 3
    # A tested session without a trade is nothing after its first minutes too, and counts.
    assert found["2026-11-05"]["windows"]["day"]["after"]["60"] == {"percent": 0.0, "trades": 0, "wins": 0}
    # Not asked, not there: what reads a result as before finds what it found.
    assert "after" not in session_results(DAYS, TRADES, SESSIONS)["sessions"]["2026-11-04"]["windows"]["us"]


def test_a_tested_session_without_a_trade_is_nothing_and_one_not_tested_is_no_result():
    found = session_results(DAYS, TRADES, SESSIONS)["sessions"]
    quiet = found["2026-11-05"]
    assert quiet["status"] == "tested" and quiet["partial"] is True
    assert quiet["windows"]["day"] == {
        "percent": 0.0, "profit_loss": 0.0, "trades": 0, "wins": 0, "drawdown": 0.0, "worst_within": None,
        "carried": False, "trade_ids": [],
    }
    assert found["2026-11-06"] == {"status": "no_recorded_turbos", "partial": False, "windows": {}}


def test_a_days_ranking_puts_near_copies_at_one_rank_and_names_a_best_only_when_one_stands_apart():
    ranked = ranking([
        {"configuration": "c", "name": "C", "percent": -2.0},
        {"configuration": "a", "name": "A", "percent": 3.0},
        {"configuration": "b", "name": "B", "percent": 2.97},
        {"configuration": "d", "name": "D", "percent": 0.5},
    ])
    assert [(entry["configuration"], entry["rank"], entry["tied"]) for entry in ranked] == [
        ("a", 1, True), ("b", 1, True), ("d", 3, False), ("c", 4, False),
    ]
    # The two at the top are the same strategy to a hair: neither is the best; the last is alone at the bottom.
    assert [entry["best"] for entry in ranked] == [False] * 4
    assert [entry["worst"] for entry in ranked] == [False, False, False, True]
    assert best_of([{"configuration": "a", "percent": 3.0}, {"configuration": "b", "percent": 2.97},
                    {"configuration": "c", "percent": -2.0}]) == {"configuration": None, "tied": True}
    apart = [{"configuration": "a", "percent": 3.0}, {"configuration": "b", "percent": 1.0}]
    assert best_of(apart) == {"configuration": "a", "tied": False}
    assert ranking(apart)[0]["best"] and ranking(apart)[1]["worst"]
    # One result, or all the same: no best.
    assert best_of(apart[:1]) is None
    assert best_of([{"configuration": "a", "percent": 1.0}, {"configuration": "b", "percent": 1.02}]) is None


def test_the_false_discovery_rate_is_the_trade_autopsys():
    draws = random.Random(11)
    mine = [{"p": round(draws.random(), 4)} for _ in range(12)] + [{"p": None}]
    theirs = [dict(entry) for entry in mine]
    fdr(mine)
    trade_autopsy._fdr(theirs)
    assert mine == theirs
    assert "q" not in mine[-1]


def days_of(count: int, start: int = 1) -> list[str]:
    return [f"2026-{9 + (number - 1) // 28:02d}-{(number - 1) % 28 + 1:02d}" for number in range(start, start + count)]


def test_every_cell_of_the_matrix_says_how_many_sessions_it_holds():
    days = days_of(12)
    labels = dict(zip(days, ["trend_up"] * 6 + ["range"] * 4 + ["mixed"] * 2))
    results = dict(zip(days, [1.0, 2.0, -1.0, 3.0, 1.5, 0.5, -1.0, -2.0, 0.0, 1.0, 4.0, -4.0]))
    found = matrix([{"configuration": "a", "name": "A", "results": results}], labels, ["trend_up", "trend_down", "range", "mixed"])
    row = found["rows"][0]
    assert [cell["n"] for cell in row["cells"]] == [6, 0, 4, 2]
    assert row["n"] == 12 and found["columns"] == ["trend_up", "trend_down", "range", "mixed"]
    up, none, ranging, mixed = row["cells"]
    assert (up["mean"], up["median"], up["up"], up["down"]) == (1.167, 1.25, 5, 1)
    assert up["days"] == days[:6]
    # No session of that kind: the cell is there all the same, with its nought.
    assert (none["n"], none["mean"], none["few"]) == (0, None, True)
    # Under five sessions: given, greyed, never tested.
    assert ranging["few"] and ranging["mean"] == -0.5 and ranging["p"] is None and not ranging["marked"]
    assert mixed["few"] and mixed["up"] == 1 and mixed["down"] == 1
    # Six trend days against six others: tested.
    assert not up["few"] and up["p"] is not None and found["tested"] == 1


def test_a_session_without_a_kind_or_a_result_is_in_no_cell():
    days = days_of(12)
    labels = {**dict.fromkeys(days[:6], "quiet"), **dict.fromkeys(days[6:], "expansion"), days[0]: None}
    results = {day: 1.0 for day in days[:11]}   # the twelfth day was not tested
    found = matrix([{"configuration": "a", "results": results}], labels, ["quiet", "normal", "expansion"])
    assert [cell["n"] for cell in found["rows"][0]["cells"]] == [5, 0, 5]
    assert found["rows"][0]["n"] == 10


def test_the_chance_test_is_seeded_and_marks_only_what_chance_seldom_does():
    days = days_of(40)
    kinds = ["trend_up", "range"] * 20
    labels = dict(zip(days, kinds))
    draws = random.Random(5)
    # One strategy that earns on trend days and loses on ranges, one that does not care.
    told = {day: (2.0 if kind == "trend_up" else -2.0) + draws.gauss(0, 0.5) for day, kind in labels.items()}
    blind = {day: draws.gauss(0, 2.0) for day in days}
    rows = [{"configuration": "told", "results": told}, {"configuration": "blind", "results": blind}]
    found = matrix(rows, labels, ["trend_up", "range"], permutations=500)
    again = matrix(rows, labels, ["trend_up", "range"], permutations=500)
    assert found == again
    by_row = {row["configuration"]: {cell["column"]: cell for cell in row["cells"]} for row in found["rows"]}
    assert by_row["told"]["trend_up"]["marked"] and by_row["told"]["range"]["marked"]
    assert by_row["told"]["trend_up"]["p"] <= 0.002 and by_row["told"]["trend_up"]["apart"] > 3
    assert not by_row["blind"]["trend_up"]["marked"] and not by_row["blind"]["range"]["marked"]
    assert found["tested"] == 4 and found["marked"] == 2 and found["q"] == 0.10 and found["permutations"] == 500
    # Another seed draws other shuffles: the answer holds, the figures move a little.
    other = matrix(rows, labels, ["trend_up", "range"], permutations=500, seed="other")
    assert other["marked"] == 2 and other != found


def test_twenty_cells_of_noise_seldom_mark_one():
    days = days_of(60)
    draws = random.Random(21)
    kinds = ["trend_up", "trend_down", "reversal", "range", "mixed"]
    labels = {day: kinds[number % 5] for number, day in enumerate(days)}
    rows = [{"configuration": f"c{number}", "results": {day: draws.gauss(0, 2.0) for day in days}} for number in range(4)]
    found = matrix(rows, labels, kinds, permutations=400)
    assert found["tested"] == 20
    # Tested together, none of them stands out: what looks special among twenty is what luck gives.
    assert found["marked"] == 0
    assert all(cell["q"] > 0.10 for row in found["rows"] for cell in row["cells"])


def test_a_kind_that_holds_every_session_has_nothing_to_be_set_against():
    days = days_of(10)
    found = matrix([{"configuration": "a", "results": {day: 1.0 for day in days}}], dict.fromkeys(days, "quiet"),
                   ["quiet", "normal", "expansion"])
    assert found["tested"] == 0 and found["rows"][0]["cells"][0]["p"] is None
    assert matrix([], {}, ["quiet"])["rows"] == []
