---
paths:
  - "internal/vault/**"
  - "internal/saxo/login/**"
  - "internal/admin/credentials/**"
  - "internal/admin/saxologin/**"
  - "internal/admin/mcptokens/**"
  - "internal/admin/console/**"
  - "internal/postgres/credentials.go"
  - "internal/postgres/saxologin.go"
  - "internal/postgres/mcptokens.go"
  - "conformance/admin/test_credentials.py"
  - "conformance/admin/test_saxo_login.py"
---

# Credentials and logins

Where each secret is kept, who can open it, and how Saxo's login is renewed by four services without ever using a token twice.

## Sealed for the services that read them

**Credentials are sealed in PostgreSQL for the services that read them** (`internal/vault`):

- `credentials.go` lists each (`telegram.bot`, `webhook.token`, `internal.token`, `capital.login`, `heartbeat.url`, `saxo.live.app`, `saxo.simulation.app`, `anthropic.api`), its readers (the roles it is sealed for), its parts (public or secret), how each is checked, where it is laid over the configuration in memory (`Overlay`, so that `telegram.bot_token` is read as before) and its old place. A new credential is an entry there, and its readers' tests; a new reader of one needs its row sealed again for it (by a service that reads it already: the admin cannot open what it does not read).
- `sealed.go` (pure): AES-256-GCM over the value, its key wrapped per reader with X25519 and HKDF-SHA256, the name bound into each (`wata-credential/1/<name>`). `keys.go`: a key pair per role, made by `install_package.sh` (`watactl vault keygen`, never replacing one) in `/app/wata/keys`, each private key mounted into its own container alone (`/app/keys/own`), every public one everywhere; held by `tests/test_deploy_compose.py`. Never in `var/lib` (five services mount it whole) nor `etc` (the admin writes it). No dump and no export holds a key, and the research export never the tables.
- Each service reads its own at its start (`Reader.Read`): a row absent is read at its old place, said; a row that cannot be opened is never read elsewhere, and the service does without it and says so where it would use it (the web server refuses, the trader's polling is refused and its watch says so, the feed idles, the telegram service leaves the messages in the queue), rather than stopping and starting again. The scheduler gives up waiting after two minutes and on Docker's stop (`ReadWaiting`): CI checks it stops in under 5 s.
- The admin (`internal/admin/credentials`, its routes there too) lists them without a value, seals what is entered with the readers' public keys, rotates the tokens (`internal/vault`: the one before accepted an hour for TradingView's, 15 min for the internal one) and opens only what it reads itself: the internal token, the Telegram bot, the webhook token on an audited "Show", the Claude API key for its AI agent. Changes need `config_edit_enabled`, are audited with the name and the last four characters only, and apply at the readers' next start (B's restarts; the admin itself opens its two tokens and the Claude API key on demand, `openedOnDemand`).
- `webhook.token` opens `/webhook` alone, `internal.token` the Bearer endpoints alone (`internal/webserver`, compared in constant time); `WebTokens` never makes a token up (fail closed), and reads the token file of before while a token has no row.
- `watavault migrate` (the compose file's `vault_tools`, profile `tools`, which starts PostgreSQL; a command made by the install script) moves them in once with the services stopped (`--dry-run` first; only what has no row; the internal token made new) and, later and at the operator's word, `--purge-old` clears the old places, only once the services' own validator takes the purged `config.json` (`refusal`: v0.44.0's `ConfigurationManager` still required Saxo's AppKey and AppSecret, and every service would have stopped at its next start). Not in PostgreSQL: what reaches it (its own password, RabbitMQ's), the keys, the control service's token, Traefik's certificates, the admin's sign-in.

## Saxo's login

**Saxo's login is in PostgreSQL** (`internal/saxo/login`), sealed for the four services that log in to Saxo (`SaxoReaders`: trader, position monitor, watchlist manager, price recorder):

- `saxo_token` holds one row per environment (`live`, `simulation`), `generation` written by compare-and-set: a refresh token is used once, and Saxo refuses (and may revoke the grant over) a second use. The lock between containers stays the flock in `var/lib/saxo_auth` (`.token_refresh.lock`): no `SELECT ... FOR UPDATE`, no transaction held across Saxo's answer. A token renewed while PostgreSQL cannot be written waits sealed in `token_spool.json` beside the lock, and the next holder of the lock writes the newer of the two.
- A lapsed login blocks nothing: `needs_authorization_since` is set once (Telegram said once, `remindedEvery` after), the lock released, a code looked for every 5 s for 5 min, then `AuthorizationRequired`. A code is in `saxo_auth_code`, sealed, claimed by one `UPDATE ... RETURNING` (only one service exchanges it), fresh for 10 minutes (`ClaimSaxoCode`).
- Saxo's addresses are constants per environment (`internal/saxo`), the redirect the server's (`SAXO_REDIRECT_URL`, `.env`): every container connects to PostgreSQL as the same user, so a row is no proof of who wrote it, and an address read from one could send the next code elsewhere. The apps keep their AppKey and AppSecret alone. A service refuses to start beside the token file of before, and reads config.json's app while its row is absent.
- The admin (`internal/admin/saxologin`) reads the row's dates, never a token; `Authorize` makes a link with a random `state` kept hashed 10 min, used once by the callback (`/api/saxo/callback`, public: the state admits it) or by the address pasted; `HandOver` seals the code. `watasaxoauth` (`internal/admin/saxologin`) does the same on the server.
- `saxo_auth.env` stays a setting of the server: a switch would mix the two accounts' positions in `turbo_data_position`, whose reconciliation would close the other's rows.
- `watavault migrate` moves the token file in under the flock and renames it `.imported` (a container of before must never use a refresh token renewed since); `export-saxo`, in the trader's container (`vault_tools` holds no private key), writes it back for a return to v0.43, encrypted with the secret of the app the services log in with.

## The MCP tokens

- **The MCP tokens are in PostgreSQL** (`mcp_token`, `internal/admin/mcptokens`, outside `internal/admin/endpoint/tools`, which imports no database): their sha256, read again every 5 s for the gate (`Store.Keep`), a last use written once a minute at most; made from the System page (shown once) or `watamcptoken`. The file of before is moved in the first time the table is empty, then renamed `.imported`.
