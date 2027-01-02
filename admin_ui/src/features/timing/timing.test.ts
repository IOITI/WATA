import { describe, expect, it } from 'vitest'

import type { TimingEntry } from '@/lib/types'

import { AFTER_ORDER, BEFORE_ORDER, dayOf, orderTimes, stepsTook, typicalSteps } from './timing'

/** A purchase whose marks are these, in milliseconds since it began. */
function purchase(marks: (number | null)[], timestamp = '2026-10-12 15:12:00'): TimingEntry {
  const names = [...BEFORE_ORDER, ...AFTER_ORDER].map((step) => step.id)
  const steps = Object.fromEntries(marks.flatMap((mark, at) => (mark === null ? [] : [[names[at], mark]])))
  return { timestamp, action: 'long', confidence: null, position_scale: 1, steps, total_ms: Math.max(...marks.map((mark) => mark ?? 0)) }
}

describe('what each step of a purchase took', () => {
  it('is the time since the mark before it, and the steps add up to the whole', () => {
    const took = stepsTook(purchase([2, 120, 180, 181, 420, 900, 930]))

    expect(took).toEqual({
      scale_calculated: 2, turbo_found: 118, spending_power_fetched: 60, amount_calculated: 1, order_placed: 239, position_confirmed: 480, db_persisted: 30,
    })
    expect(Object.values(took).reduce<number>((sum, one) => sum + (one ?? 0), 0)).toBe(930)
  })

  it('leaves the time of a step without a mark to the next one', () => {
    const took = stepsTook(purchase([2, 120, null, 181, 420, null, null]))

    expect(took.spending_power_fetched).toBeNull()
    expect(took.amount_calculated).toBe(61)
    expect(took.position_confirmed).toBeNull()
  })
})

describe('the typical purchase', () => {
  const entries = [
    purchase([1, 101, 101, 102, 302, 600, 610]),
    purchase([1, 51, 151, 152, 252, 500, 520]),
    purchase([3, 203, 203, 204, 1204, 1500, 1501], '2026-10-13 09:01:30'),
  ]

  it('takes at each step what half of the purchases took less than', () => {
    expect(typicalSteps(entries, BEFORE_ORDER).map(({ step, ms }) => [step.label, ms])).toEqual([
      ['Size', 1], ['Turbo', 100], ['Balance', 0], ['Quantity', 1], ['Order', 200],
    ])
    expect(typicalSteps(entries, AFTER_ORDER).map(({ ms }) => ms)).toEqual([296, 10])
  })

  it('says nothing of a step that no purchase marked', () => {
    expect(typicalSteps([purchase([1, 101, 101, 102, 302, null, null])], AFTER_ORDER)).toEqual([])
    expect(typicalSteps([], BEFORE_ORDER)).toEqual([])
  })

  it('is judged on the moment Saxo has the order, which sets the price, not on what follows', () => {
    const times = orderTimes([...entries, purchase([1, 2, 3, null, null, null, null])])

    expect(times.median).toBe(302)
    expect(times.p90).toBe(1204)
    expect(dayOf(times.slowest!)).toBe('2026-10-13')
    expect(orderTimes([])).toEqual({ median: null, p90: null, slowest: null })
  })
})
