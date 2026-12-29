# Diagnosing the days

## Contents

1. Which days fail
2. Their profile
3. One day, step by step
4. Causes
5. Grouping, and the days that passed
6. What the map says
7. A question about one day

## 1. Which days fail

`backtest_days` (60 a page) gives each day's `day_percent` and `risk`, in points of the turbo, the day's trades compounded. The account moves less when the stake is cut (a cash reserve, `time_periods`): the summary's `money.return_percent` says by how much over the run.

| The goal says | Read | The day fails when |
|---|---|---|
| a target of X % a day | `day_percent` | it is under X |
| no deep drawdown in the day | `risk.lowest`, how low it went at a close; `risk.lowest_within`, with the worst of the trade held; `risk.drawdown`, its deepest fall from its own high, said when it is deeper than `lowest` | one is under the limit |
| no losing streak near the cap | `risk.losing_streak`, `risk.to_cap` (points left above `max_day_loss` at a close; 0 or less, it was reached). With a trade held, the margin is what `risk.lowest_within` leaves | the streak is too long, or the margin too thin |
| no day saved by one trade | `risk.one_trade`, `risk.without_best` | `one_trade` is true |

A field that is absent says nothing happened: no `losing_streak` means no loss. A day with no trade fails a daily target in its own way: its signals say why.

Write the table once, and keep it: day, result, lowest, drawdown, streak, margin to the cap, one trade, kind of day, cause. Every trial is read against it.

A run whose days end on their first or second trade shows few drawdowns because it stopped, not because its entries are good. Its `caps_off` run tells, for one backtest: make the baseline's when the budget has ten or more, else wait for the candidate's.

## 2. Their profile

`regime`: `gap`, `range`, `volatility` in percent, `efficiency` (near 1 straight, near 0 back and forth), `us_open` (its first half hour), `news`. `labels`: the session's `shape` (trend_up, trend_down, reversal, range, mixed), `size` (quiet, normal, expansion) and `gap`. An older run has `day_type` instead. `day_map` part `day` adds what was known at the open.

**Caps hit.** The summary's `signals.refusals` counts what stopped the entries over the run. On one day, `backtest_signals(run_id, day, fate="refused")` names it in `rule`: `day_profit` (the target was reached), `day_loss`, `max_trades`, `cooldown`, `loss_streak`, `day_drawdown`. The other refusals, such as a signal outside the trading hours, are no cap.

**What a rule may read, and when.** Most of a profile is known only after the close. It explains a day; it cannot choose what to do in it.

| Known | From when |
|---|---|
| the gap, the session before, the releases scheduled | the open |
| the time of day, the volatility and the range so far, the distance to an average, a longer timeframe's closed bars | each bar |
| the US open's first half hour | 10:00 in New York |
| shape, size, efficiency of the whole day | after the close: never in a rule |

## 3. One day, step by step

1. **See it.** `chart_view(day, run_id, rows=60)`: the bars, the script's plots, its alerts with what price did after each, the run's trades (their times in UTC, everything else in the trading timezone), the signals that made no trade with the rule that refused them, and a picture. Say in two sentences what the day did. Swings of one length all day, or entries at every turn, are no market's: [robustness.md](robustness.md), section 5, before anything is built on them.
2. **Its trades**, `backtest_trades(run_id, day, order="worst")`; a run of few trades, all of them in one call, without `day`. For each loss: entered with the swing or against it, how far the swing had gone, `max_performance` before the loss, `exit_group`, minutes after the US open.
3. **Zoom** on the hours lost, on the script alone: `chart_view(day, asset, bars, side, script_id, version, inputs, alerts, start="HH:MM", end="HH:MM", rows=30, picture=false)`. Half an hour of 1-minute bars in 30 rows is a row a bar, and the answer a third of the run's, which lists the whole day's trades and signals whatever the hours. Start five minutes early: the alert of an entry at 08:00 is on the bar before. What did the indicator do just before the entry?
4. **Its signals** that made no trade are on the chart, the `unpriced` too (no turbo was recorded then): `backtest_signals(run_id, day, fate="refused")` only when `cut` says some were left out. A good signal refused is a cause too.
5. **The turbo**, when a loss does not fit the index's move: `backtest_trades(..., candidates=true, limit=3)` shows what else could have been bought, its spread and its distance to the barrier.
6. `data_bars` only when the chart leaves a question, on one day, with `interval_seconds` of 300 or more.

