// Shapes of the admin API (src/admin/routers/*.py).

import type { Check } from 'ioiti-ui'

import type { MenuSection } from '@/components/navigation'

export interface Session {
  authenticated: boolean
  version: string
  timezone: string
  actions_enabled: boolean
  config_edit_enabled: boolean
  /** Backtests can be asked for (src/admin/backtests.py). */
  backtests_enabled: boolean
  totp_enabled: boolean
  restart_required: boolean
  /** The services that run without a change saved since they started; null when the control service cannot say. */
  restart_services?: { id: string; name: string }[] | null
  /** The newest release installed and the containers that wait for it; null before watadeploy said anything. */
  release?: ReleaseSummary | null
  /** A server that waits, while none that leads can be reached: it shows the cluster alone (internal/admin/clustered.go). */
  standby?: boolean
}

export interface Position {
  action: string | null
  position_id: string
  position_amount: number | null
  position_open_price: number | null
  position_close_price: number | null
  position_close_reason: string | null
  position_profit_loss: number | null
  position_total_open_price: number | null
  position_total_close_price: number | null
  position_total_performance_percent: number | null
  position_max_performance_percent: number | null
  /** The worst result reached, 0 when it never fell under its open: recorded since v0.48.0. */
  position_min_performance_percent?: number | null
  position_status: string | null
  position_kind: string | null
  execution_time_open: string | null
  execution_time_close: string | null
  order_id: string | null
  related_order_id: string[] | null
  instrument_name: string | null
  instrument_symbol: string | null
  instrument_uic: number | null
  instrument_currency: string | null
  /** Open positions only: what the position monitor last saw. Absent until it has published a value. */
  live_bid?: number | null
  live_performance_percent?: number | null
  live_observed_at?: string | null
  /** Open positions only: the sells of it Saxo did not take, null when there were none. */
  sell_refusals?: SellRefusals | null
  /** Open positions only: where WATA sells it (internal/admin/trading/exits.go); null while config.json cannot be read. */
  exits?: PositionExits | null
}

/** What sells a position at a result. */
export type ExitWhy = 'stop_loss' | 'take_profit' | 'trailing' | 'day_target'

/** A result a position is sold at, in percent of the price paid, and its turbo's price then. */
export interface ExitLevel {
  why: ExitWhy
  percent: number
  price: number
}

/** Where WATA sells an open position: by the exits the position monitor started with, or those saved while these are not known. */
export interface PositionExits {
  /** The two results one of which sells it: whatever is met first, falling and rising. */
  falls_to: ExitLevel | null
  rises_to: ExitLevel | null
  stop_loss: ExitLevel | null
  take_profit: ExitLevel | null
  /** `sells_at` is null until its best result has armed it. */
  trailing: { on: boolean; activation_percent: number; drawdown_percent: number; sells_at: ExitLevel | null }
  day_target: { target_percent: number | null; sells_at: ExitLevel | null }
  /** The next sale whatever the price; `due` once its moment is past. */
  by_clock: { at: string; why: 'end_of_day' | 'release'; release: string | null; due: boolean } | null
  /** The index's level at which the turbo is worth nothing, and how far the index is from it: null while it is not known. */
  knock_out: { level: number; index: number | null; index_at: string | null; points: number | null; percent: number | null } | null
  /** The order to sell that rests at Saxo for when WATA cannot act, null without one. */
  stop_at_saxo: { percent: number; price: number } | null
  /** Whether other exits were saved since the position monitor started: null while what it runs with is not known. */
  saved_since: boolean | null
}

/** How often Saxo did not take the sell of an open position, and its latest answer. */
export interface SellRefusals {
  count: number
  first_at: string | null
  last_at: string | null
  outcome: RequestOutcome | null
  http_status: number | null
  error_code: string | null
  error_message: string | null
}

export interface Order {
  action: string | null
  buy_sell: string | null
  order_id: string
  order_amount: number | null
  order_type: string | null
  order_kind: string | null
  order_time: string | null
  related_order_id: string[] | null
  position_id: string | null
  instrument_name: string | null
  instrument_symbol: string | null
  instrument_uic: number | null
  instrument_price: number | null
  instrument_currency: string | null
  order_cost: number | null
  /**
   * What became of the order, by the clock of the service that sent it. All
   * empty for an order placed before WATA kept it: only `order_time` is known
   * then, written once the position was confirmed.
   */
  purpose?: 'open' | 'close' | null
  /** Just before the order left. */
  sent_at?: string | null
  /** Saxo answered with the order's id. */
  accepted_at?: string | null
  /** The look at Saxo that showed the position open (a buy) or closed (a sell). */
  confirmed_at?: string | null
  /** When the service stopped looking, the position never having been shown. */
  gave_up_at?: string | null
  /** How many times Saxo was asked. */
  lookups?: number | null
  /** Empty while it is not known, or when the service stopped before knowing. */
  outcome?: 'confirmed' | 'gave_up' | 'error' | null
  /** A buy given up is cancelled: whether Saxo accepted that. */
  cancel_accepted?: boolean | null
  /** What Saxo answered when it refused the cancellation, or the error that stopped the order. */
  detail?: string | null
  recorded_by?: string | null
  /** The position a buy gave, or a sell closed. */
  position?: OrderPosition | null
  /** The signal a buy came from, when the journal knows it. */
  signal?: OrderSignal | null
  /** The requests sent to Saxo for it: the one that placed it, the cancellations about it. Absent before they were kept. */
  requests?: OrderRequest[]
}

export type RequestOutcome = 'accepted' | 'refused' | 'no_answer' | 'error'

/** One request sent to Saxo's order endpoint and what Saxo answered (src/trade/order_tracker.py). */
export interface OrderRequest {
  request_id: string
  /** When it left, and when the answer (or the failure) came back: the server's clock. */
  requested_at: string | null
  answered_at: string | null
  recorded_by: string | null
  operation: 'place' | 'cancel' | null
  purpose: 'open' | 'close' | 'stop' | null
  position_id: string | null
  signal_uuid: string | null
  action: string | null
  /** Why WATA sent it: the exit rule, "Explicit Close (...)"... */
  reason: string | null
  instrument_uic: number | null
  asset_type: string | null
  instrument_name: string | null
  instrument_symbol: string | null
  instrument_currency: string | null
  buy_sell: string | null
  amount: number | null
  order_type: string | null
  /** The bid (a sell) or the ask (a buy) it was decided on. */
  price_seen: number | null
  outcome: RequestOutcome | null
  /** The order Saxo gave, or the orders a cancellation names. */
  order_id: string | null
  http_status: number | null
  error_code: string | null
  error_message: string | null
  /** The JSON sent, without the account's keys, and Saxo's answer as received. */
  request_body: string | null
  response_body: string | null
}

/** One of Saxo's answers within a run, and how many times it was given. */
export interface RequestAnswer {
  outcome: RequestOutcome | null
  http_status: number | null
  error_code: string | null
  error_message: string | null
  count: number
  first_at: string
  last_at: string
}

/**
 * Attempts made with one intent (selling a position, buying for a signal) that
 * Saxo did not take (src/admin/order_requests.py). Its fields that mean what an
 * order's mean carry the order's names, so that a row of the Orders page reads both.
 */
export interface Refusal {
  run_id: string
  purpose: 'open' | 'close' | 'stop' | null
  position_id: string | null
  signal_uuid: string | null
  action: string | null
  reason: string | null
  instrument_name: string | null
  instrument_symbol: string | null
  instrument_uic: number | null
  instrument_currency: string | null
  asset_type: string | null
  buy_sell: string | null
  order_amount: number | null
  order_type: string | null
  instrument_price: number | null
  first_at: string
  last_at: string
  answered_at: string | null
  count: number
  outcome: 'refused' | 'no_answer' | 'error'
  /** Saxo's latest answer. */
  http_status: number | null
  error_code: string | null
  error_message: string | null
  recorded_by: string[]
  answers: RequestAnswer[]
  /** The latest attempts, oldest first, with the cancellations made on the way: `requests_total` attempts in all. */
  requests: OrderRequest[]
  requests_total: number
  /** The order Saxo took after them, if any. */
  followed_by: { order_id: string | null; requested_at: string } | null
  position?: OrderPosition | null
  signal?: (OrderSignal & { outcome: string | null; reason: string | null }) | null
}

export interface OrdersPage extends Page<Order> {
  refusals?: Refusal[]
}

export type OrderPosition = Pick<
  Position,
  | 'position_id'
  | 'position_status'
  | 'position_amount'
  | 'position_open_price'
  | 'position_close_price'
  | 'position_profit_loss'
  | 'position_total_performance_percent'
  | 'execution_time_open'
  | 'execution_time_close'
  | 'position_close_reason'
>

export interface OrderSignal {
  signal_uuid: string | null
  signal_timestamp: string | null
  received_timestamp: string | null
  decided_at: string | null
  /** What the TA engine kept of it, null for a signal it did not raise (TradingView's, one sent by hand). */
  engine?: SignalEngineMoments | null
  /** When its alert fired where it was raised: TradingView's {{timenow}}, the engine's sending (to the second). */
  alert_timestamp?: string | null
}

/** The TA engine's row of a signal (`ta_signal`): its rule, its bar, the tick that raised it and the web server's answer. */
export interface SignalEngineMoments {
  id: number
  rule_id: string
  rule_name: string | null
  mode: 'shadow' | 'live'
  bar_time: string | null
  bar_closed_at: string | null
  /** The engine's tick that raised it. */
  raised_at: string | null
  /** When the web server's answer came back to the engine (it received the signal before). */
  sent_at: string | null
  detail: string | null
}

/** The signal the trader sold a position for: the one it was handling when it sent the sale. */
export interface ClosingSignal {
  signal_uuid: string
  action: string | null
  indice: string | null
  signal_timestamp: string | null
  received_timestamp: string | null
  decided_at: string | null
  outcome: string | null
  reason: string | null
  rule_id: string | null
  rule_name: string | null
  ta_signal_id: number | null
}

/** One signal's way to WATA and what it gave (`GET /api/signals/{ref}`). */
export interface SignalTrace {
  /** Its address: its signal_uuid, or `engine-<id>` for one the web server never answered. */
  ref: string
  signal_uuid: string | null
  action: string | null
  indice: string | null
  source: {
    kind: 'engine' | 'received'
    label: string
    rule_id: string | null
    rule_name: string | null
    mode: 'shadow' | 'live' | null
  }
  /** What became of it: the trader's outcome once it journaled it, else why it never did. */
  fate: { key: string; reason: string | null }
  engine: (TaSignalRow & { attempts: number }) | null
  /** The engine's run that raised it, null once no longer kept (`run_missing` says so). */
  run: {
    tick_at: string
    started_at: string | null
    ended_at: string | null
    done_at: string | null
    bar_closed_at: string | null
    outcome: string | null
    milliseconds: number | null
  } | null
  run_missing: string | null
  journal: (JournalEntry & { alert_timestamp: string | null }) | null
  orders: Order[]
  /** The requests sent to Saxo for it, oldest first: its buy's attempts, those refused for funds included. */
  requests: OrderRequest[]
  /** The sales the trader sent while it handled it, by position: the other side before an entry, a close's. */
  sold_for_it: { position_id: string | null; requests: OrderRequest[]; order: Order | null }[]
}

export interface Page<T> {
  items: T[]
  total: number
}

export interface PositionDetail {
  position: Position
  orders: Order[]
  /** Every request about it, oldest first: the latest ones when there are more than `requests_total` shows. */
  requests?: OrderRequest[]
  requests_total?: number
  /** The signal the trader sold it for; null when the position monitor or the admin sold it. */
  closing_signal?: ClosingSignal | null
}

export interface DailyPerformance {
  day_date: string
  trade_count: number
  win_count: number
  loss_count: number
  profit_loss: number
  cumulative_profit_loss: number
  performance_percent: number
}

export interface DayExtreme {
  day_date: string
  profit_loss: number
}

export interface PerformanceSummary {
  trade_count: number
  win_count: number
  loss_count: number
  win_rate: number | null
  profit_loss: number
  trading_days: number
  winning_days: number
  average_trade_percent: number | null
  best_day: DayExtreme | null
  worst_day: DayExtreme | null
}

export interface ActionPerformance {
  action: string
  trade_count: number
  win_count: number
  loss_count: number
  profit_loss: number
  average_percent: number | null
}

export interface InstrumentPerformance {
  instrument_name: string
  action: string
  trade_count: number
  profit_loss: number
}

export interface Performance {
  from: string | null
  to: string | null
  timezone: string
  summary: PerformanceSummary
  daily: DailyPerformance[]
  by_action: ActionPerformance[]
  by_instrument: InstrumentPerformance[]
}

export interface Overview {
  date: string
  timezone: string
  trading_mode: string | null
  day: {
    trade_count: number
    closed_count: number
    performance_percent: number
    profit_loss: number
    best_percent: number | null
    worst_percent: number | null
    /** What the day would have made were everything held sold at its last bid; null while nothing is held or priced. */
    if_sold_now_percent?: number | null
  }
  limits: {
    profit_target_percent: number | null
    stop_entries_above_percent: number | null
    max_day_loss_percent: number | null
    close_position_time: string | null
    max_trades_per_day: number
    cooldown_after_loss_minutes: number
    trading_start_hour: number | null
    trading_end_hour: number | null
    risky_trading_start_hour: number | null
    risky_trading_start_minute: number | null
    /** The timezone of these hours and of the close; null or absent: the trading one. */
    market_timezone?: string | null
    /** The day's breakers (0: off): losses in a row, points under the day's best. Absent before v0.48.0. */
    max_consecutive_losses?: number
    max_drawdown_from_day_best_percent?: number
    /** The account guard (0: off): its floor in euros, and its fall from the highest in percent. */
    pause_below_balance_eur?: number
    pause_after_drawdown_percent?: number
  }
  /** Today is a closed date, configured or a US holiday: the trader refuses every signal. */
  market_closed_today: boolean
  /** Today's US market day when it is not an ordinary one; null or absent otherwise. */
  market_day?: OverviewMarketDay | null
  cooldown: {
    last_loss_at: string | null
    ends_at: string | null
    active: boolean
  }
  /** Set while the operator has paused new entries. */
  entries_paused_since: string | null
  /** Set beside it while the pause is the account guard's own; null or absent otherwise. */
  entries_paused_by_account_guard?: string | null
  /** Set beside it while the pause is the edge guard's (Edge Watch judged the live trades broken); absent before. */
  entries_paused_by_edge_guard?: string | null
  /** The day's figures the breakers are counted on, as the trader counts them; null or absent while they are off. */
  breakers?: OverviewBreakers | null
  /** No entry around US releases (the macro_news rule); null or absent while the rule is off. */
  news?: OverviewNews | null
  /** Saxo's login as the trader last said it; null or absent while the trader is not heard from. */
  saxo_login?: OverviewSaxoLogin | null
  /** What the account may still lose today, while orders are sized to it: absent while they are not, null while the trader does not say it. */
  day_limit?: OverviewDayLimit | null
  open_positions: Position[]
  recent_days: DailyPerformance[]
}

/** In percent of what the account was worth as the day began; null while the trader does not know that. */
export interface OverviewDayLimit {
  /** What the account did since: not the day's trades one after the other, each as the whole stake. */
  result_percent: number | null
  /** What it may still lose. */
  room_percent: number | null
  /** How much of the account the next order may use at most: 100 for a whole one, 0 for none. */
  next_order_percent: number | null
}

export interface OverviewBreakers {
  /** The losing trades at the end of the day's closed ones. */
  losses_in_a_row: number
  /** The best the day's compounded result reached at a close (0 before the first), and where it is now. */
  day_best_percent: number
  day_percent: number
}

export interface OverviewMarketDay {
  kind: 'closed' | 'early_close'
  /** The holiday, or what the early close is for ("The day after Thanksgiving"). */
  name: string
  /** An early close: when the US market closes, when entries end, when what is held is sold. */
  closes_at?: string
  entries_end_at?: string
  sale_at?: string
}

export interface OverviewSaxoLogin {
  /** Since when Saxo refuses to renew WATA's login: the trader takes no new position meanwhile. */
  renewal_failing_since: string | null
  /** What Saxo answered to the last renewal refused. */
  error: string | null
  /** When the login lapses, after which nothing can be bought or sold. */
  lapses_at: string | null
}

export interface OverviewNews {
  /** The window in force, or the next one to start within a day. */
  window: { event: string; released_at: string; start: string; end: string } | null
  /** The calendar's last known day: past it, no window is kept. */
  known_until: string | null
  readable: boolean
}

/** Where a key of config.json is set: its catalog group, its path, and the block whose heading the page leads to. */
export interface ConfigKeyLink {
  config: { group: string; path: string; block?: string }
}

/** The US market closed all day (internal/market/data/us_market_calendar.csv). */
export interface UsClosedBlock {
  kind: 'us_closed'
  name: string
}

/** The US market closing early: when it closes, when entries end and when what is held is sold, when the settings say. */
export interface UsEarlyCloseBlock {
  kind: 'us_early_close'
  name: string
  /** "13:00": New York's. */
  close_new_york: string
  closes_at: string
  entries_end_at?: string
  sale_at?: string
}

/** A date of config.json's `market_closed_dates`, as written there; `also_us` when the US calendar closes it already. */
export interface ConfigClosedBlock {
  kind: 'config_closed'
  written: string
  also_us: boolean
}

/**
 * A US release of the calendar: no entry from `start` to `end` while it `applies` (the macro_news rule is on and names
 * it), what is held sold from `flat_from`; the window it would have otherwise (the rule's minutes, else its defaults).
 */
export interface ReleaseBlock {
  kind: 'release'
  event: string
  /** The month it covers ("2026-11"), or "statement" for the FOMC. */
  covers: string
  time_new_york: string
  released_at: string
  start: string
  end: string
  flat_from?: string
  applies: boolean
  /** Why it blocks nothing: the rule is not in config.json, does not name it, or cannot be read. */
  not_applied?: 'rule_off' | 'not_named' | 'rule_error'
}

export type DayBlock = UsClosedBlock | UsEarlyCloseBlock | ConfigClosedBlock | ReleaseBlock

/** `none`: releases not applied alone, which block nothing. */
export type DayEffect = 'closed' | 'early_close' | 'window' | 'none'

export interface BlockedDay {
  /** "2026-11-26" */
  day: string
  /** ISO weekday, 1 Monday to 5 Friday (a closed date may be written on a weekend: 6, 7). */
  weekday: number
  /** The strongest of its blocks: closed all day, closing early, a window around a release, or none of them. */
  effect: DayEffect
  /** Each reason, the strongest first. */
  blocks: DayBlock[]
}

/** Every day the trader takes no entry, or fewer (`GET /api/market-calendar`, src/admin/blocked_days.py). */
export interface MarketCalendar {
  /** Today in the market's timezone, as the trader reads its closed dates. */
  today: string
  timezone: string
  market_timezone: string
  us: { readable: boolean; until: string | null; upkeep: string | null; error?: string }
  closed_dates: { count: number; unreadable: string[]; link: ConfigKeyLink | null }
  news: {
    /** Whether the macro_news rule is in config.json: without it, no release blocks anything. */
    on: boolean
    /** Whether the calendar of releases could be read. */
    readable: boolean
    /** The rule's error, when it is in config.json but cannot be read. */
    rule_error: string | null
    /** The releases the rule names (none while it is off). */
    events: string[]
    /** Every kind the calendar keeps, and those a rule that names none would take. */
    all_events: string[]
    default_events: string[]
    known_from: string | null
    known_until: string | null
    upkeep: string | null
    error?: string
    link: ConfigKeyLink | null
  }
  days: BlockedDay[]
}

// ── Market days (`/api/market-days`, src/admin/market_days_service.py) ──

export type DayShape = 'trend_up' | 'trend_down' | 'reversal' | 'range' | 'mixed'
export type DaySize = 'quiet' | 'normal' | 'expansion'
export type DayGap = 'gap_down' | 'flat' | 'gap_up'
/**
 * What the matrix sets the configurations against: the session's shape, its size, its gap, the size of the one before,
 * what it looked like after its first hour (by size or shape), or its US releases (with or without one, or by kind).
 */
export type MarketDayView = 'shape' | 'size' | 'gap' | 'before' | 'early_size' | 'early_shape' | 'release' | 'release_kind'
export type MarketDayReleaseFilter = 'all' | 'with' | 'without'
export type MarketDayReleasePlace = 'before' | 'inside' | 'after'
export type MarketDayWay = 'up' | 'down'

/** A session's look in short, as a row of the calendar carries it. */
export interface MarketDayLookSaid {
  minutes: number
  shape: DayShape
  size: DaySize | null
  direction: MarketDayWay | null
}

/** What a session looked like after its first minutes: the type's own rules on them, its size for that time of day. */
export interface MarketDayLook {
  shape: DayShape
  size: DaySize | null
  direction: MarketDayWay | null
  range_percent: number
  relative_range: number | null
  median_range_percent: number | null
  change_percent: number | null
  reversals: number | null
  sessions_before: number
}

export type MarketDayDimension = 'size' | 'shape' | 'direction'

/**
 * How the other sessions that looked the same ended, for one thing looked at: their size and their shape, and for the
 * direction the way they went from the end of those minutes to their close (never their whole move, which the first
 * minutes are part of).
 */
export interface MarketDayEnding {
  looked: string
  sessions: number
  ended: Record<string, number>
  most: string | null
  most_count: number
}

/**
 * What a look has been worth, walking forward: at each session, the most common ending of the sessions before it that
 * looked the same, against always naming the usual ending of the sessions before it.
 */
export interface MarketDaySkill {
  guesses: number
  right: number
  usual_right: number
  better: number
  worse: number
  p: number
  least: number
  verdict: 'better' | 'no_better' | 'worse' | 'too_few'
}

export interface MarketDayEarly {
  minutes: number
  look: MarketDayLook
  /** How it ended, once it has a type; ``rest``: the way it went from those minutes to its close. */
  final: { shape: DayShape; size: DaySize | null; direction: MarketDayWay | null; rest?: MarketDayWay | null } | null
  /** The other sessions that have a look and an ending, and those of them read on another index's prices. */
  sessions: number
  borrowed: number
  endings: Partial<Record<MarketDayDimension, MarketDayEnding>>
  skill: Record<MarketDayDimension, MarketDaySkill>
}

export type MarketDayCloseness = 'very_alike' | 'alike' | 'loosely_alike'

/** A session that looks like another: how far it stands, what they share, and the rows' results on it. */
export interface MarketDayTwin {
  day: string
  distance: number
  /** The share of all pairs of sessions at most this far apart. */
  standing: number | null
  closeness: MarketDayCloseness | null
  shares: string[]
  differs: string[]
  weekday: string
  shape: DayShape | null
  direction: MarketDayWay | null
  size: DaySize | null
  /** Read on another index's prices, from before this feed's first session: `asset` is that index. */
  borrowed: boolean
  asset: string | null
  lockbox: boolean
  results: Record<string, { percent: number; trades: number; wins: number }>
}

export type MarketDayTwinWay = 'whole' | 'start'

export interface MarketDayTwins {
  way: MarketDayTwinWay
  /** By how it started: the minutes the sessions are compared on. */
  minutes: number | null
  /** The session has the figures this way compares. */
  known: boolean
  twins: MarketDayTwin[]
  compared: number
  /** The closest session whatever its distance: with no twin, how far the nearest stands. */
  nearest: MarketDayTwin | null
  /** Enough sessions to say anything looks like anything. */
  enough: boolean
  /** Each row's mean over the twins it tested, given only when it tested them all. */
  means: Record<string, { n: number; mean: number | null }>
}

/** A session's looks after 30 and 60 minutes, and the sessions that look like it (GET …/days/{day}/alike). */
export interface MarketDayAlike {
  day: string
  asset: string
  window: string
  status: MarketDayStatus
  lockbox: boolean
  /** The history counted on: its typed sessions, those of another index's prices among them, and its first day. */
  reference: { sessions: number; borrowed: number; first: string | null }
  early: MarketDayEarly[]
  twins: Record<MarketDayTwinWay, MarketDayTwins>
  most: number
  rows: { id: string; name: string; kind?: 'real' | 'paper'; rule?: string }[]
}

export interface MarketDayTodayWindow {
  name: string
  label: string
  start: string
  end: string
  state: 'not_started' | 'under_way' | 'over'
  minutes_in: number | null
  status: MarketDayStatus | null
  type: { shape: DayShape; direction: MarketDayWay | null; size: DaySize | null } | null
  /** Its latest look, with how the sessions that looked so ended. */
  early: MarketDayEarly | null
}

/** The session of now, a window at a time, for the dashboard's line (GET /api/market-days/today). */
export interface MarketDayToday {
  day: string
  asset: string
  market_timezone: string
  session: 'none' | 'not_started' | 'under_way' | 'over' | 'closed'
  us: 'open' | 'early_close' | 'closed' | null
  us_name: string | null
  /** The window to say first: the one under way that began last, else the one that ended last. */
  current: string | null
  windows: MarketDayTodayWindow[]
  at: string
}
/** Why a session has a type or not: typed, still going, without bars, too thin, without enough sessions before, or a US holiday. */
export type MarketDayStatus = 'typed' | 'in_progress' | 'no_bars' | 'thin' | 'no_context' | 'closed'

/** A stretch of a session, written in the market's own time; its end may be another city's (the US open). */
export interface MarketDayWindow {
  name: string
  label: string
  start: string
  end: string
  timezone: string
  end_timezone: string | null
}

/** How a configuration did on a session, in the window shown. */
export interface MarketDayResult {
  /** Its trades bought in the window, compounded, in points of the turbo. */
  percent: number
  trades: number
  wins: number
  /** The recorder listened for less than the whole day. */
  partial: boolean
}

export interface MarketDaySession {
  day: string
  weekday: string
  us: 'open' | 'early_close' | 'closed'
  us_name: string | null
  status: MarketDayStatus
  shape: DayShape | null
  direction: 'up' | 'down' | null
  size: DaySize | null
  gap: DayGap | null
  /** The size of the session before. */
  before: DaySize | null
  /** Its column in the matrix, by the view asked. */
  label: string | null
  /** Typed, and of the shapes and sizes the page is held to. */
  matches: boolean
  /** Its first sessions were set against another provider's ranges. */
  borrowed: boolean
  lockbox: boolean
  range_percent: number | null
  relative_range: number | null
  change_percent: number | null
  /** The US releases scheduled that day. */
  releases: string[]
  /** Against the releases chosen: with one, known to be without, or not known (a kind not kept in the calendar yet). */
  release: 'with' | 'without' | null
  /** Where each release of its day fell against the window. */
  release_places: Record<string, MarketDayReleasePlace | null>
  /** What it looked like after its first minutes, the latest look it has: all that is known of one still under way. */
  look: MarketDayLookSaid | null
  results: Record<string, MarketDayResult>
  /** The configuration that did best, none when two stand within a hair; null with fewer than two results apart. */
  best: { configuration: string | null; tied: boolean } | null
}

/** A configuration that can be a row: its newest finished run of one combination. */
export interface MarketDayConfiguration {
  id: string
  name: string
  /** The run its results are read from; none for a live rule's own rows. */
  run: string | null
  /** A live rule's own row: its real trades, or its days on paper. A backtest configuration has none. */
  kind?: 'real' | 'paper'
  /** The rule of such a row. */
  rule?: string
  from: string | null
  to: string | null
  stale: boolean
  nightly: boolean
  indice: string | null
  total_percent: number | null
  distinct: string[]
  /** Its run kept its entries away from US releases: it made none around them. Null when its settings were not read. */
  avoids_releases?: boolean | null
}

