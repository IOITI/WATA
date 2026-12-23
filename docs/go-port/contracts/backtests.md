# Backtests, studies and the turbo model

What the Python does that the Go must do too, read in the code of 0.114.2 (6260c32) on 2026-12-23, before the port began.
It is a reading, not a proof: the reference answers and the outside-behaviour tests decide (`../README.md`). Line numbers
are that version's.

Paths are relative to the repository; `bt/` is `src/backtest/`.

## 1. Where the time goes (a reading, not a profile; 1 and 2 may swap)

1. **Random entries**: one full `Simulator` per repetition per day. Whole records are kept, though only `day_percent` and a trade count are read (`bt/baseline.py:76-104`).
   - Per held 10 s bar (`bt/simulator.py:642-724`): a list and `min` over positions, then 4 looks. Each look runs `performance`, `exit_decision`, `day_percent()` (recompounds the day, 245) and `_flat_window` (rebuilds `NewsRule`, 783).
   - `index_between_quotes` adds 1-4 estimates (740-781), each a `median` of up to 20 moves (`src/trade/index_estimate.py:127`).
   - Per entry: a dict per live turbo of the direction, a sort, 20 described dicts (`bt/selection.py:104-114`), pytz checks (`bt/rules.py:114-233`).
2. **Rows**: N+1 queries, one `pool.fetch` per turbo, no cursor (`bt/data.py:469-504`, `src/database/postgres.py:148`). Records go through `float()` into 8 `array` columns (78-86), coverage into a `set` (513). About 100 turbos and 185k bars a trading day (from comments and AGENTS.md).
3. **Pine, even cached**: each engine day re-reads `history_days`+1 days as tuples (`src/ta_engine/source.py:30-42`), rebuilds its bars, runs `json.dumps` and sha256, and parses the answer (`src/ta_engine/replay.py:437-465, 488-497`). Node starts anyway (`bt/signals.py:77`).
4. Small: index rows read twice when the chart is the index (`bt/run.py:409-411`), redraws, PBO.

Quadratic or repeated:
- `_index_bid` relearns up to 3,000 bars per frozen order (`bt/simulator.py:969`).
- `_after_last_bar` rescans coverage and `crossing` at every event once a turbo stops quoting (799-829).
- Without coverage rows, `is_covered` bisects every turbo (`bt/data.py:308`).
- `FileData.day` (csv.gz, tests and dev) runs `strptime` on every row for each day (349, 398).
- Sweeps repeat whole simulations, 64 at most.

## 2. Numeric semantics

- **round**: 93 calls in `bt/` (figures 22, turbo_model 21, simulator 19): 44 at 2 digits, 10 at 3, 8 at 6, 7 at 1, 5 at 4, the rest variable or to int (half-even). 66 more go through `_rounded`.
  - Those that decide trades: `performance`, `potential`, `compounded` (`bt/rules.py:282, 324, 73`), `ceil10` (`bt/clock.py:21`), ticks (`bt/data.py:199, 204`), fills (`bt/simulator.py:1034, 1067`), index bids (772, 979), range bars (`src/ta_engine/bars.py:127`).
  - `-0.0` can come out, in JSON and in `f"{perf}%"`.
- **sum() of floats**: `bt/figures.py:127-132, 177-180`; `bt/robustness.py:263-264`; `bt/regimes.py:134`; `bt/reconciliation.py:114-117`; `bt/turbo_model.py:91-99, 120-121, 212-214, 384-387, 394, 402-403`; `src/admin/analysis.py:66`. An empty sum is int `0` before rounding (`bt/figures.py:180`).
- **statistics**: `fmean` (fsum/n), `stdev` and `pstdev` (exact fractions, correctly rounded root), `median`, `mean` (`src/admin/analysis.py:54`), `NormalDist` `inv_cdf` (`log`, `sqrt`) and `cdf` (`erf`) (`bt/robustness.py:191-207`). No direct `fsum`, `exp`, `erf` or `pow`.
- **libm**: `log` at `bt/regimes.py:126` and `bt/robustness.py:270` (sign only). `log10` is for charts only (`src/admin/prices.py:423`, `src/research/chart_picture.py:60, 311`).
- **Float `**`**: `bt/robustness.py:62, 63, 83, 86` (fractional power), `203, 224`; `bt/reconciliation.py:114-115`; `bt/turbo_model.py:92, 98-99, 121, 213-214, 386-387`. `10 ** -n` at `bt/simulator.py:937`, `bt/turbo_model.py:301`.
- **Text**: configuration numbers keep int or float (`-15`, `-15.0`, `bt/rules.py:285`); results as repr (307, 311, 329); `:g` (`bt/simulator.py:820, 947, 1003, 1027, 1148-1158`); `.0f` to `.2f` (`bt/rules.py:212, 230, 320`).
- **NaN** is a missing ask (`bt/data.py:84`). `_rounded` drops non-finite values except in `bt/figures.py:45`; the JSON writer allows NaN.
- **Ties**: stable sorts, `reverse=` included (`bt/data.py:341`, `src/trade/async_services.py:238`); `min` on (time, trade id) (`bt/simulator.py:653`); `max` on (score, -index) (`bt/robustness.py:265`); `most_common` keeps first seen (`bt/figures.py:152, 190-195`); input sets sorted by Python `repr` (`bt/run.py:316`). I saw no set order reach an output.
- **Negatives**: ceiling by `-(-x // 10)` (`src/ta_engine/bars.py:47`), `math.floor` (`bt/regimes.py:164`), `int()` truncation (`bt/rules.py:88`). No modulo of a negative seen.

