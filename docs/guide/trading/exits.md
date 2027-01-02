# Exits

Why WATA sells a position, which reason comes first, and how to set each of them.

<!-- pages: /exits, /config/exits -->

WATA sells a position whole, at the market price, as soon as one of these is true:

| Reason | When | Where to set it, in Configuration |
| --- | --- | --- |
| Stop-loss | The position's result falls to the level | Exits |
| Take-profit | Its result reaches the level | Exits |
| Trailing stop | It gained enough, then gave part of it back | Exits |
| The day's target | The day's result, this position included, reaches the target | Day targets and limits |
| The close of the day | At the time you set | Market hours and calendar |
| A US release | Some minutes before it, if you ask for it | Market hours and calendar |
| A signal | One the other way, or one that asks to close | Signals, and Exits for a refused one |
| You | You choose **Close** on the position | |

Two services do it. The **position monitor** watches the prices, and sells for every reason here but two: on a signal and at
the close of the day, the **trader** sells, then the position monitor takes over what is left.

WATA only sells what it bought. A position you bought yourself at Saxo is left alone: no level, no close of the day.

## What a percentage means

A result is counted on **the price paid for the turbo**, not on the index and not on your account.

A turbo bought at €10.00 with a stop-loss at −15% is sold once it is worth €8.50 or less. With a take-profit at 60%, it is
sold from €16.00.

A turbo is bought at Saxo's asking price and judged on the price Saxo would buy it back at. A position therefore starts a
little under zero, by the spread.

## Which reason comes first

On each price, the position monitor asks in this order and stops at the first yes:

1. the stop-loss
2. the take-profit
3. the trailing stop
4. the day's target

That reason is the one written beside the trade, on Telegram and in the console.

A price seldom crosses two levels at once: the level it meets first is the one that sells.
**For a gain, that is usually the day's target.** WATA is installed with a target of 1.7% and a take-profit at 60%. On a
day that starts at zero, a position is therefore sold at about +1.7%, long before the take-profit. To let a gain run, raise
the day's target first.

