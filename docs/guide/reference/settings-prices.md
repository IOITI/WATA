# Settings: prices, signal rules, backtests

How WATA talks to Saxo, records prices, runs your signal rules and makes its backtests and reports: each setting.

Change them in the console, under **Configuration**. There, each one also says what to watch for and which services start
again: see [Change a setting](../operating/day-to-day.md#change-a-setting).

After each name stands its key in `config.json`. **As installed** is the value WATA comes with, or the one it takes when the
file says nothing.

## Saxo session and streaming

How the services talk to Saxo. [Connect Saxo](../start/connect-saxo.md) explains them.

### Session

The account WATA trades on, and the level Saxo serves it at.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Real-time prices** `trade.config.saxo_session.full_trading_level` | The trader asks Saxo for the full level of WATA's session (FullTradingAndChat), at which Saxo gives real-time prices. | Off |
| **Saxo's environment** `saxo_auth.env` | Whether the services trade the live account or Saxo's simulation. One of `live`, `simulation`. Set on the server, for the trader, the position monitor, Telegram, the watchlist manager and the price recorder. | `live` |

### Stream

The positions and prices Saxo pushes to the services. Under `trade.config.general.streaming`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Stream's refresh rate** `refresh_rate_ms` | How often Saxo's stream sends what changed of the positions and the watched turbos. | 1,000 ms |
| **Stream reconnects after** `reconnect_delay_seconds` | The first wait before reconnecting a stream Saxo closed; it doubles at each failure. | 1 s |
| **Longest wait to reconnect** `max_reconnect_delay_seconds` | The doubling wait stops growing there. | 30 s |
| **Stream re-authorised every** `reauth_interval_seconds` | How often a stream is given the latest access token. | 900 s |
| **Positions reconciled every** `reconcile_interval_seconds` | How often the position monitor compares WATA's rows with what Saxo lists, besides each position that leaves the stream. | 30 s |
| **Live values written every** `live_value_interval_seconds` | How often the position monitor writes each open position's value for the admin. 0: never. | 5 s |

### Calls to Saxo's API

Under `trade.config.general`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Saxo called between signals every** `keep_warm_interval_seconds` | The trader calls Saxo on a timer so that a trade does not pay for a new connection; it also checks its own health then. 0: never. | 30 s |
| **Turbos asked for at most** `api_limits.top_instruments` | How many turbos a search of Saxo asks for. | 200 |
| **Closed positions asked for at most** `api_limits.top_closed_positions` | How many closed positions are asked of Saxo at once. | 500 |
| **Retries of a lookup** `retry_config.max_retries` | How often a price or a position just bought is asked of Saxo again. | 10 |

## Price recorder

Saxo's prices recorded for backtests. [Recorded prices](../signals/recorded-prices.md) explains them.

### What is recorded

Under `trade.config.price_recorder`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Record Saxo's prices** `enabled` | Ten-second bars of the turbos of each index traded and of the index itself, kept for backtests. | Off |
| **Instruments recorded at most** `max_instruments` | The instruments followed at once, the indices included: past it, the turbos seen longest ago are let go. | 150 |
| **Instruments recorded besides the turbos** `instruments` | Other instruments of Saxo to record, such as the one quoted for an index. | None |
| **Record Saxo's volume** `record_volume` | Also asks Saxo for the day's traded volume of each instrument, kept beside the bars. | Off |

### How often

Under `trade.config.price_recorder`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Turbos looked for every** `refresh_interval_seconds` | How often the recorder searches Saxo for the turbos to record. At least 30 s. | 300 s |
| **Prices refreshed every** `refresh_rate_ms` | The refresh rate asked of Saxo's stream for the recorded prices. At least 100 ms. | 1,000 ms |

### Kept and watched

Under `trade.config.price_recorder`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Months kept** `retention_months` | Older months of bars are removed. 0: everything is kept. | 0 months |
| **Say silence after** `alert_after_seconds` | In trading hours, no price for this long is said on Telegram. At least 30 s. | 300 s |

## Capital.com feed

The Nasdaq 100 from Capital.com, for live charts and WATA's own signals. [Recorded prices](../signals/recorded-prices.md) explains them.

### Feed

Under `trade.config.capital_feed`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Record Capital.com's prices** `enabled` | The Nasdaq 100 streamed from Capital.com, recorded every ten seconds, sent to the admin's live charts and kept as a file a day. | Off |
| **Capital.com account** `environment` | Which of Capital.com's accounts the login opens: its prices are the same. One of `demo`, `live`. | `demo` |
| **Instruments** `instruments` | What is recorded: Capital.com's name of each instrument and WATA's. | `US100`, as `us100` |

### Kept and watched

Under `trade.config.capital_feed`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Capital.com's minute candles** `minute_volume` | Also keeps Capital.com's own candle of each minute and the volume it gives it. | On |
| **A file a day** `day_files` | Each finished day of bars written as a file, which backtests run on files read. | On |
| **Months kept** `retention_months` | Older months of bars are removed from the database. 0: everything is kept. | 0 months |
| **Day files kept** `day_files_retention_days` | The day files older than this are removed once a day, and not written again. 0: every day is kept. Between 0 and 3,650 days. | 0 days |
| **Every quote, a file a day** `quote_files` | Each quote received kept as it came (its time, Capital.com's time, bid and ask), one compressed file per instrument and UTC day under capital/quotes: when inside its ten seconds the price went where. About 3 to 5 MB a day for US100. | On |
| **Quote files kept** `quote_files_retention_days` | The quote files older than this are removed once a day. 0: every day is kept. Between 0 and 3,650 days. | 0 days |
| **Say silence after** `alert_after_seconds` | While the market is open, no price for this long is said on Telegram. At least 30 s. | 300 s |

## TA engine

WATA's own signals from the Pine scripts of the signal rules. [Engine monitor](../signals/engine-monitor.md) explains them.

### Engine

Under `trade.config.ta_engine`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Run the signal rules** `enabled` | WATA's own signals, from the Pine scripts of the signal rules run on Capital.com's bars. | Off |
| **Days of history** `history_days` | A rule's run starts this many days before the daily restart, unless the rule has its own. Between 0 and 30 days. | 1 day |
| **Daily restart at** `restart_time` | When every rule starts again from its history: best while the market is closed. | 21:15 |
| **Days of measures kept** `monitoring_days` | How long the engine keeps what it measures of itself, for the Engine monitor. Between 1 and 30 days. | 7 days |

### Signals sent

What a live rule's signal must be to reach the trader. Under `trade.config.ta_engine`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Oldest signal sent** `max_signal_age_seconds` | A signal whose bar closed longer ago is journaled, never sent. Between 5 and 3,600 s. | 60 s |
| **Feed too old after** `stale_feed_seconds` | Without ten seconds recorded by the Capital.com feed for this long, nothing is sent. Between 20 and 3,600 s. | 90 s |
| **Web server answers within** `request_timeout_seconds` | How long the engine waits for the web server to take a signal. Between 1 and 30 s. | 3 s |

### LuxAlgo

LuxAlgo's public MCP tools, for the AI agent and the LuxAlgo Library page.

| Setting | What it does | As installed |
| --- | --- | --- |
| **LuxAlgo's Library and tools** `admin.luxalgo_enabled` | LuxAlgo's public MCP tools (mcp.luxalgo.com): its Library of concepts and indicators with their Pine source, the market trackers and the prop-firm tools, read by the admin for the AI agent and the LuxAlgo Library page. | Off |

### Pine runners

The confined Node processes that run the scripts, live and shadow apart. Under `trade.config.ta_engine`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **A run may last** `run_timeout_seconds` | A run that takes longer stops the runner, which starts again for the next bar. Between 5 and 600 s. | 30 s |
| **Live rules' runner heap** `runner_memory_mb` | The Node heap of the runner of the live rules. Between 128 and 4,096 MB. | 512 MB |
| **Shadow rules' runner heap** `shadow_runner_memory_mb` | The Node heap of the runner of the shadow rules, which never reloads a live rule. Between 128 and 4,096 MB. | 256 MB |
| **Shadow rules' time per tick** `shadow_seconds_per_tick` | Once the shadow rules took this long of a ten-second tick, after the live ones, the others wait for the next one. A run under way goes on to its end. Between 1 and 8 s. | 5 s |

## Backtests

Strategies replayed from the admin: how many, how long, where they are kept. [Start a backtest](../research/start-a-backtest.md) explains them.

### Runs

How many runs, how long each may be, how many at once. Under `admin`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Backtests** `backtests_enabled` | Backtests, Dukascopy's downloads, the research export and paper days. | On |
| **Backtests waiting at most** `backtests_max_queued` | Runs asked for beyond this are refused until one is done. Between 1 and 500. | 10 |
| **Days of a backtest at most** `backtests_max_period_days` | The longest period a run may cover (731 on made-up turbos), a configuration's nightly run's included. Between 1 and 731 days. | 365 days |
| **Backtests at once** `backtests_workers` | Runs at the same time. Set on the server, for the admin. | 1 |

### Files and cache

Under `admin`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Pine answers kept up to** `backtests_signal_cache_mb` | The Pine runner's answers kept for runs asked again, pruned oldest first past this. Between 64 and 8,192 MB. | 1,024 MB |
| **Backtests' folder** `persistant.backtests_path` | The runs and their results. Set on the server, for the admin. | `/app/var/lib/backtests` |
| **Downloaded prices' folder** `persistant.price_history_path` | Dukascopy's and Capital.com's day files. Set on the server, for the admin and the Capital.com feed. | `/app/var/lib/price_history` |

## Reporting

What the daily report and the Report page project the account to, and what the bot answers. [Telegram](../operating/telegram.md) explains them.

### Milestones

| Setting | What it does | As installed |
| --- | --- | --- |
| **Milestones** `reporting.milestones_eur` | The balances the daily report and the Report page project the account to reach. | €100,000; €500,000; €1,000,000; €5,000,000; €10,000,000 |

### Telegram commands

What WATA's bot answers when asked in its chat: it only reads.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Answer the bot's commands** `reporting.telegram_commands` | The bot answers /status, /positions, /day, /signals and /help in its chat. It only reads: nothing it answers pauses, resumes, closes, restarts or changes anything. | Off |

### Disk space

When the server's disk is said to be low (Operations › Disk). Under `reporting`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Disk low under** `disk_warning_free_percent` | Under this share of the disk free, it is a warning: in the health, on Telegram once, and each morning. Between 1% and 50%. | 15% |
| **Disk critical under** `disk_critical_free_percent` | Under this share of the disk free, it is critical: the health says down. Between 1% and 50%. | 5% |
| **Disk warning ahead** `disk_warning_days_left` | A warning too when, at the pace of the last 14 days, the free space reaches the critical level within this many days. 0: none. Between 0 and 365 days. | 14 days |
