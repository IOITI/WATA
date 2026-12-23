"""What ``internal/turbo`` and ``internal/trades`` must answer: which turbo is bought, and what it is worth between quotes."""

from conformance.reference import answers

TURBO = "internal/turbo"
TRADES = "internal/trades"


def a_search(draw):
    """Turbos as Saxo's info prices give them, those the filters turn down among them."""
    base = round(draw.uniform(3, 9), 2)
    found = []
    for number in range(draw.choice((0, 1, 3, 8, 26))):
        row = {"Identifier": number, "Uic": number, "AssetType": "MiniFuture",
               "appParsedData": {"price": draw.choice((25_000.0, 25_000.0 + draw.randint(-40, 40) * 10))}}
        if draw.random() < 0.9:
            bid = draw.choice((None, 0.0, base, *(round(draw.uniform(2, 18), 2),) * 5))
            ask = draw.choice((None, 0.0, bid, *(None if bid is None else round(bid * draw.uniform(1, 1.03), 2),) * 7))
            row["Quote"] = {"Bid": bid, "Ask": ask}
            if draw.random() < 0.15:
                row["Quote"].update(draw.choice(({"PriceTypeAsk": "NoMarket"}, {"PriceTypeBid": "NoMarket"}, {"MarketState": "Closed"},
                                                 {"PriceTypeBid": "Tradable", "MarketState": "Open"})))
            if draw.random() < 0.1:
                row["Quote"]["DelayedByMinutes"] = draw.choice((0, 15, 20, 0.5))
        found.append(row)
    if found and draw.random() < 0.1:
        for row in found:
            row.setdefault("Quote", {"Bid": 5.0, "Ask": 5.01})["DelayedByMinutes"] = 15
    return found


@answers(TURBO, "choice", count=110)
def choice(draw, count):
    from src.trade.async_services import (
        filter_items_in_price_range, filter_items_with_valid_bid, filter_items_within_spread, filter_tradable_market_items,
        no_market_reason, no_turbo_within_spread, select_best_price_candidate, select_candidate_instruments,
    )

    for _ in range(count):
        found, direction = a_search(draw), draw.choice(("long", "short"))
        low, high = draw.choice(((4, 15), (4.0, 15.5), (0, 3), (5.25, 5.25)))
        spread = draw.choice((0, 0.0, 1, 0.5, 2.25, 0.05))
        looked = select_candidate_instruments(found, direction)
        quoted = filter_items_with_valid_bid(looked)
        tradable = filter_tradable_market_items(quoted)
        in_range = filter_items_in_price_range(tradable, low, high)
        narrow = filter_items_within_spread(in_range, spread or None)
        bought = select_best_price_candidate(narrow)["Identifier"] if narrow else None
        if not quoted:
            why = "No instruments with Bid data after filtering."
        elif not tradable:
            why = no_market_reason(quoted, direction, "CATS_SAXO")
        elif not in_range:
            why = f"No turbos in price range {low}-{high}."
        elif not narrow:
            why = no_turbo_within_spread(in_range, spread, low, high)
        else:
            why = None
        yield {
            "found": [{"id": row["Identifier"], "level": float(row["appParsedData"]["price"]), "bid": (row.get("Quote") or {}).get("Bid"),
                       "ask": (row.get("Quote") or {}).get("Ask"), "delay": int((row.get("Quote") or {}).get("DelayedByMinutes") or 0),
                       "no_market": any((row.get("Quote") or {}).get(key) in ("NoMarket", "Closed")
                                        for key in ("PriceTypeAsk", "PriceTypeBid", "MarketState"))} for row in found],
            "direction": direction, "low": low, "high": high, "low_whole": isinstance(low, int), "spread": spread,
            "looked": [row["Identifier"] for row in looked], "bought": bought, "why": why,
        }


@answers(TURBO, "fresh", count=60)
def fresh(draw, count):
    from src.trade.fresh_quote import FreshQuotes, wait_for_fresh_quote

    for _ in range(count):
        config = draw.choice((None, {}, *({"wait_for_fresh_quote": value} for value in (True, False, None, 0, "no"))))
        quotes, now = FreshQuotes(enabled=True), 1_790_000_000.0
        opened = draw.choice((None, now - draw.choice((0.0, 5.5, 119.9, 120.0, 500.0))))
        bid, looks = round(draw.uniform(4, 9), 2), []
        for _ in range(draw.randint(1, 8)):
            looks.append({"bid": bid, "now": now, "judged": quotes.judged(7, bid, opened, now), "waiting": 7 in quotes.waiting})
            now += draw.choice((1.0, 10.0, 70.0))
            if draw.random() < 0.4:
                bid = round(bid + draw.choice((-0.01, 0.02)), 2)
        yield {"config": config, "waits": wait_for_fresh_quote(config), "opened": opened, "looks": looks}