You need not work it out: on the dashboard, the card of an open position says
[the two results one of which sells it](dashboard.md#follow-what-is-open), with its price and its reason.

## Set the stop-loss and the take-profit

1. Open **Configuration**, then **Exits**.
2. Change **Stop-loss** or **Take-profit**.
3. Choose **Review and save**: the page shows what changes and which services must start again to read it.
4. Save. Once the market is closed and nothing is held, restart those services from the same page. Before that the console
   holds the restart back, because no exit is decided while the position monitor starts again.

> [!NOTE]
> A stop-loss is written with its minus sign: −15 for a loss of 15%. WATA refuses one at zero or above, and a take-profit
> at zero or under.

The new levels apply to the positions already held too: one that is past a new stop-loss is sold on the first price after
the restart. Until then, the position's card shows the levels that the position monitor started with, the ones it sells by,
and says that others were saved since.

![The settings Stop-loss, at −15%, and Take-profit, at 60%, each with the services that read it and a button that says what it changes.](../pictures/exits-settings.webp)

Test a level before you trust it: a [sweep](../research/sweeps-and-robustness.md) plays the same days with several values
side by side.

## Protect a gain with the trailing stop

WATA is installed with it off. The switch **Trailing stop** turns it on. It takes two numbers:

- **Trailing stop arms at**: the best result from which it watches the position. Keep it under the day's target.
- **Trailing stop sells after giving back**: how many points the result may fall from its best.

At the day's target or above it, the target sells first on a day that starts at zero, whatever the order's size: a small one
counts as much as a whole one in the day's result. The trailing stop then acts only on a day already at a loss. The console
says so before you save such a setting.

With 5% and 8 points, and a day's target high enough to let it run, a position whose best was +20% is sold at +12%. One
whose best was only +5% is sold at −3%:

![Two positions under the same trailing stop. The first rises to +20% and is sold at +12%. The second rises to +5% and is sold at −3%.](../pictures/trailing-stop.svg)

> [!TIP]
> For the stop to stand above the price you paid, set the second number below the first. In a fast market the sale can still
> end lower.

## Sell at a target for the day

The day's target sells a position once the day, this position included, is good enough. Results are multiplied, as if each
trade had used the whole account: after a trade closed at +1%, an open position at +0.7% makes a day of +1.71%, which
reaches a target of 1.7%.

The target sells, it does not stop WATA from buying again. Another setting does, **No entry above this day's result**. Keep
it under the target: otherwise a position bought after the target can be sold again almost at once.

Both are on the page **Day targets and limits**, with the losses at which WATA stops buying for the day.

> [!NOTE]
> A target of 0 does not switch it off: positions are then sold as soon as the day is not at a loss. To do without a target,
> set 100.

## Why a sale can end below the stop-loss

Saxo sends a new price for a turbo about every 30 seconds. Two things follow:

- **A position is not sold the moment it reaches a level.** WATA sees the stop-loss on the next price Saxo sends, and the
  order is filled at the price of that moment. In a fast market the price goes through the stop-loss, and the sale can end
  several points below it: far more when Saxo stops quoting the turbo for minutes.
- **A position just bought waits for a new price.** The price standing at the purchase may be older than the purchase, so no
  result is judged on it. The close of the day and the sale before a US release do not wait.

### Judge positions between two prices

If the [Capital.com feed](../signals/recorded-prices.md#record-capitalcom) runs, WATA can estimate a turbo's price from the
index between two of Saxo's prices, and judge every level on it each second. The setting is
**Judge positions on the index between Saxo's quotes**, off unless you switch it on.

It works while WATA trades a single index. Without a fresh price of that index, or once Saxo's last price is more than 90
seconds old, nothing is estimated and the position monitor waits for Saxo, as when the setting is off.

## Nothing is kept overnight

At **Close of the day**, every position still open is sold. If one is left a minute later, the position monitor sells it,
and keeps trying until Saxo no longer lists it. On a day when the US market closes early, the sale comes as long before that
close as **Close of the day** is before **Trading ends at**.

### Sell before a US release

A US release (an interest rate, an inflation figure) can move the index sharply within seconds, and Saxo may then stop
quoting a turbo for minutes: nothing can be sold meanwhile. To hold nothing through it, in **Market hours and calendar**:

1. Switch on **No entry around US releases**. It also stops WATA from buying around them.
2. Set **Sell what is held, from before** to a number of minutes. At 0, positions are kept.
3. Under **Releases**, choose which ones count.

## When a signal closes a position

- **A signal the other way** sells the position, then buys the new one. With **Cash kept aside** above 0, it buys first.
- **A signal the other way that WATA refuses**, because of the hours or a limit for example, still sells the position. You
  can switch this off with **Sell the position a refused entry turned against**. A signal that is itself in doubt sells
  nothing: one too old, under the confidence you ask for, or for an index WATA does not trade.
- **A signal to close** sells every open position, or only the longs or the shorts when it says so.

## Sell a position yourself

On the **Dashboard** or in **Positions**, choose **Close** beside the position, then slide to confirm. The position monitor
sells it right away, and the result shows on the page and on Telegram. If it has not taken the request within a minute, the
request is dropped and you keep the position.

The next signal can buy again at once. To stay out, tick **Also pause new entries** before you slide: the sale leaves first,
then new entries are [paused](protections.md#pause-new-entries) until you resume them.

To sell everything at once, or when the position monitor is down, open **Signals received**, then under **Send a signal**
choose **Close all positions**: the trader sells them itself. You can also sell at Saxo, and WATA records it.

## When a sale does not go through

Saxo may stop quoting a turbo, or refuse a sale. WATA keeps trying: after 1, 2, 4 and 8 seconds, then every 15 seconds,
every minute after ten minutes and every five minutes after an hour. It stops only when Saxo no longer lists the position.
Telegram tells you, less often as time goes on.

WATA sells at the market's price, never with a limit. If Saxo answers that it takes only limit orders on that turbo, as may
happen when the market jumps, no try goes through until that ends: sell it at Saxo yourself, with a limit.

## What no exit protects you from

> [!CAUTION]
> The levels above live in WATA, not at Saxo. While WATA is stopped, or its server is down, nothing sells.

- **A knock-out.** When the index touches the turbo's barrier, the turbo ends and Saxo closes it. No stop-loss acts before
  that if the price jumps.
- **A login that Saxo asks for again.** Nothing is bought or sold until you sign in. [Telegram](../operating/telegram.md)
  tells you: open **System**, then **Saxo connection**.
- **A server that stops.** An outside watcher can warn you: enter its address in **Configuration**, **Credentials**, then
  restart the position monitor.
- **Stop placed at Saxo.** This setting asks Saxo to hold a stop order for each new position. It has never been tried
  against Saxo: do not count on it.

## See how your trades ended

**Exits**, under **Results** in the menu, sorts your closed trades in two ways: how they ended, then what they were bought
on. Read three things of how they ended:

- **Given back**, at the top: the average distance between a trade's best result and its close. A large one is a reason to
  try a trailing stop in a [backtest](../research/start-a-backtest.md).
- **By exit**: which reason earns and which one costs. A signal and the close of the day share a line,
  **Signal or end of day**. **Closed at Saxo** is what WATA did not sell: a knock-out, or a sale you made there.
- **By what decided the exit**: whether Saxo's price or the estimate on the index closed the trade.

**What they were bought on** says at which hours, on which signals and with which turbos you win. It is about your entries,
not about your exits.
