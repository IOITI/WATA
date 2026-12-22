"""The Market days page's routes (src/admin/routers/market_days.py), over the service on made-up bars and runs."""

import asyncio
from datetime import date

import pytest

from tests.test_admin_api import PASSWORD, SAME_ORIGIN, client, anonymous, config_path, ctx, make_client, make_ctx  # noqa: F401 (fixtures)
from tests.test_admin_market_days_service import (
    CAPITAL, DUKASCOPY, Backtests, Clock, Reader, filled, releases, us_calendar, weekdays, with_runs,
)
from src.admin.market_days_service import MarketDaysService


@pytest.fixture
def service(ctx, tmp_path, monkeypatch):
    """The service as the admin builds it, on a feed's two weeks and Dukascopy's four; the rules' hours are New York's."""
    import json

    with open(ctx.settings.config_path) as source:
        config = json.load(source)
    for rule in config["trade"]["rules"]:
        if rule["rule_type"] == "market_hours":
            rule["rule_config"].update(timezone="America/New_York", trading_start_hour=2, trading_end_hour=16)
    config["trade"]["config"]["capital_feed"] = {"enabled": True}
    with open(ctx.settings.config_path, "w") as out_file:
        json.dump(config, out_file)
    reader = Reader()
    reader.give(DUKASCOPY, weekdays(date(2026, 10, 12), date(2026, 11, 6)), level=25_010.0)
    reader.give(CAPITAL, weekdays(date(2026, 10, 26), date(2026, 11, 6)))
    backtests = Backtests()
    listed = with_runs(backtests)
    found = MarketDaysService(
        root=str(tmp_path / "backtests"), config_path=ctx.settings.config_path, reader=reader, backtests=backtests,
        configurations=lambda: {"items": listed}, clock=Clock(), us_calendar=us_calendar, releases=releases,
    )
    ctx.market_days = filled(found)
    return found


def test_the_page_is_not_there_without_its_service(client):
    assert client.get("/api/market-days").status_code == 503
    assert client.get("/api/market-days/days/2026-11-04").status_code == 503


def test_the_overview_the_day_and_the_calibration_are_read(client, service):
    found = client.get("/api/market-days").json()
    assert found["asset"] == "capital/US100" and len(found["sessions"]) == 10
    assert found["picked"] == ["aaaaaaaaaaaa", "bbbbbbbbbbbb"] and found["matrix"]["rows"][0]["n"] == 9
    narrowed = client.get("/api/market-days", params={
        "from": "2026-11-02", "to": "2026-11-06", "window": "us", "by": "size", "asset": "dukascopy/us100",
        "configurations": ["cccccccccccc"], "sizes": ["quiet", "normal"],
    }).json()
    assert (narrowed["from"], narrowed["window"], narrowed["by"], narrowed["picked"]) == ("2026-11-02", "us", "size", ["cccccccccccc"])
    day = client.get("/api/market-days/days/2026-10-30", params={"every": "true"}).json()
    assert day["day"] == "2026-10-30" and len(day["ranking"]["day"]) == 3 and len(day["bars"]) == 840
    assert client.get("/api/market-days/calibration").json()["suggested"] is None
    # What cannot be asked is refused before the service is.
    # The live rules' own rows are left out when asked (none is live here: nothing to leave out, and it is said).
    assert client.get("/api/market-days", params={"real": "false"}).json()["real"] is False
    assert client.get("/api/market-days/days/2026-10-30", params={"real": "false"}).json()["real"] is False
    for params in ({"by": "mood"}, {"asset": "../etc"}, {"window": "Day One"}, {"configurations": ["nobody"]},
                   {"shapes": ["a b"]}, {"from": "soon"}, {"real": "perhaps"}):
        assert client.get("/api/market-days", params=params).status_code == 422
    assert client.get("/api/market-days", params={"asset": "capital/GOLD"}).status_code == 404
    assert client.get("/api/market-days/days/2026-11-07").status_code == 404
    assert client.get("/api/market-days/days/someday").status_code == 422


def test_the_day_maps_notes_of_a_period_are_read_and_never_written_here(client, service):
    kept = asyncio.run(service.add_note(by="claude:desktop", day=date(2026, 11, 4), causes=["release"], text="CPI."))

    found = client.get("/api/market-days/notes", params={"from": "2026-11-01", "to": "2026-11-30"}).json()

    assert found["total"] == 1 and found["notes"] == [kept] and found["by_cause"] == {"release": 1}
    assert client.get("/api/market-days/notes", params={"to": "2026-11-03"}).json()["total"] == 0
    assert client.get("/api/market-days/notes", params={"cause": "luck"}).status_code == 422
    assert client.get("/api/market-days/notes", params={"cause": "a b"}).status_code == 422
    assert client.post("/api/market-days/notes", headers=SAME_ORIGIN, json={}).status_code == 405


