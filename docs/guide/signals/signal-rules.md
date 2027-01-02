# Signal rules

Make your own signals from a Pine script, try them without a risk, then let them trade.

<!-- pages: /ta/signals -->

A **signal rule** runs one of your Pine scripts on each bar of an asset as the bar closes. When the script raises an alert,
the rule turns it into a signal: go long, go short, or close. A rule is born in **shadow**, where its signals are written
down and never traded with money. You switch it to **live** when it has earned it.

| Mode | What happens to its signals |
| --- | --- |
| Off | The rule does not run |
| Shadow | They are written in the journal, and traded on paper the night after |
| Live | They go to the trader, which applies its usual checks and trades them |

![The page Signal rules: the engine is up, with one rule live and two in shadow. Each rule shows its script and its bars, its mode, what it still needs before going live, its paper trades and its last signal.](../pictures/signal-rules.webp)

The list answers three questions:

- **Could it go live?** Under the mode of a rule in shadow is what it still needs, or **Ready to go live**. One click opens
  its checks.
- **What does it make?** **On paper** gives the result of its paper trades, and what Edge Watch says of them.
- **Does it run?** **Engine** says so, and how long ago it raised its last signal.

The menu at the end of a row edits the rule, moves it to its script's newest version, or deletes it.

## Before the first rule

