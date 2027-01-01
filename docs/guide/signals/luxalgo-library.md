# LuxAlgo's Library

LuxAlgo's indicators and their Pine source: look through them, try one on your own prices, and take it.

<!-- pages: /ta/luxalgo -->

LuxAlgo publishes a library of trading concepts and indicators, with their Pine source. WATA reads it for you: you can see
an indicator run on the prices WATA recorded, find out whether it could raise signals, and take it as a script of yours.

## Switch it on

1. In **Configuration**, under **TA engine**, switch **LuxAlgo's Library and tools** on, and save.
2. Restart the console, as the page offers.
3. Open **LuxAlgo Library**, under **Indicators** in the menu, and choose **Sign in to LuxAlgo**. A free account is enough.

LuxAlgo's page opens in another tab, and comes back to WATA by itself once you have agreed. If it lands anywhere else, copy
the whole address from the browser, paste it on WATA's page, and choose **Finish the sign-in** within ten minutes.

Without the sign-in, LuxAlgo gives the first lines of each source only, and nothing can be run or taken.

## Find an indicator

Search by words under **Concepts and indicators**, or choose a **Family**. A concept explains an idea; an indicator carries
a script. An indicator's page draws it at once on WATA's own prices, without taking anything, and has four tabs:

| Tab | What it holds |
| --- | --- |
| **How it works** | LuxAlgo's own explanation |
| **Pine source** | The whole script, to read and copy |
| **As a signal rule** | Whether it could raise signals on WATA, and what would have to change |
| **In WATA** | What you already did with it: scripts taken, backtests, rules, verdicts |

**Check this page**, in the list, asks WATA to test every indicator shown. It does so one at a time, twenty an hour at most:
a page of them takes more than an hour. The results gather under **Checked by WATA**:

| Result | What it means |
| --- | --- |
| **Runs on WATA** | It compiles and has an alert. It says nothing of what it would earn |
| **No alerts** | It compiles, and could not be a rule as it is |
| **Does not compile** | WATA cannot run it |
| **Needs a sign-in** | LuxAlgo gave only the beginning of its source |

> [!NOTE]
> Many of these indicators explain a chart rather than trade it, and have no alert. The tab **As a signal rule** lists the
> events an alert could be raised on: see [Give it alerts](indicators-and-charts.md#give-it-alerts).

## Take it as a script

1. On its page, choose **Take as my script**, give it a name, then **Take it**.
2. It is now an indicator like the others, under **Indicators**. Its header stays as it was, with its author and its
   licence.
3. Test it, give it the alerts it lacks, run a [backtest](../research/start-a-backtest.md), and only then make a
   [signal rule](signal-rules.md) of it.

> [!IMPORTANT]
> Many of these scripts are published under a licence that forbids commercial use. Whether your use is allowed is yours to
> check. A rule made from one goes live only once you have ticked that you did.

An indicator does not earn because it is well known. Test it as if you had written it, with the spread of the turbos paid.

## Check a backtest against funded challenges

Prop firms lend an account to those who pass a challenge: a gain to reach without losing more than a set amount. A
backtest's page can ask LuxAlgo which challenges such trades would pass at least one time in two, under
**Funded challenges (LuxAlgo)**. The run needs a stop-loss and ten closed trades, and the answer is worth little under a
hundred. Passing is not earning: some challenges cost more than they pay.

What leaves your server: the results of the trades, in their order, counted in multiples of the stop-loss; how many there
are a day; and the risk, the kind of product and the account size you choose there. Nothing of your own account goes with
them: no amount, no date, no name.

## What LuxAlgo sees

- WATA calls LuxAlgo's Library, its market trackers and its prop-firm tools. LuxAlgo sees the words you search for and the
  indicators you open. WATA never reads nor writes your LuxAlgo journal.
- The sign-in is kept sealed on your server, and is sent to LuxAlgo alone. **Sign out** removes it.
- The pictures of the Library come straight from LuxAlgo to your browser.
- The [AI agent](../ai/the-ai-agent.md) uses the same tools, when both are switched on: it can look for an indicator and
  take it for you.
