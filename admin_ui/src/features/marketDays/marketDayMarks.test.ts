import { describe, expect, it } from 'vitest'

import { marketDay, minuteBars } from '@/test/marketDays'

import { averageLine, dayCandles, dayMarkers, dayMoments, dayPlayed, priceDecimalsOf, windowFocus } from './marketDayMarks'

const at = (moment: string) => Date.parse(moment)

describe('a session’s bars on the chart', () => {
  it('are drawn at their moments', () => {
    const candles = dayCandles(minuteBars('2026-11-02T07:00:00Z', 3))
    expect(candles).toHaveLength(3)
    expect(candles[0]).toEqual({ t: at('2026-11-02T07:00:00Z'), open: 25000, high: 25002, low: 24999, close: 25001 })
  })

  it('leave a short hole empty and close up a long one', () => {
    const bars = [...minuteBars('2026-11-02T07:00:00Z', 2), ...minuteBars('2026-11-02T07:05:00Z', 1), ...minuteBars('2026-11-02T12:00:00Z', 1)]
    const candles = dayCandles(bars)
    // Three minutes without a bar are three empty points; nearly five hours are not drawn.
    expect(candles).toHaveLength(2 + 3 + 1 + 1)
    expect(candles.slice(2, 5).every((point) => !('open' in point))).toBe(true)
    expect(candles.at(-1)).toMatchObject({ t: at('2026-11-02T12:00:00Z') })
  })
})

describe('the average price of a window', () => {
  it('is a level the prices are compared with', () => {
    const line = averageLine([[at('2026-11-02T07:00:00Z') / 1000, 25001], [at('2026-11-02T07:01:00Z') / 1000, 25001.5]])
    expect(line).toEqual({
      key: 'average',
      label: 'Average',
      kind: 'level',
      points: [{ t: at('2026-11-02T07:00:00Z'), value: 25001 }, { t: at('2026-11-02T07:01:00Z'), value: 25001.5 }],
    })
  })
})

describe('the marks of a window', () => {
  it('are its high and low at their price, the end of its first hour, the US open and the releases', () => {
    const marks = dayMarkers(marketDay(), 'day')
    expect(marks.map((mark) => mark.id)).toEqual(['high', 'low', 'first-hour', 'us-open', 'release-ISM'])
    expect(marks[0]).toMatchObject({ t: at('2026-11-02T20:20:00Z'), label: 'High', position: 'above', price: 25650 })
    expect(marks[1]).toEqual({ id: 'low', t: at('2026-11-02T07:05:00Z'), shape: 'arrowUp', tone: 'neutral', label: 'Low', position: 'below', price: 24990 })
    expect(marks[2]).toMatchObject({ t: at('2026-11-02T08:00:00Z'), label: 'First hour', position: 'above' })
    expect(marks[3]).toMatchObject({ t: at('2026-11-02T14:30:00Z'), label: 'US open' })
    expect(marks[4]).toMatchObject({ t: at('2026-11-02T15:00:00Z'), label: 'ISM', tone: 'warning', position: 'below' })
  })

  it('leave the US open out of the window that starts at it', () => {
    const marks = dayMarkers(marketDay(), 'us')
    expect(marks.map((mark) => mark.id)).not.toContain('us-open')
    // Its first hour ends at 10:30 New York.
    expect(marks.find((mark) => mark.id === 'first-hour')).toMatchObject({ t: at('2026-11-02T15:30:00Z') })
  })

  it('go on the first bar after a minute that has none, and nowhere past ten minutes', () => {
    const detail = marketDay()
    // The bars of 15:00 to 15:03 UTC are missing: the release is marked at 15:04.
    const holed = { ...detail, bars: detail.bars.filter(([t]) => t < Date.parse('2026-11-02T15:00:00Z') / 1000 || t >= Date.parse('2026-11-02T15:04:00Z') / 1000) }
    expect(dayMarkers(holed, 'day').find((mark) => mark.id === 'release-ISM')).toMatchObject({ t: at('2026-11-02T15:04:00Z') })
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

describe('the moments of a window', () => {
  it('are its marks in their order, each at its own time and on the bar that stands for it', () => {
    const detail = marketDay()
    // The bars of 15:00 to 15:03 UTC are missing: the release of 15:00 is read on the bar of 15:04.
    const holed = { ...detail, bars: detail.bars.filter(([t]) => t < Date.parse('2026-11-02T15:00:00Z') / 1000 || t >= Date.parse('2026-11-02T15:04:00Z') / 1000) }
    const moments = dayMoments(holed, 'day')
    expect(moments.map((moment) => moment.label)).toEqual(['Low', 'End of the first hour', 'US open', 'ISM', 'High'])
    expect(moments[3]).toEqual({ id: 'release-ISM', at: at('2026-11-02T15:00:00Z'), bar: at('2026-11-02T15:04:00Z'), label: 'ISM', price: 25484 })
    expect(moments[4]).toMatchObject({ price: 25650 })
  })

  it('leave out a release of other hours', () => {
    const early = marketDay({ releases: [{ event: 'CPI', time_new_york: '08:30', at: '2026-11-02T13:30:00Z' }] })
    expect(dayMoments(early, 'us').map((moment) => moment.label)).not.toContain('CPI')
    expect(dayMoments(early, 'day').map((moment) => moment.label)).toContain('CPI')
  })
})

describe('what can be played again', () => {
  it('runs from the first bar in the window’s hours to the last there is', () => {
    expect(dayPlayed(marketDay(), 'us')).toEqual({ from: at('2026-11-02T14:30:00Z'), to: at('2026-11-02T20:59:00Z') })
    // A session under way: up to its latest bar.
    expect(dayPlayed(marketDay({ bars: minuteBars('2026-11-02T07:00:00Z', 90) }), 'day')).toEqual({ from: at('2026-11-02T07:00:00Z'), to: at('2026-11-02T08:29:00Z') })
    // Its hours not begun, or a single bar: nothing to play.
    expect(dayPlayed(marketDay({ bars: minuteBars('2026-11-02T07:00:00Z', 90) }), 'us')).toBeNull()
    expect(dayPlayed(marketDay({ bars: minuteBars('2026-11-02T07:00:00Z', 1) }), 'day')).toBeNull()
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
