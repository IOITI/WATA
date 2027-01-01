# Settings: trading

What WATA buys, when, how much, and when it sells: each setting, its key, and the value it comes with.

Change them in the console, under **Configuration**. There, each one also says what to watch for and which services start
again: see [Change a setting](../operating/day-to-day.md#change-a-setting).

After each name stands its key in `config.json`. **As installed** is the value WATA comes with, or the one it takes when the
file says nothing. `trade.rules[day_trading]` is the entry of `trade.rules` whose `rule_type` is `day_trading`.

## Signals

Which signals are taken, and how the trader gets them. [From a signal to an order](../trading/from-signal-to-order.md) explains them.

### What is traded

| Setting | What it does | As installed |
| --- | --- | --- |
| **Indices traded** `trade.rules[allowed_indices].rule_config.indice_ids` | Each indice a signal may name, with Saxo's Uic of its underlying. | us100: `1909050` |
| **Trading mode** `trade.config.trading_mode` | Only makes the validator require the day trading rule, which the trader and the scheduler read anyway. | `day_trading` |

### Which signals are taken

Where each index's signals come from, how old one may be, and when silence is said.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Where each index's signals come from** `trade.config.signal_sources` | tradingview: TradingView's alerts, through the webhook (an indice absent takes them too). engine: the TA engine's live signal rule, alone. | us100: `tradingview` |
| **Oldest signal taken** `trade.rules[signal_validation].rule_config.max_signal_age_seconds` | The trader refuses a signal older than this. | 3,600 s |
| **Say when no signal came for** `reporting.signal_silence_minutes` | Said on Telegram, in trading hours, once no signal came for this long: the nights and the weekends count. Empty: never. | Not set |

### How the trader gets them

The trader asks the web server for the newest signals. Under `trade.config.signal_polling`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Web server's address** `service_url` | Where the trader, the scheduler, the admin and the TA engine reach the web server. Set on the server, for the trader, the scheduler, the admin and the TA engine. | `http://web_server1:80` |
| **Polling interval** `interval_ms` | How often the trader asks the web server for signals when it does not wait for them (long polling off). | 500 ms |
| **Wait for signals up to** `long_poll_wait_ms` | How long the web server holds the trader's request until a signal comes. 0: polling every interval. | 1,000 ms |
| **Replayed at the trader's start, if newer than** `startup_replay_max_age_seconds` | At its start the trader takes a signal received at most this long before; older ones are journaled as ignored. | 10 s |
| **Web server answers within** `request_timeout_seconds` | How long the trader and the scheduler wait for the web server. | 2 s |

## Size and turbo

How much is bought, and which turbo. [Turbo and size](../trading/turbo-and-size.md) explains them.

### Buying power

How much of the account an order uses. Under `trade.config.buying_power`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Share of the account used** `max_account_funds_to_use_percentage` | The share of Saxo's spending power a new position may use. Between 1 and 100 %. | 100 % |
| **Cash kept aside** `reserve_cash_percent` | Taken from the share above: what is used is the share less this. | 0 % |
| **Spending power reused for** `balance_cache_max_age_seconds` | How long an entry may be sized on the balance the trader last read (it reads it every 30 s between signals), instead of asking Saxo again. 0: asked at each entry. | 0 s |
| **Turbos left out of each order** `safety_margins.bid_calculation` | Amount = floor(available ÷ ask − this); nothing is bought unless available ≥ ask × (1 + this). | 1 |
| **Sized again after a refusal for funds** `safety_margins.funds_retry_percent` | When Saxo refuses a purchase because the account's cash does not cover it, the order is sent again sized this much above the ask, and twice as much the second time. 0: it is not sent again. Between 0 and 25 %. | 4 % |
| **Times sent again after a refusal for funds** `safety_margins.funds_retries` | How many times at most a purchase Saxo refused for funds is sent again, each time with fewer turbos. 0: never. Between 0 and 3. | 2 |

### Size by time of day

Under `trade.config.position_sizing.time_of_day_scaling`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Size by time of day** `enabled` | A position's size scaled by the period of the day it is taken in. | On |
| **Periods of the day** `periods` | The first period holding the moment of an entry gives its size; outside them, 100 %. | 8:00 to 14:30: 100 %; 14:30 to 16:00: 50 %; 16:00 to 22:00: 75 % |

### Size by the signal's confidence

Under `trade.config.position_sizing.confidence_scaling`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Size by the signal's confidence** `enabled` | A position's size scaled by the confidence its signal carries; signals below the threshold refused. | On |
| **Confidence of a signal without one** `default_confidence` | Taken for a signal that carries no confidence. | 1 |
| **Lowest confidence taken** `min_confidence_threshold` | A signal of lower confidence is refused, while sizing by confidence is on. | 0.3 |
| **Bands of confidence** `scaling_rules` | A signal whose confidence is in a band (from, below) gets its size; outside them, 100 %. | 0 to 0.5: 50 %; 0.5 to 0.8: 75 %; 0.8 to 2: 100 % |

### Which turbo

Under `trade.config.turbo_preference`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Exchange of the turbos** `exchange_id` | The exchange whose turbos are searched. | `CATS_SAXO` |
| **Turbo's price from** `price_range.min` | Only turbos whose bid, what Saxo buys them back at, is within the range are bought. | 4 € |
| **Widest spread bought** `max_spread_percent` | No turbo whose spread is wider than this share of its ask is bought. Empty or 0: no limit. Between 0 and 100 % of the ask. | Not set |
| **Turbo's price up to** `price_range.max` | Only turbos whose bid, what Saxo buys them back at, is within the range are bought. | 15 € |

### Turbo search

Under `trade.config.turbo_cache`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Reuse the turbo search** `enabled` | The trader keeps the result of its own search of Saxo for a while. | On |
| **Turbo search kept for** `ttl_seconds` | How long a search result is reused. | 30 s |

## Exits

When the position monitor sells a position. [Exits](../trading/exits.md) explains them.

### Stop-loss, take-profit and trailing stop

Checked by the position monitor on each quote. Under `trade.config.position_management.performance_thresholds`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Stop-loss** `stoploss_percent` | A position whose result falls to it is sold. At most −0.1 %. | −15 % |
| **Take-profit** `max_profit_percent` | A position whose result reaches it is sold. At least 0.1 %. | 60 % |
| **Trailing stop** `trailing_stop.enabled` | Once a position has gained enough, it is sold when it gives back part of its best result. | Off |
| **Trailing stop arms at** `trailing_stop.activation_percent` | The best result from which the trailing stop watches the position. | 5 % |
| **Trailing stop sells after giving back** `trailing_stop.drawdown_percent` | Sold when the best result less the result now reaches it, in percentage points. | 8 points |

### Stop placed at Saxo

A stop order Saxo holds itself, should WATA not be there to sell. Under `trade.config.position_management.protective_stop`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Stop placed at Saxo** `enabled` | A stop order placed at Saxo with each new position, which acts while WATA cannot sell. | Off |
| **Stop at Saxo, at** `percent` | Its price: the opening price less this. Above −100 % and below the stop-loss, so that it only acts when the position monitor did not. | −30 % |
| **Order type of the stop at Saxo** `order_type` | Saxo's name of the order type; it must be one the turbo supports. | `StopIfTraded` |

### A position just bought

| Setting | What it does | As installed |
| --- | --- | --- |
| **Judge a new position on Saxo's next quote** `trade.config.position_management.wait_for_fresh_quote` | A position seen within two minutes of its opening is not judged until its quote changes. | On |

### Between Saxo's quotes

Each position's bid estimated from the index while Saxo's quote stands.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Judge positions on the index between Saxo's quotes** `trade.config.position_management.index_between_quotes` | Saxo quotes a turbo about every 30 s. Between two quotes, each position's bid is estimated from Capital.com's index and every price exit judged on it each second. | Off |

### An entry refused against a position

What becomes of the position held the other way when the trader refuses an entry.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Sell the position a refused entry turned against** `trade.config.position_management.close_on_refused_entry` | An entry taken sells the other side before it buys. With this, an entry the trader refuses for its own state (its hours, a US release, the pause, a guard, the day's limits) still sells the positions held the other way. | On |

## Day targets and limits

When the day is done: its target, its losses, its pauses and its trades. [Pause and protections](../trading/protections.md) explains them.

### The day's result

When the day's result stops new entries. Under `trade.rules[day_trading].rule_config`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Day's profit target** `percent_profit_wanted_per_days` | The day's result at which every open position is sold. Between 0 and 100 %. | 1.7 % |
| **No entry above this day's result** `dont_enter_trade_if_day_profit_is_more_than` | Once the day's result is at or above it, no new position is taken. Between 0 and 100 %. | 1.25 % |
| **No entry below this day's loss** `max_day_loss_percent` | Once the day's result is at or below it, no new position is taken. Between −100 and 0 %. | −25 % |

### Pauses, trades and breakers

How often WATA may enter, when the day stops after its losses, and when the account guard pauses entries. Under `trade.rules[risk_management].rule_config`, but for the keys written whole.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Risk limits** `trade.rules[risk_management]` | A pause after a loss, a limit on the trades of a day, orders sized to the day's loss, the day's breakers, the account guard and the edge guard. Absent, none applies. | On |
| **Size orders to the day's loss** `size_to_day_loss` | Each order is small enough that its stop does not take the day below the loss it is allowed: whole while the day has room, smaller after a loss, none once not one turbo fits. | Off |
| **Allowance past the stop** `stop_overshoot_percent` | How far past its stop-loss a position is expected to be sold, when orders are sized to the day's loss. Between 0 and 20 points. | 2 points |
| **Stop the day after losses in a row** `max_consecutive_losses` | Once this many of the day's trades lost one after the other, no new position until tomorrow. 0: off. | 0 |
| **Stop the day this far under its best** `max_drawdown_from_day_best_percent` | Once the day's result is this many points under the best it reached at a close (0 before the first), no new position until tomorrow. 0: off. Between 0 and 1,000 points. | 0 points |
| **Pause entries under** `pause_below_balance_eur` | Once the account is worth less than this, new entries are paused until you resume them. 0: off. | 0 € |
| **Pause entries this far under the account's highest** `pause_after_drawdown_percent` | Once the account is worth this much less than its highest since entries were last resumed, new entries are paused until you resume them. 0: off. Between 0 and 100 %. | 0 % |
| **Pause entries when Edge Watch says the live trades are broken** `pause_when_edge_broken` | When real trades look like random entries' rather than their reference's (Edge Watch's test, at most 5 % of false alarms), new entries are paused until you resume them: a live signal rule's trades against the rule's own reference, the other real trades against the live reference. | Off |
| **Pause after a loss** `cooldown_after_loss_minutes` | After a position that ended at a loss, no new one for this long. 0: no pause. | 10 min |
| **Trades a day at most** `max_trades_per_day` | Once this many positions were opened today, no new one. 0: no limit. | 8 |

## Market hours and calendar

When WATA trades, closes, and stays out around US releases. [Market hours and calendar](../trading/market-hours.md) explains them.

### The trading day

When entries are taken, and when what is held is sold. Under `trade.rules[market_hours].rule_config`, but for the keys written whole.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Trading timezone** `trade.config.general.timezone` | The timezone of the hours WATA keeps, unless the market hours name another, and of the times it shows. The day its limits count is UTC's. | Europe/Paris |
| **Trading starts at** `trading_start_hour` | The hour from which new positions are taken. Between 0 and 23 h. | 8 h |
| **Trading ends at** `trading_end_hour` | From this hour on, no new position. It must be after the start. Between 0 and 23 h. | 22 h |
| **Last minutes from (hour)** `risky_trading_start_hour` | With the minute below: from then to the end of the day, no new position. Between 0 and 23 h. | 21 h |
| **Last minutes from (minute)** `risky_trading_start_minute` | The minute of the hour above. Between 0 and 59 min. | 54 min |
| **Market's timezone** `timezone` | The timezone the trading hours and the close time are written in. Empty: the trading timezone. | Not set |
| **Close of the day** `trade.rules[day_trading].rule_config.close_position_time` | When every position still open is sold. | 21:55 |
| **Name of a rule** `trade.rules[*].rule_name` | A name for the rule, shown in the validator's messages. The services find a rule by its type, never by its name. | Not set |

### Closed days

Days without trading, beside the US market's holidays, which WATA knows.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Market closed on** `trade.rules[market_closed_dates].rule_config.market_closed_dates` | Days without trading, on top of the US market calendar kept with WATA. | 22 dates, from 2024 to 2026 |

### US releases

No entry around the releases that move the Nasdaq, and nothing held into them. Under `trade.rules[macro_news].rule_config`, but for the keys written whole.

| Setting | What it does | As installed |
| --- | --- | --- |
| **No entry around US releases** `trade.rules[macro_news]` | No new position from shortly before to shortly after each release of the calendar kept with WATA. | Off |
| **Releases** `events` | Which releases have a window: FOMC statements, CPI, the jobs report (NFP) and PCE unless it names others. Producer prices (PPI), retail sales (RETAIL), the GDP's advance estimate (GDP) and job openings (JOLTS) apply once named. | `FOMC`, `CPI`, `NFP`, `PCE` |
| **From before a release** `minutes_before` | No entry from this long before a release. Between 0 and 120 min. | 5 min |
| **Until after it** `minutes_after` | No entry until this long after a release. Between 0 and 120 min. | 15 min |
| **Until after an FOMC statement** `minutes_after_fomc` | The same after an FOMC statement, whose press conference starts 30 minutes later. Between 0 and 180 min. | 45 min |
| **Sell what is held, from before** `flatten_minutes_before` | From this long before a release until its window ends, the position monitor sells what is held. 0 keeps open positions. Between 0 and 120 min. | 0 min |

## Watchlist manager

The turbos kept ready for the next entry. [The watchlist](../trading/watchlist.md) explains them.

### What it keeps

Under `trade.config.watchlist_manager`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Use the watchlist manager** `enabled` | The trader asks the watchlist manager for a turbo before searching Saxo itself. | On |
| **Look for turbos at start** `startup_refresh` | The manager searches Saxo as soon as it starts, rather than at its first interval. | On |
| **Accept an old turbo** `accept_stale` | The trader takes a turbo the manager kept past its age. | Off |
| **Directions kept** `directions` | For which directions the manager keeps a turbo ready. | `long`, `short` |

### How often

Under `trade.config.watchlist_manager`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Watchlist answers within** `request_timeout_seconds` | How long the trader waits for the watchlist manager before searching Saxo itself. | 1 s |
| **Turbos looked for every** `refresh_interval_seconds` | How often the watchlist manager searches Saxo for the turbos it keeps. | 300 s |
| **A turbo kept is old after** `stale_after_seconds` | Past this, a turbo the manager kept is old: the trader refuses it unless old ones are accepted. | 330 s |

### Where it runs

Under `trade.config.watchlist_manager`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Watchlist manager's address** `service_url` | Where the trader and the admin reach the watchlist manager. Set on the server, for the trader and the admin. | `http://watchlist_manager1:8081` |
| **Watchlist manager listens on** `api_host` | The address the watchlist manager listens on. Set on the server, for the watchlist manager. | `0.0.0.0` |
| **Watchlist manager's port** `api_port` | The port the watchlist manager listens on. Set on the server, for the watchlist manager. | 8081 |
