// A session as the price chart draws it: its minute bars, the average price of the window as a line, and marks at its
// high, its low, the end of its first hour, the US open and the releases of the day.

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
function barAt(bars: MarketDayDetail['bars'], moment: number): number | null {
  const minute = moment - (moment % MINUTE_MS)
  const found = bars.find(([t]) => t * 1000 >= minute)
  return found && found[0] * 1000 - minute <= NEAREST_MS ? found[0] * 1000 : null
}

/**
 * The marks of a window: its high and its low at their price, the end of its first hour, the US open when it falls
 * inside, and each release of the day.
 */
export function dayMarkers(detail: MarketDayDetail, windowName: string): ChartMark[] {
  const window = detail.windows.find((each) => each.name === windowName)
  const features = window?.features
  const start = momentOf(window?.start)
  const end = momentOf(window?.end)
  const marks: ChartMark[] = []
  const place = (at: number | null, mark: Omit<ChartMark, 't'>) => {
    const t = at === null ? null : barAt(detail.bars, at)
    if (t !== null) marks.push({ ...mark, t })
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
