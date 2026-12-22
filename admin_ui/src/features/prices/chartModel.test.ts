import { toCsv } from 'ioiti-ui'
import { describe, expect, it } from 'vitest'

import type { PriceBarRow, PriceBars, PriceInstrument, PriceRangeBars, PriceRangeRow } from '@/lib/types'

import { quoteDetails, rangeBarsCsv, rangeBarState, rangeChart, rangeDetails, timeChart } from './chartModel'

const utc = (iso: string) => Date.parse(iso) / 1000
const T0 = utc('2026-10-12T08:00:00Z')

const TURBO = { ref: 'saxo/2', id: 2, uic: 40000002, role: 'turbo', indice: 'us100', symbol: 'SG-NDX-L2', direction: 'long', barrier: 24150, issuer: 'SG' } as PriceInstrument
const INDEX = { ref: 'saxo/1', id: 1, uic: 1909050, role: 'underlying', indice: 'us100', description: 'NASDAQ 100' } as PriceInstrument

// Two bars born in the same ten seconds: the server gives them 08:00:10 and 08:00:11 for places.
const ROWS: PriceRangeRow[] = [
  [T0, 8.4, 8.5, 8.4, 8.5, T0, T0 + 20, true, false, 25000.5],
  [T0 + 10, 8.5, 8.6, 8.5, 8.6, T0 + 10, T0 + 20, true, false, 25010],
  [T0 + 11, 8.6, 8.64, 8.6, 8.62, T0 + 10, T0 + 30, false, false, 25012.25],
]

function answer(changes: Partial<PriceRangeBars> = {}): PriceRangeBars {
  return {
    instrument: TURBO, under: INDEX, from: '2026-10-12', to: '2026-10-12', timezone: 'Europe/Paris', side: 'bid',
    tick: 0.01, decimals: 2, ticks: 10, size: 0.1, auto: false, columns: [], bars: ROWS, ...changes,
  }
}

/** Two bars of ten seconds of `instrument`, the second with no ask. */
function bars(instrument: PriceInstrument): PriceBars {
  const rows: PriceBarRow[] = [
    [T0, 8.4, 8.5, 8.4, 8.45, 8.45, 8.55, 8.45, 8.5, 3],
    [T0 + 10, 8.45, 8.6, 8.45, 8.555, null, null, null, null, 1200],
  ]
  return { instrument, from: '2026-10-12', to: '2026-10-12', timezone: 'Europe/Paris', interval: 10, columns: [], bars: rows } as unknown as PriceBars
}

describe('bars of a fixed length as a chart', () => {
  it('are the side asked for, the index under them as a line of its own', () => {
    const chart = timeChart({ prices: bars(TURBO), index: bars(INDEX) }, 'bid')

    expect(chart.candles.map((candle) => candle.t)).toEqual([T0 * 1000, (T0 + 10) * 1000])
    expect(chart.index).toEqual({
      label: 'NASDAQ 100', decimals: 3, points: [{ t: T0 * 1000, value: 8.45 }, { t: (T0 + 10) * 1000, value: 8.555 }],
    })
    expect(chart.decimals).toBe(3)
    expect(chart.barsLabel).toBe('10 s bars')
    expect(timeChart({ prices: bars(INDEX), index: null }, 'bid').index).toBeUndefined()
  })

  it('have bars and nothing to draw where no ask was recorded', () => {
    const prices = bars(TURBO)
    const chart = timeChart({ prices: { ...prices, bars: prices.bars.slice(1) }, index: null }, 'ask')

    expect(chart).toMatchObject({ hasBars: true, hasCandles: false })
  })

  it('say the other side of the quote, the spread, and the quote changes where they are not drawn', () => {
    const chart = timeChart({ prices: bars(TURBO), index: null }, 'bid')
    const [first, second] = chart.candles as Parameters<typeof quoteDetails>[1][]

    expect(quoteDetails(chart, first, true)).toEqual([
      { label: 'Ask', value: 'O 8.450 H 8.550 L 8.450 C 8.500' },
      { label: 'Spread', value: '0.050' },
      { label: 'Quote changes', value: '3' },
    ])
    expect(quoteDetails(chart, second, false)).toEqual([{ label: 'Ask', value: '—' }, { label: 'Spread', value: '—' }])
    expect(quoteDetails({ side: 'ask', decimals: 2 }, first, false)[0]).toEqual({ label: 'Bid', value: 'O 8.40 H 8.50 L 8.40 C 8.45' })
  })
})

describe('range bars as a chart', () => {
  it('are placed where the server put them, no two at the same second', () => {
    const chart = rangeChart(answer())

    expect(chart.candles.map((candle) => Number(candle.t) / 1000 - T0)).toEqual([0, 10, 11])
    expect(chart.barsLabel).toBe('range bars of 0.10')
    expect(chart.key).toBe('saxo/2|2026-10-12|2026-10-12|range|0.1|bid')
  })

  it('carry the index as a line on the same times, named', () => {
    const chart = rangeChart(answer())

    expect(chart.index).toMatchObject({ label: 'NASDAQ 100', decimals: 2 })
    expect(chart.index?.points.map((point) => point.t)).toEqual(chart.candles.map((candle) => candle.t))
  })

  it('have no index line for an index shown by itself', () => {
    const alone = rangeChart(
      answer({ instrument: INDEX, under: null, bars: ROWS.map((row) => [...row.slice(0, 9), null] as unknown as PriceRangeRow) }),
    )

    expect(alone.index).toBeUndefined()
  })

  it('say how long the price took to cover the range, and what became of a bar that did not', () => {
    const [first, , last] = rangeChart(answer()).candles as Parameters<typeof rangeDetails>[1][]

    expect(rangeDetails({ rows: ROWS }, first)).toEqual([{ label: 'Lasted', value: '20 s' }])
    expect(rangeDetails({ rows: ROWS }, last)).toEqual([{ label: 'Lasted', value: '20 s, in progress' }])
    // A bar went on after it: the data paused, and cut it.
    expect(rangeDetails({ rows: [...ROWS, ROWS[0]] }, last)).toEqual([{ label: 'Lasted', value: '20 s, cut by a pause in the data' }])
  })

  it('know what became of each bar', () => {
    expect(rangeBarState(ROWS[0], false)).toBe('complete')
    expect(rangeBarState(ROWS[2], true)).toBe('growing')
    expect(rangeBarState(ROWS[2], false)).toBe('cut')
  })
})

describe('range bars as a file', () => {
  it('give the times a bar really began and ended, not the place the chart gave it', () => {
    // The file starts with a byte-order mark and ends its lines the way spreadsheets expect.
    const [header, , second, third] = toCsv(ROWS, rangeBarsCsv('Europe/Paris')).replace(/^\uFEFF/, '').trim().split(/\r?\n/)

    expect(header).toBe('began_utc,ended_utc,began_local,ended_local,open,high,low,close,seconds,complete,after_pause,index')
    // Both began at 10:00:10, whatever second the chart placed the later one at.
    expect(second).toBe('2026-10-12T08:00:10.000Z,2026-10-12T08:00:20.000Z,2026-10-12 10:00:10,2026-10-12 10:00:20,8.5,8.6,8.5,8.6,10,yes,no,25010')
    expect(third).toBe('2026-10-12T08:00:10.000Z,2026-10-12T08:00:30.000Z,2026-10-12 10:00:10,2026-10-12 10:00:30,8.6,8.64,8.6,8.62,20,no,no,25012.25')
  })
})