export interface MarketDayCell {
  column: string
  n: number
  mean: number | null
  median: number | null
  up: number
  down: number
  days: string[]
  /** Fewer sessions than the fewest a cell is judged from: given, never tinted, never tested. */
  few: boolean
  /** How often shuffled sessions gave a mean this far from the others'; null when not tested. */
  p: number | null
  q?: number | null
  /** Still apart once every tested cell is taken together. */
  marked: boolean
  /** Its mean less the mean of the configuration's other sessions. */
  apart?: number | null
}

export interface MarketDayMatrix {
  columns: string[]
  rows: { configuration: string; name: string; n: number; mean: number | null; cells: MarketDayCell[] }[]
  minimum: number
  permutations: number
  q: number
  tested: number
  marked: number
}

export interface MarketDayAsset {
  ref: string
  provider: string
  key: string
  description: string
  bars: boolean
  sessions: number
  first: string | null
  last: string | null
  /** Sessions still to compute. */
  pending: number
}

export interface MarketDayFrequencies {
  typed: number
  shapes: Record<DayShape, number>
  sizes: Record<DaySize, number>
}

export interface MarketDays {
  asset: string
  assets: MarketDayAsset[]
  window: string
  windows: MarketDayWindow[]
  by: MarketDayView
  views: MarketDayView[]
  /** The minute the two "after the first hour" views read a session's look at, and count its trades from. */
  early_cut: number
  /** The sessions kept by their releases, and the kinds of release that count. */
  releases: MarketDayReleaseFilter
  release_kinds: string[]
  /** Every kind the calendar keeps. */
  release_kinds_known: string[]
  market_timezone: string
  trading_timezone: string
  from: string | null
  to: string | null
  first: string | null
  last: string | null
  sessions: MarketDaySession[]
  configurations: MarketDayConfiguration[]
  picked: string[]
  /** Each live rule's own rows (its real trades, its days on paper), named whether or not they are shown. */
  rules: MarketDayConfiguration[]
  /** Whether those rows are among the results. */
  real: boolean
  /** Each row's trades bought outside every window. */
  outside: Record<string, number>
  matrix: MarketDayMatrix
  frequencies: MarketDayFrequencies
  /** The days that hold notes, each with how many and for what; a note answered by a later one is left out. */
  noted: Record<string, { notes: number; causes: DayCause[] }>
  settings: { revision: number; changed_at: string | null; minimum_days: number; custom_windows: boolean; thresholds_changed: string[] }
  lockbox: { from: string; to: string | null } | null
  backtests: boolean
}

/** A window's figures, from its own minute bars alone: a window with too few bars has its first five alone. */
export interface MarketDayFeatures extends Partial<MarketDayFigures> {
  start: string
  end: string
  minutes: number
  bars: number
  coverage: number
  /** Still under way: the figures are those of the minutes over so far. */
  partial?: boolean
}

export interface MarketDayFigures {
  longest_hole: number
  open: number
  high: number
  low: number
  close: number
  high_minute: number
  low_minute: number
  change_percent: number
  range_percent: number | null
  volatility_percent: number | null
  steps: number
  efficiency: number | null
  efficiency_walk: number | null
  close_location: number | null
  body_share: number | null
  updates: number | null
  average_price: number | null
  average_weighted: boolean
  average_crosses: number | null
  above_average_share: number | null
  gap_percent: number | null
  gap_touched_minute: number | null
  first_hour: { range_percent: number; share: number | null; change_percent: number } | null
  reversals: Record<string, number>
  major_turns: number | null
}

/** What the sessions before add to a window's figures. */
export interface MarketDayContext {
  median_range_percent: number | null
  relative_range: number | null
  relative_activity: number | null
  reversals: number | null
  reversal_size_percent: number | null
  gap: DayGap | null
  borrowed: boolean
  sessions_before: number
}

export interface MarketDayCheck {
  name: string
  value: number | null
  bound: 'at_least' | 'at_most'
  limit: number
  met: boolean
}

export interface MarketDayType {
  shape: DayShape
  direction: 'up' | 'down' | null
  size: DaySize | null
  /** Each rule tried, in order, with the figures it compared: the first whose checks all hold names the shape. */
  rules: { shape: DayShape; direction: 'up' | 'down' | null; checks: MarketDayCheck[] }[]
}

export interface MarketDayRanked {
  configuration: string
  name: string
  /** Its run; none for a live rule's real trades. */
  run: string | null
  kind?: 'real' | 'paper'
  rule?: string
  /** The run's own day that tested the session. */
  run_day: string | null
  stale: boolean
  partial: boolean
  percent: number
  profit_loss: number
  trades: number
  wins: number
  /** The deepest fall of the closed results on the way. */
  drawdown: number
  /** The worst reached inside a trade. */
  worst_within: number | null
  carried: boolean
  rank: number
  tied: boolean
  best: boolean
  worst: boolean
}

/** A session whole (`GET /api/market-days/days/{day}`). */
export interface MarketDayDetail {
  day: string
  weekday: string
  asset: string
  us: 'open' | 'early_close' | 'closed'
  us_name: string | null
  previous: { close: number; session: string; asset?: string } | null
  market_timezone: string
  trading_timezone: string
  windows: {
    name: string
    label: string
    status: MarketDayStatus
    features: MarketDayFeatures | null
    context: MarketDayContext | null
    type: MarketDayType | null
    before: { day: string; shape: DayShape; size: DaySize | null } | null
    start: string | null
    end: string | null
    /** The average price so far at each minute of the window: `[t, price]`. */
    average: [number, number][]
  }[]
  us_open: string
  /** Minute bars of the middle price: `[t, open, high, low, close]`. */
  bars: [number, number, number, number, number][]
  releases: { event: string; time_new_york: string; at: string }[]
  lockbox: boolean
  ranking: Record<string, MarketDayRanked[]>
  untested: { configuration: string; name: string; run: string; status: string | null }[]
  every: boolean
  earlier: string | null
  later: string | null
  thresholds: Record<string, number>
}

// ── what was noted of the days, and what recurs (`internal/admin/daynotes`, `internal/admin/causes`) ──

/** What a day failed for, or worked by (`daynotes.Causes`). */
export type DayCause =
  | 'late_entry' | 'early_exit' | 'stop_tight' | 'stop_wide' | 'whipsaw' | 'against_trend' | 'gap' | 'release' | 'no_signal'
  | 'overtrading' | 'spread' | 'unpriced' | 'knock_out' | 'streak' | 'deep_drawdown' | 'one_trade' | 'worked' | 'other'

/** What was seen on a day, written once its result was known: never changed, answered by a later one. */
export interface DayNote {
  id: string
  at: string
  /** "operator", "claude:<token>" or "agent:<conversation>". */
  by: string
  /** Left out where the note is under its day. */
  day?: string
  window: string
  causes: DayCause[]
  text: string
  runs: string[]
  experiment: string | null
  task: string | null
  /** The strategy whose day it explains: "rule:<id>", "configuration:<id>" or "script:<id>". */
  about?: string
  /** The note of the same day it stands for. */
  answers?: string
}

export interface DayNotes {
  total: number
  offset: number
  notes: DayNote[]
  next_offset: number | null
  by_cause: Partial<Record<DayCause, number>>
}

export interface DayNoteBody {
  day: string
  asset?: string
  window?: string
  causes: DayCause[]
  text: string
  about?: string
  answers?: string
}

export type StrategyKind = 'rule' | 'configuration' | 'script'

/** What the causes of a day are counted for. */
export interface DayStrategy {
  /** Its kind and id: what `about` holds. */
  strategy: string
  kind: StrategyKind
  id: string
  name: string | null
  /** A rule's. */
  mode?: TaRuleMode
}

/** How many of how many: never one number without the other. */
export interface CauseCount {
  with: number
  of: number
}

/** What a strategy ran, or was traded with, made otherwise, with the noted sessions on each side of it. */
export interface CauseChange {
  at: string
  /** A rule's, the trading settings', a script's version; a rule taken live or out of it, which corrects nothing. */
  kind: 'rule' | 'settings' | 'version' | 'live' | 'left_live'
  correction: boolean
  changes?: ({ what: string; before: unknown; after: unknown } & Record<string, unknown>)[]
  version?: number
  before: CauseCount
  after: CauseCount
  /** Sessions noted since that a run of an earlier version of the script traded: they say nothing of this one. */
  older?: number
  verdict: 'too_early' | 'not_seen_since' | 'still_there'
}

/** How many sessions meet what measures a cause, noted or not. */
export interface CauseMeasured extends CauseCount {
  /** Those of them noted with the cause too. */
  both: number
  /** Sessions that say nothing of it. */
  unknown: number
  said: string
  /** The sessions with a trade sold ahead of a US release. */
  sold_before?: number
}

export interface CauseRow {
  cause: DayCause
  sessions: number
  /** The sessions somebody noted at all. */
  noted: number
  weeks: number
  losing: number
  losing_noted: number
  first: string | null
  last: string | null
  /** What its sessions made one after the other; never added to another cause's. */
  percent: number | null
  worst: number | null
  worst_day: string | null
  recurring: boolean
  since: CauseChange | null
  /** Null for a cause that nothing measures. */
  measured: CauseMeasured | null
}

export interface CausesCoverage {
  sessions: number
  noted: number
  losing: number
  losing_noted: number
  winning: number
  winning_noted: number
  flat: number
  flat_noted: number
  untraded: number
  /** The losing sessions nobody noted, the newest first. */
  losing_without: string[]
}

/** What both answers say first: whose sessions these are, and how many of them somebody noted. */
export interface CausesHead {
  /** Null while nothing here has a result. */
  strategy: DayStrategy | null
  /** The configuration a rule's trades are checked against. */
  linked: DayStrategy | null
  asset: string
  window: string
  period: { from: string | null; to: string | null }
  first: string | null
  last: string | null
  coverage: CausesCoverage
  /** The sessions left out for being in the lock box. */
  lockbox: number
  /** A rule's real trades could not be read. */
  unread: boolean
  noted_without_result: string[]
  /** The notes that name no strategy. */
  unnamed: { notes: number; days: string[] }
  means: { recurring: { sessions: number; weeks: number }; since: number }
}

export interface DayCauses extends CausesHead {
  strategies: DayStrategy[]
  rows: CauseRow[]
}

export interface CauseSession {
  day: string
  weekday: string
  shape: DayShape | null
  size: DaySize | null
  gap: DayGap | null
  release: boolean
  percent: number
  trades: number
  source: 'real' | 'paper' | 'run'
  run: string | null
  /** The run has a page for that day. */
  run_day: boolean
  version: number | null
  experiment: string | null
  stale: boolean
  partial: boolean
  linked: { percent: number; trades: number; run: string | null } | null
  notes: DayNote[]
  noted: boolean
  /** Null where nothing says it. */
  measured: boolean | null
}

export interface CauseDay {
  day: string
  percent: number
  trades: number
  /** Somebody noted it, for whatever cause. */
  looked: boolean
  noted: boolean
  measured: boolean | null
}

export type CauseTestId =
  | 'limit' | 'two_parts' | 'exit_sweep' | 'bar_sizes' | 'partner' | 'caps_off' | 'hours' | 'releases' | 'max_spread'
  | 'turbo_price' | 'availability' | 'script'

export interface CauseTest {
  id: CauseTestId
  name: string
  said: string
}

export interface CauseExperiment {
  id: string
  title: string
  family: string
  about: string | null
  candidate: string | null
  verdict: ExperimentVerdict | null
  opened_at: string
  concluded_at: string | null
  trials: number
  /** The sessions noted once it was concluded. */
  noted_since: CauseCount | null
}

/** One cause of a strategy. */
export interface DayCauseWhole extends CausesHead {
  cause: DayCause
  row: CauseRow
  /** Those noted for it, and those that only meet what measures it; the newest first. */
  sessions: CauseSession[]
  /** Every session with a result, the newest first. */
  calendar: CauseDay[]
  /** In the order of their moments. */
  changes: CauseChange[]
  kinds: { shape: Record<DayShape, CauseCount>; size: Record<DaySize, CauseCount> }
  tests: CauseTest[]
  /** The run a test starts from: the strategy's newest, or its linked configuration's. */
  base: string | null
  experiments: CauseExperiment[]
}

export interface OpenExperimentBody {
  title: string
  hypothesis: string
  family: string
  plan?: string
  motivated_by: string[]
  cause?: DayCause
  about?: string
  /** The family is another one, though its name is close to one that exists. */
  new_family?: boolean
}

export interface MarketDayThreshold {
  name: string
  value: number
  default: number
  low: number
  high: number
  what: string
  whole: boolean
  changed: boolean
}

export interface MarketDaySettings {
  revision: number
  changed_at: string | null
  windows: MarketDayWindow[]
  custom_windows: boolean
  thresholds: MarketDayThreshold[]
  minimum_days: number
  minimum_days_bounds: [number, number]
  min_coverage: number
  min_coverage_bounds: [number, number]
}

export interface MarketDaySettingsBody {
  revision: number
  /** Those that differ from their default. */
  thresholds: Record<string, number>
  minimum_days: number
  min_coverage: number
  /** The windows, or null for the rules' own hours. */
  windows: MarketDayWindow[] | null
}

/** The thresholds an index's sessions would suggest, beside those in force. */
export interface MarketDayCalibration {
  asset: string
  window: string
  /** The typed sessions a suggestion needs. */
  least: number
  revision: number
  current: { thresholds: Record<string, number>; frequencies: MarketDayFrequencies }
  suggested: { thresholds: Record<string, number>; changes: Record<string, number>; frequencies: MarketDayFrequencies } | null
}

export interface Signal {
  action: string
  indice: string
  signal_uuid: string
  signal_timestamp: string
  alert_timestamp: string
  received_timestamp: string
  confidence?: number
  seq: number
}

/** Where an index takes its signals from (trade.config.signal_sources): TradingView's alerts unless set to the engine. */
export type SignalSource = 'tradingview' | 'engine'

/** The webhooks the web server answered without keeping them, for one index, since it started. */
/** What a position is drawn on (GET /api/positions/{id}/chart): its recorded turbo and the index below. */
export interface PositionChartRefs {
  /** The turbo as the price recorder kept it ("saxo/<id>"); null when it was not recorded. */
  turbo: string | null
  index: string | null
  /** The day it opened, in the trading timezone. */
  day: string | null
  signal: { action: string | null; signal_timestamp: string | null; received_timestamp?: string | null; decided_at?: string | null } | null
}

export interface IgnoredWebhooks {
  count: number
  first_at: string
  last_at: string
  last_action?: string | null
}

/** As the web server runs (it read the sources at its start); null from a web server before v0.48.0. */
export interface WebhookState {
  sources: Record<string, SignalSource>
  ignored: Record<string, IgnoredWebhooks>
}

export type ServiceStatus = 'ok' | 'warning' | 'down' | 'unknown' | 'disabled'

export interface ServiceHealth {
  id: string
  name: string
  status: ServiceStatus
  detail: string
}

export interface QueueStats {
  name: string
  declared: boolean
  messages: number
  consumers: number
}

export interface WatchlistSnapshot {
  ready: boolean
  configured_targets?: number
  warm_entries?: number
  stale_entries?: number
  active_stream_subscriptions?: number
  desired_stream_subscriptions?: number
  last_refresh_completed_at?: string | null
  last_refresh_errors?: unknown[]
}

/** The health entry that is not a service: whether the Saxo token can still be renewed. */
export const SAXO_SERVICE_ID = 'saxo'

export interface Health {
  version: string
  checked_at: string
  status: 'ok' | 'warning' | 'down'
  services: ServiceHealth[]
  queues: QueueStats[]
  watchlist: WatchlistSnapshot | null
  config_modified_at: string
}

export interface SaxoApp {
  set: boolean
  app_key: string | null
  fingerprint: string | null
}

export interface SaxoStatus {
  has_token: boolean
  saved_at: string | null
  access_token_expires_at: string | null
  refresh_token_expires_at: string | null
  access_token_expired: boolean
  refresh_token_expired: boolean
  /** Since when the services wait for a login; null while they renew it by themselves. */
  needs_authorization_since?: string | null
  /** What Saxo said when it last refused to renew, or a code. */
  last_refusal?: string | null
  environment?: 'live' | 'simulation'
  /** database: the row of PostgreSQL; none: no row yet (the services may still read the token file of before). */
  where?: 'database' | 'none'
  saved_by?: string | null
  /** Where Saxo sends the browser back: to be registered in the app. */
  redirect_url?: string | null
  /** Whether that is the admin's own callback, which takes the code by itself. */
  callback?: boolean
  apps?: Record<'live' | 'simulation', SaxoApp>
  /** Made on request (authorize), with a state of its own. */
  authorization_url: string | null
}

export interface LogServices {
  services: { id: string; name: string }[]
  levels: string[]
}

export interface LogEntry {
  timestamp: string | null
  level: string | null
  logger: string | null
  message: string
}

export interface LogTail {
  service: string
  exists: boolean
  modified_at: string | null
  entries: LogEntry[]
}

export type JsonValue = string | number | boolean | null | JsonValue[] | { [key: string]: JsonValue }
export type JsonObject = { [key: string]: JsonValue }

export interface ConfigDocument {
  config: JsonObject
  revision: string
  editable_paths: string[]
  /** Inside the editable sections, but only changed on the server (where the services connect). */
  protected_paths: string[]
  /** Keys of the file the catalog does not know (a typo, a leftover): nothing reads them. */
  unknown: { path: string; nearest: string | null }[]
  editable: boolean
  restart_required: boolean
  modified_at: string
}

/** One key changed between two versions of config.json, by the catalog's path (values masked). */
export interface CatalogChange {
  path: string
  before: JsonValue | null
  after: JsonValue | null
  added: boolean
  removed: boolean
}

export type ParamRisk = 'trading' | 'service' | 'none'

/** What changes reach (src/admin/config_catalog): the services to start again, what else reads them. */
export interface ConfigImpact {
  services: string[]
  consumers: string[]
  risk: ParamRisk
  unknown: string[]
}

export interface ConfigWarning {
  path: string
  message: string
}

/** A configuration checked as a save would be, and what saving it would change. */
export interface ConfigPreview {
  valid: boolean
  changes: CatalogChange[]
  impact: ConfigImpact
  warnings: ConfigWarning[]
}

export interface ConfigSaved {
  revision: string
  backup: string
  restart_required: boolean
  changes?: CatalogChange[]
  impact?: ConfigImpact
}

/** A save written down in the journal beside config.json. */
export interface ConfigHistoryEntry {
  at: string
  action: string
  by: string | null
  revision_before: string
  revision_after: string
  changes: CatalogChange[]
}

export type ParamKind =
  | 'int' | 'number' | 'bool' | 'text' | 'enum' | 'time' | 'timezone' | 'dates' | 'map' | 'rows' | 'strings'
  | 'numbers' | 'rule' | 'json' | 'secret'

export type ParamAccess = 'editable' | 'server' | 'credential' | 'unused'

export interface CatalogColumn {
  key: string
  label: string
  kind: string
  help: string
  unit: string | null
  minimum: number | null
  maximum: number | null
  choices: string[]
  optional: boolean
}

/** A parameter of config.json, as the catalog of src/admin/config_catalog/ describes it. */
export interface CatalogParam {
  path: string
  group: string
  label: string
  kind: ParamKind
  help: string
  access: ParamAccess
  reason: string | null
  how: string | null
  readers: string[]
  consumers: string[]
  risk: ParamRisk
  effects: string[]
  related: string[]
  caveats: string[]
  also_needs: string[]
  unit: string | null
  minimum: number | null
  maximum: number | null
  choices: string[]
  optional: boolean
  default: JsonValue | null
  columns: CatalogColumn[]
  key_label: string | null
  value_label: string | null
  rule_default: JsonObject | null
  /** The block of its group's page it is shown under. */
  block: string
}

export interface CatalogService {
  id: string
  name: string
  container: string
  profile: string | null
}

export interface CatalogConsumer {
  id: string
  name: string
  /** Reads the file again each time (true), or what the admin read at its start (false). */
  live: boolean
}

export interface CatalogGroup {
  id: string
  title: string
  summary: string
  /** The section of the menu it is listed under (components/navigation.ts). */
  section: MenuSection
}

/** Parameters of a group that go together, under one heading of its page. */
export interface CatalogBlock {
  group: string
  id: string
  title: string
  summary: string
  paths: string[]
}

export interface ConfigCatalog {
  sections: MenuSection[]
  services: CatalogService[]
  consumers: CatalogConsumer[]
  groups: CatalogGroup[]
  blocks: CatalogBlock[]
  params: CatalogParam[]
}

export interface SignalSent {
  signal_uuid: string
  signal: { action: string; indice: string; signal_timestamp: string; confidence?: number }
}

export type SignalOutcome = 'executed' | 'closed' | 'refused' | 'failed' | 'ignored'

export interface JournalEntry {
  signal_uuid: string
  action: string | null
  indice: string | null
  confidence: number | null
  signal_timestamp: string | null
  received_timestamp: string | null
  decided_at: string | null
  outcome: SignalOutcome | string
  reason: string | null
  position_id: string | null
  order_id: string | null
}

export interface GroupStats {
  trade_count: number
  win_count: number
  loss_count: number
  win_rate: number | null
  profit_loss: number
  average_percent: number | null
  average_best_percent: number | null
}

/** The trades opened on a weekday (ISO: 1 is Monday) at an hour, for those that had some (src/admin/weekday_hour.py). */
export interface WeekdayHourStats extends GroupStats {
  weekday: number
  hour: number
}

export interface Exits {
  from: string | null
  to: string | null
  timezone: string
  summary: GroupStats & {
    average_given_back: number | null
    turned_negative_count: number
    turned_negative_percent: number | null
  }
  by_reason: (GroupStats & { reason: string })[]
  by_hour: (GroupStats & { hour: number })[]
  by_weekday_hour: WeekdayHourStats[]
  by_holding_time: (GroupStats & { bucket: string })[]
  /** The trades grouped as the trading style asks (src/admin/live_breakdowns.py); absent before v0.49.0. */
  breakdowns?: LiveBreakdowns
}

export type NamedGroupStats = GroupStats & { group: string }

/** A measure of the execution ledger over trades (src/admin/execution_ledger.py): none counted, all null. */
export interface LedgerFigures {
  count: number
  median: number | null
  mean: number | null
  p90: number | null
  sum: number | null
}

/** One real trade's times (seconds) and costs (points of its result, a cost positive). */
export interface LedgerTrade {
  position_id: string
  action: string | null
  instrument_name: string | null
  opened_at: string | null
  closed_at: string | null
  result_percent: number | null
  exit_group: string
  source: string
  decided_on: string | null
  signal_to_received: number | null
  received_to_order: number | null
  order_to_accepted: number | null
  accepted_to_fill: number | null
  sale_attempts: number | null
  sale_to_fill: number | null
  delay_percent: number | null
  entry_slippage_percent: number | null
  exit_slippage_percent: number | null
  spread_percent: number | null
  cost_percent: number | null
  price_paid: number | null
  ask_decided: number | null
  price_sold: number | null
  price_decided: number | null
}

export interface LedgerGroup {
  group: string
  trades: number
  result_percent: LedgerFigures
  cost_percent: LedgerFigures
  signal_to_received: LedgerFigures
  entry_slippage_percent: LedgerFigures
  exit_slippage_percent: LedgerFigures
}

export type LedgerMeasure =
  | 'signal_to_received'
  | 'received_to_order'
  | 'order_to_accepted'
  | 'accepted_to_fill'
  | 'sale_attempts'
  | 'sale_to_fill'
  | 'delay_percent'
  | 'entry_slippage_percent'
  | 'exit_slippage_percent'
  | 'spread_percent'
  | 'cost_percent'
  | 'result_percent'

/** What WATA's real trades lost between their signal and their fills (``GET /api/execution``). */
export interface ExecutionLedger {
  from: string
  to: string
  trades: LedgerTrade[]
  summary: { trades: number } & Record<LedgerMeasure, LedgerFigures>
  by_exit: LedgerGroup[]
  by_decided_on: LedgerGroup[]
  by_source: LedgerGroup[]
}

export interface LiveBreakdowns {
  by_confidence: NamedGroupStats[]
  by_source: NamedGroupStats[]
  by_open_price: NamedGroupStats[]
  by_signal_delay: NamedGroupStats[]
  by_worst: NamedGroupStats[]
  /** Price exits decided on Saxo's quote or on the index between its quotes (index_between_quotes); absent before v0.76.0. */
  by_decided_on?: NamedGroupStats[]
}

/** A period of the Telegram report (a day, a week, a month...), as message_helper computes it. */
export interface TradeSummary {
  trade_count: number
  wins: number
  losses: number
  break_even: number
  win_rate: number
  net_profit: number
  /** Null when the period has no losing trade (the factor is infinite). */
  profit_factor: number | null
  max_drawdown: number
  compounded_percent: number
  avg_trade: number
  avg_win: number | null
  avg_loss: number | null
  best_trade: number
  worst_trade: number
}

export interface MilestoneProjection {
  milestone: number
  date: string
  periods_needed: number
  within_horizon: boolean
}

export interface BalancePoint {
  date_day: string
  total_value: number
  recorded_at: string | null
}

export interface Report {
  report_date: string
  has_trade_history: boolean
  streak: { current_streak: number; best_streak: number; last_win_date: string | null }
  daily_summary: TradeSummary
  by_direction: { long: TradeSummary; short: TradeSummary }
  cumulative: Record<string, TradeSummary & { days: number; start_date: string; end_date: string }>
  last_10_weeks: (TradeSummary & { week_start: string; week_label: string })[]
  last_12_months: (TradeSummary & { month_start: string; month_label: string; year: number })[]
  last_5_years: (TradeSummary & { year: number })[]
  averages: { weekly_percent: number; monthly_percent: number; yearly_percent: number }
  milestones: { weekly: MilestoneProjection[]; monthly: MilestoneProjection[] }
  current_balance: number | null
  balance_recorded_on: string | null
  balance_history: BalancePoint[]
}

export interface WatchlistItem {
  indice: string
  direction: string
  available: boolean
  description?: string | null
  symbol?: string | null
  currency?: string | null
  latest_bid?: number | null
  latest_ask?: number | null
  price_updated_at?: string | null
  search_refreshed_at?: string | null
  stale?: boolean | null
}

export interface Watchlist {
  enabled: boolean
  items: WatchlistItem[]
  error?: string
}

export interface TimingEntry {
  timestamp: string | null
  action: string | null
  confidence: number | null
  position_scale: number | null
  steps: Record<string, number>
  total_ms: number | null
}

export interface ExecutionTimings {
  steps: string[]
  entries: TimingEntry[]
  summary: {
    trade_count: number
    median_total_ms: number | null
    p90_total_ms: number | null
    slowest_total_ms: number | null
  }
}

export interface AuditEntry {
  at: string
  ip: string
  action: string
  detail: string
}

export interface ConfigBackup {
  name: string
  created_at: string
  size: number
}

export interface ConfigRestored {
  revision: string
  backup: string
  restored: string
  restart_required: boolean
  changes?: CatalogChange[]
  impact?: ConfigImpact
}

/** What the server announces on /api/events. */
export interface LiveEvent {
  type: string
  [key: string]: unknown
}

// ── credentials sealed in PostgreSQL (src/admin/routers/credentials.py) ──

export interface CredentialPart {
  key: string
  label: string
  secret: boolean
  /** What is expected, said when a value is refused. */
  expected: string
}

export interface CredentialCheck {
  role: string
  checked_at: string | null
  ok: boolean
  detail: string | null
}

