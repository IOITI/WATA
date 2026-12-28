// A session as the price chart draws it: its minute bars, the average price of the window as a line, and marks at its
// high, its low, the end of its first hour, the US open and the releases of the day; the same marks as rows of a table.

import type { Candle, CandleGap, CandleLine } from 'ioiti-ui/candles'

import { momentOf, momentsBetween } from '@/features/prices/chartData'
import type { ChartMark } from '@/features/prices/chartData'
import type { MarketDayDetail } from '@/lib/types'

const MINUTE = 60
const MINUTE_MS = MINUTE * 1000
// A mark whose minute has no bar goes on the first bar after it, this far at most.
const NEAREST_MS = 10 * MINUTE_MS

/** The minute bars as candles; a hole up to two hours is drawn as empty time. */
export function dayCandles(bars: MarketDayDetail['bars']): (Candle | CandleGap)[] {
  return bars.flatMap(([t, open, high, low, close], index) => [
    ...(index === 0 ? [] : momentsBetween(bars[index - 1][0], t, MINUTE).map((hole) => ({ t: hole }))),
    { t: t * 1000, open, high, low, close },
  ])
}

/** The window's average price so far, minute by minute, as a line over the prices. */
export function averageLine(average: readonly [number, number][]): CandleLine {
  return { key: 'average', label: 'Average', kind: 'level', points: average.map(([t, value]) => ({ t: t * 1000, value })) }
}

/** The bar a moment is marked on: its own minute's, else the first after it within ten minutes. */
function barAt(bars: MarketDayDetail['bars'], moment: number): MarketDayDetail['bars'][number] | null {
  const minute = moment - (moment % MINUTE_MS)
  const found = bars.find(([t]) => t * 1000 >= minute)
  return found && found[0] * 1000 - minute <= NEAREST_MS ? found : null
}

/** A mark with its own moment, and the first price of the bar it is on. */
interface PlacedMark {
  at: number
  open: number
  mark: ChartMark
}

function placedMarks(detail: MarketDayDetail, windowName: string): PlacedMark[] {
  const window = detail.windows.find((each) => each.name === windowName)
  const features = window?.features
  const start = momentOf(window?.start)
  const end = momentOf(window?.end)
  const marks: PlacedMark[] = []
  const place = (at: number | null, mark: Omit<ChartMark, 't'>) => {
    const bar = at === null ? null : barAt(detail.bars, at)
    if (at !== null && bar) marks.push({ at, open: bar[1], mark: { ...mark, t: bar[0] * 1000 } })
  }
  if (features && start !== null) {
    if (features.high !== undefined && features.high_minute !== undefined) {
      place(start + features.high_minute * MINUTE_MS, {
        id: 'high', shape: 'arrowDown', tone: 'neutral', label: 'High', position: 'above', price: features.high,
      })
    }
    if (features.low !== undefined && features.low_minute !== undefined) {
      place(start + features.low_minute * MINUTE_MS, {
        id: 'low', shape: 'arrowUp', tone: 'neutral', label: 'Low', position: 'below', price: features.low,
      })
    }
    if (features.first_hour) {
      place(start + 60 * MINUTE_MS, { id: 'first-hour', shape: 'circle', tone: 'info', label: 'First hour', position: 'above' })
    }
  }
  const usOpen = momentOf(detail.us_open)
  // At the window's own start it would say what the window's name says already.
  if (usOpen !== null && start !== null && end !== null && usOpen > start && usOpen < end) {
    place(usOpen, { id: 'us-open', shape: 'circle', tone: 'info', label: 'US open', position: 'above' })
  }
  for (const release of detail.releases) {
    place(momentOf(release.at), { id: `release-${release.event}`, shape: 'circle', tone: 'warning', label: release.event, position: 'below' })
  }
  return marks
}

/**
 * The marks of a window: its high and its low at their price, the end of its first hour, the US open when it falls
 * inside, and each release of the day.
 */
export function dayMarkers(detail: MarketDayDetail, windowName: string): ChartMark[] {
  return placedMarks(detail, windowName).map(({ mark }) => mark)
}

export interface DayMoment {
  id: string
  /** When it was; the bar that stands for it on the chart is a later one where its minute has none. */
  at: number
  bar: number
  label: string
  /** The high's or the low's own; for what is no price, the first of its bar. */
  price: number
}

/** The marks that fall in the window, in their order: the rows read beside its chart. */
export function dayMoments(detail: MarketDayDetail, windowName: string): DayMoment[] {
  const focus = windowFocus(detail, windowName)
  return placedMarks(detail, windowName)
    .filter(({ at }) => !focus || (at >= focus.from && at <= focus.to))
    .map(({ at, open, mark }) => ({
      id: mark.id,
      at,
      bar: mark.t,
      label: mark.id === 'first-hour' ? 'End of the first hour' : (mark.label ?? ''),
      price: mark.price ?? open,
    }))
    .sort((one, other) => one.at - other.at)
}

/** What of the session can be played again: from the first bar in the window's hours to the last; null under two. */
export function dayPlayed(detail: MarketDayDetail, windowName: string): { from: number; to: number } | null {
  const focus = windowFocus(detail, windowName)
  const times = detail.bars.map(([t]) => t * 1000).filter((t) => !focus || (t >= focus.from && t <= focus.to))
  return times.length < 2 ? null : { from: times[0], to: times[times.length - 1] }
}

/** The moments a window is brought into view with. */
export function windowFocus(detail: MarketDayDetail, windowName: string): { from: number; to: number } | null {
  const window = detail.windows.find((each) => each.name === windowName)
  const from = momentOf(window?.start)
  const to = momentOf(window?.end)
  return from === null || to === null ? null : { from, to }
}

/** Decimals the index's prices are shown with: two, or more when its prices carry more. */
export function priceDecimalsOf(bars: MarketDayDetail['bars']): number {
  let most = 0
  for (const bar of bars.slice(0, 200)) {
    for (const value of bar.slice(1)) {
      const text = String(value)
      const dot = text.indexOf('.')
      if (dot >= 0) most = Math.max(most, text.length - dot - 1)
    }
  }
  return Math.min(4, Math.max(1, most))
}
