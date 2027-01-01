# Recurring failures

Why the sessions of a strategy failed, and which causes come back often enough to be worth correcting.

<!-- pages: /recurring-failures -->

After a bad day, the temptation is to correct that day. A failure seen once teaches nothing, and a strategy corrected after
each loss ends up fitted to its past. **Recurring failures** counts the causes instead, over all the days of a strategy, and
shows the ones that come back.

It only counts what was noted. A note says why a session failed or worked, and is written once the session is over:

- **by you**, on the day's panel in [Market days](market-days.md#read-the-calendar), with **Write a note**;
- **by [Claude](../ai/claude-mcp.md)**, when you ask it to go through your days;
- **by the AI agent**, for your live rule only, in its
  [daily debrief](../ai/memory-and-routines.md#what-it-can-write-by-itself), once you have switched it on.

A note counts for the strategy it names under **Whose day**.

## Read the page

Choose a **Strategy** first: a signal rule, a backtest configuration, or a script. For a live rule, its real trades are read
on the days it was live, and its days on paper before that.

**What the counts rest on** comes first, because a count of three days out of four says little. Then the causes:

| Column | What it says |
| --- | --- |
| **Does it come back?** | **Recurring** from 4 sessions, in 3 different weeks or more |
| **Noted on** | How many sessions, out of those somebody noted |
| **Of the losing ones** | The same, among the losing sessions |
| **They made** | What these sessions made together |
| **Since the last change** | Whether it was seen again after you last changed the strategy |

A session can have several causes, and counts for each of them: never add two lines.

**Since the last change** is read for a signal rule or a script: WATA knows no change of a backtest configuration. After a
new version of a script, backtest it first. Its sessions count once a run of that version has tested them.

**Seen in the figures, noted by nobody** helps you find what you missed. WATA measures twelve of the causes by itself, such
as a US release, a wide spread or a knock-out, and says on how many sessions each shows. A measure explains nothing: open
the cause for its days, and look.

## Fill the gaps

While the AI agent is on, **Have them noted** opens a [research task](../ai/memory-and-routines.md#give-it-a-task) for it,
filled in with the losing sessions that nobody noted. Nothing starts before you choose **Start the task**, which may then
spend up to the amount under **Dollars at most**. Read what it wrote: a note is an opinion with its reasons, and you can
answer it on the day's panel.

## From a cause to a correction

Open a cause. Its page shows its sessions one by one or by week, the kinds of days it falls on, and what happened before and
after each change you made.

1. Read **What kind of sessions**. A cause that falls on one kind of day asks for another answer than one that falls on all
   of them.
2. Look at **Tests that fit it**: what can be tried against it, such as a wider stop or a filter around US releases, each
   with a way to start.
3. Look at **What was tried**, so as not to try it again.
4. Choose **Open an experiment on it**. Say what should happen if you are right, and what would show that you are wrong. The
   days that gave you the idea are kept apart: a correction that works on those days alone is not believed.
5. Or choose **Add to the research queue**: the AI agent tests it in its turn, once you have made its
   [research autopilot](../ai/memory-and-routines.md#make-it-come-back-routines) under **Routines**.

Once you have changed the strategy, come back. Under five noted sessions since the change, the page says
**Too early to say**. After that, it says **Not seen to recur since**, with one case at most, or **Still there**.

> [!TIP]
> Note the good days too, with **It worked**. Without them, a cause noted on nearly every losing day may well be there on
> every winning day.

## The causes

| About | Causes |
| --- | --- |
| The entry | Late entry, Against the trend, No signal, Too many trades |
| The exit | Early exit, Stop too tight, Stop too wide |
| The day | Whipsaw, Gap, US release |
| The turbo | Wide spread, No quote, Knock-out |
| The result | Losing streak, Deep drawdown, One trade made the day |
| The rest | It worked, Something else |

Sessions in the [lock box](experiments.md#the-lock-box) are neither noted nor counted.
