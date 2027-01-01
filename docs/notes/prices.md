---
paths:
  - "cmd/wata-price-recorder/**"
  - "cmd/wata-capital-feed/**"
  - "cmd/wata-dukascopy/**"
  - "internal/recorder/**"
  - "internal/feed/**"
  - "internal/capital/**"
  - "internal/history/**"
  - "internal/bars/**"
  - "internal/admin/providers/**"
  - "internal/admin/datapages/**"
  - "internal/admin/downloads/**"
  - "internal/admin/liveprices/**"
  - "internal/admin/prices/**"
  - "internal/admin/export/**"
  - "internal/admin/data.go"
  - "internal/admin/research.go"
  - "internal/postgres/prices.go"
  - "internal/postgres/capital.go"
  - "internal/postgres/recorders.go"
  - "internal/postgres/schema/prices.sql"
  - "internal/postgres/schema/capital.sql"
  - "lab/**"
  - "conformance/services/test_price_recorder.py"
  - "conformance/services/test_prices_by_hand.py"
  - "conformance/services/test_capital_feed.py"
  - "conformance/admin/test_data.py"
  - "admin_ui/src/features/data/**"
  - "admin_ui/src/features/prices/**"
---

# Recorded prices: Saxo, Capital.com, Dukascopy, the Data section

What WATA records of the turbos and the index, outside the trading path, and what the Data section shows of it. Lost bars cannot be fetched again from
Saxo.

## The price recorder (Saxo)

- **Price recorder is opt-in** (compose profile `recorder` + `trade.config.price_recorder.enabled`) and outside the trading path: it reuses `Finder.Candidates` and the stream client of `internal/saxo/stream` unchanged, validates its own config section (`internal/history`, deliberately not in the check of `internal/config`: a mistake there must not stop the trader), and creates its own tables (`db.CreatePriceTables`, not part of `db.CreateTables`). `bars.Builder` is pure and time-driven; the stream callback must stay memory-only. Lost bars cannot be re-fetched from Saxo, so a change that can drop them needs a test. Untested against Saxo.
- **The recorded bars are keyed by instrument and time, in monthly partitions written in time order** (`price_bar_10s`, 162 bytes a bar with its key on the server, about 185k bars a trading day in October 2026). A read of one instrument goes through the key; a read of a period across instruments (the research export's day, Availability, `wataprices export`, the lab's reload of a day) goes through the BRIN index on `ts` (`idx_price_bar_10s_ts`, 32 kB a month), which the recorder builds at its start: 0.5 s for a month of 4.8 million bars, under the pool's 30 s `commandTimeout` (a start that fails exits, and its bars are lost). A turbo's day is spread over every page of that day, so it reads as many pages as all the turbos' day: rewriting a closed month in key order (`CLUSTER`, 15 s of exclusive lock for a month on a Mac) cuts that about 30 times, but leaves the BRIN index nothing to skip in that month. Measured on pgserver over a month made up in the server's shape, and on the server before the index (2026-10-25, read-only): a day across instruments read all 25,598 pages of October (177 ms), one turbo's day 2,966.
- **Saxo's volume is kept beside the bars, never in them** (`internal/recorder`, table `price_volume`, off unless `trade.config.price_recorder.record_volume`): `internal/bars` is part of every backtest's fingerprint, and a column there would mark every run stale. The recorder notes the day's total in memory in the stream callback, writes the changes after the bars in a step guarded on its own (tested: a volume that cannot be written costs no bar), and counts the subscriptions Saxo took against those asked while it asks for the volume: short for two minutes, it asks for the quotes alone again (`recorder.watchVolume`). `wataprices probe` says whether Saxo has a volume for an instrument; untested against Saxo. The admin reads the table through `postgres.IfMade`: no table reads as "not recorded".
- **What Saxo answers of the turbos, asked without trading** (`internal/recorder/prices`, `wataprices tradable`, in a container of the recorder's on the newest image; since v0.91.0): the session's level, the gateway's round trip and HTTP version, each turbo's details (the order types and durations Saxo takes on it: `ImmediateOrCancel`, `FillOrKill`, `Switch`...), and for `--minutes` its InfoPrice (asked as the watchlist manager asks it) beside its tradable price (`/trade/v1/prices`, which WATA reads nowhere else), streamed on a WebSocket and context of its own: changes and the seconds between them, how far apart the two asks stand, and the shift that brings them closest (`lead`). By default the two turbos of each direction the trader would buy first. Every request goes through Saxo access given `allowed`: outside it (never `/trade/v2/orders` nor a change of the session) it is refused before it leaves (`internal/recorder/prices/guard_test.go`). Its subscriptions are removed one by one at the end, a run cut short included. It decides whether WATA could size and judge on the tradable price, and send orders that never wait at Saxo: the measures of 2026-11-18 (`data_execution`) found Saxo answering an order in 0.26 s and filling it within 0.05 s of that, two market sales kept working 31 and 58 s, and entries paid 0.59 % (median) above the InfoPrice ask they were sized on. Untested against Saxo.

## The Capital.com feed

- **The Capital.com feed is opt-in** (compose profile `capital` + `trade.config.capital_feed.enabled`) and outside the trading path, as the price recorder is: its own settings (`internal/capital`, validated by the config editor beside the recorder's), its own tables (`internal/postgres/schema/capital.sql`: `capital_instrument`, `capital_bar_10s` in the columns of `price_bar_10s`, `capital_coverage`, `capital_minute`, `capital_feed_state`), and the recorder's `bars.Builder` unchanged, fed by time of receipt. Its login is `CAPITAL_API_KEY`, `CAPITAL_IDENTIFIER`, `CAPITAL_PASSWORD` in `.env`, handed to its container alone: Capital.com has no read-only key, and the admin (web-reachable, writes `config.json`) must never hold it. `internal/capital` refuses any request outside `allowed` (session, ping, markets, prices) before sending it: that the feed never trades is tested; never widen it to an order or account address. Secrets never reach a log, an error, the state row or Telegram (`Login.Scrub`, `Login.String`, tested). Untested against Capital.com: `wata-capital-feed probe` is what checks it with a key.
- **The live path of a chart** (Capital.com): `recorder.take`, which takes the feed's quotes, stays memory-only (bars, `forming`, a quote put in `publisher`'s bounded queue: nothing awaited); `publisher` sends to RabbitMQ without confirms and drops what waited more than 3 s; the admin's `Prices` (`internal/admin/liveprices`) consumes through an exclusive queue only while a chart listens, and `/api/data/assets/capital/{epic}/live` streams it as SSE (built as `/api/events`: the request's context done, keep-alive). In the browser, `liveTail.ts` folds quotes and closed bars into the bar shown by the server's aggregation rule, never counting what the bars read hold (`through` of the `/bars` answer), and the chart follows it (`useLiveTail`'s channel, the `live` of ioiti-ui's `CandlestickChart`: one made with each read of the bars, from those of the asset followed alone, so that a chart never draws the ten seconds of another length or asset) with the library's `update()`, the page never rendered for a quote. `forming` (`internal/feed/live.go`) repeats `bars.Builder`'s rules for the bar still forming: a change to `internal/bars/builder.go` must be made there too, with `internal/feed/live_test.go`, which holds the two to the same bars.
- **Capital.com's days are also written as files** (`internal/feed`): the columns of `wataprices`, no time nor name in the gzip header, a day of UTC written once nothing of it waits for the database. A backtest run on files reads them (`--data files:<folder>`); on the server it reads the feed's tables.