1. **Prices**: the [Capital.com feed](recorded-prices.md#record-capitalcom) records the Nasdaq 100, on which the rules run.
2. **The engine**: the TA engine is the service that runs the rules. It starts with the name `ta` in `COMPOSE_PROFILES` and
   the setting **Run the signal rules**.
3. **The turbos' prices**: backtests and paper trading buy the turbos that the price recorder kept. It starts with the name
   `recorder` in `COMPOSE_PROFILES` and the setting **Record Saxo's prices**. Start it early: a day missed cannot be
   recorded later.
4. **A script**: an indicator or a strategy of the page [Indicators](indicators-and-charts.md), written there, imported, or
   taken from [LuxAlgo's Library](luxalgo-library.md). Only its alerts can become signals, so it needs at least one
   `alertcondition()` or `alert()`.

## Make a rule

On the page **Signal rules**, choose **New rule**. Four steps follow:

1. **Script**: its name, the script and the version it runs. A later version of the script changes nothing until you choose
   it here.
2. **Market**: the asset, the kind of bars, and the index its signals are for.
3. **Inputs and alerts**: the script's own settings, then what each alert becomes: **Nothing**, **Long**, **Short**,
   **Close positions**, or **What its message says**.
4. **Review**: what you are about to make. **Make the rule** starts it in shadow.

An `alert()` has no title, so all of them are taken together: they become **Nothing** or **What its message says**. That
message must be the JSON that TradingView would send to WATA.

> [!NOTE]
> When one bar raises an entry and a close together, only the entry is sent: it sells the other side before it buys. A
> position already held on the same side is kept.

## Try it before it trades

A rule in shadow costs nothing and says a lot. Look at it from three sides:

- **Its script.** Some scripts give other signals live than on past bars: they *repaint*, and a backtest does not say what
  they would do live. The rule's page says whether its script can be a rule. **Test its script as it runs it** tries it on
  recorded bars.
- **The past.** Make a [backtest](../research/start-a-backtest.md) with **Start from a signal rule**, and read whether it
  does [better than random entries](../research/read-a-result.md#does-it-beat-chance). If it does, choose
  **Set as the rule’s reference** in the menu beside **Run again with changes**.
- **The present.** Each night, WATA trades the signals of the day before on paper, under your live settings.
  [Paper trading](../research/paper-trading.md), under Backtests, holds each day and a report of all of them.

[Edge Watch](../research/paper-trading.md#edge-watch-broken-or-just-unlucky) then compares the paper trades with the
reference and says whether they look like it, or like chance.

## Switch it to live

On the rule's page, **Going live** says whether it is ready:

![Going live, on a rule's page: five checks have passed. Its paper trades have not, for want of a reference run to judge them against.](../pictures/going-live.webp)

| Check | It passes when |
| --- | --- |
| A week in shadow | 5 weekdays have gone by since it was put in shadow, and since the last change of its script, inputs, asset, bars or history |
| Signals journaled | The rule has raised at least one |
| Its paper trades, as its reference led to expect | The reference was made with what the rule runs today, it did better than the middle one of its random runs, and at least 20 paper trades made after its last day look like it |
| Run by the engine without fault | The engine reports no error |
| Its script as a rule | It has alerts, and does not repaint. If it may, the test on recorded bars must clear it first |

Switching a rule off, or changing what it runs, starts the week again, and the paper trades it is judged on with it. WATA
says how many weekdays are lost before it does either.

**The script’s latest version** is there for you to know, and never holds the rule back. A change of what the alerts become
does not start the week again: wait for a new one yourself.

To switch the rule, choose **Go live…** beside these checks, or **Live** in the list at the top of its page. A dialog shows
them again. You may go live without them by ticking **Go live anyway**: what was missing is then written in the audit trail.

Some conditions can't be skipped:

- the index is one of the **Indices traded**, and takes its signals from the engine. The setting is
  **Where each index's signals come from**; change it while the market is closed, then restart the web server and the TA
  engine.
- the Capital.com feed is on, and records the asset.
- one of the rule's alerts becomes a signal.
- no other rule is live on the same index.
- you have checked the licence of a script by LuxAlgo, when it forbids commercial use or WATA could not read it.

> [!WARNING]
> An index has one source of signals. Set to the engine, it ignores TradingView's alerts; set to TradingView, it ignores
> your live rule.

The dialog also lists **WATA’s protections**: the limits of the day, the breakers, the guards, the US releases. Each says
whether it is on. One that is off protects nothing, and several are off until you set them: read them last, before you slide
to go live. Your trading hours apply too, though the list does not show them.

## Once it is live

- **Live, paper and backtest**, on the rule's page, sets its real trades beside the same days on paper and in a backtest,
  and says [where the differences come from](../research/paper-trading.md#live-paper-and-backtest-side-by-side). Choose
  **Link a backtest** there first.
- **Edge Watch** judges its real trades as well. With **Pause entries when Edge Watch says the live trades are broken**
  switched on, WATA pauses all new entries once 20 real trades or more look like chance, until you resume them. It needs a
  reference that did better than the middle one of its random runs, made with what the rule runs today, under your live
  settings, over 30 trades and 20 days at least. **Protections**, on the rule's page, says whether it can act.
- **Changing it** acts at once: the rule stays live, and WATA trades the change from its next bar. None of the checks above
  is made again. To try a change first, take the rule off live.
- **Taking it off live** is always possible: choose **Shadow** or **Off** in the same list. It closes nothing, and the
  closes its script raises are no longer sent: a position it opened is left to your [exits](../trading/exits.md).
- **Two rules live on two indexes** share what WATA holds: an entry or a close of one sells the other's position too.

> [!IMPORTANT]
> After a change of the script, its inputs or its bars, make a new backtest from the rule and set it as the reference. Until
> then Edge Watch says that the rule no longer runs what its reference was made with, and WATA does not pause the entries on
> that comparison.

A live rule cannot be deleted. Take it off live first.

## When no signal comes

Open the rule's page: **Signals** lists every signal it raised, what became of it and why. **Engine monitor** shows how long
the runs take and how many signals were sent. These are the usual reasons:

| What you see | What it means |
| --- | --- |
| The feed is stale | Capital.com's feed has stopped writing: nothing is sent, closes included. Look at it on **System** |
| The bar closed too long ago | The engine reached the bar too late: the runs before it were long, or its prices came late. The signal is written down, not sent |
| TradingView's signals trade this index | Set the index's source to the engine |
| More than one rule is live | None of them sends: keep one |
| The signal was sent, and refused | The trader said no. The signal's own page, under **Signals received**, says why |
