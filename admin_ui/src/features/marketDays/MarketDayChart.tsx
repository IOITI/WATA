// A session's minute bars in the market's own time, with the window's average price as a line and marks at its
// high, its low, the end of its first hour, the US open and the day's releases.

import { useMemo } from 'react'

import { ChartAttribution } from '@/features/prices/ChartAttribution'
import { PriceChart } from '@/features/prices/PriceChart'
import type { MarketDayDetail } from '@/lib/types'

import { averageOverlay, dayCandles, dayMarkers, priceDecimalsOf, windowFocus } from './marketDayMarks'
import { cityOf, dayLabel } from './marketDays'

const NO_HOVER = () => undefined

export function MarketDayChart({ detail, windowName }: { detail: MarketDayDetail; windowName: string }) {
  const zone = detail.market_timezone
  const window = detail.windows.find((each) => each.name === windowName)
  const candles = useMemo(() => dayCandles(detail.bars, zone), [detail.bars, zone])
  const markers = useMemo(() => dayMarkers(detail, windowName), [detail, windowName])
  const overlays = useMemo(() => (window && window.average.length > 0 ? [averageOverlay(window.average, zone)] : []), [window, zone])
  const focus = useMemo(() => windowFocus(detail, windowName), [detail, windowName])
  const decimals = useMemo(() => priceDecimalsOf(detail.bars), [detail.bars])
  const weighted = window?.features?.average_weighted !== false

  if (candles.length === 0) {
    return <p className="py-8 text-center text-sm text-muted-foreground">No bar of the index is kept for this session.</p>
  }
  return (
    <figure className="space-y-2">
      <PriceChart
        candles={candles}
        markers={markers}
        overlays={overlays}
        decimals={decimals}
        showSeconds={false}
        viewKey={`${detail.asset}|${detail.day}|${windowName}`}
        focus={focus}
        onHover={NO_HOVER}
        label={`${detail.asset} on ${dayLabel(detail.day)}, one-minute bars, ${cityOf(zone)} time`}
        className="h-[20rem]"
      />
      <figcaption className="text-xs text-muted-foreground">
        One-minute bars of the middle price, in {cityOf(zone)} time. The line is the window's average price so far
        {weighted ? ', weighted by the quote changes of each minute: the feed has no traded volume, so it is not a true VWAP' : ''}.
      </figcaption>
      <ChartAttribution />
    </figure>
  )
}
