# Read a result

What a backtest's figures mean, which to read first, and when not to believe them.

<!-- pages: /backtests/*, /backtests/compare -->

A backtest always gives a total, and a good total proves little. Try enough strategies on the same month, and one of them
makes money by luck. So the page of a run begins with whether it can be believed, and only then says what it made.

It has four parts: **The result**, **The evidence** for it, **Why** it came out so, and **The detail**. The list at the side
of the page leads to each of them, and the bar at its top on a smaller screen.

This one made a little money, and is still not to be believed:

![A run's page: the panel Can it be believed? answers not yet. Under it, +0.78 % in 70 trades, better than 87 % of the random runs, with a worst drawdown of −28.95 %.](../pictures/backtest.webp)

## Can it be believed?

The first panel of the run's page says whether you can trust this backtest, check by check. Each check leads to the part of
the page that says more.

| Check | It passes when |
| --- | --- |
| Enough trades and days | It made 30 trades or more, over 20 days or more, those without a trade included |
| Priced at recorded quotes | 10 % of its trades at most were priced without a fresh quote of Saxo's |
| Beats random entries | It did better than 95 % of the runs with entries at random |
| An edge in its entries | What the index did after its signals is too marked to be chance: a t of 2.6 or more, above 95 % of the random draws |
| Survives later and dearer fills | [Stressed](sweeps-and-robustness.md#stress-it), it still makes money with each order a step later and dearer |
| Made with today’s code | No release has changed how backtests trade since |

A few others show only where they apply: to a run of an [experiment](experiments.md), to made-up turbos, to a
[sweep](sweeps-and-robustness.md).

One check that fails is enough to say **Not to be believed yet**. An open check has no answer yet: you have not asked for
it, such as the stress, or there was too little to tell. In the lists of runs, the same answer reads **Passes**, **Fails**,
or the number of checks still open.

> [!IMPORTANT]
> A run that passes has nothing against it so far. It promises nothing: the days to come are never those of the run. Thirty
> trades show a direction; figures start to hold at about a hundred trades over sixty days.

## Does it beat chance

A strategy is worth something if it does better than chance. That is harder to see than it looks, because WATA's own rules
make a good part of any result: a stop cuts the losses, a target closes the good days. To tell what your entries add, WATA
trades the same days again with as many entries at random moments, long or short by the toss of a coin, on the same turbos
and under the same rules. Your script's own closes are not given to them: when it has some, a part of the difference may
come from there.

**Beats random** is the share of those runs that did worse than yours. Near 50 %, your entries have shown nothing. From
95 %, they count for something.

**Edge of the entries** asks the same thing another way. It looks at how the index moved in the 1 to 60 minutes after each
signal, taken or not, beside moments drawn at random in the same hours. No turbo, no stop and no limit of the day comes into
it.

Read the two together:

| Beats random | An edge | What to think |
| --- | --- | --- |
| Yes | Yes | The entries see something, and the exits keep a part of it |
| Yes | No | Be careful: a few trades or one good day may have made it all |
| No | Yes | The entries see something that the exits, or the cost of the turbos, give back. Work on [the exits](../trading/exits.md) |
| No | No | There is nothing there. Try another idea |

## The figures

| Figure | What it says |
| --- | --- |
| **In money** | What the account made, with the sizes it could really buy |
| **All days** | Every day one applied on the other, each trade counted as the whole stake. Under it, where the total falls with other days of the same kind |
| **Worst drawdown** | The deepest fall from a high, and what it took from the account |
| **Trades** | How many, the share that won, and on how many days |
| **Per trade** | The average, then the average win and the average loss |
| **Beats random** | See above |

**In money** and **All days** differ, because an order rarely uses the whole account: see
[Turbo and size](../trading/turbo-and-size.md). With **Size orders to the day's loss** on, the second tile reads
**All days, on the account**: it then counts what the account did.

Say that a run made +12 % in 48 trades, with “−3.00% to +26.00% with other days” under it. Drawn again from the same kind of
days, one total in twenty ends below −3 %. That run may well have been lucky.

## What it could lose

- **Risk, day by day** gives the worst days, and how long the account stayed under a former high.
- **The total with other days of the same kind** draws the run's days again, then says what is left without its best ones. A
  run that owes everything to two days is not a strategy.
- **Room for a stop and a target** says how far the winning trades fell before they won, and how high the losing ones had
  been. It tells whether your stop sells winners.
- **At this pace** draws the run's own days again over two years to come, 2,000 times, holidays left out. It gives a range
  of what the account would become, and the share of cases that end below the start. Its stakes grow with the account: give
  **Stake at most** the largest order you think Saxo would fill. It knows nothing of a market that changes.

## Where the result comes from

- **What became of the signals** follows them: how many became trades, what refused the others, and what sold the
  positions.
- **Where the result comes from** splits the trades by hour, weekday, direction, holding time, kind of day and more. With so
  many groups, one always looks good by chance: take it as an idea to test on other days, never as a result.
- **Winners and losers** looks for what told them apart as they were bought, and keeps only what held on the later days.
  What it finds can go to the [research queue](../ai/memory-and-routines.md#the-research-queue).
- **The day's caps** answers a trap. A run that stops at the day's target can show nearly every day positive while its
  entries are worth nothing. **Make it again without the day's caps** shows what they hide.
- **Trades**, **Signals** and **Days**, at the foot of the page, hold everything one by one. Open a day to see its chart,
  with the signals and the trades drawn on it, and the script if one made them.

On a run that replays the signals WATA received, **Against real trades** sets each trade beside WATA's own position for the
same signal. It is how you learn how far a backtest is from what WATA does.

## What is written under a trade

Saxo does not always quote a turbo. A backtest then does what WATA would have done, and says so under the trade:

| Mark | What happened |
| --- | --- |
| Sold once quoted again | The sale had to wait for Saxo's next quote |
| Frozen quote | The quote had not moved for two minutes while the index did |
| Priced from the index | The price was worked out from the index for that reason |
| Knocked out | The index reached the turbo's level: it ended at nothing |
| Taken for knocked out | The same, guessed without the index's prices |
| Sold a day later | No quote came back that day |
| Never quoted again | It was closed at its last known price |
| Held through a hole | Quotes were missing while it was held, and its prices were not touched |

All but the last count against **Priced at recorded quotes**.

## What to do next

| What the run says | What to do |
| --- | --- |
| Too few trades or days | Add days, or wait for the recorder to keep more |
| Random entries do as well | Leave the idea, or [look for what its good trades share](#where-the-result-comes-from) |
| Everything passes but the stress | **Stress this run**, then read it again |
| It passes | **Make a shadow rule**, in the run's menu, and [follow it on paper](paper-trading.md) |
| It passes, and only your settings differ | [Apply them to WATA](configurations.md#apply-a-run-to-wata) |

A rule made from a run takes its script, its inputs, its alerts and its bars, never the settings you changed in it. And a
run can only be the [reference](paper-trading.md#edge-watch-broken-or-just-unlucky) of a rule it was started from. So make
the rule, start a backtest with **Start from a signal rule**, then choose **Set as the rule’s reference** in that run's
menu.

The menu is the arrow beside **Run again with changes**. Each of the tables **Trades**, **Signals** and **Days** saves
itself as a file with **Export CSV**. **Ask the AI agent** opens [a conversation](../ai/the-ai-agent.md) about the run.