def test_a_sessions_looks_its_twins_and_the_session_of_now_are_read(client, service):
    alike = client.get("/api/market-days/days/2026-11-04/alike").json()
    assert (alike["day"], alike["window"]) == ("2026-11-04", "day") and [look["minutes"] for look in alike["early"]] == [30, 60]
    assert set(alike["twins"]) == {"whole", "start"} and alike["twins"]["whole"]["known"] is True
    assert [row["id"] for row in alike["rows"]] == ["aaaaaaaaaaaa", "bbbbbbbbbbbb"]
    one = client.get("/api/market-days/days/2026-11-04/alike", params={
        "window": "us", "configurations": ["cccccccccccc"], "real": "false", "asset": "capital/US100"}).json()
    assert one["window"] == "us" and [row["id"] for row in one["rows"]] == ["cccccccccccc"]
    assert client.get("/api/market-days/days/2026-11-07/alike").status_code == 404
    for params in ({"window": "Day One"}, {"asset": "../etc"}, {"configurations": ["nobody"]}, {"real": "perhaps"}):
        assert client.get("/api/market-days/days/2026-11-04/alike", params=params).status_code == 422
    # Saturday 7 November at noon UTC, as the service's clock says: no session of now.
    today = client.get("/api/market-days/today").json()
    assert (today["day"], today["session"], today["windows"], today["current"]) == ("2026-11-07", "none", [], None)
    assert client.get("/api/market-days/today", params={"asset": "capital/GOLD"}).status_code == 404
    assert client.get("/api/market-days/today", params={"asset": "../etc"}).status_code == 422


def test_the_overview_is_read_by_the_first_hour_and_by_the_releases(client, service):
    early = client.get("/api/market-days", params={"by": "early_size", "window": "us"}).json()
    assert early["by"] == "early_size" and early["matrix"]["columns"] == ["looked_quiet", "looked_normal", "looked_expansion"]
    kinds = client.get("/api/market-days", params={"by": "release_kind", "kinds": ["CPI", "JOLTS"], "releases": "with"}).json()
    assert kinds["matrix"]["columns"] == ["no_release", "CPI", "JOLTS"] and kinds["releases"] == "with"
    assert [row["day"] for row in kinds["sessions"] if row["matches"]] == ["2026-11-04"]
    for params in ({"releases": "perhaps"}, {"kinds": ["cpi"]}, {"kinds": ["A B"]}, {"by": "early"}):
        assert client.get("/api/market-days", params=params).status_code == 422
    # A kind the calendar does not keep is refused in words.
    unknown = client.get("/api/market-days", params={"kinds": ["EARNINGS"]})
    assert unknown.status_code == 422 and "Releases are among" in unknown.json()["detail"]


def test_the_settings_are_saved_from_the_revision_read_and_sessions_computed_again_when_asked(client, service):
    read = client.get("/api/market-days/settings").json()
    assert read["revision"] == 0 and len(read["thresholds"]) == 15
    saved = client.put("/api/market-days/settings", headers=SAME_ORIGIN,
                       json={"revision": 0, "thresholds": {"trend_walk": 2.5}, "minimum_days": 4})
    assert saved.status_code == 200 and saved.json()["revision"] == 1 and saved.json()["minimum_days"] == 4
    stale = client.put("/api/market-days/settings", headers=SAME_ORIGIN, json={"revision": 0, "thresholds": {}})
    assert stale.status_code == 409 and "meanwhile" in stale.json()["detail"]
    wrong = client.put("/api/market-days/settings", headers=SAME_ORIGIN, json={"revision": 1, "thresholds": {"trend_walk": 99}})
    assert wrong.status_code == 422 and "trend_walk" in wrong.json()["detail"]
    asked = client.post("/api/market-days/recompute", headers=SAME_ORIGIN,
                        json={"asset": "capital/US100", "from": "2026-11-02", "to": "2026-11-06"})
    assert asked.status_code == 202 and asked.json() == {"asset": "capital/US100", "sessions": 5}
    assert len(client.get("/api/market-days").json()["sessions"]) == 5
    assert asyncio.run(service.catch_up()) == 0
    assert len(client.get("/api/market-days").json()["sessions"]) == 10
    assert client.post("/api/market-days/recompute", headers=SAME_ORIGIN, json={"from": "soon"}).status_code == 422
    assert client.post("/api/market-days/recompute", headers=SAME_ORIGIN, json={"asset": 3}).status_code == 422


def test_a_file_that_cannot_be_read_is_said_to_the_page(client, service, tmp_path):
    (tmp_path / "backtests" / "market_days" / "settings.json").write_text("{ not json")
    for path in ("/api/market-days", "/api/market-days/settings", "/api/market-days/calibration",
                 "/api/market-days/days/2026-11-04", "/api/market-days/days/2026-11-04/alike", "/api/market-days/today"):
        answer = client.get(path)
        assert answer.status_code == 503 and "left as it is" in answer.json()["detail"]
