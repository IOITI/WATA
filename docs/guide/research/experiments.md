# Experiments

Write down what you are looking for before you look, count your tries, and let later days judge what you kept.

<!-- pages: /backtests/experiments -->

Try a hundred ideas on the same three months, and the best one will look excellent. Nothing in its own figures says that
ninety-nine others came before it. An **experiment** keeps count: one idea, what would prove it wrong, every run that tried
it, and what you concluded.

The journal is mostly kept by [Claude](../ai/claude-mcp.md) and by the [AI agent](../ai/the-ai-agent.md), as they search for
you. This page is where you read it, and where you keep them honest.

> [!IMPORTANT]
> Only some of your own runs are counted: other bar sizes, a run with and without a rule, and a portfolio, when you say so
> as you ask for them. A backtest or a sweep from **New backtest** counts in no experiment. Ask Claude or the AI agent to
> write it down in the journal.

## Open an experiment

You can open one from where the idea came:

- from a cause, in [Recurring failures](recurring-failures.md#from-a-cause-to-a-correction);
- as you try [other bar sizes](sweeps-and-robustness.md#try-other-bar-sizes), with **Open an experiment for them**;
- as you try a run [with and without a rule](sweeps-and-robustness.md#with-and-without-a-rule), with
  **Open an experiment for it**;
- as you keep a [portfolio](portfolios.md#keep-it-and-follow-it), in the same way.

Claude and the AI agent open theirs when you ask them to try something.

| Field | What to write |
| --- | --- |
| **Title** | A few words, to find it again |
| **The hypothesis** | What should happen if the idea is right, and what would show that it is wrong |
| **Family of ideas** | A name for all the variants of one idea, such as `opening-breakout` |
| **What will be tried (optional)** | The runs you have in mind, before you see one |
| **The days it came from** | The sessions that gave you the idea |

Two of these do the work later:

- **The family.** Every try of a family counts against the next ones. After forty tries, a good result must be much better
  to be believed. Keep the same name as long as the idea is the same.
- **The days it came from.** Each run is judged without them too. A correction that works only on the days that suggested it
  is not believed.

A hypothesis that nothing could prove wrong is not one. “A wider stop is better” says nothing. “With a stop at −20 %, the
sessions of expansion lose less, and the others lose nothing more” can fail.

## Read the journal

The tab **Journal** has a line for each experiment, with its runs, how many combinations they tried, and its **Conclusion**:

| Conclusion | What it means |
| --- | --- |
| **Open** | Still being worked on |
| **Kept** | The idea is worth following. It names its candidate: the run, or the portfolio, to judge from now on |
| **Rejected** | The data said no. It is a result like any other: nobody has to try it again |
| **Inconclusive** | Too few trades or too few days to say |

Beside a kept one, WATA says by itself whether its candidate passed the
[checks of a run](read-a-result.md#can-it-be-believed): **Met the bar**, **Checks left open**, or **Kept against the bar**.
The last is worth a question to whoever kept it.

Only Claude or the AI agent can conclude, your own experiments too: ask the one that worked on it. While both are off, as
WATA is installed, yours stay **Open**. A second opinion may stand beside the conclusion, such as
**Skeptic: rests on little**: the AI agent gives it, once its
[skeptic](../ai/memory-and-routines.md#what-it-can-write-by-itself) is switched on.

## Later days: the only fair test

Once a conclusion is kept, WATA starts a **forward check** of it. Each evening, it runs the candidate again on the days that
no run of its family had seen, without changing anything, and compares them with what the candidate had promised. The
verdicts are those of [Edge Watch](paper-trading.md#edge-watch-broken-or-just-unlucky). A portfolio is judged beside its
best member alone.

The tab **Forward checks** shows them. Ten run at a time. A check ends after 60 days judged, once it has seen the number of
trades it was made for, when its candidate is judged broken, or when you choose **Stop it**.

None starts when ten run already, when the candidate has too few days or trades, or when it makes no more than random
entries: **On later days**, in the journal, then shows “—”.

An older conclusion has none: under **Judge a conclusion on later days**, choose it and its run, then
**Start its forward check**.

Two other tabs draw the lesson:

- **Against live** sets each candidate beside what you trade today, on paper, over the same days: on how many of them it did
  better, by how much a day, and what both made in all. **Ahead of live** needs five days at least, and a few days say little.
- **Track record** counts how many of the conclusions kept held afterwards, by family of ideas and by who made them. If two
  in ten held, believe the next one accordingly.

## The lock box

The **Lock box** holds days that no research may touch, so that one last honest check remains possible. Claude and the AI
agent cannot read their prices, nor run a backtest on them, but for the final check of a candidate. They say themselves
which run is that check, and the journal marks it “on the lock box”. They can still read your own runs over these days,
those of each evening included.

1. At the top of the tab **Journal**, choose **From** and **To**.
2. **Save the lock box**.

Give the box an end. Without **To**, every day to come is in it: forward checks go no further than the day before the box,
and Market days shows no result from then on. Once the final check is made, move the box or clear it.

Keep the most recent month out, for example, before you ask for a long search. Claude may make the box wider, never smaller.
You alone can move it or clear it.

> [!WARNING]
> The box hardly holds **you** back: a backtest you start yourself may use these days. Only **Try other sizes** and
> **Winners and losers** refuse a run that holds them. Leave them out of your own runs too, or the last check is worth
> nothing.

The sessions of the box show no result in [Market days](market-days.md), and count neither in Recurring failures nor in
Portfolios.

## Work with it

1. Write the hypothesis before the first run.
2. Try little: a run, then one sweep around it with [days held out](sweeps-and-robustness.md#sweep-a-setting).
3. Have it concluded, even when the answer is no.
4. Leave what was kept to its forward check for a few weeks.
5. Only then put it in [shadow](../signals/signal-rules.md), or [apply its settings](configurations.md#apply-a-run-to-wata).

> [!TIP]
> Most ideas fail, and should. A journal with one kept out of ten is a healthy one. A journal where everything is kept says
> that the questions were too easy.
