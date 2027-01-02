import { describe, expect, it } from 'vitest'

import { exits } from '@/test/exits'

import { byClockLine, exitRows, heldLine, knockOutLine, sellingLevels, soldAtLine, timeOfDay } from './exits'

const PARIS = 'Europe/Paris'
const NOON = Date.parse('2026-10-23T10:00:00Z')

describe('where an open position is sold', () => {
  it('says the two results one of which sells it, the lower one first', () => {
    expect(sellingLevels(exits()).map((level) => level.why)).toEqual(['stop_loss', 'day_target'])
    expect(soldAtLine(exits())).toBe('Sold at −15.00% or +1.50%')
    expect(soldAtLine(exits({ rises_to: null }))).toBe('Sold at −15.00%')
    expect(soldAtLine(exits({ falls_to: null, rises_to: null }))).toBeNull()
  })

  it('says of the exits saved that they are that, where what the position monitor runs with is not known', () => {
    expect(soldAtLine(exits({ saved_since: null }))).toBe('Exits saved: −15.00% or +1.50%')
    // Others were saved since it started: those given are the ones it sells by.
    expect(soldAtLine(exits({ saved_since: true }))).toBe('Sold at −15.00% or +1.50%')
  })

  it('says when it is sold whatever its price, its day once that is not today', () => {
    const clock = exits().by_clock
    expect(byClockLine(clock, PARIS, NOON)).toBe('Sold at 21:55 whatever its price, the end of the day')
    expect(byClockLine(clock, PARIS, NOON - 86_400_000)).toBe('Sold at 21:55 on 23 Oct 2026 whatever its price, the end of the day')
    expect(byClockLine({ ...clock!, at: '2026-10-23T12:20:00Z', why: 'release', release: 'CPI' }, PARIS, NOON))
      .toBe('Sold at 14:20 whatever its price, before the CPI release')
    expect(byClockLine({ ...clock!, due: true }, PARIS, Date.parse('2026-10-23T20:10:00Z'))).toBe('To be sold since 21:55, the end of the day')
    expect(byClockLine(null, PARIS, NOON)).toBeNull()
  })

  it('says since when it is held, its day once that is not today', () => {
    expect(heldLine('2026-10-23T09:42:00Z', PARIS, NOON)).toBe('held since 11:42 (18 min)')
    expect(heldLine('2026-10-22T14:24:00Z', PARIS, NOON)).toMatch(/^held since 16:24 on 22 Oct 2026 \(19 h 36\b/)
    // The browser's clock behind the server's: never a time to come.
    expect(heldLine('2026-10-23T10:00:05Z', PARIS, NOON)).toMatch(/^held since 12:00 \(0/)
    // Half past midnight in Paris is still the day before in UTC.
    expect(timeOfDay(Date.parse('2026-10-22T22:30:00Z'), PARIS, NOON)).toBe('00:30')
  })

  it('says about how far the index is from the knock-out, and never makes one up', () => {
    const knockOut = exits().knock_out!
    expect(knockOutLine(knockOut)).toBe('Knock-out at 24,150, about 182 points away (0.75%)')
    expect(knockOutLine({ ...knockOut, index: null, index_at: null, points: null, percent: null }))
      .toBe('Knock-out at 24,150; how far the index is from it is not known now')
    expect(knockOutLine({ ...knockOut, points: -3.2, percent: -0.01 })).toBe('Knock-out at 24,150: the index has reached it')
    expect(knockOutLine(null)).toBeNull()
  })

  it('lists every exit, each alone', () => {
    expect(exitRows(exits(), 'EUR', PARIS)).toEqual([
      { term: 'Stop-loss', details: '−15.00% · €7.16' },
      { term: 'Trailing stop', details: 'Off' },
      { term: 'Take-profit', details: '+60.00% · €13.47' },
      { term: 'Day’s target, +2.00%', details: '+1.50% · €8.55' },
      { term: 'End of the day', details: expect.stringContaining('21:55') },
      { term: 'Knock-out', details: 'Index at 24,150' },
    ])
  })

  it('has the stop that rests at Saxo beside the one WATA watches, where there is one', () => {
    expect(exitRows(exits({ stop_at_saxo: { percent: -20, price: 6.74 } }), 'EUR', PARIS).slice(0, 2)).toEqual([
      { term: 'Stop-loss', details: '−15.00% · €7.16' },
      { term: 'Stop at Saxo', details: '−20.00% · €6.74' },
    ])
  })

  it('says of a trailing stop whether it is armed, and where it then sells', () => {
    const trailing = (sells_at: ReturnType<typeof exits>['falls_to']) =>
      exitRows(exits({ trailing: { on: true, activation_percent: 5, drawdown_percent: 8, sells_at } }), 'EUR', PARIS)[1].details
    expect(trailing(null)).toBe('Not armed: from +5.00%, then 8 points under its best')
    expect(trailing({ why: 'trailing', percent: 1.2, price: 8.521 })).toBe('+1.20% · €8.52, 8 points under its best')
  })
})
