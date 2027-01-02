# From a signal to an order

What happens to a signal, second by second, what makes WATA refuse one, and how to find out why.

<!-- pages: /signals, /config/signals -->

A signal says "long", "short" or "close", for an index. WATA takes it once, checks it, sells what stands against it, then
buys. The whole way usually takes about a second.

## Where signals come from

| Source | How it reaches WATA |
| --- | --- |
| [A signal rule](../signals/signal-rules.md) | WATA runs your script on live prices and raises the signal itself |
| TradingView | One of its alerts calls WATA's address |
| The close of the day | WATA sends it at the time you set |
| You | **Send a signal**, on the page **Signals received** |

Each index listens to a single source, rules or TradingView. **Where each index's signals come from**, in **Configuration**
under **Signals**, chooses which. With the two at once, each would close the positions of the other.

The web server keeps the newest signal of each index, and the trader takes it at once. A signal replaced by a newer one
before the trader has read it is never traded.

## What the trader does with it

1. **It checks the signal**, against the list below. The first check that fails ends it.
2. **It sells what is held** the other way. The order that follows is paid with the proceeds.
3. **It takes a turbo** from the [watchlist](watchlist.md), and reads the account's cash.
4. **It sizes the order**, then sends it at the market price.
5. **It waits for the position** to appear at Saxo, writes it down, and tells you on Telegram.

From there the position monitor watches the position. See [Exits](exits.md).

WATA holds one direction at a time, whatever the index: a short on one index sells the long held on another, and a second
long is refused.

With **Cash kept aside** above 0, the order of things changes: the trader buys first, then sells what was held.

## What refuses an entry

They are asked in this order:

| Check | The entry is refused when | Where to set it |
| --- | --- | --- |
| Age | The signal is older than **Oldest signal taken**, one hour as installed | Signals |
| Hours | The market is closed, or the day is about to end | [Market hours and calendar](market-hours.md) |
| US releases | One is near, if you ask for it | [Market hours and calendar](market-hours.md#stay-out-of-us-releases) |
| Index | It is not one of **Indices traded** | Signals |
| Pause | New entries are paused, by you or by a guard | [Pause and protections](protections.md) |
| Saxo's login | Saxo refuses to renew it | [Connect Saxo](../start/connect-saxo.md) |
| Same side | A position is already open the same way, on any index | |
| Day's result | It is past your target for entries, or past the day's loss | [Pause and protections](protections.md#limits-of-the-day) |
| After a loss | The pause after a losing trade is not over | [Pause and protections](protections.md#limits-of-the-day) |
| Trades of the day | You have made as many as you allow | [Pause and protections](protections.md#limits-of-the-day) |
| Losing streak | The day lost too many times in a row, or fell too far | [Pause and protections](protections.md#limits-of-the-day) |
| Confidence | It is under the least you accept | [Turbo and size](turbo-and-size.md#size-by-the-hour-or-by-confidence) |

A refusal is written in the journal, not sent to Telegram: a day can have many.

> [!IMPORTANT]
> A refused signal can still sell. If you hold a long and a short is refused because of the hours, WATA sells the long: your
> strategy has turned. [When a signal closes a position](exits.md#when-a-signal-closes-a-position) says when it does.

A signal that passes can still buy nothing: no turbo in your price range, not enough cash, or an order refused by Saxo. It
is then said to have **failed**, and Telegram tells you why.

## Find out what became of a signal

1. Open **Signals received**. The latest signal of each index is at the top, with what WATA did. **Signal journal** lists all that
   the trader decided, the newest first, with its reason.
2. Choose the signal's time to open its own page.

That page follows the signal from the bar that raised it to the position it opened, each step at its moment: raised,
received, sent to Saxo, accepted, filled. It leads to the rule, the order and the position.

![A signal's page: received 80 ms after its bar closed, its order sent 450 ms later and accepted by Saxo in 218 ms, its position seen 1.1 s after the bar. Each moment follows, with its time.](../pictures/signal-path.webp)

**Entry signals, stage by stage**, under the journal, counts them: how many were decided, how many passed the checks, how
many bought.

| Outcome | What it means |
| --- | --- |
| **Executed** | It bought |
| **Positions closed** | It asked to sell, and WATA sold |
| **Refused** | A check stopped it |
| **Failed** | It passed the checks, then something went wrong. Most often, nothing was bought |
| **Nothing to do** | It asked to sell, and nothing was held. After a restart of the trader: it was too old, or traded already |

> [!WARNING]
> **Failed** doesn't always mean that nothing was bought: an order may have gone without its position being seen, or a sale
> may have failed. Read the reason, and look at Saxo, before you send the signal again.

When it sees no position after about ten seconds, WATA asks Saxo to take the order back. In **Orders**, the order's row
opens on what Saxo answered, under **Cancellation**.

## Send a signal yourself

To buy or sell a turbo by hand, open **Signals received**. Under **Send a signal**, choose what to do and on which index, then
**Review and send**, and slide. The trader treats it as any other: the same checks apply, and an entry closes what is held
the other way.

> [!CAUTION]
> **Open long** and **Open short** buy with your account's money. To see how a rule behaves without risk, leave it
> [in shadow](../signals/signal-rules.md#try-it-before-it-trades).

## When it doesn't work

- **A signal is in no list.** Look at the top of the page **Signals received**: an index set to WATA's own rules ignores
  TradingView's alerts, and says how many it ignored. The journal only has what the trader read.
- **Everything is refused.** The dashboard's **Next entry** lists what blocks entries now.
- **The signal is too old.** It took more than **Oldest signal taken** to arrive. After a restart of the trader, only a
  signal received in the last ten seconds is still taken.
