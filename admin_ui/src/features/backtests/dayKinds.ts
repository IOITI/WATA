// The kind of day a run's trades and signals are split by. Since v0.110.0 a day's shape, size and gap are its
// session's type as the Market days page gives it, handed to the run when it starts (src/backtest/regimes.py copies
// them, src/admin/backtests.py `breakdowns` says where they came from): the same words as the page. A run made before
// typed its days by rules of its own, and keeps the groups it has.

import { columnLabel } from '@/features/marketDays/marketDays'
import type { BacktestDayKind, BacktestDayKinds } from '@/lib/types'

/** Each group of days, in the order the run page offers them, and what a run made before v0.110.0 called its own. */
export const DAY_KIND_LABELS: Record<BacktestDayKind, string> = {
  shape: 'Session shape',
  size: 'Session size',
  volatility: 'Day volatility',
  day_type: 'Kind of day',
  gap: 'Opening gap',
  us_open: 'US open',
  news: 'Macro news',
}

export const DAY_KINDS: readonly BacktestDayKind[] = ['shape', 'size', 'volatility', 'day_type', 'gap', 'us_open', 'news']

/** The groups a session's type gives: the others are the day's own figures (its US open, its news). */
export const SESSION_KINDS: readonly BacktestDayKind[] = ['shape', 'size', 'gap']

/** The groups of a run made before v0.110.0, typed by its own rules. */
export const FORMER_KINDS: readonly BacktestDayKind[] = ['volatility', 'day_type']

/** A group's name as the Market days page says it (`trend_up` → Trend up); a former run's is words already. */
export function dayKindName(value: string | number | null): string {
  return value === null ? '—' : columnLabel(String(value))
}

export interface DayKindsNote {
  tone: 'neutral' | 'warning'
  text: string
}

/**
 * Where the days' shape, size and gap come from, said under a split by one of them. `kinds` is the breakdowns' own
 * word; `former` whether the run still has the groups of before (it typed its days itself).
 */
export function dayKindsNote(kinds: BacktestDayKinds | null | undefined, former: boolean): DayKindsNote | null {
  if (!kinds) {
    return former
      ? {
          tone: 'warning',
          text: 'This run was made before v0.110.0: it put its days in groups by rules of its own (thirds of its own days’ volatility, the share of its range a day’s move took), which are not the Market days page’s types. Made again, its days take their sessions’ shape and size.',
        }
      : null
  }
  if (!kinds.handed) {
    return {
      tone: 'warning',
      text: 'This run was made without the sessions’ types (from the command line, or while none could be read): its days have no shape and no size.',
    }
  }
  const from = `the Market days page’s types${kinds.asset ? ` on ${kinds.asset}` : ''}, as they were when the run started`
  const missing = kinds.days - kinds.typed
  const counted =
    missing > 0
      ? ` ${kinds.typed} of its ${kinds.days} tested day${kinds.days === 1 ? '' : 's'} had a type: the ${missing === 1 ? 'other is' : 'others are'} in no group (not computed yet then, or a session without a type).`
      : ''
  if (kinds.current === false) {
    return {
      tone: 'warning',
      text: `A day’s shape, size and gap are ${from}.${counted} Sessions are typed with other thresholds or windows today: the page may say another type for the same day. Make the run again for today’s.`,
    }
  }
  return {
    tone: missing > 0 ? 'warning' : 'neutral',
    text: `A day’s shape, size and gap are ${from}.${counted} A shape and a size are known once the session is over: they say where the run earned, not when to trade.`,
  }
}
