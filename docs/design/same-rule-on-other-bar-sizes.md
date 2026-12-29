# The same rule in shadow on other bar sizes

A design, not built. It waits for a decision. It follows release v1.7.0, whose bar sizes compare backtests: this would keep the comparison going on days nobody had seen.

## What it would do

From a signal rule's page, keep one or two copies of the rule in shadow on other bar sizes. Each copy is an ordinary shadow rule, named after its parent, never live. The rule's page gets a table of the family: the parent and its copies, their days on paper side by side, on the sessions they all have.

## What it costs

All the shadow rules share one runner. Its memory is what they share out (`trade.config.ta_engine.shadow_runner_memory_mb`).

| | A larger size | A smaller size |
|---|---|---|
| Bars | fewer: twice the range makes about a quarter of them | more: half the range makes up to four times as many |
| Memory | little | in proportion to its bars, and twice that while the engine checks the rule's run against a whole one |
| Time | none to speak of | a new bar still takes about a millisecond; the load at the daily restart and the check every ten minutes run over all the bars |

Shadow rules run after the live ones, within `shadow_seconds_per_tick` of each ten seconds: a copy that is too heavy delays the other shadow rules, never a live signal.

**How many**: two copies, one of them at most smaller than its parent. The dialog would count the bars first, as the backtests' does, and refuse a copy that would take the runner past the share of its memory the engine keeps to (60 %).

## What it says, and what it does not

- The days on paper of the copies beside the parent's, day by day: better, worse, even, and a range of the difference from whole days drawn again.
- One trial more per copy in the family's experiment. The best of three on twenty days is mostly luck, and the page would say how many days are still missing.
- A copy never becomes the live rule by itself. Going live stays one rule, by hand, with its readiness.

## What would change in WATA

- A rule names its parent (`copy_of`) and its size. The signal rules' file is read by the TA engine: a field added there puts the engine in the deploy of that release.
- The console writes the copies, follows the parent when it changes, and refuses to take a copy live.
- Paper trading, Edge Watch and the live check read a copy as any shadow rule. Nothing else changes.

## To be decided by the operator

1. Is it worth it when a run's bar sizes already show a plateau? If they do, the copies would mostly confirm it. If they show a knife edge, the parent's size is what is in doubt.
2. When the parent changes, do its copies follow it, or stay as they were? Following keeps the comparison fair, and starts their days again.
3. How much memory may the shadow runner take on this server?
