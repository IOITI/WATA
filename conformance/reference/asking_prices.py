"""What ``internal/recorder/prices`` must answer: the lines of its three commands, what each asks, and what it makes of the answers."""

import asyncio
import contextlib
import datetime
import functools
import gzip
import hashlib
import io
import json
import os
import re
import struct
import sys
import tempfile
import types

from conformance.reference import answers
from conformance.reference.finding import EXCHANGE, Wanted, a_failure
from conformance.reference.recording_prices import raising
from conformance.reference.saxo import ACCOUNT, Hurried, replaced
from conformance.words import on_one_line

PRICES = "internal/recorder/prices"
TURBO, WARRANT, FUTURE = "WarrantOpenEndKnockOut", "WarrantKnockOut", "MiniFuture"
LINES = {
    "export": (
        [], ["-h"], ["--help"], ["--he"], ["--from", "2026-10-12"], ["--from", "2026-10-12", "--to", "2026-10-16", "--indice", "us100", "--out", "x.csv.gz"],
        ["--from=2026-10-12", "--to=2026-10-11"], ["--fr", "2026-10-12", "--t", "2026-10-13"], ["--from", "12/10/2026"], ["--from"], ["--from", "--to"],
        ["--from", "2026-10-12", "--indice"], ["--from", "2026-10-12", "--indice", ""], ["--from", "2026-10-12", "more", "--other", "x"], ["--to", "2026-10-12"],
        ["--from", "2026-10-12", "--i=us100", "--o="], ["--from", "2026-10-12", "--from", "2026-10-14"], ["--from", "2026-13-01", "-h"], ["-h", "--from", "x"],
        ["--help=now"], ["--from", "2026-10-12", "--out", "-5"], ["--from", "2026-10-12", "--out", "-x"], ["--from", "2026-10-12", "--out", "- a file"],
    ),
    "probe": (
        [], ["-h"], ["--uic", "1909050"], ["--keywords", "US Tech 100"], ["--uic", "1", "--keywords", "x"], ["--keywords", "x", "--uic", "1"], ["--uic", "a"],
        ["--uic", "1", "--uic", " 2 "], ["--key", "x", "--asset", "StockIndex", "--label", "ger40"], ["--uic", "1.5"], ["--label", "us100"], ["--uic=-4"],
        ["--asset-types", "StockIndex", "-x"], ["--uic", "1", "x y"], ["--keywords", ""],
    ),
    "tradable": (
        [], ["-h"], ["--uic", "1", "--uic", "2", "--minutes", "0"], ["--minutes", "31"], ["--minutes", "-1"], ["--minutes", "-0.5"], ["--minutes", "30"],
        ["--minutes", "nan"], ["--minutes", "inf"], ["--minutes", "1e1"], ["--minutes", "ten"], ["--refresh-ms", "-1"], ["--refresh-ms", "250.0"],
        ["--refresh", "0", "--amount", "1500", "--o", "runs/a.jsonl.gz"], ["--amount", "-2.5"], ["--amount", "a lot"], ["--uic", "1", "2"], ["--u=7", "--m=.5"],
        ["--minutes", "31", "--refresh-ms", "-1"], ["--minutes", "1e999"], ["--uic"],
    ),
}


@contextlib.contextmanager
def on_a_terminal(program: str, columns: str = "80"):
    """A terminal that wide, for a program of this name: what the image's Python takes ``python -m`` for."""
    before = os.environ.get("COLUMNS")
    os.environ["COLUMNS"] = columns
    out, err = io.StringIO(), io.StringIO()
    try:
        with replaced((sys, "argv", [program])), contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            yield out, err
    finally:
        os.environ.pop("COLUMNS")
        if before is not None:
            os.environ["COLUMNS"] = before


def a_line(draw):
    """A command and its line, each option of which may be well or badly given."""
    name = draw.choice(sorted(LINES))
    options = {
        "export": {"--from": ("2026-10-12", "2026-10-12", "2026-02-29", "20261012", "x"), "--to": ("2026-10-12", "2026-10-13", "2026-10-01"), "--indice": ("us100", "us 100"),
                   "--out": ("a/b.csv.gz", "b")},
        "probe": {"--uic": ("1909050", "+7", "x"), "--keywords": ("US Tech 100", "a"), "--asset-types": ("StockIndex",), "--label": ("us100", "ger40")},
        "tradable": {"--uic": ("61025835", "7", "0x1"), "--minutes": ("0", "2.5", "30.0", "30.1"), "--refresh-ms": ("0", "1000", "-3"), "--amount": ("10", "2.5", "1,5"),
                     "--out": ("a.jsonl.gz",)},
    }[name]
    line = []
    for option in draw.sample(sorted(options), draw.randint(1, len(options))) + draw.sample(sorted(options), draw.choice((0, 0, 1))):
        said, value = option[:draw.choice((99, 99, 99, 4, 3))], draw.choice(options[option])
        line += draw.choice(([said, value], [said, value], [said, value], [f"{said}={value}"], [said], [value]))
    return name, line


