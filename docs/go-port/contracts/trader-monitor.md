# Trader and position monitor

What the Python does that the Go must do too, read in the code of 0.114.2 (6260c32) on 2026-12-23, before the port began.
It is a reading, not a proof: the reference answers and the outside-behaviour tests decide (`../README.md`). Line numbers
are that version's.

Shortened, relative to the repository:

AS: `src/trade/async_services.py`; TR: `src/trader/__init__.py`; PM: `src/position_monitor/__init__.py`; SC: `src/saxo_streaming/client.py`; API: `src/saxo_openapi/async_client.py`; PG: `src/database/postgres.py`; CI: `src/trade/close_intents.py`; OT: `src/trade/order_tracker.py`; MH: `src/message_helper/__init__.py`. Other bare names are in `src/trade/`.

## 1. Concurrency

**Trader loops**
- Signals, sequential: TR:775-834; SIGTERM cancels only the poll (TR:757-772).
- Keep-warm, 30 s, beside a signal in hand: balance, `FlatBalance`, rehearsal, account guard, login (TR:914-968). Heartbeat 15 s TR:1106.

**Monitor loops**
- Stream: receive SC:461, snapshot delivery SC:567, re-authorisation every 900 s SC:774.
- `keep_flat` 1 s PM:328; silent-stream check 5 s PM:344; live values 5 s PM:492; heartbeat 15 s PM:814; outside ping 60 s PM:424.
- Reconciliation every 30 s PM:318, and 3 s after a position leaves PM:230-241.
- Consumers: `trading-ops` PM:774, index quotes PM:465. Stop watcher PM:449.

Unawaited tasks: closure bookkeeping AS:1991 and order rows OT:367,396 (both services), signal_journal.py:71 (trader).

**Locks and events**
- `_ready_lock` AS:464,483: held while SaxoAuth runs in a thread, so a lapsed login blocks every REST call, sales included.
- `OrderPacer` API:84-96 (orders 1.05 s apart) and `AsyncRateLimiter` API:143-155 (every request) are held while sleeping.
- `Semaphore(3)` is per call (AS:2298,2593). Info-price lock SC:161: unused here.
- Events: `_positions_changed` SC:155, `stopping` TR:1175, PM:829.
- Between services: flock on `.token_refresh.lock` (`src/saxo_authen/__init__.py:86,213-225`).

**What only asyncio's single thread guarantees**
1. **Sell-once claim.** `_closing_position_ids` is checked, then added to, unlocked: AS:2316-2323 (monitor), AS:2610-2621 (trader, with shared counters AS:2588-2636). The monitor arrives from stream delivery and the REST fallback (AS:2094), `keep_flat` (AS:2261) and a requested close, whose intent, due check and claim are one step (AS:2281-2285).
2. **After Saxo accepts.** Tracking (AS:2680), `accepted` (AS:2340) and the bookkeeping spawn (AS:2343) are one step, `accepted` before the task that frees the claim. `_track_close_order` must never raise (AS:2703-2739): an error reads as a failed sale, frees the claim (AS:2335,2631) and leads to another attempt.
3. **Claim release.** On failure, on a sale already working (AS:2328), or after bookkeeping even if no closure was found (AS:2786-2788, 7.5 s of waits). Then only `next_at` protects, 20 s from the cycle's start, not Saxo's answer (CI:116-121, AS:2009,2236).
4. **Intents are shared objects.** `quoted`, `failed`, `accepted`, `gone` change them (CI:97-152) while an attempt holds one across awaits. `_close_failed` looks up by id, possibly a newer intent, but reads the held one's `attempts` (AS:2360-2372). The due list is computed once (AS:2292): after the semaphore, only the claim is rechecked.
5. **Deciding an exit.** From AS:2064 to 2092 the intent check, `record_loss` and `want` are one step; split, losses and messages double. Same at AS:2249-2256. `judge_between_quotes` (AS:2154-2193) never awaits.
6. **Stream cache.** Merged in place (SC:525-561); `clear()` then copy loses no update (SC:577-579). Also changed by reconciliation (SC:231-243) and by resubscription (SC:346-351), which the receive loop awaits (SC:685-703).
7. **Delivered snapshot.** Shared read-only by delivery and `keep_flat`; fields set before any await (PM:204-209); `_forget_sold` rebuilds from the current one after its await (PM:316).
8. **Reconciliation wake-up.** Flag set, then "is the task done?" (PM:230-241): a gap loses it.
9. **Best/worst results.** Compared, then deleted, after the write (AS:1963,1981).
10. **Balance.** `FlatBalance` compares a move counter (flat_balance.py:45-56). `gather` does not cancel: with no turbo found, the balance read still fills the cache (AS:1506,1436).
11. **`SignalInHand`** (TR:837-851) is read only between rehearsal steps (rehearsal.py:102).
12. **Order tracker.** Row copied before its task starts (OT:365,394); first outcome wins (OT:88,104); two writes land in either order and SQL settles it (PG:1105-1113). The journal checks, then sets (signal_journal.py:48-50).
13. **Others.** Index price and time are a pair (index_feed.py:57-63); guard check-then-pause (rules.py:324-329).
14. **Order of sales.** `gather`, semaphore and pacer are first-in first-out: oldest intent first (CI:111-114); the trader follows a query without ORDER BY (PG:528-538).

