// A session as the price chart draws it: its minute bars in the market's own time, the average price of the window
// as a line, and marks at its high, its low, the end of its first hour, the US open and the releases of the day.

import { chartTime, MAX_HOLE_SECONDS } from '@/features/prices/chartData'
import type { Candle, ChartMarker, ChartOverlay, EmptyPoint } from '@/features/prices/chartData'
import type { MarketDayDetail } from '@/lib/types'

const MINUTE = 60
// A mark whose minute has no bar goes on the first bar after it, this far at most.
const NEAREST_SECONDS = 10 * MINUTE

/** The minute bars as candles, in the market's time; a hole up to two hours is drawn as empty time. */
export function dayCandles(bars: MarketDayDetail['bars'], timeZone: string): (Candle | EmptyPoint)[] {
  const points: (Candle | EmptyPoint)[] = []
  let last = Number.NEGATIVE_INFINITY
  let previous: number | null = null
  // The chart refuses a time that does not come after the one before: the hour the clocks give twice is left out.
  const push = (point: Candle | EmptyPoint) => {
    if (point.time > last) {
      points.push(point)
      last = point.time
    }
  }
  for (const [t, open, high, low, close] of bars) {
    if (previous !== null) {
      const missing = t - previous - MINUTE
      if (missing > 0 && missing <= MAX_HOLE_SECONDS) {
        for (let hole = previous + MINUTE; hole < t; hole += MINUTE) push({ time: chartTime(hole, timeZone) })
      }
    }
    push({ time: chartTime(t, timeZone), open, high, low, close })
    previous = t
  }
  return points
}

/** The window's average price so far, minute by minute, as a line over the prices. */
export function averageOverlay(average: readonly [number, number][], timeZone: string): ChartOverlay {
  const points: { time: number; value: number }[] = []
  let last = Number.NEGATIVE_INFINITY
  for (const [t, value] of average) {
    const time = chartTime(t, timeZone)
    if (time > last) {
      points.push({ time, value })
      last = time
    }
  }
  return { id: 'average', tone: 'reference', points }
}

function seconds(moment: string | null | undefined): number | null {
  const parsed = moment ? Date.parse(moment) : Number.NaN
  return Number.isNaN(parsed) ? null : parsed / 1000
}

/** The bar a moment is marked on: its own minute's, else the first after it within ten minutes. */
function barAt(bars: MarketDayDetail['bars'], moment: number): number | null {
  const minute = moment - (moment % MINUTE)
  const found = bars.find(([t]) => t >= minute)
  return found && found[0] - minute <= NEAREST_SECONDS ? found[0] : null
}

/**
 * The marks of a window: its high and its low at their price, the end of its first hour, the US open when it falls
 * inside, and each release of the day. In the order of their moments, as the chart wants them.
 */
export function dayMarkers(detail: MarketDayDetail, windowName: string): ChartMarker[] {
  const window = detail.windows.find((each) => each.name === windowName)
  const features = window?.features
  const start = seconds(window?.start)
  const end = seconds(window?.end)
  const zone = detail.market_timezone
  const found: (ChartMarker & { at: number })[] = []
  const place = (at: number | null, marker: (time: number) => ChartMarker) => {
    if (at === null) return
    const bar = barAt(detail.bars, at)
    if (bar !== null) found.push({ ...marker(chartTime(bar, zone)), at: bar })
  }
  if (features && start !== null) {
    if (features.high !== undefined && features.high_minute !== undefined) {
      const price = features.high
      place(start + features.high_minute * MINUTE, (time) => ({
        id: 'high', time, shape: 'arrowDown', tone: 'neutral', text: 'High', position: 'atPriceTop', price,
      }))
    }
    if (features.low !== undefined && features.low_minute !== undefined) {
      const price = features.low
      place(start + features.low_minute * MINUTE, (time) => ({
        id: 'low', time, shape: 'arrowUp', tone: 'neutral', text: 'Low', position: 'atPriceBottom', price,
      }))
    }
    if (features.first_hour) {
      place(start + 60 * MINUTE, (time) => ({
        id: 'first-hour', time, shape: 'circle', tone: 'entry', text: 'First hour', position: 'aboveBar',
      }))
    }
  }
  const usOpen = seconds(detail.us_open)
  // At the window's own start it would say what the window's name says already.
  if (usOpen !== null && start !== null && end !== null && usOpen > start && usOpen < end) {
    place(usOpen, (time) => ({ id: 'us-open', time, shape: 'circle', tone: 'entry', text: 'US open', position: 'aboveBar' }))
  }
  for (const release of detail.releases) {
    place(seconds(release.at), (time) => ({
      id: `release-${release.event}`, time, shape: 'circle', tone: 'warning', text: release.event, position: 'belowBar',
    }))
  }
  return found
    .sort((one, other) => one.at - other.at)
    .map(({ at: _at, ...marker }) => marker as ChartMarker)
}

/** The stretch of the chart a window is brought into view with. */
export function windowFocus(detail: MarketDayDetail, windowName: string): { from: number; to: number } | null {
  const window = detail.windows.find((each) => each.name === windowName)
  const start = seconds(window?.start)
  const end = seconds(window?.end)
  if (start === null || end === null) return null
  return { from: chartTime(start, detail.market_timezone), to: chartTime(end, detail.market_timezone) }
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