@answers(PRICES, "lines", count=130)
def lines(draw, count):
    """The line of each command: what is read of it, or what is said of a wrong one."""
    from src.price_recorder import export, probe, tradable_probe

    commands = {"export": export, "probe": probe, "tradable": tradable_probe}
    known = [(name, line) for name, some in LINES.items() for line in some]
    for index in range(max(count, len(known))):
        name, line = known[index] if index < len(known) else a_line(draw)
        code, read = -1, ""
        with on_a_terminal("python -m src.price_recorder.probe") as (out, err):
            try:
                read = json.dumps({one: value.isoformat() if isinstance(value, datetime.date) else value
                                   for one, value in vars(commands[name].parse_arguments(list(line))).items()})
            except SystemExit as ended:
                code = ended.code
        yield {"command": name, "line": list(line), "code": code, "out": on_one_line(out.getvalue()), "err": on_one_line(err.getvalue()), "read": read}


@answers(PRICES, "bounds", count=60)
def bounds(draw, count):
    """The first and the last moment of some days."""
    from src.price_recorder.export import day_bounds

    for _ in range(count):
        zone = draw.choice(("Europe/Paris", "Europe/Paris", "America/New_York", "UTC", "Asia/Tokyo"))
        first = draw.choice((datetime.date(2026, 10, 25), datetime.date(2026, 3, 29), datetime.date(2026, 11, 1), datetime.date(2026, 3, 8),
                             datetime.date(2026, 1, 1) + datetime.timedelta(days=draw.randint(0, 700))))
        last = first + datetime.timedelta(days=draw.choice((0, 0, 1, 4, 31)))
        start, end = day_bounds(first, last, zone)
        yield {"zone": zone, "first": first.isoformat(), "last": last.isoformat(), "from": int(start.timestamp()), "until": int(end.timestamp())}


@answers(PRICES, "rows", count=80)
def rows(draw, count):
    """The bars of an instrument, as a line of the file."""
    from src.price_recorder import export

    for _ in range(count):
        price = draw.choice((8.4, 24150.0, 0.07, 1e-05, 123456789.125, 12))
        row = {
            "ts": 1_791_800_000 + 10 * draw.randint(0, 5_000_000), "uic": draw.choice((101, 40001234)), "asset_type": draw.choice((TURBO, "CfdOnIndex")),
            "symbol": draw.choice(("SG-NDX-L1", None, "")), "description": draw.choice(("NASDAQ 100 Turbo Long 24150 SG", 'Turbo "Long", 24150,5', None, "deux\nlignes", " é ", "a\rb")),
            "role": draw.choice(("turbo", "underlying")), "indice": draw.choice(("us100", "us 100, or so")), "direction": draw.choice(("long", "short", "")),
            "barrier": draw.choice((24150.0, 24150.25, None, 1e16)), "issuer": draw.choice(("SG", None, "Société, Générale")),
            **{f"{side}_{part}": None for side in ("bid", "ask") for part in ("open", "high", "low", "close")},
            "updates": draw.choice((0, 3, 25)), "delayed_minutes": draw.choice((0, 0, 15)),
        }
        for side in draw.choice((("bid", "ask"), ("bid", "ask"), ("ask",), ("bid",), ())):
            for part in ("open", "high", "low", "close"):
                row[f"{side}_{part}"] = float(round(price * draw.uniform(0.98, 1.02), draw.choice((2, 3, 6))))

        class History:
            async def bars_page(self, *_, **__):
                return [{**row, "ts": datetime.datetime.fromtimestamp(row["ts"], datetime.timezone.utc), "instrument_id": 1}]

        with tempfile.TemporaryDirectory() as folder:
            path = os.path.join(folder, "a", "b.csv.gz")
            asyncio.run(export.export_bars(History(), None, None, path))
            with gzip.open(path, "rt", newline="", encoding="utf-8") as file:
                yield {"row": row, "file": file.read()}


def an_answer(draw, body, failing=0.0, takes=(0, 0, 31, 144)):
    """An answer of Saxo's, or how there is none."""
    kind, text = a_failure(draw) if draw.random() < failing else ("", "")
    return {"body": "" if kind else json.dumps(body), "kind": kind, "text": text, "takes": draw.choice(takes)}


