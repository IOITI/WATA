"""
What is asked by hand beside the price recorder, in its container (wataprices; watactl prices): its bars as a file, whether
Saxo gives a price for an instrument, and what it answers about the turbos. The made-up Saxo sees that nothing is ordered.
"""

import gzip
import json
import os
import re
import signal
import subprocess
import urllib.parse
from datetime import datetime, timezone

import pytest

from conformance.fakes import clock
from conformance.fakes.saxo import ACCOUNT, CLIENT, KEY, SECRET, Saxo, Turbo, limited, refused
from conformance.fakes.scripted import Answer
from conformance.harness import ROOT, free_port, until
from conformance.here import held_here
from conformance.services.test_saxo import Login

ROLE = "price_recorder"
INDEX, KNOCK_OUT = 1909050, "WarrantOpenEndKnockOut"
WEDNESDAY, SATURDAY = datetime(2026, 11, 18, 14, 0, tzinfo=timezone.utc), datetime(2026, 11, 21, 14, 0, tzinfo=timezone.utc)
ACCOUNTS, SEARCH, DETAILS = "GET /openapi/port/v1/accounts/me", "GET /openapi/ref/v1/instruments/?", "GET /openapi/ref/v1/instruments/details?"
PRICES, SESSION, CONNECT = "GET /openapi/trade/v1/infoprices/list", "GET /openapi/root/v1/sessions/capabilities", "GET /oapi/streaming/ws/connect"
INFO, TRADABLE = "/openapi/trade/v1/infoprices/subscriptions", "/openapi/trade/v1/prices/subscriptions"
OF_THE_CONFIGURATION = "webserver.app_secret is using the default value. For production, it should be changed to a strong secret key."


class Container:
    """The recorder's, where the commands are run: its configuration, its keys, its folder."""

    def __init__(self, place, programs):
        self.place, self._programs = place, programs
        self.clock = clock.Clock(place.folder, WEDNESDAY)
        self.config = place.start(ROLE, programs=programs, changes={"trade.config.price_recorder.enabled": False}, environment=self.clock.environment)
        self.config.says("The service stays idle.")
        self.config.stop()

    def configured(self, name: str, change) -> str:
        """The path of its configuration once changed."""
        with open(self.config.config, encoding="utf-8") as file:
            config = json.load(file)
        change(config)
        path = os.path.join(self.place.folder, "etc", f"{name}.json")
        with open(path, "w", encoding="utf-8") as file:
            json.dump(config, file)
        return path

    def runs(self, command: str, *arguments: str, **around: str) -> subprocess.Popen:
        program = [os.path.join(self._programs.folder, "watactl"), "prices", command]
        around = {"PATH": os.environ["PATH"], "TZ": "UTC", "WATA_APP_ROLE": ROLE, "WATA_CONFIG_PATH": self.config.config,
                  "WATA_KEYS_DIR": os.path.join(self.place.folder, f"keys-{ROLE}-0"), **self.clock.environment, **around}
        # A program begun behind another (these tests with an & after them) is deaf to Ctrl-C unless it is told not to be.
        return subprocess.Popen(held_here([*program, *arguments]), cwd=self.place.folder, env=around, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True,
                                preexec_fn=lambda: signal.signal(signal.SIGINT, signal.SIG_DFL))


def ended(ran: subprocess.Popen) -> tuple[int, str, str]:
    """Its exit code, what it said and what it said was wrong."""
    said, wrong = ran.communicate(timeout=60)
    assert not [secret for secret in (ACCOUNT, CLIENT, SECRET, "access-") if secret in said + wrong]
    return ran.returncode, said, wrong


@pytest.fixture(scope="module")
def container(place, led):
    clock.build(ROOT, "watactl", led.folder)
    with open(os.path.join(led.folder, "watactl"), "rb") as program:
        assert b"-tags=conformance" in program.read(), "watactl was not built with the tag conformance: it would ask the real Saxo"
    place.tables()
    place.seal("saxo.live.app", {"app_key": KEY, "app_secret": SECRET})
    place.seal("telegram.bot", {"token": "123456789:made-up-for-the-tests-0123456789ab", "chat_id": "4242"})
    return Container(place, led)


