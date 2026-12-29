// What a strategy's sessions were noted for, as the API answers it, all made up: a live rule over seven weeks, whose
// stops came back after its script changed. For the Recurring failures pages' tests and those of a day's notes.

import type { CauseChange, CauseRow, CausesHead, CauseSession, DayCauses, DayCauseWhole, DayNote, DayStrategy } from '@/lib/types'

export const LIVE_RULE: DayStrategy = { strategy: 'rule:0123456789ab', kind: 'rule', id: '0123456789ab', name: 'Cross live', mode: 'live' }
export const CONFIGURATION: DayStrategy = { strategy: 'configuration:c0123456789a', kind: 'configuration', id: 'c0123456789a', name: 'Cross, 60 ticks' }

export function dayNote(changes: Partial<DayNote> = {}): DayNote {
  return {
    id: 'n0a1b2c3d', at: '2026-11-09T21:40:00Z', by: 'claude:mac', day: '2026-11-09', window: 'day', causes: ['stop_tight'],
    text: 'Two longs stopped within a point of the low, then a straight rise.', runs: [], experiment: null, task: null,
    about: LIVE_RULE.strategy, ...changes,
  }
}

export const CHANGE: CauseChange = {
  at: '2026-11-16T09:00:00Z', kind: 'rule', correction: true,
  changes: [{ what: 'input', id: 'in_3', name: 'Stop', before: 8, after: 12 }],
  before: { with: 4, of: 12 }, after: { with: 2, of: 8 }, verdict: 'still_there',
}

export function causeRow(changes: Partial<CauseRow> = {}): CauseRow {
  return {
    cause: 'stop_tight', sessions: 6, noted: 20, weeks: 3, losing: 5, losing_noted: 14, first: '2026-11-02', last: '2026-11-24',
    percent: -9.4, worst: -3.1, worst_day: '2026-11-09', recurring: true, since: CHANGE, measured: null, ...changes,
  }
}

export function causesHead(changes: Partial<CausesHead> = {}): CausesHead {
  return {
    strategy: LIVE_RULE, linked: CONFIGURATION, asset: 'capital/US100', window: 'Whole session', period: { from: null, to: null },
    first: '2026-11-02', last: '2026-12-11',
    coverage: {
      sessions: 30, noted: 20, losing: 22, losing_noted: 14, winning: 6, winning_noted: 5, flat: 2, flat_noted: 1, untraded: 1,
      losing_without: ['2026-12-11', '2026-12-10', '2026-12-08'],
    },
    lockbox: 0, unread: false, noted_without_result: [], unnamed: { notes: 0, days: [] },
    means: { recurring: { sessions: 4, weeks: 3 }, since: 5 }, ...changes,
  }
}

export function dayCauses(changes: Partial<DayCauses> = {}): DayCauses {
  return {
    ...causesHead(),
    strategies: [LIVE_RULE, CONFIGURATION],
    rows: [
      causeRow(),
      causeRow({ cause: 'release', sessions: 2, weeks: 2, losing: 2, percent: -2.2, worst: -1.4, worst_day: '2026-11-12', recurring: false, since: null }),
      causeRow({ cause: 'worked', sessions: 5, weeks: 4, losing: 0, percent: 6.1, worst: 0.4, worst_day: '2026-11-03', recurring: false, since: null }),
      causeRow({
        cause: 'streak', sessions: 0, weeks: 0, losing: 0, first: null, last: null, percent: null, worst: null, worst_day: null, recurring: false, since: null,
        measured: { with: 4, of: 29, both: 0, unknown: 1, said: 'Three losses in a row or more' },
      }),
      causeRow({
        cause: 'gap', sessions: 0, weeks: 0, losing: 0, first: null, last: null, percent: null, worst: null, worst_day: null, recurring: false, since: null,
        measured: null,
      }),
    ],
    ...changes,
  }
}

export function causeSession(changes: Partial<CauseSession> = {}): CauseSession {
  return {
    day: '2026-11-09', weekday: 'Monday', shape: 'trend_up', size: 'expansion', gap: 'flat', release: false, percent: -3.1, trades: 4,
    source: 'real', run: null, run_day: false, version: null, experiment: null, stale: false, partial: false,
    linked: { percent: -2.6, trades: 4, run: '20261110-080000-abcdef' }, notes: [dayNote()], noted: true, measured: null, ...changes,
  }
}

const NONE = { with: 0, of: 0 }

export function dayCause(changes: Partial<DayCauseWhole> = {}): DayCauseWhole {
  return {
    ...causesHead(),
    cause: 'stop_tight',
    row: causeRow(),
    sessions: [
      causeSession({ day: '2026-11-24', weekday: 'Tuesday', percent: -1.2, trades: 2, notes: [dayNote({ id: 'n00000002', day: '2026-11-24', by: 'operator' })] }),
      causeSession(),
    ],
    calendar: [
      { day: '2026-11-24', percent: -1.2, trades: 2, looked: true, noted: true, measured: null },
      { day: '2026-11-23', percent: 0.8, trades: 3, looked: true, noted: false, measured: null },
      { day: '2026-11-10', percent: 0, trades: 0, looked: false, noted: false, measured: null },
      { day: '2026-11-09', percent: -3.1, trades: 4, looked: true, noted: true, measured: null },
    ],
    changes: [CHANGE],
    kinds: {
      shape: { trend_up: { with: 3, of: 6 }, trend_down: { with: 1, of: 4 }, reversal: { with: 1, of: 3 }, range: { with: 1, of: 5 }, mixed: { with: 0, of: 2 } },
      size: { quiet: NONE, normal: { with: 2, of: 11 }, expansion: { with: 4, of: 9 } },
    },
    tests: [
      { id: 'exit_sweep', name: 'Other exits', said: 'The stop and the trailing stop, over the sessions it traded.', ready: true },
      { id: 'two_parts', name: 'An exit in two parts', said: 'Half sold early, the rest left to run.', ready: false },
    ],
    base: '20261110-080000-abcdef',
    experiments: [
      {
        id: 'e12345678', title: 'A stop under the swing', family: 'cross-stop', about: LIVE_RULE.strategy, candidate: '20261118-080000-fedcba',
        verdict: 'rejected', opened_at: '2026-11-17T08:00:00Z', concluded_at: '2026-11-18T18:00:00Z', trials: 6, noted_since: { with: 2, of: 7 },
      },
    ],
    ...changes,
  }
}