class Answering:
    """Saxo, by a script: what it is asked, when, and its answers in their turn."""

    NAMES = {"GetSessionCapabilities": "session", "InstrumentsDetails": "details", "Instruments": "search", "InfoPrices": "quotes",
             "CreateInfoPriceSubscription": "info", "CreatePriceSubscription": "tradable"}

    def __init__(self, script, now):
        self.script, self.now = script, now
        self.asked, self.turns = [], {}

    def note(self, what):
        self.asked.append([self.now(), re.sub("probe-[0-9a-f]{12}", "probe-1", what)])

    async def answer(self, name, about):
        self.note(f"{name} {json.dumps(about)}")
        turn = self.turns[name] = self.turns.get(name, 0) + 1
        told = self.script[name][min(turn, len(self.script[name])) - 1]
        await asyncio.sleep(told["takes"] / 1000)
        if told["kind"]:
            raise raising(told["kind"], told["text"])
        return json.loads(told["body"])

    async def request(self, endpoint):
        name = self.NAMES.get(type(endpoint).__name__)
        if name is None:
            return await self.answer("leaves", str(endpoint))
        return await self.answer(name, getattr(endpoint, "data", None) or getattr(endpoint, "params", None) or {})


def a_listing(draw, id_name):
    """An instrument as Saxo lists it, most of the time whole."""
    row = {id_name: draw.choice((1909050, 4913, 40001234)), "AssetType": draw.choice(("StockIndex", "CfdOnIndex", "CfdOnIndex", TURBO, WARRANT)),
           "Symbol": draw.choice(("NDX.I", "USNAS100.I", None, "")), "Description": draw.choice(("NASDAQ 100", "US Tech 100 NAS", None))}
    for part in (id_name, "AssetType"):
        if draw.random() < 0.06:
            row[part] = draw.choice((None, "")) if part == "AssetType" else None
    if draw.random() < 0.1:
        del row[draw.choice(sorted(row))]
    return row


def a_priced(draw):
    """What Saxo quotes of an instrument that may be recorded: rather a price that can be."""
    quote = {"Bid": draw.choice((24150.1, 24150, 8.4)), "Ask": draw.choice((24151.3, 8.45)), "Mid": draw.choice((24150.7, None)), "PriceTypeBid": "Tradable",
             "PriceTypeAsk": draw.choice(("Tradable", "Indicative")), "MarketState": draw.choice(("Open", "Open", "Closed", "Unknown")),
             "DelayedByMinutes": draw.choice((0, 0, 15, 0.5, None))}
    for part in draw.sample(sorted(quote), draw.choice((0, 0, 1, 2))):
        del quote[part]
    if draw.random() < 0.25:
        quote.update(draw.choice(({"PriceTypeBid": "NoAccess", "PriceTypeAsk": "NoAccess"}, {"PriceTypeAsk": "NoMarket"}, {"Bid": None}, {"MarketState": "Closed"})))
    row = {"Uic": 1, "Quote": quote}
    if draw.random() < 0.6:
        row["PriceInfoDetails"] = draw.choice(({"Volume": 15300.0}, {"Volume": 0}, {"Volume": 1234567.0, "LastTraded": 8.42}, {"LastTraded": 8.42}, {}, None, {"Volume": None}))
    return draw.choice((row, row, row, row, row, row, {"Uic": 1}, {"Uic": 1, "Quote": None}))


@answers(PRICES, "instruments", count=70)
def instruments(draw, count):
    """Whether Saxo gives a price for what is sought: what is asked for it, and what is said of the answers."""
    from src.price_recorder import probe

    for _ in range(count):
        uic = draw.choice((None, 1909050, 40001234))
        found = [a_listing(draw, "Uic" if uic else "Identifier") for _ in range(draw.choice((0, 1, 1, 2, 3)))]
        body = {"Data": found} if found or draw.random() < 0.5 else draw.choice((None, {}, {"Data": None}))
        failing = draw.choice((0, 0, 0.3, 0.8))
        script = {name: [an_answer(draw, body, 0.05, (0,))] for name in ("details", "search")} | {"quotes": [
            an_answer(draw, draw.choice(({"Data": [a_priced(draw)]},) * 9 + ({"Data": []}, None, {"Data": None})), failing, (0,)) for _ in range(6)]}
        sought = {"uic": uic, "keywords": None if uic else draw.choice(("US Tech 100", "nasdaq")), "asset_types": draw.choice(("StockIndex,CfdOnIndex", "CfdOnIndex"))}
        label, saxo = draw.choice(("us100", "ger40")), Answering(script, lambda: 0)
        try:
            said = probe.report(asyncio.run(probe.probe(saxo, ACCOUNT, **sought)), label)
            fails = ""
        except Exception as error:
            said, fails = "", str(error)
        yield {**sought, "keywords": sought["keywords"] or "", "label": label, "script": script, "asked": [what for _, what in saxo.asked], "said": said, "fails": fails}


