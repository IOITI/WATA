# Market days

What kind of day each session of the index was, and how each of your strategies did on it.

<!-- pages: /market-days -->

Some strategies live on straight days and die on flat ones. **Market days** gives each session of the index a type once it
is over, then sets your backtests and your real trades against it. You learn where a strategy earns, and where it gives it
back.

A **session** is a weekday on the clock of your trading hours: the setting **Market's timezone**, or the trading timezone
while it is empty. The US open and the US session are always read on New York's clock. The page needs the index's prices,
from [Capital.com's feed or Dukascopy's history](../signals/recorded-prices.md), and works the sessions out by itself, a few
at a time.

## The type of a session

A type is a shape and a size:

| Shape | The session |
| --- | --- |
| **Trend up**, **Trend down** | Went nearly straight, and closed near its high or its low |
| **Reversal** | Went to an extreme early, then crossed its range and took most of it back |
| **Range** | Went nowhere: a small move from open to close, with several turns |
| **Mixed** | None of the others |

| Size | Its range, high to low |
| --- | --- |
| **Quiet** | Well under that of the ten sessions before |
| **Normal** | Near it |
| **Expansion** | Well over it |

Each session is read through three windows, which you choose above the calendar: **Trading hours**, **Before the US open**
and **US session**. A morning can be quiet and its afternoon an expansion.

A session with too few prices, or with fewer than five sessions before it, gets no type and counts nowhere.

## Read the calendar

![December 2026 as a calendar, each day in the colour of its shape, with the letter of the strategy that did best. Under it, the average result of each strategy on each kind of day: no cell stands apart from what chance gives.](../pictures/market-days.webp)

Each day has the colour of its shape. The letter on it is the configuration that did best that day, among those you picked;
**=** means that the first two were too close to call. For a rule that trades live, its real result and its day on paper
stand in the day's hint, never as the best of the day. The row under the calendar says what each mark is, and **How to read
this** the rest.

Open a day for its chart and the rest:

- **Why** it has this type: each rule with the figures it compared.
- **After its first minutes**: how the sessions that looked the same after 30 or 60 minutes ended.
- **Sessions like this one**: the five closest, and what your strategies made of them.
- **Backtests on this session**: each configuration, ranked.
- **What was noted**: why the day failed or worked, in your words or in Claude's.

**Write a note** takes a minute while the day is fresh. Choose one cause or several, say what shows them, and say whose day
it was: a note that names a strategy is counted in [Recurring failures](recurring-failures.md). **Whose day** begins on your
live rule: change it when the note is about another strategy. A note is never changed: a later one answers it.

## Which strategy on which day

**Configurations by kind of day** is a table: a line for each strategy, a column for each kind, and the average result of
its sessions in each cell. Under it you find how many sessions each average rests on.

Press a cell to see what it is made of: its sessions are ringed in the calendar and listed under the table, each with its
result, and each leads to its day.

**Set against** chooses the columns. They are not worth the same:

| Set against | Known | What you can do with it |
| --- | --- | --- |
| Shape, size | Once the session is over | Understand. You cannot choose a strategy with it |
| Session before, release | Before the open | Act, once later sessions confirm it |
| Opening gap | At the open | The same |
| The look after its first hour | An hour in | The same: only the trades bought after that hour are counted |

A cell with fewer than five sessions is grey, and is never tested. A ring marks one that stands apart from the strategy's
other sessions, once the number of cells looked at is taken into account. About one ring in ten is still luck: look at it
again on later sessions.

> [!WARNING]
> “It earns on trend days” does not tell you what to do tomorrow: nobody knows tomorrow's shape. Use it to understand a
> strategy, and to find the filter that could keep it out of its bad days. Then test that filter on other days.

## What today looks like

While a session goes on, its first 30 and 60 minutes are read by the same rules, and the dashboard says it under
**Today**. The panel of the day tells how often such a look was right, against always naming the usual ending. Read
that line before you lean on it. No rule of WATA reads the look: it decides nothing.

## Set the thresholds

**Thresholds** holds what makes a day straight, quiet or large. Once 40 sessions have a type, WATA suggests values from your
own history, so that about a quarter of the days are quiet and a quarter are expansions. Look at what they change before you
save. Nothing here trades. On this page, the past is read again with the new values at once. A backtest already made keeps
its types until you run it again.

**Compute again** works every session out anew from the prices kept. A session whose prices were deleted since then comes
back without figures.

## When it doesn't work

| What you see | What it means |
| --- | --- |
| No session at all | The index has no recorded prices yet: switch on the feed, or download Dukascopy's history |
| Sessions are typed, without results | **Backtests** is switched off, no backtest has finished yet, or the newest run of the strategies shown does not cover these days. The page starts with those made again [each evening](configurations.md#make-it-again-each-evening) |
| “Older code” | The run or the day on paper was made before a release changed the backtests: make it again |
| A session has no result, though it was traded | It is in the [lock box](experiments.md#the-lock-box), the strategy's newest run does not hold that day, a position of it is still open, or the rule was not live yet |
