---
paths:
  - "internal/market/**"
  - "internal/scheduler/**"
  - "internal/trader/**"
  - "internal/rules/**"
  - "internal/admin/calendar/**"
  - "internal/admin/hours/**"
  - "admin_ui/src/features/market/**"
  - "admin_ui/src/features/dashboard/**"
---

# When WATA trades: hours, holidays, US releases

Which clock the hours are read on, the days with no entry, the window around a US release, and the page that lists them all.

## The hours

- **Trading hours may be New York's** (`market_hours.timezone`, the trading timezone unless given, checked by `internal/config`): the trading and risky hours and `close_position_time` are read in it (`Hours.Zone`, the scheduler's close, the monitor's end of day, the backtests' `market_timezone`, the tile's `limits.market_timezone`, the price recorder's `TradingAt`, the admin's hours (`internal/admin/hours`) for downloads, paper days, the research export and the MCP's market), while days are counted in the trading timezone (`Timezone` in `internal/admin/hours`; a run's days are Paris days), so that the US session's hours hold the weeks Europe and the US change clocks apart. In those weeks, 02:00 in New York is 07:00 in Paris, an hour before Saxo quotes the turbos: an entry then finds none. The risky minutes run from their hour and minute to the end of the day (`(hour, minute) >= risky start`): counting the minute alone in each hour left holes in a window over an hour.

## Holidays and early closes

- **The US market's holidays and early closes are a file** (`internal/market/data/us_market_calendar.csv`, each row the official page it was read from, NYSE's days that Nasdaq keeps; `internal/market`): the trader takes no entry on a closed day, and on an early close none from the early close less its risky minutes (`Day.EntriesEnd`); the scheduler (`closeEarly`) and the monitor's end of day sell as long before it as `close_position_time` is before `trading_end_hour` (`DaysCalendar.SaleMoment`). The backtests ask the same (`rules.Entry.Market`, their closes of each day; its digest in `made_with.market_calendar`) and the dashboard tile (the overview's `market_day`). `market_closed_dates` still applies. The file holds whole years (2026 to 2028): from 30 days before its end the scheduler says so each morning and health warns; keep it ahead. NYSE's rules (`nyseDays` of `internal/admin/projection`, held to every row of the file by `TestTheRulesGiveTheCalendarsYears`) stand in for a year it does not hold, for the run page's projection alone, said estimated: the trader never reads them, and a holiday NYSE adds goes into both.

## US releases

- **No entry around US releases** (the optional `macro_news` rule of `trade.rules`, off unless it is there): from `minutes_before` a release to `minutes_after` it (`minutes_after_fomc` for an FOMC statement, whose press conference follows), for the releases its `events` name (FOMC, CPI, NFP and PCE unless it names others, `market.DefaultKinds`; PPI, RETAIL, GDP and JOLTS, kept from late 2026, only once named); with `flatten_minutes_before` (0 unless given) the position monitor also sells what is held from then (`positions.md`). The calendar is `internal/market/data/macro_calendar.csv`, read by `internal/market` (`NewsRule`, `NewsRule.WindowAt`, `NewsWindow.Refusal`): the trader reads it, so it lives on the trading side, and the backtests import it from there (never the other way). New York's hours, whatever either side's clocks. The check of releases (`checks.release` in `internal/trader`) runs right after that of the market's hours (`checks.market`); an unreadable calendar never stops the trader. Past the calendar's last known day of the releases the rule names nothing is known and entries go on; from 30 days before it, the scheduler says so on Telegram each morning and the admin's health has a warning (`NewsCalendar.Upkeep`, which names the kind that ends first). Each kind is known from its first row (`NewsCalendar.KnownFrom`): a backtest that names a kind on days before it says so. ISM's manufacturing index is not kept: only its rule is public, its dated calendar is for ISM's members. `internal/config` checks the rule only when it is there.

## The Market calendar page

- **Every blocked day, on the admin's Market calendar** (Trading › Market calendar, `/market-calendar`; `GET /api/market-calendar`, `Blocked` of `internal/admin/calendar`, pure, admin1 alone): the US market's holidays and early closes (`us_market_calendar.csv`), the dates of `market_closed_dates` (`also_us` when the US calendar closes them already, which the catalog says to leave out) and every US release of the calendar, applied or not (`applies`: the `macro_news` rule is in `trade.rules` and names it; otherwise `not_applied` says why, `rule_off`, `not_named` or `rule_error`, and its window is the one the rule would keep, its defaults while it is off; `flat_from` with `flatten_minutes_before`), each day's `effect` the strongest of its blocks (closed, early close, window, `none` for releases not applied alone, which block nothing); weekends are never listed, `today` is the market timezone's day as the trader reads its closed dates. An early close's moments come from `Settings.EarlyClose`, which the overview's `unusual` calls too: the dashboard and the page never differ. A file that cannot be read is said (`readable`) and the rest listed. The page (`features/market/`: its words in `marketCalendarModel.ts`, tested) shows the year at a glance (each blocked day a link to its line, its reasons in a `Hint`), then day by day with what WATA does, and links to the Configuration blocks; the releases not applied only behind "US releases not applied", dashed and greyed, of the kinds chosen (`ReleaseView`: `?releases=hide`, `?unapplied=show`, `?kinds=`; the rule's and the four defaults unless chosen), never counted, never the next day off; the dashboard's Today panel says the next day off (`NextDayOff` of `TodayPanel.tsx`, the same query, `marketCalendarQuery.ts`). A kind of block added to `internal/admin/calendar` is added to the model and its types too. Nothing the trading services or a run's fingerprint holds changes for it.
