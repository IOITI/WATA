# The admin

What the Python does that the Go must do too, read in the code of 0.114.2 (6260c32) on 2026-12-23, before the port began.
It is a reading, not a proof: the reference answers and the outside-behaviour tests decide (`../README.md`). Line numbers
are that version's.

Paths are relative to the repository.

Bare names are in `src/admin/`, `r/` is `src/admin/routers/`, `ui/` is `admin_ui/src/`.

## 1. Coupling

One uvicorn process, one event loop (`__init__.py:28`). All 261 handlers are `async def`; file work goes to pool threads. `build_context` (`context.py:338-586`) fills about 45 fields, with circular late wiring between backtests, market days, nightly runs, Edge Watch and the agent (493-585).

The lifespan starts 25 tasks (`app.py:218-293`), cancelled but not awaited at stop (304-308).

| Task (`app.py` line) | Period | Writes |
|---|---|---|
| StateWatcher 220 | 3 s while someone listens | – |
| proxies 222; live prices 226 | 30 s; while a chart listens | – |
| backtests 229 | queue | runs/, remakes.json |
| downloads 232; research export 235 | 60 s; 15 min | price_history/ |
| paper 238 | 15 min | paper/, runs/ |
| nightly 241, forward checks 244, live check 247 | 300 s or woken | configurations/, _research/forward/, live_check/ |
| Edge Watch 250 | 30 s market open, 900 s closed | edge_watch/, `trade_risk_state`, audit |
| market days 253 | 300 s or woken | market_days/ |
| MCP tokens 256 | 5 s | last use (SQL) |
| release 262; disk 265 | 5 s; 300 s | announced.json; said.json |
| agent 259, its seven helpers 268-286 | queue; 20 s to 15 min | admin/agent/ |
| LuxAlgo checks 289, rule checks 293 | queues | admin/ta/ |

Locks: 20 `threading`, 6 `asyncio.Lock`, no flock. The scripts' RLock (`ta_scripts.py:193`) is re-taken by its holder (`script_details.py:256` then 115; `rule_history.py:306` then `ta_rules.py:463`). A Go mutex would deadlock there.