def a_walk(draw, steps):
    prices = [round(draw.uniform(4, 12), 2)]
    for _ in range(steps):
        prices.append(max(round(prices[-1] + draw.choice((0.01, 0.02, 0.03, -0.01, -0.02, 0, 0, 0)), 2), 0.01))
    return prices


def some_quotes(draw, uic, seconds):
    """A turbo's two prices over a run: the InfoPrice what the tradable one was a while before, now and then."""
    quotes, prices = [], a_walk(draw, seconds)
    late, holes = draw.choice((0, 0, 3, 11, -7)), draw.choice((0, 0, 0.1, 0.5))
    ways = {"info": (draw.choice((5, 10, 30)), late), "tradable": (draw.choice((1, 2, 5)), 0)}
    for feed in draw.choice((("info", "tradable"),) * 6 + (("info",), ("tradable",), ())):
        every, behind = ways[feed]
        for second in range(draw.choice((0, 0, 40)), seconds, every):
            ask = prices[min(max(second - behind, 0), seconds)]
            ask = None if draw.random() < holes else draw.choice((ask, ask, ask, ask, ask, ask, 0.0))
            kind = draw.choice(("Tradable", "Tradable", "Tradable", "Indicative", None))
            quotes.append((round(second + draw.choice((0.0, 0.007, 0.507, 0.993)), 3), feed, uic, None if ask is None and draw.random() < 0.7 else 4.0 if ask is None else round(ask - 0.01, 2),
                           ask, kind, kind, draw.choice(("Open", "Open", "Open", "Closed", None)), draw.choice((0, 0, 0, None, 15))))
    return sorted(quotes, key=lambda one: one[0])


@answers(PRICES, "figures", count=16)
def figures(draw, count):
    """The two prices of turbos side by side: how often each changes, how far apart they stand, which moves first."""
    from src.price_recorder import tradable_probe as module

    # The InfoPrice moves as long before the tradable price as after it: which of the two is said?
    either = [(float(at), feed, 7, 5.0, 5.2 if moves else 5.0, "Tradable", "Tradable", "Open", 0) for feed, moments in (("info", (35, 55)), ("tradable", (45,)))
              for moment in (0, *moments) for at, moves in (((0, False),) if not moment else ((moment, True), (moment + 1, False)))]
    for number in range(count):
        seconds = draw.choice((0.0, 20.5, 45.0, 60.0, 121.25, 200.0) if number % 4 else (320.0,)) if number else 90.0
        uics = draw.choice(((7,), (7, 9))) if number else (7,)
        quotes = [one for uic in uics for one in some_quotes(draw, uic, int(seconds) or 1)] if number else either
        found = module.summary([module.Observation(*one, None) for one in quotes], list(uics), seconds)
        said = module.report({"turbos": [{"uic": uic, "asset_type": TURBO, "details": {}} for uic in uics], "figures": found})
        yield {"seconds": seconds, "uics": uics, "quotes": json.dumps(quotes), "figures": [json.dumps(found[uic]) for uic in uics],
               "said": [part.split("\n")[6:] for part in said.split("\n\n")[1:]]}


def some_details(draw, uic, kind):
    """What Saxo says of how a turbo is traded, by one of the ways it may be told."""
    durations = ("DayOrder", "GoodTillCancel", "ImmediateOrCancel", "FillOrKill", "AtTheOpening")
    types_of = draw.sample(("Market", "Limit", "Stop", "StopIfTraded", "Switch"), draw.randint(0, 5))
    details = {
        "AssetType": kind, "Description": draw.choice(("NASDAQ 100 TurboXL Long 29028.9327 Saxo", "", None)), "Exchange": draw.choice(({"ExchangeId": EXCHANGE, "Name": "CATS"}, EXCHANGE, None, {})),
        "ExchangeId": draw.choice((None, "", EXCHANGE)), "IssuerName": draw.choice(("Saxo", "", None)), "IsTradable": draw.choice((True, True, False, None)),
        "MinimumTradeSize": 1.0, "SupportedOrderTypes": list(types_of), "TickSizeScheme": {"DefaultTickSize": 0.01, "Elements": []}, "Uic": uic, "NotAboutOrders": "left out",
        "SupportedOrderTypeSettings": [{"OrderType": name, "DurationTypes": draw.sample(durations, draw.randint(0, 3))} for name in types_of if draw.random() < 0.7],
    }
    if details["SupportedOrderTypeSettings"] and draw.random() < 0.3:
        details["SupportedOrderTypeSettings"][draw.choice((0, 9)):0] = [draw.choice(({"OrderType": types_of[0], "DurationTypes": ["DayOrder"]}, {"DurationTypes": ["DayOrder"]}, None, {"OrderType": "Algo"}))]
    for part in draw.sample(sorted(set(details) - {"Uic", "AssetType"}), draw.choice((0, 0, 1, 3, 7))):
        del details[part]
    return details