@answers(TURBO, "epic", count=80)
def epic(draw, count):
    from src.trade.index_estimate import followed_epic, index_between_quotes, index_epic

    for _ in range(count):
        feed = {}
        if draw.random() < 0.85:
            feed["enabled"] = draw.choice((True, True, True, False, 1, 0))
        if draw.random() < 0.7:
            feed["instruments"] = [
                draw.choice(({"label": "us100", "epic": "US100"}, {"label": "dax", "epic": "DE40"}, {"label": "us100"}, {"label": "us100", "epic": ""},
                             {"epic": "GOLD"}, {"label": "us100", "epic": 7})) for _ in range(draw.randint(0, 3))]
        indices = draw.choice(({}, {"us100": 1909050}, {"dax": 1}, {"us100": 1, "dax": 2}))
        config = draw.choice(({}, *({"index_between_quotes": value} for value in (True, False, 1, None))))
        yield {"feed": feed, "indices": indices, "followed": followed_epic(feed, indices), "us100": index_epic(feed, "us100"),
               "config": config, "between": index_between_quotes(config)}


@answers(TURBO, "between", count=40)
def between(draw, count):
    """A position's life between Saxo's quotes: each quote given, then estimates asked at moments of the index."""
    from src.trade.index_estimate import TURBO_DIRECTIONS, BetweenQuotes, between_quotes_reason

    for _ in range(count):
        kept, direction = BetweenQuotes(enabled=True), draw.choice(("long", "short"))
        sign = TURBO_DIRECTIONS[direction]
        index, now, follows = round(draw.uniform(24_000, 26_000), 1), 1_790_000_000.0, draw.choice((0.0086, 0.0083, 0.0089, 0.001))
        far = draw.choice((300, 700, 1500, 9000))
        level = draw.choice((None, index - sign * far, index - sign * far, index - sign * far))
        bid = max(0.01, round(far * 0.0086, 2))
        steps = []
        for _ in range(draw.choice((0, 2, 6, 12, 30))):
            known = draw.random() > 0.08
            steps.append({"quote": True, "bid": bid, "index": index if known else None, "at": now})
            kept.quoted(3, bid, index if known else None, now, sign)
            for _ in range(draw.randint(0, 2)):
                asked = now + draw.choice((0.0, 5.0, 40.0, 90.0, 90.5))
                level_now = round(index + draw.choice((0, 3, -25, 60, far * -sign, 9000)), 1)
                index_at = asked - draw.choice((0.0, 1.5, 2.0, 2.5))
                estimate, why = kept.estimate(3, index=level_now, index_at=index_at, now=asked, barrier=level)
                steps.append({
                    "quote": False, "index": level_now, "index_at": index_at, "now": asked,
                    "bid": None if estimate is None else estimate.bid, "why": why or "",
                    "reason": "" if estimate is None else between_quotes_reason(
                        draw.choice(("Stoploss (-7%) hit at -7.41%", "Trailing Stop: peak 12.4%, now 4.1% (dd 8.3% >= 8%) " + "long " * 9)),
                        "US100", estimate, asked),
                })
            moved = round(draw.choice((0, 1.5, 7.9, 8, -8, 12, -30, 45)) * draw.choice((1, 1, 0.5)), 1)
            index = round(index + moved, 1)
            bid = max(0.0, round(bid + sign * moved * follows * draw.choice((1, 1, 1.04, -0.2)), 2))
            now += draw.choice((1.0, 10.0, 30.0, 60.0))
        first = kept.estimate(9, index=index, index_at=now, now=now, barrier=level)
        yield {"direction": direction, "level": level, "steps": steps, "never_quoted": first[1]}


@answers(TRADES, "exit_group", count=40)
def groups(draw, count):
    from src.admin.analysis import exit_group

    reasons = ("Performance (Stoploss (-15%) hit at -16.2%)", "Performance (Takeprofit (60%) hit at 61%)", "SaxoAPI", "Explicit Close (All)",
               "Performance (Trailing Stop: peak 12.4%, now 4.1% (dd 8.3% >= 8%))", "Explicit Close (position 12)", "Explicit Close (long)",
               "Performance (Daily profit target (1.7%) potentially met (1.9%))", "Performance (Flat before CPI (14:30))", "", None, "By hand",
               "Performance (Stoploss (-7%) hit at -7.4%; US100 between quotes: 5.1 from 5.3, 12 s)")
    for number in range(count):
        reason = reasons[number] if number < len(reasons) else draw.choice(reasons)
        yield {"reason": reason, "want": exit_group(reason)}
