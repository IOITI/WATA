# Before keeping anything

## Contents

1. The bar
2. The goal, beside the bar
3. The tests, in order, and what they cost
4. What a ban of the brief excludes
5. Too good to be true
6. What a result may be called
7. When to stop

## 1. The bar

WATA judges each run check by check: `verdict` in `backtest_result` part `summary`, each `pass`, `fail` or `open` (not measured, so not passed). Its sentence names the checks that fail.

| Check | A run passes when |
|---|---|
| `sample` | it has 30 trades and 20 days at least |
| `data` | 10 % of its trades at most are priced off the recorded quotes |
| `random` | it beats 95 % of its random entries at least |
| `edge` | at its best horizon, a t of 2.6 at least and 95 % of random moments beaten |
| `family` | its Sharpe ratio is 95 % likely to be real once deflated by the trials its family had made by then |
| `motivated` | it stays above 0 without the days its idea came from |
| `stress` | it stays above 0 with each order one step later and dearer |
| `model` | on modelled turbos only: a model check was made |
| `code` | it was made with today's code |

A sweep has its own: `held-out` (its best stayed in the better half on the days held out), `plateau` (its best is no knife edge), `overfitting` (a probability of 0.5 at most), `deflated` (95 % at least).

Two of them mislead when read fast. `family` does not count the trials made after the run: the more came since, the kinder it is. `random`, under a day's target, compares totals that all stop near the target: a small change of the total moves the share beaten by several points. Judge the candidate by it, not its variants.

## 2. The goal, beside the bar

The bar knows nothing of the brief. Hold the candidate against it by hand, on every eligible day, from its `backtest_days`:

- each limit of the brief, day by day;
- the days that passed before: none may fail now;
- the days outside `motivated_by`, on their own;
- the days recorded in part, on their own.

`exp_conclude` answers each criterion with `met`. `null` means the figure was not measured on that run: read it yourself and say it in the notes.

## 3. The tests, in order, and what they cost

Stop at the first one that fails: the ones after it would spend backtests on a candidate already refused.

| Test | Call | Costs | Read |
|---|---|---|---|
| Did the change act? | `backtest_compare`, then the trades of the days that differ | nothing | the trades it altered, named. No day differs, or a stop that closed no trade in either run: nothing was tested, whatever the total |
| Its own verdict | `backtest_result` part `summary` | nothing | `verdict`, `research`; `result.stress.without_best_days`: what is left without its best days |
| Without the day's caps | `backtest_derive` kind `caps_off` | 1, one trial | the candidate's part `decomposition`, then that run's own days |
| A later start | `backtest_start`, the candidate with `trading_start_hour` later | 1 each, one trial each | does the goal hold when the first entry comes elsewhere in the day? |
| Neighbours | `backtest_derive` kind `neighbours`, `parameter` the number that was chosen | 1 backtest each, a trial per value | part `sweep`: `plateau.knife_edge`, and the totals on each side of the candidate |
| Stress | `backtest_derive` kind `stress` | 1 | the candidate's `stress` check, read again |
| Bar sizes | `backtest_derive` kind `bar_sizes`, `sizes` such as `["R45", "R90"]` | 1 and one trial per size | part `sizes`: the edge of each, `choices`, `same_trades` |
| Exits in two parts | `backtest_derive` kind `two_parts`, `changes` such as `{"first_target_percent": 6}` | 1, one trial | part `twin`: `helped` beside `cost`, then the days and the worst drawdown |
| Entries with a limit | `backtest_derive` kind `limit`, `changes` such as `{"limit_percent": 0.5}` | 1, one trial | part `twin`: the `edge` of the entries left out beside that of the ones kept, then the trades |
| A limit, the harsher case | the limit's run, kind `limit`, `changes` `{"limit_paid": "limit"}` | 1, no trial | does it hold with every fill paid at its limit? |
| Fill noise | `backtest_derive` kind `noise_stress` | 1 | `result.noise`: `lowest` and `median` by level. A total that changes sign at 0.3 % rests on its fills |

A variant made to test the candidate (a later start, a neighbour, later orders) is held to the brief's goal, not to the whole bar. Nothing is chosen on it: a variant that does better is another hypothesis.

A brief of fewer than ten backtests cannot pay for them all: leave out the start from noon first, then the fill noise. A test left out is said, like a check that stays open.

**Two parts and a limit.** Only for the failures they answer: winners given back (`early_exit`, `whipsaw`), a price that ran away before the purchase (`late_entry`, `spread`). Three things to know before proposing one:

- WATA trades by neither today. A run with one is a study: it cannot be a rule's reference, nor be set beside live trades, and the operator is told so.
- How a limit is filled is a model (`assumed` names it): WATA has never sent one. A result that only the kinder case holds is not kept.
- Part `twin` pairs the trades by signal until the day parts ways, and counts the rest by day alone. Under 5 trades or days in a group, it says too little to choose.

**Caps off.** Needed whenever a target, a loss cap, a breaker or a cooldown was changed, when the goal is itself a cap, and first of all when most days end on their first or second trade: the day's target then hides what the entries do.

- `entries_add_without_caps` near 0 or below: the entries add nothing, the caps made the result. The candidate is refused. The tail says how often a day would end at −5, −10 and −25 %.
- A good total is not enough. Read `risk.drawdown` and `risk.losing_streak` in that run's `backtest_days`, then the trades of the two days it fell deepest. Losses in a row late in a day are the drawdown the candidate only escaped by stopping early. That does not refuse it: go on to the later start, which says whether the goal survives them. The report says the weakness is still there, and it is the next hypothesis.
- Its totals compound the turbo's points, and soon mean nothing. In euros, read `money.final` of that run's summary.
- That run is a diagnosis, never a candidate: the day map leaves it out.