## 3. Seeded draws (`random.Random`, only in `bt/`)

| Seed | Calls, in order | Where |
|---|---|---|
| `"{seed}:{repetition}:{day}"` | `sample(moments, min(count, n))`, sorted, then one `choice(("long", "short"))` each | `baseline.py:57-60` |
| `"{seed}:run:{day}"` (every sweep cell too), `"{seed}:random:{repetition}:{day}"` | measured fills: `choice` for each order time and each slippage | `execution.py:151-172`, `run.py:359, 369` |
| `"{fill_noise_seed}:"` + the seed above | `uniform(-s, s)` per fill, none at 0 % | `execution.py:81-99` |
| int 20261012 | 2,000 × `choices(k=days)` | `figures.py:91-98` |
| int 20261020 | 1,000 × `choices(k=days)` | `robustness.py:294` |
| `"20261020:{day}:{event id}"` | 20 × `random()` | `edge.py:148-150` |

- A string seed is its UTF-8 bytes followed by their sha512, as one big-endian integer.
- `choice` and `sample` reject over `getrandbits(bit_length)`. `sample` uses a pool when n ≤ 21 (+ 4^ceil(log4(3k)) for k > 5), else a set. `choices` is `floor(random()*n)`.
- A close signal draws its order time before knowing whether anything is held (`bt/simulator.py:621`). The other draws are at 452, 486, 567, 590, 608, 703, 720, 777, 1034, 1066.

## 4. Files

- **In**, written by the admin with `indent=2`, `request.json` last (`src/admin/backtests.py:1034-1086`): request, settings, `sources/*.pine`, journal, positions, ta_signals, execution, turbo_model, recorded_trades; day_kinds at the start (1017). Also the file of `WATA_CONFIG_PATH` and two calendars.
- **Out** (`bt/run.py:516-595`): signals, trades, days, edge, reconciliation, model_check, baseline, or sweep and days; `summary.json` last; `progress.json` about once a second (109-129).
- **Format** (102-106): separators `,` and `:`, insertion order, `ensure_ascii`, float repr, `default=str`, no final newline, `.part` then rename.
- `made_with.engine.milliseconds` is the runner's clock: equal between runs only when read from the cache (`src/ta_engine/replay.py:552`).
- **Pine cache**: the key hashes Python's exact `json.dumps` text of the request and bars, plus the runner's command line and file (`src/ta_engine/replay.py:371-380, 442-448`). Any other text misses every kept answer.
- **Readers** parse values; I found none that hashes an output or needs key order:
  - headline (`src/admin/backtests.py:1657-1701`) and decomposition (1256);
  - breakdowns: strict `%Y-%m-%dT%H:%M:%SZ`, exit group from the reason text (2622-2630);
  - `src/admin/run_research.py:136`, `src/admin/edge_watch.py:118`, `src/admin/backtest_indicator.py:227`.
- `configuration_id` hashes inputs alone (`src/admin/backtest_configurations.py:75`).

## 5. Code digest

It is the first 16 hex of a sha256 over the relative path and bytes of every `.py` under `src/backtest`, 24 named files and the built `runner.mjs` (`bt/figures.py:307-343`). Unreadable files are skipped silently.

The admin computes it once at its start (`src/admin/backtests.py:485`) and compares `summary.made_with.code` (1798, 2441). A stale run is offered for a remake (1987), and its verdict's code check opens (`src/admin/run_verdict.py:207`). Stale paper days are made again automatically (2446, `src/admin/paper.py:362`).

