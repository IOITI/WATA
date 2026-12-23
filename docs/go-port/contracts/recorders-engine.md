# Price recorders and the TA engine

What the Python does that the Go must do too, read in the code of 0.114.2 (6260c32) on 2026-12-23, before the port began.
It is a reading, not a proof: the reference answers and the outside-behaviour tests decide (`../README.md`). Line numbers
are that version's.

Shortened: TA (`src/ta_engine`), CF (`src/capital_feed`), PR (`src/price_recorder`), PH (`src/price_history`), PG (`src/database/postgres.py`), RC and RT (`runnerCore.ts`, `runner.ts` in `admin_ui/src/features/ta/engine`).

## Where the code differs from AGENTS.md

- **A changed alert mapping only half applies.** Since v0.104.0 the runner drops alerts outside the `reads` given at load (TA/engine.py:663; RC:589,677,815). The engine reloads a rule only when `RUN_FIELDS` change, which omit `alerts`, `alert_calls` and `confidence_plot` (TA/rules.py:32; TA/engine.py:456-463). On a running rule, unmapping a title works at once, but a newly mapped one raises nothing until the next load, at the latest the daily restart. Fixed in Python since (0.115.0).

## 1. Runner protocol

- **Process**: `node --max-old-space-size=N --permission --allow-fs-read=<dir> runner.mjs`, empty environment (TA/runner.py:53-61,110-118). The shadow runner adds `nice -n 10` and `oom_score_adj` 1000 (TA/\_\_init\_\_.py:136-141; PH/process.py:24).
- **Framing**: one compact JSON object a line, 64 MiB at most, one request at a time (TA/runner.py:27,159-178). Requests carry `id`, `op`; answers `id`, `ok`, `op` (types: RC:64-217).

| op | Request | Answer |
|---|---|---|
| hello | | `pinets`, `node` |
| load | `rule`, `script{source,sha256}`, `libraries[{id,name,version,source,sha256}]`, `inputs{}`, `ticker`, `timeframe`, `bars[[openMs,o,h,l,c,volume,closeMs]]`; optional `detail`, `continued`, `reads{alerts,alert_calls,plots}` | `kind`, `title`, `inputs`, `warnings`, `bars` (count), `milliseconds`, `alerts[{type,id,title,message,time}]`, `plots{title:{openMs:value}}`; detail adds `series`, `runtimeWarnings`; continued adds the mode: `continued`, `whole`, `heap` |
| append | `rule`, `bars` | `bars`, `milliseconds`, `alerts`, `plots`, mode |
| check | `rule` | `bars`, `compared`, `from`, `same`, `differences`, `milliseconds`, mode |
| unload | `rule` | |
| failure | | `ok:false`, `error{message,file,line,column}` |

- **Series**: mid-request, Node may send `{ask,ticker,timeframe,from,to,limit}`. Python answers `{answer,bars}` or `{answer,error}` inside the same timeout, never reading `limit` (TA/runner.py:180-212; RT:68-80).
- **Timeouts**: hello 15 s, engine 30 s, replays 600 s (TA/runner.py:76; TA/settings.py:58; TA/replay.py:399). `ok:false` keeps the process. A timeout, unreadable line, foreign id or NaN to send (`allow_nan=False`) ends it: stdin closed, 2 s, SIGKILL (TA/runner.py:140-178).
- **stderr**: logged by line, 500 characters; the last three join the exit message (TA/runner.py:127-138,184-206).
- **Memory**: `VmRSS`, `VmHWM`; cgroup `memory.max`, `memory.current` less `inactive_file`, `oom_kill` (PH/process.py:51-117).
- **Order and number format matter**:
  - `{{plot_N}}` counts the key order of `plots` (TA/signals.py:100,116-118).
  - Placeholders write a whole JS number as `23000`, bar prices by `repr` as `23000.0` (TA/signals.py:85-104). Decoding every number to a float changes messages.
  - The key order of `inputs` decides whether Node recompiles (RC:577-586).
  - `run_key` is a `repr` of parsed JSON (TA/rules.py:58-60): `1` resaved as `1.0` reloads the rule.

## 2. Bars

