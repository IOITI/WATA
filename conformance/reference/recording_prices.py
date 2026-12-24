"""What ``internal/recorder`` must answer: the turbos recorded, their volumes, and the recorder from its start to its stop."""

import asyncio
import contextlib
import datetime
import hashlib
import json

import pytz

from conformance.reference import answers
from conformance.reference.finding import EXCHANGE, TYPES, Wanted, a_failure, a_market
from conformance.reference.saxo import ACCOUNT, Hurried, lines_of

RECORDER = "internal/recorder"
OF_INSTRUMENTS = "src.price_recorder.instruments"
UNDERLYINGS = ("1909050", 1909050, " 4910 ", 4910, "+7", "no number", "", None, "4910.0", 4910.0, 7.9, True)
NAMES = ("us100", "ger40", "fra40")
KINDS = ("WarrantOpenEndKnockOut", "MiniFuture", "CfdOnIndex", "StockIndex")


def raising(kind: str, text: str) -> Exception:
    """An exception that the code told by its class takes for its own."""
    from src.trade import exceptions

    return type(kind, (getattr(exceptions, kind, Exception),), {"__init__": lambda self: None, "__str__": lambda self: text})()


def an_instrument(one) -> dict:
    return {name: value for name, value in vars(one).items() if value is not None}


