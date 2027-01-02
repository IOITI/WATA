// A real position on the chart of the turbo it bought, as the price recorder kept it (the backtests draw their
// trades the same way, features/backtests/tradeChart.ts): the signal that opened it, where it was bought and
// sold, and over the bid while it was held, the price paid, the best and worst it reached, and the level its
// close reason names; of one still open, the price paid and where WATA sells it. Pure: each at its own moment, which
// the chart puts on the bar that holds it.

import { formatPercent } from 'ioiti-ui'
import type { StatusTone } from 'ioiti-ui'
import type { CandleLine } from 'ioiti-ui/candles'

import { momentOf } from '@/features/prices/chartData'
import type { ChartMark } from '@/features/prices/chartData'
import { capital } from '@/lib/sentence'
import type { ExitLevel, Position, PositionChartRefs, PriceBarRow } from '@/lib/types'

import { EXIT_NAMES, sellingLevels } from './exits'

/** The length of the recorder's bars. */
const BAR_MS = 10_000
/** How far from the price paid a level is drawn, in percent: one further would flatten the bars to a line. */
const DRAWN_WITHIN = 25

/** The level a close reason names, as a price of the turbo: a stop-loss, a take-profit, a trailing stop's peak. */
export function reasonLevel(reason: string | null, openPrice: number | null): { label: string; price: number } | null {
  if (!reason || !openPrice) return null
  const stop = /Stoploss \((-?\d+(?:\.\d+)?)%\)/.exec(reason)
  if (stop) return { label: `Stop-loss ${formatPercent(Number(stop[1]), true)}`, price: openPrice * (1 + Number(stop[1]) / 100) }
  const take = /Takeprofit \((-?\d+(?:\.\d+)?)%\)/.exec(reason)
  if (take) return { label: `Take-profit ${formatPercent(Number(take[1]), true)}`, price: openPrice * (1 + Number(take[1]) / 100) }
  const peak = /Trailing Stop: peak (-?\d+(?:\.\d+)?)%/.exec(reason)
  if (peak) return { label: `Trailing stop's peak ${formatPercent(Number(peak[1]), true)}`, price: openPrice * (1 + Number(peak[1]) / 100) }
  return null
}

/**
 * The signal, the purchase and the sale, at their moments. A long's signal and its purchase are two arrows under the same
 * bars, whose words would cover one another when WATA bought at once: the purchase's alone is drawn then. While the
 * position is held its price is the line's, not the arrow's too: the purchase is near the chart's left edge, which cuts
 * longer words on a phone.
 */
export function positionMarkers(position: Position, signal: PositionChartRefs['signal']): ChartMark[] {
  const marks: ChartMark[] = []
  const signalled = momentOf(signal?.signal_timestamp)
  const long = signal?.action === 'long'
  const opened = momentOf(position.execution_time_open)
  const closed = momentOf(position.execution_time_close)
  const atOnce = long && signalled !== null && opened !== null && Math.abs(opened - signalled) < 2 * BAR_MS
  if (signalled !== null && signal && !(atOnce && position.position_open_price !== null)) {
    marks.push({
      id: 'signal', t: signalled, shape: long ? 'arrowUp' : 'arrowDown', tone: 'neutral',
      label: `Signal ${signal.action}`, position: long ? 'below' : 'above',
    })
  }
  if (opened !== null && position.position_open_price !== null) {
    marks.push({
      id: 'bought', t: opened, shape: 'arrowUp', tone: 'info', label: closed === null ? 'Bought' : `Bought ${position.position_open_price}`,
      position: 'below', price: position.position_open_price,
    })
  }
  const result = position.position_total_performance_percent
  if (closed !== null && position.position_close_price !== null && result !== null) {
    const tone: StatusTone = result > 0 ? 'success' : result < 0 ? 'danger' : 'neutral'
    marks.push({
      id: 'sold', t: closed, shape: 'arrowDown', tone,
      label: `Sold ${position.position_close_price} (${formatPercent(result, true)})`,
      position: 'above', price: position.position_close_price,
    })
  }
  return marks
}

