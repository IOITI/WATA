# The dashboard

What WATA made today, what it holds, and whether it would take the next signal.

<!-- pages: / -->

The dashboard is the page to keep open during a session. It is read again every five seconds, and says so when the server
stops answering.

![The dashboard during a session: the day's result, its performance against the target, the trades made, whether the next signal would be bought, and the open position with its live line.](../pictures/dashboard.webp)

## The day in four figures

| Tile | What it says |
| --- | --- |
| **Day profit and loss** | In euros, on the trades closed today, with the days before as a line |
| **Day performance** | The same trades, multiplied as if each had used the whole account, against the day's target or its loss limit |
| **Trades today** | The positions opened today, against the limit you set |
| **Next entry** | Whether WATA would buy now if a signal came |

An open position is in none of the first two: it counts once it is sold.

The two results can differ. A trade that used half of the account weighs half as much in euros, and as much as any other in
the performance. The limits of the day are judged on the performance.

> [!NOTE]
> A day begins and ends at midnight UTC, which is 1 or 2 a.m. in Paris. A US session is always within one day.

## Will the next signal be traded?

**Next entry** reads **Open** or **Blocked**. When it is blocked, it lists every reason, not only the first: the hours, a
holiday, a pause, a limit of the day, Saxo's login.
[From a signal to an order](from-signal-to-order.md#what-refuses-an-entry) explains each.

Open does not promise a purchase: the trader may still find no turbo in your price range, or Saxo may refuse the order.

Under it, the tile names the next day when the US market is closed or closes early, or that you closed yourself. Once WATA
has recorded a few sessions of the index, it also says what today's looks like so far. That only describes: no rule of WATA
reads it.

## Follow what is open

**Open positions** shows each one as the position monitor last saw it: its result, its profit or loss in euros, Saxo's
buying price, and the best result it reached. A line draws it from the moment you opened the page, over fifteen minutes at
most. Choose **Close** to [sell a position now](exits.md#sell-a-position-yourself).

**Latest signals** has the newest signal of each index. **Services** has the state of each part of WATA, as **System** does.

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
