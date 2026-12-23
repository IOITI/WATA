# Web server, watchlist manager, scheduler, Telegram, control service; credentials, logs, configuration

What the Python does that the Go must do too, read in the code of 0.114.2 (6260c32) on 2026-12-23, before the port began.
It is a reading, not a proof: the reference answers and the outside-behaviour tests decide (`../README.md`). Line numbers
are that version's.

Paths are relative to the repository; a bare file name is in the folder just named. (K) marks library behaviour known, not read.

Three facts matter most for running both languages side by side:
- An early empty long-poll answer slows the trader until it restarts (section 1).
- A `date_saved` with a UTC offset breaks the Python services' Saxo login (section 2).
- The deploy tooling runs `python` inside every WATA image (section 1).

## 1. HTTP

**web_server** (`src/web_server/__init__.py`): port 80, idle connections kept 75 s (:345), `/docs` on (:31).

- **Address check** (:75-102): skipped for four exact paths (:54), reads the first X-Forwarded-For item. A refusal is raised inside the middleware, so the caller gets 500 text/plain `Internal Server Error`, not 403. Traefik's six addresses are all among the app's seven (`deploy/docker-compose.yml:211`), so only Docker-network callers meet it.
- **Bearer** (:105-123): wrong token 401 `{"detail":"Unauthorized"}`; missing 401 `{"detail":"Not authenticated"}` (K; 403 before FastAPI 0.122).
- **POST /webhook?token=** (:193-237), checked in this order:
  - no token: 400 `{"error":"Missing token parameter"}`; wrong: 401 `{"error":"Unauthorized"}`
  - not JSON: 500; schema: 400 `{"error":"Bad Request"}`
  - over 300 s ahead: 400 `{"error":"signal_timestamp is ahead of the server's clock"}`
  - engine index: 200 `{"status":"ignored","reason":"<indice> takes the TA engine's signals"}`
  - otherwise 200 `{"status":"success","signal_uuid":…}` or `{"status":"superseded","signal_uuid":…,"reason":"a newer signal of <indice> is kept"}`
- **POST /internal/signal** (:240-278): the same without the source check. `X-WATA-Signal-Key` holds 1-200 characters, last 256 kept (`signal_store.py:23-60`); repeated: `{"status":"success","signal_uuid":<first>,"repeated":true}`.
- **POST /internal/warm** (:281): `{"status":"warm"}` or the same 400.
- **GET /internal/webhook** (:306): `{"sources":{},"ignored":{<indice>:{count,first_at,last_at,last_action}}}`.
- **GET /latest-signals** (:315-331): without `after`, everything at once. With it, records of a greater `seq`, waiting `wait_ms` clamped to 0-30,000, then 200 `[]`. An `after` above the counter counts as 0 (`signal_store.py:149`). Non-integers: 422. Record: action, indice, signal_uuid, signal_timestamp, alert_timestamp, received_timestamp (milliseconds, `Z`), confidence if given, seq.
- **Timestamp patterns are unanchored** (`src/schema/__init__.py:11`): surrounding text passes, then `strptime` raises (`signal_store.py:80`), a 500.

**Its clients:** an empty answer in under half of `wait_ms`, or a signal without `seq`, puts the trader on 500 ms polling until it restarts (`src/trade/signal_polling_client.py:80-89`). A warm wake-up must therefore never end a poll. For the engine any status but 200 is final, after one 401 retry (`src/ta_engine/sender.py:154-162`).

**watchlist_manager** (`src/watchlist_manager/__init__.py`): 8081 unless configured (:155-165), 75 s, no auth.
- `/healthz` (:127): 200 or 503 with the same snapshot (`manager.py:186-199`). The admin needs `ready` in both (`src/admin/services.py:95-104`).
- `/watchlist/best` (:135-152): bad `direction` 422; 400 `{"detail":"Either 'indice' or 'underlying_uic' must be provided"}`; 404 `{"detail":"No cached turbo available for the requested key"}`; 200 the turbo plus `watchlist` (`manager.py:165-176`).

**service_control** (`src/service_control/app.py`): 8090, idle 5 s (K), no docs.
- `/health` is open, `{"ok":true}`. Otherwise Bearer, 401 `{"detail":"Not authorised"}`.
- `/services` (:66) returns the state keys of `docker.py:97-113` plus `restarting` and `last_restart`.
- `POST /services/{service}/restart`: 202 `{service,container,requested_at}`; 404, 409, 429 with `Retry-After`, 503 (texts :94-110). A container whose image is not named `wata-base:…` gets 409 (`docker.py:33`, :94).

