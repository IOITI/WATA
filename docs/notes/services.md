---
paths:
  - "internal/program/**"
  - "internal/rabbit/**"
  - "internal/scheduler/**"
  - "internal/notifier/**"
  - "internal/telegram/**"
  - "internal/message/**"
  - "cmd/wata-telegram/**"
  - "cmd/wata-scheduler/**"
  - "conformance/services/test_telegram.py"
  - "conformance/services/test_scheduler.py"
---

# What every service does: start, stop, messages

How a service starts, stops and says that it is alive, and how the messages go between them and to Telegram.

## Between the services

- **RabbitMQ** — queues: `trading-ops` (ops/daily_stats, and the closes the admin asks and the trader hands over), `telegram_channel` (notifications); topic exchange `wata.prices` (the Capital.com feed's live quotes and bars, transient, read by the admin while a chart follows them, and by the position monitor while `position_management.index_between_quotes`)

## Start, stop, heartbeat

- **A service runs as `program.Run`** (`internal/program`): it listens to Docker's stop from its first moment, loads the configuration, opens its log, then runs.
- **A service stops cleanly on Docker's stop** (since v0.40.0; before, every stop was a kill after 10 s): `init: true` on every WATA service of the compose file hands SIGTERM to its program (tini as PID 1; a shell in between never passed it on, and a process of PID 1 ignores what it has no handler for). The trader finishes the signal in hand and polls no more (`trader.run`, `stop_grace_period` 60 s): cut off between Saxo taking an order and WATA writing it down, a position would have no row, and nothing would adopt it. The position monitor starts no sale and waits for the one under way (`monitor.stop` in `internal/monitor`, outside what the backtests' fingerprint holds; 45 s), its loops cancelled only then. A close still being tried then goes back to the queue, for its next start. The scheduler leaves its loop between two jobs. The web servers, the recorder, the feed and the TA engine stop on the same signal (`internal/program`). CI stops the scheduler's container and reads its line (`A service stops at once and cleanly on Docker's stop`).
- **The trader and the position monitor beat every 15 s** (`service_heartbeat`, `internal/program`, written in the background, never in a trade's way): the admin's health judges them by it (`Beat.trader`, `Beat.positionMonitor`, `withBeats` in `internal/admin/health`; a monitor without a consumer on `trading-ops` stays down), the log line and the queue consumer remaining for a service of before. No beat for 90 s is down.

## Telegram

- **An alert does not need the server's queue, nor the server**: `telegram.Sender.Send` sends to Telegram's Bot API itself when RabbitMQ refuses, or does not take it within five seconds (the bot token never logged); `WATA_HEARTBEAT_URL` (`.env`, the position monitor's container alone) is an outside dead-man's switch, pinged every minute while the stream is heard (`monitor.hears`), never logged.
- **The bot answers commands, and only reads** (`internal/notifier/bot`, `poller.go`; `reporting.telegram_commands`, off unless true, checked by `internal/config`): `/status`, `/positions`, `/day`, `/signals`, `/help`, read with getUpdates in a goroutine of the telegram service beside the queue's consumer. Only the chat the bot sends to is answered (another is passed over without a word), a command once (none older than 2 min, none past 6 a minute), in one message, and only getUpdates and sendMessage are asked of Telegram. Each command opens its own connection with `default_transaction_read_only` and runs only the reads its `reader` names; the reasons the services wrote are cleaned as log lines are, long numbers taken out, and no answer names an id, a key or a token. Nothing there pauses, resumes, closes, restarts or changes a setting or a rule, and nothing is published to a queue: `internal/notifier/bot/bot_test.go` holds the package's imports (none that publishes or trades) and the chat, and its `TestTheDatabaseIsOnlyRead` runs them on a real database and sees a write refused.