@answers(RECORDER, "turbos", count=60)
def turbos(draw, count):
    """The turbos found for the indices, from what the trader's search finds or how it fails."""
    from src.price_recorder import instruments

    for _ in range(count):
        indices = {name: draw.choice(UNDERLYINGS) for name in draw.sample(NAMES, draw.choice((0, 1, 1, 2)))}
        script = {}
        for name in indices:
            for way in ("long", "short"):
                if draw.random() < 0.3:
                    kind, text = draw.choice((a_failure(draw), ("NoTurbosAvailableException", "No instruments found."), ("NoMarketAvailableException", "No market.")))
                    script[f"{name} {way}"] = {"kind": kind, "text": text, "rows": "[]", "known": "[]"}
                    continue
                known, rows = a_market(draw, draw.choice(("open", "closed", "bare")), draw.sample(range(1, 40), draw.choice((0, 1, 2))))
                for row in rows:
                    shown = row.get("DisplayAndFormat") or {}
                    for part in ("Symbol", "Description", "Currency"):
                        if draw.random() < 0.15:
                            shown[part] = draw.choice(("", None))
                    if draw.random() < 0.1:
                        shown["Description"] = draw.choice(("NASDAQ 100 TurboXL Long 21000.25 Citi", "Not a turbo", "DAX Turbo Short 9 SG"))
                    if draw.random() < 0.1:
                        row["Identifier"] = draw.choice((row["Uic"], 77, None))
                    if draw.random() < 0.05:
                        del row[draw.choice(("Uic", "AssetType"))]
                if draw.random() < 0.2:  # listed under the UIC, not under the number of the search
                    known = {row["Uic"]: value for row in rows for value in [known.get(row.get("Identifier"))] if value and "Uic" in row}
                script[f"{name} {way}"] = {"kind": "", "text": "", "rows": json.dumps(rows), "known": json.dumps(list(map(list, known.items())))}
        searched = []

        class Service:
            async def build_watchlist_candidates(self, exchange_id, underlying_uics, keywords):
                name = list(indices)[len(searched) // 2]
                searched.append([exchange_id, json.dumps(underlying_uics), keywords])
                told = script[f"{name} {keywords}"]
                if told["kind"]:
                    raise raising(told["kind"], told["text"])
                return {"selected_source_lookup": dict(json.loads(told["known"])), "candidate_snapshots": json.loads(told["rows"])}

        said = {"found": [], "error": ""}
        with lines_of(OF_INSTRUMENTS) as lines:
            try:
                said["found"] = [an_instrument(one) for one in asyncio.run(instruments.discover_turbos(Service(), EXCHANGE, indices))]
            except Exception as error:
                said["error"] = f"{type(error).__name__}: {error}"
        yield {"indices": json.dumps(indices), "script": script, **said, "searched": searched, "said": lines}


@answers(RECORDER, "underlyings", count=60)
def underlyings(draw, count):
    """The instruments recorded for the indices themselves."""
    from src.price_recorder import instruments
    from src.price_recorder.settings import ExtraInstrument

    for _ in range(count):
        indices = {name: draw.choice(UNDERLYINGS) for name in draw.sample(NAMES, draw.choice((0, 1, 2, 3)))}
        extras = [ExtraInstrument(label=draw.choice((*NAMES, "vix")), uic=draw.choice((9, 4910)), asset_type=draw.choice(("CfdOnIndex", "StockIndex")))
                  for _ in range(draw.choice((0, 0, 1, 2)))]
        script = {}
        for uic in (1909050, 4910, 7, 1):
            kind, text = a_failure(draw) if draw.random() < 0.2 else ("", "")
            rows = [{"AssetType": draw.choice(("StockIndex", "CfdOnIndex", "FuturesContract", "Stock", "", None)), "Uic": uic, "Symbol": f"S{number}:xcme",
                     "Description": f"Index {number}", "CurrencyCode": "USD"} for number in range(draw.choice((0, 1, 2, 3)))]
            for row in rows:
                for part in ("Symbol", "Description", "CurrencyCode", "AssetType"):
                    if draw.random() < 0.1:
                        del row[part]
            script[str(uic)] = {"kind": kind, "text": text, "rows": json.dumps(rows)}
        asked = []

        class Client:
            async def request(self, endpoint):
                asked.append(json.dumps(endpoint.params))
                told = script[endpoint.params["Uics"]]
                if told["kind"]:
                    raise raising(told["kind"], told["text"])
                return {"Data": json.loads(told["rows"])}

        with lines_of(OF_INSTRUMENTS) as lines:
            found = asyncio.run(instruments.resolve_underlyings(Client(), ACCOUNT, indices, extras))
        yield {"indices": json.dumps(indices), "extras": [[one.label, one.asset_type, one.uic] for one in extras], "script": script,
               "found": [an_instrument(one) for one in found], "asked": asked, "said": lines}


@answers(RECORDER, "sets", count=32)
def sets(draw, count):
    """What is recorded, search after search and day after day."""
    from src.price_recorder import instruments

    def some(role, most):
        return [instruments.Instrument(uic=draw.randint(1, 30), asset_type=draw.choice(KINDS[:2]), role=role, symbol=draw.choice("abcd")) for _ in range(draw.randint(0, most))]

    for index in range(count):
        day = [datetime.date(2026, 12, 18)]
        most, fixed = draw.choice((3, 8, 150)) if index else 150, some("underlying", 3)
        steps = []
        with lines_of(OF_INSTRUMENTS) as lines:
            kept = instruments.RecordingSet(most, today=lambda: day[0])
            kept.set_underlyings(fixed)
            for number in range(draw.choice((2, 5))):
                day[0] += datetime.timedelta(days=draw.random() < 0.25)
                began, found = kept.start_new_day_if_needed(), some("turbo", draw.choice((3, 12)))
                if index == 0 and number == 1:  # more than one subscription holds
                    found = [instruments.Instrument(uic=uic, asset_type=KINDS[0], role="turbo") for uic in draw.sample(range(1, 400), 115)]
                at = 1_797_000_000 + draw.choice((number, number // 2)) * 300
                added = kept.add_turbos(found, datetime.datetime.fromtimestamp(at, datetime.timezone.utc))
                fields = draw.choice((("Quote",), ("Quote", "PriceInfoDetails")))
                steps.append({
                    "day": day[0].isoformat(), "began": began, "found": [an_instrument(one) for one in found], "at": at, "added": len(added), "count": len(kept),
                    "all": [an_instrument(one) for one in kept.instruments()], "fields": list(fields),
                    "wanted": [[one["reference_id"], one["asset_type"], one["uics"], one["field_groups"]] for one in kept.subscription_definitions(fields)],
                    "has": [[uic, kind, (uic, kind) in kept] for uic in range(1, 31) for kind in KINDS[:2] if draw.random() < 0.1]})
        yield {"most": most, "underlyings": [an_instrument(one) for one in fixed], "steps": steps, "said": lines}


VOLUMES = (0, 12, 12.5, 1e15, -1, True, "12", None, float("nan"), float("inf"), [], {})


@answers(RECORDER, "volumes", count=40)
def volumes(draw, count):
    """The totals of the instruments, those that changed, and what could not be written."""
    from src.price_recorder import volume

    for _ in range(count):
        kept, steps, out = volume.VolumeChanges(), [], {}
        for number in range(draw.choice((4, 12))):
            do = draw.choice(("note",) * 6 + ("take", "take", "give back", "retain"))
            of, step = draw.choice((1, 2, 3)), {"do": do}
            if do == "note":
                row = draw.choice(({"PriceInfoDetails": {"Volume": draw.choice(VOLUMES[:4])}},) * 3 + ({"PriceInfoDetails": {"Volume": draw.choice(VOLUMES)}}, {"PriceInfoDetails": None}, {}, {"PriceInfoDetails": {}}))
                read = volume.read_volume(row)
                step |= {"of": of, "row": json.dumps(row), "read": read is not None}
                if read is not None:
                    kept.note(of, read, number)
            elif do == "take":
                may = [one for one in (1, 2, 3) if draw.random() < 0.7]
                taken = kept.take()
                kept.give_back({one: change for one, change in taken.items() if one not in may})
                out = {one: change for one, change in taken.items() if one in may}
                step |= {"may": may, "taken": sorted([one, total, int(at)] for one, (total, at) in out.items())}
            elif do == "give back":
                kept.give_back(out)
                out = {}
            else:
                step["may"] = [one for one in (1, 2, 3) if draw.random() < 0.5]
                kept.retain(step["may"])
            steps.append(step)
        yield {"steps": steps}


# When a recorder is started, by Paris: in the day, near the end of the trading hours, before midnight, of a weekend.
IN_THE_DAY = ("2026-12-18T09:59:51+00:00", "2026-12-18T14:30:04+00:00", "2026-07-15T08:12:00+00:00")
STARTS = {"evening": ("2026-12-17T20:53:12+00:00",), "days": ("2026-12-17T19:40:12+00:00",), "midnight": ("2026-12-17T22:57:05+00:00", "2026-06-30T21:56:42+00:00"), "weekend": ("2026-12-19T10:00:07+00:00", "2026-12-20T22:56:41+00:00")}
# What each life is about. Whatever may happen on the way happens to any of them.
PLOTS = ("calm", "away", "volume", "silent", "midnight", "refused", "lost", "many", "hangs", "evening", "nothing", "back", "weekend", "deaf", "slow", "short", "cut", "days")
WRITES = ["bars", "coverage"]
UPKEEP = ["months", "describes", "drops"]


class Steady(Hurried):
    """The same clock, each of its moments a whole tenth of a millisecond: the ten thousand waits of a day, added up, would drift."""

    def __init__(self):
        super().__init__()
        self._clock_resolution = 1e-4

    def time(self):
        return round(self.now, 4)


def a_quote(draw, price):
    """What the stream says of an instrument, its number apart."""
    said = {"Bid": round(price, 2), "Ask": round(price + draw.choice((0.01, 0.02, 0.05)), 2), "MarketState": "Open", "PriceTypeBid": "Tradable", "PriceTypeAsk": draw.choice(("Tradable", "Indicative"))}
    kind = draw.random()
    if kind < 0.08:
        said["MarketState"] = "Closed"
    elif kind < 0.14:
        said[draw.choice(("PriceTypeBid", "PriceTypeAsk"))] = draw.choice(("NoMarket", "NoAccess"))
    elif kind < 0.2:
        said = {"Mid": price * 1000, "DelayedByMinutes": 15}
    elif kind < 0.24:
        said["Ask"] = None
    row = {"Quote": said}
    if draw.random() < 0.5:
        row["PriceInfoDetails"] = {"Volume": draw.choice((0, 12, 12, 40.5, 900))}
    return row


def a_life(draw, plot):
    """How a recorder is set, and what happens to it: all moments are milliseconds since its start, none that of something else."""
    every = 300 if plot == "lost" else 30 if plot == "away" else draw.choice((30, 60)) if plot in ("midnight", "many") else draw.choice((30, 60, 60, 300))
    seconds = {"lost": 4300, "silent": 700, "volume": 620, "short": 420, "weekend": 400, "midnight": 160, "many": 160, "nothing": 90}.get(plot, 0) + draw.choice((90, 160, 330))
    if plot == "days":  # an evening, a night, a day and the beginning of the next
        every, seconds = 3600, 101000
    section = {"enabled": True, "refresh_interval_seconds": every, "alert_after_seconds": draw.choice((30, 60) if plot == "nothing" else (30, 60, 120)),
               "record_volume": plot in ("volume", "short", "midnight", "days") or draw.random() < 0.5}
    if plot == "many" or draw.random() < 0.1:
        section["max_instruments"] = draw.choice((3, 4, 5) if plot == "many" else (1, 3, 4))
    if plot == "back" or draw.random() < 0.6:
        section["retention_months"] = draw.choice((3, 12) if plot == "back" else (0, 3, 12))
    hours = draw.choice(({"trading_start_hour": 8, "trading_end_hour": 22}, {"trading_start_hour": 2, "trading_end_hour": 16, "timezone": "America/New_York"},
                         {"trading_start_hour": 9, "trading_end_hour": 21}, *([{}] if plot != "midnight" else [])) if plot != "days" else ({"trading_start_hour": 8, "trading_end_hour": 22},))
    settings = {"trade.config.price_recorder": section, "trade.config.general.timezone": "Europe/Paris", "trade.rules": [
        {"rule_type": "market_hours", "rule_config": hours}, {"rule_type": "market_closed_dates", "rule_config": {"market_closed_dates": draw.choice(([], [], ["15/07/2026", "25/12/2026"] if plot != "nothing" else []))}}]}

    pool = [{"uic": 50000 + number, "asset_type": draw.choice(KINDS[:2]), "role": "turbo", "symbol": draw.choice((f"T{number}:xpar", None)), "description": f"NASDAQ 100 TurboXL Long {20000 + number}.5 Saxo",
             "indice": "us100", "direction": draw.choice(("long", "short"))} for number in range(1, 8)]
    pool += [{"uic": 4910, "asset_type": "CfdOnIndex", "role": "underlying", "indice": "us100", "description": draw.choice(("us100 (from the configuration)", "", None)), "symbol": draw.choice(("US100.I", None))},
             {"uic": 4911, "asset_type": "StockIndex", "role": "underlying", "indice": "ger40", "underlying_uic": 4911}]
    some = lambda most: draw.sample(range(7), draw.randint(0, most))  # noqa: E731
    finds = [{"takes": draw.choice((0, 40, 1200)), "kind": "", "text": "", "found": [] if plot == "nothing" else draw.sample(range(7), draw.randint(1, 3)) if plot == "many" else some(5)}
             for _ in range(draw.choice((1, 2, 4)) if plot != "many" else 5)]
    follows = [{"takes": draw.choice((0, 0, 130, 900)), "kind": "", "text": "", "tells": draw.random() < 0.4} for _ in range(draw.choice((1, 3, 5)))]
    for one, may in [(one, 0.12) for one in finds] + [(one, 0.6 if plot == "refused" else 0.08) for one in follows]:
        if draw.random() < may:
            one["kind"], one["text"] = a_failure(draw)
    if plot == "short":
        follows[-1]["kind"], follows[-1]["text"] = a_failure(draw)
    finds[0]["takes"] += 1  # its loop is never at the moments of the one that writes

    ends = seconds * 1000
    at = lambda of: round(of * seconds / 10) * 10000 + 5  # noqa: E731
    windows = []
    if plot == "lost":
        windows.append({"from": 25005, "until": ends - draw.choice((205000, 655000)), "of": draw.choice((WRITES[:1], WRITES)), "how": "disk"})
    if plot in ("away", "hangs", "slow") or draw.random() < 0.15:
        how = {"away": "disk", "hangs": "hangs", "slow": "slow"}.get(plot, "denied")
        first, lasts = draw.uniform(0, 0.5), draw.uniform(0.1, 0.4)
        of = draw.choice((WRITES, WRITES + UPKEEP, UPKEEP[1:2], ["volumes"], WRITES[1:], UPKEEP[2:]))
        if plot == "away":  # long enough for the tables of the month to be looked after meanwhile
            lasts, of = 0.4, WRITES + UPKEEP
        windows.append({"from": at(first), "until": at(first + lasts), "of": of, "how": how})
        if how == "slow":  # which of them are described before the time is out would be chance
            windows[-1]["of"] = [one for one in windows[-1]["of"] if one != "describes"] or UPKEEP[:1]
    if plot == "cut":
        windows.append({"from": at(draw.uniform(0.2, 0.9)), "until": ends + 60005, "of": draw.choice((WRITES, WRITES[1:])), "how": draw.choice(("disk", "hangs"))})
    if plot == "volume":
        windows.append({"from": at(draw.uniform(0, 0.2)), "until": at(draw.uniform(0.3, 0.6)), "of": ["volumes"], "how": draw.choice(("denied", "hangs"))})
    if plot == "many":
        windows.append({"from": 0, "until": at(draw.uniform(0.5, 0.8)), "of": UPKEEP[1:2], "how": "denied"})
    if plot == "deaf":
        windows.append({"from": 0, "until": 300005, "of": ["reads", "tells"], "how": draw.choice(("disk", "hangs"))})
    if plot in ("silent", "deaf") or draw.random() < 0.1:
        windows.append({"from": at(draw.uniform(0, 0.3)), "until": at(0.8), "of": ["tells"], "how": draw.choice(("denied", "hangs"))})
    short = [[at(draw.uniform(0, 0.1)), at(draw.uniform(0.4, 1.1))]] if plot in ("volume", "evening", "short", "weekend") else [[0, 150005]] if plot == "midnight" else [[at(0.2), at(0.3)]] if draw.random() < 0.2 else []

    shapes = [a_quote(draw, 5 + number / 7) for number in range(draw.choice((4, 9)))]
    trains = []
    for number in range(draw.choice((2, 3, 5)) if plot not in ("nothing",) else 1):
        begins = draw.choice((0.0, 0.0, 0.1, 0.4))
        if plot in ("silent", "deaf"):
            begins = 0.55
        step = draw.choice((350, 1100, 4000, 9990, 21000)) if plot != "lost" else draw.choice((20000, 24990))
        kind = draw.choice((*KINDS, "CfdOnIndex")) if plot != "many" else KINDS[number % 2]
        uics = {"CfdOnIndex": [4910], "StockIndex": [4911]}.get(kind, [50000 + one for one in draw.sample(range(1, 9), draw.choice((1, 3, 6)) if plot != "many" else 8)]) + draw.choice(([], [], [], [None]))
        trains.append({"from": round(begins * ends / 10) * 10 + (2, 3, 4, 6, 7)[number], "until": round(draw.choice((1.0, 1.0, 0.7)) * ends), "step": step, "type": kind, "uics": uics, "first": draw.randrange(9)})
    if plot == "days":  # the volume is not told once the market is closed, no turbo is quoted before it has been open for some minutes, and its index never
        windows, short = [], [[5400005, 6000005]]
        finds, follows = [{**one, "found": list(range(7)), "kind": "", "text": ""} for one in finds], [{**one, "tells": False} for one in follows]
        trains = [{"from": begins + 10 * (kind == KINDS[1]) + 2, "until": until, "step": 9000, "type": kind, "uics": list(range(50001, 50008)), "first": 0}
                  for begins, until in ((0, 4600000), (41340000, 85000000)) for kind in KINDS[:2]]
    return {
        "began": draw.choice(STARTS.get(plot, IN_THE_DAY)), "lasts": ends + 5 + draw.randrange(900) * 10, "settings": settings, "pool": pool, "underlyings": draw.choice(([7], [7], [7, 8], [])) if plot not in ("nothing", "days") else [7] if plot == "days" else [],
        "before": some(3) + draw.choice(([], [7])) if plot in ("back", "many") or plot != "nothing" and draw.random() < 0.2 else [], "finds": finds, "follows": follows, "windows": windows, "short": short,
        "shapes": shapes, "trains": trains, "writes": draw.choice((0, 10, 30)),
        "dropped": ["price_bar_10s_2025_11", "price_volume_2025_11"][:2 if plot == "back" else draw.choice((0, 0, 1, 2))]}


class Around:
    """What a recorder talks to, by the script of its life."""

    def __init__(self, life, now, diary):
        self.life, self.now, self.diary, self.written, self.describes, self.described = life, now, diary, [], 0, {}
        self.began = datetime.datetime.fromisoformat(life["began"])
        self.turns, self.wanted, self.recorder = {"finds": -1, "follows": -1}, [], None

    def clock(self):
        return (self.began.timestamp() * 1000 + self.now()) / 1000

    def note(self, what):
        self.diary.append([self.now(), what])

    async def asked(self, what, takes=0):
        how = next((one["how"] for one in self.life["windows"] if one["from"] <= self.now() < one["until"] and what in one["of"]), "")
        await asyncio.sleep({"hangs": 3600, "slow": 3.01}.get(how, takes / 1000))
        if how in ("disk", "denied"):
            raise OSError(5, "Input/output error") if how == "disk" else PermissionError(13, "Permission denied")

    def told(self, of):
        self.turns[of] += 1
        return self.life[of][min(self.turns[of], len(self.life[of]) - 1)]

    # The database.

    async def instruments_recorded_since(self, moment):
        self.note(f"reads since {moment.isoformat()}")
        await self.asked("reads")
        return [{"id": number_of(one), **{name: None for name in ("symbol", "description", "currency", "indice", "underlying_uic", "direction", "barrier", "issuer")}, **one}
                for one in (self.life["pool"][at] for at in self.life["before"])]

    async def ensure_partitions(self, today):
        self.note(f"months {today}")
        await self.asked("months")

    async def upsert_instrument(self, instrument, seen_at):
        self.describes += 1  # in no order of their own: which is tried first, when none can be, is chance
        await self.asked("describes")
        self.described[f"{instrument['uic']} {instrument['asset_type']}"] = round((seen_at - self.began).total_seconds() * 1000)
        return number_of(instrument)

    async def drop_partitions_older_than(self, today, months):
        self.note(f"drops {today} {months}")
        await self.asked("drops")
        return self.life["dropped"]

    async def insert_bars(self, rows):
        if rows:
            prices = lambda row: " ".join("-" if one is None else repr(one) for one in row)  # noqa: E731
            self.written.append(f"{self.now()} bars {int(rows[0][0].timestamp())} " + ", ".join(f"{row[1]}: {prices(row[2:10])} {row[10]} {row[11]}" for row in rows))
            await self.asked("bars", self.life["writes"])

    async def record_coverage(self, start, feed_ok, instruments, bars):
        self.written.append(f"{self.now()} covers {int(start.timestamp())} {int(feed_ok)} {instruments} {bars}")
        await self.asked("coverage")

    async def record_volumes(self, rows):
        self.written.append(f"{self.now()} volumes " + ", ".join(f"{one}: {int(at.timestamp())} {total!r}" for one, at, total in sorted(rows)))
        await self.asked("volumes")

    # Saxo.

    async def discover(self):
        from src.price_recorder.instruments import Instrument

        told = self.told("finds")
        self.note("finds")
        await asyncio.sleep(told["takes"] / 1000)
        if told["kind"]:
            raise raising(told["kind"], told["text"])
        return [Instrument(**self.life["pool"][at]) for at in told["found"]]

    @property
    def desired_subscription_count(self):
        return len(self.wanted)

    @property
    def active_subscription_count(self):
        return max(len(self.wanted) - any(begins <= self.now() < ends for begins, ends in self.life["short"]), 0)

    async def set_subscriptions(self, wanted):
        self.wanted = wanted
        self.note("follows " + json.dumps([[one["reference_id"], one["asset_type"], one["uics"], one["field_groups"]] for one in wanted]))
        told = self.told("follows")
        await asyncio.sleep(told["takes"] / 1000)
        if told["tells"]:
            for one in wanted:
                await self.recorder.on_quotes(one, [self.life["shapes"][uic % len(self.life["shapes"])] | {"Uic": uic} for uic in one["uics"]], "ctx-1")
        if told["kind"]:
            raise raising(told["kind"], told["text"])

    async def runs(self, train):
        """Quotes that come one after the other, half a millisecond past the moments all else happens at."""
        loop, turn = asyncio.get_running_loop(), 0
        while (at := train["from"] + turn * train["step"]) < train["until"]:
            await asyncio.sleep((at + 0.5) / 1000 - (loop.time() - Hurried.BEGUN))
            rows = [self.life["shapes"][(train["first"] + turn + place) % len(self.life["shapes"])] | {"Uic": uic} for place, uic in enumerate(train["uics"])]
            await self.recorder.on_quotes({"reference_id": "pr", "asset_type": train["type"]}, rows, "ctx-1")
            turn += 1

    # Telegram.

    async def tells(self, text):
        self.note("tells " + text)
        await self.asked("tells")


def number_of(instrument) -> int:
    """The number the database gives an instrument: the same whichever is described first."""
    return instrument["uic"] % 1000 * 10 + KINDS.index(instrument["asset_type"])


@answers(RECORDER, "lives", count=len(PLOTS))
def lives(draw, count):
    """A recorder from its start to its stop: what it asks, writes and says, whatever happens on the way."""
    from src.price_recorder.instruments import Instrument, RecordingSet
    from src.price_recorder.recorder import PriceRecorder
    from src.price_recorder.settings import RecorderSettings

    number = 0
    while number < count:
        life = a_life(draw, PLOTS[number % len(PLOTS)])

        async def lived():
            loop = asyncio.get_running_loop()
            now = lambda: round((loop.time() - Hurried.BEGUN) * 1000)  # noqa: E731
            with lines_of("src.price_recorder.recorder", OF_INSTRUMENTS, at=now) as diary:
                around = Around(life, now, diary)
                settings = RecorderSettings.from_config(Wanted(life["settings"]))
                kept = RecordingSet(settings.max_instruments, today=lambda: datetime.datetime.fromtimestamp(around.clock(), pytz.timezone(settings.timezone)).date())
                kept.set_underlyings([Instrument(**life["pool"][at]) for at in life["underlyings"]])
                around.recorder = recorder = PriceRecorder(
                    settings=settings, recording_set=kept, history=around, stream=around, discover=around.discover, notify=around.tells, clock=around.clock)
                quotes = [asyncio.create_task(around.runs(train)) for train in life["trains"]]
                running = asyncio.create_task(recorder.run())
                await asyncio.sleep(life["lasts"] / 1000)
                recorder.stop()
                await running
                around.note("stopped")
                for one in quotes:
                    one.cancel()
                await asyncio.gather(*quotes, return_exceptions=True)
            return around

        with contextlib.closing(Steady()) as loop:
            around = loop.run_until_complete(lived())
        if "Refresh of the instruments failed" in json.dumps(around.diary):
            # Python puts the month's tables off then, and the Go does not (internal/recorder/corrected_test.go): another life.
            continue
        number += 1
        written = around.written
        # What is written is long: each forty lines of it by what they come to.
        come_to = [hashlib.sha256("\n".join(written[at:at + 40]).encode()).hexdigest()[:16] for at in range(0, len(written), 40)]
        yield life | {"settings": json.dumps(life["settings"]), "shapes": [json.dumps(one) for one in life["shapes"]], "plot": PLOTS[(number - 1) % len(PLOTS)],
                      "diary": around.diary, "written": [len(written), *come_to], "describes": around.describes, "described": dict(sorted(around.described.items()))}