@pytest.fixture
def saxo(container):
    turbos = [Turbo(INDEX, "Index", 0, 24000.5, 24002.0, "CfdOnIndex", 0), Turbo(211, "Long", 23000, 5.00, 5.02, underlying=INDEX, volume=950.5),
              Turbo(213, "Long", 22900, 4.10, 4.13, underlying=INDEX), Turbo(214, "Long", 22800, 7.10, 7.13, underlying=INDEX),
              Turbo(212, "Short", 24000, 4.50, 4.52, KNOCK_OUT, INDEX)]
    with Saxo(turbos) as api:
        Login(container.place).put(api.login())
        yield api


def asked(saxo) -> list[str]:
    """What Saxo was asked, in order, each name of a stream hidden."""
    return [re.sub("probe-[0-9a-f]{12}", "probe-1", f"{one.method} {one.path.partition('?')[0].rstrip('/')}") for one in saxo.asked]


# ── the bars as a file ──

HEADER = ("ts,uic,asset_type,symbol,description,role,indice,direction,barrier,issuer,"
          "bid_open,bid_high,bid_low,bid_close,ask_open,ask_high,ask_low,ask_close,updates,delayed_minutes\r\n")


@pytest.fixture(scope="module")
def recorded(container):
    """Three instruments, and the bars of the days around the end of the summer time (25 October 2026)."""
    sql, then = container.place.sql, datetime(2026, 10, 20, tzinfo=timezone.utc)
    sql("CREATE TABLE price_bar_10s_y2026m10 PARTITION OF price_bar_10s FOR VALUES FROM ('2026-10-01') TO ('2026-11-01')")
    for instrument in ((1, 211, "MiniFuture", "T211:xpar", 'NASDAQ100 "MINI" Long 23000,5 SG', "EUR", "turbo", "us100", INDEX, "long", 23000.5, "SG"),
                       (2, INDEX, "CfdOnIndex", None, None, None, "underlying", "us100", INDEX, None, None, None),
                       (3, 31, "MiniFuture", "é", "DAX\nMINI", "EUR", "turbo", "de40", 4911, "short", 1e16, None)):
        sql("INSERT INTO price_instrument VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $13)", *instrument, then)
    for second, bar in (("2026-10-24 21:59:50", "1, 1, 1, 1, 1, 1, 1, 1, 1, 0"), ("2026-10-24 22:00:00", "5, 5.1, 4.9, 5.05, NULL, NULL, NULL, NULL, 0, 15"),
                        ("2026-10-25 22:59:50", "0.1, 1e-05, 123456789.125, 1e22, 5, 5.12, 5, 5.12, 32767, 0"), ("2026-10-25 23:00:00", "2, 2, 2, 2, 2, 2, 2, 2, 2, 0")):
        for instrument in (3, 2, 1):
            sql(f"INSERT INTO price_bar_10s VALUES ('{second}+00', {instrument}, {bar})")
    sql("""INSERT INTO price_bar_10s SELECT at, 1 + number % 2, number / 7.0, number / 3.0, 0.1, 5, 5, 5, 5, number, number % 50, 0
           FROM (SELECT number, '2026-10-05 00:00+00'::timestamptz + number / 2 * interval '10 seconds' AS at FROM generate_series(0, 40003) AS number) AS each""")
    return container


