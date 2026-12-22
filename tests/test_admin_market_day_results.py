"""
How each backtest did on each session (src/admin/market_day_results.py): a run's trades put in the windows they
were bought in, a day's ranking, and the strategies set against the kinds of day.
"""

import random
from datetime import datetime

from src.admin import trade_autopsy
from src.admin.market_day_results import (
    best_of,
    fdr,
    kind_figures,
    kind_table,
    matrix,
    moment_of,
    rank_correlation,
    ranking,
    session_results,
)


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


def test_each_window_says_what_its_trades_risked_and_the_day_how_far_it_stood_from_its_cap():
    first = session_results(DAYS, TRADES, SESSIONS, cap=-25.0)["sessions"]["2026-11-04"]["windows"]
    said = ("lowest", "lowest_within", "drawdown", "losing_streak", "best_trade", "without_best", "one_trade", "to_cap")

    # Closed in the order 2 (-10 %, -11 % at worst), 1 (+4 %, -2.5 % at worst), 3 (+5 %).
    assert {key: first["day"][key] for key in said} == {
        "lowest": -10.0, "lowest_within": -12.25, "drawdown": -10.0, "losing_streak": 1, "best_trade": 5.0,
        "without_best": -6.4, "one_trade": False, "to_cap": 15.0,
    }
    # Only the trading hours are set against the day's cap.
    assert first["us"]["lowest"] == -10.0 and "to_cap" not in first["us"]
    assert "to_cap" not in session_results(DAYS, TRADES, SESSIONS)["sessions"]["2026-11-04"]["windows"]["day"]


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


# ── a kind of day, every configuration on it ──


def _result(percent: float, **more) -> dict:
    return {"percent": percent, "trades": 1, "wins": int(percent > 0), **more}


def test_a_configurations_sessions_of_a_kind_say_their_count_mean_and_risks():
    found = kind_figures([_result(2.0, lowest=-1.0, drawdown=-27.5, to_cap=24.0),
                          _result(-4.0, lowest=-6.0, drawdown=-6.0, to_cap=19.0),
                          _result(1.0, lowest=-26.0, drawdown=-26.0, to_cap=-1.0, one_trade=True)])

    assert found == {"n": 3, "mean": -0.333, "median": 1.0, "up": 2, "best": 2.0, "worst": -4.0, "lowest": -26.0,
                     "drawdown": -27.5, "cap_reached": 1, "one_trade": 1}
    assert kind_figures([]) == {"n": 0}


def test_ranks_are_correlated_as_spearman_says_ties_sharing_their_rank():
    assert rank_correlation([1, 2, 3, 4], [10, 20, 30, 40]) == 1.0
    assert rank_correlation([1, 2, 3, 4], [4, 3, 2, 1]) == -1.0
    assert rank_correlation([1, 2, 2, 3], [1, 2, 3, 4]) == 0.949
    assert rank_correlation([1, 2], [2, 1]) is None and rank_correlation([1, 1, 1], [1, 2, 3]) is None


def _row(name: str, early: float, late: float, days: list[str], cut: int) -> dict:
    return {"configuration": name * 12, "name": name, "results": {
        day: _result(early if place < cut else late) for place, day in enumerate(days)}}


def test_a_choice_by_kind_of_day_is_judged_on_the_later_sessions_it_was_not_made_on():
    days = [f"2026-11-{number:02d}" for number in range(2, 22)]
    # Twenty sessions: twelve to choose on, eight to judge.
    held = kind_table([_row("a", 3.0, 2.0, days, 12), _row("b", 1.0, 0.5, days, 12), _row("c", -1.0, -2.0, days, 12)],
                      days, minimum=5)

    assert held["sessions"] == 20 and [row["name"] for row in held["rows"]] == ["a", "b", "c"]
    assert held["rows"][0]["earlier"]["n"] == 12 and held["rows"][0]["later"]["n"] == 8
    check = held["check"]
    assert check["chosen_on"] == {"sessions": 12, "from": "2026-11-02", "to": "2026-11-13"}
    assert check["judged_on"] == {"sessions": 8, "from": "2026-11-14", "to": "2026-11-21"}
    assert (check["first_earlier"], check["its_later_rank"], check["said"]) == ("aaaaaaaaaaaa", 1, "held")
    assert check["rank_correlation"] == 1.0

    # The first on the earlier sessions comes last on the later ones: the kind does not tell.
    turned = kind_table([_row("a", 3.0, -2.0, days, 12), _row("b", 1.0, 0.5, days, 12), _row("c", -1.0, 2.0, days, 12)],
                        days, minimum=5)
    assert (turned["check"]["its_later_rank"], turned["check"]["said"]) == (3, "did_not_hold")
    assert turned["check"]["rank_correlation"] == -1.0

    few = kind_table([_row("a", 3.0, 2.0, days[:6], 4)], days[:6], minimum=5)
    assert few["check"]["said"] == "too_few" and few["check"]["compared"] == 0