Then the run as a whole, when it has 30 trades and 10 days at least: `backtest_result` part `autopsy` says what separated winners from losers using only what was known at entry, chosen on the first days and tested on the later ones. What held there is a hypothesis for an experiment, never a result.

## 4. Causes

The day map's own words, for `day_map_note`:

| Cause | How it shows | Levers that speak to it |
|---|---|---|
| `late_entry` | the entry comes after most of the swing, `max_performance` near 0 | an earlier trigger, a limit on the distance to the average |
| `early_exit` | the result is far under `max_performance`, or the swing went on after the exit | `trailing_activation_percent`, `trailing_drawdown_percent`, the exit alert |
| `stop_tight` | stopped, then the move went the trade's way | `stoploss_percent`, an entry closer to its invalidation |
| `stop_wide` | losses run to the stop without ever coming back | `stoploss_percent`, an exit alert when the reason to be in is gone |
| `whipsaw` | longs and shorts lose in turn inside a range, `efficiency` near 0 | a flat-market filter, hysteresis. `cooldown_after_loss_minutes` lets the reversal through: it is bought on the signal that closes the loser |
| `against_trend` | entries against a straight day | the slope of a longer timeframe |
| `gap` | the losses come while the gap fills or extends | a time window, the gap itself |
| `release` | the losses surround a scheduled release | `news_window` and its minutes |
| `no_signal` | the day moved and the script raised nothing | the alert's condition |
| `overtrading` | many trades, small results, the spread paid each time | `max_trades_per_day`, a stricter condition |
| `spread` | the trade starts far below 0 | `max_spread_percent`, `turbo_min_price` |
| `unpriced` | the signal found no recorded turbo | none: it is the data's, say it |
| `knock_out` | the barrier was reached | `turbo_min_price`, `turbo_max_price` |
| `streak` | several losses of one cause in a row | the cause first, then `max_consecutive_losses` |
| `deep_drawdown` | the day neared its cap | the cause first; a tighter cap only hides it |
| `one_trade` | one trade made the day | what the other trades lost to |
| `worked` | the day went as the strategy means it to: say what made it so | |
| `other` | said in words | |

A cap (`max_day_loss`, a breaker, the target) shapes a day without giving its entries an edge. Look for the cause in the entries and the exits before touching a cap.

## 5. Grouping, and the days that passed

Group the failing days by cause, then look for what they shared **that was known in time**. Before writing a hypothesis, count how many passing days shared it too:

> 4 of the 5 failing days had their first loss within 20 minutes of the US open. 11 of the 33 passing days traded then as well, for +14 points in all: a window that closes those minutes costs that.

A filter that would have silenced as many good trades as bad ones is not a hypothesis worth a backtest.

One failing day alone names no cause to chase. `day_map(part="causes", about)` says how often each cause was noted on the strategy's other sessions, and what measures it there. Look for the same mechanism on the days that passed, in their `risk.lowest_within`: a day saved by its next trade had it too. Found on two others, it is a cause; found nowhere else, it is noted.

## 6. What the map says

- `day_map(part="similar", day)`: the sessions most like it, as a whole and by how they started, each with its best and worst configuration. `day_map(part="day", day)`: every configuration tested on it.
- `day_map(part="kind", shape|size|gap|before)`: every configuration on the sessions of that kind, and `check`, whether ranking them that way held on later sessions.
- Leave out what the brief refuses: a session outside its dates, a result marked `turbos` `modelled`, or `bars_of` another history.
- What worked on the days like it is a first hypothesis. Its day count goes with it, always. Rows of one `experiment` are variants of one idea: count them once. With one or two ideas tested, there is nothing to learn from it yet.

## 7. A question about one day

"Pourquoi ce jour n'atteint pas l'objectif", "what happened on 11 December": no task, no backtest, one answer. In order: `backtest_days` of the whole run, the day's chart, the run's trades, one zoom on the hours that made or lost the day, `day_map` part `day` for what was already noted on it, then your own `day_map_note`, `about` the run's configuration.

Answer with: the day against the goal, when one is known; each trade, when it was made and what it did; why the day went there; the other days of the run that did the same, or that none did, since one day proves nothing. Then offer to iterate, asking for the backtests and the hours.
