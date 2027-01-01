# Positions and orders

What WATA bought and sold, what it cost, and what Saxo answered to each order.

<!-- pages: /positions, /orders -->

A **position** is a turbo you hold, or held. An **order** is what WATA sent Saxo to buy or sell it. The two pages show the
same trades from these two sides.

## Look at your trades

**Positions** opens on what you hold now. **Now** is the live result of each position, beside the best and the worst it has
reached, and **Close** sells it. Open its row to read where WATA sells it, as
[the dashboard](dashboard.md#follow-what-is-open) does, over its chart.

**Closed** and **All** have every trade WATA made. Choose the days, search by name or number, sort by any column.
**Export CSV** saves what your filters leave, for a spreadsheet: 2,000 trades at most.

| Column | What it means |
| --- | --- |
| **Performance** | The result, in percent of the price paid |
| **Profit / loss** | The same in the turbo's currency, as Saxo counts it on the trade |
| **Best level** | The highest result reached while it was held |
| **Close reason** | What sold it: the stop-loss, the day's target, a signal… See [Exits](exits.md) |

The prices, the quantity and the worst level are columns too, hidden until you add them.

Open a row to see its story: the signal it came from, each order, each answer of Saxo. For a closed position whose turbo was
[recorded](../signals/recorded-prices.md#record-saxos-turbos), a chart shows its price every ten seconds, with the purchase,
the sale and the level that decided it.

## Look at the orders

**Orders** lists every order sent to Saxo, with what became of it. **Took** is the time from the moment it left until WATA
saw the position open, or closed.

An order that Saxo refused is a row too, **Refused by Saxo**. It groups the attempts made for one position, or one signal:
open it to read each answer.

### What a trade loses on the way

**What execution cost**, on the same page, measures what each closed trade lost between its signal and its fills, in points
of its result. It names the days it covers: with **All time** chosen, the last 92.

- **Signal to order**: how much dearer the turbo became before the order left.
- **Entry slippage**: how much more was paid than the price the order was sized on.
- **Exit slippage**: how much under the price that decided the sale it was sold.

These costs come on top of the spread, and all of them are already in **Performance**. A strategy that wins less than they
take loses money, however good its signals look. The first needs the turbo's recorded prices.

## When Saxo refuses a sale

WATA does not give up. It tries again after a second, then at growing intervals: every fifteen seconds, every minute after
ten minutes, every five minutes after an hour. The position is marked in red, Telegram tells you, and the menu shows
**refused** beside **Orders**.

> [!WARNING]
> While it lasts, the position is still open and can still lose. Open its row to read what Saxo answers. If it does not
> settle, sell it at Saxo yourself: WATA sees that it is gone.

## Trades made outside WATA

A position you buy yourself at Saxo is not WATA's: it is neither listed, nor watched, nor sold.

If you sell at Saxo a position that WATA bought, WATA notices it, records the sale with the price Saxo gives, and stops
watching it.

In the other direction, a position that WATA bought and could not write down, because it was interrupted for example, is
found again at Saxo by the position monitor and watched from then on. Telegram says so.

## When it doesn't work

- **The figures differ a little from Saxo's.** WATA counts the price paid and the price sold at. Saxo's statement adds its
  own costs and its rounding.
- **"Its turbo was not recorded"** in place of a chart. The price recorder was off, or did not follow that turbo.
- **A position shows no live value.** **waiting for the monitor** stays a few seconds after a purchase. If it lasts, look at
  the position monitor in **System**.
