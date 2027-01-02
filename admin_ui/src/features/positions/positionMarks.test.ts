import { describe, expect, it } from 'vitest'

import type { Position, PriceBarRow } from '@/lib/types'
import { exits } from '@/test/exits'

import { exitsOnChart, heldCaption, positionFocus, positionLines, positionMarkers, reasonLevel } from './positionMarks'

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
    expect(stop?.label).toBe('Stop-loss −7.00%')
    expect(stop?.price).toBeCloseTo(4.65)
    expect(reasonLevel('Performance (Takeprofit (60%) hit at 61%)', 5)?.label).toBe('Take-profit +60.00%')
    expect(reasonLevel('Performance (Trailing Stop: peak 2.7%, now -0.5% (dd 3.2% >= 2.5%))', 10)?.price).toBeCloseTo(10.27)
    expect(reasonLevel('Explicit Close (All)', 5)).toBeNull()
    expect(reasonLevel(null, 5)).toBeNull()
  })

  it('marks the signal, the purchase and the sale', () => {
    const marks = positionMarkers(position(), { action: 'long', signal_timestamp: '2026-10-19T08:59:40Z' })

    expect(marks.map((mark) => [mark.id, mark.t / 1000])).toEqual([['signal', AT('08:59:40')], ['bought', AT('09:00:05')], ['sold', AT('09:03:00')]])
    expect(marks[1]).toMatchObject({ label: 'Bought 5', position: 'below', price: 5 })
    expect(marks[2]).toMatchObject({ label: 'Sold 4.6 (−8.00%)', position: 'above', tone: 'danger' })
    // A position without its signal: the purchase and the sale alone.
    expect(positionMarkers(position(), null).map((mark) => mark.id)).toEqual(['bought', 'sold'])
  })

  it('draws a long’s purchase alone when WATA bought at once: its words and its signal’s would cover one another', () => {
    const marks = (action: string, signalled: string) =>
      positionMarkers(position({ action }), { action, signal_timestamp: signalled }).map((mark) => [mark.id, mark.label])

    expect(marks('long', '2026-10-19T09:00:03Z')[0]).toEqual(['bought', 'Bought 5'])
    // Two bars later, each has its own.
    expect(marks('long', '2026-10-19T08:59:45Z').slice(0, 2)).toEqual([['signal', 'Signal long'], ['bought', 'Bought 5']])
    // A short's signal is over the bars, its purchase under them.
    expect(marks('short', '2026-10-19T09:00:03Z').slice(0, 2)).toEqual([['signal', 'Signal short'], ['bought', 'Bought 5']])
  })

  it('names the purchase of a position still held in a word, its price being its line’s: a phone cut longer ones at the left', () => {
    const held = position({ execution_time_close: null, position_close_price: null, position_total_performance_percent: null })

    expect(positionMarkers(held, null).map((mark) => mark.label)).toEqual(['Bought'])
  })

  it('draws over the bid while held the price paid, its best and worst, and the level of its close', () => {
    const lines = positionLines(position(), BARS)

    expect(lines.map((line) => [line.key, line.label])).toEqual([['bought', 'Bought'], ['best', 'Best'], ['worst', 'Worst'], ['reason', 'Stop-loss −7.00%']])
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

describe('a position still open on its chart', () => {
  const held = (changes: Partial<Position> = {}) =>
    position({ position_status: 'Open', execution_time_close: null, position_close_price: null, position_total_performance_percent: null, position_close_reason: null, exits: exits(), ...changes })

  it('has the price paid and the two levels one of which sells it, as far as the newest bar', () => {
    const lines = positionLines(held(), BARS)

    expect(lines.map((line) => [line.key, line.label, line.points[0].value])).toEqual([
      ['bought', 'Bought', 5], ['stop_loss', 'Stop-loss −15.00%', 7.157], ['day_target', 'Day’s target +1.50%', 8.5463],
    ])
    expect(lines.map((line) => line.points.at(-1)?.t)).toEqual(Array(3).fill(AT('09:05:00') * 1000))
    // Its best and worst are in its figures: here they would say where it has been, not where it is sold.
    expect(lines.some((line) => line.key === 'best' || line.key === 'worst')).toBe(false)
    // Where it is sold is not known (its configuration cannot be read): the price paid alone.
    expect(positionLines(held({ exits: null }), BARS).map((line) => line.key)).toEqual(['bought'])
  })

  it('leaves out a level so far away that the bars would be flat, and says which', () => {
    const far = { why: 'take_profit' as const, percent: 60, price: 8 }
    const open = held({ exits: exits({ rises_to: far }) })

    expect(exitsOnChart(open)).toEqual({ drawn: [exits().falls_to], tooFar: [far] })
    expect(positionLines(open, BARS).map((line) => line.key)).toEqual(['bought', 'stop_loss'])
  })

  it('says under it what it draws: where it is sold only where that is drawn, and known', () => {
    const begins = 'Its bid every ten seconds and the index below, with the price paid'
    expect(heldCaption(held())).toBe(`${begins} and where WATA sells it.`)
    expect(heldCaption(held({ exits: exits({ saved_since: null }) }))).toBe(`${begins} and the exits saved.`)
    expect(heldCaption(held({ exits: null }))).toBe(`${begins}.`)
    const far = { why: 'take_profit' as const, percent: 60, price: 8 }
    expect(heldCaption(held({ exits: exits({ falls_to: null, rises_to: far }) }))).toBe(`${begins}. Take-profit +60.00% is too far away to be drawn.`)
  })

  it('is in view to its newest bar, a margin at a time', () => {
    const signal = { action: 'long', signal_timestamp: '2026-10-19T09:00:00Z' }
    const to = (last: string) => positionFocus(held(), signal, 60, AT(last) * 1000)?.to

    expect(positionFocus(held(), signal, 60, AT('09:04:10') * 1000)).toEqual({ from: AT('08:59:00') * 1000, to: AT('09:05:00') * 1000 })
    // The same view while the bars come, then the next one.
    expect(to('09:04:50')).toBe(AT('09:05:00') * 1000)
    expect(to('09:05:10')).toBe(AT('09:06:00') * 1000)
    expect(positionFocus(held(), signal, 60)).toBeNull()
  })
})
