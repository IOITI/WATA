# Your first strategy, step by step

One simple strategy, from its script to the question of trading it live, and what to decide at each step.

This page follows one strategy through WATA: two averages of the Nasdaq 100 that cross, one of the oldest ideas there is. It
was chosen because it is simple, not because it makes money. At the end, **it does not go live**: that is what becomes of
most ideas, and finding it out here costs nothing. None of its first five steps sends an order.

Its figures come from made-up prices, like the pictures of this guide. Yours will differ.

## Before you begin: what takes time

WATA is [installed](install.md), its new entries are paused, and three optional services run: `recorder`, `capital` and `ta`.
The first two record nothing until you also switch them on, in **Providers**. Do it on the day you install WATA, even if you
write your script next month: [a day they missed is lost](../signals/recorded-prices.md).

| What you wait for | How long | What needs it |
| --- | --- | --- |
| Days of recorded turbos | 20 trading days, about a month | A backtest buys the turbos that WATA recorded. With fewer days, its result proves nothing |
| The rule's week in shadow | 5 weekdays | Going live |
| Trades on paper | 20, made after the last day of the backtest they are compared with. This strategy makes about two a day | Going live |

So count six weeks or so between the start of the recorder and the first day when a good strategy could go live. Meanwhile,
you can write the script and put it in shadow. Once a week of turbos is recorded, and Dukascopy's prices of the same days are
downloaded, you can also try it on
[turbos made up from the index](../research/start-a-backtest.md#recorded-turbos-or-made-up-ones), which are a model.

## 1. Write the script

The idea: when a quick average of the price passes above a slow one, a rise may be starting, so buy a turbo that gains when
the index rises (a **long**). When it passes below, buy one that gains when the index falls (a **short**).

1. On the page **Indicators**, choose **New indicator**, and replace what the editor shows with this:

   ```pine
   //@version=6
   indicator("EMA cross", overlay = true)

   fastLength = input.int(20, "Fast length", minval = 1)
   slowLength = input.int(50, "Slow length", minval = 1)

   fast = ta.ema(close, fastLength)
   slow = ta.ema(close, slowLength)
   crossUp = ta.crossover(fast, slow)
   crossDown = ta.crossunder(fast, slow)

   plot(fast, "Fast EMA", color.teal)
   plot(slow, "Slow EMA", color.orange)
   plotshape(crossUp, "Cross up", shape.triangleup, location.belowbar, color.teal)
   plotshape(crossDown, "Cross down", shape.triangledown, location.abovebar, color.red)

   alertcondition(crossUp, "Cross up", "Cross up")
   alertcondition(crossDown, "Cross down", "Cross down")
   ```

2. Under the editor, **Problems** reads **No problem found**. Choose **Save**.
3. Open the tab **Chart**. An arrow stands at each cross: are they where you expect them?
4. Open the tab **As a rule**, and choose **Test on recorded bars (1 min)**. It should end on “It can be a signal rule as it
   is”. The test needs a whole day of recorded prices: on the first day, come back tomorrow.

![An indicator's Chart tab: two averages over the candles of the Nasdaq 100, with an arrow at each cross.](../pictures/indicator.webp)

The last two lines of the script matter most. WATA reads neither the lines nor the arrows, only the **alerts**.

**What to decide.** If the page says “It repaints”, or still says “It may repaint” after the test, stop: the script's signals may
not be the same live as on past days, and no backtest of it can be believed. [Can it be a rule?](../signals/indicators-and-charts.md#can-it-be-a-rule) explains each answer.

## 2. Ask for a first backtest

A [backtest](../research/start-a-backtest.md) trades the strategy on the recorded days, with money that does not exist.

1. In the script's menu **Actions**, choose **Backtest version 1**.
2. **Asset**: under **Bars**, choose **Other length…** and type `3`. The script then reads bars of three minutes.
3. **Strategy**: under **Alerts**, make **Cross up** a **Long** and **Cross down** a **Short**. Leave **Confidence** as it is.
4. **Period**: it opens on every day recorded. End it yesterday if the market is still open, since today is not over.
5. **Settings**: change nothing, and leave **Repetitions at random** at 100.
6. **Review**: give it a name, then choose **Start the backtest**.

![The form New backtest at its last step, Review: the script EMA cross on bars of 3 minutes, recorded turbos, 33 days that can be traded, 100 repetitions at random, and nothing changed from the live settings.](../pictures/new-backtest.webp)

Why change nothing? This run says what the settings you have today make of the idea. Every later one is compared with it.

## 3. Read the verdict before the total

![A run's page: the panel Can it be believed? answers not yet. Under it, +0.78% in 70 trades, better than 88% of the random runs, with a worst drawdown of −28.95%.](../pictures/backtest.webp)

It made money: €11.40 on an account of €1,000. Yet the page begins with **Not to be believed yet**, and here is why:

| What the page says | What it means |
| --- | --- |
| 70 trades over 33 days | Enough to see a direction. This check passes |
| Better than 88% of 100 runs at random entries | Of 100 runs that bought at random moments, 12 did as well or better. The bar is 5 |
| No edge in its entries | After its signals, the index did not clearly go the right way more than after any other moment |
| Worst drawdown −28.95% | The account fell by €330 on its way to winning €11 |
| −51.79% to +73.09% with other days | With other days of the same kind, it could as well have lost half |

[Read a result](../research/read-a-result.md) explains each of them, and how to **stress** a run whose other checks all pass.

**What to decide.** Nothing says that these signals see anything. You can leave the idea now, which is the usual end. Or you
have a reason to think that one thing in it is wrong, and you go to the next step.

## 4. Change one thing, for a reason

Write the reason first, in a sentence that the result could prove wrong: “A slower average leaves out the crosses that come
to nothing.” Then try several values around today's one, never only the one you like:

1. On the run's page, choose **Run again with changes**. The form opens at **Settings**.
2. Tick **Try several values (a sweep)**. For **Axis 1**, choose **An input of the script**, then **Slow length**, and type
   `40, 45, 50, 55, 60`.
3. Leave **Days held out** at **the last 30%**: these days have no say in the choice, and judge it.
4. In **Review**, choose **Start the sweep**.

Here is what each length made, without the days held out:

| Slow length | Total on the days to choose on |
| --- | --- |
| 40 | −34.57% |
| 45 | −2.40% |
| 50 | −2.05% |
| 55 | −30.80% |
| 60 | +13.51% |

The length of 60 wins. It even made +20.80% on the days held out. It is tempting, and it is a trap: one step away, at 55,
the same strategy lost 30.80%. WATA calls that a knife edge, and its verdict stays **Not to be believed yet**. When a value
works for a reason, [its neighbours work too](../research/sweeps-and-robustness.md#read-a-sweep).

**What to decide**, and before you start: how many ideas you will try on the same days. Three is plenty. One worthless
strategy in twenty beats 95% of the random runs by luck alone. Try twenty of them, and you will more likely than not find one.
After the third, leave the idea, or wait for days that you have not looked at.

## 5. Put it in shadow all the same

In **shadow**, a rule runs on live prices. Its signals are written down, traded
[on paper](../research/paper-trading.md) the night after, and never sent to Saxo. These days are worth more than those of
the backtest: nobody chose anything by looking at them.

1. Go back to your first run. In the menu beside **Run again with changes**, choose **Make a shadow rule**.
2. The window is filled in from the run. Go through it with **Next**, then choose **Make the rule**.
3. Open the rule by its name. On its page, choose **Test its script as it runs it**: this time the test uses the rule's own bars.

Look at **On paper**, on the same page, once a week rather than each day. The **Report** adds the days up, and a single one
says almost nothing.

Even a poor strategy teaches you something here: whether the engine runs each day, whether its signals come on time, and what
a losing week looks like.

## 6. Live, or not?

![Going live, on a rule's page: five checks have passed. Its paper trades have not, for want of a reference run to judge them against.](../pictures/going-live.webp)

After eight weekdays, **Going live**, on the rule's page, is green but for one line: its paper trades have no backtest to be
compared with, a **reference**.

You could give it one, and that line could then turn green. **It would prove little**: it asks that the paper trades look like the
reference, and that the reference did better than the middle one of its random runs. This strategy did better than 88 of 100.
The verdict of step 3 asks for 95, for an edge in the entries and for more besides, and it said no. **Going live** says that a
rule does what its backtest did, not that its backtest was worth following.

**So the answer is no.** Leave the rule in shadow, or switch it off. It cost you nothing, and you now know the way.

> [!WARNING]
> **Go live anyway** takes a rule live without its checks. It is there for who knows exactly which one is missing, and why.

### What a yes would look like

1. You have set [what to begin with](../trading/protections.md#where-to-begin): a quarter of the account at most on each trade, a
   day's loss you accept, orders sized to it. You have restarted the services the page names: until then, WATA trades with
   the old values.
2. A backtest of the rule, made with **Start from a signal rule** under these settings, begins with “It passes every check the
   research is held to”. That includes the stress.
3. You chose **Set as the rule’s reference** in that run's menu, and at least 20 trades on paper, made since its last day,
   [look like it](../research/paper-trading.md#edge-watch-broken-or-just-unlucky).
4. You know how you will stop it. **Pause new entries**, on the Dashboard, holds back every new purchase, but sells nothing: for
   what is held, choose **Close** on the position.

Then, and only then, [switch it to live](../signals/signal-rules.md#switch-it-to-live). Entries have been paused since you
installed WATA, so nothing is bought yet. **Choosing Resume entries is the moment when real orders begin.**

For the weeks after, [Live, paper and backtest](../research/paper-trading.md#live-paper-and-backtest-side-by-side) says whether
your real trades do what the others promised.

## Your next idea

- Start from something you saw: [Market days](../research/market-days.md) shows on which kinds of days a strategy wins, and
  [Recurring failures](../research/recurring-failures.md) what its losses have in common.
- Start from somebody else's work: [LuxAlgo's Library](../signals/luxalgo-library.md) gives the source of its indicators.
- Have it searched for you: [the AI agent](../ai/the-ai-agent.md) and [Claude](../ai/claude-mcp.md) write scripts, run
  backtests and count their tries. What they find goes through the same checks.
