// What a backtest's settings are called where the sentence of the form has no room, and how one is found among them. Pure.

import type { BacktestField } from '@/lib/types'

/** Each setting in two or three words, where the form has the room of a sentence (held to the server's, settingNames.test.ts). */
export const SHORT: Record<string, string> = {
  max_signal_age_seconds: 'signal age',
  trading_start_hour: 'entries from',
  trading_end_hour: 'entries until',
  risky_start_hour: 'risky hour',
  risky_start_minute: 'risky minute',
  market_timezone: 'hours of',
  cooldown_after_loss_minutes: 'cooldown',
  max_trades_per_day: 'entries a day',
  max_consecutive_losses: 'losses in a row',
  max_drawdown_from_day_best_percent: 'fall from the day’s best',
  pause_below_balance_eur: 'account floor',
  pause_after_drawdown_percent: 'account drawdown',
  min_confidence: 'confidence',
  news_window: 'US releases',
  news_minutes_before: 'before a release',
  news_minutes_after: 'after a release',
  news_minutes_after_fomc: 'after an FOMC',
  news_fomc: 'FOMC',
  news_cpi: 'CPI',
  news_nfp: 'NFP',
  news_pce: 'PCE',
  news_ppi: 'PPI',
  news_retail: 'retail sales',
  news_gdp: 'GDP',
  news_jolts: 'JOLTS',
  limit_reference: 'limit from',
  limit_percent: 'limit',
  limit_wait_seconds: 'limit waits',
  limit_unfilled: 'limit unfilled',
  limit_paid: 'limit pays',
  no_entry_above_day_profit: 'no entry above',
  max_day_loss: 'no entry below',
  size_to_day_loss: 'sized to the day’s loss',
  stop_overshoot_percent: 'past the stop',
  day_profit_target: 'day’s target',
  close_position_time: 'all sold at',
  stoploss_percent: 'stop-loss',
  max_profit_percent: 'take-profit',
  trailing_enabled: 'trailing stop',
  trailing_activation_percent: 'trailing armed at',
  trailing_drawdown_percent: 'trailing sells after',
  first_target_percent: 'first part at',
  first_share_percent: 'first part of',
  rest_stop: 'rest’s stop',
  rest_stop_percent: 'rest’s stop at',
  news_flatten_minutes_before: 'sold before a release',
  wait_for_fresh_quote: 'fresh quote first',
  index_between_quotes: 'index exits',
  close_on_refused_entry: 'refused entry sells',
  turbo_min_price: 'turbos from',
  max_spread_percent: 'spread',
  turbo_max_price: 'turbos up to',
  funds_percent: 'funds used',
  reserve_cash_percent: 'cash kept',
  safety_units: 'safety turbos',
  funds_retry_percent: 'funds retry',
  funds_retries: 'funds retries',
  time_scaling_enabled: 'sized by hour',
  confidence_enabled: 'sized by confidence',
  capital: 'account',
  execution: 'fills',
  signal_delay_seconds: 'signal delay',
  order_seconds: 'order time',
  close_wait_seconds: 'wait after a sale',
  stop_fill: 'stops fill at',
  fill_price: 'priced at',
  slippage: 'slippage',
  exit_slippage_percent: 'exit slippage',
  fill_noise_percent: 'fill noise',
  fill_noise_seed: 'noise draw',
  commission_per_order: 'commission an order',
  commission_percent: 'commission',
  history_days: 'history',
  restart_time: 'engine restart',
}

/** A setting in two or three words: its own, or its label for one that has none yet. */
export function shortName(field: Pick<BacktestField, 'name' | 'label'>): string {
  return SHORT[field.name] ?? field.label
}

const wordsOf = (text: string) => text.toLocaleLowerCase().split(/[^\p{L}\p{N}]+/u).filter(Boolean)

/** Whether a setting, or a part of the form, is one of those typed for: each word begins one of its own. */
export function matches(text: string, search: string): boolean {
  const words = wordsOf(text)
  return wordsOf(search).every((typed) => words.some((word) => word.startsWith(typed)))
}

/** Everything a setting may be looked for by: its label, its short name, its key of a run, the group it is in. */
export function searchedAs(field: Pick<BacktestField, 'name' | 'label'>, group: string): string {
  return `${field.label} ${shortName(field)} ${field.name} ${group}`
}