export interface Credential {
  name: string
  label: string
  /** The services it is sealed for, which apply a change at their next start. */
  readers: string[]
  parts: CredentialPart[]
  /** Made by WATA (a token): rotated, never typed. */
  generated: boolean
  /** Kept by signing in from its page (LuxAlgo's account): never typed. */
  signed_in?: boolean
  old_place: string
  /** database; old place (read there until it has its row); missing; unknown (in another container's .env, maybe). */
  where: 'database' | 'old place' | 'missing' | 'unknown'
  public: Record<string, string>
  fingerprint: string | null
  set_at: string | null
  set_by: string | null
  checks: CredentialCheck[]
  /** How long the token before a rotation is still accepted. */
  grace_seconds: number | null
}

export interface Credentials {
  /** Why nothing can be sealed here (no keys), or null. */
  keys: string | null
  items: Credential[]
}

export interface CredentialSaved {
  name: string
  fingerprint: string | null
  services: string[]
  previous_accepted_seconds?: number | null
}

// ── WATA's containers and their restarts (src/admin/routers/services.py) ──

/** The saved changes a service does not run with: the keys it reads, or the file changed on the server. */
export interface ServicePending {
  paths: string[]
  outside: boolean
}

export interface ServiceLastRestart {
  requested_at: string
  done_at: string
  ok: boolean
  detail: string | null
}

export interface WataService {
  id: string
  name: string
  trading_path: boolean
  // What Docker says of its container, through the control service; null without it.
  container: string | null
  /** running, exited, restarting... or absent: not created, its compose profile off. */
  state: string | null
  running: boolean | null
  started_at: string | null
  finished_at: string | null
  exit_code: number | null
  oom_killed: boolean | null
  restart_count: number | null
  image: string | null
  restarting: boolean | null
  last_restart: ServiceLastRestart | null
  pending: ServicePending
  /** What holds its restart back now; null when nothing does. */
  refusal: string | null
  /** What a restart costs it. */
  cost: string
}

export type RestartStepState = 'waiting' | 'restarting' | 'starting' | 'ready' | 'failed' | 'held' | 'skipped'

export interface RestartStep {
  service: string
  state: RestartStepState
  detail: string | null
  started_at?: string
}

export interface RestartPlan {
  services: string[]
  forced: boolean
  by: string | null
  started_at: string
  steps: RestartStep[]
  done: boolean
  /** Each service's name, by its id. */
  names?: Record<string, string>
}

export interface ServicesState {
  /** Whether the control service answers: without it, nothing is restarted from here. */
  available: boolean
  error: string | null
  /** Whether each service's start is known; otherwise the changes are counted from the admin's own start. */
  starts_known: boolean
  actions_enabled: boolean
  services: WataService[]
  plan: RestartPlan | null
}

// ── releases, container by container (src/release/, src/admin/release.py) ──

/** What runs where, in short: the session's, for the top bar. */
export interface ReleaseSummary {
  newest: string | null
  /** Each container's release, by its name (trader1...). */
  containers: Record<string, string>
  /** The containers that wait for the newest release. */
  waiting: string[]
  applying: boolean
}

/**
 * unchanged: nothing it runs differs; change: its code, libraries, compose definition or image settings do;
 * optional: only Python, Node or the system's packages; infrastructure: Traefik, PostgreSQL or RabbitMQ changed;
 * absent: its profile is on and it has no container.
 */
export type ReleaseKind = 'unchanged' | 'change' | 'optional' | 'infrastructure' | 'absent'

export interface ReleaseLibraryChange {
  name: string
  from: string | null
  to: string | null
}

export interface ReleaseReasons {
  /** The files of its code that differ. */
  code?: string[]
  libraries?: ReleaseLibraryChange[]
  /** The keys of its compose definition that differ. */
  compose?: string[]
  image?: string
  unknown?: string
  /** Python, Node or the system's packages alone: optional. */
  platform?: string
}

export interface ReleaseContainer {
  container: string
  role: string
  kind: ReleaseKind
  /** now: may go now; pending: held back, or waits with its group; skip: nothing to apply. */
  when: 'now' | 'pending' | 'skip'
  /** The release its image is. */
  version: string | null
  target: string | null
  reasons: ReleaseReasons
  /** What held it back when watadeploy last looked. */
  held: string | null
  /** Containers changing because of the same file move together. */
  group: number | null
  held_with: string[]
  image: string | null
  said: string
}

export type ReleaseStepState =
  | 'waiting'
  | 'recreating'
  | 'starting'
  | 'ready'
  | 'not_ready'
  | 'failed'
  | 'rolled_back'
  | 'held'
  | 'skipped'

export interface ReleaseStep {
  container: string
  role: string
  before: string | null
  after: string
  state: ReleaseStepState
  detail: string | null
  started_at: string | null
}

export interface ReleaseApply {
  id: string
  kind: 'apply' | 'rollback' | 'full'
  by: string
  force: boolean
  version: string
  request: string | null
  started_at: string
  finished_at?: string
  steps: ReleaseStep[]
  done: boolean
  error?: string
}

export interface ReleaseRequestState {
  id: string
  state: 'accepted' | 'refused' | 'done'
  detail?: string
  at: string
}

export interface ReleaseConfigImage {
  image: string
  version: string | null
  containers: string[]
  accepted: boolean
  detail: string
}

/** What watadeploy wrote (/app/wata/release/status/status.json), as the admin reads it. */
export interface ReleaseStatusFile {
  newest?: string
  installed?: string[]
  containers?: ReleaseContainer[]
  planned_at?: string
  applying?: ReleaseApply | null
  last?: ReleaseApply | null
  requests?: ReleaseRequestState[]
  config?: { at: string; images: ReleaseConfigImage[] }
  error?: string
}

export interface ReleaseState {
  available: boolean
  error: string | null
  actions_enabled: boolean
  status: ReleaseStatusFile
  /** What holds each waiting container back now, as the admin sees it (watadeploy reads it again). */
  held: Record<string, string>
  applying: ReleaseApply | null
}

export interface ReleaseRequest {
  id: string
  version: string
  containers: string[]
  force: boolean
  asked_by: string
  asked_at: string
}

// ── stored prices (src/admin/routers/data.py) ──

export type DataProviderId = 'saxo' | 'dukascopy' | 'capital'

/**
 * An instrument whose prices WATA keeps, as every answer about its prices
 * describes it. `ref` ("saxo/12", "dukascopy/us100") is what identifies it;
 * `id` and `uic` are the recorder's and Saxo's, absent from a Dukascopy history.
 */
export interface PriceInstrument {
  provider: DataProviderId
  key: string
  ref: string
  id: number | null
  uic: number | null
  asset_type: string
  symbol: string | null
  description: string | null
  currency: string | null
  role: 'turbo' | 'underlying'
  indice: string | null
  underlying_uic: number | null
  direction: string | null
  /** Knock-out level of a turbo. */
  barrier: number | null
  issuer: string | null
  /**
   * In the list of a period only: the quote of its last bar there (`last_t` is
   * the start of that bar, epoch seconds), and what Saxo counted as traded in
   * the period (null: no volume was recorded for it).
   */
  last_t?: number | null
  last_bid?: number | null
  last_ask?: number | null
  volume?: number | null
}

/**
 * One bar, as the server sends it: start of the bucket (epoch seconds, UTC),
 * open/high/low/close of the bid, the same of the ask (null when the
 * instrument has none), and the number of quote changes received.
 */
export type PriceBarRow = [
  t: number,
  bidOpen: number,
  bidHigh: number,
  bidLow: number,
  bidClose: number,
  askOpen: number | null,
  askHigh: number | null,
  askLow: number | null,
  askClose: number | null,
  updates: number,
]

export interface PriceBars {
  instrument: PriceInstrument
  from: string
  to: string
  timezone: string
  /** Length of a bar, in seconds. */
  interval: number
  columns: string[]
  bars: PriceBarRow[]
  /**
   * The start of the last ten-second bar these bars hold (Capital.com): a live
   * chart adds only what follows it. Null for the other providers.
   */
  through?: number | null
}

/**
 * One range bar, as the server sends it: the time the chart is given for it (epoch
 * seconds, UTC, never twice the same: a place on the axis, not a time to show),
 * open, high, low, close, when it really began and ended (to the ten seconds),
 * whether it reached its range, whether it is the first after a pause in the data,
 * the index at its end (under a turbo), and its quote changes (what stands for volume).
 */
export type PriceRangeRow = [
  t: number,
  open: number,
  high: number,
  low: number,
  close: number,
  began: number,
  ended: number,
  complete: boolean,
  afterPause: boolean,
  index: number | null,
  volume?: number | null,
]

export interface PriceRangeBars {
  instrument: PriceInstrument
  /** The index whose level comes with each bar. */
  under: PriceInstrument | null
  from: string
  to: string
  timezone: string
  side: 'bid' | 'ask'
  /** One step of these prices: what "1R" is. */
  tick: number
  decimals: number
  /** The range of a bar in ticks (TradingView's R) and as a price move. */
  ticks: number
  size: number
  /** The range was chosen by the server for the period. */
  auto: boolean
  /** Asked for the newest bars: the period's last day alone made more than are given, its newest are. */
  cut?: boolean
  columns: string[]
  bars: PriceRangeRow[]
}

export interface PriceGap {
  start: string
  end: string
  seconds: number
  /** "down": the recorder was not running. "silent": it was, and no quote was arriving. */
  reason: 'down' | 'silent'
}

/** A time one instrument had no quote while the recorder was receiving others. */
export interface PriceStretch {
  start: string
  end: string
  seconds: number
  /**
   * "unquoted": between two of its bars of the same day. "stopped": after its
   * last bar of a day, while other turbos of its indice were still quoted.
   * "frozen": its bars written, Saxo sending nothing for it (its last quote
   * again), two minutes or more.
   */
  reason: 'unquoted' | 'stopped' | 'frozen'
}

/** What was recorded of one instrument in a period, and what is missing from it. */
export interface InstrumentAvailability {
  bars: number
  /** Quote changes received over the period. */
  updates: number
  first_bar: string
  last_bar: string
  quoted_seconds: number
  /** All the time it had no quote and could have had one: its holes, and what followed a stop. */
  missing_seconds: number
  /** Holes between two of its bars of a day: how many, and how long in all. */
  holes: number
  hole_seconds: number
  /** When it stopped being quoted for the rest of a day, for each day it did. */
  stops: string[]
  /** The longest twenty stretches of both kinds, in time order, of `stretch_count` in all. */
  stretches: PriceStretch[]
  stretch_count: number
  /** When a turbo stopped being quoted with a bid fallen to almost nothing: taken for a knock-out, not a fault. */
  knocked_out_at: string | null
  without_ask: number
  delayed_minutes: number
  /** Its quote frozen (bars written, nothing from Saxo) two minutes or more: how often, how long, the longest twenty in time order. */
  frozen: number
  frozen_seconds: number
  frozen_stretches: PriceStretch[]
  /** What flags the instrument: holes in its day, no more quote for the rest of one, its quote frozen. */
  issues: ('holes' | 'stopped' | 'frozen')[]
}

export interface PriceAvailability {
  from: string
  to: string
  timezone: string
  /** The longest period it is worked out for, in days. */
  max_days: number
  /** By instrument id; null when the period is longer than `max_days`. */
  items: Record<string, InstrumentAvailability> | null
}

export interface PriceContext {
  instrument: PriceInstrument
  trades: Position[]
  signals: JournalEntry[]
  /** null when the period is too long for the gaps to be worked out, or nothing recorded it (Dukascopy). */
  gaps: PriceGap[] | null
  /** What Saxo counted as traded in the period; null when it was not recorded. */
  volume: number | null
}

export type AssetStatus = 'recording' | 'ended' | 'downloaded'
export type AssetSeen = 'all' | '30d' | '7d' | 'today'

/** An asset of the Data pages: an instrument, its first and last bar, and what became of it. */
export interface DataAsset extends PriceInstrument {
  first_t: number | null
  last_t: number | null
  last_bid: number | null
  last_ask: number | null
  status: AssetStatus
  /** When the recorder first and last named it (Saxo). */
  first_seen_at?: string | null
  last_seen_at?: string | null
  /** Days of bars fetched (Dukascopy). */
  days?: number
  /**
   * The days of its first and last files (Dukascopy): days of UTC, as they
   * are fetched. East of UTC, the last hours of the last one fall on the next
   * day, which is not the day to open it on.
   */
  first_day?: string
  last_day?: string
  /** Capital.com's name of the instrument (Capital.com). */
  epic?: string
  instrument_type?: string | null
  decimals?: number | null
  /**
   * One step of its price, what a range of R<ticks> is counted in: it is the
   * asset's own (0.1 on Capital.com's US100, 0.001 on Dukascopy's). Null
   * while nothing says it (a Saxo instrument not yet quoted).
   */
  tick?: number | null
}

export interface DataAssets {
  timezone: string
  seen: AssetSeen
  items: DataAsset[]
  /** More than `max` recorded instruments: the oldest are left out. */
  truncated: boolean
  max: number
  /** Why the assets recorded from Saxo are missing (the database is down). */
  saxo_error: string | null
}

export interface SaxoRecording {
  first_seen_at: string | null
  last_seen_at: string | null
  retention_months: number | null
  record_volume: boolean | null
  refresh_interval_seconds: number | null
}

export interface HistoryRecording {
  symbol: string | null
  label: string
  /** Still one of the instruments that can be fetched. */
  fetchable: boolean
  days: number
  first_file: string | null
  last_file: string | null
  bytes: number
  location: string
  source: string
  price_scale: number
}

/** The longest period, in days, each view of an asset is worked out for. */
export interface AssetLimits {
  chart: number
  range: number
  statistics: number
  availability: number
  gaps: number
}

/** How late quotes arrived over the last minute, in milliseconds: Capital.com's time of a quote to the feed's receipt. */
export interface CapitalDelays {
  p50: number | null
  p95: number | null
  max: number | null
  count: number
}

/** The day files written for backtests, of one label. */
export interface CapitalDayFiles {
  label: string
  days: number
  first_day: string | null
  last_day: string | null
  bytes: number
  location: string
}

/** Every quote the feed received, kept by label: the days finished and the one being written. */
export interface CapitalQuoteFiles extends CapitalDayFiles {
  /** The day being written now, none when nothing is. */
  writing: string | null
}

/** What the feed's writer of quote files did (the feed's own figures). */
export interface CapitalQuoteFilesFigures {
  enabled: boolean
  written_today?: number
  pending_bytes?: number
  dropped?: number
  late?: number
  failed?: number
  last_finished?: string | null
  last_write_at?: string | null
  locked_out?: boolean
  error?: string | null
}

export interface CapitalRecording {
  epic: string
  label: string
  environment: string | null
  feed_state: string | null
  feed_detail: string | null
  feed_updated_at: string | null
  market: 'open' | 'closed' | 'unknown' | null
  next_opening: string | null
  /** As Capital.com gives them: {mon: ["00:00 - 21:59", ...], zone: "UTC"}. */
  opening_hours: Record<string, string[] | string> | null
  first_seen_at: string | null
  last_seen_at: string | null
  quotes_per_minute: number | null
  delay_ms: CapitalDelays | null
  minute_volume: boolean | null
  retention_months: number | null
  day_files: CapitalDayFiles
  /** The chart of a day still going follows the stream. */
  live: boolean
}

export interface AssetDetails {
  asset: DataAsset
  timezone: string
  /** The first and last days of the trading timezone with a bar. */
  first_day: string
  last_day: string
  /** Under a turbo, the index of its indice recorded in the period asked. */
  index: PriceInstrument | null
  recording: SaxoRecording | HistoryRecording | CapitalRecording
  max_days: AssetLimits
}

export interface AssetDayStatistics {
  day: string
  first: string
  last: string
  bars: number
  updates: number
  open: number
  high: number
  low: number
  close: number
  change: number
  change_percent: number | null
  range: number
  range_percent: number | null
  spread_average: number | null
  spread_widest: number | null
  without_ask: number
  /** How long the day was trading time, and the share of it with a bar. */
  trading_seconds: number
  covered: number | null
  volume: number | null
}

export interface AssetSpreadSlot {
  /** Start of the slot, HH:MM in the trading timezone. */
  slot: string
  bars: number
  spread_average: number | null
  spread_widest: number | null
  without_ask: number
}

export interface AssetStatistics {
  instrument: PriceInstrument
  from: string
  to: string
  timezone: string
  /** False for an instrument quoted with one price, which has no spread to speak of. */
  spread: boolean
  days: AssetDayStatistics[]
  spread_by_time: AssetSpreadSlot[]
}

export interface CatalogEntry {
  id: string
  name: string
  kind: 'live' | 'download'
  available: boolean
  description: string
}

export interface DataProvider extends CatalogEntry {
  id: DataProviderId
  status: ServiceStatus
  detail: string
  enabled: boolean
  /** Switched on or holding data: listed, rather than offered to be added. */
  active: boolean
  /** null: not known (the database is down). */
  assets: number | null
  first_t: number | null
  last_t: number | null
  /**
   * The days its data covers: those of its bars for a stream, those of its
   * files (days of UTC) for a downloaded history.
   */
  first_day: string | null
  last_day: string | null
  /** Its settings can be changed from the interface. */
  configurable: boolean
  /** The recorder's last line of coverage (Saxo). */
  heartbeat?: { ts: string; feed_ok: boolean; instruments: number; bars: number } | null
  /** The downloads (Dukascopy). */
  fetch?: PriceFetchStatus | null
  keep?: PriceKeepStatus | null
  /** What the Capital.com feed last wrote of itself; null when it never ran. */
  feed?: CapitalFeedState | null
}

export interface CapitalFeedInstrument {
  epic: string
  label: string
  name: string | null
  market: 'open' | 'closed' | 'unknown'
  status: string | null
  last_quote_at: string | null
  next_opening: string | null
  subscription: string | null
}

export interface CapitalFeedState {
  updated_at: string
  started_at: string
  version: string | null
  environment: string | null
  /** streaming, market_closed, connecting, starting, refused, database, no_credentials, disabled, invalid_config. */
  state: string
  detail: string | null
  figures: {
    instruments?: CapitalFeedInstrument[]
    quotes_per_minute?: number
    delay_ms?: CapitalDelays
    stream?: { connected: boolean; since: string | null; connections: number; last_error: string | null }
    live?: { sent: number; dropped: number; failing: boolean; last_error: string | null }
    minutes?: { enabled: boolean; last: string | null; error: string | null }
    day_files?: { enabled: boolean; written: number; last: string | null }
    quote_files?: CapitalQuoteFilesFigures
    pending_buckets?: number
    dropped_buckets?: number
    last_bar_at?: string | null
  }
}

export interface CapitalInstrumentSetting {
  epic: string
  label: string
}

/** The settings of the Capital.com feed (trade.config.capital_feed). */
export interface CapitalSettings {
  enabled: boolean
  environment: string
  instruments: CapitalInstrumentSetting[]
  minute_volume: boolean
  day_files: boolean
  retention_months: number
  /** Day files older than this many days are removed; 0 keeps them all. */
  day_files_retention_days: number
  /** Every quote received, a file a day (capital/quotes). */
  quote_files: boolean
  /** Quote files older than this many days are removed; 0 keeps them all. */
  quote_files_retention_days: number
  alert_after_seconds: number
}

export interface CapitalProviderDetails extends DataProvider {
  settings: CapitalSettings
  gaps_today: PriceGap[] | null
  day_files: CapitalDayFiles[]
  /** Absent from an admin of before v0.92.0. */
  quote_files?: CapitalQuoteFiles[]
  /** The names of the variables of .env the login is given in: never anything of their values. */
  credential_variables: string[]
  restart_required: boolean
}

export interface CapitalConfig {
  section: JsonObject | null
  defaults: CapitalSettings
  environments: string[]
  indices: string[]
  revision: string
  editable: boolean
}

/** Capital.com's own volume of the minutes of a period, added up by interval. */
export interface CapitalVolume {
  instrument: PriceInstrument
  from: string
  to: string
  timezone: string
  interval: number
  columns: ['t', 'volume']
  volume: [t: number, volume: number | null][]
}

// ── the live stream of an asset (/api/data/assets/capital/<epic>/live) ──

/** Times of a message in milliseconds: quoted by Capital.com (t), received by the feed (rx), sent by the admin (sx). */
export interface LiveQuoteMessage {
  type: 'quote'
  ref: string
  t: number | null
  rx: number
  sx?: number
  bid: number
  ask: number
  /** The ten seconds the quote is part of, as recorded bars are. */
  bar: PriceBarRow | null
}

export interface LiveBarMessage {
  type: 'bar'
  ref: string
  bar: PriceBarRow
  sx?: number
}

export interface LiveStateMessage {
  type: 'state'
  ref: string
  market?: 'open' | 'closed'
  status?: string
  sx?: number
}

export interface LiveSnapshot {
  server_ms: number
  live: boolean
  detail: string | null
  quote: LiveQuoteMessage | null
  state: LiveStateMessage | null
}

export interface DataProviders {
  items: DataProvider[]
  catalog: CatalogEntry[]
  timezone: string
}

export interface RecorderInstrument {
  label: string
  uic: number
  asset_type: string
}

/** The settings of the price recorder (trade.config.price_recorder). */
export interface RecorderSettings {
  enabled: boolean
  record_volume: boolean
  max_instruments: number
  refresh_interval_seconds: number
  refresh_rate_ms: number
  retention_months: number
  alert_after_seconds: number
  instruments: RecorderInstrument[]
}

export interface SaxoProviderDetails extends DataProvider {
  settings: RecorderSettings
  /** What the recorder missed today in trading hours; null when it cannot be read. */
  gaps_today: PriceGap[] | null
  restart_required: boolean
}

export interface HistoryInstrument {
  symbol: string
  label: string
  name: string
  currency: string
  /** The Nasdaq history kept up to date: it cannot be removed. */
  built_in: boolean
  days: number
  first_day: string | null
  last_day: string | null
  bytes: number
}

export interface HistoryOffer {
  symbol: string
  label: string
  name: string
  currency: string
}

export interface DukascopyProviderDetails extends DataProvider {
  instruments: HistoryInstrument[]
  offered: HistoryOffer[]
  storage: HistoryStorage | null
  source: string
}

/** The recorder's section as it is on disk, and what its dialog needs. */
export interface RecorderConfig {
  section: JsonObject
  defaults: RecorderSettings
  /** What an index can be at Saxo, offered for an extra instrument. */
  asset_types: string[]
  /** The indices signals may name: an extra instrument labelled like one replaces its index. */
  indices: string[]
  revision: string
  editable: boolean
}

// ── backtests on the recorded turbos (src/admin/routers/backtests.py, src/backtest) ──

export type BacktestState = 'queued' | 'running' | 'done' | 'failed' | 'cancelled' | 'interrupted'
/** What became of a signal: a position bought, refused by a rule, failed as the trader fails, nothing recorded to trade on... */
export type BacktestFate = 'executed' | 'refused' | 'failed' | 'unpriced' | 'closed' | 'ignored' | 'not_a_signal'
export type BacktestDayStatus = 'tested' | 'no_recorded_turbos' | 'no_strategy_bars' | 'closed'
export type BacktestValue = string | number | boolean

/** A setting of a run that differs from WATA's now (src/admin/run_to_live.py). */
export interface RunSettingDifference {
  setting: string
  label: string
  unit: string
  group: string
  /** WATA's value now, and the run's: a list for the releases the window is kept around. */
  before: BacktestValue | string[]
  after: BacktestValue | string[]
  /** Changed by the run itself; otherwise WATA's on the day it was asked, changed since. */
  own: boolean
  paths: string[]
  apply: boolean
  why_not: string | null
  note: string | null
}

export interface RunToLive {
  run: { id: string; name: string }
  revision: string
  differences: RunSettingDifference[]
  /** What the run changed that only a backtest has (its capital, its fills): nothing to apply. */
  backtest_only: { setting: string; label: string; unit: string; value: BacktestValue }[]
}
export type BacktestProvider = 'capital' | 'dukascopy' | 'saxo'

/** A setting a run may change, with its value in the live configuration. */
export interface BacktestField {
  name: string
  group: string
  kind: 'number' | 'integer' | 'boolean' | 'time' | 'choice'
  label: string
  least: number | null
  most: number | null
  choices: string[]
  unit: string
  /** Where the trading services read it; empty for the backtest's own. */
  source: string
  value: BacktestValue
}

export interface BacktestOptions {
  fields: BacktestField[]
  groups: string[]
  timezone: string
  indices: string[]
  /** The account a run starts with: the last daily report's value when there is one. */
  /** The account a run starts with (1,000 € unless it says another), and the live one, null when not known. */
  capital: { value: number; balance: number | null }
  signal_delay: { pine: number; journal: number }
  fixed: {
    time_periods: { start_minute: number; end_minute: number; scale_percent: number; label: string }[]
    confidence_bands: { least: number; below: number; scale_percent: number; label: string }[]
    default_confidence: number
    closed_dates: number
  }
  baseline: { repetitions: number; most: number; seed: number }
  sweep: { axes: number; cells: number; values: number; input_sets: number; held_out: number; least: number; most: number }
  limits: { period_days: number; queued: number; name_length: number; tags: number; tag_length: number; modelled_period_days?: number }
  /** Turbos made up from an index, once measured on the recorded ones. */
  turbo_model?: BacktestTurboMeasure | null
}

interface BacktestSpread {
  count: number
  median: number | null
  p90: number | null
}

/** What WATA's own orders took and cost (src/backtest/execution_calibration.py). */
export interface BacktestExecution {
  from: string
  to: string
  signals: number
  orders: number
  requests: number
  signal_delay_seconds: { from_signal: BacktestSpread; from_receipt: BacktestSpread }
  order_seconds: BacktestSpread
  /** Euros a turbo worse than the quote recorded when the order left. */
  slippage: Record<'buy' | 'sell' | 'all', BacktestSpread & { median_ticks: number | null }>
  /**
   * Euros a turbo worse than the quote a run prices the order at: Saxo's next one for a purchase and a sale sent
   * between two quotes (together ``orders``), the bid that decided it for an exit of the monitor sent on a quote
   * just received (in percent of it too). Absent from an admin of before v0.100.0.
   */
  slippage_at_fill?: Record<'buy' | 'sell' | 'exit' | 'orders', BacktestSpread & { median_ticks: number | null }> & { exit_percent: BacktestSpread }
  refusals: { share_percent: number | null; by_hour: { hour: number; requests: number; refused: number }[]; codes: Record<string, number> }
  suggested: Partial<Record<'signal_delay_seconds' | 'order_seconds' | 'slippage' | 'exit_slippage_percent', number>>
  /** Measures of a kind needed before a value is suggested. */
  least: number
}

/** A replay of the journal set beside WATA's real positions of the same signals (src/backtest/reconciliation.py). */
export interface BacktestReconciliationSummary {
  paired: number
  backtest_only: number
  live_only: number
  backtest_only_live_outcomes: Record<string, number>
  live_only_backtest_fates: Record<string, number>
  mean_result_difference: number | null
  median_result_difference: number | null
  correlation: number | null
  same_exit_percent: number | null
  same_turbo_percent: number | null
  median_entry_seconds: number | null
  /** Seconds the backtest sold after (positive) or before WATA, in the middle; absent from runs of before. */
  median_exit_seconds?: number | null
  /** How far the backtest's prices paid and got were from WATA's, in percent of WATA's, in the middle; absent from runs of before. */
  median_entry_price_percent?: number | null
  median_exit_price_percent?: number | null
  /** Compounded, as a run's results are (summed before v0.82.0). */
  backtest_total_percent: number | null
  real_total_percent: number | null
}

export interface BacktestReconciledPair {
  signal_uuid: string
  trade_id: number
  position_id: string
  day: string
  direction: 'long' | 'short'
  /** Seconds the backtest bought or sold after (positive) or before WATA. */
  entry_seconds: number | null
  exit_seconds: number | null
  same_turbo: boolean | null
  entry_price: { backtest: number | null; real: number | null }
  exit_price: { backtest: number | null; real: number | null }
  /** The backtest's price against WATA's, in percent of WATA's; absent from runs of before. */
  entry_price_percent?: number | null
  exit_price_percent?: number | null
  result: { backtest: number | null; real: number | null }
  exit: { backtest: string; real: string }
  same_exit: boolean
}

