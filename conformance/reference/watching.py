"""What ``internal/watchlist`` must answer: the turbos kept ready for the trader, from a start to a stop."""

import asyncio
import contextlib
import datetime
import json

from conformance.reference import answers
from conformance.reference.finding import EXCHANGE, MOODS, TYPES, Wanted, a_failure, a_market, a_row, some_settings
from conformance.reference.saxo import Hurried, lines_of, replaced

WATCHLIST = "internal/watchlist"
SAYS = "src.watchlist_manager.manager"
# The clock of a test that Go lives in no time begins then.
BEGAN = datetime.datetime(2000, 1, 1, tzinfo=datetime.timezone.utc)
INDICES = ({"us100": "1909050"}, {"us100": 1909050}, {"us100": "1909050", "ger40": "4910"}, {"us100": 1909050, "ger40": 4910, "fra40": "1909050"}, {})


def some_ways(draw, indices):
    """How the turbos are kept ready."""
    every, kept = draw.choice((20, 60, 300)), {}
    if every != 300 or draw.random() < 0.5:
        kept["refresh_interval_seconds"] = every
    for name, values in (("stale_after_seconds", (1, 15, 330)), ("startup_refresh", (True, True, False)), ("directions", (["long", "short"], ["short"], ["long", "long"], ["short", "long"]))):
        if draw.random() < 0.5:
            kept[name] = draw.choice(values)
    settings = {path: value for path, value in some_settings(draw).items() if "turbo_preference" in path}
    settings["trade.config.watchlist_manager"] = kept
    settings["trade.rules"] = [{"rule_type": "market_hours", "rule_config": {}}, {"rule_type": "allowed_indices", "rule_config": {"indice_ids": indices}}]
    if not indices and draw.random() < 0.5:
        settings["trade.rules"].pop()
    return settings, every


def a_search(draw, mood, numbers, settings):
    """What a search of one index finds, one way: its candidates, or why there are none."""
    from src.trade import async_services as services

    if draw.random() < 0.15:
        kind, text = draw.choice((*[a_failure(draw)] * 2, ("NoTurbosAvailableException", "No instruments found. (Search Context: {'$top': 60})")))
        return {"takes": draw.choice((0, 210, 1500)), "kind": kind, "text": text}
    known, rows = a_market(draw, mood, numbers)
    for row in rows:
        if draw.random() < 0.03:
            del row["Uic"]
    groups = [{"asset_type": kind, "uics": [row["Uic"] for row in rows if row["AssetType"] == kind and "Uic" in row]} for kind in dict.fromkeys(row["AssetType"] for row in rows)]
    price, best = settings["trade.config.turbo_preference.price_range"], None
    with contextlib.suppress(services.NoMarketAvailableException, services.NoTurbosAvailableException, KeyError):
        best = services.build_selected_turbo_from_candidate_snapshots(
            exchange_id=EXCHANGE, underlying_uics="1909050", keywords="long", candidate_snapshots=rows, selected_source_lookup=known, min_price=price["min"], max_price=price["max"])
    return {"takes": draw.choice((0, 350, 900, 2200)), "kind": "", "text": "", "best": best, "rows": rows, "known": known, "groups": groups}


class Searched:
    """What finds the turbos, by a script: what each search finds, by the index's number and the way, in turn."""

    def __init__(self, script, price):
        self.script, self.turbo_price_range, self.used = script, price, {}

    async def build_watchlist_candidates(self, exchange_id, underlying_uics, keywords):
        assert exchange_id == EXCHANGE
        what = f"{underlying_uics} {keywords}"
        turn = self.used[what] = self.used.get(what, -1) + 1
        told = self.script[what][turn % len(self.script[what])]
        await asyncio.sleep(told["takes"] / 1000)
        if told["kind"]:
            raise failing(told)
        return {"selected_result": told["best"], "candidate_snapshots": told["rows"], "selected_source_lookup": told["known"], "subscription_groups": told["groups"]}


def failing(told):
    from src.trade import exceptions

    return type(told["kind"], (getattr(exceptions, told["kind"], Exception),), {"__init__": lambda self: None, "__str__": lambda self: told["text"]})()


class Followed:
    """Saxo's stream, by a script: what it does each time others are to be followed."""

    def __init__(self, script, now):
        self.script, self.now, self.wanted, self.active_subscription_count = script, now, [], 0
        self.ever = {}  # what was wanted at some time, by its reference
        self.done, self.stopped = [], asyncio.Event()

    @property
    def desired_subscription_count(self):
        return len(self.wanted)

    async def set_subscriptions(self, wanted):
        self.wanted = wanted
        self.ever |= {one["reference_id"]: one for one in wanted}
        self.done.append([self.now(), "follow " + json.dumps([[one["reference_id"], one["asset_type"], one["uics"], one["field_groups"]] for one in wanted])])
        told = self.script.pop(0)
        await asyncio.sleep(told["takes"] / 1000)
        for one in wanted[:told["tells"]]:
            await self.tells(one, "ctx-0123456789ab", [self.rows[uic] for uic in one["uics"]])
        self.active_subscription_count = min(told["tells"], len(wanted))
        if told["kind"]:
            raise failing(told)

    async def start(self):
        self.done.append([self.now(), "run"])
        await self.stopped.wait()
        await asyncio.sleep(0.04)
        self.done.append([self.now(), "ended"])

    async def stop(self):
        self.done.append([self.now(), "stop"])
        self.stopped.set()


