# Reviewing past conclusions

With a few months of data, a conclusion kept today can stop holding as the market changes. The review judges each one on days it never saw.

**Whole**, when the operator asks for it.

**Short**, at the start of a working session when the newest `review.at` among the findings is more than a week old, or none has one and a finding, locked or not, claims something works. The same steps with free reads alone, step 3 stopping before its run: a conclusion that needs one is said to wait for a whole review. At most five lines, at the top of your first message, and the work starts at once. Write the statuses (step 5) while the first run is under way.

## Contents

1. Collect
2. Was it ever tested?
3. Re-check on new days only
4. Classify
5. Update
6. Report

## 1. Collect

- `exp_get` without an id, once: it is long. Take the experiments with verdict `kept`, each with its `candidate`, its `bar` and its `forward`; the `track_record` by family and by maker; the `challengers` (each candidate against the live configuration on the same later days), said beside a status and changing none. An experiment's own `review` there is the skeptic's opinion of the conclusion, not the status written here.
- `exp_get` of each kept one by its id: its hypothesis, what its notes claim, the checks that failed. The list has none of them.
- The findings that claim something works, from the session's `memory_list`: `memory_read`, ten at a time. Among them, those that tie a configuration to a kind of day: the day map judges them (step 3).

A rejected or inconclusive idea needs no review, nor does a finding that says so: nothing is claimed that later days could refute. It is tried again only when new days give a reason.

## 2. Was it ever tested?

Look once at the days the claim came from, before any new one. This can only take a claim away: it never confirms it.

- **Did the change act?** Part `summary` of its run, and of the run it was set against: the one its plan or notes name, else one of the same script over the same days in `backtest_list`. `settings_changed` says whether the change alone differs. A stop, a target or a trailing stop that closed no trade in either (`result.figures.exits`) changed nothing. A filter or a cap that acted leaves days that differ (`curve`).
- **Do the days say what the finding says?** When it names days, read them in its run's `backtest_days`, and in `backtest_trades` when it says when or how they were lost.

Never tested, or wrong on its own days: `doubtful`, `new_days` 0, the reason in the body, and no run. More days would judge something else than what was claimed: what the later ones showed goes in the body, and `new_days` stays 0.

Its run is gone (not in `backtest_list`): this step cannot be done, nor the run made again. Say so in the finding, and judge it by its forward check and the journal's figures, which are all there is.

## 3. Re-check on new days only

New days are those no run of its family had covered when it was concluded: a forward check counts them so. A run of yours takes the sessions after the conclusion. Never the days it came from.

1. **WATA's forward check first**: `forward.days_tested`, `trades`, `verdict`, `why`. It re-runs the candidate each evening on later days: free.
2. **Where there is none, or it ended early**, count the sessions recorded since (`data_coverage`). Under five, the answer is known without a run: `too_few_days`. Say on which day there will be five.
3. **From five on**, one run of the candidate on them. The old experiment is closed, so open one in the same family (`exp_new`, "Review of <experiment>", with the criteria that would refute it), and ask the candidate's own request again with `from` the first session after its conclusion ([trial.md](trial.md), "A request that changes one thing"), same data constraints. It counts one trial. Conclude it `rejected` when the new days refute the claim, else `inconclusive` with the days it saw.
4. **A finding that ties a configuration to a kind of day** needs no run while the map has it: `day_map(part="kind", …, start_day=<the day after the conclusion>)`, its row's `n` the new days.

Say how many runs the review takes before the first. More than five: ask which matter.

No tool starts a forward check on a conclusion already made. The operator can, on **Backtests › Experiments**, "Judge a conclusion on later days": name the experiment and the run.

## 4. Classify

What step 2 settled is `doubtful` already. For the others, count first: under 5 days or 10 trades is `too_few_days`, whatever the result.

| Status | `review.status` | Forward check says | A run on n new days says |
|---|---|---|---|
| holds | `holds` | `as_expected`, `better_than_expected` | in line with what was concluded |
| weakening | `weakening` | `watch` | worse than concluded, still above 0 and above random entries |
| doubtful | `doubtful` | `broken`, `no_edge_over_random` | below 0, or no better than random entries |
| not enough new days | `too_few_days` | `too_early`, `no_model` | under 5 days or 10 trades: say how many |

Under a day's target many random runs reach it too, so on a few days the share beaten says little: read the days that fail and the `edge` of the entries beside it.

"Holds" is consistent with the conclusion, never proof of it. A conclusion kept against the bar (`bar` other than `pass`) says so beside its status.

## 5. Update

- **The finding**: `memory_read`, then `memory_write` with its `revision`, the whole body plus one dated line ("Review of 22 Dec: 9 new days, 21 trades, −4 %: doubtful"), a `description` that carries the status, and `review` `{"status": "doubtful", "new_days": 9}`. WATA dates it. Every finding reviewed is dated, `too_few_days` included, or the next session reviews it again. What the body says and the days do not is corrected there too: a date put on a false sentence makes it look checked.
- **No finding names a kept experiment**: write one ([memory-and-map.md](memory-and-map.md) has its form).
- **A locked entry** is not touched: report what should change. Its status goes in an unlocked finding of the same experiment, or in a new one of yours that names it: without that, no later session knows, and each one reviews it again.
- **The day map**: when a claim about a kind of day failed on new sessions, `day_map_note` on the session that showed it, naming the finding.

Nothing is deleted, no conclusion of the journal is rewritten.

## 6. Report

| Conclusion | Status | New days | What changed |
|---|---|---|---|
| <title, experiment, run> | | <days, trades> | |

Then the locked entries left as they were; the family or the maker whose kept conclusions do not hold (`track_record` counts the forward checks alone: add the statuses just given, and how many were kept against the bar); and what to re-test next, at most three, first what would change how WATA trades (`live_before` in a run's summary: the live values it was set against).

When a `preference` wants a short answer, keep each status with its days and trades, the locked entries to change and a question that waits. Offer the rest.
