# Notes, conclusion and report

Write them in the operator's language; the next hypotheses, which the queue keeps, in English. Every figure comes from a tool's answer in this work, or is worked out from one and said to be.

## The notes

`task_note`, 4,000 characters at most. After each backtest, three lines: the run, what it changed, what it did to the failing days and to the others. Once the iteration is decided, the whole of it. The next reader has nothing else, and WATA's page draws it as Markdown, where a fact a line takes a dash:

```
Iteration 3 · experiment 3f9a1c · run 20261222-101500-ab12cd
- Hypothesis: skipping entries while the kernel is flat avoids the whipsaws of the failing days.
- Change: script "Claude · Kernel VWAP · flat filter" v2, new input in_31 = 0.15 (0 leaves it as it was).
- Failing days: 2 Nov -21.3 -> -6.1 · 10 Nov -15.6 -> -9.8 · 7 Dec -11.7 -> -11.7 (untouched)
- Other days: 32 of 33 still at target; 18 Nov falls from +3.4 to +1.2
- Worst drawdown in a day: -11.7 (was -21.3), on 7 Dec
- Robustness: neighbours a plateau 0.1 to 0.2; stress not done
- Decision: not kept yet. 7 Dec has another cause (entries against a straight rise).
- Left: 31 of 40 backtests, 6.5 h
- Next: experiment on the slope of the 15-minute average, motivated by 7 Dec and 24 Nov.
```

A chat that stops between two iterations ends the same way for the operator, shorter: where the goal stands and on how many days and trades, what is left, the next step.

## The conclusion

`exp_conclude` for every open experiment first. Then `task_done`:

- `conclusion` (4,000 characters): the goal reached or not, by which run, on how many days, and what it rests on. "The goal is not reachable without overfitting" is a conclusion: say what shows it.
- `runs_kept`: the runs that show it, 20 at most.
- `next_steps` in words, 2,000 characters.
- `next_hypotheses`, three at most:

```json
[{
  "title": "Slope of the 15-minute average as a direction filter",
  "hypothesis": "Entries against a 15-minute average that moved more than 0.1 % in the last hour lose more often than the others, on days that did not suggest it.",
  "family": "kernel vwap",
  "rationale": "7 Dec and 24 Nov lost four trades of six against a straight rise.",
  "criteria": [{"figure": "beaten", "bound": "at_least", "value": 95},
               {"figure": "worst_drawdown", "bound": "at_least", "value": -15}],
  "motivated_by": ["2026-11-24", "2026-12-07"]
}]
```

Its `criteria` are an experiment's ([trial.md](trial.md)). Write a daily limit in the hypothesis: no criterion holds one.

`not_queued` in the answer: the research queue was full. Tell the operator, who may file them.

## The report

```markdown
# <Baseline's name>: <goal reached | reached on these days, not proven | not reached | not reachable without overfitting>

<Five lines at most, which can be read alone: the verdict, on how many days and trades, what it does not repair, and what the operator has to decide. A result too good to be true says so here.>

## What was tried
| # | Hypothesis | Change | Failing days | Other days | Worst drawdown in a day | Robustness | Decision |
|---|---|---|---|---|---|---|---|

## The best candidate
<Script and version or settings, its run id, what it changes from the baseline. Proposed, not applied: the operator applies its settings from the run's page, its script from Signal rules.>
<Each limit of the brief, with the baseline's figure and the candidate's.>

## Which days it suits
| Kind of day | Days | Mean | At target | Worst drawdown | Reading |
|---|---|---|---|---|---|
<By `shape` or `gap`, from the candidate's `backtest_days`: `labels`, `day_percent`, `risk`. Every row with its day count, and the kinds these days did not hold. Under ten days: a hypothesis, said so.>

## What remains unexplained

## What it rests on
<Eligible days, trades, days recorded in part. Recorded turbos only start on 2026-10-13.>

## The budget
<Backtests used and left, hours left.>

## Sent to the research queue
<The hypotheses, or none.>

## MCP gaps
<What the tools could not do, and what it would have changed. Leave out when none was met.>
```

No candidate deserves to be proposed? Say so in that section, with the closest one and why it was refused. Give the days a table when they are the point: day, before, after, cause.
