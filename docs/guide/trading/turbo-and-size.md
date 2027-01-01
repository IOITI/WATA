# Turbo and size

Which turbo WATA buys among those Saxo offers, how many of them, and how to risk less.

<!-- pages: /config/sizing -->

## Which turbo it buys

Saxo offers dozens of turbos on the same index. They differ by their knock-out level, and so by their price: the nearer the
level is to the index, the cheaper the turbo, and the more it moves. For each purchase, WATA:

1. takes the twenty turbos whose level is the nearest to the index
2. leaves out those that Saxo does not quote now, or quotes late
3. keeps those whose price is in your range, and whose spread is not too wide if you set a limit
4. buys the cheapest of them

**So the lower end of your price range sets your leverage.** Say the index is at 20,000 and a turbo is worth a hundredth of
the points between the index and its level:

| Turbo's price | Points to its knock-out | When the index moves by 0.5 % (100 points) |
| --- | --- | --- |
| €4 | 400 | 25 % |
| €8 | 800 | 12.5 % |
| €15 | 1,500 | 6.7 % |

The cheap one gains and loses the most, and is knocked out first.

### Change the price range

In **Configuration**, under **Size and turbo**, set **Turbo's price from** and **Turbo's price up to**. WATA is installed
with 4 and 15 euros. If no turbo is in the range when a signal comes, nothing is bought and Telegram says so: a narrow range
misses trades.

As for every setting of this page, save, then restart the services the console names, with the market closed and nothing
held. Until then, WATA trades with the old values.

**Widest spread bought** leaves out the turbos that cost too much to enter. The spread weighs most on cheap turbos: 4 cents
are 1 % of a €4 turbo, and 0.4 % of a €10 one. There is no limit until you set one.

> [!IMPORTANT]
> A stop-loss is a share of the turbo's price. At −15 %, a €4 turbo is sold after the index moves by 60 points, a €15 one
> after 225. Change the range and the stop-loss together, and try them in a backtest first.

## How many it buys

The number of turbos is what your cash pays for, less one:

> cash at Saxo × **Share of the account used** × the scales below, divided by the turbo's price, less
> **Turbos left out of each order**

With €1,000 at Saxo, the whole account used and a turbo at €8, that is 124 turbos, for €992.

**WATA is installed to use the whole account on each trade.** To risk less, lower **Share of the account used**: at 25 %,
the same signal buys 30 turbos, and a stop at −15 % costs about 4 % of the account rather than 15 %.

> [!NOTE]
> The performance of a day counts each trade as the whole account, whatever share it used. At 25 %, a day shown at −10 %
> lost about 2.5 % of your account.

### Keep some cash aside

**Cash kept aside** is taken off the share above. It also lets WATA buy the new turbo before it sells the old one, when a
signal turns the other way. That purchase is sized on the cash left at that moment, so it is much smaller than the one it
replaces. With 10 % kept aside, the first order uses 90 % of the account and the one that turns it 9 %; with 50 %, half of
it, then a quarter.

### Size by the hour or by confidence

**Size by time of day** gives each part of the day its own share. WATA is installed with it on: the whole size in the
morning, half of it from 14:30 to 16:00 around the US opening, three quarters after. Change the hours under
**Periods of the day**. Outside them, the size is whole.

**Size by the signal's confidence** does the same with the confidence a signal carries, a number that a TradingView alert, a
signal rule or a signal you send may give. It is on too: the whole size at 0.8 and above, three quarters at 0.5 and above,
half below. Under 0.3, the **Lowest confidence taken**, the signal is refused. A signal that says nothing of its confidence
is taken whole.

The two multiply: half for the hour and half for the confidence make a quarter.

### Keep a day within the loss you allow

**Size orders to the day's loss** makes each order small enough that its stop-loss does not take the day past the loss you
allow. It is off when WATA is installed. [Pause and protections](protections.md#limits-of-the-day) explains it.

## When Saxo refuses an order for funds

WATA sizes an order on the last price Saxo sent, often 30 seconds old, sometimes more. If the turbo costs more by the time
the order arrives, the cash no longer pays for it, and Saxo refuses it. WATA then sends a smaller one, sized 4 % above that
price, then 8 %. If one of them goes through, its message on Telegram has a part **Refused for funds**.

To see it less often, leave some room: 95 % in **Share of the account used**.

## Try before you change

A backtest plays past days again with other settings, and leaves WATA as it is. Compare a few values side by side before you
change what trades your money. See [Try it before it trades](../signals/signal-rules.md#try-it-before-it-trades).
