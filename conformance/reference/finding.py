"""What ``internal/finder`` must answer: the turbos of an index looked for at Saxo, and the one that is bought."""

import asyncio
import contextlib
import json
from fractions import Fraction

from conformance.reference import answers, heard
from conformance.reference.saxo import ACCOUNT, Hurried, lines_of, replaced

FINDER = "internal/finder"
SAYS = "src.trade.async_services"
EXCHANGE = "CATS_SAXO"
TYPES = ("WarrantOpenEndKnockOut", "WarrantOpenEndKnockOut", "WarrantOpenEndKnockOut", "WarrantKnockOut", "MiniFuture")


class Wanted:
    """A configuration of which these paths alone are known."""

    def __init__(self, settings):
        self.settings = settings

    def get_config_value(self, path, default=None):
        value = self.settings.get(path)
        return default if value is None else value


def some_settings(draw):
    """What the operator wants of a turbo, and how hard Saxo is asked."""
    settings = {
        "trade.config.turbo_preference.price_range": draw.choice(({"min": 4, "max": 15}, {"min": 4, "max": 15}, {"min": 4.0, "max": 15.5}, {"min": 0.5, "max": 3})),
        "trade.config.turbo_preference.max_spread_percent": draw.choice((None, None, 0, 1.5, 1, 0.25)),
        "trade.config.general.api_limits": {"top_instruments": draw.choice((200, 200, 60, 25, 60.0, 45.5))},
        "trade.config.general.retry_config": {"max_retries": draw.choice((3, 3, 3, 10, 2, 1, 0))},
    }
    if draw.random() < 0.5:
        settings["trade.config.turbo_cache"] = draw.choice(({"enabled": True, "ttl_seconds": 30}, {"enabled": True, "ttl_seconds": 2.5}, {"enabled": True},
                                                            {"enabled": False, "ttl_seconds": 30}))
    return settings


def a_listed(draw, number, odd):
    """A turbo as a search lists it."""
    level = draw.choice((24000, 24000, 24000.5, 24000 + 25 * draw.randint(-60, 60), round(draw.uniform(23000, 25000), 4)))
    row = {"AssetType": draw.choice(TYPES), "Description": f"NASDAQ 100 TurboXL Long {level} Saxo", "Identifier": number, "Symbol": f"T{number}:xpar"}
    if draw.random() < 0.08:
        row["Description"] = draw.choice(("NASDAQ 100 Tracker", "", "NASDAQ 100 Turbo Short 24000,5 Saxo", "NASDAQ 100 Turbo Long 24000.5 Saxo Bank"))
    if odd and draw.random() < 0.15:
        lost = draw.choice(("Description", "Identifier", "AssetType"))
        if draw.random() < 0.4 and lost != "AssetType":
            row[lost] = None
        else:
            del row[lost]
    return row


def a_quote(draw, mood):
    """What Saxo quotes of a turbo, by the market's mood: most of the time, something that can be bought."""
    bid = round(draw.uniform(*{"dear": (16, 40), "cheap": (0.05, 0.4)}.get(mood, (3, 9))), 2)
    bid = draw.choice((bid, bid, bid, 5.07, 5.07, 5)) if mood not in ("dear", "cheap") else bid
    quote = {"Ask": draw.choice((round(bid * draw.choice((1.001, 1.004, 1.02, 1.1)), 2),) * 6 + (None, 0)), "AskTime": "14:31:07Z", "Bid": bid,
             "MarketState": "Open", "PriceTypeAsk": "Tradable", "PriceTypeBid": draw.choice(("Tradable", "Indicative"))}
    if draw.random() < {"closed": 1, "late": 0.2}.get(mood, 0.08):
        quote.update(draw.choice(({"PriceTypeAsk": "NoMarket"}, {"PriceTypeBid": "NoMarket"}, {"MarketState": "Closed"})))
    if mood == "late" or draw.random() < 0.02:
        quote["DelayedByMinutes"] = draw.choice((15, 15, 20, 0, 0.5))
    if mood in ("no bids", "empty bids"):
        quote = {key: value for key, value in quote.items() if key != "Bid"} | ({} if mood == "no bids" else {"Bid": None})
    elif draw.random() < {"bare": 0.95, "half": 0.5}.get(mood, 0.08):
        quote = draw.choice(({key: value for key, value in quote.items() if key != "Bid"}, {**quote, "Bid": None}, {}))
    return quote


