import { describe, expect, it } from 'vitest'

import { chartTime } from '@/features/prices/chartData'
import { marketDay, minuteBars } from '@/test/marketDays'

import { averageOverlay, dayCandles, dayMarkers, priceDecimalsOf, windowFocus } from './marketDayMarks'

const NEW_YORK = 'America/New_York'
const at = (moment: string) => chartTime(Date.parse(moment) / 1000, NEW_YORK)

describe('a session’s bars on the chart', () => {
  it('are drawn in the market’s own time', () => {
    const candles = dayCandles(minuteBars('2026-11-02T07:00:00Z', 3), NEW_YORK)
    expect(candles).toHaveLength(3)
    // 07:00 UTC is 02:00 in New York in November: the chart is given that wall clock as if it were UTC.
    expect(candles[0]).toEqual({ time: Date.parse('2026-11-02T02:00:00Z') / 1000, open: 25000, high: 25002, low: 24999, close: 25001 })
  })

  it('leave a short hole empty and close up a long one', () => {
    const bars = [...minuteBars('2026-11-02T07:00:00Z', 2), ...minuteBars('2026-11-02T07:05:00Z', 1), ...minuteBars('2026-11-02T12:00:00Z', 1)]
    const candles = dayCandles(bars, NEW_YORK)
    // Three minutes without a bar are three empty points; nearly five hours are not drawn.
    expect(candles).toHaveLength(2 + 3 + 1 + 1)
    expect(candles.slice(2, 5).every((point) => !('open' in point))).toBe(true)
    expect(candles.at(-1)).toMatchObject({ time: at('2026-11-02T12:00:00Z') })
  })

  it('never give the chart the hour the clocks give twice', () => {
    // 1 November 2026: 01:59 New York summer time, then 01:00 again.
    const bars = [...minuteBars('2026-11-01T05:58:00Z', 2), ...minuteBars('2026-11-01T06:00:00Z', 2)]
    const times = dayCandles(bars, NEW_YORK).map((point) => point.time)
    expect(times).toEqual([...times].sort((one, other) => one - other))
    expect(new Set(times).size).toBe(times.length)
    expect(times).toHaveLength(2)
  })
})

describe('the average price of a window', () => {
  it('is a reference line over the prices', () => {
    const overlay = averageOverlay([[Date.parse('2026-11-02T07:00:00Z') / 1000, 25001], [Date.parse('2026-11-02T07:01:00Z') / 1000, 25001.5]], NEW_YORK)
    expect(overlay).toEqual({
      id: 'average',
      tone: 'reference',
      points: [{ time: at('2026-11-02T07:00:00Z'), value: 25001 }, { time: at('2026-11-02T07:01:00Z'), value: 25001.5 }],
    })
  })
})

describe('the marks of a window', () => {
  it('are its high and low at their price, the end of its first hour, the US open and the releases, in time order', () => {
    const marks = dayMarkers(marketDay(), 'day')
    expect(marks.map((mark) => mark.id)).toEqual(['low', 'first-hour', 'us-open', 'release-ISM', 'high'])
    expect(marks[0]).toEqual({ id: 'low', time: at('2026-11-02T07:05:00Z'), shape: 'arrowUp', tone: 'neutral', text: 'Low', position: 'atPriceBottom', price: 24990 })
    expect(marks[1]).toMatchObject({ time: at('2026-11-02T08:00:00Z'), text: 'First hour', position: 'aboveBar' })
    expect(marks[2]).toMatchObject({ time: at('2026-11-02T14:30:00Z'), text: 'US open' })
    expect(marks[3]).toMatchObject({ time: at('2026-11-02T15:00:00Z'), text: 'ISM', tone: 'warning' })
    expect(marks[4]).toMatchObject({ time: at('2026-11-02T20:20:00Z'), text: 'High', position: 'atPriceTop', price: 25650 })
    const times = marks.map((mark) => mark.time)
    expect(times).toEqual([...times].sort((one, other) => one - other))
  })

  it('leave the US open out of the window that starts at it', () => {
    const marks = dayMarkers(marketDay(), 'us')
    expect(marks.map((mark) => mark.id)).not.toContain('us-open')
    // Its first hour ends at 10:30 New York.
    expect(marks.find((mark) => mark.id === 'first-hour')).toMatchObject({ time: at('2026-11-02T15:30:00Z') })
  })

  it('go on the first bar after a minute that has none, and nowhere past ten minutes', () => {
    const detail = marketDay()
    // The bars of 15:00 to 15:03 UTC are missing: the release is marked at 15:04.
    const holed = { ...detail, bars: detail.bars.filter(([t]) => t < Date.parse('2026-11-02T15:00:00Z') / 1000 || t >= Date.parse('2026-11-02T15:04:00Z') / 1000) }
    expect(dayMarkers(holed, 'day').find((mark) => mark.id === 'release-ISM')).toMatchObject({ time: at('2026-11-02T15:04:00Z') })
    const cut = { ...detail, bars: detail.bars.filter(([t]) => t < Date.parse('2026-11-02T14:00:00Z') / 1000) }
    expect(dayMarkers(cut, 'day').map((mark) => mark.id)).toEqual(['low', 'first-hour'])
  })

  it('are none for a window without figures', () => {
    const detail = marketDay()
    const bare = { ...detail, releases: [], windows: [{ ...detail.windows[0], features: null }] }
    // The US open stays: it is the session's, not the window's figures'.
    expect(dayMarkers(bare, 'day').map((mark) => mark.id)).toEqual(['us-open'])
    expect(dayMarkers(bare, 'nothing')).toEqual([])
  })
})

describe('the chart of a window', () => {
  it('is brought into view on the window’s own hours', () => {
    expect(windowFocus(marketDay(), 'us')).toEqual({ from: at('2026-11-02T14:30:00Z'), to: at('2026-11-02T21:00:00Z') })
    expect(windowFocus(marketDay(), 'nothing')).toBeNull()
  })

  it('shows the decimals its prices carry', () => {
    expect(priceDecimalsOf([[0, 25000, 25001.5, 24999.25, 25000.5]])).toBe(2)
    expect(priceDecimalsOf([[0, 25000, 25001, 24999, 25000]])).toBe(1)
    expect(priceDecimalsOf([[0, 1.123456, 1.2, 1.1, 1.15]])).toBe(4)
  })
})
