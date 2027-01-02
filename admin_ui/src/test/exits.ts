import type { PositionExits } from '@/lib/types'

/** Where WATA sells a position bought at €8.42 on a day at +0.50 %, its target at +2 %: the trailing stop off, nothing at Saxo. */
export function exits(changes: Partial<PositionExits> = {}): PositionExits {
  return {
    falls_to: { why: 'stop_loss', percent: -15, price: 7.157 },
    rises_to: { why: 'day_target', percent: 1.5, price: 8.5463 },
    stop_loss: { why: 'stop_loss', percent: -15, price: 7.157 },
    take_profit: { why: 'take_profit', percent: 60, price: 13.472 },
    trailing: { on: false, activation_percent: 5, drawdown_percent: 8, sells_at: null },
    day_target: { target_percent: 2, sells_at: { why: 'day_target', percent: 1.5, price: 8.5463 } },
    by_clock: { at: '2026-10-23T19:55:00Z', why: 'end_of_day', release: null, due: false },
    knock_out: { level: 24150, index: 24332, index_at: '2026-10-23T14:00:00Z', points: 182, percent: 0.75 },
    stop_at_saxo: null,
    saved_since: false,
    ...changes,
  }
}