- Bucket: `int(t // 10) * 10` on the float receipt time (PR/bars.py:29-31), stamped after `recv` returns (CF/client.py:533-544).
- BarBuilder (PR/bars.py:131-200): an exactly equal quote is no update; a quiet bucket repeats the standing quote if any quote came within 30 s; a closed market drops it; gaps over 360 buckets are jumped. LiveBar alone follows a clock that steps back (CF/live.py:64).
- RangeBarBuilder is integers only (PR/range_bars.py:82-105). Prices become ticks by `round(price * 10**decimals)`, half to even, and return by `round(k / scale, decimals)` (TA/bars.py:127,145). A last bit or the rounding mode matters only when a price has more decimals than `decimals`.
- `decimals` comes from `capital_instrument`, else from the `repr` of the first 2,000 bid closes: at least 2 (0 for day files), at most 5, a whole price counting one (src/admin/prices.py:380-399; TA/replay.py:254-278).
- TimeBars never alters a price (TA/bars.py:50-99).

## 3. Persistence

- Prices are DOUBLE PRECISION, counts SMALLINT capped at 32,767, monitoring memory REAL, JSONB `json.dumps` text; no NUMERIC (PG:1230-1293,1527-1597,1746-1857).
- Bars: one `INSERT…SELECT FROM unnest(…) ON CONFLICT DO NOTHING` (PG:1325-1342); no COPY, no executemany. The first writer of a bucket wins, and a stopping service writes its unfinished bucket as final (CF/recorder.py:632-635; PR/recorder.py:442-445).
- Bars precede their coverage row, without a transaction but safe to repeat (CF/recorder.py:299-312). The TA engine takes the newest coverage row as proof of everything before it (TA/source.py:44-47).
- Partitions: `<table>_yYYYYmMM`, this month and the next (PG:1303-1356). Retention, off by default, finds them by parent name in any schema (PG:1369-1375). BRIN on `price_bar_10s` only (PG:1272).

| File | Format | Writing | Contents read by |
|---|---|---|---|
| Day files, CF/day_files.py:64-90 | 20 columns (PR/export.py:22-26), CRLF, `repr` floats; gzip without name or time | `.part`, rename, no fsync; never rewritten | TA/replay.py:249-261, TA/bench.py:75, lab |
| Quote files, CF/quote_files.py:86-92,171-197 | `rx_ms,t_ms,bid,ask`, LF, `repr` floats, level 6 | a gzip member a minute, truncated on failure; one member 600 s after the day; `flock` for life (277-287) | tests only |
| Dukascopy, PH/dukascopy.py:261-283 | same 20 columns | `.part`, rename | src/admin/data.py:450-512, PH/files.py:90-142, lab |

"The same quotes give the same bytes" (CF/quote_files.py:36) holds for one zlib only. I found no reader that compares bytes.

## 4. Digests

- **Signal cache** (TA/replay.py:371-448), with default `json.dumps` separators and `repr` floats. Rebuilding is acceptable: a miss only reruns the script.
  - runner: one sha256 over `json.dumps(command without the heap flag)` and the bytes of `runner.mjs`; the install path counts.
  - bars: sha256 of `json.dumps(bars)`.
  - key: sha256 of `json.dumps({request without bars, format: 1, runner, bars}, sort_keys=True, default=str)`.
- **Must match**: script and library pins, sha256 of the UTF-8 source, checked again by Node (RC:556-560); the `rules.json` revision, sha256 of its bytes (src/admin/ta_rules.py:300,414). Python reads scripts in text mode (src/admin/ta_scripts.py:258-259), so a CRLF source no longer matches its pin.
- `code_digest` covers Python files and `runner.mjs` (src/backtest/figures.py:307-343): Go code would never mark a run stale.

## 5. Concurrency

- Stream callbacks touch memory only (CF/recorder.py:148-166; PR/recorder.py:103-120). The Saxo client awaits its callback inside the receive loop, deep-copying every row of the subscription at each delta (src/saxo_streaming/client.py:587-630).
- Safe only on one thread:
  - stamp and bucket update in one step, which the 0.01 s margin relies on (CF/client.py:542-561; CF/recorder.py:38-41);
  - `ensure_session`: `login` does not look again under its lock, so two callers log in twice (CF/client.py:221-267);
  - the `_pending` swap against `take` (CF/quote_files.py:259-269,420);
  - `_asking`, the rule whose series is asked for (TA/engine.py:675-685,1066-1100);
  - `_ids`, `_set`, `_builder` of the price recorder, shared by its tasks.