def some_terms(draw, row, odd):
    """How a turbo is traded, which Saxo does not always say whole."""
    display = {"Currency": "EUR", "Description": f"NASDAQ 100 TurboXL Long 2{row['Uic'] % 997:04}.5 Saxo", "OrderDecimals": 3, "Symbol": f"T{row['Uic']}:xpar"}
    told = {"AssetType": row.get("AssetType"), "Uic": row["Uic"], "Commissions": {"CostBuy": 2.5, "CostSell": draw.choice((2.5, 3))}, "DisplayAndFormat": display,
            "InstrumentPriceDetails": {"IsMarketOpen": True}}
    for part in ("Commissions", "DisplayAndFormat", "InstrumentPriceDetails"):
        if draw.random() < 0.08:
            told[part] = {}
        elif draw.random() < 0.06:
            del told[part]
    if told.get("DisplayAndFormat") and draw.random() < 0.3:
        del display[draw.choice(sorted(display))]
    if odd and draw.random() < 0.2:
        told.pop("Uic")
    return told


def a_failure(draw):
    return draw.choice((("ApiRequestException", "Unexpected request error: The read operation timed out, Endpoint: openapi/trade/v1/infoprices/list"),) * 3
                       + (("SaxoApiError", "Saxo API Error (503): Service Unavailable (Status: 503)"), ("TokenAuthenticationException", "API returned 401: Unauthorized")))


# How the market is in a search, each in its turn: most of the time, something can be bought.
MOODS = ("open", "bare", "open", "late", "open", "half", "open", "closed", "open", "dear", "none", "open", "bare", "open", "cheap", "open")
# What is met once in a while, met here for sure by both searches.
SELDOM = ("no bids", "bids at last", "empty bids", "nothing readable", "no terms", "found again", "nothing listed", "one closed", "one dear", "no number",
          "no quotes", "all dear", "no answer", "all wide")
# The one bid among turbos that have none, which cannot be bought either: Saxo is asked again.
OF_NO_USE = {"one closed": {"Bid": 5.07, "MarketState": "Closed"}, "one dear": {"Bid": 40.1, "MarketState": "Open", "PriceTypeAsk": "Tradable", "PriceTypeBid": "Tradable"}}


def a_script(draw, mood):
    """What Saxo answers to each question, as often as it may be asked: what is asked at once may come in any order."""
    sure, mood = mood in SELDOM, {"no quotes": "none", "all dear": "dear"}.get(mood, mood)
    odd = not sure and draw.random() < 0.12
    found = [a_listed(draw, number, odd) for number in draw.sample(range(1000, 9999), draw.choice((0,) if mood == "nothing listed" else (4, 5) if sure else (0, 1, 1, 2, 2, 3, 3, 4, 5, 5, 6, 24)))]
    if sure or draw.random() < 0.85:
        for row in found:
            if row.get("AssetType"):
                row["AssetType"] = TYPES[0]
    if mood == "nothing readable" or found and not sure and draw.random() < 0.05:
        found = [{**row, "Description": "NASDAQ 100 Tracker"} for row in found]

    def an_answer(rows, failing):
        if draw.random() < failing:
            kind, text = a_failure(draw)
            return {"body": "", "kind": kind, "text": text, "takes": draw.choice((0, 40, 5000))}
        body = {"Data": rows}
        if not rows or not sure and draw.random() < 0.04:
            body = draw.choice(({"Data": []}, {}, None, {"Data": None}))
        return {"body": json.dumps(body), "kind": "", "text": "", "takes": draw.choice((0, 30, 45, 120))}

    script = {"search": [an_answer(found, 0 if sure else 0.04) for _ in range(2)]}
    failing = 1 if mood == "no answer" else 0 if sure else draw.choice((0, 0, 0, 0.5, 1))
    for kind in sorted(set(TYPES)):
        quotes, terms = [], []
        for turn in range(9):
            rows = []
            for row in found:
                if row.get("AssetType") != kind or row.get("Identifier") is None or draw.random() < 0.03:
                    continue
                one = {"AssetType": kind, "Identifier": row["Identifier"], "Uic": row["Identifier"] + 50000}
                if mood != "none" and (sure or draw.random() < 0.97):
                    one["Quote"] = a_quote(draw, "no bids" if mood in OF_NO_USE or mood == "bids at last" and turn < 2 else mood)
                    if not rows:
                        one["Quote"] |= OF_NO_USE.get(mood, {})
                    if mood == "all wide":
                        one["Quote"]["Ask"] = 9.99
                if mood == "no number" and not rows:
                    del one["Uic"]
                if draw.random() < 0.05:
                    del one["Identifier"]
                if odd and draw.random() < 0.05:
                    del one[draw.choice(("Uic", "AssetType"))]
                rows.append(one)
            quotes.append(an_answer(rows, failing))
            if mood == "bare" and draw.random() < 0.3:
                mood = "open"
        for _ in range(4):
            rows = [some_terms(draw, {"Uic": row["Identifier"] + 50000, "AssetType": kind}, odd) for row in found
                    if row.get("AssetType") == kind and row.get("Identifier") is not None]
            draw.shuffle(rows)
            terms.append(an_answer(rows[:draw.choice((1, 40, 40))], 1 if mood == "no terms" else failing / 3))
        script[f"Quote {kind}"], script[f"Terms {kind}"] = quotes, terms
    return script


