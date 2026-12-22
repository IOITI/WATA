// What the editor's test draws: the day's bars, the script's plots over them and
// its alerts on them. Pure, so that it is tested alone.

import type { Candle as ChartCandle, CandleLine } from 'ioiti-ui/candles'

import type { ChartMark } from '@/features/prices/chartData'

import type { AlertEvent, Candle, PlotSummary } from '../engine/workerProtocol'

/** More lines than this hide the bars they are drawn over, and the chart has a colour for each of four: the others are listed. */
export const MAX_PLOTS_DRAWN = 4
/** Bars either side of an alert brought into view. */
const FOCUS_BARS = 40
const MAX_DECIMALS = 5

export interface TestChart {
  candles: (ChartCandle & { t: number })[]
  /** The plots drawn, each named: the chart says its value beside its colour. */
  lines: CandleLine[]
  /** Plots with numbers that are not drawn: off the prices' scale (an oscillator), or past the lines shown. */
  apart: string[]
  markers: ChartMark[]
  decimals: number
}

export interface TestDrawn {
  /** The bars the script ran on, the day before included (its warm-up). */
  candles: readonly Candle[]
  plots: readonly PlotSummary[]
  alerts: readonly AlertEvent[]
  /** The day of the test, in the trading timezone: what is drawn. */
  day: string
  /** They are range bars: each says when it began and ended, none being of the length of another. */
  ranged: boolean
}

function decimalsOf(values: readonly number[]): number {
  let decimals = 0
  for (const value of values.slice(0, 200)) {
    const text = String(value)
    const point = text.indexOf('.')
    if (point !== -1 && !text.includes('e')) decimals = Math.max(decimals, text.length - point - 1)
  }
  return Math.min(Math.max(decimals, 1), MAX_DECIMALS)
}

/**
 * The test's day on a chart. A plot is drawn over the prices only while its numbers
 * stay near them (within the day's range again above and below): an oscillator
 * would flatten the bars, and is listed apart. An alert marks the bar it was raised on.
 */
export function testChart(test: TestDrawn, dayOf: (epochMs: number) => string): TestChart {
  const candles = test.candles
    .filter((candle) => dayOf(candle.openTime) === test.day)
    .map(({ openTime, closeTime, open, high, low, close }) => ({
      t: openTime,
      open,
      high,
      low,
      close,
      ...(test.ranged ? { period: { from: openTime, to: closeTime } } : {}),
    }))
  const drawn = new Set(candles.map((candle) => candle.t))

  const low = Math.min(...candles.map((candle) => candle.low))
  const high = Math.max(...candles.map((candle) => candle.high))
  const span = high - low
  const near = (value: number) => value >= low - span && value <= high + span

  const lines: CandleLine[] = []
  const apart: string[] = []
  for (const plot of test.plots) {
    if (plot.title.startsWith('__')) continue
    const points = (plot.data ?? []).filter(([open]) => drawn.has(open)).map(([open, value]) => ({ t: open, value }))
    if (points.length === 0) continue
    if (lines.length >= MAX_PLOTS_DRAWN || !points.every((point) => near(point.value))) {
      apart.push(plot.title)
      continue
    }
    lines.push({ key: `plot-${lines.length + 1}`, label: plot.title, points })
  }

  const markers = test.alerts.flatMap((alert, index): ChartMark[] => {
    const t = test.candles[alert.barIndex]?.openTime
    if (t === undefined || !drawn.has(t)) return []
    return [{ id: `alert-${index}`, t, shape: 'circle', tone: 'info', label: alert.title ?? alert.type, position: 'above' }]
  })

  return { candles, lines, apart, markers, decimals: decimalsOf(candles.map((candle) => candle.close)) }
}

/** The bars around an alert's, to bring into view when it is chosen in the list. */
export function alertFocus(chart: Pick<TestChart, 'candles'>, t: number): { from: number; to: number } | null {
  const at = chart.candles.findIndex((candle) => candle.t === t)
  if (at === -1) return null
  const from = chart.candles[Math.max(0, at - FOCUS_BARS)].t
  const to = chart.candles[Math.min(chart.candles.length - 1, at + FOCUS_BARS)].t
  return { from, to }
}
