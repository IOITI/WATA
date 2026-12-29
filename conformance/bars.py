"""The bars of ten seconds that quotes should become: reckoned from all of them at once, once everything is told."""

from datetime import datetime, timezone

SECONDS, SILENCE = 10, 30


def reckoned(told: list[tuple], begins: float, ends: float) -> tuple[list[tuple], list[tuple]]:
    """
    The bars to keep of the tens of seconds from the one of ``begins`` to the one before that of ``ends``, and what to say of
    each of these. ``told`` is when, of which instrument, and its quote (its bid, its ask, by how many minutes it is late) or
    None: it has none any more.

    A quote holds until the next one. So a bar opens on the one that stood as its ten seconds began, and an instrument whose
    quote did not move has a bar too, but where nothing at all was told in the thirty seconds before their end.
    """
    told = sorted(told, key=lambda one: one[0])
    bars, coverage = [], []
    for start in range(int(begins // SECONDS) * SECONDS, int(ends // SECONDS) * SECONDS, SECONDS):
        moment, end = datetime.fromtimestamp(start, timezone.utc), start + SECONDS
        inside = [(instrument, quote) for at, instrument, quote in told if start <= at < end]
        stood = {instrument: quote for at, instrument, quote in told if at < start}
        stand = {**stood, **dict(inside)}
        heard = any(end - SILENCE <= at < end for at, *_ in told)
        made = []
        for instrument in sorted(stand):
            if bar := _bar(stood.get(instrument), [quote for one, quote in inside if one == instrument], heard):
                made.append((moment, instrument, *bar))
        bars += made
        coverage.append((moment, heard, sum(quote is not None for quote in stand.values()), len(made)))
    return bars, coverage


def _bar(stood: tuple | None, then: list[tuple | None], heard: bool) -> tuple | None:
    """The bar of one instrument: of the quote that stood, and of those told in its ten seconds."""
    changes = [quote for before, quote in zip([stood, *then], then) if quote != before]
    quotes = [quote for quote in [stood, *changes] if quote]
    if not quotes or not (changes or heard):
        return None
    bids, asks = [quote[0] for quote in quotes], [quote[1] for quote in quotes]
    return (bids[0], max(bids), min(bids), bids[-1], asks[0], max(asks), min(asks), asks[-1], sum(quote is not None for quote in changes), quotes[-1][2])