## Every quote of Capital.com

**Every Capital.com quote is kept too** (`internal/feed`, since v0.92.0; `trade.config.capital_feed.quote_files`, on unless false, `quote_files_retention_days`, 0 keeps every day):

- **Where and what.** `capital/quotes/<label>/<YYYY-MM-DD>.csv.gz`, a sibling of `capital/bars`, so no reader of the day files sees them: the replay's list of days, `removeDays` and the Disk collector's day count are untouched, and no backtest turns stale. Lines are `rx_ms,t_ms,bid,ask`: `rx_ms` is the feed's receipt time, which the 10 s rows bucket by (`milliseconds(at)`, as the live messages carry it), and a market's close is a line without a price, which the bars' builder takes as one.
- **Writing never touches the bars.**
  - `recorder.take` hands the line over last and in memory only (`take`, 8 MB at most, the newest dropped and counted).
  - A goroutine of its own writes every minute, one file operation at a time, never timed out nor cancelled: lines put back after a write that went on would be written twice.
  - A write appends one complete gzip member to the day's `.part`; a failed one is cut back to the size the file had before it.
  - At start, every `.part` is cut after its last whole member.
  - A day over by 10 min is written again as one deterministic member: the same quotes give the same bytes, whatever the writes.
  - `capital/.quotes.lock` (flock) keeps a second feed out.
