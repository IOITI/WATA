# Engine monitor

Whether your signal rules run on time, how late their signals are, and what became of them.

<!-- pages: /ta/monitor, /config/ta -->

The **TA engine** runs the script of each [signal rule](signal-rules.md) when a bar ends, and sends what a live rule raises.
A signal that comes late is a worse price, or no trade at all. The **Engine monitor** measures it all.

## What normally happens

1. A bar ends. The engine looks for new bars every ten seconds, right after the prices are written.
2. It runs the rules concerned. A rule goes on from where it was at the bar before, which takes a few thousandths of a
   second.
3. An alert becomes a signal, and leaves for the web server. The trader has it at once.

From the end of the bar to the signal, this takes a second or less. At each turn of the engine, the live rules run before
those in shadow.

## Read the page

**The last 15 minutes** is the part to look at first. Each figure stands against its limit:

| Figure | What it says | Past its limit |
| --- | --- | --- |
| **Live bar to its signals** | From the end of a bar to its signals sent | A signal older than **Oldest signal sent**, 60 seconds, is not sent |
| **Slowest run** | The longest run of a live rule | Past **A run may last**, 30 seconds, all the live rules are stopped, and start again from their history. What they would have raised meanwhile is lost |
| **Longest tick** | The engine's whole turn, one every ten seconds | The next turn starts late |
| **Feed behind** | How long ago Capital.com's feed last wrote, whether prices came or not | Past **Feed too old after**, 90 seconds, nothing is sent |
| **Memory** | What the engine holds | Once its container is full, the rules in shadow are stopped first, then the live ones. They start again from their history |

Each one changes colour at half of its limit, the memory at 85% of its container's. What could cost a live signal is also
said in the console's top bar.

Below, for the period and the rule you choose:

- **Rules**: how often each one ran, how long it took, and how many times it failed.
- **Over time**: the same as lines. In **Run time** and **Bar close → signals done**, a line that breaks means that no rule
  had a new bar, at night for example. In the others, it means that the engine was not running. The dotted lines across mark
  each restart of the engine, and each time a rule lost its place: from there it runs whole at each bar. Point at one to read
  which rule, and why. The longest ticks are normally those of the daily restart, which loads every rule, and those that check
  a rule against a whole run.
- **Delivery of the live signals**: each step of the way, and the slowest signals of all. One click opens a signal's own
  page.
- **Results**: what the signals made, in trades won and lost: the real positions of a live rule, the days on paper of a rule
  in shadow.

## When something is wrong

| What you see | What it means, and what to do |
| --- | --- |
| It runs once `trade.config.ta_engine.enabled` is true | The engine is off. See [Before the first rule](signal-rules.md#before-the-first-rule) |
| **No sign of it** for some minutes | The engine is down. No rule runs, and no signal closes a position. Restart it from **System**. **Never started** means that `ta` is missing from `COMPOSE_PROFILES` |
| **Feed behind** keeps growing | Capital.com's feed has stopped writing, which is normal at no hour. Look at it on **System**, and restart it there |
| **Live bar to its signals** has no figure while the market is open | No live rule had a new bar in fifteen minutes. On range bars, the price may only be quiet. If not, look at **The stream now** on Capital.com's page: prices may have stopped, and **Feed behind** does not show it |
| A rule fails | Its error is in the table and on the rule's page. WATA starts it again after five minutes. What it would have raised meanwhile, a close included, is never sent: look at your open positions, then test the script on that day |
| A rule is run whole at each bar | It works, more slowly. See below |
| Signals **Not sent** | The reason is beside each one: too late, the feed behind, an index whose signals come from TradingView, or a web server that did not take it |

A rule normally goes on from the bar before. Three things make it run its whole script again at each bar, and its page says
which:

- **The script asks for it**, with `request.security()`, `barstate.isconfirmed` or a `strategy()`. There is nothing to do,
  as long as its runs stay short.
- **It no longer fits in its memory.** Give it fewer days of history, or its runner a larger heap, then restart the engine
  while the market is closed.
- **Two runs of it disagreed**: it gave one thing bar by bar, and another when run again from the start.
  [Test its script](indicators-and-charts.md#can-it-be-a-rule) before you trust its signals.

> [!TIP]
> Ask for the history that a script needs and no more. A 200-bar average on one-minute bars needs a day, not a month: the
> rule starts faster, takes less memory, and its backtests are quicker too. Weekends count as days: for a script that needs
> Friday's bars on a Monday, ask for three.

## Settings worth knowing

They are in **Configuration**, under **TA engine**, and are read when the engine starts.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Oldest signal sent** | An older signal is written down and not sent | 60 s |
| **Feed too old after** | Without a sign of Capital.com's feed for that long, nothing is sent | 90 s |
| **Days of history** | What a script is given before the day begins. A rule can have its own | 1 day |
| **Daily restart at** | Each rule starts afresh from its history, while the market is closed | 21:15 UTC |
| **Live rules' runner heap** | The memory of the live rules' scripts | 512 MB |
| **Shadow rules' runner heap** | The memory of those in shadow | 256 MB |
| **Days of measures kept** | How far back this page goes | 7 days |

A restart of the engine takes the time to read each rule's history again. A bar that ends meanwhile raises nothing, so
restart it while the market is closed.
