// A real position on the chart of the turbo it bought, as the price recorder kept it (the backtests draw their
// trades the same way, features/backtests/tradeChart.ts): the signal that opened it, where it was bought and
// sold, and over the bid while it was held, the price paid, the best and worst it reached, and the level its
// close reason names. Pure: each at its own moment, which the chart puts on the bar that holds it.

import type { StatusTone } from 'ioiti-ui'
import type { CandleLine } from 'ioiti-ui/candles'

import { momentOf } from '@/features/prices/chartData'
import type { ChartMark } from '@/features/prices/chartData'
import type { Position, PositionChartRefs, PriceBarRow } from '@/lib/types'

/** The length of the recorder's bars. */
const BAR_MS = 10_000

/** The level a close reason names, as a price of the turbo: a stop-loss, a take-profit, a trailing stop's peak. */
export function reasonLevel(reason: string | null, openPrice: number | null): { label: string; price: number } | null {
  if (!reason || !openPrice) return null
  const stop = /Stoploss \((-?\d+(?:\.\d+)?)%\)/.exec(reason)
  if (stop) return { label: `Stop-loss ${stop[1]} %`, price: openPrice * (1 + Number(stop[1]) / 100) }
  const take = /Takeprofit \((-?\d+(?:\.\d+)?)%\)/.exec(reason)
  if (take) return { label: `Take-profit +${take[1]} %`, price: openPrice * (1 + Number(take[1]) / 100) }
  const peak = /Trailing Stop: peak (-?\d+(?:\.\d+)?)%/.exec(reason)
  if (peak) return { label: `Trailing stop's peak +${peak[1]} %`, price: openPrice * (1 + Number(peak[1]) / 100) }
  return null
}

/** The signal, the purchase and the sale, at their moments. */
export function positionMarkers(position: Position, signal: PositionChartRefs['signal']): ChartMark[] {
  const marks: ChartMark[] = []
  const signalled = momentOf(signal?.signal_timestamp)
  if (signalled !== null && signal) {
    const long = signal.action === 'long'
    marks.push({
      id: 'signal', t: signalled, shape: long ? 'arrowUp' : 'arrowDown', tone: 'neutral',
      label: `Signal ${signal.action}`, position: long ? 'below' : 'above',
    })
  }
  const opened = momentOf(position.execution_time_open)
  if (opened !== null && position.position_open_price !== null) {
    marks.push({
      id: 'bought', t: opened, shape: 'arrowUp', tone: 'info', label: `Bought ${position.position_open_price}`,
      position: 'below', price: position.position_open_price,
    })
  }
  const closed = momentOf(position.execution_time_close)
  const result = position.position_total_performance_percent
  if (closed !== null && position.position_close_price !== null && result !== null) {
    const tone: StatusTone = result > 0 ? 'success' : result < 0 ? 'danger' : 'neutral'
    marks.push({
      id: 'sold', t: closed, shape: 'arrowDown', tone,
      label: `Sold ${position.position_close_price} (${result > 0 ? '+' : ''}${result.toFixed(2)} %)`,
      position: 'above', price: position.position_close_price,
    })
  }
  return marks
}

/** The lines over the bid while the position was held: the price paid, its best and worst, its close's level. */
export function positionLines(position: Position, bars: readonly PriceBarRow[]): CandleLine[] {
  const opened = momentOf(position.execution_time_open)
  const closed = momentOf(position.execution_time_close)
  const open = position.position_open_price
  if (opened === null || closed === null || !open) return []
  // From the ten seconds before the purchase to those of the sale.
  const held = bars.map((bar) => bar[0] * 1000).filter((t) => t + BAR_MS > opened - BAR_MS && t <= closed)
  if (held.length === 0) return []
  const line = (key: string, label: string, price: number, kind: CandleLine['kind']): CandleLine => ({
    key, label, kind, points: held.map((t) => ({ t, value: price })),
  })
  const lines = [line('bought', 'Bought', open, 'level')]
  const best = position.position_max_performance_percent
  const worst = position.position_min_performance_percent
  if (best !== null && best > 0) lines.push(line('best', 'Best', open * (1 + best / 100), 'band'))
  if (worst !== null && worst !== undefined && worst < 0) lines.push(line('worst', 'Worst', open * (1 + worst / 100), 'band'))
  const level = reasonLevel(position.position_close_reason, open)
  if (level) lines.push(line('reason', level.label, level.price, 'compare'))
  return lines
}

/** The moments the position is brought into view with: from a little before the signal to a little after the sale. */
export function positionFocus(position: Position, signal: PositionChartRefs['signal'], marginSeconds = 300): { from: number; to: number } | null {
  const opened = momentOf(position.execution_time_open)
  const closed = momentOf(position.execution_time_close)
  if (opened === null || closed === null) return null
  const start = Math.min(opened, momentOf(signal?.signal_timestamp) ?? opened)
  return { from: start - marginSeconds * 1000, to: closed + marginSeconds * 1000 }
}
