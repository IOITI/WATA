# Settings: console and server

What the console may do, and where the services connect, listen and write: each setting, its key, its value.

Most of these are **set on the server**, for the services named: the console shows them and does not change them. Edit
`/app/wata/etc/config.json` there, with the market closed and nothing held, then restart those services from the **System** page.
A mistake in the file keeps a service from starting: see
[A mistake in config.json](../operating/when-something-goes-wrong.md#a-mistake-in-configjson).

After each name stands its key in `config.json`. **As installed** is the value WATA comes with, or the one it takes when the
file says nothing.

## Admin interface

The console: its sessions, its switches, where it listens and keeps its files. [Access to the console](../operating/access.md) explains them.

### Sessions

Under `admin`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Signed out after idle** `session_idle_minutes` | A session left without a request for this long is closed. Between 5 and 1,440 min. | 60 min |
| **Signed out after at most** `session_max_age_minutes` | A session is closed this long after it was opened, whatever its use. Between 15 and 10,080 min. | 720 min |
| **Secure session cookie** `cookie_secure` | The session's cookie travels over HTTPS alone. Off is only for a console opened without HTTPS, on your own machine. Set on the server, for the admin. | On |

### Switches

What the console may do, kept out of its own reach. Set on the server, for the admin. Under `admin`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Operator actions** `actions_enabled` | Closing a position, sending a signal, pausing entries, authorising Saxo from the page. | On |
| **Editing the configuration** `config_edit_enabled` | Saving the Configuration page, restoring a version, and the Data pages' settings. | On |

### Where it listens

Set on the server, for the admin. Under `admin`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Proxies believed** `trusted_proxy_hosts` | The proxies, by name or by address, that are believed when they say where a request comes from. | `traefik` |
| **Admin listens on** `api_host` | The address the admin listens on in its container. | `0.0.0.0` |
| **Admin's port** `api_port` | The port the admin listens on in its container. | 8082 |

### Files

Set on the server, for the admin. Under `admin.persistant`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Admin's password file** `credentials_path` | Your password's hash and TOTP key. | `/app/var/lib/admin/credentials.json` |
| **Database dumps' folder** `backups_path` | Read only, for health. | `/app/var/lib/backups` |
| **Pine scripts' folder** `ta_path` | The scripts and the signal rules. | `/app/var/lib/admin/ta` |

## Logs

What the services write in their logs, and where. [Day to day](../operating/day-to-day.md) explains them.

### Logs

Under `logging`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Log level** `level` | What every service writes in its log: DEBUG writes the most. One of `DEBUG`, `INFO`, `WARNING`, `ERROR`, `CRITICAL`. | `INFO` |
| **Log line format** `format` | Python's format of each log line. Set on the server, for every service. | `%(asctime)s - %(levelname)s - %(name)s - %(message)s` |
| **Folder of the logs** `persistant.log_path` | Each service writes a file there, in a folder of its own: trader/trader.log. Set on the server, for every service. | `/app/var/log/` |

## Infrastructure

Where the services connect and keep their files: set on the server. [Security and credentials](../operating/security.md) explains them.

### PostgreSQL

Under `postgresql`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Database address** `dsn` | The PostgreSQL address with its user and password (POSTGRES_PASSWORD of /app/wata/.env). Set on the server, for every service. | Yours, never shown |
| **Database connections kept** `pool_min_size` | The trader's and the position monitor's pools; the others keep small fixed ones. Set on the server, for the trader and the position monitor. | 2 |
| **Database connections at most** `pool_max_size` | The trader's and the position monitor's pools. Set on the server, for the trader and the position monitor. | 10 |

### RabbitMQ

Set on the server, for the trader, the position monitor, the scheduler, Telegram, the admin, the price recorder, the Capital.com feed and the TA engine. Under `rabbitmq`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **RabbitMQ's host** `hostname` | Where the services reach the queues. | `rabbitmq1` |
| **RabbitMQ's user** `authentication.username` | The broker's user, trade-app. | `trade-app` |
| **RabbitMQ's password** `authentication.password` | The broker's password. | Yours, never shown |

### Token files

Where the tokens were kept before: read while Credentials has none.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Webhook token's file** `webserver.persistant.token_path` | The webhook and internal token, encrypted. Set on the server, for the web server, the trader, the scheduler, the admin and the TA engine. | `/app/var/lib/web_server/persist_token.json` |
| **Saxo token's file** `authentication.persistant.token_path` | Saxo's tokens, encrypted, beside the lock the services renew them under. Set on the server, for the trader, the position monitor, the watchlist manager, the admin and the price recorder. | `/app/var/lib/saxo_auth/persist_token.json` |

## Credentials

The logins and secrets WATA uses, and where each is kept. [Security and credentials](../operating/security.md) explains them.

### Saxo's app in config.json

Where the app was kept before: read while Credentials has none. Its redirect addresses are read while SAXO_REDIRECT_URL is not set. Under `authentication.saxo.app_config_object`.

| Setting | What it does | As installed |
| --- | --- | --- |
| **Saxo's login page** `AuthorizationEndpoint` | live.logonvalidation.net for the live account, sim.logonvalidation.net for the simulation. Set on the server, for the trader, the position monitor, the watchlist manager and the price recorder. | `https://live.logonvalidation.net/authorize` |
| **Saxo's token address** `TokenEndpoint` | Of the same environment as the login page. Set on the server, for the trader, the position monitor, the watchlist manager and the price recorder. | `https://live.logonvalidation.net/token` |
| **Saxo app's redirect addresses** `RedirectUrls` | Where Saxo sends the browser back with the code after a login, as registered in the app. Set on the server, for the trader, the position monitor, the watchlist manager, the admin and the price recorder. | `https://localhost` |

## Keys left from before

These are still in the file, and a new installation needs none of them: leave them as they come. WATA's logins and secrets are
sealed in its database, see [Where the credentials are](../operating/security.md#where-the-credentials-are).

| Key | What it was |
| --- | --- |
| `trade.config.general.api_limits.top_positions` | Open positions asked for at most |
| `trade.config.general.retry_config.retry_sleep_seconds` | Wait between retries |
| `trade.config.general.position_check.check_interval_seconds` | Positions checked every |
| `trade.config.general.position_check.timeout_seconds` | Position check timeout |
| `trade.config.general.websocket.refresh_rate_ms` | WebSocket refresh rate |
| `telegram.bot_name` | Bot's name |
| `trade.persistant.last_action_file` | Last action file |
| `duckdb.persistant.db_path` | DuckDB file |
| `authentication.saxo.app_config_object.AppKey` | Saxo app's key |
| `authentication.saxo.app_config_object.AppSecret` | Saxo app's secret |
| `authentication.saxo.app_config_object.AppName` | Saxo app's name |
| `authentication.saxo.app_config_object.GrantType` | Saxo app's grant type |
| `authentication.saxo.app_config_object.OpenApiBaseUrl` | Saxo's API address |
| `webserver.app_secret` | Token file's key |
| `telegram.bot_token` | Telegram bot's token |
| `telegram.chat_id` | Telegram chat |
