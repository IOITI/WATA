"""
What a day of trades risked on its way (src/admin/day_risk.py): how low its compounded result went, at its closes and
with each trade's worst while held, its deepest fall from its own high, its losing streak, its best trade and what the
day was without it, and how far it stood from the day's loss cap.
"""

from src.admin import day_risk


def test_a_day_says_how_low_it_went_and_whether_one_trade_made_it():
    # +2 %, -3 %, -4 % then +10 %: 1.02, 0.9894, 0.949824 then 1.0448064.
    found = day_risk.figures([2.0, -3.0, -4.0, 10.0], [-1.0, -5.0, -6.0, -2.0], cap=-25.0)

    assert found == {
        "lowest": -5.02,
        # Before the third trade the day stood at 0.9894; that trade's worst (-6 %) took it to 0.930036.
        "lowest_within": -7.0,
        # From its high of 1.02, not from the day's start.
        "drawdown": -6.88,
        "losing_streak": 2,
        "best_trade": 10.0,
        "without_best": -5.02,
        "one_trade": True,
        "to_cap": 19.98,
    }


def test_a_day_that_never_fell_has_its_lowest_at_zero_and_no_cap_without_one():
    found = day_risk.figures([1.0, 2.0])

    assert found["lowest"] == 0.0 and found["lowest_within"] == 0.0
    assert found["one_trade"] is False and "to_cap" not in found
    # A worst while held that is unknown is left out; a lowest at a close is never above the lowest within.
    assert day_risk.figures([-3.0], [None])["lowest_within"] == -3.0
    assert day_risk.figures([]) == {}


def test_losses_after_gains_are_a_drawdown_the_lowest_never_shows():
    # Up 20 %, then five losses of 3.5 % in a row: the day never stands under its start, and gave a sixth back.
    found = day_risk.figures([20.0, -3.5, -3.5, -3.5, -3.5, -3.5], cap=-25.0)

    assert found["lowest"] == 0.0 and found["to_cap"] == 25.0
    assert found["drawdown"] == -16.32 and found["losing_streak"] == 5
    assert day_risk.short(found, 6)["drawdown"] == -16.32
    # A day that only fell: its drawdown is its lowest, said once.
    fell = day_risk.figures([-3.0, -2.0])
    assert fell["drawdown"] == fell["lowest"] == -4.94 and "drawdown" not in day_risk.short(fell, 2)


def test_a_trade_at_nothing_counts_as_lost_and_one_trade_alone_never_made_a_day():
    assert day_risk.figures([0.0, 0.0, 1.0])["losing_streak"] == 2
    alone = day_risk.figures([4.0])
    assert alone["one_trade"] is False and alone["without_best"] == 0.0
    # A day the cap stopped: its lowest at or under the cap.
    assert day_risk.figures([-26.0], cap=-25.0)["to_cap"] == -1.0


def test_a_runs_trades_are_read_day_by_day_in_the_order_they_closed():
    trades = [
        {"id": 1, "day": "2026-11-02", "performance_percent": 5.0, "min_performance_percent": -1.0,
         "exit": {"filled_at": "2026-11-02T15:00:00Z"}},
        {"id": 2, "day": "2026-11-02", "performance_percent": -10.0, "min_performance_percent": -12.0,
         "exit": {"filled_at": "2026-11-02T10:00:00Z"}},
        {"id": 3, "day": "2026-11-03", "performance_percent": None, "exit": {}},
        {"id": 4, "day": "2026-11-04", "performance_percent": -2.0, "exit": {"filled_at": "2026-11-04T10:00:00Z"}},
    ]

    found = day_risk.by_day(trades, cap=-25.0)

    # The loss closed first: the day fell to -10 %, -12 % within it, before the win.
    assert found["2026-11-02"]["lowest"] == -10.0 and found["2026-11-02"]["lowest_within"] == -12.0
    assert found["2026-11-02"]["to_cap"] == 15.0
    # A day whose only trade is still open has nothing to say.
    assert "2026-11-03" not in found
    assert found["2026-11-04"] == {"lowest": -2.0, "lowest_within": -2.0, "drawdown": -2.0, "losing_streak": 1,
                                   "best_trade": -2.0, "without_best": 0.0, "one_trade": False, "to_cap": 23.0}


def test_held_short_a_day_says_only_what_its_figures_add():
    two = day_risk.figures([2.0, -3.0, -4.0, 10.0], [-1.0, -5.0, -6.0, -2.0], cap=-25.0)
    assert day_risk.short(two, 4) == two

    one = day_risk.figures([-3.0], [-3.0], cap=-25.0)
    assert day_risk.short(one, 1) == {"lowest": -3.0, "losing_streak": 1, "to_cap": 22.0}
    assert day_risk.short({}, 0) == {}
    assert day_risk.cap_of({"max_day_loss": -15}) == -15.0 and day_risk.cap_of({}) == -25.0
    assert day_risk.cap_of({"max_day_loss": "much"}) is None