- **Measured on 4–17 Nov 2026:** about 356,000 quotes a full day of US100, 3–5 MB gzipped. The admin lists them on the feed's page, and `lab/sync.sh` pulls them. The Disk page counts their bytes inside Capital.com's kind, whose projection uses the day files' retention: right while both retentions are 0. A kind of their own needs `internal/disk`, which every container loads.
- **Why.** A range bar waits for the end of its 10 s row: about 6.5 s from the breakout to the signal. Measured on 4–17 Nov: −0.17 ± 0.27 points per entry for the shadow rule `f13986be5e9b`, about 1.7 for a pure breakout. These files tell when inside the row the price really went, and could one day let bars built from quotes be replayed.

## Dukascopy's history

- **Dukascopy's history is the Data section's** (`internal/history/fetch`; downloads by `Downloads` in `internal/admin/downloads`, their state under `<price_history_path>/dukascopy/_fetch/`). It comes from an undocumented public address that refuses many requests and stops answering for a while when asked too much (never run two downloads at once), another broker's prices than the ones traded. Hours are kept as fetched under `var/lib/price_history/` and turned into ten-second bars by the recorder's own `bars.Builder`, in the columns of `wataprices`, so recorded and fetched prices are read by the same code (`internal/history`). A day with a missing hour is never written. Tests never reach the network (the fetch is a function they replace). The downloader decodes every symbol in thousandths (`priceScale`), so only index symbols checked against a fetched day are offered (`providers.Symbols` in `internal/admin/providers`).
- **Prices kept up to date** (`Downloads.Keep`, a task of the admin application): off until the operator switches it on from Dukascopy's provider page, which is kept with the downloads' own state (`_fetch/keep.json`, `keeper.json`, copied once from where the former backtester kept them). It only starts a download while the market is closed by the live rules, asks for the newest missing days a few at a time, doubles its wait each time the server leaves hours unanswered, and settles a day the server has no more of so that it is never asked for again. It must never hurry: Dukascopy shuts an address out. Its downloads are announced with `automatic: true`, which the page does not turn into a notice. It keeps `us100` only: another Dukascopy instrument is fetched when asked (`Downloads.Start`, with its label), still one download at a time; its days are never settled (that would mark the same days of `us100` unavailable), while the wait it leaves behind applies to every download, the server's patience being per address.
- **The Dukascopy instruments that can be fetched are a file beside the prices** (`<price_history_path>/dukascopy/instruments.json`, `History` in `internal/admin/providers`): the Nasdaq history (`us100`) is built in and cannot be changed or removed, labels and symbols are unique, and nothing outside `providers.Symbols` is accepted, or a second `us100` would overwrite the days every backtest reads. Removing one stops offering its fetch; its days stay. Statistics of an asset (`prices.Daily`, `prices.BySlot`) are fed a page of ten-second rows at a time, one implementation for both providers.

## The Data section

