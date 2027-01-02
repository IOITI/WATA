# The watchlist

The turbo WATA would buy at this very second, for each index and each direction, kept ready before a signal comes.

<!-- pages: /watchlist, /config/watchlist -->

To search for a turbo at Saxo takes a second or more, and a signal should not wait for it. The watchlist manager searches
beforehand: it keeps one long and one short ready for each index you trade, and follows their prices.

## Read the page

| Column | What it means |
| --- | --- |
| **Index** | The index, and the direction: each has a line for long and one for short |
| **Turbo** | The one that would be bought now. Its name holds its knock-out level |
| **Bid** and **Ask** | What Saxo buys it back at, and what it sells it at. The gap is the spread you pay |
| **Price seen** | How long ago Saxo last sent a price for the turbos followed |
| **Search refreshed** | How long ago they were searched. It is done again every five minutes |
| **State** | See below |

| State | What the trader does if a signal comes now |
| --- | --- |
| **Ready** | It buys this turbo |
| **Stale price** | It searches at Saxo itself: no price has come for more than five and a half minutes |
| **Nothing cached** | It searches at Saxo itself, and may find nothing either |

A turbo is chosen again at each new price, by [the rules of your settings](turbo-and-size.md#which-turbo-it-buys). It is
normal to see it change: when the index moves, another one becomes the cheapest in your range.

## Outside market hours

At night and at the weekend, Saxo sends no price. **Stale price** and **Nothing cached** are then normal, and end by
themselves when the market opens.

## When nothing is ready during the day

1. Look at the **State** in both directions. If only one is empty, no turbo of that side is in your price range now: widen
   it in **Configuration**, under **Size and turbo**.
2. If both are empty, open **System**. **Saxo connection** says when Saxo asks for a login. **Watchlist manager** only
   counts the searches that failed: its log says what Saxo answered.
3. If the page says that the watchlist manager did not answer, look at its log, then restart it from **System**. During the
   trading hours, tick **Restart anyway**: the trader searches at Saxo by itself meanwhile.

WATA goes on trading meanwhile: the trader searches at Saxo by itself, and buys a second or two later.

## Its settings

They are in **Configuration**, under **Watchlist manager**, and seldom need a change. They hold once the services that the
console names have started again.

- **Turbos looked for every**: five minutes. A shorter time follows the index more closely, and asks more of Saxo, which
  limits the requests of an account.
- **A turbo kept is old after**: past this time without a price, the trader does not trust it. **Accept an old turbo** makes
  it buy all the same: leave it off.
- **Directions kept**: leave out one if your signals never use it.
