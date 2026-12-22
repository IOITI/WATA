import { formatNumber, formatSpan } from 'ioiti-ui'
import type { ChartDetail, CsvColumn } from 'ioiti-ui'
import type { CandleGap, CandlePane } from 'ioiti-ui/candles'

import type { PriceBarRow, PriceBars, PriceInstrument, PriceRangeBars, PriceRangeRow } from '@/lib/types'

import {
  barTimeIso,
  instrumentLabel,
  intervalLabel,
  priceDecimals,
  RANGE,
  rangeCandles,
  rangeIndexLine,
  toCandles,
  toLine,
  valueDecimals,
} from './chartData'
import type { QuotedCandle, RangeCandle, Side } from './chartData'

/**
 * What the page draws, whichever kind of bars it was asked for: bars of a
 * fixed length, or range bars. The chart, the marks and the legend only
 * know the common part; the table and what is said of a bar read the rest.
 */

/** Bars of a fixed length as they are asked for: the prices of an instrument and, under a turbo, those of its index. */
export interface TimeBars {
  prices: PriceBars
  index: PriceBars | null
}

interface ChartBase {
  /** Names the view drawn. When it changes, the whole period is brought back into view. */
  key: string
  instrument: PriceInstrument
  timeZone: string
  side: Side
  /** Something is drawn (an instrument without an ask has bars and nothing to draw of it). */
  hasCandles: boolean
  /** Bars were received at all. */
  hasBars: boolean
  decimals: number
  /** Under a turbo, its index: a line on the same times, in a panel of its own. */
  index?: CandlePane
  /** The bars in a few words, for the chart's description: "1 min bars", "range bars of 0.60". */
  barsLabel: string
}

export interface TimeChart extends ChartBase {
  kind: 'time'
  candles: (QuotedCandle | CandleGap)[]
  interval: number
  bars: PriceBarRow[]
}

export interface RangeChart extends ChartBase {
  kind: 'range'
  candles: (RangeCandle | CandleGap)[]
  /** One step of the prices, and the range in steps (R) and as a price. */
  tick: number
  ticks: number
  size: number
  rows: PriceRangeRow[]
}

export type ChartModel = TimeChart | RangeChart

export function timeChart({ prices, index }: TimeBars, side: Side): TimeChart {
  const { bars, interval } = prices
  const candles = toCandles(bars, side, interval)

  return {
    kind: 'time',
    key: `${prices.instrument.ref}|${prices.from}|${prices.to}|${interval}|${side}`,
    instrument: prices.instrument,
    timeZone: prices.timezone,
    side,
    candles,
    hasCandles: candles.length > 0,
    hasBars: bars.length > 0,
    decimals: priceDecimals(bars),
    index:
      index && index.bars.length > 0
        ? { label: instrumentLabel(index.instrument), points: toLine(index.bars, interval), decimals: priceDecimals(index.bars) }
        : undefined,
    barsLabel: `${intervalLabel(interval)} bars`,
    interval,
    bars,
  }
}

export function rangeChart(data: PriceRangeBars): RangeChart {
  const { bars: rows, under } = data
  const levels = rows.map((row) => row[RANGE.index])

  return {
    kind: 'range',
    key: `${data.instrument.ref}|${data.from}|${data.to}|range|${data.size}|${data.side}`,
    instrument: data.instrument,
    timeZone: data.timezone,
    side: data.side,
    candles: rangeCandles(rows),
    hasCandles: rows.length > 0,
    hasBars: rows.length > 0,
    decimals: data.decimals,
    // The index comes with the bars, one level per bar: a line only when there is one to draw.
    index:
      under !== null && levels.some((level) => level !== null)
        ? { label: instrumentLabel(under), points: rangeIndexLine(rows), decimals: valueDecimals(levels) }
        : undefined,
    barsLabel: `range bars of ${data.size.toFixed(data.decimals)}`,
    tick: data.tick,
    ticks: data.ticks,
    size: data.size,
    rows,
  }
}