**A later start.** For a candidate that makes its day with one or two trades: once from noon, once from the first whole hour after the US open (16 in Paris, 10 when `market_timezone` is New York's). A goal reached only by the first entry of the morning rests on one moment of each day.

**Neighbours.** Every number chosen needs them: a setting, or the input a script change added. No number chosen, no neighbours. The request must have given that input a value. They start from today's live settings and the run's `changes`: one more reason for `changes` to be complete. The grid gives totals and drawdowns, not days: to hold a neighbour against the brief's daily limits, make it a run (kind `cell`).

**Bar sizes.** For a candidate whose bars were never questioned, or one whose cause of failure is noise (`whipsaw`, `overtrading`, `stop_tight`). `backtest_result` part `sizes` before asking: its `offered` gives sizes with their bars a day. Two are enough to see a slope, one smaller and one larger. Then read, in this order:

- the edge of each size's entries: a size without an edge is out, whatever its total;
- `same_trades`: a size that takes half the same entries or more is the same idea, sooner or later, and proves nothing new;
- `choices`: the size best on the earlier days (`best`), and what it made on the later ones (`best_later`, `later_place`). A `knife_edge` is refused;
- `assumed`: a size finer than the prices recorded (more than half its bars end in ten seconds where another ends) is a diagnosis, never a candidate.

The inputs are the same on every size: a length of 20 bars covers less time on smaller ones. Tuning them again is another hypothesis, and more trials.

**Another strategy beside it.** For a cause that keeps coming back on one kind of session whatever is corrected (`against_trend`, `streak`, `deep_drawdown`). No backtest: `portfolio` reads the runs that are there.

- `portfolio` part `partners`, `about` the strategy and its `cause`: ranked on the earlier sessions, so read `later` before believing a rank, and `screened`. `hypothesis_only`: under ten sessions, it proves nothing. `nobody`: no configuration wins there, and no portfolio of these would mend it. Say so, it is a result.
- Then part `try`, `members` the pair with their shares: `judged` first, then the worst drawdown and the sessions lost beside the base alone, `against_best`, and the pair's `correlation` and `copies`. A total under the best member's is the price of a smoother account, never a gain.
- What is worth keeping is a hypothesis like another: `exp_new`, `portfolio_save` in it with `screened`, `exp_conclude` with its id as the candidate. `kept` has it judged on the days after it, against the member that had done best alone.
- WATA trades one strategy an index today. A portfolio is a study: say so to the operator.

**Without its motivating days.** `research.motivated` gives the total. Look at the daily goal without them too: a change that repairs the five days it was drawn from and leaves the others as they were has been fitted to five days.

## 4. What a ban of the brief excludes

A ban binds what is tried and chosen. A test that chooses nothing was said in the restatement, where the operator could refuse it. Not said there: say it before asking for it.

| The brief forbids | Leave out | Instead |
|---|---|---|
| another slippage | any run asked with another one | `stress` and `noise_stress` stay: they ask whether the result survives dearer fills. Refused, their check stays open; one run with `order_seconds` and `signal_delay_seconds` raised, at the same slippage, tells part of it |
| sweeps, on this data | a request with `sweep`, kind `neighbours` | the value on each side, each a run of its own, and nothing chosen on them. `stress` and `noise_stress` are grids that choose nothing |
| modelled turbos | kind `model_check`, `turbos` `modelled` | nothing: the recorded days are all there is |

## 5. Too good to be true

A market does not give this. Suspect the prices, a repainting script or a value from the future, before the strategy is believed:

- an `edge` with a t above 10, or two signals in three right after five minutes, over a hundred signals or more;
- no losing trade in twenty;
- a run without its caps that doubles in a day.

Then `pine_rule_check` with its run test, and `chart_view` on two days with its picture. Look for:

- entries at the very turn, again and again: the script repaints, or reads ahead;
- swings of one length all day, one day like the other, no change of pace at the US open: these prices are no market's;
- a turbo that does not follow the index, in the trades' prices.

Until it is explained, ask for no more backtests on it: they would rest on the same fault, as the baseline does. Conclude `inconclusive`, and say it in the first lines of the report, the baseline's doubt included: the operator can set one of those days beside another provider's chart. Later days of the same prices prove nothing before that.

## 6. What a result may be called

| Call it | Only when |
|---|---|
| working | the goal is met, every check passes, it holds without its motivating days, it stands on a plateau, it beats random entries |
| reached on these days, not proven | the goal is met, but the days or the trades are too few for the bar, or a check is open. Nothing else failed, `random` apart when a day's target caps every total: its `caps_off` run must then beat 95 % of its own random entries, and both shares are said |
| fitted to its days | it wins on the days that motivated it and not on the others |
| a peak | its neighbours do much worse |
| no better than chance | random entries do as well |

Say the days with every one of them. No failing day in n still allows a true rate of failing days of about 3/n: 38 clean days leave room for one bad day in thirteen. "Every day" on a few weeks is a description, not a promise.

## 7. When to stop

Going on would need overfitting when:

- the only changes left name a date, or an hour seen on one day;
- each gain comes from fewer days than the one before;
- each fix breaks a day that passed;
- the neighbours of every candidate fall;
- the family's trials have grown so many that no result could still pass its `family` check.

Then the goal is not reachable without overfitting on these days. Say what the evidence supports instead: the shallowest drawdown at the same target, or the target reached under the drawdown asked.