Existing runs stay fresh while those files keep their bytes and no `.py` is added there. A Go run must write the same 16 hex, and the digest will not see a change of Go code. Feeding a run but not hashed: `src/admin/data.py`, `src/database/postgres.py`, `src/price_history/process.py`.

## 6. Seams

- **Launcher**: injected (`src/admin/processes.py:43`, `src/admin/backtests.py:446`, `src/admin/studies.py:37`). `launch` always runs `sys.executable -u -m <module>`, stdin null, stdout and stderr appended to one log, cwd the app root, the admin's whole environment (46-56). No memory limit but the container's 3072M, with one CPU (`deploy/docker-compose.yml:494-496`).
- **Run**: arguments at `src/admin/backtests.py:1407-1420`.
  - Done means exit 0 and `summary.json`. Otherwise the error is the log's last 5 lines, or for a signal a sentence built from `progress.json` (262-297, 1453-1469).
  - SIGKILL after 3 h; cancel is SIGTERM, which nothing handles.
  - Exit 1 is failed, 2 not a run (`bt/run.py:611-623`).
  - The child sets its own nice 19 and `oom_score_adj` 1000 (`src/price_history/process.py:15-30`).
- **Deploy guard**: runs are counted by the texts `-m src.backtest.run`, `-m src.backtest.turbo_model` and `-m src.research.study` in `docker top admin1` (`src/release/host.py:52-53, 702-703`). Another command line goes unseen, and a deploy could recreate the admin during a run.
- **Packaging**: a non-Python file under `src/` must be declared (`src/release/manifest.py:85-91`, `tests/test_release_manifest.py:191`).
- **Turbo model**: `calibrate ... --out` (`src/admin/backtests.py:605-625`); 30 min, exit 2 with a message, nice only (`bt/turbo_model.py:431-469`).
- **Study** (`src/admin/studies.py:99-150`): one at a time, `--request F --out F --memory-mb --timeout`. SIGKILL at timeout + 20 s or on cancel. The answer is the `--out` file whatever the exit code. It needs `runner.mjs` and `check.mjs`.
- **Node child**: JSON lines, empty environment, exits when stdin closes (`admin_ui/src/features/ta/engine/runner.ts:132`).
- **Pillow 13.0.0**, only for a view's picture: `load_default` font at 12, 13 and 15 (`src/research/chart_picture.py:51, 97`), 1280×720 RGB, line, rectangle, polygon, ellipse, text, textbbox, textlength, 64-colour median cut (317). Tests check format, size, one colour and line points, never whole pictures (`tests/test_research_chart_picture.py:40-87`).

## 7. One implementation for both sides

- In `src/trade/`: `async_services.py:236-329` (selection and its filters), `close_intents`, `fresh_quote`, `funds_retry`, `index_estimate`, `refused_entry`, `macro_calendar`, `market_calendar`, `account_guard`, `day_breakers`.
- Elsewhere: `exit_group` (`src/admin/analysis.py`), `src/ta_engine/{bars,signals}.py`, `src/price_recorder/range_bars.py`, `timeframe_seconds` (`src/admin/ta_rules.py`).
- Written twice today: `bt/rules.py` (refusals, scale, units, exits) beside the live rules, and `stored` (`bt/simulator.py:1118`) beside the web server's store.
- `bt/selection.py:18` imports all of `async_services` (Saxo client, login, database) in every child.

## 8. Tests

- `tests/test_backtest_*.py`: 14 files, 180 functions (simulator 45, gaps 33, run 20, parity 18). Shared helpers 84, research 48, `test_ta_replay.py` 12, `test_admin_backtests.py` 42.
- **Golden values**: no reference run folder exists. Usable literals: deflated Sharpe 0.9004 (`tests/test_backtest_robustness.py:83`), PBO (112), fates and times (`tests/test_backtest_run.py:129-130`). Draws are compared only with themselves (`tests/test_backtest_baseline.py:42`).
- `tests/test_backtest_run.py` runs `main` end to end on csv.gz days it builds, with a stand-in runner.
- **Parity**: `tests/test_backtest_parity.py` runs the live trader, orchestrator and monitor beside the mirror. Its cases are Python parametrisations; nothing is exported.

## Not verified

- `random`, `statistics` and `json` were read in Python 3.12.10; the reference answers are made by 3.14.
- Not read in detail: `src/price_history/dukascopy.py`, `src/research/{experiments,requests,rule_check}.py`, the admin's own draws on finished runs, how the pages show `-0.0`.
- AGENTS.md says configuration ids are pinned in a test; it only compares them (`tests/test_admin_backtest_configurations.py:90-98`).
- Decided since: kept Pine answers are still found, and files match byte for byte.
