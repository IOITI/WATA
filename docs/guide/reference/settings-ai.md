# Settings: AI and Claude

What the AI agent and Claude may do, and what they may spend: each setting, its key, and the value it comes with.

Change them in the console, under **Configuration**. There, each one also says what to watch for and which services start
again: see [Change a setting](../operating/day-to-day.md#change-a-setting).

After each name stands its key in `config.json`. **As installed** is the value WATA comes with, or the one it takes when the
file says nothing.

## AI agent

Claude, from the pages: which model, and what one request and a month may spend. [The AI agent](../ai/the-ai-agent.md) explains them.

### Provider and model

Its key is a credential: set it at the top of Configuration › AI agent, or in Credentials. Under `admin.ai_agent`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **AI agent** `enabled` | Lets you hand a backtest run or a Pine script to Claude from its page: it analyses it, runs backtests within the limits below, and proposes changes that you apply. | Off |
| **Provider** `provider` | Who runs the model: Anthropic's Claude API, the only one so far. One of `anthropic`. | `anthropic` |
| **Default model** `model` | The model a new conversation starts with: each request may choose another under the field it is typed in. Claude Opus 5.5 by default. Sonnet 5.5 costs half as much, Haiku 5.5 a fortieth, Fable 5.2 twice as much (Fable 5.1, which it replaces, two and a half times). One of `claude-opus-5-5`, `claude-sonnet-5-5`, `claude-haiku-5-5`, `claude-fable-5-2`, `claude-fable-5-1`. | `claude-opus-5-5` |
| **Default effort** `effort` | How much the model thinks before it acts and answers, unless a request chooses another: more is slower and dearer. One of `low`, `medium`, `high`, `xhigh`, `max`. | `high` |

### One request

A request stops where it reaches one of them, after saying what it found. Under `admin.ai_agent`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Tool calls of a request at most** `max_tool_calls` | What one request may read and do: each run read, each backtest started or waited for is a call. Between 5 and 200. | 60 |
| **Backtests of a request at most** `max_backtests` | Runs one request may start, stress tests and checks included. 0: it reads and proposes only. Between 0 and 30. | 8 |
| **Cost of a request at most** `max_request_usd` | Estimated from Anthropic's prices as the request goes: it is asked to conclude near it, and stopped there. Between $0.50 and $100. | $5 |

### Spending and work

Under `admin.ai_agent`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Monthly budget** `monthly_budget_usd` | Once the month's estimated cost reaches it, no request starts, not even one that waits its turn (months of UTC). Between $1 and $10,000. | $50 |
| **Requests at once** `max_running` | The others wait their turn. Between 1 and 4. | 2 |

### Research tasks

What a task the agent works on alone may be given at most: its budget is chosen when it is started; and the routines that come back by themselves. Under `admin.ai_agent`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Cost of a research task at most** `max_task_usd` | The most a research task may be given to spend, all its requests together: the task's own budget is chosen when it is started, up to this. Between $1 and $1,000. | $20 |
| **Backtests of a research task at most** `max_task_backtests` | The most backtests a research task may be given, all its requests together. Between 0 and 200. | 40 |
| **Hours of a research task at most** `max_task_hours` | The longest a research task may be given: no request of it starts after its hours, the one under way ending within its own limits. Between 0.5 and 72 h. | 12 h |
| **Routines at most** `max_routines` | Research tasks that come back by themselves (AI agent › Routines), each trading day or each week, kept at most: each within a task's bounds above, all within the month's budget. Between 1 and 50. | 10 |

### Daily debrief

An account of each trading day, written once the market is closed. Under `admin.ai_agent`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Daily debrief** `debrief_enabled` | Each trading day, once the market is closed, the agent writes an account of the day: its trades, its signals, what Saxo refused and the day traded on paper, kept as a conversation on the AI agent page. | Off |
| **Debrief's model** `debrief_model` | The model that writes the daily debrief: an account of the day needs less than an analysis. | `claude-sonnet-5-5` |
| **Debrief's effort** `debrief_effort` | How much the debrief's model thinks before it writes. | `medium` |
| **Cost of a debrief at most** `debrief_max_usd` | What one daily debrief may cost: it is asked to conclude near it, and stopped there. Between $0.10 and $5. | $0.50 |
| **Debrief said on Telegram** `debrief_telegram` | Once a debrief is written, Telegram gets the day and its first lines, with the way to the whole of it. | On |

### Morning briefing

The day ahead, written before the trading start. Under `admin.ai_agent`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Morning briefing** `briefing_enabled` | Before each trading day's start, the agent writes a short briefing of the day ahead: the US market's day and its releases, the rules that run, what needs you (the health, Saxo's login, a pause, what changed since the close) and the day before in a line, kept on the AI agent page. | Off |
| **Briefing's model** `briefing_model` | The model that writes the morning briefing: an account of facts its tools give needs the least. | `claude-haiku-5-5` |
| **Briefing's effort** `briefing_effort` | How much the briefing's model thinks before it writes. | `low` |
| **Cost of a briefing at most** `briefing_max_usd` | What one morning briefing may cost: it is asked to conclude near it, and stopped there. Between $0.05 and $2. | $0.30 |
| **Briefing before the start** `briefing_minutes_before` | How long before the trading start (market_hours, in its timezone) the briefing is written. Between 5 and 240 min. | 30 min |
| **Briefing said on Telegram** `briefing_telegram` | Once a briefing is written, Telegram gets its first lines, with the way to the whole of it. | On |

### Alert triage

An alert's diagnosis, written by the agent as it fires. Under `admin.ai_agent`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Alert triage** `triage_enabled` | When an alert fires (a sale Saxo keeps refusing, a service of the trading path down in trading hours, live drift, the account guard's pause, Saxo's login to authorise), the agent opens the incident itself, reads the health, the logs, the positions and what changed, and its diagnosis is said on Telegram. | Off |
| **Triage's model** `triage_model` | The model that triages an alert: a diagnosis is worth a model that reasons. | `claude-sonnet-5-5` |
| **Triage's effort** `triage_effort` | How much the triage's model thinks before it answers. | `medium` |
| **Cost of a triage at most** `triage_max_usd` | What one triage may cost: it is asked to conclude near it, and stopped there. Between $0.10 and $5. | $0.50 |
| **Triages a day at most** `triage_max_per_day` | Alerts triaged in a day, all together; one alert is triaged once an hour at most, the same one firing again meanwhile counted and said in its next triage. Between 1 and 30. | 6 |
| **Triage said on Telegram** `triage_telegram` | Once a triage is written, Telegram gets its first lines and the action it proposes, if any. | On |

### Action proposals

What it may propose on live trading, applied only by your click.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Action proposals** `admin.ai_agent.action_proposals` | Whether the agent may propose actions on live trading: pausing or resuming new entries, closing a position, restarting services, taking a signal rule live or out of live. Each is a card under its answer, applied only by your click, through the page's own confirmation, checks and audit. | On |

### Go-live dossier

The case for and against taking a signal rule live, once it is ready.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Go-live dossier when ready** `admin.ai_agent.dossier_when_ready` | Once one of your signal rules in shadow meets its readiness to go live, the agent writes its go-live dossier by itself, the market closed: its paper days against its reference, its report, its reference run under worse fills, its signals beside TradingView's, the engine running it; its verdict shown on the rule's row, its first lines on Telegram. | Off |

### Skeptic's review

Each kept conclusion read again by a reviewer who only reads, and tries to break it. Under `admin.ai_agent`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Skeptic's review of kept conclusions** `skeptic_review` | Each experiment the research concluded kept, with its candidate run, is read again by a skeptic, the market closed: a conversation of the agent that only reads (no backtest, nothing saved, proposed or concluded) and tries to break the conclusion with what the run holds; its verdict is set on the run and written beside the experiment in its journal. | Off |
| **Skeptic's model** `skeptic_model` | The model that reviews a kept conclusion: a reading that looks for what breaks it. | `claude-sonnet-5-5` |
| **Skeptic's effort** `skeptic_effort` | How much the skeptic's model thinks before it answers. | `medium` |
| **Cost of a skeptic's review at most** `skeptic_max_usd` | What one review may cost: it is asked to conclude near it, and stopped there. Between $0.10 and $5. | $0.50 |

### What it reads

WATA's research data, its positions, orders and signals, and the admin's health, always; the logs if allowed.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Reads the services' logs** `admin.ai_agent.read_logs` | Lets the agent read a service's log lines around a moment, to explain what went wrong: the lines it reads go to Anthropic with its request, cleaned of secrets as the Logs page shows them. | On |

### Memory

What it keeps between conversations, on AI agent › Memory, where you read, change and lock it.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Memory** `admin.ai_agent.memory` | The agent keeps what a later conversation needs (your preferences, lessons about WATA, what its studies found) as entries it saves and forgets itself: their list is shared at each conversation's start, and you read, change, lock and restore them on AI agent › Memory. | On |

### Kept

Under `admin`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Conversations kept** `ai_agent.keep_days` | From a conversation's last change. Between 30 and 3,650 days. | 365 days |
| **AI agent's folder** `persistant.agent_path` | Its conversations, what they made, what they cost. Set on the server, for the admin. | `/app/var/lib/admin/agent` |

## Claude (MCP)

What Claude may do through the admin's endpoint: runs, Pine studies, shadow rules. [Claude through MCP](../ai/claude-mcp.md) explains them.

### Endpoint

Under `admin`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Claude's endpoint (MCP)** `mcp_enabled` | Opens /mcp on the admin's address, for Claude Code on your Mac with a token. | Off |
| **Claude's tokens file** `persistant.mcp_tokens_path` | The sha256 of each MCP token. Set on the server, for the admin. | `/app/var/lib/admin/mcp_tokens.json` |

### Runs

Claude's backtests wait behind yours. Under `admin.mcp`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Claude's runs waiting at most** `max_waiting_runs` | Your runs and the nightly paper runs always find room. Between 1 and 10. | 3 |
| **Claude's runs a day** `runs_per_day` | Runs and sweeps Claude may start in a day (UTC). Between 1 and 1,000. | 60 |
| **Days simulated by one of Claude's requests** `max_day_simulations` | Days × the combinations of a sweep, or 1 + the random repetitions. Between 100 and 1,000,000. | 10,000 |
| **Free disk needed** `min_free_disk_gb` | Nothing of Claude's is started when the disk has less free. Between 1 and 1,000 GB. | 5 GB |

### Pine studies

Under `admin.mcp`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Pine study minutes an hour** `study_minutes_per_hour` | Minutes of Pine studies Claude may use in any hour. Between 1 and 60 min. | 20 min |
| **A study's heap** `study_memory_mb` | The Node heap of one of Claude's Pine studies, beside a backtest in the admin's 3 GB. Between 128 and 1,024 MB. | 768 MB |
| **A study may last** `study_timeout_seconds` | Longer, the study is stopped. Between 10 and 300 s. | 90 s |
| **Claude's scripts at most** `max_scripts` | Pine scripts Claude keeps at once. Between 1 and 500. | 100 |

### Shadow rules

Claude's own signal rules: journaled, never sent. Under `admin.mcp`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Claude's shadow rules** `shadow_rules` | Claude may keep signal rules in shadow: the TA engine runs them and journals their signals, never sends them. | Off |
| **Claude's shadow rules at most** `max_shadow_rules` | Shadow rules Claude keeps at once. Between 0 and 10. | 3 |
| **Cost of a shadow rule's day at most** `shadow_day_ms` | A rule of Claude's whose engine day costs more is refused: the engine runs it at each new bar. Between 500 and 10,000 ms. | 2,000 ms |