def test_what_was_recorded_becomes_a_file(recorded):
    ran = recorded.runs("export", "--from", "2026-10-25")
    path = "var/lib/price_export/prices_2026-10-25_2026-10-25.csv.gz"
    assert ended(ran) == (0, f"6 bars from 2026-10-25 to 2026-10-25 (Europe/Paris) written to {path}\n", f"{OF_THE_CONFIGURATION}\n")
    with gzip.open(os.path.join(recorded.place.folder, path), "rt", encoding="utf-8", newline="") as file:
        assert file.read() == HEADER + """\
2026-10-24T22:00:00Z,211,MiniFuture,T211:xpar,"NASDAQ100 ""MINI"" Long 23000,5 SG",turbo,us100,long,23000.5,SG,5.0,5.1,4.9,5.05,,,,,0,15
2026-10-24T22:00:00Z,1909050,CfdOnIndex,,,underlying,us100,,,,5.0,5.1,4.9,5.05,,,,,0,15
2026-10-24T22:00:00Z,31,MiniFuture,é,"DAX
MINI",turbo,de40,short,1e+16,,5.0,5.1,4.9,5.05,,,,,0,15
2026-10-25T22:59:50Z,211,MiniFuture,T211:xpar,"NASDAQ100 ""MINI"" Long 23000,5 SG",turbo,us100,long,23000.5,SG,0.1,1e-05,123456789.125,1e+22,5.0,5.12,5.0,5.12,32767,0
2026-10-25T22:59:50Z,1909050,CfdOnIndex,,,underlying,us100,,,,0.1,1e-05,123456789.125,1e+22,5.0,5.12,5.0,5.12,32767,0
2026-10-25T22:59:50Z,31,MiniFuture,é,"DAX
MINI",turbo,de40,short,1e+16,,0.1,1e-05,123456789.125,1e+22,5.0,5.12,5.0,5.12,32767,0
""".replace("\n", "\r\n").replace("DAX\r\n", "DAX\n")


def test_every_bar_of_an_index_is_written_once(recorded):
    out = os.path.join(recorded.place.folder, "made", "for-it", "of-october.csv.gz")
    ran = recorded.runs("export", "--from", "2026-10-05", "--to", "2026-10-08", "--indice", "us100", "--out", out)
    assert ended(ran)[:2] == (0, f"40004 bars from 2026-10-05 to 2026-10-08 (Europe/Paris) written to {out}\n")
    uics, symbols = {1: 211, 2: INDEX}, {1: 'T211:xpar,"NASDAQ100 ""MINI"" Long 23000,5 SG",turbo,us100,long,23000.5,SG', 2: ",,underlying,us100,,,"}
    kinds = {1: "MiniFuture", 2: "CfdOnIndex"}
    rows = recorded.place.sql("SELECT * FROM price_bar_10s WHERE ts < '2026-10-20' ORDER BY ts, instrument_id")
    lines = [f"{row['ts']:%Y-%m-%dT%H:%M:%SZ},{uics[row['instrument_id']]},{kinds[row['instrument_id']]},{symbols[row['instrument_id']]},"
             + ",".join(repr(value) for value in list(row.values())[2:]) + "\r\n" for row in rows]
    with gzip.open(out, "rt", encoding="utf-8", newline="") as file:
        assert file.read() == HEADER + "".join(lines)

    # In the place of the one before: a day without a bar, then the bars of an index without a name, which are none.
    for asked_for, day in ((["--from", "2026-10-10"], "2026-10-10"), (["--from", "2026-10-05", "--indice", ""], "2026-10-05")):
        ran = recorded.runs("export", *asked_for, "--out", out)
        assert ended(ran)[1] == f"0 bars from {day} to {day} (Europe/Paris) written to {out}\n"
        with gzip.open(out, "rt", encoding="utf-8", newline="") as file:
            assert file.read() == HEADER


# ── is an instrument quoted? ──


def test_an_instrument_is_looked_for_by_its_number(container, saxo):
    ran = container.runs("probe", "--uic", str(INDEX), "--label", "nasdaq", **saxo.environment)
    assert ended(ran) == (0, """\
UIC 1909050  CfdOnIndex    NASDAQ100 MINI Index 0 SG
    bid 24000.5  ask 24002.0  mid 24001.25  (Indicative/Indicative, market Open)
    volume: Saxo gives none for it: record_volume would record nothing
    -> recordable, in real time

To record it, in trade.config.price_recorder.instruments:
    {"label": "nasdaq", "uic": 1909050, "asset_type": "CfdOnIndex"}
""", f"{OF_THE_CONFIGURATION}\n")
    assert asked(saxo) == [ACCOUNTS, DETAILS.rstrip("/?"), PRICES]
    query = {"AccountKey": [ACCOUNT], "Uics": [str(INDEX)], "AssetType": ["CfdOnIndex"], "FieldGroups": ["Quote,PriceInfoDetails"]}
    assert urllib.parse.parse_qs(saxo.of(PRICES)[0].path.partition("?")[2]) == query


