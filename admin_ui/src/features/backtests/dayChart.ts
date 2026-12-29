import type { StatusTone } from 'ioiti-ui'
import type { CandleGap } from 'ioiti-ui/candles'

import { momentOf } from '@/features/prices/chartData'
import type { ChartMark } from '@/features/prices/chartData'
import type { BacktestFate, BacktestSignal, BacktestTrade } from '@/lib/types'

/**
 * A day of a run on the chart of its asset: where each signal was raised and
 * what became of it, where each trade was bought and sold. Pure: each mark at
 * its own moment, which the chart puts on the bar that holds it.
 */

const FATE_TONE: Record<BacktestFate, StatusTone> = {
  executed: 'info',
  refused: 'neutral',
  failed: 'danger',
  unpriced: 'warning',
  closed: 'neutral',
  ignored: 'neutral',
  not_a_signal: 'neutral',
}

const ACTION_TEXT: Record<string, string> = {
  long: 'Long',
  short: 'Short',
  'close-position': 'Close',
  'close-long': 'Close long',
  'close-short': 'Close short',
}

/** The moment a signal belongs to on the chart: the bar it was raised on, or when it reached the trader. */
export function signalMoment(signal: BacktestSignal): number | null {
  return momentOf(signal.bar_time) ?? momentOf(signal.arrived_at) ?? momentOf(signal.bar_closed_at)
}

/**
 * Every signal of the day at the moment it belongs to, in order: entries under
 * the bars when long and above when short, closes above. The scheduler's close
 * of the day is left out unless it closed something: it is the same every day.
 */
export function signalMarkers(signals: readonly BacktestSignal[]): ChartMark[] {
  const marks: ChartMark[] = []
  for (const signal of signals) {
    if (signal.source === 'schedule' && signal.fate !== 'closed') continue
    const t = signalMoment(signal)
    if (t === null) continue
    const action = signal.action ?? ''
    const entry = action === 'long' || action === 'short'
    marks.push({
      id: `signal-${signal.id}`,
      t,
      shape: action === 'long' ? 'arrowUp' : action === 'short' ? 'arrowDown' : 'circle',
      tone: FATE_TONE[signal.fate],
      label: `${ACTION_TEXT[action] ?? (signal.source === 'schedule' ? 'Day close' : 'Alert')}${entry && signal.fate !== 'executed' ? ' ✕' : ''}`,
      position: action === 'long' ? 'below' : 'above',
    })
  }
  return marks.sort((first, second) => first.t - second.t)
}

/** Each trade of the day: its purchase, and its sale coloured by what it made. */
export function tradeMarkers(trades: readonly BacktestTrade[], atPrice = false): ChartMark[] {
  const marks: ChartMark[] = []
  for (const trade of trades) {
    const opened = momentOf(trade.entry.filled_at)
    const closed = momentOf(trade.exit.filled_at)
    if (opened !== null) {
      marks.push(
        atPrice
          ? { id: `buy-${trade.id}`, t: opened, shape: 'arrowUp', tone: 'info', label: `Bought ${trade.entry.price}`, position: 'below', price: trade.entry.price }
          : {
              id: `buy-${trade.id}`, t: opened, shape: trade.direction === 'long' ? 'arrowUp' : 'arrowDown', tone: 'info',
              label: `#${trade.id} ${trade.direction}`, position: trade.direction === 'long' ? 'below' : 'above',
            },
      )
    }
    // The first part's sale, of a position sold in two; the mark after it is the rest's.
    const first = trade.parts && trade.parts.length > 1 ? trade.parts[0] : null
    const parted = momentOf(first?.filled_at)
    if (first && parted !== null) {
      const tone: StatusTone = first.performance_percent > 0 ? 'success' : first.performance_percent < 0 ? 'danger' : 'neutral'
      const label = `${first.units} sold${atPrice ? ` ${first.bid}` : ''} (${first.performance_percent > 0 ? '+' : ''}${first.performance_percent.toFixed(2)} %)`
      marks.push(
        atPrice
          ? { id: `part-${trade.id}`, t: parted, shape: 'arrowDown', tone, label, position: 'above', price: first.bid }
          : { id: `part-${trade.id}`, t: parted, shape: 'circle', tone, label, position: 'above' },
      )
    }
    if (closed !== null) {
      const tone: StatusTone = trade.performance_percent > 0 ? 'success' : trade.performance_percent < 0 ? 'danger' : 'neutral'
      const signed = (percent: number) => `${percent > 0 ? '+' : ''}${percent.toFixed(2)} %`
      const result = signed(trade.performance_percent)
      const rest = first ? trade.parts!.at(-1)! : null
      const sold = rest ? `${rest.units} sold ${rest.bid} (${signed(rest.performance_percent)})` : `Sold ${trade.exit.bid} (${result})`
      marks.push(
        atPrice
          ? { id: `sell-${trade.id}`, t: closed, shape: 'arrowDown', tone, label: sold, position: 'above', price: trade.exit.bid }
          : { id: `sell-${trade.id}`, t: closed, shape: 'circle', tone, label: result, position: 'above' },
      )
    }
  }
  return marks
}

/** The moments a trade is brought into view with: from a little before its purchase to a little after its sale. */
export function tradeFocus(trade: BacktestTrade, marginSeconds = 900): { from: number; to: number } | null {
  const opened = momentOf(trade.entry.filled_at)
  const closed = momentOf(trade.exit.filled_at)
  if (opened === null || closed === null) return null
  return { from: opened - marginSeconds * 1000, to: closed + marginSeconds * 1000 }
}

/**
 * What the day's chart can play again: the trade it shows, where one is open (its view holds nothing else), or the whole
 * day, from its first bar to its last. Null where it has fewer than two bars.
 */
export function dayPlayed(bars: readonly CandleGap[], trade: BacktestTrade | null): { from: number; to: number } | null {
  if (bars.length < 2) return null
  const [first, last] = [bars[0], bars[bars.length - 1]].map((bar) => new Date(bar.t).getTime())
  const day = { from: first, to: last }
  const shown = trade && tradeFocus(trade)
  if (!shown) return day
  const [from, to] = [Math.max(day.from, shown.from), Math.min(day.to, shown.to)]
  return from < to ? { from, to } : day
}