**Deploy tooling:** `docker exec <container> python -c` probes web_server, watchlist_manager, admin and service_control (`src/release/host.py:434-441`, :773-799). `docker run --entrypoint python` reads manifests and checks the configuration (:404, :464).

## 2. Formats

**RabbitMQ**
- `telegram_channel`: durable false, no other flag (`src/mq_telegram/__init__.py:178`, `tools.py:10`, `async_tools.py:44`, `src/saxo_authen/__init__.py:255`). Body `{"message":"…"}`.
- `trading-ops`: durable true (`src/scheduler/__init__.py:263`, `src/admin/services.py:176`, `src/trade/ops_queue.py:54`, `src/position_monitor/__init__.py:772`), transient messages, prefetch 1, never requeued (:618).
  - `{"action":"close_position","position_id","requested_at"[,"reason"]}`: a `reason` means the trader sent it (:549). Taken only when 0-60 s old (:540), so a time rounded up is refused.
  - The scheduler's `daily_stats` carries constant 2024 timestamps (`src/scheduler/__init__.py:52-58`).
- `wata.prices`: topic, durable false, transient, 10 s expiry (`src/capital_feed/live.py:30`, :203-221). Readers' queues are exclusive, auto-delete, drop-head, 50 long (monitor) or 1000 (admin).
- `trading-signals` is declared by no code, though AGENTS.md lists it.

**Sealed credential** (`src/vault/sealed.py:25-95`): `{"format":1,"alg":"X25519-HKDF-SHA256-AES256GCM","nonce","data","readers":{<role>:{"epk","nonce","key"}}}`.
- Padded standard base64, strict; 12-byte nonces; tag appended; 32-byte data key. Plaintext is compact ASCII JSON with sorted keys.
- Associated data `wata-credential/1/<name>`; a wrap adds `/<role>`, which is also its HKDF info. Salt: raw ephemeral public key, then the reader's. Output 32 bytes.
- Keys: `/app/keys/own/private.key` (PKCS8 PEM), `/app/keys/public/<role>.pub` (SPKI PEM) (`keys.py:27-75`).
- Tokens: `{token, previous, rotated_at}`, grace 3600 s webhook, 900 s internal (`tokens.py:12-49`).
- When the `internal.token` row cannot be opened, clients still send the old file's token (`src/web_server_token.py:106-128`). AGENTS.md says such a row is never read elsewhere.

**Saxo login** (`src/saxo_authen/`)
- Row `saxo_token`, compare-and-set on `generation` (`token_store.py:243-286`), sealed as `saxo.<env>.tokens`; the code as `saxo.<env>.code`.
- Its value is Saxo's answer plus `date_saved`, naive local time (`__init__.py:571`) compared with a naive now (:465-471): an offset or `Z` makes Python raise.
- Spool `token_spool.json`, 0600, renamed into place: `{environment, generation, sealed}` (`token_store.py:188-208`).
- Lock `.token_refresh.lock` in the same folder: BSD `flock`, exclusive, blocking, no timeout, held during Saxo's answer (`__init__.py:212-225`, :620).

**Legacy files:** Fernet, PBKDF2-SHA256, 100,000 iterations, salts `.key_salt` (`__init__.py:138-168`) and `.webserver_key_salt` (`src/web_server_token.py:47-57`). **MCP tokens:** sha256 hex in `mcp_token`, admin only.

## 3. Logs and heartbeats

**Writer** (`src/logging_helper/__init__.py:48-69`): `{log_path}/{app}/{app}.log`, rotated at 2,097,152 bytes, 31 kept, `%(asctime)s - %(levelname)s - %(name)s - %(message)s`. Times are local with `,mmm`; compose sets no TZ. uvicorn and `print` lines never reach the file.

**Readers**, all on the current file only:
- Logs page and `ops_logs`: regex `src/admin/logs.py:31-34`, last 1 MiB, Python's five level names (`WARN` disappears under a level filter), no space in the logger's name. Price recorder and service_control are missing (:13-23).
- Health markers (`src/admin/health.py:53-72`): `Trader startup complete`, `Starting WATA Async Trader`, `Shutting down WATA Async Trader`, `WATA scheduler is running`, `Started wata-scheduler application`, `WATA scheduler stopped`. The scheduler's also decide restarts (`src/admin/service_restart.py:374-417`), deploys (`host.py:59`, :730-784) and CI (`.github/workflows/ci.yml:129`).
- `execution_timing_<date>.jsonl`, trader to admin (`src/admin/timing.py:12`).

