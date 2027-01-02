# The dashboard

What WATA made today, what it holds, and whether it would take the next signal.

<!-- pages: / -->

The dashboard is the page to keep open during a session. It is read again every five seconds, and says so when the server
stops answering.

![The dashboard during a session: the day's result, its performance against the target, the trades made, whether the next signal would be bought, and the open position with its result, the levels at which WATA sells it and its chart.](../pictures/dashboard.webp)

## The day in four figures

| Tile | What it says |
| --- | --- |
| **Day profit and loss** | In euros, on the trades closed today, with the days before it as bars, up for a gain and down for a loss |
| **Day performance** | The same trades, multiplied as if each had used the whole account |
| **Trades today** | The positions opened today, against the limit you set |
| **Next entry** | Whether WATA would buy now if a signal came |

An open position counts in the two first figures once it is sold. Until then, **If sold now** says what the day would be with
it: the result that WATA compares with the day's target. It is left out while a position has no price of the last minute. The
bar below goes from zero to that target, or to the day's loss limit.

The two results can differ. A trade that used half of the account weighs half as much in euros, and as much as any other in
the performance. The limits of the day are judged on the performance.

> [!NOTE]
> A day begins and ends at midnight UTC, which is 1 or 2 a.m. in Paris. A US session is always within one day.

## Will the next signal be traded?

**Next entry** reads **Open** or **Blocked**. When it is blocked, it lists every reason, not only the first: the hours, a
holiday, a pause, a limit of the day, Saxo's login.
[From a signal to an order](from-signal-to-order.md#what-refuses-an-entry) explains each.

Open does not promise a purchase: the trader may still find no turbo in your price range, or Saxo may refuse the order.

## Follow what is open

**Open positions** has a card for each position held:

- **What it makes**: its result and its profit or loss in euros, at the last price the position monitor saw. They turn grey
  once that price is more than a minute old.
- **Where WATA sells it**: **Sold at** gives the two results one of which sells it, the lower and the higher, each with its
  price and its reason. Under them are the time at which it is sold whatever its price, and the distance of the index from
  the knock-out. **Every exit** lists them one by one, with those that another comes before, and the stop placed at Saxo if
  you asked for one.
- **Its chart**: the turbo's price since a little before the purchase, with the price paid and the two levels, and the index
  below. It needs the turbo's [recorded prices](../signals/recorded-prices.md#record-saxos-turbos). Without them, a line draws
  the result from the moment you opened the page, over fifteen minutes at most.
- **Close**, which [sells it now](exits.md#sell-a-position-yourself).

On a phone the positions come first, before the four figures.

> [!NOTE]
> The two levels move with the day: the day's target sells at a lower result once the trades closed today have won, and at a
> higher one once they have lost. The distance from the knock-out is counted on Capital.com's price of the index, which
> differs a little from Saxo's.

## See what happened today

**Today** lists the day's signals, the newest first: what WATA did with each, why, and the trade it gave. Choose a signal's
time to [follow it step by step](from-signal-to-order.md#find-out-what-became-of-a-signal), or its trade to read the
position.

Above them are two lines:

- **Session**: what today's session of the index looks like so far, once WATA has recorded a few. It only describes: no rule
  of WATA reads it. See [Market days](../research/market-days.md#what-today-looks-like).
- **Next day off**: the next day when the US market is closed or closes early, or that you closed yourself.

**Services that need a look** comes above it while a part of WATA is down or has something to say.
[System](../operating/day-to-day.md#read-the-system-page) lists them all.

## Hold back new entries

**Pause new entries**, at the top of the page, stops WATA from buying and changes nothing else: what is held is watched and
sold as usual. See [Pause and protections](protections.md).

## From any other page

The bar at the top is the same everywhere (on a phone, it is the one at the foot of the screen):

- **What must not be missed**: Saxo's login to renew, a service down, a restart to make.
- **The live position**, or whether an entry would be taken. It opens on the positions, with **Close**.
- **The search** (`Ctrl+K`, or `⌘K` on a Mac), which goes to a page, a position, a rule or a backtest.
- **The documentation** of the page you are on.
- **The bell**, with what happened while the page was open.

The menu marks the pages that wait for you: a pause, a service down, a sale that Saxo refuses.