def test_or_by_its_name(container, saxo):
    listed = [{"Identifier": 4910, "AssetType": "StockIndex", "Symbol": "NAS100.I", "Description": "US Tech 100"}, {"Identifier": INDEX, "AssetType": "CfdOnIndex"},
              {"Identifier": 211, "AssetType": "MiniFuture", "Symbol": "T211:xpar"}, {"Identifier": 213, "AssetType": "MiniFuture"}, {"AssetType": "StockIndex"}]
    saxo.answers(SEARCH, Answer(200, {"Data": listed}))
    # 4910 has no price, nor has the index: only its volume is what this account may not have. 213 is refused.
    no, forbidden = Answer(200, {"Data": []}), refused("NoAccess", "Not for this account", 403)
    saxo.answers(PRICES, no, forbidden, Answer(200, {"Data": [{**saxo.turbos[INDEX].priced, "Quote": {**saxo.turbos[INDEX].quote, "DelayedByMinutes": 15}}]}),
                 Answer(200, {"Data": [saxo.turbos[211].told(["PriceInfoDetails"])]}), forbidden, forbidden)
    why = "Saxo API Error (403): Not for this account (Status: 403) (Saxo: Not for this account [NoAccess])"
    code, said, wrong = ended(container.runs("probe", "--keywords", "US Tech 100", "--asset-types", "StockIndex,CfdOnIndex,MiniFuture", **saxo.environment))
    assert (code, said) == (0, f"""\
UIC 4910  StockIndex  NAS100.I  US Tech 100
    -> Saxo returned no price row
UIC 1909050  CfdOnIndex{"    "}
    bid 24000.5  ask 24002.0  mid 24001.25  (Indicative/Indicative, market Open)
    volume: Saxo refuses a request that asks for it ({why}): leave record_volume off
    -> recordable, but the price is 15 min late
UIC 211  MiniFuture  T211:xpar{"  "}
    bid 5.0  ask 5.02  mid 5.01  (Indicative/Indicative, market Open)
    volume: 950.5 today: record_volume would record it
    -> recordable, in real time
UIC 213  MiniFuture{"    "}
    -> request refused: {why}

To record it, in trade.config.price_recorder.instruments:
    {{"label": "us100", "uic": 1909050, "asset_type": "CfdOnIndex"}}
""")
    query = {"Keywords": ["US Tech 100"], "AssetTypes": ["StockIndex,CfdOnIndex,MiniFuture"], "$top": ["20"], "AccountKey": [ACCOUNT]}
    assert urllib.parse.parse_qs(saxo.of(SEARCH)[0].path.partition("?")[2]) == query
    assert wrong.splitlines() == [OF_THE_CONFIGURATION, *["Saxo API Error (async): Status=403, Code=NoAccess, Msg=Not for this account, Endpoint=InfoPrices"] * 3]


# ── what Saxo answers about the turbos ──


FOLLOWED = [{"AccountKey": ACCOUNT, "AssetType": kind, "FieldGroups": ["Quote", "DisplayAndFormat", "InstrumentPriceDetails", "Commissions"], "Uics": uics}
            for kind, uics in (("MiniFuture", "213,211"), (KNOCK_OUT, "212"))]


