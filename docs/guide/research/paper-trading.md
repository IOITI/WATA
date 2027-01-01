# Paper trading and live checks

See what a strategy makes of days that no test has seen, and whether your real trades still look like it.

<!-- pages: /backtests/paper -->

A backtest looks at the past, and you chose your strategy knowing that past. **Paper trading** looks at the days that come
after. Each night, WATA trades the signals of the day that ended, under your live settings, on the turbos it recorded, with
no money.

## What is traded on paper

| What | On which signals |
| --- | --- |
| Each rule in shadow | Those the TA engine raised for it that day |
| Each live rule | The same, beside what it really traded |
| The signals WATA received | Every signal the trader got, from TradingView or from a live rule, those of a day when entries were paused included |

Nothing needs to be started. WATA needs its [price recorder](../signals/recorded-prices.md#record-saxos-turbos) running
during the day and the setting **Backtests** on. A rule gets its first day on paper the night after you put it in shadow.

## Read its days

On the page **Backtests**, choose **Paper trading**. Each rule has:

- **Edge Watch**, in one line: whether its trades on paper still look like its backtest, once the rule has a
  [reference](#edge-watch-broken-or-just-unlucky). **Why** leads to the figures.
- **Its days on paper**: one line a day, with its result and its trades, the newest ten first. Each is a small backtest of
  its own, which opens with its chart and its trades. Each starts from an account of its own: 1,000 €, or for a live rule
  what your account was worth that morning.
- **Report**: every day since the rule was made, in one run, with one account carried from day to day. It is made again each
  night. **Make it now** does not wait for the night.

Read the report rather than the days: a single day says almost nothing. It has no random entries; to set it against chance,
open it and choose **Run again with changes**.

A day marked **Older code** was made before a release changed how backtests trade. It is made again by itself after the
close. Days are kept for two months, those of a live rule for as long as it is live. If WATA was stopped, it catches up the
weekdays of the last five days.

## Edge Watch: broken, or just unlucky?

Every strategy has bad weeks. **Edge Watch** tells whether this one is within what its backtest led to expect.

It needs a **reference**: a finished backtest of the same strategy, which you choose. For a rule, make a run with
**Start from a signal rule**, then **Set as the rule’s reference** in its menu. For the signals WATA received, make a run
that replays them, then **Set as the live reference**. WATA draws the days of the reference again and again to see where its
trades could have gone, and sets the trades made since beside that.

| Verdict | What it means | What to do |
| --- | --- | --- |
| **Too early to tell** | Fewer than 10 trades since the reference | Wait |
| **As expected** | The result is among those the reference could give | Nothing |
| **Better than expected** | It did better than nearly all of them | Nothing. Luck runs both ways |
| **Worth watching** | Its result, its deepest fall or its run of losses is one that fewer than one in twenty had, or it is half way to **Broken** | Look at the last trades, and take less risk if you have a doubt |
| **Broken** | The trades look like random entries, no longer like the reference | Take the rule off live, or pause the entries, then look for what changed |
| **No edge over random entries** | The reference itself does no better than chance | Choose another reference, or another strategy |
| **Cannot be watched** | Its reference holds fewer than 10 days or 15 trades, or was removed | Choose another one |

You see it on the rule's page for its own trades, and on the page **Performance** for your other real trades, once a live
reference is set. **Broken** is a test that is wrong one time in twenty at most when nothing is broken.

WATA tells you on Telegram when a verdict turns to **Worth watching** or **Broken**. It stops nothing unless you ask for
[the edge guard](../trading/protections.md#stop-when-a-strategy-no-longer-works), which waits for 20 real trades and a
reference of 30 trades over 20 days.

> [!IMPORTANT]
> The reference must be made with what trades today. After a change of the script, its inputs, its bars or your live
> settings, make a new run and set it as the reference.

## Live, paper and backtest, side by side

Once a rule trades with money, **Live, paper and backtest**, on its page, answers a harder question: where does the
difference come from?

1. Choose **Link a backtest**, pick a configuration that plays the same strategy, then **Link it**.
2. Choose **Switch its nightly on**, so that each new day has its backtest.

Day by day, the panel then shows up to four tracks:

| Track | What it is |
| --- | --- |
| **Backtest** | The script run again on the recorded bars |
| **Calibrated** | The same run, with the delays and the prices that your live trades measured |
| **Paper** | The signals the engine raised, traded as WATA would have |
| **Live** | What WATA really traded at Saxo |

Between two tracks, the panel puts each trade in one place: a signal that one side never had, another turbo, another price,
another exit. From backtest to paper, a gap comes from the signals (late bars, a script that behaves otherwise live) or from
the settings: WATA does not check that the backtest you linked has your live ones. From paper to live, it comes from the
orders: prices, delays, refusals.

**What the live trades measure** lists the delays and costs found. **Make a run with them** opens a new backtest filled in
with them: it is the most honest one you can have.

## The signals WATA received

If your signals come from TradingView, you have the same tools without a rule. **Paper trading** holds their days and their
report, and the page **Performance** shows, under **Paper days of the signals received**, what each day made for real and on
paper.

While the entries are paused, this tells you what you would have made.