- **The admin's Data section is its providers and their assets** (`internal/admin/providers`, `internal/admin/datapages`, pages in `admin_ui/src/features/data/`). A provider is code, not a record: `Catalog` lists those WATA has (`saxo`, the price recorder's tables; `dukascopy`, the downloaded files) and the one to come (`capital`). An asset is named `<provider>/<key>` (`saxo/<price_instrument.id>`, `dukascopy/<label>`), the key matched against its form before any query or path is built; everything on the pages that identifies an asset uses that `ref`, the recorder's integer `id` only what is the recorder's (availability, gaps). Saxo's assets are read through `queries.price*`, Dukascopy's from the files (`providers.History`, a month at most per view, parsed days kept by size and time of writing), and both answer in the same shapes: bars, range bars, context, statistics. A Dukascopy asset's days are those of its files, days of UTC (`History.Asset`): it opens on its last file's day, not on that of its last bar, which falls two hours into the next day in Paris. Bars above ten seconds are aggregated from a whitelist of intervals (`Intervals`), in SQL for the recorder and by `bars.Join` for the files, by the same rule; a request is refused beyond `MostBars`. `GET /api/data/assets/{ref}/bars` takes `after`, in seconds of the epoch: the whole bar that holds it and what follows, never the days before, so that what follows an open position reads what came since its purchase every ten seconds (`orders.md`).
- **The list of every asset probes each instrument's bars between a day before it was first seen and a day after it was last seen** (`queries.priceAssets`): one or two monthly partitions for a turbo, pruned at run time, about 45 ms for three thousand instruments on four partitions; an instrument whose months the retention dropped has no bar left and is not listed. `last_seen_at` is when the recorder last named an instrument at a refresh, not its last bar. The database down, the list still gives the files (`saxo_error`).
- **Which instruments Saxo left without a quote is worked out from their own bars** (`Quoting.Availability` in `internal/bars`, pure, behind `/api/data/providers/saxo/availability`): a hole between two bars of a day, or a turbo with no more bar while another of its indice still had some, both only in trading hours and outside the recorder's own gaps (`bars.Gaps`). A turbo whose bid had fallen under a quarter of its highest of the day is taken for knocked out and not flagged: nothing in a quote says so. It reads every bar of the period once (`queries.priceRuns`: bars ten seconds apart share their time less ten seconds per bar before them), about a second for a week of two million bars, which is why it stops at `MostAvailabilityDays` and why the Assets View only reads it again by itself for today alone. The list of assets stays apart from it. Its quote frozen is said apart (`frozen`, `frozen_stretches`): `FrozenBars` (two minutes) or more of its bars in a row without a quote received (`updates` 0, `queries.priceSilent`, the same numbering over those bars alone), in trading hours and outside the recorder's gaps, never counted as missing (a quote was there, an old one). What the pages say of an instrument is `admin_ui/src/features/prices/availability.ts`, with its tests.
- **Range bars of an asset's chart are built by the admin, not in SQL** (`bars.Ranges` in `internal/bars/charts.go`, pure): from the ten-second bars of one side, read a page at a time (`Pages.tableSeries`), counted in whole ticks so that a complete bar is exactly its range. Each bar has two kinds of time: `t`, unique, is only its place on the chart's axis (the library refuses two points at one time); `began` / `ended` are what is shown and exported. How a bar grows and ends is `RangeBuilder` (`internal/bars`), which the TA engine and the backtests use too, one ten-second bar at a time: a change there changes the asset pages and every backtest. Its rules (a bar ends when the price leaves its range, no bar made up across a pause of more than 60 s, low before high inside ten seconds that rose) are stated in its comment. On the page, both kinds of bars become one `ChartModel` (`admin_ui/src/features/prices/chartModel.ts`), a range bar's `began` and `ended` its candle's `period`, which the chart writes in place of its time; the chart, the markers and the legend only know that. The queries and controls of an asset's chart are `useAssetChart` / `AssetChart` (`admin_ui/src/features/data/`), full on the asset page and compact in an opened row of the Assets View. The route (`Pages.rangeBars`) reads the rows and builds the bars in the request's goroutine (`Pages.rangeAnswer`), the answer written by `internal/web`. `after` gives the bars from a moment on, still built from `from` (their volumes counted over all of them); `newest` builds them from the first day of the period from which they are `bars.MostBars` at most (`Pages.newestBars`, the rows read once), that day said in `from`. The Charts page reads a range series so (`WataBars.rangeBars`): one request at first, then only the bars from its last one at each closed ten seconds, its stream started from the newest bar the chart's load was given (`newestRange` in `wataProvider.ts`), not from a whole read for its last two.

## The research export and the lab

- **The research export and the lab** (`internal/admin/export`, `lab/`): off until switched on from the Backtests page, the admin writes each finished day, while the market is closed, as gzip CSV of its tables through the read-only pool (`COPY ... TO STDOUT`), a `.part` folder renamed whole with its `manifest.json` last; never `config.json` itself, an order's request or answer bodies, or a token (`snapshot` drops `editor.Protected()` and masks secrets: tested). The Mac pulls them (`lab/sync.sh`, the user's to run: it reads the host from the inventory and never prints it) into a PostgreSQL of its own (`pgserver`) and serves the real admin app over it on 127.0.0.1:8083 (`lab serve`), where Claude drives runs through the admin's API. `lab/` is never packaged. The Pine runner's answers are kept per day (`--signal-cache`, `backtests_path/_signal_cache/`), keyed by the request without its bars, the bars' digest and the runner's: a script run again on the same days costs nothing.

## Commands

```bash
# Dukascopy's history (the Data section downloads it the same way; nothing here touches the trading services)
go run ./cmd/wata-dukascopy --from 2026-09-14 --to 2026-10-12
# On the server
wataprices tradable [--uic N] [--minutes 10]   # what Saxo takes as orders on the turbos, and its tradable price beside the InfoPrice (nothing ordered)
```

## The lab's commands

```bash
# The research lab on a Mac (lab/README.md): the server's days pulled each night, runs and sweeps from the command line
lab/setup.sh && lab/sync.sh                         # once, then each night (lab/launchd/install.sh)
.venv-lab/bin/python -m lab status                  # what is there
.venv-lab/bin/python -m lab serve                   # the lab's admin, http://127.0.0.1:8083
.venv-lab/bin/python -m lab backup check --offsite  # the bucket's newest copy of the database, restored here and counted
.venv-lab/bin/python -m lab --help                  # run, sweep, show, edge, regimes, stress, neighbours, model, reconcile, paper...
```
