# The AI agent

Ask Claude, from inside WATA, why a trade ended as it did, whether a backtest can be believed, or what to try next.

<!-- pages: /agent, /agent/*, /agent/artefacts, /config/agent -->

The **AI agent** is Claude, the AI made by Anthropic, at work inside your console. You hand it a trade, a backtest, a script
or a whole day, and ask your question in plain words. It reads what WATA recorded, looks at the charts, runs backtests of
its own when it needs them, and answers with what the answer rests on.

It reads, tests and proposes. **It can't buy, sell, change a setting or take a rule live by itself.** What it would change
waits for your click: see [What it may propose](what-it-may-propose.md).

## Switch it on

WATA is installed with the agent off. It needs a key of Anthropic's API, which is paid by use, apart from any Claude
subscription you have.

1. Open [platform.claude.com](https://platform.claude.com), create an API key for WATA, and set a spending limit there.
2. In the console, open **Configuration**, **AI agent**. On the card **Claude API key**, choose **Set**, paste the key, then
   **Seal and save**.
3. Choose **Test the connection** on the same card. It costs nothing, and says at once whether the key works.
4. Switch **AI agent** on, save, then restart the admin as the page offers.

## Ask about what you see

Many pages have a button that hands the agent what they show. The conversation opens beside the page, with a few questions
ready to send:

| From | For example |
|---|---|
| A backtest, or one of its days | **Analyse it**, **Stress it**, **Why did this day lose?** |
| **Positions**, a position opened | **Why did it end so?**, **Was the fill fair?** |
| **Signals received**, one signal | **Why this outcome?**, **Was it worth it?** |
| **Report**, a day | **How did it go?**, **What went wrong?** |
| A signal rule | **Is it ready to go live?** |
| A script | **Review it**, **Explain it**, **Improve it** |
| **System**, a service that is not well | **What went wrong?**, **Is it still going on?** |
| A page of this documentation | **Explain it simply**, **How is mine set?** |

Send one of them, or write your own. You can close the page: the agent goes on. The bell of the console says when it is
done, as long as the console stays open in a tab.

## Ask anything else

**AI agent**, at the foot of the menu, has a field for any question, and the list of all your conversations.

- **The paperclip** attaches backtests, scripts, rules, positions, signals, days, or files of yours, such as a picture, a
  PDF or a CSV. A conversation holds five things at most, what it began with included.
- **The model and its effort** are chosen under the field. A stronger model and more effort answer better, slower, and cost
  more: the menu says each model's price.
- **No Telegram**, beside them, becomes **Telegram** when you press it. The bot then sends you the first lines of the
  answer, even with the console closed.

Name what you want to decide. "Is my stop-loss good?" gets a lecture. "Should I move my stop-loss from −15 % to −10 %? Test
both on the recorded days, and say on how many trades your answer rests" gets an answer.

## Read its answer

The answer starts with a verdict, then says what it rests on. **What it did**, above it, lists every step: what it read, and
which backtests it ran. What the request cost stands below.

![The agent is asked whether a run can be believed. Not yet, it answers: one day takes most of the gains back. It tries a limit for such days in a second run, compares the two, and warns that the same days cannot prove it.](../pictures/ai-agent.webp)

> [!WARNING]
> It can be wrong and sound sure. Open the trades and the runs it names, and ask of its backtests
> [what you ask of yours](../research/read-a-result.md#can-it-be-believed). A result that rests on twelve trades is no
> stronger because Claude found it.

It may leave a one-line verdict on what it studied: **It holds**, **In part**, **It does not hold**, or
**Nothing to judge**. You find it again on the backtest's page, beside the signal rule, on the day's report or under the
position, with a link to the conversation.

**Artefacts**, under AI agent, lists everything it made: its backtests, its scripts, its experiments, its proposals, and
what it kept in its memory.

## What it costs, and its limits

Anthropic bills your key for each request. WATA estimates the cost as the request goes, and holds it to limits you choose in
**Configuration**, **AI agent**:

| Setting | As installed |
|---|---|
| **Cost of a request at most** | $5 |
| **Backtests of a request at most** | 8 |
| **Tool calls of a request at most** | 60 |
| **Monthly budget** | $50 |
| **Requests at once** | 2 |

Close to a limit, the agent is told to answer with what it has. At the limit, it is stopped. Once the month's budget is
spent, no request starts before the next month, not even one that was waiting its turn. Those under way still finish, so a
month can end a little over.

These are WATA's estimates. The limit you set at Anthropic is the one that holds for sure.

## What it sees

What the agent reads goes to Anthropic with your question: your trades, your account's value, your settings, your scripts,
the files you attach, and its [memory](memory-and-routines.md#its-memory). It reads the services' logs too, cleaned of
secrets. Switch off **Reads the services' logs** to keep them on your server.

WATA never gives it a password, a key or a token, and masks what looks like one in the text files you attach. What you type,
and the pictures and PDFs you attach, go to Anthropic as they are.

## Stop it

- **One request**: the stop button, in the field of its conversation. It stops after the step under way. The backtests it
  started go on: **Stop**, on a run's own page, ends one.
- **What is to come**: **Pause**, at the top of the page **AI agent**. Until you choose **Resume**, no new request is taken,
  not even one that WATA would start by itself, and those that wait their turn are held. A request under way goes on to its
  end, and costs: stop it in its conversation. A [research task](memory-and-routines.md#give-it-a-task) is held after the
  request it is at, and goes on once you resume.

## When it doesn't work

| What you see | What to do |
|---|---|
| "The AI agent is off", though you switched it on | Restart the admin: it reads the switch when it starts |
| "No Claude API key is set" | Set it on its card, in **Configuration**, **AI agent** |
| "This month's budget of $50.00 is spent" | Raise **Monthly budget** and restart the admin, or wait for the next month. Then choose **Take it up again** on a request that ended so |
| "Not with this Claude API key", under a model | Your key has no access to this model: choose another one |
| **Waiting its turn** | Other requests are at work. It starts when one of them ends |
| **Held: the agent is paused** | It starts once you choose **Resume**, on the page **AI agent** |
| **At its limits** | It had to stop before the end. Ask it to go on: the next request has limits of its own |
| **Failed** | Read why, and put it right. Then choose **Take it up again**: what was done is kept. It goes on with the same model. If the model is what was refused, choose another one and ask again |
