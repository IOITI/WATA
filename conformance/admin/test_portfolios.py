"""
Backtests › Portfolios, from outside: several configurations on one account, read from the runs they left, what would complement one
of them, and a portfolio kept as an experiment's candidate. The runs are made up here, and what they make together is counted here too.
"""

import functools
import json

from conformance.admin import runs
from conformance.admin.test_endpoint import call, tokens  # noqa: F401  the fixture
from conformance.admin.test_market_days import CAPITAL_DAYS, LOCKED, made as made_sessions, ready  # noqa: F401  the bench waits for ready
from conformance.harness import until

SETTINGS = {"trade.config.capital_feed": {"enabled": True}, "admin.backtests_enabled": True, "admin.mcp_enabled": True}

ROOT = "/api/portfolios"
CAPITAL = 1000.0
DAYS = CAPITAL_DAYS[1:]
OPEN = [day for day in DAYS if day != LOCKED]
# What each made of each session, a trade an hour from the hour given: the base loses one of three, the one beside it wins those; the
# twin buys when the base does, and the last did not trade the sessions that the base lost.
MADE = {
    "base": (13, {}, [[-3.0] if place % 3 == 1 else [2.0] for place in range(len(DAYS))]),
    "beside": (9, {"stoploss_percent": -9}, [[1.5, 0.5] if place % 3 == 1 else [-0.5] for place in range(len(DAYS))]),
    "twin": (13, {"stoploss_percent": -8}, [[-2.5] if place % 3 == 1 else [2.0] for place in range(len(DAYS))]),
    "idle": (18, {"stoploss_percent": -7}, [[] if place % 3 == 1 else [0.4] for place in range(len(DAYS))]),
}
RUN = {name: f"20261130-09000{place}-00f01{place}" for place, name in enumerate(MADE)}
SHORT = "20261130-090009-00f019"


def left(name: str, hour: int, changes: dict, results: list[list[float]], days: list = DAYS) -> dict[str, object]:
    """A finished run as it is kept, its account followed from one session to the next."""
    files, account = runs.traded(dict(zip(days, results, strict=True)), name, hour=hour, changes=changes), CAPITAL
    for row, session in zip(files["days.json"], results, strict=True):
        profit = round(sum(result * 10 for result in session), 2)
        account += profit
        row.update(profit_loss=profit, equity=round(account, 2))
    return files


def made(place) -> None:
    made_sessions(place)
    runs.scripts(place)
    folder = f"{place.folder}/var/lib/backtests"
    for name, (hour, changes, results) in MADE.items():
        runs.keep(folder, RUN[name], left(name.capitalize(), hour, changes, results))
    runs.keep(folder, SHORT, left("Short", 11, {"stoploss_percent": -6}, [[1.0]] * 6, DAYS[-6:]))


def configuration(bench, name: str) -> str:
    return bench.get(f"{runs.RUNS}/{RUN[name]}").json()["configuration"]


def share_of(name: str) -> list[float]:
    """What a run made of each session, in percent of what its account held that morning; those of the lock box are left out after."""
    found, account = [], CAPITAL
    for session in MADE[name][2]:
        profit = sum(result * 10 for result in session)
        found.append(profit / account * 100)
        account += profit
    return found


def together(shares: dict[str, float]) -> list[float]:
    each = {name: share_of(name) for name in shares}
    return [sum(share / 100 * each[name][place] for name, share in shares.items()) for place, day in enumerate(DAYS) if day != LOCKED]


def compounded(days: list[float]) -> float:
    return 100 * (functools.reduce(lambda so_far, day: so_far * (1 + day / 100), days, 1.0) - 1)


def deepest(days: list[float]) -> float:
    held, top, worst = 1.0, 1.0, 0.0
    for day in days:
        held *= 1 + day / 100
        top = max(top, held)
        worst = min(worst, (held / top - 1) * 100)
    return worst


def tried(bench, members: str, more: str = "", status: int = 200) -> dict:
    return bench.get(f"{ROOT}/try?members={members}{more}", status=status).json()


def near(found: float, counted: float) -> bool:
    return abs(found - counted) < 0.006


