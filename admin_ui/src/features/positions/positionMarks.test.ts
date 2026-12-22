import { describe, expect, it } from 'vitest'

import type { Position, PriceBarRow } from '@/lib/types'

import { positionFocus, positionLines, positionMarkers, reasonLevel } from './positionMarks'

const AT = (clock: string) => Date.parse(`2026-10-19T${clock}Z`) / 1000

const position = (changes: Partial<Position> = {}): Position =>
  ({
    position_id: '1', action: 'long', position_status: 'Closed',
    execution_time_open: '2026-10-19T09:00:05Z', execution_time_close: '2026-10-19T09:03:00Z',
    position_open_price: 5, position_close_price: 4.6, position_total_performance_percent: -8,
    position_max_performance_percent: 2, position_min_performance_percent: -9,
    position_close_reason: 'Performance (Stoploss (-7%) hit at -8.47%)', ...changes,
  }) as Position

// Every ten seconds from 08:58 to 09:05: open, high, low, close of the bid.
const BARS: PriceBarRow[] = Array.from({ length: 43 }, (_, index) => {
  const t = AT('08:58:00') + index * 10
  return [t, 5, 5.1, 4.5, 5, 5.05, 5.15, 4.55, 5.05, 0] as unknown as PriceBarRow
})

describe('a real position on its chart', () => {
  it('reads the level its close reason names', () => {
    const stop = reasonLevel('Performance (Stoploss (-7%) hit at -8.47%)', 5)
    expect(stop?.label).toBe('Stop-loss -7 %')
    expect(stop?.price).toBeCloseTo(4.65)
    expect(reasonLevel('Performance (Takeprofit (60%) hit at 61%)', 5)?.label).toBe('Take-profit +60 %')
    expect(reasonLevel('Performance (Trailing Stop: peak 2.7%, now -0.5% (dd 3.2% >= 2.5%))', 10)?.price).toBeCloseTo(10.27)
    expect(reasonLevel('Explicit Close (All)', 5)).toBeNull()
    expect(reasonLevel(null, 5)).toBeNull()
  })

  it('marks the signal, the purchase and the sale', () => {
    const marks = positionMarkers(position(), { action: 'long', signal_timestamp: '2026-10-19T08:59:40Z' })

    expect(marks.map((mark) => [mark.id, mark.t / 1000])).toEqual([['signal', AT('08:59:40')], ['bought', AT('09:00:05')], ['sold', AT('09:03:00')]])
    expect(marks[1]).toMatchObject({ label: 'Bought 5', position: 'below', price: 5 })
    expect(marks[2]).toMatchObject({ label: 'Sold 4.6 (-8.00 %)', position: 'above', tone: 'danger' })
    // A position without its signal: the purchase and the sale alone.
    expect(positionMarkers(position(), null).map((mark) => mark.id)).toEqual(['bought', 'sold'])
  })

  it('draws over the bid while held the price paid, its best and worst, and the level of its close', () => {
    const lines = positionLines(position(), BARS)

    expect(lines.map((line) => [line.key, line.label])).toEqual([['bought', 'Bought'], ['best', 'Best'], ['worst', 'Worst'], ['reason', 'Stop-loss -7 %']])
    // From the ten seconds before the purchase to those of the sale.
    expect([lines[0].points[0].t, lines[0].points.at(-1)?.t]).toEqual([AT('08:59:50') * 1000, AT('09:03:00') * 1000])
    const value = (key: string) => lines.find((line) => line.key === key)?.points[0].value
    expect(value('best')).toBeCloseTo(5.1)
    expect(value('worst')).toBeCloseTo(4.55)
    expect(value('reason')).toBeCloseTo(4.65)
    // A position closed before v0.48.0 has no worst: none drawn.
    expect(positionLines(position({ position_min_performance_percent: null }), BARS).map((line) => line.key))
      .toEqual(['bought', 'best', 'reason'])
  })

  it('brings into view from before the signal to after the sale', () => {
    const focus = positionFocus(position(), { action: 'long', signal_timestamp: '2026-10-19T08:59:40Z' }, 60)

    expect(focus).toEqual({ from: AT('08:58:40') * 1000, to: AT('09:04:00') * 1000 })
  })
})
