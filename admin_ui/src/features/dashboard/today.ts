// The day so far, signal by signal: what WATA did with each, why, and the trade it gave. Pure: what the dashboard's Today
// panel shows, from the trader's journal, the signals the web server holds and the day's positions.

import type { BadgeTone } from 'ioiti-ui'

import { localDay } from '@/features/backtests/model'
import { isToDecide, TRADER_OUTCOMES, WAITING } from '@/features/signals/signalTrace'
import { plural } from '@/lib/plural'
import { asPagesWrite } from '@/lib/sentence'
import type { JournalEntry, Position, Signal } from '@/lib/types'

export interface TodaySignal {
  id: string
  /** When WATA received it; when the trader decided where that was not kept. */
  at: string | null
  action: string | null
  indice: string | null
  fate: { label: string; tone: BadgeTone }
  reason: string | null
  /** The position it opened, where it opened one. */
  trade: Position | null
  tradeId: string | null
}

const moment = (at: string | null) => (at ? Date.parse(at) : 0)

/** The signals of a day, the newest first: those the trader decided (the day's journal), and those it has not yet. */
export function todaySignals({ journal, received, positions, date, timeZone }: {
  journal: readonly JournalEntry[]
  /** The latest of each index, of today or not: what the web server holds. */
  received: readonly Signal[]
  positions: readonly Position[]
  date: string
  timeZone: string
}): TodaySignal[] {
  const held = new Map(positions.map((position) => [position.position_id, position]))
  const decided = new Set(journal.map((entry) => entry.signal_uuid))
  return [
    ...received
      .filter((signal) => isToDecide(signal) && !decided.has(signal.signal_uuid) && localDay(signal.received_timestamp, timeZone) === date)
      .map((signal): TodaySignal => ({
        id: signal.signal_uuid, at: signal.received_timestamp, action: signal.action, indice: signal.indice, fate: WAITING, reason: null,
        trade: null, tradeId: null,
      })),
    ...journal.map((entry): TodaySignal => ({
      id: entry.signal_uuid,
      at: entry.received_timestamp ?? entry.decided_at,
      action: entry.action,
      indice: entry.indice,
      fate: TRADER_OUTCOMES[entry.outcome] ?? { label: entry.outcome, tone: 'neutral' },
      reason: entry.reason && asPagesWrite(entry.reason),
      trade: entry.position_id ? (held.get(entry.position_id) ?? null) : null,
      tradeId: entry.position_id,
    })),
  ].sort((one, other) => moment(other.at) - moment(one.at))
}

/** What is said of so many signals by what became of them, in this order, in words that read for one and for three. */
const COUNTED: [label: string, said: string][] = [
  [TRADER_OUTCOMES.executed.label, 'executed'],
  [TRADER_OUTCOMES.closed.label, 'closed a position'],
  [TRADER_OUTCOMES.refused.label, 'refused'],
  [TRADER_OUTCOMES.failed.label, 'failed'],
  [TRADER_OUTCOMES.ignored.label, 'with nothing to do'],
  [WAITING.label, 'not decided yet'],
]

/** "12 signals: 5 executed, 6 refused, 1 failed". */
export function countedSignals(signals: readonly TodaySignal[]): string {
  const counts = new Map<string, number>()
  for (const signal of signals) counts.set(signal.fate.label, (counts.get(signal.fate.label) ?? 0) + 1)
  const unnamed = [...counts.keys()].filter((label) => !COUNTED.some(([known]) => known === label)).map((label): [string, string] => [label, label.toLowerCase()])
  const said = [...COUNTED, ...unnamed].filter(([label]) => counts.has(label)).map(([label, words]) => `${counts.get(label)} ${words}`)
  return `${plural(signals.length, 'signal')}: ${said.join(', ')}`
}
