import { describe, expect, it } from 'vitest'

import type { JournalEntry, Position, Signal } from '@/lib/types'
import { openPosition } from '@/test/overview'

import { countedSignals, todaySignals } from './today'

const PARIS = 'Europe/Paris'
const DATE = '2026-10-23'

const entry = (id: string, at: string, changes: Partial<JournalEntry> = {}): JournalEntry => ({
  signal_uuid: id, action: 'long', indice: 'us100', confidence: null, signal_timestamp: at, received_timestamp: at, decided_at: at,
  outcome: 'executed', reason: null, position_id: null, order_id: null, ...changes,
})

const received = (id: string, at: string): Signal =>
  ({ signal_uuid: id, action: 'short', indice: 'us100', signal_timestamp: at, alert_timestamp: at, received_timestamp: at, seq: 1 }) as Signal

const day = (given: { journal?: JournalEntry[]; received?: Signal[]; positions?: Position[] }) =>
  todaySignals({ journal: [], received: [], positions: [], date: DATE, timeZone: PARIS, ...given })

describe('the signals of the day so far', () => {
  it('come newest first, by when WATA received them, or decided where that was not kept', () => {
    const signals = day({
      journal: [
        entry('a', '2026-10-23T08:00:00Z'),
        entry('b', '2026-10-23T12:00:00Z', { received_timestamp: null, decided_at: '2026-10-23T12:00:03Z' }),
        entry('c', '2026-10-23T10:00:00Z'),
      ],
    })
    expect(signals.map((signal) => [signal.id, signal.at])).toEqual([
      ['b', '2026-10-23T12:00:03Z'], ['c', '2026-10-23T10:00:00Z'], ['a', '2026-10-23T08:00:00Z'],
    ])
  })

  it('hold one the web server has and the trader has not decided, today’s alone, each once', () => {
    const signals = day({
      journal: [entry('a', '2026-10-23T08:00:00Z')],
      // The one decided is the web server's latest of its index too; the last was received the evening before, in Paris.
      received: [received('a', '2026-10-23T08:00:00Z'), received('new', '2026-10-23T14:00:00Z'), received('old', '2026-10-22T21:30:00Z')],
    })
    expect(signals.map((signal) => [signal.id, signal.fate.label])).toEqual([['new', 'Not decided yet'], ['a', 'Executed']])
  })

  it('leave out a daily report asked for, on which the trader decides nothing, unless it failed', () => {
    const report = { ...received('report', '2026-10-23T14:00:00Z'), action: 'daily_stats' }
    expect(day({ received: [report] })).toEqual([])
    const failed = day({ received: [report], journal: [entry('report', '2026-10-23T14:00:00Z', { action: 'daily_stats', outcome: 'failed' })] })
    expect(failed.map((signal) => signal.fate.label)).toEqual(['Failed'])
  })

  it('keep a signal received after midnight here on its own day, though it is still the day before in UTC', () => {
    expect(day({ received: [received('late', '2026-10-22T22:30:00Z')] }).map((signal) => signal.id)).toEqual(['late'])
  })

  it('lead to the trade each gave, held or closed, and say no more where its position is not among them', () => {
    const signals = day({
      journal: [entry('a', '2026-10-23T08:00:00Z', { position_id: '5002' }), entry('b', '2026-10-23T07:00:00Z', { position_id: '4000' })],
      positions: [openPosition('5002', 'TURBO LONG')],
    })
    expect(signals.map((signal) => [signal.tradeId, signal.trade?.instrument_name ?? null])).toEqual([['5002', 'TURBO LONG'], ['4000', null]])
  })

  it('are counted by what became of them, one the trader comes to say later among them', () => {
    const outcomes = ['executed', 'refused', 'refused', 'closed', 'failed', 'ignored', 'put_off']
    const signals = day({
      journal: outcomes.map((outcome, index) => entry(String(index), `2026-10-23T0${index}:00:00Z`, { outcome })),
      received: [received('new', '2026-10-23T14:00:00Z')],
    })
    expect(countedSignals(signals)).toBe(
      '8 signals: 1 executed, 1 closed a position, 2 refused, 1 failed, 1 with nothing to do, 1 not decided yet, 1 put_off',
    )
    expect(countedSignals(signals.slice(0, 1))).toBe('1 signal: 1 not decided yet')
  })
})