export interface BacktestReconciliation {
  summary: BacktestReconciliationSummary
  pairs: BacktestReconciledPair[]
  backtest_only: { trade_id: number; signal_uuid: string | null; live_outcome: string | null }[]
  live_only: { signal_uuid: string; position_id: string; backtest_fate: string }[]
}

/** A shadow rule's day traded on paper (src/admin/paper.py). */
export interface BacktestPaperDay {
  day: string
  /** None for a day of the signals received without an entry signal ('no_entry'). */
  run_id: string | null
  state: BacktestState | 'no_entry'
  day_percent: number | null
  trades: number | null
  /**
   * Its run made with other backtest code than the server's (stale, as a run's page says): paper trading makes it
   * again once the market is closed. None while it is not done or when its run names no code; absent before v0.59.0.
   */
  stale?: boolean | null
  /** The version of WATA its run was made with; absent before v0.59.0. */
  made_with?: string | null
}

/** What a paper run is: one day, or the report of the days since it began. */
export type BacktestPaperRun = { rule: string; day: string; report?: undefined } | { rule: string; report: true; day?: undefined }

/** The newest finished report of a rule (or of the signals received): one run of its days since it began. */
export interface BacktestPaperReport {
  run_id: string
  from: string
  to: string
  made_at: string | null
  signals: number | null
  /** The versions of the rule's script that raised its signals. */
  versions: number[]
  headline: BacktestHeadline | null
}

/** A newer report than the one shown: waiting its turn, running, or one that did not finish. */
export interface BacktestPaperNextReport {
  run_id: string
  from: string
  to: string
  state: BacktestState
  error: string | null
  /** Its place in line, while it waits. */
  position: number | null
}

/** What paper trading keeps of a rule, or of the signals received. */
export interface BacktestPaperEntry {
  days: BacktestPaperDay[]
  reference: BacktestPaperReference | null
  /** Absent before v0.53.0. */
  report?: BacktestPaperReport | null
  next_report?: BacktestPaperNextReport | null
}

/** The run a rule's paper trades, or the live trades, are judged against (Edge Watch). */
export interface BacktestPaperReference {
  run_id: string
  name: string | null
  done: boolean
  /** Its tested days, the first and the last: Edge Watch judges the trades after its last day. */
  days: number
  first_day: string | null
  last_day: string | null
  /** Made with other backtest code than the server's. */
  stale: boolean | null
  made_with: string | null
}

export interface BacktestPaper {
  rules: Record<string, BacktestPaperEntry>
  /** The signals WATA received, traded on paper under the live settings; absent before v0.49.0. */
  live?: BacktestPaperEntry | null
}

/** A finished day of the live settings: WATA's real result and the paper one, each against the live reference. */
export interface LivePaperDay {
  day: string
  real_percent: number | null
  paper_percent: number | null
  /** The paper run's state; 'no_entry' when no entry signal came that day. */
  paper_state: BacktestState | 'no_entry' | null
  paper_run_id: string | null
  paper_trades: number | null
  /** Its paper run made with older backtest code, made again once the market is closed; absent before v0.59.0. */
  paper_stale?: boolean | null
  /** The version of WATA its paper run was made with; absent before v0.59.0. */
  paper_made_with?: string | null
  /** Both results are what the account did, orders being sized to the day's loss; absent when they count each trade as the whole stake. */
  on_account?: boolean
}

export interface LivePaper {
  days: LivePaperDay[]
  reference: BacktestPaperReference | null
  /** Their report since their first day on paper; absent before v0.53.0. */
  report?: BacktestPaperReport | null
  next_report?: BacktestPaperNextReport | null
}

/** What Edge Watch says of a track's trades against its reference (src/admin/edge_watch.py). */
export type EdgeVerdict =
  | 'too_early'
  | 'no_model'
  | 'no_edge_over_random'
  | 'broken'
  | 'watch'
  | 'better_than_expected'
  | 'as_expected'

/** A part of what a rule runs, as a backtest is compared with it. */
export type RulePart = 'script' | 'libraries' | 'chart' | 'alerts' | 'history' | 'inputs'

/** A track judged: the live trades ('real'), or paper trades ('paper'). */
export interface EdgeTrack {
  verdict: EdgeVerdict
  reasons: string[]
  n: number
  /** The trades' results compounded, in percent. */
  cumulative: number
  /** The share of the reference's paths at or below the result after n trades, in percent; null past the cone. */
  rank: number | null
  /** 'at_most': as rare as the cone's outer level or rarer; 'at_least' the other way. */
  rank_bound?: 'at_most' | 'at_least' | null
  /** The deepest fall from a peak so far, in percent (0 or less), and the share of paths that fell as deep. */
  drawdown: number
  drawdown_rank: number | null
  streak: number
  /** The share of paths that lost as many trades in a row or more. */
  streak_rank: number | null
  cusum: number | null
  h: number | null
  /** The trade at which the test passed its threshold: broken. */
  alarm_at: number | null
  /** The trades the test reads (the live test restarts when entries are resumed). */
  tested?: number
  trades_to_tell: number | null
  progress: number | null
  past_horizon?: boolean
  run_id?: string | null
  settings_differ: string[]
  /** The parts of the rule that its reference was not made with (a script changed since); absent when there are none. */
  rule_differs?: RulePart[]
  sample?: 'too_few' | 'few' | 'fair' | null
  stale_days?: string[]
  /** A real track's: the day its trades are judged from (a live rule's: no earlier than when it went live). */
  since?: string
  /** A real track's: the moment its trades are judged from. */
  started_at?: string
  test_since?: string
  /** Whole only: each trade's result and the compounded result after it. */
  path?: { n: number; at: string; result: number; cumulative: number }[]
}

/** How far a reference's paths went, after each number of trades of its grid, at each level. */
export interface EdgeCone {
  levels: number[]
  n: number[]
  cumulative: number[][]
  drawdown: number[][]
  streak_at_least: number[][]
}

export interface EdgeModel {
  usable: boolean
  why_not: string | null
  reference: {
    days: number
    trades: number
    per_day: number
    mean: number
    sd: number
    t: number | null
    sample: 'too_few' | 'few' | 'fair'
    clip?: [number, number]
    mean_clipped?: number
    random_mean?: number | null
    h1?: 'random' | 'zero'
    h1_mean?: number
    edge_over_random?: number
  }
  test: {
    alpha: number
    h: number
    trades_to_tell: number | null
    detect: { median: number | null; p80: number | null; within_horizon: number | null; followed: number }
  } | null
  horizon?: number
}

/** An owner Edge Watch judges: the live trades ('live') or a signal rule on paper. */
export interface EdgeOwner {
  owner: string
  name: string | null
  mode: string | null
  reference: BacktestPaperReference | null
  /** The day its trades are judged from: the day after its reference's last day. */
  since: string | null
  model: EdgeModel | null
  verdict: EdgeVerdict
  /** The track its verdict is of. */
  main: 'real' | 'paper'
  tracks: Partial<Record<'real' | 'paper', EdgeTrack>>
  /** Whole only. */
  cone?: EdgeCone | null
  guard?: { on: boolean; least_trades: number }
  judged_at?: string
}

export interface EdgeWatchList {
  live: EdgeOwner | null
  rules: Record<string, EdgeOwner>
  /** The live rules with no reference of their own: their real trades stay among the live trades'. */
  unwatched?: { id: string; name: string | null }[]
  judged_at: string
  guard: { on: boolean; least_trades: number }
}

/** Recorded by WATA, or made up from an index (src/backtest/turbo_model.py). */
export type BacktestTurbos = 'recorded' | 'modelled'

export interface BacktestTurboDirection {
  /** Euros of turbo per point of index. */
  factor: number
  /** Points between the level its price would be nothing at and its knock-out level. */
  offset: number
  /** Points between two levels. */
  spacing: number
  turbos: number
  bars: number
  r2: number | null
  error_eur: number | null
  error_percent: number | null
}

export interface BacktestTurboMeasure {
  made_at: string
  underlying: { provider: BacktestProvider; key: string; side: 'bid' | 'ask' }
  indice: string
  days: number
  first: string | null
  last: string | null
  few_days: boolean
  directions: Record<'long' | 'short', BacktestTurboDirection>
  quoting: { first_minute: number; last_minute: number } | null
  issuer: string | null
}

export interface BacktestTurboModel {
  state: 'idle' | 'running' | 'done' | 'failed' | 'interrupted'
  error: string | null
  asked: { from: string; to: string } | null
  finished_at: string | null
  measure: BacktestTurboMeasure | null
  /** The index the turbos are made up from. */
  underlying: string
  max_days: number
}

export interface BacktestAsset {
  provider: BacktestProvider
  key: string
}

/** The asset a run's days are drawn on, and its bars. */
export interface BacktestChart {
  asset: BacktestAsset
  side: 'bid' | 'ask'
  bars: TaRuleBars
}

export interface BacktestSweepAxis {
  kind: 'setting' | 'input'
  name: string
  values: BacktestValue[]
}

export type BacktestSourceBody =
  | {
      kind: 'pine'
      script: { id: string; version: number }
      asset: BacktestAsset
      side: 'bid' | 'ask'
      bars: TaRuleBars
      inputs: TaRuleInput[]
      alerts: { title: string; action: TaAlertAction }[]
      alert_calls: 'ignore' | 'message'
      confidence_plot: string | null
      from_rule?: { id: string; name: string } | null
    }
  | { kind: 'journal' }
  /** The signals a rule raised, as the TA engine journaled them: no script run again (paper trading). */
  | { kind: 'ta_signals'; rule: { id: string; name: string } }

/** What the form sends. */
export interface BacktestRequestBody {
  name?: string
  tags?: string[]
  from: string
  to: string
  indice: string
  source: BacktestSourceBody
  /** For a replay of the journal: the asset its days are drawn on. */
  chart?: BacktestChart
  changes: Record<string, BacktestValue>
  baseline?: { repetitions: number; seed: number } | null
  sweep?: { axes: BacktestSweepAxis[]; held_out: number; walk_forward?: BacktestWindows | null } | null
  turbos?: BacktestTurbos
}

/** A walk-forward's windows: so many days to choose a combination on, then so many to keep it. */
export interface BacktestWindows {
  train_days: number
  test_days: number
}

export interface BacktestCoverageDay {
  day: string
  /** Turbos of the indice the recorder kept bars of, by direction. */
  turbos: { long: number; short: number }
  first: string | null
  last: string | null
  recorded_minutes: number
  /** Ten-second bars of the asset (1 for a day of Dukascopy fetched); null when no asset was asked of. */
  asset_bars: number | null
  /** Entries WATA received that day; null unless asked of. */
  signals: number | null
}

export interface BacktestCoverage {
  days: BacktestCoverageDay[]
  /** False when the database could not be read: only the files are known. */
  database: boolean
  timezone: string
}

/** The rule a Pine run runs as: the fields of a signal rule. */
export interface BacktestRule {
  id: string
  name: string
  asset: BacktestAsset
  side: 'bid' | 'ask'
  bars: TaRuleBars
  script: TaPin
  libraries: (TaPin & { name: string })[]
  inputs: TaRuleInput[]
  alerts: { title: string; action: TaAlertAction }[]
  alert_calls: 'ignore' | 'message'
  confidence_plot: string | null
  indice: string
}

export interface BacktestStoredRequest {
  kind: 'run' | 'sweep'
  name: string
  tags: string[]
  from: string
  to: string
  indice: string
  source:
    | { kind: 'pine'; rule: BacktestRule; from_rule: { id: string; name: string } | null }
    | { kind: 'journal'; signals: number; entries: number }
    /** The versions of the rule's script that raised them; absent before v0.53.0, or when unknown. */
    | { kind: 'ta_signals'; signals: number; rule: { id: string; name: string }; versions?: number[] }
  chart: BacktestChart
  changes: Record<string, BacktestValue>
  baseline: { repetitions: number; seed: number } | null
  sweep: { axes: BacktestSweepAxis[]; held_out: number; walk_forward?: BacktestWindows | null; trials_before?: number } | null
  asked_at: string
  from_sweep?: { id: string; cell: number }
  /** A stress sweep: the run it made again with later and dearer fills. */
  stress_of?: string
  /** A fill-noise stress: the run it made again with each fill moved at random. */
  noise_of?: string
  /** A model check: the run on the recorded turbos it made again on made-up ones. */
  model_check_of?: string
  turbos?: BacktestTurbos
}

/** The same signals on recorded and on made-up turbos, their trades paired by signal (compare_trades, src/backtest/turbo_model.py). */
export interface BacktestModelCheck {
  recorded_trades: number
  modelled_trades: number
  paired: number
  /** Made up minus recorded, in points of a trade's result (%). */
  mean_difference_percent: number | null
  median_absolute_difference_percent: number | null
  correlation: number | null
  same_exit_percent: number | null
  median_entry_price: { recorded: number | null; modelled: number | null }
  recorded_total_percent: number | null
  modelled_total_percent: number | null
}

export interface BacktestStatus {
  state: BacktestState
  created_at?: string
  started_at?: string
  finished_at?: string
  error?: string | null
}

export interface BacktestHeadline {
  total_percent: number | null
  trades: number | null
  win_rate: number | null
  worst_drawdown: number | null
  sample: BacktestSample | null
  beaten: number | null
  days_tested: number | null
  profit_loss: number | null
  cells: number | null
  // What the list's verdict reads (verdict.ts), as a run's page reads it from the whole summary; absent from answers of before.
  /** The days of its figures. */
  days?: number | null
  /** How many runs at random entries it was set against. */
  repetitions?: number | null
  edge?: BacktestSummary['edge'] | null
  pbo?: Pick<BacktestPbo, 'probability'> | null
  deflated_sharpe?: Pick<BacktestDeflatedSharpe, 'probability' | 'trials'> | null
  /** A model check's: how many trades it paired with the recorded run's, and how alike their results were. */
  model_check?: Pick<BacktestModelCheck, 'paired' | 'correlation'> | null
  /** A sweep's grid with its totals alone. */
  grid?: BacktestSweepGrid | null
  rests_on?: BacktestRestsOn | null
}

/**
 * What a trade rested on beyond the recorded quotes (src/backtest/simulator.py ``FLAGS``): a hole met while held, a
 * sale that waited for Saxo to quote the turbo again, an order on a quote frozen past two minutes (priced from the
 * index or not), a knock-out (seen on the index, or guessed without it), a sale on a later day, a turbo never quoted
 * again while the run lasted.
 */
export type BacktestTradeFlag =
  | 'hole'
  | 'sold_after_hole'
  | 'frozen_quote'
  | 'index_priced'
  | 'knocked_out'
  | 'knock_out_guess'
  | 'carried'
  | 'unresolved'

/** What a run's result rests on beyond the recorded quotes (src/backtest/figures.py ``rests_on``); absent from runs of before. */
export interface BacktestRestsOn {
  trades: number
  /** Trades by flag, each counted once per trade. */
  flags: Partial<Record<BacktestTradeFlag, number>>
  /** The trades with a flag that changed how they were priced (every flag but ``hole``). */
  trades_priced_off_quotes: number
  /** Their share of the trades; null without a trade. */
  share_percent: number | null
  /** The entries Saxo would have refused, their cost more than the account held. */
  funds_refused: number
  /** The entries bought only once their order was sent again with fewer turbos (src/trade/funds_retry.py); absent from runs of before. */
  funds_retried?: number
  /** The days the recorder listened to less than 95 % of the trading hours. */
  partial_days: string[]
}

/** A combination's totals, as a sweep's verdict reads them. */
export type BacktestGridFigures = Pick<BacktestFigures, 'total_percent' | 'days'>

/** A sweep's grid as its verdict reads it: the list's (a run's headline), or the whole sweep (BacktestSweep). */
export interface BacktestSweepGrid {
  axes: BacktestSweepAxis[]
  cells: { values: BacktestValue[]; tuning: BacktestGridFigures | null; held_out: BacktestGridFigures | null; whole: BacktestGridFigures | null }[]
}

/** The runs being made again on today's code (src/admin/backtests.py, remaking). */
export interface BacktestRemaking {
  asked_at: string | null
  total: number
  /** Not asked yet: each waits until nothing else does. */
  waiting: number
  /** The runs that make them again, waiting or running. */
  under_way: string[]
  made: number
  failed: { run: string; error: string | null }[]
  stopped: number
}

/** What making every stale run again would ask. */
export interface BacktestRemakePreview {
  runs: number
  /** Of them, Claude's. */
  claude: number
  /** How long they took to make, together. */
  seconds: number
}

export type BacktestSample = 'too_few' | 'few' | 'fair'

export interface BacktestRunListed {
  id: string
  kind: 'run' | 'sweep'
  name: string
  tags: string[]
  /** Among the operator's favourites: the list's filter, a run page's button. */
  favourite?: boolean
  from: string
  to: string
  indice: string
  source: {
    kind: 'pine' | 'journal' | 'ta_signals'
    script: { id: string; version: number; name: string } | null
    from_rule: { id: string; name: string } | null
    signals: number | null
  }
  chart: BacktestChart
  changes: Record<string, BacktestValue>
  status: BacktestStatus
  headline: BacktestHeadline | null
  /** Its place in the queue, while it waits. */
  position: number | null
  /** Made by other code than the admin's: what it found may differ now. */
  stale?: boolean
  /** A stress sweep: the run it made again with later and dearer fills. */
  stress_of?: string | null
  /** A fill-noise stress: the run it made again with each fill moved at random. */
  noise_of?: string | null
  /** A model check: the run on the recorded turbos it made again on made-up ones. */
  model_check_of?: string | null
  turbos?: BacktestTurbos
  /** A paper run: a day, or the report of the days since it began, of the signals a rule raised or of those WATA received (rule "live"). */
  paper?: BacktestPaperRun | null
  /** Who asked for it through an agent ("claude"), and for which experiment of its journal; absent for the operator's. */
  made_by?: string | null
  /** Through what: an MCP token's name, or "agent:<conversation>" for the AI agent of these pages. */
  made_via?: string | null
  experiment?: string | null
  /** The run it makes again on today's code. */
  remade_from?: string | null
  /** The run that made it again on today's code, once that one was done. */
  remade_by?: string | null
  /** The runs of the same things but their days (src/admin/backtest_configurations.py); none for a paper run. */
  configuration?: string | null
  /** A configuration's nightly run, replaced by its next one; ``on``: its configuration is made again each evening still. */
  nightly?: { configuration: string; on: boolean } | null
  /** A forward check's run (src/admin/forward_checks.py): the candidate it judges on the days after it. Not judged itself. */
  forward_of?: string | null
  /** A run's twin without the day's caps: the run it decomposes. */
  decomposes?: string | null
  /** The same run on bars of another size: the run it was made from (internal/admin/barsizes). */
  sizes_of?: string | null
  /** The run made again with a rule put on or taken off, and which one (internal/admin/twins). */
  switched_of?: string | null
  switched?: SwitchedRule | null
  /** The rules it was made with that WATA does not trade by; absent without any. */
  own_rules?: OwnRule[]
  /** What it rests on that is a model and was not recorded; absent without any. */
  assumed?: AssumedModel[]
  forward?: { check: string } | null
  /**
   * A run made again with what a live rule's trades measured (src/admin/live_check_service.py): the run it was made
   * from, and the rule and values it was calibrated with. Not judged itself; absent before v0.98.0.
   */
  calibrated_of?: string | null
  calibrated?: { rule: string; values: LiveCheckValues } | null
  /** What the experiment journal adds to a run of one of its experiments (src/admin/run_research.py), once worked out. */
  research?: BacktestResearch | null
}

/** A run's figures corrected for the research that made it (src/admin/run_research.py). */
export interface BacktestResearch {
  version: number
  experiment: string
  /** When the journal wrote the run down: the trials of its family until then are counted. */
  at: string
  /** Its daily Sharpe ratio deflated by every trial of its family of ideas until it (none under 20 days). */
  family: {
    name: string
    trials: number
    days: number
    probability: number | null
    sharpe_daily: number | null
    expected_max_sharpe_daily: number | null
    spread: 'family' | 'chance'
    trial_curves: number
  }
  /** Its result with and without the days its experiment's idea came from; none when it named none. */
  motivated: {
    days: string[]
    in_run: number
    with_percent: number
    without_percent: number | null
    days_left: number
  } | null
}

// ── configurations: the runs of the same things but their days, each made again each evening once switched on ──

/** Why a run is kept when its configuration's next nightly run is done: what rests on it. */
export type BacktestKeptReason = 'favourite' | 'reference' | 'judged' | 'verdict'

/** A run of a configuration, as its row and its page list it. */
export interface BacktestConfigurationRun {
  id: string
  kind: 'run' | 'sweep'
  name: string
  from: string
  to: string
  state: BacktestState
  error: string | null
  created_at: string | null
  finished_at: string | null
  /** How long it took, once it ended. */
  seconds: number | null
  position: number | null
  total_percent: number | null
  trades: number | null
  days: number | null
  beaten: number | null
  profit_loss: number | null
  /** One of its configuration's nightly runs. */
  nightly: boolean
  kept: BacktestKeptReason[]
  /** A run made from another of the configuration: what it is of it. */
  derived: 'stress' | 'noise' | 'model_check' | 'forward' | 'calibrated' | null
  /** The run it was made from. */
  of: string | null
  remade_by: string | null
  remade_from: string | null
  stale?: boolean | null
  favourite: boolean
  made_by: string | null
  experiment: string | null
  tags: string[]
}

/** What the next nightly run waits for: the day's trading hours, the operator's runs, its own run, the next day. */
export type BacktestNightlyWait = 'market' | 'line' | 'under_way' | 'failed'

export interface BacktestNightly {
  on: boolean
  /** Its first day, the anchor of its window. */
  from: string
  /** When it was switched on. */
  since: string | null
  /** A line on Telegram once each nightly run ends. */
  telegram: boolean
  /** The days a nightly run covers at most: a year, held to the runs' longest period. */
  most_days: number
  last: {
    day: string
    run: string | null
    asked_at: string
    state: BacktestState | null
    error: string | null
    seconds: number | null
    by_hand: boolean
  } | null
  /** A run of it covers already the days one asked now would. */
  up_to_date: boolean
  next: { day: string; from: string; to: string; waits: BacktestNightlyWait | null }
}

export interface BacktestConfiguration {
  id: string
  /** What its runs share with those of other settings: "same strategy, other settings". */
  strategy: string
  name: string
  /** Named by the operator, rather than after its runs. */
  named: boolean
  kind: 'run' | 'sweep'
  indice: string
  turbos?: BacktestTurbos
  source: BacktestRunListed['source']
  chart: BacktestChart
  /** Its runs, newest first: the newest few in the list, every one on its page. */
  runs: BacktestConfigurationRun[]
  count: number
  /** What it shows: its newest finished run made by itself. */
  latest: BacktestRunListed | null
  /** The runs that judge that one (a stress, a model check), for its verdict. */
  judging: BacktestRunListed[]
  tags: string[]
  favourite: boolean
  /** The agents that made runs of it ("claude"); ``mine``: the operator made one. */
  made_by: string[]
  mine: boolean
  experiments: string[]
  /** Its runs that removing it takes: neither waiting, running nor a reference. */
  removable: string[]
  updated_at: string | null
  nightly: BacktestNightly | null
  why_no_nightly: string | null
  /** The settings it differs in from the configurations of its strategy, with its value. */
  distinct: { name: string; value: BacktestValue }[]
}

export interface BacktestConfigurations {
  items: BacktestConfiguration[]
  /** The newest day whose trading hours are over. */
  day: string
  market_open: boolean
  most_days: number
  /** Whether a Telegram bot is set; null when it cannot be told. */
  telegram: boolean | null
}

/** What a nightly run said once it ended: its run is replaced by the next, its figures stay. */
export interface BacktestNightlyLine {
  run: string
  name: string | null
  made_at: string | null
  from: string
  to: string
  days: number | null
  trades: number | null
  total_percent: number | null
  profit_loss: number | null
  beaten: number | null
  worst_drawdown: number | null
  win_rate: number | null
  seconds: number | null
  version: string | null
  by_hand: boolean
}

export interface BacktestConfigurationPage {
  configuration: BacktestConfiguration
  history: BacktestNightlyLine[]
  /** The configurations of the same strategy, each with the settings it differs in. */
  related: {
    id: string
    name: string
    count: number
    latest: BacktestRunListed | null
    differences: { name: string; here: BacktestValue; there: BacktestValue }[]
  }[]
  day: string
  market_open: boolean
  telegram: boolean | null
}

export interface BacktestConfigurationChange {
  /** null: named after its runs again. */
  name?: string | null
  nightly?: { on?: boolean; from?: string; telegram?: boolean }
}

export interface BacktestTotalRange {
  low: number
  high: number
  level: number
  resamples: number
  losing_share: number
}

export interface BacktestFigures {
  days: number
  days_with_an_entry: number
  trades: number
  sample: BacktestSample
  win_rate: number | null
  average_win: number | null
  average_loss: number | null
  expectancy: number | null
  profit_factor: number | null
  longest_losing_streak: number
  total_percent: number
  total_range: BacktestTotalRange | null
  best_day: number | null
  worst_day: number | null
  median_day: number | null
  day_spread: number | null
  winning_days: number
  losing_days: number
  worst_drawdown: number
  winners_lowest: { median: number; tenth: number } | null
  losers_highest: { median: number; tenth: number } | null
  exits: Record<string, number>
  /** Absent from runs made before it was. */
  risk?: BacktestRisk
}

/** What the days and the trades say of the risk taken (src/backtest/robustness.py). Annualised from 20 days only. */
export interface BacktestRisk {
  sharpe: number | null
  sortino: number | null
  calmar: number | null
  yearly_percent: number | null
  longest_under_water_days: number
  worst_5_percent_days: number | null
  skew: number | null
  kurtosis: number | null
  /** What a winning trade won for what a losing one lost. */
  payoff: number | null
  /** Of the best a winning trade reached, the share it kept, in percent. */
  exit_efficiency: number | null
  trades_per_day: number | null
  hours_held_per_day: number | null
}

/** The same days in another order, and without the best of them. */
export interface BacktestStress {
  monte_carlo: { draws: number; median: number; worst_5_percent: number; actual: number } | null
  without_best_days: { removed: number; total_percent: number }[]
}

export interface BacktestWalkWindow {
  /** First and last day. */
  train: [string, string]
  test: [string, string]
  cell: number
  values: BacktestValue[] | null
  train_percent: number
  test_percent: number
  /** Where the one chosen stood among all on the days kept: 1 is the best. */
  test_rank: number
  cells: number
}

export interface BacktestWalkForward extends BacktestWindows {
  windows: BacktestWalkWindow[]
  days: number
  total_percent: number
  worst_day: number | null
  worst_drawdown: number
  changes: number
  /** The best single combination over the same days, known only afterwards. */
  best_in_hindsight_percent: number
  /** Day, and the total up to it. */
  curve: [string, number][]
}

/** How the asset moved after a run's entry signals (src/backtest/edge.py), in basis points in each signal's direction. */
export interface BacktestEdgeHorizon {
  minutes: number
  signals: number
  mean_bp: number | null
  median_bp: number | null
  /** The share of signals the asset moved their way after, in percent. */
  hit_rate: number | null
  /** On the way, on average. */
  best_bp: number | null
  worst_bp: number | null
  /** The signals whose windows do not overlap: the ones the t-statistic counts. */
  independent: number
  t: number | null
  random: { mean_bp: number | null; hit_rate: number | null; beaten: number | null; draws: number }
}

