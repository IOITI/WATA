# Your real trades

What WATA made with your money: the results, the daily report, the exits, and how fast it bought.

<!-- pages: /performance, /report, /timing -->

Four pages of the menu, under **Analysis**, read the trades that WATA really closed. Only **Performance** sets something
else beside them, a backtest and days on paper, to judge them by.

| Page | The question it answers |
| --- | --- |
| **Performance** | How much did I make, on which days, and is it still what I expected? |
| **Report** | How does this week, month or year compare with the others? |
| **Exits** | Did WATA sell too early, or too late? See [Exits](../trading/exits.md#see-how-your-trades-ended) |
| **Execution timing** | How long did WATA take to buy? |

## Two ways to count

A trade has two results, and they often disagree:

- **Profit and loss** is money: what the position made in euros, with the number of turbos really bought.
- **Performance** is what the turbo itself made, in percent, whatever the size. Several trades are applied one on the other,
  each counted as the whole stake.

Say that you buy for 100 € and win 10 %, then for 1,000 € and lose 3 %. In money you lost 20 €. In performance you made
+6.7 %. Money says what happened to your account. Performance says whether the strategy is any good.

A trade counts on the day it was closed.

## Performance

Choose the days at the top, then read from left to right: **Profit and loss**, **Win rate**, **Winning days**,
**Average trade**. A day leads to the trades closed on it: the best and the worst, in the tiles, and each line of **Days**.

- **Cumulative profit and loss** goes on from what was made before the days you chose.
- **Calendar** shows the same days by week. One colour repeated on a weekday is worth a look, and
  [Market days](../research/market-days.md) says what kind of days they were.
- **Long and short** tells whether only one direction earns. That is often the market of these months rather than your
  strategy.
- **Instruments** lists the turbos, one by one, each leading to its trades.

### Is it still working?

This part is at the foot of the page, because it does not follow the days chosen at the top. Its answer is also in a line
under the tiles.

**Edge Watch: broken, or just unlucky?** sets your real trades beside the backtest you chose as their reference. It is the
first thing to open in a bad week: see [Edge Watch](paper-trading.md#edge-watch-broken-or-just-unlucky). A live rule that
has a reference of its own is judged on its own page: its trades are not counted here.

Under it, **Paper days of the signals received** sets what you made beside what the same signals made on paper that day. A
lasting gap between the two comes from the execution (prices, delays, refused orders), or from what paper knows nothing of:
a pause, a position you closed by hand.

## Report

It holds the figures that [Telegram](../operating/telegram.md#the-daily-report) receives each evening at 22:00, in WATA's
time zone. **Today** comes first, long and short apart, with a link to its trades. **Day before** and **Day after** step
from one day to the next: on a keyboard, **P** and **N**. What follows is counted up to the day shown.

- **Recent periods**, **Weeks**, **Months** and **Years** sum the trades up in the same columns. **Compounded** is the
  performance; **Net profit** is the money.
- **Profit factor** is what the winning trades made, divided by what the losing ones lost. Under 1, you lose money.
- **Max drawdown** is the deepest fall of the performance from its high.
- **Average week** and **Average month** count those without a trade as 0 %.
- **Account value** is what Saxo said the account was worth, noted once a day with the report. Money you pay in or take out
  shows as a jump.

> [!CAUTION]
> **Milestones** says when the account would reach 100,000 € and more, if each week or month went on making the average
> performance of those before, with the whole account in each trade. It is arithmetic, not your account's own pace: after
> three good weeks it promises absurd dates, even to an account that loses money.

The amounts are yours to choose: **Milestones**, in **Configuration**, under **Reporting**.

## Execution timing

Your price is set when Saxo has your order. So **Typical purchase**, **Slow purchase** and **Slowest** stop there: half of
your orders, then nine in ten, reached Saxo sooner.

**The typical purchase** says where that time goes, step by step. **Purchases** says it of each one, in milliseconds.

| Step | What it waits for |
| --- | --- |
| **Size** | The share of the account to use is worked out |
| **Turbo** | The turbo is chosen |
| **Balance** | Saxo says how much there is to spend. It is asked with the turbo: only the wait left is counted |
| **Quantity** | The number of turbos is worked out |
| **Order** | Saxo takes the order. Your price is set |
| **Position** | Saxo shows the position |
| **Saving** | It is written in WATA's database |

| What you see | Where to look |
| --- | --- |
| **Turbo** is slow | The turbo was not kept ready, so Saxo had to be searched. See [The watchlist](../trading/watchlist.md) |
| **Balance** or **Order** is slow | Saxo took its time, or your server is far from it |
| The times are good, and the prices are not | Look at **What execution cost**, on the page [Orders](../trading/positions-and-orders.md) |

The time of a purchase leads to the orders of its day.

These times begin once WATA has decided to buy. What a signal took to arrive is on its own page, under
[Signals](../trading/from-signal-to-order.md).

## Take the figures with you

The page **Positions** exports the trades as a CSV file, with the filters you set: see
[Positions and orders](../trading/positions-and-orders.md).