def test_what_two_make_together(bench):
    base, beside = configuration(bench, "base"), configuration(bench, "beside")
    assert bench.get(ROOT).json()["portfolios"] == []
    said = tried(bench, f"{base}:60,{beside}:40", "&capital=2000")
    counted = together({"base": 60, "beside": 40})
    assert (said["sessions"], said["capital"]) == (len(OPEN), 2000), said
    assert near(said["portfolio"]["total_percent"], compounded(counted)) and near(said["portfolio"]["worst_drawdown"], deepest(counted)), said["portfolio"]
    assert (said["portfolio"]["won"], said["portfolio"]["lost"]) == (sum(day > 0.05 for day in counted), sum(day < -0.05 for day in counted)), said["portfolio"]
    assert [one["configuration"] for one in said["members"]] == [base, beside]
    for one, name in zip(said["members"], ("base", "beside"), strict=True):
        assert near(one["alone"]["total_percent"], compounded(together({name: 100}))), one
    assert [day["day"] for day in said["by_day"]] == [str(day) for day in OPEN], "but the lock box's"
    assert all(near(day["made"], expected) for day, expected in zip(said["by_day"], counted, strict=True))
    [pair] = said["pairs"]
    assert pair["correlation"] < -0.9, pair


def test_what_stays_in_cash_and_what_is_refused(bench):
    base, beside = configuration(bench, "base"), configuration(bench, "beside")
    half = tried(bench, f"{base}:30,{beside}:20")
    assert near(half["portfolio"]["total_percent"], compounded(together({"base": 30, "beside": 20}))), "the rest of the account makes nothing"
    even = tried(bench, f"{base},{beside}")
    assert [one["share"] for one in even["members"]] == [50, 50]
    for members, status in ((f"{base}:100", 422), (f"{base}:60,{beside}:50", 422), (f"{base}:50,{base}:50", 422), (f"{base}:50,{beside}:none", 422),
                            (f"{base}:50,000000000000:50", 404)):
        tried(bench, members, status=status)
    for more in ("&loss_percent=-1", "&capital=0"):
        tried(bench, f"{base},{beside}", more, status=422)


def test_one_day_limit_for_all_of_them(bench):
    """The base makes over 1 % of the account by 13:20 when it wins: what the other opened at 18:00 those days is left out."""
    base, idle = configuration(bench, "base"), configuration(bench, "idle")
    free = tried(bench, f"{base}:60,{idle}:40")
    assert free["shared_limit"] is None
    limited = tried(bench, f"{base}:60,{idle}:40", "&target_percent=1")["shared_limit"]
    won = sum(place % 3 != 1 and day != LOCKED for place, day in enumerate(DAYS))
    assert (len(limited["stopped"]), limited["trades_left_out"]) == (won, won), limited
    counted = [0.6 * day for day, session in zip(share_of("base"), DAYS, strict=True) if session != LOCKED]
    assert near(limited["portfolio"]["total_percent"], compounded(counted)) and limited["portfolio"]["total_percent"] < free["portfolio"]["total_percent"], limited
    assert limited["assumed"], "an approximation, which says so"


def test_what_complements_it(bench):
    names = {configuration(bench, name): name for name in MADE}
    base = next(one for one, name in names.items() if name == "base")
    found = bench.get(f"{ROOT}/partners?base={base}").json()
    lost = [place for place, day in enumerate(DAYS) if place % 3 == 1 and day != LOCKED]
    assert (found["base"]["configuration"], found["on"]["sessions"], found["too_short"]) == (base, len(lost), 1), found
    assert [names[one["configuration"]] for one in found["copies_of_base"]] == ["twin"], found["copies_of_base"]
    assert [names[one["configuration"]] for one in found["rows"]] == ["beside", "idle"], "the best of the sessions it lost first"
    first, last = found["rows"]
    assert (first["earlier"]["lost"], first["later"]["lost"]) == (0, 0) and first["earlier"]["sessions"] + first["later"]["sessions"] == len(lost), first
    assert last["earlier"]["idle"] == last["earlier"]["sessions"], last
    assert not found["nobody"]
    assert bench.get(f"{ROOT}/partners?about=configuration:{base}").json()["rows"] == found["rows"]
    said = call(bench, "portfolio", {"part": "partners", "base": base})
    assert [one["configuration"] for one in said["rows"]] == [one["configuration"] for one in found["rows"]]
    for query, status in (("", 422), ("?base=000000000000", 404), (f"?base={base}&cause=nothing", 422)):
        bench.get(f"{ROOT}/partners{query}", status=status)


