# Trying a change

## Contents

1. The experiment
2. A request that changes one thing
3. A script change
4. Screening before a backtest
5. The run
6. A sweep

## 1. The experiment

`exp_new`, before anything is run or looked at for it:

```json
{
  "title": "Flat-market filter on the kernel's slope",
  "hypothesis": "Skipping entries while the kernel's slope is under 0.15 cuts the losing streaks of back-and-forth days without costing the straight ones their gains.",
  "family": "kernel vwap",
  "motivated_by": ["2026-11-02", "2026-11-10"],
  "criteria": [{"figure": "beaten", "bound": "at_least", "value": 95},
               {"figure": "worst_drawdown", "bound": "at_least", "value": -15},
               {"figure": "trades", "bound": "at_least", "value": 30}],
  "plan": "The brief's limits on backtest_days: every eligible day at 3 % or more, lowest above -10, losing_streak 3 at most, no one_trade day, and no day that passed may fail. One run, then neighbours and stress.",
  "task_id": "<the task's id>"
}
```

When it corrects a cause that recurs, add `cause` (one of the day map's) and `about` (the strategy whose days those are, as `day_map` part `causes` names it): the cause's page then lists what was tried against it, and whether it came back. `motivated_by` takes 20 days at most: the newest noted ones.

- `family`: the one that exists when the idea is the same. A name close to it is refused: take the existing one, or say `new_family` true when it really is another idea. The answer gives its trials so far and how its kept conclusions held: a family that keeps failing on later days needs a better reason than one more filter.
- `motivated_by`: every day the idea was drawn from: the failing ones, and the passing ones that showed the same mechanism. The result is judged without them. Days looked at only to check the idea are named in `plan`.
- `criteria`: six at most, set now. `worst_drawdown` is 0 or below, so "no deeper than 15 %" is `at_least` −15. It is measured from one day's end to another's: a run that fell 12 % inside a day and came back shows 0. On a run, these are measured: `total_percent`, `trades`, `days`, `win_rate`, `profit_factor`, `worst_drawdown`, `sharpe`, `beaten`, `edge_t`, `family_deflated`.
  - `sharpe` is a year's, measured from 20 days only.
  - A candidate taken from a sweep (section 6) has four more: `held_out_percent`, its own result on the days the sweep held out; `walk_forward_percent` and `pbo`, the sweep's; `deflated_sharpe`, only when it is the best of the days chosen on, which the plateau's value often is not. Any other candidate has none of the four.
- `plan`: what no criterion holds, in figures: the brief's daily limits, day by day; no day that passed may fail; the days outside `motivated_by` meet the goal on their own; and for a sweep, that the value kept stands on a plateau, not on a knife edge.

## 2. A request that changes one thing

`backtest_start` takes **today's live settings**, then the defaults, then `changes`. It knows nothing of the baseline. To change one thing only:

1. The baseline's `settings_changed` (its part `summary`) are its own differences from the live settings of its day: they start `changes`.
2. The live settings may have moved since. Once per task, set the values of its part `settings` against `backtest_options` (`fields`: each setting by `name`, with its live `value` and its bounds): every other value that differs goes into `changes` too. That answer is long, and what it shows holds for every run of the task.
3. `changes` = those, plus the settings the brief fixes, plus the change being tried. Think of `capital`, `slippage`, `exit_slippage_percent`, `signal_delay_seconds`, `order_seconds`, `execution` and `fill_price`: they are a run's own.
4. `source` from the baseline's `asked.source`. It is answered as maps, and asked as lists:

```json
{
  "name": "Flat filter 0.15 (iteration 3)",
  "from": "2026-10-15", "to": "2026-12-08", "indice": "us100",
  "source": {
    "kind": "pine",
    "script": {"id": "<script id>", "version": 2},
    "asset": {"provider": "capital", "key": "US100"},
    "side": "bid",
    "bars": {"type": "time", "timeframe": "1"},
    "inputs": [{"id": "in_0", "value": 9}, {"id": "in_31", "value": 0.15}],
    "alerts": [{"title": "In Long", "action": "long"}, {"title": "In Short", "action": "short"},
               {"title": "Exit", "action": "close-position"}],
    "alert_calls": "ignore"
  },
  "changes": {"slippage": 0.005, "stoploss_percent": -7, "history_days": 1},
  "baseline": {"repetitions": 100}
}
```

Copy `side`, `bars`, `alert_calls` and `confidence_plot` as the baseline had them. Range bars are `{"type": "range", "ticks": 60}`: copy its own. Leave `from_rule` out when the baseline names one of the operator's rules (only Claude's may be named): the rule's `history_days` is among the baseline's settings, so write it in `changes`.

