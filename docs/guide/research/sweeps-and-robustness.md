# Sweeps and robustness

Try several values of a setting without fooling yourself, and find out whether a good result would survive real life.

<!-- pages: /backtests/*/sizes, /backtests/*/twins -->

Trying twenty values and keeping the best one always gives a fine total. Most of the time it has only learnt the past by
heart. This page is about the tests that tell a setting that works from one that was lucky.

## Sweep a setting

A **sweep** trades the same days and the same signals with several values of one or two settings, each combination with its
own account.

1. Open **New backtest**, or **Run again with changes** on a run you know.
2. In **Settings**, tick **Try several values (a sweep)**.
3. For **Axis 1**, choose **A setting** or **An input of the script**, then **Which** one, then type its
   **Values, separated by commas**: `-10, -15, -20, -25` for a stop-loss.
4. **Add an axis** if a second setting goes with the first. There are two axes at most, 12 values on each, and 64
   combinations.
5. Keep **Days held out** at **the last 30 %**. Choose a **Walk-forward** if the period is long enough.
6. **Start the sweep**.

> [!TIP]
> Few values, far apart, around something you have a reason to doubt. Sixty-four combinations of two settings picked at
> random will always hold a winner, and it will mean nothing.

A sweep is not set against random entries. Press a combination to choose it, then **Make it a run of its own**: that run
has them.

## Read a sweep

**The combinations** shows a table coloured by the figure you choose, on the days you choose. A value may only be picked on
the **Days to choose on**. The last days had no say in it: look at them next, under **Days held out**.

The verdict of a sweep looks at its days and its code like that of any run, then asks four questions of its own:

| Check | It passes when | Why it matters |
| --- | --- | --- |
| Holds on days held out | The best combination stays in the better half on the days held out | One that falls there had learnt the first days |
| Its best stands on a plateau | The median of its neighbours is at least half of what it made | If −15 % wins and −14 % loses, it was luck |
| Little chance of overfitting | The probability that the best was fitted is 0.5 at most. It takes 8 days | It splits the days in two again and again, and looks where the best of one half ends in the other |
| Its Sharpe ratio, deflated | It is 95 % likely to be real. It takes 20 days to choose on | It counts how many combinations were tried before this one won |

The first one looks at ranks alone. Read what the best combination made on the days held out: it can be in the better half
and still lose money.

**Would choosing have worked** says more of them. **Walk-forward** is the closest to real life: it chooses the best
combination on, say, 20 days, keeps it for the 5 days after, chooses again, and adds up only those days after. If that total
is poor, choosing in this way would not have worked, however good the table looks.

Take the middle of a plateau rather than its highest point.

## Stress it

A backtest fills its orders on time and at a fair price. Saxo may do worse. Under **Later and dearer fills**, on a run's
page:

- **Stress this run** trades it again with each order filled up to 15 seconds later and up to 0.05 € a turbo dearer, in
  sixteen combinations. The first step, two seconds and one cent, must leave it above zero: a result that dies there lives
  on its own fills.
- **Move its fills at random** moves each price by up to 0.1, 0.3 and 0.5 %, either way, four times each. It shows how much
  of the total is the luck of its fills.

A strategy that makes many small gains suffers most.

## Try other bar sizes

Entries that work on bars of 60 ticks and on no other size deserve doubt. **On other bar sizes**, in the menu of a run's
page, opens **Bar sizes**: **Try other sizes** makes the same run again on smaller and larger bars, six sizes in all at
most, and sets them side by side.

The page looks at the edge of the entries first, since it owes nothing to the exits. Then it asks whether the best size
would have been chosen on the earlier days, and whether the sizes take the same trades. A length of 20 bars covers less time
on smaller bars: the script's inputs are not adapted for you.

## With and without a rule

A backtest can trade by two rules that WATA does not have:

- **Exits in two parts**: sell a first share of the turbos at a first target, and let the rest run with a stop of its own.
- **Entries with a limit**: refuse to pay more than a price, wait for it a while, then give up or buy at the market.

Under **With and without**, on a run's page, **Sell in two parts…** or **Buy with a limit…** makes its twin: the same days,
the same signals, that one rule more. **Side by side** then shows what the rule changed, trade by trade and day by day, and
whether the difference is more than chance.

> [!NOTE]
> You cannot switch these rules on in WATA. A run made with one of them says what the rule is worth, and cannot be a rule's
> reference. WATA has never sent Saxo a limit on a turbo, so how one is filled is a model.

## Check the made-up turbos

Turbos [made up from the index](start-a-backtest.md#recorded-turbos-or-made-up-ones) open years of days, at the cost of a
model. Before you believe one of those runs:

1. Open a finished run on **recorded** turbos, of the same strategy.
2. Choose **Check the turbo model**. WATA makes the same run again on made-up turbos, for the same signals on the same days.
3. Compare the trades of both. The closer their results, the more a long history on made-up turbos can be trusted.

The check **Made-up turbos checked**, on a run with made-up turbos, stays open until you have done this once. It then passes
for every such run, whatever the comparison showed: read its figures yourself.

## In which order

1. A run with your live settings, [read](read-a-result.md) in full.
2. If its entries beat chance, one sweep of the exits, with days held out.
3. A run of the value you keep, on all the days.
4. Its stress.
5. Other bar sizes, if the strategy depends on them.
6. [Paper trading](paper-trading.md): days that no test has seen yet.

The verdict of the run at step 3 does not know how many values you tried before it, and its days include those you chose on:
it looks better than it is.

Every try makes the next good result less surprising. To keep count of them, and to write down what you were looking for
before you find it, open an [experiment](experiments.md).
