import { afterEach, beforeEach, vi } from 'vitest'

/**
 * Has a file's tests read on a day of 2026, the year of the dates they are written with: a page leaves the year out of a date
 * of the year it is read in. The day stands still, the timers do not.
 */
export function readIn2026() {
  beforeEach(() => {
    vi.setSystemTime(new Date('2026-12-30T12:00:00Z'))
  })
  afterEach(() => {
    vi.useRealTimers()
  })
}