/** "Stop-loss −15.00%": a level a position is sold at, as the chart's readout names its line. */
export function exitLabel({ why, percent }: ExitLevel): string {
  const name = why === 'day_target' ? 'Day’s target' : EXIT_NAMES[why]
  return `${capital(name)} ${formatPercent(percent, true)}`
}

/** Where an open position is sold, on its chart: the levels drawn, and those too far from the price paid to be. */
export function exitsOnChart(position: Position): { drawn: ExitLevel[]; tooFar: ExitLevel[] } {
  const levels = position.exits ? sellingLevels(position.exits) : []
  const near = (level: ExitLevel) => Math.abs(level.percent) <= DRAWN_WITHIN
  return { drawn: levels.filter(near), tooFar: levels.filter((level) => !near(level)) }
}

/** What is under the chart of a position still open: what it draws, and the levels it does not. */
export function heldCaption(position: Position): string {
  const { drawn, tooFar } = exitsOnChart(position)
  const levels = position.exits?.saved_since === null ? 'the exits saved' : 'where WATA sells it'
  return [
    `Its bid every ten seconds and the index below, with the price paid${drawn.length > 0 ? ` and ${levels}` : ''}.`,
    ...tooFar.map((level) => `${exitLabel(level)} is too far away to be drawn.`),
  ].join(' ')
}

/**
 * The lines over the bid while the position was held: the price paid, its best and worst, its close's level. While it is
 * held, the price paid and the two levels one of which sells it, as far as the newest bar. What was paid and what sells
 * take the compared colours, in which no two of them look alike; its best and worst are dashed.
 */
export function positionLines(position: Position, bars: readonly PriceBarRow[]): CandleLine[] {
  const opened = momentOf(position.execution_time_open)
  const closed = momentOf(position.execution_time_close)
  const open = position.position_open_price
  if (opened === null || !open) return []
  // From the ten seconds before the purchase to those of the sale.
  const held = bars.map((bar) => bar[0] * 1000).filter((t) => t + BAR_MS > opened - BAR_MS && (closed === null || t <= closed))
  if (held.length === 0) return []
  const line = (key: string, label: string, price: number, kind: CandleLine['kind']): CandleLine => ({
    key, label, kind, points: held.map((t) => ({ t, value: price })),
  })
  const lines = [line('bought', 'Bought', open, 'compare')]
  if (closed === null) {
    return [...lines, ...exitsOnChart(position).drawn.map((level) => line(level.why, exitLabel(level), level.price, 'compare'))]
  }
  const best = position.position_max_performance_percent
  const worst = position.position_min_performance_percent
  if (best !== null && best > 0) lines.push(line('best', 'Best', open * (1 + best / 100), 'band'))
  if (worst !== null && worst !== undefined && worst < 0) lines.push(line('worst', 'Worst', open * (1 + worst / 100), 'band'))
  const level = reasonLevel(position.position_close_reason, open)
  if (level) lines.push(line('reason', level.label, level.price, 'compare'))
  return lines
}

/**
 * The moments the position is brought into view with: from a little before the signal to a little after the sale. While
 * it is held, to the newest bar (`last`), that margin at a time: what it is changes, and the view moves, only once the
 * bars that came since have taken as much room as there was before the signal.
 */
export function positionFocus(
  position: Position,
  signal: PositionChartRefs['signal'],
  marginSeconds = 300,
  last: number | null = null,
): { from: number; to: number } | null {
  const margin = marginSeconds * 1000
  const opened = momentOf(position.execution_time_open)
  const closed = momentOf(position.execution_time_close)
  if (opened === null || (closed === null && last === null)) return null
  const start = Math.min(opened, momentOf(signal?.signal_timestamp) ?? opened)
  return { from: start - margin, to: closed !== null ? closed + margin : Math.ceil(Math.max(last ?? 0, opened) / margin) * margin }
}
