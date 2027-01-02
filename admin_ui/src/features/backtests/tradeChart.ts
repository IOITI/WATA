import { formatPercent } from 'ioiti-ui'

import type { CandleLine, CandleLinePoint } from 'ioiti-ui/candles'

import type { BacktestTrade, PriceBarRow } from '@/lib/types'

import { restStop } from './ownRules'

/**
 * One trade on the chart of the turbo it bought: the levels that could have
 * sold it, drawn over the bid while it was held. Pure.
 */

export interface ExitSettings {
  stoploss_percent: number
  max_profit_percent: number
  trailing_enabled: boolean
  trailing_activation_percent: number
  trailing_drawdown_percent: number
  day_profit_target: number
  /** Of a run that sells in two parts: where the stop of the rest goes. */
  first_target_percent: number
  rest_stop: string | null
  rest_stop_percent: number
}

export function exitSettings(settings: Record<string, unknown>): ExitSettings {
  const number = (name: string, fallback: number) => (typeof settings[name] === 'number' ? (settings[name] as number) : fallback)
  return {
    stoploss_percent: number('stoploss_percent', -15),
    max_profit_percent: number('max_profit_percent', 60),
    trailing_enabled: settings.trailing_enabled === true,
    trailing_activation_percent: number('trailing_activation_percent', 5),
    trailing_drawdown_percent: number('trailing_drawdown_percent', 8),
    day_profit_target: number('day_profit_target', 1.7),
    first_target_percent: number('first_target_percent', 0),
    rest_stop: typeof settings.rest_stop === 'string' ? settings.rest_stop : null,
    rest_stop_percent: number('rest_stop_percent', 0),
  }
}

export interface TradeLevel {
  id: 'stop' | 'first_target' | 'rest_stop' | 'take_profit' | 'day_target'
  label: string
  price: number
  percent: number
}

/** The levels as the chart names them beside their price: the page lists them in full. */
const LINE_LABEL: Record<TradeLevel['id'], string> = {
  stop: 'Stop-loss', first_target: 'First target', rest_stop: 'Stop of the rest', take_profit: 'Take-profit', day_target: 'Day\'s target',
}

/** The fixed levels of a trade: its stop-loss, its take-profit, where the day's target was met, and those of a run that sells in two parts. */
export function tradeLevels(trade: BacktestTrade, settings: ExitSettings): TradeLevel[] {
  const open = trade.entry.price
  const needed = ((1 + settings.day_profit_target / 100) / (1 + trade.day_percent_before / 100) - 1) * 100
  const first = settings.first_target_percent
  const rest = restStop(trade, settings)
  return [
    ...(first > 0 ? [{ id: 'first_target' as const, label: `First target ${formatPercent(first, true)}`, price: open * (1 + first / 100), percent: first }] : []),
    ...(rest ? [{ id: 'rest_stop' as const, label: `Stop of the rest ${formatPercent(rest.percent, true)}, once the first part was sold`, price: rest.price, percent: rest.percent }] : []),
    { id: 'stop', label: `Stop-loss ${formatPercent(settings.stoploss_percent, true)}`, price: open * (1 + settings.stoploss_percent / 100), percent: settings.stoploss_percent },
    {
      id: 'take_profit', label: `Take-profit ${formatPercent(settings.max_profit_percent, true)}`,
      price: open * (1 + settings.max_profit_percent / 100), percent: settings.max_profit_percent,
    },
    { id: 'day_target', label: `Day's target (${formatPercent(needed, true)} for this trade)`, price: open * (1 + needed / 100), percent: needed },
  ]
}

function performance(open: number, bid: number): number {
  return Math.round((bid * 100 / open - 100) * 100) / 100
}

/**
 * The trailing stop as the monitor moved it: armed once the best result
 * reached its activation, then the best less its drawdown, at each ten
 * seconds the trade was held. Null where it was not armed.
 */
export function trailingLevel(trade: BacktestTrade, bars: readonly PriceBarRow[], settings: ExitSettings): CandleLinePoint[] {
  if (!settings.trailing_enabled) return []
  const open = trade.entry.price
  const opened = Date.parse(trade.entry.filled_at) / 1000
  const closed = Date.parse(trade.exit.filled_at) / 1000
  const points: CandleLinePoint[] = []
  let best = 0
  for (const bar of bars) {
    const start = bar[0]
    if (start + 10 <= opened - 10 || start > closed) continue
    best = Math.max(best, performance(open, bar[2]))
    if (best >= settings.trailing_activation_percent) {
      points.push({ t: start * 1000, value: open * (1 + (best - settings.trailing_drawdown_percent) / 100) })
    }
  }
  return points
}

/**
 * The lines drawn over the turbo's bid for a trade: what it was bought at,
 * its stop, the day's target, its take-profit when it is near enough to be
 * seen without flattening the prices, and the trailing stop as it moved.
 */
export function tradeLines(trade: BacktestTrade, bars: readonly PriceBarRow[], settings: ExitSettings): CandleLine[] {
  const opened = Date.parse(trade.entry.filled_at) / 1000
  const closed = Date.parse(trade.exit.filled_at) / 1000
  const held = bars.filter((bar) => bar[0] + 10 > opened - 10 && bar[0] <= closed)
  if (held.length === 0) return []
  const line = (key: string, label: string, price: number, kind: CandleLine['kind'], over = held): CandleLine => ({
    key, label, kind, points: over.map((bar) => ({ t: bar[0] * 1000, value: price })),
  })
  const parted = restStop(trade, settings)
  const from = parted ? Date.parse(parted.from) / 1000 : Infinity
  // Each stop where it stood: its own until the first part was sold, then the rest's.
  const until: Partial<Record<TradeLevel['id'], PriceBarRow[]>> = {
    stop: held.filter((bar) => bar[0] < from),
    rest_stop: held.filter((bar) => bar[0] + 10 > from),
  }
  const lows = Math.min(...held.map((bar) => bar[3]))
  const highs = Math.max(...held.map((bar) => bar[2]))
  const span = Math.max(highs - lows, trade.entry.price * 0.02)
  const near = (price: number) => price >= lows - 2 * span && price <= highs + 2 * span
  const lines = [line('bought', 'Bought', trade.entry.price, 'level')]
  for (const level of tradeLevels(trade, settings)) {
    if (level.id === 'take_profit' && !near(level.price)) continue
    const over = until[level.id] ?? held
    if (over.length > 0) lines.push(line(level.id, LINE_LABEL[level.id], level.price, 'band', over))
  }
  const { limit } = trade.entry
  if (limit) {
    const arrived = Date.parse(limit.arrived_at) / 1000
    const waited = bars.filter((bar) => bar[0] + 10 > arrived && bar[0] <= opened)
    if (waited.length > 1) lines.push(line('limit', 'Limit, on the ask', limit.price, 'band', waited))
  }
  const trailing = trailingLevel(trade, held, settings)
  if (trailing.length > 0) lines.push({ key: 'trailing', label: 'Trailing stop', points: trailing })
  return lines
}

/** The result of a trade at each ten seconds it was held, for the chart of its path. */
export function tradePath(trade: BacktestTrade, bars: readonly PriceBarRow[]): { t: number; value: number }[] {
  const opened = Date.parse(trade.entry.filled_at) / 1000
  const closed = Date.parse(trade.exit.filled_at) / 1000
  return bars
    .filter((bar) => bar[0] + 10 > opened - 10 && bar[0] <= closed)
    .map((bar) => ({ t: bar[0], value: performance(trade.entry.price, bar[4]) }))
}