export type BacktestEdgeGroup = Record<string, { signals: number; mean_bp: number | null; hit_rate: number | null }> & {
  hour?: number
  direction?: string
  fate?: 'executed' | 'not_taken'
  /** A kind of day's group (`by_day`). */
  group?: string
}

/**
 * The groups a day is put in (src/backtest/regimes.py `label_days`). Its shape, size and gap are its session's type
 * as the Market days page gives it, handed to the run when it starts; `volatility` and `day_type` are those of a run
 * made before v0.110.0, which typed its days by rules of its own.
 */
export type BacktestDayKind = 'shape' | 'size' | 'volatility' | 'gap' | 'day_type' | 'us_open' | 'news'

/** What a run says of the session types it was handed (`made_with.day_kinds`). */
export interface BacktestDayKindsMade {
  /** The index the sessions were typed on (`capital/US100`), and the window they were read through. */
  asset: string | null
  window: string | null
  /** The digest of what typed them: the window, the thresholds, the bars a type needs. */
  thresholds: string | null
  made_at: string | null
  /** How many of its tested days had a type, of how many. */
  typed: number
  days: number
}

/**
 * Where a run's days got their shape and size, as its breakdowns say it: null for a run made before its days had any
 * (its own older groups), not handed for one made without, else what it was handed and whether sessions are typed
 * the same way today (`current`: null when that cannot be told).
 */
export type BacktestDayKinds = { handed: false } | ({ handed: true; current: boolean | null } & BacktestDayKindsMade)

export interface BacktestEdge {
  horizons: BacktestEdgeHorizon[]
  by_hour: BacktestEdgeGroup[]
  by_direction: BacktestEdgeGroup[]
  by_fate: BacktestEdgeGroup[]
  /** By the kind of day the signals came on; absent from runs made before. */
  by_day?: Partial<Record<BacktestDayKind, BacktestEdgeGroup[]>>
  unpriced: number
  draws: number
  seed: number
}

export interface BacktestDeflatedSharpe {
  probability: number
  sharpe_daily: number
  expected_max_sharpe_daily: number
  trials: number
  days: number
  sentence: string
}

export interface BacktestPbo {
  probability: number
  splits: number
  combinations: number
  sentence: string
}

export interface BacktestMoney {
  capital: number
  final: number
  profit_loss: number
  return_percent: number | null
  worst_drawdown: number
  worst_drawdown_percent: number
  average_stake: number | null
  average_scale_percent: number | null
  commissions: number
  unfunded: number
}

export interface BacktestAgainstRandom {
  repetitions: number
  seed: number
  entries: number
  beaten: number
  median: number
  low: number
  high: number
  level: number
  worst: number
  best: number
}

export interface BacktestCurvePoint {
  day: string
  percent: number
  cumulative: number
  profit_loss: number
  equity: number | null
}

export interface BacktestSignalTallies {
  total: number
  by_fate: Partial<Record<BacktestFate, number>>
  by_source: Record<string, number>
  refusals: Record<string, number>
  failures: Record<string, number>
}

export interface BacktestSummary {
  made_with: {
    format: number
    version: string
    code: string
    engine: { runner: { pinets: string; node: string }; milliseconds: number; history_days: number; restart_time: string } | null
    calendar?: { digest: string; until: string | null }
    /** The session types its days were handed when it started; null when made without, absent before v0.110.0. */
    day_kinds?: BacktestDayKindsMade | null
    /** How its orders were filled: the settings' values, or drawn from WATA's own orders of a period. */
    execution?:
      | { kind: 'fixed' }
      | {
        kind: 'measured'
        from: string
        to: string
        orders: number
        fills: { slippage_buy: number; slippage_sell: number }
        /** What each drawn price is added to: the quote the run fills the order at, or the one standing when it left (the runs of before v0.100.0, which do not say). */
        priced_at?: 'fill' | 'departure'
        beyond_fill?: { slippage_buy_next: number; slippage_sell_next: number; slippage_exit: number }
      }
    turbos?:
      | { kind: 'recorded' }
      | {
          kind: 'modelled'
          made_at: string
          underlying: BacktestTurboMeasure['underlying']
          days: number
          few_days: boolean
          error_percent: Record<'long' | 'short', number | null>
        }
  }
  days: { asked: number; tested: number; by_status: Partial<Record<BacktestDayStatus, number>>; with_an_entry?: number }
  signals?: BacktestSignalTallies
  figures?: BacktestFigures
  money?: BacktestMoney
  curve?: BacktestCurvePoint[]
  against_random?: BacktestAgainstRandom | null
  /** A run's: absent from runs made before it was. */
  stress?: BacktestStress
  /** A replay of the journal's, beside WATA's real positions. */
  reconciliation?: (BacktestReconciliationSummary & { sentence: string }) | null
  /** A model check's: its trades paired by signal with the recorded run's. */
  model_check?: BacktestModelCheck | null
  edge?: { horizons: (Pick<BacktestEdgeHorizon, 'minutes' | 'signals' | 'mean_bp' | 'hit_rate' | 't' | 'independent'> & { random_mean_bp: number | null; beaten: number | null })[]; unpriced: number }
  /** A sweep's: null when asked for with too few days, absent when not asked for. */
  walk_forward?: BacktestWalkForward | null
  pbo?: BacktestPbo | null
  deflated_sharpe?: BacktestDeflatedSharpe | null
  /** A run's: absent from runs made before it was. */
  rests_on?: BacktestRestsOn | null
  /** A fill-noise stress's: its totals by level of noise. */
  noise?: BacktestNoiseLevel[]
  warnings: string[]
  cells?: number
}

/** A fill-noise stress's totals at one level of noise, drawn several times. */
export interface BacktestNoiseLevel {
  /** How far each fill may be moved, either way (%). */
  percent: number
  draws: number
  lowest: number
  highest: number
  median: number
}

export interface BacktestProgress {
  phase: 'signals' | 'days' | 'report' | 'done'
  done: number
  total: number
  day: string | null
}

export interface BacktestRun extends BacktestRunListed {
  request: BacktestStoredRequest
  settings: { settings: Record<string, unknown>; changed: Record<string, BacktestValue>; live_before: Record<string, BacktestValue> }
  summary: BacktestSummary | null
  progress: BacktestProgress | null
  lines: string[]
}

export interface BacktestDay {
  day: string
  status: BacktestDayStatus
  /** The day's signals by what became of them; a fate none had may be missing. */
  signals: Partial<Record<BacktestFate, number>>
  entries: number
  trades: number
  day_percent: number
  profit_loss: number
  equity: number | null
  recorded: {
    long: number
    short: number
    minutes: number
    first: string | null
    last: string | null
    /** The share (0 to 1) of the day's trading hours the recorder listened to; absent from runs of before. */
    share?: number | null
  } | null
  /** Recorded for less than 95 % of its trading hours: its result rests on what was missed. Absent from runs of before. */
  partial?: boolean
  strategy_bars: number | null
}

/** One of the turbos the trader looked at when it chose. */
export interface BacktestCandidate {
  instrument_id: number
  symbol: string | null
  issuer: string | null
  barrier: number
  bid: number | null
  ask: number | null
  in_range: boolean
  chosen: boolean
}

export interface BacktestSignal {
  id: number
  day: string
  source: 'pine' | 'journal' | 'schedule'
  action: string | null
  indice: string
  confidence: number | null
  arrived_at: string | null
  decided_at: string | null
  fate: BacktestFate
  rule: string | null
  reason: string | null
  trade_id: number | null
  closed_trade_ids: number[]
  candidates: { looked_at: number; quoted: number; in_range: number } | null
  selection?: BacktestCandidate[]
  /** An entry's limit, filled or not. */
  limit?: BacktestLimit
  // A Pine script's: the bar it was raised on and the alert.
  bar_time?: string
  bar_closed_at?: string
  alert?: { type: string; title: string | null; message: string }
  note?: string | null
  // The journal's: what the live trader did of it.
  signal_uuid?: string | null
  signal_time?: string | null
  received_at?: string | null
  live_outcome?: string | null
  live_reason?: string | null
}

/**
 * A day of a run with the script that made its signals, as it ran (src/admin/backtest_indicator.py): its source,
 * libraries and inputs, and the bars it ran on, from the engine's restart and its days of history before it.
 */
export interface BacktestDayIndicator {
  /** A Pine run's, a paper run's (the signals a rule raised), or a rule's own day on its page. */
  kind: 'pine' | 'ta_signals' | 'rule'
  script: { id: string; version: number; name: string | null; source: string }
  libraries: { name: string; id: string; version: number; source: string }[]
  inputs: TaRuleInput[]
  /** The version of the script the inputs were set for: their in_N ids name its inputs. */
  inputs_version: number | null
  chart: BacktestChart
  /** The ticker and timeframe the replay hands the runner ("1" for range bars). */
  ticker: string
  timeframe: string
  decimals: number | null
  window: { begin: string; end: string; anchor: string }
  history_days: number
  restart_time: string
  /** [open ms, open, high, low, close, volume, close ms] */
  bars: [number, number, number, number, number, number, number][]
  /** Drawn as it ran; otherwise the notes say what may differ. */
  exact: boolean
  notes: string[]
}

export interface BacktestTurbo {
  instrument_id: number
  uic: number | null
  asset_type: string
  symbol: string | null
  description: string | null
  issuer: string | null
  barrier: number
  direction: string
  currency: string | null
}

/** An entry sent with a limit, and what became of it: a model, WATA has never sent one. */
export interface BacktestLimit {
  reference: 'ask' | 'index'
  /** The ask it was counted from, and the most that was paid. */
  counted_from: number
  price: number
  arrived_at: string
  /** What a market order would have paid when it reached Saxo, and the least offered while it waited. */
  offered: number | null
  least: number | null
  filled: 'on_arrival' | 'later' | null
  ended: 'wait' | 'signal' | 'hours' | 'release' | 'day' | null
  over_at: string | null
  /** Sent at the market once the wait was over. */
  then: 'market' | null
}

/** One of the two sales of a position sold in two parts. */
export interface BacktestTradePart {
  units: number
  filled_at: string
  bid: number
  reason: string
  group: string
  kind: string
  performance_percent: number
  commission: number
}

export interface BacktestTrade {
  id: number
  day: string
  direction: 'long' | 'short'
  signal_id: number | null
  confidence: number | null
  scale_percent: number
  turbo: BacktestTurbo
  entry: {
    decided_at: string
    selected_at: string
    filled_at: string
    ask: number
    bid: number
    selected_ask: number
    selected_bid: number
    price: number
    asset_price: number | null
    candidates: BacktestCandidate[]
    /** Only when it was bought with a limit. */
    limit?: BacktestLimit
  }
  /** Its two sales, only when it was sold in two parts: its result is theirs, weighted by their turbos. */
  parts?: BacktestTradePart[]
  exit: {
    filled_at: string
    bid: number
    reason: string
    group: string
    kind: string
    signal_id: number | null
    asset_price: number | null
  }
  units: number
  cost: number
  proceeds: number
  commission: number
  profit_loss: number
  performance_percent: number
  max_performance_percent: number
  min_performance_percent: number | null
  holding_seconds: number
  day_percent_before: number
  cash_after: number
  notes: string[]
  /** What it rested on beyond the recorded quotes; absent from runs of before. */
  flags?: BacktestTradeFlag[]
}

export interface BacktestGroupRow {
  trade_count: number
  win_count: number
  loss_count: number
  win_rate: number | null
  profit_loss: number
  average_percent: number | null
  average_best_percent: number | null
  [name: string]: string | number | null
}

export interface BacktestBreakdowns {
  trades: number
  groups: Record<'hour' | 'weekday' | 'direction' | 'exit' | 'confidence' | 'holding' | 'turbo_price' | 'issuer', BacktestGroupRow[]> &
    /** The kind of day a trade was made on and its place against the US open (src/backtest/regimes.py), under `group`. */
    Partial<Record<BacktestDayKind | 'session_part', BacktestGroupRow[]>> & {
      /** By the weekday and hour bought, those that had trades; absent from an admin older than v0.32.0. */
      weekday_hour?: WeekdayHourStats[]
    }
  given_back: { average_given_back: number | null; turned_negative_count: number; turned_negative_percent: number | null }
  /** Where the days' shape, size and gap come from; absent from an admin older than v0.110.0. */
  day_kinds?: BacktestDayKinds | null
}

export interface BacktestBaseline {
  repetitions: number
  seed: number
  entries: number
  hours: [number, number] | null
  totals: number[]
  trades: number[]
  histogram: { from: number; to: number; count: number }[]
}

export interface BacktestSweepCell {
  values: BacktestValue[]
  tuning: BacktestFigures | null
  held_out: BacktestFigures | null
  whole: BacktestFigures | null
  money: BacktestMoney
  signals: BacktestSignalTallies
  /** Day, its result in percent, its trades. Absent from sweeps made before it was. */
  curve?: [string, number, number][]
}

export interface BacktestSweep {
  axes: BacktestSweepAxis[]
  held_out: number
  held_out_from: string | null
  cells: BacktestSweepCell[]
  /** Plateaus instead of peaks (src/admin/sweep_plateau.py); null without a numeric axis. */
  plateau?: BacktestSweepPlateau | null
}

export interface BacktestSweepPlateau {
  scores: (number | null)[]
  best: number
  robust: number
  best_values: BacktestValue[]
  robust_values: BacktestValue[]
  best_total: number | null
  robust_total: number | null
  best_neighbours_median: number | null
  grid_median: number
  knife_edge: boolean
  best_held_out: number | null
  robust_held_out: number | null
  /** Chosen on plateaus window after window, its own days kept; beside the sweep's own walk-forward. */
  robust_walk_forward?: { total_percent: number; days: number } | null
  walk_forward_percent?: number | null
}

/** What separated a run's winners from its losers, known at entry, held on its later days (src/admin/trade_autopsy.py). */
export interface BacktestAutopsy {
  version: number
  trades: number
  days: number
  too_few: string | null
  choose_days?: [string, string]
  test_days?: [string, string]
  fdr_q: number
  left_out: string[]
  features: BacktestAutopsyFeature[]
  held: { name: string; said: string; q: number; sentence: string }[]
  exits: {
    losers: number
    losers_up_first: Record<string, number | null>
    winners: number
    winners_down_first: Record<string, number | null>
  }
  asset?: { provider: string; key: string }
}

export interface BacktestAutopsyFeature {
  name: string
  label: string
  kind: 'number' | 'category'
  known: number
  cut: number | string | null
  said?: string
  why?: string
  chosen?: { in: number; difference: number }
  tested?: { in: number; out: number; mean_in: number; mean_out: number; difference: number }
  p: number | null
  q: number | null
  same_sign?: boolean
  held: boolean
}

/** A day's results as a tail's figures say them. */
export interface BacktestTailFigures {
  days: number
  losing_share: number | null
  at_or_under: Record<string, number | null>
  p1: number | null
  p5: number | null
  median: number | null
  worst: number | null
  at_target_share: number | null
}

// ── a run on bars of other sizes (internal/admin/barsizes) ──

/** What was counted of a size on the run's last sessions, before it was run. */
export interface SizeCount {
  sessions: number
  bars_a_day: number
  /** The most bars one engine day loads. */
  loaded: number
  /** The share (%) of its bars that end in the same ten seconds as another. */
  shared_rows_percent: number | null
  under_data: boolean
  /** From the price leaving a range to the end of its ten seconds, the median; null when no quote of those days was kept, or for a length of time. */
  wait_seconds: number | null
  /** Why no run can be made on it. */
  refused: string | null
}

export interface SizeOffered {
  label: string
  bars: TaRuleBars
  own: boolean
  /** In the family already. */
  taken: boolean
  counted: SizeCount
  /** About how long its run would take, from the time the run itself took. */
  seconds: number | null
}

export interface SizesExperiment {
  id: string
  title: string
  family: string
}

export interface SizesOffer {
  base: string
  name: string
  asset: string
  sizes: SizeOffered[]
  held: number
  most: number
  experiment: SizesExperiment | null
  /** Why no size can be asked at all. */
  refused: string | null
}

// ── portfolios (internal/admin/portfolios): several configurations on one account ──

/** What some sessions come to, each on the one before: in percent of the account. */
export interface PortfolioStanding {
  sessions: number
  total_percent: number
  worst_drawdown: number
  won: number
  lost: number
  flat: number
  /** The most sessions lost in a row. */
  losing_run: number
  worst_session: number
}

/** The portfolio's sessions beside those of its best member alone (internal/admin/paired). */
export interface PortfolioAgainst {
  days: number
  first: string | null
  last: string | null
  better_days: number
  worse_days: number
  portfolio_percent: number
  best_percent: number
  mean_difference: number | null
  interval: [number, number] | null
  sign_p: number | null
  verdict: 'ahead' | 'behind' | 'even' | 'too_few'
}

/** One of its configurations: its share of the account, and what it made alone, on the whole of it. */
export interface PortfolioMember {
  configuration: string
  name: string
  share: number
  /** Every session a run of it tested, those the others did not included. */
  tested: number
  trades: number
  alone: PortfolioStanding
  run: string
  from: string | null
  to: string | null
  runs: number
  stale: boolean | null
  modelled: boolean | null
  nightly: boolean | null
  /** How its newest run stands against its own bar; null for one that is not judged. */
  standing: Check['state'] | null
}

export interface PortfolioPair {
  members: [string, string]
  /** From -1 to 1; null under ten sessions, or for one that hardly trades. */
  correlation: number | null
  /** Of the sessions one lost, what the other made of them: each way. */
  when_lost: { of: string; lost: number; other: string; won: number; lost_too: number; flat: number; idle: number }[]
  by_shape: { kind: DayShape; sessions: number; lost: [number, number]; lost_both: number }[]
  overlap: {
    held_minutes: [number, number]
    same_minutes: number
    opposite_minutes: number
    same_percent: number | null
    opposite_percent: number | null
  }
  copies: PortfolioCopies
}

/** How far two configurations take the same trades. */
export interface PortfolioCopies {
  paired: number
  of: number
  share_percent: number | null
  near: boolean
}

/** Several configurations read together, on the sessions that all of them tested. */
export interface PortfolioRead {
  sessions: number
  first: string | null
  last: string | null
  /** Sessions of the lock box, left unread. */
  locked: number
  /** Sessions that one of them has with part of its prices. */
  partial: number
  capital: number
  portfolio: (PortfolioStanding & { final: number }) | null
  best: string | null
  against_best: PortfolioAgainst | null
  /** Where nine totals in ten fall, its sessions drawn again. */
  range: [number, number] | null
  members: PortfolioMember[]
  pairs: PortfolioPair[]
  by_day: { day: string; shape: DayShape | null; size: DaySize | null; made: number; members: (number | null)[] }[]
  by_shape: MarketDayMatrix | null
  by_size: MarketDayMatrix | null
  shared_limit: {
    loss_percent: number | null
    target_percent: number | null
    portfolio: PortfolioStanding
    trades_left_out: number
    stopped: { day: string; made: number; left_out: number }[]
    assumed: AssumedModel
  } | null
  without_motivating: { left_out: number; portfolio: PortfolioStanding; best: string; alone: PortfolioStanding; against_best: PortfolioAgainst } | null
  assumed: AssumedModel[]
  judged: { checks: Check[]; verdict: { tone: Check['state']; sentence: string } }
}

/** A portfolio as it is kept. */
export interface PortfolioKept {
  id: string
  name: string
  members: { configuration: string; share: number }[]
  capital: number
  loss_percent: number | null
  target_percent: number | null
  experiment: { id: string; title: string; family: string; verdict: ExperimentVerdict | null; candidate: boolean } | null
  /** How many candidates it was chosen among. */
  screened: number
  made_by: string
  made_via: string | null
  made_at: string
}

export interface PortfolioWhole extends PortfolioRead {
  kept: PortfolioKept
  revision: string
}

/** One of the portfolios kept, in a line. */
export interface PortfolioListed extends PortfolioKept {
  headline: { sessions: number; first?: string; last?: string; portfolio?: PortfolioStanding; best?: string; alone?: PortfolioStanding } | null
  names?: string[]
  /** Why it cannot be read: a configuration of its is gone. */
  why_not: string | null
}

export interface Portfolios {
  revision: string
  portfolios: PortfolioListed[]
  most: number
}

/** What a portfolio is made of, as it is asked for. */
export interface PortfolioAsked {
  members: { configuration: string; share: number }[]
  capital?: number | null
  loss_percent?: number | null
  target_percent?: number | null
  experiment?: string | null
}

export interface NewPortfolio extends PortfolioAsked {
  name: string
  screened?: number
}

/** What a candidate made of the sessions it is ranked on. */
export interface PartnerSessions {
  sessions: number
  mean: number | null
  won: number
  lost: number
  idle: number
}

/** Some sessions with the base alone, and with half of the account on the candidate. */
export interface PartnerHalf {
  sessions: number
  base: PortfolioStanding
  half: PortfolioStanding
  alone: PortfolioStanding
}

export interface PartnerAbout {
  run: string
  from: string | null
  to: string | null
  stale: boolean | null
  modelled: boolean | null
  nightly: boolean | null
  total_percent: number | null
  bars?: TaRuleBars
}

export interface PartnerRow {
  configuration: string
  name: string
  about: PartnerAbout
  common: number
  first: string
  last: string
  too_few: boolean
  /** The sessions that rank it, and the later ones, which are only shown. */
  earlier: PartnerSessions
  later: PartnerSessions
  correlation: number | null
  copies: PortfolioCopies
  earlier_half: PartnerHalf
  later_half: PartnerHalf
  /** Those that take its trades, or stand one input away from it. */
  near: { configuration: string; name: string; why: 'entries' | 'input' }[]
}

/** The configurations ranked by how they complement a base. */
export interface Partners {
  base: { configuration: string; name: string; about: PartnerAbout }
  on: { cause: boolean; sessions: number; earlier: number; hypothesis_only: boolean; too_few: boolean }
  screened: number
  /** Those with too few sessions in common to be ranked. */
  too_short: number
  least_common: number
  rows: PartnerRow[]
  copies_of_base: { configuration: string; name: string; share_percent: number }[]
  /** No candidate made anything of those sessions. */
  nobody: boolean
  by_kind: { kind: DayShape; sessions: number; ahead: number; of: number; best: string | null }[]
  made_up_left_out: number
  cause?: { cause: DayCause; strategy: DayStrategy | null; sessions: string[] }
}

/** Something a figure rests on that is a model, and what it does not know (internal/admin/assumed). */
export interface AssumedModel {
  id: string
  name: string
  said: string
}

export interface SizeFigures {
  edge: { tone: 'edge' | 'none' | 'unknown'; minutes: number | null; t: number | null; beaten: number | null }
  days: number
  bars_a_day: number | null
  signals_a_day: number | null
  trades: number
  total_percent: number | null
  per_trade_percent: number | null
  worst_drawdown: number | null
  random_beaten: number | null
  costs: { spread_percent: number; over_ask_percent: number; commission_percent: number; commission: number } | null
}

export interface SizeRow {
  label: string
  bars: TaRuleBars
  base: boolean
  run: BacktestRunListed
  counted: SizeCount | null
  assumed: AssumedModel[]
  figures: SizeFigures | null
  judged?: { checks: Check[]; verdict: { tone: Check['state']; sentence: string } } | null
}

/** Its entries paired with the base's, by direction and time. */
export interface SizeSameTrades {
  paired: number
  /** The entries of the side that has fewer. */
  of: number
  share_percent: number | null
  within_seconds: number
  paired_mean: { against: number | null; own: number | null }
  alone: { against: number; against_mean: number | null; own: number; own_mean: number | null }
}

export interface SizeCompared {
  label: string
  total_percent: number
  earlier_percent: number
  later_percent: number | null
  deflated_sharpe: BacktestDeflatedSharpe | null
  same_trades: SizeSameTrades | null
}

/** Of the sizes of one kind: the one that did best on the earlier days, and what became of it on the later ones. */
export interface SizeChoice {
  bars: 'range' | 'time'
  of: number
  best: string
  best_earlier: number
  best_later: number | null
  later_place: number | null
  neighbours_median: number | null
  knife_edge: boolean
  /** The size that is best among its neighbours. */
  robust: string
}

export interface SizesCompared {
  days: number
  first: string | null
  last: string | null
  held_out_from: string | null
  held_out_days: number
  trials: number
  against: string
  sizes: SizeCompared[]
  choices: SizeChoice[]
  by_day: { day: string; shape: DayShape | null; size: DaySize | null; values: number[] }[]
  by_shape: MarketDayMatrix
  by_size: MarketDayMatrix
}

export interface RunSizes {
  /** The run the others were made from, null once it is gone. */
  base: string | null
  name: string
  from: string
  to: string
  asset: BacktestAsset
  most: number
  held: number
  experiment: SizesExperiment | null
  sizes: SizeRow[]
  compared: SizesCompared | null
}

// ── a run with and without a rule of its own (internal/admin/twins) ──

/** A rule that a backtest can trade by and WATA does not. */
export type OwnRule = 'two_parts' | 'limit'

export interface SwitchedRule {
  rule: OwnRule
  /** Put on, taken off, or every fill paid at its limit. */
  as: 'on' | 'off' | 'harsher'
  values: Record<string, BacktestValue>
}

export interface RuleOffered {
  rule: OwnRule
  /** The run has it: its twin is the run without it. */
  on: boolean
  /** Its fills can be paid at the limit, the harsher case. */
  harsher: boolean
  fields: BacktestField[]
}

export interface RunTwins {
  run: string
  /** The run it was made from, when it is itself a twin. */
  of: BacktestRunListed | null
  twins: BacktestRunListed[]
  rules: RuleOffered[]
  experiment: SizesExperiment | null
}

export interface TwinSide {
  run: BacktestRunListed
  total_percent: number | null
  profit_loss: number | null
  worst_drawdown: number | null
  trades: number | null
  random_beaten: number | null
  repetitions: number | null
}

/** Trades that both runs made: with the rule less without it. */
export interface TwinTogether {
  trades: number
  points: number | null
  euros: number
}

/** Trades that one of the two made. */
export interface TwinAlone {
  trades: number
  percent: number | null
  euros: number
  won: number
  lost: number
}

export interface TwinMoved {
  signals: number
  mean_bp: number | null
  hit_rate: number | null
}

export interface TwinFigures {
  trades: {
    both: TwinTogether
    in_two_parts?: TwinTogether
    helped?: TwinTogether
    cost?: TwinTogether
    left_out?: TwinAlone
    /** How much less the entries of both cost with the limit. */
    price?: { trades: number; less_percent: number } | null
    /** From where a day parted. */
    after: { with: TwinAlone; without: TwinAlone }
  }
  edge: { horizons: { minutes: number; kept: TwinMoved; left_out: TwinMoved }[]; least: number } | null
  days: {
    days: number
    first: string | null
    last: string | null
    better_days: number
    worse_days: number
    with_percent: number
    without_percent: number
    mean_difference: number | null
    interval: [number, number] | null
    sign_p: number | null
    verdict: 'ahead' | 'behind' | 'even' | 'too_few'
    parted: number
  }
}

export interface TwinTrade {
  trade: number
  price: number
  units: number
  percent: number
  euros: number
  exit: string
  in_two_parts: boolean
}

export interface TwinRow {
  group: 'both' | 'left_out' | 'after'
  day: string
  at: string
  action: 'long' | 'short'
  with: TwinTrade | null
  without: TwinTrade | null
  points: number | null
  euros: number | null
}

export interface TwinDay {
  day: string
  with: number
  without: number
  difference: number
  parted_at: string | null
}

