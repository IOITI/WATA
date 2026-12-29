// A session's minute bars in the market's own time, with the window's average price as a line and marks at its
// high, its low, the end of its first hour, the US open and the day's releases. The window can be played again, and
// what is marked is listed under the chart: a row and its bar are read together, by either of them.

import { ChartGroup, formatNumber, Hint, Playback, Table, TableBody, TableCell, TableHead, TableHeaderCell, TableRow } from 'ioiti-ui'
import { CandlestickChart } from 'ioiti-ui/candles'
import { useMemo } from 'react'

import type { MarketDayDetail } from '@/lib/types'

import { averageLine, dayCandles, dayMarkers, dayMoments, dayPlayed, priceDecimalsOf, windowFocus } from './marketDayMarks'
import { cityOf, clockIn, dayLabel } from './marketDays'

function Moments({ detail, windowName, decimals }: { detail: MarketDayDetail; windowName: string; decimals: number }) {
  const moments = useMemo(() => dayMoments(detail, windowName), [detail, windowName])
  const [market, trading] = [detail.market_timezone, detail.trading_timezone]
  if (moments.length === 0) return null
  return (
    <Table aria-label="The moments of the window" density="tight">
      <TableHead>
        <TableRow>
          <TableHeaderCell>Time</TableHeaderCell>
          <TableHeaderCell>Moment</TableHeaderCell>
          <TableHeaderCell numeric>
            <Hint content="The high and the low at their own price, any other moment at the first price of its bar">
              <span>Price</span>
            </Hint>
          </TableHeaderCell>
        </TableRow>
      </TableHead>
      <TableBody>
        {moments.map(({ id, at, bar, label, price }) => (
          // Its bar's own moment: the chart has none for a minute without a bar.
          <TableRow key={`${id}-${at}`} moment={bar}>
            <TableCell className="tabular-nums">
              <Hint wrap content={trading === market ? null : `${clockIn(at / 1000, trading)} in ${cityOf(trading)}`}>
                <span>{clockIn(at / 1000, market)}</span>
              </Hint>
            </TableCell>
            <TableCell>{label}</TableCell>
            <TableCell numeric>{formatNumber(price, decimals)}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

export function MarketDayChart({ detail, windowName }: { detail: MarketDayDetail; windowName: string }) {
  const zone = detail.market_timezone
  const window = detail.windows.find((each) => each.name === windowName)
  const candles = useMemo(() => dayCandles(detail.bars), [detail.bars])
  const markers = useMemo(() => dayMarkers(detail, windowName), [detail, windowName])
  const lines = useMemo(() => (window && window.average.length > 0 ? [averageLine(window.average)] : []), [window])
  const focus = useMemo(() => windowFocus(detail, windowName), [detail, windowName])
  const played = useMemo(() => dayPlayed(detail, windowName), [detail, windowName])
  const decimals = useMemo(() => priceDecimalsOf(detail.bars), [detail.bars])
  const weighted = window?.features?.average_weighted !== false

  if (candles.length === 0) {
    return <p className="py-8 text-center text-sm text-muted-foreground">No bar of the index is kept for this session.</p>
  }
  return (
    // Clipped at its sides, the room of a focus ring kept: the player's thumb and the chart's table for screen readers stand
    // past them, and the panel around it scrolled sideways.
    <ChartGroup className="relative -mx-1 space-y-3 overflow-x-clip px-1">
      {played && <Playback from={played.from} to={played.to} timeZone={zone} />}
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
      <Moments detail={detail} windowName={windowName} decimals={decimals} />
    </ChartGroup>
  )
}