def test_the_turbos_are_asked_about_and_none_is_ordered(container, saxo):
    orders = [{"OrderType": "Market", "DurationTypes": ["DayOrder", "ImmediateOrCancel"]}, {"OrderType": "Limit", "DurationTypes": ["DayOrder"]}]
    detailed = {"IsTradable": True, "ExchangeId": "CATS_SAXO", "IssuerName": "Made up", "SupportedOrderTypes": ["Market", "Limit", "StopIfTraded"],
                "SupportedOrderTypeSettings": orders, "TickSize": 0.01}
    saxo.answers(DETAILS, refused("InvalidRequest", "No such field group"), Answer(200, {"Data": [
        {"Uic": uic, "AssetType": saxo.turbos[uic].kind, "Description": f"Turbo {uic}", "CurrencyCode": "EUR", **detailed} for uic in (211, 212, 213)]}))
    ran = container.runs("tradable", "--minutes", "0.05", "--amount", "3", **saxo.environment)
    until(lambda: len(saxo.references("prices")) == 3, 30)
    saxo.quotes(211, 5.1, 5.12)
    saxo.tells(("px-211", {"Quote": {"Ask": 5.22, "Bid": 5.2, "DelayedByMinutes": 1}}))
    code, said, wrong = ended(ran)
    path = re.search("Every message: (.*)\n", said)[1]
    assert code == 0 and re.fullmatch(r"var/lib/price_export/tradable-20261118T140\d\d\dZ\.jsonl\.gz", path)

    taken = """\
    tradable: True; exchange CATS_SAXO; issuer Made up
    orders Saxo takes: Market (DayOrder, ImmediateOrCancel); Limit (DayOrder); StopIfTraded
    Market with ImmediateOrCancel: taken
    Market with FillOrKill: not taken
    Limit with ImmediateOrCancel: not taken
    Switch (sell one, buy another, in one order): not taken
"""
    still = """\
    InfoPrice: 1 messages, 0 changes; Indicative/Indicative
    tradable price: 1 messages, 0 changes; Indicative/Indicative
    apart: the InfoPrice's ask stood 0 % from the tradable ask at the median, 0 % at p90, 0 % at most (signed median 0 %)
"""
    refusal = "Saxo API Error (400): No such field group (Status: 400) (Saxo: No such field group [InvalidRequest])"
    assert re.sub(r"[\d.]+ s (for|at)", r"T s \1", said) == f"""\
Saxo session: TradeLevel OrdersOnly, DataLevel Premium
Gateway round trip (10 requests, HTTP/1.1): T s for the first (it opens the connection), then T s at the median, T s at p90

UIC 213  MiniFuture  Turbo 213  (us100 long)
{taken}{still}
UIC 211  MiniFuture  Turbo 211  (us100 long)
{taken}\
    InfoPrice: 2 messages, 1 change; Indicative/Indicative
    tradable price: 3 messages, 2 changes, every T s at the median, T s at p90, T s at most; Indicative/Indicative; delayed 1 min
    apart: the InfoPrice's ask stood 1.9157 % from the tradable ask at the median, 1.9157 % at p90, 1.9157 % at most (signed median -1.9157 %)

UIC 212  WarrantOpenEndKnockOut  Turbo 212  (us100 short)
{taken}{still}
Notes:
    Saxo refused the details' field groups (OrderSetting,SupportedOrderTypeSettings,TradingSessions): asked without them. {refusal}

Every message: {path}
"""
    assert re.sub(r"http://127\.0\.0\.1:\d+", "HERE", wrong).splitlines() == [
        f"WARNING src.configuration: {OF_THE_CONFIGURATION}",
        """ERROR src.saxo_openapi.async_client: AsyncAPI: GET HERE/openapi/ref/v1/instruments/details → 400 {"ErrorInfo": {"ErrorCode": "InvalidRequest", "Message": "No such field group"}}""",
        "ERROR src.trade.async_services: Saxo API Error (async): Status=400, Code=InvalidRequest, Msg=No such field group, Endpoint=InstrumentsDetails"]

    searches = [SEARCH.rstrip("/?"), PRICES, PRICES] * 2
    left = [f"DELETE {INFO}/probe-1/info-1", f"DELETE {INFO}/probe-1/info-2", *(f"DELETE {TRADABLE}/probe-1/px-{uic}" for uic in (213, 211, 212))]
    assert asked(saxo) == [ACCOUNTS, *[SESSION] * 11, *searches, *[DETAILS.rstrip("?")] * 2, CONNECT, *[f"POST {INFO}"] * 2, *[f"POST {TRADABLE}"] * 3, *left]
    subscriptions = [one.json for one in saxo.asked if one.method == "POST"]
    whole = {"ContextId": subscriptions[0]["ContextId"], "Format": "application/json"}
    assert subscriptions == [
        *({"Arguments": arguments, "ReferenceId": f"info-{number}", "RefreshRate": 1000, **whole} for number, arguments in enumerate(FOLLOWED, start=1)),
        *({"Arguments": {"AccountKey": ACCOUNT, "Uic": uic, "AssetType": saxo.turbos[uic].kind, "FieldGroups": ["Quote"], "Amount": 3.0},
           "ReferenceId": f"px-{uic}", "RefreshRate": 100, **whole} for uic in (213, 211, 212))]

    with gzip.open(os.path.join(container.place.folder, path), "rt", encoding="utf-8") as file:
        about, *quotes = [json.loads(line) for line in file]
    assert list(about) == ["kind", "started_at", "environment", "session", "round_trip", "turbos", "seconds", "heartbeats", "figures", "notes"]
    assert (about["kind"], about["environment"], about["session"]) == ("probe", "live", {"trade_level": "OrdersOnly", "data_level": "Premium"})
    assert about["started_at"].startswith("2026-11-18T14:0") and about["started_at"].endswith("+00:00") and about["seconds"] == 3 and about["heartbeats"] == 0
    assert about["turbos"][0] == {"uic": 213, "asset_type": "MiniFuture", "indice": "us100", "direction": "long", "description": "NASDAQ100 MINI Long 22900 SG", "details": {
        "Uic": 213, "AssetType": "MiniFuture", "Description": "Turbo 213", **detailed}}
    assert [(one["kind"], one["feed"], one["uic"], one["bid"], one["ask"], one["delayed_minutes"]) for one in quotes] == [
        ("quote", "info", 213, 4.1, 4.13, 0), ("quote", "info", 211, 5.0, 5.02, 0), ("quote", "info", 212, 4.5, 4.52, 0),
        ("quote", "tradable", 213, 4.1, 4.13, 0), ("quote", "tradable", 211, 5.0, 5.02, 0), ("quote", "tradable", 212, 4.5, 4.52, 0),
        ("quote", "info", 211, 5.1, 5.12, 0), ("quote", "tradable", 211, 5.1, 5.12, 0), ("quote", "tradable", 211, 5.2, 5.22, 1)]
    assert list(quotes[0]) == ["kind", "at", "feed", "uic", "bid", "ask", "price_type_bid", "price_type_ask", "market_state", "delayed_minutes", "last_updated"]
    assert [one["at"] for one in quotes] == sorted(one["at"] for one in quotes)