5. Once the run is done, read its part `settings` against the baseline's: only the change may differ, or the two runs compare two things. When only the days were to change (a review, a twin on today's code), the same `configuration` in both summaries says it at once. A setting you forgot: say it, and make the run again. One that `changes` does not take (`confidence_bands`, `time_periods`, `closed_dates`): ask for the baseline's own request once more, without the change (one backtest), and compare with that twin from then on.

A baseline that replays the signals WATA received (`kind` `journal`) has no script to change: its levers are the settings, and its `chart` is copied. One that replays a rule's own signals (`ta_signals`) cannot be asked from here: rebuild it from the rule's script, inputs and alerts (`rule_list`), and check it gives the same trades first.

## 3. A script change

1. `pine_get(script_id, version)`: the version the baseline ran, not the newest.
2. Make the smallest change that tests the hypothesis. Give a number an input whose neutral value leaves the script as it was; a change made of new alerts is neutral while they are mapped to `ignore`.
3. **Declare new inputs after the last one.** Inputs are `in_0`, `in_1`… in the order they are declared: one added in the middle renumbers those after it, and the request would set the wrong ones.
4. Keep the alerts' titles: the request maps them. A new event is a new `alertcondition()` with its own title, mapped in the request.
5. Read only what was known at that bar: no `barstate.isrealtime`, no value from the future; a longer timeframe is held with `fixnan(request.security(…))`. `request.security` reads WATA's assets only.
6. `pine_check(source)`, then `pine_save(source, name="Claude · <script> · <idea>", description=…)` the first time, `pine_save(source, script_id=…)` for the next versions. Tell the operator the script, its version and what changed.
7. `pine_rule_check(script_id, version, asset, bars, side, inputs)`: a script that repaints makes a backtest that lies. `repaints` or `blocked` stops the trial there. Without its run test it only repeats what `pine_check` said.
8. Prove the copy: with the change neutral, `pine_signals` on one day must give the same list as the script it was copied from.

## 4. Screening before a backtest

A backtest is counted; a look is not. The Pine studies take maps where a request takes lists: `inputs` `{"in_0": 9, "in_31": 0.15}`, `alerts` `{"In Long": "long", "Exit": "close-position"}`, `bars` `"1"`, `"10S"` or `"R60"`; give them the baseline's `side` and `history_days` too. On every failing day and as many passing ones:

- `chart_view(day, asset=…, bars=…, side=…, script_id=<new>, version=…, inputs=…, rows=30, picture=false)`: the new script's alerts on that day, each with its price and what followed. Beside the baseline's trades of the day, it says which entries went and which came.
- `pine_signals`, with the old version then the new one, to count over more days than you would look at. A day of a talkative script is 15,000 characters, in UTC and without prices. `pine_compare` sets a script beside TradingView's signals, not beside another version.

What does not change the failing days goes no further. Neither does what silences the passing days' best entries.

Every variant looked at is a trial of the family: `exp_trials(experiment_id, trials, note)` with what was tried, on which days. The one that goes on to a backtest is counted by its run: leave it out.

## 5. The run

- `backtest_start(experiment_id, request, task_id, idempotency_key)`. Give each request a key of its own: sent again after a call that timed out, it gives the same run and not a second one.
- `backtest_wait([run_id])`, again until it is done. A run that fails has counted: read its `failure` before asking again.
- `backtest_result` part `summary`: `verdict` is the bar, check by check.
- `backtest_days(run)` for each day's result and `risk`, set against the baseline's table; `backtest_compare([baseline, run])` to have both runs' days side by side.

First name the trades the change altered. When the two runs traded alike, the idea was not tested: `inconclusive`, and a value that acts on these days, or another idea.

Then say it in three lines: the failing days before and after; the days that passed and no longer do; the deepest day. Then what is left of the budget, and the same three lines in `task_note` before the next run.

## 6. A sweep

To choose a number for an idea that already helped, never to find an idea. Only where the brief allows it.

- One axis, two at most, few values, wide enough to show a shape: `"sweep": {"axes": [{"kind": "input", "name": "in_31", "values": [0, 0.1, 0.15, 0.2, 0.3]}], "held_out": 0.3, "walk_forward": {"train_days": 12, "test_days": 4}}`. `kind` is `setting` or `input`; 12 values an axis and 64 combinations at most.
- One backtest of the budget, but each combination is a trial of the family: a wide sweep makes everything after it harder to believe.
- Read part `sweep` in this order: `held_out` before `tuning`, `plateau` (`knife_edge`, `robust_values`), `walk_forward`, `pbo`, `deflated_sharpe`.
- Take the plateau's value (`robust_values`), not the best cell.
- A sweep has no random entries. The chosen cell, by its `cell` number, becomes a run with `backtest_derive` kind `cell` (one more backtest): that run is the candidate. Asked with `backtest_start` instead, it would not know its sweep, and the sweep's four figures would be missing from its conclusion.