class Scripted:
    """Saxo, which answers by a script: the last answer to a question again once they were all given."""

    def __init__(self, script, now):
        self.script, self.now, self.asked, self.used = script, now, [], {}

    async def request(self, req):
        from src.trade import exceptions

        params, what = dict(req.params), "search"
        if type(req).__name__ == "InfoPrices":
            what = ("Quote " if params["FieldGroups"] == "Quote" else "Terms ") + str(params["AssetType"])
        self.asked.append([self.now(), json.dumps(params)])
        turn = self.used[what] = self.used.get(what, -1) + 1
        told = self.script[what][min(turn, len(self.script[what]) - 1)]
        await asyncio.sleep(told["takes"] / 1000)
        if told["kind"]:
            raise type(told["kind"], (getattr(exceptions, told["kind"], Exception),), {"__init__": lambda self: None, "__str__": lambda self: told["text"]})()
        return json.loads(told["body"])


def a_name(row):
    parsed = row["appParsedData"]
    return [row.get("Symbol"), parsed["name"], parsed["kind"], parsed["buysell"], parsed["price"], parsed["from"]]


@answers(FINDER, "searches", count=25)
def searches(draw, count):
    """Searches, one after the other: what is asked of Saxo and when, what is found, and what the log says."""
    import src.trade.async_services as services

    for number in range(count):
        mood = SELDOM[number] if number < len(SELDOM) else MOODS[number % len(MOODS)]
        settings, script = some_settings(draw), a_script(draw, mood)
        steps = [{"wait": draw.choice((0, 1000, 2600, 31000)), "what": draw.choice(("find", "find", "candidates")), "direction": draw.choice(("long", "long", "long", "short")),
                  "underlying": json.dumps(draw.choice(("1909050", "1909050", 1909050)))} for _ in range(draw.choice((1, 1, 2, 3)))]
        if mood in SELDOM:
            settings |= {"trade.config.turbo_preference.price_range": {"min": 4, "max": 15}, "trade.config.turbo_preference.max_spread_percent": 1.5 if mood == "all wide" else None,
                         "trade.config.general.retry_config": {"max_retries": 3}, "trade.config.turbo_cache": {"enabled": mood == "found again", "ttl_seconds": 30}}
            steps = [{**steps[0], "what": what, "wait": wait} for what, wait in (("find", 0), ("candidates", 0), ("find", 2600), ("find", 31000), ("find", 30000))[:5 if mood == "found again" else 2]]

        async def played():
            loop = asyncio.get_running_loop()
            now = lambda: round((loop.time() - Hurried.BEGUN) * 1000)  # noqa: E731
            saxo, results = Scripted(script, now), []
            # The cache of what was found is aged by time.time(), here without a float's last digits.
            hurried = type("time", (), {"time": staticmethod(lambda: Fraction(now(), 1000))})
            with lines_of(SAYS, at=now) as said, replaced((services, "time", hurried)):
                finder = services.AsyncInstrumentService(saxo, Wanted(settings), ACCOUNT)
                for step in steps:
                    await asyncio.sleep(step["wait"] / 1000)
                    asked = (EXCHANGE, json.loads(step["underlying"]), step["direction"])
                    result = {"found": "", "rows": "", "known": "", "groups": "", "error": ""}
                    try:
                        if step["what"] == "find":
                            result["found"] = json.dumps(await finder.find_turbos(*asked))
                        else:
                            got = await finder.build_watchlist_candidates(*asked)
                            known = got["selected_source_lookup"]
                            result |= {"found": json.dumps(got["selected_result"]), "rows": json.dumps(got["candidate_snapshots"]),
                                       "groups": json.dumps([[group["asset_type"], group["uics"]] for group in got["subscription_groups"]]),
                                       "known": json.dumps([[key, a_name(known[key])] for key in sorted(known)])}
                    except Exception as error:
                        result["error"] = f"{type(error).__name__}: {error}"
                    results.append({**result, "at": now()})
            # An answer that was never asked for is not kept.
            script_used = {what: script[what][:turn + 1] for what, turn in saxo.used.items()}
            return {"script": script_used, "asked": saxo.asked, "said": said, "results": results}

        with contextlib.closing(Hurried()) as loop:
            lived = loop.run_until_complete(played())
        yield {"settings": json.dumps(settings), "steps": steps, **lived}


