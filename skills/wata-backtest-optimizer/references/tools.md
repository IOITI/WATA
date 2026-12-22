# The tools: sizes, times and refusals

`status` gives the limits in force (`limits`). Each tool's own description has its arguments.

## Keep the chat small

- Pages, never exports. Leave `format` alone: `csv` is made for a program that saves files, and one answer can fill the chat.
- `backtest_days`: 60 days a page. `backtest_trades` and `backtest_signals`: 50 a page, narrowed with `day`, `order`, `fate`.
- `chart_view`: `rows=60` with the `run_id` for a first look, then zooms on the script alone ([diagnosis.md](diagnosis.md)); `plots` names the two or three that matter. Zoomed, its `day` figures (high, low, range) are those of the hours asked; on a script alone, an alert's moves are signed by its direction only when `alerts` maps it.
- `backtest_result`: part `summary` holds the edge's table, the settings changed and the verdict. Part `edge` adds the edge by hour, by direction, by day and by what became of each signal, and is longer than the whole summary: only when one of them is the question.
- `backtest_options`: 15,000 characters, once per task.
- `data_bars`: one day at a time, `interval_seconds` 300 or more. A day of 1-minute bars is over 100,000 characters.
- `pine_run`: `points=100`, `alert_titles`, `max_alerts`.
- `exp_get` without an id is the whole journal: once a session.

## Times

- Every tool answers within 50 s. A Pine study that needs longer hands back a job: `job_wait(job_id)` until it answers. A job is kept 15 minutes.
- Pine studies run one at a time, within `study_minutes_per_hour`. A period of many days is asked in parts.
- `backtest_wait` waits 45 s at most: call it again. A run of a few weeks takes some minutes; it waits behind the operator's.
- Past the task's deadline no backtest is taken, and half an hour later the task ends by itself: call `task_done` before.

## When a call is refused

| It says | Do |
|---|---|
| runs of Claude's wait already | `backtest_wait` for them |
| the day's budget of runs is used | no run before midnight UTC: diagnose, note, or conclude |
| the request simulates too many days | fewer values in the sweep, or a shorter period the brief allows; keep 100 random repetitions |
| the task's backtests are used, its deadline is past | conclude with `task_done` |
| the experiment is concluded | open another with `exp_new` |
| the family looks like an existing one | use that one; `new_family` only for another idea |
| the period holds days of the lock box | end the period before it; `lockbox_final` takes the operator's yes |
| the entry is locked, or changes are paused | leave it, and tell the operator |
| the entry changed since it was read | `memory_read` again, then write |
| the script is the operator's | save a copy under a new name |
| the task is the agent's | `task_take`, when the operator named it |
| no such backtest | its run was removed: go by what the journal kept of it (`exp_get`), and say so |

A refusal is an answer: say it, and do not look for a way around it. A call that timed out may have worked: look (`backtest_list`, `memory_list`, `task_get`) before sending it again.

## What no tool gives

Say it as an MCP gap when it matters to the work:

- a run made again from another one's own settings with one change (its settings are copied by hand: [trial.md](trial.md));
- a day left out of a run's period;
- the days of a sweep's combination, without making it a run;
- a criterion on the days themselves, such as the share at target or the worst drawdown in a day;
- the share of trades that touched a given level, which decides everything under a day's target: count it from `max_performance` in `backtest_trades`;
- a forward check started from here on a conclusion other than `kept`: the operator starts it on the Experiments page;
- a change of WATA's settings proposed from here: the operator applies a run's from its page.