def test_a_run_that_is_cut_short_leaves_no_subscription(container, saxo):
    ran = container.runs("tradable", "--uic", "211", "--uic", "999", **saxo.environment)
    until(lambda: saxo.references("prices"), 30)
    ran.send_signal(signal.SIGINT)
    code, said, _ = ended(ran)
    assert (code, said) == (130, "")  # as a shell says of a program that Ctrl-C ended
    assert asked(saxo)[-5:] == [CONNECT, f"POST {INFO}", f"POST {TRADABLE}", f"DELETE {INFO}/probe-1/info-1", f"DELETE {TRADABLE}/probe-1/px-211"]


def test_a_command_that_cannot_start_says_why(container, saxo):
    for command in (["export", "--from", "2026-10-25"], ["probe", "--uic", "1"], ["tradable"], ["history", "--days", "2026-11-20"]):
        assert ended(container.runs(*command, WATA_CONFIG_PATH="")) == (10, "", "WATA_CONFIG_PATH not set\n")
    code, said, wrong = ended(container.runs("tradable", "--minutes", "31"))
    assert (code, said, wrong.splitlines()[-1]) == (2, "", "wataprices tradable: error: --minutes must be between 0 and 30")

    elsewhere = container.configured("without-a-database", lambda config: config["postgresql"].update(dsn=f"postgresql://wata:made-up@127.0.0.1:{free_port()}/wata"))
    for command, why in ((["export", "--from", "2026-10-25"], ""), (["probe", "--uic", "1"], "ConnectionRefusedError"),
                         (["tradable"], "PostgreSQL could not be read for the recorder's credentials (ConnectionRefusedError): try again.")):
        code, said, wrong = ended(container.runs(*command, WATA_CONFIG_PATH=elsewhere, **saxo.environment))
        assert (code, said) == (1, "") and wrong.splitlines()[-1].endswith(why)
    assert saxo.asked == []

    saxo.answers(ACCOUNTS, refused("Forbidden", "Not for this app", 403))
    code, said, wrong = ended(container.runs("probe", "--uic", "1", **saxo.environment))
    assert (code, said) == (1, "") and wrong.splitlines()[-1].endswith("Saxo API Error (403): Not for this app (Status: 403) (Saxo: Not for this app [Forbidden])")
    assert asked(saxo) == [ACCOUNTS]


