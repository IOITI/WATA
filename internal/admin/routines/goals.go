package routines

// Goals that name the agent's tools, so that a template is offered only while those tools are given.

// The research autopilot's.
const autopilotGoal = `Work the research queue's next hypothesis, given below, as an experiment of its own.
1. Read what the research did so far, given before this goal: its family's trials, its kept conclusions and how they held on later days. A family tried long with nothing that held needs a reason that is new, said before any run.
2. exp_new with the hypothesis, its family, its criteria and the days it came from, as given: change them only to make it refutable, and say why.
3. Test it within the task's budget: a day on chart_view before a change, backtest_start against random entries, a sweep only with walk-forward on.
4. Judge it by the bar: neighbours and stress before keeping anything, a sweep's plateau, the autopsy before a change made for losses.
5. exp_conclude: kept (naming its candidate: a forward check then judges it on later days), rejected or inconclusive, with what it rests on.
6. End with task_done: your conclusion, and up to three next hypotheses the results point to, each refutable, with its family, its criteria and the days it came from. Never propose to take a rule live.`

// With the queue empty: a cheaper look that runs nothing and fills it.
const fallbackGoal = `The research queue is empty: find what deserves an experiment next, running nothing.
1. exp_get: the forward checks (which kept conclusions held on later days, which broke), each family's track record and the challenger board (each kept conclusion against the live configuration on the same days).
2. The two or three most traded runs of the newest experiments (backtest_list, then backtest_result part autopsy): what separated their winners from their losers, and held on their later days.
3. End with task_done: up to three next hypotheses, each refutable, with its family, the criteria a run must meet and the days it came from; none rather than a weak one.`

// The LuxAlgo scout's.
const scoutGoal = `Scout LuxAlgo's Library for indicators worth testing on WATA.
1. Read the 24 newest indicators (luxalgo_call library_list_indicators, newest first), then what WATA already knows of them (luxalgo_known, 20 slugs a call). Leave out those with a verdict of the last 60 days, those WATA's check found not to compile, strategies, and those that cannot suit intraday bars of the Nasdaq 100 (daily or weekly only, made for another market's session, crypto only).
2. Shortlist three at most for the operator's style, as your memory's preferences say.
3. Take the best one or two whole with luxalgo_save_script (refused when LuxAlgo gives a part of it: say so and go on), and count their signals on the last five recorded days with pine_signals, adding alertcondition() lines in a version of your own when they have none.
4. Backtest the most promising within the task's budget, as an experiment of the family luxalgo-scout, and judge it by the bar.
5. Set a verdict on each indicator you judged (luxalgo:<slug>): negative when it cannot work on WATA or fails the bar, mixed when it deserves more days, positive only when it clears the bar. None on one you could not take whole: the next scout would leave it out for 60 days.
6. End with task_done, and answer in eight lines at most: what you looked at, what you took, what its runs said, with links. Never propose to take a rule live.`

