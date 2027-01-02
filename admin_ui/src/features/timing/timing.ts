// What each step of a purchase took, from the moments the trader marks as it buys (`keepTimings` of internal/trader): it
// writes the time since the start at each of them, which one would subtract by hand. Pure.

import type { TimingEntry } from '@/lib/types'

export interface TimingStep {
  id: string
  label: string
  /** What was being done, in a sentence. */
  doing: string
}

/** Until Saxo has the order: what sets the price paid. In the order of the trader's marks. */
export const BEFORE_ORDER: TimingStep[] = [
  { id: 'scale_calculated', label: 'Size', doing: 'Working out how much to use' },
  { id: 'turbo_found', label: 'Turbo', doing: 'Choosing the turbo' },
  // Both are asked for at once, and the trader marks this one when it has the two.
  { id: 'spending_power_fetched', label: 'Balance', doing: 'Then waiting for the balance' },
  { id: 'amount_calculated', label: 'Quantity', doing: 'Counting the turbos to buy' },
  { id: 'order_placed', label: 'Order', doing: 'Saxo taking the order' },
]

/** Once Saxo has it: what these take costs nothing. */
export const AFTER_ORDER: TimingStep[] = [
  { id: 'position_confirmed', label: 'Position', doing: 'Saxo showing the position' },
  { id: 'db_persisted', label: 'Saving', doing: 'Saving it in the database' },
]

export const STEPS = [...BEFORE_ORDER, ...AFTER_ORDER]

/** What each step took, in milliseconds: from the mark before it. None for a step without a mark, which the next one then holds. */
export function stepsTook(entry: TimingEntry): Record<string, number | null> {
  const took: Record<string, number | null> = {}
  let reached = 0
  for (const { id } of STEPS) {
    const mark = entry.steps[id]
    took[id] = mark == null ? null : Math.max(0, mark - reached)
    if (mark != null) reached = Math.max(reached, mark)
  }
  return took
}

/** From the start of the purchase to Saxo having the order. */
export function orderIn(entry: TimingEntry): number | null {
  return entry.steps.order_placed ?? null
}

const inOrder = (values: readonly number[]) => [...values].sort((one, other) => one - other)

function median(values: readonly number[]): number | null {
  if (values.length === 0) return null
  const sorted = inOrder(values)
  const half = Math.floor(sorted.length / 2)
  return sorted.length % 2 === 1 ? sorted[half] : (sorted[half - 1] + sorted[half]) / 2
}

/** What each of `steps` takes in the typical purchase: half of them took less at that step. None for a step nothing marked. */
export function typicalSteps(entries: readonly TimingEntry[], steps: readonly TimingStep[]): { step: TimingStep; ms: number }[] {
  const took = entries.map(stepsTook)
  return steps.flatMap((step) => {
    const ms = median(took.map((of) => of[step.id]).filter((value): value is number => value != null))
    return ms === null ? [] : [{ step, ms: Math.round(ms) }]
  })
}

export interface OrderTimes {
  median: number | null
  /** Nine orders in ten were with Saxo sooner. */
  p90: number | null
  slowest: TimingEntry | null
}

/** How long the orders took to be with Saxo. */
export function orderTimes(entries: readonly TimingEntry[]): OrderTimes {
  const timed = entries.filter((entry) => orderIn(entry) !== null)
  const times = inOrder(timed.map((entry) => orderIn(entry)!))
  const middle = median(times)
  return {
    median: middle === null ? null : Math.round(middle),
    p90: times.length === 0 ? null : times[Math.min(Math.floor(times.length * 0.9), times.length - 1)],
    slowest: timed.reduce<TimingEntry | null>((worst, entry) => (worst === null || orderIn(entry)! > orderIn(worst)! ? entry : worst), null),
  }
}

/** The day of a purchase, as the trader wrote its time in the trading time zone ("2026-10-12 15:12:00"). */
export function dayOf(entry: TimingEntry): string | null {
  return /^(\d{4}-\d{2}-\d{2})[ T]/.exec(entry.timestamp ?? '')?.[1] ?? null
}
