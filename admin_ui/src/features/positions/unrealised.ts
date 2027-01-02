import type { Position } from '@/lib/types'

/**
 * How old what the position monitor last saw of a position may be to be given as what it makes now. The console's server
 * works the day out by the same age (`valueStands`, internal/admin/trading/exits.go).
 */
const VALUE_STANDS_MS = 60_000

/** Whether the position monitor has said nothing of an open position for a minute: its live value is from before. */
export function isValueOld(position: Position, now: number): boolean {
  return position.live_observed_at != null && now - Date.parse(position.live_observed_at) > VALUE_STANDS_MS
}

/**
 * What an open position would bring if it were sold at the bid the monitor
 * last saw. A turbo is bought whichever way it bets, so this is the same sum
 * for a long and for a short.
 */
export function unrealisedProfitLoss(position: Position): number | null {
  const { live_bid: bid, position_open_price: openPrice, position_amount: amount } = position
  if (bid == null || openPrice == null || amount == null) return null
  return (bid - openPrice) * amount
}
