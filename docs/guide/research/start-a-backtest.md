# Start a backtest

Trade a strategy on past days, under WATA's own rules, with money that does not exist.

<!-- pages: /backtests, /backtests/new, /config/backtests -->

A **backtest** asks what a strategy would have made on days already past. It buys the turbos that WATA recorded, at the
price Saxo asked then, and sells them at the price Saxo offered then. Which turbo, how many, when to refuse, when to sell:
it follows the rules that trade your money.

Nothing of it reaches Saxo. Runs are made on the server one after the other, and give way to the services that trade. You
can close the page meanwhile.

## What it needs

- **Turbos.** The price recorder must have kept their prices on the days you want to try.
  [Switch it on](../signals/recorded-prices.md#record-saxos-turbos) as early as you can: a day it missed cannot be recorded
  later. For the years before, there are [turbos made up from the index](#recorded-turbos-or-made-up-ones).
- **The prices your script reads**, for the same days: those of
  [Capital.com, Dukascopy or Saxo](../signals/recorded-prices.md).
- **Something that makes signals**: a script with an alert, or signals that WATA already received.

## Start one

1. On the page **Backtests**, choose **New backtest**.
2. **Asset**. Under **Start from a signal rule**, choose a rule: its script, its inputs, its alerts, its asset and its bars
   are filled in. Or keep **None**, and choose the asset and its bars yourself.
3. **Strategy**. Say what makes the signals, and the index whose turbos are bought. For a script, say what each alert
   becomes, as for a [signal rule](../signals/signal-rules.md#make-a-rule).
4. **Period**. It starts with all the days recorded, and says how many of them can be traded beside the 20 that a result
   needs to be believed. Each day has the colour of what was recorded. Choose others in the calendar or in
   **Quick ranges**; **Fit to the recorded days** then cuts the period to the first and the last day that can be traded.
5. **Settings**. They are your live ones. Leave them as they are the first time. A word in **Search the settings** finds
   one, and **Changed only** shows those you changed.
6. **Review**. Read **Changed from the live settings**, give the run a name, then choose **Start the backtest**.

Any step can be opened again from the line above the form, and **Clear the form** puts back what it opened with.

The run's page opens and shows how far it is. Once it is done, [read its result](read-a-result.md) before you believe it.

> [!TIP]
> Begin with a rule you have in shadow, on all the days that were recorded, without changing a setting. You learn what your
> settings of today make of it, and every later run has something to be compared with.

## What makes the signals

| Choice | What is traded | Use it to |
| --- | --- | --- |
| **A Pine script** | The script runs again on those days, as the TA engine runs a rule. An alert counts once its bar has closed | Try an idea, a new version, other inputs |
| **The signals WATA received** | Every signal that reached the trader (TradingView's alerts, those of a live rule, those you sent), each beside what WATA did of it | Try other exits or another size on signals that really came |
| **The signals a rule raised** | What the engine wrote down, live or in shadow. No script runs again | Look again at what a rule really did |

Only alerts make signals: the orders of a Pine `strategy()` are not read.

## Recorded turbos, or made-up ones

**Recorded by WATA** buys turbos that existed, at prices Saxo quoted. It is the choice to trust, and it goes back no further
than your price recorder.

**Made up from the index** is for the years before. WATA measures how the recorded turbos followed the index, then makes up
turbos that would have followed it in the same way, and knocks them out when the index crosses their level. It is a model.

| | Recorded by WATA | Made up from the index |
| --- | --- | --- |
| Prices | Saxo's | Worked out from the index |
| Days | Those your recorder kept | Every day the index has prices for |
| Longest period, as installed | 365 days | 731 days |
| Before the first run | Nothing to do | **Measure them**, at the foot of the page **Backtests** |

Before you trust a long history on made-up turbos,
[check them against the recorded ones](sweeps-and-robustness.md#check-the-made-up-turbos).

## Its settings

Under each setting the form says **As live**, or **The backtest’s default** for those that WATA does not have. Change one,
and it says the value it had, with **put it back**. Nothing you change here touches WATA.

These belong to the backtest alone:

- **Account at the start**: 1,000 €, whatever your account holds. **start from it** takes your live balance instead. With a
  very small account some entries buy nothing, for want of the price of a turbo.
- **The time and the price of an order**: how long a signal takes to reach the trader, how long an order takes to be filled,
  what is paid beyond the quote. **Use the measured values** puts in what WATA's own orders took and cost in the last three
  months, once it has sent enough of them.
- **Saxo's commission**: **Commission per order**, in euros, and **Commission on the amount of each order**, in percent, are
  both at 0. If Saxo takes one on your orders, enter it, or every result is better than what you would have had.
- **Two rules that WATA does not have**: sell a position in two parts, and buy with a limit. They are there
  [to be compared](sweeps-and-robustness.md#with-and-without-a-rule), and stay off until you set them.

Leave **Repetitions at random** at 100. WATA then trades the same days 100 times more, with as many entries taken at random
moments. It is the best way to learn whether your entries are worth anything, and
[the first thing to read](read-a-result.md#does-it-beat-chance) in the result.

To try several values of a setting in one go, tick **Try several values (a sweep)**: see
[Sweeps and robustness](sweeps-and-robustness.md).

## Make a run again

- **Run again with changes**, on a run's page, opens the form on its settings, filled in with what that run was asked.
  Change one thing at a time: two changes together do not say which one worked. The new run is named by what you changed,
  such as “Kernel VWAP: stop-loss -10 %”, until you type a name of your own. **Clear the changes** goes back to what the
  run was asked. The settings that run left as live are read from WATA again: if you changed WATA since, the two runs
  differ by that too.
- **Make it again** asks for the very same run. WATA offers it when a release has changed how backtests trade, because what
  the run found may come out otherwise now. Above the list, **Make them again** does it for all such runs, each once no
  other run waits.
- To have a run follow the days as they go by, make it again [each evening](configurations.md).

## Find a run

The page **Backtests** shows your runs in two ways:

- **Configurations** puts together the runs of the same strategy and settings, whatever their days, and shows the newest
  result of each.
- **Every run** shows them one by one.

Narrow either list by state, by verdict, by tag, by what its turbos were, or to your favourites. Tick two to four finished
runs, then **Compare**: their figures, what differs between them, and their curves, side by side. **Remove** takes them away
for good, after eight seconds to undo it. In **Configurations**, it takes all the runs of the lines you ticked, not only the
newest.

The setting **Backtests** switches all of this off, and with it [paper trading](paper-trading.md), the downloads from
Dukascopy and Edge Watch: its guard no longer pauses your entries. How many runs may wait, and how many days one may cover,
are beside it under **Configuration › Backtests**.

## When it doesn't work

| What you see | What to do |
| --- | --- |
| “No day of this period has turbos and bars recorded” | Choose days on which the price recorder ran, or turbos made up from the index |
| “Make at least one alert of the script a signal.” | In **Strategy**, say what an alert of the script becomes |
| “The turbos have not been measured yet” | Choose **Measure them** on the page **Backtests** |
| “… backtests are waiting already: let some finish” | Wait, stop one, or raise **Backtests waiting at most** |
| The run is done, and made no trade | Its page says where the signals went, under **Why**: refused, no recorded turbo, nothing to close |
| “This engine day has more than 40,000 bars” | Its bars are too small. A range is counted in the asset's own tick: R60 is 6 points on Capital.com's Nasdaq, and 0.06 on Dukascopy's |
| “Stopped after 180 minutes” | A run has three hours at most: choose fewer days, or larger bars |
