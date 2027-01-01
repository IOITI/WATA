# Memory, tasks and routines

What the AI agent remembers, the work you can leave it alone with, and what it can write for you each day.

<!-- pages: /agent/memory, /agent/routines, /agent/queue -->

Asking the [AI agent](the-ai-agent.md) a question is one way to use it. It can also work without you: on a goal you give it
once, on a list of ideas, or each trading day at the same moment. It always works within a budget, and never trades.

## Its memory

**Memory**, under AI agent, holds what one conversation leaves to the next, as short entries. The agent is shown their list
at the start of each conversation, and opens those it needs:

| Kind | What it holds | Example |
|---|---|---|
| **Preference** | What you want, or refuse | "Answer in five lines at most, the verdict first" |
| **Lesson** | How WATA and its data behave | "A range of 60 is 6 points on Capital.com's prices" |
| **Finding** | What a study concluded, and on what | "Entries before 9:00 lost on 31 of 44 days" |
| **Reference** | Where to find something again | "My reference run for the opening strategy" |

The agent writes entries as it works, and so does [Claude](claude-mcp.md). You write yours with **New entry**. Yours start
locked, which means that the agent and Claude read them and can't change them.

- **To correct one**, open it and choose **Change**. A wrong entry misleads every later conversation: read the list from
  time to time, and use **Forget it** when one is no longer true.
- **To protect one** that the agent wrote well, lock it.
- **To go back**, open **History**. It keeps each change, and **Bring back this version** undoes one.
- **To stop the changes**, choose **Pause its changes**. The agent and Claude still read.

> [!NOTE]
> The memory's list goes to Anthropic with every conversation, and so does each entry the agent opens. WATA refuses text
> that looks like a password or a key, but don't count on it: never write one there.

The memory is not in the database's nightly backup. **Download** gives you a copy.

## Give it a task

A question gets one answer. A **research task** gets a goal and a budget, and the agent works on it alone, one request after
the other, even with the page closed.

1. On the page **AI agent**, find **New research task**.
2. Write its goal, and how you will know it is reached: "Find why my strategy loses on days that open with a gap. Test one
   correction, and propose it only if it holds on days it was not chosen on."
3. Give it a budget: dollars, backtests and hours. The form starts at $5, 20 backtests and 4 hours.
4. Choose **Start the task**.

It ends when the agent says it is done, when its dollars or its hours are spent, after 30 requests, or when you choose
**Stop the task**. Spending the month's budget ends it too, once the request under way is over. Its page then shows the
conclusion, the backtests worth keeping, and what it would try next. What it proposes waits for you, as always.

It may stop to ask you something: **It asks you, and waits**. Telegram tells you, and so does the bell while the console is
open. Its hours don't count while it waits, and after two days without an answer the task ends.

**Pause**, on the page **AI agent**, holds it once the request under way is over. It goes on when you choose **Resume**, and
the time it was held doesn't count either.

"It can't be done without fooling ourselves" is a good conclusion too. It saves you from trading it.

## Make it come back: routines

A **routine** is a task that starts by itself: each weekday once your trading hours are over, US holidays included, or each
week on the day and at the time you choose. It always waits until the market is closed.

On **Routines**, choose **New routine**, or **From a template** for one that is ready:

- **Research autopilot**: each weekday, it takes the next idea of the [research queue](#the-research-queue) and tries it.
- **LuxAlgo scout**: each Saturday, it looks in [LuxAlgo's Library](../signals/luxalgo-library.md) for indicators worth a
  test. It is offered when LuxAlgo's tools are on.

> [!NOTE]
> A routine you have just made, or just switched on again, starts as soon as the market is closed, for the turn that has
> just gone by. Then it keeps to its days.

Each turn may spend its whole budget. The page says what your routines could cost in a month: compare it with
**Monthly budget**.

## The research queue

**Research queue** is the list of ideas waiting to be tried. An idea is written so that a backtest can prove it wrong:
"Without the entries of the first ten minutes, the strategy loses less on days that open with a gap."

- **New hypothesis** adds one of yours. Yours go first, in the order you put them.
- The agent and Claude leave theirs as they work: what they noticed and had no budget left to try.
- Under **Tried, being tried, dropped**, each idea says what became of it.

Give ideas of the same kind the same **Family of ideas**. WATA counts the tries of each family, and asks more of a result
that took a hundred tries to find: see [Experiments](../research/experiments.md).

Nothing is tried without the **Research autopilot**, or unless you ask for it. When nothing waits, the autopilot reads the
latest results, and adds ideas to the queue instead.

## What it can write by itself

These are off when WATA is installed. Switch them on in **Configuration**, **AI agent**, then restart the admin:

| Setting | When | What you get |
|---|---|---|
| **Morning briefing** | 30 minutes before your trading hours | What today holds: US releases, the rules that run, what needs you |
| **Daily debrief** | Each evening, once the market is closed | The day's trades, what was refused and why, what stands out |
| **Alert triage** | When Saxo refuses a sale, a service you trade with stops in trading hours, Edge Watch turns to a warning, the account guard pauses, or Saxo's login lapses | What it found in the logs and the positions, and perhaps an action for you to confirm |
| **Go-live dossier when ready** | Once a rule in shadow has met its conditions | Whether the agent would take it live, and why |
| **Skeptic's review of kept conclusions** | After an [experiment](../research/experiments.md) is kept | An attempt to prove the conclusion wrong |

The first four send their first lines to Telegram. Each costs money, within its own limit: as installed, $0.30 a briefing,
$0.50 a debrief, a triage or a review, and six triages a day at most. Only the dossier has no limit of its own: it may cost
as much as a request of yours, $5 as installed.

> [!TIP]
> Begin with the daily debrief. You will soon see whether the agent reads your trading well. Once a signal rule is live, it
> also notes why each of its days failed or worked, which fills the page
> [Recurring failures](../research/recurring-failures.md).

## When it doesn't work

| What you see | What to do |
|---|---|
| A routine did not start | It waits for the market to close, for its last task to end, and for the month's budget. **Run now** starts it whatever the hour, unless its last task still works, the agent is paused or the budget is spent |
| A task ended too early | Its page says why. Start another from its conclusion, with a larger budget |
| The queue doesn't move | Add the **Research autopilot** on **Routines**, and switch it on |
| No debrief this evening | It waits while the agent is paused, has no key, or has spent the month's budget. A day without a trade, a signal or a refusal gets none |
| No message on Telegram | No [bot](../start/what-you-need.md#a-telegram-bot) is set, or the button still said **No Telegram** when you asked |