/** A run and its twin side by side. */
export interface TwinsBeside extends TwinFigures, SwitchedRule {
  base: string
  twin: string
  from: string
  to: string
  with: TwinSide
  without: TwinSide
  other_rule: OwnRule | null
  assumed: AssumedModel[]
  notes: string[]
  list: TwinDay[]
  rows: TwinRow[]
  /** Everything again without the days its experiment's idea came from. */
  without_motivating: (TwinFigures & { left_out: string[] }) | null
}

/** Where a run's result comes from beside its twin without the day's caps, and the tail they hide (src/admin/day_tail.py). */
export interface BacktestDecomposition {
  version: number
  twin: string
  with_caps: { entries: number | null; random: number | null; trades: number | null }
  without_caps: { entries: number | null; random: number | null; trades: number | null }
  caps_add: number | null
  entries_add_with_caps: number | null
  entries_add_without_caps: number | null
  tail: {
    draws: number
    days_drawn_from: number
    levels: number[]
    observed: BacktestTailFigures
    bounds: Partial<Record<'best_first' | 'results', BacktestTailFigures>>
  }
}

/** Each finished day written as files for a research machine (src/admin/research_export.py). */
export interface ResearchFiles {
  enabled: boolean
  keep_days: number
  state: 'off' | 'waiting_for_close' | 'up_to_date' | 'due' | 'exporting'
  /** The day being written, while one is. */
  exporting: string | null
  days: number
  first: string | null
  last: string | null
  bytes: number
  error: string | null
  /** Under the price history folder of the server. */
  location: string
  limits: { keep_days: number }
}

export interface BacktestStorage {
  runs: { count: number; bytes: number }
  /** What the former backtester left on the disk. */
  former: { count: number; bytes: number }
}

// ── Dukascopy's history: what is there and its downloads (src/admin/downloads.py) ──

/** The disk the downloaded prices take, of every instrument. */
export interface HistoryStorage {
  days: number
  bars_bytes: number
  fetched_bytes: number
}

export interface PriceCoverageDay {
  day: string
  /**
   * closed: a weekend day, with nothing to fetch. partial: usable, its last
   * hours were not published yet. unavailable: the source has nothing for it.
   */
  state: 'ready' | 'partial' | 'incomplete' | 'missing' | 'closed' | 'unavailable'
  hours: number
  hours_expected: number
}

/** The fetching of what is missing by the service itself. */
export interface PriceKeepStatus {
  enabled: boolean
  /** How far back it goes. */
  days: number
  state: 'off' | 'fetching' | 'up_to_date' | 'pausing' | 'backing_off' | 'waiting_for_close' | 'due'
  /** Days of that period that are not whole yet. */
  missing: number
  /** Days the source has no more of, which are not asked for again. */
  settled: number
  /** Downloads in a row during which the server stopped answering. */
  failures: number
  next_at: string | null
  /** The days kept on the disk, every instrument's; 0 for all. Never fewer than `days`. */
  retain_days: number
  limits: { days: number; retain_days: number }
}

export interface PriceFetchStatus {
  state: 'idle' | 'running' | 'done' | 'incomplete' | 'stopped' | 'failed' | 'interrupted'
  from?: string
  to?: string
  /** The Dukascopy instrument downloaded; absent before downloads said it (the history kept up to date). */
  label?: string
  symbol?: string
  started_at?: string
  finished_at?: string
  exit_code?: number | null
  /** Started by the service itself, to keep the prices up to date. */
  automatic?: boolean
  /** The last lines the downloader wrote. */
  lines: string[]
}

export interface PriceCoverage {
  from: string
  to: string
  /** The Dukascopy instrument these days are of. */
  label: string
  symbol: string | null
  days: PriceCoverageDay[]
  ready: { count: number; first: string | null; last: string | null }
  fetch: PriceFetchStatus
  keep: PriceKeepStatus
}

// ── Technical Analysis: the Pine scripts kept by the admin (src/admin/ta_scripts.py) ──

export type TaScriptKind = 'indicator' | 'strategy' | 'library'

/** An `import user/Name/1 as alias` line of a script. */
export interface TaImport {
  user: string
  name: string
  version: number
  alias: string
}

/** One saved version: each save of a changed source is a new one, never written again. */
export interface TaVersionEntry {
  number: number
  saved_at: string
  size: number
  sha256: string
  /** "claude" for a version Claude wrote: by the MCP endpoint, or applied from the AI agent's proposal. */
  made_by?: string | null
}

export interface TaScriptSummary {
  id: string
  name: string
  kind: TaScriptKind
  description: string
  pine_version: number
  /** The name a library declares, library("Name"): what `import user/Name/1` finds. */
  library_name: string | null
  imports: TaImport[]
  /** The current version. */
  version: number
  versions: TaVersionEntry[]
  created_at: string
  updated_at: string
  /** "claude" for a script Claude made through the admin's MCP endpoint. */
  made_by?: string | null
  /** Where it came from, when it was taken from LuxAlgo's Library or its header says LuxAlgo's. */
  origin?: ScriptOrigin
  /** What the Indicators pages say of it beside its code (src/admin/script_details.py); absent from an older server. */
  favourite?: boolean
  family?: string | null
  /** Where its picture is loaded from: its own (the API, its version in the address), else LuxAlgo's; null for none. */
  picture?: string | null
  /** Whether the picture is its own (else LuxAlgo's, or none). */
  own_picture?: boolean
  /** Its How it works, without its text: null while it never had one; size 0 once emptied. */
  how?: TaScriptHowMeta | null
}

/** Who wrote a script's How it works, and when: the operator, agent:<conversation>, and where it came from. */
export interface TaScriptHowMeta {
  revision: number
  by: string | null
  at: string | null
  /** LuxAlgo's write-up (provider, slug, url), or the script it was copied from. */
  from: { provider?: 'luxalgo'; slug?: string; url?: string; script?: string } | null
  size?: number
}

/** A script's How it works: Markdown, and the revision a change of it starts from. */
export interface TaScriptHow extends TaScriptHowMeta {
  text: string
}

/** Where a script came from (src/admin/script_origins.py): LuxAlgo's Library, under its licence. */
export interface ScriptOrigin {
  provider: 'luxalgo'
  slug?: string
  name?: string
  /** Its page on LuxAlgo's site, and its chart on Vela. */
  url?: string
  chart_url?: string | null
  licence: string
  owner?: string | null
  taken_at?: string
  /** "operator", or agent:<conversation>. */
  by?: string | null
  /** No record: its header says it is LuxAlgo's. */
  derived?: boolean
  /** The script it was carried from (a proposal applied). */
  from_script?: string
}

export interface TaScript extends TaScriptSummary {
  source: string
}

export interface TaVersion extends TaVersionEntry {
  source: string
  /** Where this version came from, when it is LuxAlgo's. */
  origin?: ScriptOrigin
}

// ── Technical Analysis: the signal rules (src/admin/ta_rules.py) and what the TA engine did ──

export type TaRuleMode = 'off' | 'shadow' | 'live'
/** What an alertcondition() of the script becomes. */
export type TaAlertAction = 'ignore' | 'long' | 'short' | 'close-position' | 'message'

export type TaRuleBars = { type: 'time'; timeframe: string } | { type: 'range'; ticks: number }

/** A version of a script or library the rule runs, with the sha256 it was saved with. */
export interface TaPin {
  id: string
  version: number
  sha256: string
}

export interface TaRuleInput {
  /** The input's id in the script, as PineTS reads it: in_0, in_1... */
  id: string
  var: string | null
  title: string | null
  value: number | string | boolean
}

/** What a rule saves: everything but its id, mode and times. */
export interface TaRuleFields {
  name: string
  asset: { provider: 'capital'; key: string }
  side: 'bid' | 'ask'
  bars: TaRuleBars
  script: { id: string; version: number }
  inputs: TaRuleInput[]
  alerts: { title: string; action: TaAlertAction }[]
  alert_calls: 'ignore' | 'message'
  confidence_plot: string | null
  indice: string
  /** Its own days of bars before each engine day; absent or null: the engine's history_days. */
  history_days?: number | null
}

export interface TaRule extends Omit<TaRuleFields, 'script'> {
  id: string
  script: TaPin
  libraries: (TaPin & { name: string })[]
  mode: TaRuleMode
  created_at: string
  updated_at: string
  mode_changed_at: string
  /** The last change of what it runs (script version, libraries, inputs, bars...): its week in shadow counts from it. */
  run_changed_at?: string
  /** "claude" for a shadow rule Claude made through the admin's MCP endpoint. */
  made_by?: string | null
  /** Added by the admin: the script's name, and the versions there are now. */
  script_name: string | null
  latest: { script: number | null; libraries: Record<string, number | null> }
}

export interface TaRules {
  revision: string
  rules: TaRule[]
  /** The indices the trader accepts (the allowed_indices rule). */
  indices: string[]
  /** The instruments the Capital.com feed records: what a rule can run on. */
  instruments: { epic: string; label: string }[]
  /** The engine's history_days: what a rule without its own is given. */
  engine_history_days: number
  /** When (UTC, HH:MM) the engine starts every rule again, on its days of bars before. */
  engine_restart_time: string
}

/**
 * How many bars the TA engine would run a rule's script on (src/admin/ta_history.py): those loaded at its
 * last restart, those it would run on now, and those of each of the week's engine days, restart to restart.
 */
export interface TaHistory {
  asset: { provider: 'capital'; key: string }
  side: 'bid' | 'ask'
  bars: TaRuleBars
  /** The days counted: the rule's own, or the engine's. */
  history_days: number
  restart_time: string
  restarted_at: string
  /** Where the rule's bars begin: its days before the last restart. */
  starts_at: string
  at_restart: number
  now: number
  /** The oldest first; each ends at a restart, the last at the last one. */
  engine_days: { start: string; end: string; bars: number }[]
}

/** A script a rule ran, as its history names it: the script's name now (null once it is gone). */
export interface TaRuleRanScript {
  id: string | null
  name: string | null
  version: number | null
}

/** What a rule ran when it was made (src/admin/rule_history.py runs_of): its inputs counted. */
export interface TaRuleRuns {
  script: TaRuleRanScript | null
  libraries: { name: string; version: number }[]
  asset: { provider: string; key: string } | null
  side: string | null
  bars: TaRuleBars | null
  history_days: number | null
  inputs: number
}

/** A field of what a rule runs that a change changed (changes_between); an input by its name. */
export type TaRuleChange =
  | { what: 'script'; before: TaRuleRanScript | null; after: TaRuleRanScript | null }
  | { what: 'libraries'; before: { name: string; version: number }[]; after: { name: string; version: number }[] }
  | { what: 'asset'; before: { provider: string; key: string } | null; after: { provider: string; key: string } | null }
  | { what: 'side'; before: string | null; after: string | null }
  | { what: 'bars'; before: TaRuleBars | null; after: TaRuleBars | null }
  | { what: 'history_days'; before: number | null; after: number | null }
  | { what: 'input'; id: string; name: string; before: number | string | boolean | null; after: number | string | boolean | null }

/** An event of a rule's history (rule_timeline), newest first. */
export type TaRuleEvent =
  | { at: string; kind: 'made'; by: string | null; runs: TaRuleRuns | null }
  /** `live`: made to the live rule, with what else changed then that it does not run (its name, alerts...). */
  | { at: string; kind: 'changed'; changes: TaRuleChange[]; live: boolean; also: string[] }
  | { at: string; kind: 'live'; unmet: string[]; licence: string | null; proposed: string | null }
  | { at: string; kind: 'left_live'; to: string; proposed: string | null }
  /** A change of the live rule that changed nothing it runs. */
  | { at: string; kind: 'changed_live'; fields: string[] }

/** What a rule ran over time (GET /api/ta/rules/{id}/history). */
export interface TaRuleHistory {
  rule_id: string
  mode: TaRuleMode
  mode_since: string | null
  events: TaRuleEvent[]
}

/** A day of a rule with its script as the engine ran it, and its signals of that engine day. */
export interface RuleDayIndicator extends BacktestDayIndicator {
  day: string
  signals: TaSignal[]
}

export interface TaRuleSaved {
  rule: TaRule
  revision: string
}

/** A rule as the engine runs it (ta_rule_state). */
export interface TaRuleState {
  updated_at: string
  state: 'loading' | 'waiting' | 'running' | 'error' | 'off'
  detail: string | null
  mode: TaRuleMode
  script_version: number | null
  bars: number | null
  last_bar_time: string | null
  last_alert_at: string | null
  /**
   * Its last run's time; whether its new bars continue its run, or why each runs it whole over all its bars;
   * the checks of its continued run against a whole run that agreed.
   */
  figures: {
    milliseconds?: number | null
    continued?: boolean
    whole?: string | null
    checks?: number
    /** Since when its new bars no longer continue its run (ISO), and why: absent while they do, or before v0.80. */
    whole_since?: string | null
    whole_for?: TaWholeCause | null
    /** The runner it runs on: live or shadow. */
    runner?: string
  } & Record<string, unknown>
}

export interface TaEngine {
  enabled: boolean
  status: 'ok' | 'warning' | 'down' | 'disabled' | 'unknown'
  detail: string
  engine: {
    updated_at: string
    started_at: string
    version: string | null
    state: string
    detail: string | null
    figures: Record<string, unknown>
  } | null
  rules: Record<string, TaRuleState>
}

/** The Engine monitor (src/admin/ta_monitor.py): what the TA engine measured of itself, kept `days`. All durations in ms. */
export interface TaMonitorSpread {
  p50: number | null
  p95: number | null
  max: number | null
}

export interface TaMonitorRecording {
  /** The days the engine applies; `configured_days` from its next start when they differ. */
  days: number
  configured_days: number
  /** The oldest tick kept: none before the engine measured anything. */
  since: string | null
  written_at: string | null
  waiting: number
  dropped: number
  error: string | null
}

export interface TaMonitorLimits {
  tick_ms: number
  run_timeout_ms: number
  max_signal_age_ms: number
  stale_feed_ms: number
  /** A check fails at this share of a limit. */
  share: number
  memory_share: number
  slow_ticks: number
  runner_memory_mb: number
  shadow_runner_memory_mb: number
  shadow_ms_per_tick: number
  shadow_day_ms: number | null
}

/** The engine's last tick (ta_engine_tick). */
export interface TaMonitorTick {
  tick_at: string
  ended_at: string
  milliseconds: number
  read_ms: number
  rows_read: number
  write_ms: number
  covered_until: string | null
  rules_on: number
  runs: number
  loads: number
  failed: number
  deferred_rules: string[]
  skipped: number
  restarted: boolean
  error: string | null
  runner_starts: number | null
  shadow_runner_starts: number | null
  live_rss_mb: number | null
  live_peak_mb: number | null
  shadow_rss_mb: number | null
  shadow_peak_mb: number | null
  engine_rss_mb: number | null
  memory_used_mb: number | null
  memory_limit_mb: number | null
  oom_kills: number | null
  feed_lag_ms: number | null
}

export interface TaMonitorWindow {
  ticks: number
  tick_p50_ms: number | null
  tick_max_ms: number | null
  /** The longest tick without a load, a check of a continued run or the daily restart. */
  steady_tick_max_ms: number | null
  slow_ticks: number
  feed_lag_max_ms: number | null
  memory_used_max_mb: number | null
  memory_limit_mb: number | null
  oom_kills: number
  deferred: number
  runs: number
  /** The continued runs checked against a whole run, and those a whole run gave otherwise. */
  checks: number
  checks_differed: number
  failed: number
  ended: number
  live_age_max_ms: number | null
  live_delay_max_ms: number | null
  live_signals: number
  live_not_sent: number
}

export interface TaMonitorNow {
  checked_at: string
  window_minutes: number
  recording: TaMonitorRecording
  limits: TaMonitorLimits
  last_tick: TaMonitorTick | null
  window: TaMonitorWindow
  /** The run of the live runner closest to its limit. */
  slowest_run: { rule_id: string; name: string | null; ms: number; limit_ms: number } | null
  checks: Check[]
  notes: string[]
}

/** Why a rule's new bars stopped continuing its run: its runner's heap, a whole run that gave otherwise, its runner. */
export type TaWholeCause = 'heap' | 'differed' | 'runner'

/** A rule whose new bars no longer continue its run, each a whole run over all its bars until the daily restart. */
export interface TaMonitorWhole {
  since: string
  why: string | null
  cause: TaWholeCause | null
  runner: string | null
  /** For its runner's heap: the setting that holds its run, and its value in config.json. */
  setting: { path: string; mb: number } | null
}

export interface TaMonitorRule {
  rule_id: string
  /** None for a rule no longer in the file. */
  name: string | null
  mode: TaRuleMode | null
  made_by: string | null
  bars: TaRuleBars | null
  limit_ms: number
  runs: number
  loads: number
  /** The runs that continued the rule's run where it stopped, instead of running its script over all its bars. */
  continued: number
  /** Its continued runs checked against a whole run, those a whole run gave otherwise, the longest check, the last difference. */
  checks: number
  differed: number
  check_ms_max: number | null
  last_difference: string | null
  failed: number
  ended: number
  deferred: number
  asks: number
  run_ms: TaMonitorSpread
  /** PineTS's own time of a run, on average: the rest is the runner's reading and answering. */
  pinets_ms_avg: number | null
  load_ms_max: number | null
  bars_max: number | null
  delay_ms: TaMonitorSpread
  age_max_ms: number | null
  last_run_at: string | null
  last_failure: string | null
  signals: { raised: number; sent: number; not_sent: number; shadow: number }
  /** How it runs now, when its run was let go; absent from an older server's answer. */
  whole?: TaMonitorWhole | null
  /** The last time its run was let go in the period. */
  left_continued?: { at: string; why: string | null; cause: TaWholeCause | null } | null
}

/** A bar of time of the charts: `t` its start, epoch seconds. */
export interface TaMonitorTickPoint {
  t: number
  ticks: number
  tick_p50_ms: number | null
  tick_max_ms: number | null
  slow: number
  feed_lag_p50_ms: number | null
  feed_lag_max_ms: number | null
  live_rss_mb: number | null
  shadow_rss_mb: number | null
  engine_rss_mb: number | null
  memory_used_mb: number | null
  memory_limit_mb: number | null
  restarted: boolean
  deferred: number
}

export interface TaMonitorRunPoint {
  t: number
  runs: number
  loads: number
  failed: number
  run_p50_ms: number | null
  run_p95_ms: number | null
  run_max_ms: number | null
  delay_p50_ms: number | null
  delay_max_ms: number | null
}

export interface TaMonitorSignalPoint {
  t: number
  sent: number
  not_sent: number
  shadow: number
}

export interface TaMonitorMark {
  t: number
  kind: 'daily_restart' | 'runner_started' | 'engine_started' | 'run_whole'
  label: string
}

export interface TaMonitorStep {
  step: string
  label: string
  /** From the bar's close to the end: the sum of steps before it. */
  total: boolean
  signals: number
  p50: number | null
  p95: number | null
  max: number | null
}

export interface TaMonitorCount {
  key: string
  label: string
  count: number
}

export interface TaMonitorDelivery {
  rule: string | null
  sent: number
  steps: TaMonitorStep[]
  engine: TaMonitorCount[]
  refusals: (TaMonitorCount & { example: string | null })[]
  /** Shadow signals whose bar was older than a live one may be. */
  shadow_late: number
  trader: (TaMonitorCount & { reason: string | null })[]
  /** The slowest live signals of the period, from their bar's close to their position (or the trader's outcome). */
  slowest?: TaMonitorSlowSignal[]
}

export interface TaMonitorSlowSignal {
  /** The address of its page. */
  ref: string | null
  rule_id: string
  rule_name: string | null
  action: string | null
  bar_closed_at: string | null
  total_ms: number | null
  /** True when it ends at its position confirmed, false at the trader's outcome. */
  to_position: boolean
  trader_outcome: string | null
  position_id: string | null
}

export interface TaMonitorResult {
  rule_id: string
  positions: number
  open: number
  won: number
  lost: number
  profit_loss: number | null
  average_percent: number | null
}

export interface TaMonitor {
  hours: number
  periods: number[]
  bucket_seconds: number
  start: string
  end: string
  rule: string | null
  recording: TaMonitorRecording
  limits: TaMonitorLimits
  rules: TaMonitorRule[]
  series: {
    ticks: TaMonitorTickPoint[]
    runs: TaMonitorRunPoint[]
    signals: TaMonitorSignalPoint[]
    marks: TaMonitorMark[]
  }
  delivery: TaMonitorDelivery
  results: TaMonitorResult[]
}

/** What the trader made of a signal the engine sent (signal_journal). */
export interface TaTraderDecision {
  decided_at: string
  outcome: string
  reason: string | null
  position_id: string | null
}

/** A row of the engine's journal of signals (`ta_signal`), without what the trader made of it. */
export type TaSignalRow = Omit<TaSignal, 'trader'>

export interface TaSignal {
  id: number
  rule_id: string
  rule_name: string
  script_id: string
  script_version: number
  asset: string
  side: string
  bars: string
  bar_time: string
  bar_closed_at: string
  alert_key: string
  alert_title: string | null
  alert_message: string | null
  action: string | null
  indice: string
  confidence: number | null
  mode: 'shadow' | 'live'
  raised_at: string
  outcome: 'shadow' | 'sending' | 'sent' | 'refused' | 'failed'
  sent_at: string | null
  http_status: number | null
  signal_uuid: string | null
  detail: string | null
  trader: TaTraderDecision | null
}

/** A signal the trader received from elsewhere than the engine (TradingView's). */
export interface TaOtherSignal {
  signal_uuid: string
  action: string
  indice: string
  confidence: number | null
  signal_timestamp: string | null
  received_timestamp: string | null
  decided_at: string | null
  outcome: string | null
  reason: string | null
  position_id: string | null
}

export interface TaComparisonRow {
  at: string
  action: string | null
  wata: TaSignal | null
  tradingview: TaOtherSignal | null
  delta_seconds: number | null
}

export interface TaComparison {
  day: string
  indice: string
  tolerance_seconds: number
  rows: TaComparisonRow[]
  paired: number
  only_wata: number
  only_tradingview: number
}

// ── Claude's research through the admin's MCP endpoint (src/admin/routers/research.py) ──

export type McpTokenState = 'active' | 'expired' | 'revoked'

/** A token the endpoint is opened with, never its secret: made on the server (watamcptoken), printed once. */
export interface McpToken {
  id: string
  name: string
  created_at: string
  expires_at: string
  revoked_at: string | null
  state: McpTokenState
  /** Since the admin started. */
  last_used_at: string | null
}

export type McpCallOutcome = 'ok' | 'refused' | 'failed' | 'cancelled'

/** A call Claude made, its long arguments (a Pine source) as their sha256 and length. */
export interface McpCall {
  at: string
  caller: string | null
  tool: string
  arguments: Record<string, unknown>
  outcome: McpCallOutcome
  milliseconds: number
  detail?: string
}

/** What Claude may take of the server (admin.mcp in config.json). */
export interface McpLimits {
  max_waiting_runs: number
  runs_per_day: number
  max_day_simulations: number
  study_minutes_per_hour: number
  study_memory_mb: number
  study_timeout_seconds: number
  max_scripts: number
  max_shadow_rules: number
  /** What a day of the engine may cost one of Claude's shadow rules, in ms. */
  shadow_day_ms: number
  min_free_disk_gb: number
  shadow_rules: boolean
}

/** What Claude's work holds of the server now; null where the admin has no such service. */
export interface McpShare {
  waiting_runs: number | null
  runs_today: number | null
  scripts: number | null
  /** Claude's rules that are not live, and those the operator took live. */
  rules: number | null
  live_rules: number | null
  study_seconds_last_hour: number | null
}

export interface McpState {
  /** admin.mcp_enabled in config.json: without it there is no endpoint at all. */
  enabled: boolean
  paused: { paused: boolean; changed_at: string | null }
  /** False when the tokens file is damaged: no token opens the endpoint then. */
  tokens_readable: boolean
  tokens: McpToken[]
  limits: McpLimits
  share: McpShare
  calls: McpCall[]
}

export interface ExperimentRun {
  run: string
  kind: string
  /** The configurations it tried: a run 1, a sweep its combinations, a stress 0. */
  trials: number
  lockbox: boolean
  note: string
  at: string
}

/** Configurations tried outside the experiment's runs (a port screened on the Mac, by hand), counted in its trials. */
export interface ExperimentElsewhere {
  trials: number
  /** What was tried, where, and on which days. */
  note: string
  at: string
}

export type ExperimentVerdict = 'kept' | 'rejected' | 'inconclusive'

/** An experiment of the journal Claude keeps on the server, its runs and its conclusion. */
export interface Experiment {
  id: string
  title: string
  hypothesis: string
  family: string
  plan: string | null
  made_by: string | null
  opened_at: string
  runs: ExperimentRun[]
  elsewhere: ExperimentElsewhere[]
  /** Its runs' trials and those made elsewhere. */
  trials: number
  verdict: ExperimentVerdict | null
  notes: string | null
  concluded_at: string | null
  /** Who asked through what: an MCP token's name, or "agent:<conversation>" for the AI agent. */
  made_via?: string | null
  /** The days its idea came from: every run of it says its result without them. */
  motivated_by?: string[]
  /** The cause it was opened to correct, and whose days that was noted on. */
  cause?: DayCause
  about?: string
  /** What it set itself to show, before any run. */
  criteria?: ExperimentCriterion[]
  /** The run its conclusion keeps, and how that run stood against the bar then. */
  candidate?: string | null
  checks?: ExperimentChecks | null
  /** Its newest forward check, in short: its candidate judged on the days after it. */
  forward_check?: ForwardCheckShort | null
  /** A skeptic's review of its kept conclusion (src/admin/agent_skeptic.py): its verdict on the candidate, if any. */
  review?: ExperimentReview | null
}

/** What a skeptic's review, which only reads, said of a kept conclusion's candidate. */
export interface ExperimentReview {
  conversation: string
  tone: AgentVerdictTone | null
  line: string | null
  at: string
}

export interface ExperimentCriterion {
  figure: string
  bound: 'at_least' | 'at_most'
  value: number
  /** At its conclusion: the candidate's figure, and whether it was met (null: no such figure). */
  figure_value?: number | null
  met?: boolean | null
}

/** How a conclusion's candidate stood against the bar (src/admin/run_verdict.py) and its experiment's criteria. */
export interface ExperimentChecks {
  bar: 'pass' | 'open' | 'fail' | null
  failed: string[]
  open: string[]
  criteria?: ExperimentCriterion[]
  family?: BacktestResearch['family'] | null
  motivated?: BacktestResearch['motivated']
}

/** A forward check in short (src/admin/forward_checks.py ``of_experiments``). */
export interface ForwardCheckShort {
  id: string
  state: 'active' | 'ended'
  why: ForwardEnd | null
  candidate: string
  start: string
  verdict: ForwardVerdict | null
  trades: number
  cumulative: number | null
  days_tested: number
}

/** A portfolio is judged on its sessions, beside the member that had done best alone when it was concluded. */
export interface PortfolioJudgement {
  verdict: 'ahead' | 'behind' | 'even' | 'too_early'
  /** Its trades, and its sessions compounded, in percent. */
  n: number
  cumulative: number
  portfolio: PortfolioStanding
  alone: PortfolioStanding
  against_best: PortfolioAgainst
}

export type ForwardVerdict = EdgeVerdict | PortfolioJudgement['verdict']

/** Why a forward check ended. */
export type ForwardEnd = 'horizon' | 'days' | 'broken' | 'gone' | 'stopped'