**Holes that exist today**
- Both services can sell one position: claims and pacers are per process, and neither the trader nor an urgent first attempt looks for working orders (AS:2325). Only Saxo's refusal stops it. Coordination is by timing: 3 s settle (PM:85), adoption at 60 s (AS:116), past the trader's 10.8 s lookup (AS:1197).
- A balance read before a sale can be stored after the invalidation (AS:1433-1441).
- An attempt suspended in `_working_sales` at SIGTERM is not counted and can still sell (PM:137-147, AS:2326).
- Intents live in memory: a restart forgets a requested close still being retried, its message already acknowledged (PM:618). PM:121-123 says otherwise.

## 2. External contracts

**Saxo REST** (`https://gateway.saxobank.com/`, HTTP/2, 30 s; `sim/` prefix in simulation, API:98-120)
- GET `openapi/port/v1/`: `accounts/me` TR:983, `balances` AS:1228, `positions/me` AS:1139 (no paging), `orders/me/` AS:1155, `closedpositions/me` AS:1162. GET `openapi/ref/v1/instruments/` AS:728, `…/details/{Uic}/{AssetType}` AS:603, `openapi/trade/v1/infoprices/list` AS:615. GET, PATCH `openapi/root/v1/sessions/capabilities/` trader_watch.py:178,204.
- POST `openapi/trade/v2/orders` AS:1005: `Uic, AssetType, Amount, BuySell, ManualOrder:false, OrderType:Market, AmountType:Quantity, OrderDuration:{DurationType:DayOrder}, AccountKey`. Protective stop AS:1036-1084: `PositionId` plus `Orders[]`, GoodTillCancel. DELETE `…/orders/{comma-joined ids}?AccountKey` AS:1095. Each has a fresh `x-request-id`, reused on the 429 retry (AS:969-982).
- Subscriptions: POST SC:325-343, DELETE SC:450,694, PUT `…/ws/authorize` SC:792.
- **One accepted status per endpoint**, 200 unless declared (`src/saxo_openapi/endpoints/apirequest.py:38-42`, API:274). An order accepted with another 2xx raises: a sale is attempted again, a buy gets no row and is never adopted (PG:1166-1179).

**WebSocket.** URL SC:808-831. Frame (`src/saxo_openapi/contrib/ws/stream.py:23-48`), repeated: uint64 LE id, 2 reserved bytes, uint8 reference length, reference, uint8 format, int32 LE size, payload. Kinds: positions, `_heartbeat`, `_resetsubscriptions`, `_disconnect` (process ends, Docker restarts it, SC:646). Null deletes a key, lists replace (SC:61-78), `__meta_deleted` removes (SC:531). One bad message drops the rest of its frame (SC:475-496).

**RabbitMQ.** `trading-ops`: durable, prefetch 1, never requeued (PM:618,771); message `action, position_id, requested_at, reason` (ops_queue.py:27-35), no `reason` from the admin, refused after 60 s (PM:90). `telegram_channel`: non-durable (`src/mq_telegram/async_tools.py:44`). `wata.prices`: non-durable topic; exclusive auto-delete queue of 50, drop-head, no ack (PM:471-482). No TTL.

**WATA HTTP.** `/latest-signals?after&wait_ms`, Bearer (signal_polling_client.py:48-94); `/watchlist/best`, 1 s (watchlist_client.py:44-64).

**Tables** (PG lines): `turbo_data_order` 446, `turbo_data_position` 486, `position_worst` 579, `trade_risk_state` 893, `service_heartbeat` 994, `position_live_value` 1015, `signal_journal` 1049, `signal_alert_time` 1074, `order_execution` 1093, `order_request` 1136, `account_balance_history` 1188. The admin reads all; Telegram's commands, backtest calibration and watadeploy read some. `trade_performance` 800: no reader. Heartbeat keys: `src/admin/health.py:498-566`, `src/release/host.py:651-662`.

**Files.** `execution_timing_*.jsonl` AS:1721, read by `src/admin/timing.py`; `performance_*.jsonl` AS:2911, a blocking write per position per check, no reader found.

