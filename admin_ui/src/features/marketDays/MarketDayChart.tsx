// A session's minute bars in the market's own time, with the window's average price as a line and marks at its
// high, its low, the end of its first hour, the US open and the day's releases.

import { CandlestickChart } from 'ioiti-ui/candles'
import { useMemo } from 'react'

import type { MarketDayDetail } from '@/lib/types'

import { averageLine, dayCandles, dayMarkers, priceDecimalsOf, windowFocus } from './marketDayMarks'
import { cityOf, dayLabel } from './marketDays'

export function MarketDayChart({ detail, windowName }: { detail: MarketDayDetail; windowName: string }) {
  const zone = detail.market_timezone
  const window = detail.windows.find((each) => each.name === windowName)
  const candles = useMemo(() => dayCandles(detail.bars), [detail.bars])
  const markers = useMemo(() => dayMarkers(detail, windowName), [detail, windowName])
  const lines = useMemo(() => (window && window.average.length > 0 ? [averageLine(window.average)] : []), [window])
  const focus = useMemo(() => windowFocus(detail, windowName), [detail, windowName])
  const decimals = useMemo(() => priceDecimalsOf(detail.bars), [detail.bars])
  const weighted = window?.features?.average_weighted !== false

  if (candles.length === 0) {
    return <p className="py-8 text-center text-sm text-muted-foreground">No bar of the index is kept for this session.</p>
  }
  return (
    <figure className="space-y-2">
      <CandlestickChart
        data={candles}
        timeZone={zone}
        decimals={decimals}
        markers={markers}
        lines={lines}
        view={`${detail.asset}|${detail.day}|${windowName}`}
        focus={focus}
        aria-label={`${detail.asset} on ${dayLabel(detail.day)}, one-minute bars, ${cityOf(zone)} time`}
      />
      <figcaption className="text-xs text-muted-foreground">
        One-minute bars of the middle price, in {cityOf(zone)} time. The line is the window's average price so far
        {weighted ? ', weighted by the quote changes of each minute: the feed has no traded volume, so it is not a true VWAP' : ''}.
      </figcaption>
    </figure>
  )
}