@answers(PRICES, "orders", count=80)
def orders(draw, count):
    """What the report says of a turbo, from Saxo's details of it."""
    from src.price_recorder import tradable_probe as module

    for _ in range(count):
        details = some_details(draw, 61025835, TURBO)
        turbo = {"uic": 61025835, "asset_type": TURBO}
        if draw.random() < 0.5:
            turbo |= {"indice": "us100", "direction": draw.choice(("long", "short")), "description": draw.choice((None, "", "as it was found"))}
        turbo["details"] = {name: details[name] for name in module.ORDER_FIELDS if name in details}
        yield {"details": json.dumps(details), "turbo": json.dumps(turbo), "said": module.report({"turbos": [turbo]}).split("\n")[2:]}


@answers(PRICES, "hours", count=60)
def hours(draw, count):
    """Whether Saxo quotes the turbos at a moment."""
    from src.price_recorder.tradable_probe import outside_turbo_hours

    for _ in range(count):
        day = datetime.datetime(2026, 1, 1, tzinfo=datetime.timezone.utc) + datetime.timedelta(days=draw.randint(0, 800))
        at = day + datetime.timedelta(hours=draw.choice((5, 6, 7, 12, 19, 20, 21, 23)), minutes=draw.choice((0, 0, 59)), seconds=draw.choice((0, 59)))
        yield {"at": int(at.timestamp()), "outside": outside_turbo_hours(at)}


@answers(PRICES, "allowed", count=90)
def allowed(draw, count):
    """What may be asked of Saxo, and how the rest is refused."""
    from src.price_recorder.tradable_probe import NotAllowed, check_allowed

    paths = ("root/v1/sessions/capabilities", "port/v1/accounts/me", "ref/v1/instruments", "ref/v1/instruments/details", "trade/v1/infoprices/list", "trade/v1/infoprices/subscriptions",
             "trade/v1/infoprices/subscriptions/probe-0a1b2c3d4e5f/info-1", "trade/v1/prices/subscriptions", "trade/v1/prices/subscriptions/probe-0a1b2c3d4e5f/px-61025835",
             "trade/v1/prices/subscriptions/probe-0a1b2c3d4e5f", "trade/v2/orders", "trade/v2/orders/precheck", "trade/v2/orders/5001", "port/v1/positions/me", "port/v1/closedpositions",
             "ref/v1/instruments/details/61025835/WarrantOpenEndKnockOut", "trade/v1/infoprices/subscriptions/a b/c", "trade/v1/infoprices/subscriptions/../../v2/orders")
    whole = [(method, f"openapi/{path}{end}") for path in paths for method in ("GET", "POST", "PUT", "PATCH", "DELETE") for end in ("", "/")]
    for method, path in draw.sample(whole, min(count, len(whole))) + [("post", "openapi/trade/v1/prices/subscriptions"), ("POST", "x/openapi/trade/v1/prices/subscriptions")]:
        try:
            check_allowed(method, path)
            refused = ""
        except NotAllowed as error:
            refused = str(error)
        yield {"method": method.upper(), "path": path, "refused": refused}


# ── Whole runs ────────────────────────────────────────────────────


def a_frame(*messages) -> str:
    """Saxo's messages in one frame."""
    frame = b""
    for number, (reference, payload) in enumerate(messages, start=1):
        name, body = reference.encode(), json.dumps(payload).encode()
        frame += struct.pack("<Q", number) + b"\0\0" + bytes([len(name)]) + name + b"\0" + struct.pack("<i", len(body)) + body
    return frame.hex()


def a_change(draw, price):
    """A change of a quote: a price or both, or something else of it."""
    change = draw.choice(({"Bid": round(price - 0.01, 2), "Ask": price}, {"Bid": round(price - 0.01, 2), "Ask": price}, {"Ask": price}, {"Bid": price}, {"Ask": None},
                          {"MarketState": draw.choice(("Closed", "Open"))}, {"DelayedByMinutes": draw.choice((0, 15, 0.5, True))}, {}))
    return {"Quote": change} | draw.choice(({}, {}, {"LastUpdated": "2026-11-18T14:31:07.123000Z"}, {"Quote": None}))


PLOTS = ("named", "found", "alone", "renewed", "named", "closed", "ended", "refused", "found", "stopped", "slow", "renewed", "gone", "nothing", "failed", "unreachable", "several", "odd")


