import { describe, expect, it } from 'vitest'

import { dayIn } from '../data/wataBars'
import type { AlertEvent, Candle, PlotSummary } from '../engine/workerProtocol'

import { alertFocus, testChart } from './testChart'

const ZONE = 'Europe/Paris'
const dayOf = (ms: number) => dayIn(ms, ZONE)

// 20 minute bars: 10 on the evening of the 20th (the warm-up), 10 on the morning of the 21st, Paris time (UTC+2).
const START = Date.parse('2026-10-20T21:50:00Z')
const CANDLES: Candle[] = Array.from({ length: 20 }, (_, index) => {
  const close = 24_000 + index * 2.5
  return {
    openTime: START + index * 60_000,
    closeTime: START + (index + 1) * 60_000,
    open: close - 1,
    high: close + 3,
    low: close - 3,
    close,
    volume: 1,
  }
})
const at = (index: number) => START + index * 60_000

function plot(title: string, values: (index: number) => number): PlotSummary {
  return { title, points: 20, last: values(19), data: CANDLES.map((_, index) => [at(index), values(index)] as [number, number]) }
}

function alert(barIndex: number, title: string | null): AlertEvent {
  return { type: 'alertcondition', title, message: '', barIndex, time: at(barIndex) }
}

describe('the chart of a test', () => {
  it('draws the day of the test alone: its bars, its plots near the prices, its alerts on their bars', () => {
    const chart = testChart(
      {
        candles: CANDLES,
        plots: [plot('Fast EMA', (index) => 24_000 + index * 2.4), plot('RSI', () => 55), plot('__labels__', () => 1)],
        alerts: [alert(4, 'Long'), alert(12, 'Long'), alert(15, null)],
        day: '2026-10-21',
        ranged: false,
      },
      dayOf,
    )

    // The 21st starts at 22:00 UTC, bar 10.
    expect(chart.candles).toHaveLength(10)
    expect(chart.candles[0]).toEqual({ t: at(10), open: 24_024, high: 24_028, low: 24_022, close: 24_025 })
    expect(chart.lines).toEqual([
      { key: 'plot-1', label: 'Fast EMA', points: Array.from({ length: 10 }, (_, index) => ({ t: at(10 + index), value: 24_000 + (10 + index) * 2.4 })) },
    ])
    // An oscillator would flatten the bars: listed, not drawn. PineTS's own drawings are neither.
    expect(chart.apart).toEqual(['RSI'])
    // The alert of the warm-up is not on the day.
    expect(chart.markers.map((marker) => [marker.t, marker.label])).toEqual([
      [chart.candles[2].t, 'Long'],
      [chart.candles[5].t, 'alertcondition'],
    ])
    expect(chart.decimals).toBe(1)
  })

  it('says when range bars began and ended, none being of the length of another', () => {
    const chart = testChart({ candles: CANDLES, plots: [], alerts: [], day: '2026-10-21', ranged: true }, dayOf)
    expect(chart.candles[0]).toMatchObject({ t: at(10), period: { from: at(10), to: at(11) } })
  })

  it('brings the bars around an alert into view', () => {
    const chart = testChart({ candles: CANDLES, plots: [], alerts: [], day: '2026-10-21', ranged: false }, dayOf)
    expect(alertFocus(chart, chart.candles[3].t)).toEqual({ from: chart.candles[0].t, to: chart.candles[9].t })
    expect(alertFocus(chart, 1)).toBeNull()
  })
})