Unlocked today, so data races in Go:
- Sessions, throttle, TOTP counter (`auth.py:96,206,269`); event subscribers (`events.py:53`).
- `BacktestService._waiting/_running/_cancelled`, written on the loop and read in pool threads (`backtests.py:472-480,1737,1795,1914`).
- `_grids/_identities`, written in pool threads (1700, 1717).
- Read-modify-write of status.json, remakes.json and paper/*.json (1297, 2042, 2213-2262).
- Caches of configurations (`backtest_configurations.py:200-219`) and market days (cleared in a thread, `market_days_service.py:429`; evicted on the loop, 624).
- Edge Watch models, downloads' state, the check queues.

Backtest finish hooks run in order, on the loop, after a remake is settled (`backtests.py:1030,1472`).

Already racy in Python:
- config.json's revision check and replace hold no lock (`config_editor.py:367-374`).
- `ForwardChecks.start` counts (`forward_checks.py:255-258`) before it locks (283).
- `JobFile.put` reads outside its lock (`agent_jobs.py:45-49`).
- `asyncio.Event.set()` is called from pool threads (`forward_checks.py:293`, `live_check_service.py:198`).

Differs from AGENTS.md:
- **Forward checks:** one the operator stops never says its end on Telegram. `stop` runs in a pool thread (`r/research.py:218`), where `_tell` finds no loop and returns silently (`forward_checks.py:610-616`). Fixed in Python since (0.115.0).

## 2. Strangler proxy

Feasible for read routes while Python keeps the session. Not splittable between two processes:
- **Sessions, throttle, TOTP counter:** memory only. Every authenticated request slides the idle timer (`auth.py:433`); streams re-check the session each second (`r/system.py:140`).
- **Event hub, live prices, periodic tasks:** two copies would announce, ask runs and pause entries twice.
- **Backtests:** `recover()` marks every queued or running run interrupted at start (`backtests.py:1318-1330`). A run outside this process's `_running` reads as interrupted (1737, 1914). Downloads behave likewise (`downloads.py:236-240`).
- **Others:** studies (`studies.py:55`), check queues, restart plan (`service_restart.py:155`), LuxAlgo sign-in (`luxalgo_auth.py:76-79`), MCP pause (read once, `mcp_server/pause.py:21`), the agent.
- **File stores:** locks in memory, fixed `.part` names.

Splittable, their state being in PostgreSQL: vault, Saxo login, MCP tokens (re-read every 5 s).

Self-contained reads, the session check aside:
- the 12 GETs of `r/trading.py`;
- `/api/ta/{signals,engine,monitor,monitor/now,history}`;
- `/api/logs*`, `/api/audit`, `/api/execution-timing`, `/api/config/catalog`;
- `/api/data/assets/*` except `live`.

`/api/system/health` is not: it reads Edge Watch and the disk watch in process.

A front must:
- preserve `Host` (`auth.py:419-426`) and be in `admin.trusted_proxy_hosts`;
- leave the browser's address as the last `X-Forwarded-For` entry, the one believed (403-416). Go's `ReverseProxy` with a `Director` appends its own peer, so every browser would become Traefik's address and share one lockout.

Outside ties:
- watadeploy finds the admin's children by `-m src.backtest.run`, `-m src.backtest.turbo_model` and `-m src.research.study` in `docker top`, and probes with `docker exec … python` (`src/release/host.py:52-53,434-441,698-703`).
- `code_digest` hashes Python sources, `analysis.py`, `prices.py` and `ta_rules.py` included (`src/backtest/figures.py:307-343`). A change there turns every run stale.
- ta_engine, backtest and research import `src.admin`.

## 3. HTTP contract

- **Routes:** 260 under `/api`. Public: healthz, `POST /api/session`, two OAuth callbacks (303). `/mcp` has its own gate.
- **Errors:** `{"detail": "text"}` from 13 handlers (404, 409, 422, 502, 503; `app.py:316-367`), while pydantic's own 422 is a list.
- **Extra error keys:** `retry_after`, doubled by a `Retry-After` header (`r/session.py:59-63`); `replaced` on a run's 404 (`r/backtests.py:370`).
- **Client:** `ui/lib/api.ts:204-260` takes the string or joins the list's `msg` with "; ". It reads the header rather than the key, and calls `json()` on every 2xx but 204.
- **Texts matched by pages:** `ui/lib/errorWords.ts:8-11`, `ui/features/ta/signals/ruleModel.ts:23,30`, `ui/features/ta/ScriptEditorPage.tsx:175`, `ui/features/ta/data/wataBars.ts:123`.
- **Python quoting:** details quote names with `repr` (`ta_rules.py:425`). The rule timeline parses audit texts back, `ast.literal_eval` included (`rule_history.py:161-241`).
- **Origin:** unsafe methods need an `Origin` whose host equals `Host`, else 403.
- **Headers** (`app.py:53-123`): CSP, a second one for two worker files, DENY, nosniff, no-referrer.
- **Caching:** `no-store` on `/api/` except a versioned script picture; it overwrites the agent files' `max-age` (`r/agent.py:330`). index.html is `no-cache`.
- **gzip:** from 4,096 bytes, level 5, never for `/mcp` or `Accept: text/event-stream` (126-145).
- **SSE** (`r/system.py:121`, `r/data.py:1375`, `r/agent.py:626`): `retry:` 5000, 2000, 3000; `: keep-alive` after 15 s; `X-Accel-Buffering: no`; at least 19 event names on the first.
- **Files:** downloads are Pine source, script picture and agent files. Uploads are multipart, 413 past the size. CSV is made in the browser.
- **Paging:** positions page by limit (2,000 at most), offset and total.
- **Inferred:** `GET` on a POST-only path answers the catch-all's 404, not 405 (172-184).

## 4. Validation and encoding

- 77 models, 201 fields, 35 required, 126 `Field()` (101 `max_length`).
- No custom validator, `extra` or strict mode: unknown keys are ignored, "5" becomes 5, "true" true, ISO text a date. Keys match exactly, where Go's decoder ignores case.
- Queries: 44 dates, 40 aliases (`from`, `to`), 21 patterns, 8 repeated lists.
- One union, `bool | int | float | str` (`r/ta.py:195`). Absent differs from null in `r/backtests.py:334-344`.
- Eight free dicts are checked by hand, `true` not being an int (`backtests.py:767`).
- 401 comes before a wrong body's 422 (`tests/test_admin_api.py:864-868`).
- Answers have no `response_model`: None and `[]` are kept, in insertion order, and NaN becomes null (`queries.py:208`).
- Datetimes are isoformat with `+00:00`, microseconds only when non-zero; others end in `Z` (`processes.py:85`). There is no Decimal column. Bars are written apart (`r/data.py:940-950`).
- Lengths count code points; rule and script names compare by `casefold`.

## 5. File stores

Usual protocol: `<file>.part` then `os.replace`, indent 2, ASCII escapes (`processes.py:59-64`), no fsync.

| File | Specifics |
|---|---|
| etc/config.json | revision = sha256 of bytes; validated first; the only fsync (`config_editor.py:303-374`). 14 editable paths taken whole, in the browser's key order; floats restored (199-240) |
| its `.bak-*`, `.changes.jsonl` | 20 kept, local time; rewritten whole, 1,000 lines |
| admin/ta/rules.json | revision = sha256 of bytes (`ta_rules.py:294-414`); also read by ta_engine and watadeploy |
| rules.history.jsonl; scripts/ID/ | append; versions never rewritten |
| origins, luxalgo_compat, details .json | indent 1, UTF-8 |
| log/wata-admin/audit.jsonl | append; two writers (admin, `cli.py:94`) |
| backtests/runs/ID/ | request.json last; the child writes results |
| experiments.jsonl, market_days/notes.jsonl | append |
| price_history/research/days | folder renamed whole, manifest last |
| admin/agent queue, routines, memory | indent 1, UTF-8 |
| admin/deploy/requests/ | sorted keys, `.tmp` then replace; watched by systemd |

- **Hashes of Python's JSON text:** configuration ids (`backtest_configurations.py:62-78`, every number as a float repr), queue and routine revisions (`research_queue.py:120`, `agent_routines.py:200`).
- **Seeded figures** rest on CPython's Mersenne Twister `choice` and `shuffle`: `edge_watch.py:213`, `trade_autopsy.py:291`, `day_tail.py:130`, `challengers.py:59`, `market_day_results.py:202`.

## 6. Auth

- **Password:** scrypt n=16384, r=8, p=1, hex salt and hash in credentials.json (`auth.py:33-34,109-142`).
- **Session:** 32 random bytes, in memory, 60 min idle, 12 h at most. Cookie `__Host-wata_admin_session` (no prefix when `cookie_secure` is false), HttpOnly, SameSite=Strict. A new mtime of credentials.json ends them all.
- **TOTP:** SHA1, 6 digits, 30 s, ±1 step, each code once.
- **Throttle:** 5 failures, 900 s, attempts under way counted.
- **Audit:** `{"at","ip","action","detail"}` per line, never truncated (`audit.py:22-60`).

## 7. queries.py (2,315 lines)

- 75 public queries; dynamic SQL from whitelists only (685, 713, 749, 806, 1757).
- Read-only pool of 3 (`context.py:396-405`), writer pool of 1. Client-side `command_timeout` 30 s (`src/database/postgres.py:120-128`), no `statement_timeout`.
- Any exception gives 503 (164-205); one saying "does not exist" reads as empty (279, 439-449).
- jsonb arrives as text (262), `trader__` prefixes become nested objects (217-233), figures use Python's `round`.

## 8. Sizes and tests

125 files, 42,229 lines (the other 40 files are `agent/` and `mcp_server/`).

| Module | Files / lines | Test files / functions |
|---|---|---|
| HTTP shell, auth, events | 13 / 2,276 | 6 / 291 |
| Trading views, queries | 12 / 3,986 | 11 / 149 |
| Operations | 19 / 3,911 | 9 / 165 |
| Configuration | 9 / 3,392 | 3 / 67 |
| Data, prices | 7 / 4,002 | 6 / 192 |
| Backtests | 8 / 5,619 | 7 / 168 |
| Research | 15 / 3,337 | 15 / 120 |
| Live judgement | 8 / 3,122 | 5 / 80 |
| Market days | 7 / 3,484 | 7 / 122 |
| Technical analysis | 11 / 4,386 | 10 / 184 |
| LuxAlgo | 5 / 1,389 | 5 / 54 |
| Agent glue | 11 / 3,325 | 11 / 98 |

- Of 1,690 test functions, 374 go through HTTP, in process over Python fakes (`tests/test_admin_api.py:333-836`). None can target another server by URL as written.
- About 175 touch private names or patch `src.*`. Some read Python source (`tests/test_admin_vault.py:369`, `tests/test_config_catalog.py:37`, `tests/test_release_manifest.py:193`).
- 23 of the 75 queries run on a real PostgreSQL (`tests/test_infrastructure_live.py`).
- `verdictParity.json` holds Python and TypeScript to the same verdicts (`tests/test_run_verdict.py:11`). `admin_ui/dev/fake_api.py` runs the real Python app over fakes.

## Not verified

- Framework behaviour (FastAPI, Starlette, uvicorn, Go's standard library) comes from knowledge; no installed copy was read.
- `ui/lib/types.ts` (6,421 lines) and the second half of `market_days_service.py` are unread. `health.py`, `service_restart.py`, `disk.py` and the agent glue were only skimmed.
- Test counts are static, with parametrised cases not expanded. Server files and data were not seen.