def a_run(draw, plot):
    """What is asked for, and how Saxo and its stream answer meanwhile."""
    minutes = {"alone": 0.0, "renewed": draw.choice((2.2, 3.17)), "several": 1.2}.get(plot, draw.choice((0.2, 0.52, 1.1)))
    seconds = minutes * 60
    listed = [(uic, draw.choice((TURBO, TURBO, TURBO, FUTURE))) for uic in draw.sample(range(300, 999), draw.choice((1, 1, 2, 3)))]
    asked = {"uics": [uic for uic, _ in listed], "minutes": minutes, "refresh": draw.choice((100, 100, 1000, 0)), "amount": draw.choice((None, None, 1500.0, 2.5))}
    settings = {
        "saxo_auth.env": draw.choice(("live", "live", "simulation", None)), "trade.config.turbo_preference.exchange_id": EXCHANGE,
        "trade.config.general.streaming": draw.choice(({"refresh_rate_ms": 1000}, {"refresh_rate_ms": 250}, {})), "indices": {"us100": "1909050"},
    }
    details = [some_details(draw, uic, kind) for uic, kind in listed]
    if draw.random() < 0.3:
        details.insert(0, some_details(draw, listed[0][0], draw.choice(("CfdOnIndex", FUTURE))))  # the same number for something else
    if plot == "nothing":
        details = draw.choice(([], [some_details(draw, 5, TURBO)]))
    if plot == "several":
        asked["uics"].append(asked["uics"][0])
    searches = {}
    if plot in ("found", "failed"):
        asked["uics"] = []
        settings["indices"] = draw.choice(({"us100": "1909050"}, {"us100": 1909050, "ger40": "4910"}))
        at = 0
        for index in settings["indices"]:
            for way in ("long", "short"):
                kind, text = draw.choice((a_failure(draw), ("NoTurbosAvailableException", "No instruments found. (Search Context: {'Keywords': 'long'})"), ("NoMarketAvailableException", "No market.")))
                rows = []
                for _ in range(draw.choice((1, 3, 4))):
                    uic, of = listed[at % len(listed)] if draw.random() < 0.6 else (1000 + at, TURBO)
                    at += 1
                    rows.append({"Uic": draw.choice((uic,) * 9 + (None,)), "AssetType": of, "DisplayAndFormat": draw.choice(({"Description": f"Turbo {uic}"}, {}, None)),
                                 "Quote": draw.choice(({"Bid": round(draw.uniform(3, 17), 2)},) * 6 + ({"Bid": 5}, {"Bid": 15}, {"Bid": 4.0}, {"Bid": None}, {}, None))})
                fails = draw.random() < 0.3 or plot == "failed"
                searches[f"{index} {way}"] = {"kind": kind if fails else "", "text": text if fails else "", "body": "" if fails else json.dumps(rows), "takes": draw.choice((0, 220))}
        if plot == "found":
            kind, text = a_failure(draw)
            searches["us100 long"] |= {"kind": kind, "text": text}
        if plot == "failed":
            searches[draw.choice(sorted(searches))] |= {"kind": "KeyError", "text": "'AssetType'"}
    failing = {"refused": 0.8, "found": 0.2}.get(plot, 0)
    first = {uic: {"Bid": 4.6, "Ask": 4.61, "PriceTypeBid": "Indicative", "PriceTypeAsk": "Indicative", "MarketState": "Open"} for uic, _ in listed}
    script = {
        "session": [an_answer(draw, draw.choice(({"TradeLevel": "OrdersOnly", "DataLevel": "Premium"}, {"TradeLevel": "FullTradingAndChat"}, {}, None)))],
        "details": [an_answer(draw, {"Data": details} if details or draw.random() < 0.5 else draw.choice((None, {})), 0.8 if plot == "refused" else 0.1) for _ in range(2)],
        "info": [an_answer(draw, draw.choice((
            {"Snapshot": {"Data": [{"Uic": uic, "Quote": quote} for uic, quote in first.items()]}},) * 6 + ({"Snapshot": {}}, {}, None, {"Snapshot": {"Data": [{"Quote": {}}]}})), failing) for _ in range(2)],
        "tradable": [an_answer(draw, draw.choice(({"Snapshot": {"Quote": {**first[listed[0][0]], "PriceTypeAsk": "Tradable"}}},) * 6 + ({}, None, {"Snapshot": None})), failing) for _ in range(6)],
        "leaves": [an_answer(draw, None, {"refused": 0.4, "stopped": 0.4, "several": 1, "ended": 1}.get(plot, 0)) for _ in range(5)],
    }
    trips = [{"takes": draw.choice((21, 33, 48, 150)), "status": draw.choice((200, 200, 200, 429)), "version": draw.choice(("HTTP/2", "HTTP/2", "HTTP/1.1")), "kind": "", "text": ""} for _ in range(10)]
    if plot in ("refused", "gone") or draw.random() < 0.1:
        trips[draw.choice((0, 4))] |= {"kind": draw.choice(("ConnectError", "ReadTimeout")), "text": draw.choice(("All connection attempts failed", ""))}
    tokens = [[0, "token-1", "", ""]]
    if plot == "renewed":
        tokens += [[draw.choice((30_000, 70_000)), "token-2", "", ""]]
        if draw.random() < 0.5:
            tokens += [[draw.choice((100_000, 125_000)), draw.choice(("token-1", "token-3")), *draw.choice((("", ""), ("TokenAuthenticationException", "No valid refresh token.")))]]
    authorise = [draw.choice(({"status": 202, "kind": "", "text": ""}, {"status": 202, "kind": "", "text": ""}, {"status": 401, "kind": "", "text": ""}, {"status": 0, "kind": "ReadTimeout", "text": ""},
                              {"status": 0, "kind": "ConnectError", "text": "[Errno 61] Connection refused"})) for _ in range(4)]

    known = list(dict.fromkeys(uic for uic in ([one for one, _ in listed] + [1000, 1001, 1002])))
    frames, price = [], 4.6
    for _ in range(draw.choice((3, 9, 14)) if seconds else 0):
        at = draw.randrange(0, int(seconds) + 5) * 1000 + draw.choice((7, 107, 317, 707, 947))
        messages = []
        for _ in range(draw.choice((1, 1, 1, 2, 3))):
            price, uic = max(round(price + draw.choice((-0.02, 0.01, 0.03)), 2), 0.5), draw.choice(known)
            change = {"Uic": uic, **a_change(draw, price)}
            messages.append(draw.choice(((f"px-{uic}", a_change(draw, price)),) * 4 + (("info-1", [change]),) * 3 + (
                ("info-1", {"Data": [change, {"Quote": {}}, 5]}), ("info-2", change), ("_heartbeat", [{"OriginatingReferenceId": "info-1", "Reason": "NoNewData"}]),
                ("_other", {}), ("another", {"Quote": {"Ask": 1}}), (f"px-{uic}", [1]), ("info-1", 7))))
        frames.append([at, draw.random() < 0.05, a_frame(*messages)])
    frames.sort()
    ending = None
    if plot == "closed":
        ending = [draw.randrange(1, int(seconds)) * 1000 + 207, *draw.choice(((1000, "bye"), (1001, ""), (4001, "another login")))]
    elif plot == "gone":
        ending = [draw.randrange(1, int(seconds)) * 1000 + 207, 1006, ""]
    elif plot == "ended":
        frames.append([draw.randrange(1, int(seconds)) * 1000 + 311, False, a_frame((draw.choice(("_resetsubscriptions", "_disconnect")), {}), (f"px-{listed[0][0]}", a_change(draw, 5.0)))])
        frames.sort()
    elif plot == "odd":
        frames.append([5311, False, a_frame(("px-1", {}))[:-4]])  # a message cut short
        frames.sort()
    return {"asked": asked, "settings": settings, "searches": searches, "script": script, "trips": trips, "tokens": tokens, "authorise": authorise, "frames": frames, "ending": ending or [],
            "stops": draw.choice((3109, 5303, 9071)) if plot == "stopped" else 0, "unreachable": plot == "unreachable"}