- Timers: rows 0.01 s (feed) or 0.05 s (recorder) after the boundary; markets and minutes 60 s; recorder refresh 300 s; upkeep 1 h.

## 6. TA engine tick

1. Wait for the coverage row: from 0.03 s after the boundary, every 0.02 s until 0.25 s, then every 0.1 s, 1.5 s at most (TA/engine.py:291-321).
2. Apply `rules.json` if its size, mtime or inode changed; read coverage; at the daily restart, stop both runners and remake every rule; start runners (5, 15, 60, 300 s after failures); read rows (TA/engine.py:340-371,483-536).
3. Run live rules, then shadow rules, none started past 5 s; then one check, the sender token, the rehearsal, the states (TA/engine.py:372-396).

- **Loads never signal**: bars closed before a start, restart, lost runner or failed script are history (TA/engine.py:689-713).
- **A continued run turns whole** in three cases (TA/engine.py:538-545,641-643,769-840):
  - Node drops it for its heap (until the next load);
  - a check differs or fails (`_whole`, until the process ends);
  - its runner ended holding runs (`whole_until`, the next restart).
- **Checks**: first new bar, then every 600 s, one a tick, live first (TA/engine.py:746-767).
- **Signals** are journaled first and sent only if the insert returned an id. If it raises, the tick ends and the signals of those bars are lost (TA/engine.py:635,895-927).
- **Key**: `<rule_id>:<ta_signal id>`. The web server keeps 256 in memory and answers a repeat with the first uuid (src/web_server/signal_store.py:26-64). Retries come after 0.25, 0.75, 1.5 and 2.5 s, only when no answer came; a timeout is final; a 401 rereads the token once (TA/sender.py:41-44,143-160).
- **Lost at a restart**: held runs, `_whole`, `whole_until`, last alert times, message pacing.

## 7. Side by side

- **Saxo**: context ids are random per process (src/saxo_streaming/client.py:286-289,888-890), so a second stream does not collide. It shares the login and 120 requests a minute per session and service group (src/saxo_openapi/async_client.py:21-25). WATA puts 100 instruments in a subscription; the real limit is unknown (PR/instruments.py:25-27).
- **Capital.com**: 40 instruments a subscription (CF/settings.py:31-32), one new session a second per key (CF/client.py:46-47). CF/probe.py:215-243 already opens a second session with the same login.
- **Tables**: names are unqualified, so another `search_path` isolates a writer (tests/test_infrastructure_live.py:93-102). In one schema, two writers mix bars and overwrite the same state rows (PG:1694-1707,1934-1968).
- **Files**: the quote lock shuts a second feed out; day files have no lock and share one `.part` name.
- **Publishing** has no switch (CF/\_\_init\_\_.py:119-146): on the same RabbitMQ, charts and the position monitor get each quote twice.
- **A second TA engine** reads the feed tables harmlessly, but its own journal gives other keys, so the web server would store both signals. The service always builds a sender (TA/\_\_init\_\_.py:122); the `Engine` class accepts none, then refuses to send (TA/engine.py:867-868).
- **Memory**: container limits already total 14,208M, `trader1` having none, on a server AGENTS.md gives 8 GB (deploy/docker-compose.yml).

## 8. Tools, dead code, tests

- Tools: PR/tradable_probe.py 848 lines, TA/bench.py 364, CF/probe.py 250, PR/probe.py 188, PR/export.py 105.
- Used by tests only: `BarBuilder.skipped_buckets`, `CapitalRest.ping`, `read_quotes`.
- Tests: 493 functions in 26 files (engine and runner 132, recorder and history 139, feed 101, SQL 30, admin TA 91). All import Python classes, so none can drive a Go binary.
- Closest to the wire: the real Node runner (test_ta_engine, test_ta_bench), a local WebSocket server (test_capital_client, test_tradable_probe, test_saxo_streaming_client), real PostgreSQL and RabbitMQ (test_infrastructure_live). The 30 SQL tests only record text.

## Not verified

- Read, never seen happening: the mapping gap, the double login, the lost signals, the CRLF mismatch.
- From memory: standard Go formats and deflate differ from Python `repr` and zlib.
- Not in the code: the brokers' limits on concurrent sessions and subscriptions.
- Tests were sorted by grep, not read whole.