## 3. Python semantics

- `round(x, 2)` rounds the exact binary value, ties to even: AS:2041,2123,2180,2446,2841, PG:766. The trailing drawdown is an unrounded difference (AS:2118).
- Sizing: `floor(available/ask - margin)`, 0 when `available < required` (AS:1338-1348); retry `min(sized, previous-1)` (funds_retry.py:54-61).
- `sum()` decides only the lookup budget (AS:1198); otherwise the daily report (MH:591-606,693,876).
- Stable sorts with ties: AS:238 (`reverse=True` keeps input order), AS:329, CI:111. Duplicate identifiers: last wins (AS:228-233).
- `None` differs from empty or 0: `_latest_positions` (PM:194,257,337), `open_position_ids` (AS:2408), `max_perf`, `today_pct` (AS:2114,2121), confidence (TR:329). A price of 0 counts as missing (AS:2035).
- "Today" is `date.today()` against `::date` in the session's zone (PG:484,545-572). Containers set no TZ: UTC, not the trading timezone.
- `strptime(…%SZ)` refuses fractional seconds (rules.py:95,131), as an error, not a refusal.
- Reasons print Python numbers: `-7` and `-7.0` in config.json differ (AS:2111-2125).
- Close reasons are matched in `src/admin/` (analysis.py:12-19, live_breakdowns.py:63, execution_ledger.py:84, a regex), `src/backtest/execution_calibration.py:49` and `admin_ui/src/features/` (positions/positionMarks.ts:19-23, regexes, positions/orderLife.ts:523, live/follow.ts:110).
- Refusals: `src/mq_telegram/commands.py:60` strips `Breaking trading rule: `, yet five texts say `rule :` (rules.py:124,141,157,228,235). `src/backtest/rules.py:152-230` repeats both.

## 4. Errors and stop

- AS:504-576: 400 `InsufficientFunds`, 401, other Saxo refusals (`SaxoApiError`); all else (network, unreadable body, unexpected status) is `ApiRequestException`, a failure even if Saxo took the order.
- Retries: 429 once (API:248-256); funds, twice by default, on that code only (AS:1529-1545); info prices three times (AS:625-632); sales through intents. The trader tries once, then hands over.
- Position not found: the order is cancelled (AS:1213-1225).
- "Critical" and "fatal" re-raises (TR:682,687) do not restart the trader: TR:829 catches them.
- Managed state: 1 s, then last known values for 5 s (AS:1886-1923). SQL and Saxo: 30 s. No `shield`.
- SIGTERM is handled only once startup ends (TR:1176, PM:830). Trader: signal finished, then 10+5+5 s. Monitor: no new sale, 15 s, unsubscribe, 10+5 s, after a reconnection's sleep of up to 30 s (SC:200).

## 5. Dead code (about 260 lines)

AS:544-552 (9, unreachable: endpoints have no `path`), 1172-1181 (10), 2212-2217 (6), parameter `only_position_id`; rules.py:241-252 (12); MH:397-403,624-634,1257-1340 (94), branches 291-294,348-356,379-383 (18); PG:602-630 (28), 834-868 (35), 1314-1316 (3); exceptions.py:161-183,219-230 (34, never raised); CI:154 (2); SC:147,211-212,226-229 (7); `src/schema/__init__.py:75-77` (3); TR:600. Nothing publishes `check_positions_on_saxo_api` (TR:669, PM:637, rules.py:104).

## 6. Tests

- **HTTP or socket, reusable:** saxo_async_client 8, signal_polling_client 6, watchlist_client 4; saxo_streaming_client 35, 12 on a local WebSocket server, the others mostly through private methods.
- **Real PostgreSQL and RabbitMQ:** infrastructure_live 22, skipped by default.
- **Values in, values out:** backtest_parity 18, close_intents 10, index_estimate 13, fresh_quote 12, funds_retry 6, flat_balance 7, day_risk 6, account_guard 13, macro_calendar 18, market_calendar 6.
- **Mocks of WATA's own Python classes:** async_services 100, trader_signal_loop 50, position_monitor 42, order_tracker 38, signal_journal 17, index_between_quotes 15, keeping_flat 14, trader_watch 14. Selling once is pinned at `tests/test_async_services.py:918,1265,1977`. SQL text: postgres_admin_tables 22.
- **Gap:** db_position_manager (16) tests the unused DuckDB class. No test runs PostgreSQL's trade count, day result or closed results (PG:540-577), which drive the day's limits and breakers.

**Not verified:** nothing was run; Saxo's real behaviour, aio_pika and asyncpg defaults, SaxoAuth beyond its flock, configuration validation.