def a_market(draw, mood, numbers):
    """Turbos as a search lists them, by their Identifier, and as Saxo tells their prices."""
    from src.trade.async_services import annotate_parsed_turbos

    listed = [a_listed(draw, number, False) for number in numbers]
    known = {row["Identifier"]: row for row in annotate_parsed_turbos(listed) if draw.random() < 0.8}
    return known, [a_row(draw, mood, row) for row in listed]


def a_row(draw, mood, listed):
    """What Saxo tells of a turbo that is followed."""
    row = {"AssetType": listed["AssetType"], "Identifier": listed["Identifier"], "Quote": a_quote(draw, mood), "Uic": listed["Identifier"] + 50000}
    if draw.random() < 0.1:
        del row["Quote"]
    return row | {key: value for key, value in some_terms(draw, row, False).items() if key not in row}


@answers(FINDER, "choices", count=84)
def choices(draw, count):
    """The turbo to buy among those followed on the stream, as the watchlist manager chooses it at each quote."""
    for _ in range(count):
        odd, mood = draw.random() < 0.3, draw.choice(("open",) * 6 + ("closed", "late", "dear", "cheap", "bare", "half"))
        numbers = range(1, draw.choice((1, 2, 3, 4, 7)))
        known, rows = a_market(draw, mood, numbers)
        for one in rows:
            if odd and draw.random() < 0.5:
                kind = draw.randrange(5)
                if kind < 3:
                    del one[("Uic", "AssetType", "Identifier")[kind]]
                elif kind == 3:
                    one["DisplayAndFormat"] = draw.choice((None, {"Description": None}, {"Description": 7, "Symbol": None}, {"Symbol": None, "OrderDecimals": None}))
                else:
                    one["Commissions"] = None
        references = draw.choice((None, {}, {number + 50000: draw.choice(("wl-us100-l-0123456789", "wl-us100-l-abcdef0123", "")) for number in numbers}))
        settings = some_settings(draw)
        price = settings["trade.config.turbo_preference.price_range"]
        yield chosen(
            exchange_id=EXCHANGE, underlying_uics=draw.choice(("1909050", 1909050)), keywords=draw.choice(("long", "short")), candidate_snapshots=rows,
            selected_source_lookup=known, min_price=price["min"], max_price=price["max"], subscription_context_id=draw.choice((None, "0123456789abcdef")),
            uic_to_subscription_reference_id=references, max_spread_percent=settings["trade.config.turbo_preference.max_spread_percent"] or None,
        )


@heard(FINDER, "choices", "src.trade.async_services:build_selected_turbo_from_candidate_snapshots", "tests/test_watchlist_manager.py", "tests/test_async_services.py",
       "tests/test_trader_watch.py")
def chosen(**given):
    from src.trade.async_services import build_selected_turbo_from_candidate_snapshots

    case = {
        "exchange": given["exchange_id"], "underlying": json.dumps(given["underlying_uics"]), "direction": given["keywords"],
        "rows": json.dumps(given["candidate_snapshots"]), "known": json.dumps(list(map(list, given["selected_source_lookup"].items()))),
        "wanted": json.dumps([given["min_price"], given["max_price"], given.get("max_spread_percent")]), "context": given.get("subscription_context_id") or "",
        "references": given.get("uic_to_subscription_reference_id") or {}, "found": "", "error": "",
    }
    try:
        case["found"] = json.dumps(build_selected_turbo_from_candidate_snapshots(**given))
    except Exception as error:
        case["error"] = f"{type(error).__name__}: {error}"
    return case