@answers(WATCHLIST, "lives", count=15)
def lives(draw, count):
    """A manager from its start to its stop: what it finds, what it follows, what it is told, and what it answers on the way."""
    from src.watchlist_manager import manager as watching

    for number in range(count):
        indices, mood = INDICES[number % len(INDICES)], draw.choice(("open",) * 12 + MOODS)
        settings, every = some_ways(draw, indices)
        script, markets = {}, {}
        both = ["long", "short"]
        targets = [f"{underlying} {way}" for underlying in indices.values() for way in settings["trade.config.watchlist_manager"].get("directions", both)]
        for underlying in map(str, indices.values()):
            for way in both:
                markets[f"{underlying} {way}"] = numbers = draw.sample(range(1, 40), draw.choice((0, 1, 2, 2, 3)))
                script[f"{underlying} {way}"] = [
                    one for _ in range(draw.choice((1, 2, 3)))
                    # The same for those searched at once with the same words: which asks first is nobody's to say.
                    for one in [a_search(draw, mood, draw.sample(numbers, draw.randint(0, len(numbers))) if draw.random() < 0.3 else numbers, settings)] * max(1, targets.count(f"{underlying} {way}"))]
        follows = []
        for _ in range(40):
            kind, text = a_failure(draw) if draw.random() < 0.15 else ("", "")
            follows.append({"takes": draw.choice((0, 120, 700)), "tells": draw.choice((0, 1, 9)), "kind": kind, "text": text})
        if settings["trade.config.watchlist_manager"].get("startup_refresh", True):
            follows[0] = {"takes": 0, "tells": 0, "kind": "", "text": ""}  # the stream is not open yet: it only notes what is wanted
        # What happens on the way, never at the moment of something else: at 3 ms past ten.
        lasts = draw.choice((every * 1.6, every * 2.4, every * 3.7))
        moments = {draw.randrange(0, round(lasts * 100)) * 10 + 3 for _ in range(draw.choice((2, 4, 6)))}
        old = settings["trade.config.watchlist_manager"].get("stale_after_seconds", 330) * 1000
        moments = sorted(moments | {moment + old for moment in moments if draw.random() < 0.4 and moment + old < lasts * 1000})  # as old as it may be

        async def lived():
            loop = asyncio.get_running_loop()
            now = lambda: round((loop.time() - Hurried.BEGUN) * 1000)  # noqa: E731
            events = []
            with lines_of(SAYS, at=now) as said, replaced((watching, "utc_now", lambda: BEGAN + datetime.timedelta(milliseconds=now()))):
                stream = Followed([dict(one) for one in follows], now)
                stream.rows = {row["Uic"]: row for searches in script.values() for one in searches for row in one.get("rows", ()) if "Uic" in row}
                searched = Searched(script, settings["trade.config.turbo_preference.price_range"])
                manager = watching.TurboWatchlistManager(searched, Wanted(settings), EXCHANGE, watching.load_allowed_indices(Wanted(settings)), stream)
                told = []

                async def tells(definition, context, rows):
                    told.append({"at": now(), "reference": definition["reference_id"], "context": context or "", "rows": json.dumps(rows), "error": ""})
                    try:
                        await manager.handle_info_price_subscription_update(definition, rows, context)
                    except Exception as error:
                        told[-1]["error"] = f"{type(error).__name__}: {error}"

                stream.tells = tells

                async def happens():
                    for moment in moments:
                        await asyncio.sleep(moment / 1000 - (loop.time() - Hurried.BEGUN))
                        if stream.wanted and draw.random() < 0.6:
                            one = draw.choice(stream.wanted) if draw.random() < 0.8 else draw.choice(  # Saxo still tells of one that is no longer wanted
                                [*stream.ever.values(), {"reference_id": "wl-nobody-l-0", "indice": "nobody", "direction": "long"}])
                            rows = [a_row(draw, draw.choice(("open", mood)), {"AssetType": one.get("asset_type"), "Identifier": uic - 50000})
                                    for uic in one.get("uics", (50001,)) if draw.random() < 0.9]
                            if draw.random() < 0.05 and rows:
                                del rows[0]["AssetType"]
                            await tells(one, draw.choice(("ctx-0123456789ab", None)), rows)
                        asked = [{"index": index, "underlying": "", "way": way} for index in (*indices, "dax") for way in ("long", "short")]
                        asked += [{"index": "", "underlying": str(underlying), "way": "short"} for underlying in (*indices.values(), "77")]
                        events.append({
                            "at": now(), "state": json.dumps(manager.get_health_snapshot()), "asked": asked, "ready": [
                                json.dumps(manager.get_cached_turbo(indice=one["index"], underlying_uic=one["underlying"], direction=one["way"])) for one in asked]})

                happening = asyncio.create_task(happens())
                await manager.start()
                began = now()
                await asyncio.sleep(max(0, lasts - began / 1000))
                await happening
                await manager.stop()
            return {"told": told, "done": stream.done, "said": said, "events": events, "began": began, "stopped": now()}

        with contextlib.closing(Hurried()) as loop:
            life = loop.run_until_complete(lived())
        for searches in script.values():
            for one in {id(one): one for one in searches}.values():
                if not one["kind"]:
                    one |= {"best": json.dumps(one["best"]), "rows": json.dumps(one["rows"]), "known": json.dumps(list(map(list, one["known"].items()))),
                            "groups": [[group["asset_type"], group["uics"]] for group in one["groups"]]}
        yield {"settings": json.dumps(settings), "script": script, "follows": follows[:sum(what.startswith("follow") for _, what in life["done"])], "lasts": round(lasts * 1000), **life}