class Stream:
    """The stream's connection, by a script."""

    def __init__(self, run, saxo):
        self.run, self.saxo, self.next = run, saxo, 0

    async def __aenter__(self):
        self.saxo.note("connects")
        if self.run["unreachable"]:
            raise OSError("no way to the stream")
        self.began = self.saxo.now()
        return self

    async def __aexit__(self, *_):
        self.saxo.note("closes")

    async def until(self, at):
        await asyncio.sleep(max(0, self.began + at - self.saxo.now()) / 1000)

    async def recv(self):
        from websockets.exceptions import ConnectionClosedError
        from websockets.frames import Close

        frames, ending = self.run["frames"], self.run["ending"]
        if self.next < len(frames) and not (ending and ending[0] < frames[self.next][0]):
            at, text, data = frames[self.next]
            await self.until(at)
            self.next += 1
            return data if text else bytes.fromhex(data)
        await self.until(ending[0] if ending else 3_600_000)
        raise ConnectionClosedError(None if ending[1] == 1006 else Close(ending[1], ending[2]), None)


@answers(PRICES, "runs", count=len(PLOTS))
def runs(draw, count):
    """The turbos asked about from the first question to the report: what Saxo is asked, when, and what is said and kept."""
    import httpx
    import websockets

    from src.price_recorder import tradable_probe as module
    from src.trade import async_services
    from src.watchlist_manager import manager

    for number in range(count):
        plot = PLOTS[number % len(PLOTS)]
        run = a_run(draw, plot)
        asked, settings = run["asked"], run["settings"]
        with contextlib.closing(Hurried()) as loop:
            now = lambda: round((loop.time() - Hurried.BEGUN) * 1000)  # noqa: E731
            saxo = Answering(run["script"], now)

            class Search:
                turbo_price_range = {"min": 4, "max": 15}

                def __init__(self, *_):
                    pass

                async def build_watchlist_candidates(self, exchange_id, underlying_uics, keywords):
                    index = next(name for name, underlying in settings["indices"].items() if underlying == underlying_uics)
                    told = run["searches"][f"{index} {keywords}"]
                    saxo.note(f"searches {exchange_id} {index} {keywords}")
                    await asyncio.sleep(told["takes"] / 1000)
                    if told["kind"]:
                        raise raising(told["kind"], told["text"])
                    return {"candidate_snapshots": json.loads(told["body"])}

            def token():
                _, held, kind, text = [one for one in run["tokens"] if one[0] <= now()][-1]
                if kind:
                    raise raising(kind, text)
                return held

            turns = {"trips": 0, "authorise": 0}

            def unanswered(kind, text):
                return getattr(httpx, kind)(text)

            async def small(request):
                told = run["trips"][turns["trips"]]
                turns["trips"] += 1
                saxo.note("trip")
                await asyncio.sleep(told["takes"] / 1000)
                if told["kind"]:
                    raise unanswered(told["kind"], told["text"])
                return httpx.Response(told["status"], extensions={"http_version": told["version"].encode()})

            async def authorised(request):
                told = run["authorise"][min(turns["authorise"], len(run["authorise"]) - 1)]
                turns["authorise"] += 1
                saxo.note(f"authorises {request.headers['Authorization'].removeprefix('Bearer ')}")
                if told["kind"]:
                    raise unanswered(told["kind"], told["text"])
                return httpx.Response(told["status"])

            class Client(httpx.AsyncClient):
                def __init__(self, **given):
                    super().__init__(**{"transport": httpx.MockTransport(authorised), **given})

            async def at_once(function, *given):
                return function(*given)

            async def lived():
                asking = asyncio.create_task(module.probe(
                    module.GuardedClient(saxo), Wanted(settings), ACCOUNT, token_getter=token, uics=asked["uics"] or None, seconds=asked["minutes"] * 60,
                    tradable_refresh_ms=asked["refresh"], amount=asked["amount"], round_trip_transport=httpx.MockTransport(small)))
                if run["stops"]:
                    loop.call_later(run["stops"] / 1000, asking.cancel)
                return await asking

            clock = types.SimpleNamespace(perf_counter=loop.time, monotonic=loop.time)
            said, kept, fails = "", [], ""
            with replaced(
                (async_services, "AsyncInstrumentService", Search), (manager, "load_allowed_indices", lambda _: settings["indices"]), (websockets, "connect", lambda *_, **__: Stream(run, saxo)),
                (asyncio, "to_thread", at_once), (module, "time", clock), (module, "SideBySide", functools.partial(module.SideBySide, clock=loop.time)),
                (module, "httpx", types.SimpleNamespace(AsyncClient=Client)),
            ):
                try:
                    found, observations = loop.run_until_complete(lived())
                except asyncio.CancelledError:
                    fails = "stopped"
                except Exception as error:
                    fails = str(error)
                else:
                    found["started_at"] = "2026-11-18T14:30:00+00:00"
                    with tempfile.TemporaryDirectory() as folder:
                        path = os.path.join(folder, "run.jsonl.gz")
                        module.write_series(path, found, observations)
                        with gzip.open(path, "rt", encoding="utf-8") as file:
                            kept = file.read().splitlines()
                    if observations:
                        found["written_to"] = "run.jsonl.gz"
                    said = module.report(found)
        hide = lambda text: re.sub("probe-[0-9a-f]{12}", "probe-1", text)  # noqa: E731
        settings = {**settings, "environment": settings["saxo_auth.env"] or "live", "refresh": settings["trade.config.general.streaming"].get("refresh_rate_ms", 1000)}
        yield {
            "plot": plot, "asked": asked, **{name: settings[name] for name in ("environment", "refresh")}, "indices": json.dumps(settings["indices"]),
            **{name: run[name] for name in ("searches", "script", "trips", "tokens", "authorise", "frames", "ending", "stops", "unreachable")},
            "diary": saxo.asked, "said": hide(said), "fails": fails, "found": hide(kept[0]) if kept else "", "quotes": len(kept[1:]),
            "each": hashlib.sha256("\n".join(kept[1:]).encode()).hexdigest()[:16] if kept[1:] else "",
        }