// ── what is said of a bar, besides the prices drawn ──

/**
 * The other side of the quote and the spread between the two at the close, and
 * the bar's quote changes where the chart does not draw them as its volume.
 */
export function quoteDetails({ side, decimals }: Pick<TimeChart, 'side' | 'decimals'>, { row }: QuotedCandle, withChanges: boolean): ChartDetail[] {
  const [open, high, low, close] = side === 'bid' ? [row[5], row[6], row[7], row[8]] : [row[1], row[2], row[3], row[4]]
  const price = (value: number | null) => formatNumber(value, decimals)
  return [
    {
      label: side === 'bid' ? 'Ask' : 'Bid',
      value: close === null ? price(null) : `O ${price(open)} H ${price(high)} L ${price(low)} C ${price(close)}`,
    },
    { label: 'Spread', value: formatNumber(row[8] === null ? null : row[8] - row[4], decimals) },
    ...(withChanges ? [{ label: 'Quote changes', value: formatNumber(row[9]) }] : []),
  ]
}

const RANGE_STATES = { complete: '', growing: ', in progress', cut: ', cut by a pause in the data' }

/** How long the price took to cover the range, and what became of the bar when it did not. */
export function rangeDetails({ rows }: Pick<RangeChart, 'rows'>, { row }: RangeCandle): ChartDetail[] {
  const state = rangeBarState(row, row === rows[rows.length - 1])
  return [{ label: 'Lasted', value: `${formatSpan(row[RANGE.ended] - row[RANGE.began])}${RANGE_STATES[state]}` }]
}

// ── as a file ──

export function timeBarsCsv(timeZone: string): CsvColumn<PriceBarRow>[] {
  return [
    { header: 'time_utc', value: (row) => new Date(row[0] * 1000).toISOString() },
    { header: 'time_local', value: (row) => barTimeIso(row[0], timeZone) },
    { header: 'bid_open', value: (row) => row[1] },
    { header: 'bid_high', value: (row) => row[2] },
    { header: 'bid_low', value: (row) => row[3] },
    { header: 'bid_close', value: (row) => row[4] },
    { header: 'ask_open', value: (row) => row[5] },
    { header: 'ask_high', value: (row) => row[6] },
    { header: 'ask_low', value: (row) => row[7] },
    { header: 'ask_close', value: (row) => row[8] },
    { header: 'updates', value: (row) => row[9] },
  ]
}

/** The times in the file are when a bar really began and ended, not the place the chart gave it. */
export function rangeBarsCsv(timeZone: string): CsvColumn<PriceRangeRow>[] {
  return [
    { header: 'began_utc', value: (row) => new Date(row[RANGE.began] * 1000).toISOString() },
    { header: 'ended_utc', value: (row) => new Date(row[RANGE.ended] * 1000).toISOString() },
    { header: 'began_local', value: (row) => barTimeIso(row[RANGE.began], timeZone) },
    { header: 'ended_local', value: (row) => barTimeIso(row[RANGE.ended], timeZone) },
    { header: 'open', value: (row) => row[RANGE.open] },
    { header: 'high', value: (row) => row[RANGE.high] },
    { header: 'low', value: (row) => row[RANGE.low] },
    { header: 'close', value: (row) => row[RANGE.close] },
    { header: 'seconds', value: (row) => row[RANGE.ended] - row[RANGE.began] },
    { header: 'complete', value: (row) => (row[RANGE.complete] ? 'yes' : 'no') },
    { header: 'after_pause', value: (row) => (row[RANGE.afterPause] ? 'yes' : 'no') },
    { header: 'index', value: (row) => row[RANGE.index] },
  ]
}

/** What became of a range bar: it reached its range, is still growing, or was cut short by a pause in the data. */
export function rangeBarState(row: PriceRangeRow, isLast: boolean): 'complete' | 'growing' | 'cut' {
  if (row[RANGE.complete]) return 'complete'
  return isLast ? 'growing' : 'cut'
}
