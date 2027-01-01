# Indicators and charts

Write or import a Pine script, see it on WATA's prices, and give it the alerts a signal rule needs.

<!-- pages: /ta/indicators, /ta/charts -->

WATA runs scripts written in **Pine Script**, TradingView's language, versions 5 and 6. Your scripts are kept on your
server, under **Indicators**. They run there and in your browser, on the prices WATA recorded, and none of them trades by
itself: that takes a [signal rule](signal-rules.md).

## Bring in a script

- **From TradingView**: save its source as a `.pine` file, then choose **Import .pine**. To bring several at once, drop them
  on **Drop .pine files here**: libraries go in first, so that a script finds its own.
- **From LuxAlgo**: take one from its [Library](luxalgo-library.md).
- **From nothing**: **New indicator** opens the editor with a short example, whose alert already works.

A script is an indicator, a strategy or a library. Prefer an indicator: a strategy's orders are not signals on WATA, only
its alerts are.

## Write and test it

The editor reads the script as you type and lists its problems. Two checks do it: TradingView's rules, and PineTS, the
program that runs Pine on WATA.

1. In the **Editor** tab, write. **Save** keeps a new version, even with errors in it, as long as the script says its Pine
   version and begins with `indicator()`, `strategy()` or `library()`. No version is ever overwritten: the tab **History**
   shows what each one changed, and puts one back in the editor.
2. Under **Test**, choose an asset, the bars and a day, then **Run**. The day is drawn with the script's plots, and its
   alerts are listed.
3. In the **Chart** tab, change the code beside a chart: each change is drawn as soon as it compiles.

![An indicator's Chart tab: two averages over one-minute candles of the Nasdaq 100, with an arrow at each cross.](../pictures/indicator.webp)

The other tabs say what surrounds it: **How it works**, a text you write or ask the [AI agent](../ai/the-ai-agent.md) for;
**Backtests**, the runs made from it; **Rules**, the signal rules that run it.

The menu **Actions**, beside **Save**, holds what you do next with a script: open it in Charts, backtest it, make a signal
rule of it, compare its versions, or ask the AI agent about it.

In the list, a star marks your favourites, and a family of your choice (trend, breakouts…) sorts them. Both narrow the list.

### Use a library

Save the library as a script of WATA. Another script then imports it by the name it declares:

```pine
import you/Averages/1 as avg
```

The first and last parts are read and ignored: what counts is `Averages`, the name in `library("Averages")`. A library that
declares a `method` is not supported: write it as a function.

## Give it alerts

A rule reads nothing but alerts: neither the arrows nor the colours a script draws. The best form is `alertcondition()`,
whose title the rule maps to a signal:

```pine
//@version=6
indicator("Average cross", overlay = true)
length = input.int(20, "Length", minval = 1)
average = ta.ema(close, length)
plot(average, "Average")
alertcondition(ta.crossover(close, average), "Cross up", "Cross up")
alertcondition(ta.crossunder(close, average), "Cross down", "Cross down")
```

Here a rule could turn **Cross up** into a long and **Cross down** into a short.

If the script draws events and raises no alert, open its tab **As a rule**: **Alerts it could have** lists those events, and
**Add them in the editor** writes the lines for you. Then choose **Save**: a rule runs a saved version.

## Can it be a rule?

The tab **As a rule** answers. It reads the source by itself. **Test on recorded bars** goes further: it runs the script
over whole days, then again stopped at chosen bars, as a live rule sees them, and compares the alerts. It needs at least a
day recorded, and uses one-minute bars of Capital.com's Nasdaq 100. Once a rule runs this version, the button tests it on
the rule's own bars.

| What it says | What it means |
| --- | --- |
| **Ready for a rule** | Nothing in the source stands in the way. Test it on recorded bars all the same |
| **To adapt** | Something must be changed first, and the page says what |
| **May repaint** | The source holds a risk that only the test on recorded bars can settle |
| **Repaints** | Its alerts differ live from what a backtest shows: do not trust its backtests |
| **Needs alerts** | It raises none |
| **Cannot be a rule** | It asks for something WATA doesn't have, or is a library |

> [!WARNING]
> A script that repaints looks better on past bars than it was. Its backtest can be excellent, and its live signals lose
> money.

## What differs from TradingView

A script can compile and still behave otherwise. These are the usual surprises:

| In the script | On WATA |
| --- | --- |
| The bar being formed | There is none: a script only ever sees bars that are over |
| `hour`, `dayofweek`, sessions without a time zone | Read in UTC. Name the zone: `hour(time, "America/New_York")` |
| `volume` | The number of price changes, not what was traded |
| `syminfo.mintick` and most of `syminfo` | Empty: use an input instead |
| `request.security()` on another symbol | Only the assets WATA keeps, by its own names: `CAPITAL_US100`, `DUKASCOPY_US100`. A live rule reads Capital.com's alone |
| `request.security()` on longer bars | Live, empty until the longer bar is over, where a backtest already shows a value. `fixnan()` around it makes them agree |
| Fundamentals, dividends, economic data | WATA has none |

> [!WARNING]
> **Charts** and a script's **Chart** tab are more forgiving on one point: they know the tick. A script that reads
> `syminfo.mintick` can look right there, and never fire as a rule. What the rule will do is shown by **Test**, by the test on
> recorded bars and by a [backtest](../research/start-a-backtest.md).

## See the prices

**Charts** draws WATA's prices with your scripts, in Vela, LuxAlgo's charting tool. Capital.com's prices move live, Saxo's
every ten seconds; Dukascopy's are the past.

- The buttons at the top choose the bid or the ask, bars of **Time** or of **Range**, and their length.
- Your scripts are in the chart's own list of indicators, under **WATA indicators** and **WATA strategies**.
- The layout is kept on the server: you find the same charts on your phone.
- **Mute alerts** silences the scripts' alerts on the whole page, in this browser. The signal rules go on.

An alert on this page is only a notice on the screen: nothing is sent to the trader.

## When a script does not run

| What you see | What to do |
| --- | --- |
| It must say its Pine version | Begin the file with `//@version=6`. Versions before 5 are not supported: convert it in TradingView first |
| **No library** of that name | Import or write the library in WATA first, under the name the script asks for |
| It compiles, and draws nothing | Its values are empty: look in the table above for what WATA doesn't give |
| It is not in the chart's list | The page says why above the chart, often a missing library |
| No bars on the day chosen | Choose a day that was recorded: see [Recorded prices](recorded-prices.md) |