def test_both_prices_stand_still_while_no_turbo_is_quoted(container, saxo):
    container.clock.shows(SATURDAY)
    code, said, wrong = ended(container.runs("tradable", "--uic", "999", **saxo.environment))
    assert code == 0 and said.endswith("at p90\n\nNotes:\n    Saxo lists no instrument 999.\n")
    assert wrong.splitlines() == [f"WARNING src.configuration: {OF_THE_CONFIGURATION}",
                                  "Saxo quotes the turbos from 08:00 to 22:00 in Paris on weekdays: outside them, both prices stand still."]


# ── which past prices does Saxo still give? ──

CHART = "GET /openapi/chart/v3/charts"


@pytest.fixture(scope="module")
def friday(container):
    """The Friday before: the index as Capital.com's feed recorded it, and two turbos, the first of them knocked out at noon."""
    sql, (first, last) = container.place.sql, (datetime(2026, 11, 20, hour, tzinfo=timezone.utc) for hour in (7, 20))
    for table in ("price_bar_10s", "capital_bar_10s"):
        sql(f"CREATE TABLE IF NOT EXISTS {table}_y2026m11 PARTITION OF {table} FOR VALUES FROM ('2026-11-01') TO ('2026-12-01')")
    sql("DELETE FROM price_instrument")
    for number, uic, level in ((11, 211, 23000), (13, 213, 22900)):
        sql("INSERT INTO price_instrument VALUES ($1, $2, 'MiniFuture', $3, $4, 'EUR', 'turbo', 'us100', $5, 'long', $6, 'SG', $7, $8)",
            number, uic, f"T{uic}:xpar", f"NASDAQ100 MINI Long {level} SG", INDEX, level, first, last)
    sql("INSERT INTO capital_instrument (id, epic, label, first_seen_at, last_seen_at) VALUES (1, 'US100', 'us100', $1, $1)", first)
    # A price a minute, and the index under the first one's level from noon in Paris (11:00 UTC) on.
    each = "generate_series('2026-11-20 07:00+00'::timestamptz, $1::timestamptz - interval '10 seconds', '10 seconds') AS at"
    bid = "$2::float8 + floor(extract(epoch FROM at - '2026-11-20 07:00+00') / 60)::float8 / 1000"
    for number, price, until_hour in ((11, 5.0, 11), (13, 4.25, 20)):
        sql(f"""INSERT INTO price_bar_10s SELECT at, {number}, bid, bid, bid, bid, bid + 0.02, bid + 0.02, bid + 0.02, bid + 0.02, 1, 0
                FROM (SELECT at, {bid} AS bid FROM {each}) AS quoted""", datetime(2026, 11, 20, until_hour, tzinfo=timezone.utc), price)
    sql(f"""INSERT INTO capital_bar_10s SELECT at, 1, bid, bid, bid, bid, bid, bid, bid, bid, 1, 0
            FROM (SELECT at, CASE WHEN at < '2026-11-20 11:00+00' THEN $2::float8 ELSE 22990 END AS bid FROM {each}) AS quoted""", last, 23100.0)
    container.clock.shows(SATURDAY)
    yield container.configured("with-the-feed", lambda config: config["trade"]["config"]["capital_feed"].update(enabled=True))
    container.clock.shows(WEDNESDAY)


def looked_back(container, friday, saxo, *arguments: str) -> tuple[int, str, str]:
    return ended(container.runs("history", "--days", "2026-11-20", "--every", "1", *arguments, WATA_CONFIG_PATH=friday, **saxo.environment))


def minutes(price: float, hours: int) -> list[dict]:
    """Friday's, from 08:00 in Paris, as Saxo says them: one in ten is missing."""
    return [{"Time": f"2026-11-20T{7 + number // 60:02}:{number % 60:02}:00Z", **{f"{what}Bid": price + number / 1000 for what in ("Open", "High", "Low", "Close")},
             **{f"{what}Ask": price + number / 1000 + 0.02 for what in ("Open", "High", "Low", "Close")}} for number in range(60 * hours) if number % 10 != 9]