def test_the_operator_keeps_one(bench):
    base, beside = configuration(bench, "base"), configuration(bench, "beside")
    members = [{"configuration": base, "share": 60}, {"configuration": beside, "share": 40}]
    kept = bench.post(ROOT, {"name": "The two", "members": members, "capital": 2000}, status=201).json()
    bench.post(ROOT, {"name": "The two", "members": members}, status=409)
    bench.post(ROOT, {"name": "", "members": members}, status=422)
    page = f"{ROOT}/{kept['id']}"
    whole = bench.get(page).json()
    assert near(whole["portfolio"]["total_percent"], compounded(together({"base": 60, "beside": 40}))) and whole["kept"]["made_by"] == "operator", whole["kept"]
    changed = bench.ask("PATCH", page, json={"revision": whole["revision"], "name": "Both", "limits": {"loss_percent": 2, "target_percent": None}}, status=200).json()
    assert changed["kept"]["name"] == "Both" and changed["shared_limit"]["loss_percent"] == 2, changed["kept"]
    bench.ask("PATCH", page, json={"revision": whole["revision"], "name": "Again"}, status=409)
    listed = bench.get(ROOT).json()["portfolios"]
    assert [(one["id"], one["headline"]["sessions"]) for one in listed] == [(kept["id"], len(OPEN))], listed
    assert "operator's" in str(call(bench, "portfolio_save", {"remove": kept["id"]}, refused=True))
    read = call(bench, "portfolio", {"part": "one", "portfolio_id": kept["id"]})
    assert near(read["portfolio"]["total_percent"], whole["portfolio"]["total_percent"]) and len(json.dumps(read)) < 32_000
    bench.ask("DELETE", f"{page}?revision={whole['revision']}", status=409)
    bench.ask("DELETE", f"{page}?revision={changed['revision']}", status=200)
    bench.get(page, status=404)


def test_claude_keeps_one_as_its_candidate(bench):
    base, beside = configuration(bench, "base"), configuration(bench, "beside")
    asked = {"name": "Claude's two", "members": [f"{base}:50", f"{beside}:50"], "screened": 3}
    assert "open experiment" in str(call(bench, "portfolio_save", asked, refused=True))
    opened = call(bench, "exp_new", {"title": "Two at once", "hypothesis": "Together they fall less.", "family": "portfolios"})["id"]
    kept = call(bench, "portfolio_save", {**asked, "experiment_id": opened})
    portfolio = kept["saved"]["id"]
    assert kept["trials"] == 3, kept
    journal = next(one for one in bench.get("/api/research/experiments").json()["experiments"] if one["id"] == opened)
    assert (journal["trials"], [run["run"] for run in journal["runs"]]) == (3, [portfolio]), journal
    concluded = call(bench, "exp_conclude", {"experiment_id": opened, "verdict": "kept", "notes": "On few days.", "candidate": portfolio})
    assert concluded["forward"], concluded
    [check] = [one for one in bench.get("/api/research/forward").json()["checks"] if one["experiment"] == opened]
    assert (check["candidate"], check["state"], check["days_tested"]) == (portfolio, "active", 0) and check["start"] > str(DAYS[-1]), check
    assert [one["configuration"] for one in check["portfolio"]["members"]] == [base, beside], check
    # The check keeps what it judges: it goes on without the portfolio that was kept.
    assert call(bench, "portfolio_save", {"remove": portfolio}) == {"removed": portfolio}
    assert bench.get(f"/api/research/forward/{check['id']}").json()["state"] == "active"
    bench.post(f"/api/research/forward/{check['id']}/stop")


def test_a_portfolio_whose_run_is_gone(bench):
    """Last, since it takes a run away: it stays in the list, which says why it cannot be read, and so does its page."""
    base, idle = configuration(bench, "base"), configuration(bench, "idle")
    kept = bench.post(ROOT, {"name": "Half gone", "members": [{"configuration": base, "share": 50}, {"configuration": idle, "share": 50}]}, status=201).json()
    bench.ask("DELETE", f"{runs.RUNS}/{RUN['idle']}", status=204)
    # The configurations are listed again every few seconds.
    line = until(lambda: next((one for one in bench.get(ROOT).json()["portfolios"] if one["headline"] is None), None), 60)
    assert line["id"] == kept["id"] and idle in line["why_not"], line
    assert "can no longer be read" in bench.get(f"{ROOT}/{kept['id']}", status=409).json()["detail"]
