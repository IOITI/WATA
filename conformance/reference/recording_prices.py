"""What ``internal/recorder`` must answer: the turbos recorded, their volumes, and the recorder from its start to its stop."""

import asyncio
import contextlib
import datetime
import json

from conformance.reference import answers
from conformance.reference.finding import EXCHANGE, TYPES, a_failure, a_market
from conformance.reference.saxo import ACCOUNT, lines_of

RECORDER = "internal/recorder"
OF_INSTRUMENTS = "src.price_recorder.instruments"
UNDERLYINGS = ("1909050", 1909050, " 4910 ", 4910, "+7", "no number", "", None, "4910.0")
NAMES = ("us100", "ger40", "fra40")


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
        for uic in (1909050, 4910, 7):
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


@answers(RECORDER, "sets", count=40)
def sets(draw, count):
    """What is recorded, search after search and day after day."""
    from src.price_recorder import instruments

    def some(role, most):
        return [instruments.Instrument(uic=draw.randint(1, 30), asset_type=draw.choice(TYPES[:2]), role=role, symbol=draw.choice("abcd")) for _ in range(draw.randint(0, most))]

    for _ in range(count):
        day = [datetime.date(2026, 12, 18)]
        most, fixed = draw.choice((3, 8, 150)), some("underlying", 3)
        steps = []
        with lines_of(OF_INSTRUMENTS) as lines:
            kept = instruments.RecordingSet(most, today=lambda: day[0])
            kept.set_underlyings(fixed)
            for number in range(draw.choice((2, 5))):
                day[0] += datetime.timedelta(days=draw.random() < 0.25)
                began, found = kept.start_new_day_if_needed(), some("turbo", draw.choice((3, 12)))
                at = 1_797_000_000 + draw.choice((number, number // 2)) * 300
                added = kept.add_turbos(found, datetime.datetime.fromtimestamp(at, datetime.timezone.utc))
                fields = draw.choice((("Quote",), ("Quote", "PriceInfoDetails")))
                steps.append({
                    "day": day[0].isoformat(), "began": began, "found": [an_instrument(one) for one in found], "at": at, "added": len(added), "count": len(kept),
                    "all": [an_instrument(one) for one in kept.instruments()], "fields": list(fields),
                    "wanted": [[one["reference_id"], one["asset_type"], one["uics"], one["field_groups"]] for one in kept.subscription_definitions(fields)],
                    "has": [[uic, kind, (uic, kind) in kept] for uic in range(1, 31) for kind in TYPES[:2] if draw.random() < 0.1]})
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