def test_the_past_that_saxo_still_gives_is_told(container, friday, saxo):
    saxo.charts = {211: minutes(5.0, 4), 213: minutes(4.25, 13)}
    saxo.answers(DETAILS, Answer(200, {"Data": [{"Uic": 213, "AssetType": "MiniFuture", "CurrencyCode": "EUR", "TradableOn": ["12/34EUR"]}]}))
    code, said, wrong = looked_back(container, friday, saxo)
    path = re.search("Every answer: (.*)\n", said)[1]
    assert code == 0 and re.fullmatch(r"var/lib/price_export/history-20261121T140\d\d\dZ\.jsonl\.gz", path), wrong
    about, _, parts = said.partition("\n\n")
    spent = re.fullmatch(r"The past prices that Saxo still gives of the turbos of us100: 20 questions in (\d+)s\. Times are those of Paris\.", about)
    assert int(spent[1]) >= 19, about  # a second from each to the next
    assert parts.partition("\n\n")[0] == """\
In short
    Past prices: a bid and an ask each minute, not late (MiniFuture).
    Turbos near the money: 1 of 1 have them, back to 2026-11-20.
    Turbos knocked out in November 2026: 1 of 1 have them, back to 2026-11-20.
    Beside what WATA recorded (2 turbos compared of 2): the bids are 0% apart at the median, and 0% for the worst.
    The spread there: 0.409% by Saxo's past prices, and 0.409% by WATA's.
    Missing there: 102 of the 1020 minutes in which WATA had a new quote. The two clocks agree for 2 of 2.
    A search of the turbos of us100 lists 3 long and 1 short, and 3 and 1 with those that cannot be traded: 1 of the 1 knocked out.
    A search that names no underlying lists every turbo: 4, of 1 underlying."""

    # Questions alone, the first of them about the last minutes of the turbo nearest to the index.
    past, details, search = CHART, DETAILS.rstrip("?"), SEARCH.rstrip("/?")
    assert asked(saxo) == [ACCOUNTS, *[past] * 6, details, *[past] * 2, *[search] * 8, PRICES, *[search] * 2]
    first = dict(urllib.parse.parse_qsl(saxo.of(CHART)[0].path.partition("?")[2]))
    assert re.fullmatch(r"2026-11-21T14:00:\d\dZ", first.pop("Time"))
    assert first == {"AccountKey": ACCOUNT, "AssetType": "MiniFuture", "Uic": "213", "Horizon": "1", "Count": "1200", "Mode": "UpTo",
                     "FieldGroups": "ChartInfo,Data,DisplayAndFormat", "ChartSampleFieldSet": "BidAsk"}

    # Every answer is kept, and nothing of the account.
    with gzip.open(os.path.join(container.place.folder, path), "rt", encoding="utf-8") as file:
        kept = file.read()
    assert [list(json.loads(line)) for line in kept.splitlines()] == [["at", "query", "answer"]] * 20
    assert not [secret for secret in (ACCOUNT, CLIENT, SECRET, "access-", "12/34EUR", "TradableOn") if secret in kept]


def test_it_ends_at_the_first_limit_and_tells_what_it_found(container, friday, saxo):
    saxo.charts = {213: minutes(4.25, 13)}
    saxo.answers(CHART, Answer(200, {"ChartInfo": {"Horizon": 1}, "Data": minutes(4.25, 13), "DataVersion": 1}), limited("ChartMinute", 30))
    code, said, wrong = looked_back(container, friday, saxo)
    assert code == 1 and wrong.splitlines()[-1] == "Saxo refused a question because of its limits (429). Nothing more was asked."
    assert ": 2 questions in " in said and "near the money: 1 of 1 have them" in said and asked(saxo) == [ACCOUNTS, CHART, CHART]


def test_it_waits_for_the_market_to_close(container, friday, saxo):
    container.clock.shows(WEDNESDAY)
    try:
        code, said, wrong = looked_back(container, friday, saxo)
    finally:
        container.clock.shows(SATURDAY)
    assert (code, said, saxo.asked) == (1, "", []) and wrong.splitlines()[-1].endswith("ask them once the market is closed, at night or on a weekend.")