/** A forward check as the board lists it. */
export interface ForwardCheck {
  id: string
  experiment: string
  title: string | null
  family: string | null
  made_via: string | null
  /** The run it judges (followed when made again on newer code), and the one it began with. */
  candidate: string
  first_candidate: string
  /** The first day judged: the weekday after the latest day any run of its family had covered. */
  start: string
  state: 'active' | 'ended'
  started_at: string
  by: string | null
  ended_at: string | null
  why: ForwardEnd | null
  last: { to: string | null; run: string | null; asked_at: string; error: string | null; settled: boolean } | null
  judgement: EdgeTrack | PortfolioJudgement | null
  days_tested: number
  /** The portfolio it judges, as it was concluded; none for a run. */
  portfolio?: {
    name: string
    best: string
    members: { configuration: string; name: string; share: number; run?: string; last: { to: string | null; run: string | null; error: string | null } | null }[]
  }
}

/** What each evening's forward run said. */
export interface ForwardCheckLine {
  to: string | null
  /** None for a portfolio, whose members have one each. */
  run: string | null
  n: number
  verdict: ForwardVerdict
  cumulative: number
  rank?: number | null
  cusum?: number | null
  h?: number | null
  days_tested: number
  at: string
}

/** A forward check whole: its path, its candidate's cone, its days and its history. */
export interface ForwardCheckWhole extends ForwardCheck {
  path?: EdgeTrack['path']
  /** Each tested day of its newest run: [day, result %, trades]. */
  days: [string, number, number][]
  history: ForwardCheckLine[]
  model: EdgeModel | null
  cone: EdgeCone | null
  /** Beside the live configuration's paper days of the same days; null before its first day. */
  against_live?: ChallengerFigures | null
}

/** Whether a candidate did better than what WATA trades now, on the days both were traded (src/admin/challengers.py). */
export interface ChallengerFigures {
  days: number
  first: string | null
  last: string | null
  better_days: number
  worse_days: number
  challenger_percent: number
  champion_percent: number
  mean_difference: number | null
  /** A 90 % interval of the mean daily difference, the days drawn again; null under five days. */
  interval: [number, number] | null
  /** The exact two-sided sign test of its better and worse days. */
  sign_p: number | null
  verdict: 'ahead' | 'behind' | 'even' | 'too_few'
}

/** A line of the challenger board: one forward check against the live configuration. */
export interface ChallengerLine extends ChallengerFigures {
  check: string
  experiment: string | null
  title: string | null
  family: string | null
  state: 'active' | 'ended'
}

export interface ForwardChecks {
  checks: ForwardCheck[]
  active: number
  most: number
  board?: ChallengerLine[]
}

/** How the conclusions of a family, or of a maker, held on the days after them (src/admin/track_record.py). */
export interface TrackRecordGroup {
  experiments: number
  trials: number
  open: number
  kept: number
  rejected: number
  inconclusive: number
  kept_met_bar: number
  kept_against_bar: number
  forward: { active: number; held: number; watch: number; broken: number; too_early: number; nothing_to_judge: number }
  /** The share of judged forward checks that held, from five; null under. */
  held_share: number | null
}

export interface TrackRecord {
  families: (TrackRecordGroup & { family: string })[]
  makers: (TrackRecordGroup & { maker: string })[]
  total: TrackRecordGroup
}

/** The days kept out of the research until a candidate's final check; ``to`` null: every day after ``from``. */
export interface ResearchLockbox {
  from: string
  to: string | null
  set_at: string | null
  set_by: string | null
}

export interface Experiments {
  /** The last opened first. */
  experiments: Experiment[]
  lockbox: ResearchLockbox | null
  /** Every family with its trials, the most tried first. */
  families?: Record<string, number>
  track_record?: TrackRecord
  /** The forward checks running and how many may run at once; null while backtests are off. */
  forward?: { active: number; most: number } | null
}

// ── The AI agent of the pages (src/admin/agent/, /api/agent) ──

export interface AgentState {
  enabled: boolean
  model: string
  model_label?: string
  started?: boolean
  /** Why it cannot work: its tools could not be started. */
  broken?: string | null
  provider?: string
  effort?: string
  pause?: { since: string; by: string | null } | null
  month?: { month: string; spent_usd: number; budget_usd: number }
  limits?: { tool_calls: number; backtests: number; request_usd: number; running: number }
  under_way?: string[]
  /** The conversations whose research task waits for the operator's answer to its question (since v0.94.0). */
  asking?: string[]
  conversations?: number
  /** The month of the prices the costs are estimated with. */
  prices_of?: string
  /** Whether a Claude API key is set; null when it cannot be told. */
  key?: boolean | null
  /** The models a request may choose, each as the Models API said it for the key, and the efforts. */
  models?: AgentModel[]
  efforts?: AgentEffort[]
  /** What a research task may be given at most. */
  tasks?: { usd: number; backtests: number; hours: number }
  /** The daily debrief: whether it is on, with which model, and the trading days it wrote. */
  debrief?: AgentDebriefState
  /** Whether it uses its memory (admin.ai_agent.memory). */
  memory?: boolean
  /** Whether it has LuxAlgo's tools (admin.luxalgo_enabled). */
  luxalgo?: boolean
  /** Whether a Telegram bot is set, which "Tell me on Telegram" needs; null when it cannot be told. */
  telegram?: boolean | null
}

export interface AgentDebriefState {
  enabled: boolean
  model: string
  effort: AgentEffort
  max_usd: number
  telegram: boolean
}

/** A research task: a goal the agent works on alone, request after request, within its budget. */
/** A question a research task asked the operator. */
export interface AgentQuestion {
  question: string
  why: string
  choices: string[]
  asked_at: string
  request: number
}

export interface AgentTask {
  goal?: string
  budget: { usd: number; backtests: number; hours: number }
  /** working; done by the agent's word; ended for another reason, said in ended_because. */
  state: 'working' | 'done' | 'ended'
  started_at?: string
  /** No request of it starts after this. */
  deadline: string
  spent_usd: number
  backtests: number
  requests?: number
  ended_at?: string | null
  ended_because?: string | null
  stopped_by?: string | null
  conclusion?: {
    conclusion: string
    runs_kept: string[]
    next_steps: string | null
    /** Left for the research queue. */
    next_hypotheses?: { title: string; hypothesis: string; family: string }[] | null
    /** "claude:<its token>" when Claude concluded it; absent: the agent did. */
    by?: string | null
  } | null
  /** Who works on it, one at a time: the agent, request after request, or Claude from outside WATA. */
  worker?: 'agent' | 'claude'
  claude?: { via: string | null; since: string } | null
  /** Claude asked for it: it takes the task once the agent's request under way ends. */
  handover?: { via: string | null; asked_at: string } | null
  /** The ended task it goes on from, and the one that goes on from it: conversations' ids. */
  follows?: string | null
  followed_by?: string | null
  /** A question it asked the operator, which it waits for an answer to (ask_operator). */
  question?: AgentQuestion | null
  /** The questions it asked before, with the operator's answers. */
  answers?: (AgentQuestion & { answer: string; answered_at: string; by: string | null })[]
}

/** What Claude did on a research task from outside WATA: a line of its claude.jsonl. */
export type AgentClaudeWork =
  | {
      at: string
      event: 'took'
      via: string | null
      /** Whose task it was: the agent's, or its own from the start. */
      from: 'agent' | null
      question?: Pick<AgentQuestion, 'question' | 'choices' | 'why'> | null
    }
  | { at: string; event: 'note'; via: string | null; text: string }
  | { at: string; event: 'run'; via: string | null; run: string; tool: string }
  | { at: string; event: 'handed'; to: 'agent'; by: string | null; usd: number }
  | { at: string; event: 'done'; via: string | null }

export type AgentEffort = 'low' | 'medium' | 'high' | 'xhigh' | 'max'

export interface AgentModel {
  id: string
  label: string
  /** Its context window and its longest answer, in tokens. */
  window: number
  max_output: number
  /** Dollars per million tokens. */
  prices: { input: number; output: number; cache_read: number }
  efforts: AgentEffort[]
  /** Whether the key may use it; null until the Models API answered. */
  available: boolean | null
  /** The models whose notes it reads. */
  reads: string[]
  /** Whether it reads the images and the PDFs attached; null until the Models API says. */
  images?: boolean | null
  pdfs?: boolean | null
}

/** A model and an effort, as a request is asked with them. */
export interface AgentChoice {
  model: string
  effort: AgentEffort
}

/** What the next request of a conversation would put in the model's context window (GET …/context). */
export interface AgentContext {
  model: string
  label: string
  window: number
  /** What an answer may take on top. */
  answer_room: number
  /** Counted by the API, estimated from the last answer, or not known. */
  how: 'counted' | 'estimated' | null
  total: number | null
  parts: { id: AgentContextPart; tokens: number; count?: number; estimated?: boolean }[]
  /** Tokens of old tool results context editing leaves out. */
  cleared: number | null
  clearing: { from_tokens: number; keep_tool_uses: number }
  last: AgentLastCall | null
  /** The models whose notes in the conversation this one cannot read. */
  unread: string[]
}

export type AgentContextPart = 'system' | 'tools' | 'files' | 'asked' | 'thinking' | 'calls' | 'results' | 'answers' | 'conversation'

export interface AgentLastCall {
  at: string | null
  model: string | null
  usd: number | null
  prompt: number
  uncached: number
  cache_read: number
  cache_write: number
  output: number
  thinking: number | null
  cleared_tokens: number | null
  cleared_tool_uses: number | null
  dropped_notes: Record<string, number> | null
}

export interface AgentSubject {
  kind: 'run' | 'script' | 'position' | 'signal' | 'day' | 'incident' | 'briefing' | 'rule' | 'change' | 'draft' | 'luxalgo' | 'cause' | 'sizes' | 'portfolio' | 'doc'
  id: string
  label: string
  version?: number | null
  /** A signal's day (YYYY-MM-DD). */
  day?: string | null
  /** An incident's moment (YYYY-MM-DD HH:MM, UTC). */
  at?: string | null
}

/** What the agent is doing with a conversation: a request queued, worked on, waiting for a run; or nothing. */
export type AgentStatus = 'queued' | 'running' | 'waiting' | 'idle' | 'failed'

/** How a request ended, or where it stands. */
export type AgentRequestStatus =
  | 'queued' | 'running' | 'waiting' | 'done' | 'stopped' | 'failed' | 'declined' | 'limit' | 'cut'

export interface AgentConversationListed {
  id: string
  title: string
  subject: AgentSubject | null
  status: AgentStatus
  model: string | null
  created_at: string
  updated_at: string
  requests: number | null
  cost_usd: number | null
  outcome: AgentRequestStatus | null
  error: string | null
  /** Who asked it: an operator's address, "debrief" for a daily debrief, "claude:<its token>" for a task of Claude's. */
  by?: string | null
  task?: AgentTask | null
  /** How many things it holds attached, its subject among them (0 when only its subject). */
  attached?: number
}

/** A file of the operator's computer, staged for a request or kept with its conversation (src/admin/agent/uploads.py). */
export interface AgentFile {
  kind: 'file'
  id: string
  name: string
  type: 'image' | 'pdf' | 'text'
  media_type: string
  size: number
  /** Values that looked like secrets, masked in a text before it was kept. */
  masked: number
}

/** What a request shared: WATA's things, as a conversation's subject is said, and files. */
export type AgentAttachment = AgentSubject | AgentFile

/** What a request is asked to attach: a subject, or a staged file by its id. */
export type AgentAttach =
  | { kind: AgentSubject['kind']; id: string; version?: number; day?: string; at?: string }
  | { kind: 'file'; id: string }

export interface AgentStep {
  kind: 'note' | 'tool'
  id: string
  at?: string
  /** A note: what the model said between its tool calls. */
  text?: string
  tool?: string
  input?: unknown
  started_at?: string
  ended_at?: string | null
  state?: 'running' | 'done' | 'error' | 'cancelled'
  /** The tool's answer, cut for the pages. */
  output?: string | null
  /** A wait's last word: each run's place in line or progress. */
  progress?: string | null
}

export interface AgentRequest {
  index: number
  prompt: string
  shared: AgentSubject | null
  /** What it shared: its things and files (the conversation's subject alone for one asked before). */
  attached?: AgentAttachment[]
  asked_at: string | null
  started_at: string | null
  ended_at: string | null
  status: AgentRequestStatus
  detail: string | null
  steps: AgentStep[]
  answer: { text: string; model: string | null; stop_reason: string | null } | null
  proposals: string[]
  runs: string[]
  cost_usd: number
  feedback: 'like' | 'dislike' | null
  /** The model and effort it was asked with (none for a request asked before they could be chosen). */
  model?: string | null
  effort?: AgentEffort | null
  /** Who asked it: the operator's address, "task" for a research task's next request, "debrief" for a debrief. */
  by?: string | null
  /** The entries of its memory it saved or forgot. */
  memory?: { name: string; action: AgentMemoryAction }[]
  /** The charts it drew under its answer (show_chart). */
  charts?: AgentChart[]
  /** Its verdicts on runs, rules, days and positions (set_verdict). */
  verdicts?: Pick<AgentVerdict, 'about' | 'tone' | 'line'>[]
  /** The pictures its tools gave (chart_view's day), in the order of its steps. */
  pictures?: AgentPicture[]
}

/** A picture one of the agent's tools gave, kept with its conversation (src/admin/agent/loop.py). */
export interface AgentPicture {
  /** The conversation's file it is kept as. */
  file: string
  title: string | null
  size: number | null
  tool: string | null
  /** The step it came with; none for the day shared at the conversation's start. */
  step: string | null
}

/** A chart the agent drew under its answer, from figures its tools gave (src/admin/agent/charts.py). */
export interface AgentChart {
  id?: string
  kind: 'line' | 'bar'
  title: string
  unit: string | null
  series: { key: string; label: string }[]
  /** A line's points: a moment and each series' value then, null for a gap. */
  points?: ({ t: string } & Record<string, number | string | null>)[]
  /** Bars' categories: a label and each series' value. */
  categories?: ({ label: string } & Record<string, number | string | null>)[]
  references: { value: number; label?: string | null }[]
  tone?: 'series' | 'sign'
  zero?: boolean
  /** The tool calls and runs its figures come from. */
  source: string
}

/** A research task that comes back by itself (src/admin/agent_routines.py). */
export interface AgentRoutine {
  id: string
  name: string
  goal: string
  schedule: { every: 'trading_day' } | { every: 'week'; weekday: number; time: string }
  budget: { usd: number; backtests: number; hours: number }
  model: string | null
  effort: AgentEffort | null
  telegram: boolean
  enabled: boolean
  /** The research autopilot's: it works the research queue. */
  kind?: 'autopilot' | null
  created_at: string
  created_by: string | null
  /** Its last tasks; the autopilot's say the hypothesis each took (null: the queue was empty). */
  runs: { at: string; conversation: string; turn: string; hypothesis?: { id: string; title: string } | null }[]
  /** When it next comes back; the market's close may still hold it back. */
  next: string | null
}

export type AgentRoutineDraft = Pick<AgentRoutine, 'name' | 'goal' | 'schedule' | 'budget' | 'model' | 'effort' | 'telegram' | 'enabled' | 'kind'>

/** A routine ready to add: the operator changes what they like before saving. */
export interface AgentRoutineTemplate extends Pick<AgentRoutine, 'name' | 'goal' | 'schedule' | 'budget' | 'telegram' | 'kind'> {
  key: string
}

export type QueueState = 'waiting' | 'taken' | 'done' | 'dropped'

/** A hypothesis of the research queue (src/admin/research_queue.py), the operator's or a research task's. */
export interface QueueItem {
  id: string
  title: string
  hypothesis: string
  family: string
  rationale: string | null
  criteria: ExperimentCriterion[]
  motivated_by: string[]
  /** "operator", or who left it at a research task's end: "agent:<conversation>", "claude:<its token>". */
  by: string
  /** The research task that left it. */
  conversation_from: string | null
  /** What the operator filed it from: "autopsy:<run>". */
  source?: string | null
  state: QueueState
  order: number
  created_at: string
  updated_at: string | null
  taken_at?: string | null
  /** The task that took it, the experiment it became, and what it concluded. */
  conversation: string | null
  experiment: string | null
  conclusion: string | null
}

export interface ResearchQueue {
  revision: string
  /** In the order the autopilot takes them, then those taken, done or dropped, the newest first. */
  items: QueueItem[]
  /** The families tried long with nothing that held on later days: their hypotheses wait behind the others. */
  tired: string[]
  agent: boolean
  autopilot: { id: string; name: string; enabled: boolean } | null
  limits: { agent_waiting: number; per_conversation: number }
}

export type QueueDraft = Pick<QueueItem, 'title' | 'hypothesis' | 'family' | 'rationale' | 'motivated_by'> & { source?: string | null }

export type AgentVerdictTone = 'positive' | 'mixed' | 'negative' | 'neutral'

/** What the agent last concluded on a run, a rule, a day or a position, in one line (set_verdict). */
export interface AgentVerdict {
  /** run:<id>, rule:<id>, day:<YYYY-MM-DD>, position:<id>. */
  about: string
  tone: AgentVerdictTone
  line: string
  at: string
  conversation: string
  request: number
}

export interface AgentInputChange {
  id: string
  title: string | null
  before: boolean | number | string | null
  after: boolean | number | string
}

/** A setting of config.json a change of settings proposes, as a backtest names it. */
export interface AgentSettingChange {
  setting: string
  label: string
  unit: string
  group: string
  /** Its place in config.json, as the catalog names it. */
  path: string
  before: number | boolean | string
  after: number | boolean | string
}

/** A finished run a change of settings rests on. */
export interface AgentProposalRun {
  id: string
  name: string | null
  kind?: string | null
  from?: string | null
  to?: string | null
  changes?: Record<string, unknown>
  headline?: BacktestHeadline | null
}

/** An action on live trading the agent proposed: what it does, and what was seen when it was proposed. */
export interface AgentAction {
  kind: 'pause_entries' | 'resume_entries' | 'close_position' | 'restart' | 'rule_live' | 'rule_out_of_live'
  position_id?: string
  action?: string | null
  instrument_name?: string | null
  execution_time_open?: string | null
  services?: { id: string; name: string }[]
  rule?: { id: string; name: string; mode: string; indice: string }
}

export interface AgentProposal {
  id: string
  kind: 'script' | 'rule' | 'settings' | 'new_script' | 'new_rule' | 'action' | 'portfolio'
  request: number
  created_at: string
  status: 'proposed' | 'applied' | 'dismissed'
  title: string
  rationale: string
  /** A script's: the operator's script and its version the change was made on, Claude's that holds it. */
  script?: { id: string; name: string; base_version: number }
  draft?: { id: string; name: string; version: number; kind?: string }
  lines?: { added: number; removed: number }
  /** A new script's: its name and description once created. */
  new_script?: { name: string; description: string }
  /** A change of settings: each setting, and the runs it rests on; ``same``, those already at the value. */
  settings?: AgentSettingChange[]
  runs?: AgentProposalRun[]
  same?: string[]
  /** A rule's: the rule as it was, and what changes. */
  rule?: { id: string; name: string; mode: string; script_id: string; script_version: number }
  /** A new rule's: the rule as the store makes it, the script it runs (or the new script proposed before it). */
  new_rule?: {
    fields: Pick<TaRule, 'name' | 'asset' | 'side' | 'bars' | 'inputs' | 'alerts' | 'alert_calls' | 'indice'> & { history_days?: number | null }
    script: { id?: string; name: string; version: number; after_proposal?: string }
    mode: 'shadow' | 'off'
  }
  /** A portfolio's: its members with what each made alone, and what they made together when it was proposed. */
  portfolio?: {
    name: string
    members: { configuration: string; name: string; share: number; total_percent: number; worst_drawdown: number }[]
    capital: number
    loss_percent: number | null
    target_percent: number | null
    experiment: string | null
    screened: number
    sessions: number
    first: string | null
    last: string | null
    total_percent: number
    worst_drawdown: number
  }
  /** An action's: what it does; applied from its card until fresh_until, through the page's own confirmation. */
  action?: AgentAction
  fresh_until?: string
  changes?: {
    script_version?: number
    after_proposal?: string
    inputs?: AgentInputChange[]
    history_days?: { before: number | null; after: number | null }
    libraries?: { name: string; before: number | null; after: number }[]
  }
  result?: {
    script_id?: string
    version?: number
    name?: string
    rule_id?: string
    script_version?: number
    libraries?: { name: string; before: number | null; after: number }[]
    /** A change of settings saved: the file's revision, the backup of the one it replaced, the services to restart. */
    revision?: string
    backup?: string
    services?: string[]
    /** A change of a script put in the editor, unsaved. */
    into_editor?: boolean
    /** A portfolio kept. */
    portfolio_id?: string
    /** An action done: what its route answered. */
    entries_paused_since?: string | null
    status?: string
    position_id?: string
    mode?: string
  } | null
  settled_at?: string
  settled_by?: string | null
}

export interface AgentPending {
  request: number
  /** The answer's text so far, by block. */
  text: Record<string, string>
  /** The model's note so far, by block. */
  note: Record<string, string>
  /** A tool call being written: its input's length so far. */
  writing: { tool: string; chars: number } | null
}

export interface AgentConversation {
  id: string
  title: string
  subject: AgentSubject | null
  status: AgentStatus
  /** The model and effort it goes on with: its last request's. */
  model: string | null
  effort?: AgentEffort | null
  created_at: string
  updated_at: string
  usage: Record<string, number> | null
  cost_usd: number | null
  error: string | null
  /** Its size, in tokens, as its last answer left it. */
  context?: { tokens: number; model: string | null; at: string } | null
  requests: AgentRequest[]
  proposals: AgentProposal[]
  pending: AgentPending | null
  /** A research task's budget, progress and end. */
  task?: AgentTask | null
  /** What Claude did on it from outside WATA, the oldest first. */
  claude_work?: AgentClaudeWork[]
}

export interface AgentArtefact {
  at: string
  kind: 'run' | 'script' | 'rule' | 'experiment' | 'proposal' | 'applied' | 'dismissed' | 'memory'
  conversation: string
  /** The conversation's title. */
  title_of: string | null
  id: string
  tool?: string
  name?: string
  version?: number
  /** One of Claude's shadow rules: its mode when saved. */
  mode?: string
  proposal?: AgentProposal['kind']
  title?: string
  result?: AgentProposal['result']
  /** An entry of its memory: what was done to it. */
  action?: AgentMemoryAction
  /** "claude:<its token>" for a backtest Claude asked for a research task from outside WATA; absent: the agent's. */
  by?: string | null
}

/** The AI agent's memory (src/admin/agent_memory.py): entries kept between its conversations. */
export type AgentMemoryKind = 'preference' | 'lesson' | 'finding' | 'reference'

export type AgentMemoryAction =
  | 'created' | 'changed' | 'renamed' | 'forgotten' | 'restored' | 'locked' | 'unlocked' | 'paused' | 'resumed'

/** Who changes the memory: the operator, the agent, or Claude through the MCP endpoint (memory_write). */
export type AgentMemoryAuthor = 'operator' | 'agent' | 'claude'

/** How a finding held when it was last checked on days after its conclusion (memory_write's review). */
export interface AgentMemoryReview {
  status: 'holds' | 'weakening' | 'doubtful' | 'too_few_days'
  /** On how many days after its conclusion it was checked. */
  new_days: number
  /** The day it was checked (YYYY-MM-DD). */
  at: string
}

export interface AgentMemoryEntry {
  name: string
  kind: AgentMemoryKind
  /** The line its memory's list shows: what it is and when it matters. */
  description: string
  /** Markdown. */
  body: string
  /** The operator's: the agent and Claude read it, never change it. */
  locked: boolean
  /** Up by one at each change: a change is made from the revision read. */
  revision: number
  created_at: string
  created_by: AgentMemoryAuthor
  /** The conversation that wrote it, when the agent did. */
  created_in: string | null
  /** The MCP token Claude wrote it with, when Claude did. */
  created_via?: string | null
  updated_at: string
  updated_by: AgentMemoryAuthor
  updated_in: string | null
  updated_via?: string | null
  /** Its last read, and by whom: "agent:<conversation>", or the token Claude read it with. */
  read_at: string | null
  read_by: string | null
  /** A finding's: how it held when last checked on later days. */
  review?: AgentMemoryReview | null
}

/** What an entry is at one moment: what its history keeps before and after a change. */
export interface AgentMemoryVersion {
  kind: AgentMemoryKind
  description: string
  body: string
  locked: boolean
  review?: AgentMemoryReview | null
}

/** A line of the memory's history. */
export interface AgentMemoryChange {
  seq: number
  at: string
  action: AgentMemoryAction
  /** None for a pause. */
  name: string | null
  by: AgentMemoryAuthor
  /** The MCP token, when Claude made the change. */
  via?: string
  /** The operator's address. */
  address: string | null
  /** The agent's conversation, and its title. */
  conversation: string | null
  title_of: string | null
  request: number | null
  before: AgentMemoryVersion | null
  after: AgentMemoryVersion | null
  /** The name it had, for a rename. */
  from?: string
  /** Why it was forgotten. */
  why?: string
  /** The line whose version was brought back. */
  restored?: number
}

export interface AgentMemoryState {
  entries: AgentMemoryEntry[]
  /** The operator's pause of the agent's changes. */
  pause: { since: string; by: string | null } | null
  /** The agent on, and using its memory (admin.ai_agent.memory). */
  agent: boolean
  used: boolean
  kinds: AgentMemoryKind[]
  limits: { entries: number; description: number; body: number }
}

/** What the page's form sends. */
export interface AgentMemoryDraft {
  name: string
  kind: AgentMemoryKind
  description: string
  body: string
  locked: boolean
}

// ── LuxAlgo's Library (src/admin/routers/luxalgo.py), read through the admin ──

export interface LuxAlgoStatus {
  enabled: boolean
  signed_in: boolean
  account: string | null
  /** When the access token lapses, in seconds since 1970: the admin renews it before. */
  expires_at: number | null
  /** Why LuxAlgo would not renew the sign-in, until signed in again. */
  refused: string | null
}

export interface LuxAlgoFamily {
  key: string
  name: string
  concept_count?: number
  url?: string
}

export interface LuxAlgoIndicatorLine {
  slug: string
  name: string
  family: string
  description?: string
  date_displayed?: string
  url?: string
  /** LuxAlgo's preview picture of it, on its image host (luxalgoModel.ts previewImage). */
  image_url?: string
}

export interface LuxAlgoIndicatorList {
  total: number
  page: number
  page_size: number
  indicators: LuxAlgoIndicatorLine[]
}

export interface LuxAlgoSearchResult {
  kind: 'concept' | 'indicator'
  slug: string
  name: string
  family?: string
  description?: string
  url?: string
}

/** A script of WATA's taken from an indicator. */
export interface LuxAlgoTaken {
  id: string
  name: string
  made_by?: string | null
  version?: number
  taken_at?: string | null
  by?: string | null
}

export interface LuxAlgoIndicator {
  slug: string
  name: string
  author?: string
  family: string
  body_markdown?: string
  date_displayed?: string
  url?: string
  /** LuxAlgo's preview picture of it, on its image host. */
  image_url?: string
  concepts?: { slug: string; name: string; primary?: boolean }[]
  code?: { available: boolean }
  /** What WATA knows of it (src/admin/luxalgo_knowledge.py). */
  known: LuxAlgoKnown
}

/** A verdict as what WATA knows of an indicator says it. */
export interface LuxAlgoVerdict {
  tone: AgentVerdictTone
  line: string
  at?: string
  conversation?: string
}

/** What WATA's check found of an indicator (src/admin/luxalgo_compat.py). */
export interface LuxAlgoCompat {
  slug?: string
  name?: string | null
  /** runs: compiles and raises alerts; no_alerts: compiles, declares none; fails: does not compile; cut: read in part. */
  state: 'runs' | 'no_alerts' | 'fails' | 'cut'
  checked_at: string
  compiles?: boolean
  error?: string | null
  rules_errors?: string[]
  alertconditions?: string[]
  alert_calls?: number
  strategy?: boolean
  plots?: number
  inputs?: number
  /** Why a source was not checked whole. */
  why?: string
  /** Whether it can become a signal rule as it is (the Checked view's listing). */
  rule_check?: RuleCheckSummary | null
}