**Heartbeats** (`service_heartbeat`, `src/database/postgres.py:316`, :994), JSON written by the trader (`src/trade/trader_watch.py:237-257`) and position monitor (`src/position_monitor/__init__.py:384-417`) alone:
- Most keys: `health.py:498-564`, `src/mq_telegram/commands.py:282-329`.
- `close_intents[].position_id`, `positions_listed`: `host.py:650-662`, `service_restart.py:315-324`.
- `saxo_login`: `src/admin/routers/trading.py:115-124`; `saxo_session`: `live_safety.py:128`.
- `last_poll_at`, `last_message_at`, `last_update_at`, `signal_silence_minutes`: no reader.
- `started_at` must not precede the container's start (`host.py:765`).

## 4. ConfigurationManager (`src/configuration/__init__.py`)

- Stops at the first error: 56 refusals, 12 required paths (:60-73, `duckdb.persistant.db_path` among them), seven rule types checked.
- The operator reads the text word for word on the Configuration page (`src/admin/config_editor.py:354-359`), in `watadeploy check-config` and on System (`host.py:1261-1277`).
- `day_trading`'s three percents must be JSON floats: `5` is refused, `5.0` taken (:177-193).
- A `day_trading` rule listed before `market_closed_dates` crashed (`re` was imported in the other branch): fixed in Python since.
- Defaults in memory: `logging.format` (:109), timezone (:312). Overlay: `telegram.bot` alone (`src/vault/credentials.py:73`).
- Getters: `get_config_value` (a present null returns None, not the default, :616), `get_logging_config`, `get_rabbitmq_config`.

## 5. Scheduler and Telegram

- Daily: 09:00 calendars and disk (:62-101), 22:00 report (:48), `close_position_time` in the market's timezone (:150). Every minute: early close, within 120 s (:168-185).
- Nothing is persisted: a job missed while stopped is skipped. Jobs run one at a time, and an exception ends the process (:303).
- `schedule` 1.2.1 runs each daily job twice on the Saturday before the autumn clock change, an hour apart (simulated in UTC: 24 October 2026, 22:00 and 23:00 Paris). Go runs it once, on purpose.
- Close: three attempts, waits 2 s and 4 s (`src/delivery.py:10`), no signal key, so an attempt whose answer was lost is stored twice.
- Telegram (`src/mq_telegram/__init__.py:33-85`): no parse mode, nothing split or cut, 10 s timeout. No answer, 429, 5xx, 401, 403, 404 or "chat not found": requeued after 5 s, for ever, `retry_after` ignored. Other 4xx (too long) and bodies without `message` are dropped.

## 6. Dead code

- `src/database/__init__.py`, 918 lines: only `tests/test_db_position_manager.py:6` uses it. Python still executes it as the parent package of `src.database.postgres`, hence `import duckdb` (:3) in seven containers. web_server, telegram, scheduler and service_control never load it. `src/release/check.py:30` imports duckdb too.
- `migration.py` 209 lines (run by hand), `show_data.py` 49.
- `postgres.py`: `AsyncDbTokenManager` (:834, 35 lines) with its table (:287); three position methods (:602, :619, :738; 30 lines).
- Scheduler :104-146 (commented) and :278-280; `src/mq_telegram/tools.py:27-28`, never true.
- `check_positions_on_saxo_api` is handled (`src/position_monitor/__init__.py:637`) but nothing sends it.
- Dormant: SaxoAuth's file code, used only while the old token file exists or the key is missing (:102-106).

## 7. Tests

About 360 functions.
- HTTP answers, set up by patching Python: web server 27, service_control 50 (partly).
- Requests at the client: polling 6, sender 14, watchlist 4.
- Real PostgreSQL and RabbitMQ, driven through the Python managers: `test_infrastructure_live.py` 22.
- Python internals: signal store 12, Telegram 41, vault 33, Saxo 30, configuration 22, redaction 12, database 71 (16 on the dead DuckDB code), others 18.
- `test_vault_sealed.py` holds no fixed envelope, only round trips. The scheduler has no test file.

## Not verified

- No service, test, database or broker was run. The 500 for a refused address comes from Starlette 0.46.2 and a test, not the pinned 1.3.1.
- The server's `config.json`, timezone and rows, and what Saxo, Telegram and Docker really answer.
- `src/database/__init__.py`, `migration.py` and `show_data.py` were read by their definitions only.
