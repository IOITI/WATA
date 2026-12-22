# Intake: the brief

The brief is a research task's: a goal, its hard constraints, the levers allowed, a budget. It is the contract. Read it whole before the first call that costs anything.

## Contents

1. Where it comes from
2. What to extract
3. What to ask, once
4. The baseline
5. The eligible days
6. The restatement
7. The task
8. Taking a task up again

## 1. Where it comes from

- **Pasted as WATA writes it.** It opens with "A research task the operator left you to work on alone", then the goal in the operator's words, then "Its budget, all requests together: $… and N backtests, until … (UTC)". The goal is what stands between the two. Take the backtests and the deadline; leave the dollars and the requests' limits, which are the API agent's.
- **By its id** (`YYYYMMDD-HHMMSS-xxxxxx`): `task_get` with `task_id`, then part `notes` (Claude's) and part `requests` (the agent's).
- **Written here, with the operator.** Write it down as you agree on it; show its final words before making the task, since those are yours.

Whatever the way, look at `task_get`'s list first: the same goal may already have a task.

## 2. What to extract

| Field | What it holds | When it is not said |
|---|---|---|
| Baseline | a run id, or enough to find it with `backtest_list` | ask, unless one run alone fits |
| Daily target | a figure on each day's result, such as at least 3 % | ask: without a goal there is nothing to reach. A day a few hundredths short counts the same way before and after, and is said |
| Risk limits | how low a day may go, the losing streak allowed, the margin kept above the day's cap, no day saved by one trade | put figures on the brief's own words and say them in the restatement: a day it calls too deep sets the limit above that day |
| Date range | first and last day | the baseline's own |
| Data | which bars, which turbos | the live feed's bars (`capital/US100`) and the recorded turbos; never Dukascopy nor modelled turbos unless the brief allows them |
| Fixed settings | settings that may not move, such as `slippage` 0.005 | the execution settings and the capital stay the baseline's |
| Forbidden methods | such as no sweep on Dukascopy's data | none |
| Levers | settings, script inputs, script changes, alert logic | all four, on copies of the script |
| Budget | backtests, deadline | ask |

A constraint read two ways takes the stricter reading, said in the restatement. A `preference` of the memory adds to the brief's constraints; where the two disagree, follow the brief, which is newer, and say it.

## 3. What to ask, once

Essential: the baseline when several runs fit, the goal when it has no figure, the budget. A deadline already past needs a new one: say so and ask for the backtests and the hours together. One message, all the questions, each with the answer you would take. Everything else takes its default.

## 4. The baseline

`backtest_result` part `summary`, then part `settings`:

- `state` is `done`, `kind` is `run`. A sweep is not a baseline: ask which of its combinations.
- `turbos`, the asset of `asked.source` or `asked.chart`, `from` and `to` are within the brief's constraints. If not, it cannot be compared within them: say it, and ask for another or for leave to make its twin within the brief.
- `stale` true: older code made it. Its twin on today's code is the first backtest, and becomes the baseline.
- `settings_changed` with `live_before`: what it traded otherwise than live, then. A brief that says "same as live" is checked there, and told when it is not.
- Keep at hand its script id and version, its inputs, its alerts, its bars and side, every setting, and its day rules: `day_profit_target`, `max_day_loss`, `no_entry_above_day_profit`.

A target near `day_profit_target` deserves a word in the restatement: a day that touches it is closed there, so days at target say little by themselves, and a clean day may only have stopped before its losses. `caps_off` tells what the entries really do.

## 5. The eligible days

`data_coverage(start_day, end_day, indice, asset)` over the brief's range. A day is eligible when all of this holds:

- turbos recorded both ways (`turbos.long` and `turbos.short` above 0);
- bars of the asset the brief allows (`asset_bars` above 0);
- minutes recorded over most of the trading hours (`recorded_minutes`);
- no day of the lock box (`status`), and not today.

Then the baseline's `backtest_days`: an eligible day it tested has `status` `tested`; `no_recorded_turbos`, `no_strategy_bars` and `closed` are not. Its summary's `rests_on.partial_days` were recorded for less than 95 % of their hours: keep them, marked, and say when a conclusion leans on one.

A single day inside a range cannot be left out of a run: read the figures without it by hand from `backtest_days`, and say so.

**What these days can prove.** The bar asks for 30 trades and 20 days. With fewer eligible days, or at the baseline's pace fewer trades, no run can pass it, however good: the best verdict is "reached on these days, not proven". Say so in the restatement: such a run is concluded `inconclusive`, and the operator can have it judged on the days to come (**Backtests › Experiments**, "Judge a conclusion on later days").

## 6. The restatement

A few lines such as these, then start. When a `preference` wants fewer, keep the limits in figures, what the days can prove, the budget with its deadline, and the stress tests' fills:

> **Goal**: every day at +3 % or more, no close under −10 %, no more than three losses in a row, no day up thanks to one trade alone.
> **Constraints**: 15 Oct to 8 Dec only; Capital.com bars and recorded turbos; slippage 0.005; no Dukascopy, no modelled turbos.
> **Eligible days**: 38 of 39 (one without recorded turbos); two recorded in part.
> **Levers**: settings, inputs, the script and its alerts, on copies.
> **Budget**: 40 backtests, until 09:51 UTC tomorrow (11.5 h).
> **What it can prove**: 38 days are enough for the bar, 30 trades should be too. The stress tests make fills dearer than 0.005 to see whether a result survives them; no candidate changes it.

## 7. The task

| What `task_get` shows | What to do |
|---|---|
| no task with this goal | `task_new`: `goal` the brief's own words, then a line with the figures settled here (8,000 characters at most); `backtests`; `hours` from `status`'s time to the deadline |
| a task the agent works on, named by the operator | `task_take`. `handover` in the answer: the agent ends its request under way first; read it again then |
| the same goal, worked by the agent, and the operator did not name the task | ask, in the one message of section 3, whether to take it: the agent stops working on it. Never two workers on one goal |
| a task that ended | `task_new` with `follows`: its notes and runs are read with `task_get`. It is never reopened |
| a task of Claude's still working | go on with it, below |

Within `a_task_may_ask`: a longer deadline or more backtests than it allows are cut to it, and said; a task that follows can go on. Every `exp_new`, `backtest_start` and `backtest_derive` then names the `task_id`: that is how WATA counts the budget. The agent's own backtests on the task count too.

`agent_asked` in a task taken: what the agent wanted to ask the operator. Ask it here.

## 8. Taking a task up again

Read `task_get` (the brief, what is left), part `notes`, then the experiments it opened with `exp_get`. Go on from the last note's next step; do not start again what is done. An experiment left open is finished or concluded before another is opened. To hand the task to WATA's agent, write the note first; the operator then chooses **Let the AI agent go on** on the task's page.