export interface LuxAlgoKnownRun {
  id: string
  name?: string | null
  script_id: string
  state?: BacktestState | null
  headline?: BacktestHeadline | null
  made_by?: string | null
  verdict?: LuxAlgoVerdict | null
}

export interface LuxAlgoKnownRule {
  id: string
  name: string
  mode: TaRuleMode
  made_by?: string | null
  script_id: string
  verdict?: LuxAlgoVerdict | null
  paper: { days: number; outside: number; last: { day: string; day_percent: number | null; trades: number | null; outside: boolean | null }[] }
}

/** What WATA knows of one of LuxAlgo's indicators: what it took, ran, runs, judged and checked. */
export interface LuxAlgoKnown {
  slug: string
  scripts: LuxAlgoTaken[]
  verdict: LuxAlgoVerdict | null
  compat: LuxAlgoCompat | null
  /** Whether it can become a signal rule as it is, from its newest report. */
  rule_check?: RuleCheckSummary | null
  runs: LuxAlgoKnownRun[]
  more_runs?: number
  rules: LuxAlgoKnownRule[]
}

/** The same, in short, for the Library's cards. */
export interface LuxAlgoKnownShort {
  slug: string
  scripts: LuxAlgoTaken[]
  verdict: LuxAlgoVerdict | null
  compat: LuxAlgoCompat | null
  rule_check?: RuleCheckSummary | null
  runs: number
  rules: { id: string; mode: TaRuleMode }[]
}

// ── the rule check: whether a script can become a signal rule as it is (src/admin/rule_checks.py) ──

import type { AlertCandidate, FindingLevel, RuleFinding, RuleVerdict } from '@/features/ta/engine/ruleCheck'
export type { AlertCandidate, FindingLevel, RuleFinding, RuleVerdict }

/** What a run test was run with: a rule's asset, side, bars, inputs and history. */
export interface RuleTestSettings {
  asset: string
  side: string
  bars: TaRuleBars
  inputs: Record<string, unknown>
  history_days: number | null
  /** The rule it was run as, when it was. */
  rule: string | null
}

export interface RuleTestDay {
  from: string
  to: string
  bars: number
  alerts: number
  milliseconds: number | null
}

/** A run test of a report, as the study kept it. */
export interface RuleTested {
  settings: RuleTestSettings
  at: string
  spoken?: string
  days?: RuleTestDay[]
  alerts?: { title: string; count: number; repeats: number; longest: number; share: number | null }[]
  checkpoints?: { planned: number; run: number; skipped: number; stopped: boolean }
  history?: { history_days: number; compared: number; differing: number } | null
  failure?: { message: string; file: string | null; line: number | null } | null
  seconds?: number
}

/** Whether a script, at a version, or a LuxAlgo source can become a signal rule as it is. */
export interface RuleCheckReport {
  digest: string
  about: { script?: { id: string; version: number }; luxalgo?: string; rule?: string } | null
  checked_at: string | null
  kind: 'indicator' | 'strategy' | 'library' | null
  pine_version: number | null
  alerts: { title: string | null; message: string | null; line: number }[]
  alert_calls: { message: string | null; line: number }[]
  candidates: AlertCandidate[]
  plots: string[]
  whole_because: string | null
  tradingview_rules: { line: number; column: number; severity: string; message: string; source: string }[]
  findings: (RuleFinding & { tested?: boolean; examples?: unknown[] })[]
  verdict: RuleVerdict
  tested: RuleTested | null
  tests: { settings: RuleTestSettings; at: string; verdict: RuleVerdict }[]
  /** A rule's report: whether the test shown was made as the rule runs. */
  as_rule?: boolean
}

/** A report in a few words: for the lists, the cards and going live. */
export interface RuleCheckSummary {
  verdict: RuleVerdict
  checked_at: string | null
  counts: Partial<Record<FindingLevel, number>>
  worst: { id: string; level: FindingLevel; message: string } | null
  tested_at: string | null
  tested_bars: string | null
  candidates: number
  /** A script's: the version it is of. */
  version?: number
  /** A rule's: whether it was tested as the rule runs. */
  as_rule?: boolean
}

/** The run tests asked and under way. */
export interface RuleChecksState {
  available: boolean
  queued: { about: RuleCheckReport['about']; settings: RuleTestSettings; asked_at: string }[]
  testing: { about: RuleCheckReport['about']; settings: RuleTestSettings } | null
  this_hour: number
  an_hour: number
  /** Reports being made in the background. */
  checking: number
  last_refusal: { about: RuleCheckReport['about']; message: string | null; at: string } | null
}

export interface RuleChecksListed {
  scripts: Record<string, RuleCheckSummary | null>
  rules: Record<string, RuleCheckSummary | null>
  state: RuleChecksState
}

/** A run test asked: its bars and asset, as a rule's. */
export interface RuleTestAsked {
  bars?: string
  asset?: string
  side?: 'bid' | 'ask'
  inputs?: Record<string, unknown>
  history_days?: number | null
}

/** The checks asked and under way. */
export interface LuxAlgoChecks {
  available: boolean
  queued?: string[]
  checking?: string | null
  this_hour?: number
  an_hour?: number
  added?: number
}

export interface LuxAlgoSource {
  slug: string
  name: string
  available: boolean
  /** Signed out, LuxAlgo gives its first lines alone. */
  complete: boolean
  source?: string
  shown_lines?: number
  total_lines?: number
  reason?: string
  chart_url?: string
  licence?: string
  owner?: string | null
}

export interface LuxAlgoConcept {
  slug: string
  name: string
  family?: string
  /** Its school within the family ("Trend-following systems"). */
  cluster?: string
  /** Its write-up, its title first. */
  content_markdown?: string
  url?: string
}

export interface LuxAlgoImported {
  id: string
  name: string
  version: number
  kind: TaScriptKind
  origin: ScriptOrigin
}

// ── a run checked against funded challenges (src/admin/propfirm_check.py, LuxAlgo's simulator) ──

/** What a run says of itself for the simulator: its trades as R-multiples. */
export interface PropFirmFigures {
  stoploss_percent: number
  trades: number
  days: number
  trades_per_day: number
  win_rate: number
  average_win_r: number | null
  average_loss_r: number | null
  r_series?: number[]
  notes: string[]
}

/** One challenge as LuxAlgo's simulator screens it. */
export interface PropFirmChallenge {
  firmId?: string
  firmName?: string
  challengeId?: string
  name: string
  productType?: string
  accountSize?: number
  currency?: string
  price?: number
  passPerAttempt: number
  passCiLow?: number
  passCiHigh?: number
  fundedProbability?: number
  expectedAttempts?: number
  expectedCost?: number
  evTotal?: number
  pEvPositive?: number
  meetsBar?: boolean
  flagIds?: string[]
  inferredFields?: string[]
}

export interface PropFirmAnswer {
  bar?: { minPassPerAttempt: number; requirePositiveEv?: boolean }
  passing?: PropFirmChallenge[]
  belowBar?: PropFirmChallenge[]
  excludedNotSimulatable?: number
  note?: string
  disclaimer?: string
  meta?: { seed?: number; paths?: number; engineVersion?: string }
  /** LuxAlgo's words, when it gave no structured answer. */
  text?: string
}

export interface PropFirmKept {
  asked_at: string
  bar: number
  asked: { tradesPerDay: number; riskMode: string; riskValue: number; productType: string; accountSizeMin?: number; accountSizeMax?: number }
  figures: Omit<PropFirmFigures, 'r_series'>
  answer: PropFirmAnswer
}

export interface PropFirmState {
  kept: PropFirmKept | null
  figures: PropFirmFigures | null
  /** Why the run cannot be checked. */
  refused: string | null
}

/** A trading day to come, as the trader will take it: whole, or closing early (13:00 in New York). */
export interface ProjectionDay {
  day: string
  kind: 'full' | 'early_close'
  /** From NYSE's rules, for a year the US calendar file does not hold yet. */
  estimated: boolean
  name?: string
  close_new_york?: string
}

/** A weekday to come the trader takes no entry on. */
export interface ProjectionSkipped {
  day: string
  why: 'us_closed' | 'config_closed'
  name: string
  estimated: boolean
}

/** A tested day of the run left out of its pace, and why. */
export interface ProjectionLeftOut {
  day: string
  why: 'us_closed' | 'closed_date' | 'after_guard' | 'after_empty'
  name: string | null
  estimated: boolean
}

/** The run's account, day by day, as the paths draw it (src/admin/run_projection.py). */
export interface ProjectionPace {
  days_used: string[]
  /** Each day's account growth (1.02: +2 %). */
  growths: number[]
  early_days_used: string[]
  /** Each day's morning, for a day that closes early. */
  early_growths: number[]
  left_out: ProjectionLeftOut[]
  trades_used: number
  partial_days: number
  held_past_early_sale: number
  geometric_mean_percent: number | null
  early_geometric_mean_percent: number | null
  account_return_percent: number | null
  sample: BacktestSample
  guard_day: string | null
  emptied: boolean
}

/** What the run page's "At this pace" draws: the run's pace and the trading days to come, two years. */
export interface BacktestProjection {
  usable: boolean
  why_not: string | null
  run_id: string
  from?: string
  to?: string
  capital?: number
  seed?: number
  market_timezone?: string
  calendar?: { until: string | null; estimated_from: string | null; error: string | null; config_unreadable: string[] }
  days?: ProjectionDay[]
  skipped?: ProjectionSkipped[]
  pace?: ProjectionPace
  notes?: string[]
}

export interface PropFirmAsked {
  risk_percent: number
  product_type: 'futures' | 'cfd'
  account_min?: number | null
  account_max?: number | null
}


// ── the server's disk (src/admin/disk.py, src/disk/) ──

export type DiskLevel = 'ok' | 'warning' | 'critical' | 'stale' | 'none'

/** The disk's level now, from its newest hourly sample (src/disk/levels.py). */
export interface DiskJudged {
  level: DiskLevel
  reason: string
  at?: string
  age_hours?: number
  total?: number
  available?: number
  free_percent?: number
  available_per_day?: number | null
  days_to_critical?: number | null
  thresholds?: { warning_free_percent: number; critical_free_percent: number; warning_days_left: number }
}

export type DiskRetentionKey =
  | 'saxo_retention_months'
  | 'capital_retention_months'
  | 'capital_day_files_days'
  | 'dukascopy_retain_days'
  | 'signal_cache_mb'
  | 'research_keep_days'
  | 'ta_monitoring_days'

export type DiskRetentions = Record<DiskRetentionKey, number>

export interface DiskFilesystem {
  mount: string
  paths: string[]
  total: number
  used: number
  free: number
  available: number
  inodes_total: number
  inodes_free: number
  wata: boolean
}

export interface DiskKind {
  id: string
  label: string
  family: string
  /** How it grows: trend, months, days, cap, backups. */
  model: string
  knob: DiskRetentionKey | null
  link: string | null
  note: string
  bytes: number | null
  share: number | null
  per_day: number | null
  pace_from: 'samples' | 'partitions' | 'days held' | null
  /** Its change over the last 7 days; null without a sample then. */
  week: number | null
  week_since: string | null
  retention: number | null
}

export interface DiskPoint {
  at: string
  available: number | null
  total: number | null
  families: Record<string, number>
}

export interface DiskDetails {
  tables: { name: string; bytes: number }[]
  partitions: Record<string, { name: string; month: string | null; bytes: number }[]>
  database_bytes: number | null
  logs: { service: string; bytes: number }[]
  log_cap: number
  releases: { version: string; bytes: number }[]
  dumps: { file: string; day: string; full: boolean; bytes: number }[]
  day_files: Record<string, { days: number; first: string; last: string }>
  docker: { images?: number; build_cache?: number; containers?: number; volumes?: number; reclaimable?: Record<string, number | null> } | null
  host_folders: Record<string, number>
}

export interface DiskOverview {
  judged: DiskJudged
  retentions: { values: DiskRetentions; bounds: Record<DiskRetentionKey, [number, number]> }
  horizons: number[]
  max_horizon_days: number
  sample: {
    at: string
    took_seconds: number | null
    errors: Record<string, string>
    filesystems: DiskFilesystem[]
    trend: { available_per_day: number | null; over_days: number; samples: number } | null
    samples: number
    first_at: string
  } | null
  kinds: DiskKind[]
  families: { name: string; bytes: number }[]
  series: DiskPoint[]
  details: Partial<DiskDetails>
}

export interface DiskProjection {
  at: string
  today: string
  total: number
  available: number
  retentions: DiskRetentions
  current: DiskRetentions
  /** The retentions asked that differ from those set now. */
  asked: Partial<DiskRetentions>
  thresholds: { warning_free_percent: number; critical_free_percent: number }
  kinds: { id: string; now: number | null; per_day: number | null; pace_from: string | null; retention: number | null; steady: [number, number] | null }[]
  horizons: { days: number; date: string; available: number; free_percent: number | null; kinds: Record<string, number> }[]
  series: { days: number; date: string; available: number; free_percent: number; families: Record<string, number> }[]
  days_to_warning: number | null
  days_to_critical: number | null
  look_days: number
}

/** A cleanup the Disk page may ask (src/admin/disk_cleanups.py). */
export type DiskCleanupId = 'server' | 'signal_cache' | 'former'

/** What watadeploy's last cleanup did (src/release/host.py `cleanup`). */
export interface DiskCleanupRecord {
  id: string
  by: string
  request?: string | null
  started_at?: string
  finished_at?: string
  removed: string[]
  images_bytes: number | null
  build_cache_bytes: number | null
  errors?: string[]
  error?: string
}

/** Why watadeploy keeps a release: the newest three, a container pinned to it, a container made from its compose
 * files, or a rollback that may go back to its image. */
export type DiskKeptWhy = 'newest' | 'pinned' | 'created' | 'rollback' | 'python'

export interface DiskKeptRelease {
  version: string
  why: DiskKeptWhy[]
  containers: string[]
}

export interface DiskCleanupOffer {
  id: DiskCleanupId
  /** What it would give back, as far as the admin can tell; null when it cannot. */
  bytes: number | null
  /** Docker says what it gave back only once done: the estimate is a most. */
  up_to?: boolean
  available: boolean
  why_not: string | null
  releases?: { version: string; bytes: number | null }[]
  /** The releases watadeploy keeps, and why (src/release/host.py kept_releases); null from a watadeploy that does not say. */
  kept?: DiskKeptRelease[] | null
  build_cache?: number | null
  waiting?: { id: string; state: string; at: string } | null
  last?: DiskCleanupRecord | null
  files?: number
  limit?: number | null
  runs?: number
}

export interface DiskCleanups {
  items: DiskCleanupOffer[]
  actions_enabled: boolean
}


// ── A signal rule's days side by side: its real trades, its paper days, its backtest and the calibrated one ──
// (src/admin/live_check.py, src/admin/live_check_service.py; GET /api/ta/rules/{id}/live-check)

export type LiveCheckTrack = 'backtest' | 'calibrated' | 'paper' | 'live'

export interface LiveCheckFigures {
  trades: number
  /** The trades' results summed, in points of the turbo: what the bridge adds up. */
  sum: number
  /** The same results compounded, as a day's result is. */
  compounded: number
  entry_signals: number
  unkeyed: number
}

export interface LiveCheckBucket {
  id: string
  label: string
  points: number
  trades: number
  /** The keys of its trades: a day's own answer only. */
  keys?: string[]
}

export interface LiveCheckSegment {
  from: LiveCheckTrack
  to: LiveCheckTrack
  /** The days summed: over several days only. */
  days?: number
  start: { trades: number; sum: number; compounded?: number }
  end: { trades: number; sum: number; compounded?: number }
  buckets: LiveCheckBucket[]
}

export interface LiveCheckBridge {
  to_paper: LiveCheckSegment | null
  to_live: LiveCheckSegment | null
  calibrated: Record<'backtest' | 'calibrated' | 'live', { trades: number; sum: number; compounded: number }> | null
}

export interface LiveCheckAgreement {
  same_bar: number
  other_bar: number
  not_replayed: number
  not_raised: number
}

export interface LiveCheckDayLine {
  day: string
  present: LiveCheckTrack[]
  figures: Partial<Record<LiveCheckTrack, LiveCheckFigures>>
  agreement: LiveCheckAgreement | null
  runs: Partial<Record<'backtest' | 'calibrated' | 'paper', string | null>>
  gap: { against: LiveCheckTrack; points: number } | null
  bridge: LiveCheckBridge
}

export interface LiveCheckStrategyCheck {
  id: string
  state: 'pass' | 'fail' | 'note'
  detail: string
}

export interface LiveCheckStrategy {
  same: boolean
  checks: LiveCheckStrategyCheck[]
}

export interface LiveCheckMeasure {
  count: number
  median: number | null
  p90: number | null
}

export interface LiveCheckValues {
  signal_delay_seconds?: number
  execution?: string
  capital?: number
}

export interface LiveCheckCalibration {
  values: LiveCheckValues
  template: { signal_delay_seconds?: number | null; execution?: string | null; capital?: number | null }
  measured: {
    signal_delay_seconds: LiveCheckMeasure
    entry_slippage_percent: LiveCheckMeasure
    exit_slippage_percent: LiveCheckMeasure
    trades: number
  }
  said: string[]
  template_run: string
  orders?: { from: string | null; to: string | null; measures: Record<string, number> }
}

export interface LiveCheckHistoryLine {
  at: string
  template: string
  values: LiveCheckValues
  template_values: LiveCheckCalibration['template']
  measured: LiveCheckCalibration['measured']
  said: string[]
  run: string | null
  error?: string | null
}

export interface LiveCheckTotals {
  tracks: Partial<Record<LiveCheckTrack, { days: number; trades: number; sum: number; mean: number | null; compounded: number }>>
  to_paper: LiveCheckSegment | null
  to_live: LiveCheckSegment | null
  calibrated:
    | ({ days: number; closed_percent: number | null } & Record<'backtest' | 'calibrated' | 'live', { trades: number; sum: number }>)
    | null
  agreement: (LiveCheckAgreement & { days: number; raised: number; same_bar_percent: number | null }) | null
}

export interface LiveCheckRule {
  id: string
  name: string
  mode: TaRule['mode']
  live_since?: string | null
  bars: TaRule['bars']
}

export interface LiveCheck {
  rule: LiveCheckRule
  link: { configuration: string; set_at: string; found: boolean; nightly: { on: boolean; from: string | null } } | null
  strategy: LiveCheckStrategy | null
  template: { id: string; name: string | null; from: string | null; to: string | null; headline: BacktestHeadline | null; stale?: boolean } | null
  calibrated: {
    run: string | null
    template: string
    values: LiveCheckValues
    asked_at: string
    day?: string
    error: string | null
    settled: boolean
    state: BacktestState | null
  } | null
  period: { from: string; to: string }
  /** False when the database could not be read: the live side is then unknown. */
  database: boolean
  tolerance_seconds: number
  days: LiveCheckDayLine[]
  summary: LiveCheckTotals
  calibration: { now: LiveCheckCalibration | null; history: LiveCheckHistoryLine[] }
}

export interface LiveCheckSignalSide {
  fate?: string
  reason?: string | null
  rule?: string | null
  mode?: string
  position_id?: string
  /** The address of the signal's own page (live): its uuid, or `engine-<id>`. */
  ref?: string | null
  engine?: { outcome: string | null; raised_seconds: number | null; sent_seconds: number | null }
  trader?: { outcome: string | null; reason: string | null; decided_seconds: number | null } | null
}

export interface LiveCheckSignal {
  key: string
  at: string | null
  closed_at: string | null
  action: string | null
  title: string | null
  /** A signal the engine raised at another bar than the replay, paired within the tolerance. */
  near: { key: string; seconds: number } | null
  backtest?: LiveCheckSignalSide | null
  calibrated?: LiveCheckSignalSide | null
  paper?: LiveCheckSignalSide | null
  live?: LiveCheckSignalSide | null
  why_not_raised: string | null
}

export interface LiveCheckTrade {
  key: string | null
  id: string | number | null
  direction: string | null
  turbo: { uic: number | null; description: string | null }
  decided_at: string | null
  filled_at: string | null
  entry_price: number | null
  exit_at: string | null
  exit_price: number | null
  exit_reason: string | null
  exit_group: string
  result: number | null
  best: number | null
  worst: number | null
  units: number | null
  flags: string[]
  /** A real trade's: the price its sale was decided on, the ask it was sized on, from its bar's close to its order. */
  decided_price?: number | null
  decided_on?: string | null
  ask_decided?: number | null
  order_seconds?: number | null
  entry_slippage_percent?: number | null
  exit_slippage_percent?: number | null
  delay_percent?: number | null
}

export interface LiveCheckTradeRow {
  key: string
  at: string | null
  action: string | null
  title: string | null
  near: { key: string; seconds: number } | null
  same_turbo: boolean | null
  backtest?: LiveCheckTrade | null
  calibrated?: LiveCheckTrade | null
  paper?: LiveCheckTrade | null
  live?: LiveCheckTrade | null
}

export interface LiveCheckDay {
  rule: LiveCheckRule
  database: boolean
  day: string
  present: LiveCheckTrack[]
  tolerance_seconds: number
  figures: Partial<Record<LiveCheckTrack, LiveCheckFigures>>
  signals: LiveCheckSignal[]
  trades: LiveCheckTradeRow[]
  bridge: LiveCheckBridge
  agreement: LiveCheckAgreement | null
  runs: Partial<Record<'backtest' | 'calibrated' | 'paper', string | null>>
}

export interface LiveCheckCandidate {
  configuration: string
  run: string
  name: string | null
  from: string | null
  to: string | null
  headline: BacktestHeadline | null
  strategy: LiveCheckStrategy
}

/** Where a protection is set: a key of config.json (its catalog group and path) or a page. */
export type ProtectionLink = ConfigKeyLink | { href: string }

/**
 * One of a rule's protections (src/admin/live_safety.py): ``pass`` on and able to act, ``open`` off (the operator's
 * choice) or not known, ``fail`` something to see to.
 */
export interface Protection {
  id: string
  label: string
  state: 'pass' | 'open' | 'fail'
  detail: string
  link: ProtectionLink | null
}

/** What the account buys under the live settings, against the entries of the rule's backtest or its days on paper. */
export interface ProtectionFunds {
  /** The account's value at the last daily report. */
  value: number | null
  share_percent: number
  safety_units: number
  /** The dearest ask an order at full scale pays. */
  dearest_ask: number | null
  entries: number
  affordable: number | null
  affordable_without_safety: number | null
  needed_for_all: number | null
  needed_for_most: number | null
  most_percent: number
  dearest_entry_ask: number | null
  source: { kind: 'backtest' | 'paper'; run_id?: string; name?: string | null; first_day?: string | null; last_day?: string | null } | null
}

export interface RuleProtections {
  rule: string
  checks: Protection[]
  funds: ProtectionFunds | null
  read_at: string
}

/**
 * What failed in the interface, as `POST /api/client-errors` takes it (`src/admin/client_errors.py`): the error in
 * words, where ioiti-ui caught it (the shell's boundary or the router's error page), and the page's path.
 */
export interface ClientErrorBody {
  source: 'boundary' | 'route'
  /** The page's path, never its query. */
  path: string
  name: string
  message: string
  stack?: string
  component_stack?: string
}

// ── the servers WATA runs on (internal/cluster/state.go, internal/admin/cluster) ──

export interface ClusterMember {
  name: string
  address: string
  key: string
  vote_only?: boolean
  /** Left behind as another was made to lead: it has to join again. */
  lost?: boolean
}

export interface ClusterContainer {
  name: string
  /** Docker's word: running, exited, restarting… */
  state: string
  release: string
  /** In Docker's words: "Up 3 hours". */
  since: string
}

export interface ClusterMachine {
  disk_free_percent: number
  memory_free_percent?: number
  containers: ClusterContainer[]
}

export interface ClusterVote {
  by: 'bucket' | 'servers'
  at?: string
  milliseconds: number
  error?: string
  voters?: number
}

/** What a server says of itself to the others. */
export interface ClusterOwn {
  at: string
  /** Its programs may act. */
  leads?: boolean
  online: boolean
  saxo: boolean
  refusal?: string
  vote: ClusterVote
  doing?: string
  machine?: ClusterMachine
}

export interface ClusterState {
  /** In no cluster: nothing else is said but the release, and how far setting one up is. */
  alone?: boolean
  at: string
  server: string
  release: string
  /** Its programs may act. */
  leads: boolean
  online: boolean
  /** The one that leads, or led last, by what was voted. */
  leader?: string
  term?: number
  ready?: string
  hold?: boolean
  refusal?: string
  vote: ClusterVote
  members: ClusterMember[]
  reached?: Record<string, { at?: string; milliseconds: number; release?: string; error?: string; ahead_milliseconds: number; own?: ClusterOwn }>
  history?: { at: string; term: number; from?: string; to: string; how: string }[]
  /** The server that asks to come in. */
  coming?: { name: string; address: string; key: string; vote_only?: boolean; seen_from: string; at: string } | null
  database: { primary: boolean; silent?: boolean; behind?: Record<string, number>; doing?: string }
  saxo: boolean
  machine?: ClusterMachine | null
  beginning?: { lines: string[]; error?: string; done: boolean; at: string } | null
  /** It has no part in the cluster any more, as `refusal` says: it has to join again. */
  left_behind?: boolean
  /** It votes alone since it was told to lead by force, and could not in time: it leads by such an order only. */
  by_order?: boolean
}

export interface ClusterCheck {
  name: 'reached' | 'database' | 'files' | 'release' | 'clocks' | 'vote' | 'internet' | 'disk' | 'takeover'
  state: 'pass' | 'fail' | 'open'
  detail: string
}

export interface ClusterServer {
  name: string
  /** It would take over now. */
  able: boolean
  /** What keeps it from it, when it would not. */
  why?: string
  checks: ClusterCheck[]
}

export interface ClusterView {
  available: boolean
  error: string | null
  actions_enabled: boolean
  state: ClusterState | null
  judged: { title: string; then: string; trouble: string; grave: boolean; servers: ClusterServer[] } | null
  /** Why the lead had better not be moved now. */
  holds: string | null
}

/** What a cluster is set up with; the bucket's fields are for one that votes there. */
export interface NewCluster {
  name: string
  address: string
  vote_by: 'bucket' | 'servers'
  endpoint: string
  region: string
  bucket: string
  folder: string
  key_id: string
  secret_key: string
}

// ── the documentation (GET /api/docs, internal/admin/docs) ──

/** A page of WATA's documentation, as a list of them says it. */
export interface DocListed {
  section: string
  page: string
  title: string
  /** What it is about, in a sentence. */
  summary: string
}

/** Its contents: the sections and their pages, in the order they are read. */
export interface Docs {
  title: string
  summary: string
  sections: {
    id: string
    title: string
    /** `explains`: the pages of the console each is about ("/exits"). */
    pages: (DocListed & { explains: string[] })[]
  }[]
}

/** A part of a page that answers a search; `heading` and `anchor` are null for what a page begins with. */
export interface DocFound extends DocListed {
  heading: string | null
  anchor: string | null
  excerpt: string
}

/** A page whole: its text in Markdown, whose links and pictures already lead where the console has them. */
export interface DocWhole extends DocListed {
  explains: string[]
  text: string
  /** The pictures of its text, by their address. */
  pictures: Record<string, { width: number; height: number; dark: string | null }>
  previous: DocListed | null
  next: DocListed | null
}
