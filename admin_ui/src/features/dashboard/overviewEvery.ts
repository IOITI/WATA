import type { Overview } from '@/lib/types'

/**
 * How often the shell reads the overview again, on every page: while a position is open, as often as the dashboard reads
 * its live value.
 */
export function overviewEvery(overview: Overview | undefined): number {
  return overview?.open_positions?.length ? 5_000 : 60_000
}
